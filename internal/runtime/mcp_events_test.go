package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCPEventSubscriptionsLifecycleAndRedaction(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	ver, err := store.readVersion()
	if err != nil || ver != SchemaVersion {
		t.Fatalf("schema version = %d (err=%v), want %d", ver, err, SchemaVersion)
	}

	now := time.Now()
	expFuture := now.Add(2 * time.Hour).UnixMilli()
	secret1 := "whsec_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	secret2 := "whsec_BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB="

	saved, err := store.UpsertMCPEventSubscription(ctx, MCPEventSubscription{
		ID:            "sub_0123456789abcdef01234567",
		CallerClass:   "remote_ai",
		PrincipalID:   "tunnel:t1",
		EventName:     "host.message",
		ArgsJSON:      `{"channel":"code"}`,
		CallbackURL:   "https://receiver.example.com/cb",
		SigningSecret: secret1,
		ExpiresAtMS:   &expFuture,
	}, 10*time.Minute)
	if err != nil {
		t.Fatalf("UpsertMCPEventSubscription insert: %v", err)
	}
	if saved.PrevSigningSecret != "" || saved.PrevSecretUntilMS != 0 {
		t.Fatalf("initial insert should have empty prev secret, got %q / %d", saved.PrevSigningSecret, saved.PrevSecretUntilMS)
	}

	// Record a successful delivery and verify stats persist across refresh.
	if err := store.RecordMCPEventDelivery(ctx, saved.ID, 200, "", now); err != nil {
		t.Fatalf("RecordMCPEventDelivery: %v", err)
	}

	// Refresh with rotated secret and non-expiring TTL (nil).
	rotated, err := store.UpsertMCPEventSubscription(ctx, MCPEventSubscription{
		ID:            saved.ID,
		CallerClass:   "remote_ai",
		PrincipalID:   "tunnel:t1",
		EventName:     "host.message",
		ArgsJSON:      `{"channel":"code"}`,
		CallbackURL:   "https://receiver.example.com/cb",
		SigningSecret: secret2,
		ExpiresAtMS:   nil,
	}, 10*time.Minute)
	if err != nil {
		t.Fatalf("UpsertMCPEventSubscription rotate: %v", err)
	}
	if rotated.SigningSecret != secret2 {
		t.Fatalf("rotated secret mismatch")
	}
	if rotated.PrevSigningSecret != secret1 || rotated.PrevSecretUntilMS <= now.UnixMilli() {
		t.Fatalf("expected prev secret retained across rotation window, got prev=%q until=%d", rotated.PrevSigningSecret, rotated.PrevSecretUntilMS)
	}
	if rotated.DeliveryCount != 1 {
		t.Fatalf("expected DeliveryCount=1 preserved across refresh, got %d", rotated.DeliveryCount)
	}

	// Add an expired subscription to verify activeOnly filtering.
	expPast := now.Add(-1 * time.Minute).UnixMilli()
	_, err = store.UpsertMCPEventSubscription(ctx, MCPEventSubscription{
		ID:            "sub_expired00000000000000000",
		CallerClass:   "remote_ai",
		PrincipalID:   "tunnel:t1",
		EventName:     "host.message",
		ArgsJSON:      `{}`,
		CallbackURL:   "https://receiver.example.com/old",
		SigningSecret: secret1,
		ExpiresAtMS:   &expPast,
	}, 10*time.Minute)
	if err != nil {
		t.Fatalf("insert expired sub: %v", err)
	}

	active, err := store.ListMCPEventSubscriptions(ctx, "host.message", true, now)
	if err != nil {
		t.Fatalf("ListMCPEventSubscriptions active: %v", err)
	}
	if len(active) != 1 || active[0].ID != saved.ID {
		t.Fatalf("expected 1 active subscription (%s), got %d", saved.ID, len(active))
	}

	all, err := store.ListMCPEventSubscriptions(ctx, "host.message", false, now)
	if err != nil {
		t.Fatalf("ListMCPEventSubscriptions all: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 total subscriptions, got %d", len(all))
	}

	// Redacted view must NEVER serialize signing secrets.
	viewJSON, err := json.Marshal(active[0].View(now))
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	if strings.Contains(string(viewJSON), "whsec_") || strings.Contains(string(viewJSON), "AAAA") || strings.Contains(string(viewJSON), "BBBB") {
		t.Fatalf("MCPEventSubscriptionView leaked secret: %s", string(viewJSON))
	}

	// Wrong principal cannot delete.
	deleted, err := store.DeleteMCPEventSubscription(ctx, "tunnel:other", saved.ID)
	if err != nil || deleted {
		t.Fatalf("wrong principal should not delete: deleted=%v err=%v", deleted, err)
	}
	// Correct principal deletes; second call is idempotent.
	deleted, err = store.DeleteMCPEventSubscription(ctx, "tunnel:t1", saved.ID)
	if err != nil || !deleted {
		t.Fatalf("expected owner delete=true, got deleted=%v err=%v", deleted, err)
	}
	deleted, err = store.DeleteMCPEventSubscription(ctx, "tunnel:t1", saved.ID)
	if err != nil || deleted {
		t.Fatalf("expected idempotent second delete=false, got deleted=%v err=%v", deleted, err)
	}
}

func TestDotMessagesIdempotencyAndFiltering(t *testing.T) {
	ctx := context.Background()
	store, err := Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = store.Close() }()

	out1, dup, err := store.RecordDotMessage(ctx, DotMessage{
		Direction:      "outbound",
		Channel:        "code",
		TaskID:         "task_1",
		TargetSubagent: "reviewer",
		Sender:         "local_mcp",
		Status:         "dispatched",
		Summary:        "please review PR #12",
		Payload:        map[string]any{"pr": 12},
		IdempotencyKey: "k-out-1",
		EventID:        "evt_1",
	})
	if err != nil || dup {
		t.Fatalf("RecordDotMessage outbound: dup=%v err=%v", dup, err)
	}
	if out1.Seq <= 0 || !strings.HasPrefix(out1.MessageID, "msg_") {
		t.Fatalf("unexpected outbound record: %+v", out1)
	}

	// Duplicate idempotency key in same direction returns original record.
	outDup, dup, err := store.RecordDotMessage(ctx, DotMessage{
		Direction:      "outbound",
		Channel:        "code",
		TaskID:         "task_1",
		Summary:        "different text ignored",
		IdempotencyKey: "k-out-1",
	})
	if err != nil || !dup || outDup.MessageID != out1.MessageID {
		t.Fatalf("expected duplicate hit returning %s, got dup=%v id=%s err=%v", out1.MessageID, dup, outDup.MessageID, err)
	}

	// Same idempotency key in opposite direction (inbound) is allowed.
	in1, dup, err := store.RecordDotMessage(ctx, DotMessage{
		Direction:      "inbound",
		Channel:        "code",
		TaskID:         "task_1",
		Sender:         "dot:reviewer",
		Status:         "completed",
		Summary:        "PR #12 looks good",
		Payload:        map[string]any{"approved": true},
		IdempotencyKey: "k-out-1",
	})
	if err != nil || dup {
		t.Fatalf("RecordDotMessage inbound: dup=%v err=%v", dup, err)
	}

	if err := store.UpdateDotMessageDelivery(ctx, out1.MessageID, 2, 1, "one failed"); err != nil {
		t.Fatalf("UpdateDotMessageDelivery: %v", err)
	}
	loaded, err := store.GetDotMessage(ctx, out1.MessageID)
	if err != nil {
		t.Fatalf("GetDotMessage: %v", err)
	}
	if loaded.DeliveredCount != 2 || loaded.FailedCount != 1 || loaded.DeliveryError != "one failed" {
		t.Fatalf("delivery counts mismatch: %+v", loaded)
	}

	if _, err := store.GetDotMessage(ctx, "msg_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing message, got %v", err)
	}

	inboundList, err := store.ListDotMessages(ctx, DotMessageListArgs{
		Direction: "inbound",
		Channel:   "code",
		TaskID:    "task_1",
	})
	if err != nil || len(inboundList) != 1 || inboundList[0].MessageID != in1.MessageID {
		t.Fatalf("expected 1 inbound message (%s), got %+v err=%v", in1.MessageID, inboundList, err)
	}

	afterList, err := store.ListDotMessages(ctx, DotMessageListArgs{
		AfterSeq: out1.Seq,
	})
	if err != nil || len(afterList) != 1 || afterList[0].Seq != in1.Seq {
		t.Fatalf("expected 1 message after seq %d, got %+v err=%v", out1.Seq, afterList, err)
	}
}

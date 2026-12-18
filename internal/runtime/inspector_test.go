package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestInspectorKeysetTieOrderingAndCursorScope(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutSession(Session{ID: "ses_other", ProjectID: "prj_t", CallerClass: CallerLocalUI, Status: SessionOpen}); err != nil {
			return err
		}
		for _, id := range []string{"run_page_a", "run_page_b", "run_page_c", "run_foreign"} {
			session := "ses_t"
			if id == "run_foreign" {
				session = "ses_other"
			}
			if err := tx.PutRun(Run{ID: id, SessionID: session, ProjectID: "prj_t", Kind: RunAgent, Status: RunCompleted, CreatedAt: testNow}); err != nil {
				return err
			}
		}
		return nil
	})
	ctx := context.Background()
	first, err := s.InspectorRuns(ctx, RunsListArgs{SessionID: "ses_t", Limit: 2}, nil)
	if err != nil || len(first.Runs) != 2 || first.Runs[0].RunID != "run_page_c" || first.Runs[1].RunID != "run_page_b" || !first.HasMore || first.NextCursor != "run_page_b" {
		t.Fatalf("first page: %+v %v", first, err)
	}
	second, err := s.InspectorRuns(ctx, RunsListArgs{SessionID: "ses_t", BeforeRunID: first.NextCursor, Limit: 2}, nil)
	// seedGraph's Run may also be present, but every cursor strictly descends.
	if err != nil || len(second.Runs) == 0 || second.Runs[0].RunID != "run_page_a" {
		t.Fatalf("next page: %+v %v", second, err)
	}
	for _, args := range []RunsListArgs{{Limit: -1}, {Limit: 101}, {BeforeRunID: "run_missing"}, {SessionID: "ses_t", BeforeRunID: "run_foreign"}} {
		if _, err := s.InspectorRuns(ctx, args, nil); !errors.Is(err, ErrInspectorCursor) {
			t.Fatalf("accepted cursor %+v: %v", args, err)
		}
	}
}

func TestInspectorRunIsolationRawOwnershipAndRetentionLifetime(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	var rawID int64
	mustWrite(t, s, func(tx *Tx) error {
		for _, id := range []string{"run_selected", "run_elsewhere"} {
			if err := tx.PutRun(Run{ID: id, SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Status: RunCompleted, CreatedAt: testNow}); err != nil {
				return err
			}
		}
		res, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES('run_selected',?,?)`, ms(time.Now()), []byte(`{"kind":"runtime","type":"runtime","event":"started","session_id":"fixture-native-local","thread_id":"fixture-thread","id":"fixture-record","status":"RUNTIME_VIEW_2_RECORD_3","pid":42}`))
		if err != nil {
			return err
		}
		rawID, err = res.LastInsertId()
		if err != nil {
			return err
		}
		foreign, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES('run_elsewhere',?,?)`, ms(time.Now()), []byte(`{"status":"foreign-secret"}`))
		if err != nil {
			return err
		}
		foreignID, err := foreign.LastInsertId()
		if err != nil {
			return err
		}
		for _, ref := range []string{fmt.Sprintf("local:run_raw:%d", rawID), fmt.Sprintf("local:run_raw:%d", foreignID), "local:run_raw:999999"} {
			if _, err := tx.AppendEvent(Event{Stream: StreamRun("run_selected"), SessionID: "ses_t", Kind: "run.provider_event", Payload: `{"kind":"output","content_bytes":2,"approval_token":"must-not-leak"}`, RawRef: ref}); err != nil {
				return err
			}
		}
		if _, err := tx.AppendEvent(Event{Stream: StreamRun("run_elsewhere"), SessionID: "ses_t", Kind: "foreign.event", Payload: `{}`}); err != nil {
			return err
		}
		for _, id := range []string{"run_selected", "run_elsewhere"} {
			if err := tx.PutArtifact(Artifact{ID: "art_" + id, ProducerKind: ProducedByRun, ProducerID: id, Kind: "file", Reference: "/private/path", Digest: "sha256:abc", SizeBytes: 7}); err != nil {
				return err
			}
			if err := tx.PutComputerSession(ComputerSession{ID: "cmp_" + id, SessionID: "ses_t", RunID: id, State: ComputerClosed, Controller: Controller{Kind: ControllerNone}}); err != nil {
				return err
			}
		}
		return nil
	})
	before, err := s.JournalHead()
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_selected", Limit: 1}, nil)
	if err != nil || len(first.Events) != 1 || len(first.Raw) != 1 || !first.Raw[0].Available || !first.HasMore || first.NextSeq != 1 {
		t.Fatalf("first %+v %v", first, err)
	}
	if first.Raw[0].Text != `{"kind":"runtime","type":"runtime","event":"started","session_id":"fixture-native-local","thread_id":"fixture-thread","id":"fixture-record","status":"RUNTIME_VIEW_2_RECORD_3","pid":42}` || first.Raw[0].Truncated {
		t.Fatalf("retained safe raw was not preserved: %+v", first.Raw)
	}
	if len(first.Artifacts) != 1 || first.Artifacts[0].ArtifactID != "art_run_selected" || len(first.ComputerSessions) != 1 || first.ComputerSessions[0].RunID != "run_selected" {
		t.Fatalf("Run scope escaped: %+v", first)
	}
	second, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_selected", AfterSeq: first.NextSeq, Limit: 2}, nil)
	if err != nil || len(second.Raw) != 2 || second.Raw[0].Available || second.Raw[1].Available || second.HasMore || second.NextSeq != 3 {
		t.Fatalf("raw ownership/miss %+v %v", second, err)
	}
	encoded, _ := json.Marshal(first)
	for _, secret := range []string{"must-not-leak", "/private/path", "foreign-secret", "raw_ref", "controller_holder"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("leaked %s", secret)
		}
	}
	// A record expiring while the Run remains visible must become an explicit
	// retention miss without mutating the journal or pruning on a read.
	mustWrite(t, s, func(tx *Tx) error {
		_, err := tx.tx.Exec(`UPDATE run_raw_records SET at_ms=? WHERE id=?`, ms(time.Now().Add(-8*24*time.Hour)), rawID)
		return err
	})
	expired, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_selected", Limit: 1}, nil)
	if err != nil || expired.Raw[0].Available {
		t.Fatalf("expired raw visible %+v %v", expired, err)
	}
	var retained int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM run_raw_records WHERE id=?`, rawID).Scan(&retained); err != nil || retained != 1 {
		t.Fatal("read pruned raw")
	}
	after, err := s.JournalHead()
	if err != nil || before != after {
		t.Fatal("inspection changed journal")
	}
	for _, args := range []RunInspectArgs{{RunID: "run_selected", AfterSeq: -1}, {RunID: "run_selected", AfterSeq: 4}, {RunID: "run_selected", Limit: 101}, {RunID: ""}} {
		if _, err := s.InspectRun(context.Background(), args, nil); !errors.Is(err, ErrInspectorCursor) {
			t.Fatalf("accepted %+v: %v", args, err)
		}
	}
	if _, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_missing"}, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestInspectorSerializedBudgetRedactionAndEmptyCollections(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutRun(Run{ID: "run_budget", SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted, Task: strings.Repeat("界", 20000) + "secret", Thinking: "private hidden reasoning", Result: RunResult{Output: strings.Repeat("\x00", 65536), OutputBytes: 65536}}); err != nil {
			return err
		}
		for range 100 {
			if _, err := tx.AppendEvent(Event{Stream: StreamRun("run_budget"), Kind: "run.provider_event", Payload: `{"kind":"secret","content_bytes":32,"reasoning":"hidden-secret"}`}); err != nil {
				return err
			}
		}
		return nil
	})
	redact := func(s string) string { return strings.ReplaceAll(s, "secret", "[redacted]") }
	out, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_budget", Limit: 100}, redact)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(out)
	if err != nil || len(data) > InspectorMaxDetailBytes {
		t.Fatalf("unbounded response %d %v", len(data), err)
	}
	if !utf8.ValidString(out.Run.Task) || !out.Run.TaskTruncated || !out.Run.OutputTruncated || out.Run.Thinking != "" || strings.Contains(string(data), "secret") {
		t.Fatalf("unsafe/truncation flags: %+v", out.Run)
	}
	if out.Artifacts == nil || out.ComputerSessions == nil || out.Raw == nil {
		t.Fatal("null collections")
	}
	end, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_budget", AfterSeq: 100}, nil)
	if err != nil || len(end.Events) != 0 || end.Events == nil || end.HasMore || end.NextSeq != 100 {
		t.Fatalf("empty last page %+v %v", end, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.InspectorRuns(ctx, RunsListArgs{}, nil); err == nil {
		t.Fatal("cancelled list returned empty success")
	}
}

func TestInspectorMetadataCapsAndGrantPreservation(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutRun(Run{ID: "run_metadata", SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted}); err != nil {
			return err
		}
		if err := tx.PutGrant(Grant{ID: "grt_inspect", Verb: VerbAgentStart, Selector: "unchanged", Scope: ScopeSession, SessionID: "ses_t", Channel: ApprovalLocalUI, CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			return err
		}
		for i := range 34 {
			id := fmt.Sprintf("cmp_meta_%02d", i)
			if err := tx.PutComputerSession(ComputerSession{ID: id, SessionID: "ses_t", RunID: "run_metadata", State: ComputerClosed, Controller: Controller{Kind: ControllerNone}}); err != nil {
				return err
			}
			if err := tx.PutArtifact(Artifact{ID: fmt.Sprintf("art_meta_%02d", i), ProducerKind: ProducedByComputerSession, ProducerID: id, Kind: "file", Reference: "/never/expose"}); err != nil {
				return err
			}
		}
		return nil
	})
	before, err := s.LiveGrants(VerbAgentStart, "unchanged", "ses_t")
	if err != nil || len(before) != 1 {
		t.Fatalf("grant fixture: %+v %v", before, err)
	}
	out, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_metadata"}, nil)
	if err != nil || len(out.Artifacts) != 32 || len(out.ComputerSessions) != 32 || !out.ArtifactsTruncated || !out.ComputerSessionsTruncated {
		t.Fatalf("metadata cap %+v %v", out, err)
	}
	if out.Artifacts[0].MIMEType != "" {
		t.Fatal("invented MIME")
	}
	after, err := s.LiveGrants(VerbAgentStart, "unchanged", "ses_t")
	if err != nil || len(after) != 1 || before[0].ID != after[0].ID {
		t.Fatal("read consumed a grant")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_metadata"}, nil); err == nil {
		t.Fatal("closed store returned empty inspect success")
	}
	if _, err := s.InspectorRuns(context.Background(), RunsListArgs{}, nil); err == nil {
		t.Fatal("closed store returned empty list success")
	}
}

func TestInspectorRedactsWholeTextBeforeDisplayBoundary(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	const secret = "BOUNDARY_SECRET_MUST_NOT_LEAK"
	text := strings.Repeat("a", 8190) + secret + strings.Repeat("z", 200)
	rawText := `{"status":"` + strings.Repeat("a", 8180) + secret + strings.Repeat("z", 200) + `"}`
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutRun(Run{ID: "run_boundary", SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted, Task: text, Result: RunResult{Output: text, OutputBytes: int64(len(text))}}); err != nil {
			return err
		}
		res, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES('run_boundary',?,?)`, ms(time.Now()), []byte(rawText))
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.AppendEvent(Event{Stream: StreamRun("run_boundary"), Kind: "run.provider_event", Payload: `{}`, RawRef: fmt.Sprintf("local:run_raw:%d", id)})
		return err
	})
	redact := func(s string) string { return strings.ReplaceAll(s, secret, "[REDACTED]") }
	out, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_boundary"}, redact)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Raw) != 1 || !out.Raw[0].Available || !out.Raw[0].Truncated || !out.Run.TaskTruncated || !out.Run.OutputTruncated {
		t.Fatalf("missing truncation flags: %+v", out)
	}
	for i, display := range []string{out.Run.Task, out.Run.Output, out.Raw[0].Text} {
		if strings.Contains(display, "BO") || strings.Contains(display, secret) {
			t.Fatal("known secret prefix escaped at display boundary")
		}
		source := text
		if i == 2 {
			source = rawText
		}
		if display != BoundRunText(redact(source), 8192) {
			t.Fatal("redaction did not precede truncation")
		}
	}
}

func TestInspectorRawWithholdsUnknownNestedAndHiddenRecords(t *testing.T) {
	for _, record := range []string{`{"message":{"content":"private native body"}}`, `{"kind":"reasoning","status":"hidden"}`, `{"type":"thinking"}`, `{"status":{"nested":"private"}}`, `{"locator":"/private/native/history"}`, `not-json`} {
		text, truncated := inspectorRawText(record, nil)
		if text != "{}" || !truncated {
			t.Fatalf("unsafe raw accepted: %s", record)
		}
	}
}

func TestInspectorKnownSecretsCannotChangeOpaqueIDs(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutRun(Run{ID: "run_secret_identity", SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted})
	})
	redact := func(s string) string { return strings.ReplaceAll(s, "secret_identity", "[redacted]") }
	if _, err := s.InspectorRuns(context.Background(), RunsListArgs{}, redact); err == nil {
		t.Fatal("secret leaked through list identity")
	}
	if _, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_secret_identity"}, redact); err == nil {
		t.Fatal("secret leaked through inspected identity")
	}
}

func TestInspectorRawRedactsDecodedEscapesFromRealStore(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	cases := []struct{ raw, secret string }{
		{`{"status":"abcd\u003cef"}`, "abcd<ef"},
		{`{"status":"前缀\u79d8\u5bc6后缀"}`, "前缀秘密后缀"},
		{`{"status":"path\\private\\token"}`, `path\private\token`},
		{`{"status":"escaped\"quote\\token"}`, "escaped\"quote\\token"},
	}
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutRun(Run{ID: "run_escaped_raw", SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted}); err != nil {
			return err
		}
		for _, tc := range cases {
			res, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES('run_escaped_raw',?,?)`, ms(time.Now()), []byte(tc.raw))
			if err != nil {
				return err
			}
			id, err := res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := tx.AppendEvent(Event{Stream: StreamRun("run_escaped_raw"), Kind: "run.provider_event", Payload: `{}`, RawRef: fmt.Sprintf("local:run_raw:%d", id)}); err != nil {
				return err
			}
		}
		return nil
	})
	redact := func(text string) string {
		for _, tc := range cases {
			text = strings.ReplaceAll(text, tc.secret, "[REDACTED]")
		}
		return text
	}
	out, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: "run_escaped_raw"}, redact)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Raw) != len(cases) {
		t.Fatalf("raw count: %d", len(out.Raw))
	}
	for _, raw := range out.Raw {
		var decoded map[string]string
		if !raw.Available || !raw.Truncated || json.Unmarshal([]byte(raw.Text), &decoded) != nil || decoded["status"] != "[REDACTED]" {
			t.Fatalf("escaped secret bypassed redaction: %+v", raw)
		}
	}
	unchanged := ` { "status" : "safe", "pid": 42 } `
	if text, changed := inspectorRawText(unchanged, redact); text != unchanged || changed {
		t.Fatal("unchanged raw formatting was not preserved")
	}
}

func TestDeleteRunsCleansRelatedRowsAndProtectsActiveRuns(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	ctx := context.Background()

	mustWrite(t, s, func(tx *Tx) error {
		runs := []Run{
			{ID: "run_done_a", SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Provider: "codex", Status: RunCompleted, CreatedAt: testNow},
			{ID: "run_fail_b", SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Provider: "codex", Status: RunFailed, CreatedAt: testNow.Add(time.Second)},
			{ID: "run_live_c", SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Provider: "codex", Status: RunRunning, CreatedAt: testNow.Add(2 * time.Second)},
		}
		for _, r := range runs {
			if err := tx.PutRun(r); err != nil {
				return err
			}
			if _, err := tx.AppendEvent(Event{Stream: StreamRun(r.ID), Source: SourceRuntime, Kind: "run.note", At: testNow, Payload: `{}`}); err != nil {
				return err
			}
			if _, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES(?,?,?)`, r.ID, ms(testNow), []byte(`{"status":"ok"}`)); err != nil {
				return err
			}
			if err := tx.PutArtifact(Artifact{ID: "art_" + r.ID, ProducerKind: ProducedByRun, ProducerID: r.ID, Kind: ArtifactReport, Reference: "mem://" + r.ID, CreatedAt: testNow}); err != nil {
				return err
			}
		}
		return nil
	})

	// Fail closed on empty request.
	if _, err := s.DeleteRuns(ctx, RunsDeleteArgs{}); !errors.Is(err, ErrInspectorCursor) {
		t.Fatalf("empty DeleteRuns err = %v, want ErrInspectorCursor", err)
	}

	// Refuses deleting an explicitly targeted running run.
	if _, err := s.DeleteRuns(ctx, RunsDeleteArgs{RunIDs: []string{"run_live_c"}}); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("active run DeleteRuns err = %v, want ErrRunConflict", err)
	}

	// Single terminal run delete removes run + events + artifacts + raw records.
	delOne, err := s.DeleteRuns(ctx, RunsDeleteArgs{RunIDs: []string{"run_done_a"}})
	if err != nil {
		t.Fatalf("DeleteRuns single: %v", err)
	}
	if delOne.DeletedCount != 1 || delOne.SkippedActiveCount != 0 || delOne.RemainingCount != 2 {
		t.Fatalf("unexpected single delete result: %+v", delOne)
	}
	var evCount, artCount, rawCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE stream = ?`, StreamRun("run_done_a")).Scan(&evCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM artifacts WHERE producer_kind = 'run' AND producer_id = ?`, "run_done_a").Scan(&artCount)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM run_raw_records WHERE run_id = ?`, "run_done_a").Scan(&rawCount)
	if evCount != 0 || artCount != 0 || rawCount != 0 {
		t.Fatalf("deleted run left orphan rows: events=%d artifacts=%d raw=%d", evCount, artCount, rawCount)
	}

	// DeleteAll removes remaining terminal runs while preserving active runs.
	delAll, err := s.DeleteRuns(ctx, RunsDeleteArgs{DeleteAll: true})
	if err != nil {
		t.Fatalf("DeleteRuns all: %v", err)
	}
	if delAll.DeletedCount != 1 || delAll.SkippedActiveCount != 1 || delAll.RemainingCount != 1 {
		t.Fatalf("unexpected delete_all result: %+v", delAll)
	}
	list, err := s.InspectorRuns(ctx, RunsListArgs{}, nil)
	if err != nil {
		t.Fatalf("InspectorRuns after delete_all: %v", err)
	}
	if len(list.Runs) != 1 || list.Runs[0].RunID != "run_live_c" {
		t.Fatalf("expected only active run_live_c to remain, got %+v", list.Runs)
	}
}

package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStorePruneHighVolumeEventsPreservesInvariantsAndCheckpointsWAL(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	base := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	// Insert:
	// - 1 grant lifecycle event on StreamSystem (MUST NEVER be pruned)
	// - 12 high-volume native_file/native_shell events on StreamSystem (prune down to 3)
	// - 1 run event on run:run_keep (MUST NEVER be pruned)
	// - 8 computer.state.reported events on StreamHost + 1 computer.state.updated (prune reported down to 2)
	var latestHostPos int64
	if err := store.Update(func(tx *Tx) error {
		if _, err := tx.AppendEvent(Event{
			Stream: StreamSystem,
			At:     base,
			Source: SourceSystem,
			Kind:   "native_file.grant.created",
		}); err != nil {
			return err
		}
		for i := 0; i < 12; i++ {
			kind := "native_file.completed"
			if i%2 == 1 {
				kind = "native_shell.completed"
			}
			if _, err := tx.AppendEvent(Event{
				Stream:  StreamSystem,
				At:      base.Add(time.Duration(i+1) * time.Second),
				Source:  SourceSystem,
				Kind:    kind,
				Payload: `{"ok":true}`,
			}); err != nil {
				return err
			}
		}
		if _, err := tx.AppendEvent(Event{
			Stream: StreamRun("run_keep"),
			At:     base.Add(20 * time.Second),
			Source: SourceRuntime,
			Kind:   "run.succeeded",
		}); err != nil {
			return err
		}
		if _, err := tx.AppendEvent(Event{
			Stream: StreamHost,
			At:     base.Add(21 * time.Second),
			Source: SourceComputer,
			Kind:   "computer.state.updated",
		}); err != nil {
			return err
		}
		for i := 0; i < 8; i++ {
			ev, err := tx.AppendEvent(Event{
				Stream:  StreamHost,
				At:      base.Add(time.Duration(22+i) * time.Second),
				Source:  SourceComputer,
				Kind:    "computer.state.reported",
				Payload: `{"seq":1}`,
			})
			if err != nil {
				return err
			}
			latestHostPos = ev.Pos
		}
		// Anchor host_state.journal_pos at latestHostPos.
		return tx.putHostState(hostStateRow{
			ArbiterInstance: "arb_test",
			Sequence:        8,
			JournalPos:      latestHostPos,
			UpdatedAt:       base.Add(30 * time.Second),
		})
	}); err != nil {
		t.Fatalf("seed events: %v", err)
	}

	headBefore, err := store.JournalHead()
	if err != nil {
		t.Fatalf("JournalHead before: %v", err)
	}
	sysHeadBefore, err := store.StreamHead(StreamSystem)
	if err != nil {
		t.Fatalf("StreamHead(system) before: %v", err)
	}
	hostHeadBefore, err := store.StreamHead(StreamHost)
	if err != nil {
		t.Fatalf("StreamHead(host) before: %v", err)
	}

	sysPruned, hostPruned, err := store.pruneHighVolumeEvents(context.Background(), 3, 2)
	if err != nil {
		t.Fatalf("pruneHighVolumeEvents: %v", err)
	}
	if sysPruned != 9 {
		t.Fatalf("sysPruned = %d, want 9 (12 - 3)", sysPruned)
	}
	if hostPruned != 6 {
		t.Fatalf("hostPruned = %d, want 6 (8 - 2)", hostPruned)
	}

	// Verify monotonic journal invariants: MAX(pos) and per-stream MAX(seq) never decrease.
	headAfter, err := store.JournalHead()
	if err != nil || headAfter != headBefore {
		t.Fatalf("JournalHead changed: before=%d after=%d err=%v", headBefore, headAfter, err)
	}
	sysHeadAfter, err := store.StreamHead(StreamSystem)
	if err != nil || sysHeadAfter != sysHeadBefore {
		t.Fatalf("StreamHead(system) changed: before=%d after=%d err=%v", sysHeadBefore, sysHeadAfter, err)
	}
	hostHeadAfter, err := store.StreamHead(StreamHost)
	if err != nil || hostHeadAfter != hostHeadBefore {
		t.Fatalf("StreamHead(host) changed: before=%d after=%d err=%v", hostHeadBefore, hostHeadAfter, err)
	}

	// Verify grant, run, updated, and host_state.journal_pos rows survived.
	for _, tc := range []struct {
		query string
		want  int
	}{
		{`SELECT COUNT(*) FROM events WHERE kind = 'native_file.grant.created'`, 1},
		{`SELECT COUNT(*) FROM events WHERE stream = 'run:run_keep'`, 1},
		{`SELECT COUNT(*) FROM events WHERE kind = 'computer.state.updated'`, 1},
		{`SELECT COUNT(*) FROM events WHERE pos = ?`, 1},
		{`SELECT COUNT(*) FROM events WHERE stream = 'system' AND kind IN ('native_file.completed','native_shell.completed')`, 3},
		{`SELECT COUNT(*) FROM events WHERE stream = 'host' AND kind = 'computer.state.reported'`, 2},
	} {
		var got int
		var qerr error
		if tc.query == `SELECT COUNT(*) FROM events WHERE pos = ?` {
			qerr = store.db.QueryRow(tc.query, latestHostPos).Scan(&got)
		} else {
			qerr = store.db.QueryRow(tc.query).Scan(&got)
		}
		if qerr != nil || got != tc.want {
			t.Fatalf("query %q: got=%d want=%d err=%v", tc.query, got, tc.want, qerr)
		}
	}

	// Verify CheckpointWAL succeeds and truncates -wal to 0 bytes.
	walRes, err := store.CheckpointWAL(context.Background())
	if err != nil {
		t.Fatalf("CheckpointWAL: %v", err)
	}
	if walRes.Busy != 0 {
		t.Fatalf("expected unbusy checkpoint, got %+v", walRes)
	}
	if info, err := os.Stat(dbPath + "-wal"); err == nil && info.Size() != 0 {
		t.Fatalf("expected truncated wal (0 bytes), got %d bytes", info.Size())
	}
}

func TestMaintainCompactsOldToolCallsReclaimsPagesAndPrunesBackups(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "runtime.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	largeBody := strings.Repeat("x", 4096)
	largeArgs := `{"payload":"` + strings.Repeat("a", 3000) + `"}`
	for i := range 8 {
		if _, err := store.RecordToolCall(context.Background(), ToolCallRecord{
			At:              time.Now().UTC().Add(time.Duration(i) * time.Second),
			CallerClass:     string(CallerRemoteAI),
			ClientName:      "Gemini Web",
			ToolName:        "read_batch",
			TargetSummary:   "test.go",
			ArgsJSON:        largeArgs,
			ResultSummary:   largeBody,
			Status:          ToolCallOK,
			DurationMS:      15,
			ArgsBytes:       int64(len(largeArgs)),
			ResultBytes:     int64(len(largeBody)),
			EstArgsTokens:   800,
			EstResultTokens: 1200,
		}); err != nil {
			t.Fatalf("record tool call %d: %v", i, err)
		}
	}

	// Compact keeping newest 3 rows intact.
	compacted, err := store.compactOldToolCalls(context.Background(), 3, 256, 100)
	if err != nil {
		t.Fatalf("compactOldToolCalls: %v", err)
	}
	if compacted != 5 {
		t.Fatalf("compacted = %d, want 5", compacted)
	}

	// Oldest row should be compacted, newest row intact, and numeric telemetry preserved.
	var oldResLen, oldResBytes, oldTok int64
	var oldTrunc int
	if err := store.db.QueryRow(`SELECT length(result_summary), result_bytes, est_result_tokens, result_truncated FROM mcp_tool_calls ORDER BY id ASC LIMIT 1`).Scan(&oldResLen, &oldResBytes, &oldTok, &oldTrunc); err != nil {
		t.Fatalf("query oldest: %v", err)
	}
	if oldResLen >= 512 || oldTrunc != 1 || oldResBytes != int64(len(largeBody)) || oldTok != 1200 {
		t.Fatalf("oldest row unexpected: len=%d trunc=%d bytes=%d tok=%d", oldResLen, oldTrunc, oldResBytes, oldTok)
	}

	var newResLen int64
	if err := store.db.QueryRow(`SELECT length(result_summary) FROM mcp_tool_calls ORDER BY id DESC LIMIT 1`).Scan(&newResLen); err != nil {
		t.Fatalf("query newest: %v", err)
	}
	if newResLen != int64(len(largeBody)) {
		t.Fatalf("newest row should remain full: len=%d want=%d", newResLen, len(largeBody))
	}

	// Verify auto_vacuum is INCREMENTAL on newly created stores and Maintain prunes stale backups.
	var autoVac int
	if err := store.db.QueryRow(`PRAGMA auto_vacuum`).Scan(&autoVac); err != nil || autoVac != 2 {
		t.Fatalf("PRAGMA auto_vacuum = %d (err=%v), want 2 (INCREMENTAL)", autoVac, err)
	}
	base := filepath.Base(dbPath)
	oldBackup := filepath.Join(dir, base+".backup-v13-20261215T014400.000000000Z")
	newBackup := filepath.Join(dir, base+".backup-v14-20261217T035221.000000000Z")
	_ = os.WriteFile(oldBackup, []byte("old"), 0o600)
	_ = os.WriteFile(newBackup, []byte("new"), 0o600)

	rep, err := store.Maintain(context.Background())
	if err != nil {
		t.Fatalf("Maintain: %v", err)
	}
	if rep.PrunedBackups != 1 {
		t.Fatalf("PrunedBackups = %d, want 1", rep.PrunedBackups)
	}
	if _, err := os.Stat(oldBackup); !os.IsNotExist(err) {
		t.Fatalf("expected older backup pruned")
	}
	if _, err := os.Stat(newBackup); err != nil {
		t.Fatalf("expected newest backup retained: %v", err)
	}
}

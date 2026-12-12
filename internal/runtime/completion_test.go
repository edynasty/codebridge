package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func completionFinish(t *testing.T, s *Store, id string, status RunStatus, project string) Run {
	t.Helper()
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutRun(Run{ID: id, SessionID: "ses_t", ProjectID: project, Kind: RunAgent,
			Status: RunRunning, CreatedAt: testNow, StartedAt: testNow,
			Task: "private-task", Root: "/private/root", AuthorityDescriptor: "private-authority"})
	})
	run, err := s.FinishRun(id, status, RunResult{Output: "private-output", OutputBytes: 14}, "private-category", testNow.Add(time.Second), false)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func completionRead(t *testing.T, s *Store, in CompletionEventsArgs) CompletionEventsDetail {
	t.Helper()
	out, err := s.CompletionEvents(context.Background(), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCompletionEventsBootstrapPagingAndTerminalLifecycle(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	completionFinish(t, s, "run_history", RunCompleted, "prj_t")
	baseline := completionRead(t, s, CompletionEventsArgs{})
	identity, err := s.StoreInstallID()
	if err != nil || baseline.StoreID != identity || baseline.HeadPos == 0 || baseline.NextPos != baseline.HeadPos || baseline.HasMore || len(baseline.Events) != 0 {
		t.Fatalf("bootstrap replayed history or replaced identity: %+v, %v", baseline, err)
	}
	var want []string
	for i, status := range []RunStatus{RunCompleted, RunFailed, RunCancelled, RunTimeout, RunInterrupted} {
		id := fmt.Sprintf("run_terminal_%d", i)
		project := "prj_t"
		if i == 0 {
			project = "" // ProjectID is legitimately optional in the existing store.
		}
		run := completionFinish(t, s, id, status, project)
		want = append(want, StreamRun(id)+fmt.Sprintf(":%d", run.LastSeq))
		appendEvents(t, s, StreamSystem, 2)
	}
	pos := baseline.NextPos
	var got []string
	for {
		page := completionRead(t, s, CompletionEventsArgs{StoreID: identity, AfterPos: &pos, Limit: 1})
		if page.RuntimeViewVersion != 1 || page.NextPos <= pos || page.NextPos > page.HeadPos || page.ServerTime.IsZero() || len(page.Events) > 1 {
			t.Fatalf("invalid page: %+v", page)
		}
		for _, ev := range page.Events {
			if ev.Pos <= pos || ev.Pos > page.NextPos || ev.SessionID != "ses_t" || !RunStatus(ev.Status).Terminal() || !ev.At.Equal(testNow.Add(time.Second)) {
				t.Fatalf("invalid terminal metadata: %+v", ev)
			}
			got = append(got, ev.NotificationID)
		}
		pos = page.NextPos
		if !page.HasMore {
			break
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lost or duplicated completion: %v, want %v", got, want)
	}
	idle := completionRead(t, s, CompletionEventsArgs{StoreID: identity, AfterPos: &pos})
	if idle.HasMore || idle.NextPos != pos || len(idle.Events) != 0 {
		t.Fatalf("idle cursor changed: %+v", idle)
	}
}

func TestCompletionEventsBoundsAllScannedRowsAndNeverMutates(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	baseline := completionRead(t, s, CompletionEventsArgs{})
	foreignStream := "foreign:" + strings.Repeat("x", 4096)
	mustWrite(t, s, func(tx *Tx) error {
		for range completionScanRows + 1 {
			if _, err := tx.AppendEvent(Event{Stream: foreignStream, Kind: "run.completed", Payload: "private-token private-task private-output"}); err != nil {
				return err
			}
		}
		return nil
	})
	completionFinish(t, s, "run_after_foreign", RunCompleted, "prj_t")
	statsBefore, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	var changesBefore int64
	if err := s.db.QueryRow(`SELECT total_changes()`).Scan(&changesBefore); err != nil {
		t.Fatal(err)
	}
	first := completionRead(t, s, CompletionEventsArgs{StoreID: baseline.StoreID, AfterPos: &baseline.NextPos})
	if len(first.Events) != 0 || !first.HasMore || first.NextPos != completionScanRows || first.HeadPos != completionScanRows+2 {
		t.Fatalf("scan was unbounded or did not progress: %+v", first)
	}
	second := completionRead(t, s, CompletionEventsArgs{StoreID: baseline.StoreID, AfterPos: &first.NextPos})
	if second.HasMore || second.NextPos != first.HeadPos || len(second.Events) != 1 || second.Events[0].RunID != "run_after_foreign" {
		t.Fatalf("terminal after foreign rows lost: %+v", second)
	}
	raw, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-token", "private-task", "private-output", "private-category", "private-authority", "/private/root", "payload", "raw_ref", "provider", "task", "output"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("completion leaked %q", secret)
		}
	}
	var changesAfter int64
	if err := s.db.QueryRow(`SELECT total_changes()`).Scan(&changesAfter); err != nil || changesAfter != changesBefore {
		t.Fatalf("read mutated store: %d -> %d, %v", changesBefore, changesAfter, err)
	}
	statsAfter, err := s.Stats()
	if err != nil || statsAfter != statsBefore {
		t.Fatalf("completion changed durable state: %+v -> %+v, %v", statsBefore, statsAfter, err)
	}
}

func TestCompletionEventsRejectsForgedAndNonRunMetadata(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	cases := []struct {
		name string
		edit func(*Run, *Event)
	}{
		{"nonrun", func(_ *Run, e *Event) { e.Stream = StreamSystem }},
		{"unknown", func(_ *Run, e *Event) { e.Stream = StreamRun("run_missing") }},
		{"source", func(_ *Run, e *Event) { e.Source = SourceAgent }},
		{"session", func(_ *Run, e *Event) { e.SessionID = "ses_other" }},
		{"project", func(_ *Run, e *Event) { e.ProjectID = "prj_other" }},
		{"kind", func(_ *Run, e *Event) { e.Kind = "run.failed" }},
		{"timestamp", func(_ *Run, e *Event) { e.At = testNow.Add(time.Hour) }},
		{"unfinished", func(r *Run, _ *Event) { r.FinishedAt = time.Time{} }},
		{"nonsafe", func(r *Run, e *Event) { r.ID = "run_/private/token"; e.Stream = StreamRun(r.ID) }},
		{"oversize", func(r *Run, e *Event) { r.ID = "run_" + strings.Repeat("x", 257); e.Stream = StreamRun(r.ID) }},
		{"status", func(r *Run, _ *Event) { r.Status = RunFailed }},
		{"active", func(r *Run, _ *Event) { r.Status = RunRunning }},
	}
	mustWrite(t, s, func(tx *Tx) error {
		for _, tc := range cases {
			r := Run{ID: "run_forged_" + tc.name, SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Status: RunCompleted, FinishedAt: testNow}
			e := Event{Stream: StreamRun(r.ID), SessionID: r.SessionID, ProjectID: r.ProjectID, Source: SourceRuntime, Kind: "run.completed", At: testNow, Payload: "private-token"}
			tc.edit(&r, &e)
			if err := tx.PutRun(r); err != nil {
				return err
			}
			if _, err := tx.AppendEvent(e); err != nil {
				return err
			}
		}
		// The first exact terminal lifecycle claim remains canonical even after
		// duplicate terminal claims or non-lifecycle events advance the stream.
		if err := tx.PutRun(Run{ID: "run_duplicate", SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted, FinishedAt: testNow}); err != nil {
			return err
		}
		for range 2 {
			if _, err := tx.AppendEvent(Event{Stream: StreamRun("run_duplicate"), SessionID: "ses_t", Kind: "run.completed", At: testNow}); err != nil {
				return err
			}
		}
		return nil
	})
	identity, _ := s.StoreInstallID()
	pos := int64(0)
	out := completionRead(t, s, CompletionEventsArgs{StoreID: identity, AfterPos: &pos})
	if len(out.Events) != 1 || out.Events[0].NotificationID != "run:run_duplicate:1" || out.HasMore || out.NextPos != out.HeadPos {
		t.Fatalf("forged/nonRun terminal metadata escaped: %+v", out)
	}
	redacted, err := s.CompletionEvents(context.Background(), CompletionEventsArgs{StoreID: identity, AfterPos: &pos}, func(text string) string { return strings.ReplaceAll(text, "run_duplicate", "[redacted]") })
	if err != nil || len(redacted.Events) != 0 || redacted.NextPos != out.NextPos {
		t.Fatalf("secret identity was exposed or stalled scanning: %+v, %v", redacted, err)
	}
}

func TestCompletionEventsIdentityCursorAndReadFailuresAreExplicit(t *testing.T) {
	s := openTemp(t)
	other := openTemp(t)
	identity, _ := s.StoreInstallID()
	otherIdentity, _ := other.StoreInstallID()
	zero, negative, future := int64(0), int64(-1), int64(1)
	for _, tc := range []struct {
		in   CompletionEventsArgs
		want error
	}{
		{CompletionEventsArgs{AfterPos: &zero}, ErrCompletionStore},
		{CompletionEventsArgs{StoreID: otherIdentity, AfterPos: &zero}, ErrCompletionStore},
		{CompletionEventsArgs{StoreID: otherIdentity}, ErrCompletionStore},
		{CompletionEventsArgs{StoreID: identity, AfterPos: &negative}, ErrCompletionCursor},
		{CompletionEventsArgs{StoreID: identity, AfterPos: &future}, ErrCompletionCursor},
		{CompletionEventsArgs{Limit: -1}, ErrCompletionCursor},
		{CompletionEventsArgs{Limit: 201}, ErrCompletionCursor},
	} {
		out, err := s.CompletionEvents(context.Background(), tc.in, nil)
		if !errors.Is(err, tc.want) || out.StoreID != "" || out.Events != nil {
			t.Fatalf("unsafe refusal: %+v, %v; want %v", out, err, tc.want)
		}
	}
	// A changed install identity refuses the old cursor even at the same head.
	if _, err := s.db.Exec(`UPDATE store_meta SET value=? WHERE key='install_id'`, otherIdentity); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompletionEvents(context.Background(), CompletionEventsArgs{StoreID: identity, AfterPos: &zero}, nil); !errors.Is(err, ErrCompletionStore) {
		t.Fatalf("identity reset accepted old cursor: %v", err)
	}
	if _, err := s.db.Exec(`DELETE FROM store_meta WHERE key='install_id'`); err != nil {
		t.Fatal(err)
	}
	if out, err := s.CompletionEvents(context.Background(), CompletionEventsArgs{}, nil); !errors.Is(err, ErrCompletionRead) || out.StoreID != "" {
		t.Fatalf("missing identity became empty success: %+v %v", out, err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if out, err := other.CompletionEvents(context.Background(), CompletionEventsArgs{}, nil); !errors.Is(err, ErrCompletionRead) || out.Events != nil {
		t.Fatalf("closed store became empty success: %+v %v", out, err)
	}
}

func TestCompletionEventsDefaultLimitDoesNotLoseBurstTail(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		for i := range CompletionMaxEvents + 1 {
			id := fmt.Sprintf("run_burst_%03d", i)
			if err := tx.PutRun(Run{ID: id, SessionID: "ses_t", Kind: RunAgent, Status: RunCompleted, FinishedAt: testNow}); err != nil {
				return err
			}
			if _, err := tx.AppendEvent(Event{Stream: StreamRun(id), SessionID: "ses_t", Kind: "run.completed", At: testNow}); err != nil {
				return err
			}
		}
		return nil
	})
	identity, _ := s.StoreInstallID()
	pos := int64(0)
	first := completionRead(t, s, CompletionEventsArgs{StoreID: identity, AfterPos: &pos})
	if len(first.Events) != CompletionMaxEvents || !first.HasMore || first.NextPos != CompletionMaxEvents {
		t.Fatalf("default page cap failed: %+v", first)
	}
	second := completionRead(t, s, CompletionEventsArgs{StoreID: identity, AfterPos: &first.NextPos})
	if len(second.Events) != 1 || second.HasMore || second.NextPos != second.HeadPos || second.Events[0].RunID != "run_burst_200" || second.Events[0].Pos <= first.Events[len(first.Events)-1].Pos {
		t.Fatalf("burst tail lost or duplicated: %+v", second)
	}
}

func TestCompletionEventsPropagatesTransientBusyWithoutLeakingDetails(t *testing.T) {
	s := openTemp(t)
	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	out, err := s.CompletionEvents(expiredCtx, CompletionEventsArgs{}, nil)
	if !errors.Is(err, ErrCompletionRead) || !errors.Is(err, ErrCompletionBusy) || out.StoreID != "" {
		t.Fatalf("deadline read must wrap ErrCompletionRead + ErrCompletionBusy: out=%+v err=%v", out, err)
	}

	busyErr := completionReadErr(context.Background(), errors.New("SQLITE_BUSY: database is locked (/private/secret/runtime.db)"))
	if !errors.Is(busyErr, ErrCompletionRead) || !errors.Is(busyErr, ErrCompletionBusy) {
		t.Fatalf("SQLITE_BUSY must wrap ErrCompletionRead + ErrCompletionBusy: %v", busyErr)
	}
	if strings.Contains(busyErr.Error(), "private") || strings.Contains(busyErr.Error(), "runtime.db") {
		t.Fatalf("busy error leaked private path: %v", busyErr)
	}

	other := openTemp(t)
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.CompletionEvents(context.Background(), CompletionEventsArgs{}, nil); !errors.Is(err, ErrCompletionRead) || errors.Is(err, ErrCompletionBusy) {
		t.Fatalf("closed store must fail with non-busy ErrCompletionRead: %v", err)
	}
}

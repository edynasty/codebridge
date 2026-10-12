package runengine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

type testProvider struct {
	start func(context.Context, agentport.StartSpec) (agentport.Execution, error)
}

func (p testProvider) Describe() agentport.Description {
	return agentport.Description{ID: "test", Capabilities: agentport.Capabilities{Resume: true, Cancel: true, LiveEvents: true}, Autonomy: []agentport.AutonomyMode{{Name: "workspace-write"}}}
}
func (p testProvider) Health(context.Context) agentport.Health { return agentport.Health{Status: "ok"} }
func (p testProvider) Start(ctx context.Context, s agentport.StartSpec) (agentport.Execution, error) {
	return p.start(ctx, s)
}

type testExecution struct {
	events  chan agentport.Event
	release chan struct{}
	stopped chan struct{}
	reap    chan struct{}
	once    sync.Once
	cancels atomic.Int32
	output  string
}

func newExecution(native string) *testExecution {
	e := &testExecution{events: make(chan agentport.Event, 8), release: make(chan struct{}), stopped: make(chan struct{}), output: "done"}
	if native != "" {
		e.events <- agentport.Event{Kind: "runtime", Session: &agentport.SessionRef{NativeID: native, Locator: "local-only/native"}}
	}
	return e
}
func (e *testExecution) Events() <-chan agentport.Event     { return e.events }
func (e *testExecution) Process() agentport.ProcessIdentity { return agentport.ProcessIdentity{} }
func (e *testExecution) Cancel() error {
	e.cancels.Add(1)
	e.once.Do(func() { close(e.stopped) })
	return nil
}
func (e *testExecution) Wait() (agentport.Outcome, error) {
	select {
	case <-e.release:
	case <-e.stopped:
	}
	if e.reap != nil {
		<-e.reap
	}
	close(e.events)
	return agentport.Outcome{Status: "completed", Output: e.output}, nil
}

type testLaunch struct {
	spec      agentport.StartSpec
	execution *testExecution
}

func setup(t *testing.T, p agentport.Provider, max int) (*Manager, *runtime.Store, StartSpec) {
	t.Helper()
	dir := t.TempDir()
	s, err := runtime.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_test", Roots: []runtime.ProjectRoot{{Path: dir, Writable: true}}}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: "ses_test", ProjectID: "prj_test", Status: runtime.SessionOpen, CallerClass: runtime.CallerLocalUI})
	}); err != nil {
		t.Fatal(err)
	}
	m, err := New(Config{Store: s, Providers: map[string]agentport.Provider{"test": p}, MaxConcurrent: max})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(); _ = s.Close() })
	return m, s, StartSpec{SessionID: "ses_test", ProjectID: "prj_test", Root: dir, Provider: "test", Task: "perform work", Autonomy: "workspace-write"}
}
func awaitLaunch(t *testing.T, ch <-chan testLaunch) testLaunch {
	t.Helper()
	select {
	case launch := <-ch:
		return launch
	case <-time.After(3 * time.Second):
		t.Fatal("provider did not launch")
		return testLaunch{}
	}
}
func awaitRun(t *testing.T, m *Manager, id string) runtime.Run {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := m.Wait(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func eventually(t *testing.T, fn func() bool) {
	t.Helper()
	until := time.Now().Add(3 * time.Second)
	for !fn() {
		if time.Now().After(until) {
			t.Fatal("condition did not become true")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRequestDisconnectQueuedCancelAndDurableAcknowledgment(t *testing.T) {
	launches := make(chan testLaunch, 8)
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		launches <- testLaunch{s, e}
		return e, nil
	}}
	m, s, spec := setup(t, p, 1)
	ctx, disconnect := context.WithCancel(context.Background())
	first, err := m.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	running := awaitLaunch(t, launches)
	disconnect()
	queued, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Cancel(queued.ID); err != nil {
		t.Fatal(err)
	}
	canceled := awaitRun(t, m, queued.ID)
	if canceled.Status != runtime.RunCancelled || canceled.CancelRequestedAt.IsZero() {
		t.Fatalf("queued cancel: %+v", canceled)
	}
	select {
	case <-launches:
		t.Fatal("queued canceled work launched")
	default:
	}
	if running.execution.cancels.Load() != 0 {
		t.Fatal("request disconnect canceled daemon-owned execution")
	}
	running.execution.reap = make(chan struct{})
	ack := make(chan error, 1)
	go func() { ack <- m.Cancel(first.ID) }()
	eventually(t, func() bool { return running.execution.cancels.Load() > 0 })
	select {
	case <-ack:
		t.Fatal("cancel acknowledged before process reaped")
	default:
	}
	close(running.execution.reap)
	if err := <-ack; err != nil {
		t.Fatal(err)
	}
	before, err := s.EventsForStream(runtime.StreamRun(first.ID), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Cancel(first.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := s.EventsForStream(runtime.StreamRun(first.ID), 0, 100)
	if len(before) != len(after) {
		t.Fatal("repeated cancel appended lifecycle events")
	}
	r, err := s.GetRun(first.ID)
	if err != nil || r.Status != runtime.RunCancelled || r.FinishedAt.IsZero() {
		t.Fatalf("ack was not durable: %+v %v", r, err)
	}
}

func TestNativeContinuationHasExactlyOneConcurrentOwner(t *testing.T) {
	launches := make(chan testLaunch, 32)
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("native-one")
		launches <- testLaunch{s, e}
		return e, nil
	}}
	m, s, spec := setup(t, p, 4)
	initial, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	launch := awaitLaunch(t, launches)
	close(launch.execution.release)
	initial = awaitRun(t, m, initial.ID)
	if initial.ProviderSessionID == "" {
		t.Fatal("native binding was lost at terminal transition")
	}
	const contenders = 20
	var wg sync.WaitGroup
	wins := make(chan runtime.Run, contenders)
	errs := make(chan error, contenders)
	for range contenders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			next := spec
			next.ContinuesRunID = initial.ID
			r, err := m.Start(context.Background(), next)
			if err == nil {
				wins <- r
			} else {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(wins)
	close(errs)
	if len(wins) != 1 || len(errs) != contenders-1 {
		t.Fatalf("ownership: winners=%d errors=%d", len(wins), len(errs))
	}
	winner := <-wins
	if winner.ID == initial.ID || winner.ContinuesRunID != initial.ID || winner.ProviderSessionID != initial.ProviderSessionID {
		t.Fatalf("not a new native continuation: %+v", winner)
	}
	resumed := awaitLaunch(t, launches)
	if resumed.spec.Session == nil || resumed.spec.Session.NativeID != "native-one" {
		t.Fatalf("resume input: %+v", resumed.spec)
	}
	for err := range errs {
		if !errors.Is(err, runtime.ErrRunConflict) {
			t.Fatalf("unexpected rejection: %v", err)
		}
	}
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutSession(runtime.Session{ID: "ses_other", ProjectID: spec.ProjectID, Status: runtime.SessionOpen, CallerClass: runtime.CallerLocalUI})
	}); err != nil {
		t.Fatal(err)
	}
	foreign := spec
	foreign.SessionID = "ses_other"
	foreign.ContinuesRunID = initial.ID
	if _, err := m.Start(context.Background(), foreign); !errors.Is(err, runtime.ErrRunConflict) {
		t.Fatalf("foreign continuation accepted: %v", err)
	}
	if err := m.Cancel(winner.ID); err != nil {
		t.Fatal(err)
	}
}

func TestNativeBindingConflictStopsOnlyConflictingExecution(t *testing.T) {
	launches := make(chan testLaunch, 8)
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("same-native")
		e.output = "foreign-conversation-private-content"
		launches <- testLaunch{s, e}
		return e, nil
	}}
	m, s, spec := setup(t, p, 2)
	first, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	one := awaitLaunch(t, launches)
	eventually(t, func() bool { r, _ := s.GetRun(first.ID); return r != nil && r.ProviderSessionID != "" })
	second, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	two := awaitLaunch(t, launches)
	final := awaitRun(t, m, second.ID)
	if final.Status != runtime.RunFailed || final.ErrorCategory != "native_binding_conflict" || two.execution.cancels.Load() == 0 {
		t.Fatalf("conflict: %+v", final)
	}
	if final.Result.Output != "" || final.Result.OutputBytes != 0 {
		t.Fatal("rejected native conversation output became readable under conflicting Run")
	}
	current, _ := s.GetRun(first.ID)
	if current.Status != runtime.RunRunning || one.execution.cancels.Load() != 0 {
		t.Fatal("conflicting bind disposed the legitimate owner")
	}
	if err := m.Cancel(first.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDeadlineStopsProviderAndPersistsTimeout(t *testing.T) {
	launches := make(chan testLaunch, 1)
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		launches <- testLaunch{s, e}
		return e, nil
	}}
	m, s, spec := setup(t, p, 1)
	spec.Deadline = time.Now().Add(100 * time.Millisecond)
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	launch := awaitLaunch(t, launches)
	final := awaitRun(t, m, r.ID)
	if final.Status != runtime.RunTimeout || launch.execution.cancels.Load() == 0 || final.Deadline.IsZero() {
		t.Fatalf("timeout did not stop execution: %+v", final)
	}
	reopened, err := runtime.Open(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, err := reopened.GetRun(r.ID)
	if err != nil || persisted.Status != runtime.RunTimeout || persisted.Result.Output != "done" {
		t.Fatalf("timeout not durable: %+v %v", persisted, err)
	}
}

func TestIdempotencyBoundedResultsAndPrivateJournal(t *testing.T) {
	var starts atomic.Int32
	p := testProvider{start: func(_ context.Context, _ agentport.StartSpec) (agentport.Execution, error) {
		starts.Add(1)
		e := newExecution("private-native")
		e.output = strings.Repeat("x", runtime.MaxRunOutputBytes+100)
		e.events <- agentport.Event{Kind: "message", Text: "secret content", Raw: json.RawMessage(`{"secret":"raw-local"}`)}
		e.events <- agentport.Event{Kind: "runtime", Raw: json.RawMessage(`{"session_id":"private-native","status":"known-secret"}`)}
		e.events <- agentport.Event{Kind: "thinking", Text: "hidden chain of thought", Raw: json.RawMessage(`{"reasoning":"local"}`)}
		close(e.release)
		return e, nil
	}}
	m, s, spec := setup(t, p, 2)
	spec.IdempotencyKey = "retry-one"
	if err := m.SetRedact(func(s string) string { return strings.ReplaceAll(s, "known-secret", "[REDACTED]") }); err != nil {
		t.Fatal(err)
	}
	first, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	final := awaitRun(t, m, first.ID)
	retry, err := m.Start(context.Background(), spec)
	if err != nil || retry.ID != first.ID || starts.Load() != 1 {
		t.Fatalf("idempotency: %+v %v starts=%d", retry, err, starts.Load())
	}
	changed := spec
	changed.Task = "different task"
	if _, err := m.Start(context.Background(), changed); !errors.Is(err, runtime.ErrIdempotencyConflict) {
		t.Fatalf("changed retry accepted: %v", err)
	}
	if !final.Result.Truncated || len(final.Result.Output) != runtime.MaxRunOutputBytes || final.Result.OutputBytes != runtime.MaxRunOutputBytes+100 {
		t.Fatalf("output bound: %+v", final.Result)
	}
	events, err := s.EventsForStream(runtime.StreamRun(first.ID), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var rawID int64
	for i, event := range events {
		if event.Seq != int64(i+1) {
			t.Fatal("journal is not contiguous")
		}
		if strings.Contains(event.Payload, "secret") || strings.Contains(event.Payload, "thinking") || strings.Contains(event.Payload, "raw-local") || strings.Contains(event.Payload, "native") || strings.Contains(event.Payload, "xxxxx") {
			t.Fatalf("private content in journal: %s", event.Payload)
		}
		if event.RawRef != "" {
			rawID = 1
		}
	}
	if rawID == 0 {
		t.Fatal("local raw reference not retained")
	}
	if raw, err := s.ReadRunRaw(1); err != nil || strings.Contains(string(raw), "known-secret") || strings.Contains(string(raw), "raw-local") || !strings.Contains(string(raw), "[REDACTED]") {
		t.Fatalf("sanitized local metadata missing: %s %v", raw, err)
	}
	if _, err := s.ReadRunRaw(2); !errors.Is(err, runtime.ErrNotFound) {
		t.Fatalf("hidden/content raw persisted: %v", err)
	}
	page, err := s.EventsForStream(runtime.StreamRun(first.ID), 2, 2)
	if err != nil || len(page) != 2 || page[0].Seq != 3 {
		t.Fatalf("cursor replay: %+v %v", page, err)
	}
}

func TestProviderPanicReleasesConcurrencySlot(t *testing.T) {
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		if s.Task == "panic" {
			panic("provider bug")
		}
		e := newExecution("")
		close(e.release)
		return e, nil
	}}
	m, _, spec := setup(t, p, 1)
	spec.Task = "panic"
	one, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if final := awaitRun(t, m, one.ID); final.Status != runtime.RunFailed {
		t.Fatalf("panic result: %+v", final)
	}
	spec.Task = "next"
	two, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if final := awaitRun(t, m, two.ID); final.Status != runtime.RunCompleted {
		t.Fatalf("slot leaked: %+v", final)
	}
}

func TestShutdownInterruptsQueuedAndRunningWithoutClosingSharedStore(t *testing.T) {
	launches := make(chan testLaunch, 2)
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		launches <- testLaunch{s, e}
		return e, nil
	}}
	m, s, spec := setup(t, p, 1)
	one, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	awaitLaunch(t, launches)
	two, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{one.ID, two.ID} {
		r, err := s.GetRun(id)
		if err != nil || r.Status != runtime.RunInterrupted {
			t.Fatalf("shutdown: %+v %v", r, err)
		}
	}
	if err := s.Ping(context.Background()); err != nil {
		t.Fatal("manager closed shared database")
	}
}

func TestPrepareAuthorityPersistsWithoutEphemeralTokenAndCleansPanic(t *testing.T) {
	var cleaned atomic.Int32
	p := testProvider{start: func(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
		if len(s.Environment) != 1 || s.Environment[0] != "TOKEN=ephemeral" {
			t.Fatal("missing prepared environment")
		}
		panic("launch failed")
	}}
	m, s, spec := setup(t, p, 1)
	if err := m.SetPrepareExecution(func(r runtime.Run, out *agentport.StartSpec) (func(), error) {
		if r.Status != runtime.RunRunning || r.AuthorityDescriptor != `{"site":"https://allowed.test"}` {
			t.Fatal("authority was not durable before preparation")
		}
		out.Environment = []string{"TOKEN=ephemeral"}
		return func() { cleaned.Add(1) }, nil
	}); err != nil {
		t.Fatal(err)
	}
	spec.Role = "browser_executor"
	spec.AuthorityDescriptor = `{"site":"https://allowed.test"}`
	spec.IdempotencyKey = "authority"
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	final := awaitRun(t, m, r.ID)
	if final.Status != runtime.RunFailed || cleaned.Load() != 1 || final.AuthorityDescriptor != spec.AuthorityDescriptor {
		t.Fatalf("authority lifecycle: %+v clean=%d", final, cleaned.Load())
	}
	if err := m.SetPrepareExecution(nil); err == nil {
		t.Fatal("authority hook changed after admission")
	}
	existing, err := m.Lookup(spec.SessionID, spec.IdempotencyKey)
	if err != nil {
		t.Fatal(err)
	}
	changed := spec
	changed.AuthorityDescriptor = `{"site":"https://wider.test"}`
	if err := m.ValidateReplay(changed, existing); !errors.Is(err, runtime.ErrIdempotencyConflict) {
		t.Fatalf("authority widening replay: %v", err)
	}
	events, _ := s.EventsForStream(runtime.StreamRun(r.ID), 0, 100)
	for _, event := range events {
		if strings.Contains(event.Payload, "ephemeral") || strings.Contains(event.Payload, "allowed.test") {
			t.Fatal("authority/token leaked to journal")
		}
	}
}

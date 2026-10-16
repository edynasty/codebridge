package runengine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

const delegateGrantID = "grt_delegate_lifecycle"
const delegateProfileID = "bpr_00000000000000000000000000000001"
const delegateSite = "https://example.com:443"
const delegateSelector = `{"v":1,"profile_id":"bpr_00000000000000000000000000000001","site":"https://example.com:443"}`

type delegateTestProvider struct{ testProvider }

func (p delegateTestProvider) Describe() agentport.Description {
	d := p.testProvider.Describe()
	d.Autonomy = append(d.Autonomy, agentport.AutonomyMode{Name: "browser-only"})
	return d
}

func delegateSpec(t *testing.T, s *runtime.Store, spec StartSpec, wall time.Duration) StartSpec {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	spec.Deadline = now.Add(wall).Truncate(time.Millisecond)
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutGrant(runtime.Grant{ID: delegateGrantID, Verb: runtime.VerbBrowserBrowse, Selector: delegateSelector,
			Scope: runtime.ScopeSession, SessionID: spec.SessionID, ProjectID: spec.ProjectID, Channel: runtime.ApprovalLocalUI, CreatedAt: now, ExpiresAt: spec.Deadline})
	}); err != nil {
		t.Fatal(err)
	}
	spec.Root, spec.Role, spec.Autonomy = "", "browser_executor", "browser-only"
	spec.Model, spec.Thinking = "test-model", "off"
	spec.TimeoutSeconds = 2
	authority := runtime.DelegateAuthority{V: 2, BrowserSessionID: "bws_00000000000000000000000000000001", ProfileID: delegateProfileID,
		Site: delegateSite, Selector: delegateSelector, Provider: spec.Provider, Model: spec.Model, Thinking: spec.Thinking,
		BindingRevision: strings.Repeat("a", 64), MaxTaskBytes: 4096, MaxWallSeconds: 2, AdmittedAt: now, Deadline: spec.Deadline,
		Grants: []runtime.DelegateGrant{{ID: delegateGrantID, Verb: runtime.VerbBrowserBrowse, Selector: delegateSelector,
			Scope: runtime.ScopeSession, SessionID: spec.SessionID, ProjectID: spec.ProjectID, ExpiresAt: spec.Deadline}}}
	var err error
	spec.AuthorityDescriptor, err = runtime.EncodeDelegateAuthority(authority)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func assertNoLaunch(t *testing.T, launches <-chan testLaunch) {
	t.Helper()
	select {
	case launch := <-launches:
		t.Fatalf("unexpected provider launch for %s", launch.spec.RunID)
	default:
	}
}

func TestDelegateValidationRejectsLegacyUnknownAndMismatchedSnapshots(t *testing.T) {
	p := delegateTestProvider{}
	m, s, ordinary := setup(t, p, 1)
	spec := delegateSpec(t, s, ordinary, time.Second)
	if err := m.Validate(spec); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*StartSpec){
		"legacy": func(s *StartSpec) { s.AuthorityDescriptor = `{"v":1,"site":"https://example.com:443"}` },
		"unknown field": func(s *StartSpec) {
			s.AuthorityDescriptor = strings.TrimSuffix(s.AuthorityDescriptor, "}") + `,"extra":true}`
		},
		"oversized": func(s *StartSpec) {
			s.AuthorityDescriptor = strings.Repeat(" ", runtime.MaxStoredDelegateAuthorityBytes+1)
		},
		"deadline":            func(s *StartSpec) { s.Deadline = s.Deadline.Add(time.Millisecond) },
		"missing deadline":    func(s *StartSpec) { s.Deadline = time.Time{} },
		"model":               func(s *StartSpec) { s.Model = "different-model" },
		"thinking":            func(s *StartSpec) { s.Thinking = "different-thinking" },
		"provider":            func(s *StartSpec) { s.Provider = "different-provider" },
		"task budget":         func(s *StartSpec) { s.Task = strings.Repeat("x", 4097) },
		"wall budget":         func(s *StartSpec) { s.TimeoutSeconds = 3 },
		"request budget":      func(s *StartSpec) { s.TimeoutSeconds = 1; s.Deadline = s.Deadline.Add(time.Second) },
		"autonomy":            func(s *StartSpec) { s.Autonomy = "workspace-write" },
		"workspace root":      func(s *StartSpec) { s.Root = ordinary.Root },
		"native continuation": func(s *StartSpec) { s.ContinuesRunID = "run_prior" },
		"unknown role":        func(s *StartSpec) { s.Role = "different-role" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			invalid := spec
			mutate(&invalid)
			if err := m.Validate(invalid); err == nil {
				t.Fatal("invalid execution snapshot accepted")
			}
		})
	}
}

func TestDelegateQueuedDeadlineExpiresWithoutSemaphoreOrProviderAndReplays(t *testing.T) {
	launches := make(chan testLaunch, 4)
	p := delegateTestProvider{testProvider{start: func(_ context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		launches <- testLaunch{spec, e}
		return e, nil
	}}}
	m, s, ordinary := setup(t, p, 1)
	first, err := m.Start(context.Background(), ordinary)
	if err != nil {
		t.Fatal(err)
	}
	holding := awaitLaunch(t, launches)
	spec := delegateSpec(t, s, ordinary, 150*time.Millisecond)
	spec.IdempotencyKey = "queued-delegate"
	queued, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	// Ordinary deadlines retain the existing execution-only semaphore behavior.
	ordinary.Deadline = spec.Deadline
	ordinaryQueued, err := m.Start(context.Background(), ordinary)
	if err != nil {
		t.Fatal(err)
	}
	final := awaitRun(t, m, queued.ID)
	if final.Status != runtime.RunCancelled || final.ErrorCategory != "deadline_before_execution" || !final.StartedAt.IsZero() ||
		!final.Deadline.Equal(spec.Deadline) || !final.CancelRequestedAt.IsZero() {
		t.Fatalf("queued deadline: %+v", final)
	}
	stillHolding, err := s.GetRun(first.ID)
	if err != nil || stillHolding.Status != runtime.RunRunning || holding.execution.cancels.Load() != 0 {
		t.Fatalf("queue expiry disturbed semaphore owner: %+v %v", stillHolding, err)
	}
	stillQueued, err := s.GetRun(ordinaryQueued.ID)
	if err != nil || stillQueued.Status != runtime.RunQueued {
		t.Fatalf("ordinary queue semantics changed: %+v %v", stillQueued, err)
	}
	assertNoLaunch(t, launches)
	events, err := s.EventsForStream(runtime.StreamRun(queued.ID), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Kind != "run.queued" || events[1].Kind != "run.cancelled" {
		t.Fatalf("queue expiry fabricated lifecycle events: %+v", events)
	}
	replay, err := m.Start(context.Background(), spec)
	if err != nil || replay.ID != queued.ID || replay.AuthorityDescriptor != spec.AuthorityDescriptor || !replay.Deadline.Equal(spec.Deadline) {
		t.Fatalf("expired replay changed immutable admission: %+v %v", replay, err)
	}
	after, err := s.EventsForStream(runtime.StreamRun(queued.ID), 0, 100)
	if err != nil || len(after) != len(events) {
		t.Fatalf("replay appended lifecycle events: %+v %v", after, err)
	}
	close(holding.execution.release)
	_ = awaitRun(t, m, first.ID)
	ordinaryFinal := awaitRun(t, m, ordinaryQueued.ID)
	if ordinaryFinal.Status != runtime.RunTimeout || ordinaryFinal.StartedAt.IsZero() {
		t.Fatalf("ordinary expired execution changed: %+v", ordinaryFinal)
	}
	ordinary.Deadline = time.Time{}
	healthy, err := m.Start(context.Background(), ordinary)
	if err != nil {
		t.Fatalf("normal queue expiry poisoned Manager: %v", err)
	}
	healthyLaunch := awaitLaunch(t, launches)
	close(healthyLaunch.execution.release)
	if final := awaitRun(t, m, healthy.ID); final.Status != runtime.RunCompleted {
		t.Fatalf("subsequent ordinary work failed: %+v", final)
	}
}

func TestDelegateRunningDeadlineWaitsForReapAndAuthorityCleanup(t *testing.T) {
	launches := make(chan testLaunch, 1)
	reap := make(chan struct{})
	cleanupEntered, cleanupRelease := make(chan struct{}), make(chan struct{})
	p := delegateTestProvider{testProvider{start: func(_ context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		e.reap = reap
		launches <- testLaunch{spec, e}
		return e, nil
	}}}
	m, s, ordinary := setup(t, p, 1)
	if err := m.SetPrepareExecution(func(runtime.Run, *agentport.StartSpec) (func(), error) {
		return func() { close(cleanupEntered); <-cleanupRelease }, nil
	}); err != nil {
		t.Fatal(err)
	}
	// Always unblock cleanup before setup's Manager.Close cleanup, including on failure.
	var reapOnce, cleanupOnce sync.Once
	defer reapOnce.Do(func() { close(reap) })
	defer cleanupOnce.Do(func() { close(cleanupRelease) })
	spec := delegateSpec(t, s, ordinary, 150*time.Millisecond)
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	launch := awaitLaunch(t, launches)
	eventually(t, func() bool { return launch.execution.cancels.Load() > 0 })
	persisted, err := s.GetRun(r.ID)
	if err != nil || persisted.Status != runtime.RunRunning {
		t.Fatalf("deadline acknowledged before reaping: %+v %v", persisted, err)
	}
	reapOnce.Do(func() { close(reap) })
	select {
	case <-cleanupEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("authority cleanup did not begin after reaping")
	}
	persisted, err = s.GetRun(r.ID)
	if err != nil || persisted.Status != runtime.RunRunning {
		t.Fatalf("deadline acknowledged before callback drain: %+v %v", persisted, err)
	}
	cleanupOnce.Do(func() { close(cleanupRelease) })
	final := awaitRun(t, m, r.ID)
	// Store timestamps have millisecond precision; drained cleanup can finish in
	// the deadline's millisecond without acknowledging before either barrier.
	if final.Status != runtime.RunTimeout || !final.Deadline.Equal(spec.Deadline) || final.FinishedAt.Before(spec.Deadline) {
		t.Fatalf("running deadline/cleanup: %+v", final)
	}
}

func TestRequestCancelSignalsWithoutWaitingAndReusesExternalDurableRequest(t *testing.T) {
	launches := make(chan testLaunch, 1)
	reap, callbackReturned := make(chan struct{}), make(chan struct{})
	cleanupEntered, cleanupRelease := make(chan struct{}), make(chan struct{})
	p := delegateTestProvider{testProvider{start: func(_ context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		e.reap = reap
		launches <- testLaunch{spec, e}
		return e, nil
	}}}
	m, s, ordinary := setup(t, p, 1)
	if err := m.SetPrepareExecution(func(runtime.Run, *agentport.StartSpec) (func(), error) {
		return func() { <-callbackReturned; close(cleanupEntered); <-cleanupRelease }, nil
	}); err != nil {
		t.Fatal(err)
	}
	var reapOnce, callbackOnce, cleanupOnce sync.Once
	defer reapOnce.Do(func() { close(reap) })
	defer callbackOnce.Do(func() { close(callbackReturned) })
	defer cleanupOnce.Do(func() { close(cleanupRelease) })
	spec := delegateSpec(t, s, ordinary, 2*time.Second)
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	launch := awaitLaunch(t, launches)
	if _, err := s.RevokeDelegateGrant(r.ID, delegateGrantID, time.Now()); err != nil {
		t.Fatal(err)
	}
	before, err := s.EventsForStream(runtime.StreamRun(r.ID), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	requested := make(chan error, 1)
	go func() {
		requested <- m.RequestCancel(r.ID)
		callbackOnce.Do(func() { close(callbackReturned) })
	}()
	select {
	case err := <-requested:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nonwaiting cancellation waited on its own callback/reaping")
	}
	eventually(t, func() bool { return launch.execution.cancels.Load() > 0 })
	after, err := s.EventsForStream(runtime.StreamRun(r.ID), 0, 100)
	if err != nil || len(after) != len(before) {
		t.Fatalf("external cancellation request duplicated Journal: before=%+v after=%+v err=%v", before, after, err)
	}
	ack := make(chan error, 1)
	go func() { ack <- m.Cancel(r.ID) }()
	select {
	case err := <-ack:
		t.Fatalf("Cancel acknowledged before reaping: %v", err)
	default:
	}
	reapOnce.Do(func() { close(reap) })
	select {
	case <-cleanupEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("callback cleanup failed to start")
	}
	select {
	case err := <-ack:
		t.Fatalf("Cancel acknowledged before callback cleanup: %v", err)
	default:
	}
	cleanupOnce.Do(func() { close(cleanupRelease) })
	select {
	case err := <-ack:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Cancel did not acknowledge drained cleanup")
	}
	final := awaitRun(t, m, r.ID)
	if final.Status != runtime.RunCancelled || final.CancelRequestedAt.IsZero() {
		t.Fatalf("durable cancellation lost: %+v", final)
	}
	events, err := s.EventsForStream(runtime.StreamRun(r.ID), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	requests, terminals := 0, 0
	for _, event := range events {
		if event.Kind == "run.cancel_requested" {
			requests++
		}
		if event.Kind == "run.cancelled" {
			terminals++
		}
	}
	if requests != 1 || terminals != 1 {
		t.Fatalf("non-idempotent cancellation lifecycle: %+v", events)
	}
}

func TestExternallyCommittedDelegateCancelWinsCompletionDuringCleanup(t *testing.T) {
	cleanupEntered, cleanupRelease := make(chan struct{}), make(chan struct{})
	p := delegateTestProvider{testProvider{start: func(context.Context, agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		close(e.release)
		return e, nil
	}}}
	m, s, ordinary := setup(t, p, 1)
	if err := m.SetPrepareExecution(func(runtime.Run, *agentport.StartSpec) (func(), error) {
		return func() { close(cleanupEntered); <-cleanupRelease }, nil
	}); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	defer once.Do(func() { close(cleanupRelease) })
	spec := delegateSpec(t, s, ordinary, 2*time.Second)
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-cleanupEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("completion did not reach cleanup")
	}
	// Simulates the Store transaction winning before Manager receives the signal.
	if _, err := s.RequestDelegateCancel(r.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	once.Do(func() { close(cleanupRelease) })
	final := awaitRun(t, m, r.ID)
	if final.Status != runtime.RunCancelled || final.CancelRequestedAt.IsZero() || final.ErrorCategory != "" {
		t.Fatalf("external durable cancel lost to completion: %+v", final)
	}
}

func TestConcurrentDelegateReplayKeepsOneExecutionAndOriginalAdmission(t *testing.T) {
	launches := make(chan testLaunch, 16)
	var starts atomic.Int32
	p := delegateTestProvider{testProvider{start: func(_ context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
		starts.Add(1)
		e := newExecution("")
		launches <- testLaunch{spec, e}
		return e, nil
	}}}
	m, s, ordinary := setup(t, p, 4)
	spec := delegateSpec(t, s, ordinary, 2*time.Second)
	spec.IdempotencyKey = "concurrent-delegate"
	const count = 12
	var wg sync.WaitGroup
	runs, errs := make(chan runtime.Run, count), make(chan error, count)
	for range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := m.Start(context.Background(), spec)
			if err != nil {
				errs <- err
				return
			}
			runs <- r
		}()
	}
	wg.Wait()
	close(runs)
	close(errs)
	for err := range errs {
		t.Errorf("duplicate admission: %v", err)
	}
	var id string
	for r := range runs {
		if id == "" {
			id = r.ID
		}
		if r.ID != id || r.AuthorityDescriptor != spec.AuthorityDescriptor || !r.Deadline.Equal(spec.Deadline) {
			t.Errorf("replay replaced admission: %+v", r)
		}
	}
	if id == "" {
		t.Fatal("no admission")
	}
	launch := awaitLaunch(t, launches)
	close(launch.execution.release)
	_ = awaitRun(t, m, id)
	if starts.Load() != 1 {
		t.Fatalf("duplicate execution count=%d", starts.Load())
	}
	assertNoLaunch(t, launches)
	changed := spec
	changed.Deadline = changed.Deadline.Add(time.Millisecond)
	if _, err := m.Start(context.Background(), changed); !errors.Is(err, runtime.ErrIdempotencyConflict) {
		t.Fatalf("deadline-changing replay accepted: %v", err)
	}
}

func TestDelegateAuthorityLossRejectsAdmissionWithoutPoisoningOrdinaryRuns(t *testing.T) {
	launches := make(chan testLaunch, 1)
	p := delegateTestProvider{testProvider{start: func(_ context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
		e := newExecution("")
		launches <- testLaunch{spec, e}
		return e, nil
	}}}
	m, s, ordinary := setup(t, p, 1)
	spec := delegateSpec(t, s, ordinary, time.Second)
	if err := s.Update(func(tx *runtime.Tx) error {
		g, err := tx.GetGrant(delegateGrantID)
		if err != nil {
			return err
		}
		g.RevokedAt = time.Now()
		return tx.PutGrant(*g)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(context.Background(), spec); !errors.Is(err, runtime.ErrRunConflict) {
		t.Fatalf("revoked authority admitted: %v", err)
	}
	assertNoLaunch(t, launches)
	r, err := m.Start(context.Background(), ordinary)
	if err != nil {
		t.Fatalf("ordinary work rejected after normal authority loss: %v", err)
	}
	launch := awaitLaunch(t, launches)
	close(launch.execution.release)
	if final := awaitRun(t, m, r.ID); final.Status != runtime.RunCompleted {
		t.Fatalf("ordinary execution changed: %+v", final)
	}
}

func TestDelegateRestartInterruptsWithoutProviderOrAuthorityReplay(t *testing.T) {
	for _, status := range []runtime.RunStatus{runtime.RunQueued, runtime.RunRunning} {
		t.Run(string(status), func(t *testing.T) {
			var starts, prepares atomic.Int32
			p := delegateTestProvider{testProvider{start: func(context.Context, agentport.StartSpec) (agentport.Execution, error) {
				starts.Add(1)
				return nil, errors.New("recovery must not execute")
			}}}
			m, s, ordinary := setup(t, p, 1)
			spec := delegateSpec(t, s, ordinary, 2*time.Second)
			spec.IdempotencyKey = "restart-delegate"
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			r := runtime.Run{ID: "run_delegate_recovery", SessionID: spec.SessionID, ProjectID: spec.ProjectID, Kind: runtime.RunAgent,
				Provider: spec.Provider, Model: spec.Model, Thinking: spec.Thinking, Role: spec.Role, Autonomy: spec.Autonomy,
				Task: spec.Task, Deadline: spec.Deadline, TimeoutSeconds: spec.TimeoutSeconds, AuthorityDescriptor: spec.AuthorityDescriptor,
				RequestFingerprint: fingerprint(normalize(spec)), IdempotencyKey: spec.IdempotencyKey, Status: status, CreatedAt: time.Now()}
			if status == runtime.RunRunning {
				r.ProcessPID, r.ProcessGroupID, r.ProcessStartedAt = 80001, 80001, time.Now()
			}
			if err := s.Update(func(tx *runtime.Tx) error { return tx.PutRun(r) }); err != nil {
				t.Fatal(err)
			}
			recovered, err := New(Config{Store: s, Providers: map[string]agentport.Provider{"test": p}, Processes: &recoveryProcesses{},
				PrepareExecution: func(runtime.Run, *agentport.StartSpec) (func(), error) { prepares.Add(1); return nil, nil }})
			if err != nil {
				t.Fatal(err)
			}
			defer recovered.Close()
			final, err := recovered.Get(r.ID)
			if err != nil || final.Status != runtime.RunInterrupted || final.ErrorCategory != "daemon_restart" ||
				final.AuthorityDescriptor != spec.AuthorityDescriptor || !final.Deadline.Equal(spec.Deadline) {
				t.Fatalf("recovery replaced durable authority: %+v %v", final, err)
			}
			replay, err := recovered.Start(context.Background(), spec)
			if err != nil || replay.ID != r.ID || replay.Status != runtime.RunInterrupted {
				t.Fatalf("restart replay restarted execution: %+v %v", replay, err)
			}
			if starts.Load() != 0 || prepares.Load() != 0 {
				t.Fatalf("recovery replayed side effects: starts=%d prepares=%d", starts.Load(), prepares.Load())
			}
		})
	}
}

func TestDelegatePreparationCannotStartProviderAfterDeadline(t *testing.T) {
	var starts, cleaned atomic.Int32
	prepareEntered, prepareRelease := make(chan struct{}), make(chan struct{})
	p := delegateTestProvider{testProvider{start: func(context.Context, agentport.StartSpec) (agentport.Execution, error) {
		starts.Add(1)
		return nil, errors.New("expired preparation must not dispatch")
	}}}
	m, s, ordinary := setup(t, p, 1)
	if err := m.SetPrepareExecution(func(runtime.Run, *agentport.StartSpec) (func(), error) {
		close(prepareEntered)
		<-prepareRelease
		return func() { cleaned.Add(1) }, nil
	}); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	defer once.Do(func() { close(prepareRelease) })
	spec := delegateSpec(t, s, ordinary, 150*time.Millisecond)
	r, err := m.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-prepareEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("preparation did not begin")
	}
	<-time.After(time.Until(spec.Deadline) + 10*time.Millisecond)
	once.Do(func() { close(prepareRelease) })
	final := awaitRun(t, m, r.ID)
	if final.Status != runtime.RunTimeout || starts.Load() != 0 || cleaned.Load() != 1 || !final.Deadline.Equal(spec.Deadline) {
		t.Fatalf("preparation escaped shared deadline: %+v starts=%d cleanup=%d", final, starts.Load(), cleaned.Load())
	}
}

package runengine

import (
	"context"
	"errors"
	"os/exec"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

type recoveryProcesses struct {
	live  bool
	fail  bool
	stops atomic.Int32
}

func (p *recoveryProcesses) Inspect(agentport.ProcessIdentity) (bool, error) { return p.live, nil }
func (p *recoveryProcesses) Stop(agentport.ProcessIdentity) error {
	p.stops.Add(1)
	if p.fail {
		return errors.New("group remains live")
	}
	p.live = false
	return nil
}

func TestRecoveryInterruptsQueuedAndDisposesBeforeReleasingNativeOwner(t *testing.T) {
	p := testProvider{start: func(context.Context, agentport.StartSpec) (agentport.Execution, error) {
		panic("recovery must not start provider")
	}}
	m, s, spec := setup(t, p, 1)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProviderSession(runtime.ProviderSession{ID: "psn_recovery", Provider: "test", NativeID: "orphan-native", ProjectID: spec.ProjectID, CanResume: true}); err != nil {
			return err
		}
		if err := tx.PutRun(runtime.Run{ID: "run_orphan", SessionID: spec.SessionID, ProjectID: spec.ProjectID, Kind: runtime.RunAgent, Provider: "test", Status: runtime.RunRunning, ProviderSessionID: "psn_recovery", ProcessPID: 80001, ProcessGroupID: 80001, ProcessStartedAt: now}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: "run_queued", SessionID: spec.SessionID, ProjectID: spec.ProjectID, Kind: runtime.RunAgent, Provider: "test", Status: runtime.RunQueued})
	}); err != nil {
		t.Fatal(err)
	}
	processes := &recoveryProcesses{live: true, fail: true}
	if failed, err := New(Config{Store: s, Providers: map[string]agentport.Provider{"test": p}, Processes: processes}); err == nil {
		_ = failed.Close()
		t.Fatal("admitted with confirmed live orphan")
	}
	orphan, _ := s.GetRun("run_orphan")
	if orphan.Status != runtime.RunRunning {
		t.Fatal("failed disposal released active native ownership")
	}
	processes.fail = false
	recovered, err := New(Config{Store: s, Providers: map[string]agentport.Provider{"test": p}, Processes: processes})
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	for _, id := range []string{"run_orphan", "run_queued"} {
		r, err := s.GetRun(id)
		if err != nil || r.Status != runtime.RunInterrupted || r.ErrorCategory != "daemon_restart" {
			t.Fatalf("recovery: %+v %v", r, err)
		}
	}
	if processes.stops.Load() != 2 {
		t.Fatalf("disposal attempts = %d", processes.stops.Load())
	}
	// Ordinary queued -> interrupted remains illegal outside explicit recovery.
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutRun(runtime.Run{ID: "run_ordinary", SessionID: spec.SessionID, Kind: runtime.RunAgent, Status: runtime.RunQueued})
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TransitionRun(runtime.RunTransition{RunID: "run_ordinary", Status: runtime.RunInterrupted, At: now}); !errors.Is(err, runtime.ErrIllegalTransition) {
		t.Fatalf("ordinary transition widened: %v", err)
	}
}

func TestRecoveryIdentityMismatchNeverSignalsUnrelatedProcess(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	actual, present, err := inspectNative(cmd.Process.Pid)
	if err != nil || !present {
		t.Fatalf("kernel identity: %+v %v", actual, err)
	}
	expected := actual
	expected.StartedAt = expected.StartedAt.Add(time.Second)
	if err := (osProcesses{}).Stop(expected); err == nil {
		t.Fatal("unverified live group was not fenced for reconciliation")
	}
	if err := syscall.Kill(actual.PID, 0); err != nil {
		t.Fatal("mismatched start identity signaled unrelated live process")
	}
	expected = actual
	expected.GroupID++
	if err := (osProcesses{}).Stop(expected); err == nil {
		t.Fatal("unsafe recorded group was accepted")
	}
	if err := syscall.Kill(actual.PID, 0); err != nil {
		t.Fatal("unsafe group signaled live process")
	}
}

func TestRecoveryReusedPIDTerminalizesWithoutSignal(t *testing.T) {
	p := testProvider{}
	m, s, spec := setup(t, p, 1)
	_ = m.Close()
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutRun(runtime.Run{ID: "run_reused", SessionID: spec.SessionID, Kind: runtime.RunAgent, Status: runtime.RunRunning, ProcessPID: 90001, ProcessGroupID: 90001, ProcessStartedAt: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	processes := &recoveryProcesses{live: false}
	recovered, err := New(Config{Store: s, Processes: processes})
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	r, _ := s.GetRun("run_reused")
	if r.Status != runtime.RunInterrupted || processes.stops.Load() != 0 {
		t.Fatalf("reused identity recovery: %+v signals=%d", r, processes.stops.Load())
	}
}

func TestPersistenceFailureStopsAdmissionAndReleasesWorkers(t *testing.T) {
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
	launch := awaitLaunch(t, launches)
	if _, err := m.Start(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := m.Cancel(one.ID); err == nil {
		t.Fatal("durable cancel failure acknowledged")
	}
	closed := make(chan error, 1)
	go func() { closed <- m.Close() }()
	select {
	case err := <-closed:
		if err == nil {
			t.Fatal("shutdown hid persistence failure")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("persistence failure leaked scheduler workers")
	}
	if launch.execution.cancels.Load() == 0 {
		t.Fatal("fail-closed admission left provider running")
	}
	if _, err := m.Start(context.Background(), spec); err == nil {
		t.Fatal("durable failure accepted new work")
	}
}

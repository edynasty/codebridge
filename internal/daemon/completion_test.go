package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/edynasty/codebridge/internal/runtime"
)

func completionIPCFinish(t *testing.T, s *runtime.Store, id string) runtime.Run {
	t.Helper()
	if err := s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_completion", Name: "private-project"}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_completion", ProjectID: "prj_completion", Title: "private-title", CallerClass: runtime.CallerLocalUI, Status: runtime.SessionOpen}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: id, SessionID: "ses_completion", ProjectID: "prj_completion", Kind: runtime.RunAgent,
			Status: runtime.RunRunning, Task: "private-task", Root: "/private/root", AuthorityDescriptor: "private-authority"})
	}); err != nil {
		t.Fatal(err)
	}
	run, err := s.FinishRun(id, runtime.RunCompleted, runtime.RunResult{Output: "private-output", OutputBytes: 14}, "private-token", time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestCompletionSignedIPCReplayHintsAndSecurity(t *testing.T) {
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := port.(*runtimeStoreAdapter).store
	completionIPCFinish(t, s, "run_history")
	var rejected atomic.Bool
	d := testDaemon(t, func(cfg *Config) { cfg.Store = port; cfg.Secrets = newMemorySecretStore() })
	d.verifyAppPeerForTests = func(int) error {
		if rejected.Load() {
			return errors.New("private-signature-error")
		}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("completion daemon did not stop")
		}
	})
	waitForPath(t, d.cfg.HostSocket)
	appHints := make(chan json.RawMessage, 10)
	foreignHints := make(chan json.RawMessage, 10)
	dial := func(role hostipc.Role, hints chan json.RawMessage, caps ...hostipc.Capability) *hostipc.Client {
		t.Helper()
		client, err := hostipc.Dial(ctx, hostipc.ClientOptions{SocketPath: d.cfg.HostSocket, Role: role, AppVersion: "completion-test",
			Protocol: hostipc.Protocol{Major: 1, Minor: 1}, Capabilities: caps, Timeout: 5 * time.Second,
			OnNotification: func(method string, raw json.RawMessage) {
				if method == hostipc.MethodNotifyPost {
					hints <- raw
				}
			}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	app := dial(hostipc.RoleApp, appHints, hostipc.CapRuntime, hostipc.CapNotify)
	if !slices.Contains(app.Hello().Capabilities, hostipc.CapNotify) {
		t.Fatal("wired completion hints not negotiated")
	}
	diag := dial(hostipc.RoleDiagnostics, foreignHints, hostipc.CapRuntime, hostipc.CapNotify)
	harness := dial(hostipc.RoleHarness, foreignHints, hostipc.CapRuntime, hostipc.CapNotify)
	if slices.Contains(diag.Hello().Capabilities, hostipc.CapNotify) || slices.Contains(harness.Hello().Capabilities, hostipc.CapRuntime) {
		t.Fatal("unsigned role gained runtime/notify capability")
	}
	var out struct {
		OK     bool                           `json:"ok"`
		Detail runtime.CompletionEventsDetail `json:"detail"`
	}
	bootstrap := runtimeCommandInput{Command: "completion_events", Args: json.RawMessage(`{}`)}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, bootstrap, &out); err != nil {
		t.Fatal(err)
	}
	baseline := out.Detail
	identity, err := s.StoreInstallID()
	if err != nil || !out.OK || baseline.StoreID != identity || len(baseline.Events) != 0 || baseline.NextPos != baseline.HeadPos {
		t.Fatalf("bootstrap did not capture real store/head: %+v %v", out, err)
	}
	select {
	case raw := <-appHints:
		t.Fatalf("historical notification storm: %s", raw)
	case <-time.After(2 * completionPollInterval):
	}
	run := completionIPCFinish(t, s, "run_current")
	var hint completionNotifyParams
	select {
	case raw := <-appHints:
		if err := json.Unmarshal(raw, &hint); err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"private-title", "private-task", "private-output", "private-token", "/private/root", "private-authority", "payload", "provider", "task", "output"} {
			if strings.Contains(string(raw), forbidden) {
				t.Fatalf("hint leaked %q", forbidden)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("real terminal lifecycle produced no wake hint")
	}
	if hint.Kind != "run" || hint.RunID != run.ID || hint.JournalPos <= baseline.NextPos || hint.Title != "Run finished" || hint.Urgency != "passive" || hint.NotificationID != "run:run_current:1" {
		t.Fatalf("invalid hint: %+v", hint)
	}
	statsBefore, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(runtime.CompletionEventsArgs{StoreID: identity, AfterPos: &baseline.NextPos, Limit: 1})
	replay := runtimeCommandInput{Command: "completion_events", Args: args}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, replay, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || len(out.Detail.Events) != 1 || out.Detail.Events[0].NotificationID != hint.NotificationID || out.Detail.Events[0].Pos != hint.JournalPos {
		t.Fatalf("hint did not confirm through durable replay: %+v", out)
	}
	noCap, noCtx := credentialIPCTestDial(t, d, hostipc.RoleApp)
	credentialIPCRequireError(t, noCap.Call(noCtx, hostipc.MethodRuntimeCommand, replay, &out), hostipc.CodeRoleForbidden, "runtime_command_app_only")
	for _, unsigned := range []*hostipc.Client{diag, harness} {
		credentialIPCRequireError(t, unsigned.Call(ctx, hostipc.MethodRuntimeCommand, replay, &out), hostipc.CodeRoleForbidden, "")
	}
	rejected.Store(true)
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, replay, &out), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejected.Store(false)
	for _, raw := range []string{`null`, `[]`, `{"after_pos":null}`, `{"after_pos":1.5}`, `{"after_pos":"1"}`, `{"limit":"bad"}`, `{"store_id":true}`, `{"after_seq":0}`} {
		credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "completion_events", Args: json.RawMessage(raw)}, &out), hostipc.CodeInvalidParams, "runtime_completion_args_invalid")
	}
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "completion_events", Args: json.RawMessage(`{"after_pos":0}`)}, &out), hostipc.CodeInvalidParams, "runtime_completion_store_mismatch")
	badArgs, _ := json.Marshal(runtime.CompletionEventsArgs{StoreID: identity, AfterPos: &baseline.NextPos, Limit: 201})
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "completion_events", Args: badArgs}, &out), hostipc.CodeInvalidParams, "runtime_completion_cursor_invalid")
	statsAfter, err := s.Stats()
	if err != nil || statsAfter != statsBefore {
		t.Fatalf("completion reads changed durable state: %+v -> %+v, %v", statsBefore, statsAfter, err)
	}
	grants, err := s.LiveGrants(runtime.VerbAgentStart, "*", "")
	if err != nil || len(grants) != 0 {
		t.Fatal("completion granted execution")
	}
	select {
	case raw := <-foreignHints:
		t.Fatalf("diagnostics/harness received notification: %s", raw)
	case <-time.After(2 * completionPollInterval):
	}
}

// The real adapter remains wired, but a controlled tail read blocks until
// cancellation. Close records whether shutdown joined the reader first.
type completionBlockingStore struct {
	*runtimeStoreAdapter
	entered     chan struct{}
	exited      chan struct{}
	closedEarly atomic.Bool
	fail        bool
}

func (s *completionBlockingStore) RuntimeCompletions(ctx context.Context, in runtime.CompletionEventsArgs, redact func(string) string) (runtime.CompletionEventsDetail, error) {
	if in.AfterPos == nil {
		return s.runtimeStoreAdapter.RuntimeCompletions(ctx, in, redact)
	}
	close(s.entered)
	defer close(s.exited)
	if s.fail {
		return runtime.CompletionEventsDetail{}, errors.New("private-store-path-and-token")
	}
	<-ctx.Done()
	return runtime.CompletionEventsDetail{}, ctx.Err()
}
func (s *completionBlockingStore) Close() error {
	select {
	case <-s.exited:
	default:
		s.closedEarly.Store(true)
	}
	return s.runtimeStoreAdapter.Close()
}

func TestCompletionTailCancellationJoinsBeforeStoreClose(t *testing.T) {
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := &completionBlockingStore{runtimeStoreAdapter: port.(*runtimeStoreAdapter), entered: make(chan struct{}), exited: make(chan struct{})}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store; cfg.Secrets = newMemorySecretStore() })
	d.hostSrv = hostipc.NewServer(hostipc.ServerOptions{})
	if err := d.startCompletionTail(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.shutdown(context.Background()) })
	select {
	case <-store.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("tail never read after baseline")
	}
	d.shutdown(context.Background())
	if store.closedEarly.Load() {
		t.Fatal("Store closed before cancelled tail read exited")
	}
	select {
	case <-d.completionDone:
	default:
		t.Fatal("tail goroutine was not joined")
	}
}

func TestCompletionTailReadFailureIsFatalAndSafe(t *testing.T) {
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := &completionBlockingStore{runtimeStoreAdapter: port.(*runtimeStoreAdapter), entered: make(chan struct{}), exited: make(chan struct{}), fail: true}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store; cfg.Secrets = newMemorySecretStore() })
	d.hostSrv = hostipc.NewServer(hostipc.ServerOptions{})
	if err := d.startCompletionTail(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.shutdown(context.Background()) })
	select {
	case err := <-d.errCh:
		if err == nil || strings.Contains(err.Error(), "private") {
			t.Fatalf("unsafe or absent tail error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tail read failure silently left stale progression")
	}
	select {
	case <-d.completionDone:
	case <-time.After(5 * time.Second):
		t.Fatal("failed tail continued polling")
	}
}

func TestCompletionUnavailableWithoutWiredReaderOrInNativeFilesOnly(t *testing.T) {
	d := testDaemon(t, nil)
	if slices.Contains(d.hostCapabilities(), hostipc.CapNotify) {
		t.Fatal("unwired daemon advertised completion notifications")
	}
	if err := d.startCompletionTail(context.Background()); err != nil || d.completionDone != nil {
		t.Fatalf("unwired daemon started completion tail: %v", err)
	}
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = port.Close() })
	native := testDaemon(t, func(cfg *Config) { cfg.Store = port; cfg.NativeFilesOnly = true })
	if slices.Contains(native.hostCapabilities(), hostipc.CapNotify) {
		t.Fatal("NativeFilesOnly advertised completion notifications")
	}
	if err := native.startCompletionTail(context.Background()); err != nil || native.completionDone != nil {
		t.Fatalf("NativeFilesOnly started completion tail: %v", err)
	}
	server := hostipc.NewServer(hostipc.ServerOptions{})
	native.registerHostServices(server)
	if registered, _ := server.HasHandler(hostipc.MethodRuntimeCommand); registered {
		t.Fatal("NativeFilesOnly registered runtime commands")
	}
}

func TestCompletionAfterRealArtifactCreationKeepsCanonicalTerminal(t *testing.T) {
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = port.Close() })
	s := port.(*runtimeStoreAdapter).store
	baseline, err := s.CompletionEvents(context.Background(), runtime.CompletionEventsArgs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := completionIPCFinish(t, s, "run_artifact_completion")
	root := t.TempDir()
	project := runtime.Project{ID: run.ProjectID, Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}}
	if err := s.Update(func(tx *runtime.Tx) error { return tx.PutProject(project) }); err != nil {
		t.Fatal(err)
	}
	service, err := projectops.New(project, root, filepath.Join(t.TempDir(), "artifacts"), s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	applied, err := service.ApplyPatch([]projectops.FileEdit{{Path: "result.txt", NewText: "private-artifact-content"}}, false, projectops.Scope{SessionID: run.SessionID, RunID: run.ID})
	if err != nil || !applied.Applied || applied.Artifact == nil {
		t.Fatalf("actual completed-Run artifact creation failed: %+v %v", applied, err)
	}
	stream, err := s.EventsForStream(runtime.StreamRun(run.ID), 0, 10)
	if err != nil || len(stream) != 2 || stream[0].Kind != "run.completed" || stream[1].Kind != "artifact.created" {
		t.Fatalf("artifact did not advance completed Run stream: %+v %v", stream, err)
	}
	// A fully matching duplicate terminal claim appended after the artifact
	// must not replace the stable lifecycle identity or create a second event.
	if err := s.Update(func(tx *runtime.Tx) error {
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamRun(run.ID), SessionID: run.SessionID, ProjectID: run.ProjectID, Kind: "run.completed", At: run.FinishedAt})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	page, err := s.CompletionEvents(context.Background(), runtime.CompletionEventsArgs{StoreID: baseline.StoreID, AfterPos: &baseline.NextPos, Limit: 1}, nil)
	if err != nil || len(page.Events) != 1 || page.Events[0].NotificationID != "run:run_artifact_completion:1" || page.Events[0].Pos != stream[0].Pos || !page.HasMore {
		t.Fatalf("artifact/duplicate hid or replaced real terminal: %+v %v", page, err)
	}
	tail, err := s.CompletionEvents(context.Background(), runtime.CompletionEventsArgs{StoreID: baseline.StoreID, AfterPos: &page.NextPos, Limit: 1}, nil)
	if err != nil || len(tail.Events) != 0 || tail.HasMore || tail.NextPos != tail.HeadPos {
		t.Fatalf("artifact or duplicate became another completion: %+v %v", tail, err)
	}
}

type completionTransientStore struct {
	*runtimeStoreAdapter
	calls     atomic.Int32
	failUntil int32
	recovered chan struct{}
	once      atomic.Bool
}

func (s *completionTransientStore) RuntimeCompletions(ctx context.Context, in runtime.CompletionEventsArgs, redact func(string) string) (runtime.CompletionEventsDetail, error) {
	if in.AfterPos == nil {
		return s.runtimeStoreAdapter.RuntimeCompletions(ctx, in, redact)
	}
	n := s.calls.Add(1)
	if n <= s.failUntil {
		return runtime.CompletionEventsDetail{}, context.DeadlineExceeded
	}
	res, err := s.runtimeStoreAdapter.RuntimeCompletions(ctx, in, redact)
	if err == nil && s.once.CompareAndSwap(false, true) {
		close(s.recovered)
	}
	return res, err
}

func TestCompletionTailRetriesTransientErrorsAndRecovers(t *testing.T) {
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := &completionTransientStore{
		runtimeStoreAdapter: port.(*runtimeStoreAdapter),
		failUntil:           2,
		recovered:           make(chan struct{}),
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store; cfg.Secrets = newMemorySecretStore() })
	d.hostSrv = hostipc.NewServer(hostipc.ServerOptions{})
	if err := d.startCompletionTail(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.shutdown(context.Background()) })

	select {
	case <-store.recovered:
	case err := <-d.errCh:
		t.Fatalf("unexpected fatal error during transient completion contention: %v", err)
	case <-time.After(6 * time.Second):
		t.Fatal("completion tail did not recover after transient errors")
	}

	select {
	case err := <-d.errCh:
		t.Fatalf("unexpected delayed fatal error after recovery: %v", err)
	default:
	}
}

type completionRealDeadlineStore struct {
	*runtimeStoreAdapter
	calls     atomic.Int32
	failUntil int32
	recovered chan struct{}
	once      atomic.Bool
}

func (s *completionRealDeadlineStore) RuntimeCompletions(ctx context.Context, in runtime.CompletionEventsArgs, redact func(string) string) (runtime.CompletionEventsDetail, error) {
	if in.AfterPos == nil {
		return s.runtimeStoreAdapter.RuntimeCompletions(ctx, in, redact)
	}
	if s.calls.Add(1) <= s.failUntil {
		expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
		defer cancel()
		return s.runtimeStoreAdapter.RuntimeCompletions(expired, in, redact)
	}
	res, err := s.runtimeStoreAdapter.RuntimeCompletions(ctx, in, redact)
	if err == nil && s.once.CompareAndSwap(false, true) {
		close(s.recovered)
	}
	return res, err
}

func TestCompletionTailRetriesRealStoreDeadlineAndRecovers(t *testing.T) {
	prevStep := completionTransientBackoffStep
	completionTransientBackoffStep = 20 * time.Millisecond
	t.Cleanup(func() { completionTransientBackoffStep = prevStep })

	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	store := &completionRealDeadlineStore{
		runtimeStoreAdapter: port.(*runtimeStoreAdapter),
		failUntil:           2,
		recovered:           make(chan struct{}),
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store; cfg.Secrets = newMemorySecretStore() })
	d.hostSrv = hostipc.NewServer(hostipc.ServerOptions{})
	if err := d.startCompletionTail(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.shutdown(context.Background()) })

	select {
	case <-store.recovered:
	case err := <-d.errCh:
		t.Fatalf("real store transient deadline must be retried, not fatal: %v", err)
	case <-time.After(6 * time.Second):
		t.Fatal("completion tail did not recover after real store deadline errors")
	}

	if got := store.calls.Load(); got < 3 {
		t.Fatalf("expected at least 3 tail attempts (2 transient + 1 recovered), got %d", got)
	}
}

//go:build darwin

package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/unix"
)

// Physical crash qualification only: signed test executable, real Chromium,
// fresh owned profiles, mock_keychain, controlled in-process Provider. This is
// not native inference, production OSCrypt, or an OS network sandbox claim.
func TestP20PhaseCRealCrashRecovery(t *testing.T) {
	if os.Getenv("CODEBRIDGE_RUN_P20_PHASE_C") != "1" {
		t.Skip("requires CODEBRIDGE_RUN_P20_PHASE_C=1")
	}
	if os.Getenv("CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE") != "1" {
		t.Fatal("requires explicit CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE=1")
	}
	binary, evidence := os.Getenv("CODEBRIDGE_PHASE_C_BINARY"), os.Getenv("CODEBRIDGE_PHASE_C_EVIDENCE")
	if !filepath.IsAbs(binary) || !filepath.IsAbs(evidence) {
		t.Fatal("absolute CODEBRIDGE_PHASE_C_BINARY and CODEBRIDGE_PHASE_C_EVIDENCE required")
	}
	if os.Getenv("CODEBRIDGE_PHASE_C_CRASH_CHILD") == "1" {
		p20PhaseCCrashChild(t, binary, evidence)
		return
	}
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("", "cbcc")
	if err != nil {
		t.Fatal(err)
	}
	// Deliberately not t.TempDir: preserve failure evidence, and never recursively
	// remove a profile while any observed owned process remains alive.
	var posts atomic.Int64
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/commit" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			posts.Add(1)
			fmt.Fprint(w, "<!doctype html><title>Committed</title>")
			return
		}
		fmt.Fprint(w, `<!doctype html><title>Crash fixture</title><form method="POST" action="/commit"><button type="submit">Commit crash operation</button></form>`)
	}))
	defer site.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer proxy.Close()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logFile, err := os.OpenFile(filepath.Join(evidence, "crash-child.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	cmd := exec.Command(executable, "-test.run=^TestP20PhaseCRealCrashRecovery$", "-test.count=1", "-test.timeout=100s")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "CODEBRIDGE_PHASE_C_CRASH_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	cmd.Env = append(cmd.Env, "CODEBRIDGE_PHASE_C_CRASH_CHILD=1", "CODEBRIDGE_PHASE_C_CRASH_ROOT="+root, "CODEBRIDGE_PHASE_C_CRASH_SITE="+site.URL, "CODEBRIDGE_PHASE_C_CRASH_PROXY="+proxy.URL)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	waited := false
	var observed []p20PhaseCProcess
	var callbackDir string
	var callbackIdentity os.FileInfo
	t.Cleanup(func() {
		if !waited {
			observed = append(observed, p20PhaseCOwnedDescendants(t, cmd.Process.Pid)...)
			_ = cmd.Process.Kill()
			select {
			case <-done:
				waited = true
			case <-time.After(10 * time.Second):
				t.Error("owned crash child did not drain")
			}
		}
		// Emergency cleanup is not counted as pipe-EOF success. Signal only the
		// exact observed identity, never a stale/reused pid or a broad group.
		for _, p := range observed {
			info, err := unix.SysctlKinfoProc("kern.proc.pid", p.PID)
			if err != nil || int(info.Proc.P_pid) != p.PID {
				continue
			}
			start := info.Proc.P_starttime
			if p.Started.Equal(time.Unix(start.Sec, int64(start.Usec)*1000).UTC()) {
				_ = syscall.Kill(p.PID, syscall.SIGKILL)
			}
		}
		deadline := time.Now().Add(10 * time.Second)
		for p20PhaseCAnyAlive(observed) && time.Now().Before(deadline) {
			time.Sleep(25 * time.Millisecond)
		}
		if waited && !p20PhaseCAnyAlive(observed) && callbackIdentity != nil {
			if err := p20PhaseCRemoveCallback(callbackDir, callbackIdentity); err != nil {
				t.Errorf("exact callback fixture cleanup: %v", err)
			}
		}
		if !t.Failed() && waited && !p20PhaseCAnyAlive(observed) {
			_ = os.RemoveAll(root)
		} else {
			t.Logf("retained isolated crash root: %s", root)
		}
	})
	var ready p20PhaseCCrashReady
	deadline := time.Now().Add(60 * time.Second)
	for {
		data, readErr := os.ReadFile(filepath.Join(root, "ready.json"))
		if readErr == nil && len(data) <= 4096 && json.Unmarshal(data, &ready) == nil {
			break
		}
		select {
		case <-done:
			waited = true
			t.Fatal("owned crash child exited before ready; see bounded evidence")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("owned crash child ready timeout")
		}
		time.Sleep(25 * time.Millisecond)
	}
	if ready.DaemonPID != cmd.Process.Pid || ready.BrowserPID <= 1 || ready.DBPath != filepath.Join(root, "runtime.db") || ready.RunID == "" || ready.ProfileID == "" || ready.BrowserID == "" {
		t.Fatal("invalid owned child ready metadata")
	}
	callbackDir, callbackIdentity = p20PhaseCCallbackOwnership(t, filepath.Join(root, "run"), ready.CallbackRoot, ready.CallbackSocket)
	observed = p20PhaseCOwnedDescendants(t, cmd.Process.Pid)
	browserObserved := false
	for _, p := range observed {
		if p.PID == ready.BrowserPID {
			browserObserved = true
		}
	}
	if !browserObserved {
		t.Fatal("Chromium pid is not an observed descendant of owned child")
	}
	if posts.Load() != 1 {
		t.Fatal("ready without exactly one independently observed POST")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		waited = true
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal("crash child did not die from SIGKILL")
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
			t.Fatal("unexpected crash child exit status")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("SIGKILL child wait timeout")
	}
	deadline = time.Now().Add(15 * time.Second)
	for p20PhaseCAnyAlive(observed) && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if p20PhaseCAnyAlive(observed) {
		t.Fatal("owned Chromium/observed descendants survived daemon pipe EOF (before emergency cleanup)")
	}
	if posts.Load() != 1 {
		t.Fatal("POST count changed during physical crash")
	}

	// A genuinely fresh manager performs its normal New recovery. Its Provider
	// Start counter must remain zero, including after normal daemon Run startup.
	cfg, store, provider := p20PhaseCCrashConfig(t, root, binary)
	if store.SchemaVersion() != 6 {
		t.Fatal("crash recovery requires schema 6")
	}
	d := p20PhaseCCrashDaemon(t, cfg)
	stop := p20PhaseCRunDaemon(t, d)
	defer stop()
	run, err := cfg.Agents.Get(ready.RunID)
	if err != nil || run.Status != "interrupted" || !run.Terminal || run.ErrorCategory != "daemon_restart" {
		t.Fatal("fresh manager did not interrupt crashed Run")
	}
	browser, err := store.GetBrowserSession(ready.BrowserID)
	if err != nil || browser.State != "failed" || browser.Reason != "daemon_restart" || browser.PID != 0 {
		t.Fatal("daemon startup did not fail-close crashed browser")
	}
	if _, err := os.Stat(browserProfileDir(cfg.DataDir, ready.ProfileID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("recovered ephemeral profile was not deleted")
	}
	active, err := store.store.ActiveRuns()
	if err != nil || len(active) != 0 {
		t.Fatal("recovery retained active Run")
	}
	// Observe a finite quiet window, not merely the instant recovery returns.
	time.Sleep(750 * time.Millisecond)
	if provider.launches.Load() != 0 || posts.Load() != 1 {
		t.Fatal("recovery launched Provider or replayed local POST")
	}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		grant, err := tx.GetGrant("gr_crash")
		if err != nil {
			return err
		}
		grant.RevokedAt = time.Now()
		return tx.PutGrant(*grant)
	}); err != nil {
		t.Fatal("cannot revoke recovered fixture-owned grant")
	}
	grant, err := store.store.GetGrant("gr_crash")
	if err != nil || grant.RevokedAt.IsZero() {
		t.Fatal("recovered fixture-owned grant remained live")
	}
	events, err := store.store.EventsForStream(runtime.StreamRun(ready.RunID), 0, 100)
	if err != nil || len(events) == 100 {
		t.Fatal("cannot establish complete bounded recovered Run journal")
	}
	terminalEvents, interruptedEvents := 0, 0
	for _, event := range events {
		switch event.Kind {
		case "run.completed", "run.failed", "run.cancelled", "run.timeout", "run.interrupted":
			terminalEvents++
			if event.Kind == "run.interrupted" {
				interruptedEvents++
			}
		}
	}
	if terminalEvents != 1 || interruptedEvents != 1 {
		t.Fatal("recovered Run journal must contain exactly one interrupted terminal event")
	}
	if len(events) == 0 || events[len(events)-1].Kind != "run.interrupted" || events[len(events)-1].Seq != run.LastSeq {
		t.Fatal("latest durable Run journal entry does not match interrupted Run projection")
	}
	active, err = store.store.ActiveRuns()
	if err != nil || len(active) != 0 {
		t.Fatal("recovery retained active Run before evidence")
	}
	// Product startup, not the fixture, must remove the exact old workspace.
	// The failure-only t.Cleanup above remains a bounded emergency fallback.
	for _, path := range []string{callbackDir, ready.CallbackRoot, ready.CallbackSocket} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("product recovery retained callback artifact or cannot establish absence")
		}
	}
	callbackIdentity = nil
	countRecoveryAudit := func() (int, int) {
		t.Helper()
		events, err := store.store.EventsForStream(runtime.StreamSystem, 0, 1000)
		if err != nil || len(events) == 1000 {
			t.Fatal("cannot establish bounded cleanup audit")
		}
		planned, completed := 0, 0
		for _, event := range events {
			if event.Kind != "browser_delegate.workspace_cleanup" {
				continue
			}
			var payload struct {
				RunID  string `json:"run_id"`
				Reason string `json:"reason"`
				Phase  string `json:"phase"`
			}
			if err := json.Unmarshal([]byte(event.Payload), &payload); err != nil {
				t.Fatal("invalid cleanup audit")
			}
			if payload.RunID != ready.RunID || payload.Reason != "recovery" {
				continue
			}
			switch payload.Phase {
			case "planned":
				planned++
			case "completed":
				completed++
			default:
				t.Fatal("failed or unknown recovery audit outcome")
			}
		}
		return planned, completed
	}
	planned, completed := countRecoveryAudit()
	if planned != 1 || completed != 1 {
		t.Fatal("missing unique durable recovery cleanup audit")
	}
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal("idempotent product workspace reconciliation failed")
	}
	p2, c2 := countRecoveryAudit()
	if p2 != planned || c2 != completed {
		t.Fatal("repeated reconciliation duplicated cleanup audit")
	}
	facts := struct {
		Qualification          string `json:"qualification"`
		Schema                 int    `json:"schema"`
		KilledDaemon           bool   `json:"daemon_sigkill"`
		PipeEOF                bool   `json:"chromium_and_observed_descendants_exited_before_cleanup"`
		Descendants            int    `json:"observed_descendants"`
		RunStatus              string `json:"run_status"`
		BrowserState           string `json:"browser_state"`
		ProfileDeleted         bool   `json:"ephemeral_profile_deleted"`
		RecoveryLaunches       int64  `json:"recovery_provider_launches"`
		POSTs                  int64  `json:"independent_local_posts"`
		GrantRevoked           bool   `json:"fixture_owned_grant_revoked"`
		ActiveRuns             int    `json:"residual_active_runs"`
		InterruptedEvents      int    `json:"matching_unique_interrupted_terminal_events"`
		RunErrorCategory       string `json:"run_error_category"`
		LatestJournal          string `json:"latest_run_journal_kind"`
		CallbackRootRemoved    bool   `json:"automatic_recovery_callback_root_removed"`
		CallbackSocketRemoved  bool   `json:"automatic_recovery_callback_socket_removed"`
		CallbackFixtureCleanup bool   `json:"fixture_removed_callback_before_pass"`
		RecoveryAuditEvents    int    `json:"recovery_planned_and_completed_events"`
		Scope                  string `json:"scope"`
	}{"isolated-real-daemon-crash-controlled-provider", 6, true, true, len(observed), run.Status, browser.State, true, provider.launches.Load(), posts.Load(), true, len(active), interruptedEvents, run.ErrorCategory, events[len(events)-1].Kind, true, true, false, planned + completed, "real-cdp-mock-keychain-no-login; controlled Provider tied to daemon identity; automatic product callback cleanup with durable audit; no native inference; no OS network sandbox claim"}
	data, err := json.MarshalIndent(facts, "", "  ")
	if err != nil || len(data) > 4096 {
		t.Fatal("invalid bounded crash evidence")
	}
	if err := os.WriteFile(filepath.Join(evidence, "p20-phase-c-crash.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

type p20PhaseCCrashReady struct {
	DaemonPID      int    `json:"daemon_pid"`
	BrowserPID     int    `json:"browser_pid"`
	BrowserID      string `json:"browser_id"`
	ProfileID      string `json:"profile_id"`
	RunID          string `json:"run_id"`
	DBPath         string `json:"db_path"`
	CallbackRoot   string `json:"callback_root"`
	CallbackSocket string `json:"callback_socket"`
}

// The controlled execution has no external CLI. Its actual host process is the
// signed child daemon itself; persisting that identity avoids inventing a PID
// and lets the production recovery verify its absence after SIGKILL.
type p20PhaseCCrashProvider struct {
	delegateLifecycleProvider
	launches atomic.Int64
}
type p20PhaseCCrashExecution struct {
	*delegateLifecycleExecution
	identity agentport.ProcessIdentity
}

func (e *p20PhaseCCrashExecution) Process() agentport.ProcessIdentity { return e.identity }
func (p *p20PhaseCCrashProvider) Start(ctx context.Context, spec agentport.StartSpec) (agentport.Execution, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", os.Getpid())
	if err != nil {
		return nil, err
	}
	if int(info.Proc.P_pid) != os.Getpid() || int(info.Eproc.Pgid) != os.Getpid() {
		return nil, fmt.Errorf("controlled crash Provider requires its own daemon process group")
	}
	e, err := p.delegateLifecycleProvider.Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	p.launches.Add(1)
	start := info.Proc.P_starttime
	return &p20PhaseCCrashExecution{e.(*delegateLifecycleExecution), agentport.ProcessIdentity{PID: os.Getpid(), GroupID: int(info.Eproc.Pgid), StartedAt: time.Unix(start.Sec, int64(start.Usec)*1000).UTC()}}, nil
}

func p20PhaseCCrashConfig(t *testing.T, root, binary string) (Config, *runtimeStoreAdapter, *p20PhaseCCrashProvider) {
	t.Helper()
	cfg := DefaultConfig()
	// mock_keychain governs Chromium only; isolate the daemon backend separately.
	cfg.Secrets = newMemorySecretStore()
	cfg.DataDir, cfg.RunDir = filepath.Join(root, "data"), filepath.Join(root, "run")
	cfg.RuntimeDB = filepath.Join(root, "runtime.db")
	cfg.MCPSocket, cfg.HostSocket = filepath.Join(cfg.RunDir, "mcp.sock"), filepath.Join(cfg.RunDir, "host.sock")
	cfg.Tunnel.Enabled = false
	cfg.Tunnel.TokenFile, cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "token"), filepath.Join(cfg.RunDir, "health.sock")
	cfg.LogFile = ""
	raw, err := OpenRuntimeStore(cfg.RuntimeDB)
	if err != nil {
		t.Fatal(err)
	}
	store := raw.(*runtimeStoreAdapter)
	provider := &p20PhaseCCrashProvider{delegateLifecycleProvider: delegateLifecycleProvider{launched: make(chan agentport.StartSpec, 4)}}
	cfg.Store = store
	cfg.Agents, err = NewAgentRuntime(store, map[string]agentport.Provider{"omp": provider}, 1)
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	cfg.BrowserBinary, cfg.BrowserTeamID, cfg.BrowserIdentifier = binary, "HXAV5ALQQG", "com.codebridge.chromium"
	cfg.BrowserProduct, cfg.BrowserProtocol = "Chrome", "1.3"
	cfg.BrowserMinBuild, cfg.BrowserMaxBuild = "154.0.8037.92", "154.0.8037.92"
	cfg.BrowserOSCryptMode, cfg.BrowserPolicy = "mock_keychain", BrowserPolicyAllow
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: executable, Provider: "omp", Model: "local/controlled-lifecycle-only", Thinking: "high"}
	return cfg, store, provider
}

func p20PhaseCCrashDaemon(t *testing.T, cfg Config) *Daemon {
	t.Helper()
	d, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if state := d.computerTCCGuard(); state == nil || !state.Safe {
		t.Fatal("passive TCC guard refused signed crash fixture")
	}
	return d
}

func p20PhaseCRunDaemon(t *testing.T, d *Daemon) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	stop := func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("isolated daemon Run: %v", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("isolated daemon did not drain")
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		// A crash leaves Unix socket pathnames behind. Only a successful real
		// authenticated MCP handshake proves this new Run passed startup recovery.
		probeCtx, probeCancel := context.WithTimeout(ctx, 300*time.Millisecond)
		_, probeErr := ListMCPTools(probeCtx, d.cfg.MCPSocket, d.token)
		probeCancel()
		if probeErr == nil {
			return stop
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("isolated daemon startup: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			stop()
			t.Fatal("isolated daemon startup timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func p20PhaseCCrashChild(t *testing.T, binary, evidence string) {
	t.Helper()
	root := os.Getenv("CODEBRIDGE_PHASE_C_CRASH_ROOT")
	if !filepath.IsAbs(root) {
		t.Fatal("owned crash root required")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatal("invalid owned crash root")
	}
	siteURL, proxyURL := os.Getenv("CODEBRIDGE_PHASE_C_CRASH_SITE"), os.Getenv("CODEBRIDGE_PHASE_C_CRASH_PROXY")
	for _, raw := range []string{siteURL, proxyURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			t.Fatal("exact parent-owned loopback endpoints required")
		}
	}
	cfg, store, provider := p20PhaseCCrashConfig(t, root, binary)
	now := time.Now()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_crash", Name: "crash", Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: "ses_crash", ProjectID: "prj_crash", CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	d := p20PhaseCCrashDaemon(t, cfg)
	engine, ok := d.newBrowserEngine().(*cdpBrowser)
	if !ok {
		t.Fatal("not real CDP engine")
	}
	engine.testHostResolverRules = "MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"
	engine.testProxyServer = proxyURL
	siteParsed, _ := url.Parse(siteURL)
	engine.testProxyBypass = "<-loopback>;" + siteParsed.Host
	stderr, err := os.OpenFile(filepath.Join(evidence, "crash-chromium.stderr.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	engine.testStderr = &p20PhaseCBoundedStderr{file: stderr, remaining: 64 << 10}
	d.newBrowserEngineForTests = func() browserEngine { return engine }
	stop := p20PhaseCRunDaemon(t, d)
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	record, cerr := d.startBrowserSession(ctx, "ses_crash", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("real browser refused: %s/%s", cerr.Category, cerr.Reason)
	}
	profile, err := store.GetBrowserProfile(record.ProfileID)
	if err != nil || profile.Kind != "ephemeral" {
		t.Fatal("not fresh ephemeral profile")
	}
	site, err := canonicalBrowserSite(siteURL)
	if err != nil {
		t.Fatal(err)
	}
	selector, err := encodeBrowserSelector(record.ProfileID, site)
	if err != nil {
		t.Fatal(err)
	}
	projectTestGrant(t, store, "gr_crash", verbBrowserBrowse, selector, "ses_crash", "prj_crash", runtime.ScopeSession)
	d.cfg.BrowserPolicy = BrowserPolicyAsk
	spec := AgentStartSpec{SessionID: "ses_crash", ProjectID: "prj_crash", Role: "browser_executor", Task: "Controlled crash operation on owned local fixture", TimeoutSeconds: 60, IdempotencyKey: "phase-c-physical-crash", BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: site}
	policySpec := spec
	policySpec.Provider, policySpec.Autonomy = "omp", "browser-only"
	projectTestRule(t, store, "crash_allow", "allow", "agent.start", agentSelector(policySpec))
	server := mcp.NewServer(&mcp.Implementation{Name: "phase-c-crash-admission", Version: "test"}, nil)
	d.registerAgentTools(server, CallerLocalMCP)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "phase-c-crash-parent", Version: "test"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	args, _ := json.Marshal(spec)
	var arguments map[string]any
	if err := json.Unmarshal(args, &arguments); err != nil {
		t.Fatal(err)
	}
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "agent_start", Arguments: arguments})
	if err != nil || result.IsError {
		t.Fatal("actual MCP crash Run admission refused")
	}
	encoded, err := json.Marshal(result.StructuredContent)
	var admitted agentOutput
	if err != nil || json.Unmarshal(encoded, &admitted) != nil || admitted.Run == nil {
		t.Fatal("missing admitted crash Run")
	}
	var execution agentport.StartSpec
	select {
	case execution = <-provider.launched:
	case <-ctx.Done():
		t.Fatal("controlled Provider not dispatched")
	}
	if execution.RunID != admitted.Run.ID {
		t.Fatal("mismatched Run dispatch")
	}
	socket, token := p20CallbackTransport(t, execution)
	call := func(tool string, args map[string]any) json.RawMessage {
		args["session_id"], args["browser_session_id"] = "ses_crash", record.ID
		result, err := ProbeMCP(ctx, socket, token, tool, args)
		if err != nil || result.IsError {
			t.Fatalf("controlled crash callback refused: %s", tool)
		}
		return result.Structured
	}
	call("browser_navigate", map[string]any{"url": siteURL + "/"})
	d.browser.mu.Lock()
	pageID := d.browser.engines[record.ID].pageID
	d.browser.mu.Unlock()
	observeAction := func() map[string]any {
		var observation observationOutput
		if err := json.Unmarshal(call("browser_observe", map[string]any{"page_id": pageID}), &observation); err != nil {
			t.Fatal("missing real observation")
		}
		for _, target := range observation.Targets {
			if target.Name == "Commit crash operation" {
				return map[string]any{"page_id": observation.PageID, "observation_id": observation.ObservationID, "actions": []browserAction{{Kind: "click", Ref: target.Ref}}}
			}
		}
		t.Fatal("real DOM commit target absent")
		return nil
	}
	call("browser_act", observeAction())
	// Leave a fresh actionable observation and a running finite Run at death.
	call("browser_navigate", map[string]any{"url": siteURL + "/"})
	_ = observeAction()
	if err := d.recoverBrowserDelegateWorkspaces(); err != nil {
		t.Fatal("live workspace reconciliation failed")
	}
	// A successful callback after reconciliation proves the live lease/socket
	// was preserved; this observes only, and does not repeat the POST action.
	_ = observeAction()
	deadline := time.Now().Add(5 * time.Second)
	for {
		run, err := store.store.GetRun(admitted.Run.ID)
		if err == nil && run.Status == runtime.RunRunning && run.ProcessPID == os.Getpid() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("controlled Run identity not durable")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ready := p20PhaseCCrashReady{DaemonPID: os.Getpid(), BrowserPID: engine.PID(), BrowserID: record.ID, ProfileID: record.ProfileID, RunID: admitted.Run.ID, DBPath: filepath.Join(root, "runtime.db"), CallbackRoot: execution.Root, CallbackSocket: socket}
	data, err := json.Marshal(ready)
	if err != nil || len(data) > 4096 {
		t.Fatal("invalid bounded ready metadata")
	}
	if err := os.WriteFile(filepath.Join(root, "ready.tmp"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "ready.tmp"), filepath.Join(root, "ready.json")); err != nil {
		t.Fatal(err)
	}
	<-ctx.Done()
	t.Fatal("parent did not crash owned child before finite deadline")
}

type p20PhaseCProcess struct {
	PID     int
	Started time.Time
}

func p20PhaseCProcessAlive(p p20PhaseCProcess) bool {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", p.PID)
	if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.ENOENT) {
		return false
	}
	if err != nil {
		return !errors.Is(syscall.Kill(p.PID, 0), syscall.ESRCH)
	}
	start := info.Proc.P_starttime
	return int(info.Proc.P_pid) == p.PID && info.Proc.P_stat != 5 && p.Started.Equal(time.Unix(start.Sec, int64(start.Usec)*1000).UTC())
}
func p20PhaseCAnyAlive(processes []p20PhaseCProcess) bool {
	for _, p := range processes {
		if p20PhaseCProcessAlive(p) {
			return true
		}
	}
	return false
}
func p20PhaseCOwnedDescendants(t *testing.T, parent int) []p20PhaseCProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Only PIDs and parent PIDs, never command arguments or environment.
	data, err := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		t.Error("cannot observe owned process descendants")
		return nil
	}
	parents := make(map[int]int)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, e1 := strconv.Atoi(fields[0])
		ppid, e2 := strconv.Atoi(fields[1])
		if e1 == nil && e2 == nil {
			parents[pid] = ppid
		}
	}
	owned := map[int]bool{parent: true}
	for changed := true; changed; {
		changed = false
		for pid, ppid := range parents {
			if !owned[pid] && owned[ppid] {
				owned[pid] = true
				changed = true
			}
		}
	}
	var result []p20PhaseCProcess
	for pid := range owned {
		if pid == parent {
			continue
		}
		info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil || int(info.Proc.P_pid) != pid {
			continue
		}
		start := info.Proc.P_starttime
		result = append(result, p20PhaseCProcess{pid, time.Unix(start.Sec, int64(start.Usec)*1000).UTC()})
	}
	return result
}

// Paths originate only in this child's actual controlled StartSpec and callback
// transport, and must match the existing broker's exact private layout.
func p20PhaseCCallbackOwnership(t *testing.T, runDir, root, socket string) (string, os.FileInfo) {
	t.Helper()
	canonicalRunDir, err := filepath.EvalSymlinks(runDir)
	if err != nil {
		t.Fatal("owned RunDir unavailable")
	}
	canonicalTmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		t.Fatal("canonical temporary directory unavailable")
	}
	sum := sha256.Sum256([]byte(canonicalRunDir))
	namespace := filepath.Join(canonicalTmp, fmt.Sprintf("cbw-%d-%s", os.Getuid(), hex.EncodeToString(sum[:12])))
	dir := filepath.Dir(root)
	name := filepath.Base(dir)
	_, hexErr := hex.DecodeString(strings.TrimPrefix(name, "w-"))
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || filepath.Dir(dir) != namespace || len(name) != 18 || !strings.HasPrefix(name, "w-") || hexErr != nil || filepath.Base(root) != "root" || socket != filepath.Join(dir, "mcp.sock") {
		t.Fatal("ready callback paths do not match exact broker-owned layout")
	}
	var identity os.FileInfo
	for _, path := range []string{dir, root, socket} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal("recorded callback path missing before crash")
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != uint32(os.Getuid()) || info.Mode()&os.ModeSymlink != 0 {
			t.Fatal("recorded callback path is not owned")
		}
		if path == socket {
			if info.Mode()&os.ModeSocket == 0 {
				t.Fatal("recorded callback endpoint is not a socket")
			}
		} else if !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatal("recorded callback directory is not private 0700")
		}
		if path == dir {
			identity = info
		}
	}
	return dir, identity
}

func p20PhaseCRemoveCallback(dir string, identity os.FileInfo) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if identity == nil || !os.SameFile(info, identity) || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return errors.New("recorded callback directory identity changed; preserving it")
	}
	return os.RemoveAll(dir)
}

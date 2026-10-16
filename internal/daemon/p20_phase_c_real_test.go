package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// This is isolated, no-login, real-CDP lifecycle qualification with a controlled
// Provider. It is neither native inference evidence nor production OSCrypt proof.
// The separate explicit no-Keychain opt-in does not change the product default.
func TestP20PhaseCRealLifecycle(t *testing.T) {
	if os.Getenv("CODEBRIDGE_RUN_P20_PHASE_C") != "1" {
		t.Skip("requires CODEBRIDGE_RUN_P20_PHASE_C=1")
	}
	if os.Getenv("CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE") != "1" {
		t.Fatal("requires explicit CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE=1; never launch with login_keychain")
	}
	binary, evidence := os.Getenv("CODEBRIDGE_PHASE_C_BINARY"), os.Getenv("CODEBRIDGE_PHASE_C_EVIDENCE")
	if binary == "" || evidence == "" || !filepath.IsAbs(binary) || !filepath.IsAbs(evidence) {
		t.Fatal("absolute CODEBRIDGE_PHASE_C_BINARY and CODEBRIDGE_PHASE_C_EVIDENCE required")
	}
	if variant := os.Getenv("CODEBRIDGE_PHASE_C_RENDERER_VARIANT"); variant != "" && variant != "standard" {
		t.Fatal("unknown isolated renderer variant")
	}
	if err := os.MkdirAll(evidence, 0o700); err != nil {
		t.Fatal("cannot create isolated evidence directory")
	}
	for _, mode := range []string{"cancel", "timeout", "revoke_regrant", "session_archive", "queue_deadline", "interruption"} {
		t.Run(mode, func(t *testing.T) { p20PhaseCRealCase(t, binary, evidence, mode) })
	}
}

func p20PhaseCRealCase(t *testing.T, binary, evidence, mode string) {
	t.Helper()
	var posts atomic.Int64
	var proxyDenials atomic.Int64
	// No forwarding, dialing, or CONNECT tunneling exists in this handler.
	denyProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxyDenials.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(denyProxy.Close)
	proxyRequest, err := http.NewRequest(http.MethodConnect, denyProxy.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	proxyResponse, err := denyProxy.Client().Do(proxyRequest)
	if err != nil {
		t.Fatal("owned deny proxy contract request failed")
	}
	proxyResponse.Body.Close()
	if proxyResponse.StatusCode != http.StatusForbidden || proxyDenials.Load() != 1 {
		t.Fatal("owned proxy did not reject CONNECT")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/commit" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			posts.Add(1)
			fmt.Fprint(w, "<!doctype html><title>Committed</title><p>Local operation committed</p>")
			return
		}
		fmt.Fprint(w, `<!doctype html><title>Phase C isolated local fixture</title><form method="POST" action="/commit"><button type="submit">Commit local operation</button></form>`)
	}))
	t.Cleanup(server.Close)
	fixtureURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxyBypass := "<-loopback>;" + fixtureURL.Host
	baseline, store, _, in := projectDaemonFixture(t)
	provider := &delegateLifecycleProvider{launched: make(chan agentport.StartSpec, 8)}
	raw, err := NewAgentRuntime(store, map[string]agentport.Provider{"omp": provider}, 1)
	if err != nil {
		t.Fatal(err)
	}
	agents := raw.(*agentRuntimeAdapter)
	t.Cleanup(func() { _ = agents.Close() })
	cfg := baseline.cfg
	cfg.Agents = agents
	cfg.BrowserBinary = binary
	cfg.BrowserTeamID, cfg.BrowserIdentifier = "HXAV5ALQQG", "com.codebridge.chromium"
	cfg.BrowserProduct, cfg.BrowserProtocol = "Chrome", "1.3"
	cfg.BrowserMinBuild, cfg.BrowserMaxBuild = "154.0.8037.92", "154.0.8037.92"
	cfg.BrowserOSCryptMode = "mock_keychain"
	cfg.BrowserPolicy = BrowserPolicyAllow
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: executable, Provider: "omp", Model: "local/controlled-lifecycle-only", Thinking: "high"}
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The only constructor hook adds test-only DNS/deny-proxy restrictions and
	// bounded stderr capture. No inherited OS network sandbox is claimed.
	const resolverRules = "MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"
	// Capture the product constructor before installing the single-session hook:
	// child argv assertions must validate its actual configured OSCrypt binding.
	realEngine, ok := d.newBrowserEngine().(*cdpBrowser)
	if !ok {
		t.Fatal("production constructor did not return real CDP engine")
	}
	realEngine.testHostResolverRules = resolverRules
	realEngine.testProxyServer = denyProxy.URL
	realEngine.testProxyBypass = proxyBypass
	realEngine.testDisableAperitifHelpers = os.Getenv("CODEBRIDGE_PHASE_C_RENDERER_VARIANT") == "standard"
	stderrFile, err := os.OpenFile(filepath.Join(evidence, "real-chromium-"+mode+".stderr.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal("cannot create owned Chromium stderr evidence")
	}
	// Registered before browser shutdown below: LIFO cleanup closes Chromium
	// (and drains its stderr copier) before closing this fixture-owned file.
	t.Cleanup(func() {
		if err := stderrFile.Close(); err != nil {
			t.Error("cannot close Chromium stderr evidence")
		}
	})
	realEngine.testStderr = &p20PhaseCBoundedStderr{file: stderrFile, remaining: 64 << 10}
	d.newBrowserEngineForTests = func() browserEngine { return realEngine }
	if state := d.computerTCCGuard(); state == nil || !state.Safe {
		t.Fatal("real passive TCC guard refused; launch the signed fixture through isolated launchd")
	}
	t.Cleanup(func() { d.shutdownBrowser(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	record, cerr := d.startBrowserSession(ctx, in.SessionID, string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("real default-broker launch refused: %s/%s: %.2048s", cerr.Category, cerr.Reason, cerr.Detail)
	}
	profilePath := browserProfileDir(cfg.DataDir, record.ProfileID)
	profile, err := store.GetBrowserProfile(record.ProfileID)
	if err != nil || profile.Kind != "ephemeral" {
		t.Fatal("qualification did not acquire a fresh ephemeral profile")
	}
	d.browser.mu.Lock()
	open := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	engine, ok := open.engine.(*cdpBrowser)
	if !ok {
		t.Fatal("default broker did not create real CDP engine")
	}
	// Inspect the launched child's argv in memory, retaining only allowlisted
	// booleans rather than paths, tokens, or an argument dump in evidence.
	engine.mu.Lock()
	child := engine.cmd
	var mockKeychainFlag, proxyFlag, resolverFlag, noProxyFlag, quicDisabled, nonProxiedUDPDisabled, sandboxDisabled, proxyBypassFlag, backgroundNetworkingDisabled bool
	if child != nil {
		for _, arg := range child.Args {
			switch arg {
			case "--use-mock-keychain":
				mockKeychainFlag = true
			case "--proxy-server=" + denyProxy.URL:
				proxyFlag = true
			case "--proxy-bypass-list=" + proxyBypass:
				proxyBypassFlag = true
			case "--disable-background-networking":
				backgroundNetworkingDisabled = true
			case "--no-proxy-server":
				noProxyFlag = true
			case "--disable-quic":
				quicDisabled = true
			case "--force-webrtc-ip-handling-policy=disable_non_proxied_udp":
				nonProxiedUDPDisabled = true
			case "--no-sandbox", "--disable-setuid-sandbox":
				sandboxDisabled = true
			case "--host-resolver-rules=" + resolverRules:
				resolverFlag = true
			}
		}
	}
	engine.mu.Unlock()
	if !mockKeychainFlag || !proxyFlag || !resolverFlag || noProxyFlag || !quicDisabled || !nonProxiedUDPDisabled || sandboxDisabled || !proxyBypassFlag || !backgroundNetworkingDisabled {
		t.Fatal("real child missing no-Keychain/DNS/deny-proxy restrictions or disabling native sandbox")
	}
	site, err := canonicalBrowserSite(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	selector, err := encodeBrowserSelector(record.ProfileID, site)
	if err != nil {
		t.Fatal(err)
	}
	grantIDs := []string{"gr_phase_c_browse", "gr_phase_c_replacement"}
	t.Cleanup(func() {
		if err := store.store.Update(func(tx *runtime.Tx) error {
			for _, id := range grantIDs {
				g, e := tx.GetGrant(id)
				if e != nil {
					continue
				}
				g.RevokedAt = time.Now()
				if e := tx.PutGrant(*g); e != nil {
					return e
				}
			}
			return nil
		}); err != nil {
			t.Error("fixture grant cleanup failed")
		}
	})
	projectTestGrant(t, store, grantIDs[0], verbBrowserBrowse, selector, in.SessionID, in.ProjectID, runtime.ScopeSession)
	d.cfg.BrowserPolicy = BrowserPolicyAsk
	spec := AgentStartSpec{SessionID: in.SessionID, ProjectID: in.ProjectID, Role: "browser_executor", Task: "Controlled lifecycle: use only the isolated local DOM", TimeoutSeconds: 60, IdempotencyKey: "phase-c-" + mode, BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: site}
	if mode == "timeout" {
		spec.TimeoutSeconds = 12
	}
	var queuedSpec AgentStartSpec
	if mode == "queue_deadline" {
		// Internal queue-only qualification: pre-admitted before the live lease,
		// then started directly behind it. This does NOT claim queued MCP admission.
		queuedSpec = spec
		queuedSpec.IdempotencyKey, queuedSpec.TimeoutSeconds = "phase-c-queued", 2
		if e := d.prepareAgentStart(CallerLocalMCP, &queuedSpec); e != nil {
			t.Fatal(e)
		}
	}
	admissionServer := mcp.NewServer(&mcp.Implementation{Name: "phase-c-parent-admission", Version: "test"}, nil)
	d.registerAgentTools(admissionServer, CallerLocalMCP)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := admissionServer.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal("cannot connect actual agent MCP server")
	}
	defer serverSession.Close()
	admissionClient := mcp.NewClient(&mcp.Implementation{Name: "phase-c-parent", Version: "test"}, nil)
	clientSession, err := admissionClient.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal("cannot connect actual agent MCP client")
	}
	defer clientSession.Close()
	policySpec := spec
	policySpec.Provider, policySpec.Autonomy = "omp", "browser-only"
	roleSelector := agentSelector(policySpec)
	projectTestRule(t, store, "phase_c_operator_agent_start", "deny", "agent.start", roleSelector)
	admit := func() *mcp.CallToolResult {
		t.Helper()
		encoded, e := json.Marshal(spec)
		if e != nil {
			t.Fatal(e)
		}
		var arguments map[string]any
		if e := json.Unmarshal(encoded, &arguments); e != nil {
			t.Fatal(e)
		}
		result, e := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: "agent_start", Arguments: arguments})
		if e != nil {
			t.Fatal("actual agent_start MCP transport failed")
		}
		return result
	}
	if result := admit(); !result.IsError {
		t.Fatal("explicit v2 deny allowed agent_start")
	}
	select {
	case <-provider.launched:
		t.Fatal("denied MCP admission dispatched Provider")
	default:
	}
	projectTestRule(t, store, "phase_c_operator_agent_start", "allow", "agent.start", roleSelector)
	result := admit()
	if result.IsError {
		t.Fatal("explicit v2 allow refused agent_start")
	}
	encoded, err := json.Marshal(result.StructuredContent)
	var admitted agentOutput
	if err != nil || json.Unmarshal(encoded, &admitted) != nil || admitted.Run == nil {
		t.Fatal("agent_start omitted durable Run")
	}
	run := *admitted.Run
	var execution agentport.StartSpec
	select {
	case execution = <-provider.launched:
		if execution.RunID != run.ID {
			t.Fatal("MCP admission launched mismatched Run")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("allowed MCP admission did not dispatch Provider")
	}
	// Restore immutable admission through its existing idempotency lookup, for
	// terminal replay assertions; this is not a second admission or dispatch.
	if e := d.prepareAgentStart(CallerLocalMCP, &spec); e != nil {
		t.Fatal(e)
	}
	var queuedID string
	if mode == "queue_deadline" {
		q, e := agents.Start(ctx, queuedSpec)
		if e != nil {
			t.Fatal(e)
		}
		queuedID = q.ID
	}
	socket, token := p20CallbackTransport(t, execution)
	tools, toolErr := ListMCPTools(ctx, socket, token)
	if toolErr != nil || len(tools) != len(browserOnlyToolNames) {
		t.Fatal("private callback did not expose exactly six tools")
	}
	seenTools := make(map[string]bool, len(tools))
	for _, name := range tools {
		if !browserOnlyTool(name) || seenTools[name] {
			t.Fatal("private callback exposed unexpected or duplicate tool")
		}
		seenTools[name] = true
	}
	for _, name := range browserOnlyToolNames {
		if !seenTools[name] {
			t.Fatal("private callback omitted required browser-only tool")
		}
	}
	call := func(tool string, args map[string]any, refused bool) json.RawMessage {
		t.Helper()
		args["session_id"], args["browser_session_id"] = spec.SessionID, spec.BrowserSessionID
		result, e := ProbeMCP(ctx, socket, token, tool, args)
		if refused {
			if e == nil && !result.IsError {
				t.Fatal("negative callback unexpectedly accepted")
			}
			return nil
		}
		if e != nil || result.IsError {
			t.Fatalf("controlled callback %s failed: transport=%.1024s structured=%.2048s", tool, fmt.Sprint(e), result.Structured)
		}
		return result.Structured
	}
	call("browser_navigate", map[string]any{"url": server.URL + "/"}, false)
	observe := func() observationOutput {
		t.Helper()
		var out observationOutput
		if e := json.Unmarshal(call("browser_observe", map[string]any{"page_id": open.pageID}, false), &out); e != nil || out.ObservationID == "" {
			t.Fatal("missing real DOM observation")
		}
		return out
	}
	old := observe()
	fresh := observe()
	action := func(obs observationOutput) map[string]any {
		t.Helper()
		for _, target := range obs.Targets {
			if target.Name == "Commit local operation" {
				return map[string]any{"page_id": obs.PageID, "observation_id": obs.ObservationID, "actions": []browserAction{{Kind: "click", Ref: target.Ref}}}
			}
		}
		t.Fatal("real DOM button absent")
		return nil
	}
	assertPosts := func(want int64) {
		t.Helper()
		if posts.Load() != want {
			t.Fatalf("independent local POST oracle: got %d want %d", posts.Load(), want)
		}
	}
	assertPosts(0)
	call("browser_act", action(old), true)
	assertPosts(0)
	call("browser_act", action(fresh), false)
	deadline := time.Now().Add(5 * time.Second)
	for posts.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assertPosts(1)
	call("browser_act", action(fresh), true)
	assertPosts(1)
	// Leave a real actionable observation in the old callback for the terminal
	// negative: refusal must occur before another POST can be dispatched.
	call("browser_navigate", map[string]any{"url": server.URL + "/"}, false)
	pending := action(observe())
	switch mode {
	case "cancel":
		if e := agents.Cancel(run.ID); e != nil {
			t.Fatal(e)
		}
	case "timeout":
		// Real admission-through-execution timer; do not edit persisted deadlines.
	case "revoke_regrant":
		if e := store.store.Update(func(tx *runtime.Tx) error {
			g, e := tx.GetGrant(grantIDs[0])
			if e != nil {
				return e
			}
			g.RevokedAt = time.Now()
			return tx.PutGrant(*g)
		}); e != nil {
			t.Fatal(e)
		}
		projectTestGrant(t, store, grantIDs[1], verbBrowserBrowse, selector, in.SessionID, in.ProjectID, runtime.ScopeSession)
		call("browser_act", pending, true)
	case "session_archive":
		if e := store.store.Update(func(tx *runtime.Tx) error {
			s, e := tx.GetSession(in.SessionID)
			if e != nil {
				return e
			}
			s.Status = runtime.SessionArchived
			return tx.PutSession(*s)
		}); e != nil {
			t.Fatal(e)
		}
		call("browser_act", pending, true)
	case "queue_deadline":
		terminal, e := agents.manager.Wait(ctx, queuedID)
		if e != nil || terminal.Status != runtime.RunCancelled || terminal.ErrorCategory != "deadline_before_execution" || !terminal.StartedAt.IsZero() {
			t.Fatal("queue deadline dispatched or lost durable reason")
		}
		if d.delegateForBrowser(record.ID) == nil {
			t.Fatal("queue expiry disturbed active lease")
		}
		assertPosts(1)
		if e := agents.Cancel(run.ID); e != nil {
			t.Fatal(e)
		}
	case "interruption":
		// Orderly interruption exercises the same owned-resource teardown. Crash
		// restart/no-authority-replay remains covered by runengine's durable test.
		if e := agents.Close(); e != nil {
			t.Fatal(e)
		}
	}
	terminal, err := agents.manager.Wait(ctx, run.ID)
	if err != nil || !terminal.Status.Terminal() {
		t.Fatal("Run did not drain")
	}
	if mode == "timeout" && terminal.Status != runtime.RunTimeout {
		t.Fatal("running timer did not produce timeout")
	}
	if mode != "timeout" && terminal.Status != runtime.RunCancelled && terminal.Status != runtime.RunInterrupted {
		t.Fatal("Run terminal classification mismatch")
	}
	call("browser_act", pending, true)
	if _, e := ListMCPTools(ctx, socket, token); e == nil {
		t.Fatal("terminal callback remained live")
	}
	if _, e := os.Stat(execution.Root); !os.IsNotExist(e) {
		t.Fatal("terminal ack preceded root cleanup")
	}
	if d.delegateForBrowser(record.ID) != nil {
		t.Fatal("terminal lease survived")
	}
	assertPosts(1)
	replay := spec
	if mode != "session_archive" {
		if e := d.prepareAgentStart(CallerLocalMCP, &replay); e != nil {
			t.Fatal("immutable replay refused")
		}
	}
	prior, err := agents.Lookup(replay)
	if err != nil || prior == nil || prior.ID != run.ID || replay.AuthorityDescriptor != spec.AuthorityDescriptor || !replay.Deadline.Equal(spec.Deadline) {
		t.Fatal("replay changed original admission")
	}
	select {
	case <-provider.launched:
		t.Fatal("negative lifecycle dispatched another Provider execution")
	default:
	}
	inspected, err := store.store.InspectRun(ctx, runtime.RunInspectArgs{RunID: run.ID, Limit: 100}, func(s string) string { return s })
	if err != nil || inspected.Run.Status != string(terminal.Status) || inspected.DelegatedAuthority == nil {
		t.Fatal("inspector missing terminal delegated facts")
	}
	events, err := store.store.EventsForStream(runtime.StreamRun(run.ID), 0, 100)
	if err != nil || len(events) < 4 {
		t.Fatal("missing durable lifecycle/callback journal")
	}
	kinds := make([]string, 0, len(events))
	terminalEvents, matchingTerminalEvents := 0, 0
	for _, event := range events {
		kinds = append(kinds, event.Kind)
		switch event.Kind {
		case "run.completed", "run.failed", "run.cancelled", "run.timeout", "run.interrupted":
			terminalEvents++
			if event.Kind == "run."+string(terminal.Status) {
				matchingTerminalEvents++
			}
		}
	}
	if terminalEvents != 1 || matchingTerminalEvents != 1 {
		t.Fatal("Run journal must contain exactly one matching terminal event")
	}
	// Session archive invalidates authority but does not remove owner-stop rights.
	engine.mu.Lock()
	process := engine.cmd
	engine.mu.Unlock()
	if _, e := d.stopBrowser(ctx, record.ID, in.SessionID); e != nil {
		t.Fatal("real broker stop failed")
	}
	if _, e := os.Stat(profilePath); !os.IsNotExist(e) {
		t.Fatal("fresh ephemeral profile survived browser stop")
	}
	// A nonnil ProcessState proves Wait completed, including a signal exit.
	if process == nil || process.ProcessState == nil {
		t.Fatal("real Chromium did not exit on broker stop")
	}
	assertPosts(1)
	// Verify cleanup before writing success evidence, not just in t.Cleanup.
	ownedGrantIDs := grantIDs[:1]
	if mode == "revoke_regrant" {
		ownedGrantIDs = grantIDs
	}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		for _, id := range ownedGrantIDs {
			g, err := tx.GetGrant(id)
			if err != nil {
				return err
			}
			g.RevokedAt = time.Now()
			if err := tx.PutGrant(*g); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal("cannot revoke fixture-owned grants before evidence")
	}
	for _, id := range ownedGrantIDs {
		g, err := store.store.GetGrant(id)
		if err != nil || g.RevokedAt.IsZero() {
			t.Fatal("fixture-owned live grant remained after cleanup")
		}
	}
	activeRuns, err := store.store.ActiveRuns()
	if err != nil || len(activeRuns) != 0 {
		t.Fatal("fixture retained active Runs after terminal cleanup")
	}
	// Whitelist only bounded facts; never persist callback tokens, args, paths,
	// full descriptors, task text, raw inspector payloads, or browser contents.
	facts := struct {
		Mode                     string   `json:"mode"`
		Qualification            string   `json:"qualification"`
		NativeInference          bool     `json:"native_inference"`
		OSCrypt                  string   `json:"oscrypt"`
		BrowserBuild             string   `json:"browser_build"`
		RunStatus                string   `json:"run_status"`
		QueuedDeadline           bool     `json:"queued_deadline"`
		POSTs                    int64    `json:"independent_local_posts"`
		JournalKinds             []string `json:"run_journal_kinds"`
		InspectorState           string   `json:"inspector_authority_state"`
		Cleanup                  bool     `json:"callback_root_lease_profile_browser_closed"`
		NetworkConstructor       string   `json:"test_only_network_constructor"`
		MockKeychainArg          bool     `json:"child_use_mock_keychain"`
		DenyProxyArg             bool     `json:"child_local_deny_proxy"`
		ResolverArg              bool     `json:"child_loopback_resolver_only"`
		Admission                string   `json:"first_run_admission"`
		QueueScope               string   `json:"queue_evidence_scope"`
		ProxyRejectedCONNECT     bool     `json:"owned_proxy_rejected_connect"`
		NativeSandboxNotDisabled bool     `json:"native_sandbox_not_disabled_by_argv"`
		OSNetworkSandbox         bool     `json:"os_network_sandbox"`
		IndependentKeychainTrace bool     `json:"independent_keychain_trace"`
		OwnedGrantsRevoked       bool     `json:"fixture_owned_grants_revoked"`
		ActiveRuns               int      `json:"residual_active_runs"`
		TerminalEvents           int      `json:"matching_unique_terminal_events"`
		RequestedStandardHelper  bool     `json:"requested_standard_helper_not_runtime_path_proof"`
	}{mode, "isolated-no-login-real-cdp-controlled-provider", false, "mock_keychain", cfg.BrowserMinBuild, string(terminal.Status), queuedID != "", posts.Load(), kinds, inspected.DelegatedAuthority.State, true, "real-cdp-dns-deny-proxy-only", mockKeychainFlag, proxyFlag, resolverFlag, "registered-local-mcp-v2-deny-then-allow", "internal-pre-admitted-only-not-queued-mcp-admission", proxyDenials.Load() >= 1, !sandboxDisabled, false, false, true, len(activeRuns), matchingTerminalEvents, realEngine.testDisableAperitifHelpers}
	data, err := json.MarshalIndent(facts, "", "  ")
	if err != nil || len(data) > 8192 {
		t.Fatal("evidence exceeds bounded schema")
	}
	if e := os.WriteFile(filepath.Join(evidence, "p20-phase-c-"+mode+".json"), append(data, '\n'), 0o600); e != nil {
		t.Fatal("cannot write sanitized evidence")
	}
}

// Chrome diagnostics here come only from the isolated no-login test process.
// Bound retained bytes without blocking its stderr pipe once the cap is hit.
type p20PhaseCBoundedStderr struct {
	file      *os.File
	remaining int
}

func (w *p20PhaseCBoundedStderr) Write(p []byte) (int, error) {
	written := len(p)
	if len(p) > w.remaining {
		p = p[:w.remaining]
	}
	if len(p) != 0 {
		n, err := w.file.Write(p)
		w.remaining -= n
		if err != nil {
			return n, err
		}
	}
	return written, nil
}

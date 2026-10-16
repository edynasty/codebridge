package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// This gate qualifies the existing six-tool delegation with real Chromium and
// synthetic in-memory credentials, not Keychain/login_keychain or inference.
func TestP20PhaseDRealSyntheticCredentialBoundary(t *testing.T) {
	if os.Getenv("CODEBRIDGE_RUN_P20_PHASE_D") != "1" {
		t.Skip("requires explicit isolated Phase D opt-in")
	}
	if os.Getenv("CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE") != "1" {
		t.Fatal("explicit no-Keychain mode required")
	}
	binary, evidence := os.Getenv("CODEBRIDGE_PHASE_C_BINARY"), os.Getenv("CODEBRIDGE_PHASE_C_EVIDENCE")
	if !filepath.IsAbs(binary) || !filepath.IsAbs(evidence) {
		t.Fatal("absolute owned browser and evidence paths required")
	}
	if err := os.MkdirAll(evidence, 0700); err != nil {
		t.Fatal(err)
	}
	var posts, accepted atomic.Int64
	var processed atomic.Int64
	const username = "synthetic-phase-d-user"
	const password = "synthetic-phase-d-pass-4Hm9!"
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/commit" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			posts.Add(1)
			if r.ParseForm() == nil && r.Form.Get("u") == username && r.Form.Get("p") == password {
				accepted.Add(1)
			}
			processed.Add(1)
			fmt.Fprint(w, "<!doctype html><title>Committed</title><p>LOCAL_SYNTHETIC_LOGIN_OK</p>")
			return
		}
		fmt.Fprint(w, `<!doctype html><title>Synthetic login</title><form method="POST" action="/commit"><label for="u">User</label><input id="u" name="u" type="text"><label for="p">Secret</label><input id="p" name="p" type="password"><button type="submit">Commit synthetic login</button></form><div id="reflect"></div><script>for(const id of ['u','p']) document.getElementById(id).addEventListener('input',()=>{document.getElementById('reflect').textContent=document.getElementById('u').value+' '+document.getElementById('p').value;});</script>`)
	}))
	t.Cleanup(site.Close)
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(deny.Close)
	target, err := url.Parse(site.URL)
	if err != nil {
		t.Fatal(err)
	}
	baseline, store, _, in := projectDaemonFixture(t)
	provider := &delegateLifecycleProvider{launched: make(chan agentport.StartSpec, 2)}
	raw, err := NewAgentRuntime(store, map[string]agentport.Provider{"omp": provider}, 1)
	if err != nil {
		t.Fatal(err)
	}
	agents := raw.(*agentRuntimeAdapter)
	t.Cleanup(func() { _ = agents.Close() })
	cfg := baseline.cfg
	cfg.Agents = agents
	cfg.BrowserBinary, cfg.BrowserTeamID, cfg.BrowserIdentifier = binary, "HXAV5ALQQG", "com.codebridge.chromium"
	cfg.BrowserProduct, cfg.BrowserProtocol = "Chrome", "1.3"
	cfg.BrowserMinBuild, cfg.BrowserMaxBuild = "154.0.8037.92", "154.0.8037.92"
	cfg.BrowserOSCryptMode, cfg.BrowserPolicy = "mock_keychain", BrowserPolicyAllow
	secrets := newMemorySecretStore()
	cfg.Secrets = secrets
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: executable, Provider: "omp", Model: "local/synthetic-credential-only", Thinking: "off"}
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if guard := d.computerTCCGuard(); guard == nil || !guard.Safe {
		t.Fatal("launch signed fixture independently through launchd; passive TCC guard refused")
	}
	engine, ok := d.newBrowserEngine().(*cdpBrowser)
	if !ok {
		t.Fatal("real product CDP constructor required")
	}
	engine.testHostResolverRules = "MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"
	engine.testProxyServer, engine.testProxyBypass = deny.URL, "<-loopback>;"+target.Host
	d.newBrowserEngineForTests = func() browserEngine { return engine }
	t.Cleanup(func() { _ = agents.Close(); d.shutdownBrowser(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	record, cerr := d.startBrowserSession(ctx, in.SessionID, string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("real signed browser launch: %s/%s", cerr.Category, cerr.Reason)
	}
	d.browser.mu.Lock()
	open := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	if open == nil {
		t.Fatal("real browser missing")
	}
	profilePath := browserProfileDir(cfg.DataDir, record.ProfileID)
	// ONLY the isolated page accepts the fixture TLS certificate. Product TLS
	// validation is unchanged; this is not a valid-public-TLS qualification.
	if _, err := engine.sendSession(ctx, open.session, "Security.enable", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.sendSession(ctx, open.session, "Security.setIgnoreCertificateErrors", map[string]any{"ignore": true}); err != nil {
		t.Fatal(err)
	}
	credential, cerr := d.credentialCreate("Isolated synthetic identity", site.URL, username, password, "")
	if cerr != nil {
		t.Fatalf("synthetic credential setup: %s/%s", cerr.Category, cerr.Reason)
	}
	canonical, err := canonicalBrowserSite(site.URL)
	if err != nil {
		t.Fatal(err)
	}
	selector, err := encodeBrowserSelector(record.ProfileID, canonical)
	if err != nil {
		t.Fatal(err)
	}
	grantIDs := []string{"gr_d_synthetic_browse", "gr_d_synthetic_secret", "gr_d_synthetic_replacement"}
	revokeGrants := func() error {
		return store.store.Update(func(tx *runtime.Tx) error {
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
		})
	}
	t.Cleanup(func() {
		if err := revokeGrants(); err != nil {
			t.Error("owned grant cleanup failed")
		}
	})
	projectTestGrant(t, store, grantIDs[0], verbBrowserBrowse, selector, in.SessionID, in.ProjectID, runtime.ScopeSession)
	projectTestGrant(t, store, grantIDs[1], verbSecretRead, credential.ID, in.SessionID, in.ProjectID, runtime.ScopeSession)
	d.cfg.BrowserPolicy = BrowserPolicyAsk
	spec := AgentStartSpec{SessionID: in.SessionID, ProjectID: in.ProjectID, Role: "browser_executor", Task: "Controlled synthetic credential boundary", TimeoutSeconds: 60, IdempotencyKey: "d-synthetic-credential", BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: canonical, CredentialIDs: []string{credential.ID}}
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
		t.Fatal(err)
	}
	run, err := agents.Start(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	var execution agentport.StartSpec
	select {
	case execution = <-provider.launched:
	case <-ctx.Done():
		t.Fatal("controlled provider not launched")
	}
	socket, token := p20CallbackTransport(t, execution)
	tools, err := ListMCPTools(ctx, socket, token)
	if err != nil || len(tools) != 6 {
		t.Fatal("exact six-tool callback unavailable")
	}
	seenTools := make(map[string]bool, len(tools))
	for _, name := range tools {
		if !browserOnlyTool(name) || seenTools[name] {
			t.Fatal("unexpected or duplicate callback tool")
		}
		seenTools[name] = true
	}
	for _, name := range browserOnlyToolNames {
		if !seenTools[name] {
			t.Fatal("missing browser-only callback")
		}
	}
	call := func(name string, args map[string]any, refuse bool) json.RawMessage {
		t.Helper()
		if _, ok := args["session_id"]; !ok {
			args["session_id"] = in.SessionID
		}
		args["browser_session_id"] = record.ID
		result, e := ProbeMCP(ctx, socket, token, name, args)
		if e == nil {
			wire, marshalErr := json.Marshal(result)
			if marshalErr != nil || bytes.Contains(wire, []byte(username)) || bytes.Contains(wire, []byte(password)) {
				t.Fatal("synthetic credential escaped callback envelope")
			}
			var meta map[string]any
			if len(result.Meta) != 0 && json.Unmarshal(result.Meta, &meta) != nil {
				t.Fatal("invalid callback metadata")
			}
			// SDK v1.8 appends protocol server identity after middleware;
			// approval/widget metadata must still never cross this callback.
			for key := range meta {
				if key != mcp.MetaKeyServerInfo {
					t.Fatalf("unexpected private callback metadata key: %s", key)
				}
			}
			if identity, ok := meta[mcp.MetaKeyServerInfo]; ok {
				raw, err := json.Marshal(identity)
				var implementation mcp.Implementation
				if err != nil || json.Unmarshal(raw, &implementation) != nil || implementation.Name != "codebridge-browser-delegate" || implementation.Version != "2" {
					t.Fatal("unexpected callback server identity")
				}
			}
		}
		if refuse {
			if e == nil && !result.IsError {
				t.Fatal("negative protected callback accepted")
			}
			return nil
		}
		if e != nil || result.IsError {
			t.Fatalf("protected callback refused: %s", name)
		}
		return result.Structured
	}
	call("browser_status", map[string]any{"session_id": "ses_other"}, true)
	if secrets.countReads() != 0 {
		t.Fatal("cross-session call read credential")
	}
	call("browser_navigate", map[string]any{"url": site.URL + "/"}, false)
	observe := func() observationOutput {
		t.Helper()
		var out observationOutput
		if err := json.Unmarshal(call("browser_observe", map[string]any{"page_id": open.pageID}, false), &out); err != nil {
			t.Fatal("observation decode failed")
		}
		return out
	}
	obs := observe()
	var u, p string
	for _, node := range obs.Targets {
		if node.Name == "User" {
			u = node.Ref
		}
		if node.InputKind == "password" {
			p = node.Ref
		}
	}
	if u == "" || p == "" {
		t.Fatal("synthetic native fields unavailable")
	}
	call("browser_act", map[string]any{"page_id": open.pageID, "observation_id": obs.ObservationID, "actions": []browserAction{{Kind: "secure_fill", CredentialID: credential.ID, UsernameRef: u, PasswordRef: p}}}, false)
	if secrets.countReads() != 1 || posts.Load() != 0 {
		t.Fatal("fill must read exactly once and never submit")
	}
	// Reflection and field values must stay out of every delegated observation.
	obs = observe()
	var button string
	for _, node := range obs.Targets {
		if node.Name == "Commit synthetic login" {
			button = node.Ref
		}
	}
	if button == "" {
		t.Fatal("local submit control unavailable")
	}
	call("browser_act", map[string]any{"page_id": open.pageID, "observation_id": obs.ObservationID, "actions": []browserAction{{Kind: "click", Ref: button}}}, false)
	deadline := time.Now().Add(5 * time.Second)
	for processed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if posts.Load() != 1 || accepted.Load() != 1 {
		t.Fatal("independent TLS POST oracle did not accept exactly one synthetic identity")
	}
	call("browser_navigate", map[string]any{"url": site.URL + "/"}, false)
	pending := observe()
	for _, node := range pending.Targets {
		if node.Name == "User" {
			u = node.Ref
		}
		if node.InputKind == "password" {
			p = node.Ref
		}
	}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		g, e := tx.GetGrant(grantIDs[1])
		if e != nil {
			return e
		}
		g.RevokedAt = time.Now()
		return tx.PutGrant(*g)
	}); err != nil {
		t.Fatal(err)
	}
	projectTestGrant(t, store, grantIDs[2], verbSecretRead, credential.ID, in.SessionID, in.ProjectID, runtime.ScopeSession)
	call("browser_act", map[string]any{"page_id": open.pageID, "observation_id": pending.ObservationID, "actions": []browserAction{{Kind: "secure_fill", CredentialID: credential.ID, UsernameRef: u, PasswordRef: p}}}, true)
	if secrets.countReads() != 1 || posts.Load() != 1 {
		t.Fatal("regrant resurrected old delegated credential authority")
	}
	if err := agents.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	terminal, err := agents.manager.Wait(ctx, run.ID)
	if err != nil || !terminal.Status.Terminal() {
		t.Fatal("delegation did not terminate")
	}
	if _, e := os.Stat(execution.Root); !os.IsNotExist(e) {
		t.Fatal("callback root survived terminal")
	}
	if _, e := ListMCPTools(ctx, socket, token); e == nil {
		t.Fatal("terminal callback remained live")
	}
	inspected, err := store.store.InspectRun(ctx, runtime.RunInspectArgs{RunID: run.ID, Limit: 100}, func(s string) string { return s })
	if err != nil || inspected.DelegatedAuthority == nil || inspected.Run.Status != string(terminal.Status) {
		t.Fatal("Inspector lost terminal delegation projection")
	}
	projection := inspected.DelegatedAuthority
	if projection.Version != 2 || projection.State != "inactive" || projection.Grant == nil || projection.Grant.ID != grantIDs[0] || projection.Grant.Scope != runtime.ScopeSession || !projection.Deadline.Equal(spec.Deadline) {
		t.Fatal("Inspector changed original browse authority or misreported liveness")
	}
	events, err := store.store.EventsForStream(runtime.StreamRun(run.ID), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	terminals := 0
	for _, ev := range events {
		if strings.Contains(ev.Payload, username) || strings.Contains(ev.Payload, password) {
			t.Fatal("credential leaked to Run Journal")
		}
		if ev.Kind == "run.cancelled" || ev.Kind == "run.completed" || ev.Kind == "run.failed" || ev.Kind == "run.interrupted" || ev.Kind == "run.timeout" {
			terminals++
		}
	}
	if terminals != 1 {
		t.Fatal("Run journal must have unique terminal")
	}
	browserEvents, err := store.store.EventsForStream(runtime.StreamBrowser(record.ID), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range browserEvents {
		if strings.Contains(ev.Payload, username) || strings.Contains(ev.Payload, password) {
			t.Fatal("credential leaked to Browser Journal")
		}
	}
	engine.mu.Lock()
	process := engine.cmd
	engine.mu.Unlock()
	if _, cerr := d.stopBrowser(ctx, record.ID, in.SessionID); cerr != nil {
		t.Fatal("browser owner stop failed")
	}
	if process == nil || process.ProcessState == nil {
		t.Fatal("browser process Wait did not complete")
	}
	if _, e := os.Stat(profilePath); !os.IsNotExist(e) {
		t.Fatal("ephemeral profile retained")
	}
	if err := revokeGrants(); err != nil {
		t.Fatal(err)
	}
	if _, cerr := d.credentialDelete(credential.ID, credential.Revision); cerr != nil {
		t.Fatal("synthetic credential deletion failed")
	}
	active, err := store.store.ActiveRuns()
	if err != nil || len(active) != 0 {
		t.Fatal("residual active test Run")
	}
	facts := map[string]any{
		"qualification":    "real-chromium-synthetic-memory-secret-controlled-provider",
		"native_inference": false, "secret_backend": "synthetic-in-memory", "independent_keychain_trace": false,
		"os_network_sandbox": false, "oscrypt": "mock_keychain", "tls": "isolated-page-self-signed-tolerance-not-production-proof",
		"exact_six_callbacks": true, "cross_session_refused": true, "secret_reads": secrets.countReads(), "fill_did_not_submit": true,
		"independent_local_posts": posts.Load(), "oracle_processed_posts": processed.Load(), "oracle_synthetic_identity_accepted": accepted.Load(),
		"result_and_journal_secret_redaction": true, "secret_revoke_regrant_old_run_refused": true, "run_status": terminal.Status,
		"inspector_authority_state": projection.State, "inspector_authority_reason": projection.Reason, "original_browse_grant_preserved": true,
		"unique_terminal_events": terminals, "callback_and_profile_removed": true, "browser_process_wait_completed": true,
		"owned_grants_revoked": true, "synthetic_credential_deleted": true, "residual_active_runs": len(active),
	}
	data, err := json.MarshalIndent(facts, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(evidence, "p20-phase-d-synthetic.json"), append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

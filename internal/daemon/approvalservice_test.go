package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// testCallerLocalUI is the local-UI caller class string (runtime.CallerLocalUI);
// the daemon package does not re-export it because only the store maps it.
const testCallerLocalUI = "local_ui"

// approvalTestDaemon returns a daemon with a durable store, the given browser
// policy and the fake browser engine constructor, plus the store.
func approvalTestDaemon(t *testing.T, policy BrowserPolicy) (*Daemon, Store) {
	t.Helper()
	return browserTestDaemon(t, policy, func() browserEngine { return newFakeBrowserEngine() })
}

// seedApprovalSession creates the parent Session the durable approval rows
// reference (approvals.session_id is a foreign key).
func seedApprovalSession(t *testing.T, store Store, sessionID, callerClass string) {
	t.Helper()
	if err := browserBrokerStore(store).ResolveSession(sessionID, callerClass); err != nil {
		t.Fatalf("ResolveSession(%s): %v", sessionID, err)
	}
}

// approvalJournalCount counts journal entries of one kind.
func approvalJournalCount(t *testing.T, store Store, kind string) int {
	t.Helper()
	events, err := store.EventsAfter(0, 200)
	if err != nil {
		t.Fatalf("EventsAfter: %v", err)
	}
	n := 0
	for _, ev := range events {
		if ev.Kind == kind {
			n++
		}
	}
	return n
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func approvalErrReason(err error) string {
	var aerr *approvalError
	if errors.As(err, &aerr) {
		return aerr.reason
	}
	return ""
}

// TestApprovalRemoteAllowOnceAuthorizesExactlyOneStart is the happy path: a
// remote decision with once scope authorizes one browser start and the second
// start needs a fresh approval.
func TestApprovalRemoteAllowOnceAuthorizesExactlyOneStart(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_once", string(CallerRemoteAI))

	// The daemon mints AND durably stages the ephemeral profile id BEFORE
	// the gate so the approval names a stable resource (design §2).
	profileID, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatalf("stageEphemeralBrowserProfile: %+v", serr)
	}
	selector, err := encodeBrowserSelector(profileID, "")
	if err != nil {
		t.Fatalf("encodeBrowserSelector: %v", err)
	}
	gate := d.approvalGate(true, verbBrowserBrowse, selector, "ses_once", string(CallerRemoteAI), browserSelectorLabel(profileID, ""))
	if gate.err != nil || gate.required == nil {
		t.Fatalf("gate = %+v, want an approval request", gate)
	}

	rec, err := d.approvals.decideRemote(gate.required.ApprovalID, gate.required.Token, "allow", "once")
	if err != nil {
		t.Fatalf("decideRemote: %v", err)
	}
	if rec.Status != approvalApproved || rec.Channel != channelRemoteHuman {
		t.Fatalf("decision = %+v, want approved on remote_human", rec)
	}
	if got := approvalJournalCount(t, store, "policy.approval.decided"); got != 1 {
		t.Fatalf("policy.approval.decided events = %d, want 1", got)
	}

	// The broker consumes the once grant and the start succeeds on the SAME
	// profile id the approval named (a retry names a stable resource).
	if _, cerr := d.startBrowserSession(context.Background(), "ses_once", string(CallerRemoteAI), profileID); cerr != nil {
		t.Fatalf("startBrowserSession: %+v", cerr)
	}

	// A consumed once grant never authorizes a second start.
	gate3 := d.approvalGate(true, verbBrowserBrowse, selector, "ses_once", string(CallerRemoteAI), browserSelectorLabel(profileID, ""))
	if gate3.required == nil {
		t.Fatal("a consumed once grant authorized a second start")
	}
	if gate3.required.ApprovalID == gate.required.ApprovalID {
		t.Fatal("the second request must mint a new approval")
	}
	if _, cerr := d.startBrowserSession(context.Background(), "ses_once", string(CallerRemoteAI), profileID); cerr == nil ||
		cerr.Category != "approval_required" {
		t.Fatalf("second start = %+v, want approval_required refusal", cerr)
	}
}

// TestApprovalDenyCreatesNoGrant verifies a deny terminates the request: no
// grant, no authorization, and the broker still refuses.
func TestApprovalDenyCreatesNoGrant(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_deny", string(CallerRemoteAI))

	profileID, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatalf("stageEphemeralBrowserProfile: %+v", serr)
	}
	selector, err := encodeBrowserSelector(profileID, "")
	if err != nil {
		t.Fatalf("encodeBrowserSelector: %v", err)
	}
	req, err := d.approvals.requestApproval("ses_deny", string(CallerRemoteAI), verbBrowserBrowse, selector, browserSelectorLabel(profileID, ""))
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	rec, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "deny", "")
	if err != nil {
		t.Fatalf("decideRemote deny: %v", err)
	}
	if rec.Status != approvalDenied {
		t.Fatalf("status = %q, want denied", rec.Status)
	}
	if d.approvals.grantAvailable(verbBrowserBrowse, selector, "ses_deny") {
		t.Fatal("a deny must not create a grant")
	}
	gate := d.approvalGate(true, verbBrowserBrowse, selector, "ses_deny", string(CallerRemoteAI), browserSelectorLabel(profileID, ""))
	if gate.required == nil {
		t.Fatal("a denied request must not authorize the start")
	}
	if _, cerr := d.startBrowserSession(context.Background(), "ses_deny", string(CallerRemoteAI), profileID); cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("start after deny = %+v, want approval_required", cerr)
	}
}

// TestApprovalTokenRejections covers unknown, mismatched, empty and replayed
// tokens. A token is single use and bound to its approval id.
func TestApprovalTokenRejections(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_tok", string(CallerRemoteAI))

	req, err := d.approvals.requestApproval("ses_tok", string(CallerRemoteAI), verbBrowserBrowse, "", "one")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	other, err := d.approvals.requestApproval("ses_tok", string(CallerRemoteAI), verbBrowserBrowse, "", "two")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}

	// A successful decision, then a replay of the same token.
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "once"); err != nil {
		t.Fatalf("first decide: %v", err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "once"); approvalErrReason(err) != "approval_token_invalid" {
		t.Fatalf("replay err = %v, want approval_token_invalid", err)
	}

	cases := []struct {
		name  string
		id    string
		token string
	}{
		{"wrong token", other.ApprovalID, strings.Repeat("ab", 32)},
		{"token of another approval", other.ApprovalID, req.Token},
		{"empty token", other.ApprovalID, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := d.approvals.decideRemote(tc.id, tc.token, "allow", "once")
			if got := approvalErrReason(err); got != "approval_token_invalid" {
				t.Fatalf("err = %v, want approval_token_invalid", err)
			}
		})
	}
	// None of the rejected attempts decided the other approval.
	if rec, err := approvalStore(store).GetApproval(other.ApprovalID); err != nil || rec.Status != approvalPending {
		t.Fatalf("other approval = %+v (%v), want pending", rec.Status, err)
	}
}

// TestApprovalExpiredTokenRejected verifies the TTL: a token past its expiry is
// refused and never decides.
func TestApprovalExpiredTokenRejected(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_exp", string(CallerRemoteAI))

	base := time.Now()
	d.approvals.now = func() time.Time { return base }
	req, err := d.approvals.requestApproval("ses_exp", string(CallerRemoteAI), verbBrowserBrowse, "", "start")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	if !req.ExpiresAt.Equal(base.Add(approvalTTL)) {
		t.Fatalf("expiry = %v, want %v", req.ExpiresAt, base.Add(approvalTTL))
	}

	d.approvals.now = func() time.Time { return base.Add(approvalTTL + time.Minute) }
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "once"); approvalErrReason(err) != "approval_expired" {
		t.Fatalf("err = %v, want approval_expired", err)
	}
	if d.approvals.grantAvailable(verbBrowserBrowse, "", "ses_exp") {
		t.Fatal("an expired token must not create a grant")
	}
}

// TestApprovalTokenIsBoundToAuthenticatedPrincipal verifies a token minted for
// one authenticated remote principal cannot be decided by another, and that a
// mismatched attempt consumes the token so it can never be replayed.
func TestApprovalTokenIsBoundToAuthenticatedPrincipal(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_principal", string(CallerRemoteAI))

	req, err := d.approvals.requestApprovalBound("ses_principal", string(CallerRemoteAI), "tunnel:owner-a", verbBrowserBrowse, "", "start")
	if err != nil {
		t.Fatalf("requestApprovalBound: %v", err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "once", "tunnel:owner-b"); approvalErrReason(err) != "approval_principal_mismatch" {
		t.Fatalf("cross-principal decision err = %v, want approval_principal_mismatch", err)
	}
	if rec, gerr := approvalStore(store).GetApproval(req.ApprovalID); gerr != nil || rec.Status != approvalPending {
		t.Fatalf("cross-principal attempt decided the approval: %q (%v)", rec.Status, gerr)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "once", "tunnel:owner-a"); approvalErrReason(err) != "approval_token_invalid" {
		t.Fatalf("consumed token replayed after mismatch: %v", err)
	}

	fresh, err := d.approvals.requestApprovalBound("ses_principal", string(CallerRemoteAI), "tunnel:owner-a", verbBrowserBrowse, "", "start")
	if err != nil {
		t.Fatalf("second requestApprovalBound: %v", err)
	}
	if _, err := d.approvals.decideRemote(fresh.ApprovalID, fresh.Token, "allow", "once", "tunnel:owner-a"); err != nil {
		t.Fatalf("matching principal decision: %v", err)
	}
}

// TestApprovalWrongSessionRejected verifies the grant is bound to the session it
// was approved for and never covers another session.
func TestApprovalWrongSessionRejected(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_a", string(CallerRemoteAI))
	seedApprovalSession(t, store, "ses_b", string(CallerRemoteAI))

	profileID := "bpr_" + strings.Repeat("a", 32)
	selector, serr := encodeBrowserSelector(profileID, "https://example.test:443")
	if serr != nil {
		t.Fatal(serr)
	}
	req, err := d.approvals.requestApproval("ses_a", string(CallerRemoteAI), verbBrowserBrowse, selector, "browse")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "session"); err != nil {
		t.Fatalf("decideRemote: %v", err)
	}
	if !d.approvals.grantAvailable(verbBrowserBrowse, selector, "ses_a") {
		t.Fatal("the grant must cover its own session")
	}
	if d.approvals.grantAvailable(verbBrowserBrowse, selector, "ses_b") {
		t.Fatal("the grant must not cover another session")
	}
	if d.approvals.consumeGrant(verbBrowserBrowse, selector, "ses_b") {
		t.Fatal("another session consumed the grant")
	}
	gate := d.approvalGate(true, verbBrowserBrowse, selector, "ses_b", string(CallerRemoteAI), "browse")
	if gate.required == nil {
		t.Fatal("a different session must need its own approval")
	}
}

// TestApprovalRemoteScopeWideningRejected verifies the remote channel can never
// widen to always or project, and that a rejected widening leaves no grant.
func TestApprovalRemoteScopeWideningRejected(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_wide", string(CallerRemoteAI))

	for _, scope := range []string{scopeAlways, scopeProject} {
		t.Run(scope, func(t *testing.T) {
			req, err := d.approvals.requestApproval("ses_wide", string(CallerRemoteAI), verbBrowserBrowse, "", "start")
			if err != nil {
				t.Fatalf("requestApproval: %v", err)
			}
			_, err = d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", scope)
			var aerr *approvalError
			if !errors.As(err, &aerr) || aerr.reason != "approval_scope_widening" || aerr.category != "permission_denied" {
				t.Fatalf("err = %v, want permission_denied/approval_scope_widening", err)
			}
			if d.approvals.grantAvailable(verbBrowserBrowse, "", "ses_wide") {
				t.Fatal("a widened decision must create no grant")
			}
			rec, gerr := approvalStore(store).GetApproval(req.ApprovalID)
			if gerr != nil || rec.Status != approvalPending {
				t.Fatalf("approval = %q (%v), want pending", rec.Status, gerr)
			}
		})
	}
}

// TestApprovalGrantKeepsStoredVerbAndSelector verifies the decision never
// widens: the grant carries the verb and selector of the stored approval.
func TestApprovalGrantKeepsStoredVerbAndSelector(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_imm", string(CallerRemoteAI))

	req, err := d.approvals.requestApproval("ses_imm", string(CallerRemoteAI), verbComputerObserve, "display:main", "observe")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "session"); err != nil {
		t.Fatalf("decideRemote: %v", err)
	}
	grants, err := approvalStore(store).LiveGrants(verbComputerObserve, "display:main", "ses_imm", time.Now())
	if err != nil || len(grants) != 1 {
		t.Fatalf("LiveGrants = %+v (%v), want exactly one", grants, err)
	}
	g := grants[0]
	if g.Verb != verbComputerObserve || g.Selector != "display:main" {
		t.Fatalf("grant verb/selector = %q/%q, want %q/display:main", g.Verb, g.Selector, verbComputerObserve)
	}
	if g.ApprovalID != req.ApprovalID || g.Channel != channelRemoteHuman || g.Scope != scopeSession {
		t.Fatalf("grant = %+v, want approval %s on remote_human with session scope", g, req.ApprovalID)
	}
	if !g.ExpiresAt.After(time.Now()) {
		t.Fatalf("session grant expiry = %v, want a future expiry", g.ExpiresAt)
	}
}

// TestApprovalPendingOverflowCap verifies a session cannot flood the approval
// surface.
func TestApprovalPendingOverflowCap(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_cap", string(CallerRemoteAI))

	for i := range maxPendingPerSession {
		if _, err := d.approvals.requestApproval("ses_cap", string(CallerRemoteAI), verbBrowserBrowse, "", "start"); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	_, err := d.approvals.requestApproval("ses_cap", string(CallerRemoteAI), verbBrowserBrowse, "", "start")
	var aerr *approvalError
	if !errors.As(err, &aerr) || aerr.reason != "approval_pending_overflow" || aerr.category != "invalid_state" {
		t.Fatalf("err = %v, want invalid_state/approval_pending_overflow", err)
	}
	if d.approvals.pendingCount() != maxPendingPerSession {
		t.Fatalf("pending count = %d, want %d", d.approvals.pendingCount(), maxPendingPerSession)
	}
}

// TestApprovalLocalDecideViaHostIPCAppRoleOnly verifies the local-UI decision
// path: only a signature-verified app connection may decide.
func TestApprovalLocalDecideViaHostIPCAppRoleOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = BrowserPolicyAsk
	})
	d.guardAllowForTests = true
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	d.verifyAppPeerForTests = func(int) error { return nil }
	seedApprovalSession(t, store, "ses_ipc", testCallerLocalUI)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	profileID := "bpr_" + strings.Repeat("a", 32)
	selector, serr := encodeBrowserSelector(profileID, "https://ipc.test:443")
	if serr != nil {
		t.Fatal(serr)
	}
	req, err := d.approvals.requestApproval("ses_ipc", testCallerLocalUI, verbBrowserBrowse, selector, "browse exact site")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		AppVersion:   "test-approval",
		Capabilities: []hostipc.Capability{hostipc.CapRuntime},
		Protocol:     hostipc.Protocol{Major: 1, Minor: 1},
		Timeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("app dial: %v", err)
	}
	t.Cleanup(func() { _ = app.Close() })

	var out approvalDecisionResult
	if err := app.Call(ctx, hostipc.MethodApprovalDecision, approvalDecisionParams{
		ApprovalID: req.ApprovalID, Decision: "allow", Scope: "session",
	}, &out); err != nil {
		t.Fatalf("approval.decision: %v", err)
	}
	if out.Status != approvalApproved || out.Decision != "allow" || out.Scope != "session" {
		t.Fatalf("decision result = %+v", out)
	}
	if !d.approvals.grantAvailable(verbBrowserBrowse, selector, "ses_ipc") {
		t.Fatal("a local allow must create a grant")
	}

	// A diagnostics connection may never decide.
	diag, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath: d.Config().HostSocket,
		Role:       hostipc.RoleDiagnostics,
		AppVersion: "test-diag",
		Protocol:   hostipc.Protocol{Major: 1, Minor: 1},
		Timeout:    5 * time.Second,
	})
	if err != nil {
		t.Fatalf("diagnostics dial: %v", err)
	}
	t.Cleanup(func() { _ = diag.Close() })

	req2, err := d.approvals.requestApproval("ses_ipc", testCallerLocalUI, verbBrowserBrowse, "", "start")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	if err := diag.Call(ctx, hostipc.MethodApprovalDecision, approvalDecisionParams{
		ApprovalID: req2.ApprovalID, Decision: "allow", Scope: "once",
	}, &out); err == nil {
		t.Fatal("a diagnostics connection decided an approval")
	}
	if rec, gerr := approvalStore(store).GetApproval(req2.ApprovalID); gerr != nil || rec.Status != approvalPending {
		t.Fatalf("approval = %q (%v), want pending", rec.Status, gerr)
	}
}

// TestApprovalRequiredResultCarriesTokenOnlyInMeta drives the whole remote path
// over MCP: browser_start is refused with approval_required, the token appears
// only in _meta, the UI connection decides, and the once grant authorizes
// exactly one start.
func TestApprovalRequiredResultCarriesTokenOnlyInMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = BrowserPolicyAsk
	})
	d.guardAllowForTests = true
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	token, err := ReadTokenFile(d.Config().Tunnel.TokenFile)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	remote := connectTestMCP(t, ctx, d.Config().MCPSocket, token)
	// The first call carries no profile_id: the daemon mints and stages the
	// ephemeral id and returns it with the approval_required result.
	start := func(profileID string) *mcp.CallToolResult {
		t.Helper()
		args := map[string]any{"session_id": "ses_mcp"}
		if profileID != "" {
			args["profile_id"] = profileID
		}
		res, err := remote.CallTool(ctx, &mcp.CallToolParams{Name: "browser_start", Arguments: args})
		if err != nil {
			t.Fatalf("browser_start: %v", err)
		}
		return res
	}

	first := start("")
	if !first.IsError {
		t.Fatalf("ask policy must refuse browser_start: %v", first.Content)
	}
	approvalMeta, ok := first.Meta["codebridge/approval"].(map[string]any)
	if !ok {
		t.Fatal("browser_start carried no codebridge/approval meta")
	}
	rawToken, _ := approvalMeta["token"].(string)
	approvalID, _ := approvalMeta["approval_id"].(string)
	expiresAt, _ := approvalMeta["expires_at"].(string)
	if rawToken == "" || approvalID == "" || expiresAt == "" {
		t.Fatal("approval meta incomplete")
	}
	if strings.Contains(contentText(first.Content), rawToken) {
		t.Fatal("the approval token leaked into the result text")
	}
	if !strings.Contains(contentText(first.Content), "approval_required") {
		t.Fatalf("result text = %q, want an approval_required explanation", contentText(first.Content))
	}
	var firstOut browserSessionOutput
	if err := json.Unmarshal(mustJSON(t, first.StructuredContent), &firstOut); err != nil {
		t.Fatalf("decode browser_start output: %v", err)
	}
	// The daemon-minted staged ephemeral id must travel with the refusal so
	// the retry consumes the approved selector (design §2).
	if !validBrowserProfileID(firstOut.ProfileID) {
		t.Fatalf("approval_required output carried no staged profile_id: %+v", firstOut)
	}
	profileID := firstOut.ProfileID
	selector, err := encodeBrowserSelector(profileID, "")
	if err != nil {
		t.Fatal(err)
	}
	if approvalMeta["verb"] != verbBrowserBrowse || approvalMeta["selector"] != selector || approvalMeta["session_id"] != "ses_mcp" || approvalMeta["summary"] == "" {
		t.Fatal("widget cannot identify the exact pending operation, resource and session")
	}
	pending, err := remote.CallTool(ctx, &mcp.CallToolParams{Name: "approvals_pending", Arguments: map[string]any{}})
	if err != nil || pending.IsError {
		t.Fatal("cannot inspect pending approvals")
	}
	if strings.Contains(string(mustJSON(t, pending)), rawToken) {
		t.Fatal("pending approval listing leaked the decision token")
	}
	if firstOut.Approval == nil || firstOut.Approval.ApprovalID != approvalID {
		t.Fatalf("structured approval hint = %+v, want %s", firstOut.Approval, approvalID)
	}
	if firstOut.Error == nil || firstOut.Error.Category != "approval_required" {
		t.Fatalf("structured error = %+v, want approval_required", firstOut.Error)
	}
	if strings.Contains(string(mustJSON(t, first.StructuredContent)), rawToken) {
		t.Fatal("the approval token leaked into the structured output")
	}

	// The UI connection decides with the token from _meta.
	ui := connectTestMCP(t, ctx, d.Config().MCPSocket, token)
	decision, err := ui.CallTool(ctx, &mcp.CallToolParams{Name: "approval_decide", Arguments: map[string]any{
		"approval_id": approvalID, "token": rawToken, "decision": "allow", "scope": "once",
	}})
	if err != nil {
		t.Fatalf("approval_decide: %v", err)
	}
	if decision.IsError {
		t.Fatalf("approval_decide refused: %v", decision.Content)
	}
	var decisionOut approvalDecideOutput
	if err := json.Unmarshal(mustJSON(t, decision.StructuredContent), &decisionOut); err != nil {
		t.Fatalf("decode decision: %v", err)
	}
	if decisionOut.ApprovalID != approvalID || decisionOut.Status != approvalApproved {
		t.Fatalf("decision = %+v, want %s approved", decisionOut, approvalID)
	}

	second := start(profileID)
	if second.IsError {
		t.Fatalf("approved browser_start refused: %v", second.Content)
	}
	if _, ok := second.Meta["codebridge/approval"]; ok {
		t.Fatal("ordinary success retained approval authority")
	}
	var started browserSessionOutput
	if err := json.Unmarshal(mustJSON(t, second.StructuredContent), &started); err != nil {
		t.Fatalf("decode started session: %v", err)
	}
	if !strings.HasPrefix(started.BrowserSessionID, "bws_") {
		t.Fatalf("started = %+v, want a bws_ session", started)
	}

	third := start(profileID)
	if !third.IsError {
		t.Fatal("a consumed once grant authorized a second start")
	}
}

// TestApprovalToolsAreRemoteAIOnly verifies the UI-only tools never reach the
// local_mcp server.
func TestApprovalToolsAreRemoteAIOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	token, err := ReadTokenFile(d.Config().Tunnel.TokenFile)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	remoteTools := listToolNames(t, ctx, connectTestMCP(t, ctx, d.Config().MCPSocket, token))
	for _, want := range []string{"approval_decide", "approvals_pending"} {
		if !slices.Contains(remoteTools, want) {
			t.Fatalf("remote_ai tools = %v, missing %q", remoteTools, want)
		}
	}
	localTools := listToolNames(t, ctx, connectTestMCP(t, ctx, d.Config().MCPSocket, ""))
	for _, forbidden := range []string{"approval_decide", "approvals_pending"} {
		if slices.Contains(localTools, forbidden) {
			t.Fatalf("local_mcp sees %q: %v", forbidden, localTools)
		}
	}
}

// The host discovers renderers before calling tools. Private callbacks cannot
// be ChatGPT render entries; only approval-producing model tools link the UI.
func TestApprovalWidgetDiscovery(t *testing.T) {
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	agents, err := NewAgentRuntime(store, map[string]agentport.Provider{"fixture": runtimeFixtureProvider{}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store; cfg.Agents = agents })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	remote := connectTestMCP(t, ctx, d.Config().MCPSocket, d.Token())
	local := connectTestMCP(t, ctx, d.Config().MCPSocket, "")
	entries := []string{"browser_start", "browser_navigate", "computer_start", "agent_start", "agent_cancel"}
	for _, client := range []*mcp.ClientSession{remote, local} {
		listed, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, tool := range listed.Tools {
			seen[tool.Name] = true
			ui, _ := tool.Meta["ui"].(map[string]any)
			if client == remote && tool.Name == "preview_handoff" {
				if string(mustJSON(t, ui["visibility"])) != "[\"app\"]" || tool.Meta["openai/widgetAccessible"] != true || ui["resourceUri"] != nil {
					t.Errorf("preview_handoff must stay app-only and have no model renderer: %v", tool.Meta)
				}
			}
			private := tool.Name == "approval_decide" || tool.Name == "approvals_pending"
			entry := client == remote && slices.Contains(entries, tool.Name)
			if entry {
				if ui["resourceUri"] != approvalWidgetURI || tool.Meta["openai/outputTemplate"] != approvalWidgetURI {
					t.Errorf("%s lacks a discoverable approval renderer", tool.Name)
				}
				if string(mustJSON(t, ui["visibility"])) != `["model","app"]` {
					t.Errorf("%s render entry is not model/app visible", tool.Name)
				}
			} else if ui["resourceUri"] == approvalWidgetURI || tool.Meta["openai/outputTemplate"] == approvalWidgetURI {
				t.Errorf("%s incorrectly declares an approval renderer", tool.Name)
			}
			if private && (client != remote || string(mustJSON(t, ui["visibility"])) != `["app"]` || tool.Meta["openai/widgetAccessible"] != true) {
				t.Errorf("%s is not an app-only callback", tool.Name)
			}
		}
		if client == remote {
			for _, name := range append(entries, "approval_decide", "approvals_pending", "preview_handoff") {
				if !seen[name] {
					t.Errorf("missing %s", name)
				}
			}
		}
		for _, name := range []string{"project_list", "project_get", "project_add", "session_list", "session_open"} {
			if !seen[name] {
				t.Errorf("missing compact project tool %s", name)
			}
		}
		for _, name := range []string{"project_read", "project_write", "apply_patch", "rollback_patch", "project_checkpoint"} {
			if seen[name] {
				t.Errorf("redundant project IO tool still public: %s", name)
			}
		}
	}
	listedResources, err := remote.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	uris := map[string]bool{}
	for _, resource := range listedResources.Resources {
		uris[resource.URI] = true
	}
	if !uris[approvalWidgetURI] || !uris[previewWidgetURI] || len(listedResources.Resources) != 2 {
		t.Fatalf("discovery must advertise the approval renderer and the live-desktop preview resource, got %v", uris)
	}
	previewResource, err := remote.ReadResource(ctx, &mcp.ReadResourceParams{URI: previewWidgetURI})
	if err != nil || len(previewResource.Contents) != 1 {
		t.Fatalf("preview resource unavailable: %v", err)
	}
	if !strings.Contains(string(mustJSON(t, previewResource.Contents[0].Meta)), "\"availableDisplayModes\":[\"inline\",\"fullscreen\"]") {
		t.Fatalf("preview renderer does not advertise inline and fullscreen modes")
	}
	// A host may retain a released descriptor after the daemon is upgraded.
	// Each exact old address must load the safety-fixed current renderer while
	// preserving its requested URI; changing the canonical descriptors is not
	// sufficient, and replaying historical unsafe HTML is not compatible safety.
	for _, uri := range []string{approvalWidgetURI, "ui://codebridge/approval-v2.html", "ui://codebridge/approval-v3.html", "ui://codebridge/approval-v4.html"} {
		resource, err := remote.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri})
		if err != nil {
			t.Fatal(err)
		}
		if len(resource.Contents) != 1 || resource.Contents[0].MIMEType != "text/html;profile=mcp-app" || resource.Contents[0].Text != approvalWidgetHTML {
			t.Fatalf("cached renderer %q did not resolve to the safety-fixed MCP App", uri)
		}
		if resource.Contents[0].URI != uri {
			t.Fatalf("cached renderer %q returned a different resource identity", uri)
		}
		wantMeta := `{"ui":{"csp":{"connectDomains":[],"resourceDomains":[]},"prefersBorder":true}}`
		if string(mustJSON(t, resource.Contents[0].Meta)) != wantMeta {
			t.Fatalf("cached renderer %q changed the network isolation contract", uri)
		}
		if _, err := local.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri}); err == nil {
			t.Fatalf("local_mcp unexpectedly reads cached renderer %q", uri)
		}
	}
	for _, uri := range []string{"ui://codebridge/approval.html", "ui://codebridge/approval-v1.html", "ui://codebridge/approval-v6.html", "ui://codebridge/approval-v2.html?token=untrusted", "ui://other/approval-v2.html"} {
		if _, err := remote.ReadResource(ctx, &mcp.ReadResourceParams{URI: uri}); err == nil {
			t.Fatalf("unregistered resource %q unexpectedly resolves", uri)
		}
	}
}

func TestApprovalFreshTokenCannotDecideAnotherSessionRequest(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_source", string(CallerRemoteAI))
	seedApprovalSession(t, store, "ses_target", string(CallerRemoteAI))
	source, err := d.approvals.requestApproval("ses_source", string(CallerRemoteAI), verbBrowserBrowse, "source", "source")
	if err != nil {
		t.Fatal(err)
	}
	target, err := d.approvals.requestApproval("ses_target", string(CallerRemoteAI), verbBrowserBrowse, "target", "target")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideRemote(target.ApprovalID, source.Token, "allow", "session"); approvalErrReason(err) != "approval_token_invalid" {
		t.Fatal("a fresh token was accepted for another session's approval")
	}
	if _, err := d.approvals.decideRemote(source.ApprovalID, source.Token, "allow", "once"); approvalErrReason(err) != "approval_token_invalid" {
		t.Fatal("a mismatched attempt did not consume its token")
	}
	for _, req := range []ApprovalRequest{source, target} {
		rec, err := approvalStore(store).GetApproval(req.ApprovalID)
		if err != nil || rec.Status != approvalPending || d.approvals.grantAvailable(verbBrowserBrowse, req.Selector, req.SessionID) {
			t.Fatal("a rejected cross-session decision changed authority")
		}
	}
}

// TestApprovalStartupExpiresPendingFailClosed verifies a daemon start expires
// every pending approval and invalidates its in-memory token.
func TestApprovalStartupExpiresPendingFailClosed(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_boot", string(CallerRemoteAI))

	req, err := d.approvals.requestApproval("ses_boot", string(CallerRemoteAI), verbBrowserBrowse, "", "start")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	if err := d.approvals.expireAllPending(); err != nil {
		t.Fatal(err)
	}

	rec, err := approvalStore(store).GetApproval(req.ApprovalID)
	if err != nil {
		t.Fatalf("GetApproval: %v", err)
	}
	if rec.Status != "expired" {
		t.Fatalf("status = %q, want expired", rec.Status)
	}
	if got := approvalJournalCount(t, store, "policy.approval.expired"); got != 1 {
		t.Fatalf("policy.approval.expired events = %d, want 1", got)
	}
	if d.approvals.pendingCount() != 0 {
		t.Fatalf("pending count = %d, want 0", d.approvals.pendingCount())
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "once"); err == nil {
		t.Fatal("a stale pending approval was decided after the startup expiry")
	}
}

// TestApprovalJournalRecordsPolicyEvents verifies the request and decision are
// journaled on the session stream with the policy source and no token.
func TestApprovalJournalRecordsPolicyEvents(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_j", string(CallerRemoteAI))

	profileID := "bpr_" + strings.Repeat("b", 32)
	selector, serr := encodeBrowserSelector(profileID, "https://journal.test:443")
	if serr != nil {
		t.Fatal(serr)
	}
	req, err := d.approvals.requestApproval("ses_j", string(CallerRemoteAI), verbBrowserBrowse, selector, "human readable summary")
	if err != nil {
		t.Fatalf("requestApproval: %v", err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", "session"); err != nil {
		t.Fatalf("decideRemote: %v", err)
	}

	events, err := store.EventsAfter(0, 200)
	if err != nil {
		t.Fatalf("EventsAfter: %v", err)
	}
	var requested, decided int
	for _, ev := range events {
		switch ev.Kind {
		case "policy.approval.requested":
			requested++
			if ev.Source != "policy" {
				t.Fatalf("requested source = %q, want policy", ev.Source)
			}
			if ev.Stream != "session:ses_j" {
				t.Fatalf("requested stream = %q, want session:ses_j", ev.Stream)
			}
			if strings.Contains(string(ev.Payload), req.Token) {
				t.Fatal("the approval token leaked into the journal")
			}
			if !strings.Contains(string(ev.Payload), "human readable summary") {
				t.Fatalf("requested payload = %s, want the human summary", ev.Payload)
			}
		case "policy.approval.decided":
			decided++
			if ev.Source != "policy" {
				t.Fatalf("decided source = %q, want policy", ev.Source)
			}
			if strings.Contains(string(ev.Payload), req.Token) {
				t.Fatal("the approval token leaked into the journal")
			}
		}
	}
	if requested != 1 || decided != 1 {
		t.Fatalf("requested = %d, decided = %d, want 1 and 1", requested, decided)
	}
}

// TestProbeMCPPassesArgsAndReturnsMeta proves the operator probe path end to
// end: the -args object reaches the tool (the approval is bound to the session
// the caller named, not a default) and the tool result _meta comes back with the
// approval token while the result text stays token-free.
func TestProbeMCPPassesArgsAndReturnsMeta(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = BrowserPolicyAsk
	})
	// The test process runs in a TCC-inheriting developer shell; the guard seam
	// exists exactly for this, and must be set before the first tool call.
	d.guardAllowForTests = true
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	token, err := ReadTokenFile(d.Config().Tunnel.TokenFile)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// browser_start without session_id would fail invalid_params, so a
	// session-scoped approval proves the args reached the tool.
	probeStart := func(profileID string) MCPProbeResult {
		t.Helper()
		args := map[string]any{"session_id": "ses_probe"}
		if profileID != "" {
			args["profile_id"] = profileID
		}
		res, err := ProbeMCP(ctx, d.Config().MCPSocket, token, "browser_start", args)
		if err != nil {
			t.Fatalf("ProbeMCP: %v", err)
		}
		return res
	}
	res := probeStart("")
	if !res.IsError {
		t.Fatalf("ask policy must refuse browser_start: %+v", res)
	}
	if len(res.Meta) == 0 {
		t.Fatal("ProbeMCP dropped the tool result _meta")
	}
	var meta map[string]json.RawMessage
	if err := json.Unmarshal(res.Meta, &meta); err != nil {
		t.Fatalf("decode probe meta: %v (%s)", err, res.Meta)
	}
	var approval map[string]any
	if err := json.Unmarshal(meta["codebridge/approval"], &approval); err != nil {
		t.Fatalf("decode approval meta: %v (%s)", err, string(meta["codebridge/approval"]))
	}
	rawToken, _ := approval["token"].(string)
	approvalID, _ := approval["approval_id"].(string)
	if rawToken == "" || approvalID == "" {
		t.Fatalf("approval meta incomplete: %s", res.Meta)
	}
	if strings.Contains(res.Text, rawToken) {
		t.Fatal("the probe result text leaked the approval token")
	}

	var out browserSessionOutput
	if err := json.Unmarshal(res.Structured, &out); err != nil {
		t.Fatalf("decode probe structured output: %v (%s)", err, res.Structured)
	}
	if out.Approval == nil || out.Approval.ApprovalID != approvalID {
		t.Fatalf("structured approval hint = %+v, want %s", out.Approval, approvalID)
	}
	if !validBrowserProfileID(out.ProfileID) {
		t.Fatalf("probe structured output carried no staged profile_id: %+v", out)
	}
	probeProfileID := out.ProfileID

	// The approval is bound to the session the probe named.
	rec, err := approvalStore(store).GetApproval(approvalID)
	if err != nil {
		t.Fatalf("GetApproval: %v", err)
	}
	if rec.SessionID != "ses_probe" {
		t.Fatalf("approval session = %q, want ses_probe (the -args session_id)", rec.SessionID)
	}
	if rec.Verb != verbBrowserBrowse {
		t.Fatalf("approval verb = %q, want %q", rec.Verb, verbBrowserBrowse)
	}

	// The token from _meta decides, and the probe can then start the browser.
	if _, err := d.approvals.decideRemote(approvalID, rawToken, "allow", "once"); err != nil {
		t.Fatalf("decideRemote: %v", err)
	}
	second := probeStart(probeProfileID)
	if second.IsError {
		t.Fatalf("approved browser_start refused: %s", second.Text)
	}
	var started browserSessionOutput
	if err := json.Unmarshal(second.Structured, &started); err != nil {
		t.Fatalf("decode started session: %v", err)
	}
	if !strings.HasPrefix(started.BrowserSessionID, "bws_") {
		t.Fatalf("started = %+v, want a bws_ session", started)
	}
}

// TestApprovalComputerGateRequiresApproval verifies the computer ask path fails
// closed with approval_required until a grant exists.
func TestApprovalComputerGateRequiresApproval(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_cgate"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		// ComputerPolicy stays at the default: ask.
	})
	d.guardAllowForTests = true
	newEngineApp(t, d)

	gate := d.approvalGate(true, verbComputerObserve, "", "ses_cgate", string(CallerLocalMCP), "open a ComputerSession")
	if gate.err != nil || gate.required == nil {
		t.Fatalf("computer gate = %+v, want an approval request", gate)
	}
	if _, cerr := d.startComputerSession(context.Background(), string(CallerLocalMCP), "ses_cgate", "main", false, nil, "idem-approval"); cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("start without a grant = %+v, want approval_required", cerr)
	}

	// A local allow on the parent session authorizes the start.
	if _, err := d.approvals.decideLocal(gate.required.ApprovalID, "allow", "session"); err != nil {
		t.Fatalf("decideLocal: %v", err)
	}
	if _, cerr := d.startComputerSession(context.Background(), string(CallerLocalMCP), "ses_cgate", "main", false, nil, "idem-approved"); cerr != nil {
		t.Fatalf("start after local allow: %+v", cerr)
	}
}

func TestApprovalAllowedScopesMatchResourceAndDecisionChannel(t *testing.T) {
	profileID := "bpr_" + strings.Repeat("a", 32)
	nullSite, err := encodeBrowserSelector(profileID, "")
	if err != nil {
		t.Fatal(err)
	}
	exactSite, err := encodeBrowserSelector(profileID, "https://exact.test:443")
	if err != nil {
		t.Fatal(err)
	}
	base := ApprovalRecord{SessionID: "ses_scope", SessionCallerClass: string(CallerRemoteAI), Channel: channelRemoteHuman, Verb: verbBrowserBrowse, Selector: exactSite, ProjectID: "prj_scope"}
	assertScopes := func(label string, rec ApprovalRecord, channel string, want ...string) {
		t.Helper()
		if got := approvalAllowedScopes(rec, channel); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s scopes = %v, want %v", label, got, want)
		}
	}
	assertScopes("remote exact site", base, channelRemoteHuman, scopeOnce, scopeSession)
	assertScopes("signed local exact site", base, channelLocalUI, scopeOnce, scopeSession, scopeProject, scopeAlways)
	base.Selector = nullSite
	assertScopes("site-null startup", base, channelLocalUI, scopeOnce)
	base.Channel, base.Verb, base.Selector, base.ProjectID = channelLocalUI, verbSecretRead, "sec_inert", ""
	assertScopes("signed local secret", base, channelLocalUI, scopeOnce, scopeSession)
	assertScopes("remote cannot decide local secret", base, channelRemoteHuman)
	base.Channel, base.Verb = channelRemoteHuman, "agent.start"
	assertScopes("agent start", base, channelLocalUI, scopeOnce, scopeSession)
}

func TestApprovalWaitUsesDurableTerminalState(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_wait", string(CallerLocalMCP))

	approved, err := d.approvals.requestApproval("ses_wait", string(CallerLocalMCP), "agent.start", "role:browser_executor", "test only")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideLocal(approved.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatal(err)
	}
	if rec, err := d.approvals.waitForDecision(context.Background(), approved); err != nil || rec.Status != approvalApproved {
		t.Fatalf("approved wait = %+v, %v", rec, err)
	}

	denied, err := d.approvals.requestApproval("ses_wait", string(CallerLocalMCP), "agent.start", "role:other", "test only")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideLocal(denied.ApprovalID, "deny", scopeOnce); err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.waitForDecision(context.Background(), denied); approvalErrReason(err) != "approval_denied" {
		t.Fatalf("denied wait = %v", err)
	}

	pending, err := d.approvals.requestApproval("ses_wait", string(CallerLocalMCP), "agent.start", "role:cancelled", "test only")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.approvals.waitForDecision(ctx, pending); approvalErrReason(err) != "approval_wait_cancelled" {
		t.Fatalf("cancelled wait = %v", err)
	}
	rec, err := approvalStore(store).GetApproval(pending.ApprovalID)
	if err != nil || rec.Status != approvalPending {
		t.Fatalf("cancelled caller changed durable request: %+v %v", rec, err)
	}
}

func TestLocalBrowserApprovalContinuesAndPersistentSiteAvoidsRepeatPrompt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = BrowserPolicyAsk
	})
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	seedApprovalSession(t, store, "ses_local_continue", string(CallerLocalMCP))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := connectTestMCP(t, ctx, d.Config().MCPSocket, "")

	type outcome struct {
		result *mcp.CallToolResult
		err    error
	}
	call := func(name string, arguments map[string]any) <-chan outcome {
		ch := make(chan outcome, 1)
		go func() {
			result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
			ch <- outcome{result: result, err: err}
		}()
		return ch
	}
	waitPending := func(verb string) approvalPendingSummary {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			status, err := d.approvals.status()
			if err != nil {
				t.Fatal(err)
			}
			for _, pending := range status.Pending {
				if pending.Verb == verb {
					return pending
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no pending %s approval", verb)
		return approvalPendingSummary{}
	}

	startCall := call("browser_start", map[string]any{"session_id": "ses_local_continue"})
	startApproval := waitPending(verbBrowserBrowse)
	if !strings.Contains(startApproval.Selector, `"site":null`) || strings.Join(startApproval.AllowedScopes, ",") != scopeOnce {
		t.Fatalf("start approval = %+v", startApproval)
	}
	if _, err := d.approvals.decideLocal(startApproval.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatal(err)
	}
	started := <-startCall
	if started.err != nil || started.result == nil || started.result.IsError {
		t.Fatalf("continued browser_start = %+v, %v", started.result, started.err)
	}
	var browser browserSessionOutput
	if err := json.Unmarshal(mustJSON(t, started.result.StructuredContent), &browser); err != nil || browser.BrowserSessionID == "" {
		t.Fatalf("decode browser start: %+v %v", browser, err)
	}

	url := "https://exact.test:443/"
	navigateCall := call("browser_navigate", map[string]any{"session_id": "ses_local_continue", "browser_session_id": browser.BrowserSessionID, "url": url})
	navigateApproval := waitPending(verbBrowserBrowse)
	if !strings.Contains(navigateApproval.Selector, `"site":"https://exact.test:443"`) || !slices.Contains(navigateApproval.AllowedScopes, scopeAlways) {
		t.Fatalf("navigate approval = %+v", navigateApproval)
	}
	if _, err := d.approvals.decideLocal(navigateApproval.ApprovalID, "allow", scopeAlways); err != nil {
		t.Fatal(err)
	}
	navigated := <-navigateCall
	if navigated.err != nil || navigated.result == nil || navigated.result.IsError {
		t.Fatalf("continued browser_navigate = %+v, %v", navigated.result, navigated.err)
	}

	second, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "browser_navigate", Arguments: map[string]any{"session_id": "ses_local_continue", "browser_session_id": browser.BrowserSessionID, "url": url}})
	if err != nil || second.IsError {
		t.Fatalf("persistent exact-site navigation = %+v, %v", second, err)
	}
	status, err := d.approvals.status()
	if err != nil || len(status.Pending) != 0 {
		t.Fatalf("repeat navigation created approval: %+v %v", status.Pending, err)
	}
	if got := approvalJournalCount(t, store, "policy.approval.requested"); got != 2 {
		t.Fatalf("approval requests = %d, want start + exact site only", got)
	}
}

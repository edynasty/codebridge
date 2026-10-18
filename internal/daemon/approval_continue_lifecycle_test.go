package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// captureBrowserEngines wires a fresh fake engine per launch and records every
// launch so continuation tests can prove no duplicate external effect.
func captureBrowserEngines(d *Daemon) func() int {
	var mu sync.Mutex
	var launches int
	d.newBrowserEngineForTests = func() browserEngine {
		mu.Lock()
		launches++
		mu.Unlock()
		return newFakeBrowserEngine()
	}
	return func() int {
		mu.Lock()
		defer mu.Unlock()
		return launches
	}
}

// TestContinueTerminalDuringWaitFailsClosed drives the exact durable-terminal
// states a local waiter can observe — deny, deadline expiry, and daemon
// restart invalidation — and proves each one refuses admission with zero
// engine launches and zero browser sessions.
func TestContinueTerminalDuringWaitFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		arrive func(d *Daemon, store Store, req ApprovalRequest)
		reason string
	}{
		{
			name: "human_deny",
			arrive: func(d *Daemon, _ Store, req ApprovalRequest) {
				_, _ = d.approvals.decideLocal(req.ApprovalID, "deny", scopeOnce)
			},
			reason: "approval_denied",
		},
		{
			name: "deadline_elapsed",
			arrive: func(d *Daemon, _ Store, req ApprovalRequest) {
				base := d.approvals.now()
				d.approvals.now = func() time.Time { return base.Add(approvalTTL + time.Millisecond) }
			},
			reason: "approval_expired",
		},
		{
			name: "daemon_restart_invalidation",
			arrive: func(d *Daemon, _ Store, _ ApprovalRequest) {
				if err := d.approvals.expireAllPending(); err != nil {
					t.Errorf("expireAllPending: %v", err)
				}
			},
			reason: "approval_expired",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, store := approvalTestDaemon(t, BrowserPolicyAsk)
			launches := captureBrowserEngines(d)
			seedApprovalSession(t, store, "ses_continue_"+tc.name, string(CallerLocalMCP))

			profileID, serr := d.stageEphemeralBrowserProfile()
			if serr != nil {
				t.Fatal(serr)
			}
			gate, gerr := d.browserStartGate("ses_continue_"+tc.name, string(CallerLocalMCP), profileID, true)
			if gerr != nil || gate.err != nil || gate.required == nil {
				t.Fatalf("gate = %+v (%v), want an approval request", gate, gerr)
			}
			tc.arrive(d, store, *gate.required)

			if _, werr := d.approvals.waitForDecision(context.Background(), *gate.required); approvalErrReason(werr) != tc.reason {
				t.Fatalf("wait = %v, want %s", werr, tc.reason)
			}
			_, cerr := d.startBrowserSession(context.Background(), "ses_continue_"+tc.name, string(CallerLocalMCP), profileID)
			if cerr == nil || cerr.Category != "approval_required" {
				t.Fatalf("admission after %s = %+v, want approval_required refusal", tc.name, cerr)
			}
			if launches() != 0 {
				t.Fatalf("engine launches after %s = %d, want 0", tc.name, launches())
			}
			sessions, sessionsErr := browserBrokerStore(store).ListBrowserSessions(true)
			if sessionsErr != nil || len(sessions) != 0 {
				t.Fatalf("browser sessions after %s = %+v (%v), want none", tc.name, sessions, sessionsErr)
			}
		})
	}
}

// TestContinueRevokeBetweenApprovalAndAdmission proves a human revoking the
// unused Once grant between the decision and the resumed admission fails the
// continuation closed: no engine launch, no browser session, and the
// revocation journal fact exists.
func TestContinueRevokeBetweenApprovalAndAdmission(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	launches := captureBrowserEngines(d)
	seedApprovalSession(t, store, "ses_revoke_resume", string(CallerLocalMCP))

	profileID, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatal(serr)
	}
	gate, gerr := d.browserStartGate("ses_revoke_resume", string(CallerLocalMCP), profileID, true)
	if gerr != nil || gate.err != nil || gate.required == nil {
		t.Fatalf("gate = %+v (%v)", gate, gerr)
	}
	if _, err := d.approvals.decideLocal(gate.required.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatal(err)
	}
	grants, err := approvalStore(store).LiveGrants(verbBrowserBrowse, gate.required.Selector, "ses_revoke_resume", time.Now())
	if err != nil || len(grants) != 1 {
		t.Fatalf("live grants = %+v (%v), want exactly the approval-bound once", grants, err)
	}
	if _, err := approvalStore(store).RevokeApprovalGrant(grants[0].ID, gate.required.ApprovalID, time.Now()); err != nil {
		t.Fatal(err)
	}

	if rec, werr := d.approvals.waitForDecision(context.Background(), *gate.required); werr != nil || rec.Status != approvalApproved {
		t.Fatalf("wait after revoke = %+v, %v (the decision itself stays approved)", rec, werr)
	}
	_, cerr := d.startBrowserSession(context.Background(), "ses_revoke_resume", string(CallerLocalMCP), profileID)
	if cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("admission after revoke = %+v, want approval_required", cerr)
	}
	if launches() != 0 {
		t.Fatalf("engine launches after revoke = %d, want 0", launches())
	}
	if approvalJournalCount(t, store, "policy.grant.revoked") != 1 {
		t.Fatal("missing or duplicate revocation audit")
	}
	if approvalJournalCount(t, store, "browser.session.opened") != 0 {
		t.Fatal("a revoked grant still opened a browser session")
	}
}

// TestContinueConcurrentAdmissionSingleEffect proves N concurrent resumes of
// one approved Once grant produce exactly one engine launch and one browser
// session; every loser fails closed with approval_required.
func TestContinueConcurrentAdmissionSingleEffect(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	launches := captureBrowserEngines(d)
	const sessionID = "ses_concurrent_resume"
	seedApprovalSession(t, store, sessionID, string(CallerLocalMCP))

	profileID, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatal(serr)
	}
	gate, gerr := d.browserStartGate(sessionID, string(CallerLocalMCP), profileID, true)
	if gerr != nil || gate.err != nil || gate.required == nil {
		t.Fatalf("gate = %+v (%v)", gate, gerr)
	}
	if _, err := d.approvals.decideLocal(gate.required.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatal(err)
	}

	const workers = 4
	results := make(chan *browserError, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), profileID)
			results <- cerr
		}()
	}
	wg.Wait()
	close(results)
	succeeded := 0
	for cerr := range results {
		if cerr == nil {
			succeeded++
			continue
		}
		if cerr.Category != "approval_required" {
			t.Fatalf("loser admission = %+v, want approval_required", cerr)
		}
	}
	if succeeded != 1 {
		t.Fatalf("concurrent admissions succeeded %d times, want exactly 1", succeeded)
	}
	if launches() != 1 {
		t.Fatalf("engine launches = %d, want exactly 1", launches())
	}
	sessions, sessionsErr := browserBrokerStore(store).ListBrowserSessions(true)
	if sessionsErr != nil || len(sessions) != 1 {
		t.Fatalf("browser sessions = %+v (%v), want exactly 1", sessions, sessionsErr)
	}
	if approvalJournalCount(t, store, "browser.session.opened") != 1 {
		t.Fatal("duplicate or missing browser.session.opened journal fact")
	}
}

// TestContinueConcurrentLocalDecisionSingleGrant proves two racing local
// decisions on one approval mint exactly one grant; the loser is rejected
// with the durable not-pending refusal.
func TestContinueConcurrentLocalDecisionSingleGrant(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_race_decide", string(CallerLocalMCP))

	profileID, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatal(serr)
	}
	selector, err := encodeBrowserSelector(profileID, "")
	if err != nil {
		t.Fatal(err)
	}
	req, err := d.approvals.requestApproval("ses_race_decide", string(CallerLocalMCP), verbBrowserBrowse, selector, "test only")
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, derr := d.approvals.decideLocal(req.ApprovalID, "allow", scopeOnce)
			errs <- derr
		}()
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for derr := range errs {
		if derr == nil {
			accepted++
			continue
		}
		if approvalErrReason(derr) != "approval_not_pending" {
			t.Fatalf("racing decision = %v, want approval_not_pending", derr)
		}
	}
	if accepted != 1 {
		t.Fatalf("racing decisions accepted %d times, want exactly 1", accepted)
	}
	grants, err := approvalStore(store).LiveGrants(verbBrowserBrowse, selector, "ses_race_decide", time.Now())
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants after racing decisions = %+v (%v), want exactly 1", grants, err)
	}
	if approvalJournalCount(t, store, "policy.approval.decided") != 1 {
		t.Fatal("duplicate decision audit")
	}
}

// TestContinueSessionArchiveAfterApprovalFailsClosed drives the full MCP
// continuation: an approved exact-site session grant becomes inert when the
// Session is archived before the resumed navigation runs — the waiting call
// fails closed, no second approval is auto-created, and no extra engine
// launches occur.
func TestContinueSessionArchiveAfterApprovalFailsClosed(t *testing.T) {
	path := t.TempDir()
	dbPath := path + "/runtime.db"
	store, err := OpenRuntimeStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = BrowserPolicyAsk
	})
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	launches := captureBrowserEngines(d)
	const sessionID = "ses_archive_resume"
	seedApprovalSession(t, store, sessionID, string(CallerLocalMCP))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := connectTestMCP(t, ctx, d.Config().MCPSocket, "")

	waitPendingSite := func(contains string) approvalPendingSummary {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			status, serr := d.approvals.status()
			if serr != nil {
				t.Fatal(serr)
			}
			for _, pending := range status.Pending {
				if pending.Verb == verbBrowserBrowse && containsSelector(pending.Selector, contains) {
					return pending
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no pending browser.browse approval containing %s", contains)
		return approvalPendingSummary{}
	}

	startDone := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, cerr := client.CallTool(ctx, &mcp.CallToolParams{Name: "browser_start", Arguments: map[string]any{"session_id": sessionID}})
		if cerr != nil {
			result = &mcp.CallToolResult{IsError: true}
		}
		startDone <- result
	}()
	startApproval := waitPendingSite(`"site":null`)
	if _, derr := d.approvals.decideLocal(startApproval.ApprovalID, "allow", scopeOnce); derr != nil {
		t.Fatal(derr)
	}
	startRes := <-startDone
	if startRes == nil || startRes.IsError {
		t.Fatalf("continued browser_start = %+v", startRes)
	}

	navigateDone := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, cerr := client.CallTool(ctx, &mcp.CallToolParams{Name: "browser_navigate", Arguments: map[string]any{
			"session_id": sessionID, "browser_session_id": firstBrowserSessionID(t, store), "url": "https://archive.test:443/",
		}})
		if cerr != nil {
			result = &mcp.CallToolResult{IsError: true}
		}
		navigateDone <- result
	}()
	siteApproval := waitPendingSite(`"site":"https://archive.test:443"`)
	if _, derr := d.approvals.decideLocal(siteApproval.ApprovalID, "allow", scopeSession); derr != nil {
		t.Fatal(derr)
	}
	// Archive the Session after approval but before the resumed navigation.
	adapter, ok := store.(*runtimeStoreAdapter)
	if !ok {
		t.Fatalf("store is %T, want runtimeStoreAdapter", store)
	}
	if aerr := adapter.store.Update(func(tx *runtime.Tx) error {
		session, gerr := tx.GetSession(sessionID)
		if gerr != nil {
			return gerr
		}
		session.Status = runtime.SessionArchived
		return tx.PutSession(*session)
	}); aerr != nil {
		t.Fatal(aerr)
	}

	result := <-navigateDone
	if result == nil || !result.IsError {
		t.Fatalf("archived-session navigation continued: %+v", result)
	}
	status, serr := d.approvals.status()
	if serr != nil || len(status.Pending) != 0 {
		t.Fatalf("failed continuation auto-created approvals: %+v (%v)", status.Pending, serr)
	}
	if launches() != 1 {
		t.Fatalf("engine launches = %d, want exactly 1", launches())
	}
}

func jsonUnmarshalToolResult(t *testing.T, result *mcp.CallToolResult, target any) error {
	t.Helper()
	if result == nil || result.StructuredContent == nil {
		t.Fatal("result carried no structured content")
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// TestContinueAgentIdempotentReplayAfterApproval proves two concurrent
// agent_start calls sharing one idempotency key produce one pending approval,
// one durable Run and exactly one provider launch after a single human
// approval.
func TestContinueAgentIdempotentReplayAfterApproval(t *testing.T) {
	d, _, agents, provider, spec := p20ManagedFixture(t)
	spec.IdempotencyKey = "continue-idempotent-replay"
	server := mcp.NewServer(&mcp.Implementation{Name: "continue-replay", Version: "test"}, nil)
	d.registerAgentTools(server, CallerLocalMCP)
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "consumer", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	results := make(chan *mcp.CallToolResult, 2)
	for range 2 {
		go func() {
			result, cerr := session.CallTool(ctx, &mcp.CallToolParams{Name: "agent_start", Arguments: spec})
			if cerr != nil {
				result = &mcp.CallToolResult{IsError: true}
			}
			results <- result
		}()
	}

	var approvalID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && approvalID == "" {
		status, serr := d.approvals.status()
		if serr != nil {
			t.Fatal(serr)
		}
		if len(status.Pending) == 1 {
			approvalID = status.Pending[0].ApprovalID
		} else if len(status.Pending) > 1 {
			t.Fatalf("concurrent idempotent starts created %d approvals", len(status.Pending))
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if approvalID == "" {
		t.Fatal("agent_start created no approval")
	}
	if _, derr := d.approvals.decideLocal(approvalID, "allow", scopeSession); derr != nil {
		t.Fatal(derr)
	}

	first := <-results
	second := <-results
	for i, result := range []*mcp.CallToolResult{first, second} {
		if result == nil || result.IsError {
			t.Fatalf("replayed call %d = %+v, want the shared approved run", i, result)
		}
		var out struct {
			Run AgentRunRecord `json:"run"`
		}
		if uerr := jsonUnmarshalToolResult(t, result, &out); uerr != nil {
			t.Fatal(uerr)
		}
		if out.Run.ID == "" || out.Run.ID != firstRunID(t, first) {
			t.Fatalf("call %d run id mismatch: %s", i, out.Run.ID)
		}
	}
	select {
	case <-provider.launched:
	case <-time.After(5 * time.Second):
		t.Fatal("provider never launched after approval")
	}
	select {
	case extra := <-provider.launched:
		t.Fatalf("duplicate provider launch: %+v", extra)
	case <-time.After(300 * time.Millisecond):
	}
	// The fixture seeds a prior terminal run; assert the replay created no
	// additional live Run for this session beyond that baseline.
	runs, err := agents.List(spec.SessionID, 10)
	if err != nil {
		t.Fatal(err)
	}
	live := 0
	for _, run := range runs {
		if !run.Terminal {
			live++
		}
	}
	if live != 1 {
		t.Fatalf("live runs = %d, want exactly 1 (the approved replay)", live)
	}
}

func containsSelector(selector, fragment string) bool {
	return len(selector) >= len(fragment) && (selector == fragment || indexSelector(selector, fragment) >= 0)
}

func indexSelector(selector, fragment string) int {
	for i := 0; i+len(fragment) <= len(selector); i++ {
		if selector[i:i+len(fragment)] == fragment {
			return i
		}
	}
	return -1
}

func firstBrowserSessionID(t *testing.T, store Store) string {
	t.Helper()
	sessions, err := browserBrokerStore(store).ListBrowserSessions(true)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("browser sessions = %+v (%v), want exactly 1", sessions, err)
	}
	return sessions[0].ID
}

func firstRunID(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	var out struct {
		Run AgentRunRecord `json:"run"`
	}
	if err := jsonUnmarshalToolResult(t, result, &out); err != nil {
		t.Fatal(err)
	}
	if out.Run.ID == "" {
		t.Fatal("result carried no run id")
	}
	return out.Run.ID
}

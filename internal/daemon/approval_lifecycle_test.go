package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func TestApprovalLocalDecisionCannotWidenOriginalRemoteRoute(t *testing.T) {
	profile := "bpr_" + strings.Repeat("a", 32)
	exact, err := encodeBrowserSelector(profile, "https://exact.test:443")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ verb, selector, scope, reason string }{
		{verbBrowserBrowse, "exact-resource", scopeAlways, "approval_scope_widening"},
		{verbBrowserBrowse, "exact-resource", scopeProject, "approval_scope_widening"},
		{verbSecretRead, "exact-resource", scopeAlways, "approval_scope_widening"},
		{"cloud.upload", "exact-resource", scopeAlways, "approval_scope_widening"},
	} {
		t.Run(tc.verb+"/"+tc.scope, func(t *testing.T) {
			d, store := approvalTestDaemon(t, BrowserPolicyAsk)
			seedApprovalSession(t, store, "ses_origin", string(CallerRemoteAI))
			req, err := d.approvals.requestApproval("ses_origin", string(CallerRemoteAI), tc.verb, tc.selector, "test only")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", tc.scope); approvalErrReason(err) != tc.reason {
				t.Fatalf("decision = %v", err)
			}
			rec, err := approvalStore(store).GetApproval(req.ApprovalID)
			if err != nil || rec.Status != approvalPending || rec.Channel != channelRemoteHuman {
				t.Fatalf("request changed: %+v %v", rec, err)
			}
			if d.approvals.grantAvailable(tc.verb, req.Selector, req.SessionID) {
				t.Fatal("refused decision created authority")
			}
		})
	}
	// A signed local decision may intentionally promote an exact browser site.
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_origin", string(CallerRemoteAI))
	req, _ := d.approvals.requestApproval("ses_origin", string(CallerRemoteAI), verbBrowserBrowse, exact, "exact browse")
	if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", scopeAlways); err != nil {
		t.Fatalf("exact local durable decision: %v", err)
	}
}

func TestApprovalSecureFillLocalOnlyGateRetainsRemoteSessionOwner(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_secure_owner", string(CallerRemoteAI))
	// This is the browsersecurefill gate contract: explicitly local route,
	// remote-owned Session, and an inert credential ID; no secret is read.
	req, err := d.approvals.requestApproval("ses_secure_owner", "", verbSecretRead, "cred_inert", "local-only credential gate")
	if err != nil {
		t.Fatal(err)
	}
	status, err := d.approvals.status()
	if err != nil || len(status.Pending) != 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	p := status.Pending[0]
	if p.RequestChannel != channelLocalUI || p.SessionCallerClass != string(CallerRemoteAI) {
		t.Fatalf("origin/owner: %+v", p)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", scopeOnce); approvalErrReason(err) != "approval_invalid_channel" {
		t.Fatalf("remote secret decision: %v", err)
	}
	if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatal(err)
	}
	status, err = d.approvals.status()
	if err != nil || len(status.Grants) != 1 {
		t.Fatalf("status: %+v %v", status, err)
	}
	g := status.Grants[0]
	if g.RequestChannel != channelLocalUI || g.DecisionChannel != channelLocalUI || g.SessionCallerClass != string(CallerRemoteAI) {
		t.Fatalf("grant context: %+v", g)
	}
	body := string(mustJSON(t, status))
	if strings.Contains(body, req.Token) || strings.Contains(body, "\"token\"") {
		t.Fatal("status disclosed token")
	}
}

func TestApprovalExactDeadlineWithinSweepInterval(t *testing.T) {
	for _, delta := range []time.Duration{0, time.Millisecond} {
		for _, remote := range []bool{false, true} {
			t.Run(delta.String()+"/"+map[bool]string{true: "remote", false: "local"}[remote], func(t *testing.T) {
				d, store := approvalTestDaemon(t, BrowserPolicyAsk)
				seedApprovalSession(t, store, "ses_deadline", string(CallerRemoteAI))
				base := time.Now().UTC().Truncate(time.Millisecond)
				now := base
				d.approvals.now = func() time.Time { return now }
				req, err := d.approvals.requestApproval("ses_deadline", string(CallerRemoteAI), verbBrowserBrowse, "deadline", "test only")
				if err != nil {
					t.Fatal(err)
				}
				now = base.Add(approvalTTL - 10*time.Second)
				_ = d.approvals.summaries() // last sweep is less than one interval ago
				now = base.Add(approvalTTL + delta)
				if remote {
					_, err = d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", scopeOnce)
				} else {
					_, err = d.approvals.decideLocal(req.ApprovalID, "allow", scopeOnce)
				}
				if approvalErrReason(err) != "approval_expired" {
					t.Fatalf("decision: %v", err)
				}
				rec, err := approvalStore(store).GetApproval(req.ApprovalID)
				if err != nil || rec.Status != "expired" {
					t.Fatalf("expiry was not committed: %+v %v", rec, err)
				}
				if approvalJournalCount(t, store, "policy.approval.expired") != 1 {
					t.Fatal("missing/duplicate expiry audit")
				}
			})
		}
	}
}

func approvalIPCStatus(t *testing.T, ctx context.Context, app *hostipc.Client) approvalStatusResult {
	t.Helper()
	var out struct {
		Detail approvalStatusResult `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "approval_status", Args: json.RawMessage(`{}`)}, &out); err != nil {
		t.Fatal(err)
	}
	return out.Detail
}

func TestApprovalManagementRealIPCStatusRevokeAndConsumedTerminal(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	seedApprovalSession(t, d.cfg.Store, "ses_management", string(CallerRemoteAI))
	for _, consume := range []bool{false, true} {
		selector := map[bool]string{false: "revoke-me", true: "consume-me"}[consume]
		req, err := d.approvals.requestApproval("ses_management", string(CallerRemoteAI), verbBrowserBrowse, selector, "test only; never execute")
		if err != nil {
			t.Fatal(err)
		}
		status := approvalIPCStatus(t, ctx, app)
		if status.APIVersion != 1 || status.OnceTTLSeconds != 300 || len(status.Pending) != 1 {
			t.Fatalf("status: %+v", status)
		}
		var decided approvalDecisionResult
		if err := app.Call(ctx, hostipc.MethodApprovalDecision, approvalDecisionParams{ApprovalID: req.ApprovalID, Decision: "allow", Scope: scopeOnce}, &decided); err != nil {
			t.Fatal(err)
		}
		status = approvalIPCStatus(t, ctx, app)
		var grant approvalGrantSummary
		for _, g := range status.Grants {
			if g.ApprovalID == req.ApprovalID {
				grant = g
			}
		}
		if grant.State != "live" || grant.RequestChannel != channelRemoteHuman || grant.DecisionChannel != channelLocalUI {
			t.Fatalf("grant: %+v", grant)
		}
		if consume && !d.approvals.consumeGrant(verbBrowserBrowse, selector, "ses_management") {
			t.Fatal("consume failed")
		}
		args := mustJSON(t, approvalRevokeInput{GrantID: grant.GrantID, ApprovalID: req.ApprovalID})
		var out struct {
			Detail approvalGrantSummary `json:"detail"`
		}
		if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "approval_revoke", Args: args}, &out); err != nil {
			t.Fatal(err)
		}
		want := map[bool]string{false: "revoked", true: "consumed"}[consume]
		if out.Detail.State != want {
			t.Fatalf("terminal: %+v", out.Detail)
		}
		before := approvalJournalCount(t, d.cfg.Store, "policy.grant.revoked")
		if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "approval_revoke", Args: args}, &out); err != nil {
			t.Fatal(err)
		}
		if out.Detail.State != want || approvalJournalCount(t, d.cfg.Store, "policy.grant.revoked") != before {
			t.Fatal("repeat revoke changed terminal/audit")
		}
		for _, g := range approvalIPCStatus(t, ctx, app).Grants {
			if g.GrantID == grant.GrantID && g.State != want {
				t.Fatalf("status lost terminal: %+v", g)
			}
		}
		if d.approvals.consumeGrant(verbBrowserBrowse, selector, "ses_management") {
			t.Fatal("terminal grant admitted again")
		}
	}
}

func TestApprovalManagementRevokesSessionGrant(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	seedApprovalSession(t, d.cfg.Store, "ses_management_reusable", string(CallerRemoteAI))
	req, err := d.approvals.requestApproval("ses_management_reusable", string(CallerRemoteAI), verbComputerObserve, "", "observe this Session")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", scopeSession); err != nil {
		t.Fatal(err)
	}
	status, err := d.approvals.status()
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Grants) != 1 || status.Grants[0].Scope != scopeSession || status.Grants[0].State != "live" {
		t.Fatalf("reusable status: %+v", status.Grants)
	}
	grant := status.Grants[0]
	out, err := d.approvals.revoke(approvalRevokeInput{GrantID: grant.GrantID, ApprovalID: grant.ApprovalID})
	if err != nil {
		t.Fatal(err)
	}
	if out.State != "revoked" || d.approvals.grantAvailable(verbComputerObserve, "", "ses_management_reusable") {
		t.Fatalf("reusable revoke: %+v", out)
	}
}

func TestApprovalManagementRealIPCAuthorization(t *testing.T) {
	var rejected atomic.Bool
	d := credentialIPCTestDaemon(t, func(int) error {
		if rejected.Load() {
			return errors.New("identity changed")
		}
		return nil
	})
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	noCap, noCtx := credentialIPCTestDial(t, d, hostipc.RoleApp)
	for _, command := range []string{"approval_status", "approval_revoke"} {
		in := runtimeCommandInput{Command: command, Args: json.RawMessage(`{}`)}
		var out runtimeCommandOutput
		for _, role := range []hostipc.Role{hostipc.RoleDiagnostics, hostipc.RoleHarness} {
			peer, peerCtx := credentialIPCTestDial(t, d, role, hostipc.CapRuntime)
			credentialIPCRequireError(t, peer.Call(peerCtx, hostipc.MethodRuntimeCommand, in, &out), hostipc.CodeRoleForbidden, "")
		}
		credentialIPCRequireError(t, noCap.Call(noCtx, hostipc.MethodRuntimeCommand, in, &out), hostipc.CodeRoleForbidden, "runtime_command_app_only")
		rejected.Store(true)
		credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, in, &out), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
		rejected.Store(false)
	}
	var out approvalDecisionResult
	params := approvalDecisionParams{ApprovalID: "apr_inert", Decision: "deny"}
	credentialIPCRequireError(t, noCap.Call(noCtx, hostipc.MethodApprovalDecision, params, &out), hostipc.CodeRoleForbidden, "approval_decision_app_only")
	rejected.Store(true)
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodApprovalDecision, params, &out), hostipc.CodeUnauthorizedPeer, "approval_decision_signature_invalid")
}

type failingApprovalLifecycleStore struct{ ApprovalStore }

func (f failingApprovalLifecycleStore) InitializeApprovalLifecycle(time.Time) error {
	return errors.New("injected lifecycle failure")
}
func (f failingApprovalLifecycleStore) ListPendingApprovals() ([]ApprovalRecord, error) {
	return nil, errors.New("injected list failure")
}

func TestApprovalStartupAndStatusPropagateStoreFailures(t *testing.T) {
	a := newApprovalService(failingApprovalLifecycleStore{}, nil)
	if err := a.expireAllPending(); err == nil || !strings.Contains(err.Error(), "injected lifecycle failure") {
		t.Fatalf("startup swallowed failure: %v", err)
	}
	// Override only the list path through a real store, to establish that errors
	// are not indistinguishable from a successful empty state.
	d, _ := approvalTestDaemon(t, BrowserPolicyAsk)
	a.store = failingApprovalLifecycleStore{ApprovalStore: d.approvals.store}
	if _, err := a.status(); err == nil {
		t.Fatal("status converted store error to empty state")
	}
}

func TestApprovalStartupFailurePreventsListenerReadiness(t *testing.T) {
	store, err := OpenRuntimeStore(t.TempDir() + "/runtime.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store; cfg.Secrets = newMemorySecretStore() })
	d.approvals.store = failingApprovalLifecycleStore{ApprovalStore: approvalStore(store)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := d.Run(ctx); err == nil || !strings.Contains(err.Error(), "injected lifecycle failure") {
		t.Fatalf("startup did not fail closed: %v", err)
	}
	if d.hostSrv != nil || d.hostLn != nil {
		t.Fatal("listener became ready after failed approval cleanup")
	}
}

func TestApprovalMalformedDecisionConsumesToken(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_bad_decision", string(CallerRemoteAI))
	req, err := d.approvals.requestApproval("ses_bad_decision", string(CallerRemoteAI), verbBrowserBrowse, "inert", "test only")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "not-a-decision", scopeOnce); approvalErrReason(err) != "invalid_params" {
		t.Fatalf("malformed decision: %v", err)
	}
	if _, err := d.approvals.decideRemote(req.ApprovalID, req.Token, "allow", scopeOnce); approvalErrReason(err) != "approval_token_invalid" {
		t.Fatalf("token replay: %v", err)
	}
	rec, err := approvalStore(store).GetApproval(req.ApprovalID)
	if err != nil || rec.Status != approvalPending {
		t.Fatalf("malformed attempt changed durable request: %+v %v", rec, err)
	}
}

type advancingApprovalSweepStore struct {
	ApprovalStore
	afterSweep func()
}

func (s advancingApprovalSweepStore) ExpirePendingApprovals(at time.Time) ([]ApprovalRecord, error) {
	out, err := s.ApprovalStore.ExpirePendingApprovals(at)
	s.afterSweep()
	return out, err
}

func TestApprovalConsumeResamplesAfterServiceMutexSweepDelay(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	seedApprovalSession(t, store, "ses_sweep_wait", string(CallerRemoteAI))
	base := time.Now().UTC().Truncate(time.Millisecond)
	now := base
	d.approvals.now = func() time.Time { return now }
	req, err := d.approvals.requestApproval("ses_sweep_wait", string(CallerRemoteAI), verbBrowserBrowse, "inert-wait", "test only")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatal(err)
	}
	// Expiry is crossed synchronously while sweep owns the service mutex, not
	// through wall-clock sleeps. Admission must sample again after that wait.
	now = base.Add(approvalOnceTTL - time.Millisecond)
	d.approvals.store = advancingApprovalSweepStore{ApprovalStore: d.approvals.store, afterSweep: func() { now = base.Add(approvalOnceTTL) }}
	if d.approvals.consumeGrant(verbBrowserBrowse, "inert-wait", "ses_sweep_wait") {
		t.Fatal("pre-sweep time admitted an expired Once")
	}
	if approvalJournalCount(t, store, "policy.grant.consumed") != 0 {
		t.Fatal("expired Once was recorded consumed")
	}
}

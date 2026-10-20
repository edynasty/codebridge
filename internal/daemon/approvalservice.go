package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Approval service (architecture §13.2). It replaces the fail-closed
// `policy_ask` dead-end with a real request/decide/consume lifecycle:
//
//   - requestApproval creates a durable pending Approval (the durable record of
//     the request) and mints a random token held IN MEMORY ONLY, keyed by
//     sha256(token). The token is returned exactly once, to the caller that
//     places it in the UI-only _meta of an approval_required result; it is
//     never journaled and never logged.
//   - decideRemote / decideLocal record the decision. The verb and selector are
//     ALWAYS taken from the stored pending approval, never from caller input, so
//     no decision path can widen what was asked for. The remote channel is
//     limited to once/session scope; the local UI may also choose always or
//     project (the store's CHECK constraints reject the illegal combinations).
//   - consumeGrant is the only consumption point: it atomically selects a live
//     grant and revokes a once grant in the same transaction.
//
// A daemon restart invalidates every in-memory token, so all pending approvals
// are expired at startup: a stale pending must never execute later.

// Approval lifetimes.
const (
	// approvalTTL bounds how long a minted token (and its pending approval) is
	// usable. After it, the pending approval is expired.
	approvalTTL = 10 * time.Minute
	// approvalOnceTTL is the fixed unused admission window, not an execution lease.
	approvalOnceTTL = 5 * time.Minute
	// approvalSessionTTL bounds a session-scoped grant.
	approvalSessionTTL = time.Hour
	// maxPendingPerSession caps pending approvals so a caller cannot flood the
	// approval surface.
	maxPendingPerSession = 3
	// approvalSweepInterval throttles the lazy expiry sweep.
	approvalSweepInterval = time.Minute
)

// Approval verbs used by the ask path. They are the frozen runtime verb
// constants (browser.browse, computer.observe, computer.input, secret.read);
// every verb already exists in the schema (VerbSecretRead is a frozen §13.1
// verb whose remote_human prohibition the grants CHECK already encodes), so no
// new verb is invented and no schema CHECK is widened.
const (
	verbBrowserBrowse   = "browser.browse"
	verbComputerObserve = "computer.observe"
	verbComputerInput   = "computer.input"
	verbSecretRead      = "secret.read"
)

// Approval request/decision vocabulary (mirrors the store's CHECK values).
const (
	approvalPending  = "pending"
	approvalApproved = "approved"
	approvalDenied   = "denied"

	channelLocalUI     = "local_ui"
	channelRemoteHuman = "remote_human"

	scopeOnce    = "once"
	scopeSession = "session"
	scopeProject = "project"
	scopeAlways  = "always"
)

// ApprovalRequest is one minted approval. The token is returned exactly once
// and never persisted.
type ApprovalRequest struct {
	ApprovalID    string
	Token         string
	ExpiresAt     time.Time
	Verb          string
	Selector      string
	SessionID     string
	Summary       string
	AllowedScopes []string
}

// ApprovalSummary is the token-free projection of one pending approval, used by
// runtime.health and the UI-only approvals_pending tool.
type ApprovalSummary struct {
	ApprovalID string `json:"approval_id"`
	Verb       string `json:"verb"`
	Selector   string `json:"selector,omitempty"`
	SessionID  string `json:"session_id,omitempty"`
	Summary    string `json:"summary,omitempty"`
	ExpiresAt  string `json:"expires_at"`
}

// tokenEntry binds a token hash to the approval it was minted for, in memory
// only.
type tokenEntry struct {
	approvalID  string
	sessionID   string
	principalID string
	expiresAt   time.Time
}

// approvalError is a stable, machine-readable refusal from the approval
// service. The MCP gate maps it onto the computer tool error categories.
type approvalError struct {
	category string // unavailable | permission_denied | invalid_state
	reason   string
	detail   string
}

func (e *approvalError) Error() string {
	if e.detail == "" {
		return "approval: " + e.reason
	}
	return "approval: " + e.reason + ": " + e.detail
}

func approvalErr(category, reason, detail string) *approvalError {
	return &approvalError{category: category, reason: reason, detail: detail}
}

// approvalService owns the approval lifecycle. It is safe for concurrent use.
type approvalService struct {
	mu        sync.Mutex
	store     ApprovalStore
	log       *slog.Logger
	now       func() time.Time
	tokens    map[[32]byte]tokenEntry
	lastSweep time.Time
	// notify is called (never under mu) after a decision so connected Apps can
	// refresh. It carries no token.
	notify func(ApprovalRecord, string)
}

func newApprovalService(store ApprovalStore, log *slog.Logger) *approvalService {
	if log == nil {
		log = slog.Default()
	}
	return &approvalService{
		store:  store,
		log:    log,
		now:    time.Now,
		tokens: make(map[[32]byte]tokenEntry),
	}
}

// newApprovalID mints an apr_<12hex> id.
func newApprovalID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("daemon: approval id: %w", err)
	}
	return "apr_" + hex.EncodeToString(b[:]), nil
}

// newGrantID mints a grt_<12hex> id.
func newGrantID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("daemon: grant id: %w", err)
	}
	return "grt_" + hex.EncodeToString(b[:]), nil
}

// newApprovalToken mints a 32-byte random token as hex. It is never logged.
func newApprovalToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("daemon: approval token: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// pendingChannel records which channel a pending approval belongs to. The
// approvals table requires a non-empty channel, so the request records the
// channel its caller arrived on; decisions preserve that original route.
func pendingChannel(callerClass string) string {
	if CallerClass(callerClass) == CallerRemoteAI {
		return channelRemoteHuman
	}
	return channelLocalUI
}

// approvalEventPayload renders the bounded, token-free journal payload of one
// approval event. It mirrors the store-side expiry payload shape.
func approvalEventPayload(rec ApprovalRecord, note string) string {
	payload := map[string]string{
		"approval_id": rec.ID,
		"verb":        rec.Verb,
		"selector":    rec.Selector,
		"status":      rec.Status,
		"channel":     rec.Channel,
	}
	if rec.SessionID != "" {
		payload["session_id"] = rec.SessionID
	}
	if rec.Reason != "" {
		payload["summary"] = boundApprovalText(rec.Reason, 256)
	}
	if note != "" {
		payload["note"] = note
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// boundApprovalText truncates a journaled string from the tail, keeping it
// printable and valid UTF-8.
func boundApprovalText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "")
}

// requestApproval creates a durable pending approval and mints its in-memory
// token. Repeated local requests for the same Session/verb/selector reuse the
// pending record, so a caller waiting on a human cannot flood the surface.
// Remote requests retain one result-bound token per request: replacing a token
// behind an already-mounted Widget would make a legitimate human decision fail.
func (a *approvalService) requestApproval(sessionID, callerClass, verb, selector, summary string) (ApprovalRequest, error) {
	return a.requestApprovalBound(sessionID, callerClass, "", verb, selector, summary)
}

func (a *approvalService) requestApprovalBound(sessionID, callerClass, principalID, verb, selector, summary string) (ApprovalRequest, error) {
	if a.store == nil {
		return ApprovalRequest{}, approvalErr("unavailable", "approval_store_unwired", "the durable runtime store is not wired")
	}
	sessionID = strings.TrimSpace(sessionID)
	principalID = strings.TrimSpace(principalID)
	if sessionID == "" {
		return ApprovalRequest{}, approvalErr("invalid_state", "invalid_params", "session_id is required to request an approval")
	}
	if strings.TrimSpace(verb) == "" {
		return ApprovalRequest{}, approvalErr("invalid_state", "invalid_params", "verb is required to request an approval")
	}
	a.mu.Lock()
	req, rec, err := a.requestApprovalLocked(sessionID, callerClass, principalID, verb, selector, summary)
	a.mu.Unlock()
	if err != nil {
		return ApprovalRequest{}, err
	}
	if a.notify != nil {
		a.notify(rec, "pending")
	}
	return req, nil
}

func (a *approvalService) requestApprovalLocked(sessionID, callerClass, principalID, verb, selector, summary string) (ApprovalRequest, ApprovalRecord, error) {
	now := a.now()
	a.sweepLocked(now)
	pending, err := a.store.ListPendingApprovals()
	if err != nil {
		return ApprovalRequest{}, ApprovalRecord{}, approvalErr("unavailable", "internal", err.Error())
	}
	channel := pendingChannel(callerClass)
	count := 0
	if CallerClass(callerClass) != CallerRemoteAI {
		for _, existing := range pending {
			if existing.SessionID == sessionID {
				count++
			}
			if existing.SessionID == sessionID && existing.Verb == verb && existing.Selector == selector && existing.Channel == channel {
				token, terr := newApprovalToken()
				if terr != nil {
					return ApprovalRequest{}, ApprovalRecord{}, approvalErr("unavailable", "internal", terr.Error())
				}
				for key, entry := range a.tokens {
					if entry.approvalID == existing.ID {
						delete(a.tokens, key)
					}
				}
				expires := existing.RequestedAt.Add(approvalTTL)
				a.tokens[sha256.Sum256([]byte(token))] = tokenEntry{approvalID: existing.ID, sessionID: sessionID, principalID: principalID, expiresAt: expires}
				return ApprovalRequest{ApprovalID: existing.ID, Token: token, ExpiresAt: expires, Verb: existing.Verb, Selector: existing.Selector, SessionID: sessionID, Summary: existing.Reason, AllowedScopes: approvalAllowedScopes(existing, channelRemoteHuman)}, existing, nil
			}
		}
	} else {
		for _, existing := range pending {
			if existing.SessionID == sessionID {
				count++
			}
		}
	}
	if count >= maxPendingPerSession {
		return ApprovalRequest{}, ApprovalRecord{}, approvalErr("invalid_state", "approval_pending_overflow", fmt.Sprintf("session %s already has %d pending approvals", sessionID, count))
	}
	id, err := newApprovalID()
	if err != nil {
		return ApprovalRequest{}, ApprovalRecord{}, approvalErr("unavailable", "internal", err.Error())
	}
	token, err := newApprovalToken()
	if err != nil {
		return ApprovalRequest{}, ApprovalRecord{}, approvalErr("unavailable", "internal", err.Error())
	}
	rec := ApprovalRecord{ID: id, SessionID: sessionID, Verb: verb, Selector: selector, Status: approvalPending, Channel: channel, Reason: summary, RequestedAt: now}
	event := ApprovalEvent{SessionID: sessionID, Kind: "policy.approval.requested", Payload: approvalEventPayload(rec, "requested")}
	if err := a.store.PutApproval(rec, nil, []ApprovalEvent{event}); err != nil {
		return ApprovalRequest{}, ApprovalRecord{}, approvalErr("invalid_state", "approval_store_rejected", err.Error())
	}
	decorated, err := a.store.GetApproval(id)
	if err != nil {
		return ApprovalRequest{}, ApprovalRecord{}, approvalErr("unavailable", "approval_store_failed", err.Error())
	}
	expires := now.Add(approvalTTL)
	a.tokens[sha256.Sum256([]byte(token))] = tokenEntry{approvalID: id, sessionID: sessionID, principalID: principalID, expiresAt: expires}
	return ApprovalRequest{ApprovalID: id, Token: token, ExpiresAt: expires, Verb: verb, Selector: selector, SessionID: sessionID, Summary: summary, AllowedScopes: approvalAllowedScopes(decorated, channelRemoteHuman)}, decorated, nil
}

// decideRemote records a decision that arrived through the remote human channel
// (the UI-only approval_decide MCP tool). The token is required and is consumed
// on any attempt.
func (a *approvalService) decideRemote(approvalID, token, decision, scope string, principalID ...string) (ApprovalRecord, error) {
	return a.decide(approvalID, token, decision, scope, channelRemoteHuman, true, principalID...)
}

// decideLocal records a decision that arrived through the local UI (the Host
// IPC approval.decision method, already gated on a signature-verified app
// connection). No token is involved; any outstanding token for the approval is
// invalidated.
func (a *approvalService) decideLocal(approvalID, decision, scope string) (ApprovalRecord, error) {
	return a.decide(approvalID, "", decision, scope, channelLocalUI, false)
}

func (a *approvalService) decide(approvalID, token, decision, scope, channel string, requireToken bool, principalID ...string) (ApprovalRecord, error) {
	a.mu.Lock()
	rec, granted, err := a.decideLocked(approvalID, token, decision, scope, channel, requireToken, principalID...)
	a.mu.Unlock()
	if err == nil && a.notify != nil {
		a.notify(rec, granted)
	}
	return rec, err
}

func (a *approvalService) decideLocked(approvalID, token, decision, scope, channel string, requireToken bool, principalID ...string) (ApprovalRecord, string, error) {
	if a.store == nil {
		return ApprovalRecord{}, "", approvalErr("unavailable", "approval_store_unwired", "the durable runtime store is not wired")
	}
	approvalID = strings.TrimSpace(approvalID)
	now := a.now()

	var entry tokenEntry
	if requireToken {
		key := sha256.Sum256([]byte(token))
		found, ok := a.tokens[key]
		// Single use: the token is dropped on ANY decision attempt, so a
		// replay after a decision can never be accepted.
		delete(a.tokens, key)
		if !ok {
			return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_token_invalid", "the approval token is unknown or was already used")
		}
		if subtle.ConstantTimeCompare([]byte(found.approvalID), []byte(approvalID)) != 1 {
			return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_token_invalid", "the approval token does not match the approval id")
		}
		entry = found
		currentPrincipal := ""
		if len(principalID) > 0 {
			currentPrincipal = strings.TrimSpace(principalID[0])
		}
		if found.principalID != "" && subtle.ConstantTimeCompare([]byte(found.principalID), []byte(currentPrincipal)) != 1 {
			return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_principal_mismatch", "the approval token belongs to a different authenticated principal")
		}
	} else {
		// The local decision path has no token; invalidate any outstanding one
		// so a remote decision can never follow a local one.
		for key, e := range a.tokens {
			if e.approvalID == approvalID {
				delete(a.tokens, key)
			}
		}
	}
	if approvalID == "" {
		return ApprovalRecord{}, "", approvalErr("invalid_state", "invalid_params", "approval_id is required")
	}
	if decision != "allow" && decision != "deny" {
		return ApprovalRecord{}, "", approvalErr("invalid_state", "invalid_params", "decision must be allow or deny")
	}
	rec, err := a.store.GetApproval(approvalID)
	if err != nil {
		return ApprovalRecord{}, "", approvalErr("invalid_state", "unknown_approval", err.Error())
	}
	if requireToken && entry.sessionID != rec.SessionID {
		return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_binding_mismatch", "the approval token is not bound to this approval's session")
	}

	decided := rec
	decided.DecisionChannel = channel
	decided.DecidedAt = now
	if decision == "deny" {
		decided.Status = approvalDenied
		event := ApprovalEvent{SessionID: rec.SessionID, Kind: "policy.approval.decided", Payload: approvalEventPayload(decided, "denied")}
		out, err := a.store.DecideApproval(decided, nil, []ApprovalEvent{event}, a.now, approvalTTL)
		return checkedApprovalDecision(out, approvalDenied, "", err)
	}

	if scope == "" {
		scope = scopeOnce
	}
	if !validGrantScope(scope) {
		return ApprovalRecord{}, "", approvalErr("invalid_state", "invalid_params", "scope must be once, session, always or project")
	}
	if channel == channelRemoteHuman && rec.Channel != channelRemoteHuman {
		return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_invalid_channel", "a remote callback cannot decide a local-only request")
	}
	if channel == channelRemoteHuman && (rec.Verb == verbSecretRead || rec.Verb == "cloud.upload") {
		return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_verb_forbidden", "this capability requires the signed local App")
	}
	if channel == channelRemoteHuman && (scope == scopeProject || scope == scopeAlways) {
		return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_scope_widening", "a remote callback cannot create durable authority")
	}
	if rec.Channel == channelRemoteHuman && channel == channelLocalUI && (scope == scopeProject || scope == scopeAlways) {
		_, site, err := decodeBrowserSelector(rec.Selector)
		if rec.Verb != verbBrowserBrowse || err != nil || site == "" || site == "*" {
			return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_scope_widening", "durable local approval requires an exact browser profile and canonical site")
		}
	}
	if !approvalScopeAllowed(rec, channel, scope) {
		return ApprovalRecord{}, "", approvalErr("permission_denied", "approval_scope_denied", "the requested scope is not valid for this approval resource and decision channel")
	}
	grantID, err := newGrantID()
	if err != nil {
		return ApprovalRecord{}, "", approvalErr("unavailable", "internal", err.Error())
	}
	grant := GrantRecord{
		ID:         grantID,
		Verb:       rec.Verb,
		Selector:   rec.Selector,
		Scope:      scope,
		SessionID:  rec.SessionID,
		ProjectID:  rec.ProjectID,
		ApprovalID: rec.ID,
		Channel:    channel,
		CreatedAt:  now,
	}
	if scope == scopeOnce {
		grant.ExpiresAt = now.Add(approvalOnceTTL)
	}
	if scope == scopeSession {
		grant.ExpiresAt = now.Add(approvalSessionTTL)
	}
	decided.Status = approvalApproved
	event := ApprovalEvent{SessionID: rec.SessionID, Kind: "policy.approval.decided", Payload: approvalEventPayload(decided, scope)}
	out, err := a.store.DecideApproval(decided, &grant, []ApprovalEvent{event}, a.now, approvalTTL)
	return checkedApprovalDecision(out, approvalApproved, scope, err)
}

func checkedApprovalDecision(rec ApprovalRecord, expected, scope string, err error) (ApprovalRecord, string, error) {
	if err != nil {
		var aerr *approvalError
		if errors.As(err, &aerr) {
			return rec, "", err
		}
		for _, reason := range []string{"approval_not_pending", "approval_invalid_channel", "approval_scope_denied", "approval_session_closed", "approval_invalid_grant", "approval_verb_forbidden", "approval_scope_widening"} {
			if strings.Contains(err.Error(), reason) {
				category := "invalid_state"
				if reason == "approval_scope_denied" || reason == "approval_scope_widening" || reason == "approval_verb_forbidden" || reason == "approval_invalid_channel" {
					category = "permission_denied"
				}
				return rec, "", approvalErr(category, reason, "the durable approval decision was refused")
			}
		}
		return rec, "", approvalErr("invalid_state", "approval_store_rejected", err.Error())
	}
	if rec.Status == "expired" {
		return rec, "", approvalErr("invalid_state", "approval_expired", "the approval deadline has passed")
	}
	if rec.Status != expected {
		return rec, "", approvalErr("invalid_state", "approval_not_pending", "approval is "+rec.Status)
	}
	return rec, scope, nil
}

func validGrantScope(scope string) bool {
	switch scope {
	case scopeOnce, scopeSession, scopeAlways, scopeProject:
		return true
	default:
		return false
	}
}

// grantAvailable reports whether a live grant already covers verb+selector for
// the session, without consuming it. The atomic consumption happens in the
// broker (consumeGrant), so a concurrent caller can never double-spend a once
// grant.
func (a *approvalService) grantAvailable(verb, selector, sessionID string) bool {
	if a.store == nil || sessionID == "" {
		return false
	}
	a.mu.Lock()
	a.sweepLocked(a.now())
	a.mu.Unlock()
	now := a.now()
	grants, err := a.store.LiveGrants(verb, selector, sessionID, now)
	if err != nil {
		a.log.Error("approval grant lookup failed", "verb", verb, "error", err.Error())
		return false
	}
	return len(grants) > 0
}

// waitForDecision waits only for a human decision on an already-created local
// approval. It never decides, retries, or extends the request. The durable
// approval row remains authoritative, so notification loss and App reconnects
// cannot grant authority or strand the caller indefinitely.
func (a *approvalService) waitForDecision(ctx context.Context, req ApprovalRequest) (ApprovalRecord, error) {
	if a == nil || a.store == nil {
		return ApprovalRecord{}, approvalErr("unavailable", "approval_store_unwired", "the durable runtime store is not wired")
	}
	deadline := req.ExpiresAt
	if deadline.IsZero() {
		deadline = a.now().Add(approvalTTL)
	}
	wait := deadline.Sub(a.now())
	if wait < 0 {
		wait = 0
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	read := func() (ApprovalRecord, error) {
		rec, err := a.store.GetApproval(req.ApprovalID)
		if err != nil {
			return ApprovalRecord{}, approvalErr("unavailable", "approval_store_failed", err.Error())
		}
		if rec.SessionID != req.SessionID || rec.Verb != req.Verb || rec.Selector != req.Selector {
			return rec, approvalErr("permission_denied", "approval_binding_mismatch", "the durable approval no longer matches the requested capability")
		}
		switch rec.Status {
		case approvalApproved:
			return rec, nil
		case approvalDenied:
			return rec, approvalErr("permission_denied", "approval_denied", "the human denied this request")
		case "expired":
			return rec, approvalErr("invalid_state", "approval_expired", "the approval deadline has passed")
		case approvalPending:
			return rec, nil
		default:
			return rec, approvalErr("invalid_state", "approval_not_pending", "the approval entered an unknown terminal state")
		}
	}
	for {
		rec, err := read()
		if err != nil || rec.Status == approvalApproved {
			return rec, err
		}
		select {
		case <-ctx.Done():
			return ApprovalRecord{}, approvalErr("invalid_state", "approval_wait_cancelled", "the local caller stopped waiting; the pending request remains governed by its original deadline")
		case <-timer.C:
			if _, err := a.store.ExpirePendingApprovals(a.now().Add(-approvalTTL)); err != nil {
				return ApprovalRecord{}, approvalErr("unavailable", "approval_store_failed", err.Error())
			}
			return read()
		case <-ticker.C:
		}
	}
}

// consumeGrant atomically consumes a live grant matching verb+selector for the
// session, revoking it when its scope is once. It is the only place a grant is
// spent.
func (a *approvalService) consumeGrant(verb, selector, sessionID string) bool {
	if a.store == nil || sessionID == "" {
		return false
	}
	a.mu.Lock()
	a.sweepLocked(a.now())
	a.mu.Unlock()
	now := a.now()
	grant, err := a.store.ConsumeGrant(verb, selector, sessionID, now)
	if err != nil {
		a.log.Error("approval grant consumption failed", "verb", verb, "error", err.Error())
		return false
	}
	return grant != nil
}

// expireAllPending expires every pending approval. It runs at daemon startup:
// in-memory tokens do not survive a restart, so a stale pending must never
// execute later.
func (a *approvalService) expireAllPending() error {
	if a.store == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tokens = make(map[[32]byte]tokenEntry)
	now := a.now()
	if err := a.store.InitializeApprovalLifecycle(now); err != nil {
		return fmt.Errorf("approval startup invalidation: %w", err)
	}
	a.lastSweep = now
	return nil
}

// sweepLocked drops expired in-memory tokens and, at most once per interval,
// expires stale durable pending approvals. Callers must hold a.mu.
func (a *approvalService) sweepLocked(now time.Time) {
	for key, e := range a.tokens {
		if !now.Before(e.expiresAt) {
			delete(a.tokens, key)
		}
	}
	if now.Sub(a.lastSweep) < approvalSweepInterval {
		return
	}
	a.lastSweep = now
	if a.store == nil {
		return
	}
	if _, err := a.store.ExpirePendingApprovals(now.Add(-approvalTTL)); err != nil {
		a.log.Error("approval expiry sweep failed", "error", err.Error())
	}
}

// pendingCount reports the number of durable pending approvals after applying
// lazy expiry.
func (a *approvalService) pendingCount() int {
	if a.store == nil {
		return 0
	}
	a.mu.Lock()
	now := a.now()
	a.sweepLocked(now)
	a.mu.Unlock()
	pending, err := a.store.ListPendingApprovals()
	if err != nil {
		a.log.Error("pending approval listing failed", "error", err.Error())
		return 0
	}
	return len(pending)
}

// pendingExists reports whether a durable pending approval already covers
// verb+selector, so an authority gate never stacks duplicate pendings.
func (a *approvalService) pendingExists(verb, selector string) bool {
	if a.store == nil {
		return false
	}
	a.mu.Lock()
	now := a.now()
	a.sweepLocked(now)
	a.mu.Unlock()
	pending, err := a.store.ListPendingApprovals()
	if err != nil {
		return false
	}
	for _, rec := range pending {
		if rec.Verb == verb && rec.Selector == selector {
			return true
		}
	}
	return false
}

// summaries lists the pending approvals (token-free) for runtime.health and the
// UI-only approvals_pending tool.
func (a *approvalService) summaries() []ApprovalSummary {
	if a.store == nil {
		return nil
	}
	a.mu.Lock()
	now := a.now()
	a.sweepLocked(now)
	a.mu.Unlock()
	pending, err := a.store.ListPendingApprovals()
	if err != nil {
		a.log.Error("pending approval listing failed", "error", err.Error())
		return nil
	}
	out := make([]ApprovalSummary, 0, len(pending))
	for _, rec := range pending {
		out = append(out, summaryOf(rec))
	}
	return out
}

// summaryOf projects one approval onto the token-free summary shape.
func summaryOf(rec ApprovalRecord) ApprovalSummary {
	expires := rec.RequestedAt.Add(approvalTTL)
	if rec.RequestedAt.IsZero() {
		expires = time.Time{}
	}
	expiresText := ""
	if !expires.IsZero() {
		expiresText = expires.UTC().Format(time.RFC3339Nano)
	}
	return ApprovalSummary{
		ApprovalID: rec.ID,
		Verb:       rec.Verb,
		Selector:   rec.Selector,
		SessionID:  rec.SessionID,
		Summary:    rec.Reason,
		ExpiresAt:  expiresText,
	}
}

func approvalAllowedScopes(rec ApprovalRecord, decisionChannel string) []string {
	if rec.SessionCallerClass == "" || (rec.Channel != channelLocalUI && rec.Channel != channelRemoteHuman) ||
		(decisionChannel != channelLocalUI && decisionChannel != channelRemoteHuman) {
		return []string{}
	}
	if decisionChannel == channelRemoteHuman && rec.Channel != channelRemoteHuman {
		return []string{}
	}
	if rec.Verb == verbSecretRead || rec.Verb == "cloud.upload" {
		if decisionChannel == channelRemoteHuman {
			return []string{}
		}
		return []string{scopeOnce, scopeSession}
	}
	if rec.Verb == verbBrowserBrowse {
		_, site, err := decodeBrowserSelector(rec.Selector)
		if err != nil || site == "" || site == "*" {
			// site:null is only qualified-browser startup authority; a durable
			// scope would not authorize a site and would outlive its useful
			// staged profile. Wildcards are never promoted by a human decision.
			return []string{scopeOnce}
		}
		scopes := []string{scopeOnce, scopeSession}
		if decisionChannel == channelLocalUI {
			if rec.ProjectID != "" {
				scopes = append(scopes, scopeProject)
			}
			scopes = append(scopes, scopeAlways)
		}
		return scopes
	}
	if rec.Verb == "agent.start" {
		return []string{scopeOnce, scopeSession}
	}
	return []string{scopeOnce, scopeSession}
}

func approvalScopeAllowed(rec ApprovalRecord, decisionChannel, scope string) bool {
	for _, allowed := range approvalAllowedScopes(rec, decisionChannel) {
		if allowed == scope {
			return true
		}
	}
	return false
}

// PendingApprovals reports the durable pending approval count for runtime.health.
func (d *Daemon) PendingApprovals() int {
	if d.approvals == nil {
		return 0
	}
	return d.approvals.pendingCount()
}

// ApprovalSummaries lists pending approvals (token-free) for runtime.health.
func (d *Daemon) ApprovalSummaries() []ApprovalSummary {
	if d.approvals == nil {
		return nil
	}
	return d.approvals.summaries()
}

// gateOutcome is the policy gate's decision for one model-visible capability.
type gateOutcome struct {
	// allow is true when the call may proceed (policy allow, or a live grant
	// already covers it).
	allow bool
	// required is set when an approval was created and the caller must return
	// an approval_required result carrying its token in _meta.
	required *ApprovalRequest
	// err is a hard refusal.
	err *computerError
}

// approvalGate applies the policy for one verb. When the policy is allow it
// passes through untouched. When the policy is ask it first checks for a live
// approval grant for the session (a granted once/session approval), and only
// then creates a new approval request. It never creates a durable session side
// effect, so the caller can return approval_required before anything starts.
func (d *Daemon) approvalGate(policyAsk bool, verb, selector, sessionID, callerClass, summary string) gateOutcome {
	if !policyAsk {
		return gateOutcome{allow: true}
	}
	if d.approvals == nil {
		return gateOutcome{err: computerErr("approval_required", "policy_ask",
			"the approval service is not wired; start the daemon with the explicit local opt-in policy")}
	}
	if d.approvals.grantAvailable(verb, selector, sessionID) {
		return gateOutcome{allow: true}
	}
	principalID := ""
	if nativeFileClass(CallerClass(callerClass)) {
		if registry, registryErr := d.projectRegistry(); registryErr == nil {
			if session, sessionErr := registry.store.GetSession(sessionID); sessionErr == nil {
				principalID = session.PrincipalID
			}
		}
	}
	req, err := d.approvals.requestApprovalBound(sessionID, callerClass, principalID, verb, selector, summary)
	if err != nil {
		var aerr *approvalError
		if errors.As(err, &aerr) {
			return gateOutcome{err: computerErr(aerr.category, aerr.reason, aerr.detail)}
		}
		return gateOutcome{err: computerErr("invalid_state", "internal", err.Error())}
	}
	return gateOutcome{required: &req}
}

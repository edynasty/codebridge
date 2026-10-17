package daemon

// Phase 1.6 Slice 3 — typed action batches (design §5, §6).
//
// browser_act validates the ENTIRE batch shape, ref membership and action
// eligibility before any effect (whole-batch preflight), then executes
// sequentially with per-action revalidation: state, deadlines, grant
// liveness/reservation, engine/page/frame generations and the exact node
// identity resolved immediately before dispatch. The batch stops on the
// first stale/permission failure, document navigation (including
// same-document transitions), origin change, dialog, popup, auth boundary
// or deadline. Completed prefixes stay completed; the suffix is skipped.
// Unknown effects are reported as unknown and NEVER automatically replayed
// (an admitted act consumed its observation; the caller must re-observe).
//
// Ordinary fill refuses password fields BEFORE writing and routes the
// session into auth_required (§9): the engine may stay headless, but no
// caller observe/act/navigate runs while it waits.

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Batch defaults (design §5, §12 — tunable).
const (
	browserBatchMaxActions   = 16
	browserFillMaxBytes      = 8192
	browserBatchMaxBytes     = 64 * 1024
	browserSelectMaxOptions  = 16
	browserActDeadline       = 10 * time.Second
	browserActDeadlineMax    = 15 * time.Second
	browserTerminalWaitLimit = 3 * time.Second
)

// browserAction is one typed action of a batch (closed union, §5).
// secure_fill (Slice 4, §7) cites one observed username ref + password ref
// and a credential id; the secret material is never an action field — it is
// read from the Keychain only after every authorization/preflight check.
type browserAction struct {
	Kind       string   `json:"kind"` // click|fill|select|press|dialog|secure_fill
	Ref        string   `json:"ref,omitempty"`
	Text       string   `json:"text,omitempty"`
	OptionRefs []string `json:"option_refs,omitempty"`
	Key        string   `json:"key,omitempty"`
	Decision   string   `json:"decision,omitempty"`
	// secure_fill only:
	CredentialID string `json:"credential_id,omitempty"`
	UsernameRef  string `json:"username_ref,omitempty"`
	PasswordRef  string `json:"password_ref,omitempty"`
}

// credentialIDForAction returns the journal metadata credential id: the cited
// id for secure_fill, "" for every other kind (design §10: credential_id if
// applicable). It is metadata only — never secret material.
func credentialIDForAction(a browserAction) string {
	if a.Kind == "secure_fill" {
		return a.CredentialID
	}
	return ""
}

// browserWait is the optional terminal wait (closed union, §5).
type browserWait struct {
	Kind  string `json:"kind"` // target_state|text_present|navigation
	Ref   string `json:"ref,omitempty"`
	State string `json:"state,omitempty"` // visible|hidden|enabled
	Text  string `json:"text,omitempty"`
}

// browserActionResult is one action outcome in the Result envelope.
type browserActionResult struct {
	Index   int      `json:"index"`
	Status  string   `json:"status"` // completed|refused|unknown|skipped
	Effects []string `json:"effects"`
}

// browserOperationError is the post-admission error field of the Result.
type browserOperationError struct {
	Category    string `json:"category"`
	Reason      string `json:"reason"`
	ActionIndex *int   `json:"action_index,omitempty"`
	Dispatch    string `json:"dispatch"` // none|started|unknown
	Retry       string `json:"retry"`    // fresh_observation|approval_then_replan|human|new_session|none
}

// browserResultOutput is the Result envelope shared by browser_act and
// browser_navigate (design §5).
type browserResultOutput struct {
	V                      int                    `json:"v"`
	BrowserSessionID       string                 `json:"browser_session_id"`
	State                  string                 `json:"state"`
	OperationID            string                 `json:"operation_id,omitempty"`
	Actions                []browserActionResult  `json:"actions"`
	Observation            *observationOutput     `json:"observation,omitempty"`
	ObservationUnavailable string                 `json:"observation_unavailable,omitempty"`
	Error                  *browserOperationError `json:"error,omitempty"`
	// Approval is set only on a pre-effect approval_required result. The token
	// remains exclusively in CallToolResult._meta.
	Approval      *approvalHintOutput `json:"approval,omitempty"`
	JournalCursor int64               `json:"journal_cursor"`
}

// browserActInput is the browser_act request.
type browserActInput struct {
	BrowserSessionID string          `json:"browser_session_id"`
	SessionID        string          `json:"session_id"`
	PageID           string          `json:"page_id"`
	ObservationID    string          `json:"observation_id"`
	Actions          []browserAction `json:"actions"`
	Wait             *browserWait    `json:"wait,omitempty"`
	DeadlineMS       int             `json:"deadline_ms,omitempty"`
}

// actBrowser is browser_act (whole flow). Pre-admission failures return a
// *browserError (the tool renders the refusal without an operation id);
// post-admission outcomes are reported in the Result envelope.
func (d *Daemon) actBrowser(ctx context.Context, in browserActInput) (browserResultOutput, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return browserResultOutput{}, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[in.BrowserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return browserResultOutput{}, browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	if in.SessionID == "" || open.sessionID != in.SessionID {
		return browserResultOutput{}, browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
	if open.pageID != in.PageID {
		return browserResultOutput{}, browserErr("invalid_state", "unknown_page", "page is not part of this browser session")
	}
	// Operation lane (design §6): no two interaction operations admit or
	// mutate this page concurrently; the whole-batch preflight, admission,
	// dispatch and capture below are one serialized unit.
	if cerr := d.browserLane(ctx, in.BrowserSessionID, open); cerr != nil {
		return browserResultOutput{}, cerr
	}
	defer open.opMu.Unlock()
	record, gerr := store.GetBrowserSession(in.BrowserSessionID)
	if gerr != nil {
		return browserResultOutput{}, browserErr("unavailable", "internal", gerr.Error())
	}
	if record.State == "auth_required" || record.State == "login" || record.State == "starting" {
		return browserResultOutput{}, browserErr("invalid_state", record.State, "browser session is not available to callers; browser_status and browser_stop remain available")
	}
	// The cited observation must be THE live observation of this page,
	// owned by this caller session, unconsumed and inside the idle TTL.
	// Age only bounds memory; the generation+identity checks below decide
	// freshness (§4, §6).
	d.browser.mu.Lock()
	obs := open.observation
	d.browser.mu.Unlock()
	if obs == nil || obs.id != in.ObservationID {
		return browserResultOutput{}, browserErr("invalid_state", "stale_ref",
			"observation is not the live observation of this page; call browser_observe for a fresh one")
	}
	if obs.sessionID != open.sessionID || obs.pageID != open.pageID || obs.browserSessionID != in.BrowserSessionID {
		return browserResultOutput{}, browserErr("invalid_state", "stale_ref", "observation is bound to another session or page")
	}
	if obs.consumed {
		return browserResultOutput{}, browserErr("invalid_state", "stale_ref",
			"observation was consumed by an admitted operation; observe again (A04)")
	}
	if time.Since(obs.capturedAt) > browserObservationIdleTTL {
		return browserResultOutput{}, browserErr("invalid_state", "stale_ref", "observation exceeded its idle lifetime; observe again")
	}
	gens := open.engine.Generations(open.session)
	if gens.Launch != obs.engineEpoch || gens.Document != obs.documentEpoch || gens.Context != obs.contextGen {
		return browserResultOutput{}, browserErr("invalid_state", "stale_ref",
			"the page changed since this observation (generation mismatch); observe again")
	}
	// Whole-batch preflight (A06): shape, sizes, closed unions, ref
	// membership, action eligibility — before any effect.
	if cerr := preflightBatch(in.Actions, in.Wait, obs); cerr != nil {
		// An ordinary fill citing a password field is refused before any
		// write AND routes the session to auth_required (§9, A06).
		if cerr.Reason == "password_field" {
			// Fail closed: if the auth_required transition cannot be
			// recorded the session was hard-closed inside the transition;
			// surface that instead of pretending the session merely waits.
			if terr := d.transitionAuthRequired(store, in.BrowserSessionID, open, "password_input_refused"); terr != nil {
				return browserResultOutput{}, terr
			}
			return browserResultOutput{}, browserErr("invalid_state", "auth_required",
				"ordinary fill never writes password fields; the browser session now waits for local login")
		}
		return browserResultOutput{}, cerr
	}
	// secure_fill preflight (design §5/§7, A06/A13): credential liveness,
	// exact-origin binding and live secret.read authority — validated whole-
	// batch BEFORE admission, before any browse once-grant is consumed and
	// before any effect or Keychain read. The durable credential revision is
	// pinned here; an update/delete after this point invalidates the fill.
	securePlan, scerr := d.preflightSecureFill(ctx, store, open, obs, in.Actions)
	if scerr != nil {
		return browserResultOutput{}, scerr
	}
	// Required grant revalidation through an admitted batch (§2/§6): the
	// batch admission consumes a once grant (with a reservation until the
	// batch deadline) and every action revalidates the live grant.
	if open.admittedSite != "" {
		admission := d.admitBrowserGrant(open.sessionID, open.profileID, open.admittedSite, open.ephemeral, true)
		if admission.err != nil {
			return browserResultOutput{}, admission.err
		}
		if !admission.granted {
			return browserResultOutput{}, browserErr("approval_required", "site_not_granted",
				"no live browser.browse grant covers this page's site; request the approval and re-observe")
		}
		if admission.consumed != nil && admission.consumed.Scope == "once" {
			deadline := browserActDeadline
			if in.DeadlineMS > 0 {
				deadline = time.Duration(in.DeadlineMS) * time.Millisecond
			}
			if deadline > browserActDeadlineMax {
				deadline = browserActDeadlineMax
			}
			d.setBrowserReservation(in.BrowserSessionID, admission.consumed.ID, open.admittedSite, time.Now().Add(deadline))
		}
	}
	// Admission: mint the operation id and consume the cited observation +
	// invalidate every live observation of the page (§4). After this point
	// failures are Result errors, never bare refusals. Each action's
	// browser.action "started" event is written by the engine's
	// beforeEffect hook immediately before ITS OWN possible effect dispatch
	// — never pre-written for the batch and never written for a
	// pre-effect refusal — so a transition after action N leaves the suffix
	// N+1… without started events, an action refused before its effect
	// boundary leaves no execution record at all, and crash recovery can
	// only ever find genuinely dispatched work unterminated (design §10).
	operationID, oerr := newBrowserOpaqueID("bop_")
	if oerr != nil {
		d.clearBrowserReservation(in.BrowserSessionID)
		return browserResultOutput{}, browserErr("unavailable", "internal", oerr.Error())
	}
	d.browser.mu.Lock()
	if open.observation != nil {
		open.observation.consumed = true
	}
	open.observation = nil
	d.browser.mu.Unlock()
	deadline := browserActDeadline
	if in.DeadlineMS > 0 {
		deadline = time.Duration(in.DeadlineMS) * time.Millisecond
	}
	if deadline > browserActDeadlineMax {
		deadline = browserActDeadlineMax
	}
	deadlineAt := time.Now().Add(deadline)
	baseline := open.engine.Generations(open.session)

	results := make([]browserActionResult, len(in.Actions))
	stopReason := ""
	journalFailed := false
	journalIdx := -1
	var opErr *browserOperationError
	for i, action := range in.Actions {
		if stopReason != "" {
			results[i] = browserActionResult{Index: i, Status: "skipped", Effects: []string{}}
			continue
		}
		if time.Now().After(deadlineAt) {
			results[i] = browserActionResult{Index: i, Status: "skipped", Effects: []string{}}
			stopReason = "deadline"
			opErr = &browserOperationError{Category: "invalid_state", Reason: "deadline_exceeded", ActionIndex: &i, Dispatch: "none", Retry: "fresh_observation"}
			continue
		}
		// Per-action revalidation: generations, grant liveness, dialog
		// state, then dispatch (§6).
		now := open.engine.Generations(open.session)
		if now.Launch != obs.engineEpoch || now.Document != obs.documentEpoch || now.Context != obs.contextGen || now.Transitions != baseline.Transitions {
			results[i] = browserActionResult{Index: i, Status: "skipped", Effects: []string{}}
			stopReason = "transition"
			opErr = &browserOperationError{Category: "invalid_state", Reason: "stale_ref", ActionIndex: &i, Dispatch: "none", Retry: "fresh_observation"}
			continue
		}
		if open.admittedSite != "" && !d.browserGrantLive(open.sessionID, open.profileID, open.admittedSite, open.ephemeral) &&
			!d.browserReservationCovers(in.BrowserSessionID, open.admittedSite, time.Now()) {
			results[i] = browserActionResult{Index: i, Status: "skipped", Effects: []string{}}
			stopReason = "grant"
			opErr = &browserOperationError{Category: "permission_denied", Reason: "policy_deny", ActionIndex: &i, Dispatch: "none", Retry: "approval_then_replan"}
			continue
		}
		if _, _, dialogOpen := open.engine.DialogState(open.session); dialogOpen && action.Kind != "dialog" {
			results[i] = browserActionResult{Index: i, Status: "refused", Effects: []string{}}
			stopReason = "dialog"
			opErr = &browserOperationError{Category: "invalid_state", Reason: "session_state", ActionIndex: &i, Dispatch: "none", Retry: "fresh_observation"}
			continue
		}
		// Dispatch with journaling AT the effect boundary: the engine fires
		// beforeEffect after every pre-effect guard passed, immediately
		// before the first operation that can produce a modeled effect, and
		// that hook persists this action's browser.action "started" phase.
		// A refusal raised before the hook never writes started (no
		// misleading execution record); once started is persisted, every
		// normal return closes it with exactly one terminal phase —
		// completed or unknown (design §10, closed phase set). If started
		// cannot be persisted, the hook fails and the engine aborts before
		// any effect: an unjournaled action must never run.
		var journalErr error
		started := false
		credID := credentialIDForAction(action)
		beforeEffect := func() error {
			if lease, _ := ctx.Value(browserDelegateContextKey{}).(*browserDelegateLease); lease != nil && !d.browserDelegateLive(lease) {
				return errors.New("permission_denied: delegate_inactive")
			}
			if jerr := store.BrowserOperationEvent(in.BrowserSessionID, operationID, action.Kind, obs.id, credID, open.admittedSite, "started", i, nil); jerr != nil {
				journalErr = jerr
				return jerr
			}
			started = true
			return nil
		}
		var status string
		var effects engineEffects
		var aerr error
		if action.Kind == "secure_fill" {
			status, effects, aerr = d.dispatchSecureFill(ctx, store, open, obs, action, securePlan, beforeEffect)
		} else {
			status, effects, aerr = d.dispatchAction(ctx, open, obs, action, beforeEffect)
		}
		if journalErr != nil {
			d.log.Error("browser action start could not be journaled", "browser_session_id", in.BrowserSessionID, "error", journalErr.Error())
			results[i] = browserActionResult{Index: i, Status: "skipped", Effects: []string{}}
			stopReason = "journal_pre"
			opErr = &browserOperationError{Category: "unavailable", Reason: "journal_unavailable", ActionIndex: &i, Dispatch: "none", Retry: "none"}
			continue
		}
		results[i] = browserActionResult{Index: i, Status: status, Effects: effectCodes(effects)}
		switch {
		case aerr == nil:
			if jerr := store.BrowserOperationEvent(in.BrowserSessionID, operationID, action.Kind, obs.id, credID, open.admittedSite, "completed", i, effectCodes(effects)); jerr != nil {
				// Journal failure AFTER dispatch: the completion is not
				// durable, so the outcome is unknown, not completed.
				// Withhold page output, tear the engine down and report
				// journal_unavailable with unknown dispatch (design §10).
				// The started entry deliberately remains open: it is
				// genuinely unresolved post-dispatch work that store
				// recovery reconciles as unknown.
				results[i].Status = "unknown"
				journalFailed, journalIdx = true, i
				stopReason = "journal"
				break
			}
			if effects.Navigated || effects.DialogOpened || effects.PopupOpened {
				// A post-dispatch transition stops the suffix even when the
				// effect was intended (§6).
				for j := i + 1; j < len(in.Actions); j++ {
					results[j] = browserActionResult{Index: j, Status: "skipped", Effects: []string{}}
				}
				stopReason = "transition"
			}
		case errors.Is(aerr, errEngineUnknownEffect) || (started && !isConfirmedNoEffectRefusal(aerr)):
			// Unresolved dispatch: the effect boundary was crossed (or the
			// engine reported the outcome unknown explicitly). Any
			// uncategorized post-boundary failure lands here too — a
			// possible effect is never reported as refused.
			results[i].Status = "unknown"
			opErr = &browserOperationError{Category: "invalid_state", Reason: "effect_unknown", ActionIndex: &i, Dispatch: "unknown", Retry: "fresh_observation"}
			if jerr := store.BrowserOperationEvent(in.BrowserSessionID, operationID, action.Kind, obs.id, credID, open.admittedSite, "unknown", i, nil); jerr != nil {
				journalFailed, journalIdx = true, i
				stopReason = "journal"
			} else {
				stopReason = "unknown"
			}
		case errors.Is(aerr, errEnginePasswordField):
			// Late password refusal: the dispatched fill guard refused
			// BEFORE writing (§7 boundary). Close the execution record with
			// its definitive no-effect outcome, then route auth_required.
			results[i].Status = "refused"
			if started {
				if jerr := store.BrowserOperationEvent(in.BrowserSessionID, operationID, action.Kind, obs.id, credID, open.admittedSite, "completed", i, effectCodes(engineEffects{})); jerr != nil {
					results[i].Status = "unknown"
					journalFailed, journalIdx = true, i
					stopReason = "journal"
					break
				}
			}
			if terr := d.transitionAuthRequired(store, in.BrowserSessionID, open, "password_input_refused"); terr != nil {
				opErr = &browserOperationError{Category: terr.Category, Reason: terr.Reason, ActionIndex: &i, Dispatch: dispatchState(started), Retry: "new_session"}
			} else {
				opErr = &browserOperationError{Category: "invalid_state", Reason: "auth_required", ActionIndex: &i, Dispatch: dispatchState(started), Retry: "human"}
			}
			stopReason = "auth"
		case errors.Is(aerr, errSecretMissing):
			results[i].Status = "refused"
			opErr = &browserOperationError{Category: "invalid_state", Reason: "keychain_item_missing", ActionIndex: &i, Dispatch: "none", Retry: "human"}
			stopReason = "auth"
		case errors.Is(aerr, errKeychainLocked):
			// Keychain locked/denied at the pre-effect read: NO OS prompt was
			// raised (the backend disables user interaction), zero writes
			// happened and started never fired (dispatch none). The session
			// routes to auth_required (keychain_locked) for local human action
			// (design §7/§9, A14: lock -> human).
			results[i].Status = "refused"
			if terr := d.transitionAuthRequired(store, in.BrowserSessionID, open, "keychain_locked"); terr != nil {
				opErr = &browserOperationError{Category: terr.Category, Reason: terr.Reason, ActionIndex: &i, Dispatch: "none", Retry: "new_session"}
			} else {
				opErr = &browserOperationError{Category: "invalid_state", Reason: "auth_required", ActionIndex: &i, Dispatch: "none", Retry: "human"}
			}
			stopReason = "auth"
		default:
			// A refusal is a Result outcome, not a journal execution event:
			// the closed phase set is started/completed/unknown (design §10).
			// A pre-boundary refusal never wrote started; a confirmed guard
			// refusal from a DISPATCHED fill/select guard closes its started
			// phase with the definitive no-effect completion.
			results[i].Status = "refused"
			if started {
				if jerr := store.BrowserOperationEvent(in.BrowserSessionID, operationID, action.Kind, obs.id, credID, open.admittedSite, "completed", i, effectCodes(engineEffects{})); jerr != nil {
					results[i].Status = "unknown"
					journalFailed, journalIdx = true, i
					stopReason = "journal"
					break
				}
			}
			reason := reasonForActionError(aerr)
			opErr = &browserOperationError{Category: categoryForActionError(aerr), Reason: reason, ActionIndex: &i, Dispatch: dispatchState(started), Retry: retryForActionError(aerr)}
			stopReason = "refused"
		}
	}
	if journalFailed {
		// Withhold all page output, tear the engine down and answer
		// unknown/journal_unavailable; store recovery reconciles the
		// unfinished started entries (design §10).
		d.hardCloseBrowserSession(context.Background(), in.BrowserSessionID, "journal_unavailable")
		idx := journalIdx
		opErr = &browserOperationError{Category: "unavailable", Reason: "journal_unavailable", ActionIndex: &idx, Dispatch: "unknown", Retry: "new_session"}
	}
	// HTTP auth observed at any point during the batch is an auth boundary.
	if open.engine.HTTPAuthSeen(open.session) {
		if terr := d.transitionAuthRequired(store, in.BrowserSessionID, open, "http_auth"); terr != nil && opErr == nil {
			opErr = &browserOperationError{Category: terr.Category, Reason: terr.Reason, Dispatch: "none", Retry: "new_session"}
		}
		stopReason = "auth"
	}
	// Optional terminal wait (≤3 s within the batch deadline).
	if stopReason == "" && in.Wait != nil {
		d.runTerminalWait(ctx, open, obs, *in.Wait, deadlineAt)
	}
	// Fresh observation only when the output/state gates permit it; the
	// absence is explicitly explained (§5).
	out := browserResultOutput{
		V:                1,
		BrowserSessionID: in.BrowserSessionID,
		OperationID:      operationID,
		Actions:          results,
		Error:            opErr,
	}
	d.finishBrowserResult(ctx, store, open, in.BrowserSessionID, stopReason, &out)
	return out, nil
}

// preflightBatch validates the entire batch — shape, sizes, closed unions,
// ref membership, action eligibility and the optional terminal wait —
// before any effect (A06). secure_fill eligibility (credential liveness,
// exact-origin match, secret.read authority) needs store/engine access and
// is validated by preflightSecureFill immediately after this pure shape
// gate; both run before any effect and before any Keychain read.
func preflightBatch(actions []browserAction, wait *browserWait, obs *liveBrowserObservation) *browserError {
	if len(actions) == 0 || len(actions) > browserBatchMaxActions {
		return browserErr("invalid_state", "invalid_params", "batch must contain 1 to 16 actions")
	}
	var total int
	secureFills := 0
	for _, action := range actions {
		total += len(action.Ref) + len(action.Text) + len(action.Key) + len(action.Decision) +
			len(action.CredentialID) + len(action.UsernameRef) + len(action.PasswordRef)
		for _, opt := range action.OptionRefs {
			total += len(opt)
		}
		if total > browserBatchMaxBytes {
			return browserErr("invalid_state", "invalid_params", "batch exceeds the 64 KiB request limit")
		}
		switch action.Kind {
		case "click", "fill", "select", "press", "dialog", "secure_fill":
		default:
			return browserErr("invalid_state", "invalid_params", "kind must be click, fill, select, press, dialog or secure_fill")
		}
		if action.Kind == "secure_fill" {
			// secure_fill cannot be combined with a different secure_fill in
			// the same batch (design §5).
			secureFills++
			if secureFills > 1 {
				return browserErr("invalid_state", "invalid_params", "only one secure_fill is allowed per batch")
			}
			if cerr := preflightSecureFillShape(action, obs); cerr != nil {
				return cerr
			}
			continue
		}
		if strings.TrimSpace(action.Ref) == "" {
			return browserErr("invalid_state", "invalid_params", "ref is required")
		}
		if action.Kind == "dialog" {
			// The dialog ref is bound to the observation's dialog, if any.
			if obs.dialog == nil || obs.data.Dialog == nil || obs.data.Dialog.Ref != action.Ref {
				return browserErr("invalid_state", "invalid_params", "dialog ref does not name the observed dialog")
			}
			switch action.Decision {
			case "accept", "dismiss":
			default:
				return browserErr("invalid_state", "invalid_params", "decision must be accept or dismiss")
			}
			if action.Text != "" && obs.dialog.kind != "prompt" {
				return browserErr("invalid_state", "invalid_params", "text is only valid for a prompt dialog")
			}
			continue
		}
		binding, ok := obs.nodes[action.Ref]
		if !ok {
			return browserErr("invalid_state", "stale_ref", "ref is not part of the cited observation")
		}
		switch action.Kind {
		case "click":
			if !binding.allowed["click"] {
				return browserErr("invalid_state", "invalid_params", "target does not allow click")
			}
		case "fill":
			if len(action.Text) > browserFillMaxBytes {
				return browserErr("invalid_state", "invalid_params", "fill text exceeds the 8192-byte limit")
			}
			// Password refusal BEFORE any write (§7 boundary, A06): the
			// observation records password metadata; an ordinary fill
			// citing it routes auth_required instead of writing.
			if binding.engineRef.Type == "password" || inputKindIsPassword(obs, action.Ref) {
				return browserErr("invalid_state", "password_field", "ordinary fill never writes password fields")
			}
			if !binding.allowed["fill"] {
				return browserErr("invalid_state", "invalid_params", "target does not allow fill")
			}
		case "select":
			if !binding.allowed["select"] {
				return browserErr("invalid_state", "invalid_params", "target does not allow select")
			}
			if len(action.OptionRefs) == 0 || len(action.OptionRefs) > browserSelectMaxOptions {
				return browserErr("invalid_state", "invalid_params", "select requires 1 to 16 option refs")
			}
			for _, optRef := range action.OptionRefs {
				if _, ok := binding.options[optRef]; !ok {
					return browserErr("invalid_state", "invalid_params", "option ref is not part of the observed select")
				}
			}
		case "press":
			switch action.Key {
			case "Enter", "Tab", "Escape":
			default:
				return browserErr("invalid_state", "invalid_params", "key must be Enter, Tab or Escape")
			}
			if !binding.allowed["press"] {
				return browserErr("invalid_state", "invalid_params", "target does not allow press")
			}
		}
	}
	// The optional terminal wait is a closed union too (§5): target_state
	// cites a ref of THIS observation, text_present carries literal text,
	// navigation takes nothing.
	if wait != nil {
		switch wait.Kind {
		case "target_state":
			if _, ok := obs.nodes[wait.Ref]; !ok {
				return browserErr("invalid_state", "stale_ref", "wait ref is not part of the cited observation")
			}
			switch wait.State {
			case "visible", "hidden", "enabled":
			default:
				return browserErr("invalid_state", "invalid_params", "wait state must be visible, hidden or enabled")
			}
		case "text_present":
			if strings.TrimSpace(wait.Text) == "" {
				return browserErr("invalid_state", "invalid_params", "text_present wait requires text")
			}
		case "navigation":
		default:
			return browserErr("invalid_state", "invalid_params", "wait kind must be target_state, text_present or navigation")
		}
	}
	return nil
}

// preflightSecureFillShape validates one secure_fill action's shape and ref
// bindings against the observation — purely, before any effect and before any
// credential/Keychain access (design §5/§7):
//   - credential_id must be a sec_ id; username_ref and password_ref required
//     and distinct;
//   - both refs must be members of THIS observation and bound to the SAME
//     frame (same form/frame is enforced in-page by the guarded probe);
//   - the password ref must bind a native password input and the username ref
//     a native non-password input (real native fields only — staged
//     password-only flows are unsupported in v1, design §7).
func preflightSecureFillShape(action browserAction, obs *liveBrowserObservation) *browserError {
	if !browserCredentialIDShape(action.CredentialID) {
		return browserErr("invalid_state", "invalid_params", "secure_fill requires a credential_id (sec_…)")
	}
	userRef := strings.TrimSpace(action.UsernameRef)
	passRef := strings.TrimSpace(action.PasswordRef)
	if userRef == "" || passRef == "" {
		return browserErr("invalid_state", "invalid_params", "secure_fill requires username_ref and password_ref")
	}
	if userRef == passRef {
		return browserErr("invalid_state", "invalid_params", "username_ref and password_ref must differ")
	}
	ub, uok := obs.nodes[userRef]
	pb, pok := obs.nodes[passRef]
	if !uok || !pok {
		return browserErr("invalid_state", "stale_ref", "secure_fill refs must be part of the cited observation")
	}
	if ub.frameSession != pb.frameSession {
		return browserErr("invalid_state", "form_mismatch", "username and password must be in the same frame")
	}
	if pb.engineRef.Tag != "input" || pb.engineRef.Type != "password" {
		return browserErr("invalid_state", "form_mismatch", "password_ref must bind a native password field")
	}
	if ub.engineRef.Tag != "input" || ub.engineRef.Type == "password" {
		return browserErr("invalid_state", "form_mismatch", "username_ref must bind a native non-password field")
	}
	return nil
}

// inputKindIsPassword reports whether the observed target is a password
// field (metadata only; values are never captured).
func inputKindIsPassword(obs *liveBrowserObservation, ref string) bool {
	for _, t := range obs.data.Targets {
		if t.Ref == ref {
			return t.InputKind == "password"
		}
	}
	return false
}

// dispatchAction validates the cited ref's freshness and eligibility again,
// then dispatches the typed action through the engine. beforeEffect is the
// journal hook the engine fires at the effect boundary: every refusal raised
// in this function (binding, frame generations, option refs) happens BEFORE
// the hook, so it is a confirmed pre-effect refusal that never writes a
// started phase.
func (d *Daemon) dispatchAction(ctx context.Context, open *browserSessionOpen, obs *liveBrowserObservation, action browserAction, beforeEffect engineBeforeEffect) (string, engineEffects, error) {
	if action.Kind == "dialog" {
		if err := open.engine.HandleDialog(ctx, open.session, action.Decision == "accept", action.Text, beforeEffect); err != nil {
			if errors.Is(err, errEngineDialogClosed) {
				return "refused", engineEffects{}, errEngineStaleNode
			}
			return "unknown", engineEffects{}, err
		}
		return "completed", engineEffects{}, nil
	}
	binding, ok := obs.nodes[action.Ref]
	if !ok {
		return "refused", engineEffects{}, errEngineStaleNode
	}
	// Frame-level generation revalidation for the exact node (§6).
	doc, cg := open.engine.FrameGenerations(binding.frameSession)
	if doc != binding.frameDoc || cg != binding.frameCtx {
		return "refused", engineEffects{}, errEngineStaleNode
	}
	switch action.Kind {
	case "click":
		effects, err := open.engine.ClickNode(ctx, binding.frameSession, open.session, binding.engineRef, beforeEffect)
		return statusFor(err), effects, err
	case "fill":
		effects, err := open.engine.FillNode(ctx, binding.frameSession, open.session, binding.engineRef, action.Text, beforeEffect)
		return statusFor(err), effects, err
	case "select":
		var optionRefs []engineNodeRef
		for _, optRef := range action.OptionRefs {
			opt, ok := binding.options[optRef]
			if !ok || opt.BackendNodeID == 0 {
				return "refused", engineEffects{}, errEngineStaleNode
			}
			optionRefs = append(optionRefs, opt)
		}
		effects, err := open.engine.SelectNode(ctx, binding.frameSession, open.session, binding.engineRef, optionRefs, beforeEffect)
		return statusFor(err), effects, err
	case "press":
		effects, err := open.engine.PressKeyNode(ctx, binding.frameSession, open.session, binding.engineRef, action.Key, beforeEffect)
		return statusFor(err), effects, err
	}
	return "refused", engineEffects{}, errEngineUnsupportedSurface
}

// statusFor maps engine dispatch errors to per-action statuses.
func statusFor(err error) string {
	if err == nil {
		return "completed"
	}
	if errors.Is(err, errEngineUnknownEffect) {
		return "unknown"
	}
	return "refused"
}

// isConfirmedNoEffectRefusal reports whether an engine failure is one of the
// closed sentinel set that provably dispatched no modeled effect: it was
// raised before the effect boundary (pre-hook guards, targeting steps, the
// read-only secure-fill probe) or it is a structured refusal result parsed
// from a dispatched fill/select/secure-fill guard (which validates before it
// writes). Any other post-boundary failure is unresolved and must be
// reported as unknown — never as a confirmed refusal (design §6/§10).
func isConfirmedNoEffectRefusal(err error) bool {
	return errors.Is(err, errEngineStaleNode) ||
		errors.Is(err, errEngineIneligible) ||
		errors.Is(err, errEnginePasswordField) ||
		errors.Is(err, errEngineDialogClosed) ||
		errors.Is(err, errEngineNotAttached) ||
		errors.Is(err, errEngineUnsupportedSurface) ||
		errors.Is(err, errEngineOriginMismatch) ||
		errors.Is(err, errEngineFormMismatch)
}

// dispatchState renders the Result envelope's dispatch field for a refusal:
// "started" when the effect boundary was crossed (the started phase is
// persisted and closed with its definitive outcome), "none" when the
// operation was refused before any possible effect.
func dispatchState(started bool) string {
	if started {
		return "started"
	}
	return "none"
}

// effectCodes renders the observed effect set.
func effectCodes(e engineEffects) []string {
	if !e.ValueChanged && !e.Navigated && !e.DialogOpened && !e.PopupOpened {
		return []string{"no_observable_change"}
	}
	codes := []string{}
	if e.ValueChanged {
		codes = append(codes, "value_changed")
	}
	if e.Navigated {
		codes = append(codes, "navigated")
	}
	if e.DialogOpened {
		codes = append(codes, "dialog_opened")
	}
	if e.PopupOpened {
		codes = append(codes, "popup_opened")
	}
	return codes
}

// categoryForActionError maps engine failures onto the stable envelope.
func categoryForActionError(err error) string {
	switch {
	case errors.Is(err, errEngineStaleNode), errors.Is(err, errEngineDialogClosed):
		return "invalid_state"
	case errors.Is(err, errEngineUnsupportedSurface):
		return "invalid_state"
	case errors.Is(err, errEngineIneligible):
		return "invalid_state"
	case errors.Is(err, errEngineOriginMismatch), errors.Is(err, errEngineFormMismatch):
		return "invalid_state"
	case errors.Is(err, errSecretRevoked):
		return "permission_denied"
	case errors.Is(err, errKeychainLocked):
		return "unavailable"
	case errors.Is(err, errEngineNotAttached):
		return "unavailable"
	default:
		return "unavailable"
	}
}

// reasonForActionError maps engine failures onto stable reasons.
func reasonForActionError(err error) string {
	switch {
	case errors.Is(err, errEngineStaleNode), errors.Is(err, errEngineDialogClosed):
		return "stale_ref"
	case errors.Is(err, errEngineUnsupportedSurface):
		return "unsupported_surface"
	case errors.Is(err, errEngineIneligible):
		return "invalid_params"
	case errors.Is(err, errEngineOriginMismatch):
		return "origin_mismatch"
	case errors.Is(err, errEngineFormMismatch):
		return "form_mismatch"
	case errors.Is(err, errSecretRevoked):
		return "credential_not_granted"
	case errors.Is(err, errKeychainLocked):
		return "keychain_unavailable"
	case errors.Is(err, errEngineNotAttached):
		return "engine_failed"
	default:
		return "engine_failed"
	}
}

// retryForActionError maps engine failures onto the retry directive.
func retryForActionError(err error) string {
	switch {
	case errors.Is(err, errEngineStaleNode), errors.Is(err, errEngineDialogClosed):
		return "fresh_observation"
	case errors.Is(err, errEngineOriginMismatch), errors.Is(err, errEngineFormMismatch):
		return "fresh_observation"
	case errors.Is(err, errSecretRevoked):
		return "approval_then_replan"
	case errors.Is(err, errKeychainLocked):
		return "human"
	case errors.Is(err, errEngineUnsupportedSurface), errors.Is(err, errEngineIneligible):
		return "none"
	default:
		return "new_session"
	}
}

// transitionAuthRequired durably moves the session to auth_required (§9) and
// drops the live observation: no caller observe/act/navigate while waiting.
// status/stop stay available.
//
// Fail closed: if auth_required cannot be durably recorded, the session must
// NOT stay usable as apparently active — it is hard-closed (engine down,
// terminal failed record) so no later operation can be admitted on a state
// the daemon could not commit (§10: state and event commit together; a
// session whose security transition cannot be recorded loses capability).
func (d *Daemon) transitionAuthRequired(store BrowserBrokerStore, browserSessionID string, open *browserSessionOpen, reason string) *browserError {
	d.browser.mu.Lock()
	open.observation = nil
	d.browser.mu.Unlock()
	if _, err := store.UpdateBrowserSessionState(browserSessionID, "auth_required", reason); err != nil {
		d.log.Error("browser auth_required transition could not be journaled; failing the session closed",
			"browser_session_id", browserSessionID, "error", err.Error())
		d.hardCloseBrowserSession(context.Background(), browserSessionID, "auth_required_journal_failed")
		return browserErr("unavailable", "journal_unavailable",
			"the auth_required transition could not be recorded; the browser session was failed closed")
	}
	return nil
}

// runTerminalWait applies the optional terminal wait inside the batch
// deadline (§5: no intermediate replan, no polling by the engine beyond it).
func (d *Daemon) runTerminalWait(ctx context.Context, open *browserSessionOpen, obs *liveBrowserObservation, wait browserWait, deadlineAt time.Time) {
	limit := browserTerminalWaitLimit
	if end := time.Until(deadlineAt); end < limit {
		limit = end
	}
	if limit <= 0 {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	switch wait.Kind {
	case "navigation":
		baseline := open.engine.Generations(open.session)
		for time.Now().Before(deadlineAt) {
			g := open.engine.Generations(open.session)
			if g.Transitions != baseline.Transitions {
				return
			}
			select {
			case <-waitCtx.Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	case "target_state":
		binding, ok := obs.nodes[wait.Ref]
		if !ok {
			return
		}
		for time.Now().Before(deadlineAt) {
			st, err := open.engine.ProbeNode(waitCtx, binding.frameSession, binding.engineRef)
			if err != nil {
				return
			}
			met := (wait.State == "visible" && st.Visible) ||
				(wait.State == "hidden" && !st.Visible) ||
				(wait.State == "enabled" && st.Enabled)
			if met {
				return
			}
			select {
			case <-waitCtx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	case "text_present":
		for time.Now().Before(deadlineAt) {
			present, err := open.engine.TextPresent(waitCtx, open.session, wait.Text)
			if err == nil && present {
				return
			}
			select {
			case <-waitCtx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
}

// finishBrowserResult fills the state, fresh-observation and journal-cursor
// fields of a Result envelope (shared by act and navigate).
func (d *Daemon) finishBrowserResult(ctx context.Context, store BrowserBrokerStore, open *browserSessionOpen, browserSessionID, stopReason string, out *browserResultOutput) {
	defer d.clearBrowserReservation(browserSessionID)
	record, err := store.GetBrowserSession(browserSessionID)
	if err == nil {
		out.State = record.State
	} else {
		out.State = "failed"
	}
	// A fresh observation becomes live only when the page is stable, the
	// gates permit output and the session is still actionable (§4/§5).
	if stopReason == "transition" || stopReason == "unknown" || stopReason == "auth" ||
		stopReason == "journal" || stopReason == "journal_pre" || stopReason == "grant" {
		switch {
		case out.State == "auth_required":
			out.ObservationUnavailable = "auth"
		case out.State == "failed" || out.State == "closed":
			out.ObservationUnavailable = "terminal"
		default:
			out.ObservationUnavailable = "policy"
		}
	} else if !open.gate.allowOutput() {
		out.ObservationUnavailable = "policy"
	} else if open.admittedSite != "" && !d.browserGrantLive(open.sessionID, open.profileID, open.admittedSite, open.ephemeral) &&
		!d.browserReservationCovers(browserSessionID, open.admittedSite, time.Now()) {
		// The grant no longer covers the page (revoked/expired between the
		// last action check and the capture): withhold, never capture.
		out.ObservationUnavailable = "policy"
	} else if _, _, dialogOpen := open.engine.DialogState(open.session); dialogOpen {
		// The dialog must be handled before content observation resumes.
		out.ObservationUnavailable = "policy"
	} else {
		captureCtx, cancel := context.WithTimeout(ctx, browserCaptureTimeout)
		obs, cerr := d.captureObservation(captureCtx, open, browserSessionID, observationScope{Kind: "page"}, open.engine.Frames(open.session), browserObservationMaxTargets, browserObservationMaxBytes)
		cancel()
		if cerr != nil {
			out.ObservationUnavailable = "capture_failed"
		} else {
			d.browser.mu.Lock()
			open.observation = obs
			d.browser.mu.Unlock()
			out.Observation = obs.data
		}
	}
	if head, herr := store.JournalHead(); herr == nil {
		out.JournalCursor = head
	}
}

// browserAuthRequiredCaller is browser_auth_required: the caller declares
// that the page needs local human login (reason caller_declared, §9). The
// result is safe status with a journal cursor, never page content.
func (d *Daemon) browserAuthRequiredCaller(ctx context.Context, browserSessionID, sessionID, pageID string) (browserSessionOutput, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return browserSessionOutput{}, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return browserSessionOutput{}, browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	if sessionID == "" || open.sessionID != sessionID {
		return browserSessionOutput{}, browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
	if pageID != "" && open.pageID != pageID {
		return browserSessionOutput{}, browserErr("invalid_state", "unknown_page", "page is not part of this browser session")
	}
	// Operation lane: the declaration mutates session state and must never
	// interleave with an in-flight interaction operation's dispatches.
	if cerr := d.browserLane(ctx, browserSessionID, open); cerr != nil {
		return browserSessionOutput{}, cerr
	}
	defer open.opMu.Unlock()
	if terr := d.transitionAuthRequired(store, browserSessionID, open, "caller_declared"); terr != nil {
		return browserSessionOutput{}, terr
	}
	record, gerr := store.GetBrowserSession(browserSessionID)
	if gerr != nil {
		return browserSessionOutput{}, browserErr("unavailable", "internal", gerr.Error())
	}
	out := browserRecordOutput(record, true)
	if head, herr := store.JournalHead(); herr == nil {
		out.JournalCursor = head
	}
	return out, nil
}

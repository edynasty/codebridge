package daemon

// Phase 1.6 Slice 4 — secure_fill: the typed credential-write action
// (design §5, §7; acceptance A13/A14).
//
// Order of operations for one secure_fill. Every step before the Keychain
// read is a confirmed pre-effect check: any refusal there is dispatch none
// with ZERO writes and NO journal started event (the Slice 3 journal
// invariant holds unchanged).
//
//  1. whole-batch preflight (preflightSecureFill, before admission and
//     before any once grant is consumed): credential exists, lifecycle
//     ready, canonical exact-HTTPS origin equals the page's AND the target
//     frame's current committed exact origin, both refs bind real native
//     fields of one frame (shape), and secret.read authority is live
//     (local_ui-granted, selector = credential id). The durable revision is
//     PINNED here — an update/delete afterwards invalidates the fill;
//  2. dispatch-time revalidation (inside the operation lane): credential
//     still ready at the pinned revision, frame-tree origin chain still
//     exact, then the engine's READ-ONLY guarded probe — connectivity, exact
//     identities, native username/password types, one shared form owner,
//     editability and top+ancestor+target origin equality
//     (location.ancestorOrigins) — "check credential revision and targets
//     without reading values";
//  3. reserve the secret.read admission (a once grant is consumed
//     atomically; a revoke between preflight and dispatch stops the fill);
//  4. ONLY NOW the Keychain read into short-lived daemon memory (A13: no
//     Keychain read before authorization). A locked or denied backend
//     answers WITHOUT any OS prompt and routes the session to
//     auth_required(keychain_locked) for local human action — still
//     dispatch none, zero writes;
//  5. journal started AT the effect boundary (the engine's beforeEffect hook
//     immediately before the single guarded write call) and execute ONE
//     guarded isolated-world call bound to the exact node identities: the
//     full guard re-checked in-call (race backstop), username+password
//     written as data arguments via native setters, BOTH fields before any
//     input/change event, never submitting the form;
//  6. the Result carries only booleans/effect codes; a partial write or a
//     lost acknowledgment is unknown — honest, never replayed; a confirmed
//     in-call guard refusal closes started with its definitive no-effect
//     completion. A completed secure_fill stops the batch suffix (§5:
//     secure fill stops before a following action if its guard detects
//     change), and the fresh observation is captured through the
//     known-secret redactor (§7: bounded redacted capture).
//
// Confidentiality: the secret bytes exist only in the SecretMaterial read at
// step 4, the CDP argv maps (nil-ed after the call) and the renderer. They
// are registered with the known-secret redactor BEFORE the write so every
// later page-derived capture (title/text/name/excerpt/dialog) filters exact
// reflections, and Clear()ed when the dispatch resolves. Nothing secret
// enters the Journal (credential_id metadata only), logs, errors or Results.

import (
	"context"
	"errors"
	"strings"
	"time"
)

// secureFillPlan is the whole-batch preflight product for the one secure_fill
// of a batch: the pinned credential revision and origin the dispatch
// revalidates against (design §7: a secret revision change after admission
// invalidates the pending fill).

// errSecretRevoked: the secret.read grant was revoked or expired between
// preflight and dispatch (A18: a revoked suffix never dispatches). Confirmed
// pre-effect refusal; mapped to permission_denied/credential_not_granted.
var errSecretRevoked = errors.New("daemon: secret.read authority revoked before dispatch")

type secureFillPlan struct {
	index        int
	credentialID string
	revision     int64
	origin       string // canonical exact HTTPS origin of the credential
}

// preflightSecureFill runs the pre-admission secure_fill authority checks for
// the whole batch (A06/A13): credential ready at its current revision,
// exact-origin equality with the page and the target frame, and live
// secret.read authority. A missing secret.read grant mints a pending approval
// for LOCAL human decision (remote_human can never grant secret.read — the
// approval service and the grants CHECK both refuse) and answers
// approval_required/credential_not_granted. No secret value is read here and
// no once grant is consumed here.
func (d *Daemon) preflightSecureFill(ctx context.Context, store BrowserBrokerStore, open *browserSessionOpen, obs *liveBrowserObservation, actions []browserAction) (*secureFillPlan, *browserError) {
	idx := -1
	for i := range actions {
		if actions[i].Kind == "secure_fill" {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, nil
	}
	action := actions[idx]
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return nil, browserErr("unavailable", "credential_store_unwired", "the durable credential store is not wired")
	}
	rec, err := cs.GetCredential(action.CredentialID)
	if err != nil {
		if errors.Is(err, ErrCredentialNotFound) {
			return nil, browserErr("invalid_state", "unknown_credential", "no such credential")
		}
		return nil, browserErr("unavailable", "internal", "the credential could not be read")
	}
	if rec.Lifecycle != "ready" {
		return nil, browserErr("invalid_state", "credential_unavailable",
			"the credential is not ready; re-enter it through the local UI")
	}
	// Exact-origin binding (design §7): the credential origin must equal the
	// page's current committed exact origin — scheme + FULL host + effective
	// port, never the eTLD-grouped BrowserSite. A sibling host, a different
	// port or http vs https never matches.
	pageOrigin, cerr := d.frameExactOrigin(open, open.session)
	if cerr != nil {
		return nil, cerr
	}
	if pageOrigin != rec.Origin {
		return nil, browserErr("invalid_state", "origin_mismatch",
			"the page's exact origin does not equal the credential origin")
	}
	// A separately attached target frame (OOPIF) must also be at the
	// credential origin; same-process frames are covered by the in-page
	// guard's location/ancestorOrigins checks (probe, pre-effect).
	userBinding := obs.nodes[action.UsernameRef]
	if userBinding.frameSession != open.session {
		frameOrigin, cerr := d.frameExactOrigin(open, userBinding.frameSession)
		if cerr != nil {
			return nil, cerr
		}
		if frameOrigin != rec.Origin {
			return nil, browserErr("invalid_state", "origin_mismatch",
				"the target frame's exact origin does not equal the credential origin")
		}
	}
	// secret.read authority (P27): selector = credential id, grantable only
	// through local_ui. Non-consuming here; the admission is reserved at
	// dispatch time below.
	if cerr := d.secretReadGate(store, open, rec.ID); cerr != nil {
		return nil, cerr
	}
	return &secureFillPlan{index: idx, credentialID: rec.ID, revision: rec.Revision, origin: rec.Origin}, nil
}

// frameExactOrigin returns the canonical EXACT origin committed on one frame
// session, from the engine's committed frame URLs — never page-supplied text.
// A frame that is gone, or whose committed URL is not an exact http(s)
// origin, fails closed with origin_mismatch.
func (d *Daemon) frameExactOrigin(open *browserSessionOpen, frameSession string) (string, *browserError) {
	for _, f := range open.engine.Frames(open.session) {
		if f.SessionID != frameSession {
			continue
		}
		origin, err := canonicalExactOrigin(f.URL)
		if err != nil {
			return "", browserErr("invalid_state", "origin_mismatch",
				"the frame's committed origin is not an exact http(s) origin")
		}
		return origin, nil
	}
	return "", browserErr("invalid_state", "stale_ref", "the target frame is no longer attached")
}

// requireExactOriginChain refuses unless the target frame, every ancestor and
// the top document commit at the credential's exact HTTPS origin.
func (d *Daemon) requireExactOriginChain(ctx context.Context, open *browserSessionOpen, backendNodeID int64, frameSession, want string) error {
	chain, err := open.engine.FrameOriginChain(ctx, frameSession, open.session, backendNodeID)
	if err != nil || len(chain) == 0 || !strings.HasPrefix(want, "https://") {
		return errEngineOriginMismatch
	}
	for _, raw := range chain {
		got, oerr := canonicalExactOrigin(raw)
		if oerr != nil || got != want {
			return errEngineOriginMismatch
		}
	}
	return nil
}

// secretReadGate validates the live secret.read authority for one credential
// and, when absent, creates the pending approval a LOCAL human decides. The
// journaled summary names the credential id only — never the label.
func (d *Daemon) secretReadGate(store BrowserBrokerStore, open *browserSessionOpen, credentialID string) *browserError {
	if lease := d.delegateForProfile(open.sessionID, open.profileID); lease != nil {
		_, cerr := d.delegateSecretGrant(lease, credentialID)
		return cerr
	}
	projectID, err := store.SessionProject(open.sessionID)
	if err != nil {
		return browserErr("unavailable", "internal", "the session project could not be resolved")
	}
	live, err := store.LiveBrowserGrants(verbSecretRead, open.sessionID, projectID, []string{credentialID}, time.Now())
	if err != nil {
		return browserErr("unavailable", "internal", "secret authority could not be checked")
	}
	if len(live) > 0 {
		return nil
	}
	// No live grant: mint the pending approval for local human decision.
	// Duplicate pendings of the same verb+selector are not stacked.
	if d.approvals != nil && !d.approvals.pendingExists(verbSecretRead, credentialID) {
		summary := "read the stored credential " + credentialID + " for an exact-origin secure fill"
		if _, rerr := d.approvals.requestApproval(open.sessionID, "", verbSecretRead, credentialID, summary); rerr != nil {
			d.log.Warn("secret.read approval could not be requested", "error", rerr.Error())
		}
	}
	return browserErr("approval_required", "credential_not_granted",
		"no live secret.read grant covers this credential; a local human must approve it")
}

// consumeSecretRead atomically reserves one secret.read admission at dispatch
// time (a once grant is revoked in the same transaction; session/project/
// always grants are revalidated live). A revoke between preflight and
// dispatch stops the fill with zero writes (A13/A18). The returned grant is
// the admission: a once grant is already consumed and must not be required
// to still be live at the effect boundary.
func (d *Daemon) consumeSecretRead(store BrowserBrokerStore, open *browserSessionOpen, credentialID string) (*GrantRecord, *browserError) {
	if lease := d.delegateForProfile(open.sessionID, open.profileID); lease != nil {
		return d.delegateSecretGrant(lease, credentialID)
	}
	projectID, err := store.SessionProject(open.sessionID)
	if err != nil {
		return nil, browserErr("unavailable", "internal", "the session project could not be resolved")
	}
	grant, err := store.ConsumeBrowserGrant(verbSecretRead, open.sessionID, projectID, []string{credentialID}, time.Now())
	if err != nil {
		return nil, browserErr("unavailable", "internal", "secret authority could not be consumed")
	}
	if grant == nil {
		return nil, browserErr("permission_denied", "credential_not_granted",
			"the secret.read grant was revoked or expired before dispatch")
	}
	return grant, nil
}

// dispatchSecureFill executes one secure_fill action inside the operation
// lane. beforeEffect is the loop's journal hook: it fires inside the engine's
// write call at the effect boundary, so every refusal returned before it is a
// confirmed pre-effect refusal (started never written, dispatch none).
func (d *Daemon) dispatchSecureFill(ctx context.Context, store BrowserBrokerStore, open *browserSessionOpen, obs *liveBrowserObservation, action browserAction, plan *secureFillPlan, beforeEffect engineBeforeEffect) (string, engineEffects, error) {
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return "refused", engineEffects{}, errors.New("daemon: credential store is not wired")
	}
	if plan == nil || plan.credentialID != action.CredentialID {
		return "refused", engineEffects{}, errEngineStaleNode
	}
	// 1. Credential liveness at the PINNED revision: an update or delete
	//    after admission invalidates this fill before any read (§7/§11).
	rec, err := cs.GetCredential(plan.credentialID)
	if err != nil {
		if errors.Is(err, ErrCredentialNotFound) {
			return "refused", engineEffects{}, errEngineStaleNode
		}
		return "refused", engineEffects{}, err
	}
	if rec.Lifecycle != "ready" || rec.Revision != plan.revision || rec.Origin != plan.origin {
		return "refused", engineEffects{}, errEngineStaleNode
	}
	userBinding := obs.nodes[action.UsernameRef]
	passBinding := obs.nodes[action.PasswordRef]
	if userBinding.frameSession != passBinding.frameSession {
		return "refused", engineEffects{}, errEngineFormMismatch
	}
	// 2. Broker-side exact-origin ancestry. Top, every ancestor and the
	// target frame must equal the credential origin. BrowserSite grouping
	// is not a substitute. This runs before any Keychain read.
	if cerr := d.requireExactOriginChain(ctx, open, userBinding.engineRef.BackendNodeID, userBinding.frameSession, plan.origin); cerr != nil {
		return "refused", engineEffects{}, errEngineOriginMismatch
	}
	// 3. The READ-ONLY guarded probe: connectivity, exact identities, native
	//    types, one form owner, editability, and top+ancestor+target origin
	//    equality in-page. No value is read; no effect is dispatched; a
	//    refusal here is dispatch none (A13).
	if perr := open.engine.SecureFillProbe(ctx, userBinding.frameSession, open.session,
		userBinding.engineRef, passBinding.engineRef, plan.origin); perr != nil {
		return statusFor(perr), engineEffects{}, perr
	}
	// 4. Reserve the secret.read admission (once grants consume atomically;
	//    a revoked grant stops the dispatch here, still pre-effect).
	consumed, gerr := d.consumeSecretRead(store, open, plan.credentialID)
	if gerr != nil {
		return "refused", engineEffects{}, errSecretRevoked
	}
	// 5. ONLY NOW read the Keychain, after every authorization and target
	//    check passed (A13: no Keychain read before authorization). A locked
	//    or denied backend never prompts: it routes keychain_locked →
	//    auth_required for local human action, still dispatch none.
	secrets, serr := d.secretStore()
	if serr != nil {
		return "refused", engineEffects{}, errKeychainLocked
	}
	material, rerr := secrets.Read(rec.KeychainRef)
	if rerr != nil {
		if errors.Is(rerr, ErrSecretNotFound) {
			// The metadata row is ready but the item is gone. Fail the row
			// closed. This is not a lock: do not ask for human Keychain unlock.
			if _, ferr := cs.FailCredentialMissingSecret(rec.ID, "keychain_item_missing"); ferr != nil {
				d.log.Error("credential with a missing keychain item could not be failed closed",
					"credential_id", rec.ID, "error", ferr.Error())
			}
			return "refused", engineEffects{}, errSecretMissing
		}
		if errors.Is(rerr, ErrSecretUnavailable) {
			return "refused", engineEffects{}, errKeychainLocked
		}
		return "refused", engineEffects{}, errKeychainLocked
	}
	defer material.Clear()
	// An update or delete that landed after the read must stop the write.
	// The material is cleared and no effect is dispatched.
	again, aerr := cs.GetCredential(plan.credentialID)
	if aerr != nil || again.Lifecycle != "ready" || again.Revision != plan.revision || again.Origin != plan.origin {
		material.Clear()
		return "refused", engineEffects{}, errEngineStaleNode
	}
	// Known-secret exact-string filtering arms BEFORE the write: any later
	// page-derived capture (including this Result's fresh observation)
	// redacts direct reflections (design §7).
	d.redactor.registerBytes(material.Username)
	d.redactor.registerBytes(material.Password)
	// 6. Effect boundary. The engine fires beforeEffect immediately before
	// the guarded write. Revalidate the pinned credential and any durable
	// authority one last time inside that hook, before journal started and
	// before any write. A consumed once grant is the admission and is not
	// required to still appear live.
	boundary := func() error {
		if err := d.recheckSecureFillBoundary(cs, store, open, plan, consumed); err != nil {
			material.Clear()
			return err
		}
		if beforeEffect == nil {
			return nil
		}
		return beforeEffect()
	}
	effects, werr := open.engine.SecureFillWrite(ctx, userBinding.frameSession, open.session,
		userBinding.engineRef, passBinding.engineRef, plan.origin, material, boundary)
	return statusFor(werr), effects, werr
}

// recheckSecureFillBoundary is the last pre-effect check. It runs inside the
// engine's beforeEffect hook, after every earlier recheck and immediately
// before journal started and the possible write.
func (d *Daemon) recheckSecureFillBoundary(cs CredentialStore, store BrowserBrokerStore, open *browserSessionOpen, plan *secureFillPlan, consumed *GrantRecord) error {
	if lease := d.delegateForProfile(open.sessionID, open.profileID); lease != nil {
		if _, cerr := d.delegateSecretGrant(lease, plan.credentialID); cerr != nil {
			return errSecretRevoked
		}
	}
	again, err := cs.GetCredential(plan.credentialID)
	if err != nil || again.Lifecycle != "ready" || again.Revision != plan.revision || again.Origin != plan.origin {
		return errEngineStaleNode
	}
	if consumed != nil && consumed.Scope == "once" {
		return nil
	}
	projectID, perr := store.SessionProject(open.sessionID)
	if perr != nil {
		return errSecretRevoked
	}
	live, lerr := store.LiveBrowserGrants(verbSecretRead, open.sessionID, projectID, []string{plan.credentialID}, time.Now())
	if lerr != nil || len(live) == 0 {
		return errSecretRevoked
	}
	return nil
}

// redactObservation applies the known-secret exact-string filter to every
// page-derived string of a captured observation before it may reach a caller
// (design §7). Refs, origins, kinds and booleans are daemon-derived metadata
// and are not filtered. Input VALUES never exist in observations to begin
// with (Slice 3); this closes the reflection channel (a page echoing a
// just-filled secret into its title/text/label).
func (d *Daemon) redactObservation(out *observationOutput) {
	if d.redactor == nil || out == nil {
		return
	}
	out.Title = d.redactor.redact(out.Title)
	out.TextExcerpt = d.redactor.redact(out.TextExcerpt)
	if out.Dialog != nil {
		out.Dialog.Message = d.redactor.redact(out.Dialog.Message)
	}
	for i := range out.Targets {
		out.Targets[i].Name = d.redactor.redact(out.Targets[i].Name)
		out.Targets[i].Context = d.redactor.redact(out.Targets[i].Context)
		for j := range out.Targets[i].Options {
			out.Targets[i].Options[j].Label = d.redactor.redact(out.Targets[i].Options[j].Label)
		}
	}
}

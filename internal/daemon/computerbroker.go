package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

// Computer broker: the daemon-side Phase 1 LOCAL engine coordinator.
//
// Authority split (architecture §5.7, §11): the broker owns domain identity
// (cmp_ ids), durable ComputerSession records, persistent Desktop Access
// enforcement and the journal. The App's arbiter owns volatile control; the
// broker reconciles it exclusively through the acknowledged computer.state path.
// The broker never validates pointers, focus or protected surfaces: it forwards
// daemon -> app operation requests over the single live signature-verified app
// connection and maps the App's stable refusals onto MCP error categories.
//
// Exposure discipline: the MCP tools are registered only when the broker is
// complete (durable store + engine connection policy + signed app). Verb
// exposure starts at observe + move + wait; every other primitive stays
// unsupported until its production path is accepted.

// computerRequestTimeout bounds one daemon -> app operation request.
const computerRequestTimeout = 20 * time.Second

// computerStateAckTimeout bounds observation-to-durable-state reconciliation.
const computerStateAckTimeout = 5 * time.Second

// computerLeaseDuration bounds an agent input lease; observe-only sessions
// get no lease.
const computerLeaseDuration = 60 * time.Second

const (
	computerMaxImageDimension = 2_048
	computerMaxImageBytes     = 4 << 20
)

// computerError is the broker's stable failure for MCP tool surfaces.
type computerError struct {
	Category string // unavailable | permission_denied | approval_required | unsupported | invalid_state
	Reason   string
	Detail   string
}

func (e *computerError) Error() string {
	if e.Detail == "" {
		return "computer: " + e.Reason
	}
	return "computer: " + e.Reason + ": " + e.Detail
}

func computerErr(category, reason, detail string) *computerError {
	return &computerError{Category: category, Reason: reason, Detail: detail}
}

const supportedComputerActionKinds = "move, click, double_click, drag, scroll, type, keypress, wait"

// computerActionKindAllowed reports the complete engine action surface. Every
// event still requires a cited fresh frame, live scope/focus, controller epoch,
// environment, TCC and protected-surface validation inside CodeBridge.app.
func computerActionKindAllowed(kind string) bool {
	switch kind {
	case "move", "click", "double_click", "drag", "scroll", "type", "keypress", "wait":
		return true
	default:
		return false
	}
}

// engineConn resolves the live connection the broker may drive: the
// signature-verified app connection that owns computer.state reporting AND
// negotiated the computer capability. Tying operations to the reporting
// connection is deliberate: the daemon only drives a host whose engine it
// has a bound, acknowledged reporting relationship with, and disconnect of
// that connection suspends the durable projection (fail closed).
func (d *Daemon) engineConn() *hostipc.Conn {
	d.computerState.mu.Lock()
	defer d.computerState.mu.Unlock()
	if d.computerState.peer == nil {
		return nil
	}
	conn := d.computerState.peer.conn()
	if conn == nil {
		return nil
	}
	if conn.Role() != hostipc.RoleApp || !conn.SignatureVerified() {
		return nil
	}
	for _, cap := range conn.Capabilities() {
		if cap == hostipc.CapComputer {
			return conn
		}
	}
	return nil
}

// computerReady reports why the broker is unavailable, or nil when ready.
// The daemon TCC guard is a hard precondition: a daemon that holds any
// Computer privilege (DAEMON_COMPUTER_TCC_MUST_BE_NONE) must never serve
// Computer operations, whatever the configuration says.
//
// computerAuthorization admits one bounded App operation. Persistent native
// Computer trust is the sole CodeBridge authorization for desktop access. It
// is evaluated against the authenticated principal on every call and held
// through the operation so revocation cannot race admission. Temporary MCP
// approvals and Trusted Execution policy never grant desktop access.
func (d *Daemon) computerAuthorization(class CallerClass, verb, display string) (*NativeComputerGrant, func(), *computerError) {
	return d.computerAuthorizationCtx(context.Background(), class, verb, display)
}

func (d *Daemon) computerAuthorizationCtx(ctx context.Context, class CallerClass, verb, display string) (*NativeComputerGrant, func(), *computerError) {
	if cerr := d.computerGuard(); cerr != nil {
		return nil, func() {}, cerr
	}
	if cerr := d.computerStoreReady(); cerr != nil {
		return nil, func() {}, cerr
	}
	if cerr := d.computerEngineReady(); cerr != nil {
		return nil, func() {}, cerr
	}
	grant, release, grantErr := d.lockNativeComputerGrantCtx(ctx, class, verb, display)
	if grantErr == nil {
		return grant, release, nil
	}
	if grantErr.Error() == "native_computer_scope_denied" {
		return nil, func() {}, computerErr("permission_denied", "native_computer_scope_denied",
			"the requested display or input operation exceeds the durable desktop grant")
	}
	return nil, func() {}, computerErr("permission_denied", "desktop_access_not_granted",
		"desktop access is off for this authenticated endpoint; enable it once in CodeBridge.app Desktop Access")
}

// computerReady is retained for readiness tests and diagnostics. Real broker
// operations use computerAuthorization and hold its release through Host IPC.
func (d *Daemon) computerReady(_ string, verb string) *computerError {
	_, release, cerr := d.computerAuthorization(CallerLocalMCP, verb, "")
	release()
	return cerr
}

// computerPreflight checks policy-independent readiness before any durable
// Desktop Access lookup or ComputerSession creation.
func (d *Daemon) computerPreflight() *computerError {
	if cerr := d.computerGuard(); cerr != nil {
		return cerr
	}
	if cerr := d.computerStoreReady(); cerr != nil {
		return cerr
	}
	return d.computerEngineReady()
}

// computerGuard is the DAEMON_COMPUTER_TCC_MUST_BE_NONE precondition.
func (d *Daemon) computerGuard() *computerError {
	if d.GuardUnsafe() {
		return computerErr("permission_denied", "daemon_tcc_unsafe",
			"DAEMON_COMPUTER_TCC_MUST_BE_NONE violated: the daemon process holds a Computer privilege; remove it in System Settings")
	}
	return nil
}

// computerStoreReady requires the durable Computer store.
func (d *Daemon) computerStoreReady() *computerError {
	if computerBrokerStore(d.cfg.Store) == nil {
		return computerErr("unavailable", "store_unavailable", "the durable Computer store is not wired")
	}
	return nil
}

// computerEngineReady requires a live signed app engine connection.
func (d *Daemon) computerEngineReady() *computerError {
	if d.engineConn() == nil {
		return computerErr("unavailable", "engine_unavailable", "no signed CodeBridge.app engine connection with the computer capability")
	}
	return nil
}

type principalDesktopSessionStore interface {
	ResolvePrincipalDesktopSession(ctx context.Context, class runtime.CallerClass, principalID, title string) (*runtime.Session, error)
}

// newComputerSessionID mints a cmp_ id.
func newComputerSessionID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("cmp_%d", time.Now().UnixNano())
	}
	return "cmp_" + hex.EncodeToString(b[:])
}

func newComputerStartIdempotencyKey() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("cmp_start_%d", time.Now().UnixNano())
	}
	return "cmp_start_" + hex.EncodeToString(b[:])
}

func effectiveComputerSelectors(requested []string, grant *NativeComputerGrant) ([]string, error) {
	if len(requested) == 0 {
		return append([]string(nil), grant.AppSelectors...), nil
	}
	for _, selector := range requested {
		if !scopeContains(grant.AppSelectors, selector) {
			return nil, errors.New("requested app selector exceeds the desktop grant")
		}
	}
	return append([]string(nil), requested...), nil
}

// startComputerSession is computer_start: durable desktop authorization ->
// durable creation -> computer.open_session (engine session, controller none)
// -> optional agent acquisition. The App reports the resulting volatile state
// through computer.state; the broker returns the engine's authoritative
// session snapshot from the operation result itself.
func (d *Daemon) startComputerSession(
	ctx context.Context,
	callerClass string,
	sessionID string,
	targetDisplayID string,
	input bool,
	appSelectors []string,
	idempotencyKey string,
) (hostipc.ComputerSessionStateResult, *computerError) {
	result, _, cerr := d.startComputerSessionWithParent(ctx, callerClass, sessionID, targetDisplayID, input, appSelectors, idempotencyKey)
	return result, cerr
}

func (d *Daemon) startComputerSessionWithParent(
	ctx context.Context,
	callerClass string,
	sessionID string,
	targetDisplayID string,
	input bool,
	appSelectors []string,
	idempotencyKey string,
) (hostipc.ComputerSessionStateResult, string, *computerError) {
	sessionID = strings.TrimSpace(sessionID)
	targetDisplayID = strings.TrimSpace(targetDisplayID)
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" {
		return hostipc.ComputerSessionStateResult{}, "", computerErr("invalid_state", "invalid_params", "idempotency_key is required")
	}
	if cerr := d.computerPreflight(); cerr != nil {
		return hostipc.ComputerSessionStateResult{}, "", cerr
	}
	store := computerBrokerStore(d.cfg.Store)

	// Policy ceiling for caller classes: remote_ai through the tunnel is the
	// production remote path (future); local_mcp is the Phase 1 local path.
	// No caller class bypasses the gate.
	verbs := []string{"computer.observe"}
	if input {
		verbs = append(verbs, "computer.input")
	}

	if sessionID != "" {
		if _, err := d.ownedPrincipalSessionCtx(ctx, CallerClass(callerClass), sessionID, true); err != nil {
			return hostipc.ComputerSessionStateResult{}, "", computerErr("permission_denied", "session_not_owned", "session_id must be an open ses_... session owned by this caller; omit session_id to automatically reuse or create a standalone desktop session, or call session_list / session_open")
		}
	}
	authorityVerb := verbComputerObserve
	if input {
		authorityVerb = verbComputerInput
	}
	grant, release, cerr := d.computerAuthorizationCtx(ctx, CallerClass(callerClass), authorityVerb, targetDisplayID)
	if cerr != nil {
		return hostipc.ComputerSessionStateResult{}, "", cerr
	}
	defer release()
	effectiveSelectors, scopeErr := effectiveComputerSelectors(appSelectors, grant)
	if scopeErr != nil {
		return hostipc.ComputerSessionStateResult{}, "", computerErr("permission_denied", "native_computer_scope_denied", scopeErr.Error())
	}
	if sessionID == "" {
		principalID, _, err := d.resolvePrincipal(ctx, CallerClass(callerClass))
		if err != nil {
			return hostipc.ComputerSessionStateResult{}, "", computerErr("permission_denied", "trusted_principal_required", err.Error())
		}
		desktopStore, ok := d.cfg.Store.(principalDesktopSessionStore)
		if !ok || desktopStore == nil {
			return hostipc.ComputerSessionStateResult{}, "", computerErr("unavailable", "store_unavailable", "the durable Computer store does not support standalone desktop sessions")
		}
		parent, err := desktopStore.ResolvePrincipalDesktopSession(ctx, runtime.CallerClass(callerClass), principalID, "Desktop Session")
		if err != nil {
			return hostipc.ComputerSessionStateResult{}, "", computerErr("unavailable", "store_failure", err.Error())
		}
		sessionID = parent.ID
	}

	var lease *hostipc.ComputerLease
	spec := ComputerSessionSpec{
		ID:           newComputerSessionID(),
		SessionID:    sessionID,
		Target:       "display:" + targetDisplayID,
		CanObserve:   true,
		CanInput:     input,
		GrantedVerbs: verbs,
		AppSelectors: effectiveSelectors,
	}
	if input {
		expires := time.Now().Add(computerLeaseDuration)
		lease = &hostipc.ComputerLease{Holder: "caller:" + callerClass, ExpiresAt: expires.UTC().Format(time.RFC3339Nano)}
		spec.LeaseHolder = lease.Holder
		spec.LeaseExpires = expires
	}
	created, err := store.CreateComputerSession(spec)
	if err != nil {
		return hostipc.ComputerSessionStateResult{}, "", computerErr("unavailable", "store_failure", err.Error())
	}

	conn := d.engineConn()
	if conn == nil {
		_, _ = store.CloseComputerSession(created.ID)
		return hostipc.ComputerSessionStateResult{}, "", computerErr("unavailable", "engine_unavailable", "the engine connection disappeared")
	}
	params := hostipc.ComputerOpenSessionParams{
		ComputerSessionID: created.ID,
		SessionID:         sessionID,
		TargetID:          targetDisplayID,
		Grants: hostipc.ComputerGrant{
			Verbs:        verbs,
			AppSelectors: effectiveSelectors,
		},
		Lease: lease,
	}
	var result hostipc.ComputerSessionStateResult
	if rerr := d.engineRequest(ctx, conn, hostipc.MethodComputerOpenSession, params, &result); rerr != nil {
		// Cancellation can race a successfully handled open. Close through the
		// same engine queue before terminating the durable record so the App
		// cannot retain an orphan session.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = d.engineRequest(cleanupCtx, conn, hostipc.MethodComputerCloseSession, hostipc.ComputerCloseSessionParams{ComputerSessionID: created.ID}, nil)
		cancel()
		_, _ = store.CloseComputerSession(created.ID)
		return hostipc.ComputerSessionStateResult{}, "", rerr
	}
	return result, sessionID, nil
}

// waitForObservedSessionState fences every image against its reporting connection
// and exact authority stamp, including observations that started active.
func (d *Daemon) waitForObservedSessionState(ctx context.Context, class CallerClass, id string, prior ComputerSessionRecord, frame hostipc.ComputerObserveResult, conn *hostipc.Conn) *computerError {
	timer := time.NewTimer(computerStateAckTimeout)
	defer timer.Stop()
	for {
		// Subscribe before reading the store. If a commit lands after this point,
		// changed closes; if it landed earlier, the authoritative read sees it.
		d.computerState.mu.Lock()
		changed := d.computerState.changeChannelLocked()
		live := !d.computerState.faulted && !d.computerState.stopping && d.computerState.peer == (connPeer{c: conn})
		record, cerr := d.statusComputerCtx(ctx, class, id)
		d.computerState.mu.Unlock()
		if ctx.Err() != nil {
			return computerErr("unavailable", "state_sync_cancelled", "observation state acknowledgement was cancelled")
		}
		select {
		case <-conn.Done():
			live = false
		default:
		}
		if !live {
			return computerErr("unavailable", "state_sync_lost", "the capture reporting connection was lost")
		}
		if cerr != nil {
			return cerr
		}
		if record.ControllerEpoch > frame.ControllerEpoch || record.GeometryGeneration > frame.GeometryGeneration ||
			(record.ArbiterInstance != "" && record.ArbiterInstance != frame.ArbiterInstance) {
			return computerErr("unavailable", "state_sync_lost", "capture authority or display geometry changed")
		}
		matched := record.ControllerEpoch == frame.ControllerEpoch && record.GeometryGeneration == frame.GeometryGeneration && record.ArbiterInstance == frame.ArbiterInstance
		switch record.State {
		case "active":
			if matched {
				return nil
			}
		case "closed", "failed":
			return computerErr("invalid_state", "session_terminal", "session became "+record.State+" before observation state was acknowledged")
		case "suspended":
			if matched && prior.State == "suspended" && prior.HumanHold && record.HumanHold {
				return nil // Read-only observation never clears an existing hold.
			}
			// A suspended record older than the frame (epoch behind) is a report that has not
			// landed yet, e.g. the engine just released a local-input hold on this observation.
			if record.HumanHold && record.ControllerEpoch >= frame.ControllerEpoch {
				return computerErr("unavailable", "state_sync_lost", "ComputerSession was suspended before observation state was acknowledged")
			}
		}
		select {
		case <-ctx.Done():
			return computerErr("unavailable", "state_sync_cancelled", "observation state acknowledgement was cancelled")
		case <-timer.C:
			return computerErr("unavailable", "state_sync_timeout", "fresh frame captured but active ComputerSession state was not acknowledged")
		case <-changed:
		}
	}
}

// observeComputer is computer_observe: engine frame + image attachment.
// The frame metadata is journaled (metadata only, never pixels).
func (d *Daemon) observeComputer(ctx context.Context, class CallerClass, computerSessionID string) (hostipc.ComputerObserveResult, []byte, *computerError) {
	if strings.TrimSpace(computerSessionID) == "" {
		return hostipc.ComputerObserveResult{}, nil, computerErr("invalid_state", "invalid_params", "computer_session_id is required")
	}
	store := computerBrokerStore(d.cfg.Store)
	record, cerr := d.statusComputerCtx(ctx, class, computerSessionID)
	if cerr != nil {
		return hostipc.ComputerObserveResult{}, nil, cerr
	}
	if record.State == "closed" || record.State == "failed" {
		return hostipc.ComputerObserveResult{}, nil, computerErr("invalid_state", "session_terminal", "session is "+record.State)
	}
	display := strings.TrimPrefix(record.Target, "display:")
	_, release, authErr := d.computerAuthorizationCtx(ctx, class, verbComputerObserve, display)
	if authErr != nil {
		return hostipc.ComputerObserveResult{}, nil, authErr
	}
	defer release()
	conn := d.engineConn()
	if conn == nil {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "engine_unavailable", "no engine connection")
	}
	var result hostipc.ComputerObserveResult
	image, rerr := d.engineRequestWithAttachment(ctx, conn, hostipc.MethodComputerObserve, hostipc.ComputerObserveParams{ComputerSessionID: computerSessionID}, &result)
	if rerr != nil {
		return hostipc.ComputerObserveResult{}, nil, rerr
	}
	if result.Image == nil || result.AttachmentID == "" {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "attachment_missing", "the observation did not declare an image attachment")
	}
	if image == nil || image.ID != result.AttachmentID {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "attachment_missing", "the frame image attachment did not arrive")
	}
	if image.MIMEType != result.Image.MIME {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "invalid_image", "the frame image MIME type does not match its attachment")
	}
	data := image.Data
	if result.Image.MIME != "image/png" && result.Image.MIME != "image/jpeg" {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "invalid_image", "the frame image MIME type is not supported")
	}
	if result.Image.Width <= 0 || result.Image.Height <= 0 ||
		result.Image.Width > computerMaxImageDimension || result.Image.Height > computerMaxImageDimension {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "invalid_image", "the frame image dimensions exceed the model-facing bound")
	}
	if len(data) == 0 || len(data) > computerMaxImageBytes || result.Image.Bytes != len(data) {
		return hostipc.ComputerObserveResult{}, nil, computerErr("unavailable", "invalid_image", "the frame image byte count is invalid")
	}
	if syncErr := d.waitForObservedSessionState(ctx, class, computerSessionID, record, result, conn); syncErr != nil {
		return hostipc.ComputerObserveResult{}, nil, syncErr
	}
	payload := fmt.Sprintf(
		`{"frame_id":%q,"geometry_generation":%d,"controller_epoch":%d,"display_id":%q,"width":%d,"height":%d,"bytes":%d}`,
		result.FrameID, result.GeometryGeneration, result.ControllerEpoch, result.DisplayID,
		int(result.Image.Width), int(result.Image.Height), len(data),
	)
	_ = store.RecordComputerSessionEvent(computerSessionID, "computer.observed", payload)
	return result, data, nil
}

// actComputer is computer_action: forward the batch to the engine, map
// refusals, journal a metadata-only action event.
func (d *Daemon) actComputer(ctx context.Context, class CallerClass, computerSessionID, frameID string, actions []hostipc.ComputerAction, observeAfter bool) (hostipc.ComputerActResult, []byte, *computerError) {
	if strings.TrimSpace(computerSessionID) == "" || strings.TrimSpace(frameID) == "" || len(actions) == 0 {
		return hostipc.ComputerActResult{}, nil, computerErr("invalid_state", "invalid_params", "computer_session_id, frame_id and at least one action are required")
	}
	for i, a := range actions {
		if !computerActionKindAllowed(a.Kind) {
			return hostipc.ComputerActResult{}, nil, computerErr("unsupported", "unsupported_action_kind",
				fmt.Sprintf("action %d kind %q is not supported (supported kinds: %s)", i, a.Kind, supportedComputerActionKinds))
		}
	}
	store := computerBrokerStore(d.cfg.Store)
	record, cerr := d.statusComputerCtx(ctx, class, computerSessionID)
	if cerr != nil {
		return hostipc.ComputerActResult{}, nil, cerr
	}
	if record.State == "closed" || record.State == "failed" {
		return hostipc.ComputerActResult{}, nil, computerErr("invalid_state", "session_terminal", "session is "+record.State)
	}
	display := strings.TrimPrefix(record.Target, "display:")
	_, release, authErr := d.computerAuthorizationCtx(ctx, class, verbComputerInput, display)
	if authErr != nil {
		return hostipc.ComputerActResult{}, nil, authErr
	}
	defer release()
	// Input actions require agent control (architecture §11.4: the engine
	// refuses batches while controller != agent). The model path into
	// controller = agent is acquire_agent with the same cited frame; the
	// broker acquires here so a single well-formed act batch is also the
	// acquisition path. resume_agent is never reachable from this path.
	requiresInput := false
	for _, a := range actions {
		if a.Kind != "wait" {
			requiresInput = true
			break
		}
	}
	var acquiredState *hostipc.ComputerSessionStateResult
	if requiresInput && record.CanInput && record.ControllerKind != "agent" {
		// The engine's acquire_agent is idempotent for a session that already owns
		// input with a valid cited frame, so a lagging durable projection needs no
		// special case. Every other refusal (human_hold, stale_frame, controller
		// changes, ...) is the real reason the batch cannot run and is returned as
		// is; swallowing it only surfaced a misleading "not_active" from the act.
		acquired, aerr := d.acquireAgentControl(ctx, computerSessionID, frameID)
		if aerr != nil {
			return hostipc.ComputerActResult{}, nil, aerr
		}
		acquiredState = &acquired
	}
	conn := d.engineConn()
	if conn == nil {
		return hostipc.ComputerActResult{}, nil, computerErr("unavailable", "engine_unavailable", "no engine connection")
	}
	var result hostipc.ComputerActResult
	params := hostipc.ComputerActParams{
		ComputerSessionID: computerSessionID,
		FrameID:           frameID,
		Actions:           actions,
		ObserveAfter:      observeAfter,
	}
	var attachment *hostipc.Attachment
	var rerr *computerError
	if observeAfter {
		attachment, rerr = d.engineRequestWithAttachment(ctx, conn, hostipc.MethodComputerAct, params, &result)
	} else {
		rerr = d.engineRequest(ctx, conn, hostipc.MethodComputerAct, params, &result)
	}
	if rerr != nil {
		return hostipc.ComputerActResult{}, nil, rerr
	}
	accepted := 0
	for _, r := range result.Results {
		if r.Accepted {
			accepted++
		}
	}
	payload := fmt.Sprintf(
		`{"frame_id":%q,"actions":%d,"accepted":%d,"first_refusal":%q}`,
		frameID, len(result.Results), accepted, firstRefusal(result.Results),
	)
	_ = store.RecordComputerSessionEvent(computerSessionID, "computer.action", payload)
	if acquiredState != nil {
		d.awaitControllerProjection(ctx, class, computerSessionID, *acquiredState)
	}
	var image []byte
	if result.Frame != nil && result.Frame.AttachmentID != "" && attachment != nil && attachment.ID == result.Frame.AttachmentID {
		image = attachment.Data
	}
	return result, image, nil
}

// awaitControllerProjection bounds the lag between the engine's controller grant
// and the durable projection that computer_status serves. It is best effort: the
// engine already enforced the grant, so a timeout only means a status read taken
// in the same instant may still show the previous controller. Without the wait a
// caller that acts and immediately reads status saw `controller: none` for an
// agent that was already driving the desktop.
func (d *Daemon) awaitControllerProjection(ctx context.Context, class CallerClass, id string, granted hostipc.ComputerSessionStateResult) {
	timer := time.NewTimer(computerStateAckTimeout)
	defer timer.Stop()
	for {
		d.computerState.mu.Lock()
		changed := d.computerState.changeChannelLocked()
		record, cerr := d.statusComputerCtx(ctx, class, id)
		d.computerState.mu.Unlock()
		if cerr != nil || record.ControllerEpoch > granted.ControllerEpoch ||
			(record.ControllerEpoch == granted.ControllerEpoch && record.ControllerKind == granted.Controller) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			return
		case <-changed:
		}
	}
}

// stopComputer is computer_stop: engine close (held-input release) then
// durable terminal close.
func (d *Daemon) stopComputer(ctx context.Context, class CallerClass, computerSessionID string) (ComputerSessionRecord, *computerError) {
	if _, cerr := d.statusComputerCtx(ctx, class, computerSessionID); cerr != nil {
		return ComputerSessionRecord{}, cerr
	}
	store := computerBrokerStore(d.cfg.Store)
	// Best-effort engine close: if the App is gone the durable close still
	// happens and the projection was already suspended on disconnect.
	if conn := d.engineConn(); conn != nil {
		_ = d.engineRequest(ctx, conn, hostipc.MethodComputerCloseSession, hostipc.ComputerCloseSessionParams{ComputerSessionID: computerSessionID}, nil)
	}
	closed, cerr := store.CloseComputerSession(computerSessionID)
	if cerr != nil {
		return ComputerSessionRecord{}, computerErr("unavailable", "store_failure", cerr.Error())
	}
	return closed, nil
}

// statusComputer is computer_status: durable projection read + fresh
// human-hold/epoch semantics. The read-model is diagnostics; the MCP result
// reflects the durable record.
func (d *Daemon) statusComputer(class CallerClass, computerSessionID string) (ComputerSessionRecord, *computerError) {
	return d.statusComputerCtx(context.Background(), class, computerSessionID)
}

func (d *Daemon) statusComputerCtx(ctx context.Context, class CallerClass, computerSessionID string) (ComputerSessionRecord, *computerError) {
	store := computerBrokerStore(d.cfg.Store)
	if store == nil {
		return ComputerSessionRecord{}, computerErr("unavailable", "store_unavailable", "the durable Computer store is not wired")
	}
	// Ownership is independent of lifecycle: historical status and owner stop
	// remain valid for suspended/terminal children and archived parents.
	// Runtime fixes both identity edges at insertion, so concurrent lifecycle
	// updates cannot transfer ownership between this check and engine/SQLite use.
	record, err := store.OwnedComputerSession(computerSessionID, string(class))
	if err != nil {
		return ComputerSessionRecord{}, computerErr("permission_denied", "session_not_owned", "computer operation requires a session owned by this caller")
	}
	if _, err := d.ownedPrincipalSessionCtx(ctx, class, record.SessionID, false); err != nil {
		return ComputerSessionRecord{}, computerErr("permission_denied", "session_not_owned", "computer operation requires a session owned by this principal")
	}
	return record, nil
}

// acquireAgentControl is the model path into controller = agent: acquire
// requires a fresh cited frame (frame_id from a prior observe) and is
// forwarded only when the session is durable and not terminal. resume_agent
// from the model path is refused here: only a human actor may leave human
// hold, and that path is local UI only.
func (d *Daemon) acquireAgentControl(ctx context.Context, computerSessionID, frameID string) (hostipc.ComputerSessionStateResult, *computerError) {
	if strings.TrimSpace(frameID) == "" {
		return hostipc.ComputerSessionStateResult{}, computerErr("invalid_state", "invalid_params", "frame_id is required to acquire control")
	}
	store := computerBrokerStore(d.cfg.Store)
	_, err := store.GetComputerSession(computerSessionID)
	if err != nil {
		return hostipc.ComputerSessionStateResult{}, computerErr("invalid_state", "unknown_session", "no such durable computer session")
	}
	conn := d.engineConn()
	if conn == nil {
		return hostipc.ComputerSessionStateResult{}, computerErr("unavailable", "engine_unavailable", "no engine connection")
	}
	params := hostipc.ComputerControlParams{
		ComputerSessionID: computerSessionID,
		Op:                "acquire_agent",
		Actor:             "agent",
		FrameID:           frameID,
	}
	var result hostipc.ComputerSessionStateResult
	if rerr := d.engineRequest(ctx, conn, hostipc.MethodComputerControl, params, &result); rerr != nil {
		return hostipc.ComputerSessionStateResult{}, rerr
	}
	return result, nil
}

// engineRequest issues one daemon -> app request with the fixed timeout and
// maps Host IPC errors onto the broker's stable MCP categories. It never
// runs on the Host IPC reader goroutine.
func (d *Daemon) engineRequest(ctx context.Context, conn *hostipc.Conn, method string, params any, out any) *computerError {
	rctx, cancel := context.WithTimeout(ctx, computerRequestTimeout)
	defer cancel()
	rerr := conn.Request(rctx, method, params, out)
	if rerr == nil {
		return nil
	}
	return d.mapEngineRequestError(method, rerr)
}

func (d *Daemon) engineRequestWithAttachment(ctx context.Context, conn *hostipc.Conn, method string, params any, out any) (*hostipc.Attachment, *computerError) {
	rctx, cancel := context.WithTimeout(ctx, computerRequestTimeout)
	defer cancel()
	attachment, rerr := conn.RequestWithAttachment(rctx, method, params, out)
	if rerr == nil {
		return attachment, nil
	}
	return nil, d.mapEngineRequestError(method, rerr)
}

func (d *Daemon) mapEngineRequestError(method string, rerr *hostipc.Error) *computerError {
	d.log.Warn("computer engine request failed",
		"method", method, "code", rerr.Code, "message", rerr.Message,
		"reason", hostipc.ErrorReason(rerr))
	reason := hostipc.ErrorReason(rerr)
	switch rerr.Code {
	case -32601:
		return computerErr("unavailable", "engine_method_unsupported", "the App does not serve "+method)
	case -32602:
		return computerErr("invalid_state", orDefault(reason, "invalid_params"), rerr.Message)
	case -32603:
		if reason == "" {
			return computerErr("unavailable", "engine_internal", rerr.Message)
		}
		return computerErr(mapEngineCategory(reason), reason, rerr.Message)
	default:
		category := mapEngineCategory(reason)
		return computerErr(category, orDefault(reason, "engine_error"), rerr.Message)
	}
}

// mapEngineCategory maps the App's stable refusal reasons onto MCP error
// categories (provider-contracts.md §11).
func mapEngineCategory(reason string) string {
	switch reason {
	case hostipc.ComputerReasonStaleFrame, hostipc.ComputerReasonFrameExpired:
		return "invalid_state"
	case hostipc.ComputerReasonControllerChanged, hostipc.ComputerReasonFocusChanged, hostipc.ComputerReasonGeometryChanged:
		return "invalid_state"
	case hostipc.ComputerReasonProtectedSurface, hostipc.ComputerReasonOutOfScope:
		return "permission_denied"
	case hostipc.ComputerReasonHumanHold:
		return "invalid_state"
	case hostipc.ComputerReasonNotActive, hostipc.ComputerReasonTerminalSession:
		return "invalid_state"
	case hostipc.ComputerReasonInputUnavailable, hostipc.ComputerReasonPermissionDenied, hostipc.ComputerReasonEnvironmentUnsafe:
		return "permission_denied"
	case hostipc.ComputerReasonEngineUnavailable, hostipc.ComputerReasonDisplayUnavailable:
		return "unavailable"
	case hostipc.ComputerReasonUnsupportedAction:
		return "unsupported"
	case hostipc.ComputerReasonInvalidParams:
		return "invalid_state"
	default:
		return "invalid_state"
	}
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func firstRefusal(results []hostipc.ComputerActionResult) string {
	for _, r := range results {
		if !r.Accepted {
			return r.Reason
		}
	}
	return ""
}

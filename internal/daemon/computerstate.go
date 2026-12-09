package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// computer.state is the App -> daemon acknowledged state report (Host IPC 1.1,
// schema/hostipc/v1/computer-state.json). It is the sole reverse path from the
// app: a state report, never an input command, an operation or a permission
// grant. The daemon owns the durable projection; the app owns the volatile
// controller.
//
// Invariants enforced here, before any durable commit:
//   - app-only, signature-verified, and only after the peer negotiated the
//     computer_state capability at minor >= 1;
//   - one reporting connection at a time; connection identity, never a
//     peer-supplied id, fences ownership;
//   - the first report of an arbiter instance is sequence 1 with reason reset,
//     and sequences are contiguous;
//   - nothing here creates a ComputerSession, grants input or approves anything.

// computerStateMinMinor is the Host IPC minor that introduced computer.state.
const computerStateMinMinor = 1

// computerStateMaxSessions bounds one report's snapshot (schema/hostipc/v1/
// computer-state.json: maxItems 128).
const computerStateMaxSessions = 128

// computerStateMaxCounter is the largest controller epoch / geometry
// generation the wire accepts (2^53-1, the JSON-safe integer bound).
const computerStateMaxCounter int64 = 1<<53 - 1

// computerStateReasons are the accepted report reasons.
var computerStateReasons = map[string]bool{
	"reset": true, "local_input_preemption": true, "suspension": true,
	"controller_changed": true, "geometry_changed": true, "permission_changed": true,
	"screen_lock": true, "screen_saver": true, "display_off_awake": true,
	"system_sleep": true, "fast_user_switch": true, "emergency_stop": true,
	"session_closed": true, "unknown": true,
}

// computerStateEnvironments are the accepted host environments.
var computerStateEnvironments = map[string]bool{
	"unknown": true, "available": true, "screen_locked": true, "screen_saver": true,
	"display_off_awake": true, "system_sleep": true, "off_console": true,
}

// computerStateSessionStates are the accepted ComputerSession states.
var computerStateSessionStates = map[string]bool{
	"starting": true, "active": true, "suspended": true, "closed": true, "failed": true,
}

// computerStateControllers are the accepted controller kinds.
var computerStateControllers = map[string]bool{"none": true, "agent": true, "human": true}

// computerPermissions is the accepted permission posture set.
var computerPermissionPostures = map[string]bool{"granted": true, "denied": true, "unknown": true}

// The wire decoder (hostipc.DecodeParams) ignores unknown fields and lets a
// missing or null field decode as a zero value, so every required field is
// decoded through a pointer: absent and null are distinguishable from a real
// false/0/empty value, and the report is refused instead of being read as
// "false" or "0".

// computerStatePermissionsParams is the wire permissions object.
type computerStatePermissionsParams struct {
	ScreenRecording *string `json:"screen_recording"`
	Accessibility   *string `json:"accessibility"`
	InputMonitoring *string `json:"input_monitoring"`
}

// computerStateSessionParams is one wire session snapshot.
type computerStateSessionParams struct {
	ComputerSessionID  *string `json:"computer_session_id"`
	State              *string `json:"state"`
	Controller         *string `json:"controller"`
	ControllerEpoch    *int64  `json:"controller_epoch"`
	GeometryGeneration *int64  `json:"geometry_generation"`
	HumanHold          *bool   `json:"human_hold"`
	SuspensionReason   string  `json:"suspension_reason,omitempty"`
}

// computerStateParams is the computer.state request params.
type computerStateParams struct {
	ArbiterInstance *string                         `json:"arbiter_instance"`
	Sequence        *int64                          `json:"sequence"`
	Reason          *string                         `json:"reason"`
	Environment     *string                         `json:"environment"`
	Permissions     *computerStatePermissionsParams `json:"permissions"`
	Sessions        *[]computerStateSessionParams   `json:"sessions"`
}

// computerStateResult is the computer.state result.
type computerStateResult struct {
	ArbiterInstance string `json:"arbiter_instance"`
	Sequence        int64  `json:"sequence"`
	JournalPos      int64  `json:"journal_pos"`
}

// requireString returns a required string field or a stable error.
func requireString(field string, v *string) (string, *hostipc.Error) {
	if v == nil {
		return "", missingField(field)
	}
	return *v, nil
}

// requireCounter returns a required nonnegative counter field or a stable error.
func requireCounter(field string, v *int64) (int64, *hostipc.Error) {
	if v == nil {
		return 0, missingField(field)
	}
	if *v < 0 || *v > computerStateMaxCounter {
		return 0, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
			fmt.Sprintf("%s %d is out of range", field, *v))
	}
	return *v, nil
}

func missingField(field string) *hostipc.Error {
	return hostipc.NewError(hostipc.CodeInvalidParams, "missing_field",
		fmt.Sprintf("%s is required", field))
}

// validate checks the wire shape and renders the semantic update. Every
// required field must be present with the right type: a missing boolean is not
// false, a missing counter is not zero, and a null sessions array is not an
// empty snapshot.
func (p computerStateParams) validate() (ComputerStateUpdate, *hostipc.Error) {
	instance, perr := requireString("arbiter_instance", p.ArbiterInstance)
	if perr != nil {
		return ComputerStateUpdate{}, perr
	}
	if !isUUID(instance) {
		return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
			"arbiter_instance must be a UUID")
	}
	if p.Sequence == nil {
		return ComputerStateUpdate{}, missingField("sequence")
	}
	if *p.Sequence < 1 || *p.Sequence > computerStateMaxCounter {
		return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
			fmt.Sprintf("sequence %d is out of range", *p.Sequence))
	}
	reason, perr := requireString("reason", p.Reason)
	if perr != nil {
		return ComputerStateUpdate{}, perr
	}
	if !computerStateReasons[reason] {
		return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
			fmt.Sprintf("unknown reason %q", reason))
	}
	environment, perr := requireString("environment", p.Environment)
	if perr != nil {
		return ComputerStateUpdate{}, perr
	}
	if !computerStateEnvironments[environment] {
		return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
			fmt.Sprintf("unknown environment %q", environment))
	}
	if p.Permissions == nil {
		return ComputerStateUpdate{}, missingField("permissions")
	}
	screenRecording, perr := requireString("permissions.screen_recording", p.Permissions.ScreenRecording)
	if perr != nil {
		return ComputerStateUpdate{}, perr
	}
	accessibility, perr := requireString("permissions.accessibility", p.Permissions.Accessibility)
	if perr != nil {
		return ComputerStateUpdate{}, perr
	}
	inputMonitoring, perr := requireString("permissions.input_monitoring", p.Permissions.InputMonitoring)
	if perr != nil {
		return ComputerStateUpdate{}, perr
	}
	for name, posture := range map[string]string{
		"screen_recording": screenRecording,
		"accessibility":    accessibility,
		"input_monitoring": inputMonitoring,
	} {
		if !computerPermissionPostures[posture] {
			return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				fmt.Sprintf("unknown %s permission %q", name, posture))
		}
	}
	if p.Sessions == nil {
		return ComputerStateUpdate{}, missingField("sessions")
	}
	if len(*p.Sessions) > computerStateMaxSessions {
		return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
			fmt.Sprintf("sessions carries %d entries, the bound is %d", len(*p.Sessions), computerStateMaxSessions))
	}
	sessions := make([]ComputerStateSession, 0, len(*p.Sessions))
	for _, s := range *p.Sessions {
		id, perr := requireString("computer_session_id", s.ComputerSessionID)
		if perr != nil {
			return ComputerStateUpdate{}, perr
		}
		switch {
		case !strings.HasPrefix(id, "cmp_"):
			return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				fmt.Sprintf("computer_session_id %q must start with cmp_", id))
		case len(id) > 256:
			return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				fmt.Sprintf("computer_session_id %q is longer than 256 bytes", id))
		}
		state, perr := requireString("state", s.State)
		if perr != nil {
			return ComputerStateUpdate{}, perr
		}
		if !computerStateSessionStates[state] {
			return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				fmt.Sprintf("unknown state %q for %s", state, id))
		}
		controller, perr := requireString("controller", s.Controller)
		if perr != nil {
			return ComputerStateUpdate{}, perr
		}
		if !computerStateControllers[controller] {
			return ComputerStateUpdate{}, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_params",
				fmt.Sprintf("unknown controller %q for %s", controller, id))
		}
		epoch, perr := requireCounter("controller_epoch", s.ControllerEpoch)
		if perr != nil {
			return ComputerStateUpdate{}, perr
		}
		geometry, perr := requireCounter("geometry_generation", s.GeometryGeneration)
		if perr != nil {
			return ComputerStateUpdate{}, perr
		}
		if s.HumanHold == nil {
			return ComputerStateUpdate{}, missingField("human_hold")
		}
		sessions = append(sessions, ComputerStateSession{
			ComputerSessionID:  id,
			State:              state,
			Controller:         controller,
			ControllerEpoch:    epoch,
			GeometryGeneration: geometry,
			HumanHold:          *s.HumanHold,
		})
	}
	return ComputerStateUpdate{
		ArbiterInstance: instance,
		Sequence:        *p.Sequence,
		Reason:          reason,
		Environment:     environment,
		Permissions: ComputerPermissions{
			ScreenRecording: ComputerPermission(screenRecording),
			Accessibility:   ComputerPermission(accessibility),
			InputMonitoring: ComputerPermission(inputMonitoring),
		},
		Sessions: sessions,
		At:       time.Now(),
	}, nil
}

// computerStatePeer is the daemon-side view of the reporting connection. It
// exists so the ownership, gating and ordering rules can be tested without a
// live socket or a signed app: production always uses connPeer over the real
// *hostipc.Conn, and identity is the peer value itself, never a peer-supplied
// id.
type computerStatePeer interface {
	role() hostipc.Role
	signatureVerified() bool
	minor() int
	capabilities() []hostipc.Capability
	// conn returns the live connection when the peer is a real connPeer;
	// the test seam returns nil and the broker treats that as "no engine".
	conn() *hostipc.Conn
}

// connPeer adapts a live Host IPC connection onto computerStatePeer. The struct
// holds only the connection pointer, so two connPeer values for the same
// connection are equal and can fence ownership.
type connPeer struct{ c *hostipc.Conn }

func (p connPeer) role() hostipc.Role {
	return p.c.Role()
}

func (p connPeer) signatureVerified() bool {
	return p.c.SignatureVerified()
}

func (p connPeer) minor() int {
	return p.c.Protocol().Minor
}

func (p connPeer) capabilities() []hostipc.Capability {
	return p.c.Capabilities()
}

// conn returns the live connection this peer wraps, or nil for the test
// seam. The broker uses it to issue daemon -> app operation requests on the
// same verified connection that owns computer.state reporting.
func (p connPeer) conn() *hostipc.Conn { return p.c }

// computerStateGate owns the single reporting connection, the in-memory report
// ordering and the fault latch. Its mutex spans the ownership decision AND the
// durable transaction that follows it, so two connections can never interleave
// claim -> Apply -> commit, and a lost connection's durable suspension is
// ordered before any later reset.
//
// Ownership is keyed on the connection, never on a peer-supplied PID or
// instance id, and a competing connection is refused until the owner's release
// (which runs the durable suspension) has completed.
type computerStateGate struct {
	mu          sync.Mutex
	peer        computerStatePeer
	instance    string
	sequence    int64
	stopping    bool
	suspensions map[string]string
	// changed is closed and replaced after every durable state transition. It
	// carries no state or pixels; waiters always re-read the authoritative store.
	changed chan struct{}
	// faulted latches a failed durable suspension. The projection may then still
	// claim live authority, so no report is accepted until a recovery commits.
	faulted bool
	fault   string
}

// claimLocked validates ownership and ordering WITHOUT mutating the gate: the
// caller applies the outcome with commitLocked only after the store committed,
// so a refused report leaves the binding exactly as it was. The caller must hold
// g.mu, which it keeps across the durable transaction.
func (g *computerStateGate) claimLocked(peer computerStatePeer, u ComputerStateUpdate) *hostipc.Error {
	if g.peer != nil && g.peer != peer {
		// The previous owner is only released by its disconnect hook, which runs
		// the durable suspension. Stealing here could let a new reset bypass the
		// ordered disconnect journal entry, so the peer waits its turn.
		return hostipc.NewError(hostipc.CodeInvalidRequest, "computer_state_owned",
			"another app connection owns computer state reporting until its disconnect is committed")
	}
	if g.peer != peer || g.instance != u.ArbiterInstance {
		// A new owner, or a new arbiter instance on the same connection (an App
		// engine restart). Both must start clean: sequence 1, reason reset. Reuse
		// of an instance is refused by the durable store.
		if u.Sequence != 1 || u.Reason != "reset" {
			return hostipc.NewError(hostipc.CodeInvalidParams, "reset_required",
				"a new arbiter instance must begin with sequence 1 and reason reset")
		}
		return nil
	}
	switch {
	case u.Sequence < g.sequence:
		return hostipc.NewError(hostipc.CodeInvalidParams, "stale_sequence",
			fmt.Sprintf("sequence %d is below the accepted %d", u.Sequence, g.sequence))
	case u.Sequence > g.sequence+1:
		return hostipc.NewError(hostipc.CodeInvalidParams, "sequence_gap",
			fmt.Sprintf("sequence %d skips the accepted %d", u.Sequence, g.sequence))
	}
	return nil
}

// commitLocked applies an accepted report to the binding. It is only called
// after the durable transaction committed.
func (g *computerStateGate) commitLocked(peer computerStatePeer, u ComputerStateUpdate) {
	g.peer = peer
	g.instance = u.ArbiterInstance
	g.sequence = u.Sequence
	g.suspensions = make(map[string]string, len(u.Sessions))
}

// releaseLocked drops peer's ownership, returning the released instance when
// peer owned the reporting connection.
func (g *computerStateGate) releaseLocked(peer computerStatePeer) (string, bool) {
	if g.peer != peer {
		return "", false
	}
	instance := g.instance
	g.peer = nil
	g.instance = ""
	g.suspensions = nil
	g.sequence = 0
	return instance, true
}

// releaseCurrentLocked drops whatever connection owns reporting. Shutdown uses
// it so the durable suspension is ordered before the store closes instead of
// racing the per-connection teardown.
func (g *computerStateGate) releaseCurrentLocked() (string, bool) {
	if g.peer == nil {
		return "", false
	}
	return g.releaseLocked(g.peer)
}

// latchFaultLocked records that the durable suspension did not commit.
func (g *computerStateGate) latchFaultLocked(err error) {
	g.faulted = true
	if err != nil {
		g.fault = err.Error()
		return
	}
	g.fault = "durable Computer state suspension did not commit"
}

// clearFaultLocked records a committed recovery.
func (g *computerStateGate) clearFaultLocked() {
	g.faulted = false
	g.fault = ""
}

func (g *computerStateGate) notifyLocked() {
	if g.changed == nil {
		g.changed = make(chan struct{})
		return
	}
	close(g.changed)
	g.changed = make(chan struct{})
}

func (g *computerStateGate) changeChannelLocked() <-chan struct{} {
	if g.changed == nil {
		g.changed = make(chan struct{})
	}
	return g.changed
}

// isUUID reports whether s is a canonical 8-4-4-4-12 hex UUID. The wire
// requires an arbiter_instance UUID, and rejecting anything else keeps the
// fencing identity unambiguous.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !isHexDigit(r) {
				return false
			}
		}
	}
	return true
}

func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}

// handleComputerState serves computer.state for a live Host IPC connection.
func (d *Daemon) handleComputerState(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	return d.computerStateReport(connPeer{c: c}, params)
}

// computerStateReport validates the wire shape, gates ownership and ordering,
// then commits the projection atomically. It is the whole handler body over the
// peer seam, so every gate is exercised by tests without a signed app.
func (d *Daemon) computerStateReport(peer computerStatePeer, params json.RawMessage) (any, *hostipc.Error) {
	store := computerStateStore(d.cfg.Store)
	if store == nil {
		return nil, hostipc.NewError(hostipc.CodeUnsupported, "unsupported",
			"computer state store is not wired")
	}
	// Role is already enforced by the frozen method table (app only); the
	// signature check is repeated here so an unsigned connection can never
	// report state even if a future table row widened the role set.
	if peer.role() != hostipc.RoleApp || !peer.signatureVerified() {
		return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "computer_state_app_only",
			"computer.state is app-only and requires a signature-verified app peer")
	}
	if !negotiatedComputerState(peer) {
		return nil, hostipc.NewError(hostipc.CodeInvalidRequest, "computer_state_not_negotiated",
			"computer.state requires the computer_state capability at protocol minor 1 or later")
	}
	var in computerStateParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	update, perr := in.validate()
	if perr != nil {
		return nil, perr
	}
	// One daemon-owned mutex spans the ownership decision and the durable
	// transaction, so two connections can never interleave claim -> Apply ->
	// commit.
	d.computerState.mu.Lock()
	defer d.computerState.mu.Unlock()
	if d.computerState.stopping {
		return nil, hostipc.NewError(hostipc.CodeInvalidRequest, "daemon_stopping", "Computer reporting is closed for shutdown")
	}
	// A latched fault means a previous suspension never committed: the projection
	// may still claim live authority, so it is repaired before any report is
	// accepted.
	if err := d.repairComputerStateLocked(store); err != nil {
		return nil, hostipc.NewError(hostipc.CodeInternal, "computer_state_faulted",
			"durable Computer state is faulted until a suspension commits: "+err.Error())
	}
	if perr := d.computerState.claimLocked(peer, update); perr != nil {
		return nil, perr
	}
	receipt, err := store.ApplyComputerState(update)
	if err != nil {
		var rejection *ComputerStateRejection
		if errors.As(err, &rejection) {
			return nil, hostipc.NewError(hostipc.CodeInvalidParams, rejection.Reason, rejection.Detail)
		}
		d.log.Error("computer state commit failed", "error", err.Error(), "sequence", update.Sequence)
		return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
	}
	d.computerState.commitLocked(peer, update)
	for _, session := range *in.Sessions {
		if len(session.SuspensionReason) <= 64 {
			d.computerState.suspensions[*session.ComputerSessionID] = session.SuspensionReason
		}
	}
	d.computerState.notifyLocked()
	return computerStateResult{
		ArbiterInstance: receipt.ArbiterInstance,
		Sequence:        receipt.Sequence,
		JournalPos:      receipt.JournalPos,
	}, nil
}

// repairComputerStateLocked retries the durable suspension that failed when a
// reporting connection was lost. Until it commits the daemon refuses to become
// the reporting authority again, so a failed disconnect is never logged away.
// The caller must hold d.computerState.mu.
func (d *Daemon) repairComputerStateLocked(store ComputerStateStore) error {
	if !d.computerState.faulted {
		return nil
	}
	if _, err := store.SuspendComputerStateOnLoss(ComputerSuspendOnDisconnect, time.Now()); err != nil {
		d.computerState.latchFaultLocked(err)
		return err
	}
	d.computerState.clearFaultLocked()
	return nil
}

// negotiatedComputerState reports whether the connection negotiated both the
// capability and a minor that defines it.
func negotiatedComputerState(peer computerStatePeer) bool {
	if peer.minor() < computerStateMinMinor {
		return false
	}
	for _, cap := range peer.capabilities() {
		if cap == hostipc.CapComputerState {
			return true
		}
	}
	return false
}

// handleHostDisconnect is the ServerOptions.OnDisconnect hook. When the
// reporting connection disappears, durable Computer authority is suspended
// immediately: the host is marked unavailable and every nonterminal session is
// suspended with no controller and a human hold.
func (d *Daemon) handleHostDisconnect(c *hostipc.Conn) {
	d.computerStateLost(connPeer{c: c})
}

// computerStateLost releases peer's ownership and, when peer owned the
// reporting connection, suspends durable Computer authority. The suspension is
// ordered before any later report can bind, and a failure is latched rather
// than logged away: the host stays explicitly unavailable until a recovery
// commits.
func (d *Daemon) computerStateLost(peer computerStatePeer) {
	store := computerStateStore(d.cfg.Store)
	d.computerState.mu.Lock()
	defer d.computerState.mu.Unlock()
	instance, owned := d.computerState.releaseLocked(peer)
	if !owned {
		return
	}
	if store == nil {
		d.computerState.notifyLocked()
		return
	}
	if _, err := store.SuspendComputerStateOnLoss(ComputerSuspendOnDisconnect, time.Now()); err != nil {
		d.computerState.latchFaultLocked(err)
		d.log.Error("computer state disconnect suspension failed",
			"error", err.Error(), "arbiter_instance", instance,
			"action", "Computer state is fault-latched; reports are refused until a suspension commits")
	}
	d.computerState.notifyLocked()
}

// suspendComputerStateOnShutdown suspends durable Computer authority when the
// daemon stops. It runs before the store is closed, so the suspension is not
// racing the connection teardown hook.
func (d *Daemon) suspendComputerStateOnShutdown() {
	store := computerStateStore(d.cfg.Store)
	d.computerState.mu.Lock()
	defer d.computerState.mu.Unlock()
	d.computerState.stopping = true
	if _, owned := d.computerState.releaseCurrentLocked(); !owned {
		d.computerState.notifyLocked()
		return
	}
	if store != nil {
		if _, err := store.SuspendComputerStateOnLoss(ComputerSuspendOnDisconnect, time.Now()); err != nil {
			d.computerState.latchFaultLocked(err)
			d.log.Error("computer state shutdown suspension failed", "error", err.Error())
		}
	}
	d.computerState.notifyLocked()
}

// recoverComputerStateOnStartup runs the fail-closed startup recovery: a daemon
// that starts must not trust the projection it left behind, so the host is
// marked unavailable and every nonterminal ComputerSession is suspended before
// any connection is accepted. A failure stops startup.
func (d *Daemon) recoverComputerStateOnStartup() error {
	store := computerStateStore(d.cfg.Store)
	if store == nil {
		return nil
	}
	d.computerState.mu.Lock()
	defer d.computerState.mu.Unlock()
	if _, err := store.SuspendComputerStateOnLoss(ComputerSuspendOnStartup, time.Now()); err != nil {
		d.computerState.latchFaultLocked(err)
		return fmt.Errorf("daemon: computer state startup recovery: %w", err)
	}
	d.computerState.clearFaultLocked()
	return nil
}

// computerHealth is the durable host safety read-model exposed by host.health
// and the MCP health tool. It is a projection for diagnostics only: nothing
// may infer authority from it.
type computerHealth struct {
	Wired           bool                       `json:"wired"`
	Reporting       bool                       `json:"reporting"`
	Faulted         bool                       `json:"faulted"`
	ArbiterInstance string                     `json:"arbiter_instance,omitempty"`
	Sequence        int64                      `json:"sequence"`
	Reason          string                     `json:"reason,omitempty"`
	Environment     string                     `json:"environment,omitempty"`
	Permissions     *computerPermissionsHealth `json:"permissions,omitempty"`
	JournalPos      int64                      `json:"journal_pos"`
	UpdatedAt       string                     `json:"updated_at,omitempty"`
	Error           string                     `json:"error,omitempty"`
}

type computerPermissionsHealth struct {
	ScreenRecording string `json:"screen_recording"`
	Accessibility   string `json:"accessibility"`
	InputMonitoring string `json:"input_monitoring"`
}

// computerHealthOf renders the durable Computer read-model for a health
// surface. A store without the Computer-state port reports wired=false.
func computerHealthOf(store Store) computerHealth {
	cs := computerStateStore(store)
	if cs == nil {
		return computerHealth{}
	}
	out := computerHealth{Wired: true}
	state, err := cs.ComputerHostState()
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Reporting = state.Reporting
	out.ArbiterInstance = state.ArbiterInstance
	out.Sequence = state.Sequence
	out.Reason = state.Reason
	out.Environment = state.Environment
	out.JournalPos = state.JournalPos
	out.Permissions = &computerPermissionsHealth{
		ScreenRecording: string(state.Permissions.ScreenRecording),
		Accessibility:   string(state.Permissions.Accessibility),
		InputMonitoring: string(state.Permissions.InputMonitoring),
	}
	if !state.UpdatedAt.IsZero() {
		out.UpdatedAt = state.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}

// computerHealth renders the read-model for the health surfaces, overlaying the
// in-memory fault latch: a projection whose suspension never committed must
// report unavailable rather than claiming the last thing the daemon heard. The
// gate is held only for the latch read, never across the store read.
func (d *Daemon) computerHealth() computerHealth {
	d.computerState.mu.Lock()
	faulted, fault := d.computerState.faulted, d.computerState.fault
	d.computerState.mu.Unlock()
	out := computerHealthOf(d.cfg.Store)
	if faulted {
		out.Reporting = false
		out.Faulted = true
		out.Error = fault
	}
	return out
}

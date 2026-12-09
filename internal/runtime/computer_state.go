package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

// This file owns the durable Computer safety state introduced by store schema
// v2: the daemon-owned projection of the App's acknowledged computer.state
// reports (Host IPC 1.1, schema/hostipc/v1/computer-state.json).
//
// The App owns the volatile controller and is the only reporter. A report is a
// state report, never an operation, an input command or a permission grant:
// nothing here grants input, frames or approvals, and no authority is ever
// inferred from this projection. A report that cannot be reconciled against
// durable state is rejected as a whole, so the projection never holds a
// half-applied snapshot.

// StreamHost is the journal stream carrying host-level Computer safety state.
const StreamHost = "host"

// ComputerStateMaxCounter is the largest controller epoch or geometry
// generation the wire accepts (2^53-1, the JSON-safe integer bound).
const ComputerStateMaxCounter int64 = 1<<53 - 1

// ComputerStateMaxSessions bounds one report's session snapshot.
const ComputerStateMaxSessions = 128

// Computer state reasons (computer.state params.reason).
const (
	ComputerReasonReset                = "reset"
	ComputerReasonLocalInputPreemption = "local_input_preemption"
	ComputerReasonSuspension           = "suspension"
	ComputerReasonControllerChanged    = "controller_changed"
	ComputerReasonGeometryChanged      = "geometry_changed"
	ComputerReasonPermissionChanged    = "permission_changed"
	ComputerReasonScreenLock           = "screen_lock"
	ComputerReasonScreenSaver          = "screen_saver"
	ComputerReasonDisplayOffAwake      = "display_off_awake"
	ComputerReasonSystemSleep          = "system_sleep"
	ComputerReasonFastUserSwitch       = "fast_user_switch"
	ComputerReasonEmergencyStop        = "emergency_stop"
	ComputerReasonSessionClosed        = "session_closed"
	ComputerReasonUnknown              = "unknown"
)

// ComputerStateReasons lists every reason the wire accepts.
func ComputerStateReasons() []string {
	return []string{
		ComputerReasonReset, ComputerReasonLocalInputPreemption, ComputerReasonSuspension,
		ComputerReasonControllerChanged, ComputerReasonGeometryChanged, ComputerReasonPermissionChanged,
		ComputerReasonScreenLock, ComputerReasonScreenSaver, ComputerReasonDisplayOffAwake,
		ComputerReasonSystemSleep, ComputerReasonFastUserSwitch, ComputerReasonEmergencyStop,
		ComputerReasonSessionClosed, ComputerReasonUnknown,
	}
}

// Computer environments (computer.state params.environment).
const (
	ComputerEnvUnknown         = "unknown"
	ComputerEnvAvailable       = "available"
	ComputerEnvScreenLocked    = "screen_locked"
	ComputerEnvScreenSaver     = "screen_saver"
	ComputerEnvDisplayOffAwake = "display_off_awake"
	ComputerEnvSystemSleep     = "system_sleep"
	ComputerEnvOffConsole      = "off_console"
)

// ComputerStateEnvironments lists every environment the wire accepts.
func ComputerStateEnvironments() []string {
	return []string{
		ComputerEnvUnknown, ComputerEnvAvailable, ComputerEnvScreenLocked, ComputerEnvScreenSaver,
		ComputerEnvDisplayOffAwake, ComputerEnvSystemSleep, ComputerEnvOffConsole,
	}
}

// ComputerPermissionPosture is one macOS privacy permission posture.
type ComputerPermissionPosture string

const (
	ComputerPermissionGranted ComputerPermissionPosture = "granted"
	ComputerPermissionDenied  ComputerPermissionPosture = "denied"
	ComputerPermissionUnknown ComputerPermissionPosture = "unknown"
)

// ComputerPermissions is the passive permission preflight the App reports. A
// missing grant is never treated as granted.
type ComputerPermissions struct {
	ScreenRecording ComputerPermissionPosture
	Accessibility   ComputerPermissionPosture
	InputMonitoring ComputerPermissionPosture
}

// PermitsObservation keeps read-only capture independent from input-only TCC.
func (p ComputerPermissions) PermitsObservation() bool {
	return p.ScreenRecording == ComputerPermissionGranted
}

// PermitsInput requires every Computer permission explicitly granted.
// Unknown and denied both fail closed.
func (p ComputerPermissions) PermitsInput() bool {
	return p.ScreenRecording == ComputerPermissionGranted &&
		p.Accessibility == ComputerPermissionGranted &&
		p.InputMonitoring == ComputerPermissionGranted
}

func (p ComputerPermissions) AllGranted() bool { return p.PermitsInput() }

func (p ComputerPermissions) valid() error {
	for name, v := range map[string]ComputerPermissionPosture{
		"screen_recording": p.ScreenRecording,
		"accessibility":    p.Accessibility,
		"input_monitoring": p.InputMonitoring,
	} {
		switch v {
		case ComputerPermissionGranted, ComputerPermissionDenied, ComputerPermissionUnknown:
		default:
			return fmt.Errorf("runtime: unknown %s permission posture %q", name, v)
		}
	}
	return nil
}

// ComputerStateSession is one session snapshot in a report. It carries no
// authority: state, controller, epochs, geometry and human hold are the only
// fields, and none of them can create a domain record.
type ComputerStateSession struct {
	ComputerSessionID  string
	State              ComputerSessionState
	Controller         ControllerKind
	ControllerEpoch    int64
	GeometryGeneration int64
	HumanHold          bool
}

// ComputerStateUpdate is one validated App report to apply. It is the store's
// semantic form: the caller decodes the wire shape, the store owns the durable
// decisions. Canonical equality of two updates is derived from these fields,
// so a retransmitted report is recognised regardless of JSON key order.
type ComputerStateUpdate struct {
	ArbiterInstance string
	Sequence        int64
	Reason          string
	Environment     string
	Permissions     ComputerPermissions
	Sessions        []ComputerStateSession
	At              time.Time
}

// ComputerStateReceipt acknowledges one report. Duplicate is true when the
// report was a semantically identical retransmission of the last accepted one:
// the original JournalPos is returned and nothing was written.
type ComputerStateReceipt struct {
	ArbiterInstance string
	Sequence        int64
	JournalPos      int64
	Duplicate       bool
}

// ComputerHostState is the durable host safety read-model.
type ComputerHostState struct {
	ArbiterInstance string
	Sequence        int64
	Reason          string
	Environment     string
	Permissions     ComputerPermissions
	// Reporting is true only while an authenticated app connection's last report
	// committed. A daemon restart or a connection loss clears it.
	Reporting  bool
	JournalPos int64
	UpdatedAt  time.Time
}

// ComputerStateError is a stable, machine-readable rejection of a report. The
// daemon maps Reason onto the Host IPC error data so a peer can branch on it
// without parsing messages.
type ComputerStateError struct {
	Reason string
	Detail string
}

func (e *ComputerStateError) Error() string {
	if e.Detail == "" {
		return "runtime: computer state rejected: " + e.Reason
	}
	return "runtime: computer state rejected: " + e.Reason + ": " + e.Detail
}

// ComputerStateRejectionReason extracts the stable reason of a rejection, or
// "" when err is not a rejection.
func ComputerStateRejectionReason(err error) string {
	var csErr *ComputerStateError
	if errors.As(err, &csErr) {
		return csErr.Reason
	}
	return ""
}

func rejectState(reason, format string, args ...any) *ComputerStateError {
	return &ComputerStateError{Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// Stable rejection reasons.
const (
	RejectNotFirst           = "not_first"
	RejectResetRequired      = "reset_required"
	RejectResetInvalid       = "reset_invalid"
	RejectStaleSequence      = "stale_sequence"
	RejectSequenceGap        = "sequence_gap"
	RejectDuplicateConflict  = "duplicate_conflict"
	RejectDuplicateSession   = "duplicate_session"
	RejectUnknownSession     = "unknown_session"
	RejectSessionTerminal    = "session_terminal"
	RejectEpochRegression    = "epoch_regression"
	RejectGeometryRegression = "geometry_regression"
	RejectHostUnsafe         = "host_unsafe"
	RejectInstanceReused     = "arbiter_instance_reused"
)

// hostStateRow is one host_state row.
type hostStateRow struct {
	ArbiterInstance string
	Sequence        int64
	Reason          string
	Environment     string
	Permissions     ComputerPermissions
	Reporting       bool
	JournalPos      int64
	// PayloadCanonical is the canonical form of the last accepted report, kept so
	// a retransmission can be answered from durable state after a restart.
	PayloadCanonical string
	UpdatedAt        time.Time
}

func (t *Tx) getHostState() (hostStateRow, error) {
	var (
		row     hostStateRow
		report  int
		updated int64
	)
	err := t.tx.QueryRow(`SELECT arbiter_instance, sequence, reason, environment,
			perm_screen_recording, perm_accessibility, perm_input_monitoring, reporting,
			journal_pos, payload_canonical, updated_at
		FROM host_state WHERE id = 1`).
		Scan(&row.ArbiterInstance, &row.Sequence, &row.Reason, &row.Environment,
			&row.Permissions.ScreenRecording, &row.Permissions.Accessibility,
			&row.Permissions.InputMonitoring, &report, &row.JournalPos, &row.PayloadCanonical, &updated)
	if err != nil {
		return hostStateRow{}, fmt.Errorf("runtime: read host state: %w", err)
	}
	row.Reporting = report != 0
	row.UpdatedAt = timeFromMS(updated)
	return row, nil
}

func (t *Tx) putHostState(row hostStateRow) error {
	// Upsert on the singleton id: the migration seeds the row, and an upsert keeps
	// a write from silently affecting zero rows if it ever went missing.
	if _, err := t.tx.Exec(`INSERT INTO host_state
			(id, arbiter_instance, sequence, reason, environment,
			 perm_screen_recording, perm_accessibility, perm_input_monitoring, reporting,
			 journal_pos, payload_canonical, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			arbiter_instance = excluded.arbiter_instance,
			sequence = excluded.sequence,
			reason = excluded.reason,
			environment = excluded.environment,
			perm_screen_recording = excluded.perm_screen_recording,
			perm_accessibility = excluded.perm_accessibility,
			perm_input_monitoring = excluded.perm_input_monitoring,
			reporting = excluded.reporting,
			journal_pos = excluded.journal_pos,
			payload_canonical = excluded.payload_canonical,
			updated_at = excluded.updated_at`,
		row.ArbiterInstance, row.Sequence, row.Reason, row.Environment,
		string(row.Permissions.ScreenRecording), string(row.Permissions.Accessibility),
		string(row.Permissions.InputMonitoring), boolInt(row.Reporting), row.JournalPos,
		row.PayloadCanonical, ms(row.UpdatedAt)); err != nil {
		return fmt.Errorf("runtime: write host state: %w", err)
	}
	return nil
}

// ComputerHostState returns the durable host safety read-model.
func (s *Store) ComputerHostState() (ComputerHostState, error) {
	return s.ComputerHostStateContext(context.Background())
}

// ComputerHostStateContext is ComputerHostState with a caller-provided context.
func (s *Store) ComputerHostStateContext(ctx context.Context) (ComputerHostState, error) {
	var (
		out     ComputerHostState
		report  int
		updated int64
	)
	err := s.db.QueryRowContext(ctx, `SELECT arbiter_instance, sequence, reason, environment,
			perm_screen_recording, perm_accessibility, perm_input_monitoring, reporting,
			journal_pos, updated_at
		FROM host_state WHERE id = 1`).
		Scan(&out.ArbiterInstance, &out.Sequence, &out.Reason, &out.Environment,
			&out.Permissions.ScreenRecording, &out.Permissions.Accessibility,
			&out.Permissions.InputMonitoring, &report, &out.JournalPos, &updated)
	if err != nil {
		return ComputerHostState{}, fmt.Errorf("runtime: read host state: %w", err)
	}
	out.Reporting = report != 0
	out.UpdatedAt = timeFromMS(updated)
	return out, nil
}

// listComputerSessionIDs returns nonterminal session ids; terminal history is not scanned on every host event.
func (t *Tx) listComputerSessionIDs() ([]string, error) {
	rows, err := t.tx.Query(`SELECT id FROM computer_sessions WHERE state NOT IN ('closed', 'failed') ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list computer sessions: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("runtime: list computer sessions: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ApplyComputerState persists one App report: the host read-model, the session
// projections and the journal entries commit in one transaction, or nothing
// does.
func (s *Store) ApplyComputerState(u ComputerStateUpdate) (ComputerStateReceipt, error) {
	if err := validateComputerStateUpdate(u); err != nil {
		return ComputerStateReceipt{}, err
	}
	if u.At.IsZero() {
		return ComputerStateReceipt{}, errors.New("runtime: computer state requires a timestamp")
	}
	canonical := canonicalComputerState(u)
	var receipt ComputerStateReceipt
	err := s.Update(func(t *Tx) error {
		head, err := t.getHostState()
		if err != nil {
			return err
		}
		// Ordering: stale, duplicate and gap decisions are durable, so they hold
		// across a daemon restart and a replayed report can never overwrite newer
		// state.
		continuesInstance := head.Sequence > 0 && head.ArbiterInstance == u.ArbiterInstance
		if continuesInstance {
			if !head.Reporting {
				return rejectState(RejectInstanceReused, "arbiter instance %s lost its reporting connection", u.ArbiterInstance)
			}
			switch {
			case u.Sequence < head.Sequence:
				return rejectState(RejectStaleSequence, "sequence %d is below the durable head %d", u.Sequence, head.Sequence)
			case u.Sequence == head.Sequence:
				if head.PayloadCanonical != canonical {
					return rejectState(RejectDuplicateConflict, "sequence %d was already accepted with different state", u.Sequence)
				}
				receipt = ComputerStateReceipt{
					ArbiterInstance: u.ArbiterInstance, Sequence: u.Sequence,
					JournalPos: head.JournalPos, Duplicate: true,
				}
				return nil
			case u.Sequence > head.Sequence+1:
				return rejectState(RejectSequenceGap, "sequence %d skips the durable head %d", u.Sequence, head.Sequence)
			}
		} else if u.Sequence != 1 {
			return rejectState(RejectNotFirst, "a new arbiter instance must start at sequence 1, got %d", u.Sequence)
		}
		// An arbiter instance that has ever been accepted can never be presented
		// again: reuse would restart its sequence and epoch spaces, so the durable
		// record of every instance is the replay fence.
		if !continuesInstance && head.ArbiterInstance != "" {
			var seen int
			if err := t.tx.QueryRow(
				`SELECT COUNT(*) FROM host_instances WHERE arbiter_instance = ?`, u.ArbiterInstance,
			).Scan(&seen); err != nil {
				return fmt.Errorf("runtime: read arbiter instance: %w", err)
			}
			if seen > 0 {
				return rejectState(RejectInstanceReused,
					"arbiter instance %s was already accepted and retired", u.ArbiterInstance)
			}
		}
		reset := u.Reason == ComputerReasonReset
		if u.Sequence == 1 && !reset {
			return rejectState(RejectResetRequired, "the first report of an arbiter instance must be reason reset")
		}
		if reset {
			for _, snap := range u.Sessions {
				if snap.Controller != ControllerNone || snap.State == ComputerActive {
					return rejectState(RejectResetInvalid,
						"reset snapshot carries controller %q in state %q for %s",
						snap.Controller, snap.State, snap.ComputerSessionID)
				}
			}
		}
		// Active observation may continue while only the physical display is
		// asleep, but only after the App has produced a fresh status-validated
		// frame. Input remains restricted to an unlocked available desktop.
		observationEnvironmentSafe := u.Environment == ComputerEnvAvailable || u.Environment == ComputerEnvDisplayOffAwake
		observationUnsafe := !observationEnvironmentSafe || !u.Permissions.PermitsObservation()
		inputUnsafe := u.Environment != ComputerEnvAvailable || !u.Permissions.PermitsInput()
		for _, snap := range u.Sessions {
			if snap.State == ComputerActive && observationUnsafe {
				return rejectState(RejectHostUnsafe,
					"host is %s without Screen Recording; session %s reports active observation",
					u.Environment, snap.ComputerSessionID)
			}
			if snap.Controller != ControllerNone && inputUnsafe {
				return rejectState(RejectHostUnsafe,
					"input permissions are not all granted; session %s reports controller %q",
					snap.ComputerSessionID, snap.Controller)
			}
		}

		ids, err := t.listComputerSessionIDs()
		if err != nil {
			return err
		}
		durable := make(map[string]*ComputerSession, len(ids))
		for _, id := range ids {
			session, err := t.GetComputerSession(id)
			if err != nil {
				return err
			}
			durable[id] = session
		}

		present := make(map[string]bool, len(u.Sessions))
		for _, snap := range u.Sessions {
			if present[snap.ComputerSessionID] {
				return rejectState(RejectDuplicateSession, "session %s appears twice in one report", snap.ComputerSessionID)
			}
			present[snap.ComputerSessionID] = true
			cur, ok := durable[snap.ComputerSessionID]
			if !ok {
				cur, err = t.GetComputerSession(snap.ComputerSessionID)
				if errors.Is(err, ErrNotFound) {
					return rejectState(RejectUnknownSession, "session %s is not a durable ComputerSession", snap.ComputerSessionID)
				}
				if err != nil {
					return err
				}
			}
			// Terminal sessions are immutable through reporting: closed/failed
			// cannot resurrect into any other state.
			if cur.State == ComputerClosed || cur.State == ComputerFailed {
				if snap.State != cur.State {
					return rejectState(RejectSessionTerminal,
						"terminal session %s is %s and cannot become %s", snap.ComputerSessionID, cur.State, snap.State)
				}
				continue
			}
			// Same-instance counters never decrease, and any controller change
			// (including losing agent control) must advance the epoch so frames
			// cited to the old epoch can never be replayed. A new arbiter instance
			// rebases the counter space: a fresh App engine starts its epochs at 0.
			sameInstance := continuesInstance && cur.ArbiterInstance == u.ArbiterInstance
			if sameInstance {
				if snap.ControllerEpoch < cur.ControllerEpoch {
					return rejectState(RejectEpochRegression,
						"session %s controller epoch %d is below the durable %d",
						snap.ComputerSessionID, snap.ControllerEpoch, cur.ControllerEpoch)
				}
				if snap.GeometryGeneration < cur.GeometryGeneration {
					return rejectState(RejectGeometryRegression,
						"session %s geometry generation %d is below the durable %d",
						snap.ComputerSessionID, snap.GeometryGeneration, cur.GeometryGeneration)
				}
				safetyChanged := snap.Controller != cur.Controller.Kind || snap.State != cur.State ||
					snap.HumanHold != cur.HumanHold || snap.GeometryGeneration != cur.GeometryGeneration ||
					u.Environment != head.Environment || u.Permissions != head.Permissions ||
					u.Reason == ComputerReasonGeometryChanged
				if safetyChanged && snap.ControllerEpoch <= cur.ControllerEpoch {
					return rejectState(RejectEpochRegression,
						"session %s changed safety state without advancing epoch %d", snap.ComputerSessionID, cur.ControllerEpoch)
				}
			}

			updated := *cur
			updated.State = snap.State
			updated.Controller = Controller{Kind: snap.Controller}
			if sameInstance && snap.Controller == cur.Controller.Kind {
				// The report carries no channel or holder, so an unchanged
				// controller keeps the durable one instead of erasing it.
				updated.Controller = cur.Controller
			}
			updated.ControllerEpoch = snap.ControllerEpoch
			updated.GeometryGeneration = snap.GeometryGeneration
			updated.ArbiterInstance = u.ArbiterInstance
			// Human hold is durable and sticky across reset: a reset report can
			// never clear a hold the App may have forgotten, and a release is an
			// explicit non-reset report.
			if reset {
				updated.HumanHold = true
			} else {
				updated.HumanHold = snap.HumanHold
			}
			// Invalidation clears the durable frame and lease projection: a
			// session that is not active with agent control holds no authority,
			// an advanced epoch invalidates every frame cited to the old one, and
			// a new arbiter instance invalidates every frame it did not produce.
			if snap.State != ComputerActive || snap.Controller != ControllerAgent ||
				snap.ControllerEpoch > cur.ControllerEpoch || snap.GeometryGeneration != cur.GeometryGeneration ||
				updated.HumanHold != cur.HumanHold || reset || !sameInstance {
				clearComputerAuthority(&updated)
			}
			updated.UpdatedAt = u.At
			if err := t.PutComputerSession(updated); err != nil {
				return err
			}
			if changed := computerSessionChange(*cur, updated); changed {
				if _, err := t.AppendEvent(Event{
					Stream:    StreamComputer(updated.ID),
					At:        u.At,
					SessionID: updated.SessionID,
					Source:    SourceComputer,
					Kind:      "computer.state.updated",
					Payload:   computerSessionPayload(updated),
				}); err != nil {
					return err
				}
			}
		}

		// A durable nonterminal session the App no longer reports becomes
		// suspended with no controller. It is never closed and never deleted: the
		// daemon must not invent a terminal outcome the App did not report.
		for _, id := range ids {
			cur := durable[id]
			if present[id] || cur.State == ComputerClosed || cur.State == ComputerFailed {
				continue
			}
			updated := *cur
			updated.State = ComputerSuspended
			updated.Controller = Controller{Kind: ControllerNone}
			// The arbiter instance is deliberately left as the one that last
			// reported this session: an absent session's epoch space stays owned by
			// that instance, so a later report from a new instance rebases cleanly
			// instead of being fenced by an epoch it never set.
			updated.HumanHold = true
			clearComputerAuthority(&updated)
			updated.UpdatedAt = u.At
			changed := computerSessionChange(*cur, updated)
			if err := t.PutComputerSession(updated); err != nil {
				return err
			}
			if !changed {
				continue
			}
			if _, err := t.AppendEvent(Event{
				Stream:    StreamComputer(updated.ID),
				At:        u.At,
				SessionID: updated.SessionID,
				Source:    SourceComputer,
				Kind:      "computer.session.suspended",
				Payload:   computerSessionPayload(updated),
			}); err != nil {
				return err
			}
		}

		// Record the arbiter instance the first time it is accepted and retire the
		// one it replaced, so reuse is refused from durable state alone.
		if !continuesInstance {
			if head.ArbiterInstance != "" {
				if _, err := t.tx.Exec(`UPDATE host_instances SET retired_at = ? WHERE arbiter_instance = ?`,
					ms(u.At), head.ArbiterInstance); err != nil {
					return fmt.Errorf("runtime: retire arbiter instance: %w", err)
				}
			}
			if _, err := t.tx.Exec(`INSERT INTO host_instances (arbiter_instance, first_seen_at, retired_at)
				VALUES (?, ?, 0) ON CONFLICT(arbiter_instance) DO NOTHING`, u.ArbiterInstance, ms(u.At)); err != nil {
				return fmt.Errorf("runtime: record arbiter instance: %w", err)
			}
		}
		head.ArbiterInstance = u.ArbiterInstance
		head.Sequence = u.Sequence
		head.Reason = u.Reason
		head.Environment = u.Environment
		head.Permissions = u.Permissions
		head.Reporting = true
		head.PayloadCanonical = canonical
		head.UpdatedAt = u.At
		event, err := t.AppendEvent(Event{
			Stream: StreamHost,
			At:     u.At,
			Source: SourceComputer,
			Kind:   "computer.state.reported",
			Payload: fmt.Sprintf(
				`{"arbiter_instance":%q,"sequence":%d,"reason":%q,"environment":%q,"permissions":{"screen_recording":%q,"accessibility":%q,"input_monitoring":%q},"sessions":%d}`,
				u.ArbiterInstance, u.Sequence, u.Reason, u.Environment, u.Permissions.ScreenRecording, u.Permissions.Accessibility,
				u.Permissions.InputMonitoring, len(u.Sessions)),
		})
		if err != nil {
			return err
		}
		head.JournalPos = event.Pos
		if err := t.putHostState(head); err != nil {
			return err
		}
		receipt = ComputerStateReceipt{
			ArbiterInstance: u.ArbiterInstance, Sequence: u.Sequence, JournalPos: event.Pos,
		}
		return nil
	})
	if err != nil {
		return ComputerStateReceipt{}, err
	}
	return receipt, nil
}

// ComputerStateSuspendTrigger says why the daemon lost the reporting
// connection.
const (
	ComputerSuspendOnStartup    = "startup"
	ComputerSuspendOnDisconnect = "disconnect"
)

// SuspendComputerStateOnLoss is the fail-closed recovery for a lost reporting
// connection or a daemon restart. It marks the host unavailable and suspends
// every nonterminal ComputerSession with no controller and a human hold,
// clearing the frame and lease projection. It never invents a new arbiter
// epoch: the instance, sequence and per-session epochs are left untouched, so
// stale authority cannot be revived by the loss itself.
func (s *Store) SuspendComputerStateOnLoss(trigger string, at time.Time) (ComputerStateReceipt, error) {
	if trigger != ComputerSuspendOnStartup && trigger != ComputerSuspendOnDisconnect {
		return ComputerStateReceipt{}, fmt.Errorf("runtime: unknown computer state loss trigger %q", trigger)
	}
	if at.IsZero() {
		return ComputerStateReceipt{}, errors.New("runtime: computer state loss requires a timestamp")
	}
	kind := "computer.state.disconnected"
	if trigger == ComputerSuspendOnStartup {
		kind = "computer.state.recovered"
	}
	var receipt ComputerStateReceipt
	err := s.Update(func(t *Tx) error {
		head, err := t.getHostState()
		if err != nil {
			return err
		}
		ids, err := t.listComputerSessionIDs()
		if err != nil {
			return err
		}
		for _, id := range ids {
			cur, err := t.GetComputerSession(id)
			if err != nil {
				return err
			}
			if cur.State == ComputerClosed || cur.State == ComputerFailed {
				continue
			}
			updated := *cur
			updated.State = ComputerSuspended
			updated.Controller = Controller{Kind: ControllerNone}
			updated.HumanHold = true
			clearComputerAuthority(&updated)
			updated.UpdatedAt = at
			changed := computerSessionChange(*cur, updated)
			if err := t.PutComputerSession(updated); err != nil {
				return err
			}
			if !changed {
				continue
			}
			if _, err := t.AppendEvent(Event{
				Stream:    StreamComputer(updated.ID),
				At:        at,
				SessionID: updated.SessionID,
				Source:    SourceComputer,
				Kind:      "computer.session.suspended",
				Payload:   computerSessionPayload(updated),
			}); err != nil {
				return err
			}
		}
		// The host is unavailable until an authenticated App connection reports
		// again. Environment and permissions become unknown: a host we cannot hear
		// from has no verifiable posture, and nothing may infer authority from the
		// last thing we heard.
		head.Reporting = false
		head.Environment = ComputerEnvUnknown
		head.Permissions = ComputerPermissions{
			ScreenRecording: ComputerPermissionUnknown,
			Accessibility:   ComputerPermissionUnknown,
			InputMonitoring: ComputerPermissionUnknown,
		}
		head.UpdatedAt = at
		if head.ArbiterInstance != "" {
			if _, err := t.tx.Exec(`UPDATE host_instances SET retired_at = ? WHERE arbiter_instance = ? AND retired_at = 0`,
				ms(at), head.ArbiterInstance); err != nil {
				return err
			}
		}
		event, err := t.AppendEvent(Event{
			Stream:  StreamHost,
			At:      at,
			Source:  SourceComputer,
			Kind:    kind,
			Payload: fmt.Sprintf(`{"trigger":%q}`, trigger),
		})
		if err != nil {
			return err
		}
		head.JournalPos = event.Pos
		if err := t.putHostState(head); err != nil {
			return err
		}
		receipt = ComputerStateReceipt{
			ArbiterInstance: head.ArbiterInstance, Sequence: head.Sequence, JournalPos: event.Pos,
		}
		return nil
	})
	if err != nil {
		return ComputerStateReceipt{}, err
	}
	return receipt, nil
}

// clearComputerAuthority clears the durable frame and lease projection. It
// removes a projection, never a grant: nothing here is authority in the first
// place.
func clearComputerAuthority(c *ComputerSession) {
	// Volatile authority only: the frame, lease holder and lease expiry the
	// App's arbiter no longer honors. The capability grants (CanObserve,
	// CanInput, CanPreview) are broker-set session facts, not authority: a
	// suspension must not revoke what computer_start granted, or a resumed
	// session could never act again (found live 2026-10-04: the report after
	// open_session wiped computer.input and every act was refused).
	c.LastFrameID = ""
	c.LeaseHolder = ""
	c.LeaseExpiresAt = time.Time{}
}

// computerSessionChange reports whether two projections differ in any field a
// report can carry, so a redundant report appends no journal entry.
func computerSessionChange(before, after ComputerSession) bool {
	return before.State != after.State ||
		before.Controller != after.Controller ||
		before.ControllerEpoch != after.ControllerEpoch ||
		before.GeometryGeneration != after.GeometryGeneration ||
		before.ArbiterInstance != after.ArbiterInstance ||
		before.HumanHold != after.HumanHold ||
		before.LastFrameID != after.LastFrameID ||
		before.LeaseHolder != after.LeaseHolder ||
		!before.LeaseExpiresAt.Equal(after.LeaseExpiresAt) ||
		before.CanObserve != after.CanObserve ||
		before.CanInput != after.CanInput ||
		before.CanPreview != after.CanPreview
}

func computerSessionPayload(c ComputerSession) string {
	return fmt.Sprintf(
		`{"arbiter_instance":%q,"state":%q,"controller":%q,"controller_epoch":%d,"geometry_generation":%d,"human_hold":%t}`,
		c.ArbiterInstance, c.State, c.Controller.Kind, c.ControllerEpoch, c.GeometryGeneration, c.HumanHold)
}

// canonicalSession is the deterministic semantic form of one session snapshot.
type canonicalSession struct {
	ComputerSessionID  string `json:"computer_session_id"`
	State              string `json:"state"`
	Controller         string `json:"controller"`
	ControllerEpoch    int64  `json:"controller_epoch"`
	GeometryGeneration int64  `json:"geometry_generation"`
	HumanHold          bool   `json:"human_hold"`
}

type canonicalPermissions struct {
	ScreenRecording string `json:"screen_recording"`
	Accessibility   string `json:"accessibility"`
	InputMonitoring string `json:"input_monitoring"`
}

type canonicalComputerStatePayload struct {
	ArbiterInstance string               `json:"arbiter_instance"`
	Sequence        int64                `json:"sequence"`
	Reason          string               `json:"reason"`
	Environment     string               `json:"environment"`
	Permissions     canonicalPermissions `json:"permissions"`
	Sessions        []canonicalSession   `json:"sessions"`
}

// canonicalComputerState renders the decoded semantics of a report as
// deterministic JSON. Field order is fixed by the struct and sessions are
// ordered by id, so a retransmission that differs only in JSON key order or
// session order is recognised as the same report. The timestamp is excluded:
// it is not part of the reported state.
func canonicalComputerState(u ComputerStateUpdate) string {
	payload := canonicalComputerStatePayload{
		ArbiterInstance: u.ArbiterInstance,
		Sequence:        u.Sequence,
		Reason:          u.Reason,
		Environment:     u.Environment,
		Permissions: canonicalPermissions{
			ScreenRecording: string(u.Permissions.ScreenRecording),
			Accessibility:   string(u.Permissions.Accessibility),
			InputMonitoring: string(u.Permissions.InputMonitoring),
		},
		Sessions: make([]canonicalSession, 0, len(u.Sessions)),
	}
	for _, s := range u.Sessions {
		payload.Sessions = append(payload.Sessions, canonicalSession{
			ComputerSessionID:  s.ComputerSessionID,
			State:              string(s.State),
			Controller:         string(s.Controller),
			ControllerEpoch:    s.ControllerEpoch,
			GeometryGeneration: s.GeometryGeneration,
			HumanHold:          s.HumanHold,
		})
	}
	sort.Slice(payload.Sessions, func(i, j int) bool {
		return payload.Sessions[i].ComputerSessionID < payload.Sessions[j].ComputerSessionID
	})
	// json.Marshal cannot fail for this payload: every field is a string, an
	// int64 or a bool.
	encoded, _ := json.Marshal(payload)
	return string(encoded)
}

// validateComputerStateUpdate rejects a malformed report before any durable
// decision. The daemon validates the wire shape too; the store validates again
// so a direct caller cannot bypass the invariants.
func validateComputerStateUpdate(u ComputerStateUpdate) error {
	if u.ArbiterInstance == "" {
		return errors.New("runtime: computer state requires an arbiter instance")
	}
	if u.Sequence < 1 || u.Sequence > ComputerStateMaxCounter {
		return fmt.Errorf("runtime: computer state sequence %d is out of range", u.Sequence)
	}
	if !containsString(ComputerStateReasons(), u.Reason) {
		return fmt.Errorf("runtime: unknown computer state reason %q", u.Reason)
	}
	if !containsString(ComputerStateEnvironments(), u.Environment) {
		return fmt.Errorf("runtime: unknown computer environment %q", u.Environment)
	}
	if err := u.Permissions.valid(); err != nil {
		return err
	}
	if len(u.Sessions) > ComputerStateMaxSessions {
		return fmt.Errorf("runtime: computer state carries %d sessions, the bound is %d",
			len(u.Sessions), ComputerStateMaxSessions)
	}
	holders := 0
	for _, s := range u.Sessions {
		if err := checkID(s.ComputerSessionID, idComputerSession); err != nil {
			return err
		}
		switch s.State {
		case ComputerStarting, ComputerActive, ComputerSuspended, ComputerClosed, ComputerFailed:
		default:
			return fmt.Errorf("runtime: unknown computer session state %q", s.State)
		}
		switch s.Controller {
		case ControllerNone, ControllerAgent, ControllerHuman:
		default:
			return fmt.Errorf("runtime: unknown controller kind %q", s.Controller)
		}
		if s.Controller != ControllerNone {
			if s.State != ComputerActive || (s.Controller == ControllerAgent && s.HumanHold) {
				return rejectState("invalid_controller_state", "session %s has controller %s in state %s with hold %t",
					s.ComputerSessionID, s.Controller, s.State, s.HumanHold)
			}
			holders++
			if holders > 1 {
				return rejectState("multiple_controllers", "one input holder per host is required")
			}
		}
		if s.ControllerEpoch < 0 || s.ControllerEpoch > ComputerStateMaxCounter {
			return fmt.Errorf("runtime: session %s controller epoch %d is out of range", s.ComputerSessionID, s.ControllerEpoch)
		}
		if s.GeometryGeneration < 0 || s.GeometryGeneration > ComputerStateMaxCounter {
			return fmt.Errorf("runtime: session %s geometry generation %d is out of range", s.ComputerSessionID, s.GeometryGeneration)
		}
	}
	return nil
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

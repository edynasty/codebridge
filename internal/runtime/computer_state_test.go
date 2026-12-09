package runtime

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	storev1 "github.com/edynasty/codebridge/schema/store/v1"
)

const (
	arbiterA = "11111111-1111-4111-8111-111111111111"
	arbiterB = "22222222-2222-4222-8222-222222222222"
)

// seedComputerSession creates one ComputerSession in the durable store. Tests
// seed it directly because reporting must never create a session.
func seedComputerSession(t *testing.T, s *Store, id string, mutate func(*ComputerSession)) {
	t.Helper()
	mustWrite(t, s, func(tx *Tx) error {
		c := ComputerSession{
			ID: id, SessionID: "ses_t", Target: "display:1", State: ComputerStarting,
			Controller: Controller{Kind: ControllerNone}, ArbiterInstance: arbiterA,
			CreatedAt: testNow, UpdatedAt: testNow,
		}
		if mutate != nil {
			mutate(&c)
		}
		return tx.PutComputerSession(c)
	})
}

// projectFrameAndLease simulates the projection a completed observe/lease
// acquisition would leave behind. computer.observe is not implemented in this
// checkpoint, so a test writes it directly to prove the loss path clears it.
func projectFrameAndLease(t *testing.T, s *Store, id string) {
	t.Helper()
	mustWrite(t, s, func(tx *Tx) error {
		c, err := tx.GetComputerSession(id)
		if err != nil {
			return err
		}
		c.LastFrameID = "frame-7"
		c.LeaseHolder = "run_1"
		c.LeaseExpiresAt = testNow
		c.CanInput = true
		c.CanObserve = true
		return tx.PutComputerSession(*c)
	})
}

func grantedPermissions() ComputerPermissions {
	return ComputerPermissions{
		ScreenRecording: ComputerPermissionGranted,
		Accessibility:   ComputerPermissionGranted,
		InputMonitoring: ComputerPermissionGranted,
	}
}

// report builds an otherwise-valid report; tests override what they exercise.
func report(instance string, sequence int64, reason string, sessions ...ComputerStateSession) ComputerStateUpdate {
	return ComputerStateUpdate{
		ArbiterInstance: instance,
		Sequence:        sequence,
		Reason:          reason,
		Environment:     ComputerEnvAvailable,
		Permissions:     grantedPermissions(),
		Sessions:        sessions,
		At:              testNow,
	}
}

func snap(id string, state ComputerSessionState, controller ControllerKind, epoch, geometry int64, hold bool) ComputerStateSession {
	return ComputerStateSession{
		ComputerSessionID: id, State: state, Controller: controller,
		ControllerEpoch: epoch, GeometryGeneration: geometry, HumanHold: hold,
	}
}

func mustApply(t *testing.T, s *Store, u ComputerStateUpdate) ComputerStateReceipt {
	t.Helper()
	receipt, err := s.ApplyComputerState(u)
	if err != nil {
		t.Fatalf("ApplyComputerState(%d/%s): %v", u.Sequence, u.Reason, err)
	}
	return receipt
}

func rejectionReason(t *testing.T, err error) string {
	t.Helper()
	reason := ComputerStateRejectionReason(err)
	if reason == "" {
		t.Fatalf("want a stable rejection reason, got %v", err)
	}
	return reason
}

func journalCount(t *testing.T, s *Store, stream string) int {
	t.Helper()
	events, err := s.EventsForStream(stream, 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream(%s): %v", stream, err)
	}
	return len(events)
}

func mustGetComputerSession(t *testing.T, s *Store, id string) *ComputerSession {
	t.Helper()
	session, err := s.GetComputerSession(id)
	if err != nil {
		t.Fatalf("GetComputerSession(%s): %v", id, err)
	}
	return session
}

// writeV1Store creates the database an older v1 binary would have left behind:
// the v1 DDL, a v1 ledger row and one project row.
func writeV1Store(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("open v1 store: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(storev1.SQL()); err != nil {
		t.Fatalf("apply v1 schema: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("create v1 ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version (version, applied_at) VALUES (1, 0)`); err != nil {
		t.Fatalf("write v1 ledger: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO projects (id, name, created_at, updated_at) VALUES ('prj_v1', 'kept', 1, 1)`); err != nil {
		t.Fatalf("write v1 row: %v", err)
	}
}

func TestComputerStateSchemaV2MigratesV1StoreForward(t *testing.T) {
	s := openTemp(t)

	version, err := s.readVersion()
	if err != nil {
		t.Fatalf("readVersion: %v", err)
	}
	if version != SchemaVersion {
		t.Fatalf("schema version: want %d, got %d", SchemaVersion, version)
	}
	// The singleton host row is seeded by the migration, so the read-model is
	// always present and reporting starts false.
	state, err := s.ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Reporting || state.Sequence != 0 || state.Environment != ComputerEnvUnknown {
		t.Fatalf("fresh host state = %+v", state)
	}
	if state.Permissions.ScreenRecording != ComputerPermissionUnknown ||
		state.Permissions.Accessibility != ComputerPermissionUnknown ||
		state.Permissions.InputMonitoring != ComputerPermissionUnknown {
		t.Fatalf("fresh permissions = %+v, want unknown", state.Permissions)
	}

	// A store written by a v1 binary migrates forward with a backup and keeps
	// its v1 data.
	v1Path := filepath.Join(t.TempDir(), "runtime-v1.db")
	writeV1Store(t, v1Path)
	migrated := openAt(t, v1Path)
	version, err = migrated.readVersion()
	if err != nil {
		t.Fatalf("readVersion after migration: %v", err)
	}
	if version != SchemaVersion {
		t.Fatalf("migrated version: want %d, got %d", SchemaVersion, version)
	}
	if backups := backupsOf(v1Path); len(backups) != 1 {
		t.Fatalf("v1 -> v2 migration backups: want 1, got %v", backups)
	}
	project, err := migrated.GetProject("prj_v1")
	if err != nil {
		t.Fatalf("v1 row lost by the migration: %v", err)
	}
	if project.Name != "kept" {
		t.Fatalf("v1 row changed: %+v", project)
	}
	if _, err := migrated.ComputerHostState(); err != nil {
		t.Fatalf("migrated store host state: %v", err)
	}
}

func TestApplyComputerStateCommitsProjectionAndJournalAtomically(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	receipt := mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)))
	if receipt.Duplicate {
		t.Fatal("first report must not be a duplicate")
	}
	if receipt.ArbiterInstance != arbiterA || receipt.Sequence != 1 || receipt.JournalPos < 1 {
		t.Fatalf("receipt = %+v", receipt)
	}
	state, err := s.ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if !state.Reporting || state.Sequence != 1 || state.ArbiterInstance != arbiterA {
		t.Fatalf("host state = %+v", state)
	}
	if state.Environment != ComputerEnvAvailable || !state.Permissions.AllGranted() {
		t.Fatalf("host posture = %+v", state)
	}
	if state.JournalPos != receipt.JournalPos {
		t.Fatalf("host journal pos %d, receipt %d", state.JournalPos, receipt.JournalPos)
	}
	events, err := s.EventsForStream(StreamHost, 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 1 || events[0].Kind != "computer.state.reported" {
		t.Fatalf("host events = %+v", events)
	}
	if events[0].Pos != receipt.JournalPos {
		t.Fatalf("receipt journal pos %d, host event pos %d", receipt.JournalPos, events[0].Pos)
	}
	// The session projection commits in the same transaction, and the first
	// reset conservatively holds the surviving session.
	session := mustGetComputerSession(t, s, "cmp_a")
	if !session.HumanHold || session.State != ComputerStarting {
		t.Fatalf("session projection = %+v", session)
	}
}

func TestComputerStateReplayCannotOverwrite(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)))
	second := mustApply(t, s, report(arbiterA, 2, ComputerReasonSuspension,
		snap("cmp_a", ComputerSuspended, ControllerNone, 1, 1, true)))
	eventsBefore := journalCount(t, s, StreamHost)

	// A semantically identical retransmission returns the original ACK and
	// appends nothing.
	dup, err := s.ApplyComputerState(report(arbiterA, 2, ComputerReasonSuspension,
		snap("cmp_a", ComputerSuspended, ControllerNone, 1, 1, true)))
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	if !dup.Duplicate || dup.JournalPos != second.JournalPos {
		t.Fatalf("duplicate receipt = %+v, want journal pos %d", dup, second.JournalPos)
	}
	if got := journalCount(t, s, StreamHost); got != eventsBefore {
		t.Fatalf("duplicate appended journal entries: %d -> %d", eventsBefore, got)
	}

	// The same sequence with different state is refused.
	changed := report(arbiterA, 2, ComputerReasonSuspension,
		snap("cmp_a", ComputerStarting, ControllerNone, 1, 1, true))
	changed.Environment = ComputerEnvOffConsole
	if _, err := s.ApplyComputerState(changed); err == nil {
		t.Fatal("a changed payload at the same sequence was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectDuplicateConflict {
		t.Fatalf("reason = %q, want %q", reason, RejectDuplicateConflict)
	}

	// Older sequences are refused, and the durable state is untouched.
	if _, err := s.ApplyComputerState(report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false))); err == nil {
		t.Fatal("a stale sequence was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectStaleSequence {
		t.Fatalf("reason = %q, want %q", reason, RejectStaleSequence)
	}
	if _, err := s.ApplyComputerState(report(arbiterA, 4, ComputerReasonSuspension,
		snap("cmp_a", ComputerSuspended, ControllerNone, 1, 1, true))); err == nil {
		t.Fatal("a sequence gap was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectSequenceGap {
		t.Fatalf("reason = %q, want %q", reason, RejectSequenceGap)
	}
	state, err := s.ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Sequence != 2 {
		t.Fatalf("sequence after refusals: want 2, got %d", state.Sequence)
	}
}

func TestComputerStateCannotCreateSessions(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	// An unknown id cannot create a domain record, and the whole report is
	// refused so no partial snapshot is ever projected.
	_, err := s.ApplyComputerState(report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false),
		snap("cmp_ghost", ComputerStarting, ControllerNone, 0, 0, false)))
	if err == nil {
		t.Fatal("a report naming an unknown session was accepted")
	}
	if reason := rejectionReason(t, err); reason != RejectUnknownSession {
		t.Fatalf("reason = %q, want %q", reason, RejectUnknownSession)
	}
	if _, err := s.GetComputerSession("cmp_ghost"); err == nil {
		t.Fatal("reporting created a ComputerSession")
	}
	// Rollback: the valid session in the same report was not projected either,
	// and the host read-model and journal are untouched.
	session := mustGetComputerSession(t, s, "cmp_a")
	if session.HumanHold || session.State != ComputerStarting {
		t.Fatalf("session was partially projected: %+v", session)
	}
	state, err := s.ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Reporting || state.Sequence != 0 {
		t.Fatalf("host state was partially projected: %+v", state)
	}
	if got := journalCount(t, s, StreamHost); got != 0 {
		t.Fatalf("refused report appended %d host events", got)
	}
	// The refused sequence did not consume the gate: the same sequence can be
	// reported correctly afterwards.
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)))
}

func TestComputerStateTerminalSessionCannotResurrect(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_closed", func(c *ComputerSession) {
		c.State = ComputerClosed
	})

	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_closed", ComputerClosed, ControllerNone, 0, 0, false)))
	_, err := s.ApplyComputerState(report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_closed", ComputerActive, ControllerAgent, 1, 0, false)))
	if err == nil {
		t.Fatal("a closed session resurrected")
	}
	if reason := rejectionReason(t, err); reason != RejectSessionTerminal {
		t.Fatalf("reason = %q, want %q", reason, RejectSessionTerminal)
	}
	session := mustGetComputerSession(t, s, "cmp_closed")
	if session.State != ComputerClosed || session.Controller.Kind != ControllerNone {
		t.Fatalf("terminal session changed: %+v", session)
	}
}

func TestComputerStateFencesEpochAndGeometry(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, true)))
	mustApply(t, s, report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 3, 2, false)))
	if err := s.Update(func(tx *Tx) error {
		c, err := tx.GetComputerSession("cmp_a")
		if err != nil {
			return err
		}
		c.LastFrameID, c.CanInput, c.LeaseHolder, c.LeaseExpiresAt = "frame-1", true, "run_1", testNow
		return tx.PutComputerSession(*c)
	}); err != nil {
		t.Fatal(err)
	}

	// Losing agent control is a safety-relevant change: the epoch must advance.
	_, err := s.ApplyComputerState(report(arbiterA, 3, ComputerReasonLocalInputPreemption,
		snap("cmp_a", ComputerSuspended, ControllerNone, 3, 2, false)))
	if err == nil {
		t.Fatal("losing agent control without advancing the epoch was accepted")
	}
	if reason := rejectionReason(t, err); reason != RejectEpochRegression {
		t.Fatalf("reason = %q, want %q", reason, RejectEpochRegression)
	}
	// Advancing the epoch is accepted, and the invalidation clears the frame and
	// lease projection.
	mustApply(t, s, report(arbiterA, 3, ComputerReasonLocalInputPreemption,
		snap("cmp_a", ComputerSuspended, ControllerNone, 4, 2, false)))
	session := mustGetComputerSession(t, s, "cmp_a")
	if session.ControllerEpoch != 4 || session.State != ComputerSuspended || session.Controller.Kind != ControllerNone {
		t.Fatalf("session after preemption: %+v", session)
	}
	if session.LastFrameID != "" || session.LeaseHolder != "" || !session.LeaseExpiresAt.IsZero() {
		t.Fatalf("frame/lease projection was not invalidated: %+v", session)
	}
	// Re-acquiring control requires a fresh epoch too.
	_, err = s.ApplyComputerState(report(arbiterA, 4, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 4, 2, false)))
	if err == nil {
		t.Fatal("a controller change without advancing the epoch was accepted")
	}
	if reason := rejectionReason(t, err); reason != RejectEpochRegression {
		t.Fatalf("reason = %q, want %q", reason, RejectEpochRegression)
	}
	mustApply(t, s, report(arbiterA, 4, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 5, 2, false)))
	// Counters never decrease within one instance.
	_, err = s.ApplyComputerState(report(arbiterA, 5, ComputerReasonGeometryChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 5, 1, false)))
	if err == nil {
		t.Fatal("a geometry regression was accepted")
	}
	if reason := rejectionReason(t, err); reason != RejectGeometryRegression {
		t.Fatalf("reason = %q, want %q", reason, RejectGeometryRegression)
	}
	mustApply(t, s, report(arbiterA, 5, ComputerReasonGeometryChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 6, 3, false)))
	// A new arbiter instance rebases the counter space: a fresh engine starts
	// its epochs at zero.
	mustApply(t, s, report(arbiterB, 1, ComputerReasonReset,
		snap("cmp_a", ComputerSuspended, ControllerNone, 0, 0, false)))
	session = mustGetComputerSession(t, s, "cmp_a")
	if session.ArbiterInstance != arbiterB || session.ControllerEpoch != 0 || session.GeometryGeneration != 0 {
		t.Fatalf("session after a new instance: %+v", session)
	}
}

func TestComputerStateHumanHoldIsStickyAcrossReset(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	// The first reset forces a hold even when the snapshot says false.
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)))
	if !mustGetComputerSession(t, s, "cmp_a").HumanHold {
		t.Fatal("the first reset did not hold the surviving session")
	}
	// Only an explicit non-reset release clears it.
	mustApply(t, s, report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerStarting, ControllerNone, 1, 0, false)))
	if mustGetComputerSession(t, s, "cmp_a").HumanHold {
		t.Fatal("an explicit non-reset report must be able to release the hold")
	}
	// A later reset (new engine) re-holds it and cannot be talked out of it.
	mustApply(t, s, report(arbiterB, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)))
	if !mustGetComputerSession(t, s, "cmp_a").HumanHold {
		t.Fatal("a reset must not clear or overwrite human hold")
	}
}

func TestComputerStateAbsentSessionIsSuspendedNotClosed(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_present", nil)
	seedComputerSession(t, s, "cmp_absent", func(c *ComputerSession) {
		c.State = ComputerActive
		c.Controller = Controller{Kind: ControllerHuman, Holder: "user", Channel: ChannelLocal}
		c.ControllerEpoch = 2
		c.GeometryGeneration = 1
		c.LastFrameID = "frame-9"
		c.LeaseHolder = "user"
		c.LeaseExpiresAt = testNow
		c.CanPreview = true
	})

	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_present", ComputerStarting, ControllerNone, 0, 0, false)))
	absent := mustGetComputerSession(t, s, "cmp_absent")
	if absent.State != ComputerSuspended || absent.Controller.Kind != ControllerNone {
		t.Fatalf("absent session = %+v, want suspended/none", absent)
	}
	if absent.ControllerEpoch != 2 || absent.GeometryGeneration != 1 {
		t.Fatalf("suspension invented an epoch: %+v", absent)
	}
	if absent.LastFrameID != "" || absent.LeaseHolder != "" {
		t.Fatalf("suspension did not clear the projection: %+v", absent)
	}
	if !absent.HumanHold {
		t.Fatal("a reset must hold an absent nonterminal session")
	}
	events, err := s.EventsForStream(StreamComputer("cmp_absent"), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 1 || events[0].Kind != "computer.session.suspended" {
		t.Fatalf("absent session events = %+v", events)
	}
}

func TestComputerStateRejectsUnsafeHostPosture(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)))

	locked := report(arbiterA, 2, ComputerReasonScreenLock,
		snap("cmp_a", ComputerActive, ControllerNone, 0, 0, false))
	locked.Environment = ComputerEnvScreenLocked
	if _, err := s.ApplyComputerState(locked); err == nil {
		t.Fatal("an active session on a locked host was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectHostUnsafe {
		t.Fatalf("reason = %q, want %q", reason, RejectHostUnsafe)
	}

	observeOnly := report(arbiterA, 2, ComputerReasonPermissionChanged,
		snap("cmp_a", ComputerActive, ControllerNone, 1, 0, false))
	observeOnly.Permissions.Accessibility = ComputerPermissionDenied
	observeOnly.Permissions.InputMonitoring = ComputerPermissionDenied
	mustApply(t, s, observeOnly)

	displayOffObserve := report(arbiterA, 3, ComputerReasonDisplayOffAwake,
		snap("cmp_a", ComputerActive, ControllerNone, 2, 0, false))
	displayOffObserve.Environment = ComputerEnvDisplayOffAwake
	displayOffObserve.Permissions.Accessibility = ComputerPermissionDenied
	displayOffObserve.Permissions.InputMonitoring = ComputerPermissionDenied
	mustApply(t, s, displayOffObserve)

	displayOffInput := report(arbiterA, 4, ComputerReasonDisplayOffAwake,
		snap("cmp_a", ComputerActive, ControllerAgent, 3, 0, false))
	displayOffInput.Environment = ComputerEnvDisplayOffAwake
	if _, err := s.ApplyComputerState(displayOffInput); err == nil {
		t.Fatal("display-off input control was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectHostUnsafe {
		t.Fatalf("reason = %q, want %q", reason, RejectHostUnsafe)
	}

	revoked := report(arbiterA, 4, ComputerReasonPermissionChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 3, 0, false))
	revoked.Permissions.InputMonitoring = ComputerPermissionDenied
	if _, err := s.ApplyComputerState(revoked); err == nil {
		t.Fatal("agent control without every input permission granted was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectHostUnsafe {
		t.Fatalf("reason = %q, want %q", reason, RejectHostUnsafe)
	}
	// Unknown input permission postures fail closed for control too.
	unknown := report(arbiterA, 4, ComputerReasonPermissionChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 3, 0, false))
	unknown.Permissions.Accessibility = ComputerPermissionUnknown
	if _, err := s.ApplyComputerState(unknown); err == nil {
		t.Fatal("an unknown input permission posture was treated as granted")
	}
	// The host is safe again once the posture is available and granted.
	mustApply(t, s, report(arbiterA, 4, ComputerReasonPermissionChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 3, 0, false)))
}

func TestComputerStateResetSnapshotMustBeIdle(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	if _, err := s.ApplyComputerState(report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerActive, ControllerNone, 0, 0, false))); err == nil {
		t.Fatal("a reset with an active session was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectResetInvalid {
		t.Fatalf("reason = %q, want %q", reason, RejectResetInvalid)
	}
	if _, err := s.ApplyComputerState(report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerActive, ControllerAgent, 1, 0, false))); err == nil {
		t.Fatal("a reset with agent control was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectResetInvalid {
		t.Fatalf("reason = %q, want %q", reason, RejectResetInvalid)
	}
	// The first report of an instance must be a reset.
	if _, err := s.ApplyComputerState(report(arbiterA, 1, ComputerReasonSuspension,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false))); err == nil {
		t.Fatal("a first report that is not a reset was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectResetRequired {
		t.Fatalf("reason = %q, want %q", reason, RejectResetRequired)
	}
	// A new instance must begin at sequence 1.
	if _, err := s.ApplyComputerState(report(arbiterB, 2, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false))); err == nil {
		t.Fatal("a new instance starting above sequence 1 was accepted")
	} else if reason := rejectionReason(t, err); reason != RejectNotFirst {
		t.Fatalf("reason = %q, want %q", reason, RejectNotFirst)
	}
}

func TestSuspendComputerStateOnLossSuspendsAndHolds(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_live", nil)
	seedComputerSession(t, s, "cmp_start", nil)
	seedComputerSession(t, s, "cmp_done", func(c *ComputerSession) {
		c.State = ComputerFailed
	})

	// Build the live projection through reports: a reset, then agent control.
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_live", ComputerSuspended, ControllerNone, 0, 0, false),
		snap("cmp_start", ComputerStarting, ControllerNone, 0, 0, false)))
	mustApply(t, s, report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_live", ComputerActive, ControllerAgent, 1, 1, false)))
	projectFrameAndLease(t, s, "cmp_live")

	receipt, err := s.SuspendComputerStateOnLoss(ComputerSuspendOnStartup, testNow)
	if err != nil {
		t.Fatalf("SuspendComputerStateOnLoss: %v", err)
	}
	// The loss preserves the arbiter instance and sequence: it never invents a
	// new arbiter epoch.
	if receipt.ArbiterInstance != arbiterA || receipt.Sequence != 2 {
		t.Fatalf("loss receipt changed the arbiter head: %+v", receipt)
	}
	state, err := s.ComputerHostState()
	if err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	}
	if state.Reporting {
		t.Fatal("loss did not mark the host unavailable")
	}
	if state.Environment != ComputerEnvUnknown || state.Permissions.AllGranted() {
		t.Fatalf("loss did not fail the posture closed: %+v", state)
	}
	if state.ArbiterInstance != arbiterA || state.Sequence != 2 {
		t.Fatalf("loss changed the durable head: %+v", state)
	}
	live := mustGetComputerSession(t, s, "cmp_live")
	if live.State != ComputerSuspended || live.Controller.Kind != ControllerNone || !live.HumanHold {
		t.Fatalf("live session after loss = %+v", live)
	}
	if live.ControllerEpoch != 1 || live.GeometryGeneration != 1 {
		t.Fatalf("loss invented a new epoch: %+v", live)
	}
	if live.LastFrameID != "" || live.LeaseHolder != "" || !live.LeaseExpiresAt.IsZero() {
		t.Fatalf("loss did not clear the frame/lease projection: %+v", live)
	}
	if done := mustGetComputerSession(t, s, "cmp_done"); done.State != ComputerFailed {
		t.Fatalf("loss touched a terminal session: %+v", done)
	}
	events, err := s.EventsForStream(StreamHost, 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 3 || events[2].Kind != "computer.state.recovered" {
		t.Fatalf("host events after loss = %+v", events)
	}
	before := journalCount(t, s, StreamComputer("cmp_live"))
	// A second loss is idempotent for sessions but still records the event.
	if _, err := s.SuspendComputerStateOnLoss(ComputerSuspendOnDisconnect, testNow); err != nil {
		t.Fatalf("second loss: %v", err)
	}
	if got := journalCount(t, s, StreamComputer("cmp_live")); got != before {
		t.Fatalf("redundant loss appended %d session events", got)
	}
	events, err = s.EventsForStream(StreamHost, 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 4 || events[3].Kind != "computer.state.disconnected" {
		t.Fatalf("host events after disconnect = %+v", events)
	}
	// An unknown trigger is refused.
	if _, err := s.SuspendComputerStateOnLoss("panic", testNow); err == nil {
		t.Fatal("an unknown loss trigger was accepted")
	}
}

func TestApplyComputerStateRejectsMalformedReports(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)

	cases := map[string]ComputerStateUpdate{
		"no instance": report("", 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)),
		"zero sequence": report(arbiterA, 0, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)),
		"unknown reason": report(arbiterA, 1, "made_up",
			snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)),
		"unknown environment": func() ComputerStateUpdate {
			u := report(arbiterA, 1, ComputerReasonReset,
				snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false))
			u.Environment = "orbiting"
			return u
		}(),
		"unknown permission": func() ComputerStateUpdate {
			u := report(arbiterA, 1, ComputerReasonReset,
				snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false))
			u.Permissions.Accessibility = "maybe"
			return u
		}(),
		"unknown state": report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", "sleeping", ControllerNone, 0, 0, false)),
		"unknown controller": report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, "robot", 0, 0, false)),
		"negative epoch": report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, -1, 0, false)),
		"epoch above the safe integer bound": report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, ComputerStateMaxCounter+1, 0, false)),
		"geometry above the safe integer bound": report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, 0, ComputerStateMaxCounter+1, false)),
		"bad session id": report(arbiterA, 1, ComputerReasonReset,
			snap("ses_wrong", ComputerStarting, ControllerNone, 0, 0, false)),
		"duplicate session": report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false),
			snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false)),
		"too many sessions": func() ComputerStateUpdate {
			u := report(arbiterA, 1, ComputerReasonReset)
			for range ComputerStateMaxSessions + 1 {
				u.Sessions = append(u.Sessions, snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false))
			}
			return u
		}(),
	}
	for name, update := range cases {
		if _, err := s.ApplyComputerState(update); err == nil {
			t.Fatalf("%s: malformed report was accepted", name)
		}
	}
	if state, err := s.ComputerHostState(); err != nil {
		t.Fatalf("ComputerHostState: %v", err)
	} else if state.Sequence != 0 || state.Reporting {
		t.Fatalf("a malformed report advanced the durable head: %+v", state)
	}
	if got := journalCount(t, s, StreamHost); got != 0 {
		t.Fatalf("a malformed report appended %d host events", got)
	}
}

func TestComputerStateReplayIgnoresSessionOrderAndTimestamp(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)
	seedComputerSession(t, s, "cmp_b", nil)
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false),
		snap("cmp_b", ComputerStarting, ControllerNone, 0, 0, false)))
	a := report(arbiterA, 2, ComputerReasonSuspension,
		snap("cmp_a", ComputerSuspended, ControllerNone, 1, 1, true),
		snap("cmp_b", ComputerSuspended, ControllerNone, 1, 1, true))
	first := mustApply(t, s, a)
	b := report(arbiterA, 2, ComputerReasonSuspension, a.Sessions[1], a.Sessions[0])
	b.At = testNow.Add(time.Hour)
	replay := mustApply(t, s, b)
	if !replay.Duplicate || replay.JournalPos != first.JournalPos {
		t.Fatalf("reordered retry was not deduplicated: first=%+v replay=%+v", first, replay)
	}
	if got := journalCount(t, s, StreamHost); got != 2 {
		t.Fatalf("replay wrote an event: count=%d", got)
	}
	b.Sessions = b.Sessions[:1]
	if _, err := s.ApplyComputerState(b); rejectionReason(t, err) != RejectDuplicateConflict {
		t.Fatalf("changed retry accepted: %v", err)
	}
}

func TestRetiredArbiterCannotReconnectAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	s := openAt(t, path)
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset))
	if _, err := s.SuspendComputerStateOnLoss(ComputerSuspendOnDisconnect, testNow); err != nil {
		t.Fatal(err)
	}
	for _, sequence := range []int64{1, 2} {
		if _, err := s.ApplyComputerState(report(arbiterA, sequence, ComputerReasonReset)); rejectionReason(t, err) != RejectInstanceReused {
			t.Fatalf("retired instance was reused: %v", err)
		}
	}
	mustApply(t, s, report(arbiterB, 1, ComputerReasonReset))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openAt(t, path)
	if _, err := reopened.SuspendComputerStateOnLoss(ComputerSuspendOnStartup, testNow); err != nil {
		t.Fatal(err)
	}
	for _, instance := range []string{arbiterA, arbiterB} {
		if _, err := reopened.ApplyComputerState(report(instance, 1, ComputerReasonReset)); rejectionReason(t, err) != RejectInstanceReused {
			t.Fatalf("restart accepted retired %s: %v", instance, err)
		}
	}
	host, err := reopened.ComputerHostState()
	if err != nil {
		t.Fatal(err)
	}
	if host.Reporting || host.ArbiterInstance != arbiterB || host.Sequence != 1 {
		t.Fatalf("reuse rewrote durable head: %+v", host)
	}
}

func TestGeometryTransitionRequiresEpochAndClearsAuthority(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, true)))
	mustApply(t, s, report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 1, 0, false)))
	projectFrameAndLease(t, s, "cmp_a")
	update := report(arbiterA, 3, ComputerReasonGeometryChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 1, 1, false))
	if _, err := s.ApplyComputerState(update); rejectionReason(t, err) != RejectEpochRegression {
		t.Fatalf("geometry changed without epoch: %v", err)
	}
	update.Sessions[0].ControllerEpoch = 2
	mustApply(t, s, update)
	c := mustGetComputerSession(t, s, "cmp_a")
	if c.LastFrameID != "" || c.LeaseHolder != "" || !c.LeaseExpiresAt.IsZero() {
		t.Fatalf("geometry retained stale frame/lease: %+v", c)
	}
	if c.ControllerEpoch != 2 || c.GeometryGeneration != 1 {
		t.Fatalf("stamp = %+v", c)
	}
}

func TestComputerStateRejectsIncoherentOrConcurrentControllers(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedComputerSession(t, s, "cmp_a", nil)
	seedComputerSession(t, s, "cmp_b", nil)
	mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, true),
		snap("cmp_b", ComputerStarting, ControllerNone, 0, 0, true)))
	for _, snapshot := range []ComputerStateSession{
		snap("cmp_a", ComputerSuspended, ControllerAgent, 1, 0, false),
		snap("cmp_a", ComputerActive, ControllerAgent, 1, 0, true),
		snap("cmp_a", ComputerClosed, ControllerHuman, 1, 0, true),
	} {
		if _, err := s.ApplyComputerState(report(arbiterA, 2, ComputerReasonControllerChanged, snapshot)); rejectionReason(t, err) != "invalid_controller_state" {
			t.Fatalf("incoherent controller accepted: %v", err)
		}
	}
	if _, err := s.ApplyComputerState(report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 1, 0, false),
		snap("cmp_b", ComputerActive, ControllerHuman, 1, 0, true))); rejectionReason(t, err) != "multiple_controllers" {
		t.Fatalf("concurrent controllers accepted: %v", err)
	}
	mustApply(t, s, report(arbiterA, 2, ComputerReasonControllerChanged,
		snap("cmp_a", ComputerActive, ControllerAgent, 1, 0, false),
		snap("cmp_b", ComputerSuspended, ControllerNone, 1, 0, true)))
}

func TestHumanHoldReleaseAndStateChangeRequireFreshEpoch(t *testing.T) {
	for _, change := range []ComputerStateSession{
		snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, false),
		snap("cmp_a", ComputerActive, ControllerNone, 0, 0, true),
	} {
		s := openTemp(t)
		seedGraph(t, s)
		seedComputerSession(t, s, "cmp_a", nil)
		mustApply(t, s, report(arbiterA, 1, ComputerReasonReset,
			snap("cmp_a", ComputerStarting, ControllerNone, 0, 0, true)))
		if _, err := s.ApplyComputerState(report(arbiterA, 2, ComputerReasonControllerChanged, change)); rejectionReason(t, err) != RejectEpochRegression {
			t.Fatalf("unsafe unchanged epoch accepted: %v", err)
		}
	}
}

package runtime

import (
	"errors"
	"testing"
	"time"
)

func TestCreateComputerSessionPersistsAndJournals(t *testing.T) {
	s := openTemp(t)
	if err := s.Update(func(t *Tx) error {
		return t.PutSession(Session{ID: "ses_b1", CallerClass: CallerLocalMCP, Status: SessionOpen})
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	created, err := s.CreateComputerSession(ComputerSessionSpec{
		ID:           "cmp_b1",
		SessionID:    "ses_b1",
		Target:       "display:main",
		CanObserve:   true,
		CanInput:     true,
		GrantedVerbs: []Verb{VerbComputerObserve, VerbComputerInput},
		AppSelectors: []string{"*"},
		LeaseHolder:  "caller:local_mcp",
		LeaseExpires: time.Now().Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.State != ComputerStarting || created.Controller.Kind != ControllerNone || created.HumanHold {
		t.Fatalf("created: %+v", created)
	}
	got, err := s.GetComputerSession("cmp_b1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Target != "display:main" || !got.CanInput || len(got.GrantedVerbs) != 2 {
		t.Fatalf("round-trip: %+v", got)
	}
	events, err := s.EventsForStream(StreamComputer("cmp_b1"), 0, 10)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if len(events) != 1 || events[0].Kind != "computer.session.opened" {
		t.Fatalf("journal: %+v", events)
	}
	// duplicate creation is refused
	_, err = s.CreateComputerSession(ComputerSessionSpec{ID: "cmp_b1", SessionID: "ses_b1", Target: "display:main"})
	if !errors.Is(err, ErrComputerSessionExists) {
		t.Fatalf("duplicate: %v", err)
	}
}

func TestCloseComputerSessionTerminalAndSticky(t *testing.T) {
	s := openTemp(t)
	if err := s.Update(func(t *Tx) error {
		return t.PutSession(Session{ID: "ses_b2", CallerClass: CallerLocalMCP, Status: SessionOpen})
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if _, err := s.CreateComputerSession(ComputerSessionSpec{ID: "cmp_b2", SessionID: "ses_b2", Target: "display:main"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	closed, err := s.CloseComputerSession("cmp_b2")
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed.State != ComputerClosed || closed.Controller.Kind != ControllerNone || !closed.HumanHold {
		t.Fatalf("closed: %+v", closed)
	}
	if closed.LeaseHolder != "" || closed.LastFrameID != "" {
		t.Fatalf("authority not cleared: %+v", closed)
	}
	// idempotent
	closed2, err := s.CloseComputerSession("cmp_b2")
	if err != nil || closed2.State != ComputerClosed {
		t.Fatalf("second close: %+v %v", closed2, err)
	}
	// a closed session cannot resurrect through a report
	_, err = s.ApplyComputerState(ComputerStateUpdate{
		ArbiterInstance: "11111111-1111-1111-1111-111111111111",
		Sequence:        1, Reason: "reset", Environment: ComputerEnvAvailable,
		Permissions: allGranted(),
		Sessions: []ComputerStateSession{
			{ComputerSessionID: "cmp_b2", State: ComputerActive, Controller: ControllerAgent, ControllerEpoch: 1},
		},
		At: time.Now(),
	})
	if err == nil {
		t.Fatal("a closed session must not resurrect")
	}
}

func TestRecordComputerSessionEvent(t *testing.T) {
	s := openTemp(t)
	if err := s.Update(func(t *Tx) error {
		return t.PutSession(Session{ID: "ses_b3", CallerClass: CallerLocalMCP, Status: SessionOpen})
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if _, err := s.CreateComputerSession(ComputerSessionSpec{ID: "cmp_b3", SessionID: "ses_b3", Target: "display:main"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := s.RecordComputerSessionEvent("cmp_b3", ComputerSessionObserved, `{"frame_id":"f1"}`); err != nil {
		t.Fatalf("record: %v", err)
	}
	events, err := s.EventsForStream(StreamComputer("cmp_b3"), 0, 10)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if len(events) != 2 || events[1].Kind != "computer.observed" {
		t.Fatalf("journal: %+v", events)
	}
	// unknown session refused
	if err := s.RecordComputerSessionEvent("cmp_missing", ComputerSessionObserved, "{}"); err == nil {
		t.Fatal("unknown session must be refused")
	}
}

func allGranted() ComputerPermissions {
	return ComputerPermissions{
		ScreenRecording: ComputerPermissionGranted,
		Accessibility:   ComputerPermissionGranted,
		InputMonitoring: ComputerPermissionGranted,
	}
}

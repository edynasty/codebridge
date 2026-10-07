package runtime

import (
	"fmt"
	"strings"
	"testing"
)

// TestComputerSessionEventsCarryInteractiveChannel verifies the execution-model
// rule (F18): computer session lifecycle events are journaled with
// channel = interactive.
func TestComputerSessionEventsCarryInteractiveChannel(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)

	created, err := s.CreateComputerSession(ComputerSessionSpec{
		ID: "cmp_ch", SessionID: "ses_t", Target: "display:1", CanObserve: true,
	})
	if err != nil {
		t.Fatalf("CreateComputerSession: %v", err)
	}
	if _, err := s.CloseComputerSession(created.ID); err != nil {
		t.Fatalf("CloseComputerSession: %v", err)
	}
	events, err := s.EventsForStream(StreamComputer("cmp_ch"), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("computer events: want opened+closed, got %d", len(events))
	}
	for _, ev := range events {
		if ev.Kind == "computer.session.opened" && ev.Channel != ExecutionInteractive {
			t.Fatalf("opened event channel: want interactive, got %q", ev.Channel)
		}
		if ev.Kind == "computer.session.closed" && ev.Channel != ExecutionInteractive {
			t.Fatalf("closed event channel: want interactive, got %q", ev.Channel)
		}
	}
}

// TestBrowserSessionLifecycleJournaledBackground verifies the browser broker
// ops: create → active → navigated → closed, each journaled with
// channel = background on the browser:<id> stream.
func TestBrowserSessionLifecycleJournaledBackground(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)

	if _, err := s.CreateBrowserProfile(BrowserProfile{ID: "bpr_ch", Kind: BrowserProfileEphemeral}); err != nil {
		t.Fatalf("CreateBrowserProfile: %v", err)
	}
	created, err := s.CreateBrowserSession(BrowserSession{
		ID: "bws_ch", SessionID: "ses_t", ProfileID: "bpr_ch",
	})
	if err != nil {
		t.Fatalf("CreateBrowserSession: %v", err)
	}
	if created.State != BrowserStarting {
		t.Fatalf("created state: want starting, got %s", created.State)
	}

	active, err := s.UpdateBrowserSessionEngine("bws_ch", 4242)
	if err != nil {
		t.Fatalf("UpdateBrowserSessionEngine: %v", err)
	}
	if active.State != BrowserActive || active.PID != 4242 {
		t.Fatalf("active record: %+v", active)
	}

	if err := s.BrowserPageEvent("bws_ch", "https://example.com:443"); err != nil {
		t.Fatalf("BrowserPageEvent: %v", err)
	}

	closed, err := s.TransitionBrowserSession("bws_ch", BrowserClosed, "")
	if err != nil {
		t.Fatalf("TransitionBrowserSession: %v", err)
	}
	if closed.State != BrowserClosed || closed.PID != 0 {
		t.Fatalf("closed record: %+v", closed)
	}

	events, err := s.EventsForStream(StreamBrowser("bws_ch"), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	wantKinds := []string{"browser.session.opened", "browser.session.active", "browser.page.navigated", "browser.session.closed"}
	if len(events) != len(wantKinds) {
		t.Fatalf("browser events: want %d, got %d (%+v)", len(wantKinds), len(events), events)
	}
	for i, ev := range events {
		if ev.Kind != wantKinds[i] {
			t.Fatalf("browser event %d kind: want %s, got %s", i, wantKinds[i], ev.Kind)
		}
		if ev.Channel != ExecutionBackground {
			t.Fatalf("browser event %d channel: want background, got %q", i, ev.Channel)
		}
		if ev.SessionID != "ses_t" {
			t.Fatalf("browser event %d session: %q", i, ev.SessionID)
		}
	}
	nav := events[2]
	if !strings.Contains(nav.Payload, "example.com:443") || strings.Contains(nav.Payload, "Title") {
		t.Fatalf("navigation payload must carry the canonical site and no title: %s", nav.Payload)
	}
}

// TestBrowserSessionTerminalSticky verifies closed sessions do not journal a
// second terminal event and fail-closed transitions are rejected.
func TestBrowserSessionTerminalSticky(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)

	if _, err := s.CreateBrowserProfile(BrowserProfile{ID: "bpr_st", Kind: BrowserProfileNamed}); err != nil {
		t.Fatalf("CreateBrowserProfile: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_st", SessionID: "ses_t", ProfileID: "bpr_st"}); err != nil {
		t.Fatalf("CreateBrowserSession: %v", err)
	}
	if _, err := s.TransitionBrowserSession("bws_st", BrowserClosed, ""); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if _, err := s.TransitionBrowserSession("bws_st", BrowserFailed, "second"); err != nil {
		t.Fatalf("second terminal transition must be a sticky no-op, got %v", err)
	}
	events, err := s.EventsForStream(StreamBrowser("bws_st"), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("terminal events: want opened+closed only, got %+v", events)
	}
	if _, err := s.UpdateBrowserSessionEngine("bws_st", 1); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("engine attach on terminal session: want refusal, got %v", err)
	}
}

// TestRecoverBrowserSessionsOnStartup verifies fail-closed startup recovery:
// nonterminal browser sessions become failed with a daemon_restart journal
// event; terminal sessions are untouched.
func TestRecoverBrowserSessionsOnStartup(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)

	for _, pid := range []string{"bpr_r1", "bpr_r2", "bpr_r3"} {
		if _, err := s.CreateBrowserProfile(BrowserProfile{ID: pid, Kind: BrowserProfileEphemeral}); err != nil {
			t.Fatalf("CreateBrowserProfile %s: %v", pid, err)
		}
	}
	for i, id := range []string{"bws_r1", "bws_r2", "bws_r3"} {
		profileID := fmt.Sprintf("bpr_r%d", i+1)
		if _, err := s.CreateBrowserSession(BrowserSession{ID: id, SessionID: "ses_t", ProfileID: profileID}); err != nil {
			t.Fatalf("CreateBrowserSession %s: %v", id, err)
		}
	}
	if _, err := s.TransitionBrowserSession("bws_r3", BrowserClosed, ""); err != nil {
		t.Fatalf("close bws_r3: %v", err)
	}

	recovered, err := s.RecoverBrowserSessionsOnStartup()
	if err != nil {
		t.Fatalf("RecoverBrowserSessionsOnStartup: %v", err)
	}
	if recovered != 2 {
		t.Fatalf("recovered: want 2, got %d", recovered)
	}
	sessions, err := s.ListBrowserSessions(false)
	if err != nil {
		t.Fatalf("ListBrowserSessions: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("nonterminal sessions after recovery: want none, got %+v", sessions)
	}
	all, err := s.ListBrowserSessions(true)
	if err != nil {
		t.Fatalf("ListBrowserSessions(all): %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("all sessions: want 3, got %+v", all)
	}
	events, err := s.EventsForStream(StreamBrowser("bws_r1"), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 2 || events[1].Kind != BrowserSessionFailed || !strings.Contains(events[1].Payload, "daemon_restart") {
		t.Fatalf("recovery events: %+v", events)
	}
	if events[1].Channel != ExecutionBackground {
		t.Fatalf("recovery event channel: want background, got %q", events[1].Channel)
	}
}

// TestListNonTerminalComputerSessions verifies the Client visibility read:
// only starting/active/suspended sessions are listed.
func TestListNonTerminalComputerSessions(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)

	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutComputerSession(ComputerSession{
			ID: "cmp_l1", SessionID: "ses_t", Target: "display:1", State: ComputerActive,
			Controller: Controller{Kind: ControllerAgent, Holder: "run_1"}, CreatedAt: testNow, UpdatedAt: testNow,
		})
	})
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutComputerSession(ComputerSession{
			ID: "cmp_l2", SessionID: "ses_t", Target: "display:1", State: ComputerSuspended,
			Controller: Controller{Kind: ControllerNone}, HumanHold: true, CreatedAt: testNow, UpdatedAt: testNow,
		})
	})
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutComputerSession(ComputerSession{
			ID: "cmp_l3", SessionID: "ses_t", Target: "display:1", State: ComputerClosed,
			Controller: Controller{Kind: ControllerNone}, CreatedAt: testNow, UpdatedAt: testNow,
		})
	})
	sessions, err := s.ListNonTerminalComputerSessions()
	if err != nil {
		t.Fatalf("ListNonTerminalComputerSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("nonterminal computer sessions: want 2, got %+v", sessions)
	}
	if sessions[0].ID != "cmp_l1" || sessions[0].Controller.Kind != ControllerAgent {
		t.Fatalf("first session: %+v", sessions[0])
	}
	if sessions[1].ID != "cmp_l2" || !sessions[1].HumanHold {
		t.Fatalf("second session: %+v", sessions[1])
	}
}

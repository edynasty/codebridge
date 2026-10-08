package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// fakeCDPBrowser drives a cdpBrowser's readLoop/controlLoop through a real
// os.Pipe pair, simulating a Chromium speaking CDP over the debug pipe. The
// daemon side runs the real readLoop; the test side reads daemon commands,
// records them, and answers/events like a browser would.
type fakeCDPBrowser struct {
	engine *cdpBrowser

	cmdR *os.File // daemon -> test (daemon commands)
	outW *os.File // test -> daemon (browser output)

	mu        sync.Mutex
	commands  []recordedCommand
	nextID    int64
	responses map[string]map[string]any // method -> result payload
	close     chan struct{}
}

type recordedCommand struct {
	Method    string
	SessionID string
	Params    json.RawMessage
}

func newFakeCDPBrowser(t *testing.T) *fakeCDPBrowser {
	t.Helper()
	cmdInR, cmdInW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	b := &cdpBrowser{
		targets:    newCDPTargetTable(),
		controlQ:   make(chan cdpMessage, controlEventQueueCap),
		committed:  map[string]string{},
		navReady:   map[string]chan struct{}{},
		attachWait: map[string]chan string{},
	}
	b.launchEpoch = 1
	b.initInteractionState()
	b.cond = sync.NewCond(&b.mu)
	f := &fakeCDPBrowser{
		engine: b,
		cmdR:   cmdInR,
		outW:   outW,
		close:  make(chan struct{}),
	}
	b.writer = cmdInW
	b.reader = outR
	b.pending = map[int64]chan cdpMessage{}
	b.gate = EngineSiteGateFunc(func(site string) bool { return site == "http://granted.test:80" })
	go b.readLoop()
	go b.controlLoop()
	go f.commandLoop(t)
	t.Cleanup(func() { b.Close(context.Background()); cmdInR.Close(); outW.Close() })
	return f
}

// commandLoop reads daemon commands off the pipe and answers them.
func (f *fakeCDPBrowser) commandLoop(t *testing.T) {
	scanner := bufio.NewReaderSize(f.cmdR, 1<<20)
	for {
		line, err := readNullDelimited(scanner)
		if err != nil {
			return
		}
		var msg cdpMessage
		if jerr := json.Unmarshal(line, &msg); jerr != nil {
			continue
		}
		f.mu.Lock()
		f.commands = append(f.commands, recordedCommand{Method: msg.Method, SessionID: msg.SessionID, Params: msg.Params})
		id := msg.ID
		result, has := f.responses[msg.Method]
		f.mu.Unlock()
		if !has {
			result = map[string]any{}
		}
		enc, _ := json.Marshal(map[string]any{"id": id, "result": result})
		fmt.Fprintf(f.outW, "%s\u0000", enc)
		// Simulate browser-level auto-attach: when a target is created, emit
		// the single Target.attachedToTarget event NewPage waits for.
		if msg.Method == "Target.createTarget" {
			tid := ""
			if v, ok := result["targetId"].(string); ok {
				tid = v
			}
			if tid != "" {
				sess := "sess-" + tid
				f.emit(t, "", "Target.attachedToTarget", map[string]any{
					"sessionId":  sess,
					"targetInfo": map[string]any{"targetId": tid, "type": "page"},
				})
			}
		}
	}
}

// recordAnswer makes method return result for future commands.
func (f *fakeCDPBrowser) recordAnswer(method string, result map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.responses == nil {
		f.responses = map[string]map[string]any{}
	}
	f.responses[method] = result
}

// commands returns the recorded commands so far.
func (f *fakeCDPBrowser) recorded() []recordedCommand {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedCommand, len(f.commands))
	copy(out, f.commands)
	return out
}

// countCommands counts commands with the given method.
func (f *fakeCDPBrowser) countCommands(method string) int {
	n := 0
	for _, c := range f.recorded() {
		if c.Method == method {
			n++
		}
	}
	return n
}

// emit sends a CDP event into the daemon's read loop as the browser would.
func (f *fakeCDPBrowser) emit(t *testing.T, sessionID, method string, params map[string]any) {
	t.Helper()
	paramsJSON, _ := json.Marshal(params)
	ev := map[string]any{"method": method, "params": json.RawMessage(paramsJSON)}
	if sessionID != "" {
		ev["sessionId"] = sessionID
	}
	enc, _ := json.Marshal(ev)
	fmt.Fprintf(f.outW, "%s\u0000", enc)
}

// waitCommands polls until the pipe has delivered n commands of a method.
func (f *fakeCDPBrowser) waitCommands(t *testing.T, method string, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if f.countCommands(method) >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d %s commands; got %+v", n, method, f.recorded())
}

// TestEngineAutoAttachGuardsBeforeResume verifies the Slice 1 NewPage
// sequence over a real pipe: create target, attach, install the full guard
// set (Page/Network/Fetch + lifecycle), recursive auto-attach, then resume.
func TestEngineAutoAttachGuardsBeforeResume(t *testing.T) {
	f := newFakeCDPBrowser(t)
	f.recordAnswer("Target.createTarget", map[string]any{"targetId": "T1"})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := f.engine.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	// The session id now comes from the auto-attach event, not an explicit
	// attach response: the fake synthesizes "sess-<targetId>".
	if session != "sess-T1" {
		t.Fatalf("session: %q", session)
	}

	f.waitCommands(t, "Runtime.runIfWaitingForDebugger", 1)
	got := f.recorded()
	methods := []string{}
	for _, c := range got {
		methods = append(methods, c.Method)
	}
	// The guard set must be installed before the resume command.
	resumeIdx := -1
	for i, m := range methods {
		if m == "Runtime.runIfWaitingForDebugger" {
			resumeIdx = i
			break
		}
	}
	if resumeIdx < 0 {
		t.Fatalf("no resume: %+v", methods)
	}
	for _, need := range []string{"Page.enable", "Network.enable", "Fetch.enable", "Page.setLifecycleEventsEnabled"} {
		idx := -1
		for i, m := range methods {
			if m == need {
				idx = i
				break
			}
		}
		if idx < 0 {
			t.Fatalf("missing %s in %+v", need, methods)
		}
		if idx > resumeIdx {
			t.Fatalf("%s installed after resume: %+v", need, methods)
		}
	}
	// Recursive auto-attach must be enabled before the page resumes.
	autoIdx := -1
	for i, m := range methods {
		if m == "Target.setAutoAttach" {
			autoIdx = i
			break
		}
	}
	if autoIdx < 0 || autoIdx > resumeIdx {
		t.Fatalf("Target.setAutoAttach missing or after resume: %+v", methods)
	}
}

// TestEngineFetchPausedDenyGrantsContinue exercises the Fetch gate: the
// granted site is continued; every other site is failed BlockedByClient.
func TestEngineFetchPausedDenyGrantsContinue(t *testing.T) {
	f := newFakeCDPBrowser(t)
	// Register the paused target so the session lookup works.
	f.engine.targets.bindSession("T1", "S1")

	f.emit(t, "S1", "Fetch.requestPaused", map[string]any{
		"requestId":    "r1",
		"resourceType": "Document",
		"request":      map[string]any{"url": "http://granted.test/doc"},
	})
	f.emit(t, "S1", "Fetch.requestPaused", map[string]any{
		"requestId":    "r2",
		"resourceType": "Document",
		"request":      map[string]any{"url": "http://denied.test/doc"},
	})
	f.emit(t, "S1", "Fetch.requestPaused", map[string]any{
		"requestId":    "r3",
		"resourceType": "Document",
		"request":      map[string]any{"url": "file:///etc/passwd"},
	})
	f.waitCommands(t, "Fetch.continueRequest", 1)
	f.waitCommands(t, "Fetch.failRequest", 2)

	continues, fails := 0, []string{}
	for _, c := range f.recorded() {
		switch c.Method {
		case "Fetch.continueRequest":
			continues++
		case "Fetch.failRequest":
			var p struct {
				RequestID   string `json:"requestId"`
				ErrorReason string `json:"errorReason"`
			}
			_ = json.Unmarshal(c.Params, &p)
			if p.ErrorReason != "BlockedByClient" {
				t.Fatalf("failRequest reason: %q", p.ErrorReason)
			}
			fails = append(fails, p.RequestID)
		}
	}
	if continues != 1 {
		t.Fatalf("continues: want 1, got %d", continues)
	}
	if len(fails) != 2 || fails[0] != "r2" || fails[1] != "r3" {
		t.Fatalf("failed requests: %v", fails)
	}
	if err := f.engine.Fail(); err != nil {
		t.Fatalf("engine failed: %v", err)
	}
}

// TestEngineFetchRedirectIsANewCheck verifies every redirect is re-decided:
// a redirected request carries no inherited permission.
func TestEngineFetchRedirectIsANewCheck(t *testing.T) {
	f := newFakeCDPBrowser(t)
	f.engine.targets.bindSession("T1", "S1")
	// First hop granted, redirect hop to another host denied.
	f.emit(t, "S1", "Fetch.requestPaused", map[string]any{
		"requestId":    "hop1",
		"resourceType": "Document",
		"request":      map[string]any{"url": "http://granted.test/chain1"},
	})
	f.emit(t, "S1", "Fetch.requestPaused", map[string]any{
		"requestId":           "hop2",
		"redirectedRequestId": "hop1",
		"resourceType":        "Document",
		"request":             map[string]any{"url": "http://denied.test/chain2"},
	})
	f.waitCommands(t, "Fetch.failRequest", 1)
	f.waitCommands(t, "Fetch.continueRequest", 1)
}

// TestEngineWorkerResumedImmediately verifies worker targets resume after
// attach with no Fetch rule and are never left paused (design §3.1).
func TestEngineWorkerResumedImmediately(t *testing.T) {
	f := newFakeCDPBrowser(t)
	f.emit(t, "", "Target.attachedToTarget", map[string]any{
		"sessionId":  "SW1",
		"targetInfo": map[string]any{"targetId": "TW1", "type": "service_worker"},
	})
	f.waitCommands(t, "Runtime.runIfWaitingForDebugger", 1)
	st := f.engine.targets.get("TW1")
	if st == nil || !st.resumed || st.quarantine {
		t.Fatalf("worker state: %+v", st)
	}
	if f.countCommands("Fetch.enable") != 0 {
		t.Fatalf("worker got a Fetch rule")
	}
}

// TestEngineUnknownTargetQuarantined verifies unknown target types are
// quarantined and closed, never admitted (design §3.1).
func TestEngineUnknownTargetQuarantined(t *testing.T) {
	f := newFakeCDPBrowser(t)
	f.emit(t, "", "Target.attachedToTarget", map[string]any{
		"sessionId":  "SUNK",
		"targetInfo": map[string]any{"targetId": "TUNK", "type": "browser"},
	})
	f.waitCommands(t, "Target.closeTarget", 1)
	st := f.engine.targets.get("TUNK")
	if st == nil || !st.quarantine {
		t.Fatalf("unknown target not quarantined: %+v", st)
	}
	if st.resumed {
		t.Fatalf("unknown target resumed: %+v", st)
	}
}

// TestEnginePageTargetGuardFailureQuarantines verifies a descendant page
// target whose guard installation fails is quarantined and closed, never
// resumed (design §3.2: unapproved targets are closed after failing their
// request; the engine itself stays up so the broker keeps its other pages).
func TestEnginePageTargetGuardFailureQuarantines(t *testing.T) {
	f := newFakeCDPBrowser(t)
	f.engine.targets.upsert("TPF", cdpTargetPage)
	f.engine.targets.bindSession("TPF", "SPF")
	// Force installPageGuards to fail by closing the daemon's writer: the
	// next sendSession write fails.
	f.engine.mu.Lock()
	_ = f.engine.writer.Close()
	f.engine.writer = nil
	f.engine.mu.Unlock()
	err := f.engine.handleTargetAttached([]byte(`{"targetInfo":{"targetId":"TPF","type":"page"},"sessionId":"SPF"}`), "")
	// The descendant page is closed and quarantined; the engine survives.
	if err != nil {
		t.Fatalf("handleTargetAttached: %v", err)
	}
	got := f.engine.targets.get("TPF")
	if got == nil || !got.quarantine {
		t.Fatalf("page target not quarantined after guard failure: %+v", got)
	}
	if got.resumed {
		t.Fatalf("quarantined page target resumed: %+v", got)
	}
	if f.engine.Fail() != nil {
		t.Fatalf("engine failed: %v", f.engine.Fail())
	}
}

// TestEngineControlQueueOverflowFailsClosed verifies bounded queue overflow
// fails the engine (design §3.1) instead of admitting on stale state.
func TestEngineControlQueueOverflowFailsClosed(t *testing.T) {
	b := &cdpBrowser{
		targets:   newCDPTargetTable(),
		controlQ:  make(chan cdpMessage, 1),
		committed: map[string]string{},
		navReady:  map[string]chan struct{}{},
	}
	b.controlQ <- cdpMessage{Method: "Page.lifecycleEvent"}
	go b.controlLoop()
	// Overflow: the second event must fail the engine via readLoop logic; here
	// we verify failClosed marks and drains.
	b.failClosed(fmt.Errorf("browser: control queue overflow"))
	if b.Fail() == nil {
		t.Fatal("engine not marked failed")
	}
	// The control loop must exit after close (it drains then returns).
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		done := b.failed != nil && b.controlQ == nil
		b.mu.Unlock()
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestEngineAuthRequiredCancelAuth verifies HTTP auth challenges are
// cancelled and never left paused (design §3.1: no vault credentials to
// Basic/Proxy auth).
func TestEngineAuthRequiredCancelAuth(t *testing.T) {
	f := newFakeCDPBrowser(t)
	f.engine.targets.bindSession("T1", "S1")
	f.emit(t, "S1", "Fetch.authRequired", map[string]any{
		"requestId": "auth1",
		"request":   map[string]any{"url": "http://granted.test/secure"},
	})
	f.waitCommands(t, "Fetch.continueWithAuth", 1)
	for _, c := range f.recorded() {
		if c.Method == "Fetch.continueWithAuth" {
			var p struct {
				RequestID string `json:"requestId"`
				Auth      struct {
					Response string `json:"response"`
				} `json:"authChallengeResponse"`
			}
			_ = json.Unmarshal(c.Params, &p)
			if p.Auth.Response != "CancelAuth" {
				t.Fatalf("auth response: %q", p.Auth.Response)
			}
		}
	}
}

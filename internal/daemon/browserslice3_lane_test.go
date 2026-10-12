package daemon

// Phase 1.6 Slice 3 correctness pass — operation-lane serialization,
// per-action journal phase semantics and auth_required fail-closed proofs.
//
// The lane tests use the fake engine's clickHook to hold an act mid-dispatch
// and prove a second interaction operation (act, navigate, stop) cannot run
// concurrently on the same BrowserSession. The journal tests inject store
// failures per phase and prove: a started write failure prevents dispatch,
// a completed write failure withholds output and tears the engine down, and
// a transition-stopped suffix never receives invented started events.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

// slice3FailStore wraps the daemon Store port and injects faults into the
// browser journal/state paths. All other methods delegate unchanged.
type slice3FailStore struct {
	Store
	BrowserBrokerStore
	mu        sync.Mutex
	failState bool   // UpdateBrowserSessionState always fails
	failPhase string // BrowserOperationEvent fails on this phase
}

// JournalHead resolves the one method both embedded interfaces declare
// (an explicit depth-0 method beats the ambiguous promotion).
func (s *slice3FailStore) JournalHead() (int64, error) { return s.Store.JournalHead() }

func (s *slice3FailStore) UpdateBrowserSessionState(id, state, reason string) (BrowserSessionRecord, error) {
	s.mu.Lock()
	fail := s.failState
	s.mu.Unlock()
	if fail {
		return BrowserSessionRecord{}, errors.New("injected: state transition failure")
	}
	return s.BrowserBrokerStore.UpdateBrowserSessionState(id, state, reason)
}

func (s *slice3FailStore) BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase string, index int, effects []string) error {
	s.mu.Lock()
	fail := s.failPhase == phase
	s.mu.Unlock()
	if fail {
		return errors.New("injected: journal failure for phase " + phase)
	}
	return s.BrowserBrokerStore.BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase, index, effects)
}

// installFailStore wraps the daemon's store after session setup and returns
// the wrapper for fault control.
func installFailStore(t *testing.T, d *Daemon) *slice3FailStore {
	t.Helper()
	w := &slice3FailStore{Store: d.cfg.Store, BrowserBrokerStore: browserBrokerStore(d.cfg.Store)}
	d.cfg.Store = w
	t.Cleanup(func() { d.cfg.Store = w.Store })
	return w
}

// slice3ObserveOne observes the scripted page once and returns the output.
func slice3ObserveOne(t *testing.T, d *Daemon, bws, ses, page string) *observationOutput {
	t.Helper()
	obs, cerr := d.observeBrowser(context.Background(), bws, ses, page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	return obs
}

// TestSlice3LaneConcurrentActsSerialize proves two concurrent acts citing the
// SAME observation can never both be admitted: the lane serializes them, the
// first consumes the observation and dispatches exactly once, the second is
// refused stale_ref without touching the engine.
func TestSlice3LaneConcurrentActsSerialize(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_lane1", "https://lane1.example:443/")
	d := fakeLastDaemon(t)
	obs := slice3ObserveOne(t, d, bws, "ses_lane1", page)
	hitRef := refByName(t, obs, "button", "Submit")

	inDispatch := make(chan struct{})
	release := make(chan struct{})
	fake.mu.Lock()
	fake.clickHook = func() {
		close(inDispatch)
		<-release
	}
	fake.mu.Unlock()

	in := browserActInput{
		BrowserSessionID: bws, SessionID: "ses_lane1", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: hitRef}},
	}
	type actOutcome struct {
		res browserResultOutput
		err *browserError
	}
	outA := make(chan actOutcome, 1)
	outB := make(chan actOutcome, 1)
	go func() { r, e := d.actBrowser(context.Background(), in); outA <- actOutcome{r, e} }()
	<-inDispatch // A holds the lane inside its dispatch
	go func() { r, e := d.actBrowser(context.Background(), in); outB <- actOutcome{r, e} }()

	// While A is mid-dispatch, B must NOT finish: the lane serializes them.
	select {
	case got := <-outB:
		t.Fatalf("second act completed while the first was mid-dispatch: %+v %+v", got.res, got.err)
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	a := <-outA
	b := <-outB
	if a.err != nil || len(a.res.Actions) != 1 || a.res.Actions[0].Status != "completed" {
		t.Fatalf("first act: %+v %+v", a.res, a.err)
	}
	if b.err == nil || b.err.Reason != "stale_ref" {
		t.Fatalf("second act must be refused stale_ref (consumed observation): %+v %+v", b.res, b.err)
	}
	fake.mu.Lock()
	dispatched := fake.dispatchCount
	fake.mu.Unlock()
	if dispatched != 1 {
		t.Fatalf("dispatches = %d, want exactly 1", dispatched)
	}
}

// TestSlice3LaneNavigateCannotRaceAct proves a navigate cannot interleave
// with an in-flight act on the same session: the engine observes click then
// navigate, never the reverse and never concurrently.
func TestSlice3LaneNavigateCannotRaceAct(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_lane2", "https://lane2.example:443/one")
	d := fakeLastDaemon(t)
	obs := slice3ObserveOne(t, d, bws, "ses_lane2", page)
	hitRef := refByName(t, obs, "button", "Submit")

	inDispatch := make(chan struct{})
	release := make(chan struct{})
	fake.mu.Lock()
	fake.clickHook = func() {
		close(inDispatch)
		<-release
	}
	fake.mu.Unlock()

	actDone := make(chan struct{})
	go func() {
		defer close(actDone)
		_, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_lane2", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: hitRef}},
		})
		if cerr != nil {
			t.Errorf("act: %v", cerr)
		}
	}()
	<-inDispatch
	navDone := make(chan struct{})
	go func() {
		defer close(navDone)
		if _, cerr := d.navigateBrowser(context.Background(), bws, "ses_lane2", "https://lane2.example:443/two"); cerr != nil {
			t.Errorf("navigate: %v", cerr)
		}
	}()
	// While the act holds the lane, the navigate must not reach the engine.
	select {
	case <-navDone:
		t.Fatal("navigate completed while an act was mid-dispatch")
	case <-time.After(200 * time.Millisecond):
	}
	fake.mu.Lock()
	midOrder := append([]string(nil), fake.order...)
	fake.mu.Unlock()
	// Exactly one navigate so far — slice3Session's setup. The racing
	// navigate must not have reached the engine while the act holds the lane.
	midNavs := 0
	for _, op := range midOrder {
		if op == "navigate" {
			midNavs++
		}
	}
	if midNavs != 1 {
		t.Fatalf("navigate reached the engine during the act: %v", midOrder)
	}
	close(release)
	<-actDone
	<-navDone
	fake.mu.Lock()
	finalOrder := append([]string(nil), fake.order...)
	fake.mu.Unlock()
	// slice3Session's setup navigate, then the act's click, then the race navigate.
	if len(finalOrder) < 2 {
		t.Fatalf("order too short: %v", finalOrder)
	}
	tail := finalOrder[len(finalOrder)-2:]
	if tail[0] != "click" || tail[1] != "navigate" {
		t.Fatalf("operation order violated (want click before navigate): %v", finalOrder)
	}
}

// TestSlice3LaneStopWaitsThenTerminates proves stop may terminate the session
// but never races an in-flight dispatch: it waits for the lane, then closes.
func TestSlice3LaneStopWaitsThenTerminates(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_lane3", "https://lane3.example:443/")
	d := fakeLastDaemon(t)
	obs := slice3ObserveOne(t, d, bws, "ses_lane3", page)
	hitRef := refByName(t, obs, "button", "Submit")

	inDispatch := make(chan struct{})
	release := make(chan struct{})
	fake.mu.Lock()
	fake.clickHook = func() {
		close(inDispatch)
		<-release
	}
	fake.mu.Unlock()

	actDone := make(chan struct{})
	go func() {
		defer close(actDone)
		_, _ = d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_lane3", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: hitRef}},
		})
	}()
	<-inDispatch
	stopDone := make(chan BrowserSessionRecord, 1)
	go func() {
		rec, cerr := d.stopBrowser(context.Background(), bws, "ses_lane3")
		if cerr != nil {
			t.Errorf("stop: %v", cerr)
		}
		stopDone <- rec
	}()
	select {
	case <-stopDone:
		t.Fatal("stop completed while an act was mid-dispatch")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	<-actDone
	rec := <-stopDone
	if rec.State != "closed" {
		t.Fatalf("state after stop: %q", rec.State)
	}
	fake.mu.Lock()
	closes := fake.closes
	fake.mu.Unlock()
	if closes < 1 {
		t.Fatal("engine not closed by stop")
	}
}

// TestSlice3JournalSuffixHasNoStartedEvents proves a transition after action
// N leaves the suffix N+1… WITHOUT started events: no invented execution
// history, so crash recovery can never classify a never-dispatched suffix as
// unknown (design §10).
func TestSlice3JournalSuffixHasNoStartedEvents(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, sess := slice3Session(t, fake, "ses_jrn1", "https://jrn1.example:443/")
	d := fakeLastDaemon(t)
	fake.mu.Lock()
	for _, n := range fake.dom[sess] {
		if n.name == "Submit" {
			n.behavior = "dialog" // first click opens a dialog: suffix stops
		}
	}
	fake.mu.Unlock()
	obs := slice3ObserveOne(t, d, bws, "ses_jrn1", page)
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_jrn1", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{
			{Kind: "click", Ref: refByName(t, obs, "button", "Submit")},
			{Kind: "click", Ref: refByName(t, obs, "button", "Later")},
		},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "completed" || res.Actions[1].Status != "skipped" {
		t.Fatalf("actions: %+v", res.Actions)
	}
	events, err := d.cfg.Store.EventsForStream(runtime.StreamBrowser(bws), 0, 0)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	phases := map[int]map[string]bool{}
	for _, ev := range events {
		if ev.Kind != "browser.action" {
			continue
		}
		var payload struct {
			Index int    `json:"index"`
			Phase string `json:"phase"`
		}
		if jerr := json.Unmarshal(ev.Payload, &payload); jerr != nil {
			t.Fatalf("payload: %v (%s)", jerr, ev.Payload)
		}
		if phases[payload.Index] == nil {
			phases[payload.Index] = map[string]bool{}
		}
		phases[payload.Index][payload.Phase] = true
	}
	if !phases[0]["started"] || !phases[0]["completed"] {
		t.Fatalf("action 0 must have started+completed: %v", phases[0])
	}
	if len(phases[1]) != 0 {
		t.Fatalf("skipped suffix action 1 must have NO journal events: %v", phases[1])
	}
}

// TestSlice3JournalStartedFailurePreventsDispatch proves a started write
// failure blocks the dispatch entirely: no effect, action skipped, session
// stays alive, error journal_unavailable with dispatch none.
func TestSlice3JournalStartedFailurePreventsDispatch(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_jrn2", "https://jrn2.example:443/")
	d := fakeLastDaemon(t)
	obs := slice3ObserveOne(t, d, bws, "ses_jrn2", page)
	fs := installFailStore(t, d)
	fs.mu.Lock()
	fs.failPhase = "started"
	fs.mu.Unlock()

	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_jrn2", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
	})
	if cerr != nil {
		t.Fatalf("act must return a Result, not a bare error: %v", cerr)
	}
	if res.Actions[0].Status != "skipped" {
		t.Fatalf("action must be skipped, got %+v", res.Actions[0])
	}
	if res.Error == nil || res.Error.Reason != "journal_unavailable" || res.Error.Dispatch != "none" {
		t.Fatalf("error envelope: %+v", res.Error)
	}
	fake.mu.Lock()
	dispatched := fake.dispatchCount
	closes := fake.closes
	fake.mu.Unlock()
	if dispatched != 0 {
		t.Fatalf("dispatch happened despite started journal failure: %d", dispatched)
	}
	if closes != 0 {
		t.Fatal("session must not be torn down for a pre-dispatch journal failure")
	}
	record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "active" {
		t.Fatalf("record: %v %+v", gerr, record)
	}
	// No execution record: the started phase was never persisted, so this
	// normally returned operation must not look like unfinished dispatch.
	for _, e := range readActionJournal(t, d, bws) {
		if e.OperationID == res.OperationID {
			t.Fatalf("pre-dispatch journal failure left a record: %+v", e)
		}
	}
	assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	// The observation was consumed at admission: replay is refused.
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_jrn2", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
	}); cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("replay after journal failure: %+v", cerr)
	}
}

// TestSlice3JournalCompletedFailureWithholdsAndTearsDown proves a completed
// write failure after dispatch reports unknown, withholds all page output
// and fails the session closed (design §10).
func TestSlice3JournalCompletedFailureWithholdsAndTearsDown(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_jrn3", "https://jrn3.example:443/")
	d := fakeLastDaemon(t)
	obs := slice3ObserveOne(t, d, bws, "ses_jrn3", page)
	fs := installFailStore(t, d)
	fs.mu.Lock()
	fs.failPhase = "completed"
	fs.mu.Unlock()

	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_jrn3", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "unknown" {
		t.Fatalf("unjournaled completion must be unknown: %+v", res.Actions[0])
	}
	if res.Error == nil || res.Error.Reason != "journal_unavailable" || res.Error.Dispatch != "unknown" {
		t.Fatalf("error envelope: %+v", res.Error)
	}
	if res.Observation != nil || res.ObservationUnavailable != "terminal" {
		t.Fatalf("output must be withheld: %+v", res)
	}
	fake.mu.Lock()
	dispatched := fake.dispatchCount
	closes := fake.closes
	fake.mu.Unlock()
	if dispatched != 1 || closes != 1 {
		t.Fatalf("dispatched=%d closes=%d, want 1/1", dispatched, closes)
	}
	record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "failed" {
		t.Fatalf("record must be failed: %v %+v", gerr, record)
	}
}

// TestSlice3AuthRequiredFailClosed proves an auth_required transition that
// cannot be durably recorded never leaves an apparently active session
// usable: the session is hard-closed (terminal failed, engine down) and the
// caller sees the journal failure, not a fake auth_required wait.
func TestSlice3AuthRequiredFailClosed(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_auth1", "https://auth1.example:443/")
	d := fakeLastDaemon(t)
	obs := slice3ObserveOne(t, d, bws, "ses_auth1", page)
	passRef := ""
	for _, target := range obs.Targets {
		if target.InputKind == "password" {
			passRef = target.Ref
		}
	}
	if passRef == "" {
		t.Fatal("password target missing")
	}
	fs := installFailStore(t, d)
	fs.mu.Lock()
	fs.failState = true
	fs.mu.Unlock()

	// Ordinary password fill: refusal is certain, but the durable
	// auth_required record fails -> fail closed.
	_, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_auth1", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "fill", Ref: passRef, Text: "hunter2"}},
	})
	if cerr == nil || cerr.Category != "unavailable" || cerr.Reason != "journal_unavailable" {
		t.Fatalf("want unavailable/journal_unavailable, got %+v", cerr)
	}
	record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "failed" {
		t.Fatalf("session must be terminally failed, not apparently active: %v %+v", gerr, record)
	}
	if !strings.Contains(record.Reason, "auth_required_journal_failed") && !strings.Contains(record.Reason, "auth_required") {
		t.Fatalf("reason: %q", record.Reason)
	}
	fake.mu.Lock()
	closes := fake.closes
	dispatched := fake.dispatchCount
	fake.mu.Unlock()
	if closes != 1 {
		t.Fatalf("engine must be closed, closes=%d", closes)
	}
	if dispatched != 0 {
		t.Fatalf("password fill must never dispatch: %d", dispatched)
	}
	// The session is no longer usable at all.
	if _, cerr = d.observeBrowser(context.Background(), bws, "ses_auth1", page, observationScope{Kind: "page"}, 0, 0); cerr == nil || cerr.Reason != "unknown_session" {
		t.Fatalf("observe after fail-closed: %+v", cerr)
	}
}

// TestSlice3AuthDeclarationFailClosed proves the caller declaration path is
// equally fail-closed.
func TestSlice3AuthDeclarationFailClosed(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_auth2", "https://auth2.example:443/")
	d := fakeLastDaemon(t)
	fs := installFailStore(t, d)
	fs.mu.Lock()
	fs.failState = true
	fs.mu.Unlock()

	_, cerr := d.browserAuthRequiredCaller(context.Background(), bws, "ses_auth2", page)
	if cerr == nil || cerr.Reason != "journal_unavailable" {
		t.Fatalf("want journal_unavailable, got %+v", cerr)
	}
	record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "failed" {
		t.Fatalf("session must be terminally failed: %v %+v", gerr, record)
	}
}

// TestSlice3OpaqueIDsAre128Bit proves every opaque id minted by the broker
// carries 128 random bits (design §8) with its prefix intact.
func TestSlice3OpaqueIDsAre128Bit(t *testing.T) {
	seen := map[string]bool{}
	for _, prefix := range []string{"bwo_", "bwt_", "bwf_", "bwd_", "pgw_", "bop_"} {
		id, err := newBrowserOpaqueID(prefix)
		if err != nil {
			t.Fatalf("mint %s: %v", prefix, err)
		}
		if !strings.HasPrefix(id, prefix) {
			t.Fatalf("prefix lost: %q", id)
		}
		body := strings.TrimPrefix(id, prefix)
		if len(body) != 32 {
			t.Fatalf("%s body = %d hex chars, want 32 (128 bits): %q", prefix, len(body), id)
		}
		for _, c := range body {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Fatalf("non-hex body: %q", id)
			}
		}
		if seen[id] {
			t.Fatalf("duplicate id minted: %q", id)
		}
		seen[id] = true
	}
}

package daemon

// Phase 1.6 Slice 3 journal-invariant pass — dispatch-boundary proofs
// (design §10).
//
// The browser.action "started" phase is written by the engine's
// beforeEffect hook at the effect boundary, so:
//
//  1. Every persisted started phase is closed by exactly one terminal phase
//     (completed|unknown) on every normal operation return — no orphan
//     started event can masquerade as crash-time unfinished dispatch.
//  2. A pre-effect refusal (daemon-side revalidation or an engine guard
//     raised before the boundary) never writes started: no misleading
//     execution record, Result dispatch=none.
//  3. A confirmed guard refusal from a DISPATCHED fill/select guard closes
//     its started phase with the definitive no-effect completion and
//     reports dispatch=started.
//  4. Only genuinely unresolved post-dispatch work (a terminal journal
//     write failure after dispatch, or a crash before the terminal write)
//     remains started; startup recovery fails the session and the open
//     entry reads as unknown — recovery never invents terminal phases and
//     never replays.

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/edynasty/codebridge/internal/runtime"
)

// actionJournalEntry is one parsed browser.action event.
type actionJournalEntry struct {
	OperationID string   `json:"operation_id"`
	Index       int      `json:"index"`
	Kind        string   `json:"kind"`
	Phase       string   `json:"phase"`
	Effects     []string `json:"effects"`
}

// readActionJournal returns every browser.action entry of one session's
// stream in journal order.
func readActionJournal(t *testing.T, d *Daemon, bws string) []actionJournalEntry {
	t.Helper()
	events, err := d.cfg.Store.EventsForStream(runtime.StreamBrowser(bws), 0, 0)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	var out []actionJournalEntry
	for _, ev := range events {
		if ev.Kind != "browser.action" {
			continue
		}
		var e actionJournalEntry
		if jerr := json.Unmarshal(ev.Payload, &e); jerr != nil {
			t.Fatalf("payload: %v (%s)", jerr, ev.Payload)
		}
		out = append(out, e)
	}
	return out
}

// entriesForOp filters the journal to one operation id.
func entriesForOp(entries []actionJournalEntry, opID string) []actionJournalEntry {
	var out []actionJournalEntry
	for _, e := range entries {
		if e.OperationID == opID {
			out = append(out, e)
		}
	}
	return out
}

// phasesOf renders the phase sequence of one (operation, index) pair.
func phasesOf(entries []actionJournalEntry, opID string, index int) []string {
	var out []string
	for _, e := range entries {
		if e.OperationID == opID && e.Index == index {
			out = append(out, e.Phase)
		}
	}
	return out
}

// assertJournalClosed proves the terminal-phase invariant over the whole
// stream: every started is the first phase of its (operation, index) key,
// carries at most one terminal phase (completed|unknown) after it, no
// terminal phase exists without a started, and the phase set is closed.
// wantOpen is the number of started entries allowed to remain unterminated
// (only legal for genuinely unresolved post-dispatch work: a terminal
// journal write failure after dispatch, or a simulated crash).
func assertJournalClosed(t *testing.T, entries []actionJournalEntry, wantOpen int) {
	t.Helper()
	type journalKey struct {
		op  string
		idx int
	}
	byKey := map[journalKey][]actionJournalEntry{}
	var order []journalKey
	for _, e := range entries {
		k := journalKey{e.OperationID, e.Index}
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		byKey[k] = append(byKey[k], e)
	}
	open := 0
	for _, k := range order {
		seq := byKey[k]
		started, terminal := 0, 0
		for i, e := range seq {
			switch e.Phase {
			case "started":
				started++
				if started != 1 || i != 0 {
					t.Fatalf("%v: want exactly one started, first: %+v", k, phases(seq))
				}
			case "completed", "unknown":
				terminal++
				if started == 0 {
					t.Fatalf("%v: terminal phase without started: %+v", k, phases(seq))
				}
			default:
				t.Fatalf("%v: phase %q outside the closed set started/completed/unknown", k, e.Phase)
			}
		}
		if terminal > 1 {
			t.Fatalf("%v: multiple terminal phases: %+v", k, phases(seq))
		}
		if started == 1 && terminal == 0 {
			open++
		}
	}
	if open != wantOpen {
		t.Fatalf("open (unterminated) started entries = %d, want %d", open, wantOpen)
	}
}

// phases renders the phase sequence of a journal slice (failure messages).
func phases(seq []actionJournalEntry) []string {
	out := make([]string, 0, len(seq))
	for _, e := range seq {
		out = append(out, e.Phase)
	}
	return out
}

// assertNoRecordFor proves a normally returned operation left NO execution
// record at all: a pre-effect refusal must not look like crash-time
// unfinished dispatch.
func assertNoRecordFor(t *testing.T, entries []actionJournalEntry, opID string) {
	t.Helper()
	for _, e := range entries {
		if e.OperationID == opID {
			t.Fatalf("pre-effect refusal left execution record %+v", e)
		}
	}
}

// slice3MutateNode mutates one scripted node under the fake's lock.
func slice3MutateNode(t *testing.T, fake *fakeBrowserEngine, session, name string, mutate func(n *fakeDOMNode)) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for _, n := range fake.dom[session] {
		if n.name == name {
			mutate(n)
			return
		}
	}
	t.Fatalf("scripted node %q missing", name)
}

// slice3ProfileID resolves the session's profile for grant seeding.
func slice3ProfileID(t *testing.T, d *Daemon, bws string) string {
	t.Helper()
	record, err := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
	if err != nil {
		t.Fatalf("GetBrowserSession: %v", err)
	}
	return record.ProfileID
}

// seedV2GrantUnique seeds an additional approved session grant with an
// explicit unique id. seedV2GrantForSession derives both ids from the
// profile hex prefix, so two site grants of one profile would overwrite
// each other; this helper lets a test hold a page-site AND an iframe-site
// grant at the same time.
func seedV2GrantUnique(t *testing.T, d *Daemon, sessionID, selector, idSuffix string) {
	t.Helper()
	if err := browserBrokerStore(d.Config().Store).ResolveSession(sessionID, string(CallerLocalMCP)); err != nil {
		t.Fatalf("resolve session: %v", err)
	}
	if err := approvalStore(d.Config().Store).PutApproval(ApprovalRecord{
		ID:        "apr_" + idSuffix,
		SessionID: sessionID, Verb: "browser.browse", Selector: selector,
		Status: "approved", Channel: "local_ui", RequestedAt: d.approvals.now(),
	}, &GrantRecord{
		ID: "grt_" + idSuffix, Verb: "browser.browse", Selector: selector,
		Scope: "session", SessionID: sessionID, Channel: "local_ui", CreatedAt: d.approvals.now(),
	}, nil); err != nil {
		t.Fatalf("seed grant: %v", err)
	}
}

// TestSlice3PreEffectRefusalsNeverJournalStarted proves every refusal raised
// BEFORE the dispatch boundary (daemon-side revalidation and engine guards)
// persists no browser.action event and reports dispatch=none: no misleading
// execution record, no orphan started phase.
func TestSlice3PreEffectRefusalsNeverJournalStarted(t *testing.T) {
	t.Run("stale_node", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jp1", "https://jp1.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jp1", page)
		// A re-render replaces the node (new backend identity).
		slice3MutateNode(t, fake, sess, "Submit", func(n *fakeDOMNode) { n.backendNodeID = 990 })
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jp1", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "stale_ref" || res.Error.Dispatch != "none" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		entries := readActionJournal(t, d, bws)
		assertNoRecordFor(t, entries, res.OperationID)
		assertJournalClosed(t, entries, 0)
	})

	t.Run("stale_frame_generation", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		fake.extraFrames = []engineFrame{{TargetID: "fx-iframe", SessionID: "fake-iframe-session", URL: "http://grantedframe.example:80/f", Kind: "iframe"}}
		bws, page, sess := slice3Session(t, fake, "ses_jp2", "https://jp2.example:443/")
		d := fakeLastDaemon(t)
		fake.mu.Lock()
		fake.frameSessions["fake-iframe-session"] = true
		fake.dom["fake-iframe-session"] = []*fakeDOMNode{{backendNodeID: 301, tag: "button", name: "Inside Frame", visible: true, enabled: true}}
		fake.mu.Unlock()
		seedV2GrantUnique(t, d, "ses_jp2", mustSelector(t, slice3ProfileID(t, d, bws), "http://grantedframe.example:80"), "jp2frame001")
		obs := slice3ObserveOne(t, d, bws, "ses_jp2", page)
		// The frame's document epoch advances: the binding is stale even
		// though the page generations still match.
		fake.mu.Lock()
		fake.docEpoch["fake-iframe-session"]++
		fake.mu.Unlock()
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jp2", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Inside Frame")}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "stale_ref" || res.Error.Dispatch != "none" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		entries := readActionJournal(t, d, bws)
		assertNoRecordFor(t, entries, res.OperationID)
		assertJournalClosed(t, entries, 0)
		_ = sess
	})

	t.Run("option_invalidated", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jp3", "https://jp3.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jp3", page)
		var sel *obsTargetOutput
		for i := range obs.Targets {
			if obs.Targets[i].Role == "select" && obs.Targets[i].Name == "Color" {
				sel = &obs.Targets[i]
			}
		}
		if sel == nil || len(sel.Options) == 0 {
			t.Fatalf("select target missing: %+v", obs.Targets)
		}
		// The cited option's label changes: the engine-side option identity
		// resolution refuses BEFORE the guarded select call is dispatched.
		slice3MutateNode(t, fake, sess, "Color", func(n *fakeDOMNode) {
			n.options[0].Name = "Crimson"
		})
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jp3", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "select", Ref: sel.Ref, OptionRefs: []string{sel.Options[0].Ref}}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "stale_ref" || res.Error.Dispatch != "none" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		entries := readActionJournal(t, d, bws)
		assertNoRecordFor(t, entries, res.OperationID)
		assertJournalClosed(t, entries, 0)
	})

	t.Run("ineligible_click", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jp4", "https://jp4.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jp4", page)
		// The node goes disabled after the observation: the engine
		// eligibility guard refuses before the trusted-input boundary.
		slice3MutateNode(t, fake, sess, "Submit", func(n *fakeDOMNode) { n.enabled = false })
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jp4", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "invalid_params" || res.Error.Dispatch != "none" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		entries := readActionJournal(t, d, bws)
		assertNoRecordFor(t, entries, res.OperationID)
		assertJournalClosed(t, entries, 0)
		fake.mu.Lock()
		dispatched := fake.dispatchCount
		fake.mu.Unlock()
		if dispatched != 0 {
			t.Fatalf("pre-boundary refusal dispatched %d actions", dispatched)
		}
	})

	t.Run("dialog_closed", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jp5", "https://jp5.example:443/")
		d := fakeLastDaemon(t)
		fake.mu.Lock()
		fake.dialog[sess] = engineDialogState{Open: true, Kind: "confirm", Message: "proceed?"}
		fake.mu.Unlock()
		obs := slice3ObserveOne(t, d, bws, "ses_jp5", page)
		if obs.Dialog == nil {
			t.Fatal("dialog missing from observation")
		}
		// The dialog closes itself before the act: the engine refuses
		// pre-effect (errEngineDialogClosed -> stale_ref).
		fake.mu.Lock()
		delete(fake.dialog, sess)
		fake.mu.Unlock()
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jp5", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "dialog", Ref: obs.Dialog.Ref, Decision: "dismiss"}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "stale_ref" || res.Error.Dispatch != "none" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		entries := readActionJournal(t, d, bws)
		assertNoRecordFor(t, entries, res.OperationID)
		assertJournalClosed(t, entries, 0)
	})

	t.Run("dialog_open_non_dialog_action", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jp6", "https://jp6.example:443/")
		d := fakeLastDaemon(t)
		fake.mu.Lock()
		fake.dialog[sess] = engineDialogState{Open: true, Kind: "alert", Message: "hi"}
		fake.mu.Unlock()
		obs := slice3ObserveOne(t, d, bws, "ses_jp6", page)
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jp6", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "session_state" || res.Error.Dispatch != "none" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		entries := readActionJournal(t, d, bws)
		assertNoRecordFor(t, entries, res.OperationID)
		assertJournalClosed(t, entries, 0)
	})
}

// TestSlice3PostBoundaryGuardRefusalsCloseStarted proves a confirmed guard
// refusal from a DISPATCHED fill/select guard closes its persisted started
// phase with the definitive no-effect completion (dispatch=started in the
// Result): no orphan started event, no invented unknown.
func TestSlice3PostBoundaryGuardRefusalsCloseStarted(t *testing.T) {
	t.Run("late_password", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jg1", "https://jg1.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jg1", page)
		fillRef := refByName(t, obs, "textbox", "Search")
		// The field becomes a password field after the observation: the
		// preflight metadata passes, the dispatched in-page guard refuses
		// BEFORE writing (§7 boundary) and routes auth_required (§9).
		slice3MutateNode(t, fake, sess, "Search", func(n *fakeDOMNode) { n.kind = "password" })
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jg1", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "fill", Ref: fillRef, Text: "hunter2"}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" {
			t.Fatalf("late password must be refused: %+v", res.Actions[0])
		}
		if res.Error == nil || res.Error.Reason != "auth_required" || res.Error.Dispatch != "started" || res.Error.Retry != "human" {
			t.Fatalf("error envelope: %+v", res.Error)
		}
		if res.State != "auth_required" || res.ObservationUnavailable != "auth" {
			t.Fatalf("state: %+v", res)
		}
		record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
		if gerr != nil || record.State != "auth_required" || record.Reason != "password_input_refused" {
			t.Fatalf("record: %v %+v", gerr, record)
		}
		fake.mu.Lock()
		_, wrote := fake.filled[102]
		dispatched := fake.dispatchCount
		fake.mu.Unlock()
		if wrote || dispatched != 0 {
			t.Fatalf("password guard must refuse before any write: wrote=%v dispatched=%d", wrote, dispatched)
		}
		entries := entriesForOp(readActionJournal(t, d, bws), res.OperationID)
		if got := phasesOf(entries, res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("late password must close started with completed: %v", got)
		}
		if effects := entries[len(entries)-1].Effects; len(effects) != 1 || effects[0] != "no_observable_change" {
			t.Fatalf("guard refusal completion must record no effect: %v", effects)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	})

	t.Run("guard_rename_fill", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jg2", "https://jg2.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jg2", page)
		fillRef := refByName(t, obs, "textbox", "Search")
		// The accessible name changes after the observation: the dispatched
		// guard's identity recheck refuses (stale) without writing.
		slice3MutateNode(t, fake, sess, "Search", func(n *fakeDOMNode) { n.name = "Renamed" })
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jg2", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "fill", Ref: fillRef, Text: "hello"}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "stale_ref" || res.Error.Dispatch != "started" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		fake.mu.Lock()
		_, wrote := fake.filled[102]
		fake.mu.Unlock()
		if wrote {
			t.Fatal("renamed node must not be written")
		}
		if got := phasesOf(readActionJournal(t, d, bws), res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("guard refusal must close started with completed: %v", got)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	})

	t.Run("guard_ineligible_fill", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jg3", "https://jg3.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jg3", page)
		fillRef := refByName(t, obs, "textbox", "Search")
		slice3MutateNode(t, fake, sess, "Search", func(n *fakeDOMNode) { n.editable = false })
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jg3", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "fill", Ref: fillRef, Text: "hello"}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "invalid_params" || res.Error.Dispatch != "started" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		if got := phasesOf(readActionJournal(t, d, bws), res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("guard refusal must close started with completed: %v", got)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	})

	t.Run("select_guard_rename", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_jg4", "https://jg4.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_jg4", page)
		var sel *obsTargetOutput
		for i := range obs.Targets {
			if obs.Targets[i].Role == "select" && obs.Targets[i].Name == "Color" {
				sel = &obs.Targets[i]
			}
		}
		if sel == nil || len(sel.Options) == 0 {
			t.Fatalf("select target missing: %+v", obs.Targets)
		}
		// Option identities stay valid; the SELECT's own name changes: the
		// dispatched guard's identity recheck refuses post-boundary.
		slice3MutateNode(t, fake, sess, "Color", func(n *fakeDOMNode) { n.name = "Colour" })
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_jg4", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "select", Ref: sel.Ref, OptionRefs: []string{sel.Options[0].Ref}}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "stale_ref" || res.Error.Dispatch != "started" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		if got := phasesOf(readActionJournal(t, d, bws), res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("guard refusal must close started with completed: %v", got)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	})
}

// TestSlice3NoOrphanStartedAcrossOutcomes sweeps the outcome classes of one
// normally returned batch — completion with effects, transition-stopped
// suffix, unknown effect — and the design-sanctioned open-started case
// (a terminal journal write failure AFTER dispatch), asserting after every
// return that no started entry is orphaned except the genuinely unresolved
// post-dispatch one.
func TestSlice3NoOrphanStartedAcrossOutcomes(t *testing.T) {
	t.Run("mixed_batch", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_js1", "https://js1.example:443/")
		d := fakeLastDaemon(t)
		slice3MutateNode(t, fake, sess, "Submit", func(n *fakeDOMNode) { n.behavior = "dialog" })
		obs := slice3ObserveOne(t, d, bws, "ses_js1", page)
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_js1", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{
				{Kind: "fill", Ref: refByName(t, obs, "textbox", "Search"), Text: "x"},
				{Kind: "click", Ref: refByName(t, obs, "button", "Submit")},
				{Kind: "click", Ref: refByName(t, obs, "button", "Later")},
			},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "completed" || res.Actions[1].Status != "completed" || res.Actions[2].Status != "skipped" {
			t.Fatalf("actions: %+v", res.Actions)
		}
		entries := readActionJournal(t, d, bws)
		if got := phasesOf(entries, res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("fill phases: %v", got)
		}
		if got := phasesOf(entries, res.OperationID, 1); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("click phases: %v", got)
		}
		if got := phasesOf(entries, res.OperationID, 2); len(got) != 0 {
			t.Fatalf("skipped suffix must have no events: %v", got)
		}
		assertJournalClosed(t, entries, 0)
	})

	t.Run("unknown_effect", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, sess := slice3Session(t, fake, "ses_js2", "https://js2.example:443/")
		d := fakeLastDaemon(t)
		slice3MutateNode(t, fake, sess, "Submit", func(n *fakeDOMNode) { n.behavior = "unknown" })
		obs := slice3ObserveOne(t, d, bws, "ses_js2", page)
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_js2", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{
				{Kind: "click", Ref: refByName(t, obs, "button", "Submit")},
				{Kind: "click", Ref: refByName(t, obs, "button", "Later")},
			},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "unknown" || res.Error == nil || res.Error.Dispatch != "unknown" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		if got := phasesOf(readActionJournal(t, d, bws), res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "unknown" {
			t.Fatalf("unknown effect must close started with unknown: %v", got)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	})

	t.Run("terminal_write_failure_after_dispatch", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, _ := slice3Session(t, fake, "ses_js3", "https://js3.example:443/")
		d := fakeLastDaemon(t)
		obs := slice3ObserveOne(t, d, bws, "ses_js3", page)
		fs := installFailStore(t, d)
		fs.mu.Lock()
		fs.failPhase = "completed"
		fs.mu.Unlock()
		res, cerr := d.actBrowser(context.Background(), browserActInput{
			BrowserSessionID: bws, SessionID: "ses_js3", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
		})
		if cerr != nil {
			t.Fatalf("act: %v", cerr)
		}
		if res.Actions[0].Status != "unknown" || res.Error == nil || res.Error.Reason != "journal_unavailable" || res.Error.Dispatch != "unknown" {
			t.Fatalf("result: %+v err %+v", res.Actions[0], res.Error)
		}
		// The dispatch genuinely happened and its completion is not
		// durable: this — and only this — may remain started. The session
		// is terminal failed, so recovery reads the open entry as unknown.
		if got := phasesOf(readActionJournal(t, d, bws), res.OperationID, 0); len(got) != 1 || got[0] != "started" {
			t.Fatalf("unjournaled completion must leave exactly the started entry: %v", got)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 1)
		record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
		if gerr != nil || record.State != "failed" {
			t.Fatalf("record must be failed: %v %+v", gerr, record)
		}
		fake.mu.Lock()
		dispatched := fake.dispatchCount
		fake.mu.Unlock()
		if dispatched != 1 {
			t.Fatalf("dispatch count: %d", dispatched)
		}
	})
}

// TestSlice3RecoveryOnlyGenuineDispatchesRemainStarted proves the recovery
// semantics (design §10): after a crash/restart, the ONLY unterminated
// started entry is the genuinely dispatched one; pre-effect refusals
// contributed no record, completed work is closed, startup recovery fails
// the session and never invents terminal browser.action phases.
func TestSlice3RecoveryOnlyGenuineDispatchesRemainStarted(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, sess := slice3Session(t, fake, "ses_jr", "https://jr.example:443/")
	d := fakeLastDaemon(t)
	store := browserBrokerStore(d.cfg.Store)

	// (1) A pre-effect refusal: refused, dispatch none, no execution record.
	obs := slice3ObserveOne(t, d, bws, "ses_jr", page)
	slice3MutateNode(t, fake, sess, "Submit", func(n *fakeDOMNode) { n.enabled = false })
	res1, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_jr", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
	})
	if cerr != nil || res1.Actions[0].Status != "refused" || res1.Error.Dispatch != "none" {
		t.Fatalf("pre-effect refusal: %v %+v", cerr, res1)
	}

	// (2) A successful fill: started+completed.
	obs2 := slice3ObserveOne(t, d, bws, "ses_jr", page)
	res2, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_jr", PageID: page, ObservationID: obs2.ObservationID,
		Actions: []browserAction{{Kind: "fill", Ref: refByName(t, obs2, "textbox", "Search"), Text: "rec"}},
	})
	if cerr != nil || res2.Actions[0].Status != "completed" {
		t.Fatalf("fill: %v %+v", cerr, res2)
	}

	// (3) A simulated crash mid-dispatch: a started entry whose terminal
	// phase was never written (the daemon died after the hook fired).
	if jerr := store.BrowserOperationEvent(bws, "bop_simcrash", "click", "obs_sim", "", "https://jr.example:443", "started", 0, nil); jerr != nil {
		t.Fatalf("simulate crash entry: %v", jerr)
	}
	before := len(readActionJournal(t, d, bws))

	// (4) Daemon death + startup recovery.
	d.browser.mu.Lock()
	d.browser.engines = map[string]*browserSessionOpen{}
	d.browser.mu.Unlock()
	d.recoverBrowserSessionsOnStartup()

	record, gerr := store.GetBrowserSession(bws)
	if gerr != nil || record.State != "failed" || record.Reason != "daemon_restart" {
		t.Fatalf("record after recovery: %v %+v", gerr, record)
	}
	entries := readActionJournal(t, d, bws)
	if len(entries) != before {
		t.Fatalf("recovery must not append browser.action events: %d -> %d", before, len(entries))
	}
	assertNoRecordFor(t, entries, res1.OperationID)
	if got := phasesOf(entries, res2.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
		t.Fatalf("completed work must stay closed: %v", got)
	}
	if got := phasesOf(entries, "bop_simcrash", 0); len(got) != 1 || got[0] != "started" {
		t.Fatalf("the genuinely dispatched entry must remain started exactly once: %v", got)
	}
	// The single open entry is the genuine post-dispatch one: everything
	// else is closed, so recovery/audit reads exactly one unknown.
	assertJournalClosed(t, entries, 1)
}

// TestSlice3NavigateDispatchBoundaryJournaling proves the navigate path
// shares the boundary contract: a pre-send engine failure leaves no
// execution record, a post-send failure closes started with unknown, and a
// started journal failure leaves no gate state behind — the session stays
// usable and the retry journals normally.
func TestSlice3NavigateDispatchBoundaryJournaling(t *testing.T) {
	t.Run("pre_effect_engine_failure_leaves_no_record", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, _, _ := slice3Session(t, fake, "ses_jn1", "https://jn1.example:443/one")
		d := fakeLastDaemon(t)
		before := len(readActionJournal(t, d, bws))
		fake.mu.Lock()
		fake.navPreEffectFail = true
		fake.mu.Unlock()
		_, cerr := d.navigateBrowser(context.Background(), bws, "ses_jn1", "https://jn1.example:443/two")
		if cerr == nil || cerr.Reason != "navigation_blocked" {
			t.Fatalf("navigate: %+v", cerr)
		}
		entries := readActionJournal(t, d, bws)
		if len(entries) != before {
			t.Fatalf("a never-dispatched navigation must leave no record: %d -> %d", before, len(entries))
		}
		assertJournalClosed(t, entries, 0)
		record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
		if gerr != nil || record.State != "failed" {
			t.Fatalf("record must be failed closed: %v %+v", gerr, record)
		}
	})

	t.Run("post_send_failure_closes_unknown", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, _, _ := slice3Session(t, fake, "ses_jn2", "https://jn2.example:443/one")
		d := fakeLastDaemon(t)
		before := len(readActionJournal(t, d, bws))
		fake.mu.Lock()
		fake.failNav = true
		fake.mu.Unlock()
		_, cerr := d.navigateBrowser(context.Background(), bws, "ses_jn2", "https://jn2.example:443/two")
		if cerr == nil || cerr.Reason != "navigation_blocked" {
			t.Fatalf("navigate: %+v", cerr)
		}
		entries := readActionJournal(t, d, bws)
		added := entries[before:]
		if len(added) != 2 || added[0].Phase != "started" || added[1].Phase != "unknown" ||
			added[0].OperationID != added[1].OperationID || added[0].Kind != "navigate" {
			t.Fatalf("post-send failure must close started with unknown: %+v", phases(added))
		}
		assertJournalClosed(t, entries, 0)
		record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
		if gerr != nil || record.State != "failed" {
			t.Fatalf("record must be failed closed: %v %+v", gerr, record)
		}
	})

	t.Run("journal_failure_keeps_session_usable", func(t *testing.T) {
		fake := newFakeBrowserEngine()
		bws, page, _ := slice3Session(t, fake, "ses_jn3", "https://jn3.example:443/one")
		d := fakeLastDaemon(t)
		before := len(readActionJournal(t, d, bws))
		fs := installFailStore(t, d)
		fs.mu.Lock()
		fs.failPhase = "started"
		fs.mu.Unlock()
		_, cerr := d.navigateBrowser(context.Background(), bws, "ses_jn3", "https://jn3.example:443/two")
		if cerr == nil || cerr.Reason != "journal_unavailable" {
			t.Fatalf("navigate: %+v", cerr)
		}
		if entries := readActionJournal(t, d, bws); len(entries) != before {
			t.Fatalf("failed started write must leave no record: %d -> %d", before, len(entries))
		}
		record, gerr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
		if gerr != nil || record.State != "active" {
			t.Fatalf("session must stay active: %v %+v", gerr, record)
		}
		// The hook journals BEFORE admitting the gate: no partial
		// admission state, the current page stays observable.
		if obs := slice3ObserveOne(t, d, bws, "ses_jn3", page); obs == nil {
			t.Fatal("observe after the journal failure must work")
		}
		// The retry journals normally and closes its phases.
		fs.mu.Lock()
		fs.failPhase = ""
		fs.mu.Unlock()
		res, cerr := d.navigateBrowser(context.Background(), bws, "ses_jn3", "https://jn3.example:443/three")
		if cerr != nil {
			t.Fatalf("retry navigate: %v", cerr)
		}
		if got := phasesOf(readActionJournal(t, d, bws), res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
			t.Fatalf("retry must journal started+completed: %v", got)
		}
		assertJournalClosed(t, readActionJournal(t, d, bws), 0)
	})
}

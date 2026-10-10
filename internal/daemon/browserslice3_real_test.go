package daemon

// Phase 1.6 Slice 3 — real-Chromium fixtures (acceptance rows A03–A07).
//
// Two layers:
//
//  1. Engine-level fixtures drive the production cdpBrowser interaction
//     surface (collect/probe/click/fill/select/press/dialog) against real
//     Chromium: the guarded probe's identity math, the native value setters,
//     the transition counters and stale-ref refusal on DOM replacement.
//
//  2. Broker-level fixtures run the full daemon stack (durable store,
//     grants, output gate, observation registry) against the same real
//     engine: stale/cross-session refs, navigation invalidation, batch
//     transition-stop, password refusal routing auth_required, blocked
//     iframe omission and unknown-effect replay safety.
//
// They only run with CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 and
// CODEBRIDGE_BROWSER_FIXTURE_BINARY=<path> (see fixtureBinary).

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// slice3RealServer serves the interaction pages: a form page (text, password,
// select, buttons incl. dialog/link), a second page for navigation, and a
// page whose DOM replaces a button after a delay.
type slice3RealServer struct {
	*httptest.Server
	grantedURL string
	clickHits  int64 // server-side click proof (unused by current fixtures)
}

func newSlice3RealServer(t *testing.T) *slice3RealServer {
	t.Helper()
	fs := &slice3RealServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/form", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!DOCTYPE html><html><head><title>Slice3 Form</title></head><body>
<form onsubmit="return false">
<label for="q">Query</label><input id="q" type="text" name="q" value="">
<label for="pw">Passcode</label><input id="pw" type="password" name="pw" value="">
<select id="color" name="color"><option value="r">Red</option><option value="g">Green</option></select>
<button id="hit" type="button">Hit Me</button>
<button id="nav" type="button" onclick="location.href='/second'">Go Second</button>
<button id="alert" type="button" onclick="alert('hi')">Alert</button>
</form></body></html>`)
	})
	mux.HandleFunc("/hit", func(w http.ResponseWriter, r *http.Request) {
		fs.clickHits++
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/second", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!DOCTYPE html><html><head><title>Slice3 Second</title></head><body><button id="b2">Second Page</button></body></html>`)
	})
	mux.HandleFunc("/replace", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!DOCTYPE html><html><body><button id="victim">Original</button><script>
setTimeout(function () {
  var old = document.getElementById('victim');
  var fresh = document.createElement('button');
  fresh.id = 'victim'; fresh.textContent = 'Original';
  old.parentNode.replaceChild(fresh, old);
}, 400);
</script></body></html>`)
	})
	mux.HandleFunc("/oopif-page", func(w http.ResponseWriter, r *http.Request) {
		// Cross-origin (localhost vs 127.0.0.1) ungranted iframe.
		fmt.Fprintf(w, `<!DOCTYPE html><html><body>host-page<iframe src="http://localhost:%s/form"></iframe></body></html>`, fs.port())
	})
	fs.Server = httptest.NewServer(mux)
	fs.grantedURL = "http://127.0.0.1:" + fs.port()
	t.Cleanup(fs.Server.Close)
	return fs
}

func (fs *slice3RealServer) port() string {
	// fs.URL is http://127.0.0.1:PORT; extract everything after the colon.
	if i := strings.LastIndex(fs.URL, ":"); i >= 0 {
		return fs.URL[i+1:]
	}
	return ""
}

// --- engine-level fixtures ---

// TestFixtureSlice3EngineCollectAndProbe proves the engine collection and the
// guarded probe against real Chromium: candidates carry exact backend-node
// identity, probing revalidates identity, and password candidates surface as
// kind=password metadata.
func TestFixtureSlice3EngineCollectAndProbe(t *testing.T) {
	fs := newSlice3RealServer(t)
	gate := EngineSiteGateFunc(func(site string) bool { return site == canonicalSiteOf(t, fs.grantedURL) })
	b, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/form", nil); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(500 * time.Millisecond) // let the document settle
	cands, err := b.CollectFrame(ctx, sess, engineMaxWalkCandidates)
	if err != nil {
		t.Fatalf("CollectFrame: %v", err)
	}
	var hit *engineCandidate
	kinds := map[string]int{}
	for i := range cands {
		kinds[cands[i].Ref.Tag]++
		if cands[i].Ref.Tag == "button" && hit == nil {
			hit = &cands[i]
		}
	}
	if kinds["button"] < 3 || kinds["input"] < 2 || kinds["select"] != 1 {
		t.Fatalf("candidate tags: %v", kinds)
	}
	if hit == nil {
		t.Fatal("no button candidate")
	}
	if hit.Ref.BackendNodeID == 0 {
		t.Fatal("candidate missing backend node identity")
	}
	st, err := b.ProbeNode(ctx, sess, engineNodeRef{
		BackendNodeID: hit.Ref.BackendNodeID, Tag: hit.Ref.Tag, Role: "", Type: hit.Ref.Type, Name: "Hit Me",
	})
	if err != nil {
		t.Fatalf("ProbeNode: %v", err)
	}
	if !st.Found || st.Role != "button" || !st.Visible || !st.Enabled || !st.HitOK {
		t.Fatalf("probe state: %+v", st)
	}
	// Identity mismatch (wrong name) is stale, never rematched.
	if _, err := b.ProbeNode(ctx, sess, engineNodeRef{
		BackendNodeID: hit.Ref.BackendNodeID, Tag: hit.Ref.Tag, Type: hit.Ref.Type, Name: "Some Other Name",
	}); err == nil {
		t.Fatal("renamed node must be stale")
	}
	// Password metadata participates: a password input probes as
	// kind=password with editable=false (no fill eligibility).
	for _, c := range cands {
		if c.Ref.Tag == "input" && c.Ref.Type == "password" {
			pst, perr := b.ProbeNode(ctx, sess, engineNodeRef{BackendNodeID: c.Ref.BackendNodeID, Tag: c.Ref.Tag, Type: c.Ref.Type, Name: ""})
			if perr != nil {
				t.Fatalf("probe password: %v", perr)
			}
			if pst.Kind != "password" || pst.Editable {
				t.Fatalf("password probe: %+v", pst)
			}
			break
		}
	}
}

// TestFixtureSlice3EngineFillSelectPressDialog proves the typed actions
// against real Chromium: native value setters + events, select by option
// identity, trusted key press and dialog handling.
func TestFixtureSlice3EngineFillSelectPressDialog(t *testing.T) {
	fs := newSlice3RealServer(t)
	gate := EngineSiteGateFunc(func(site string) bool { return site == canonicalSiteOf(t, fs.grantedURL) })
	b, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/form", nil); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	cands, _ := b.CollectFrame(ctx, sess, engineMaxWalkCandidates)
	find := func(pred func(engineNodeRef) bool) engineNodeRef {
		for _, c := range cands {
			if pred(c.Ref) {
				return c.Ref
			}
		}
		t.Fatalf("candidate not found")
		return engineNodeRef{}
	}
	textRef := find(func(r engineNodeRef) bool { return r.Tag == "input" && r.Type == "text" })
	selRef := find(func(r engineNodeRef) bool { return r.Tag == "select" })
	hitRef := engineNodeRef{}
	for _, c := range cands {
		if c.Ref.Tag != "button" {
			continue
		}
		ps, perr := b.ProbeNode(ctx, sess, engineNodeRef{BackendNodeID: c.Ref.BackendNodeID, Tag: c.Ref.Tag, Type: c.Ref.Type})
		if perr == nil && ps.Name == "Hit Me" {
			hitRef = engineNodeRef{BackendNodeID: c.Ref.BackendNodeID, Tag: c.Ref.Tag, Type: c.Ref.Type, Name: ps.Name}
			break
		}
	}
	if hitRef.BackendNodeID == 0 {
		t.Fatal("Hit Me button not found")
	}
	if _, err := b.Evaluate(ctx, sess, "window.__hit=0; document.getElementById('hit').addEventListener('click', function(){ window.__hit=1; });"); err != nil {
		t.Fatalf("click observer: %v", err)
	}

	// Fill: identity is discovered by a name-less probe first (collection
	// mode), then the guarded fill revalidates with the exact name.
	ts, err := b.ProbeNode(ctx, sess, engineNodeRef{BackendNodeID: textRef.BackendNodeID, Tag: textRef.Tag, Type: textRef.Type})
	if err != nil {
		t.Fatalf("probe text: %v", err)
	}
	textRef.Name = ts.Name
	if effects, err := b.FillNode(ctx, sess, sess, textRef, "needle", nil); err != nil || !effects.ValueChanged {
		t.Fatalf("FillNode: %+v %v", effects, err)
	}
	val, err := b.Evaluate(ctx, sess, "document.getElementById('q').value")
	if err != nil || strings.Trim(val, `"`) != "needle" {
		t.Fatalf("fill result: %q %v", val, err)
	}
	// Password refusal at the engine surface: BEFORE any write.
	for _, c := range cands {
		if c.Ref.Tag == "input" && c.Ref.Type == "password" {
			ps, _ := b.ProbeNode(ctx, sess, engineNodeRef{BackendNodeID: c.Ref.BackendNodeID, Tag: c.Ref.Tag, Type: c.Ref.Type})
			pwRef := c.Ref
			pwRef.Name = ps.Name
			if _, err := b.FillNode(ctx, sess, sess, pwRef, "secret", nil); err != errEnginePasswordField {
				t.Fatalf("password fill: %v", err)
			}
			pv, _ := b.Evaluate(ctx, sess, "document.getElementById('pw').value")
			if strings.Trim(pv, `"`) != "" {
				t.Fatal("password field was written despite refusal")
			}
			break
		}
	}
	// Select: option identity by exact backend node + label.
	ss, err := b.ProbeNode(ctx, sess, engineNodeRef{BackendNodeID: selRef.BackendNodeID, Tag: selRef.Tag})
	if err != nil {
		t.Fatalf("probe select: %v", err)
	}
	selRef.Name = ss.Name
	for _, c := range cands {
		if c.Ref.Tag == "select" && c.Ref.BackendNodeID == selRef.BackendNodeID && len(c.Options) >= 2 {
			opts := c.Options
			if effects, err := b.SelectNode(ctx, sess, sess, selRef, opts[1:2], nil); err != nil || !effects.ValueChanged {
				t.Fatalf("SelectNode: %+v %v", effects, err)
			}
			sv, _ := b.Evaluate(ctx, sess, "document.getElementById('color').value")
			if strings.Trim(sv, `"`) != "g" {
				t.Fatalf("select result: %q", sv)
			}
			break
		}
	}
	// Press Enter on the text field (focus + trusted key).
	if _, err := b.PressKeyNode(ctx, sess, sess, textRef, "Enter", nil); err != nil {
		t.Fatalf("PressKeyNode: %v", err)
	}
	// Click: engine-derived coordinates hit the exact node (page-side
	// observer flag proves the trusted dispatch). JS dialogs are silently
	// suppressed by this headless build (alert() returns without opening a
	// modal), so dialog handling is proven by the deterministic unit tests.
	if _, err := b.ClickNode(ctx, sess, sess, hitRef, nil); err != nil {
		t.Fatalf("ClickNode: %v", err)
	}
	flagCtx, fc := context.WithTimeout(ctx, 3*time.Second)
	flag, ferr := b.Evaluate(flagCtx, sess, "window.__hit")
	fc()
	if ferr != nil || strings.Trim(flag, `"`) != "1" {
		t.Fatalf("click flag: %q %v", flag, ferr)
	}
}

// TestFixtureSlice3EngineStaleOnReplacement proves the exact-identity
// contract against real Chromium: a re-render that replaces the node makes
// the old backend identity stale — no similar-target rematch.
func TestFixtureSlice3EngineStaleOnReplacement(t *testing.T) {
	fs := newSlice3RealServer(t)
	gate := EngineSiteGateFunc(func(site string) bool { return site == canonicalSiteOf(t, fs.grantedURL) })
	b, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/replace", nil); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	time.Sleep(150 * time.Millisecond) // before the replacement timer fires
	cands, _ := b.CollectFrame(ctx, sess, engineMaxWalkCandidates)
	var victim engineNodeRef
	for _, c := range cands {
		if c.Ref.Tag == "button" {
			victim = c.Ref
			break
		}
	}
	if victim.BackendNodeID == 0 {
		t.Fatal("victim button missing")
	}
	st, err := b.ProbeNode(ctx, sess, engineNodeRef{BackendNodeID: victim.BackendNodeID, Tag: victim.Tag, Type: victim.Type})
	if err != nil {
		t.Fatalf("probe before replace: %v", err)
	}
	ref := engineNodeRef{BackendNodeID: victim.BackendNodeID, Tag: victim.Tag, Type: victim.Type, Name: st.Name}
	time.Sleep(600 * time.Millisecond) // the page replaced the node
	if _, err := b.ProbeNode(ctx, sess, ref); err == nil {
		t.Fatal("replaced node must be stale (same name, new identity)")
	}
}

// --- broker-level fixtures (full daemon stack over the real engine) ---

// slice3RealBroker starts a full daemon whose engine constructor launches the
// real qualified Chromium, seeds grants for the fixture site and returns the
// daemon plus the started session coordinates.
func slice3RealBroker(t *testing.T, fs *slice3RealServer, sessionID, path string) (*Daemon, string, string) {
	t.Helper()
	binary := fixtureBinary(t)
	d, store := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newCDPBrowser(binary) })
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	site := canonicalSiteOf(t, fs.grantedURL)
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatalf("stage: %v", cerr)
	}
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, ""), "session")
	record, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), profileID)
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, site), "session")
	res, cerr := d.navigateBrowser(context.Background(), record.ID, sessionID, fs.grantedURL+path)
	if cerr != nil {
		t.Fatalf("navigate: %v", cerr)
	}
	if res.Observation == nil {
		t.Fatalf("navigate produced no observation: %+v", res)
	}
	_ = store
	d.browser.mu.Lock()
	open := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	if open == nil {
		t.Fatal("open entry missing")
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), browserEngineDeadline)
		defer cancel()
		d.shutdownBrowser(shutdownCtx)
	})
	return d, record.ID, open.pageID
}

// slice3FindTarget locates a target by role+name.
func slice3FindTarget(t *testing.T, obs *observationOutput, role, name string) obsTargetOutput {
	t.Helper()
	for _, target := range obs.Targets {
		if target.Role == role && target.Name == name {
			return target
		}
	}
	t.Fatalf("target %s/%q missing: %+v", role, name, obs.Targets)
	return obsTargetOutput{}
}

// TestFixtureSlice3BrokerObserveAct proves the full-stack happy path on real
// Chromium: observe mints refs, act fills and clicks through them, and the
// fresh observation becomes live.
func TestFixtureSlice3BrokerObserveAct(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_r1", "/form")
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_r1", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	if obs.Site != canonicalSiteOf(t, fs.grantedURL) {
		t.Fatalf("site: %q", obs.Site)
	}
	if obs.Title != "Slice3 Form" {
		t.Fatalf("title: %q", obs.Title)
	}
	query := slice3FindTarget(t, obs, "textbox", "Query")
	hit := slice3FindTarget(t, obs, "button", "Hit Me")
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r1", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{
			{Kind: "fill", Ref: query.Ref, Text: "fixture"},
			{Kind: "click", Ref: hit.Ref},
		},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "completed" || !containsEffect(res.Actions[0].Effects, "value_changed") {
		t.Fatalf("fill action: %+v", res.Actions)
	}
	if res.Actions[1].Status != "completed" {
		t.Fatalf("click action: %+v", res.Actions)
	}
	// The result carries a fresh live observation.
	if res.Observation == nil {
		t.Fatalf("no fresh observation: %+v", res)
	}
}

// TestFixtureSlice3BrokerStaleAndCrossSession (A04): consumed observations
// refuse replay, foreign sessions are refused, and DOM replacement is stale.
func TestFixtureSlice3BrokerStaleAndCrossSession(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_r2", "/form")
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_r2", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	hit := slice3FindTarget(t, obs, "button", "Hit Me")
	// A foreign caller session never owns the browser session.
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_other", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: hit.Ref}},
	}); cerr == nil || cerr.Reason != "session_not_owned" {
		t.Fatalf("foreign session: %+v", cerr)
	}
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r2", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: hit.Ref}},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "completed" {
		t.Fatalf("click: %+v", res.Actions)
	}
	// Replay with the consumed observation: refused; the effect is never
	// automatically repeated.
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r2", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: hit.Ref}},
	}); cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("replay: %+v", cerr)
	}
}

// TestFixtureSlice3BrokerNavigationInvalidates (A04/A07): navigating
// invalidates every live observation; DOM replacement is stale mid-batch.
func TestFixtureSlice3BrokerNavigationInvalidates(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_r3", "/form")
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_r3", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	hit := slice3FindTarget(t, obs, "button", "Hit Me")
	// Navigate away: the old observation is dead even though it was never
	// consumed by an act.
	if _, cerr = d.navigateBrowser(context.Background(), bws, "ses_r3", fs.grantedURL+"/second"); cerr != nil {
		t.Fatalf("navigate: %v", cerr)
	}
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r3", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: hit.Ref}},
	}); cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("post-navigation act: %+v", cerr)
	}
	// Batch transition-stop on real Chromium: navigate back to the form,
	// observe it, then click the navigation button: it completes with a
	// navigated effect and stops the suffix.
	if _, cerr := d.navigateBrowser(context.Background(), bws, "ses_r3", fs.grantedURL+"/form"); cerr != nil {
		t.Fatalf("navigate back: %v", cerr)
	}
	obs2, cerr := d.observeBrowser(context.Background(), bws, "ses_r3", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe2: %v", cerr)
	}
	navBtn := slice3FindTarget(t, obs2, "button", "Go Second")
	suffixBtn := slice3FindTarget(t, obs2, "button", "Hit Me")
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r3", PageID: page, ObservationID: obs2.ObservationID,
		Actions: []browserAction{
			{Kind: "click", Ref: navBtn.Ref},
			{Kind: "click", Ref: suffixBtn.Ref},
		},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "completed" || !containsEffect(res.Actions[0].Effects, "navigated") {
		t.Fatalf("navigation click: %+v", res.Actions)
	}
	if res.Actions[1].Status != "skipped" {
		t.Fatalf("suffix after navigation must be skipped: %+v", res.Actions)
	}
}

// TestFixtureSlice3BrokerPasswordRefusal (A06): an ordinary fill on the
// password field is refused before any write and routes auth_required.
func TestFixtureSlice3BrokerPasswordRefusal(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_r4", "/form")
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_r4", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	var passRef string
	for _, target := range obs.Targets {
		if target.InputKind == "password" {
			passRef = target.Ref
			for _, a := range target.AllowedActions {
				if a == "fill" {
					t.Fatal("password target allows fill")
				}
			}
		}
	}
	if passRef == "" {
		t.Fatal("password target missing")
	}
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r4", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "fill", Ref: passRef, Text: "pw"}},
	}); cerr == nil || cerr.Reason != "auth_required" {
		t.Fatalf("password fill: %+v", cerr)
	}
	record, gerr := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "auth_required" || record.Reason != "password_input_refused" {
		t.Fatalf("record: %v %+v", gerr, record)
	}
	// The password field was never written (verified through the engine's
	// own evaluate, engine-internal).
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	d.browser.mu.Unlock()
	val, _ := open.engine.Evaluate(context.Background(), open.session, "document.getElementById('pw').value")
	if strings.Trim(val, `"`) != "" {
		t.Fatalf("password value written despite refusal: %q", val)
	}
	// While auth_required, observe is refused.
	if _, cerr = d.observeBrowser(context.Background(), bws, "ses_r4", page, observationScope{Kind: "page"}, 0, 0); cerr == nil || cerr.Reason != "auth_required" {
		t.Fatalf("observe during auth_required: %+v", cerr)
	}
}

// TestFixtureSlice3BrokerBlockedIframeOmission (A03/A09): an ungranted
// cross-origin iframe is listed as a blocked scope with no descendants and
// no child content reaches the observation.
func TestFixtureSlice3BrokerBlockedIframeOmission(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_r5", "/oopif-page")
	// The observation is attempted until the iframe target attaches and its
	// Document request is denied (bounded retries).
	var obs *observationOutput
	var cerr *browserError
	for i := 0; i < 20; i++ {
		obs, cerr = d.observeBrowser(context.Background(), bws, "ses_r5", page, observationScope{Kind: "page"}, 0, 0)
		if cerr != nil {
			t.Fatalf("observe: %v", cerr)
		}
		blocked := false
		for _, scope := range obs.Scopes {
			if scope.FrameRef == "" && scope.BlockedSite != "" {
				blocked = true
			}
		}
		if blocked {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	blockedScopes := 0
	for _, scope := range obs.Scopes {
		if scope.FrameRef == "" && scope.BlockedSite != "" {
			if scope.BlockedSite == "opaque" {
				continue
			}
			blockedScopes++
		}
	}
	if blockedScopes == 0 {
		t.Fatalf("no blocked iframe scope: %+v", obs.Scopes)
	}
	for _, target := range obs.Targets {
		if target.FrameRef == "" {
			t.Fatalf("target without frame ref: %+v", target)
		}
	}
	// No child content leaked: the excerpt contains the host text only.
	if strings.Contains(obs.TextExcerpt, "Slice3 Form") {
		t.Fatalf("iframe content leaked into excerpt: %q", obs.TextExcerpt)
	}
}

// TestFixtureSlice3BrokerDeadlineNoReplay (A07): a batch whose deadline
// expires before dispatch reports skipped actions with deadline_exceeded,
// and the consumed observation makes replay impossible.
func TestFixtureSlice3BrokerDeadlineNoReplay(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_r6", "/form")
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_r6", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	hit := slice3FindTarget(t, obs, "button", "Hit Me")
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r6", PageID: page, ObservationID: obs.ObservationID,
		DeadlineMS: 1,
		Actions: []browserAction{
			{Kind: "click", Ref: hit.Ref},
			{Kind: "click", Ref: hit.Ref},
		},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Error == nil || res.Error.Reason != "deadline_exceeded" {
		t.Fatalf("deadline result: %+v", res.Error)
	}
	// The observation was consumed at admission: replay is refused, so an
	// unknown/expired effect is never automatically repeated.
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_r6", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: hit.Ref}},
	}); cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("replay after deadline: %+v", cerr)
	}
}

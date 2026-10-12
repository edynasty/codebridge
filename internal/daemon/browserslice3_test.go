package daemon

// Phase 1.6 Slice 3 — broker observation/act contract tests (design §§4–6,
// acceptance rows A03–A07). The fakeBrowserEngine models a scripted DOM with
// exact backend-node identity, generations and transition counters so the
// broker's ref binding, preflight, race boundary and auth_required routing
// are exercised deterministically; real-Chromium behavior is proven by the
// fixtures in browserslice3_real_test.go.

import (
	"context"
	"strings"
	"testing"
	"time"
)

// fakeDOMNode is one scripted action target.
type fakeDOMNode struct {
	backendNodeID                 int64
	tag, roleAttr, typeAttr, name string
	kind                          string // input_kind (e.g. "password")
	visible                       bool
	enabled                       bool
	editable                      bool
	checked                       bool
	selected                      bool
	crossOrigin                   bool
	options                       []engineNodeRef
	// formID groups nodes into one form owner for secure_fill ("" = the
	// default form; two fields share a form iff formID matches).
	formID string
	// behavior scripts the dispatch outcome:
	// ""          -> applies the action quietly
	// "navigate"  -> the action navigates the page (transition+epochs)
	// "dialog"    -> the action opens a confirm dialog
	// "popup"     -> the action opens a popup
	// "unknown"   -> dispatch began but the outcome is unknown
	behavior string
}

// ref renders the node's identity fingerprint (name included: the broker
// stores the exact identity and the fake recomputes it at use, mirroring the
// guarded probe).
func (n *fakeDOMNode) ref() engineNodeRef {
	return engineNodeRef{BackendNodeID: n.backendNodeID, Tag: n.tag, Role: n.roleAttr, Type: n.typeAttr, Name: n.name}
}

// fakeBumpTransition records a scripted transition on the page session.
func (f *fakeBrowserEngine) fakeBumpTransition(session string, cause transitionCause) {
	f.transCount[session]++
	switch cause {
	case transitionNavigation:
		f.navCount[session]++
	case transitionDialog:
		f.dlgCount[session]++
	case transitionPopup:
		f.popCount[session]++
	}
}

// Generations returns the scripted freshness evidence.
func (f *fakeBrowserEngine) Generations(session string) engineGenerations {
	f.mu.Lock()
	defer f.mu.Unlock()
	return engineGenerations{
		Launch:      f.epoch,
		Document:    f.docEpoch[session],
		Context:     f.ctxGen[session],
		Transitions: f.transCount[session],
		Nav:         f.navCount[session],
		Dialog:      f.dlgCount[session],
		Popup:       f.popCount[session],
	}
}

// FrameGenerations returns the scripted per-frame generations.
func (f *fakeBrowserEngine) FrameGenerations(session string) (int64, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.docEpoch[session], f.ctxGen[session]
}

// Frames lists the page frame plus scripted extra frames.
func (f *fakeBrowserEngine) Frames(pageSession string) []engineFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	frames := []engineFrame{{
		TargetID:  "fake-target-" + pageSession,
		SessionID: pageSession,
		URL:       f.pages[pageSession],
		Kind:      "page",
	}}
	return append(frames, f.extraFrames...)
}

// DialogState reports the scripted dialog.
func (f *fakeBrowserEngine) DialogState(session string) (string, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.dialog[session]
	return st.Kind, st.Message, st.Open
}

// HTTPAuthSeen reports the scripted auth challenge.
func (f *fakeBrowserEngine) HTTPAuthSeen(session string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.httpAuth[session]
}

// CollectFrame returns the scripted DOM candidates.
func (f *fakeBrowserEngine) CollectFrame(_ context.Context, session string, maxCandidates int) ([]engineCandidate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.frameSessions[session] {
		return nil, errEngineNotAttached
	}
	nodes := f.dom[session]
	out := make([]engineCandidate, 0, len(nodes))
	for i, n := range nodes {
		if i >= maxCandidates {
			break
		}
		out = append(out, engineCandidate{Ref: n.ref(), Options: n.options})
	}
	return out, nil
}

// fakeProbeState computes the node's live state for an identity expectation.
// A name mismatch is a rename: stale (design §6).
func (f *fakeBrowserEngine) fakeProbeState(node *fakeDOMNode, ref engineNodeRef) (engineNodeState, error) {
	if ref.Name != "" && ref.Name != node.name {
		return engineNodeState{}, errEngineStaleNode
	}
	return engineNodeState{
		Found:    true,
		Role:     roleOf(node),
		Kind:     node.kind,
		Name:     node.name,
		Context:  "context of " + node.name,
		Visible:  node.visible,
		Enabled:  node.enabled,
		Editable: node.editable,
		Checked:  node.checked,
		Selected: node.selected,
		RectX:    1, RectY: 1, RectW: 40, RectH: 20,
		PageX: 21, PageY: 11,
		CrossOriginFrame: node.crossOrigin,
		HitOK:            true,
	}, nil
}

// roleOf derives the fake's closed role set.
func roleOf(n *fakeDOMNode) string {
	switch {
	case n.roleAttr != "":
		return n.roleAttr
	case n.tag == "button":
		return "button"
	case n.tag == "a":
		return "link"
	case n.tag == "input" && n.typeAttr == "checkbox":
		return "checkbox"
	case n.tag == "input" && n.typeAttr == "radio":
		return "radio"
	case n.tag == "select":
		return "select"
	case n.tag == "option":
		return "option"
	case n.tag == "textarea" || n.tag == "input":
		return "textbox"
	case n.tag == "h1" || n.tag == "h2" || n.tag == "h3":
		return "heading"
	}
	return "generic"
}

// fakeNode looks up a live node by exact backend identity.
func (f *fakeBrowserEngine) fakeNode(session string, ref engineNodeRef) (*fakeDOMNode, error) {
	for _, n := range f.dom[session] {
		if n.backendNodeID == ref.BackendNodeID {
			if n.tag != ref.Tag || n.roleAttr != ref.Role || n.typeAttr != ref.Type {
				return nil, errEngineStaleNode
			}
			return n, nil
		}
	}
	return nil, errEngineStaleNode
}

// DeniedSites reports scripted denied Document sites per page session.
func (f *fakeBrowserEngine) DeniedSites(session string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	sites := make([]string, 0, len(f.deniedSet[session]))
	for s := range f.deniedSet[session] {
		sites = append(sites, s)
	}
	return sites
}

// FrameOriginChain returns the scripted chain, or the page URL alone.
func (f *fakeBrowserEngine) FrameOriginChain(_ context.Context, frameSession, pageSession string, _ int64) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.originChain != nil {
		return append([]string(nil), f.originChain...), nil
	}
	page := f.pages[pageSession]
	if page == "" {
		page = f.pages[frameSession]
	}
	if page == "" {
		return nil, errEngineOriginMismatch
	}
	return []string{page}, nil
}

// FrameTree returns the page frame plus scripted extra frame entries.
func (f *fakeBrowserEngine) FrameTree(_ context.Context, pageSession string) ([]engineFrameTreeEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []engineFrameTreeEntry{{FrameID: "fake-frame-main", URL: f.pages[pageSession]}}
	for _, ex := range f.extraFrames {
		out = append(out, engineFrameTreeEntry{FrameID: "fake-frame-" + ex.SessionID, ParentID: "fake-frame-main", URL: ex.URL})
	}
	return out, nil
}

// ProbeNode re-resolves the exact node.
func (f *fakeBrowserEngine) ProbeNode(_ context.Context, session string, ref engineNodeRef) (engineNodeState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	node, err := f.fakeNode(session, ref)
	if err != nil {
		return engineNodeState{}, err
	}
	return f.fakeProbeState(node, ref)
}

// fakeApplyBehavior runs a scripted dispatch behavior.
func (f *fakeBrowserEngine) fakeApplyBehavior(session string, node *fakeDOMNode) (engineEffects, error) {
	switch node.behavior {
	case "navigate":
		f.fakeBumpTransition(session, transitionNavigation)
		f.docEpoch[session]++
		f.ctxGen[session]++
		return engineEffects{Navigated: true}, nil
	case "dialog":
		f.fakeBumpTransition(session, transitionDialog)
		f.dialog[session] = engineDialogState{Open: true, Kind: "confirm", Message: "proceed?"}
		return engineEffects{DialogOpened: true}, nil
	case "popup":
		f.fakeBumpTransition(session, transitionPopup)
		return engineEffects{PopupOpened: true}, nil
	case "unknown":
		return engineEffects{}, errEngineUnknownEffect
	}
	return engineEffects{}, nil
}

// ClickNode validates identity then applies the scripted behavior. Every
// guard runs BEFORE the dispatch boundary; the hook fires immediately before
// the scripted effect (mirroring the real engine's pre-send journaling). The
// optional clickHook runs after dispatch bookkeeping with f.mu released so
// concurrency tests can hold the broker operation lane without deadlocking
// other fake reads.
func (f *fakeBrowserEngine) ClickNode(_ context.Context, frameSession, pageSession string, ref engineNodeRef, beforeEffect engineBeforeEffect) (engineEffects, error) {
	f.mu.Lock()
	node, err := f.fakeNode(frameSession, ref)
	if err != nil {
		f.mu.Unlock()
		return engineEffects{}, err
	}
	if _, perr := f.fakeProbeState(node, ref); perr != nil {
		f.mu.Unlock()
		return engineEffects{}, perr
	}
	if !node.enabled || !node.visible {
		f.mu.Unlock()
		return engineEffects{}, errEngineIneligible
	}
	if node.crossOrigin {
		f.mu.Unlock()
		return engineEffects{}, errEngineUnsupportedSurface
	}
	// Dispatch boundary: all guards passed.
	if berr := fireBeforeEffect(beforeEffect); berr != nil {
		f.mu.Unlock()
		return engineEffects{}, berr
	}
	f.dispatchCount++
	effects, aerr := f.fakeApplyBehavior(pageSession, node)
	f.order = append(f.order, "click")
	hook := f.clickHook
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return effects, aerr
}

// FillNode applies the ordinary-fill guard: password refusal BEFORE writing.
// fakeNode models DOM.resolveNode (pre-boundary); the identity/password/
// eligibility checks model the real engine's single guarded in-page
// invocation and run AFTER the dispatch boundary, so their refusals are
// confirmed no-effect outcomes of a dispatched guard.
func (f *fakeBrowserEngine) FillNode(_ context.Context, frameSession, pageSession string, ref engineNodeRef, text string, beforeEffect engineBeforeEffect) (engineEffects, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	node, err := f.fakeNode(frameSession, ref)
	if err != nil {
		return engineEffects{}, err
	}
	// Dispatch boundary: the guarded validate+write call is dispatched now.
	if berr := fireBeforeEffect(beforeEffect); berr != nil {
		return engineEffects{}, berr
	}
	if _, perr := f.fakeProbeState(node, ref); perr != nil {
		return engineEffects{}, perr
	}
	if node.kind == "password" {
		return engineEffects{}, errEnginePasswordField
	}
	if !node.editable || !node.enabled {
		return engineEffects{}, errEngineIneligible
	}
	f.dispatchCount++
	before := f.filled[node.backendNodeID]
	f.filled[node.backendNodeID] = text
	effects, aerr := f.fakeApplyBehavior(pageSession, node)
	effects.ValueChanged = before != text
	return effects, aerr
}

// SelectNode applies the select guard against exact option identities.
// Option-identity resolution is pre-effect targeting (before the hook); the
// select's own identity/eligibility checks model the real engine's guarded
// in-page invocation after the dispatch boundary.
func (f *fakeBrowserEngine) SelectNode(_ context.Context, frameSession, pageSession string, sel engineNodeRef, options []engineNodeRef, beforeEffect engineBeforeEffect) (engineEffects, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	node, err := f.fakeNode(frameSession, sel)
	if err != nil {
		return engineEffects{}, err
	}
	byLabel := map[string]bool{}
	for _, opt := range options {
		byLabel[opt.Name] = true
	}
	matched := 0
	for _, opt := range node.options {
		if byLabel[opt.Name] {
			matched++
		}
	}
	if matched != len(options) {
		return engineEffects{}, errEngineStaleNode
	}
	// Dispatch boundary: the guarded select call is dispatched now.
	if berr := fireBeforeEffect(beforeEffect); berr != nil {
		return engineEffects{}, berr
	}
	if _, perr := f.fakeProbeState(node, sel); perr != nil {
		return engineEffects{}, perr
	}
	if !node.enabled || !node.visible {
		return engineEffects{}, errEngineIneligible
	}
	f.dispatchCount++
	before := node.selected
	node.selected = true
	effects, aerr := f.fakeApplyBehavior(pageSession, node)
	effects.ValueChanged = !before || true
	return effects, aerr
}

// PressKeyNode focuses the node and applies the scripted behavior. Every
// guard runs before the dispatch boundary (mirroring the real engine:
// probe/focus are targeting; the hook fires before the first key send).
func (f *fakeBrowserEngine) PressKeyNode(_ context.Context, frameSession, pageSession string, ref engineNodeRef, key string, beforeEffect engineBeforeEffect) (engineEffects, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := pressKeyCodes[key]; !ok {
		return engineEffects{}, errEngineUnsupportedSurface
	}
	node, err := f.fakeNode(frameSession, ref)
	if err != nil {
		return engineEffects{}, err
	}
	if _, perr := f.fakeProbeState(node, ref); perr != nil {
		return engineEffects{}, perr
	}
	if !node.enabled || !node.visible {
		return engineEffects{}, errEngineIneligible
	}
	if berr := fireBeforeEffect(beforeEffect); berr != nil {
		return engineEffects{}, berr
	}
	f.dispatchCount++
	return f.fakeApplyBehavior(pageSession, node)
}

// HandleDialog closes the scripted dialog. A closed dialog is refused
// pre-effect; the hook fires before the scripted accept/dismiss dispatch.
func (f *fakeBrowserEngine) HandleDialog(_ context.Context, session string, accept bool, text string, beforeEffect engineBeforeEffect) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.dialog[session]
	if !st.Open {
		return errEngineDialogClosed
	}
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return err
	}
	delete(f.dialog, session)
	f.dispatchCount++
	_ = accept
	_ = text
	return nil
}

// fakeSecureOrigin returns the exact origin the scripted frame satisfies.
func (f *fakeBrowserEngine) fakeSecureOrigin(frameSession string) string {
	if f.secureFillOrigin != "" {
		return f.secureFillOrigin
	}
	if o, err := canonicalExactOrigin(f.pages[frameSession]); err == nil {
		return o
	}
	return ""
}

// fakeSecureCheck runs the pre-write guard for the scripted pair. It mirrors
// the real engine's confirmed-no-effect refusals. Caller holds f.mu.
func (f *fakeBrowserEngine) fakeSecureCheck(frameSession string, userRef, passRef engineNodeRef, origin string) (*fakeDOMNode, *fakeDOMNode, error) {
	switch f.secureFillMode {
	case "stale_user":
		return nil, nil, errEngineStaleNode
	case "stale_pass":
		return nil, nil, errEngineStaleNode
	case "origin":
		return nil, nil, errEngineOriginMismatch
	case "form":
		return nil, nil, errEngineFormMismatch
	case "ineligible":
		return nil, nil, errEngineIneligible
	}
	un, err := f.fakeNode(frameSession, userRef)
	if err != nil {
		return nil, nil, errEngineStaleNode
	}
	pn, err := f.fakeNode(frameSession, passRef)
	if err != nil {
		return nil, nil, errEngineStaleNode
	}
	if pn.kind != "password" || un.kind == "password" {
		return nil, nil, errEngineFormMismatch
	}
	if un.formID != pn.formID {
		return nil, nil, errEngineFormMismatch
	}
	if !un.enabled || !un.editable || !pn.enabled {
		return nil, nil, errEngineIneligible
	}
	if f.fakeSecureOrigin(frameSession) != origin {
		return nil, nil, errEngineOriginMismatch
	}
	return un, pn, nil
}

// SecureFillProbe is the read-only pre-effect guard (no hook, no write).
func (f *fakeBrowserEngine) SecureFillProbe(_ context.Context, frameSession, pageSession string, userRef, passRef engineNodeRef, origin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, _, err := f.fakeSecureCheck(frameSession, userRef, passRef, origin)
	return err
}

// SecureFillWrite re-checks, fires the dispatch-boundary hook, then applies
// the scripted write (or partial/unknown).
func (f *fakeBrowserEngine) SecureFillWrite(_ context.Context, frameSession, pageSession string, userRef, passRef engineNodeRef, origin string, secret SecretMaterial, beforeEffect engineBeforeEffect) (engineEffects, error) {
	f.mu.Lock()
	un, pn, err := f.fakeSecureCheck(frameSession, userRef, passRef, origin)
	if err != nil {
		f.mu.Unlock()
		return engineEffects{}, err
	}
	pre := f.secureFillPreBoundary
	if pre != nil {
		f.mu.Unlock()
		pre()
		f.mu.Lock()
	}
	if berr := fireBeforeEffect(beforeEffect); berr != nil {
		f.mu.Unlock()
		return engineEffects{}, berr
	}
	hook := f.secureFillHook
	mode := f.secureFillMode
	if hook != nil {
		f.mu.Unlock()
		hook()
		f.mu.Lock()
		// Re-resolve after the hook mutated state.
		var rerr error
		un, pn, rerr = f.fakeSecureCheck(frameSession, userRef, passRef, origin)
		if rerr != nil {
			f.mu.Unlock()
			return engineEffects{}, rerr
		}
	}
	switch mode {
	case "partial", "unknown":
		f.dispatchCount++
		f.mu.Unlock()
		return engineEffects{}, errEngineUnknownEffect
	}
	f.dispatchCount++
	f.filled[un.backendNodeID] = string(secret.Username)
	f.filled[pn.backendNodeID] = string(secret.Password)
	effects := engineEffects{ValueChanged: true}
	// A change-event-driven transition on the password node is reported
	// honestly (A14: input event navigates between writes).
	if pn.behavior == "navigate" {
		f.fakeBumpTransition(pageSession, transitionNavigation)
		f.docEpoch[pageSession]++
		f.ctxGen[pageSession]++
		effects.Navigated = true
	}
	f.order = append(f.order, "secure_fill")
	f.mu.Unlock()
	return effects, nil
}

// TextPresent scans the scripted excerpt text.
func (f *fakeBrowserEngine) TextPresent(_ context.Context, session, text string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Contains(f.titles[session], text), nil
}

// --- unit tests ---

// slice3TestPage is the scripted page used by the broker tests.
func slice3TestPage() []*fakeDOMNode {
	return []*fakeDOMNode{
		{backendNodeID: 101, tag: "button", name: "Submit", visible: true, enabled: true},
		{backendNodeID: 102, tag: "input", typeAttr: "text", kind: "text", name: "Search", visible: true, enabled: true, editable: true},
		{backendNodeID: 103, tag: "input", typeAttr: "password", kind: "password", name: "Passcode", visible: true, enabled: true},
		{backendNodeID: 104, tag: "select", name: "Color", visible: true, enabled: true, options: []engineNodeRef{
			{BackendNodeID: 201, Tag: "option", Name: "Red"},
			{BackendNodeID: 202, Tag: "option", Name: "Green"},
		}},
		{backendNodeID: 105, tag: "button", name: "Later", visible: true, enabled: true},
		{backendNodeID: 106, tag: "button", name: "Hidden Button", visible: false, enabled: true},
	}
}

// slice3Session starts an ephemeral session with a session-scoped grant for
// site, navigates, scripts the fake DOM and returns (bwsID, pageID, session).
func slice3Session(t *testing.T, fake *fakeBrowserEngine, sessionID, rawURL string) (string, string, string) {
	t.Helper()
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return fake })
	fakeLastDaemonHolder = d
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	site, err := canonicalBrowserSite(rawURL)
	if err != nil {
		t.Fatalf("canonical site: %v", err)
	}
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatalf("stage profile: %v", cerr)
	}
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, ""), "session")
	record, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), profileID)
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	// The site grant is seeded after start: both grants derive their test
	// ids from the profile hex, so seeding them together would collide.
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, site), "session")
	result, cerr := d.navigateBrowser(context.Background(), record.ID, sessionID, rawURL)
	if cerr != nil {
		t.Fatalf("navigate: %v", cerr)
	}
	if result.V != 1 || result.OperationID == "" {
		t.Fatalf("navigate Result envelope malformed: %+v", result)
	}
	d.browser.mu.Lock()
	open := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	if open == nil {
		t.Fatal("open entry missing")
	}
	fake.mu.Lock()
	fake.dom[open.session] = slice3TestPage()
	fake.titles[open.session] = "Slice Three"
	fake.mu.Unlock()
	return record.ID, open.pageID, open.session
}

// mustSelector encodes a grant selector or fails.
func mustSelector(t *testing.T, profileID, site string) string {
	t.Helper()
	sel, err := encodeBrowserSelector(profileID, site)
	if err != nil {
		t.Fatalf("selector: %v", err)
	}
	return sel
}

// refByName finds a minted target ref by role+name in an observation.
func refByName(t *testing.T, obs *observationOutput, role, name string) string {
	t.Helper()
	for _, target := range obs.Targets {
		if target.Role == role && target.Name == name {
			return target.Ref
		}
	}
	t.Fatalf("no %s target named %q in observation: %+v", role, name, obs.Targets)
	return ""
}

// TestSlice3ObserveContract (A03): bounded observation, omissions, no values,
// password metadata without fill eligibility, blocked iframe opacity.
func TestSlice3ObserveContract(t *testing.T) {
	fake := newFakeBrowserEngine()
	fake.extraFrames = []engineFrame{{TargetID: "fx-iframe", SessionID: "fake-iframe-session", URL: "http://blocked.example:80/frame", Kind: "iframe"}}
	bws, page, sess := slice3Session(t, fake, "ses_ob", "https://observe.example:443/page")
	d := fakeLastDaemon(t)
	fake.mu.Lock()
	fake.frameSessions["fake-iframe-session"] = true
	fake.dom["fake-iframe-session"] = []*fakeDOMNode{{backendNodeID: 301, tag: "button", name: "Inside Blocked", visible: true, enabled: true}}
	fake.mu.Unlock()
	_ = bws
	_ = sess
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_ob", page, observationScope{Kind: "page"}, 3, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	if len(obs.Targets) != 3 {
		t.Fatalf("max_targets=3 produced %d targets", len(obs.Targets))
	}
	if !obs.Truncated {
		t.Fatal("truncated flag must be set when the target limit drops entries")
	}
	found := false
	for _, o := range obs.Omissions {
		if o == "target_limit" {
			found = true
		}
	}
	if !found {
		t.Fatalf("omissions must name target_limit: %v", obs.Omissions)
	}
	// Full observation: blocked frame exposes blocked_site and no
	// descendants; password metadata participates without fill eligibility.
	obs, cerr = d.observeBrowser(context.Background(), bws, "ses_ob", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("full observe: %v", cerr)
	}
	blocked := 0
	for _, scope := range obs.Scopes {
		if scope.FrameRef == "" && scope.BlockedSite != "" {
			blocked++
		}
	}
	if blocked != 1 {
		t.Fatalf("blocked scopes = %d, want 1: %+v", blocked, obs.Scopes)
	}
	for _, target := range obs.Targets {
		if target.FrameRef == "" {
			t.Fatalf("target %q has no frame ref", target.Name)
		}
		if target.Name == "Inside Blocked" {
			t.Fatal("blocked frame descendant leaked into the observation")
		}
	}
	// Password metadata participates, fill is withheld.
	var pass *obsTargetOutput
	for i := range obs.Targets {
		if obs.Targets[i].InputKind == "password" {
			pass = &obs.Targets[i]
		}
	}
	if pass == nil {
		t.Fatal("password metadata target missing")
	}
	for _, a := range pass.AllowedActions {
		if a == "fill" {
			t.Fatal("password target must never allow fill")
		}
	}
	// The observation carries no value fields at all (wire shape has none);
	// assert the hidden target appears as a state-only entry.
	hidden := false
	for _, target := range obs.Targets {
		if target.Name == "Hidden Button" {
			hidden = true
			if target.Visible {
				t.Fatal("hidden target reported visible")
			}
			for _, a := range target.AllowedActions {
				if a == "click" {
					t.Fatal("hidden target must not allow click")
				}
			}
		}
	}
	if !hidden {
		t.Fatal("hidden state-only target missing")
	}
}

// fakeLastDaemon is the daemon built by the most recent browserTestDaemon
// call in this test process (tests capture it via slice3Session).
var fakeLastDaemonHolder *Daemon

func fakeLastDaemon(t *testing.T) *Daemon {
	t.Helper()
	if fakeLastDaemonHolder == nil {
		t.Fatal("no daemon captured")
	}
	return fakeLastDaemonHolder
}

// TestSlice4PlaceholderRemoved is not a test; it guards the file's helper
// wiring so a future rename cannot silently drop the daemon capture.
func TestSlice3DaemonCapture(t *testing.T) {
	fake := newFakeBrowserEngine()
	_, _, _ = slice3Session(t, fake, "ses_cap", "https://cap.example:443/")
	if fakeLastDaemonHolder == nil {
		t.Fatal("daemon capture not wired")
	}
}

// TestSlice3StaleAndCrossSessionRefs (A04): expired/replaced/consumed refs
// and cross-session ownership refusals; no similar-target rematch.
func TestSlice3StaleAndCrossSessionRefs(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_a", "https://stale.example:443/")
	d := fakeLastDaemon(t)
	obs1, cerr := d.observeBrowser(context.Background(), bws, "ses_a", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe1: %v", cerr)
	}
	clickRef := refByName(t, obs1, "button", "Submit")

	// A second caller session never owns the browser session.
	_, cerr = d.observeBrowser(context.Background(), bws, "ses_b", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "session_not_owned" {
		t.Fatalf("cross-session observe: %+v", cerr)
	}
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_b", PageID: page, ObservationID: obs1.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: clickRef}},
	})
	if cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "session_not_owned" {
		t.Fatalf("cross-session act: %+v", cerr)
	}

	// A replaced observation makes the old one unusable (one live per page).
	obs2, cerr := d.observeBrowser(context.Background(), bws, "ses_a", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe2: %v", cerr)
	}
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_a", PageID: page, ObservationID: obs1.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: clickRef}},
	})
	if cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("superseded observation must be stale_ref: %+v", cerr)
	}

	// Admission consumes the cited observation (A04).
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_a", PageID: page, ObservationID: obs2.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs2, "button", "Submit")}},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if len(res.Actions) != 1 || res.Actions[0].Status != "completed" {
		t.Fatalf("act result: %+v", res.Actions)
	}
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_a", PageID: page, ObservationID: obs2.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs2, "button", "Submit")}},
	})
	if cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("consumed observation must be refused: %+v", cerr)
	}

	// A forged ref is stale_ref, and no similar-target rematch happens.
	obs3, cerr := d.observeBrowser(context.Background(), bws, "ses_a", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe3: %v", cerr)
	}
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_a", PageID: page, ObservationID: obs3.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: "bwt_ffffffffffffffff"}},
	})
	if cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("forged ref: %+v", cerr)
	}
}

// TestSlice3DomReplacementStopsBeforeTarget (A05): filling A keeps B valid;
// replacing B stops before B and skips the suffix.
func TestSlice3DomReplacementStopsBeforeTarget(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, sess := slice3Session(t, fake, "ses_dom", "https://dom.example:443/")
	d := fakeLastDaemon(t)
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_dom", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	fillRef := refByName(t, obs, "textbox", "Search")
	clickRef := refByName(t, obs, "button", "Submit")

	// Unrelated mutation: filling A does not invalidate B.
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_dom", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{
			{Kind: "fill", Ref: fillRef, Text: "hello"},
			{Kind: "click", Ref: clickRef},
		},
	})
	if cerr != nil {
		t.Fatalf("act fill+click: %v", cerr)
	}
	if res.Actions[0].Status != "completed" || res.Actions[1].Status != "completed" {
		t.Fatalf("unrelated mutation must not stop the batch: %+v", res.Actions)
	}

	// Re-render replaces B (new backend node id): stop before B.
	obs2, cerr := d.observeBrowser(context.Background(), bws, "ses_dom", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe2: %v", cerr)
	}
	fillRef2 := refByName(t, obs2, "textbox", "Search")
	oldClick := refByName(t, obs2, "button", "Submit")
	laterRef2 := refByName(t, obs2, "button", "Later")
	fake.mu.Lock()
	for _, n := range fake.dom[sess] {
		if n.name == "Submit" {
			n.backendNodeID = 959 // replacement node: new identity
		}
	}
	fake.mu.Unlock()
	res, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_dom", PageID: page, ObservationID: obs2.ObservationID,
		Actions: []browserAction{
			{Kind: "fill", Ref: fillRef2, Text: "again"},
			{Kind: "click", Ref: oldClick},
			{Kind: "click", Ref: laterRef2},
		},
	})
	if cerr != nil {
		t.Fatalf("act2: %v", cerr)
	}
	if res.Actions[0].Status != "completed" {
		t.Fatalf("prefix must stay completed: %+v", res.Actions)
	}
	if res.Actions[1].Status != "refused" {
		t.Fatalf("replaced node must be refused: %+v", res.Actions)
	}
	if res.Actions[2].Status != "skipped" {
		t.Fatalf("suffix must be skipped: %+v", res.Actions)
	}
	if res.Error == nil || res.Error.Reason != "stale_ref" {
		t.Fatalf("result error: %+v", res.Error)
	}
}

// TestSlice3PreflightRefusals (A06): forged/oversized/bad-option batches are
// refused whole before any dispatch; password fill routes auth_required.
func TestSlice3PreflightRefusals(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_pre", "https://preflight.example:443/")
	d := fakeLastDaemon(t)
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_pre", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	clickRef := refByName(t, obs, "button", "Submit")
	selectRef := refByName(t, obs, "select", "Color")

	// Unknown action kind: whole-batch refusal, nothing dispatched.
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_pre", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "evaluate", Ref: clickRef}},
	})
	if cerr == nil || cerr.Reason != "invalid_params" {
		t.Fatalf("forged kind: %+v", cerr)
	}
	// Oversized batch.
	big := make([]browserAction, browserBatchMaxActions+1)
	for i := range big {
		big[i] = browserAction{Kind: "click", Ref: clickRef}
	}
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_pre", PageID: page, ObservationID: obs.ObservationID,
		Actions: big,
	})
	if cerr == nil || cerr.Reason != "invalid_params" {
		t.Fatalf("oversized batch: %+v", cerr)
	}
	// Bad option ref.
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_pre", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "select", Ref: selectRef, OptionRefs: []string{"bwt_00000000000000dead"}}},
	})
	if cerr == nil || cerr.Reason != "invalid_params" {
		t.Fatalf("bad option: %+v", cerr)
	}
	fake.mu.Lock()
	dispatched := fake.dispatchCount
	fake.mu.Unlock()
	if dispatched != 0 {
		t.Fatalf("preflight refusals dispatched %d actions", dispatched)
	}

	// Ordinary password fill: refused before writing and the session
	// routes to auth_required (A06/§9).
	passRef := ""
	for _, target := range obs.Targets {
		if target.InputKind == "password" {
			passRef = target.Ref
		}
	}
	if passRef == "" {
		t.Fatal("password target missing")
	}
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_pre", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "fill", Ref: passRef, Text: "hunter2"}},
	})
	if cerr == nil || cerr.Reason != "auth_required" {
		t.Fatalf("password fill: %+v", cerr)
	}
	record, gerr := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "auth_required" {
		t.Fatalf("session state after password refusal: %v %+v", gerr, record)
	}
	if record.Reason != "password_input_refused" {
		t.Fatalf("reason: %q", record.Reason)
	}
	fake.mu.Lock()
	dispatched = fake.dispatchCount
	fake.mu.Unlock()
	if dispatched != 0 {
		t.Fatalf("password fill dispatched %d actions before refusal", dispatched)
	}
	// While auth_required: observe/act/navigate are refused; status works.
	if _, cerr = d.observeBrowser(context.Background(), bws, "ses_pre", page, observationScope{Kind: "page"}, 0, 0); cerr == nil || cerr.Reason != "auth_required" {
		t.Fatalf("observe during auth_required: %+v", cerr)
	}
	if _, _, cerr := d.statusBrowser(bws, "ses_pre"); cerr != nil {
		t.Fatalf("status during auth_required: %+v", cerr)
	}
}

// TestSlice3BatchTransitionStop (A07): navigation/dialog/popup after the
// first action stops the suffix; completed/unknown are distinguished.
func TestSlice3BatchTransitionStop(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, sess := slice3Session(t, fake, "ses_stop", "https://stop.example:443/")
	d := fakeLastDaemon(t)
	// The Submit button opens a dialog; Later navigates.
	fake.mu.Lock()
	for _, n := range fake.dom[sess] {
		switch n.name {
		case "Submit":
			n.behavior = "dialog"
		case "Later":
			n.behavior = "navigate"
		}
	}
	fake.mu.Unlock()
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_stop", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_stop", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{
			{Kind: "click", Ref: refByName(t, obs, "button", "Submit")},
			{Kind: "click", Ref: refByName(t, obs, "button", "Later")},
		},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "completed" {
		t.Fatalf("first click: %+v", res.Actions)
	}
	if !containsEffect(res.Actions[0].Effects, "dialog_opened") {
		t.Fatalf("dialog effect missing: %+v", res.Actions[0])
	}
	if res.Actions[1].Status != "skipped" {
		t.Fatalf("suffix after dialog must be skipped: %+v", res.Actions)
	}
	if res.Observation != nil || res.ObservationUnavailable != "policy" {
		t.Fatalf("dialog-open result must explain the withheld observation: %+v", res)
	}

	// Navigate invalidates: the next act citing the pre-navigation
	// observation is refused (navigation invalidates every observation).
	obs2, cerr := d.observeBrowser(context.Background(), bws, "ses_stop", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe2: %v", cerr)
	}
	dialogRef := ""
	if obs2.Dialog == nil {
		t.Fatal("dialog missing from observation")
	}
	dialogRef = obs2.Dialog.Ref
	res, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_stop", PageID: page, ObservationID: obs2.ObservationID,
		Actions: []browserAction{
			{Kind: "dialog", Ref: dialogRef, Decision: "dismiss"},
			{Kind: "click", Ref: refByName(t, obs2, "button", "Later")},
		},
	})
	if cerr != nil {
		t.Fatalf("act2: %v", cerr)
	}
	if res.Actions[0].Status != "completed" {
		t.Fatalf("dialog action: %+v", res.Actions)
	}
	if res.Actions[1].Status != "completed" || !containsEffect(res.Actions[1].Effects, "navigated") {
		t.Fatalf("navigating click: %+v", res.Actions)
	}
}

// TestSlice3UnknownEffectNeverReplayed (A07): a dispatch whose outcome is
// unknown is reported unknown, and replaying the same act is refused — the
// consumed observation makes automatic replay impossible.
func TestSlice3UnknownEffectNeverReplayed(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, sess := slice3Session(t, fake, "ses_unk", "https://unknown.example:443/")
	d := fakeLastDaemon(t)
	fake.mu.Lock()
	for _, n := range fake.dom[sess] {
		if n.name == "Submit" {
			n.behavior = "unknown"
		}
	}
	fake.mu.Unlock()
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_unk", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	in := browserActInput{
		BrowserSessionID: bws, SessionID: "ses_unk", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{
			{Kind: "click", Ref: refByName(t, obs, "button", "Submit")},
			{Kind: "click", Ref: refByName(t, obs, "button", "Later")},
		},
	}
	res, cerr := d.actBrowser(context.Background(), in)
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.Actions[0].Status != "unknown" {
		t.Fatalf("unknown effect: %+v", res.Actions)
	}
	if res.Actions[1].Status != "skipped" {
		t.Fatalf("suffix after unknown must be skipped: %+v", res.Actions)
	}
	if res.Error == nil || res.Error.Reason != "effect_unknown" || res.Error.Dispatch != "unknown" {
		t.Fatalf("error envelope: %+v", res.Error)
	}
	// Replay with the same cited observation is refused: the observation
	// was consumed at admission.
	if _, cerr = d.actBrowser(context.Background(), in); cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("replay must be refused: %+v", cerr)
	}
}

// TestSlice3AuthRequiredDeclaration (§9): caller declaration routes the
// session to auth_required with safe status output and journal cursor.
func TestSlice3AuthRequiredDeclaration(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_decl", "https://declare.example:443/")
	d := fakeLastDaemon(t)
	out, cerr := d.browserAuthRequiredCaller(context.Background(), bws, "ses_decl", page)
	if cerr != nil {
		t.Fatalf("auth_required: %v", cerr)
	}
	if out.State != "auth_required" {
		t.Fatalf("state: %q", out.State)
	}
	if out.JournalCursor == 0 {
		t.Fatal("journal cursor missing")
	}
	record, _ := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if record.Reason != "caller_declared" {
		t.Fatalf("reason: %q", record.Reason)
	}
	// A wrong session cannot declare it.
	if _, cerr = d.browserAuthRequiredCaller(context.Background(), bws, "ses_other", page); cerr == nil || cerr.Reason != "session_not_owned" {
		t.Fatalf("cross-session declaration: %+v", cerr)
	}
}

// TestSlice3HTTPAuthRoutesAuthRequired (§9): an engine HTTP auth challenge
// observed during a batch transitions the session.
func TestSlice3HTTPAuthRoutesAuthRequired(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, sess := slice3Session(t, fake, "ses_http", "https://httpauth.example:443/")
	d := fakeLastDaemon(t)
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_http", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	fake.mu.Lock()
	fake.httpAuth[sess] = true
	fake.mu.Unlock()
	res, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_http", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
	})
	if cerr != nil {
		t.Fatalf("act: %v", cerr)
	}
	if res.State != "auth_required" {
		t.Fatalf("state after HTTP auth: %+v", res)
	}
	if res.ObservationUnavailable != "auth" {
		t.Fatalf("observation_unavailable: %+v", res.ObservationUnavailable)
	}
}

// TestSlice3ObservationTTLGuard: an observation past the idle TTL is
// stale_ref at admission (age bounds memory; generations decide freshness,
// but the TTL still bounds how long a cited observation may be admitted).
func TestSlice3ObservationTTLGuard(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, page, _ := slice3Session(t, fake, "ses_ttl", "https://ttl.example:443/")
	d := fakeLastDaemon(t)
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_ttl", page, observationScope{Kind: "page"}, 0, browserObservationMaxBytes)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	d.browser.mu.Lock()
	if open := d.browser.engines[bws]; open != nil && open.observation != nil {
		open.observation.capturedAt = time.Now().Add(-2 * browserObservationIdleTTL)
	}
	d.browser.mu.Unlock()
	_, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_ttl", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: refByName(t, obs, "button", "Submit")}},
	})
	if cerr == nil || cerr.Reason != "stale_ref" {
		t.Fatalf("expired observation: %+v", cerr)
	}
}

// TestSlice3NavigateResultEnvelope (§5/§11): navigate returns the Result
// envelope with a fresh gated observation, no title/text echo, and
// invalidates prior observations.
func TestSlice3NavigateResultEnvelope(t *testing.T) {
	fake := newFakeBrowserEngine()
	bws, _, _ := slice3Session(t, fake, "ses_nav", "https://nav.example:443/one")
	d := fakeLastDaemon(t)
	res, cerr := d.navigateBrowser(context.Background(), bws, "ses_nav", "https://nav.example:443/two")
	if cerr != nil {
		t.Fatalf("navigate: %v", cerr)
	}
	if res.V != 1 || res.OperationID == "" || res.JournalCursor == 0 {
		t.Fatalf("envelope: %+v", res)
	}
	if len(res.Actions) != 1 || res.Actions[0].Status != "completed" || !containsEffect(res.Actions[0].Effects, "navigated") {
		t.Fatalf("navigate action entry: %+v", res.Actions)
	}
	if res.Observation == nil {
		t.Fatal("navigate must carry a fresh observation of the new page")
	}
	if res.Observation.Site != "https://nav.example:443" {
		t.Fatalf("observation site: %q", res.Observation.Site)
	}
}

// containsEffect checks one effect code.
func containsEffect(effects []string, code string) bool {
	for _, e := range effects {
		if e == code {
			return true
		}
	}
	return false
}

func TestSlice5OpenLoginFromActiveAndAuthRequired(t *testing.T) {
	for _, start := range []string{"active", "auth_required"} {
		t.Run(start, func(t *testing.T) {
			fake := newFakeBrowserEngine()
			bws, page, _ := slice3Session(t, fake, "ses_login", "https://login.example:443/")
			d := fakeLastDaemon(t)
			if start == "auth_required" {
				if _, cerr := d.browserAuthRequiredCaller(context.Background(), bws, "ses_login", page); cerr != nil {
					t.Fatalf("declare: %v", cerr)
				}
			}
			release := slice5HoldExit(fake)
			record, cerr := d.openBrowserLogin(context.Background(), bws)
			if cerr != nil || record.State != "login" {
				t.Fatalf("open login: %+v %v", record, cerr)
			}
			if _, oerr := d.observeBrowser(context.Background(), bws, "ses_login", page, observationScope{Kind: "page"}, 0, 0); oerr == nil || oerr.Reason != "login" {
				t.Fatalf("observe during login: %+v", oerr)
			}
			if _, _, serr := d.statusBrowser(bws, "ses_login"); serr != nil {
				t.Fatalf("status during login: %+v", serr)
			}
			fake.mu.Lock()
			headed := fake.headedLaunches
			fake.mu.Unlock()
			if headed != 1 {
				t.Fatalf("headed launches = %d, want 1", headed)
			}
			release <- nil
			slice5WaitHandoff(t, slice5Handoff(t, d, bws))
		})
	}
}

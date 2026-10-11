package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/edynasty/codebridge/internal/runtime"
)

// fakeBrowserEngine is the deterministic engine used by the broker tests. It
// implements the Phase 1.6 Slice 1 event-aware engine contract: Launch takes
// the broker site gate, Navigate returns the canonical committed site, and
// Title/CommittedSite/Evaluate are separate broker-gated reads.
//
// The fake models the in-engine site gate and the output-gate-relevant
// transitions so broker tests can exercise allow/deny/redirect/popup paths
// without a real Chrome. It records calls and answers from an in-memory page.
type fakeBrowserEngine struct {
	mu             sync.Mutex
	launches       int
	headedLogin    bool
	headedLaunches int
	failClose      bool
	failLaunch     bool
	waitExit       func() error
	closes         int
	profile        string
	failNew        bool
	failNav        bool
	// navPreEffectFail makes Navigate fail BEFORE the dispatch boundary
	// (the hook never fires): it models the real engine's pre-send refusal
	// (dead engine / unlaunched pipe).
	navPreEffectFail bool
	// version is the Browser.getVersion answer; the default matches the
	// qualified identity so broker tests exercise the happy path, and a
	// mismatch proves fail-closed qualification.
	version   string
	protocol  string
	failVer   bool
	pages     map[string]string // cdp session id -> current url
	titles    map[string]string
	committed map[string]string // cdp session id -> canonical committed site
	site      map[string]string // cdp session id -> canonical admitted site
	gate      EngineSiteGate
	nextPage  int
	evalCount int
	// redirectTarget, when set on a Navigate call, makes the fake report a
	// committed site derived from this URL instead of the navigated URL,
	// simulating a cross-site redirect/popup that the engine Fetch gate did
	// not catch (the broker output gate must still withhold).
	redirectTarget map[string]string

	// --- Slice 3 scripted interaction state (all guarded by mu) ---
	// dom models each frame session's action-target DOM: ordered nodes with
	// exact backend-node identity. Tests mutate it between observe and act
	// to prove stale-ref/identity behavior.
	dom        map[string][]*fakeDOMNode
	docEpoch   map[string]int64
	ctxGen     map[string]int64
	transCount map[string]int64
	navCount   map[string]int64
	dlgCount   map[string]int64
	popCount   map[string]int64
	dialog     map[string]engineDialogState
	httpAuth   map[string]bool
	// extraFrames adds attached iframe frame surfaces beyond the page
	// (their URLs let the broker decide granted vs blocked scopes).
	extraFrames []engineFrame
	// frameSessions marks sessions addressable as frames.
	frameSessions map[string]bool
	// filled records the last fill text per backend node.
	filled map[int64]string
	// dispatchCount counts typed action dispatches (preflight proofs).
	dispatchCount int
	// epoch is the launch generation.
	epoch int64
	// deniedSet records scripted denied Document sites per page session.
	deniedSet map[string]map[string]bool
	// clickHook, when set, runs inside ClickNode AFTER dispatch bookkeeping
	// and with f.mu released; concurrency tests use it to hold the broker
	// operation lane mid-action.
	clickHook func()
	// order records the engine-level operation order (navigate/click) for
	// lane serialization assertions.
	order []string
	// secureFillOrigin is the exact origin the scripted page currently
	// satisfies ("" = derive from the frame's page URL). secure_fill probes
	// compare the credential origin against it.
	secureFillOrigin string
	// secureFillMode scripts a secure_fill outcome for A13/A14 tests:
	// "" (write both), "origin", "form", "stale_user", "stale_pass",
	// "ineligible", "partial", "unknown".
	secureFillMode string
	// secureFillHook, when set, runs inside SecureFillWrite after the
	// dispatch-boundary hook and before applying the scripted write, so a
	// test can mutate the DOM/origin between probe and write (race proof).
	secureFillHook func()
	// secureFillPreBoundary runs inside SecureFillWrite after the in-engine
	// recheck and BEFORE beforeEffect, so a test can mutate the credential
	// after the daemon's post-read recheck and before journal started.
	secureFillPreBoundary func()
	// originChain, when non-nil, is the broker ancestry walk result.
	originChain []string
}

func newFakeBrowserEngine() *fakeBrowserEngine {
	return &fakeBrowserEngine{
		version:        "Chrome/154.0.8037.92",
		protocol:       "1.3",
		pages:          map[string]string{},
		titles:         map[string]string{},
		committed:      map[string]string{},
		site:           map[string]string{},
		redirectTarget: map[string]string{},
		dom:            map[string][]*fakeDOMNode{},
		docEpoch:       map[string]int64{},
		ctxGen:         map[string]int64{},
		transCount:     map[string]int64{},
		navCount:       map[string]int64{},
		dlgCount:       map[string]int64{},
		popCount:       map[string]int64{},
		dialog:         map[string]engineDialogState{},
		httpAuth:       map[string]bool{},
		frameSessions:  map[string]bool{},
		filled:         map[int64]string{},
		deniedSet:      map[string]map[string]bool{},
		epoch:          1,
	}
}

func (f *fakeBrowserEngine) Launch(_ context.Context, profileDir string, gate EngineSiteGate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failLaunch {
		f.failLaunch = false
		return errors.New("fake: launch failed")
	}
	f.launches++
	f.profile = profileDir
	f.gate = gate
	f.epoch++
	if f.headedLogin {
		f.headedLaunches++
		f.headedLogin = false
	}
	return nil
}

func (f *fakeBrowserEngine) markHeadedLogin() { f.headedLogin = true }

func (f *fakeBrowserEngine) setLaunchEpoch(epoch int64) { f.epoch = epoch }

// Version answers Browser.getVersion from the configured product/protocol.
func (f *fakeBrowserEngine) Version(_ context.Context) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failVer {
		return "", "", errors.New("fake: Browser.getVersion failed")
	}
	return f.version, f.protocol, nil
}

func (f *fakeBrowserEngine) NewPage(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNew {
		return "", errors.New("fake: new page failed")
	}
	f.nextPage++
	session := "fake-session-" + string(rune('0'+f.nextPage))
	f.pages[session] = "about:blank"
	f.committed[session] = ""
	f.site[session] = ""
	f.frameSessions[session] = true
	return session, nil
}

// Navigate models the engine site gate: it derives the canonical site from
// the request URL and asks the injected gate. Denied → the request was failed
// at the pipe (error). Admitted → the document commits at that site unless the
// fake is configured to simulate a cross-site redirect/popup.
func (f *fakeBrowserEngine) Navigate(_ context.Context, session, url string, beforeEffect engineBeforeEffect) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.order = append(f.order, "navigate")
	if f.navPreEffectFail {
		return "", errors.New("fake: engine failed before dispatch")
	}
	// Effect boundary: the real engine fires the hook immediately before
	// Page.navigate is sent; every failure below models a post-send outcome
	// (Fetch denial at the pipe, readiness timeout).
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return "", err
	}
	if f.failNav {
		return "", errors.New("fake: navigation failed")
	}
	site, _ := canonicalBrowserSite(url)
	allow := false
	if f.gate != nil {
		allow = f.gate.Decide(site)
	}
	// about:blank admits no site and is always allowed as the no-content page.
	if url == "about:blank" {
		allow = true
		site = ""
	}
	if !allow {
		return "", errors.New("fake: request failed (BlockedByClient)")
	}
	f.pages[session] = url
	f.site[session] = site
	committed := site
	if rt, ok := f.redirectTarget[session]; ok && rt != "" {
		cs, err := canonicalBrowserSite(rt)
		if err == nil {
			committed = cs
		}
	}
	f.committed[session] = committed
	f.titles[session] = "Title of " + url
	return committed, nil
}

func (f *fakeBrowserEngine) CommittedSite(_ context.Context, session string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.committed[session], nil
}

func (f *fakeBrowserEngine) Title(_ context.Context, session string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return `"` + f.titles[session] + `"`, nil
}

func (f *fakeBrowserEngine) Evaluate(_ context.Context, session, expression string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evalCount++
	if strings.Contains(expression, "document.title") {
		return `"` + f.titles[session] + `"`, nil
	}
	if strings.Contains(expression, "innerText") {
		return `"visible text of ` + f.pages[session] + `"`, nil
	}
	if strings.Contains(expression, "readyState") {
		return `"complete"`, nil
	}
	return `"null"`, nil
}

func (f *fakeBrowserEngine) ObservationText(ctx context.Context, session string, limit int) (string, error) {
	raw, err := f.Evaluate(ctx, session, "innerText")
	var text string
	if err == nil {
		err = json.Unmarshal([]byte(raw), &text)
	}
	return text, err
}

func (f *fakeBrowserEngine) Close(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
	if f.failClose {
		return errors.New("fake: close failed")
	}
	return nil
}

func (f *fakeBrowserEngine) WaitExit() error {
	if f.waitExit != nil {
		return f.waitExit()
	}
	return nil
}

func (f *fakeBrowserEngine) PID() int { return 0 }

// browserTestDaemon returns a daemon wired with a real store and the fake
// engine constructor, with the browser policy explicitly allowed.
func browserTestDaemon(t *testing.T, policy BrowserPolicy, engine func() browserEngine) (*Daemon, Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = policy
	})
	// The passive TCC guard reads the test runner's inherited shell context
	// (documented limitation); the browser broker's guard branch is not under
	// test here.
	d.guardAllowForTests = true
	// The per-launch codesign DR verification is a real macOS subprocess; the
	// broker tests stub it so the deterministic engine path is under test.
	// Dedicated identity tests (browseridentity_test.go) exercise the real
	// verification fail-closed behavior.
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	if engine != nil {
		d.newBrowserEngineForTests = engine
	}
	return d, store
}

// TestBrowserStartPolicyAskFailsClosed verifies the F19 default: ask refuses
// browser_start with approval_required and creates nothing.
func TestBrowserStartPolicyAskFailsClosed(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newFakeBrowserEngine() })
	_, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP), "")
	if cerr == nil || cerr.Category != "approval_required" || cerr.Reason != "site_not_granted" {
		t.Fatalf("ask policy: want approval_required/site_not_granted, got %+v", cerr)
	}
	sessions, err := browserBrokerStore(d.Config().Store).ListBrowserSessions(true)
	if err != nil {
		t.Fatalf("ListBrowserSessions: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("ask policy created sessions: %+v", sessions)
	}
}

// TestBrowserLifecycleHappyPath drives start -> navigate (with text) -> stop
// over the broker with a fake engine and verifies the durable record, journal
// channels and engine lifecycle.
func TestBrowserLifecycleHappyPath(t *testing.T) {
	fake := newFakeBrowserEngine()
	d, store := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })

	record, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("startBrowserSession: %+v", cerr)
	}
	if record.State != "active" {
		t.Fatalf("record state: want active, got %+v", record)
	}
	if fake.launches != 1 {
		t.Fatalf("engine launches: want 1, got %d", fake.launches)
	}
	if !strings.HasPrefix(record.ID, "bws_") {
		t.Fatalf("session id prefix: %s", record.ID)
	}
	// The managed profile lives under the daemon data dir (F19 trust domain);
	// Slice 2 profiles are bpr_ resources, not per-session bws_ dirs.
	if !strings.HasPrefix(fake.profile, filepath.Join(d.Config().DataDir, "browser", "profiles", "bpr_")) {
		t.Fatalf("profile dir outside the managed tree: %s", fake.profile)
	}

	res, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_bt", "https://example.test/")
	if cerr != nil {
		t.Fatalf("navigateBrowser: %+v", cerr)
	}
	if res.Observation == nil {
		t.Fatalf("navigate produced no observation: %+v", res)
	}
	if res.Observation.Title != "Title of https://example.test/" {
		t.Fatalf("title: %q", res.Observation.Title)
	}
	if !strings.Contains(res.Observation.TextExcerpt, "visible text of https://example.test/") {
		t.Fatalf("page text: %q", res.Observation.TextExcerpt)
	}

	statusRecord, live, cerr := d.statusBrowser(record.ID, "ses_bt")
	if cerr != nil {
		t.Fatalf("statusBrowser: %+v", cerr)
	}
	if !live || statusRecord.State != "active" {
		t.Fatalf("status: %+v live=%t", statusRecord, live)
	}

	closed, cerr := d.stopBrowser(context.Background(), record.ID, "ses_bt")
	if cerr != nil {
		t.Fatalf("stopBrowser: %+v", cerr)
	}
	if closed.State != "closed" || closed.PID != 0 {
		t.Fatalf("closed record: %+v", closed)
	}
	if fake.closes != 1 {
		t.Fatalf("engine closes: want 1, got %d", fake.closes)
	}
	if _, live, _ := d.statusBrowser(record.ID, "ses_bt"); live {
		t.Fatal("engine still live after stop")
	}

	// Journal verification: browser stream events all carry channel=background.
	events, err := store.EventsForStream(runtime.StreamBrowser(record.ID), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	wantKinds := []string{"browser.session.opened", "browser.session.active", "browser.action", "browser.page.navigated", "browser.action", "browser.session.closed"}
	if len(events) != len(wantKinds) {
		t.Fatalf("events: want %d, got %+v", len(wantKinds), events)
	}
	for i, ev := range events {
		if ev.Kind != wantKinds[i] {
			t.Fatalf("event %d kind: want %s, got %s", i, wantKinds[i], ev.Kind)
		}
		if ev.Channel != "background" {
			t.Fatalf("event %d channel: want background, got %q", i, ev.Channel)
		}
	}
}

// TestBrowserStartEngineFailureIsJournaled verifies a launch failure
// transitions the durable record to failed and returns unavailable.
func TestBrowserStartEngineFailureIsJournaled(t *testing.T) {
	fake := newFakeBrowserEngine()
	fake.failNew = true
	d, store := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })

	_, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP), "")
	if cerr == nil || cerr.Category != "unavailable" || cerr.Reason != "browser_page_failed" {
		t.Fatalf("engine failure: want unavailable/browser_page_failed, got %+v", cerr)
	}
	sessions, err := browserBrokerStore(d.Config().Store).ListBrowserSessions(false)
	if err != nil {
		t.Fatalf("ListBrowserSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].State != "failed" {
		t.Fatalf("failed record: %+v", sessions)
	}
	events, err := store.EventsForStream(runtime.StreamBrowser(sessions[0].ID), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	if len(events) != 2 || events[1].Kind != "browser.session.failed" {
		t.Fatalf("failure events: %+v", events)
	}
}

// TestBrowserNavigateValidatesURL enforces the F19 scheme allowlist plus the
// Phase 1.6 Slice 1 site contract: http(s) navigations are admitted by
// canonical site, about:blank is admissible with no content surface, and
// caller data: navigation is rejected (design §3.2: reject caller data/blob
// navigation in this first typed surface).
func TestBrowserNavigateValidatesURL(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return newFakeBrowserEngine() })
	record, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("startBrowserSession: %+v", cerr)
	}
	for _, url := range []string{"file:///etc/passwd", "javascript:alert(1)", "ftp://example.test/", "noscheme", ""} {
		if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_bt", url); cerr == nil || cerr.Category != "invalid_state" {
			t.Fatalf("navigate %q: want invalid_state refusal, got %+v", url, cerr)
		}
	}
	for _, url := range []string{"https://example.test/", "http://example.test/"} {
		if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_bt", url); cerr != nil {
			t.Fatalf("navigate allowed %q: %+v", url, cerr)
		}
	}
	// about:blank is admissible (internal, no identity): the navigation
	// succeeds but no content surface is returned.
	if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_bt", "about:blank"); cerr != nil {
		t.Fatalf("navigate about:blank: %+v", cerr)
	}
	// Caller data: navigation is rejected at the site surface.
	if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_bt", "data:text/html,hi"); cerr == nil || cerr.Category != "invalid_state" {
		t.Fatalf("navigate data: want invalid_state refusal, got %+v", cerr)
	}
}

// TestBrowserNavigateUnknownSession verifies the fail-closed unknown session
// refusal.
func TestBrowserNavigateUnknownSession(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return newFakeBrowserEngine() })
	if _, cerr := d.navigateBrowser(context.Background(), "bws_missing", "ses_bt", "https://example.test/"); cerr == nil || cerr.Reason != "unknown_session" {
		t.Fatalf("unknown session: want unknown_session, got %+v", cerr)
	}
}

// TestBrowserToolsRegisteredOnlyWithStore verifies the registration
// discipline: without a store the tools are absent.
func TestBrowserToolsRegisteredOnlyWithStore(t *testing.T) {
	d := testDaemon(t, nil) // no store
	if browserBrokerStore(d.Config().Store) != nil {
		t.Fatal("store should be unwired")
	}
	if _, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP), ""); cerr == nil || cerr.Category != "unavailable" {
		t.Fatalf("unwired store: want unavailable, got %+v", cerr)
	}
}

// TestBrowserRecoveryOnStartup verifies a leftover nonterminal record is
// failed by startup recovery and the engine map starts empty.
func TestBrowserRecoveryOnStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	seed, err := runtime.Open(path)
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	if _, err := seed.CreateBrowserProfile(runtime.BrowserProfile{ID: "bpr_left", Kind: runtime.BrowserProfileEphemeral}); err != nil {
		t.Fatalf("CreateBrowserProfile: %v", err)
	}
	if _, err := seed.CreateBrowserSession(runtime.BrowserSession{ID: "bws_left", SessionID: "ses_bt", ProfileID: "bpr_left"}); err != nil {
		t.Fatalf("CreateBrowserSession: %v", err)
	}
	if _, err := seed.UpdateBrowserSessionEngine("bws_left", 999); err != nil {
		t.Fatalf("UpdateBrowserSessionEngine: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed: %v", err)
	}

	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.recoverBrowserSessionsOnStartup()
	sessions, err := browserBrokerStore(d.Config().Store).ListBrowserSessions(true)
	if err != nil {
		t.Fatalf("ListBrowserSessions(nonterminal): %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("nonterminal sessions after recovery: %+v", sessions)
	}
	all, err := browserBrokerStore(d.Config().Store).ListBrowserSessions(false)
	if err != nil {
		t.Fatalf("ListBrowserSessions(all): %v", err)
	}
	if len(all) != 1 || all[0].State != "failed" {
		t.Fatalf("recovered record: %+v", all)
	}
}

// TestBrowserValidateURL exercises the scheme allowlist directly.
func TestBrowserValidateURL(t *testing.T) {
	allowed := []string{"https://a.b/c?d=e", "HTTP://A.B/", "about:blank", "data:text/html,<h1>x</h1>"}
	for _, url := range allowed {
		if err := validateBrowserURL(url); err != nil {
			t.Fatalf("validateBrowserURL(%q): %v", url, err)
		}
	}
	refused := []string{"", "file:///etc/passwd", "FILE:///etc/passwd", "javascript:alert(1)", "ftp://a.b/", "/absolute/path", "relative"}
	for _, url := range refused {
		if err := validateBrowserURL(url); err == nil {
			t.Fatalf("validateBrowserURL(%q): want refusal", url)
		}
	}
}

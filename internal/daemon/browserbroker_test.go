package daemon

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/edynasty/codebridge/internal/runtime"
)

// fakeBrowserEngine is the deterministic engine used by the broker tests. It
// records calls and answers from an in-memory page.
type fakeBrowserEngine struct {
	mu        sync.Mutex
	launches  int
	closes    int
	profile   string
	failNew   bool
	failNav   bool
	pages     map[string]string // cdp session id -> current url
	titles    map[string]string
	nextPage  int
	evalCount int
}

func newFakeBrowserEngine() *fakeBrowserEngine {
	return &fakeBrowserEngine{pages: map[string]string{}, titles: map[string]string{}}
}

func (f *fakeBrowserEngine) Launch(_ context.Context, profileDir string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launches++
	f.profile = profileDir
	return nil
}

func (f *fakeBrowserEngine) NewPage(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNew {
		return "", errors.New("fake: new page failed")
	}
	f.nextPage++
	session := "fake-session-" + strings.Repeat("0", 0) + string(rune('0'+f.nextPage))
	f.pages[session] = "about:blank"
	return session, nil
}

func (f *fakeBrowserEngine) Navigate(_ context.Context, session, url string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNav {
		return "", errors.New("fake: navigation failed")
	}
	f.pages[session] = url
	title := "Title of " + url
	f.titles[session] = title
	return `"` + title + `"`, nil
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

func (f *fakeBrowserEngine) Close(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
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
	if engine != nil {
		d.newBrowserEngineForTests = engine
	}
	return d, store
}

// TestBrowserStartPolicyAskFailsClosed verifies the F19 default: ask refuses
// browser_start with approval_required and creates nothing.
func TestBrowserStartPolicyAskFailsClosed(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newFakeBrowserEngine() })
	_, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP))
	if cerr == nil || cerr.Category != "approval_required" || cerr.Reason != "policy_ask" {
		t.Fatalf("ask policy: want approval_required/policy_ask, got %+v", cerr)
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

	record, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP))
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
	// The managed profile lives under the daemon data dir (F19 trust domain).
	if !strings.HasPrefix(fake.profile, filepath.Join(d.Config().DataDir, "browser", "profiles", "bws_")) {
		t.Fatalf("profile dir outside the managed tree: %s", fake.profile)
	}

	title, _, cerr := d.navigateBrowser(context.Background(), record.ID, "https://example.test/")
	if cerr != nil {
		t.Fatalf("navigateBrowser: %+v", cerr)
	}
	if title != "Title of https://example.test/" {
		t.Fatalf("title: %q", title)
	}
	text, cerr := d.readBrowserPageText(context.Background(), record.ID, 0)
	if cerr != nil {
		t.Fatalf("readBrowserPageText: %+v", cerr)
	}
	if !strings.Contains(text, "visible text of https://example.test/") {
		t.Fatalf("page text: %q", text)
	}

	statusRecord, live, cerr := d.statusBrowser(record.ID)
	if cerr != nil {
		t.Fatalf("statusBrowser: %+v", cerr)
	}
	if !live || statusRecord.State != "active" {
		t.Fatalf("status: %+v live=%t", statusRecord, live)
	}

	closed, cerr := d.stopBrowser(context.Background(), record.ID)
	if cerr != nil {
		t.Fatalf("stopBrowser: %+v", cerr)
	}
	if closed.State != "closed" || closed.PID != 0 {
		t.Fatalf("closed record: %+v", closed)
	}
	if fake.closes != 1 {
		t.Fatalf("engine closes: want 1, got %d", fake.closes)
	}
	if _, live, _ := d.statusBrowser(record.ID); live {
		t.Fatal("engine still live after stop")
	}

	// Journal verification: browser stream events all carry channel=background.
	events, err := store.EventsForStream(runtime.StreamBrowser(record.ID), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	wantKinds := []string{"browser.session.opened", "browser.session.active", "browser.page.navigated", "browser.session.closed"}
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

	_, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP))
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

// TestBrowserNavigateValidatesURL enforces the F19 scheme allowlist.
func TestBrowserNavigateValidatesURL(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return newFakeBrowserEngine() })
	record, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP))
	if cerr != nil {
		t.Fatalf("startBrowserSession: %+v", cerr)
	}
	for _, url := range []string{"file:///etc/passwd", "javascript:alert(1)", "ftp://example.test/", "noscheme", ""} {
		if _, _, cerr := d.navigateBrowser(context.Background(), record.ID, url); cerr == nil || cerr.Category != "invalid_state" {
			t.Fatalf("navigate %q: want invalid_state refusal, got %+v", url, cerr)
		}
	}
	for _, url := range []string{"https://example.test/", "http://example.test/", "about:blank", "data:text/html,hi"} {
		if _, _, cerr := d.navigateBrowser(context.Background(), record.ID, url); cerr != nil {
			t.Fatalf("navigate allowed %q: %+v", url, cerr)
		}
	}
}

// TestBrowserNavigateUnknownSession verifies the fail-closed unknown session
// refusal.
func TestBrowserNavigateUnknownSession(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return newFakeBrowserEngine() })
	if _, _, cerr := d.navigateBrowser(context.Background(), "bws_missing", "https://example.test/"); cerr == nil || cerr.Reason != "unknown_session" {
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
	if _, cerr := d.startBrowserSession(context.Background(), "ses_bt", string(CallerLocalMCP)); cerr == nil || cerr.Category != "unavailable" {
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
	if _, err := seed.CreateBrowserSession(runtime.BrowserSession{ID: "bws_left", SessionID: "ses_bt", ProfilePath: "/tmp/p"}); err != nil {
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

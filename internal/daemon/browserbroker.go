package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Background browser broker (architecture §5.8, frozen decision F19).
//
// The broker owns domain identity (bws_ ids), the durable BrowserSession
// records, the policy gate and the journal. The engine is a daemon-internal
// child (headless Chromium/Chrome over the CDP pipe); there is no Host IPC
// and no TCC surface. Exposure discipline follows the computer broker: the
// MCP tools are registered only when the broker is complete (durable store +
// policy gate), the gate fails closed under the default ask policy, and the
// engine is launched lazily per browser session.

// browserSessionOpen is one live engine page bound to a durable record.
//
// Phase 1.6 Slice 1: each open page carries a broker caller-output gate and
// the canonical BrowserSite the caller explicitly admitted. The engine's
// in-pipe Fetch gate consults admittedSite via the injected EngineSiteGate;
// the broker's output gate re-checks the committed origin before any
// title/text is returned to a caller (design §3, §3.2).
type browserSessionOpen struct {
	engine       browserEngine
	session      string // CDP session id of the attached target
	profile      string
	closedCh     chan struct{}
	gate         *browserOutputPage
	admittedSite string // canonical BrowserSite the caller navigated to; "" while at internal blank
}

// browserBroker is lazy: it exists on the Daemon and holds the live engines.
type browserBroker struct {
	mu      sync.Mutex
	engines map[string]*browserSessionOpen
}

func newBrowserBroker() *browserBroker {
	return &browserBroker{engines: make(map[string]*browserSessionOpen)}
}

// newBrowserSessionID mints a bws_ id.
func newBrowserSessionID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("daemon: browser session id: %w", err)
	}
	return "bws_" + hex.EncodeToString(buf), nil
}

// browserError is the broker's stable failure for MCP tool surfaces; it
// reuses the computer tool error shaping.
type browserError = computerError

func browserErr(category, reason, detail string) *browserError {
	return computerErr(category, reason, detail)
}

// browserReady reports whether the browser tools may run at all: a durable
// browser store must be wired (unwired answers unavailable) and the TCC guard
// must be safe (a daemon with Computer grants has its background execution
// disabled with everything else).
func (d *Daemon) browserReady() *browserError {
	if browserBrokerStore(d.cfg.Store) == nil {
		return browserErr("unavailable", "browser_store_unwired", "the durable runtime store is not wired")
	}
	if d.GuardUnsafe() {
		return browserErr("permission_denied", "daemon_tcc_unsafe", "daemon holds Computer TCC permissions; computer and background execution are disabled")
	}
	return nil
}

// browserPolicyGate applies the F19 policy: allow is the explicit local
// opt-in; under the default ask policy a live approval grant for the session
// authorizes exactly this start (a once grant is consumed here), otherwise the
// call fails closed with approval_required.
func (d *Daemon) browserPolicyGate(sessionID string) *browserError {
	if d.cfg.BrowserPolicy == BrowserPolicyAllow {
		return nil
	}
	if d.approvals != nil && d.approvals.consumeGrant(verbBrowserBrowse, "", sessionID) {
		return nil
	}
	return browserErr("approval_required", "policy_ask", "browser verbs default to ask; approve the request (approval_decide or the App approval UI) or start the daemon with -browser-policy allow for the explicit local opt-in")
}

// startBrowserSession is browser_start: policy gate -> session resolution ->
// durable creation -> engine launch -> durable engine attachment.
func (d *Daemon) startBrowserSession(ctx context.Context, sessionID, callerClass string) (BrowserSessionRecord, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	if cerr := d.browserPolicyGate(sessionID); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	if err := store.ResolveSession(sessionID, callerClass); err != nil {
		return BrowserSessionRecord{}, browserErr("invalid_state", "invalid_params", err.Error())
	}
	id, err := newBrowserSessionID()
	if err != nil {
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}
	profile := browserProfileDir(d.cfg.DataDir, id)
	if _, err := store.CreateBrowserSession(BrowserSessionSpec{ID: id, SessionID: sessionID, ProfilePath: profile}); err != nil {
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}

	engine := d.newBrowserEngine()
	// The output gate and admitted-site start blank (internal about:blank, no
	// identity). The EngineSiteGate admits only the caller-admitted site (and
	// no non-http(s) request); redirects/popups to any other site are failed
	// at the pipe before the request continues (design §3.1).
	open := &browserSessionOpen{
		engine:   engine,
		profile:  profile,
		closedCh: make(chan struct{}),
		gate:     newBrowserOutputPage(),
	}
	siteGate := EngineSiteGateFunc(func(site string) bool {
		if site == "" {
			// Non-http(s) Document requests (about/data/blob/file) are denied
			// at the pipe; the output gate still covers non-network paths.
			return false
		}
		if open.admittedSite == "" {
			return false
		}
		return site == open.admittedSite
	})
	launchCtx, cancel := context.WithTimeout(ctx, browserLaunchTimeout)
	defer cancel()
	if err := engine.Launch(launchCtx, profile, siteGate); err != nil {
		if _, terr := store.TransitionBrowserSession(id, "failed", "engine launch: "+err.Error()); terr != nil {
			d.log.Error("browser session launch failure could not be journaled", "browser_session_id", id, "error", terr.Error())
		}
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_launch_failed", err.Error())
	}
	pageCtx, pageCancel := context.WithTimeout(ctx, browserRequestTimeout)
	defer pageCancel()
	cdpSession, err := engine.NewPage(pageCtx)
	if err != nil {
		_ = engine.Close(context.Background())
		if _, terr := store.TransitionBrowserSession(id, "failed", "new page: "+err.Error()); terr != nil {
			d.log.Error("browser session page failure could not be journaled", "browser_session_id", id, "error", terr.Error())
		}
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_page_failed", err.Error())
	}
	open.session = cdpSession
	pid := d.browserEnginePID(engine)
	active, err := store.UpdateBrowserSessionEngine(id, pid)
	if err != nil {
		_ = engine.Close(context.Background())
		if _, terr := store.TransitionBrowserSession(id, "failed", "engine record: "+err.Error()); terr != nil {
			d.log.Error("browser session engine failure could not be journaled", "browser_session_id", id, "error", terr.Error())
		}
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}
	d.browser.mu.Lock()
	d.browser.engines[id] = open
	d.browser.mu.Unlock()
	return active, nil
}

// navigateBrowser is browser_navigate: scheme allowlist -> canonical site
// admission -> live engine navigation -> output-gated title. The caller-
// admitted site is recorded before the navigation so the engine's Fetch gate
// can admit exactly that site and fail every redirect/popup elsewhere. Title
// is returned only when the output gate authorizes it (admitted site ==
// committed origin, no unsafe transition); otherwise all page content is
// withheld and the session is failed closed (design §3, §3.2).
func (d *Daemon) navigateBrowser(ctx context.Context, browserSessionID, rawURL string) (string, string, *browserError) {
	rawURL = strings.TrimSpace(rawURL)
	if err := validateBrowserURL(rawURL); err != nil {
		return "", "", browserErr("invalid_state", "invalid_params", err.Error())
	}
	if cerr := d.browserReady(); cerr != nil {
		return "", "", cerr
	}
	// Derive the canonical BrowserSite the caller is admitting. Internal
	// about:blank admits no site (no identity); data:/about:non-blank are
	// rejected at the pipe by the engine site gate (design §3.2).
	admittedSite, admitErr := admittedBrowserSite(rawURL)
	if admitErr != nil {
		return "", "", browserErr("invalid_state", "invalid_params", admitErr.Error())
	}
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return "", "", browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	// Admit the destination on the output gate and the engine site gate before
	// issuing Page.navigate. The engine gate reads open.admittedSite under the
	// open.gate mutex; set it atomically with the admission.
	open.gate.admitNavigation(admittedSite)
	open.admittedSite = admittedSite

	navCtx, cancel := context.WithTimeout(ctx, browserReadinessDeadline+browserRequestTimeout)
	defer cancel()
	committedSite, err := open.engine.Navigate(navCtx, open.session, rawURL)
	if err != nil {
		// A navigation failure includes Fetch denial of an ungranted redirect:
		// the request was failed at the pipe, so no ungranted content reached
		// the renderer. Withhold all content and fail the session closed.
		open.gate.markUnsafe()
		d.hardCloseBrowserSession(context.Background(), browserSessionID, "navigation_blocked")
		return "", "", browserErr("unavailable", "navigation_blocked", err.Error())
	}
	open.gate.recordCommittedSite(committedSite)
	// Journal metadata only: canonical site, never title or URL path/query.
	if jerr := store.BrowserPageEvent(browserSessionID, rawURL, ""); jerr != nil {
		d.log.Error("browser navigation could not be journaled", "browser_session_id", browserSessionID, "error", jerr.Error())
	}
	if !open.gate.allowOutput() {
		if open.gate.withheldReason() == "navigation_blocked" {
			// Committed origin disagrees with the admitted site, or a
			// transition invalidated the continuation: withhold all content
			// and fail closed.
			d.hardCloseBrowserSession(context.Background(), browserSessionID, "navigation_blocked")
			return "", "", browserErr("permission_denied", "navigation_blocked", "page content withheld: committed site is not the admitted site")
		}
		// no_content_surface: internal about:blank is admissible with no
		// content surface; return no title and stay live.
		return "", open.session, nil
	}
	title, terr := open.engine.Title(navCtx, open.session)
	if terr != nil {
		return "", open.session, nil
	}
	return strings.Trim(title, `"`), open.session, nil
}

// readBrowserPageText reads the bounded visible text of the current page, but
// only after the output gate authorizes it. Ungranted/transitioned pages
// withhold all content (design §3).
func (d *Daemon) readBrowserPageText(ctx context.Context, browserSessionID string, limit int) (string, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return "", cerr
	}
	if limit <= 0 || limit > maxCapturedOutput {
		limit = maxCapturedOutput
	}
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return "", browserErr("invalid_state", "unknown_session", "browser session is not active")
	}
	if !open.gate.allowOutput() {
		return "", browserErr("permission_denied", open.gate.withheldReason(), "page content is withheld by the output gate")
	}
	evalCtx, cancel := context.WithTimeout(ctx, browserRequestTimeout)
	defer cancel()
	text, err := open.engine.Evaluate(evalCtx, open.session,
		fmt.Sprintf("document.body ? document.body.innerText.slice(0, %d) : ''", limit))
	if err != nil {
		return "", browserErr("unavailable", "evaluate_failed", err.Error())
	}
	return strings.Trim(text, `"`), nil
}

// hardCloseBrowserSession tears down a session whose output gate or
// interception failed: close the engine, drop the live mapping, and transition
// the durable record to failed. It is idempotent and never raises a window.
func (d *Daemon) hardCloseBrowserSession(ctx context.Context, browserSessionID, reason string) {
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	delete(d.browser.engines, browserSessionID)
	d.browser.mu.Unlock()
	if live {
		closeCtx, cancel := context.WithTimeout(ctx, browserEngineDeadline)
		if err := open.engine.Close(closeCtx); err != nil {
			d.log.Warn("browser engine hard close failed", "browser_session_id", browserSessionID, "error", err.Error())
		}
		cancel()
	}
	if store != nil {
		if _, terr := store.TransitionBrowserSession(browserSessionID, "failed", reason); terr != nil {
			d.log.Error("browser hard close could not be journaled", "browser_session_id", browserSessionID, "error", terr.Error())
		}
	}
}

// statusBrowser is browser_status: the durable record plus engine liveness.
func (d *Daemon) statusBrowser(browserSessionID string) (BrowserSessionRecord, bool, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return BrowserSessionRecord{}, false, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	record, err := store.GetBrowserSession(strings.TrimSpace(browserSessionID))
	if err != nil {
		return BrowserSessionRecord{}, false, browserErr("invalid_state", "unknown_session", "no such browser session")
	}
	d.browser.mu.Lock()
	_, live := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	return record, live, nil
}

// stopBrowser is browser_stop: engine close -> terminal record.
func (d *Daemon) stopBrowser(ctx context.Context, browserSessionID string) (BrowserSessionRecord, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	id := strings.TrimSpace(browserSessionID)
	d.browser.mu.Lock()
	open, live := d.browser.engines[id]
	delete(d.browser.engines, id)
	d.browser.mu.Unlock()
	if live {
		closeCtx, cancel := context.WithTimeout(ctx, browserRequestTimeout)
		if err := open.engine.Close(closeCtx); err != nil {
			d.log.Warn("browser engine close failed", "browser_session_id", id, "error", err.Error())
		}
		cancel()
	}
	record, err := store.TransitionBrowserSession(id, "closed", "")
	if err != nil {
		return BrowserSessionRecord{}, browserErr("invalid_state", "unknown_session", "no such browser session")
	}
	return record, nil
}

// recoverBrowserSessionsOnStartup fails-closes durable sessions left by a
// previous daemon life. Engines do not survive daemon death (the CDP pipe
// closes and exits Chrome), so recovery is record-only.
func (d *Daemon) recoverBrowserSessionsOnStartup() {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return
	}
	recovered, err := store.RecoverBrowserSessionsOnStartup()
	if err != nil {
		d.log.Error("browser session startup recovery failed", "error", err.Error())
		return
	}
	if recovered > 0 {
		d.log.Info("browser sessions recovered as failed", "count", recovered)
	}
}

// shutdownBrowser closes every live engine. Called from daemon shutdown.
func (d *Daemon) shutdownBrowser(ctx context.Context) {
	d.browser.mu.Lock()
	engines := d.browser.engines
	d.browser.engines = make(map[string]*browserSessionOpen)
	d.browser.mu.Unlock()
	for id, open := range engines {
		closeCtx, cancel := context.WithTimeout(ctx, browserRequestTimeout)
		if err := open.engine.Close(closeCtx); err != nil {
			d.log.Warn("browser engine close failed during shutdown", "browser_session_id", id, "error", err.Error())
		}
		cancel()
	}
}

// newBrowserEngine is the engine constructor; tests substitute a fake.
func (d *Daemon) newBrowserEngine() browserEngine {
	if d.newBrowserEngineForTests != nil {
		return d.newBrowserEngineForTests()
	}
	return newCDPBrowser(d.cfg.BrowserBinary)
}

// browserEnginePID reports the engine child pid when the engine exposes one.
func (d *Daemon) browserEnginePID(engine browserEngine) int {
	if p, ok := engine.(interface{ PID() int }); ok {
		return p.PID()
	}
	return 0
}

// browserEngineDeadline bounds the daemon-shutdown engine close.
const browserEngineDeadline = 10 * time.Second

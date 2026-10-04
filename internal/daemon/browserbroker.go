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
type browserSessionOpen struct {
	engine   browserEngine
	session  string // CDP session id of the attached target
	profile  string
	closedCh chan struct{}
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
	launchCtx, cancel := context.WithTimeout(ctx, browserLaunchTimeout)
	defer cancel()
	if err := engine.Launch(launchCtx, profile); err != nil {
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
	d.browser.engines[id] = &browserSessionOpen{engine: engine, session: cdpSession, profile: profile, closedCh: make(chan struct{})}
	d.browser.mu.Unlock()
	return active, nil
}

// navigateBrowser is browser_navigate: scheme allowlist -> live engine
// navigation -> metadata-only journal event.
func (d *Daemon) navigateBrowser(ctx context.Context, browserSessionID, rawURL string) (string, string, *browserError) {
	rawURL = strings.TrimSpace(rawURL)
	if err := validateBrowserURL(rawURL); err != nil {
		return "", "", browserErr("invalid_state", "invalid_params", err.Error())
	}
	if cerr := d.browserReady(); cerr != nil {
		return "", "", cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return "", "", browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	navCtx, cancel := context.WithTimeout(ctx, browserReadinessDeadline+browserRequestTimeout)
	defer cancel()
	title, err := open.engine.Navigate(navCtx, open.session, rawURL)
	if err != nil {
		return "", "", browserErr("unavailable", "navigation_failed", err.Error())
	}
	title = strings.Trim(title, `"`)
	if jerr := store.BrowserPageEvent(browserSessionID, rawURL, title); jerr != nil {
		d.log.Error("browser navigation could not be journaled", "browser_session_id", browserSessionID, "error", jerr.Error())
	}
	return title, open.session, nil
}

// readBrowserPageText reads the bounded visible text of the current page.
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
	evalCtx, cancel := context.WithTimeout(ctx, browserRequestTimeout)
	defer cancel()
	text, err := open.engine.Evaluate(evalCtx, open.session,
		fmt.Sprintf("document.body ? document.body.innerText.slice(0, %d) : ''", limit))
	if err != nil {
		return "", browserErr("unavailable", "evaluate_failed", err.Error())
	}
	return strings.Trim(text, `"`), nil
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

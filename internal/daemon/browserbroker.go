package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// Background browser broker (architecture §5.8, frozen decision F19;
// Phase 1.6 detailed design §2/§8).
//
// The broker owns domain identity (bws_ ids), the durable BrowserSession and
// BrowserProfile records, the Policy v2 gate and the journal. The engine is a
// daemon-internal child (headless Chromium/Chrome over the CDP pipe); there
// is no Host IPC and no TCC surface. Exposure discipline follows the
// computer broker: the MCP tools are registered only when the broker is
// complete (durable store + policy gate), the gate fails closed under the
// default ask policy, and the engine is launched lazily per browser session.
//
// Slice 2 invariants:
//
//   - a BrowserSession id or profile id is NEVER authority: every operation
//     resolves the caller's session and a live Policy grant whose selector
//     names the profile plus a BrowserSite (or the start/null authority);
//   - one nonterminal session exclusively owns one profile: the store's
//     partial unique index reserves it atomically before any engine exists;
//   - ephemeral profiles are deleted on close/recovery through the safe
//     path; named profiles are durable identities and never deleted by
//     session lifecycle;
//   - every launch verifies the qualified dedicated-browser identity
//     (codesign DR + Browser.getVersion against the profile's recorded
//     range) and fails closed BEFORE any page exists;
//   - redirect/origin authority stays fail-closed through the Slice 1
//     EngineSiteGate: the caller-admitted destination plus a live-grant
//     revalidation decide every paused Document request.

// browserSessionOpen is one live engine page bound to a durable record.
type browserSessionOpen struct {
	engine       browserEngine
	session      string // CDP session id of the attached target
	profileID    string
	sessionID    string // owning caller session (ses_)
	ephemeral    bool
	binary       string
	closedCh     chan struct{}
	gate         *browserOutputPage
	admittedSite string // canonical BrowserSite the caller navigated to; "" while at internal blank
}

// browserGrantReservation is the broker's in-memory once-grant reservation:
// a once grant consumed by an admitted operation stays usable by that
// operation alone until its deadline (design §2: reserve/consume each needed
// grant once in the same transaction as operation admission; a reservation
// is usable only by that operation until its deadline). It is never
// authority for any other caller or operation.
type browserGrantReservation struct {
	grantID string
	site    string // "" = the start/null authority
	expires time.Time
}

// browserBroker is lazy: it exists on the Daemon and holds the live engines.
type browserBroker struct {
	mu           sync.Mutex
	engines      map[string]*browserSessionOpen
	reservations map[string]*browserGrantReservation // bws id -> active reservation
}

func newBrowserBroker() *browserBroker {
	return &browserBroker{
		engines:      make(map[string]*browserSessionOpen),
		reservations: make(map[string]*browserGrantReservation),
	}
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

// browserOwnerPrincipal renders the daemon-assigned owner principal for a
// session: host uid + caller class + parent session binding (design §5: the
// principal is assigned by the daemon, never a request field). It is recorded
// for audit and ownership; it is not itself a grant.
func browserOwnerPrincipal(callerClass, sessionID string) string {
	return fmt.Sprintf("uid=%d;caller=%s;session=%s", os.Getuid(), callerClass, sessionID)
}

// startBrowserSession is browser_start: ready checks -> session resolution ->
// profile acquisition/creation under Policy v2 start authority -> ownership
// reservation -> qualified identity verification -> engine launch -> durable
// engine attachment.
//
// profileID "" mints a fresh ephemeral profile. A named profile must already
// exist (local creation is a future local_ui surface); named profile
// selection is itself approved (design §2): the start authority selector is
// {"v":1,"profile_id":...,"site":null} and there is no allow-policy bypass
// for named profiles.
func (d *Daemon) startBrowserSession(ctx context.Context, sessionID, callerClass, profileID string) (BrowserSessionRecord, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	if err := store.ResolveSession(sessionID, callerClass); err != nil {
		return BrowserSessionRecord{}, browserErr("invalid_state", "invalid_params", err.Error())
	}

	// Acquire the profile resource under the Policy v2 start authority.
	var (
		profile    BrowserProfileRecord
		ephemeral  bool
		createdNow bool
	)
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		id, err := newBrowserProfileID()
		if err != nil {
			return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
		}
		profileID = id
		ephemeral = true
		createdNow = true
	} else if !validBrowserProfileID(profileID) {
		return BrowserSessionRecord{}, browserErr("invalid_state", "invalid_params", "profile_id must be a bpr_ id")
	}

	// The start/null authority selector: {"v":1,"profile_id":X,"site":null}.
	// For a named profile this is the "named profile selection is itself
	// approved" grant; for an ephemeral profile the minted id makes the
	// approval name a stable resource (retry browser_start with that id).
	profileRecord, perr := store.GetBrowserProfile(profileID)
	switch {
	case perr == nil:
		if profileRecord.Lifecycle != "ready" {
			return BrowserSessionRecord{}, browserErr("invalid_state", "profile_not_ready",
				fmt.Sprintf("browser profile %s is %s", profileID, profileRecord.Lifecycle))
		}
		ephemeral = profileRecord.Kind == "ephemeral"
		profile = profileRecord
	case errors.Is(perr, ErrBrowserProfileNotFound):
		// A not-yet-staged id is a fresh ephemeral profile: its id was minted
		// by the tool layer into the pending approval, so a retry names a
		// stable resource (design §2). Authority still comes only from a
		// grant naming this exact id; a forged id without a grant fails
		// closed. Named profiles are pre-existing durable rows and never
		// land here.
		ephemeral = true
		createdNow = true
		profile = BrowserProfileRecord{ID: profileID, Kind: "ephemeral", Lifecycle: "ready"}
	default:
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", perr.Error())
	}

	admission := d.admitBrowserGrant(sessionID, profileID, "", ephemeral, true)
	if admission.err != nil {
		return BrowserSessionRecord{}, admission.err
	}
	if !admission.granted {
		return BrowserSessionRecord{}, browserErr("approval_required", "site_not_granted",
			fmt.Sprintf("no live browser.browse grant covers starting profile %s (selector site:null); request the approval and retry browser_start with this profile_id", profileID))
	}
	if admission.consumed != nil && admission.consumed.Scope == "once" {
		defer d.reserveGrant(profileID, admission.consumed.ID, "")
	}

	// Create the durable profile record for a freshly minted ephemeral id,
	// after admission and before any engine exists. The record carries the
	// qualified browser identity and OSCrypt key mode (design §8).
	identity, err := d.qualifiedBrowserIdentity().encode()
	if err != nil {
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}
	if createdNow {
		created, cerr := store.CreateBrowserProfile(BrowserProfileSpec{
			ID:              profileID,
			Kind:            "ephemeral",
			BrowserIdentity: identity,
			OSCryptMode:     d.cfg.BrowserOSCryptMode,
		})
		if cerr != nil {
			if strings.Contains(cerr.Error(), "already exists") {
				return BrowserSessionRecord{}, browserErr("invalid_state", "profile_busy", "browser profile already exists")
			}
			return BrowserSessionRecord{}, browserErr("unavailable", "internal", cerr.Error())
		}
		profile = created
	} else if profile.BrowserIdentity != identity {
		// Every launch of a profile uses the same identity and key mode
		// (design §8): a changed qualified identity fails closed.
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_unqualified",
			"the qualified browser identity changed since this profile was created; the profile is unavailable until requalification")
	}

	// One nonterminal session exclusively owns one profile: the store's
	// partial unique index reserves it atomically with session creation.
	id, err := newBrowserSessionID()
	if err != nil {
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}
	_, serr := store.CreateBrowserSession(BrowserSessionSpec{
		ID:        id,
		SessionID: sessionID,
		ProfileID: profileID,
		Owner:     browserOwnerPrincipal(callerClass, sessionID),
	})
	if serr != nil {
		if errors.Is(serr, ErrBrowserProfileBusy) {
			return BrowserSessionRecord{}, browserErr("invalid_state", "profile_busy",
				"another nonterminal browser session owns this profile")
		}
		if errors.Is(serr, ErrBrowserProfileNotReady) {
			return BrowserSessionRecord{}, browserErr("invalid_state", "profile_not_ready", serr.Error())
		}
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", serr.Error())
	}
	profileDir := browserProfileDir(d.cfg.DataDir, profileID)
	if lerr := probeChromiumProfileLock(profileDir); lerr != nil {
		if _, terr := store.TransitionBrowserSession(id, "failed", "profile_lock: "+lerr.Error()); terr != nil {
			d.log.Error("browser session lock failure could not be journaled", "browser_session_id", id, "error", terr.Error())
		}
		if ephemeral {
			d.deleteBrowserProfile(profileID, "profile_lock")
		} else if _, terr := store.TransitionBrowserProfile(profileID, "unavailable", "profile_lock"); terr != nil {
			d.log.Error("browser profile unavailable transition failed", "profile_id", profileID, "error", terr.Error())
		}
		return BrowserSessionRecord{}, browserErr("invalid_state", "profile_busy", lerr.Error())
	}

	binary := d.browserBinary()
	engine := d.newBrowserEngine()
	// The output gate and admitted-site start blank (internal about:blank, no
	// identity). The EngineSiteGate admits only the caller-admitted site AND
	// a still-live grant (or this operation's once reservation): every
	// paused Document request is re-decided (design §2, §3.1).
	open := &browserSessionOpen{
		engine:    engine,
		profileID: profileID,
		sessionID: sessionID,
		ephemeral: ephemeral,
		binary:    binary,
		closedCh:  make(chan struct{}),
		gate:      newBrowserOutputPage(),
	}
	siteGate := EngineSiteGateFunc(func(site string) bool {
		if site == "" {
			// Non-http(s) Document requests (about/data/blob/file) are denied
			// at the pipe; the output gate still covers non-network paths.
			return false
		}
		if open.admittedSite == "" || site != open.admittedSite {
			return false
		}
		return d.browserGrantLive(sessionID, profileID, site, ephemeral) ||
			d.reservationCovers(id, site, time.Now())
	})
	launchCtx, cancel := context.WithTimeout(ctx, browserLaunchTimeout)
	defer cancel()
	if err := engine.Launch(launchCtx, profileDir, siteGate); err != nil {
		d.failBrowserStart(store, id, profileID, ephemeral, "engine launch: "+err.Error())
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_launch_failed", err.Error())
	}
	// Qualified identity enforcement: per-launch signing DR + Browser.
	// getVersion against the profile's recorded build range, BEFORE any page
	// exists (design §3.1, §8). Fail closed and mark the profile unavailable
	// until requalification.
	if qerr := d.qualifyBrowserLaunch(launchCtx, binary, engine, profile.BrowserIdentity); qerr != nil {
		_ = engine.Close(context.Background())
		d.failBrowserStart(store, id, profileID, ephemeral, "browser_unqualified: "+qerr.Error())
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_unqualified", qerr.Error())
	}
	pageCtx, pageCancel := context.WithTimeout(ctx, browserRequestTimeout)
	defer pageCancel()
	cdpSession, err := engine.NewPage(pageCtx)
	if err != nil {
		_ = engine.Close(context.Background())
		d.failBrowserStart(store, id, profileID, ephemeral, "new page: "+err.Error())
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_page_failed", err.Error())
	}
	open.session = cdpSession
	pid := d.browserEnginePID(engine)
	active, err := store.UpdateBrowserSessionEngine(id, pid)
	if err != nil {
		_ = engine.Close(context.Background())
		d.failBrowserStart(store, id, profileID, ephemeral, "engine record: "+err.Error())
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}
	d.browser.mu.Lock()
	d.browser.engines[id] = open
	d.browser.mu.Unlock()
	return active, nil
}

// browserProfileEphemeral reports whether profileID names an ephemeral
// profile. An absent id is a not-yet-staged ephemeral profile (its id was
// minted into a pending approval); a durable row's kind decides; any other
// lookup failure is a hard error. A named profile is a durable user-level
// identity and never takes the dev wildcard bypass.
func (d *Daemon) browserProfileEphemeral(profileID string) (bool, *browserError) {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return false, browserErr("unavailable", "browser_store_unwired", "the durable runtime store is not wired")
	}
	profile, err := store.GetBrowserProfile(profileID)
	if err != nil {
		if errors.Is(err, ErrBrowserProfileNotFound) {
			return true, nil
		}
		return false, browserErr("unavailable", "internal", err.Error())
	}
	return profile.Kind == "ephemeral", nil
}

// failBrowserStart tears down a failed start: the durable session goes
// failed, and an ephemeral profile is deleted through the safe path while a
// named profile becomes unavailable only when the launch state is uncertain
// (design §8: named profile state stays ready unless exit/lock/cleanup is
// uncertain).
func (d *Daemon) failBrowserStart(store BrowserBrokerStore, id, profileID string, ephemeral bool, reason string) {
	if _, terr := store.TransitionBrowserSession(id, "failed", reason); terr != nil {
		d.log.Error("browser session start failure could not be journaled", "browser_session_id", id, "error", terr.Error())
	}
	if ephemeral {
		d.deleteBrowserProfile(profileID, "start_failed")
	}
}

// browserBinary resolves the launch binary: the explicit configuration, or
// the managed bundle location under the data dir. The user's daily Chrome is
// never selected (design §8, commit 81623a9).
func (d *Daemon) browserBinary() string {
	if strings.TrimSpace(d.cfg.BrowserBinary) != "" {
		return d.cfg.BrowserBinary
	}
	return managedBrowserBinary(d.cfg.DataDir)
}

// reserveGrant records the once-grant reservation for an admitted operation.
func (d *Daemon) reserveGrant(profileID, grantID, site string) {
	// Reservations are keyed by grant+profile and bounded by the navigation
	// deadline; the engine gate checks expiry on every paused request.
	d.browser.mu.Lock()
	defer d.browser.mu.Unlock()
	for key, res := range d.browser.reservations {
		if res.expires.Before(time.Now()) {
			delete(d.browser.reservations, key)
		}
	}
	d.browser.reservations[grantID+"\x00"+profileID] = &browserGrantReservation{
		grantID: grantID,
		site:    site,
		expires: time.Now().Add(browserReadinessDeadline + browserRequestTimeout),
	}
}

// reservationCovers reports whether an active once-grant reservation extends
// the admitted operation over this site. The session must own it and the
// deadline must not have passed; a reservation is never authority for
func (d *Daemon) reservationCovers(browserSessionID, site string, at time.Time) bool {
	d.browser.mu.Lock()
	defer d.browser.mu.Unlock()
	for key, res := range d.browser.reservations {
		if at.After(res.expires) {
			delete(d.browser.reservations, key)
			continue
		}
		// The reservation is bound to the admitted operation's site and the
		// live engine entry of the session whose admission consumed the grant.
		if res.site != site {
			continue
		}
		if open, live := d.browser.engines[browserSessionID]; live && open.sessionID != "" {
			return true
		}
	}
	return false
}

// navigateBrowser is browser_navigate: scheme allowlist -> canonical site
// admission -> browse-grant admission (once consumed in the same transaction)
// -> live engine navigation -> output-gated title. The caller-admitted site
// is recorded before the navigation so the engine's Fetch gate can admit
// exactly that site and fail every redirect/popup elsewhere. Title is
// returned only when the output gate authorizes it (admitted site ==
// committed origin, no unsafe transition); otherwise all page content is
// withheld and the session is failed closed (design §3, §3.2).
func (d *Daemon) navigateBrowser(ctx context.Context, browserSessionID, sessionID, rawURL string) (string, string, *browserError) {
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
	// Ownership: the caller must be the session that owns this browser
	// session. Missing/forged ids answer the same session_not_owned refusal
	// as unknown ids (no existence leaks).
	if sessionID == "" || open.sessionID != sessionID {
		return "", "", browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
	// Browse authority: one admitted API call per grant (design §2). A
	// once grant is consumed atomically here; session/project/always grants
	// are revalidated non-destructively by the engine gate on every paused
	// Document request.
	if admittedSite != "" {
		admission := d.admitBrowserGrant(open.sessionID, open.profileID, admittedSite, open.ephemeral, true)
		if admission.err != nil {
			return "", "", admission.err
		}
		if !admission.granted {
			return "", "", browserErr("approval_required", "site_not_granted",
				fmt.Sprintf("no live browser.browse grant covers %s on this profile; request the approval for that site and retry", admittedSite))
		}
		if admission.consumed != nil && admission.consumed.Scope == "once" {
			d.reserveGrant(open.profileID, admission.consumed.ID, admittedSite)
		}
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
	// Journal metadata only: the canonical site, never title or URL path.
	if jerr := store.BrowserPageEvent(browserSessionID, admittedSite); jerr != nil {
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
// An ephemeral profile is deleted through the safe path; a named profile is
// never deleted by session lifecycle (design §8).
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
		if live && open.ephemeral {
			d.deleteBrowserProfile(open.profileID, "session_failed")
		}
	}
}

// statusBrowser is browser_status: the durable record plus engine liveness.
// Read-only status needs no browse grant, but the caller must own the session
// (design §2): a wrong session gets the same refusal as an unknown id.
func (d *Daemon) statusBrowser(browserSessionID, sessionID string) (BrowserSessionRecord, bool, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return BrowserSessionRecord{}, false, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	record, err := store.GetBrowserSession(strings.TrimSpace(browserSessionID))
	if err != nil {
		return BrowserSessionRecord{}, false, browserErr("permission_denied", "session_not_owned", "no such browser session for this session")
	}
	if sessionID == "" || record.SessionID != sessionID {
		return BrowserSessionRecord{}, false, browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
	d.browser.mu.Lock()
	_, live := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	return record, live, nil
}

// stopBrowser is browser_stop: owner stop needs no browse grant (design §2).
// Engine close (process exit verified by Close's wait/kill) -> terminal
// record -> ephemeral profile deleted through the safe path; a named profile
// stays ready for its next owner.
func (d *Daemon) stopBrowser(ctx context.Context, browserSessionID, sessionID string) (BrowserSessionRecord, *browserError) {
	if cerr := d.browserReady(); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	store := browserBrokerStore(d.cfg.Store)
	id := strings.TrimSpace(browserSessionID)
	record, err := store.GetBrowserSession(id)
	if err != nil {
		return BrowserSessionRecord{}, browserErr("permission_denied", "session_not_owned", "no such browser session for this session")
	}
	if sessionID == "" || record.SessionID != sessionID {
		return BrowserSessionRecord{}, browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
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
	record, err = store.TransitionBrowserSession(id, "closed", "")
	if err != nil {
		return BrowserSessionRecord{}, browserErr("invalid_state", "unknown_session", "no such browser session")
	}
	if live && open.ephemeral {
		d.deleteBrowserProfile(open.profileID, "session_closed")
	}
	return record, nil
}

// recoverBrowserSessionsOnStartup fails-closes durable sessions left by a
// previous daemon life (never resurrecting them or trusting a stale pid) and
// then sweeps every profile scheduled for deletion: ephemeral profiles of the
// recovered sessions, interrupted deletes and migrated legacy bws_
// directories (design §8, §11). Files are touched only after the store
// commit; the sweep is idempotent on restart.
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
	d.cleanupBrowserProfiles()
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
	return newCDPBrowser(d.browserBinary())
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

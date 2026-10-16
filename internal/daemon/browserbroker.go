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
	// resumeSite is the canonical site retained in memory across Open Login.
	// It is never a URL, never journaled, and never exposed until Policy
	// admits a fresh navigation.
	resumeSite  string
	handoffDone chan struct{}
	// pageID is the opaque id of the single page target of this session
	// (Slice 3: pages are first-class addressed surfaces). One page per
	// browser session in v1.
	pageID string
	// observation is the ONE live observation of the page (guarded by the
	// broker mutex; design §4): a new capture replaces it, act admission
	// consumes it, and admitted act/navigate invalidate it.
	observation *liveBrowserObservation
	// reservation is the once-grant reservation of the ONE admitted
	// operation currently in flight on this session (guarded by the broker
	// mutex). It is set at admission and cleared when the operation returns
	// or fails — never TTL-only.
	reservation *browserGrantReservation
	// opMu is the per-BrowserSession operation lane (design §6: serialize
	// operations per BrowserSession, not globally). Every caller-driven
	// interaction operation — observe, act, navigate, auth declaration —
	// holds this lane for its whole admission+dispatch+capture sequence, so
	// two operations can never concurrently admit or mutate the same page,
	// observation, admittedSite or reservation. Interruption semantics:
	// stop takes the lane to terminate the session cleanly; login/revocation
	// and engine failure invalidate in-flight work through the gate/engine
	// without waiting for the lane. Lock order is always opMu -> broker mu;
	// nothing takes the broker mu before opMu, and hardCloseBrowserSession
	// (called from inside the lane) must never take it.
	opMu sync.Mutex
}

// browserGrantReservation is the broker's in-memory once-grant reservation:
// a once grant consumed by an admitted operation stays usable by that
// operation alone until its deadline (design §2: reserve/consume each needed
// grant once in the same transaction as operation admission; a reservation
// is usable only by that operation until its deadline). It is owned by the
// browser session whose admission consumed the grant and is never authority
// for another session, profile or operation.
type browserGrantReservation struct {
	grantID string
	site    string
	expires time.Time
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

// browserOwnerPrincipal renders the daemon-assigned owner principal for a
// session: host uid + caller class + parent session binding (design §5: the
// principal is assigned by the daemon, never a request field). It is recorded
// for audit and ownership; it is not itself a grant.
func browserOwnerPrincipal(callerClass, sessionID string) string {
	return fmt.Sprintf("uid=%d;caller=%s;session=%s", os.Getuid(), callerClass, sessionID)
}

// startBrowserSession is browser_start: ready checks -> session resolution ->
// profile acquisition under Policy v2 start authority -> ownership
// reservation -> qualified identity verification -> engine launch -> durable
// engine attachment.
//
// profileID "" mints AND durably stages a fresh ephemeral profile (design §2:
// an ephemeral id is minted in the pending request before launch, so an
// approval names a stable resource). A supplied profile_id must reference an
// EXISTING profile row — a daemon-staged ephemeral id or a named profile. A
// nonexistent caller-supplied id is refused: an arbitrary id is never
// accepted as a fresh ephemeral profile; only the daemon mints and stages,
// and only the same principal/Session can spend the grant that names it
// (once/session scopes are session-bound in the store). Named profile
// selection is itself approved: the start authority selector is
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
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		// The daemon mints and durably stages the ephemeral id (the tool
		// layer does the same for the approval request it renders), so a
		// retry names a stable resource.
		staged, cerr := d.stageEphemeralBrowserProfile()
		if cerr != nil {
			return BrowserSessionRecord{}, cerr
		}
		profileID = staged
	} else if !validBrowserProfileID(profileID) {
		return BrowserSessionRecord{}, browserErr("invalid_state", "invalid_params", "profile_id must be a bpr_ id")
	}
	profile, perr := store.GetBrowserProfile(profileID)
	if perr != nil {
		if errors.Is(perr, ErrBrowserProfileNotFound) {
			// Never accept a nonexistent caller-supplied id as a fresh
			// ephemeral profile: only a daemon-minted staged id (an existing
			// row) or a named profile may be started. A forged id fails
			// closed here.
			return BrowserSessionRecord{}, browserErr("invalid_state", "unknown_profile",
				"profile_id does not reference a staged ephemeral profile or a named profile; call browser_start without profile_id to mint one")
		}
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", perr.Error())
	}
	if profile.Lifecycle != "ready" {
		return BrowserSessionRecord{}, browserErr("invalid_state", "profile_not_ready",
			fmt.Sprintf("browser profile %s is %s", profileID, profile.Lifecycle))
	}
	ephemeral := profile.Kind == "ephemeral"

	admission := d.admitBrowserGrant(sessionID, profileID, "", ephemeral, true)
	if admission.err != nil {
		return BrowserSessionRecord{}, admission.err
	}
	if !admission.granted {
		return BrowserSessionRecord{}, browserErr("approval_required", "site_not_granted",
			fmt.Sprintf("no live browser.browse grant covers starting profile %s (selector site:null); request the approval and retry browser_start with this profile_id", profileID))
	}

	// Every launch of a profile uses the same identity and key mode (design
	// §8): a changed qualified identity fails closed. A staged row carries
	// the identity recorded at mint time.
	identity, err := d.qualifiedBrowserIdentity().encode()
	if err != nil {
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", err.Error())
	}
	if profile.BrowserIdentity != identity {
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
	siteGate := d.browserSiteGate(open, id)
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
	pageID, perr := newBrowserOpaqueID("pgw_")
	if perr != nil {
		_ = engine.Close(context.Background())
		d.failBrowserStart(store, id, profileID, ephemeral, "page id: "+perr.Error())
		return BrowserSessionRecord{}, browserErr("unavailable", "internal", perr.Error())
	}
	open.pageID = pageID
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

// setBrowserReservation records the once-grant reservation for the ONE
// admitted operation in flight on browserSessionID. The deadline bounds it
// to that operation's navigation window; clearBrowserReservation removes it
// the moment the operation returns or fails — a reservation never survives
// on TTL alone.
func (d *Daemon) setBrowserReservation(browserSessionID, grantID, site string, deadline time.Time) {
	d.browser.mu.Lock()
	defer d.browser.mu.Unlock()
	if open, live := d.browser.engines[browserSessionID]; live {
		open.reservation = &browserGrantReservation{grantID: grantID, site: site, expires: deadline}
	}
}

// clearBrowserReservation drops the in-flight reservation of one browser
// session. Safe to call when none is set.
func (d *Daemon) clearBrowserReservation(browserSessionID string) {
	d.browser.mu.Lock()
	defer d.browser.mu.Unlock()
	if open, live := d.browser.engines[browserSessionID]; live {
		open.reservation = nil
	}
}

// browserReservationCovers reports whether the browser session's own
// in-flight once-grant reservation extends over this site at this instant.
// The reservation belongs to this session alone (it lives on the session's
// open entry), so another session or profile can never be authorized by it;
// the engine gate additionally requires the caller-admitted site to match.
func (d *Daemon) browserReservationCovers(browserSessionID, site string, at time.Time) bool {
	d.browser.mu.Lock()
	defer d.browser.mu.Unlock()
	open, live := d.browser.engines[browserSessionID]
	if !live || open.reservation == nil {
		return false
	}
	return open.reservation.site == site && !at.After(open.reservation.expires)
}

// navigateBrowser is browser_navigate (Slice 3 Result-envelope cutover,
// design §5/§11): scheme allowlist -> canonical site admission -> ownership
// and auth_required guard -> browse-grant admission (once consumed in the
// same transaction) -> invalidation of every live observation of the page ->
// live engine navigation -> output-gated fresh observation in the Result
// envelope. The legacy read_text/title echo is removed: page content is
// reachable only through the observation contract. The caller-admitted site
// is recorded before the navigation so the engine's Fetch gate admits
// exactly that site and fails every redirect/popup elsewhere (design §3).
func (d *Daemon) navigateBrowser(ctx context.Context, browserSessionID, sessionID, rawURL string) (browserResultOutput, *browserError) {
	rawURL = strings.TrimSpace(rawURL)
	if err := validateBrowserURL(rawURL); err != nil {
		return browserResultOutput{}, browserErr("invalid_state", "invalid_params", err.Error())
	}
	if cerr := d.browserReady(); cerr != nil {
		return browserResultOutput{}, cerr
	}
	// Derive the canonical BrowserSite the caller is admitting. Internal
	// about:blank admits no site (no identity); data:/about:non-blank are
	// rejected at the pipe by the engine site gate (design §3.2).
	admittedSite, admitErr := admittedBrowserSite(rawURL)
	if admitErr != nil {
		return browserResultOutput{}, browserErr("invalid_state", "invalid_params", admitErr.Error())
	}
	store := browserBrokerStore(d.cfg.Store)
	d.browser.mu.Lock()
	open, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live {
		return browserResultOutput{}, browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	// Ownership: the caller must be the session that owns this browser
	// session. Missing/forged ids answer the same session_not_owned refusal
	// as unknown ids (no existence leaks).
	if sessionID == "" || open.sessionID != sessionID {
		return browserResultOutput{}, browserErr("permission_denied", "session_not_owned", "browser session is owned by another session")
	}
	// Operation lane (design §6): serialize this navigation against any
	// other interaction operation on the same BrowserSession. Held for the
	// whole admission+dispatch+capture sequence.
	if cerr := d.browserLane(ctx, browserSessionID, open); cerr != nil {
		return browserResultOutput{}, cerr
	}
	defer open.opMu.Unlock()
	if record, gerr := store.GetBrowserSession(browserSessionID); gerr == nil && (record.State == "auth_required" || record.State == "login" || record.State == "starting") {
		return browserResultOutput{}, browserErr("invalid_state", record.State, "browser session is not available to callers; browser_status and browser_stop remain available")
	}
	// Browse authority: one admitted API call per grant (design §2). A
	// once grant is consumed atomically here; session/project/always grants
	// are revalidated non-destructively by the engine gate on every paused
	// Document request.
	if admittedSite != "" {
		admission := d.admitBrowserGrant(open.sessionID, open.profileID, admittedSite, open.ephemeral, true)
		if admission.err != nil {
			return browserResultOutput{}, admission.err
		}
		if !admission.granted {
			return browserResultOutput{}, browserErr("approval_required", "site_not_granted",
				fmt.Sprintf("no live browser.browse grant covers %s on this profile; request the approval for that site and retry", admittedSite))
		}
		// A consumed once grant is extended ONLY over this admitted
		// navigation: the reservation lives on this session's open entry,
		// bounded by the navigation deadline, and is cleared the moment the
		// operation returns or fails (defer inside finishBrowserResult).
		// No TTL-only leftovers and no cross-session/cross-profile use.
		if admission.consumed != nil && admission.consumed.Scope == "once" {
			d.setBrowserReservation(browserSessionID, admission.consumed.ID, admittedSite,
				time.Now().Add(browserReadinessDeadline+browserRequestTimeout))
		}
	}
	// Admission of an admitted operation invalidates every live observation
	// of the page (design §4): refs bound to the pre-navigation document can
	// never survive a navigation.
	operationID, oerr := newBrowserOpaqueID("bop_")
	if oerr != nil {
		defer d.clearBrowserReservation(browserSessionID)
		return browserResultOutput{}, browserErr("unavailable", "internal", oerr.Error())
	}
	d.browser.mu.Lock()
	if open.observation != nil {
		open.observation.consumed = true
	}
	open.observation = nil
	d.browser.mu.Unlock()
	// Journal failure BEFORE dispatch prevents effects (design §10). The
	// started phase is written by the engine's beforeEffect hook
	// immediately before Page.navigate is sent; the hook also admits the
	// destination on the output gate and the engine site gate — journal
	// first, so a journal failure leaves no gate state behind and the
	// session stays usable. A navigation refused before that boundary
	// (dead engine, unlaunched pipe) never fires the hook: no execution
	// record, no misleading unknown, dispatch none. admittedSite is written
	// under the broker mutex because the engine site gate reads it from the
	// control loop; lane-held readers (act/observe) are serialized by opMu.
	var navJournalErr error
	navStarted := false
	beforeEffect := func() error {
		if lease, _ := ctx.Value(browserDelegateContextKey{}).(*browserDelegateLease); lease != nil && !d.browserDelegateLive(lease) {
			return errors.New("permission_denied: delegate_inactive")
		}
		if jerr := store.BrowserOperationEvent(browserSessionID, operationID, "navigate", "", "", admittedSite, "started", 0, nil); jerr != nil {
			navJournalErr = jerr
			return jerr
		}
		navStarted = true
		open.gate.admitNavigation(admittedSite)
		d.browser.mu.Lock()
		open.admittedSite = admittedSite
		d.browser.mu.Unlock()
		return nil
	}
	navCtx, cancel := context.WithTimeout(ctx, browserReadinessDeadline+browserRequestTimeout)
	defer cancel()
	committedSite, err := open.engine.Navigate(navCtx, open.session, rawURL, beforeEffect)
	if navJournalErr != nil {
		defer d.clearBrowserReservation(browserSessionID)
		d.log.Error("browser navigation could not be journaled before dispatch", "browser_session_id", browserSessionID, "error", navJournalErr.Error())
		return browserResultOutput{}, browserErr("unavailable", "journal_unavailable",
			"the navigation could not be journaled before dispatch; no effects were attempted")
	}
	if err != nil {
		// A navigation failure includes Fetch denial of an ungranted redirect:
		// the request was failed at the pipe, so no ungranted content reached
		// the renderer. Withhold all content and fail the session closed. A
		// journaled started (the send boundary was reached) closes as
		// unknown; a pre-boundary engine failure left no record to close.
		defer d.clearBrowserReservation(browserSessionID)
		open.gate.markUnsafe()
		if navStarted {
			if uerr := store.BrowserOperationEvent(browserSessionID, operationID, "navigate", "", "", admittedSite, "unknown", 0, nil); uerr != nil {
				// The started entry remains open: genuinely unresolved
				// post-dispatch work that store recovery reconciles as
				// unknown (design §10).
				d.log.Error("browser navigation unknown phase could not be journaled", "browser_session_id", browserSessionID, "error", uerr.Error())
			}
		}
		d.hardCloseBrowserSession(context.Background(), browserSessionID, "navigation_blocked")
		return browserResultOutput{}, browserErr("unavailable", "navigation_blocked", err.Error())
	}
	open.gate.recordCommittedSite(committedSite)
	// Journal metadata only: the canonical site, never title or URL path.
	// A journal failure AFTER dispatch withholds page output, tears the
	// engine down and answers unknown/journal_unavailable (design §10).
	jerr := store.BrowserPageEvent(browserSessionID, admittedSite)
	if jerr == nil {
		jerr = store.BrowserOperationEvent(browserSessionID, operationID, "navigate", "", "", admittedSite, "completed", 0, []string{"navigated"})
	}
	if jerr != nil {
		d.log.Error("browser navigation could not be journaled", "browser_session_id", browserSessionID, "error", jerr.Error())
		defer d.clearBrowserReservation(browserSessionID)
		d.hardCloseBrowserSession(context.Background(), browserSessionID, "journal_unavailable")
		idx := 0
		return browserResultOutput{
			V:                      1,
			BrowserSessionID:       browserSessionID,
			State:                  "failed",
			OperationID:            operationID,
			Actions:                []browserActionResult{{Index: 0, Status: "unknown", Effects: []string{"navigated"}}},
			ObservationUnavailable: "terminal",
			Error:                  &browserOperationError{Category: "unavailable", Reason: "journal_unavailable", ActionIndex: &idx, Dispatch: "unknown", Retry: "new_session"},
		}, nil
	}
	if !open.gate.allowOutput() {
		defer d.clearBrowserReservation(browserSessionID)
		if open.gate.withheldReason() == "navigation_blocked" {
			// Committed origin disagrees with the admitted site, or a
			// transition invalidated the continuation: withhold all content
			// and fail closed.
			d.hardCloseBrowserSession(context.Background(), browserSessionID, "navigation_blocked")
			return browserResultOutput{}, browserErr("permission_denied", "navigation_blocked", "page content withheld: committed site is not the admitted site")
		}
		// no_content_surface: internal about:blank is admissible with no
		// content surface; stay live with an explicitly absent observation.
		out := browserResultOutput{
			V:                      1,
			BrowserSessionID:       browserSessionID,
			OperationID:            operationID,
			Actions:                []browserActionResult{{Index: 0, Status: "completed", Effects: []string{"navigated"}}},
			ObservationUnavailable: "policy",
		}
		if record, gerr := store.GetBrowserSession(browserSessionID); gerr == nil {
			out.State = record.State
		}
		if head, herr := store.JournalHead(); herr == nil {
			out.JournalCursor = head
		}
		return out, nil
	}
	out := browserResultOutput{
		V:                1,
		BrowserSessionID: browserSessionID,
		OperationID:      operationID,
		Actions:          []browserActionResult{{Index: 0, Status: "completed", Effects: []string{"navigated"}}},
	}
	d.finishBrowserResult(ctx, store, open, browserSessionID, "", &out)
	return out, nil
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
	if cerr := d.browserDelegateLane(ctx, id); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	d.browser.mu.Lock()
	open, live := d.browser.engines[id]
	d.browser.mu.Unlock()
	if live {
		if cerr := d.browserLane(ctx, id, open); cerr != nil {
			return BrowserSessionRecord{}, cerr
		}
		defer open.opMu.Unlock()
		d.browser.mu.Lock()
		delete(d.browser.engines, id)
		d.browser.mu.Unlock()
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

// browserLane acquires the BrowserSession's operation lane (design §6:
// serialize operations per BrowserSession) and revalidates that the entry is
// still the live one — stop may have removed and closed it while the caller
// waited for the lane. On success the CALLER owns open.opMu and must release
// it (defer open.opMu.Unlock()); on failure the lane is already released.
func (d *Daemon) browserLane(ctx context.Context, browserSessionID string, open *browserSessionOpen) *browserError {
	open.opMu.Lock()
	if cerr := d.browserDelegateLane(ctx, browserSessionID); cerr != nil {
		open.opMu.Unlock()
		return cerr
	}
	d.browser.mu.Lock()
	cur, live := d.browser.engines[browserSessionID]
	d.browser.mu.Unlock()
	if !live || cur != open {
		open.opMu.Unlock()
		return browserErr("invalid_state", "unknown_session", "browser session is not active; start it with browser_start")
	}
	return nil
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
	engine := newCDPBrowser(d.browserBinary())
	engine.oscryptMode = d.cfg.BrowserOSCryptMode
	return engine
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

// browserSiteGate admits only the caller-admitted site while a grant or this
// operation's reservation is live. Blank and non-http sites are denied.
func (d *Daemon) browserSiteGate(open *browserSessionOpen, browserSessionID string) EngineSiteGate {
	return EngineSiteGateFunc(func(site string) bool {
		if site == "" {
			return false
		}
		d.browser.mu.Lock()
		admitted := open.admittedSite
		d.browser.mu.Unlock()
		if admitted == "" || site != admitted {
			return false
		}
		if lease := d.delegateForBrowser(browserSessionID); lease != nil {
			return site == lease.scope.Site && d.browserDelegateLive(lease)
		}
		return d.browserGrantLive(open.sessionID, open.profileID, site, open.ephemeral) ||
			d.browserReservationCovers(browserSessionID, site, time.Now())
	})
}

// openBrowserLogin is the local_ui Open Login handoff (design §9). It persists
// login before any engine change, drops observations, reaps the headless
// engine, and launches the same profile headed. Closing the window is not
// authentication proof; a force-quit fails the session.
func (d *Daemon) openBrowserLogin(ctx context.Context, browserSessionID string) (BrowserSessionRecord, *browserError) {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_store_unwired", "the durable browser store is not wired")
	}
	id := strings.TrimSpace(browserSessionID)
	record, err := store.GetBrowserSession(id)
	if err != nil {
		return BrowserSessionRecord{}, browserErr("permission_denied", "session_not_owned", "no such browser session")
	}
	if record.State != "active" && record.State != "auth_required" {
		return BrowserSessionRecord{}, browserErr("invalid_state", "session_state", "Open Login requires an active or auth_required browser session")
	}
	d.browser.mu.Lock()
	open, live := d.browser.engines[id]
	d.browser.mu.Unlock()
	if !live {
		return BrowserSessionRecord{}, browserErr("invalid_state", "unknown_session", "browser session has no live engine")
	}
	if cerr := d.browserLane(ctx, id, open); cerr != nil {
		return BrowserSessionRecord{}, cerr
	}
	defer open.opMu.Unlock()
	updated, uerr := store.UpdateBrowserSessionState(id, "login", "open_login")
	if uerr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "login_journal_failed")
		return BrowserSessionRecord{}, browserErr("unavailable", "journal_unavailable", "Open Login could not be recorded")
	}
	prevEpoch := open.engine.Generations(open.session).Launch
	d.browser.mu.Lock()
	if open.admittedSite != "" {
		open.resumeSite = open.admittedSite
	}
	open.observation = nil
	open.admittedSite = ""
	open.handoffDone = make(chan struct{})
	d.browser.mu.Unlock()
	closeCtx, cancel := context.WithTimeout(ctx, browserRequestTimeout)
	cerr := open.engine.Close(closeCtx)
	cancel()
	if cerr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "headless_reap_failed")
		return BrowserSessionRecord{}, browserErr("unavailable", "engine_failed", "the headless browser could not be reaped")
	}
	headed, lerr := d.launchLoginEngine(ctx, open, prevEpoch, true)
	if lerr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "headed_launch_failed")
		return BrowserSessionRecord{}, browserErr("unavailable", "browser_launch_failed", lerr.Error())
	}
	d.browser.mu.Lock()
	open.engine = headed
	open.session = ""
	done := open.handoffDone
	d.browser.mu.Unlock()
	go func() {
		defer close(done)
		d.watchHeadedLogin(id, headed)
	}()
	return updated, nil
}

// watchHeadedLogin resumes headless only after a graceful human close.
// WaitExit runs without the operation lane so stop can finish the session.
func (d *Daemon) watchHeadedLogin(id string, headed browserEngine) {
	waiter, ok := headed.(interface{ WaitExit() error })
	if !ok {
		d.hardCloseBrowserSession(context.Background(), id, "headed_unwatchable")
		return
	}
	exitErr := waiter.WaitExit()
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return
	}
	d.browser.mu.Lock()
	open, live := d.browser.engines[id]
	d.browser.mu.Unlock()
	if !live || open.engine != headed {
		return
	}
	open.opMu.Lock()
	defer open.opMu.Unlock()
	record, gerr := store.GetBrowserSession(id)
	if gerr != nil || record.State != "login" {
		return
	}
	if exitErr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "headed_force_quit")
		return
	}
	if _, uerr := store.UpdateBrowserSessionState(id, "starting", "human_window_closed"); uerr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "resume_journal_failed")
		return
	}
	if d.loginResumeGateForTests != nil {
		open.opMu.Unlock()
		d.loginResumeGateForTests()
		open.opMu.Lock()
		record, gerr = store.GetBrowserSession(id)
		if gerr != nil || record.State != "starting" {
			return
		}
		d.browser.mu.Lock()
		_, live = d.browser.engines[id]
		d.browser.mu.Unlock()
		if !live {
			return
		}
	}
	prev := headed.Generations("").Launch
	headless, lerr := d.launchLoginEngine(context.Background(), open, prev, false)
	if lerr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "headless_reopen_failed: "+lerr.Error())
		return
	}
	var cdpSession string
	if _, real := headless.(*cdpBrowser); real {
		for range 25 {
			cdpSession = attachedPageSession(headless)
			if cdpSession != "" {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	if cdpSession == "" {
		pageCtx, pageCancel := context.WithTimeout(context.Background(), browserRequestTimeout)
		var perr error
		cdpSession, perr = headless.NewPage(pageCtx)
		pageCancel()
		if perr != nil {
			_ = headless.Close(context.Background())
			d.hardCloseBrowserSession(context.Background(), id, "headless_reopen_failed: "+perr.Error())
			return
		}
	}
	pageID, iderr := newBrowserOpaqueID("pgw_")
	if iderr != nil {
		_ = headless.Close(context.Background())
		d.hardCloseBrowserSession(context.Background(), id, "headless_reopen_failed")
		return
	}
	d.browser.mu.Lock()
	open.engine = headless
	open.session = cdpSession
	open.pageID = pageID
	open.observation = nil
	open.admittedSite = ""
	d.browser.mu.Unlock()
	if _, uerr := store.UpdateBrowserSessionEngine(id, d.browserEnginePID(headless)); uerr != nil {
		d.hardCloseBrowserSession(context.Background(), id, "resume_journal_failed")
	}
}

// launchLoginEngine starts the next engine on the same profile. headed omits
// the headless flag. The launch epoch continues from the previous engine so a
// new process cannot reuse a pre-login generation.
func (d *Daemon) launchLoginEngine(ctx context.Context, open *browserSessionOpen, prevEpoch int64, headed bool) (browserEngine, error) {
	engine := d.newBrowserEngine()
	if setter, ok := engine.(interface{ setLaunchEpoch(int64) }); ok {
		setter.setLaunchEpoch(prevEpoch)
	}
	if headed {
		if marker, ok := engine.(interface{ markHeadedLogin() }); ok {
			marker.markHeadedLogin()
		}
	}
	profileDir := browserProfileDir(d.cfg.DataDir, open.profileID)
	var lockErr error
	for range 20 {
		lockErr = probeChromiumProfileLock(profileDir)
		if lockErr == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if lockErr != nil {
		return nil, lockErr
	}
	var gate EngineSiteGate
	if headed {
		gate = EngineSiteGateFunc(func(site string) bool { return site != "" })
	} else {
		gate = d.browserSiteGate(open, "")
	}
	launchCtx, cancel := context.WithTimeout(ctx, browserLaunchTimeout)
	defer cancel()
	if err := engine.Launch(launchCtx, profileDir, gate); err != nil {
		return nil, err
	}
	if err := d.qualifyBrowserLaunch(launchCtx, open.binary, engine, ""); err != nil {
		_ = engine.Close(context.Background())
		return nil, err
	}
	return engine, nil
}

func attachedPageSession(engine browserEngine) string {
	cdp, ok := engine.(*cdpBrowser)
	if !ok || cdp.targets == nil {
		return ""
	}
	cdp.targets.mu.Lock()
	defer cdp.targets.mu.Unlock()
	for _, st := range cdp.targets.bySess {
		if st.kind == cdpTargetPage && st.attached && st.sessionID != "" && !st.quarantine {
			return st.sessionID
		}
	}
	return ""
}

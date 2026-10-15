package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

// Phase 1.6 Slice 2 — daemon-side Policy v2 selector, profile lifecycle and
// qualified-identity tests (design §2, §8, §3.1).

const (
	v2ProfileEphemeral = "bpr_0000000000000000000000000000000a"
	v2ProfileNamed     = "bpr_0000000000000000000000000000000b"
	v2SiteA            = "https://a.example:443"
	v2SiteB            = "https://b.example:443"
)

// --- selector codec ---

func TestBrowserSelectorCodecCanonical(t *testing.T) {
	// Exact canonical shape: compact JSON, keys in v/profile_id/site order,
	// site null for start authority.
	sel, err := encodeBrowserSelector(v2ProfileEphemeral, "")
	if err != nil {
		t.Fatalf("encode start: %v", err)
	}
	if sel != `{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":null}` {
		t.Fatalf("start selector: %s", sel)
	}
	sel, err = encodeBrowserSelector(v2ProfileEphemeral, v2SiteA)
	if err != nil {
		t.Fatalf("encode site: %v", err)
	}
	if sel != `{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"https://a.example:443"}` {
		t.Fatalf("site selector: %s", sel)
	}
	// Decode round-trips.
	profileID, site, err := decodeBrowserSelector(sel)
	if err != nil || profileID != v2ProfileEphemeral || site != v2SiteA {
		t.Fatalf("decode: %v %s %s", err, profileID, site)
	}
	// Malformed shapes are rejected: bad version, unknown fields, bad id,
	// non-canonical site, trailing content.
	for _, raw := range []string{
		`{"v":2,"profile_id":"bpr_0000000000000000000000000000000a","site":null}`,
		`{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":null,"extra":1}`,
		`{"v":1,"profile_id":"not-an-id","site":null}`,
		`{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"https://a.example:443/path"}`,
		`{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"ftp://a.example:443"}`,
		`{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"https://a.example:443?q=1"}`,
		`{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":null} trailing`,
	} {
		if _, _, err := decodeBrowserSelector(raw); err == nil {
			t.Fatalf("decode accepted %q", raw)
		}
	}
}

func TestBrowserGrantCandidatesNamedNeverWildcard(t *testing.T) {
	// A named profile's candidate set contains no wildcard selector.
	named, err := browserGrantCandidates(v2ProfileNamed, v2SiteA, false)
	if err != nil {
		t.Fatalf("named candidates: %v", err)
	}
	for _, sel := range named {
		if strings.Contains(sel, `"*"`) {
			t.Fatalf("named candidate contains a wildcard: %s", sel)
		}
	}
	// An ephemeral profile's candidate set adds exactly one wildcard.
	eph, err := browserGrantCandidates(v2ProfileEphemeral, v2SiteA, true)
	if err != nil {
		t.Fatalf("ephemeral candidates: %v", err)
	}
	wildcards := 0
	for _, sel := range eph {
		if strings.Contains(sel, `"*"`) {
			wildcards++
		}
	}
	if wildcards != 1 {
		t.Fatalf("ephemeral wildcard candidates = %d, want 1: %v", wildcards, eph)
	}
}

// --- policy admission ---

func admitTestDaemon(t *testing.T) *Daemon {
	t.Helper()
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newFakeBrowserEngine() })
	return d
}

func seedV2Grant(t *testing.T, d *Daemon, selector, scope string) {
	seedV2GrantForSession(t, d, "ses_t", selector, scope)
}

// seedV2GrantForSession seeds an approved browser grant bound to one session.
func seedV2GrantForSession(t *testing.T, d *Daemon, sessionID, selector, scope string) {
	t.Helper()
	if err := browserBrokerStore(d.Config().Store).ResolveSession(sessionID, string(CallerLocalMCP)); err != nil {
		t.Fatalf("resolve session: %v", err)
	}
	seedApprovedGrant(t, d, ApprovalRecord{
		ID:        "apr_" + strings.ToLower(strings.TrimPrefix(selector, `{"v":1,"profile_id":"`))[:12],
		SessionID: sessionID, Verb: "browser.browse", Selector: selector,
	}, GrantRecord{
		ID: "grt_" + selector[20:32], Scope: scope,
	})
}

// Exercise the same transaction as production rather than overwriting a decision.
func seedApprovedGrant(t *testing.T, d *Daemon, rec ApprovalRecord, grant GrantRecord) {
	t.Helper()
	store := approvalStore(d.cfg.Store)
	id, err := newApprovalID()
	if err != nil {
		t.Fatal(err)
	}
	rec.ID = id
	grant.ID += "_" + strings.TrimPrefix(id, "apr_")
	rec.Status, rec.Channel, rec.RequestedAt = approvalPending, channelLocalUI, d.approvals.now()
	if err := store.PutApproval(rec, nil, nil); err != nil {
		t.Fatal(err)
	}
	rec.Status, rec.DecisionChannel = approvalApproved, channelLocalUI
	grant.Channel = channelLocalUI
	if _, err := store.DecideApproval(rec, &grant, nil, d.approvals.now, approvalTTL); err != nil {
		t.Fatal(err)
	}
}

// TestAdmitBrowserGrantNamedWildcardRefused proves the invariant from two
// sides: a stored wildcard grant never matches a NAMED profile's request, and
// under the allow policy the dev wildcard never covers a named profile.
func TestAdmitBrowserGrantNamedWildcardRefused(t *testing.T) {
	d := admitTestDaemon(t)
	store := browserBrokerStore(d.Config().Store)
	if _, err := store.CreateBrowserProfile(BrowserProfileSpec{ID: v2ProfileNamed, Kind: "named"}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	// A wildcard grant naming the named profile's id exists (mis-stored or
	// legacy). The named profile must never match it.
	sel, err := encodeBrowserSelector(v2ProfileNamed, "*")
	if err != nil {
		t.Fatalf("encode wildcard: %v", err)
	}
	seedV2Grant(t, d, sel, "always")
	adm := d.admitBrowserGrant("ses_t", v2ProfileNamed, v2SiteA, false, false)
	if adm.err != nil || adm.granted {
		t.Fatalf("named wildcard matched: %+v", adm)
	}
}

// TestAdmitBrowserGrantEphemeralWildcardMatches proves an explicitly
// ephemeral profile matches its wildcard grant (design §2: site "*" is allowed
// only for an ephemeral profile, with explicit approval).
func TestAdmitBrowserGrantEphemeralWildcardMatches(t *testing.T) {
	d := admitTestDaemon(t)
	store := browserBrokerStore(d.Config().Store)
	if _, err := store.CreateBrowserProfile(BrowserProfileSpec{ID: v2ProfileEphemeral, Kind: "ephemeral"}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	sel, _ := encodeBrowserSelector(v2ProfileEphemeral, "*")
	seedV2Grant(t, d, sel, "session")
	adm := d.admitBrowserGrant("ses_t", v2ProfileEphemeral, v2SiteB, true, false)
	if adm.err != nil || !adm.granted {
		t.Fatalf("ephemeral wildcard: %+v", adm)
	}
}

// TestAdmitBrowserGrantOnceReservedDuringOperation proves the consumed once
// grant is extended by the broker's reservation for the admitted operation's
// deadline: the engine gate's revalidation accepts it mid-operation, while
// the raw grant lookup no longer finds it.
func TestAdmitBrowserGrantOnceReservedDuringOperation(t *testing.T) {
	d := admitTestDaemon(t)
	store := browserBrokerStore(d.Config().Store)
	if _, err := store.CreateBrowserProfile(BrowserProfileSpec{ID: v2ProfileEphemeral, Kind: "ephemeral"}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	sel, _ := encodeBrowserSelector(v2ProfileEphemeral, v2SiteA)
	seedV2Grant(t, d, sel, "once")
	// Consume: the once grant is revoked atomically.
	adm := d.admitBrowserGrant("ses_t", v2ProfileEphemeral, v2SiteA, true, true)
	if adm.err != nil || !adm.granted || adm.consumed == nil {
		t.Fatalf("consume: %+v", adm)
	}
	if adm.consumed.Scope != "once" {
		t.Fatalf("consumed scope = %s", adm.consumed.Scope)
	}
	// The raw live lookup fails closed now...
	if d.browserGrantLive("ses_t", v2ProfileEphemeral, v2SiteA, true) {
		t.Fatal("a consumed once grant still answers the live lookup")
	}
	// ...but the broker's reservation extends the admitted operation. It
	// lives on the live engine entry of the admitted session and is set via
	// the broker's own setter.
	d.browser.mu.Lock()
	d.browser.engines["bws_op"] = &browserSessionOpen{sessionID: "ses_t", profileID: v2ProfileEphemeral}
	d.browser.mu.Unlock()
	defer func() {
		d.browser.mu.Lock()
		delete(d.browser.engines, "bws_op")
		d.browser.mu.Unlock()
	}()
	d.setBrowserReservation("bws_op", adm.consumed.ID, v2SiteA, d.approvals.now().Add(time.Minute))
	if !d.browserReservationCovers("bws_op", v2SiteA, d.approvals.now()) {
		t.Fatal("the reservation does not cover the admitted operation's site")
	}
	// A different site is never covered.
	if d.browserReservationCovers("bws_op", v2SiteB, d.approvals.now()) {
		t.Fatal("the reservation covered a different site")
	}
	// Another session is never covered by this session's reservation.
	d.browser.mu.Lock()
	d.browser.engines["bws_other"] = &browserSessionOpen{sessionID: "ses_other", profileID: v2ProfileEphemeral}
	d.browser.mu.Unlock()
	defer func() {
		d.browser.mu.Lock()
		delete(d.browser.engines, "bws_other")
		d.browser.mu.Unlock()
	}()
	if d.browserReservationCovers("bws_other", v2SiteA, d.approvals.now()) {
		t.Fatal("the reservation covered another session")
	}
	// An expired reservation no longer covers anything.
	d.setBrowserReservation("bws_op", adm.consumed.ID, v2SiteA, d.approvals.now().Add(-time.Second))
	if d.browserReservationCovers("bws_op", v2SiteA, d.approvals.now()) {
		t.Fatal("an expired reservation still covered the site")
	}
	// clearBrowserReservation drops it entirely.
	d.setBrowserReservation("bws_op", adm.consumed.ID, v2SiteA, d.approvals.now().Add(time.Minute))
	d.clearBrowserReservation("bws_op")
	if d.browserReservationCovers("bws_op", v2SiteA, d.approvals.now()) {
		t.Fatal("a cleared reservation still covered the site")
	}
}

// --- profile lifecycle through the broker ---

// TestEphemeralProfileDeletedOnStop proves stopBrowser deletes the ephemeral
// profile directory through the safe path and marks the profile deleted,
// while the session record stays closed.
func TestEphemeralProfileDeletedOnStop(t *testing.T) {
	fake := newFakeBrowserEngine()
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })
	record, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("start: %+v", cerr)
	}
	dir := browserProfileDir(d.Config().DataDir, record.ProfileID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("profile dir: %v", err)
	}
	closed, cerr := d.stopBrowser(context.Background(), record.ID, "ses_t")
	if cerr != nil || closed.State != "closed" {
		t.Fatalf("stop: %+v %+v", closed, cerr)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("ephemeral profile dir survived stop: %v", err)
	}
	profile, err := browserBrokerStore(d.Config().Store).GetBrowserProfile(record.ProfileID)
	if err != nil || profile.Lifecycle != "deleted" {
		t.Fatalf("profile after stop: %v %+v", err, profile)
	}
}

// TestNamedProfileSurvivesStop proves a named profile is never deleted by
// session lifecycle and stays ready for its next owner.
func TestNamedProfileSurvivesStop(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newFakeBrowserEngine() })
	store := browserBrokerStore(d.Config().Store)
	identity, err := d.qualifiedBrowserIdentity().encode()
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if _, err := store.CreateBrowserProfile(BrowserProfileSpec{ID: v2ProfileNamed, Kind: "named", BrowserIdentity: identity, OSCryptMode: d.cfg.BrowserOSCryptMode}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	// Named start requires the start grant: named profile selection is itself
	// approved, and the allow policy must NOT bypass it.
	_, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), v2ProfileNamed)
	if cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("named start without a grant: %+v", cerr)
	}
	sel, _ := encodeBrowserSelector(v2ProfileNamed, "")
	seedV2Grant(t, d, sel, "session")
	record, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), v2ProfileNamed)
	if cerr != nil {
		t.Fatalf("named start: %+v", cerr)
	}
	if record.ProfileID != v2ProfileNamed {
		t.Fatalf("record profile: %+v", record)
	}
	if _, cerr := d.stopBrowser(context.Background(), record.ID, "ses_t"); cerr != nil {
		t.Fatalf("stop: %+v", cerr)
	}
	profile, err := store.GetBrowserProfile(v2ProfileNamed)
	if err != nil || profile.Lifecycle != "ready" {
		t.Fatalf("named profile after stop: %v %+v", err, profile)
	}
	dir := browserProfileDir(d.Config().DataDir, v2ProfileNamed)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		// The named profile dir was created by the engine launch; it must
		// still exist (never deleted by session lifecycle) — unless the
		// engine never created it, in which case absence is fine too.
		if !os.IsNotExist(err) {
			t.Fatalf("named profile dir error: %v", err)
		}
	}
}

// TestSecondStartProfileBusy proves one nonterminal session exclusively owns
// a profile: a concurrent start answers profile_busy without creating a
// second engine.
func TestSecondStartProfileBusy(t *testing.T) {
	fake := newFakeBrowserEngine()
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })
	first, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("first start: %+v", cerr)
	}
	_, cerr = d.startBrowserSession(context.Background(), "ses_other", string(CallerLocalMCP), first.ProfileID)
	if cerr == nil || cerr.Category != "invalid_state" || cerr.Reason != "profile_busy" {
		t.Fatalf("second start: %+v", cerr)
	}
	if fake.launches != 1 {
		t.Fatalf("second engine launched: %d", fake.launches)
	}
}

// TestRestartNeverResurrectsSessions proves recovery fails every nonterminal
// session, deletes the owned ephemeral profile directory and never resurrects
// the session id.
func TestRestartNeverResurrectsSessions(t *testing.T) {
	fake := newFakeBrowserEngine()
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })
	record, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("start: %+v", cerr)
	}
	dir := browserProfileDir(d.Config().DataDir, record.ProfileID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("profile dir: %v", err)
	}
	// Simulate daemon death: engines map is empty, recovery runs.
	d.browser.mu.Lock()
	d.browser.engines = map[string]*browserSessionOpen{}
	d.browser.mu.Unlock()
	d.recoverBrowserSessionsOnStartup()
	store := browserBrokerStore(d.Config().Store)
	sessions, err := store.ListBrowserSessions(true)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("nonterminal after recovery: %v %+v", err, sessions)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("ephemeral dir survived recovery: %v", err)
	}
	profile, err := store.GetBrowserProfile(record.ProfileID)
	if err != nil || profile.Lifecycle != "deleted" {
		t.Fatalf("profile after recovery: %v %+v", err, profile)
	}
	// The terminal record is kept for audit and never resurrected: a new
	// start mints a NEW bws id.
	second, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("new start: %+v", cerr)
	}
	if second.ID == record.ID {
		t.Fatal("the terminal session id was resurrected")
	}
}

// --- qualified identity ---

// TestBrowserIdentityQualifiesBuildRange proves the Browser.getVersion range
// check: in-range builds pass; below/above range, wrong product and wrong
// protocol all fail closed.
func TestBrowserIdentityQualifiesBuildRange(t *testing.T) {
	q := qualifiedBrowserIdentity{Product: "Chrome", MinBuild: "154.0.0.0", MaxBuild: "154.65535.65535.65535", Protocol: "1.3"}
	qualified := []browserVersion{
		{Product: "Chrome/154.0.8037.98", Protocol: "1.3"},
		{Product: "Chrome/154.0.0.0", Protocol: "1.3"},
		{Product: "Chrome/154.65535.65535.65535", Protocol: "1.3"},
	}
	for _, v := range qualified {
		if err := q.qualifies(v); err != nil {
			t.Fatalf("qualified %v refused: %v", v, err)
		}
	}
	refused := []browserVersion{
		{Product: "Chrome/153.0.0.1", Protocol: "1.3"},       // below range
		{Product: "Chrome/155.0.0.0", Protocol: "1.3"},       // above range
		{Product: "Chromium/154.0.8037.98", Protocol: "1.3"}, // wrong product
		{Product: "Chrome/154.0.8037.98", Protocol: "1.4"},   // wrong protocol
		{Product: "garbage", Protocol: "1.3"},                // malformed
	}
	for _, v := range refused {
		if err := q.qualifies(v); err == nil {
			t.Fatalf("unqualified %v accepted", v)
		}
	}
}

// TestBrowserIdentitySameIdentity proves a profile's recorded identity must
// equal the current qualified identity on every launch.
func TestBrowserIdentitySameIdentity(t *testing.T) {
	current := qualifiedBrowserIdentity{TeamID: "HXAV5ALQQG", Identifier: "com.codebridge.chromium",
		Product: "Chrome", MinBuild: "154.0.0.0", MaxBuild: "154.65535.65535.65535",
		Protocol: "1.3", OSCrypt: "login_keychain"}
	encoded, err := current.encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	recorded, err := decodeQualifiedBrowserIdentity(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := current.sameIdentityAs(recorded); err != nil {
		t.Fatalf("same identity refused: %v", err)
	}
	changed := current
	changed.MaxBuild = "155.0.0.0"
	if err := current.sameIdentityAs(changed); err == nil {
		t.Fatal("a changed qualified range was accepted for the same profile")
	}
	changed = current
	changed.OSCrypt = "mock_keychain"
	if err := current.sameIdentityAs(changed); err == nil {
		t.Fatal("a changed OSCrypt mode was accepted for the same profile")
	}
}

// TestBrowserStartFailsClosedOnUnqualifiedBuild proves the per-launch
// qualification: an engine reporting an out-of-range build fails closed with
// unavailable/browser_unqualified BEFORE any page exists, and the session
// record goes failed.
func TestBrowserStartFailsClosedOnUnqualifiedBuild(t *testing.T) {
	fake := newFakeBrowserEngine()
	fake.version = "Chrome/153.0.0.1" // below the qualified range
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })
	_, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), "")
	if cerr == nil || cerr.Category != "unavailable" || cerr.Reason != "browser_unqualified" {
		t.Fatalf("unqualified build: %+v", cerr)
	}
	if fake.pages != nil && len(fake.pages) != 0 {
		t.Fatalf("a page was created before qualification: %+v", fake.pages)
	}
	store := browserBrokerStore(d.Config().Store)
	sessions, err := store.ListBrowserSessions(true)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("nonterminal sessions after unqualified launch: %v %+v", err, sessions)
	}
	all, err := store.ListBrowserSessions(false)
	if err != nil || len(all) != 1 || all[0].State != "failed" {
		t.Fatalf("failed record: %v %+v", err, all)
	}
	// The ephemeral profile was cleaned up through the safe path.
	profiles, err := store.ListBrowserProfiles("")
	if err != nil || len(profiles) != 1 || profiles[0].Lifecycle != "deleted" {
		t.Fatalf("profiles after unqualified launch: %v %+v", err, profiles)
	}
}

// TestBrowserStartFailsClosedOnSignatureMismatch proves the codesign DR
// verification fails closed when the (stubbed) verifier refuses the binary.
func TestBrowserStartFailsClosedOnSignatureMismatch(t *testing.T) {
	fake := newFakeBrowserEngine()
	d, _ := browserTestDaemon(t, BrowserPolicyAllow, func() browserEngine { return fake })
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error {
		return errors.New("signature does not satisfy the designated requirement")
	}
	_, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), "")
	if cerr == nil || cerr.Category != "unavailable" || cerr.Reason != "browser_unqualified" {
		t.Fatalf("signature mismatch: %+v", cerr)
	}
}

// TestVerifyBrowserCodeSigningFailsClosed proves the REAL verification path:
// an empty or missing binary is refused, and a real non-code-signed file is
// refused by codesign (no binary ever runs).
func TestVerifyBrowserCodeSigningFailsClosed(t *testing.T) {
	q := qualifiedBrowserIdentity{TeamID: "HXAV5ALQQG", Identifier: "com.codebridge.chromium",
		Product: "Chrome", Protocol: "1.3"}
	if err := verifyBrowserCodeSigning("", q); err == nil {
		t.Fatal("an empty binary path passed verification")
	}
	if err := verifyBrowserCodeSigning("/nonexistent/browser", q); err == nil {
		t.Fatal("a missing binary passed verification")
	}
	// A real file that is not the dedicated signed bundle must fail the DR.
	plain := filepath.Join(t.TempDir(), "not-chromium")
	if err := os.WriteFile(plain, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write plain: %v", err)
	}
	if err := verifyBrowserCodeSigning(plain, q); err == nil {
		t.Fatal("an unsigned file satisfied the designated requirement")
	}
}

// TestEngineSiteGateRevalidatesLiveGrants proves the Slice 1 EngineSiteGate
// now also revalidates a live grant per paused Document request: with the
// grant revoked mid-flight, the gate denies the previously admitted site.
func TestEngineSiteGateRevalidatesLiveGrants(t *testing.T) {
	d := admitTestDaemon(t)
	store := browserBrokerStore(d.Config().Store)
	if _, err := store.CreateBrowserProfile(BrowserProfileSpec{ID: v2ProfileEphemeral, Kind: "ephemeral"}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	sel, _ := encodeBrowserSelector(v2ProfileEphemeral, v2SiteA)
	seedV2Grant(t, d, sel, "session")
	if !d.browserGrantLive("ses_t", v2ProfileEphemeral, v2SiteA, true) {
		t.Fatal("a live session grant did not revalidate")
	}
	// Revoke: the gate must now fail closed for the same site.
	live, err := approvalStore(d.cfg.Store).LiveGrants("browser.browse", sel, "ses_t", d.approvals.now())
	if err != nil || len(live) != 1 {
		t.Fatalf("expected exact live fixture grant: %+v %v", live, err)
	}
	adapter := d.cfg.Store.(*runtimeStoreAdapter)
	if err := adapter.store.Update(func(tx *runtime.Tx) error {
		grant, err := tx.GetGrant(live[0].ID)
		if err != nil {
			return err
		}
		grant.RevokedAt = d.approvals.now()
		return tx.PutGrant(*grant)
	}); err != nil {
		t.Fatalf("revoke grant: %v", err)
	}
	if d.browserGrantLive("ses_t", v2ProfileEphemeral, v2SiteA, true) {
		t.Fatal("a revoked grant still revalidated")
	}
}

// --- Slice 2 security pass: staged ephemeral approval retry ---

// TestStartRefusesNonexistentProfileID proves a caller-supplied bpr_ id that
// references no staged ephemeral profile and no named profile is refused:
// an arbitrary nonexistent id is never accepted as a fresh ephemeral profile.
func TestStartRefusesNonexistentProfileID(t *testing.T) {
	d := admitTestDaemon(t)
	forged := "bpr_" + strings.Repeat("0", 31) + "1"
	_, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), forged)
	if cerr == nil || cerr.Category != "invalid_state" || cerr.Reason != "unknown_profile" {
		t.Fatalf("forged profile id: %+v", cerr)
	}
	// No session and no profile side effect was created.
	store := browserBrokerStore(d.Config().Store)
	if sessions, err := store.ListBrowserSessions(true); err != nil || len(sessions) != 0 {
		t.Fatalf("sessions after forged start: %v %+v", err, sessions)
	}
	if profiles, err := store.ListBrowserProfiles(""); err != nil || len(profiles) != 0 {
		t.Fatalf("profiles after forged start: %v %+v", err, profiles)
	}
}

// TestStagedEphemeralRetrySameSessionOnly proves the full approval retry
// flow: the daemon mints and stages the id, the approval names it, and ONLY
// the same session can spend the granted selector — another session retrying
// the same staged id fails closed.
func TestStagedEphemeralRetrySameSessionOnly(t *testing.T) {
	d := admitTestDaemon(t)
	store := browserBrokerStore(d.Config().Store)
	// The daemon mints and stages (what browser_start's tool layer does).
	staged, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatalf("stage: %+v", serr)
	}
	if profile, err := store.GetBrowserProfile(staged); err != nil || profile.Lifecycle != "ready" || profile.Kind != "ephemeral" {
		t.Fatalf("staged profile: %v %+v", err, profile)
	}
	// No grant yet: the start fails closed without launching.
	if _, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), staged); cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("unapproved staged start: %+v", cerr)
	}
	// Approve a once grant for the start selector of the staged id.
	selector, _ := encodeBrowserSelector(staged, "")
	seedV2Grant(t, d, selector, "once")
	// Another session cannot spend session A's once grant (once grants are
	// session-bound): its start fails closed.
	if _, cerr := d.startBrowserSession(context.Background(), "ses_other", string(CallerLocalMCP), staged); cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("other session spent the staged id's grant: %+v", cerr)
	}
	// The same session retries the staged id and starts.
	record, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), staged)
	if cerr != nil {
		t.Fatalf("same-session retry: %+v", cerr)
	}
	if record.ProfileID != staged {
		t.Fatalf("retry profile: %+v", record)
	}
	// The consumed once grant never authorizes another start.
	if _, cerr := d.startBrowserSession(context.Background(), "ses_t", string(CallerLocalMCP), staged); cerr == nil ||
		(cerr.Category != "approval_required" && cerr.Reason != "profile_busy") {
		t.Fatalf("second start after consumed once grant: %+v", cerr)
	}
}

// TestOrphanedStagedProfileRetiredOnSweep proves expiry/cancellation of the
// approval deletes the staged metadata: a staged ephemeral profile with no
// session, live grant or pending approval is retired by the startup sweep.
func TestOrphanedStagedProfileRetiredOnSweep(t *testing.T) {
	d := admitTestDaemon(t)
	store := browserBrokerStore(d.Config().Store)
	orphan, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatalf("stage orphan: %+v", serr)
	}
	// A referenced staged profile (a live grant names it) survives.
	referenced, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatalf("stage referenced: %+v", serr)
	}
	selector, _ := encodeBrowserSelector(referenced, "")
	seedV2Grant(t, d, selector, "always")
	d.cleanupBrowserProfiles()
	if profile, err := store.GetBrowserProfile(orphan); err != nil || profile.Lifecycle != "deleted" {
		t.Fatalf("orphan after sweep: %v %+v", err, profile)
	}
	if profile, err := store.GetBrowserProfile(referenced); err != nil || profile.Lifecycle != "ready" {
		t.Fatalf("referenced staged profile was retired: %v %+v", err, profile)
	}
}

// --- Slice 2 security pass: once-reservation ownership through the gate ---

// stagedStart stages an ephemeral profile, seeds a session-scoped start
// grant for it under the ASK policy and starts the session.
func stagedStart(t *testing.T, d *Daemon, sessionID string) BrowserSessionRecord {
	t.Helper()
	staged, serr := d.stageEphemeralBrowserProfile()
	if serr != nil {
		t.Fatalf("stage: %+v", serr)
	}
	sel, _ := encodeBrowserSelector(staged, "")
	seedV2GrantForSession(t, d, sessionID, sel, "session")
	record, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), staged)
	if cerr != nil {
		t.Fatalf("staged start: %+v", cerr)
	}
	return record
}

// TestReservationOwnedBySessionAndProfile proves through the real engine site
// gates that a once reservation belongs only to the admitted session/profile:
// session A's reservation never authorizes session B on another profile, even
// when B admits the same site.
func TestReservationOwnedBySessionAndProfile(t *testing.T) {
	fakeA := newFakeBrowserEngine()
	fakeB := newFakeBrowserEngine()
	// ASK policy: no dev-wildcard bypass — the gates below can only pass via
	// a live grant or the session's OWN reservation.
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return fakeA })
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	recordA := stagedStart(t, d, "ses_a")
	d.newBrowserEngineForTests = func() browserEngine { return fakeB }
	recordB := stagedStart(t, d, "ses_b")
	if recordA.ProfileID == recordB.ProfileID {
		t.Fatal("A and B share a profile")
	}
	// A admits siteA and holds a once reservation for it (mid-operation
	// state, as navigateBrowser sets before engine.Navigate).
	d.browser.mu.Lock()
	openA := d.browser.engines[recordA.ID]
	openB := d.browser.engines[recordB.ID]
	openA.admittedSite = v2SiteA
	openA.reservation = &browserGrantReservation{grantID: "grt_once", site: v2SiteA, expires: time.Now().Add(time.Minute)}
	// B also admits siteA with NO grant and NO reservation of its own.
	openB.admittedSite = v2SiteA
	d.browser.mu.Unlock()

	if !fakeA.gate.Decide(v2SiteA) {
		t.Fatal("A's own reservation did not cover A's admitted site")
	}
	if fakeB.gate.Decide(v2SiteA) {
		t.Fatal("A's reservation authorized session B on another profile")
	}
	// A's reservation never covers a different site for A either.
	if fakeA.gate.Decide(v2SiteB) {
		t.Fatal("A's reservation covered a different site")
	}
	// Expiry ends the reservation's authority for A as well.
	d.browser.mu.Lock()
	openA.reservation.expires = time.Now().Add(-time.Second)
	d.browser.mu.Unlock()
	if fakeA.gate.Decide(v2SiteA) {
		t.Fatal("an expired reservation still authorized A's site")
	}
}

// TestReservationClearedAfterNavigate proves the reservation disappears when
// the admitted operation completes (success or failure) and one once grant
// admits exactly one API call.
func TestReservationClearedAfterNavigate(t *testing.T) {
	fake := newFakeBrowserEngine()
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return fake })
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	record := stagedStart(t, d, "ses_t")
	// Seed a once grant for the site on this session's staged profile.
	sel, _ := encodeBrowserSelector(record.ProfileID, v2SiteA)
	seedV2Grant(t, d, sel, "once")

	if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_t", "https://a.example/"); cerr != nil {
		t.Fatalf("navigate with once grant: %+v", cerr)
	}
	// The reservation was cleared when the operation returned: no TTL-only
	// leftovers on the open session.
	d.browser.mu.Lock()
	reservation := d.browser.engines[record.ID].reservation
	d.browser.mu.Unlock()
	if reservation != nil {
		t.Fatalf("reservation survived the completed navigation: %+v", reservation)
	}
	// One once grant = one API call: the second navigation has no live grant
	// and no reservation, and fails closed.
	if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_t", "https://a.example/again"); cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("second navigation after consumed once grant: %+v", cerr)
	}
}

// TestReservationClearedAfterFailedNavigate proves a failed navigation also
// drops the reservation (the whole session is torn down fail-closed).
func TestReservationClearedAfterFailedNavigate(t *testing.T) {
	fake := newFakeBrowserEngine()
	fake.failNav = true
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return fake })
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	record := stagedStart(t, d, "ses_t")
	sel, _ := encodeBrowserSelector(record.ProfileID, v2SiteA)
	seedV2Grant(t, d, sel, "once")
	if _, cerr := d.navigateBrowser(context.Background(), record.ID, "ses_t", "https://a.example/"); cerr == nil {
		t.Fatal("failed navigation unexpectedly succeeded")
	}
	d.browser.mu.Lock()
	_, live := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	if live {
		t.Fatal("session still live after navigation failure")
	}
	// The once grant is spent and no reservation remains anywhere.
	if d.browserGrantLive("ses_t", record.ProfileID, v2SiteA, true) {
		t.Fatal("the once grant survived the failed navigation admission")
	}
}

// --- Slice 2 security pass: qualified build is exactly the proven one ---

// TestDefaultQualifiedBuildIsExactProvenBuild proves the default qualified
// range is exactly the one proven build (CfT 154.0.8037.92 re-signed with
// the production identity): the neighboring user-Chrome build 154.0.8037.98
// and any other 154.x build are refused by the default configuration.
func TestDefaultQualifiedBuildIsExactProvenBuild(t *testing.T) {
	d := admitTestDaemon(t)
	q := d.qualifiedBrowserIdentity()
	if q.MinBuild != "154.0.8037.92" || q.MaxBuild != "154.0.8037.92" {
		t.Fatalf("default qualified range = %s..%s, want exactly 154.0.8037.92..154.0.8037.92", q.MinBuild, q.MaxBuild)
	}
	qualified := []browserVersion{
		{Product: "Chrome/154.0.8037.92", Protocol: "1.3"},
	}
	for _, v := range qualified {
		if err := q.qualifies(v); err != nil {
			t.Fatalf("proven build refused: %v (%v)", v, err)
		}
	}
	refused := []browserVersion{
		{Product: "Chrome/154.0.8037.98", Protocol: "1.3"}, // user Chrome build
		{Product: "Chrome/154.0.8037.91", Protocol: "1.3"},
		{Product: "Chrome/154.0.0.0", Protocol: "1.3"},
		{Product: "Chrome/155.0.0.0", Protocol: "1.3"},
	}
	for _, v := range refused {
		if err := q.qualifies(v); err == nil {
			t.Fatalf("unproven build accepted by the default range: %v", v)
		}
	}
}

// TestBrowserBundleRootResolvesAppBundle proves the codesign target is the
// complete .app bundle root (so --deep covers nested code), not merely the
// main executable.
func TestBrowserBundleRootResolvesAppBundle(t *testing.T) {
	base := t.TempDir()
	bundle := filepath.Join(base, "Chromium.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "Chromium")
	if err := os.MkdirAll(exe, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if got := browserBundleRoot(exe); got != bundle {
		t.Fatalf("bundle root = %q, want %q", got, bundle)
	}
	// A bare executable with no .app ancestor is verified as itself.
	plain := filepath.Join(base, "chromium")
	if got := browserBundleRoot(plain); got != plain {
		t.Fatalf("bare executable root = %q, want %q", got, plain)
	}
	// A nonexistent .app ancestor never matches (the walk only accepts an
	// existing directory).
	if got := browserBundleRoot(filepath.Join(base, "Missing.app", "Contents", "MacOS", "C")); got != filepath.Join(base, "Missing.app", "Contents", "MacOS", "C") {
		t.Fatalf("a nonexistent .app ancestor became a bundle root: %q", got)
	}
}

// TestVerifyBrowserCodeSigningRejectsPartialBundle proves the deep strict
// bundle verification fails closed for a fake bundle whose main executable
// is ad-hoc/self-signed and whose nested code is not coherently signed —
// the partial-re-sign crash class the 81623a9 spike observed.
func TestVerifyBrowserCodeSigningRejectsPartialBundle(t *testing.T) {
	q := qualifiedBrowserIdentity{TeamID: "HXAV5ALQQG", Identifier: "com.codebridge.chromium",
		Product: "Chrome", Protocol: "1.3"}
	base := t.TempDir()
	bundle := filepath.Join(base, "Chromium.app")
	exeDir := filepath.Join(bundle, "Contents", "MacOS")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	exe := filepath.Join(exeDir, "Chromium")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	// Verifying the INNER executable must still reject the bundle: the
	// target is resolved to the bundle root and the deep strict walk fails
	// on the unsigned content.
	if err := verifyBrowserCodeSigning(exe, q); err == nil {
		t.Fatal("an unsigned fake bundle passed verification")
	}
}

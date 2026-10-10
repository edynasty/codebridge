package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

// Phase 1.6 Slice 4 — real-Chromium secure_fill fixtures (acceptance A13/A14).
//
// Empirical proofs against the qualified Chromium build, opt-in via
// CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 like every other real-browser
// fixture. The broker-level fixtures serve TLS pages (secure_fill binds an
// exact https origin) and disable certificate errors ON THE TEST'S PAGE
// SESSION ONLY through the standard Security domain — the production engine
// never calls it.
//
// Proven here with the production engine, broker, journal and redactor:
//   - a guarded secure fill writes both native fields of a real https login
//     form, never submits it, and journals started/completed with the
//     credential id;
//   - a hostile page reflection of the written values is redacted out of the
//     Result envelope and every later observation (known-secret filter);
//   - a cross-origin ANCESTOR between two credential-origin documents is
//     refused by the in-page guard before any effect (engine surface, which
//     owns the guard: the broker's EngineSiteGate admits only the navigated
//     site and would block the middle frame before the guard ever runs);
//   - a wrong top-document origin and a wrong scheme are preflight refusals
//     with dispatch none, no secure_fill journal rows and no DOM write.

const secureFillRealUser = "real-fixture-user@example.test"
const secureFillRealPassword = "real-fixture-pass-8Hk2!"

// secureFillLoginHTML is the login form: one form owner, a text username and
// a native password field, a reflection div fed by input events (a hostile
// page echoing exactly what was written) and a submit trap.
const secureFillLoginHTML = `<!DOCTYPE html><html><head><title>Secure Login</title></head><body>
<form id="login" onsubmit="window.submitted = true; return false">
<label for="u">User</label><input id="u" name="u" type="text" value="">
<label for="p">Secret</label><input id="p" name="p" type="password" value="">
</form>
<div id="reflect"></div>
<script>
window.submitted = false;
['u','p'].forEach(function (id) {
  document.getElementById(id).addEventListener('input', function () {
    document.getElementById('reflect').textContent =
      document.getElementById('u').value + ' ' + document.getElementById('p').value;
  });
});
</script></body></html>`

// secureFillPlainServers hosts two plain-HTTP origins for the engine-level
// guard fixture: the guard compares exact origin strings, and the https
// requirement is broker preflight, not the engine guard.
type secureFillPlainServers struct {
	a *httptest.Server
	b *httptest.Server
}

func newSecureFillPlainServers(t *testing.T) *secureFillPlainServers {
	t.Helper()
	mk := func() *httptest.Server {
		mux := http.NewServeMux()
		mux.HandleFunc("/login", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, secureFillLoginHTML) })
		mux.HandleFunc("/host", func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `<!DOCTYPE html><html><head><title>Host</title></head><body>host page</body></html>`)
		})
		mux.HandleFunc("/middle", func(w http.ResponseWriter, r *http.Request) {
			a := r.URL.Query().Get("a")
			if a == "" {
				http.Error(w, "missing a", http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, `<!DOCTYPE html><html><head><title>Middle</title></head><body><iframe id="fr" src="%s/login"></iframe></body></html>`, a)
		})
		return httptest.NewServer(mux)
	}
	s := &secureFillPlainServers{a: mk(), b: mk()}
	t.Cleanup(s.a.Close)
	t.Cleanup(s.b.Close)
	return s
}

// slice3SecureFillRealServers hosts the TLS origins: a and b are TLS origins
// on the same host with different ports, plain is an http origin for the
// scheme refusal.
type slice3SecureFillRealServers struct {
	a     *httptest.Server
	b     *httptest.Server
	plain *httptest.Server
}

func newSlice3SecureFillRealServers(t *testing.T) *slice3SecureFillRealServers {
	t.Helper()
	login := func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, secureFillLoginHTML) }
	muxA := http.NewServeMux()
	muxA.HandleFunc("/login", login)
	muxA.HandleFunc("/host", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!DOCTYPE html><html><head><title>Host</title></head><body>host page</body></html>`)
	})
	muxB := http.NewServeMux()
	muxB.HandleFunc("/login", login)
	muxP := http.NewServeMux()
	muxP.HandleFunc("/login", login)
	s := &slice3SecureFillRealServers{
		a:     httptest.NewTLSServer(muxA),
		b:     httptest.NewTLSServer(muxB),
		plain: httptest.NewServer(muxP),
	}
	t.Cleanup(s.a.Close)
	t.Cleanup(s.b.Close)
	t.Cleanup(s.plain.Close)
	return s
}

// seedSecureFillSiteGrant seeds one approved browser.browse grant whose ids
// derive from the WHOLE selector. The shared seedV2GrantForSession derives
// them from the profile slice only, so several site grants on one profile
// would overwrite each other.
func seedSecureFillSiteGrant(t *testing.T, d *Daemon, sessionID, selector string) {
	t.Helper()
	sum := sha256.Sum256([]byte(selector))
	if err := approvalStore(d.Config().Store).PutApproval(ApprovalRecord{
		ID: "apr_" + hex.EncodeToString(sum[8:14]), SessionID: sessionID,
		Verb: "browser.browse", Selector: selector,
		Status: "approved", Channel: "local_ui", RequestedAt: d.approvals.now(),
	}, &GrantRecord{
		ID: "grt_" + hex.EncodeToString(sum[:6]), Verb: "browser.browse", Selector: selector,
		Scope: "session", SessionID: sessionID, Channel: "local_ui", CreatedAt: d.approvals.now(),
	}, nil); err != nil {
		t.Fatalf("seed site grant: %v", err)
	}
}

// secureFillRealFixture runs the full daemon stack over the real qualified
// Chromium with a ready credential and a local_ui secret.read grant.
type secureFillRealFixture struct {
	d          *Daemon
	bws        string
	page       string
	session    string
	caller     string
	credential credentialMetadata
}

func newSecureFillRealFixture(t *testing.T, fs *slice3SecureFillRealServers, sessionID string) *secureFillRealFixture {
	t.Helper()
	binary := fixtureBinary(t)
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newCDPBrowser(binary) })
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	d.cfg.Secrets = newMemorySecretStore()
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatalf("stage profile: %v", cerr)
	}
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, ""), "session")
	record, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), profileID)
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	// Admit every fixture origin: A (credential origin), B (other https
	// origin) and the plain http origin (scheme refusal).
	for _, u := range []string{fs.a.URL, fs.b.URL, fs.plain.URL} {
		seedSecureFillSiteGrant(t, d, sessionID, mustSelector(t, profileID, canonicalSiteOf(t, u)))
	}
	d.browser.mu.Lock()
	open := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	if open == nil {
		t.Fatal("open entry missing")
	}
	// Test-only certificate tolerance on THIS page session: the fixture's
	// self-signed TLS origins are not trusted by the qualified build, and
	// secure_fill requires an exact https origin. Production never calls it.
	cdp, ok := open.engine.(*cdpBrowser)
	if !ok {
		t.Fatal("real fixture requires the cdp engine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := cdp.sendSession(ctx, open.session, "Security.enable", nil); err != nil {
		t.Fatalf("Security.enable: %v", err)
	}
	if _, err := cdp.sendSession(ctx, open.session, "Security.setIgnoreCertificateErrors", map[string]any{"ignore": true}); err != nil {
		t.Fatalf("setIgnoreCertificateErrors: %v", err)
	}
	credential, cerr := d.credentialCreate("Fixture login", fs.a.URL, secureFillRealUser, secureFillRealPassword, "")
	if cerr != nil {
		t.Fatalf("credential create: %v", cerr)
	}
	seedApprovalSession(t, d.cfg.Store, sessionID, testCallerLocalUI)
	req, err := d.approvals.requestApproval(sessionID, testCallerLocalUI, verbSecretRead, credential.ID, "read fixture login")
	if err != nil {
		t.Fatalf("request secret.read: %v", err)
	}
	if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", "session"); err != nil {
		t.Fatalf("decide secret.read: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, sCancel := context.WithTimeout(context.Background(), browserEngineDeadline)
		defer sCancel()
		d.shutdownBrowser(shutdownCtx)
	})
	return &secureFillRealFixture{d: d, bws: record.ID, page: open.pageID, session: open.session, caller: sessionID, credential: credential}
}

// observeLogin navigates to url and returns the observation id plus the live
// refs of the username and password fields.
func (f *secureFillRealFixture) observeLogin(t *testing.T, url string) (obsID, userRef, passRef string) {
	t.Helper()
	if _, cerr := f.d.navigateBrowser(context.Background(), f.bws, f.caller, url); cerr != nil {
		t.Fatalf("navigate %s: %v", url, cerr)
	}
	obs, cerr := f.d.observeBrowser(context.Background(), f.bws, f.caller, f.page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	for _, target := range obs.Targets {
		if target.Name == "User" {
			userRef = target.Ref
		}
		if target.InputKind == "password" {
			passRef = target.Ref
		}
	}
	if userRef == "" || passRef == "" {
		t.Fatalf("login fields missing from observation of %s: %+v", url, obs.Targets)
	}
	return obs.ObservationID, userRef, passRef
}

func (f *secureFillRealFixture) act(obsID, userRef, passRef string) (browserResultOutput, *browserError) {
	return f.d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: f.bws, SessionID: f.caller, PageID: f.page, ObservationID: obsID,
		Actions: []browserAction{{Kind: "secure_fill", CredentialID: f.credential.ID, UsernameRef: userRef, PasswordRef: passRef}},
	})
}

func (f *secureFillRealFixture) engine(t *testing.T) *cdpBrowser {
	t.Helper()
	f.d.browser.mu.Lock()
	open := f.d.browser.engines[f.bws]
	f.d.browser.mu.Unlock()
	if open == nil {
		t.Fatal("engine gone")
	}
	cdp, ok := open.engine.(*cdpBrowser)
	if !ok {
		t.Fatal("real fixture requires the cdp engine")
	}
	return cdp
}

// fieldValues reads the live DOM values (test-side proof only; values never
// enter any caller surface).
func (f *secureFillRealFixture) fieldValues(t *testing.T) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cdp := f.engine(t)
	rawU, err := cdp.Evaluate(ctx, f.session, "document.getElementById('u').value")
	if err != nil {
		t.Fatalf("read username: %v", err)
	}
	rawP, err := cdp.Evaluate(ctx, f.session, "document.getElementById('p').value")
	if err != nil {
		t.Fatalf("read password: %v", err)
	}
	return strings.Trim(rawU, `"`), strings.Trim(rawP, `"`)
}

func (f *secureFillRealFixture) submitted(t *testing.T) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := f.engine(t).Evaluate(ctx, f.session, "String(window.submitted)")
	if err != nil {
		t.Fatalf("read submitted: %v", err)
	}
	return strings.Trim(raw, `"`) == "true"
}

// journalPayloads returns every secure_fill browser.action payload string of
// the session. Navigate operations journal their own started/completed rows
// and are not part of the act invariant.
func (f *secureFillRealFixture) journalPayloads(t *testing.T) []string {
	t.Helper()
	events, err := f.d.cfg.Store.EventsForStream(runtime.StreamBrowser(f.bws), 0, 0)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	var out []string
	for _, ev := range events {
		if ev.Kind != "browser.action" {
			continue
		}
		var e actionJournalEntry
		if jerr := json.Unmarshal(ev.Payload, &e); jerr != nil {
			t.Fatalf("payload: %v (%s)", jerr, ev.Payload)
		}
		if e.Kind != "secure_fill" {
			continue
		}
		out = append(out, string(ev.Payload))
	}
	return out
}

// TestFixtureSecureFillRealLogin proves A13/A14 on real Chromium: the guarded
// write lands in both native fields of one https form, never submits it,
// closes the journal with the credential id, and a hostile page reflection of
// the written values is redacted out of every page-derived output.
func TestFixtureSecureFillRealLogin(t *testing.T) {
	fs := newSlice3SecureFillRealServers(t)
	f := newSecureFillRealFixture(t, fs, "ses_sfr1")
	obsID, userRef, passRef := f.observeLogin(t, fs.a.URL+"/login")
	res, cerr := f.act(obsID, userRef, passRef)
	if cerr != nil {
		t.Fatalf("secure_fill: %v", cerr)
	}
	if len(res.Actions) != 1 || res.Actions[0].Status != "completed" || !containsEffect(res.Actions[0].Effects, "value_changed") {
		t.Fatalf("secure_fill action: %+v error=%+v", res.Actions, res.Error)
	}
	u, p := f.fieldValues(t)
	if u != secureFillRealUser || p != secureFillRealPassword {
		t.Fatalf("DOM values: user=%q pass=%q", u, p)
	}
	if f.submitted(t) {
		t.Fatal("secure_fill submitted the form")
	}
	entries := readActionJournal(t, f.d, f.bws)
	if got := phasesOf(entries, res.OperationID, 0); len(got) != 2 || got[0] != "started" || got[1] != "completed" {
		t.Fatalf("journal phases: %v", got)
	}
	assertJournalClosed(t, entries, 0)
	for _, payload := range f.journalPayloads(t) {
		if strings.Contains(payload, secureFillRealUser) || strings.Contains(payload, secureFillRealPassword) {
			t.Fatalf("secret in journal: %s", payload)
		}
		if !strings.Contains(payload, f.credential.ID) {
			t.Fatalf("journal row without credential id: %s", payload)
		}
	}
	// The page reflected both values into visible text via input events; the
	// Result's fresh observation and any later observation must redact them.
	if res.Observation == nil {
		t.Fatal("fresh observation missing")
	}
	wire, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if strings.Contains(string(wire), secureFillRealUser) || strings.Contains(string(wire), secureFillRealPassword) {
		t.Fatalf("secret leaked through the Result envelope: %s", wire)
	}
	if !strings.Contains(string(wire), redactedPlaceholder) {
		t.Fatalf("reflected values were not redacted: %s", wire)
	}
	freshObs, cerr := f.d.observeBrowser(context.Background(), f.bws, f.caller, f.page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("fresh observe: %v", cerr)
	}
	freshWire, err := json.Marshal(freshObs)
	if err != nil {
		t.Fatalf("marshal observation: %v", err)
	}
	if strings.Contains(string(freshWire), secureFillRealUser) || strings.Contains(string(freshWire), secureFillRealPassword) {
		t.Fatalf("secret leaked through observation: %s", freshWire)
	}
}

// TestFixtureSecureFillRealCrossOriginAncestor proves the in-page guard on
// real Chromium at the engine surface that owns it: top(A) embeds middle(B)
// which embeds login(A), so a cross-origin ancestor sits between two
// credential-origin documents and only the guarded probe's ancestorOrigins
// check can see it. This runs at engine level with a permissive test gate
// because the broker's EngineSiteGate admits only the navigated site (design
// §3.1) and would block the middle frame before the guard ever runs. Plain
// HTTP origins are enough here: the guard compares exact origin strings and
// the https requirement is broker preflight, not the engine guard. The
// refusal is pre-effect: errEngineOriginMismatch from probe AND write.
func TestFixtureSecureFillRealCrossOriginAncestor(t *testing.T) {
	ps := newSecureFillPlainServers(t)
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, ps.a.URL) || site == canonicalSiteOf(t, ps.b.URL)
	})
	b, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, ps.a.URL+"/host", nil); err != nil {
		t.Fatalf("Navigate top: %v", err)
	}
	// top(A) -> middle(B) -> login(A): B is a cross-origin ancestor between
	// two documents at the credential origin.
	embed := fmt.Sprintf(`document.body.innerHTML = '<iframe id="mid" src="%s/middle?a=%s"></iframe>'`, ps.b.URL, ps.a.URL)
	if _, err := b.Evaluate(ctx, sess, embed); err != nil {
		t.Fatalf("embed middle: %v", err)
	}
	// The inner login frame is cross-site to the middle frame (different
	// port of the same host is same-SITE, so it stays in the page process
	// and its nodes belong to the page session). Poll the collection until
	// the inner form's fields appear.
	var cands []engineCandidate
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		collected, cerr := b.CollectFrame(ctx, sess, engineMaxWalkCandidates)
		if cerr != nil {
			t.Fatalf("CollectFrame: %v", cerr)
		}
		for _, c := range collected {
			if c.Ref.Type == "password" {
				cands = collected
				break
			}
		}
		if cands != nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if cands == nil {
		t.Fatal("inner login fields never collected")
	}
	var user, pass engineNodeRef
	for _, c := range cands {
		if c.Ref.Tag == "input" && c.Ref.Type == "text" {
			user = c.Ref
		}
		if c.Ref.Tag == "input" && c.Ref.Type == "password" {
			pass = c.Ref
		}
	}
	if user.Tag == "" || pass.Tag == "" {
		t.Fatalf("inner login fields missing: %+v", cands)
	}
	origin, oerr := canonicalExactOrigin(ps.a.URL)
	if oerr != nil {
		t.Fatalf("credential origin: %v", oerr)
	}
	if perr := b.SecureFillProbe(ctx, sess, sess, user, pass, origin); !errors.Is(perr, errEngineOriginMismatch) {
		t.Fatalf("cross-origin ancestor probe: %v, want errEngineOriginMismatch", perr)
	}
	// The guarded write re-checks the same guard and refuses identically
	// before any effect.
	material := SecretMaterial{Username: []byte(secureFillRealUser), Password: []byte(secureFillRealPassword)}
	defer material.Clear()
	if _, werr := b.SecureFillWrite(ctx, sess, sess, user, pass, origin, material, nil); !errors.Is(werr, errEngineOriginMismatch) {
		t.Fatalf("cross-origin ancestor write: %v, want errEngineOriginMismatch", werr)
	}
}

// TestFixtureSecureFillRealOriginAndSchemeRefusals proves the preflight exact
// origin binding on real Chromium: a different https origin and an http
// document both refuse before any effect, with no secure_fill journal rows
// and no DOM write.
func TestFixtureSecureFillRealOriginAndSchemeRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		url  func(*slice3SecureFillRealServers) string
	}{
		{"other_https_origin", func(fs *slice3SecureFillRealServers) string { return fs.b.URL + "/login" }},
		{"http_scheme", func(fs *slice3SecureFillRealServers) string { return fs.plain.URL + "/login" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := newSlice3SecureFillRealServers(t)
			f := newSecureFillRealFixture(t, fs, "ses_sfr3")
			obsID, userRef, passRef := f.observeLogin(t, tc.url(fs))
			res, cerr := f.act(obsID, userRef, passRef)
			if cerr == nil {
				t.Fatalf("preflight must refuse %s: %+v", tc.name, res.Actions)
			}
			if cerr.Reason != "origin_mismatch" {
				t.Fatalf("%s reason: %+v", tc.name, cerr)
			}
			if payloads := f.journalPayloads(t); len(payloads) != 0 {
				t.Fatalf("preflight refusal journaled secure_fill rows: %v", payloads)
			}
			if u, p := f.fieldValues(t); u != "" || p != "" {
				t.Fatalf("refused fill wrote DOM values: %q %q", u, p)
			}
		})
	}
}

// TestFixtureSecureFillRealSiblingHostAncestor is the A13 broker proof the
// site gate cannot provide: login.example.com and cdn.example.com share one
// BrowserSite (eTLD+1 + port) so the middle frame is admitted, but the exact
// origins differ. browser_act must refuse with dispatch none, zero DOM writes,
// zero secret reads and no secure_fill journal row.
func TestFixtureSecureFillRealSiblingHostAncestor(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, secureFillLoginHTML) })
	mux.HandleFunc("/host", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!DOCTYPE html><html><head><title>Host</title></head><body>host</body></html>`)
	})
	mux.HandleFunc("/middle", func(w http.ResponseWriter, r *http.Request) {
		a := r.URL.Query().Get("a")
		fmt.Fprintf(w, `<!DOCTYPE html><html><body><iframe src="%s/login"></iframe></body></html>`, a)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	loginURL := fmt.Sprintf("https://login.example.com:%d", port)
	cdnURL := fmt.Sprintf("https://cdn.example.com:%d", port)
	binary := fixtureBinary(t)
	engine := newCDPBrowser(binary)
	engine.testHostResolverRules = "MAP login.example.com 127.0.0.1, MAP cdn.example.com 127.0.0.1"
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return engine })
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	secrets := newMemorySecretStore()
	d.cfg.Secrets = secrets
	sessionID := "ses_sib"
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatalf("stage profile: %v", cerr)
	}
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, ""), "session")
	record, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), profileID)
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	site := canonicalSiteOf(t, loginURL+"/host")
	if other := canonicalSiteOf(t, cdnURL+"/middle"); other != site {
		t.Fatalf("sibling hosts must share a BrowserSite: %s vs %s", site, other)
	}
	seedSecureFillSiteGrant(t, d, sessionID, mustSelector(t, profileID, site))
	d.browser.mu.Lock()
	open := d.browser.engines[record.ID]
	d.browser.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cdp := open.engine.(*cdpBrowser)
	if _, err := cdp.sendSession(ctx, open.session, "Security.enable", nil); err != nil {
		t.Fatalf("Security.enable: %v", err)
	}
	if _, err := cdp.sendSession(ctx, open.session, "Security.setIgnoreCertificateErrors", map[string]any{"ignore": true}); err != nil {
		t.Fatalf("setIgnoreCertificateErrors: %v", err)
	}
	credential, cerr := d.credentialCreate("Sibling", loginURL, secureFillRealUser, secureFillRealPassword, "")
	if cerr != nil {
		t.Fatalf("credential: %v", cerr)
	}
	seedApprovalSession(t, d.cfg.Store, sessionID, testCallerLocalUI)
	req, err := d.approvals.requestApproval(sessionID, testCallerLocalUI, verbSecretRead, credential.ID, "read "+credential.ID)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", "session"); err != nil {
		t.Fatalf("decide: %v", err)
	}
	f := &secureFillRealFixture{d: d, bws: record.ID, page: open.pageID, session: open.session, caller: sessionID, credential: credential}
	if _, nerr := d.navigateBrowser(context.Background(), f.bws, sessionID, loginURL+"/host"); nerr != nil {
		t.Fatalf("navigate host: %v", nerr)
	}
	embed := fmt.Sprintf(`document.body.innerHTML = '<iframe id="mid" src="%s/middle?a=%s"></iframe>'`, cdnURL, loginURL)
	if _, err := cdp.Evaluate(ctx, open.session, embed); err != nil {
		t.Fatalf("embed: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	var obsID2, userRef2, passRef2 string
	for time.Now().Before(deadline) {
		obs, oerr := d.observeBrowser(context.Background(), f.bws, sessionID, f.page, observationScope{Kind: "page"}, 0, 0)
		if oerr != nil {
			t.Fatalf("observe: %v", oerr)
		}
		for _, target := range obs.Targets {
			if target.Name == "User" {
				userRef2 = target.Ref
			}
			if target.InputKind == "password" {
				passRef2 = target.Ref
			}
		}
		if userRef2 != "" && passRef2 != "" {
			obsID2 = obs.ObservationID
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if obsID2 == "" {
		t.Fatal("inner login fields were not observed through the admitted sibling frame")
	}
	res, actErr := f.d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: f.bws, SessionID: sessionID, PageID: f.page, ObservationID: obsID2,
		Actions: []browserAction{{Kind: "secure_fill", CredentialID: credential.ID, UsernameRef: userRef2, PasswordRef: passRef2}},
	})
	if actErr == nil && (res.Error == nil || res.Error.Dispatch != "none") {
		t.Fatalf("sibling ancestor must be dispatch none: %+v, %v", res, actErr)
	}
	if actErr != nil && actErr.Reason != "origin_mismatch" {
		t.Fatalf("sibling refusal: %+v", actErr)
	}
	if res.Error != nil && res.Error.Dispatch != "none" {
		t.Fatalf("dispatch: %+v", res.Error)
	}
	if secrets.countReads() != 0 {
		t.Fatalf("sibling refusal read the secret %d times", secrets.countReads())
	}
	if payloads := f.journalPayloads(t); len(payloads) != 0 {
		t.Fatalf("sibling refusal journaled secure_fill: %v", payloads)
	}
}

// TestFixtureSecureFillRealInvalidTLS proves a self-signed https origin is
// not a fillable credential origin when the test does NOT call
// Security.setIgnoreCertificateErrors. Navigation fails closed at the opaque
// error page, so secure_fill never dispatches.
func TestFixtureSecureFillRealInvalidTLS(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, secureFillLoginHTML) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	binary := fixtureBinary(t)
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newCDPBrowser(binary) })
	d.guardAllowForTests = true
	d.verifyBrowserSigningForTests = func(_ string, _ qualifiedBrowserIdentity) error { return nil }
	secrets := newMemorySecretStore()
	d.cfg.Secrets = secrets
	sessionID := "ses_tls"
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatalf("stage profile: %v", cerr)
	}
	seedV2GrantForSession(t, d, sessionID, mustSelector(t, profileID, ""), "session")
	record, cerr := d.startBrowserSession(context.Background(), sessionID, string(CallerLocalMCP), profileID)
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	seedSecureFillSiteGrant(t, d, sessionID, mustSelector(t, profileID, canonicalSiteOf(t, srv.URL)))
	if _, nerr := d.navigateBrowser(context.Background(), record.ID, sessionID, srv.URL+"/login"); nerr == nil || nerr.Reason != "navigation_blocked" {
		t.Fatalf("invalid TLS must block navigation before secure_fill, got %+v", nerr)
	}
	if secrets.countReads() != 0 {
		t.Fatalf("invalid TLS read the secret %d times", secrets.countReads())
	}
	events, err := d.cfg.Store.EventsForStream(runtime.StreamBrowser(record.ID), 0, 0)
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	for _, ev := range events {
		if strings.Contains(string(ev.Payload), "secure_fill") {
			t.Fatalf("invalid TLS journaled secure_fill: %s", ev.Payload)
		}
	}
}

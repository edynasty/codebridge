package daemon

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// TestFixtureSlice5LoginHandoff proves the Slice 5 production path on the
// qualified Chromium: background stays headless, Open Login is the only
// headed launch, graceful close resumes a new epoch on the same profile,
// and a synthetic cookie survives the handoff. Cookie reads stay in the
// test; MCP results are not asked for cookie or storage material.
func TestFixtureSlice5LoginHandoff(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("native-window acceptance is macOS-only")
	}
	binary := fixtureBinary(t)
	windowProbe := filepath.Join(t.TempDir(), "native-windows")
	if out, err := exec.Command("clang", "-framework", "ApplicationServices", "testdata/native_windows.c", "-o", windowProbe).CombinedOutput(); err != nil {
		t.Fatalf("build native-window probe: %v: %s", err, out)
	}
	fs := newSlice3RealServer(t)
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	d.guardAllowForTests = true // Existing harness exemption; no TCC grant is changed.
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	d.newBrowserEngineForTests = func() browserEngine { return newCDPBrowser(binary) }
	profileID, cerr := d.stageEphemeralBrowserProfile()
	if cerr != nil {
		t.Fatal(cerr)
	}
	seedV2GrantForSession(t, d, "ses_s5real", mustSelector(t, profileID, ""), "session")
	started, cerr := d.startBrowserSession(context.Background(), "ses_s5real", string(CallerLocalMCP), profileID)
	if cerr != nil {
		t.Fatal(cerr)
	}
	bws := started.ID
	seedV2GrantForSession(t, d, "ses_s5real", mustSelector(t, profileID, canonicalSiteOf(t, fs.grantedURL)), "session")
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	d.browser.mu.Unlock()
	page := open.pageID
	engine, ok := open.engine.(*cdpBrowser)
	if !ok {
		t.Fatal("real fixture did not launch cdpBrowser")
	}
	if engine.launchMode != "headless" {
		t.Fatalf("background launch mode = %q", engine.launchMode)
	}
	if err := assertProcessHeadless(t, engine.PID(), true); err != nil {
		t.Fatal(err)
	}
	backgroundPID := engine.PID()
	backgroundProfile := processProfile(t, engine.PID())
	assertNativeWindows(t, windowProbe, engine.PID(), false, "A blank background")
	if _, cerr := d.navigateBrowser(context.Background(), bws, "ses_s5real", fs.grantedURL+"/form"); cerr != nil {
		t.Fatalf("background navigate: %+v", cerr)
	}
	assertNativeWindows(t, windowProbe, engine.PID(), false, "A after navigate")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := engine.Evaluate(ctx, open.session, `document.cookie = "cb_slice5=alpha; path=/"; "set"`); err != nil {
		t.Fatalf("set cookie: %v", err)
	}
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_s5real", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	assertNativeWindows(t, windowProbe, engine.PID(), false, "A after observe")
	query := slice3FindTarget(t, obs, "textbox", "Query")
	actionResult, cerr := d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_s5real", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "fill", Ref: query.Ref, Text: "native-window acceptance"}},
	})
	if cerr != nil || actionResult.Actions[0].Status != "completed" {
		t.Fatalf("background act: %+v %+v", actionResult, cerr)
	}
	assertNativeWindows(t, windowProbe, backgroundPID, false, "A after act")
	obs, cerr = d.observeBrowser(context.Background(), bws, "ses_s5real", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatal(cerr)
	}
	before := obs.EngineEpoch
	app, ipcCtx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapCredentials)
	var loginResult map[string]any
	if err := app.Call(ipcCtx, hostipc.MethodBrowserOpenLogin, browserOpenLoginParams{BrowserSessionID: bws}, &loginResult); err != nil {
		t.Fatalf("trusted app Open Login: %v", err)
	}
	d.browser.mu.Lock()
	headed := d.browser.engines[bws].engine.(*cdpBrowser)
	d.browser.mu.Unlock()
	headedPID := headed.PID()
	if headed.launchMode != "headed" {
		t.Fatalf("login launch mode = %q", headed.launchMode)
	}
	if headedPID == backgroundPID {
		t.Fatal("headed login reused the headless process")
	}
	if err := assertProcessHeadless(t, headed.PID(), false); err != nil {
		t.Fatal(err)
	}
	if err := assertProcessGone(backgroundPID); err != nil {
		t.Fatal(err)
	}
	if _, cerr = d.observeBrowser(context.Background(), bws, "ses_s5real", page, observationScope{Kind: "page"}, 0, 0); cerr == nil || cerr.Reason != "login" {
		t.Fatalf("observe during login: %+v", cerr)
	}
	assertNativeWindows(t, windowProbe, headed.PID(), true, "B Open Login")
	if processProfile(t, headed.PID()) != backgroundProfile {
		t.Fatal("Open Login changed profile directory")
	}
	assertSlice5RealCallerClosed(t, d, bws, page, obs.ObservationID, "login")
	sess := headedPageSession(headed)
	if sess == "" {
		t.Fatal("headed login attached no page session")
	}
	cookieCtx, cookieCancel := context.WithTimeout(context.Background(), 10*time.Second)
	got, err := headed.cookieValue(cookieCtx, sess, fs.grantedURL+"/form", "cb_slice5")
	cookieCancel()
	if err != nil || got != "alpha" {
		t.Fatalf("headed profile cookie = %q, %v", got, err)
	}
	setCtx, setCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err = headed.setCookie(setCtx, sess, fs.grantedURL+"/form", "cb_slice5", "beta"); err != nil {
		setCancel()
		t.Fatalf("headed cookie update: %v", err)
	}
	setCancel()
	resumeEntered, resumeContinue := make(chan struct{}), make(chan struct{})
	d.loginResumeGateForTests = func() { close(resumeEntered); <-resumeContinue }
	t.Cleanup(func() {
		select {
		case <-resumeContinue:
		default:
			close(resumeContinue)
		}
	})
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err = headed.Close(closeCtx); err != nil {
		closeCancel()
		t.Fatalf("graceful close: %v", err)
	}
	closeCancel()
	select {
	case <-resumeEntered:
	case <-time.After(30 * time.Second):
		t.Fatal("missing starting transition")
	}
	assertSlice5RealCallerClosed(t, d, bws, page, obs.ObservationID, "starting")
	if err := assertProcessGone(headedPID); err != nil {
		t.Fatal("headed PID not reaped")
	}
	assertNativeWindows(t, windowProbe, headedPID, false, "C headed closed")
	close(resumeContinue)
	select {
	case <-slice5Handoff(t, d, bws):
	case <-time.After(60 * time.Second):
		t.Fatal("login handoff did not finish")
	}
	record, gerr := browserBrokerStore(d.Config().Store).GetBrowserSession(bws)
	if gerr != nil || record.State != "active" {
		t.Fatalf("resumed record: %v %+v", gerr, record)
	}
	d.browser.mu.Lock()
	resumed := d.browser.engines[bws]
	d.browser.mu.Unlock()
	resumedEngine, ok := resumed.engine.(*cdpBrowser)
	if !ok || resumedEngine.launchMode != "headless" {
		t.Fatalf("resume mode: %v", resumed.engine)
	}
	if resumedEngine.PID() == headedPID || resumedEngine.PID() == backgroundPID {
		t.Fatal("resume reused PID")
	}
	record, recordErr := browserBrokerStore(d.cfg.Store).GetBrowserSession(bws)
	if recordErr != nil || record.PID != resumedEngine.PID() {
		t.Fatalf("resumed durable/status PID does not identify live engine: record=%+v actual=%d err=%v", record, resumedEngine.PID(), recordErr)
	}
	t.Logf("C resumed durable/status PID=%d matches live engine", record.PID)
	if err := assertProcessHeadless(t, resumedEngine.PID(), true); err != nil {
		t.Fatal(err)
	}
	assertNativeWindows(t, windowProbe, resumedEngine.PID(), false, "C resumed blank")
	if resumed.pageID == page {
		t.Fatal("resume kept the pre-login page id")
	}
	if _, cerr = d.actBrowser(context.Background(), browserActInput{
		BrowserSessionID: bws, SessionID: "ses_s5real", PageID: page, ObservationID: obs.ObservationID,
		Actions: []browserAction{{Kind: "click", Ref: "el_1"}},
	}); cerr == nil {
		t.Fatal("pre-login ref survived the handoff")
	}
	fresh, cerr := d.observeBrowser(context.Background(), bws, "ses_s5real", resumed.pageID, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("fresh observe: %v", cerr)
	}
	if fresh.EngineEpoch <= before {
		t.Fatalf("epoch did not advance: %d -> %d", before, fresh.EngineEpoch)
	}
	if _, cerr = d.navigateBrowser(context.Background(), bws, "ses_s5real", fs.grantedURL+"/form"); cerr != nil {
		t.Fatalf("policy-checked resume navigation: %+v", cerr)
	}
	readCtx, readCancel := context.WithTimeout(context.Background(), 10*time.Second)
	after, err := resumedEngine.Evaluate(readCtx, resumed.session, `document.cookie`)
	readCancel()
	if err != nil || !strings.Contains(after, "cb_slice5=beta") {
		t.Fatalf("resumed cookie = %q, %v", after, err)
	}
	assertNativeWindows(t, windowProbe, resumedEngine.PID(), false, "C after resumed navigate/observe")
}

func assertProcessHeadless(t *testing.T, pid int, want bool) error {
	t.Helper()
	out, err := exec.Command("ps", "-p", itoa(pid), "-o", "args=").Output()
	if err != nil {
		return err
	}
	got := strings.Contains(string(out), "--headless=new")
	if got != want {
		t.Fatalf("pid %d headless=%v, want %v: %s", pid, got, want, out)
	}
	return nil
}

func assertProcessGone(pid int) error {
	if err := exec.Command("ps", "-p", itoa(pid)).Run(); err == nil {
		return exec.ErrNotFound
	}
	return nil
}

func assertNativeWindows(t *testing.T, probe string, pid int, visible bool, stage string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		out, err := exec.CommandContext(ctx, probe, strconv.Itoa(pid)).CombinedOutput()
		if err != nil {
			t.Fatalf("%s native-window observation: %v: %s", stage, err, out)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatalf("invalid native-window observation: %q", out)
		}
		if (n > 0) == visible {
			t.Logf("%s: PID=%d on-screen normal-layer native windows=%d", stage, pid, n)
			return
		}
		if !visible {
			t.Fatalf("%s background PID %d surfaced %d native windows", stage, pid, n)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s PID %d did not surface a native window", stage, pid)
		case <-ticker.C:
		}
	}
}

func processProfile(t *testing.T, pid int) string {
	t.Helper()
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range strings.Fields(string(out)) {
		if strings.HasPrefix(arg, "--user-data-dir=") {
			return arg
		}
	}
	t.Fatal("missing managed profile argument")
	return ""
}

func assertSlice5RealCallerClosed(t *testing.T, d *Daemon, bws, page, obsID, state string) {
	t.Helper()
	if _, err := d.observeBrowser(context.Background(), bws, "ses_s5real", page, observationScope{Kind: "page"}, 0, 0); err == nil || err.Reason != state {
		t.Fatalf("observe during %s: %+v", state, err)
	}
	if _, err := d.navigateBrowser(context.Background(), bws, "ses_s5real", "https://login.example/"); err == nil || err.Reason != state {
		t.Fatalf("navigate during %s: %+v", state, err)
	}
	for _, action := range []browserAction{{Kind: "click", Ref: "el_1"}, {Kind: "secure_fill", CredentialID: "sec_1", UsernameRef: "el_1", PasswordRef: "el_2"}} {
		if _, err := d.actBrowser(context.Background(), browserActInput{BrowserSessionID: bws, SessionID: "ses_s5real", PageID: page, ObservationID: obsID, Actions: []browserAction{action}}); err == nil || err.Reason != state {
			t.Fatalf("%s during %s: %+v", action.Kind, state, err)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func headedPageSession(b *cdpBrowser) string {
	b.targets.mu.Lock()
	defer b.targets.mu.Unlock()
	for _, st := range b.targets.bySess {
		if st.kind == cdpTargetPage && st.sessionID != "" && !st.quarantine {
			return st.sessionID
		}
	}
	return ""
}

func (b *cdpBrowser) cookieValue(ctx context.Context, sessionID, rawURL, name string) (string, error) {
	if _, err := b.sendSession(ctx, sessionID, "Network.enable", nil); err != nil {
		return "", err
	}
	raw, err := b.sendSession(ctx, sessionID, "Network.getCookies", map[string]any{"urls": []string{rawURL}})
	if err != nil {
		return "", err
	}
	var parsed struct {
		Cookies []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookies"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", err
	}
	for _, cookie := range parsed.Cookies {
		if cookie.Name == name {
			return cookie.Value, nil
		}
	}
	return "", nil
}

func (b *cdpBrowser) setCookie(ctx context.Context, sessionID, rawURL, name, value string) error {
	_, err := b.sendSession(ctx, sessionID, "Network.setCookie", map[string]any{
		"url": rawURL, "name": name, "value": value, "path": "/",
	})
	return err
}

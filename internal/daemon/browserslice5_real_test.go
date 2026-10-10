package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestFixtureSlice5LoginHandoff proves the Slice 5 production path on the
// qualified Chromium: background stays headless, Open Login is the only
// headed launch, graceful close resumes a new epoch on the same profile,
// and a synthetic cookie survives the handoff. Cookie reads stay in the
// test; MCP results are not asked for cookie or storage material.
func TestFixtureSlice5LoginHandoff(t *testing.T) {
	fs := newSlice3RealServer(t)
	d, bws, page := slice3RealBroker(t, fs, "ses_s5real", "/form")
	d.browser.mu.Lock()
	open := d.browser.engines[bws]
	d.browser.mu.Unlock()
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
	if n, err := visibleWindowsForPID(engine.PID()); err != nil {
		t.Logf("window instrumentation unavailable: %v", err)
	} else if n != 0 {
		t.Fatalf("background launch raised %d visible windows for pid %d", n, engine.PID())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := engine.Evaluate(ctx, open.session, `document.cookie = "cb_slice5=alpha; path=/"; "set"`); err != nil {
		t.Fatalf("set cookie: %v", err)
	}
	obs, cerr := d.observeBrowser(context.Background(), bws, "ses_s5real", page, observationScope{Kind: "page"}, 0, 0)
	if cerr != nil {
		t.Fatalf("observe: %v", cerr)
	}
	before := obs.EngineEpoch
	if _, cerr = d.openBrowserLogin(context.Background(), bws); cerr != nil {
		t.Fatalf("open login: %v", cerr)
	}
	d.browser.mu.Lock()
	headed := d.browser.engines[bws].engine.(*cdpBrowser)
	d.browser.mu.Unlock()
	if headed.launchMode != "headed" {
		t.Fatalf("login launch mode = %q", headed.launchMode)
	}
	if headed.PID() == engine.PID() {
		t.Fatal("headed login reused the headless process")
	}
	if err := assertProcessHeadless(t, headed.PID(), false); err != nil {
		t.Fatal(err)
	}
	if err := assertProcessGone(engine.PID()); err != nil {
		t.Fatal(err)
	}
	if _, cerr = d.observeBrowser(context.Background(), bws, "ses_s5real", page, observationScope{Kind: "page"}, 0, 0); cerr == nil || cerr.Reason != "login" {
		t.Fatalf("observe during login: %+v", cerr)
	}
	n, werr := visibleWindowsForPID(headed.PID())
	if werr != nil {
		t.Logf("headed window instrumentation unavailable: %v", werr)
	} else if n == 0 {
		t.Logf("headed pid %d has no System Events window; Chrome may own the window on a child process", headed.PID())
	}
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
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err = headed.Close(closeCtx); err != nil {
		closeCancel()
		t.Fatalf("graceful close: %v", err)
	}
	closeCancel()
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
	if n, err := visibleWindowsForPID(resumedEngine.PID()); err == nil && n != 0 {
		t.Fatalf("resumed headless left %d visible windows", n)
	}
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

func visibleWindowsForPID(pid int) (int, error) {
	script := "tell application \"System Events\" to count windows of (first process whose unix id is " + itoa(pid) + ")"
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	n := 0
	for _, c := range strings.TrimSpace(string(out)) {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		}
	}
	return n, nil
}

func chromeWindowDump() string {
	out, err := exec.Command("osascript", "-e", `tell application "System Events" to get {name, unix id, count windows} of every process whose name contains "Chrome"`).CombinedOutput()
	if err != nil {
		return err.Error() + " " + string(out)
	}
	return string(out)
}

func processTree(root int) []int {
	out, err := exec.Command("ps", "-ax", "-o", "pid=,ppid=").Output()
	if err != nil {
		return []int{root}
	}
	children := map[int][]int{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, aerr := strconv.Atoi(fields[0])
		ppid, berr := strconv.Atoi(fields[1])
		if aerr != nil || berr != nil {
			continue
		}
		children[ppid] = append(children[ppid], pid)
	}
	ids := []int{root}
	for i := 0; i < len(ids); i++ {
		ids = append(ids, children[ids[i]]...)
	}
	return ids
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

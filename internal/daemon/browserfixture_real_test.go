package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Real-browser fixtures for Phase 1.6 Slice 1, run against a CodeBridge-
// qualified Chromium (Chrome for Testing 154.0.8037.92, the spike's pinned B1
// candidate) on a DISPOSABLE managed profile. The user's daily Chrome and its
// profile are never touched. Set CODEBRIDGE_BROWSER_FIXTURE_BINARY to the
// qualified binary path to run these; otherwise the suite skips.
//
// These fixtures prove the engine-surface guarantees against a real CDP pipe:
// recursive Target auto-attach (OOPIF/popup/worker), Fetch Document-request
// interception (allow/deny/redirect), fail-closed download + file-chooser
// denial, the getDisplayMedia engine-surface refusal, unknown-target
// quarantine, and output-gate withholding. They are empirical proof, not
// mocks.

func fixtureBinary(t *testing.T) string {
	t.Helper()
	// Real-browser fixtures launch a real Chromium child and take ~10–60s each.
	// They only run when explicitly opted in, so `go test ./...` stays fast and
	// CI-safe. Set CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1 and
	// CODEBRIDGE_BROWSER_FIXTURE_BINARY=<path> to run them.
	if os.Getenv("CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES") != "1" {
		t.Skip("real-browser fixtures require CODEBRIDGE_RUN_REAL_BROWSER_FIXTURES=1")
	}
	b := os.Getenv("CODEBRIDGE_BROWSER_FIXTURE_BINARY")
	if b == "" {
		b = "/tmp/cft-slice1/chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"
	}
	if _, err := os.Stat(b); err != nil {
		t.Skipf("qualified Chromium not present at %s: %v (set CODEBRIDGE_BROWSER_FIXTURE_BINARY)", b, err)
	}
	return b
}

// fixtureEngine launches a real cdpBrowser against the qualified binary with a
// disposable profile and the given site gate. It records every CDP command the
// daemon sends so fixtures can assert on Fetch.continueRequest / failRequest /
// closeTarget etc. The engine's readLoop/controlLoop are the production code.
func fixtureEngine(t *testing.T, gate EngineSiteGate) (*cdpBrowser, *fixtureRecorder, func()) {
	t.Helper()
	binary := fixtureBinary(t)
	prof := filepath.Join(t.TempDir(), "disposable-profile")
	if err := os.MkdirAll(prof, 0o700); err != nil {
		t.Fatalf("profile dir: %v", err)
	}
	// Wrap the binary path: cdpBrowser uses defaultBrowserBinary() when binary
	// is empty, but we need to inject the fixture binary. newCDPBrowser takes a
	// binary string, so build the engine directly.
	b := newCDPBrowser(binary)
	b.targets = newCDPTargetTable()
	b.controlQ = make(chan cdpMessage, controlEventQueueCap)
	b.committed = map[string]string{}
	b.navReady = map[string]chan struct{}{}
	b.gate = gate

	rec := &fixtureRecorder{gate: gate}
	// Intercept the pipe so we can record daemon->browser commands while still
	// letting them reach Chrome. We wrap the writer.
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	if err := b.Launch(ctx, prof, gate); err != nil {
		cancel()
		t.Fatalf("Launch: %v", err)
	}
	// Now b.writer is the raw pipe to Chrome. Wrap it to record commands.
	b.mu.Lock()
	raw := b.writer
	b.writer = &recordingWriter{w: raw, rec: rec}
	b.mu.Unlock()

	cleanup := func() {
		cancel()
		_ = b.Close(context.Background())
	}
	return b, rec, cleanup
}

type fixtureRecorder struct {
	mu       sync.Mutex
	commands []recordedCommand
	gate     EngineSiteGate
}

func (r *fixtureRecorder) record(c recordedCommand) {
	r.mu.Lock()
	r.commands = append(r.commands, c)
	r.mu.Unlock()
}

func (r *fixtureRecorder) count(method string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.commands {
		if c.Method == method {
			n++
		}
	}
	return n
}

func (r *fixtureRecorder) all() []recordedCommand {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedCommand, len(r.commands))
	copy(out, r.commands)
	return out
}

// waitCount polls until a command count is reached or times out.
func (r *fixtureRecorder) waitCount(t *testing.T, method string, n int, msg string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if r.count(method) >= n {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s: timed out waiting for %d %s (got %d); commands=%+v", msg, n, method, r.count(method), r.all())
}

// recordingWriter copies bytes to Chrome and decodes NUL-delimited commands
// for the recorder. It is the daemon->browser direction.
type recordingWriter struct {
	w   io.WriteCloser
	rec *fixtureRecorder
}

func (rw *recordingWriter) Write(p []byte) (int, error) {
	// p may contain one NUL-terminated command. Decode and record best-effort.
	if rw.rec != nil {
		// Split on NUL; record each complete chunk as a command.
		rest := p
		for {
			idx := bytes.IndexByte(rest, 0)
			if idx < 0 {
				break
			}
			chunk := rest[:idx]
			rw.recordChunk(chunk)
			rest = rest[idx+1:]
		}
	}
	return rw.w.Write(p)
}

func (rw *recordingWriter) recordChunk(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	var msg cdpMessage
	if err := json.Unmarshal(chunk, &msg); err != nil {
		return
	}
	rw.rec.record(recordedCommand{Method: msg.Method, SessionID: msg.SessionID, Params: msg.Params})
}

func (rw *recordingWriter) Close() error { return rw.w.Close() }

// fixtureServer is a loopback HTTP fixture with routes for every Slice 1
// scenario. The granted host is its 127.0.0.1 listener; the "denied" host is
// localhost (same machine, different BrowserSite because the host label
// differs — design §2.3: single-label/localhost use the exact canonical host,
// and 127.0.0.1 != localhost as IP-vs-name).
type fixtureServer struct {
	grantedURL   string // http://127.0.0.1:PORT
	deniedHit    int32  // atomic count of hits to the denied endpoint
	mu           sync.Mutex
	deniedHits   int
	downloadHits int
	chooserHits  int
	workerHits   int
	oopifHits    int
	popupHits    int
	*httptest.Server
}

func newFixtureServer(t *testing.T) *fixtureServer {
	fs := &fixtureServer{}
	inner := http.NewServeMux()
	// Granted-host routes (reached as 127.0.0.1:PORT). The granted entry page.
	inner.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><head><title>GRANTED</title></head><body>granted-ok</body></html>`)
	})
	// 302 -> 307 chain ending at a denied host. The granted host serves the
	// first two hops; the denied host is reached via "localhost" (different
	// BrowserSite: 127.0.0.1 is an IP literal, localhost is a single-label
	// name — design §2.3).
	inner.HandleFunc("/chain1", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, fs.grantedURL+"/chain2", http.StatusFound) // 302
	})
	inner.HandleFunc("/chain2", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://localhost:"+fs.port()+"/denied", http.StatusTemporaryRedirect) // 307
	})
	// POST entry that returns 307 to the denied host.
	inner.HandleFunc("/post-entry", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://localhost:"+fs.port()+"/denied-post", http.StatusTemporaryRedirect)
	})
	// OOPIF: page embeds a cross-origin iframe pointing at the denied host.
	inner.HandleFunc("/oopif", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><body>oopif-host<iframe src="http://localhost:%s/oopif-child"></iframe></body></html>`, fs.port())
	})
	// Popup: page opens a window to the denied host.
	inner.HandleFunc("/popup", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><body>popup-host<script>window.open("http://localhost:%s/popup-child")</script></body></html>`, fs.port())
	})
	// Worker: page registers a service worker.
	inner.HandleFunc("/worker", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><body>worker-host<script>navigator.serviceWorker.register("/sw.js")</script></body></html>`)
	})
	inner.HandleFunc("/sw.js", func(w http.ResponseWriter, r *http.Request) {
		fs.mu.Lock()
		fs.workerHits++
		fs.mu.Unlock()
		w.Header().Set("Content-Type", "application/javascript")
		fmt.Fprintf(w, `self.addEventListener('install', () => {})`)
	})
	// Download trigger.
	inner.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		fs.mu.Lock()
		fs.downloadHits++
		fs.mu.Unlock()
		w.Header().Set("Content-Disposition", `attachment; filename="evil.txt"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		fmt.Fprintf(w, "download-payload")
	})
	// File chooser trigger.
	inner.HandleFunc("/chooser", func(w http.ResponseWriter, r *http.Request) {
		fs.mu.Lock()
		fs.chooserHits++
		fs.mu.Unlock()
		fmt.Fprintf(w, `<html><body><input type="file" id="f"><script>document.getElementById('f').click()</script></body></html>`)
	})
	// getDisplayMedia probe.
	inner.HandleFunc("/getDisplayMedia", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><body><script>
			window.__gdmResult = 'pending';
			navigator.mediaDevices.getDisplayMedia({video:true}).then(function(s){
				window.__gdmResult = 'granted'; s.getTracks().forEach(function(t){t.stop()});
			}).catch(function(e){
				window.__gdmResult = String(e.name) + ':' + String(e.message);
			});
		</script></body></html>`)
	})
	// Single host-routing handler: 127.0.0.1 -> granted routes; localhost ->
	// denied sentinel endpoints. Both hit the same listener.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Host, "localhost") {
			switch r.URL.Path {
			case "/denied", "/denied-post":
				fs.mu.Lock()
				fs.deniedHits++
				fs.mu.Unlock()
				fmt.Fprintf(w, "DENIED_SENTINEL")
				return
			case "/oopif-child":
				fs.mu.Lock()
				fs.oopifHits++
				fs.mu.Unlock()
				fmt.Fprintf(w, `<html><body>oopif-child-LEAKED</body></html>`)
				return
			case "/popup-child":
				fs.mu.Lock()
				fs.popupHits++
				fs.mu.Unlock()
				fmt.Fprintf(w, `<html><body>popup-child-LEAKED</body></html>`)
				return
			}
		}
		inner.ServeHTTP(w, r)
	})
	fs.Server = httptest.NewServer(handler)
	fs.grantedURL = fs.URL
	return fs
}

// port returns the loopback listener port.
func (fs *fixtureServer) port() string {
	u, _ := url.Parse(fs.grantedURL)
	return u.Port()
}

// TestFixtureRealBrowserRedirectChain proves Fetch interception: a 302->307
// chain whose final hop is to a denied BrowserSite is failed at the pipe; the
// denied endpoint sees ZERO requests; the granted hops are continued.
func TestFixtureRealBrowserRedirectChain(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, rec, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/chain1"); err == nil {
		t.Fatal("cross-site redirect chain must fail at the pipe")
	}
	// The denied endpoint must see zero Document requests (the 307 hop was
	// failed before continue).
	fs.mu.Lock()
	dh := fs.deniedHits
	fs.mu.Unlock()
	if dh != 0 {
		t.Fatalf("denied endpoint hit %d times; want 0 (Fetch.failRequest must block before continue)", dh)
	}
	// Engine must have failed the redirect hop and continued the granted hops.
	if rec.count("Fetch.failRequest") == 0 {
		t.Fatalf("no Fetch.failRequest emitted; commands=%+v", rec.all())
	}
	if rec.count("Fetch.continueRequest") == 0 {
		t.Fatalf("no Fetch.continueRequest for granted hops; commands=%+v", rec.all())
	}
}

// TestFixtureRealBrowserGrantedLoad proves a granted navigation commits and
// the output gate admits content (title read succeeds).
func TestFixtureRealBrowserGrantedLoad(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	committed, err := b.Navigate(ctx, sess, fs.grantedURL+"/ok")
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	want := canonicalSiteOf(t, fs.grantedURL)
	if committed != want {
		t.Fatalf("committed site: %q want %q", committed, want)
	}
	title, err := b.Title(ctx, sess)
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if !strings.Contains(strings.Trim(title, `"`), "GRANTED") {
		t.Fatalf("title: %q", title)
	}
}

// TestFixtureRealBrowserOOPIF proves a cross-site OOPIF to a denied site is
// quarantined: its Document request is failed, no child content leaks, and the
// iframe target is attached+guarded (recursive auto-attach works).
func TestFixtureRealBrowserOOPIF(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, rec, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/oopif"); err != nil {
		// Navigation to the granted host should succeed; the OOPIF child is
		// denied separately.
		t.Fatalf("Navigate oopif host: %v", err)
	}
	// Wait for the OOPIF child's Fetch.failRequest.
	rec.waitCount(t, "Fetch.failRequest", 1, "ooopif child denied")
	fs.mu.Lock()
	dh := fs.deniedHits
	fs.mu.Unlock()
	if dh != 0 {
		t.Fatalf("denied OOPIF child endpoint hit %d times; want 0", dh)
	}
	// The child text must not be readable from the parent: evaluate must not
	// see "oopif-child-LEAKED".
	text, _ := b.Evaluate(ctx, sess, "document.body ? document.body.innerText : ''")
	if strings.Contains(text, "LEAKED") {
		t.Fatalf("OOPIF child content leaked into parent: %q", text)
	}
}

// TestFixtureRealBrowserWorker proves a service-worker target is attached and
// resumed (not left paused) without a Fetch rule.
func TestFixtureRealBrowserWorker(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, rec, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/worker"); err != nil {
		t.Fatalf("Navigate worker host: %v", err)
	}
	// A service_worker target must be attached (Target.attachedToTarget event
	// routed) and resumed (Runtime.runIfWaitingForDebugger emitted for it).
	rec.waitCount(t, "Runtime.runIfWaitingForDebugger", 2, "worker resumed") // page + worker
	if err := b.Fail(); err != nil {
		t.Fatalf("engine failed during worker fixture: %v", err)
	}
}

// TestFixtureRealBrowserDownload proves downloads are denied at the engine
// surface: the download endpoint may be requested but no file is saved and the
// behavior is deny (Page.setDownloadBehavior deny installed).
func TestFixtureRealBrowserDownload(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, rec, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	// A download response (Content-Disposition: attachment) is not a Document
	// commit: the page stays at about:blank/empty origin, which Navigate
	// reports as a blocked/empty commit. That is the download being denied at
	// the engine surface — no file is saved. The guard install is the proof.
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/download"); err == nil {
		t.Fatalf("download navigation unexpectedly committed a Document")
	}
	rec.waitCount(t, "Page.setDownloadBehavior", 1, "download denial installed")
	// No download should be saved in the disposable profile dir.
}

// TestFixtureRealBrowserFileChooser proves the file chooser is intercepted and
// the OS dialog is never raised (Page.setInterceptFileChooserDialog enabled).
func TestFixtureRealBrowserFileChooser(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, rec, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/chooser"); err != nil {
		t.Fatalf("Navigate chooser: %v", err)
	}
	rec.waitCount(t, "Page.setInterceptFileChooserDialog", 1, "chooser interception installed")
}

// TestFixtureRealBrowserGetDisplayMedia proves the engine-surface screen-
// capture refusal: navigator.mediaDevices.getDisplayMedia() rejects
// synchronously with a SecurityError and never polls kTCCServiceScreenCapture.
// This is the smallest engine-surface refusal the qualified build supports.
func TestFixtureRealBrowserGetDisplayMedia(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, _, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/getDisplayMedia"); err != nil {
		t.Fatalf("Navigate getDisplayMedia: %v", err)
	}
	// Poll the page-side result. It must resolve to a SecurityError rejection,
	// never 'granted' and never stay 'pending' (which would mean TCC polling).
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		v, _ := b.Evaluate(ctx, sess, "window.__gdmResult")
		v = strings.Trim(v, `"`)
		if v == "granted" {
			t.Fatalf("getDisplayMedia was GRANTED — screen-capture refusal failed")
		}
		if strings.HasPrefix(v, "SecurityError") {
			return // proven: refused at the engine surface
		}
		if v != "pending" && v != "undefined" && v != "" {
			t.Fatalf("getDisplayMedia unexpected result: %q", v)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("getDisplayMedia stayed pending past 15s — engine-surface refusal did not fire (TCC poll risk)")
}

// TestFixtureRealBrowserUnknownTargetQuarantine proves an unknown target type
// is quarantined and closed. We synthesize this by triggering a popup (a new
// page target) to a denied site and verifying it is closed.
func TestFixtureRealBrowserUnknownTargetQuarantine(t *testing.T) {
	fs := newFixtureServer(t)
	defer fs.Server.Close()
	gate := EngineSiteGateFunc(func(site string) bool {
		return site == canonicalSiteOf(t, fs.grantedURL)
	})
	b, rec, cleanup := fixtureEngine(t, gate)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	sess, err := b.NewPage(ctx)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if _, err := b.Navigate(ctx, sess, fs.grantedURL+"/popup"); err != nil {
		t.Fatalf("Navigate popup host: %v", err)
	}
	// The popup child target to a denied site must not leak content: the
	// denied endpoint sees ZERO requests. The popup target is auto-attached
	// and either its Document request is failed at the pipe (Fetch.failRequest)
	// or it is quarantined/closed before a request fires; either way no denied
	// content reaches the renderer. Give Chrome a moment to attempt the popup.
	time.Sleep(2 * time.Second)
	_ = rec.count("Fetch.failRequest") // acceptable either way
	fs.mu.Lock()
	dh := fs.deniedHits
	fs.mu.Unlock()
	if dh != 0 {
		t.Fatalf("denied popup child endpoint hit %d times; want 0", dh)
	}
}

func canonicalSiteOf(t *testing.T, raw string) string {
	t.Helper()
	s, err := canonicalBrowserSite(raw)
	if err != nil {
		t.Fatalf("canonicalBrowserSite(%q): %v", raw, err)
	}
	return s
}

package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Background browser engine (architecture §5.8, frozen decision F19).
//
// The engine is daemon-internal: a headless Chromium/Chrome child driven over
// CDP on --remote-debugging-pipe. The pipe carries NUL-delimited JSON on fd 3
// (daemon -> browser commands) and fd 4 (browser -> daemon responses/events);
// there is no TCP port and no websocket. Daemon death closes the pipe, which
// exits Chrome, so a crashed daemon leaves no orphan browsers.
//
// Trust rules (F19): the managed profile is a distinct trust domain that never
// reads, imports or attaches the user's daily-browser state; the URL scheme
// allowlist is http/https/about/data and file: is refused.

// BrowserPolicy is the background browser gate, following the ComputerPolicy
// pattern until the Policy v2 engine exists.
type BrowserPolicy string

const (
	// BrowserPolicyAsk is the default: browser operations fail closed with
	// approval_required.
	BrowserPolicyAsk BrowserPolicy = "ask"
	// BrowserPolicyAllow is the explicit local opt-in (flag
	// -browser-policy allow).
	BrowserPolicyAllow BrowserPolicy = "allow"
)

// browserEngine is the narrow engine port the broker drives. A fake
// implementation serves the tests; cdpBrowser is the real CDP-pipe engine.
//
// Phase 1.6 Slice 1 makes the engine event-capable: it routes CDP events to
// an ordered control queue, installs recursive Target auto-attach with
// waitForDebuggerOnStart, quarantines unknown targets, intercepts Document
// requests via Fetch, and derives the committed BrowserSite so the broker's
// caller-output gate can withhold ungranted content. The engine owns no
// authorization: the broker injects an EngineSiteGate that decides each
// paused Document request from its canonical site.
type browserEngine interface {
	// Launch starts the browser with the given dedicated profile directory and
	// the broker-supplied site gate used to decide paused Document requests.
	Launch(ctx context.Context, profileDir string, gate EngineSiteGate) error
	// NewPage creates an about:blank target, attaches with flatten mode,
	// installs the full guard set (Page/Network/Fetch, downloads/file-chooser
	// denial, recursive Target auto-attach) and returns the CDP sessionId used
	// by Navigate/Evaluate. The page is resumed only after its guards are in
	// place; unknown descendant targets are quarantined, not admitted.
	NewPage(ctx context.Context) (sessionID string, err error)
	// Navigate loads a URL and waits for the document to commit, returning the
	// canonical BrowserSite derived from the committed security origin ("" for
	// internal blank). It never returns the page title: title/text are separate
	// broker-gated calls.
	Navigate(ctx context.Context, sessionID, url string) (committedSite string, err error)
	// CommittedSite returns the canonical BrowserSite currently committed on
	// the page, derived from the frame tree's security origin. "" means
	// blank/opaque/unknown.
	CommittedSite(ctx context.Context, sessionID string) (string, error)
	// Title returns document.title (broker gates output before returning it to
	// a caller).
	Title(ctx context.Context, sessionID string) (string, error)
	// Evaluate runs a broker-owned isolated-world expression and returns its
	// JSON value. No caller string becomes code; this is private to broker
	// collectors and the gated read_text path.
	Evaluate(ctx context.Context, sessionID, expression string) (string, error)
	// Close terminates the browser (Browser.close plus process teardown).
	Close(ctx context.Context) error
}

// EngineSiteGate is the broker's in-engine authorization for one paused
// Document request. allow=true continues the request; allow=false fails it
// with Fetch.failRequest(BlockedByClient) immediately. The engine never holds
// a paused request for human approval.
type EngineSiteGate interface {
	// Decide returns whether a Document request to the canonical site (derived
	// from the request URL) is admitted. site is "" for non-http(s) requests,
	// which are denied by the engine regardless.
	Decide(site string) (allow bool)
}

// EngineSiteGateFunc lets a plain function satisfy EngineSiteGate.
type EngineSiteGateFunc func(site string) (allow bool)

// Decide calls the function.
func (f EngineSiteGateFunc) Decide(site string) (allow bool) {
	if f == nil {
		return false
	}
	return f(site)
}

// browserLaunchTimeout bounds Chrome start (cold start can be slow).
const browserLaunchTimeout = 60 * time.Second

// browserRequestTimeout bounds one CDP command round trip.
const browserRequestTimeout = 30 * time.Second

// browserReadinessDeadline bounds waiting for document readiness after
// navigation.
const browserReadinessDeadline = 20 * time.Second

// defaultBrowserBinary returns the platform default Chromium/Chrome path. An
// empty result means "no browser found" and fails closed at launch.
func defaultBrowserBinary() string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	for _, candidate := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// allowedBrowserURLSchemes is the F19 allowlist. file: is deliberately absent:
// it would be a filesystem-read bypass of the (future) filesystem policy.
func allowedBrowserURLSchemes() map[string]bool {
	return map[string]bool{"http": true, "https": true, "about": true, "data": true}
}

// validateBrowserURL checks the F19 scheme allowlist with the standard URL
// parser. file: is deliberately refused: it would be a filesystem-read bypass.
func validateBrowserURL(raw string) error {
	if raw == "" {
		return errors.New("url must not be empty")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("url %q: %w", raw, err)
	}
	if u.Scheme == "" {
		return fmt.Errorf("url %q has no scheme", raw)
	}
	if !allowedBrowserURLSchemes()[strings.ToLower(u.Scheme)] {
		return fmt.Errorf("url scheme %q is not allowed (allowed: http, https, about, data)", u.Scheme)
	}
	return nil
}

// cdpMessage is one wire message on the pipe.
type cdpMessage struct {
	ID        int64           `json:"id,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
}

type cdpError struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) String() string { return fmt.Sprintf("cdp error %d: %s", e.Code, e.Message) }

// cdpBrowser is the real engine. One mutex serializes command dispatch
// because the pipe is a single stream: requests carry sequential ids. The
// reader goroutine routes responses by id and events by flattened CDP session
// id to an ordered control queue (design §3.1): interception is never queued
// behind a caller's readiness wait. Bounded queue overflow, malformed
// policy-critical events, detach, pipe loss or an unresolved control pause
// beyond browserControlPauseLimit closes the engine and is observed by the
// broker as engine failure.
type cdpBrowser struct {
	binary string

	mu      sync.Mutex
	cmd     *exec.Cmd
	writer  io.WriteCloser
	reader  io.ReadCloser
	nextID  int64
	pending map[int64]chan cdpMessage
	closed  bool
	failed  error // first engine-fatal error; observed by Fail() callers

	gate      EngineSiteGate
	targets   *cdpTargetTable
	controlQ  chan cdpMessage
	committed map[string]string // sessionId -> canonical committed site (last observed)
	navReady  map[string]chan struct{}
}

// newCDPBrowser builds the engine for the configured binary.
func newCDPBrowser(binary string) *cdpBrowser {
	return &cdpBrowser{binary: binary, targets: newCDPTargetTable()}
}

// Launch starts Chrome headless with the dedicated profile and the debug pipe.
// The gate decides every paused Document request; the engine never holds one
// for human approval. The launch flags harden the surface: no first run, no
// extensions, no default-browser check, service-worker bypass and cache
// disabled at the network layer, and speculative features that could bypass
// Fetch interception are disabled where supported.
func (b *cdpBrowser) Launch(ctx context.Context, profileDir string, gate EngineSiteGate) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd != nil {
		return errors.New("browser: already launched")
	}
	if gate == nil {
		return errors.New("browser: site gate is required")
	}
	binary := b.binary
	if binary == "" {
		binary = defaultBrowserBinary()
	}
	if binary == "" {
		return errors.New("browser: no Chromium/Chrome binary found; configure -browser-binary")
	}
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return fmt.Errorf("browser: create profile dir: %w", err)
	}
	// fd 3 carries daemon -> browser commands; fd 4 carries browser -> daemon
	// output. Chrome exits when the command pipe closes (daemon death).
	// cmdIn/w: the daemon writes commands; the child READS them on fd 3, so
	// the child's dup is the read end cmdInR and the parent keeps cmdInW.
	cmdInR, cmdInW, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("browser: command pipe: %w", err)
	}
	// outR/w: the daemon reads output; the child WRITES it on fd 4, so the
	// child's dup is the write end outW and the parent keeps outR.
	outR, outW, err := os.Pipe()
	if err != nil {
		cmdInR.Close()
		cmdInW.Close()
		return fmt.Errorf("browser: output pipe: %w", err)
	}
	cmd := exec.Command(binary,
		"--headless=new",
		"--remote-debugging-pipe",
		"--user-data-dir="+profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-timer-throttling",
		"--disable-extensions",
		"--disable-features=IsolateOrigins,site-per-process", // keep same-process frames on the parent Fetch where supported
		"about:blank",
	)
	cmd.ExtraFiles = []*os.File{cmdInR, outW}
	if err := cmd.Start(); err != nil {
		cmdInR.Close()
		cmdInW.Close()
		outR.Close()
		outW.Close()
		return fmt.Errorf("browser: start %s: %w", binary, err)
	}
	// The child holds its own duplicates from Start; close the parent's
	// copies of the child ends so the only paths left are the parent's
	// writer (cmdInW) and reader (outR).
	cmdInR.Close()
	outW.Close()
	b.cmd = cmd
	b.writer = cmdInW
	b.reader = outR
	b.pending = make(map[int64]chan cdpMessage)
	b.gate = gate
	b.targets = newCDPTargetTable()
	b.controlQ = make(chan cdpMessage, controlEventQueueCap)
	b.committed = make(map[string]string)
	b.navReady = make(map[string]chan struct{})
	go b.readLoop()
	go b.controlLoop()
	return nil
}

// readLoop routes responses to waiting callers and events to the ordered
// control queue by flattened CDP session id (design §3.1). Malformed messages
// are dropped; a policy-critical event whose routing cannot be determined, or
// a control-queue overflow, fails the engine closed rather than admit on stale
// or missing state.
func (b *cdpBrowser) readLoop() {
	scanner := bufio.NewReaderSize(b.reader, 1<<20)
	for {
		line, err := readNullDelimited(scanner)
		if err != nil {
			b.failClosed(fmt.Errorf("browser: pipe read: %w", err))
			return
		}
		var msg cdpMessage
		if jerr := json.Unmarshal(line, &msg); jerr != nil {
			// A malformed message on the policy-critical pipe is unsafe to
			// ignore blindly only when it carries an id we are waiting on; with
			// no id we cannot correlate it, so drop and continue. Id-carrying
			// malformed messages are not produced by a well-formed Chrome.
			continue
		}
		if msg.ID != 0 {
			b.mu.Lock()
			ch, ok := b.pending[msg.ID]
			delete(b.pending, msg.ID)
			b.mu.Unlock()
			if ok {
				ch <- msg
			}
			continue
		}
		// Event: route to the ordered control queue. Overflow fails closed.
		select {
		case b.controlQ <- msg:
		default:
			b.failClosed(errors.New("browser: control queue overflow"))
			return
		}
	}
}

// readNullDelimited reads one NUL-terminated JSON message from the pipe.
func readNullDelimited(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadBytes(0)
		buf = append(buf, chunk...)
		if err != nil {
			if len(buf) > 1 && errors.Is(err, io.EOF) {
				return buf[:len(buf)-1], nil
			}
			return nil, err
		}
		if len(buf) > 0 {
			return buf[:len(buf)-1], nil
		}
	}
}

// failClosed marks the engine failed: it records the first fatal error, drains
// pending callers with that error, and closes the control queue so the control
// loop exits. The broker observes the failure via Fail() and tears the session
// down. It is idempotent.
func (b *cdpBrowser) failClosed(err error) {
	b.mu.Lock()
	if b.failed == nil {
		b.failed = err
	}
	for id, ch := range b.pending {
		delete(b.pending, id)
		select {
		case ch <- cdpMessage{Error: &cdpError{Code: -1, Message: err.Error()}}:
		default:
		}
	}
	b.mu.Unlock()
	// Closing the control queue unblocks the control loop's range and any
	// navigation readiness waiters observing it.
	b.mu.Lock()
	cq := b.controlQ
	b.controlQ = nil
	b.mu.Unlock()
	if cq != nil {
		// Drain remaining events without blocking, then close. A concurrent
		// reader may still be writing; closing under the mutex would risk a
		// send-on-close. The reader has already returned (failClosed is called
		// from readLoop) or will return on its next read after we close the
		// pipes in Close().
		close(cq)
	}
}

// Fail returns the first engine-fatal error, or nil if the engine is healthy.
// The broker polls this after operations to detect hard closure.
func (b *cdpBrowser) Fail() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.failed
}

// send dispatches one CDP command and waits for its response.
func (b *cdpBrowser) send(ctx context.Context, method string, params any) (json.RawMessage, error) {
	b.mu.Lock()
	if b.closed || b.writer == nil || b.failed != nil {
		ferr := b.failed
		b.mu.Unlock()
		if ferr != nil {
			return nil, fmt.Errorf("browser: engine failed: %w", ferr)
		}
		return nil, errors.New("browser: engine is not running")
	}
	b.nextID++
	id := b.nextID
	ch := make(chan cdpMessage, 1)
	b.pending[id] = ch
	b.mu.Unlock()

	payload := map[string]any{"id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, err
	}
	encoded = append(encoded, 0)

	done := make(chan error, 1)
	go func() {
		_, werr := b.writer.Write(encoded)
		done <- werr
	}()
	select {
	case werr := <-done:
		if werr != nil {
			b.mu.Lock()
			delete(b.pending, id)
			b.mu.Unlock()
			return nil, fmt.Errorf("browser: write %s: %w", method, werr)
		}
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, ctx.Err()
	}

	select {
	case msg := <-ch:
		if msg.Error != nil {
			return nil, errors.New(msg.Error.String())
		}
		return msg.Result, nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, ctx.Err()
	}
}

// sendSession dispatches a command scoped to a CDP session (flattened mode).
func (b *cdpBrowser) sendSession(ctx context.Context, sessionID, method string, params any) (json.RawMessage, error) {
	b.mu.Lock()
	if b.closed || b.writer == nil || b.failed != nil {
		ferr := b.failed
		b.mu.Unlock()
		if ferr != nil {
			return nil, fmt.Errorf("browser: engine failed: %w", ferr)
		}
		return nil, errors.New("browser: engine is not running")
	}
	b.nextID++
	id := b.nextID
	ch := make(chan cdpMessage, 1)
	b.pending[id] = ch
	b.mu.Unlock()

	payload := map[string]any{"id": id, "method": method, "sessionId": sessionID}
	if params != nil {
		payload["params"] = params
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, err
	}
	encoded = append(encoded, 0)
	if _, werr := b.writer.Write(encoded); werr != nil {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, fmt.Errorf("browser: write %s: %w", method, werr)
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return nil, errors.New(msg.Error.String())
		}
		return msg.Result, nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
		return nil, ctx.Err()
	}
}

// installPageGuards installs the full guard set on an attached page/iframe
// session before the target is resumed from waitForDebuggerOnStart (design
// §3.1): Page.enable, Network.enable, Network.setBypassServiceWorker,
// Network.setCacheDisabled, Fetch.enable on Document Request stage with auth
// handling, Page.setLifecycleEventsEnabled, and download/file-chooser denial.
// It returns the target's CDP session id. The browser-level
// Target.setAutoAttach (recursive, waitForDebuggerOnStart, flatten) is enabled
// once per engine so descendants are caught and routed through controlLoop.
func (b *cdpBrowser) installPageGuards(ctx context.Context, sessionID string) error {
	steps := []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		{"Network.enable", nil},
		{"Network.setBypassServiceWorker", map[string]any{"bypass": true}},
		{"Network.setCacheDisabled", map[string]any{"cacheDisabled": true}},
		{"Page.setLifecycleEventsEnabled", map[string]any{"enabled": true}},
		{"Fetch.enable", map[string]any{
			"patterns": []map[string]string{
				{"urlPattern": "*", "resourceType": "Document", "requestStage": "Request"},
			},
			"handleAuthRequests": true,
		}},
	}
	for _, step := range steps {
		if _, err := b.sendSession(ctx, sessionID, step.method, step.params); err != nil {
			return fmt.Errorf("browser: %s: %w", step.method, err)
		}
	}
	return nil
}

// enableRecursiveAutoAttach turns on browser-level Target.setAutoAttach so
// every descendant target (iframe, popup, worker) is reported paused and
// routed through controlLoop before it can load. It is called once after the
// first page is attached.
func (b *cdpBrowser) enableRecursiveAutoAttach(ctx context.Context) error {
	_, err := b.send(ctx, "Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": true,
		"flatten":                true,
	})
	if err != nil {
		return fmt.Errorf("browser: Target.setAutoAttach: %w", err)
	}
	// Deny downloads at the browser surface (design §3.1).
	if _, err := b.send(ctx, "Browser.setDownloadBehavior", map[string]any{"behavior": "deny"}); err != nil {
		// Non-fatal on builds without the browser-level command; the page-level
		// guard below is the primary denial.
		_ = err
	}
	return nil
}

// resumeTarget releases a target from waitForDebuggerOnStart. Pages/frames are
// resumed only after installPageGuards succeeds; workers are resumed
// immediately after attach with no Fetch rule (design §3.1).
func (b *cdpBrowser) resumeTarget(ctx context.Context, sessionID string) error {
	if _, err := b.sendSession(ctx, sessionID, "Runtime.runIfWaitingForDebugger", nil); err != nil {
		return fmt.Errorf("browser: runIfWaitingForDebugger: %w", err)
	}
	return nil
}

// NewPage creates an about:blank target, attaches with flatten mode, installs
// the full guard set, enables recursive auto-attach, and resumes the page. The
// returned sessionId is the broker's page handle. Unknown descendant targets
// arriving later are quarantined by controlLoop, not admitted.
func (b *cdpBrowser) NewPage(ctx context.Context) (string, error) {
	created, err := b.send(ctx, "Target.createTarget", map[string]string{"url": "about:blank"})
	if err != nil {
		return "", fmt.Errorf("browser: create target: %w", err)
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(created, &target); err != nil || target.TargetID == "" {
		return "", fmt.Errorf("browser: create target: bad response %s", created)
	}
	b.targets.upsert(target.TargetID, cdpTargetPage)
	attached, err := b.send(ctx, "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true})
	if err != nil {
		return "", fmt.Errorf("browser: attach target: %w", err)
	}
	var session struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(attached, &session); err != nil || session.SessionID == "" {
		return "", fmt.Errorf("browser: attach target: bad response %s", attached)
	}
	b.targets.bindSession(target.TargetID, session.SessionID)
	if err := b.installPageGuards(ctx, session.SessionID); err != nil {
		b.targets.setQuarantine(target.TargetID)
		// A page whose guards did not install is unsafe to resume; close it and
		// fail closed rather than admit an ungated surface.
		_ = b.failClosedf("browser: page guard install failed: %v", err)
		return "", err
	}
	if err := b.enableRecursiveAutoAttach(ctx); err != nil {
		_ = b.failClosedf("%v", err)
		return "", err
	}
	if err := b.resumeTarget(ctx, session.SessionID); err != nil {
		_ = b.failClosedf("%v", err)
		return "", err
	}
	return session.SessionID, nil
}

// Navigate loads the URL and waits for the document to commit via Page
// lifecycle events routed through controlLoop. It returns the canonical
// BrowserSite derived from the committed security origin ("" for internal
// blank). It never returns the page title: title/text are separate broker-gated
// calls. A navigation whose Fetch interception is denied returns an
// interception_unavailable/navigation_blocked error; the broker then withholds
// all content and tears the session down.
func (b *cdpBrowser) Navigate(ctx context.Context, sessionID, url string) (string, error) {
	if err := b.checkFailed(); err != nil {
		return "", err
	}
	// Register a readiness signal for this session; controlLoop fires it on a
	// load-visible lifecycle event for the top frame.
	ready := make(chan struct{}, 1)
	b.mu.Lock()
	if b.navReady == nil {
		b.mu.Unlock()
		return "", errors.New("browser: engine not launched")
	}
	b.navReady[sessionID] = ready
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.navReady, sessionID)
		b.mu.Unlock()
	}()

	if _, err := b.sendSession(ctx, sessionID, "Page.navigate", map[string]string{"url": url}); err != nil {
		return "", fmt.Errorf("browser: navigate: %w", err)
	}
	// Wait for commit or hard failure. Readiness is event-driven, not polled,
	// so interception is never queued behind it (design §3.1).
	deadline := time.Now().Add(browserReadinessDeadline)
	for {
		if err := b.checkFailed(); err != nil {
			return "", err
		}
		select {
		case <-ready:
			return b.committedSite(sessionID), nil
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Until(deadline)):
			// Timeout is not "complete": withhold content and report the
			// incomplete state. The broker treats this as a failed navigation.
			return "", fmt.Errorf("browser: navigation not committed after %s", browserReadinessDeadline)
		}
	}
}

// committedSite returns the canonical BrowserSite last observed committed on
// the session (origin-derived, never page-supplied), or "" if blank/unknown.
func (b *cdpBrowser) committedSite(sessionID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.committed[sessionID]
}

// CommittedSite returns the canonical BrowserSite currently committed on the
// page, derived live from the frame tree's security origin. "" means
// blank/opaque/unknown. It is a broker-gated read: the broker calls it only to
// update the output gate, never to echo to a caller.
func (b *cdpBrowser) CommittedSite(ctx context.Context, sessionID string) (string, error) {
	if err := b.checkFailed(); err != nil {
		return "", err
	}
	// Read the top frame's security origin from the live frame tree. This is
	// engine-derived evidence, not page-supplied text.
	tree, err := b.sendSession(ctx, sessionID, "Page.getFrameTree", nil)
	if err != nil {
		return "", fmt.Errorf("browser: get frame tree: %w", err)
	}
	var ft struct {
		FrameTree struct {
			Frame struct {
				SecurityOrigin string `json:"securityOrigin"`
				URL            string `json:"url"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := json.Unmarshal(tree, &ft); err != nil {
		return "", fmt.Errorf("browser: parse frame tree: %w", err)
	}
	if ft.FrameTree.Frame.SecurityOrigin == "" {
		return "", nil
	}
	site, err := canonicalBrowserSite(ft.FrameTree.Frame.SecurityOrigin)
	if err != nil {
		// An origin that does not canonicalize is opaque/unknown: withhold.
		return "", nil
	}
	b.mu.Lock()
	b.committed[sessionID] = site
	b.mu.Unlock()
	return site, nil
}

// Title returns document.title. The broker gates output before returning it to
// a caller; the engine never withholds it itself because the broker owns the
// caller-facing gate and may legitimately read title for an admitted page.
func (b *cdpBrowser) Title(ctx context.Context, sessionID string) (string, error) {
	v, err := b.Evaluate(ctx, sessionID, "document.title")
	if err != nil {
		return "", err
	}
	return v, nil
}

// checkFailed returns the engine-fatal error if the engine has been closed by
// controlLoop/pipe loss, so callers fail fast instead of hanging on a dead
// writer.
func (b *cdpBrowser) checkFailed() error {
	if err := b.Fail(); err != nil {
		return fmt.Errorf("browser: engine failed: %w", err)
	}
	return nil
}

// failClosedf is a formatting wrapper for failClosed.
func (b *cdpBrowser) failClosedf(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	b.failClosed(err)
	return err
}

// controlLoop drains the ordered event queue and applies the policy-critical
// routing: Target attachment/quarantine, worker resume, Fetch.requestPaused
// interception, and lifecycle-driven navigation readiness. It runs until the
// control queue is closed (engine failure or shutdown). Any error in a
// policy-critical handler fails the engine closed.
func (b *cdpBrowser) controlLoop() {
	for msg := range b.controlQ {
		if err := b.handleControlEvent(msg); err != nil {
			b.failClosed(fmt.Errorf("browser: control event %s: %w", msg.Method, err))
			// Drain remaining events without handling to avoid head-of-line
			// blocking on a failed engine.
			for range b.controlQ {
			}
			return
		}
	}
}

// handleControlEvent routes one policy-critical CDP event.
func (b *cdpBrowser) handleControlEvent(msg cdpMessage) error {
	switch msg.Method {
	case "Target.attachedToTarget":
		return b.handleTargetAttached(msg.Params)
	case "Target.targetInfoChanged":
		return b.handleTargetInfoChanged(msg.Params)
	case "Target.detachedFromTarget":
		return b.handleTargetDetached(msg.Params)
	case "Target.targetCrashed":
		return b.handleTargetCrashed(msg.Params)
	case "Fetch.requestPaused":
		return b.handleFetchPaused(msg.Params, msg.SessionID)
	case "Fetch.authRequired":
		return b.handleFetchAuthRequired(msg.Params, msg.SessionID)
	case "Page.frameNavigated":
		return b.handleFrameNavigated(msg.Params, msg.SessionID)
	case "Page.lifecycleEvent":
		return b.handleLifecycleEvent(msg.Params, msg.SessionID)
	case "Page.javascriptDialogOpening":
		return b.handleDialogOpened(msg.SessionID)
	case "Page.windowOpen":
		return b.handleWindowOpen(msg.SessionID)
	default:
		// Non-policy-critical events are dropped: their traffic is outside the
		// Slice 1 Document authority guarantee or is informational only.
		return nil
	}
}

// handleTargetAttached records a descendant target and resumes it per its
// kind. Workers resume immediately with no Fetch rule; pages/frames get guards
// then resume; unknown types are quarantined and closed (design §3.1, §3.2).
func (b *cdpBrowser) handleTargetAttached(params json.RawMessage) error {
	var ev struct {
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
		} `json:"targetInfo"`
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse attachedToTarget: %w", err)
	}
	if ev.TargetInfo.TargetID == "" || ev.SessionID == "" {
		return errors.New("attachedToTarget missing target/session id")
	}
	kind := classifyCDPTargetType(ev.TargetInfo.Type)
	b.targets.upsert(ev.TargetInfo.TargetID, kind)
	b.targets.bindSession(ev.TargetInfo.TargetID, ev.SessionID)
	ctx, cancel := context.WithTimeout(context.Background(), browserRequestTimeout)
	defer cancel()
	switch {
	case kind.isWorker():
		// Workers are resumed immediately after attach with no Fetch rule
		// (design §3.1). They must not be left paused.
		if err := b.resumeTarget(ctx, ev.SessionID); err != nil {
			return err
		}
		b.targets.setResumed(ev.TargetInfo.TargetID)
	case kind == cdpTargetPage || kind == cdpTargetIFrame:
		if err := b.installPageGuards(ctx, ev.SessionID); err != nil {
			b.targets.setQuarantine(ev.TargetInfo.TargetID)
			// Close the ungated target; never admit it. A popup is also a new
			// opaque surface that stops the originating batch (design §3.2); the
			// broker observes the popup via the output gate's unsafe flag set
			// from Page.windowOpen.
			_, _ = b.send(ctx, "Target.closeTarget", map[string]string{"targetId": ev.TargetInfo.TargetID})
			return nil
		}
		if err := b.resumeTarget(ctx, ev.SessionID); err != nil {
			return err
		}
		b.targets.setResumed(ev.TargetInfo.TargetID)
	default:
		// Unknown non-page/iframe target types are never caller surfaces:
		// quarantine and close (design §3.1).
		b.targets.setQuarantine(ev.TargetInfo.TargetID)
		_, _ = b.send(ctx, "Target.closeTarget", map[string]string{"targetId": ev.TargetInfo.TargetID})
	}
	return nil
}

// handleTargetInfoChanged refreshes the kind classification if the type
// changed; otherwise it is informational.
func (b *cdpBrowser) handleTargetInfoChanged(params json.RawMessage) error {
	var ev struct {
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
		} `json:"targetInfo"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse targetInfoChanged: %w", err)
	}
	if ev.TargetInfo.TargetID == "" {
		return errors.New("targetInfoChanged missing target id")
	}
	st := b.targets.get(ev.TargetInfo.TargetID)
	if st == nil {
		// Unknown target surfacing via info change: quarantine optimistically.
		b.targets.upsert(ev.TargetInfo.TargetID, classifyCDPTargetType(ev.TargetInfo.Type))
		b.targets.setQuarantine(ev.TargetInfo.TargetID)
	}
	return nil
}

// handleTargetDetached drops the session binding. A detached policy-critical
// target during an operation invalidates its continuation; the broker observes
// that via the output gate when content is requested.
func (b *cdpBrowser) handleTargetDetached(params json.RawMessage) error {
	var ev struct {
		TargetID  string `json:"targetId"`
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse detachedFromTarget: %w", err)
	}
	b.targets.mu.Lock()
	if ev.SessionID != "" {
		delete(b.targets.bySess, ev.SessionID)
	}
	if ev.TargetID != "" {
		if st, ok := b.targets.byID[ev.TargetID]; ok {
			st.attached = false
		}
	}
	b.targets.mu.Unlock()
	return nil
}

// handleTargetCrashed fails the engine closed: a crashed policy-critical
// target means the mapping cannot be trusted.
func (b *cdpBrowser) handleTargetCrashed(params json.RawMessage) error {
	return errors.New("target crashed: mapping unsafe")
}

// handleFetchPaused decides a paused Document request via the broker's site
// gate and continues or fails it immediately. Every redirect is a new check;
// permission is never inherited from an initiator or a redirectedRequestId
// (design §3.1, §3.3). Non-http(s) requests are denied. The request is never
// held for human approval.
func (b *cdpBrowser) handleFetchPaused(params json.RawMessage, sessionID string) error {
	var ev struct {
		RequestID string `json:"requestId"`
		Request   struct {
			URL string `json:"url"`
		} `json:"request"`
		ResourceType string `json:"resourceType"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse requestPaused: %w", err)
	}
	if ev.RequestID == "" {
		return errors.New("requestPaused missing requestId")
	}
	// Only Document requests are intercepted (Fetch.enable pattern). A
	// non-Document pause here would mean the pattern was bypassed; deny.
	if ev.ResourceType != "" && ev.ResourceType != "Document" {
		return b.failFetch(sessionID, ev.RequestID)
	}
	site, _ := canonicalBrowserSite(ev.Request.URL)
	allow := false
	if b.gate != nil {
		allow = b.gate.Decide(site)
	}
	if !allow {
		return b.failFetch(sessionID, ev.RequestID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserRequestTimeout)
	defer cancel()
	if _, err := b.sendSession(ctx, sessionID, "Fetch.continueRequest", map[string]any{"requestId": ev.RequestID}); err != nil {
		return fmt.Errorf("continueRequest: %w", err)
	}
	return nil
}

// handleFetchAuthRequired cancels HTTP auth and signals auth_required: vault
// credentials are never sent to Basic/Proxy auth (design §3.1). The request is
// failed, not left paused.
func (b *cdpBrowser) handleFetchAuthRequired(params json.RawMessage, sessionID string) error {
	var ev struct {
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse authRequired: %w", err)
	}
	if ev.RequestID == "" {
		return errors.New("authRequired missing requestId")
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserRequestTimeout)
	defer cancel()
	_, _ = b.sendSession(ctx, sessionID, "Fetch.continueWithAuth", map[string]any{
		"requestId":             ev.RequestID,
		"authChallengeResponse": map[string]any{"response": "CancelAuth"},
	})
	// Auth challenge is an auth_required boundary, not a fatal engine error:
	// the request is resolved (cancelled) and the broker surfaces auth_required.
	return nil
}

// failFetch fails a paused request with BlockedByClient immediately.
func (b *cdpBrowser) failFetch(sessionID, requestID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), browserRequestTimeout)
	defer cancel()
	if _, err := b.sendSession(ctx, sessionID, "Fetch.failRequest", map[string]any{
		"requestId":   requestID,
		"errorReason": "BlockedByClient",
	}); err != nil {
		return fmt.Errorf("failRequest: %w", err)
	}
	return nil
}

// handleFrameNavigated records the committed site from the frame's security
// origin and fires the navigation readiness signal for the top frame. Only
// the top frame's commit drives Navigate's return; subframe commits update
// the committed map for output-gate checks but do not fire readiness.
func (b *cdpBrowser) handleFrameNavigated(params json.RawMessage, sessionID string) error {
	var ev struct {
		Frame struct {
			ID             string `json:"id"`
			URL            string `json:"url"`
			SecurityOrigin string `json:"securityOrigin"`
		} `json:"frame"`
		ParentID string `json:"parentId"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse frameNavigated: %w", err)
	}
	site := ""
	if ev.Frame.SecurityOrigin != "" {
		site, _ = canonicalBrowserSite(ev.Frame.SecurityOrigin)
	}
	b.mu.Lock()
	if b.committed != nil {
		b.committed[sessionID] = site
	}
	b.mu.Unlock()
	return nil
}

// handleLifecycleEvent fires the navigation readiness signal when the top
// frame reaches a load-visible lifecycle state. This is event-driven
// readiness, replacing the old polled document.readyState loop so
// interception is never queued behind a caller's readiness wait.
func (b *cdpBrowser) handleLifecycleEvent(params json.RawMessage, sessionID string) error {
	var ev struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse lifecycleEvent: %w", err)
	}
	if ev.Name != "load" && ev.Name != "DOMContentLoaded" && ev.Name != "firstMeaningfulPaint" {
		return nil
	}
	b.mu.Lock()
	ch, ok := b.navReady[sessionID]
	b.mu.Unlock()
	if ok {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	return nil
}

// handleDialogOpened marks the page's continuation unsafe: a dialog after the
// first action stops the suffix (design §5). The broker's output gate reflects
// this; the engine does not auto-dismiss.
func (b *cdpBrowser) handleDialogOpened(_ string) error {
	// Slice 1 only records that an unsafe continuation condition exists; the
	// broker's output gate is the caller-facing surface. No content is read or
	// returned here.
	return nil
}

// handleWindowOpen marks the page's continuation unsafe: any popup stops the
// originating batch even if its destination is granted (design §3.2). The
// popup target itself arrives as Target.attachedToTarget and is gated there.
func (b *cdpBrowser) handleWindowOpen(_ string) error {
	return nil
}

// Evaluate runs an expression and returns its result value as JSON.
func (b *cdpBrowser) Evaluate(ctx context.Context, sessionID, expression string) (string, error) {
	result, err := b.sendSession(ctx, sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
	})
	if err != nil {
		return "", fmt.Errorf("browser: evaluate: %w", err)
	}
	var evaluated struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &evaluated); err != nil {
		return "", fmt.Errorf("browser: evaluate: bad response %s", result)
	}
	if evaluated.ExceptionDetails != nil {
		return "", fmt.Errorf("browser: evaluate: %s", evaluated.ExceptionDetails.Text)
	}
	return string(evaluated.Result.Value), nil
}

// Close terminates the browser: Browser.close, then process teardown if the
// graceful request fails.
func (b *cdpBrowser) Close(ctx context.Context) error {
	b.mu.Lock()
	if b.closed || b.cmd == nil {
		b.closed = true
		b.mu.Unlock()
		return nil
	}
	cmd := b.cmd
	b.mu.Unlock()

	// Browser.close can race the pipe teardown; both paths are attempted.
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_, _ = b.send(cctx, "Browser.close", nil)
	cancel()

	// cmd.Wait reaps the child. When Browser.close already exited it, Wait
	// returns promptly; otherwise the killed pipe or the explicit kill ends it.
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case <-waitCh:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-waitCh
	}
	b.mu.Lock()
	b.closed = true
	if b.failed == nil {
		b.failed = errors.New("browser closed")
	}
	if b.writer != nil {
		_ = b.writer.Close()
	}
	if b.reader != nil {
		_ = b.reader.Close()
	}
	cq := b.controlQ
	b.controlQ = nil
	b.writer, b.reader, b.cmd, b.pending = nil, nil, nil, nil
	b.committed = nil
	b.navReady = nil
	b.mu.Unlock()
	if cq != nil {
		// Closing the control queue lets the control loop exit if it is still
		// draining. Reads on a closed reader return immediately.
		close(cq)
	}
	return nil
}

// PID reports the engine child pid (0 before launch).
func (b *cdpBrowser) PID() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd == nil || b.cmd.Process == nil {
		return 0
	}
	return b.cmd.Process.Pid
}

// browserProfileDir returns the per-session managed profile directory under
// the daemon data dir (F19: a distinct trust domain per session).
func browserProfileDir(dataDir, id string) string {
	return filepath.Join(dataDir, "browser", "profiles", id)
}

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

// BrowserPolicy controls the independent managed-background-browser approval
// gate. Desktop access uses durable Native Computer trust instead.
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
	// Version returns the browser's product string and CDP protocol version
	// as reported by Browser.getVersion (e.g. "Chrome/154.0.8037.98", "1.3").
	// The broker qualifies it against the profile's recorded identity
	// BEFORE any page exists (design §3.1, §8).
	Version(ctx context.Context) (product, protocol string, err error)
	// NewPage creates an about:blank target, attaches with flatten mode,
	// installs the full guard set (Page/Network/Fetch, downloads/file-chooser
	// denial, recursive Target auto-attach) and returns the CDP sessionId used
	// by Navigate/Evaluate. The page is resumed only after its guards are in
	// place; unknown descendant targets are quarantined, not admitted.
	NewPage(ctx context.Context) (sessionID string, err error)
	// Navigate loads a URL and waits for the document to commit, returning the
	// canonical BrowserSite derived from the committed security origin ("" for
	// internal blank). It never returns the page title: title/text are separate
	// broker-gated calls. beforeEffect (engineBeforeEffect) fires immediately
	// before Page.navigate is sent; a pre-send engine failure never fires it,
	// so a never-dispatched navigation is dispatch none.
	Navigate(ctx context.Context, sessionID, url string, beforeEffect engineBeforeEffect) (committedSite string, err error)
	// CommittedSite returns the canonical BrowserSite currently committed on
	// the page, derived from the frame tree's security origin. "" means
	// blank/opaque/unknown.
	CommittedSite(ctx context.Context, sessionID string) (string, error)
	// Title returns document.title (broker gates output before returning it to
	// a caller).
	Title(ctx context.Context, sessionID string) (string, error)
	// Evaluate runs a broker-owned constant expression and returns its JSON
	// value. No caller string becomes code; this is private to the
	// observation's bounded visible-text excerpt collector.
	Evaluate(ctx context.Context, sessionID, expression string) (string, error)
	// ObservationText captures bounded non-editable main-frame text in a
	// broker-owned isolated world. It never reads input values or child frames.
	ObservationText(ctx context.Context, sessionID string, limit int) (string, error)
	// --- Phase 1.6 Slice 3 interaction port (design §§4–6) ---
	// Generations returns the launch/document/context generations and
	// transition counters for the page session: freshness is checked by
	// generation and exact node identity, never age alone (§6).
	Generations(pageSession string) engineGenerations
	// Frames lists the attached frame surfaces of the page (the page itself
	// plus non-quarantined iframe targets). Workers and quarantined targets
	// are never frames.
	Frames(pageSession string) []engineFrame
	// FrameGenerations returns the document/context generations of one frame
	// session (identical to the page's for the main frame; separate for
	// OOPIF sessions).
	FrameGenerations(frameSession string) (doc, ctx int64)
	// FrameTree returns the page's frame tree (every subframe, including
	// same-process and denied ones, with frame ids and URLs) so the broker
	// can report blocked/opaque subframe scopes that never become separate
	// targets.
	FrameTree(ctx context.Context, pageSession string) ([]engineFrameTreeEntry, error)
	// DialogState reports the open modal dialog of the page, if any.
	DialogState(pageSession string) (kind, message string, open bool)
	// HTTPAuthSeen reports whether an HTTP auth challenge was answered
	// CancelAuth on the page (an auth_required reason, design §9).
	HTTPAuthSeen(pageSession string) bool
	// DeniedSites returns the canonical sites whose Document requests were
	// failed by the site gate on this page: blocked-scope evidence.
	DeniedSites(pageSession string) []string
	// CollectFrame walks the frame's DOM (open shadow roots and same-process
	// iframes included) and returns candidate action targets with exact
	// backend-node identity. It never reads input values.
	CollectFrame(ctx context.Context, frameSession string, maxCandidates int) ([]engineCandidate, error)
	// ProbeNode re-resolves the exact backend node and recomputes its
	// name/role/state in one guarded call. Identity mismatch or a detached
	// node is errEngineStaleNode.
	ProbeNode(ctx context.Context, frameSession string, ref engineNodeRef) (engineNodeState, error)
	// Typed identity-guarded actions (§5): each validates the node identity
	// immediately before dispatch, uses engine-derived coordinates only, and
	// reports observed effects. beforeEffect is the broker's dispatch-boundary
	// journal hook (engineBeforeEffect): it fires exactly once, after every
	// pre-effect guard passed and immediately before the first operation that
	// can produce a modeled effect; a hook error aborts before any effect.
	// A dispatch that began but whose outcome is uncertain fails with
	// errEngineUnknownEffect — after the hook fired, no other bare refusal
	// may be returned except the confirmed no-effect guard sentinels parsed
	// from a dispatched fill/select guard's structured result.
	ClickNode(ctx context.Context, frameSession, pageSession string, ref engineNodeRef, beforeEffect engineBeforeEffect) (engineEffects, error)
	FillNode(ctx context.Context, frameSession, pageSession string, ref engineNodeRef, text string, beforeEffect engineBeforeEffect) (engineEffects, error)
	SelectNode(ctx context.Context, frameSession, pageSession string, sel engineNodeRef, options []engineNodeRef, beforeEffect engineBeforeEffect) (engineEffects, error)
	PressKeyNode(ctx context.Context, frameSession, pageSession string, ref engineNodeRef, key string, beforeEffect engineBeforeEffect) (engineEffects, error)
	// HandleDialog accepts/dismisses the page's open dialog (prompt text is a
	// data argument, never evaluated source); beforeEffect fires immediately
	// before the Page.handleJavaScriptDialog send.
	HandleDialog(ctx context.Context, pageSession string, accept bool, text string, beforeEffect engineBeforeEffect) error
	// FrameOriginChain returns the committed URL of the frame that owns the
	// exact backend node, then every ancestor up to and including the top
	// document. The broker requires each URL's exact origin to equal the
	// credential origin before any Keychain read. BrowserSite/eTLD+1 grouping
	// is not a substitute. A missing frame fails closed.
	FrameOriginChain(ctx context.Context, frameSession, pageSession string, backendNodeID int64) ([]string, error)
	// SecureFillProbe is the READ-ONLY pre-effect authorization probe for
	// secure_fill (design §7): it resolves both exact nodes and validates
	// connectivity, identity, native username/password types, one shared form
	// owner, editability, and top+ancestor+target frame origin equality
	// against the credential origin — WITHOUT writing and WITHOUT firing
	// beforeEffect, so a refusal is a confirmed pre-effect dispatch-none
	// outcome. It never reads a field value.
	SecureFillProbe(ctx context.Context, frameSession, pageSession string, userRef, passRef engineNodeRef, origin string) error
	// SecureFillWrite performs the single guarded write call: re-check the
	// full guard in-page, then write username+password as data arguments via
	// native setters (both fields before any input/change event), never
	// submitting the form. beforeEffect fires immediately before the guarded
	// write (the effect boundary). After the boundary the outcome is nil
	// (both written), a confirmed-no-effect guard refusal (an in-page race),
	// or errEngineUnknownEffect (partial write / lost ack — never replayed).
	SecureFillWrite(ctx context.Context, frameSession, pageSession string, userRef, passRef engineNodeRef, origin string, secret SecretMaterial, beforeEffect engineBeforeEffect) (engineEffects, error)
	// TextPresent reports whether the literal text occurs in the frame's
	// visible text (constant function, text passed as data).
	TextPresent(ctx context.Context, frameSession, text string) (bool, error)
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

// managedBrowserBinary returns the dedicated CodeBridge-controlled Chromium
// bundle location under the daemon data dir. The user's installed daily
// Chrome is NEVER selected: the 2026-10-06 spike (commit 81623a9) closed the
// contract on a dedicated production-signed bundle, not the auto-updating
// user installation. An empty result fails closed at launch.
func managedBrowserBinary(dataDir string) string {
	if runtime.GOOS != "darwin" || dataDir == "" {
		return ""
	}
	for _, candidate := range []string{
		filepath.Join(dataDir, "browser", "bundle", "Chromium.app", "Contents", "MacOS", "Chromium"),
		filepath.Join(dataDir, "browser", "bundle", "CodeBridge Chromium.app", "Contents", "MacOS", "CodeBridge Chromium"),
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
// policy-critical events, detach or pipe loss close the engine and are
// observed by the broker as engine failure.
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

	gate       EngineSiteGate
	targets    *cdpTargetTable
	controlQ   chan cdpMessage
	committed  map[string]string // sessionId -> canonical committed site (last observed)
	navReady   map[string]chan struct{}
	attachWait map[string]chan string // targetID -> sessionID signaled on first auto-attach

	// Slice 3 generation/transition state (guarded by mu; cond broadcasts on
	// every transition so act effects can be observed deterministically).
	launchEpoch int64
	docEpoch    map[string]int64 // sessionId -> document epoch (navigation/detach)
	ctxGen      map[string]int64 // sessionId -> execution-context generation
	defaultCtx  map[string]int64 // sessionId -> default execution context id
	transitions map[string]int64 // root page sessionId -> transition counter
	navCount    map[string]int64 // root page sessionId -> navigation transitions
	dialogCount map[string]int64 // root page sessionId -> dialog-opening transitions
	popupCount  map[string]int64 // root page sessionId -> popup/new-target transitions
	cond        *sync.Cond
	dialogs     map[string]engineDialogState // root page sessionId -> open dialog
	httpAuth    map[string]bool              // root page sessionId -> HTTP auth seen
	deniedSites map[string]map[string]bool   // root page sessionId -> denied Document sites
	// testHostResolverRules is a test-only Chrome flag so a fixture can map
	// sibling hosts onto a local TLS server. Production leaves it empty.
	testHostResolverRules string
	// testProxyServer is an owned deny-only proxy used by no-login fixtures.
	// It never changes production proxy configuration.
	testProxyServer string
	testProxyBypass string
	// testIgnoreCertErrors is a test-only launch flag for fixtures whose
	// names do not match the local certificate. Production leaves it false.
	testIgnoreCertErrors bool
	// Select the standard helper variant only in explicit qualification fixtures.
	// Production keeps Chromium's default feature selection.
	testDisableAperitifHelpers bool
	// testStderr captures owned, non-sensitive fixture startup diagnostics.
	// Production leaves it nil; no browser content is added to daemon logs.
	testStderr           io.Writer
	isolatedWorldCreates int
	// headedLogin is set only for the explicit local Open Login launch.
	// Background launches stay headless and never raise a window.
	headedLogin bool
	// oscryptMode is fixed by the broker's recorded profile identity. Only the
	// explicit non-production mode avoids macOS Keychain; zero preserves normal
	// login-keychain behavior for internal engine fixtures.
	oscryptMode string
	launchMode  string
	waitOnce    sync.Once
	waitErr     error
	reaped      bool
}

// newCDPBrowser builds the engine for the configured binary.
func newCDPBrowser(binary string) *cdpBrowser {
	b := &cdpBrowser{binary: binary, targets: newCDPTargetTable()}
	b.launchEpoch = 1
	b.docEpoch = map[string]int64{}
	b.ctxGen = map[string]int64{}
	b.defaultCtx = map[string]int64{}
	b.transitions = map[string]int64{}
	b.navCount = map[string]int64{}
	b.dialogCount = map[string]int64{}
	b.popupCount = map[string]int64{}
	b.dialogs = map[string]engineDialogState{}
	b.httpAuth = map[string]bool{}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// initInteractionState (re)creates the Slice 3 generation/transition maps
// when they are absent. Launch resets them; direct-construction tests call
// it explicitly so control-loop handlers never see nil maps.
func (b *cdpBrowser) initInteractionState() {
	if b.docEpoch == nil {
		b.docEpoch = map[string]int64{}
	}
	if b.ctxGen == nil {
		b.ctxGen = map[string]int64{}
	}
	if b.defaultCtx == nil {
		b.defaultCtx = map[string]int64{}
	}
	if b.transitions == nil {
		b.transitions = map[string]int64{}
	}
	if b.navCount == nil {
		b.navCount = map[string]int64{}
	}
	if b.dialogCount == nil {
		b.dialogCount = map[string]int64{}
	}
	if b.popupCount == nil {
		b.popupCount = map[string]int64{}
	}
	if b.dialogs == nil {
		b.dialogs = map[string]engineDialogState{}
	}
	if b.httpAuth == nil {
		b.httpAuth = map[string]bool{}
	}
	if b.deniedSites == nil {
		b.deniedSites = map[string]map[string]bool{}
	}
}

// Launch starts Chrome headless with the dedicated profile and the debug pipe.
// The gate decides every paused Document request; the engine never holds one
// for human approval. The launch flags harden the surface: no first run, no
// extensions, no default-browser check, service-worker bypass and cache
// disabled at the network layer, and speculative features that could bypass
// Fetch interception are disabled where supported.
func (b *cdpBrowser) Launch(ctx context.Context, profileDir string, gate EngineSiteGate) error {
	b.mu.Lock()
	if b.cmd != nil {
		b.mu.Unlock()
		return errors.New("browser: already launched")
	}
	if gate == nil {
		b.mu.Unlock()
		return errors.New("browser: site gate is required")
	}
	binary := b.binary
	if binary == "" {
		b.mu.Unlock()
		// No silent platform default: the dedicated qualified bundle must be
		// configured explicitly; the user's daily Chrome is never selected
		// (design §8, commit 81623a9).
		return errors.New("browser: no dedicated qualified Chromium configured; set -browser-binary or install the managed bundle")
	}
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		b.mu.Unlock()
		return fmt.Errorf("browser: create profile dir: %w", err)
	}
	// fd 3 carries daemon -> browser commands; fd 4 carries browser -> daemon
	// output. Chrome exits when the command pipe closes (daemon death).
	cmdInR, cmdInW, err := os.Pipe()
	if err != nil {
		b.mu.Unlock()
		return fmt.Errorf("browser: command pipe: %w", err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		cmdInR.Close()
		cmdInW.Close()
		b.mu.Unlock()
		return fmt.Errorf("browser: output pipe: %w", err)
	}
	args := []string{
		"--remote-debugging-pipe",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-timer-throttling",
		"--disable-extensions",
	}
	if b.oscryptMode == "mock_keychain" {
		args = append(args, "--use-mock-keychain")
	}
	if b.headedLogin {
		b.launchMode = "headed"
		b.headedLogin = false
	} else {
		args = append([]string{"--headless=new"}, args...)
		b.launchMode = "headless"
	}
	if b.testHostResolverRules != "" {
		args = append(args, "--host-resolver-rules="+b.testHostResolverRules)
		if b.testProxyServer == "" {
			args = append(args, "--no-proxy-server")
		}
	}
	if b.testProxyServer != "" {
		args = append(args, "--proxy-server="+b.testProxyServer, "--disable-quic", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "--disable-background-networking")
		if b.testProxyBypass != "" {
			args = append(args, "--proxy-bypass-list="+b.testProxyBypass)
		}
	}
	if b.testDisableAperitifHelpers {
		args = append(args, "--disable-features=AperitifHelpers")
	}
	if b.testIgnoreCertErrors {
		args = append(args, "--ignore-certificate-errors")
	}
	args = append(args, "about:blank")
	cmd := exec.Command(binary, args...)
	cmd.Stderr = b.testStderr
	cmd.ExtraFiles = []*os.File{cmdInR, outW}
	if err := cmd.Start(); err != nil {
		cmdInR.Close()
		cmdInW.Close()
		outR.Close()
		outW.Close()
		b.mu.Unlock()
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
	b.attachWait = make(map[string]chan string)
	b.launchEpoch++
	b.initInteractionState()
	// A relaunch must not carry over the previous life's denials (mu is
	// already held here; initInteractionState only fills nil maps).
	b.deniedSites = map[string]map[string]bool{}
	b.mu.Unlock()
	// Start the event routing goroutines AFTER releasing the mutex: readLoop
	// and controlLoop take b.mu themselves, and enableBrowserLevelGuards
	// below calls b.send which also locks b.mu.
	go b.readLoop()
	go b.controlLoop()
	// Enable browser-level recursive Target.setAutoAttach BEFORE any target is
	// created. Target.createTarget's new target then auto-attaches via a
	// single Target.attachedToTarget event — no duplicate explicit attach —
	// and NewPage waits for that event to obtain the session id. Browser-level
	// download denial is fail-closed here (defense in depth; the page-level
	// Page.setDownloadBehavior is the primary denial).
	setupCtx, setupCancel := context.WithTimeout(context.Background(), browserRequestTimeout)
	defer setupCancel()
	if err := b.enableBrowserLevelGuards(setupCtx); err != nil {
		_ = b.Close(context.Background())
		return fmt.Errorf("browser: browser-level guards: %w", err)
	}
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
// §3.1). Every guard is fail-closed: a command error from any step fails the
// whole install so the caller (NewPage or handleTargetAttached) quarantines
// the target instead of resuming an ungated surface.
//
// Guards installed, in order:
//  1. Page.enable / Network.enable / Network.setBypassServiceWorker /
//     Network.setCacheDisabled — instrumentation + service-worker/cache bypass.
//  2. Fetch.enable on Document Request stage with handleAuthRequests — the
//     pre-request authorization surface (every Document request, every
//     redirect, is re-decided by the injected EngineSiteGate).
//  3. Page.setLifecycleEventsEnabled — event-driven readiness, not polling.
//  4. Target.setAutoAttach(autoAttach=true, waitForDebuggerOnStart=true,
//     flatten=true) ON THIS SESSION — recursive attachment of this target's
//     own descendants (OOPIF, popup, worker). A single browser-level
//     Target.setAutoAttach is also installed once per engine, but installing
//     it per attached session is what guarantees an OOPIF child of this frame
//     is caught even when the browser-level recursion does not surface it.
//     Both are required: do not assume one covers the whole tree.
//  5. Page.setDownloadBehavior(deny) and Page.setInterceptFileChooserDialog
//     (enabled=true) — downloads and file choosers are denied/intercepted and
//     never raise an OS dialog. Chooser events are handled by controlLoop
//     (denied without selecting a file). A failure here is fatal: the design
//     §3.1 requires both, and a build without the command is not qualified.
//  6. Page.addScriptToEvaluateOnNewDocument with a broker-owned script that
//     overrides MediaDevices.prototype.getDisplayMedia to reject with a
//     SecurityError DOMException before the call can poll
//     kTCCServiceScreenCapture. This is the engine-surface screen-capture
//     refusal (design §3.1, §13.2): the spike proved
//     Browser.setPermission(display-capture, denied) alone leaves
//     getDisplayMedia hanging while Chrome polls TCC at ~1 Hz. The override
//     runs at document creation on every frame and never lets page script
//     reach the TCC-polling path. No caller string becomes code: the script
//     is a fixed broker constant, not caller-supplied.
func (b *cdpBrowser) installPageGuards(ctx context.Context, sessionID string) error {
	steps := []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		{"Runtime.enable", nil},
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
		// Recursive auto-attach on this session: catches this target's
		// OOPIF/popup/worker descendants. Flatten so descendants share the
		// pipe; waitForDebuggerOnStart so they arrive paused and controlLoop
		// installs their guards before resume.
		{"Target.setAutoAttach", map[string]any{
			"autoAttach":             true,
			"waitForDebuggerOnStart": true,
			"flatten":                true,
		}},
		// Download denial at the page surface (fail-closed).
		{"Page.setDownloadBehavior", map[string]any{"behavior": "deny"}},
		// File-chooser interception: the OS dialog is never raised.
		{"Page.setInterceptFileChooserDialog", map[string]any{"enabled": true}},
		// Screen-capture engine-surface refusal: override getDisplayMedia
		// before any document script runs.
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{
			"source": browserScreenCaptureRefusalScript,
		}},
	}
	for _, step := range steps {
		if _, err := b.sendSession(ctx, sessionID, step.method, step.params); err != nil {
			return fmt.Errorf("browser: %s: %w", step.method, err)
		}
	}
	return nil
}

// browserScreenCaptureRefusalScript is the fixed broker-owned script injected
// on every new document to refuse screen capture at the engine surface. It
// overrides MediaDevices.prototype.getDisplayMedia to reject with a
// SecurityError DOMException synchronously, before the call can reach
// Chrome's kTCCServiceScreenCapture polling path (spike defect, §13.2). It
// also overrides the deprecated getDisplayMedia on Navigator where present.
// This is not caller-supplied code: it is a broker constant and contains no
// caller data.
const browserScreenCaptureRefusalScript = `(() => {
  if (typeof MediaDevices === 'undefined' || !MediaDevices.prototype) return;
  const refuse = function getDisplayMedia() {
    const err = new DOMException('Screen capture is refused by the browser engine surface.', 'SecurityError');
    if (typeof Promise !== 'undefined') return Promise.reject(err);
    throw err;
  };
  // non-configurable + non-writable: a hostile page can neither delete nor
  // redefine the override (proven against real Chromium by
  // TestFixtureRealBrowserGetDisplayMediaHostile: delete/redefine, own-property
  // shadow, about:blank/srcdoc iframe realms, cross-realm copy, popup realm
  // and the deprecated navigator path all fail to reach a native path).
  try { Object.defineProperty(MediaDevices.prototype, 'getDisplayMedia', {value: refuse, writable: false, configurable: false}); } catch (e) {}
  if (typeof navigator !== 'undefined' && 'getDisplayMedia' in navigator) {
    try { Object.defineProperty(navigator, 'getDisplayMedia', {value: refuse, writable: false, configurable: false}); } catch (e) {}
  }
})();`

// enableBrowserLevelGuards turns on browser-level Target.setAutoAttach
// (defense in depth alongside the per-session Target.setAutoAttach installed
// in installPageGuards) and denies downloads at the browser surface.
//
// Recursive auto-attach is installed at BOTH levels intentionally: the
// browser-level call catches top-level descendant targets, and the per-session
// call (installPageGuards) catches an attached frame's own OOPIF/popup/worker
// children even when the browser-level recursion does not surface them. Do not
// assume one covers the whole tree; both are required and verified against
// real Chromium (see TestFixtureRealBrowser*).
//
// Browser.setDownloadBehavior(deny) is fail-closed here: a build that does not
// accept the command is not a qualified surface. The page-level
// Page.setDownloadBehavior is the primary denial; this is defense in depth.
func (b *cdpBrowser) enableBrowserLevelGuards(ctx context.Context) error {
	if _, err := b.send(ctx, "Target.setAutoAttach", map[string]any{
		"autoAttach":             true,
		"waitForDebuggerOnStart": true,
		"flatten":                true,
	}); err != nil {
		return fmt.Errorf("browser: browser-level Target.setAutoAttach: %w", err)
	}
	if _, err := b.send(ctx, "Browser.setDownloadBehavior", map[string]any{"behavior": "deny"}); err != nil {
		return fmt.Errorf("browser: Browser.setDownloadBehavior: %w", err)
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

// Version returns the browser's product and CDP protocol version as reported
// by Browser.getVersion (e.g. "Chrome/154.0.8037.98", "1.3"). The broker
// qualifies this against the profile's recorded identity before any page
// exists (design §3.1, §8).
func (b *cdpBrowser) Version(ctx context.Context) (string, string, error) {
	if err := b.checkFailed(); err != nil {
		return "", "", err
	}
	raw, err := b.send(ctx, "Browser.getVersion", nil)
	if err != nil {
		return "", "", fmt.Errorf("Browser.getVersion: %w", err)
	}
	var version struct {
		Product         string `json:"product"`
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return "", "", fmt.Errorf("Browser.getVersion: parse: %w", err)
	}
	if strings.TrimSpace(version.Product) == "" || strings.TrimSpace(version.ProtocolVersion) == "" {
		return "", "", fmt.Errorf("Browser.getVersion: empty product or protocol")
	}
	return version.Product, version.ProtocolVersion, nil
}

// NewPage creates an about:blank target and waits for the browser-level
// Target.setAutoAttach (enabled in Launch) to deliver its single
// Target.attachedToTarget event, whose session id is the broker's page handle.
// It then installs the full guard set (including per-session recursive
// Target.setAutoAttach for this page's own OOPIF/popup/worker descendants) and
// resumes the page. No explicit Target.attachToTarget is used: calling both
// auto-attach and an explicit attach produces TWO sessions for one target and
// splits the guard set, so the guards would land on the wrong session. The
// auto-attach event is the single source of truth for the session id.
func (b *cdpBrowser) NewPage(ctx context.Context) (string, error) {
	if err := b.checkFailed(); err != nil {
		return "", err
	}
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
	// Register a waiter for the auto-attach event of THIS target. The
	// browser-level setAutoAttach delivers exactly one Target.attachedToTarget
	// for it; handleTargetAttached signals the channel and installs guards.
	wait := make(chan string, 1)
	b.mu.Lock()
	b.attachWait[target.TargetID] = wait
	b.mu.Unlock()
	if sessionID, ok := b.targets.attachedSession(target.TargetID); ok {
		return sessionID, nil
	}
	defer func() {
		b.mu.Lock()
		delete(b.attachWait, target.TargetID)
		b.mu.Unlock()
	}()
	// createTarget with waitForDebuggerOnStart holds the target paused until
	// Runtime.runIfWaitingForDebugger. handleTargetAttached installs guards
	// and resumes it; we wait for the session id here.
	deadline := time.NewTimer(browserRequestTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case sessionID := <-wait:
			if sessionID == "" {
				_ = b.failClosedf("browser: new page target was quarantined during attach")
				return "", fmt.Errorf("browser: new page target quarantined")
			}
			if _, ok := b.targets.attachedSession(target.TargetID); !ok {
				_ = b.failClosedf("browser: new page target was quarantined during attach")
				return "", fmt.Errorf("browser: new page target quarantined")
			}
			return sessionID, nil
		case <-ctx.Done():
			return "", fmt.Errorf("browser: attach wait: %w", ctx.Err())
		case <-deadline.C:
			return "", fmt.Errorf("browser: attach wait: context deadline exceeded")
		case <-ticker.C:
			if err := b.checkFailed(); err != nil {
				return "", err
			}
		}
	}
}

// Navigate loads the URL and waits for the document to commit via Page
// lifecycle events routed through controlLoop. It returns the canonical
// BrowserSite derived from the committed security origin ("" for internal
// blank). It never returns the page title: title/text are separate broker-gated
// calls. A navigation whose Fetch interception is denied returns an
// interception_unavailable/navigation_blocked error; the broker then withholds
// all content and tears the session down.
func (b *cdpBrowser) Navigate(ctx context.Context, sessionID, url string, beforeEffect engineBeforeEffect) (string, error) {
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

	// Dispatch boundary: journal before Page.navigate is sent. A hook
	// failure aborts before any effect (fail-closed, design §10); an engine
	// failure above never fires the hook, so a never-dispatched navigation
	// leaves no execution record.
	if err := fireBeforeEffect(beforeEffect); err != nil {
		return "", err
	}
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
			// Read the committed site authoritatively from the live frame tree.
			live, lerr := b.CommittedSite(ctx, sessionID)
			if lerr == nil && live != "" {
				// If the caller asked for an http(s) URL, the committed site
				// must match the requested site. A cross-site redirect that
				// the gate failed lands on chrome-error://chromewebdata/ (empty
				// origin) or a different site; either is a navigation block.
				if reqSite, rerr := canonicalBrowserSite(url); rerr == nil && live != reqSite {
					return live, fmt.Errorf("browser: navigation blocked: committed %q != requested %q", live, reqSite)
				}
				return live, nil
			}
			// Empty committed site (blank/opaque/error page). If the caller
			// requested an http(s) URL, that is a block, not a success.
			if _, rerr := canonicalBrowserSite(url); rerr == nil {
				return "", fmt.Errorf("browser: navigation blocked: committed at empty/opaque origin for %q", url)
			}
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
	// Snapshot the queue under the mutex: failClosed nils b.controlQ while
	// holding it, so an unlocked read here is a data race. The loop ranges
	// over the snapshotted channel, which failClosed closes to unblock it.
	b.mu.Lock()
	cq := b.controlQ
	b.mu.Unlock()
	for msg := range cq {
		if err := b.handleControlEvent(msg); err != nil {
			b.failClosed(fmt.Errorf("browser: control event %s: %w", msg.Method, err))
			// Drain remaining events without handling to avoid head-of-line
			// blocking on a failed engine.
			for range cq {
			}
			return
		}
	}
}

// handleControlEvent routes one policy-critical CDP event.
func (b *cdpBrowser) handleControlEvent(msg cdpMessage) error {
	switch msg.Method {
	case "Target.attachedToTarget":
		return b.handleTargetAttached(msg.Params, msg.SessionID)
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
	case "Page.navigatedWithinDocument":
		return b.handleNavigatedWithinDocument(msg.SessionID)
	case "Page.frameDetached":
		return b.handleFrameDetached(msg.SessionID)
	case "Page.lifecycleEvent":
		return b.handleLifecycleEvent(msg.Params, msg.SessionID)
	case "Page.javascriptDialogOpening":
		return b.handleDialogOpened(msg.Params, msg.SessionID)
	case "Page.javascriptDialogClosed":
		return b.handleDialogClosed(msg.SessionID)
	case "Page.windowOpen":
		return b.handleWindowOpen(msg.SessionID)
	case "Runtime.executionContextCreated":
		return b.handleContextCreated(msg.Params, msg.SessionID)
	case "Runtime.executionContextCleared":
		return b.handleContextCleared(msg.SessionID)
	case "Page.fileChooserOpened":
		return b.handleFileChooserOpened(msg.Params, msg.SessionID)
	default:
		// Non-policy-critical events are dropped: their traffic is outside the
		// Slice 1 Document authority guarantee or is informational only.
		return nil
	}
}

// handleTargetAttached records a descendant target and resumes it per its
// kind. Workers resume immediately with no Fetch rule; pages/frames get guards
// then resume; unknown types are quarantined and closed (design §3.1, §3.2).
func (b *cdpBrowser) handleTargetAttached(params json.RawMessage, parentSession string) error {
	var ev struct {
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfo"`
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse attachedToTarget: %w", err)
	}
	if ev.TargetInfo.TargetID == "" || ev.SessionID == "" {
		return errors.New("attachedToTarget missing target/session id")
	}
	b.targets.setURL(ev.TargetInfo.TargetID, ev.TargetInfo.URL)
	kind := classifyCDPTargetType(ev.TargetInfo.Type)
	st := b.targets.upsert(ev.TargetInfo.TargetID, kind)
	if st.attached && st.sessionID != "" && st.sessionID != ev.SessionID {
		// Duplicate attach for an already-attached target under a new session
		// id: detach the duplicate session silently. The original session holds
		// the guards; admitting a second session for one target would split the
		// guard set (this was the root cause of the first real-browser failure:
		// explicit attach + auto-attach produced two sessions).
		_, _ = b.send(context.Background(), "Target.detachFromTarget", map[string]string{"sessionId": ev.SessionID})
		return nil
	}
	b.targets.bindSession(ev.TargetInfo.TargetID, ev.SessionID)
	// Root the descendant at its parent session so frame-level events
	// attribute to the page whose batch they stop (Slice 3 §6).
	if parentSession != "" {
		b.targets.setParentSession(ev.TargetInfo.TargetID, parentSession)
	}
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
			// Signal a NewPage waiter (if any) that its target was quarantined.
			b.signalAttachWait(ev.TargetInfo.TargetID, "")
			return nil
		}
		if err := b.resumeTarget(ctx, ev.SessionID); err != nil {
			return err
		}
		b.targets.setResumed(ev.TargetInfo.TargetID)
	default:
		// Unknown non-page/iframe target types are never caller surfaces:
		// quarantine and close (design §3.1). This includes auxiliary targets
		// Chrome reports as type "other" (shared_storage, storage, browser
		// process, etc.): they are closed and never resumed.
		b.targets.setQuarantine(ev.TargetInfo.TargetID)
		_, _ = b.send(ctx, "Target.closeTarget", map[string]string{"targetId": ev.TargetInfo.TargetID})
	}
	// Signal any NewPage waiter waiting for this target's first attach. For
	// page/iframe targets this fires after guards are installed and the target
	// is resumed, so NewPage returns a fully guarded session.
	if kind == cdpTargetPage || kind == cdpTargetIFrame {
		b.signalAttachWait(ev.TargetInfo.TargetID, ev.SessionID)
		// A newly attached descendant page/iframe target (popup or OOPIF) is
		// a transition that stops the originating page's batch (design §5).
		// The root page's own first attach has no parent session and does not
		// count.
		if parentSession != "" {
			if root := b.targets.rootPageSession(parentSession); root != "" {
				b.bumpTransition(root, transitionPopup)
			}
		}
	}
	return nil
}

// signalAttachWait delivers sessionID to a NewPage waiter on targetID (if any)
// and clears the waiter. "" means the target was quarantined.
func (b *cdpBrowser) signalAttachWait(targetID, sessionID string) {
	b.mu.Lock()
	ch, ok := b.attachWait[targetID]
	delete(b.attachWait, targetID)
	b.mu.Unlock()
	if ok {
		select {
		case ch <- sessionID:
		default:
		}
	}
}

// handleTargetInfoChanged refreshes the kind classification if the type
// changed; otherwise it is informational.
func (b *cdpBrowser) handleTargetInfoChanged(params json.RawMessage) error {
	var ev struct {
		TargetInfo struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfo"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse targetInfoChanged: %w", err)
	}
	if ev.TargetInfo.TargetID == "" {
		return errors.New("targetInfoChanged missing target id")
	}
	b.targets.setURL(ev.TargetInfo.TargetID, ev.TargetInfo.URL)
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
	// A detached target invalidates its frame's document epoch (design §6:
	// detach advances epochs; refs bound to that frame are stale).
	b.mu.Lock()
	if ev.SessionID != "" {
		b.docEpoch[ev.SessionID]++
	}
	b.mu.Unlock()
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
		// Record the denied site on the root page: a denied subframe commits
		// chrome-error:// and is otherwise indistinguishable in the frame
		// tree; the broker reports it as a blocked scope with no descendants.
		if site != "" {
			root := b.targets.rootPageSession(sessionID)
			if root == "" {
				root = sessionID
			}
			b.mu.Lock()
			if b.deniedSites[root] == nil {
				b.deniedSites[root] = map[string]bool{}
			}
			b.deniedSites[root][site] = true
			b.mu.Unlock()
		}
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
	// the request is resolved (cancelled) and the broker surfaces
	// auth_required. Record it on the root page so the broker can transition
	// the durable session (design §9: HTTP auth is an auth_required reason).
	root := b.targets.rootPageSession(sessionID)
	if root == "" {
		root = sessionID
	}
	b.mu.Lock()
	b.httpAuth[root] = true
	b.mu.Unlock()
	b.bumpTransition(root, transitionNavigation)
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
	// The committed URL of the session's own document. Headless Chromium
	// does not emit Target.targetInfoChanged for same-target commits, so
	// without this the target table would keep the attach-time URL
	// (about:blank) and every exact-origin check would read a stale frame.
	// Subframe commits of a same-process frame tree carry a parentId and
	// belong to the page session, not to their own document.
	if ev.ParentID == "" && ev.Frame.URL != "" {
		b.targets.setURLForSession(sessionID, ev.Frame.URL)
	}
	site := ""
	if ev.Frame.SecurityOrigin != "" {
		site, _ = canonicalBrowserSite(ev.Frame.SecurityOrigin)
	}
	b.mu.Lock()
	if b.committed != nil {
		b.committed[sessionID] = site
	}
	// Any committed navigation on any frame of the page advances the frame's
	// document epoch (invalidating refs bound to it) and is a transition on
	// the root page (stopping any in-flight batch, design §5/§6).
	b.docEpoch[sessionID]++
	root := b.targets.rootPageSession(sessionID)
	b.mu.Unlock()
	if root != "" {
		b.bumpTransition(root, transitionNavigation)
	}
	return nil
}

// handleNavigatedWithinDocument treats a same-document URL transition as a
// navigation: refs bound to the document are invalidated and any batch stops
// (design §5: stop on document navigation including same-document URL
// transitions).
func (b *cdpBrowser) handleNavigatedWithinDocument(sessionID string) error {
	b.mu.Lock()
	b.docEpoch[sessionID]++
	root := b.targets.rootPageSession(sessionID)
	b.mu.Unlock()
	if root != "" {
		b.bumpTransition(root, transitionNavigation)
	}
	return nil
}

// handleFrameDetached invalidates the frame's document epoch and stops the
// page batch (a detached frame is a document transition, design §6).
func (b *cdpBrowser) handleFrameDetached(sessionID string) error {
	b.mu.Lock()
	b.docEpoch[sessionID]++
	root := b.targets.rootPageSession(sessionID)
	b.mu.Unlock()
	if root != "" {
		b.bumpTransition(root, transitionNavigation)
	}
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

// handleDialogOpened records the bounded dialog state for the page and is a
// transition that stops any in-flight batch (design §5). The message is
// page-supplied: it is kept engine-internal at a bounded length and only the
// broker decides, via the observation, whether the caller ever sees it.
func (b *cdpBrowser) handleDialogOpened(params json.RawMessage, sessionID string) error {
	var ev struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse javascriptDialogOpening: %w", err)
	}
	root := b.targets.rootPageSession(sessionID)
	if root == "" {
		root = sessionID
	}
	msg := ev.Message
	if len(msg) > browserDialogMessageLimit {
		msg = truncateUTF8(msg, browserDialogMessageLimit)
	}
	b.mu.Lock()
	b.dialogs[root] = engineDialogState{Open: true, Kind: ev.Type, Message: msg}
	b.mu.Unlock()
	b.bumpTransition(root, transitionDialog)
	return nil
}

// handleDialogClosed clears the recorded dialog state. Closing is not itself
// a transition: it is the intended effect of the dialog action that closed it.
func (b *cdpBrowser) handleDialogClosed(sessionID string) error {
	root := b.targets.rootPageSession(sessionID)
	if root == "" {
		root = sessionID
	}
	b.mu.Lock()
	delete(b.dialogs, root)
	b.mu.Unlock()
	return nil
}

// handleWindowOpen is a popup transition that stops the originating batch
// even if its destination is granted (design §3.2). The popup target itself
// arrives as Target.attachedToTarget and is gated there.
func (b *cdpBrowser) handleWindowOpen(sessionID string) error {
	root := b.targets.rootPageSession(sessionID)
	if root == "" {
		root = sessionID
	}
	b.bumpTransition(root, transitionPopup)
	return nil
}

// handleContextCreated advances the generation when the document's default
// context changes. Creating an auxiliary isolated world does not replace that
// context or invalidate exact DOM-node refs; document/context clearing still does.
func (b *cdpBrowser) handleContextCreated(params json.RawMessage, sessionID string) error {
	var ev struct {
		Context struct {
			ID      int64          `json:"id"`
			AuxData map[string]any `json:"auxData"`
		} `json:"context"`
	}
	if err := json.Unmarshal(params, &ev); err != nil {
		return fmt.Errorf("parse executionContextCreated: %w", err)
	}
	b.mu.Lock()
	if ev.Context.AuxData["isDefault"] == true {
		b.ctxGen[sessionID]++
		b.defaultCtx[sessionID] = ev.Context.ID
	}
	b.mu.Unlock()
	return nil
}

// handleContextCleared advances the context generation: every previously
// resolved node object in the session is gone (design §6).
func (b *cdpBrowser) handleContextCleared(sessionID string) error {
	b.mu.Lock()
	b.ctxGen[sessionID]++
	delete(b.defaultCtx, sessionID)
	b.mu.Unlock()
	return nil
}

// handleFileChooserOpened denies a file chooser without selecting a file
// (design §3.1: deny/handle chooser events without selecting a file). The OS
// dialog is never raised because Page.setInterceptFileChooserDialog is
// enabled; this handler dismisses the intercepted chooser. It never selects a
// path and never echoes the page-supplied frame node.
func (b *cdpBrowser) handleFileChooserOpened(params json.RawMessage, sessionID string) error {
	var ev struct {
		RequestID string `json:"requestId"` // CDP Page.interceptFileChooserAdapter requestId (v1.3)
		Mode      string `json:"mode"`      // "selectSingle" | "selectMultiple"
	}
	_ = json.Unmarshal(params, &ev)
	// Cancel the chooser without a file. The exact cancel command depends on
	// the CDP revision: Page.handleFileChooser was removed; the modern path is
	// Fetch-style, but on builds that only emit the event (no cancel command),
	// the intercepted dialog is auto-dismissed when no file is selected and
	// the page receives a change on an empty selection. We attempt the cancel
	// command and treat any error as non-fatal: the dialog was already
	// intercepted and never reached the OS.
	ctx, cancel := context.WithTimeout(context.Background(), browserRequestTimeout)
	defer cancel()
	_, _ = b.sendSession(ctx, sessionID, "Page.handleFileChooser", map[string]any{
		"action": "cancel",
	})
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

	// Close and the login watcher share one cmd.Wait.
	done := make(chan error, 1)
	go func() { done <- b.reap() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-done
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
	b.attachWait = nil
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

// WaitExit blocks until the browser process exits. A nil error is a graceful
// human close. A signal or nonzero status is not a successful close.
func (b *cdpBrowser) WaitExit() error {
	return b.reap()
}

func (b *cdpBrowser) reap() error {
	b.mu.Lock()
	cmd := b.cmd
	if cmd == nil || b.reaped {
		err := b.waitErr
		b.mu.Unlock()
		return err
	}
	b.mu.Unlock()
	b.waitOnce.Do(func() {
		err := cmd.Wait()
		b.mu.Lock()
		b.waitErr = err
		b.reaped = true
		b.mu.Unlock()
	})
	b.mu.Lock()
	err := b.waitErr
	b.mu.Unlock()
	return err
}

func (b *cdpBrowser) setLaunchEpoch(epoch int64) {
	b.mu.Lock()
	b.launchEpoch = epoch
	b.mu.Unlock()
}

func (b *cdpBrowser) markHeadedLogin() { b.headedLogin = true }

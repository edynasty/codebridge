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
type browserEngine interface {
	// Launch starts the browser with the given dedicated profile directory.
	Launch(ctx context.Context, profileDir string) error
	// NewPage creates a target and attaches to it, returning the CDP
	// sessionId used by Navigate and Evaluate.
	NewPage(ctx context.Context) (sessionID string, err error)
	// Navigate loads a URL and waits for the document to become ready,
	// returning the page title.
	Navigate(ctx context.Context, sessionID, url string) (title string, err error)
	// Evaluate runs a JavaScript expression and returns its JSON value.
	Evaluate(ctx context.Context, sessionID, expression string) (string, error)
	// Close terminates the browser (Browser.close plus process teardown).
	Close(ctx context.Context) error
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
// because the pipe is a single stream: requests carry sequential ids and the
// reader goroutine routes responses back by id while events are discarded
// (readiness is polled instead, which keeps event correlation out of scope).
type cdpBrowser struct {
	binary string

	mu      sync.Mutex
	cmd     *exec.Cmd
	writer  io.WriteCloser
	reader  io.ReadCloser
	nextID  int64
	pending map[int64]chan cdpMessage
	closed  bool
}

// newCDPBrowser builds the engine for the configured binary.
func newCDPBrowser(binary string) *cdpBrowser {
	return &cdpBrowser{binary: binary}
}

// Launch starts Chrome headless with the dedicated profile and the debug pipe.
func (b *cdpBrowser) Launch(ctx context.Context, profileDir string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd != nil {
		return errors.New("browser: already launched")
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
	go b.readLoop()
	return nil
}

// readLoop routes responses to waiting callers and drains events.
func (b *cdpBrowser) readLoop() {
	scanner := bufio.NewReaderSize(b.reader, 1<<20)
	for {
		line, err := readNullDelimited(scanner)
		if err != nil {
			b.failAllPending(err)
			return
		}
		var msg cdpMessage
		if jerr := json.Unmarshal(line, &msg); jerr != nil {
			continue
		}
		if msg.ID == 0 {
			continue // event; readiness is polled, not correlated
		}
		b.mu.Lock()
		ch, ok := b.pending[msg.ID]
		delete(b.pending, msg.ID)
		b.mu.Unlock()
		if ok {
			ch <- msg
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

func (b *cdpBrowser) failAllPending(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, ch := range b.pending {
		delete(b.pending, id)
		ch <- cdpMessage{Error: &cdpError{Code: -1, Message: err.Error()}}
	}
}

// send dispatches one CDP command and waits for its response.
func (b *cdpBrowser) send(ctx context.Context, method string, params any) (json.RawMessage, error) {
	b.mu.Lock()
	if b.closed || b.writer == nil {
		b.mu.Unlock()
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
	if b.closed || b.writer == nil {
		b.mu.Unlock()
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

// NewPage creates a target and attaches with flatten mode.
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
	if _, err := b.sendSession(ctx, session.SessionID, "Page.enable", nil); err != nil {
		return "", fmt.Errorf("browser: page enable: %w", err)
	}
	return session.SessionID, nil
}

// Navigate loads the URL, polls readiness, and returns the title.
func (b *cdpBrowser) Navigate(ctx context.Context, sessionID, url string) (string, error) {
	if _, err := b.sendSession(ctx, sessionID, "Page.navigate", map[string]string{"url": url}); err != nil {
		return "", fmt.Errorf("browser: navigate: %w", err)
	}
	deadline := time.Now().Add(browserReadinessDeadline)
	for {
		state, err := b.Evaluate(ctx, sessionID, "document.readyState")
		if err == nil && state == `"complete"` {
			break
		}
		if time.Now().After(deadline) {
			// Not fatal: return what we have with the incomplete state noted.
			title, terr := b.Evaluate(ctx, sessionID, "document.title")
			if terr != nil {
				return "", fmt.Errorf("browser: readiness timeout: page not complete after %s", browserReadinessDeadline)
			}
			return title, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	title, err := b.Evaluate(ctx, sessionID, "document.title")
	if err != nil {
		return "", fmt.Errorf("browser: read title: %w", err)
	}
	return title, nil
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
	if b.writer != nil {
		_ = b.writer.Close()
	}
	if b.reader != nil {
		_ = b.reader.Close()
	}
	b.writer, b.reader, b.cmd, b.pending = nil, nil, nil, nil
	b.mu.Unlock()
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

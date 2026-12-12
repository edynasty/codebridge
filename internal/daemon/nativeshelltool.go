package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	nativeShellMaxOutput      = 1 << 20
	nativeShellMinOutputBytes = 1024
	nativeShellMaxCommand     = 1 << 20
	nativeShellMaxTimeout     = 24 * time.Hour
)

// remoteShellMaxWallClock bounds remote MCP shell calls (bash, run_checks, and
// apply_edits inline verify) so child process groups are terminated cleanly and
// structured output returns before the observed 120s tunnel response deadline.
// Package-level var so unit tests can exercise it with a short duration.
var remoteShellMaxWallClock = 105 * time.Second

// remoteShellDefaultOutputBytes softly folds oversized remote MCP bash outputs
// (head+tail) unless the caller explicitly requests a larger max_output_bytes.
// Package-level var so unit tests can exercise it without huge fixtures.
var remoteShellDefaultOutputBytes = 32 * 1024

type nativeBashInput struct {
	Command        string  `json:"command"`
	Cwd            string  `json:"cwd"`
	Timeout        float64 `json:"timeout,omitempty"`
	MaxOutputBytes int     `json:"max_output_bytes,omitempty"`
	Async          bool    `json:"async,omitempty"`
}

type nativeBashOutput struct {
	Output          string  `json:"output"`
	Truncated       bool    `json:"truncated"`
	ExitCode        int     `json:"exit_code"`
	WallTimeSeconds float64 `json:"wall_time_seconds"`
	TimedOut        bool    `json:"timed_out"`
	Cancelled       bool    `json:"cancelled"`
	Cwd             string  `json:"cwd,omitempty"`
	Error           string  `json:"error,omitempty"`
	Status          string  `json:"status,omitempty"`
	JobID           string  `json:"job_id,omitempty"`
	Backgrounded    bool    `json:"backgrounded,omitempty"`
}

type tailBuffer struct {
	mu        sync.Mutex
	data      []byte
	truncated bool
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if len(p) >= nativeShellMaxOutput {
		b.data = append(b.data[:0], p[len(p)-nativeShellMaxOutput:]...)
		b.truncated = true
		return n, nil
	}
	if overflow := len(b.data) + len(p) - nativeShellMaxOutput; overflow > 0 {
		copy(b.data, b.data[overflow:])
		b.data = b.data[:len(b.data)-overflow]
		b.truncated = true
	}
	b.data = append(b.data, p...)
	return n, nil
}

func (b *tailBuffer) snapshot() (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data := append([]byte(nil), b.data...)
	for len(data) > 0 && !utf8.Valid(data) {
		data = data[1:]
	}
	return strings.ToValidUTF8(string(data), "�"), b.truncated
}

func nativeBashResult(out nativeBashOutput) *mcp.CallToolResult {
	data, err := json.Marshal(out)
	if err != nil {
		data = []byte(`{"output":"","truncated":false,"exit_code":-1,"wall_time_seconds":0,"timed_out":false,"cancelled":false,"error":"output_encoding_failed"}`)
		out.Error = "output_encoding_failed"
	}
	isErr := out.Error != "" || (!out.Backgrounded && out.ExitCode != 0)
	return &mcp.CallToolResult{IsError: isErr, StructuredContent: json.RawMessage(data), Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
}

func nativeShellEnvironment(shell, home, temp string, sandboxed, allowNetwork bool) []string {
	pathEnv := "/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	if !sandboxed {
		pathEnv = buildLegacyNativeShellPATH(home)
	}
	values := map[string]string{
		"HOME": home, "USER": os.Getenv("USER"), "LOGNAME": os.Getenv("LOGNAME"),
		"SHELL": shell, "PATH": pathEnv,
		"TERM": "dumb", "PAGER": "cat", "GIT_PAGER": "cat", "CI": "1", "TMPDIR": temp,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
	}
	for _, key := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		if value := os.Getenv(key); value != "" {
			values[key] = value
		}
	}
	if !sandboxed || allowNetwork {
		for _, key := range []string{
			"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
			"http_proxy", "https_proxy", "all_proxy", "no_proxy",
		} {
			if value := os.Getenv(key); value != "" {
				values[key] = value
			}
		}
	}
	out := make([]string, 0, len(values))
	for key, value := range values {
		if value != "" {
			out = append(out, key+"="+value)
		}
	}
	return out
}

func buildLegacyNativeShellPATH(home string) string {
	var entries []string
	seen := make(map[string]bool)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			return
		}
		seen[dir] = true
		entries = append(entries, dir)
	}
	addIfDir := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			return
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			seen[dir] = true
			entries = append(entries, dir)
		}
	}

	// Core Homebrew & system directories first for predictable lookup latency.
	for _, dir := range []string{
		"/opt/homebrew/bin",
		"/opt/homebrew/sbin",
		"/usr/local/bin",
		"/usr/local/go/bin",
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	} {
		add(dir)
	}

	// Common user & language toolchain directories (without paying login shell startup).
	if strings.TrimSpace(home) != "" {
		for _, dir := range []string{
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, "Library", "pnpm"),
		} {
			addIfDir(dir)
		}
	}
	for _, dir := range []string{
		"/opt/miniconda3/bin",
		"/Library/Frameworks/Python.framework/Versions/Current/bin",
		"/Library/Frameworks/Python.framework/Versions/3.13/bin",
		"/Library/Frameworks/Python.framework/Versions/3.12/bin",
		"/Library/Frameworks/Python.framework/Versions/3.11/bin",
	} {
		addIfDir(dir)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		add(dir)
	}
	return strings.Join(entries, string(os.PathListSeparator))
}

func nativeBashExecutable() string {
	if info, err := os.Stat("/bin/bash"); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return "/bin/bash"
	}
	return "/bin/sh"
}

func nativeShellTimeout(seconds float64) (time.Duration, error) {
	if seconds == 0 {
		return 0, nil
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0, errors.New("timeout_must_be_positive_seconds")
	}
	d := time.Duration(seconds * float64(time.Second))
	if d <= 0 || d > nativeShellMaxTimeout {
		return 0, errors.New("timeout_exceeds_24_hours")
	}
	return d, nil
}

func canonicalShellCwd(cwd string) (string, error) {
	if !filepath.IsAbs(cwd) || len(cwd) > 4096 || strings.ContainsRune(cwd, 0) {
		return "", errors.New("absolute_cwd_required")
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(cwd))
	if err != nil {
		return "", errors.New("cwd_unavailable")
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", errors.New("cwd_not_directory")
	}
	return real, nil
}

func terminateNativeProcessGroup(cmd *exec.Cmd, done <-chan error) error {
	if cmd.Process == nil {
		return <-done
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case err := <-done:
		return err
	case <-time.After(750 * time.Millisecond):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return <-done
	}
}

func cleanupNativeProcessGroup(group int) {
	if group <= 0 || errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
		return
	}
	_ = syscall.Kill(-group, syscall.SIGTERM)
	deadline := time.Now().Add(750 * time.Millisecond)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = syscall.Kill(-group, syscall.SIGKILL)
}

func nativeShellPathAllowed(path string, roots []string) bool {
	path = filepath.Clean(path)
	for _, root := range roots {
		root = filepath.Clean(root)
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func nativeShellSandboxProfile(roots []string, scratch string, allowNetwork bool) string {
	var profile strings.Builder
	profile.WriteString("(version 1)\n(deny default)\n")
	profile.WriteString("(allow process*)\n")
	profile.WriteString("(allow sysctl-read)\n")
	profile.WriteString("(allow mach-lookup (global-name \"com.apple.cfprefsd.agent\") (global-name \"com.apple.system.logger\"))\n")
	profile.WriteString("(allow file-read-metadata)\n")
	profile.WriteString("(allow file-read* (literal \"/\"))\n")
	for _, path := range []string{"/System", "/usr", "/bin", "/sbin", "/Library/Developer", "/opt/homebrew", "/usr/local", "/private/etc", "/private/var/db/timezone", "/dev/null", "/dev/urandom"} {
		profile.WriteString(fmt.Sprintf("(allow file-read* (subpath %s))\n", strconv.Quote(path)))
	}
	for _, root := range append(append([]string(nil), roots...), scratch) {
		quoted := strconv.Quote(root)
		profile.WriteString(fmt.Sprintf("(allow file-read* file-write* (subpath %s))\n", quoted))
	}
	if allowNetwork {
		profile.WriteString("(allow network*)\n")
	}
	return profile.String()
}

type runningNativeBash struct {
	cmd     *exec.Cmd
	capture *tailBuffer
	cwd     string
	scratch string
	started time.Time
	timeout time.Duration
	done    chan error
}

func startNativeBash(command, cwd string, timeout time.Duration, grant *NativeShellGrant) (*runningNativeBash, *nativeBashOutput) {
	fail := func(reason string) (*runningNativeBash, *nativeBashOutput) {
		out := nativeBashOutput{ExitCode: -1, Cwd: cwd, Error: reason}
		return nil, &out
	}
	shell := nativeBashExecutable()
	home, temp := os.Getenv("HOME"), os.Getenv("TMPDIR")
	sandboxed := grant != nil && grant.Scope == "project"
	var scratch string
	var cmd *exec.Cmd
	if sandboxed {
		if !nativeShellPathAllowed(cwd, grant.Roots) {
			return fail("native_shell_scope_denied")
		}
		var err error
		scratch, err = os.MkdirTemp("", "codebridge-shell-")
		if err != nil {
			return fail("sandbox_setup_failed")
		}
		home, temp = filepath.Join(scratch, "home"), filepath.Join(scratch, "tmp")
		if os.MkdirAll(home, 0o700) != nil || os.MkdirAll(temp, 0o700) != nil {
			_ = os.RemoveAll(scratch)
			return fail("sandbox_setup_failed")
		}
		// A fixed non-interactive bash avoids user startup files and zsh's
		// sysctl-write requirement while preserving the bash tool contract.
		shell = "/bin/bash"
		profile := nativeShellSandboxProfile(grant.Roots, scratch, grant.AllowNetwork)
		cmd = exec.Command("/usr/bin/sandbox-exec", "-p", profile, shell, "--noprofile", "--norc")
	} else if filepath.Base(shell) == "bash" {
		// Non-interactive, non-login bash avoids login rc/compinit startup cost
		// (~340ms+ under zsh -l) and POSIX/bash syntax surprises under zsh.
		cmd = exec.Command(shell, "--noprofile", "--norc")
	} else {
		cmd = exec.Command(shell)
	}
	cmd.Dir = cwd
	allowNetwork := !sandboxed || (grant != nil && grant.AllowNetwork)
	cmd.Env = nativeShellEnvironment(shell, home, temp, sandboxed, allowNetwork)
	cmd.Stdin = strings.NewReader(command + "\n")
	capture := &tailBuffer{}
	cmd.Stdout, cmd.Stderr = capture, capture
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	started := time.Now()
	if err := cmd.Start(); err != nil {
		if scratch != "" {
			_ = os.RemoveAll(scratch)
		}
		return fail("shell_start_failed")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return &runningNativeBash{
		cmd:     cmd,
		capture: capture,
		cwd:     cwd,
		scratch: scratch,
		started: started,
		timeout: timeout,
		done:    done,
	}, nil
}

func (h *runningNativeBash) previewSnapshot() (string, bool) {
	if h == nil || h.capture == nil {
		return "", false
	}
	return h.capture.snapshot()
}

func (h *runningNativeBash) wait(ctx context.Context) nativeBashOutput {
	if h.scratch != "" {
		defer os.RemoveAll(h.scratch)
	}
	out := nativeBashOutput{ExitCode: -1, Cwd: h.cwd}
	var timer <-chan time.Time
	var timeoutTimer *time.Timer
	if h.timeout > 0 {
		timeoutTimer = time.NewTimer(h.timeout)
		timer = timeoutTimer.C
		defer timeoutTimer.Stop()
	}
	var waitErr error
	select {
	case waitErr = <-h.done:
	case <-ctx.Done():
		out.Cancelled = true
		out.Error = "command_cancelled"
		waitErr = terminateNativeProcessGroup(h.cmd, h.done)
	case <-timer:
		out.TimedOut = true
		out.Error = "command_timed_out"
		waitErr = terminateNativeProcessGroup(h.cmd, h.done)
	}
	cleanupNativeProcessGroup(h.cmd.Process.Pid)
	out.WallTimeSeconds = time.Since(h.started).Seconds()
	out.Output, out.Truncated = h.capture.snapshot()
	if h.cmd.ProcessState != nil {
		out.ExitCode = h.cmd.ProcessState.ExitCode()
		if out.ExitCode < 0 {
			if status, ok := h.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
				out.ExitCode = 128 + int(status.Signal())
			}
		}
	}
	if waitErr != nil && out.Error == "" {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			out.Error = "command_exited_nonzero"
		} else {
			out.Error = "shell_wait_failed"
		}
	}
	return out
}

func runNativeBash(ctx context.Context, command, cwd string, timeout time.Duration, grant *NativeShellGrant) nativeBashOutput {
	h, failOut := startNativeBash(command, cwd, timeout, grant)
	if failOut != nil {
		return *failOut
	}
	return h.wait(ctx)
}

func (d *Daemon) beginNativeShellCall(ctx context.Context, class CallerClass, cwd, command string) (uint64, context.Context, *NativeShellGrant, string) {
	id, runCtx, _, grant, _, reason := d.beginNativeShellCallWithParent(ctx, ctx, class, cwd, command)
	return id, runCtx, grant, reason
}

func (d *Daemon) beginNativeShellCallWithParent(auditCtx, runParentCtx context.Context, class CallerClass, cwd, command string) (uint64, context.Context, context.CancelFunc, *NativeShellGrant, uint64, string) {
	g := d.nativeShell
	principalID, _, principalErr := d.nativeFilePrincipal(class)
	g.mu.Lock()
	defer g.mu.Unlock()
	ev := NativeShellAudit{Operation: "bash", Phase: "request", CallerClass: class, PrincipalID: principalID, Generation: g.generation, Cwd: cwd, CommandSHA256: nativeShellCommandDigest(command)}
	if err := g.record(auditCtx, ev); err != nil {
		return 0, nil, nil, nil, 0, "audit_unavailable"
	}
	deny := func(reason string) (uint64, context.Context, context.CancelFunc, *NativeShellGrant, uint64, string) {
		ev.Phase = "denied"
		_ = g.record(context.WithoutCancel(auditCtx), ev)
		return 0, nil, nil, nil, 0, reason
	}
	if g.closed || g.revoking || g.trust == nil || principalErr != nil || !nativeFileClass(class) {
		return deny("native_shell_trusted_principal_required")
	}
	grant, err := g.trust.LiveNativeShellGrant(class, principalID)
	if err != nil {
		return 0, nil, nil, nil, 0, "trust_store_unavailable"
	}
	if grant == nil {
		return deny("native_shell_grant_required")
	}
	g.next++
	id := g.next
	runCtx, cancel := context.WithCancel(runParentCtx)
	g.active[id] = cancel
	return id, runCtx, cancel, grant, g.generation, ""
}

func (d *Daemon) executeNativeBash(ctx context.Context, class CallerClass, in nativeBashInput) nativeBashOutput {
	failure := func(reason string) nativeBashOutput {
		return nativeBashOutput{ExitCode: -1, Error: reason}
	}
	if len(in.Command) == 0 || len(in.Command) > nativeShellMaxCommand || strings.ContainsRune(in.Command, 0) {
		return failure("invalid_command")
	}
	if !filepath.IsAbs(in.Cwd) || len(in.Cwd) > 4096 || strings.ContainsRune(in.Cwd, 0) {
		return failure("absolute_cwd_required")
	}
	timeout, err := nativeShellTimeout(in.Timeout)
	if err != nil {
		return failure(err.Error())
	}
	remoteCapApplied := false
	remoteCap := remoteShellMaxWallClock
	if class == CallerRemoteAI && remoteCap > 0 && (timeout == 0 || timeout > remoteCap) {
		timeout = remoteCap
		remoteCapApplied = true
	}
	id, runCtx, grant, reason := d.beginNativeShellCall(ctx, class, in.Cwd, in.Command)
	if reason != "" {
		return failure(reason)
	}
	defer d.nativeShell.finish(id)
	cwd, err := canonicalShellCwd(in.Cwd)
	if err != nil {
		ev := NativeShellAudit{Operation: "bash", Phase: "failed", CallerClass: class, PrincipalID: grant.PrincipalID, GrantID: grant.ID,
			Generation: d.nativeShell.generationValue(), Cwd: in.Cwd, CommandSHA256: nativeShellCommandDigest(in.Command), ExitCode: -1}
		if auditErr := d.nativeShell.record(context.WithoutCancel(ctx), ev); auditErr != nil {
			return failure("audit_unavailable")
		}
		return failure(err.Error())
	}
	out := runNativeBash(runCtx, in.Command, cwd, timeout, grant)
	if remoteCapApplied && out.TimedOut {
		note := fmt.Sprintf("[codebridge: terminated at remote wall-clock limit (%s) to stay within tunnel deadline; split long commands into narrower steps]", remoteCap.Round(time.Millisecond))
		if strings.TrimSpace(out.Output) != "" {
			out.Output = strings.TrimRight(out.Output, "\n") + "\n" + note
		} else {
			out.Output = note
		}
	}
	if d.redactor != nil {
		out.Output = d.redactor.redact(out.Output)
	}
	phase := "completed"
	if out.Error != "" {
		phase = "failed"
	}
	ev := NativeShellAudit{Operation: "bash", Phase: phase, CallerClass: class, PrincipalID: grant.PrincipalID, GrantID: grant.ID,
		Generation: d.nativeShell.generationValue(), Cwd: cwd, CommandSHA256: nativeShellCommandDigest(in.Command), ExitCode: out.ExitCode, TimedOut: out.TimedOut, Cancelled: out.Cancelled}
	if err := d.nativeShell.record(context.WithoutCancel(ctx), ev); err != nil {
		out.Error = "execution_completed_audit_failed"
	}
	return out
}

func (d *Daemon) callNativeBash(ctx context.Context, class CallerClass, in nativeBashInput) *mcp.CallToolResult {
	if in.MaxOutputBytes < 0 {
		return nativeBashResult(nativeBashOutput{ExitCode: -1, Error: "invalid_max_output_bytes"})
	}
	out := d.executeNativeBashMaybeAsync(ctx, class, in)
	if !out.Backgrounded {
		budget := d.resolveNativeShellOutputBudget(class, in.MaxOutputBytes)
		if budget > 0 && len(out.Output) > budget {
			if folded, wasFolded := foldCompactOutput(out.Output, budget); wasFolded {
				out.Output = folded
				out.Truncated = true
			}
		}
	}
	return nativeBashResult(out)
}

func (d *Daemon) resolveNativeShellOutputBudget(class CallerClass, requested int) int {
	if requested > 0 {
		if requested < nativeShellMinOutputBytes {
			return nativeShellMinOutputBytes
		}
		if requested > nativeShellMaxOutput {
			return nativeShellMaxOutput
		}
		return requested
	}
	if class == CallerRemoteAI && remoteShellDefaultOutputBytes > 0 {
		return remoteShellDefaultOutputBytes
	}
	return 0
}

const toolDescBash = `Fallback for necessary non-interactive macOS host commands not covered by native tools.

Do not use for supported file inspection, search, read-only Git, or edits. Prefer run_checks for independent build/test batches.

On remote MCP calls, commands that run past 30s automatically promote to a managed background job (bg_N) before the ~60s tunnel deadline so long builds or tests can finish safely; pass async=true to start in the background immediately. Use shell_wait to await completion, inspect live output, or cancel background jobs.

Requires live Shell Access and an absolute existing cwd. Legacy full-user grants retain their explicit broad scope; trusted unattended grants run under a macOS sandbox limited to configured Project roots, isolated HOME/TMP, and an explicit network bit. Cancellation, timeout, disconnect (before backgrounding), shutdown, and revocation terminate the process group; macOS TCC is never bypassed and output is secret-redacted.`

func (d *Daemon) registerNativeShellTool(s *mcp.Server, class CallerClass) {
	if d.nativeShell == nil || d.nativeShell.audit == nil || d.nativeShell.trust == nil {
		return
	}
	tool := &mcp.Tool{Name: "bash", Description: toolDescBash, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(true), OpenWorldHint: new(true)}}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in nativeBashInput) (*mcp.CallToolResult, any, error) {
		return d.callNativeBash(ctx, class, in), nil, nil
	})
	d.registerNativeShellWaitTool(s, class)
}

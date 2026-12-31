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
	ProjectID      string  `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and defaults working directory to the project root."`
	Command        string  `json:"command"`
	Cwd            string  `json:"cwd,omitempty" jsonschema:"Working directory: optional relative subdirectory or absolute path inside project_id (defaults to project root), or an absolute existing directory when project_id is omitted."`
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

func nativeShellPathAllowed(path string, roots []string) bool {
	path = filepath.Clean(path)
	for _, root := range roots {
		root = filepath.Clean(root)
		if pathWithinRoot(path, root) {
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
	cmd       *exec.Cmd
	capture   *tailBuffer
	cwd       string
	scratch   string
	started   time.Time
	timeout   time.Duration
	done      chan error
	jobHandle uintptr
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
		waitErr = terminateNativeProcessGroup(h)
	case <-timer:
		out.TimedOut = true
		out.Error = "command_timed_out"
		waitErr = terminateNativeProcessGroup(h)
	}
	cleanupNativeProcessGroup(h)
	out.WallTimeSeconds = time.Since(h.started).Seconds()
	out.Output, out.Truncated = h.capture.snapshot()
	if h.cmd.ProcessState != nil {
		out.ExitCode = extractNativeExitCode(h.cmd.ProcessState)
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
	principalID, _, principalErr := d.resolvePrincipal(auditCtx, class)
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
	grant, err := g.effectiveLiveGrant(class, principalID)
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
	auditCwd, argErr := validateShellProjectArgs(in.ProjectID, in.Cwd)
	if argErr != "" {
		return failure(argErr)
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
	id, runCtx, grant, reason := d.beginNativeShellCall(ctx, class, auditCwd, in.Command)
	if reason != "" {
		return failure(reason)
	}
	defer d.nativeShell.finish(id)
	base, resolveErr := d.resolveShellProjectBase(grant, in.ProjectID, in.Cwd)
	if resolveErr != "" {
		ev := NativeShellAudit{Operation: "bash", Phase: "failed", CallerClass: class, PrincipalID: grant.PrincipalID, GrantID: grant.ID,
			Generation: d.nativeShell.generationValue(), Cwd: auditCwd, CommandSHA256: nativeShellCommandDigest(in.Command), ExitCode: -1}
		if auditErr := d.nativeShell.record(context.WithoutCancel(ctx), ev); auditErr != nil {
			return failure("audit_unavailable")
		}
		return failure(resolveErr)
	}
	cwd := base.cwd
	out := runNativeBash(runCtx, in.Command, cwd, timeout, grant)
	if remoteCapApplied && out.TimedOut {
		note := fmt.Sprintf("[codebridge: terminated at remote wall-clock limit (%s) to stay within tunnel deadline; split long commands into narrower steps]", remoteCap.Round(time.Millisecond))
		if strings.TrimSpace(out.Output) != "" {
			out.Output = strings.TrimRight(out.Output, "\n") + "\n" + note
		} else {
			out.Output = note
		}
	}
	if base.projectScoped {
		if out.Cwd != "" {
			out.Cwd = base.displayPath(out.Cwd)
		}
		out.Output = base.sanitizeText(out.Output)
	}
	if d.redactor != nil {
		out.Output = d.redactor.redact(out.Output)
		out.Cwd = d.redactor.redact(out.Cwd)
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

type unifiedBashInput struct {
	ProjectID      string         `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and defaults working directory to the project root."`
	Cwd            string         `json:"cwd,omitempty" jsonschema:"Working directory: optional relative subdirectory or absolute path inside project_id (defaults to project root), or an absolute existing directory when project_id is omitted."`
	Command        string         `json:"command,omitempty" jsonschema:"Single-command mode: non-interactive shell command. Mutually exclusive with commands."`
	Timeout        float64        `json:"timeout,omitempty" jsonschema:"Single-command mode: optional timeout in seconds."`
	MaxOutputBytes int            `json:"max_output_bytes,omitempty" jsonschema:"Single-command mode: optional output byte cap."`
	Async          bool           `json:"async,omitempty" jsonschema:"Single-command mode: start immediately as a managed background job (bg_N) and return job_id."`
	Commands       []runCheckSpec `json:"commands,omitempty" jsonschema:"Batch mode: 1..12 independent non-interactive build/lint/test commands to run concurrently with compact pass summaries and folded failure logs. Mutually exclusive with command."`
	Concurrency    int            `json:"concurrency,omitempty" jsonschema:"Batch mode: max concurrent commands (default 4, max 8)."`
	FailFast       bool           `json:"fail_fast,omitempty" jsonschema:"Batch mode: cancel remaining commands after the first failure."`
	OutputMode     string         `json:"output_mode,omitempty" jsonschema:"Batch mode: 'compact' (default) or 'full'."`
	MaxBytes       int            `json:"max_bytes,omitempty" jsonschema:"Batch mode: shared output byte budget (default 24576, max 65536)."`
}

func (d *Daemon) callUnifiedBash(ctx context.Context, class CallerClass, in unifiedBashInput) *mcp.CallToolResult {
	hasCmd := strings.TrimSpace(in.Command) != ""
	hasSingleOnly := in.Timeout != 0 || in.MaxOutputBytes != 0 || in.Async
	hasCommands := len(in.Commands) > 0
	hasBatchOnly := in.Concurrency != 0 || in.FailFast || strings.TrimSpace(in.OutputMode) != "" || in.MaxBytes != 0

	if hasCmd && (hasCommands || hasBatchOnly) {
		return fastErrorResult("invalid_input", "specify either 'command' or 'commands', not both")
	}
	if hasCommands && (hasCmd || hasSingleOnly) {
		return fastErrorResult("invalid_input", "single-command options (timeout/max_output_bytes/async) cannot be combined with 'commands'")
	}
	if !hasCmd && !hasCommands {
		return fastErrorResult("invalid_input", "specify either 'command' or 'commands'")
	}
	if hasCommands {
		return d.callRunChecks(ctx, class, runChecksInput{
			ProjectID:   in.ProjectID,
			Cwd:         in.Cwd,
			Commands:    in.Commands,
			Concurrency: in.Concurrency,
			FailFast:    in.FailFast,
			OutputMode:  in.OutputMode,
			MaxBytes:    in.MaxBytes,
		})
	}
	return d.callNativeBash(ctx, class, nativeBashInput{
		ProjectID:      in.ProjectID,
		Command:        in.Command,
		Cwd:            in.Cwd,
		Timeout:        in.Timeout,
		MaxOutputBytes: in.MaxOutputBytes,
		Async:          in.Async,
	})
}

const toolDescBash = `Run one non-interactive macOS host shell command or a concurrent batch of build, lint, and test commands.

Do not use for supported file inspection, search, read-only Git, or edits (use read, search, and edit).

Single-command mode: pass command. On remote MCP calls, commands that run past 30s automatically promote to a managed background job (bg_N) before the ~60s tunnel deadline so long builds or tests can finish safely; pass async=true to start in the background immediately. Use shell_wait to await completion, inspect live output, or cancel background jobs.

Batch mode: pass commands (1..12 independent commands, mutually exclusive with command) to run concurrently (default concurrency 4, max 8) with compact pass summaries and head+tail folded failure logs (output_mode 'compact' or 'full', optional fail_fast). Batch mode remains synchronous and subject to the tunnel deadline.

Requires live Shell Access. Pass project_id (from project_list) to target a registered project workspace (with optional relative or absolute cwd inside the project); also supports an absolute existing cwd. Legacy full-user grants retain their explicit broad scope; trusted unattended grants run under a macOS sandbox limited to configured Project roots, isolated HOME/TMP, and an explicit network bit. Cancellation, timeout, disconnect (before backgrounding), shutdown, and revocation terminate the process group; macOS TCC is never bypassed and output is secret-redacted.`

func (d *Daemon) registerNativeShellTool(s *mcp.Server, class CallerClass) {
	if d.nativeShell == nil || d.nativeShell.audit == nil || d.nativeShell.trust == nil {
		return
	}
	tool := &mcp.Tool{Name: "bash", Description: toolDescBash, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in unifiedBashInput) (*mcp.CallToolResult, any, error) {
		return d.callUnifiedBash(ctx, class, in), nil, nil
	})
	d.registerNativeShellWaitTool(s, class)
}

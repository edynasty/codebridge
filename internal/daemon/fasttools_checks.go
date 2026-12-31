package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type runCheckSpec struct {
	Name       string  `json:"name,omitempty"`
	Command    string  `json:"command"`
	Cwd        string  `json:"cwd,omitempty" jsonschema:"Optional working directory override (relative subdirectory inside project_id/cwd, or absolute directory path)."`
	TimeoutSec float64 `json:"timeout_sec,omitempty"`
}

type runChecksInput struct {
	ProjectID   string         `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and defaults working directory to the project root."`
	Cwd         string         `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute existing directory)."`
	Commands    []runCheckSpec `json:"commands" jsonschema:"1..12 non-interactive shell commands to run concurrently."`
	Concurrency int            `json:"concurrency,omitempty"`
	FailFast    bool           `json:"fail_fast,omitempty"`
	OutputMode  string         `json:"output_mode,omitempty"` // "compact" (default) | "full"
	MaxBytes    int            `json:"max_bytes,omitempty"`
}

type runCheckResult struct {
	Index           int     `json:"index"`
	Name            string  `json:"name"`
	Command         string  `json:"command"`
	Cwd             string  `json:"cwd"`
	Passed          bool    `json:"passed"`
	ExitCode        int     `json:"exit_code"`
	WallTimeSeconds float64 `json:"wall_time_seconds"`
	TimedOut        bool    `json:"timed_out,omitempty"`
	Cancelled       bool    `json:"cancelled,omitempty"`
	Output          string  `json:"output,omitempty"`
	Truncated       bool    `json:"truncated,omitempty"`
	Error           string  `json:"error,omitempty"`
}

type runChecksOutput struct {
	OutputMode string           `json:"output_mode"`
	Passed     int              `json:"passed"`
	Failed     int              `json:"failed"`
	Results    []runCheckResult `json:"results"`
	Truncated  bool             `json:"truncated"`
}

func (d *Daemon) callRunChecks(ctx context.Context, class CallerClass, in runChecksInput) *mcp.CallToolResult {
	if len(in.Commands) == 0 || len(in.Commands) > fastMaxCheckCommands {
		return fastErrorResult("invalid_input", fmt.Sprintf("commands must contain 1..%d entries", fastMaxCheckCommands))
	}
	mode := strings.ToLower(strings.TrimSpace(in.OutputMode))
	if mode == "" {
		mode = "compact"
	}
	if mode != "compact" && mode != "full" {
		return fastErrorResult("invalid_input", "output_mode must be 'compact' or 'full'")
	}
	conc := in.Concurrency
	if conc <= 0 {
		conc = 4
	}
	if conc > 8 {
		conc = 8
	}
	if conc > len(in.Commands) {
		conc = len(in.Commands)
	}
	budget := clampFastBudget(in.MaxBytes, fastDefaultChecksMaxBytes)

	// Validate each command's cwd syntax early (without probing project registry or filesystem before Shell Access).
	projectID := strings.TrimSpace(in.ProjectID)
	topCwd := strings.TrimSpace(in.Cwd)
	if projectID != "" {
		if _, reason := validateShellProjectArgs(projectID, topCwd); reason != "" {
			return fastErrorResult("invalid_input", reason)
		}
	}
	resolvedCwds := make([]string, len(in.Commands))
	displayCwds := make([]string, len(in.Commands))
	for i, spec := range in.Commands {
		if strings.TrimSpace(spec.Command) == "" {
			return fastErrorResult("invalid_input", fmt.Sprintf("command %d must not be empty", i+1))
		}
		rawCwd := strings.TrimSpace(spec.Cwd)
		if projectID != "" {
			var cmdCwd string
			if rawCwd != "" && filepath.IsAbs(rawCwd) {
				cmdCwd = filepath.Clean(rawCwd)
			} else if rawCwd != "" {
				if topCwd != "" {
					cmdCwd = filepath.Clean(filepath.Join(topCwd, rawCwd))
				} else {
					cmdCwd = filepath.Clean(rawCwd)
				}
			} else {
				cmdCwd = topCwd
			}
			if cmdCwd != "" {
				if _, reason := validateShellProjectArgs(projectID, cmdCwd); reason != "" {
					return fastErrorResult("invalid_input", fmt.Sprintf("command %d invalid cwd: %s", i+1, reason))
				}
				displayCwds[i] = cmdCwd
			} else {
				displayCwds[i] = "."
			}
			resolvedCwds[i] = cmdCwd
			continue
		}
		if rawCwd == "" {
			rawCwd = topCwd
		}
		cwd, err := resolveFastPath(topCwd, rawCwd)
		if err != nil {
			return fastErrorResult("invalid_input", fmt.Sprintf("command %d requires an absolute cwd: %s", i+1, err.Error()))
		}
		resolvedCwds[i] = cwd
		displayCwds[i] = cwd
	}

	var batchCtx context.Context
	var cancelBatch context.CancelFunc
	var remoteDeadline time.Time
	remoteBudget := remoteShellMaxWallClock
	if class == CallerRemoteAI && remoteBudget > 0 {
		remoteDeadline = time.Now().Add(remoteBudget)
		batchCtx, cancelBatch = context.WithDeadline(ctx, remoteDeadline)
	} else {
		batchCtx, cancelBatch = context.WithCancel(ctx)
	}
	defer cancelBatch()

	results := make([]runCheckResult, len(in.Commands))
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup

	for i, spec := range in.Commands {
		wg.Add(1)
		go func(idx int, sp runCheckSpec, cwd, shownCwd string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-batchCtx.Done():
				isRemoteDeadline := !remoteDeadline.IsZero() && errors.Is(batchCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil
				errCode := "command_cancelled"
				if isRemoteDeadline {
					errCode = "remote_deadline_exceeded"
				}
				results[idx] = runCheckResult{
					Index:     idx + 1,
					Name:      checkDisplayName(sp, idx),
					Command:   d.redactFast(sp.Command),
					Cwd:       d.redactFast(shownCwd),
					Passed:    false,
					ExitCode:  -1,
					TimedOut:  isRemoteDeadline,
					Cancelled: !isRemoteDeadline,
					Error:     errCode,
				}
				return
			}

			timeout := sp.TimeoutSec
			if timeout <= 0 {
				timeout = 120
			}
			clampedByRemoteDeadline := false
			if !remoteDeadline.IsZero() {
				rem := time.Until(remoteDeadline)
				if rem < time.Millisecond {
					results[idx] = runCheckResult{
						Index:    idx + 1,
						Name:     checkDisplayName(sp, idx),
						Command:  d.redactFast(sp.Command),
						Cwd:      d.redactFast(shownCwd),
						Passed:   false,
						ExitCode: -1,
						TimedOut: true,
						Error:    "remote_deadline_exceeded",
					}
					return
				}
				if timeout > rem.Seconds() {
					timeout = rem.Seconds()
					clampedByRemoteDeadline = true
				}
			}
			bashOut := d.executeNativeBash(batchCtx, class, nativeBashInput{
				ProjectID: projectID,
				Command:   sp.Command,
				Cwd:       cwd,
				Timeout:   timeout,
			})
			if !remoteDeadline.IsZero() && ctx.Err() == nil && ((errors.Is(batchCtx.Err(), context.DeadlineExceeded) && (bashOut.Cancelled || bashOut.TimedOut)) || (clampedByRemoteDeadline && bashOut.TimedOut)) {
				bashOut.TimedOut = true
				bashOut.Cancelled = false
				bashOut.Error = "remote_deadline_exceeded"
			}
			passed := bashOut.Error == "" && bashOut.ExitCode == 0
			if !passed && in.FailFast {
				cancelBatch()
			}
			results[idx] = runCheckResult{
				Index:           idx + 1,
				Name:            checkDisplayName(sp, idx),
				Command:         d.redactFast(sp.Command),
				Cwd:             d.redactFast(firstNonEmpty(bashOut.Cwd, shownCwd)),
				Passed:          passed,
				ExitCode:        bashOut.ExitCode,
				WallTimeSeconds: bashOut.WallTimeSeconds,
				TimedOut:        bashOut.TimedOut,
				Cancelled:       bashOut.Cancelled,
				Output:          bashOut.Output,
				Truncated:       bashOut.Truncated,
				Error:           bashOut.Error,
			}
		}(i, spec, resolvedCwds[i], displayCwds[i])
	}
	wg.Wait()

	passedCount := 0
	failedCount := 0
	for _, r := range results {
		if r.Passed {
			passedCount++
		} else {
			failedCount++
		}
	}

	// Budget formatting: prioritize failed checks in compact mode.
	var textOut strings.Builder
	fmt.Fprintf(&textOut, "Checks: %d passed, %d failed (%d total)\n\n", passedCount, failedCount, len(results))

	perFailBudget := budget
	if failedCount > 0 {
		perFailBudget = (budget - 512) / failedCount
		if perFailBudget < 1024 {
			perFailBudget = 1024
		}
	}
	perFullBudget := (budget - 512) / len(results)
	if perFullBudget < 512 {
		perFullBudget = 512
	}

	anyTrunc := false
	for i := range results {
		r := &results[i]
		trimmedOut := strings.TrimSpace(r.Output)
		if mode == "compact" && r.Passed {
			// 1-line compact pass summary.
			tailHint := lastNonEmptyLine(trimmedOut, 140)
			r.Output = tailHint
			if tailHint != "" {
				fmt.Fprintf(&textOut, "[PASS] %s (%.2fs) — %s\n", r.Name, r.WallTimeSeconds, tailHint)
			} else {
				fmt.Fprintf(&textOut, "[PASS] %s (%.2fs)\n", r.Name, r.WallTimeSeconds)
			}
			continue
		}

		capBytes := perFailBudget
		if mode == "full" {
			capBytes = perFullBudget
		}
		folded, wasFolded := foldCompactOutput(trimmedOut, capBytes)
		r.Output = folded
		if wasFolded {
			r.Truncated = true
			anyTrunc = true
		}

		statusTag := "PASS"
		if !r.Passed {
			if r.TimedOut {
				statusTag = "TIMEOUT"
			} else if r.Cancelled {
				statusTag = "CANCELLED"
			} else {
				statusTag = fmt.Sprintf("FAIL exit=%d", r.ExitCode)
			}
		}
		fmt.Fprintf(&textOut, "[%s] %s (%.2fs)\n", statusTag, r.Name, r.WallTimeSeconds)
		if r.Error != "" && r.Error != "command_exited_nonzero" {
			fmt.Fprintf(&textOut, "error: %s\n", r.Error)
		}
		if folded != "" {
			textOut.WriteString(folded)
			textOut.WriteString("\n")
		}
		textOut.WriteString("\n")
	}

	rendered, outerTrunc := truncateFastUTF8(strings.TrimSpace(textOut.String()), budget)
	if outerTrunc {
		rendered += "\n... [bash commands output capped at max_bytes]"
		anyTrunc = true
	}

	out := runChecksOutput{
		OutputMode: mode,
		Passed:     passedCount,
		Failed:     failedCount,
		Results:    results,
		Truncated:  anyTrunc,
	}
	return fastToolResult(rendered, out, failedCount > 0)
}

func checkDisplayName(sp runCheckSpec, idx int) string {
	if n := strings.TrimSpace(sp.Name); n != "" {
		return n
	}
	return fmt.Sprintf("check-%d: %s", idx+1, compactOneLine(sp.Command, 48))
}

func lastNonEmptyLine(s string, maxChars int) string {
	lines := splitLinesPreserveEmpty(s)
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t != "" {
			return compactOneLine(t, maxChars)
		}
	}
	return ""
}

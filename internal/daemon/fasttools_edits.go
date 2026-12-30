package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type applyEditHunk struct {
	Target      string `json:"target,omitempty"`
	Replacement string `json:"replacement,omitempty"`
	OldText     string `json:"old_text,omitempty"`
	NewText     string `json:"new_text,omitempty"`
	StartLine   int    `json:"start_line,omitempty"`
	EndLine     int    `json:"end_line,omitempty"`
	ReplaceAll  bool   `json:"replace_all,omitempty"`
}

type applyFileEdit struct {
	Path      string          `json:"path"`
	Hunks     []applyEditHunk `json:"hunks,omitempty"`
	Create    *string         `json:"create,omitempty"`
	Overwrite bool            `json:"overwrite,omitempty"`
}

type applyEditsInput struct {
	ProjectID        string          `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative edit paths against the project root."`
	Cwd              string          `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Edits            []applyFileEdit `json:"edits" jsonschema:"1..30 file edit or creation entries using paths relative to project_id/cwd or absolute paths."`
	DryRun           bool            `json:"dry_run,omitempty"`
	BestEffort       bool            `json:"best_effort,omitempty"`
	Diff             bool            `json:"diff,omitempty"`
	Verify           string          `json:"verify,omitempty"`
	VerifyTimeoutSec float64         `json:"verify_timeout_sec,omitempty"`
}

type applyFileEditOutcome struct {
	Path         string `json:"path"`
	Action       string `json:"action"` // edited | created | skipped | failed
	HunksApplied int    `json:"hunks_applied,omitempty"`
	Digest       string `json:"digest,omitempty"`
	Diff         string `json:"diff,omitempty"`
	Error        string `json:"error,omitempty"`
}

type applyEditsVerifyOutcome struct {
	Command         string  `json:"command"`
	Cwd             string  `json:"cwd"`
	ExitCode        int     `json:"exit_code"`
	WallTimeSeconds float64 `json:"wall_time_seconds"`
	TimedOut        bool    `json:"timed_out,omitempty"`
	Output          string  `json:"output,omitempty"`
	Truncated       bool    `json:"truncated,omitempty"`
	Error           string  `json:"error,omitempty"`
}

type applyEditsOutput struct {
	DryRun  bool                     `json:"dry_run,omitempty"`
	Applied int                      `json:"applied"`
	Failed  int                      `json:"failed"`
	Files   []applyFileEditOutcome   `json:"files"`
	Verify  *applyEditsVerifyOutcome `json:"verify,omitempty"`
}

type plannedFileWrite struct {
	index        int
	resolvedPath string
	shownPath    string
	action       string // "write" or "edit"
	original     string
	origDigest   string
	existed      bool
	updated      string
	hunksApplied int
	diffText     string
}

func (d *Daemon) callApplyEdits(ctx context.Context, class CallerClass, in applyEditsInput) *mcp.CallToolResult {
	if len(in.Edits) == 0 || len(in.Edits) > fastMaxEditFiles {
		return fastErrorResult("invalid_input", fmt.Sprintf("edits must contain 1..%d file entries", fastMaxEditFiles))
	}

	targetLabel := fastBatchTargetLabel("apply_edits", fmt.Sprintf("%d files", len(in.Edits)), in.ProjectID, in.Cwd)

	var (
		outcomes     []applyFileEditOutcome
		appliedCount int
		failedCount  int
		verifyCwd    string
		resolvedBase fastProjectBase
		gateErrRes   *mcp.CallToolResult
	)

	gateRes := d.withNativeFileBatchGate(ctx, class, "apply_edits", targetLabel, func(grant *NativeFileGrant) (*mcp.CallToolResult, string, bool, bool) {
		base, baseErr := d.resolveFastProjectBase(grant, in.ProjectID, in.Cwd, []string{"edit", "write"})
		if baseErr != nil {
			return fastErrorResult(baseErr.category, baseErr.reason), "", false, true
		}
		resolvedBase = base

		editFiles := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
			return nativeFileGrantPermits(grant, "edit", canonicalPath) && base.containsCanonical(canonicalPath)
		})
		writeFiles := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
			return nativeFileGrantPermits(grant, "write", canonicalPath) && base.containsCanonical(canonicalPath)
		})

		outcomes = make([]applyFileEditOutcome, len(in.Edits))
		planned := make([]plannedFileWrite, 0, len(in.Edits))
		seenPaths := map[string]bool{}

		for i, fe := range in.Edits {
			resolved, err := base.resolvePath(fe.Path)
			if err != nil {
				errMsg := "invalid_input: " + err.Error()
				if errors.Is(err, errFastPathOutsideProject) {
					errMsg = err.Error()
				}
				outcomes[i] = applyFileEditOutcome{Path: d.redactFast(fe.Path), Action: "failed", Error: errMsg}
				failedCount++
				continue
			}
			shownPath := d.redactFast(base.displayPath(resolved))
			cleanKey := filepath.Clean(resolved)
			if seenPaths[cleanKey] {
				outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: "invalid_input: duplicate file path in single apply_edits call"}
				failedCount++
				continue
			}
			seenPaths[cleanKey] = true

			hasCreate := fe.Create != nil
			hasHunks := len(fe.Hunks) > 0
			if hasCreate == hasHunks {
				outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: "invalid_input: specify exactly one of 'hunks' or 'create' per file"}
				failedCount++
				continue
			}

			if hasCreate {
				if len(*fe.Create) > projectops.MaxFileBytes {
					outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: "invalid_input: create content exceeds maximum file size"}
					failedCount++
					continue
				}
				var orig, digest string
				existed := false
				if existing, dgst, err := nativePiReadAll(ctx, writeFiles, resolved); err == nil {
					if !fe.Overwrite {
						outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: "conflict: file already exists (set overwrite=true to replace)"}
						failedCount++
						continue
					}
					orig, digest, existed = existing, dgst, true
				} else if errors.Is(err, os.ErrNotExist) {
					// Validate authorization and ancestor path integrity during preflight
					// (missing parent dirs inside approved roots will be created on commit).
					if verr := writeFiles.ValidateCreateTarget(resolved); verr != nil {
						nfe := nativeFileFailure(verr)
						outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: nfe.Category + ": " + nfe.Reason}
						failedCount++
						continue
					}
				} else {
					nfe := nativeFileFailure(err)
					outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: nfe.Category + ": " + nfe.Reason}
					failedCount++
					continue
				}
				diffStr := ""
				if in.Diff {
					diffStr = d.redactFast(buildCompactLineDiff(shownPath, orig, *fe.Create, 2048))
				}
				planned = append(planned, plannedFileWrite{
					index:        i,
					resolvedPath: resolved,
					shownPath:    shownPath,
					action:       "write",
					original:     orig,
					origDigest:   digest,
					existed:      existed,
					updated:      *fe.Create,
					diffText:     diffStr,
				})
				continue
			}

			// Hunks edit on existing file.
			orig, digest, err := nativePiReadAll(ctx, editFiles, resolved)
			if err != nil {
				nfe := nativeFileFailure(err)
				outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: nfe.Category + ": " + nfe.Reason}
				failedCount++
				continue
			}
			updated, appliedHunks, err := applyHunksToContent(orig, fe.Hunks)
			if err != nil {
				outcomes[i] = applyFileEditOutcome{Path: shownPath, Action: "failed", Error: d.redactFast(err.Error())}
				failedCount++
				continue
			}
			diffStr := ""
			if in.Diff {
				diffStr = d.redactFast(buildCompactLineDiff(shownPath, orig, updated, 2048))
			}
			planned = append(planned, plannedFileWrite{
				index:        i,
				resolvedPath: resolved,
				shownPath:    shownPath,
				action:       "edit",
				original:     orig,
				origDigest:   digest,
				existed:      true,
				updated:      updated,
				hunksApplied: appliedHunks,
				diffText:     diffStr,
			})
		}

		// Atomic fail-closed preflight when !best_effort.
		if failedCount > 0 && !in.BestEffort {
			for _, p := range planned {
				outcomes[p.index] = applyFileEditOutcome{
					Path:   p.shownPath,
					Action: "skipped",
				}
			}
			out := applyEditsOutput{DryRun: in.DryRun, Applied: 0, Failed: failedCount, Files: outcomes}
			return fastToolResult(formatApplyEditsSummary(out), out, true), "", false, true
		}

		if in.DryRun {
			for _, p := range planned {
				act := "edited"
				if p.action == "write" && !p.existed {
					act = "created"
				}
				outcomes[p.index] = applyFileEditOutcome{
					Path:         p.shownPath,
					Action:       act,
					HunksApplied: p.hunksApplied,
					Diff:         p.diffText,
				}
				appliedCount++
			}
			out := applyEditsOutput{DryRun: true, Applied: appliedCount, Failed: failedCount, Files: outcomes}
			return fastToolResult(formatApplyEditsSummary(out), out, failedCount > 0), "", false, failedCount > 0
		}

		// Commit phase.
		type committedRecord struct {
			plan        plannedFileWrite
			digest      string
			createdDirs []string
		}
		committed := make([]committedRecord, 0, len(planned))
		lastDigest := ""

		for idx, p := range planned {
			scoped := editFiles
			if p.action == "write" {
				scoped = writeFiles
			}
			var createdDirs []string
			var err error
			if p.action == "write" && !p.existed {
				createdDirs, err = writeFiles.EnsureParentDir(ctx, p.resolvedPath)
			}
			var mut projectops.NativeMutation
			if err == nil {
				mut, err = scoped.Write(ctx, p.resolvedPath, p.updated, p.origDigest)
			}
			if err != nil {
				for k := len(createdDirs) - 1; k >= 0; k-- {
					_ = os.Remove(createdDirs[k])
				}
				nfe := nativeFileFailure(err)
				outcomes[p.index] = applyFileEditOutcome{
					Path:   p.shownPath,
					Action: "failed",
					Error:  nfe.Category + ": " + nfe.Reason,
				}
				failedCount++
				if !in.BestEffort {
					// Attempt best-effort rollback of already committed files.
					for j := len(committed) - 1; j >= 0; j-- {
						prev := committed[j]
						if prev.plan.existed {
							rb := editFiles
							if prev.plan.action == "write" {
								rb = writeFiles
							}
							_, _ = rb.Write(ctx, prev.plan.resolvedPath, prev.plan.original, prev.digest)
						} else {
							_ = os.Remove(prev.plan.resolvedPath)
							for k := len(prev.createdDirs) - 1; k >= 0; k-- {
								_ = os.Remove(prev.createdDirs[k])
							}
						}
						outcomes[prev.plan.index] = applyFileEditOutcome{
							Path:   prev.plan.shownPath,
							Action: "skipped",
							Error:  "rolled_back_due_to_atomic_failure",
						}
					}
					for _, rem := range planned[idx+1:] {
						outcomes[rem.index] = applyFileEditOutcome{
							Path:   rem.shownPath,
							Action: "skipped",
							Error:  "skipped_due_to_prior_commit_failure",
						}
					}
					appliedCount = 0
					out := applyEditsOutput{Applied: 0, Failed: failedCount, Files: outcomes}
					return fastToolResult(formatApplyEditsSummary(out), out, true), "", false, true
				}
				continue
			}
			committed = append(committed, committedRecord{plan: p, digest: mut.Digest, createdDirs: createdDirs})
			lastDigest = mut.Digest
			if verifyCwd == "" {
				verifyCwd = filepath.Dir(p.resolvedPath)
			}
			act := "edited"
			if mut.Created {
				act = "created"
			}
			outcomes[p.index] = applyFileEditOutcome{
				Path:         p.shownPath,
				Action:       act,
				HunksApplied: p.hunksApplied,
				Digest:       mut.Digest,
				Diff:         p.diffText,
			}
			appliedCount++
		}

		// Return nil sentinel to build final result (possibly with verify) after releasing file mutex.
		return nil, lastDigest, appliedCount > 0, failedCount > 0 && appliedCount == 0
	})

	if gateRes != nil {
		gateErrRes = gateRes
		return gateErrRes
	}

	out := applyEditsOutput{
		DryRun:  in.DryRun,
		Applied: appliedCount,
		Failed:  failedCount,
		Files:   outcomes,
	}

	// Run optional inline verify AFTER releasing d.nativeFiles.mu!
	verifyCmd := strings.TrimSpace(in.Verify)
	verifyFailed := false
	if verifyCmd != "" && !in.DryRun && appliedCount > 0 {
		timeout := in.VerifyTimeoutSec
		if timeout <= 0 {
			timeout = 120
		}
		verifyReq := nativeBashInput{
			Command: verifyCmd,
			Timeout: timeout,
		}
		if resolvedBase.projectScoped {
			verifyReq.ProjectID = in.ProjectID
			verifyReq.Cwd = strings.TrimSpace(in.Cwd)
		} else {
			cwd := strings.TrimSpace(in.Cwd)
			if cwd == "" {
				cwd = verifyCwd
			}
			verifyReq.Cwd = cwd
		}
		bashOut := d.executeNativeBash(ctx, class, verifyReq)
		folded, foldedTrunc := foldCompactOutput(bashOut.Output, 8192)
		out.Verify = &applyEditsVerifyOutcome{
			Command:         d.redactFast(verifyCmd),
			Cwd:             d.redactFast(bashOut.Cwd),
			ExitCode:        bashOut.ExitCode,
			WallTimeSeconds: bashOut.WallTimeSeconds,
			TimedOut:        bashOut.TimedOut,
			Output:          folded,
			Truncated:       bashOut.Truncated || foldedTrunc,
			Error:           bashOut.Error,
		}
		if bashOut.Error != "" || bashOut.ExitCode != 0 {
			verifyFailed = true
		}
	}

	isErr := failedCount > 0 || verifyFailed
	return fastToolResult(formatApplyEditsSummary(out), out, isErr)
}

func applyHunksToContent(content string, hunks []applyEditHunk) (string, int, error) {
	if len(hunks) == 0 || len(hunks) > 100 {
		return "", 0, errors.New("invalid_input: hunks must contain 1..100 items")
	}

	lineStarts := computeLineStartOffsets(content)
	totalLines := len(lineStarts)
	positions := make([]nativeEditPosition, 0, len(hunks))

	for idx, h := range hunks {
		target := h.Target
		replacement := h.Replacement
		if target == "" && h.OldText != "" {
			target = h.OldText
			replacement = h.NewText
		}
		if target == "" || len(target) > projectops.MaxFileBytes || len(replacement) > projectops.MaxFileBytes {
			return "", 0, fmt.Errorf("invalid_input: hunk %d has empty or oversized target/replacement", idx+1)
		}

		winStart := 0
		winEnd := len(content)
		if h.StartLine > 0 || h.EndLine > 0 {
			sl := h.StartLine
			if sl <= 0 {
				sl = 1
			}
			el := h.EndLine
			if el <= 0 || el > totalLines {
				el = totalLines
			}
			if sl > totalLines || el < sl {
				return "", 0, fmt.Errorf("invalid_input: hunk %d line range L%d-L%d out of bounds (file has %d lines)", idx+1, sl, el, totalLines)
			}
			winStart = lineStarts[sl-1]
			if el < totalLines {
				winEnd = lineStarts[el]
			}
		}

		window := content[winStart:winEnd]
		if h.ReplaceAll {
			searchFrom := 0
			matches := 0
			for searchFrom <= len(window) {
				rel := strings.Index(window[searchFrom:], target)
				if rel < 0 {
					break
				}
				absStart := winStart + searchFrom + rel
				positions = append(positions, nativeEditPosition{
					start: absStart,
					end:   absStart + len(target),
					text:  replacement,
				})
				matches++
				searchFrom += rel + len(target)
			}
			if matches == 0 {
				return "", 0, fmt.Errorf("conflict: hunk %d target not found", idx+1)
			}
			continue
		}

		first := strings.Index(window, target)
		if first < 0 {
			return "", 0, fmt.Errorf("conflict: hunk %d target not found", idx+1)
		}
		if strings.Contains(window[first+1:], target) {
			return "", 0, fmt.Errorf("conflict: hunk %d target matched multiple locations (pass start_line/end_line or more context, or set replace_all=true)", idx+1)
		}
		absStart := winStart + first
		positions = append(positions, nativeEditPosition{
			start: absStart,
			end:   absStart + len(target),
			text:  replacement,
		})
	}

	sort.Slice(positions, func(i, j int) bool { return positions[i].start < positions[j].start })
	for i := 1; i < len(positions); i++ {
		if positions[i].start < positions[i-1].end {
			return "", 0, errors.New("conflict: overlapping edit hunks")
		}
	}

	finalSize := len(content)
	for _, p := range positions {
		finalSize += len(p.text) - (p.end - p.start)
	}
	if finalSize < 0 || finalSize > projectops.MaxFileBytes {
		return "", 0, errors.New("invalid_input: resulting file size exceeds limit")
	}

	var b strings.Builder
	b.Grow(finalSize)
	cursor := 0
	for _, p := range positions {
		b.WriteString(content[cursor:p.start])
		b.WriteString(p.text)
		cursor = p.end
	}
	b.WriteString(content[cursor:])
	return b.String(), len(positions), nil
}

func computeLineStartOffsets(s string) []int {
	if s == "" {
		return []int{0}
	}
	starts := []int{0}
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && i+1 < len(s) {
			starts = append(starts, i+1)
		}
	}
	return starts
}

func buildCompactLineDiff(path, before, after string, maxBytes int) string {
	oldLines := splitLinesPreserveEmpty(before)
	newLines := splitLinesPreserveEmpty(after)
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if prefix == oldEnd && prefix == newEnd {
		return "(no changes)"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ %s\n@@ -%d,%d +%d,%d @@\n", path, path, prefix+1, oldEnd-prefix, prefix+1, newEnd-prefix)
	for i := prefix; i < oldEnd; i++ {
		b.WriteString("-" + oldLines[i] + "\n")
	}
	for i := prefix; i < newEnd; i++ {
		b.WriteString("+" + newLines[i] + "\n")
	}
	out, trunc := truncateFastUTF8(strings.TrimRight(b.String(), "\n"), maxBytes)
	if trunc {
		out += "\n... [diff truncated]"
	}
	return out
}

func formatApplyEditsSummary(out applyEditsOutput) string {
	var b strings.Builder
	prefix := "Applied"
	if out.DryRun {
		prefix = "Dry-run"
	}
	fmt.Fprintf(&b, "%s %d file(s)", prefix, out.Applied)
	if out.Failed > 0 {
		fmt.Fprintf(&b, ", %d failed", out.Failed)
	}
	b.WriteString(":\n")
	for _, f := range out.Files {
		switch f.Action {
		case "edited":
			fmt.Fprintf(&b, "- %s: edited (%d hunk(s))\n", f.Path, f.HunksApplied)
		case "created":
			fmt.Fprintf(&b, "- %s: created\n", f.Path)
		case "skipped":
			if f.Error != "" {
				fmt.Fprintf(&b, "- %s: skipped (%s)\n", f.Path, f.Error)
			} else {
				fmt.Fprintf(&b, "- %s: skipped (atomic preflight failed)\n", f.Path)
			}
		default:
			fmt.Fprintf(&b, "- %s: FAILED — %s\n", f.Path, f.Error)
		}
		if f.Diff != "" {
			b.WriteString(f.Diff)
			b.WriteString("\n")
		}
	}
	if out.Verify != nil {
		status := "PASS"
		if out.Verify.Error != "" || out.Verify.ExitCode != 0 {
			status = fmt.Sprintf("FAIL (exit %d)", out.Verify.ExitCode)
		}
		fmt.Fprintf(&b, "\n## Verify [%s] (%.2fs): %s\n", status, out.Verify.WallTimeSeconds, out.Verify.Command)
		if out.Verify.Error != "" && out.Verify.Error != "command_exited_nonzero" {
			fmt.Fprintf(&b, "error: %s\n", out.Verify.Error)
		}
		if strings.TrimSpace(out.Verify.Output) != "" {
			b.WriteString(strings.TrimSpace(out.Verify.Output))
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

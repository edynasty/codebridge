package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	fastDefaultReadMaxBytes    = 32 * 1024
	fastDefaultOutlineMaxBytes = 24 * 1024
	fastDefaultSearchMaxBytes  = 32 * 1024
	fastDefaultChecksMaxBytes  = 24 * 1024
	fastHardMaxBytes           = 64 * 1024
	fastMaxReadItems           = 40
	fastMaxOutlinePaths        = 40
	fastMaxSearchQueries       = 20
	fastMaxEditFiles           = 30
	fastMaxCheckCommands       = 12
	fastDefaultSliceLines      = 200
)

type fastToolError struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

type fastToolErrorEnvelope struct {
	Error *fastToolError `json:"error"`
}

func fastErrorResult(category, reason string) *mcp.CallToolResult {
	env := fastToolErrorEnvelope{Error: &fastToolError{Category: category, Reason: reason}}
	data, _ := json.Marshal(env)
	return &mcp.CallToolResult{
		IsError:           true,
		StructuredContent: json.RawMessage(data),
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
	}
}

func fastToolResult(text string, structured any, isError bool) *mcp.CallToolResult {
	var raw json.RawMessage
	if structured != nil {
		if b, err := json.Marshal(structured); err == nil {
			raw = json.RawMessage(b)
		}
	}
	if strings.TrimSpace(text) == "" && len(raw) > 0 {
		text = string(raw)
	}
	return &mcp.CallToolResult{
		IsError:           isError,
		StructuredContent: raw,
		Content:           []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

func clampFastBudget(requested, fallback int) int {
	if requested <= 0 {
		return fallback
	}
	if requested < 1024 {
		return 1024
	}
	if requested > fastHardMaxBytes {
		return fastHardMaxBytes
	}
	return requested
}

func resolveFastPath(cwd, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 || strings.ContainsRune(raw, 0) || !utf8.ValidString(raw) {
		return "", errors.New("invalid_path")
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw), nil
	}
	cwd = strings.TrimSpace(cwd)
	if cwd == "" || !filepath.IsAbs(cwd) || len(cwd) > 4096 || strings.ContainsRune(cwd, 0) {
		return "", errors.New("absolute_path_or_cwd_required")
	}
	joined := filepath.Clean(filepath.Join(cwd, raw))
	if len(joined) > 4096 {
		return "", errors.New("path_too_long")
	}
	return joined, nil
}

func (d *Daemon) redactFast(s string) string {
	if d.redactor == nil || s == "" {
		return s
	}
	return d.redactor.redact(s)
}

func truncateFastUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func foldCompactOutput(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	if maxBytes < 256 {
		out, _ := truncateFastUTF8(s, maxBytes)
		return out, true
	}
	headBudget := (maxBytes * 2) / 5
	tailBudget := maxBytes - headBudget - 64
	if tailBudget < 64 {
		tailBudget = 64
	}
	head, _ := truncateFastUTF8(s, headBudget)
	tailStart := len(s) - tailBudget
	if tailStart < len(head) {
		tailStart = len(head)
	}
	for tailStart < len(s) && !utf8.RuneStart(s[tailStart]) {
		tailStart++
	}
	tail := s[tailStart:]
	omittedBytes := len(s) - len(head) - len(tail)
	omittedLines := strings.Count(s[len(head):tailStart], "\n")
	marker := fmt.Sprintf("\n... [truncated %d lines / %d bytes] ...\n", omittedLines, omittedBytes)
	return head + marker + tail, true
}

func isFastNoiseDir(name string) bool {
	switch name {
	case ".git", "node_modules", ".next", ".nuxt", ".svelte-kit", ".turbo", ".cache", ".venv", "venv", "__pycache__", "dist", "build", "target", ".build", ".swiftpm", "DerivedData", "vendor", ".gradle", ".idea":
		return true
	default:
		return false
	}
}

func isFastNoiseFile(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb",
		"cargo.lock", "go.sum", "poetry.lock", "composer.lock", "gemfile.lock", "package.resolved":
		return true
	}
	return strings.HasSuffix(lower, ".min.js") ||
		strings.HasSuffix(lower, ".min.css") ||
		strings.HasSuffix(lower, ".map")
}

// withNativeFileBatchGate enforces the same principal, durable grant, and
// fail-closed audit lifecycle as single-file nativeFileCallAs, allowing a
// batched file tool to authorize each canonical target against the live grant.
func (d *Daemon) withNativeFileBatchGate(
	ctx context.Context,
	class CallerClass,
	operation string,
	targetLabel string,
	fn func(grant *NativeFileGrant) (res *mcp.CallToolResult, digest string, committed bool, failed bool),
) *mcp.CallToolResult {
	g := d.nativeFiles
	g.mu.RLock()
	defer g.mu.RUnlock()
	if operation != "read_batch" && operation != "quick_outline" && operation != "batch_search" {
		g.writeMu.Lock()
		defer g.writeMu.Unlock()
	}

	principalID, _, principalErr := d.resolvePrincipal(ctx, class)
	if err := g.record(ctx, operation, "request", targetLabel, class, principalID, "", "", false); err != nil {
		return fastErrorResult("unavailable", "audit_unavailable")
	}
	if g.closed || !nativeFileClass(class) || principalErr != nil || g.trust == nil {
		if err := g.record(ctx, operation, "denied", targetLabel, class, principalID, "", "", false); err != nil {
			return fastErrorResult("unavailable", "audit_unavailable")
		}
		return fastErrorResult("permission_denied", "native_files_trusted_principal_required")
	}
	grant, err := g.effectiveLiveGrant(class, principalID)
	if err != nil {
		return fastErrorResult("unavailable", "trust_store_unavailable")
	}
	if grant == nil {
		if err := g.record(ctx, operation, "denied", targetLabel, class, principalID, "", "", false); err != nil {
			return fastErrorResult("unavailable", "audit_unavailable")
		}
		return fastErrorResult("permission_denied", "native_files_grant_required")
	}
	res, digest, committed, failed := fn(grant)
	phase := "completed"
	if failed {
		phase = "failed"
	}
	if auditErr := g.record(context.WithoutCancel(ctx), operation, phase, targetLabel, class, principalID, grant.ID, digest, committed); auditErr != nil {
		if committed {
			return fastErrorResult("commit_uncertain", "file_committed_audit_failed")
		}
		return fastErrorResult("unavailable", "audit_unavailable")
	}
	return res
}

func (d *Daemon) readFullNativeFileMasked(ctx context.Context, files *projectops.NativeFiles, path string) (string, string, error) {
	var content strings.Builder
	var digest string
	var offset int64
	for {
		page, err := d.readNativeFile(ctx, files, nativeReadInput{
			Path:   path,
			Offset: offset,
			Limit:  projectops.MaxReadBytes,
		})
		if err != nil {
			return "", "", err
		}
		if digest != "" && digest != page.Digest {
			return "", "", projectops.ErrConflict
		}
		digest = page.Digest
		content.WriteString(page.Content)
		if page.EOF {
			return content.String(), digest, nil
		}
		offset = page.NextOffset
	}
}

const (
	toolDescReadBatch = `Preferred for reading multiple files or exact line ranges.

Read up to 40 native file slices with line numbers and a shared byte budget (default 32 KB, max 64 KB). Pass project_id (from project_list) to target a registered project workspace with project-relative or absolute paths within the project; also supports absolute paths or paths relative to an absolute cwd. Enforces owner-approved native file read grants and secret redaction per file. Use read for one small known file.`

	toolDescQuickOutline = `Inspect the structure of large or unfamiliar files when an outline reduces full-file reads.

Extract symbol outlines or body-stripped signatures (mode='skeleton') across up to 40 supported files (Go, Swift, TS/JS, Python, Rust, Java/Kotlin, C/C++, Markdown, JSON/YAML/TOML, SQL). Pass project_id (from project_list) to target a registered project workspace with project-relative or absolute paths within the project; also supports absolute paths or paths relative to an absolute cwd. Follow with targeted read_batch slices when needed. Enforces native file read grants and secret redaction.`

	toolDescBatchSearch = `Preferred for repository discovery, multiple directory listings (type='ls'), multiple independent text, regex, glob, fuzzy searches, and supported read-only Git inspection (type='git' with pattern such as 'status', 'diff --stat', 'log -n 20 --oneline', 'show', 'branch -a', 'worktree list', 'rev-parse', 'ls-files', 'blame', 'grep', 'tag --list', 'stash list', 'remote -v', 'config --list'; shorthand types like 'git_status', 'git_log', 'git_branch', 'git_diff', 'git_worktree' are also accepted).

Run up to 20 queries in one call within approved roots with a shared byte budget (default 32 KB, max 64 KB). Pass project_id (from project_list) to target a registered project workspace (omitting path targets the project root; relative or absolute paths within the project are supported); also supports absolute paths or cwd. Returns bounded results skipping .git, node_modules, lockfiles, minified assets, and sourcemaps. Enforces native file grants and secret redaction. Use instead of equivalent shell-based search, multiple ls calls, or read-only Git commands.`

	toolDescApplyEdits = `Preferred for multiple file edits, exact hunks, file creations, or bounded inline verification.

Supports up to 30 files. Pass project_id (from project_list) to target a registered project workspace with project-relative or absolute edit paths within the project; also supports absolute paths or paths relative to an absolute cwd. Validates all requested edits before writing by default, and supports dry_run, diff, best_effort, and inline verify. Requires native edit/write grants and separate Shell Access for inline verification.

Prevalidation does not imply transactional rollback, and inline verification remains subject to the tunnel deadline.`

	toolDescRunChecks = `Preferred for independent or noisy build, lint, and test commands.

Run up to 12 non-interactive shell commands concurrently (default concurrency 4, max 8, CI=1) with compact pass summaries and head+tail folded failure logs (output_mode 'compact' or 'full'). Supports fail_fast and reuses native shell sandbox, process-group cleanup, cancellation, and secret redaction.

Requires live Shell Access. Pass project_id (from project_list) to target a registered project workspace (optional relative or absolute cwd within the project); also supports an absolute existing cwd. The entire call remains subject to the tunnel deadline.`
)

func (d *Daemon) registerFastTools(s *mcp.Server, class CallerClass) {
	makeTool := func(name, description string, readOnly bool) *mcp.Tool {
		return &mcp.Tool{
			Name:        name,
			Description: description,
			Annotations: &mcp.ToolAnnotations{
				ReadOnlyHint:    readOnly,
				DestructiveHint: new(false),
				IdempotentHint:  readOnly,
				OpenWorldHint:   new(false),
			},
		}
	}

	if d.nativeFiles != nil && d.nativeFiles.audit != nil && d.nativeFiles.trust != nil {
		mcp.AddTool(s, makeTool(
			"read_batch",
			toolDescReadBatch,
			true,
		), func(ctx context.Context, _ *mcp.CallToolRequest, in readBatchInput) (*mcp.CallToolResult, any, error) {
			return d.callReadBatch(ctx, class, in), nil, nil
		})

		mcp.AddTool(s, makeTool(
			"quick_outline",
			toolDescQuickOutline,
			true,
		), func(ctx context.Context, _ *mcp.CallToolRequest, in quickOutlineInput) (*mcp.CallToolResult, any, error) {
			return d.callQuickOutline(ctx, class, in), nil, nil
		})

		mcp.AddTool(s, makeTool(
			"batch_search",
			toolDescBatchSearch,
			true,
		), func(ctx context.Context, _ *mcp.CallToolRequest, in batchSearchInput) (*mcp.CallToolResult, any, error) {
			return d.callBatchSearch(ctx, class, in), nil, nil
		})

		mcp.AddTool(s, makeTool(
			"apply_edits",
			toolDescApplyEdits,
			false,
		), func(ctx context.Context, _ *mcp.CallToolRequest, in applyEditsInput) (*mcp.CallToolResult, any, error) {
			return d.callApplyEdits(ctx, class, in), nil, nil
		})
	}

	if d.nativeShell != nil && d.nativeShell.audit != nil && d.nativeShell.trust != nil {
		mcp.AddTool(s, makeTool(
			"run_checks",
			toolDescRunChecks,
			false,
		), func(ctx context.Context, _ *mcp.CallToolRequest, in runChecksInput) (*mcp.CallToolResult, any, error) {
			return d.callRunChecks(ctx, class, in), nil, nil
		})
	}
}

// MARK: - read_batch

type readBatchItem struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
	TailLines int    `json:"tail_lines,omitempty"`
}

type readBatchInput struct {
	ProjectID string          `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative item paths against the project root."`
	Cwd       string          `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Items     []readBatchItem `json:"items" jsonschema:"1..40 file slice requests using paths relative to project_id/cwd or absolute paths."`
	MaxBytes  int             `json:"max_bytes,omitempty" jsonschema:"Shared output byte budget across all items (default 32768, max 65536)."`
}

type readBatchResultItem struct {
	Path       string `json:"path"`
	StartLine  int    `json:"start_line,omitempty"`
	EndLine    int    `json:"end_line,omitempty"`
	TotalLines int    `json:"total_lines,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Content    string `json:"content,omitempty"`
	Error      string `json:"error,omitempty"`
}

type readBatchOutput struct {
	Items     []readBatchResultItem `json:"items"`
	Truncated bool                  `json:"truncated"`
}

func (d *Daemon) callReadBatch(ctx context.Context, class CallerClass, in readBatchInput) *mcp.CallToolResult {
	if len(in.Items) == 0 || len(in.Items) > fastMaxReadItems {
		return fastErrorResult("invalid_input", fmt.Sprintf("items must contain 1..%d entries", fastMaxReadItems))
	}
	budget := clampFastBudget(in.MaxBytes, fastDefaultReadMaxBytes)
	targetLabel := fastBatchTargetLabel("read_batch", fmt.Sprintf("%d items", len(in.Items)), in.ProjectID, in.Cwd)

	return d.withNativeFileBatchGate(ctx, class, "read_batch", targetLabel, func(grant *NativeFileGrant) (*mcp.CallToolResult, string, bool, bool) {
		base, baseErr := d.resolveFastProjectBase(grant, in.ProjectID, in.Cwd, []string{"read"})
		if baseErr != nil {
			return fastErrorResult(baseErr.category, baseErr.reason), "", false, true
		}
		files := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
			return nativeFileGrantPermits(grant, "read", canonicalPath) && base.containsCanonical(canonicalPath)
		})

		type readRangeKey struct {
			path  string
			start int
			end   int
		}
		fileLinesCache := make(map[string][]string, len(in.Items))
		seenRanges := make(map[readRangeKey]int, len(in.Items))

		results := make([]readBatchResultItem, 0, len(in.Items))
		var textOut strings.Builder
		remaining := budget
		anyTruncated := false
		okCount := 0

		for idx, item := range in.Items {
			resolved, err := base.resolvePath(item.Path)
			displayPath := d.redactFast(item.Path)
			if err != nil {
				results = append(results, readBatchResultItem{Path: displayPath, Error: err.Error()})
				fmt.Fprintf(&textOut, "## %s\nERROR: %s\n\n", displayPath, err.Error())
				continue
			}
			shownPath := d.redactFast(base.displayPath(resolved))
			if remaining <= 128 {
				anyTruncated = true
				results = append(results, readBatchResultItem{Path: shownPath, Truncated: true, Error: "budget_exhausted"})
				fmt.Fprintf(&textOut, "## %s\n[omitted: max_bytes budget reached; remaining %d items]\n\n", shownPath, len(in.Items)-idx)
				break
			}

			if item.TailLines < 0 {
				errStr := "invalid_input: tail_lines must be positive"
				results = append(results, readBatchResultItem{Path: shownPath, Error: errStr})
				fmt.Fprintf(&textOut, "## %s\nERROR: %s\n\n", shownPath, errStr)
				continue
			}
			if item.TailLines > 0 && (item.StartLine != 0 || item.EndLine != 0) {
				errStr := "invalid_input: specify either tail_lines or start_line/end_line"
				results = append(results, readBatchResultItem{Path: shownPath, Error: errStr})
				fmt.Fprintf(&textOut, "## %s\nERROR: %s\n\n", shownPath, errStr)
				continue
			}

			lines, cached := fileLinesCache[resolved]
			if !cached {
				rawContent, _, err := d.readFullNativeFileMasked(ctx, files, resolved)
				if err != nil {
					fe := nativeFileFailure(err)
					errStr := fe.Category + ": " + fe.Reason
					results = append(results, readBatchResultItem{Path: shownPath, Error: errStr})
					fmt.Fprintf(&textOut, "## %s\nERROR: %s\n\n", shownPath, errStr)
					continue
				}
				lines = splitLinesPreserveEmpty(rawContent)
				fileLinesCache[resolved] = lines
			}
			totalLines := len(lines)
			var start, end int
			tailCount := item.TailLines
			if tailCount == 0 && item.StartLine < 0 && item.EndLine == 0 {
				tailCount = -item.StartLine
			}
			if tailCount > 0 {
				if tailCount > totalLines {
					tailCount = totalLines
				}
				start = totalLines - tailCount + 1
				if start < 1 {
					start = 1
				}
				end = totalLines
			} else {
				start = item.StartLine
				if start <= 0 {
					start = 1
				}
				end = item.EndLine
				if end <= 0 {
					if item.StartLine <= 0 && totalLines <= fastDefaultSliceLines {
						end = totalLines
					} else {
						end = start + fastDefaultSliceLines - 1
					}
				}
			}
			if end < start {
				end = start
			}
			if start > totalLines {
				start = totalLines
			}
			if end > totalLines {
				end = totalLines
			}

			rangeKey := readRangeKey{path: resolved, start: start, end: end}
			if prevIdx, dup := seenRanges[rangeKey]; dup {
				note := fmt.Sprintf("[duplicate of item #%d above]", prevIdx)
				results = append(results, readBatchResultItem{
					Path:       shownPath,
					StartLine:  start,
					EndLine:    end,
					TotalLines: totalLines,
					Content:    note,
				})
				okCount++
				fmt.Fprintf(&textOut, "## %s (L%d-L%d of %d)\n%s\n\n", shownPath, start, end, totalLines, note)
				continue
			}

			var sliceBuf strings.Builder
			itemTrunc := end < totalLines
			budgetTrunc := false
			actualEnd := start - 1
			if totalLines > 0 && start <= end {
				for lineNo := start; lineNo <= end; lineNo++ {
					lineText := d.redactFast(lines[lineNo-1])
					formatted := fmt.Sprintf("%4d: %s\n", lineNo, lineText)
					if sliceBuf.Len()+len(formatted) > remaining-64 {
						itemTrunc = true
						budgetTrunc = true
						anyTruncated = true
						break
					}
					sliceBuf.WriteString(formatted)
					actualEnd = lineNo
				}
			}
			if actualEnd < start && totalLines > 0 {
				actualEnd = start
			}

			body := strings.TrimRight(sliceBuf.String(), "\n")
			remaining -= len(body) + 64
			if remaining < 0 {
				remaining = 0
			}
			results = append(results, readBatchResultItem{
				Path:       shownPath,
				StartLine:  start,
				EndLine:    actualEnd,
				TotalLines: totalLines,
				Truncated:  itemTrunc,
				Content:    body,
			})
			if !budgetTrunc {
				seenRanges[rangeKey] = idx + 1
			}
			okCount++
			fmt.Fprintf(&textOut, "## %s (L%d-L%d of %d)\n", shownPath, start, actualEnd, totalLines)
			if body != "" {
				textOut.WriteString(body)
				textOut.WriteString("\n")
			}
			if itemTrunc {
				fmt.Fprintf(&textOut, "... [more lines available; pass start_line=%d]\n", actualEnd+1)
			}
			textOut.WriteString("\n")
		}

		out := readBatchOutput{Items: results, Truncated: anyTruncated}
		allFailed := okCount == 0 && len(results) > 0
		return fastToolResult(strings.TrimSpace(textOut.String()), out, allFailed), "", false, allFailed
	})
}

func splitLinesPreserveEmpty(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

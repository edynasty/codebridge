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
	if operation != "read" && operation != "search" && operation != "read_batch" && operation != "quick_outline" && operation != "batch_search" {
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

// MARK: - Unified read / search / edit inputs and dispatch

type unifiedReadInput struct {
	ProjectID string          `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative paths against the project root."`
	Cwd       string          `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Path      string          `json:"path,omitempty" jsonschema:"Single-file mode: file path (relative to project_id/cwd or absolute). Mutually exclusive with files."`
	StartLine int             `json:"start_line,omitempty" jsonschema:"Single-file mode: 1-based start line (negative values read from end of file)."`
	EndLine   int             `json:"end_line,omitempty" jsonschema:"Single-file mode: 1-based inclusive end line."`
	TailLines int             `json:"tail_lines,omitempty" jsonschema:"Single-file mode: read the last N lines (mutually exclusive with start_line/end_line)."`
	Offset    int64           `json:"offset,omitempty" jsonschema:"Single-file mode: raw byte offset (only when mode='content' and line-range fields are omitted)."`
	Limit     int             `json:"limit,omitempty" jsonschema:"Single-file mode: raw byte limit (only when mode='content' and line-range fields are omitted)."`
	Files     []readBatchItem `json:"files,omitempty" jsonschema:"Batch mode: 1..40 file slice requests. Mutually exclusive with path."`
	Mode      string          `json:"mode,omitempty" jsonschema:"Output mode: 'content' (default, line-numbered slices), 'outline' (symbol outline), or 'skeleton' (body-stripped signatures)."`
	MaxBytes  int             `json:"max_bytes,omitempty" jsonschema:"Shared output byte budget (default 32768 for content, 24576 for outline/skeleton; max 65536)."`
}

type unifiedSearchInput struct {
	ProjectID     string             `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative paths against the project root."`
	Cwd           string             `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Type          string             `json:"type,omitempty" jsonschema:"Single-query mode: 'text', 'regex' (default when pattern is set), 'glob', 'fuzzy', 'ls' (default when listing), or 'git' (also accepts 'grep', 'literal', 'find', 'list', 'dir', and read-only git shorthands like 'git_status', 'git_log', 'git_diff', 'git_branch', 'git_worktree'). Mutually exclusive with queries."`
	Pattern       string             `json:"pattern,omitempty" jsonschema:"Single-query mode: search text/regex, glob pattern, fuzzy path term, read-only git subcommand + args (e.g. 'status', 'log -n 20 --oneline', 'diff --stat', 'branch -a', 'worktree list'), or optional filter for 'ls'."`
	Path          string             `json:"path,omitempty" jsonschema:"Single-query mode: target file or directory path (relative to project_id/cwd or absolute; defaults to project root / cwd)."`
	Glob          string             `json:"glob,omitempty" jsonschema:"Single-query mode: optional file glob filter for text/regex (e.g. '*.go') or entry glob filter for ls."`
	CaseSensitive *bool              `json:"case_sensitive,omitempty" jsonschema:"Single-query mode: case-sensitive matching for text/regex (default false)."`
	ContextLines  int                `json:"context_lines,omitempty" jsonschema:"Single-query mode: context lines around text/regex matches (0..5)."`
	OutputMode    string             `json:"output_mode,omitempty" jsonschema:"Single-query mode for text/regex: 'content' (default), 'files_with_matches', or 'count'."`
	MaxResults    int                `json:"max_results,omitempty" jsonschema:"Single-query mode: max results (default 40, cap 200; for ls: default 200, cap 500; also limits git log commits when pattern omits -n/--max-count)."`
	Queries       []batchSearchQuery `json:"queries,omitempty" jsonschema:"Batch mode: 1..20 independent queries to execute concurrently. Mutually exclusive with top-level query fields."`
	MaxBytes      int                `json:"max_bytes,omitempty" jsonschema:"Shared output byte budget (default 32768, max 65536)."`
}

type unifiedEditInput struct {
	ProjectID        string          `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative edit paths against the project root."`
	Cwd              string          `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Path             string          `json:"path,omitempty" jsonschema:"Single-file mode: file path to edit or create (relative to project_id/cwd or absolute). Mutually exclusive with files."`
	Hunks            []applyEditHunk `json:"hunks,omitempty" jsonschema:"Single-file mode: 1..100 exact replacement hunks for path. Mutually exclusive with create and files."`
	Create           *string         `json:"create,omitempty" jsonschema:"Single-file mode: full content to create (or replace with overwrite=true) at path. Mutually exclusive with hunks and files."`
	Overwrite        bool            `json:"overwrite,omitempty" jsonschema:"Single-file mode: allow create to atomically replace an existing file."`
	Files            []applyFileEdit `json:"files,omitempty" jsonschema:"Batch mode: 1..30 file edit or creation entries. Mutually exclusive with path/hunks/create/overwrite."`
	DryRun           bool            `json:"dry_run,omitempty" jsonschema:"Validate and preview edits without writing to disk."`
	BestEffort       bool            `json:"best_effort,omitempty" jsonschema:"Continue applying valid file edits even if another file fails validation."`
	Diff             bool            `json:"diff,omitempty" jsonschema:"Include compact unified diffs in the response."`
	Verify           string          `json:"verify,omitempty" jsonschema:"Optional bounded shell verification command to run after edits succeed (requires live Shell Access)."`
	VerifyTimeoutSec float64         `json:"verify_timeout_sec,omitempty" jsonschema:"Optional timeout in seconds for inline verify."`
}

func (d *Daemon) callUnifiedRead(ctx context.Context, class CallerClass, in unifiedReadInput) *mcp.CallToolResult {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "content"
	}
	if mode != "content" && mode != "outline" && mode != "skeleton" {
		return fastErrorResult("invalid_input", "mode must be 'content', 'outline', or 'skeleton'")
	}

	hasPath := strings.TrimSpace(in.Path) != ""
	hasFiles := len(in.Files) > 0
	if hasPath == hasFiles {
		return fastErrorResult("invalid_input", "specify either 'path' or 'files', not both")
	}

	hasTopRange := in.StartLine != 0 || in.EndLine != 0 || in.TailLines != 0
	hasTopBytes := in.Offset != 0 || in.Limit != 0
	if hasFiles && (hasTopRange || hasTopBytes) {
		return fastErrorResult("invalid_input", "top-level line/byte range fields cannot be combined with 'files'")
	}

	if mode == "outline" || mode == "skeleton" {
		if hasTopRange || hasTopBytes {
			return fastErrorResult("invalid_input", "line/byte range fields are not supported with mode='outline' or 'skeleton'")
		}
		var paths []string
		if hasPath {
			paths = []string{in.Path}
		} else {
			paths = make([]string, 0, len(in.Files))
			for _, f := range in.Files {
				if f.StartLine != 0 || f.EndLine != 0 || f.TailLines != 0 {
					return fastErrorResult("invalid_input", "line range fields inside 'files' are not supported with mode='outline' or 'skeleton'")
				}
				paths = append(paths, f.Path)
			}
		}
		return d.callQuickOutline(ctx, class, quickOutlineInput{
			ProjectID: in.ProjectID,
			Cwd:       in.Cwd,
			Paths:     paths,
			Mode:      mode,
			MaxBytes:  in.MaxBytes,
		})
	}

	if in.Offset < 0 || in.Limit < 0 {
		return fastErrorResult("invalid_input", "offset and limit must be non-negative")
	}
	if hasPath && hasTopBytes {
		if hasTopRange {
			return fastErrorResult("invalid_input", "specify either byte offset/limit or line range fields, not both")
		}
		rawPath := strings.TrimSpace(in.Path)
		if cwd := strings.TrimSpace(in.Cwd); cwd != "" && !filepath.IsAbs(rawPath) {
			rawPath = filepath.Join(cwd, rawPath)
		}
		return d.nativeFileCallProjectAs(ctx, class, "read", "read", in.ProjectID, rawPath, false, func(files *projectops.NativeFiles, resolvedPath string) (nativeFileOutput, error) {
			limit := in.Limit
			if limit > projectops.MaxReadBytes {
				limit = projectops.MaxReadBytes
			}
			out, err := d.readNativeFile(ctx, files, nativeReadInput{
				ProjectID: in.ProjectID,
				Path:      resolvedPath,
				Offset:    in.Offset,
				Limit:     limit,
			})
			return nativeFileOutput{Read: &out}, err
		})
	}

	items := in.Files
	if hasPath {
		items = []readBatchItem{{
			Path:      in.Path,
			StartLine: in.StartLine,
			EndLine:   in.EndLine,
			TailLines: in.TailLines,
		}}
	}
	return d.callReadBatch(ctx, class, readBatchInput{
		ProjectID: in.ProjectID,
		Cwd:       in.Cwd,
		Items:     items,
		MaxBytes:  in.MaxBytes,
	})
}

func (d *Daemon) callUnifiedSearch(ctx context.Context, class CallerClass, in unifiedSearchInput) *mcp.CallToolResult {
	hasSingle := strings.TrimSpace(in.Type) != "" ||
		strings.TrimSpace(in.Pattern) != "" ||
		strings.TrimSpace(in.Path) != "" ||
		strings.TrimSpace(in.Glob) != "" ||
		in.CaseSensitive != nil ||
		in.ContextLines != 0 ||
		strings.TrimSpace(in.OutputMode) != "" ||
		in.MaxResults != 0
	hasQueries := len(in.Queries) > 0

	if hasQueries && hasSingle {
		return fastErrorResult("invalid_input", "specify either top-level query fields or 'queries', not both")
	}

	queries := in.Queries
	if !hasQueries {
		qType := strings.TrimSpace(in.Type)
		if qType == "" {
			if strings.TrimSpace(in.Pattern) != "" {
				qType = "regex"
			} else if strings.TrimSpace(in.ProjectID) != "" || strings.TrimSpace(in.Cwd) != "" || strings.TrimSpace(in.Path) != "" || strings.TrimSpace(in.Glob) != "" {
				qType = "ls"
			} else {
				return fastErrorResult("invalid_input", "specify query parameters (e.g. type/pattern/path) or 'queries'")
			}
		}
		queries = []batchSearchQuery{{
			Type:          qType,
			Pattern:       in.Pattern,
			Path:          in.Path,
			Glob:          in.Glob,
			CaseSensitive: in.CaseSensitive,
			ContextLines:  in.ContextLines,
			OutputMode:    in.OutputMode,
			MaxResults:    in.MaxResults,
		}}
	}

	return d.callBatchSearch(ctx, class, batchSearchInput{
		ProjectID: in.ProjectID,
		Cwd:       in.Cwd,
		Queries:   queries,
		MaxBytes:  in.MaxBytes,
	})
}

func (d *Daemon) callUnifiedEdit(ctx context.Context, class CallerClass, in unifiedEditInput) *mcp.CallToolResult {
	hasPath := strings.TrimSpace(in.Path) != ""
	hasSingleFields := len(in.Hunks) > 0 || in.Create != nil || in.Overwrite
	hasFiles := len(in.Files) > 0

	if hasFiles && (hasPath || hasSingleFields) {
		return fastErrorResult("invalid_input", "specify either single-file fields ('path' + 'hunks'/'create') or 'files', not both")
	}
	if !hasFiles && !hasPath {
		return fastErrorResult("invalid_input", "specify either 'path' or 'files'")
	}

	edits := in.Files
	if hasPath {
		edits = []applyFileEdit{{
			Path:      in.Path,
			Hunks:     in.Hunks,
			Create:    in.Create,
			Overwrite: in.Overwrite,
		}}
	}

	return d.callApplyEdits(ctx, class, applyEditsInput{
		ProjectID:        in.ProjectID,
		Cwd:              in.Cwd,
		Edits:            edits,
		DryRun:           in.DryRun,
		BestEffort:       in.BestEffort,
		Diff:             in.Diff,
		Verify:           in.Verify,
		VerifyTimeoutSec: in.VerifyTimeoutSec,
	})
}

// MARK: - read_batch core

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
	targetLabel := fastBatchTargetLabel("read", fmt.Sprintf("%d items", len(in.Items)), in.ProjectID, in.Cwd)

	return d.withNativeFileBatchGate(ctx, class, "read", targetLabel, func(grant *NativeFileGrant) (*mcp.CallToolResult, string, bool, bool) {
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

package daemon

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type batchSearchQuery struct {
	Type          string `json:"type" jsonschema:"Query type: 'text', 'regex', 'glob', 'fuzzy', 'ls', or 'git' (also accepts aliases like 'grep', 'literal', 'find', 'list', 'dir', and read-only git shorthands like 'git_status', 'git_log', 'git_diff', 'git_branch', 'git_worktree')."`
	Pattern       string `json:"pattern,omitempty" jsonschema:"Search text/regex, glob pattern, fuzzy path term, read-only git subcommand + args (e.g. 'status', 'log -n 20 --oneline', 'diff --stat', 'branch -a', 'worktree list'), or optional filter/dir for 'ls'. Optional for 'ls' and git_* shorthands."`
	Path          string `json:"path,omitempty" jsonschema:"Target file or directory path (relative to project_id/cwd or absolute; defaults to project root / cwd)."`
	Glob          string `json:"glob,omitempty" jsonschema:"Optional file glob filter for text/regex (e.g. '*.go') or entry glob filter for ls."`
	CaseSensitive *bool  `json:"case_sensitive,omitempty" jsonschema:"Case-sensitive matching for text/regex (default false)."`
	ContextLines  int    `json:"context_lines,omitempty" jsonschema:"Context lines around text/regex matches (0..5)."`
	OutputMode    string `json:"output_mode,omitempty" jsonschema:"For text/regex: 'content' (default), 'files_with_matches', or 'count'."`
	MaxResults    int    `json:"max_results,omitempty" jsonschema:"Max results per query (default 40, cap 200; for ls: default 200, cap 500; also limits git log commits when pattern omits -n/--max-count)."`
}

type batchSearchInput struct {
	ProjectID string             `json:"project_id,omitempty" jsonschema:"Active Project ID from project_list. Identifies the target project workspace and resolves relative query paths against the project root."`
	Cwd       string             `json:"cwd,omitempty" jsonschema:"Optional base directory (relative subdirectory inside project_id, or absolute directory path)."`
	Queries   []batchSearchQuery `json:"queries" jsonschema:"1..20 independent queries to execute concurrently."`
	MaxBytes  int                `json:"max_bytes,omitempty" jsonschema:"Shared output byte budget across all queries (default 32768, max 65536)."`
}

type batchSearchSection struct {
	Index      int    `json:"index"`
	Type       string `json:"type"`
	Pattern    string `json:"pattern"`
	Path       string `json:"path,omitempty"`
	MatchCount int    `json:"match_count,omitempty"`
	Output     string `json:"output,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
}

type batchSearchOutput struct {
	Sections  []batchSearchSection `json:"sections"`
	Truncated bool                 `json:"truncated"`
}

func (d *Daemon) callBatchSearch(ctx context.Context, class CallerClass, in batchSearchInput) *mcp.CallToolResult {
	if len(in.Queries) == 0 || len(in.Queries) > fastMaxSearchQueries {
		return fastErrorResult("invalid_input", fmt.Sprintf("queries must contain 1..%d entries", fastMaxSearchQueries))
	}
	budget := clampFastBudget(in.MaxBytes, fastDefaultSearchMaxBytes)
	targetLabel := fastBatchTargetLabel("batch_search", fmt.Sprintf("%d queries", len(in.Queries)), in.ProjectID, in.Cwd)

	return d.withNativeFileBatchGate(ctx, class, "batch_search", targetLabel, func(grant *NativeFileGrant) (*mcp.CallToolResult, string, bool, bool) {
		base, baseErr := d.resolveFastProjectBase(grant, in.ProjectID, in.Cwd, []string{"read", "list"})
		if baseErr != nil {
			return fastErrorResult(baseErr.category, baseErr.reason), "", false, true
		}

		searchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()

		n := len(in.Queries)
		perQueryBudget := budget / n
		if perQueryBudget < 1024 {
			perQueryBudget = 1024
		}
		if perQueryBudget > 16384 {
			perQueryBudget = 16384
		}

		// Isolate per-query timeout so one slow regex/scan does not stall or
		// cancel sibling queries in the same batch.
		perQueryTimeout := 15 * time.Second
		if n > 1 {
			perQueryTimeout = 10 * time.Second
		}

		sections := make([]batchSearchSection, n)
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, q := range in.Queries {
			wg.Add(1)
			go func(idx int, query batchSearchQuery) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				qCtx, qCancel := context.WithTimeout(searchCtx, perQueryTimeout)
				defer qCancel()
				sections[idx] = d.executeSingleSearchQuery(qCtx, grant, base, idx, query, perQueryBudget)
			}(i, q)
		}
		wg.Wait()

		var textOut strings.Builder
		remaining := budget
		anyTrunc := false
		okCount := 0

		for i := range sections {
			sec := &sections[i]
			sec.Pattern = d.redactFast(sec.Pattern)
			sec.Path = d.redactFast(sec.Path)
			sec.Output = d.redactFast(sec.Output)
			sec.Error = d.redactFast(base.sanitizeText(sec.Error))
			if sec.Error == "" {
				okCount++
			}

			header := fmt.Sprintf("## Query %d [%s] %s", i+1, sec.Type, sec.Pattern)
			if sec.Path != "" {
				header += fmt.Sprintf(" (in %s)", sec.Path)
			}
			if sec.Error != "" {
				fmt.Fprintf(&textOut, "%s\nERROR: %s\n\n", header, sec.Error)
				continue
			}

			if remaining <= 128 {
				sec.Truncated = true
				anyTrunc = true
				sec.Output = ""
				fmt.Fprintf(&textOut, "%s\n[omitted: max_bytes budget reached]\n\n", header)
				continue
			}
			body := sec.Output
			if len(body) > remaining-len(header)-64 {
				cutBudget := remaining - len(header) - 64
				if cutBudget < 64 {
					cutBudget = 64
				}
				body, _ = truncateFastUTF8(body, cutBudget)
				body += "\n... [truncated]"
				sec.Output = body
				sec.Truncated = true
				anyTrunc = true
			}
			if sec.Truncated {
				anyTrunc = true
			}
			remaining -= len(header) + len(body) + 16
			if remaining < 0 {
				remaining = 0
			}
			if strings.TrimSpace(body) == "" {
				fmt.Fprintf(&textOut, "%s\n(no matches)\n\n", header)
			} else {
				fmt.Fprintf(&textOut, "%s\n%s\n\n", header, body)
			}
		}

		allFailed := okCount == 0 && len(sections) > 0
		out := batchSearchOutput{Sections: sections, Truncated: anyTrunc}
		return fastToolResult(strings.TrimSpace(textOut.String()), out, allFailed), "", false, allFailed
	})
}

func normalizeBatchSearchType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "literal", "fixed", "exact", "string":
		return "text"
	case "grep", "regexp", "rg":
		return "regex"
	case "find":
		return "glob"
	case "list", "dir":
		return "ls"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func trimGitShorthandType(qType string) (string, bool) {
	for _, prefix := range []string{"git_", "git-", "git "} {
		if rest, ok := strings.CutPrefix(qType, prefix); ok {
			rest = strings.TrimSpace(rest)
			if rest != "" {
				return rest, true
			}
		}
	}
	return "", false
}

func canonicalizeGitShorthandSubcommand(rawSub string) (string, string) {
	cleaned := strings.TrimSpace(rawSub)
	if cleaned == "" {
		return "", ""
	}
	if idx := strings.IndexAny(cleaned, " \t"); idx >= 0 {
		sub := strings.ReplaceAll(cleaned[:idx], "_", "-")
		return sub, strings.TrimSpace(cleaned[idx+1:])
	}
	dashed := strings.ReplaceAll(cleaned, "_", "-")
	switch dashed {
	case "stash-list":
		return "stash", "list"
	case "stash-show":
		return "stash", "show"
	case "worktree-list":
		return "worktree", "list"
	default:
		return dashed, ""
	}
}

func hasExplicitGitLogCountFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-n" || arg == "--max-count" || strings.HasPrefix(arg, "--max-count=") {
			return true
		}
		if strings.HasPrefix(arg, "-n") && len(arg) > 2 && isAllDigits(arg[2:]) {
			return true
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 && isAllDigits(arg[1:]) {
			return true
		}
	}
	return false
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func applyGitLogMaxResults(rawPattern string, maxResults int, defaultWhenBare bool) string {
	limit := maxResults
	if limit > 200 {
		limit = 200
	}
	if limit <= 0 {
		if !defaultWhenBare {
			return rawPattern
		}
		limit = 20
	}
	trimmed := strings.TrimSpace(rawPattern)
	tokens, err := tokenizeGitArgs(trimmed)
	if err != nil || len(tokens) == 0 {
		return rawPattern
	}
	restStr := trimmed
	if tokens[0] == "git" {
		tokens = tokens[1:]
		if len(tokens) == 0 {
			return rawPattern
		}
		if afterGit, ok := strings.CutPrefix(restStr, "git"); ok {
			restStr = strings.TrimSpace(afterGit)
		}
	}
	if tokens[0] != "log" {
		return rawPattern
	}
	if hasExplicitGitLogCountFlag(tokens[1:]) {
		return rawPattern
	}
	afterLog, ok := strings.CutPrefix(restStr, "log")
	if !ok {
		return rawPattern
	}
	afterLog = strings.TrimSpace(afterLog)
	if afterLog == "" {
		return fmt.Sprintf("log -n %d", limit)
	}
	return fmt.Sprintf("log -n %d %s", limit, afterLog)
}

func buildGitShorthandPattern(rawSub, rawPattern string, maxResults int) string {
	sub, subExtra := canonicalizeGitShorthandSubcommand(rawSub)
	if sub == "" {
		return rawPattern
	}
	pat := strings.TrimSpace(rawPattern)
	if afterGit, ok := strings.CutPrefix(pat, "git "); ok {
		pat = strings.TrimSpace(afterGit)
	} else if pat == "git" {
		pat = ""
	}
	if pat == sub {
		pat = ""
	} else if afterSub, ok := strings.CutPrefix(pat, sub+" "); ok {
		pat = strings.TrimSpace(afterSub)
	}
	if subExtra != "" {
		if pat == subExtra {
			pat = ""
		} else if afterExtra, ok := strings.CutPrefix(pat, subExtra+" "); ok {
			pat = strings.TrimSpace(afterExtra)
		}
	}

	var parts []string
	parts = append(parts, sub)
	if subExtra != "" {
		parts = append(parts, subExtra)
	} else if pat == "" {
		switch sub {
		case "stash", "worktree":
			parts = append(parts, "list")
		case "tag", "config":
			parts = append(parts, "--list")
		}
	} else if sub == "worktree" && strings.HasPrefix(pat, "-") {
		// e.g. type="git_worktree", pattern="--porcelain" -> "worktree list --porcelain"
		parts = append(parts, "list")
	}
	if pat != "" {
		parts = append(parts, pat)
	}
	combined := strings.Join(parts, " ")
	return applyGitLogMaxResults(combined, maxResults, pat == "" && subExtra == "")
}

func normalizeBatchSearchQuery(q batchSearchQuery) (string, string) {
	qType := normalizeBatchSearchType(q.Type)
	pattern := q.Pattern
	if suffix, ok := trimGitShorthandType(qType); ok {
		qType = "git"
		pattern = buildGitShorthandPattern(suffix, strings.TrimSpace(pattern), q.MaxResults)
	} else if qType == "git" {
		pattern = applyGitLogMaxResults(strings.TrimSpace(pattern), q.MaxResults, false)
	}
	return qType, pattern
}

func (d *Daemon) executeSingleSearchQuery(ctx context.Context, grant *NativeFileGrant, base fastProjectBase, idx int, q batchSearchQuery, maxBytes int) batchSearchSection {
	qType, qPattern := normalizeBatchSearchQuery(q)
	sec := batchSearchSection{Index: idx + 1, Type: qType, Pattern: qPattern}
	if qType != "ls" && strings.TrimSpace(qPattern) == "" {
		sec.Error = "invalid_input: pattern is required"
		return sec
	}

	targetRaw := strings.TrimSpace(q.Path)
	lsFilter := strings.TrimSpace(q.Glob)
	lsDefaultPattern := false
	if qType == "ls" {
		patTrim := strings.TrimSpace(qPattern)
		if targetRaw == "" {
			if patTrim != "" && !hasFastGlobMeta(patTrim) {
				targetRaw = patTrim
			} else {
				if base.projectScoped {
					targetRaw = "."
				} else {
					targetRaw = strings.TrimSpace(base.cwd)
				}
				if lsFilter == "" && patTrim != "" {
					lsFilter = patTrim
				}
			}
		} else if lsFilter == "" && patTrim != "" && patTrim != "." && patTrim != "*" {
			lsFilter = patTrim
		}
		if sec.Pattern == "" {
			sec.Pattern = targetRaw
			lsDefaultPattern = true
		}
	} else if targetRaw == "" {
		if base.projectScoped {
			targetRaw = "."
		} else {
			targetRaw = strings.TrimSpace(base.cwd)
		}
	}
	resolved, err := base.resolvePath(targetRaw)
	if err != nil {
		if errors.Is(err, errFastPathOutsideProject) {
			sec.Error = err.Error()
		} else {
			sec.Error = "invalid_input: " + err.Error()
		}
		return sec
	}
	canonical, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		sec.Error = "not_found: target path does not exist"
		return sec
	}
	if !base.containsCanonical(canonical) {
		sec.Error = errFastPathOutsideProject.Error()
		return sec
	}
	sec.Path = base.displayPath(canonical)
	if lsDefaultPattern && base.projectScoped {
		sec.Pattern = sec.Path
	}

	neededAction := "read"
	if qType == "glob" || qType == "fuzzy" || qType == "ls" {
		neededAction = "list"
	}
	if !nativeFileGrantPermits(grant, neededAction, canonical) {
		sec.Error = "permission_denied: native_files_scope_denied"
		return sec
	}

	maxResults := q.MaxResults
	if qType == "ls" {
		if maxResults <= 0 {
			maxResults = 200
		}
		if maxResults > 500 {
			maxResults = 500
		}
	} else {
		if maxResults <= 0 {
			maxResults = 40
		}
		if maxResults > 200 {
			maxResults = 200
		}
	}
	ctxLines := q.ContextLines
	if ctxLines < 0 {
		ctxLines = 0
	}
	if ctxLines > 5 {
		ctxLines = 5
	}
	caseSensitive := false
	if q.CaseSensitive != nil {
		caseSensitive = *q.CaseSensitive
	}
	outMode := strings.ToLower(strings.TrimSpace(q.OutputMode))
	if outMode == "" {
		outMode = "content"
	}
	if outMode != "content" && outMode != "files_with_matches" && outMode != "count" {
		sec.Error = "invalid_input: output_mode must be content, files_with_matches, or count"
		return sec
	}

	switch qType {
	case "text", "regex":
		text, count, trunc, err := runFastTextOrRegexSearch(ctx, grant, base, canonical, qType == "text", qPattern, q.Glob, caseSensitive, ctxLines, outMode, maxResults, maxBytes)
		if err != nil {
			sec.Error = err.Error()
			return sec
		}
		sec.Output = text
		sec.MatchCount = count
		sec.Truncated = trunc
	case "glob":
		text, count, trunc, err := runFastGlobSearch(ctx, canonical, qPattern, maxResults)
		if err != nil {
			sec.Error = err.Error()
			return sec
		}
		sec.Output = text
		sec.MatchCount = count
		sec.Truncated = trunc
	case "fuzzy":
		text, count, trunc, err := runFastFuzzySearch(ctx, canonical, qPattern, maxResults)
		if err != nil {
			sec.Error = err.Error()
			return sec
		}
		sec.Output = text
		sec.MatchCount = count
		sec.Truncated = trunc
	case "ls":
		text, count, trunc, err := runFastDirList(ctx, canonical, lsFilter, maxResults)
		if err != nil {
			sec.Error = err.Error()
			return sec
		}
		sec.Output = text
		sec.MatchCount = count
		sec.Truncated = trunc
	case "git":
		text, trunc, err := runFastReadOnlyGit(ctx, canonical, qPattern, maxBytes)
		if err != nil {
			sec.Error = err.Error()
			return sec
		}
		sec.Output = base.sanitizeText(text)
		sec.Truncated = trunc
	default:
		sec.Error = "invalid_input: type must be text, regex, glob, fuzzy, ls, or git"
	}
	return sec
}

func findRipgrepBinary() string {
	for _, candidate := range []string{"/opt/homebrew/bin/rg", "/usr/local/bin/rg"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	if p, err := exec.LookPath("rg"); err == nil {
		return p
	}
	return ""
}

func runFastTextOrRegexSearch(
	ctx context.Context,
	grant *NativeFileGrant,
	base fastProjectBase,
	root string,
	literal bool,
	pattern string,
	globFilter string,
	caseSensitive bool,
	contextLines int,
	outputMode string,
	maxResults int,
	maxBytes int,
) (string, int, bool, error) {
	if rg := findRipgrepBinary(); rg != "" {
		return runRipgrepSearch(ctx, rg, root, literal, pattern, globFilter, caseSensitive, contextLines, outputMode, maxResults, maxBytes)
	}
	// Pure-Go fallback via CodeBridge's scoped NativeFiles.
	files := projectops.NewScopedNativeFiles(func(canonicalPath string) bool {
		return nativeFileGrantPermits(grant, "read", canonicalPath) && base.containsCanonical(canonicalPath)
	})
	if info, statErr := os.Stat(root); statErr == nil && !info.IsDir() {
		return runPureGoSingleFileSearch(ctx, files, root, literal, pattern, caseSensitive, contextLines, outputMode, maxResults, maxBytes)
	}
	res, err := files.Grep(ctx, root, pattern, globFilter, !caseSensitive, literal, contextLines, maxResults)
	if err != nil {
		fe := nativeFileFailure(err)
		return "", 0, false, fmt.Errorf("%s: %s", fe.Category, fe.Reason)
	}
	var b strings.Builder
	seenFiles := map[string]int{}
	matchedCount := 0
	skipNoise := strings.TrimSpace(globFilter) == ""
	for _, m := range res.Matches {
		rel := m.Path
		if r, e := filepath.Rel(root, m.Path); e == nil && !strings.HasPrefix(r, "..") {
			rel = r
		}
		if skipNoise && isFastNoiseFile(filepath.Base(rel)) {
			continue
		}
		matchedCount++
		seenFiles[rel]++
		if outputMode == "content" {
			fmt.Fprintf(&b, "%s:%d: %s\n", rel, m.Line, m.Text)
		}
	}
	if outputMode == "files_with_matches" {
		names := make([]string, 0, len(seenFiles))
		for f := range seenFiles {
			names = append(names, f)
		}
		sort.Strings(names)
		for _, f := range names {
			b.WriteString(f + "\n")
		}
	} else if outputMode == "count" {
		names := make([]string, 0, len(seenFiles))
		for f := range seenFiles {
			names = append(names, f)
		}
		sort.Strings(names)
		for _, f := range names {
			fmt.Fprintf(&b, "%s:%d\n", f, seenFiles[f])
		}
	}
	out, trunc := truncateFastUTF8(strings.TrimSpace(b.String()), maxBytes)
	return out, matchedCount, trunc || res.LimitReached, nil
}

func runPureGoSingleFileSearch(
	ctx context.Context,
	files *projectops.NativeFiles,
	filePath string,
	literal bool,
	pattern string,
	caseSensitive bool,
	contextLines int,
	outputMode string,
	maxResults int,
	maxBytes int,
) (string, int, bool, error) {
	expr := pattern
	if literal {
		expr = regexp.QuoteMeta(expr)
	}
	if !caseSensitive {
		expr = "(?i)" + expr
	}
	matcher, err := regexp.Compile(expr)
	if err != nil {
		return "", 0, false, fmt.Errorf("invalid_input: %s", compactOneLine(err.Error(), 160))
	}
	var content strings.Builder
	var offset int64
	for {
		page, err := files.Read(ctx, filePath, offset, projectops.MaxReadBytes)
		if err != nil {
			fe := nativeFileFailure(err)
			return "", 0, false, fmt.Errorf("%s: %s", fe.Category, fe.Reason)
		}
		content.WriteString(page.Content)
		if page.EOF {
			break
		}
		offset = page.NextOffset
	}
	base := filepath.Base(filePath)
	lines := strings.Split(strings.TrimSuffix(content.String(), "\n"), "\n")
	if content.Len() == 0 {
		lines = nil
	}
	matchIndices := make([]int, 0)
	limitReached := false
	for i, line := range lines {
		if ctx.Err() != nil {
			return "", 0, false, errors.New("timeout: search timed out")
		}
		if matcher.MatchString(line) {
			if len(matchIndices) >= maxResults {
				limitReached = true
				break
			}
			matchIndices = append(matchIndices, i)
		}
	}
	if len(matchIndices) == 0 {
		return "", 0, false, nil
	}
	var b strings.Builder
	switch outputMode {
	case "files_with_matches":
		b.WriteString(base)
	case "count":
		fmt.Fprintf(&b, "%s:%d", base, len(matchIndices))
	default:
		emitted := map[int]bool{}
		for _, idx := range matchIndices {
			start := max(0, idx-contextLines)
			end := min(len(lines)-1, idx+contextLines)
			for j := start; j <= end; j++ {
				if emitted[j] {
					continue
				}
				emitted[j] = true
				sep := "-"
				if j == idx {
					sep = ":"
				}
				fmt.Fprintf(&b, "%s:%d%s%s\n", base, j+1, sep, lines[j])
			}
		}
	}
	joined := strings.TrimSpace(b.String())
	if limitReached && outputMode == "content" {
		joined += fmt.Sprintf("\n... [capped at %d results]", maxResults)
	}
	out, trunc := truncateFastUTF8(joined, maxBytes)
	return out, len(matchIndices), trunc || limitReached, nil
}

func runRipgrepSearch(
	ctx context.Context,
	rgBin string,
	root string,
	literal bool,
	pattern string,
	globFilter string,
	caseSensitive bool,
	contextLines int,
	outputMode string,
	maxResults int,
	maxBytes int,
) (string, int, bool, error) {
	info, statErr := os.Stat(root)
	if statErr != nil {
		return "", 0, false, errors.New("not_found: target path does not exist")
	}
	isDir := info.IsDir()
	args := []string{
		"--no-heading",
		"--color=never",
		"--no-follow",
		"--max-filesize=2M",
	}
	if isDir {
		args = append(args,
			"--glob=!.git/**",
			"--glob=!node_modules/**",
			"--glob=!*.min.js",
			"--glob=!*.min.css",
			"--glob=!*.map",
			"--glob=!package-lock.json",
			"--glob=!pnpm-lock.yaml",
			"--glob=!yarn.lock",
			"--glob=!Cargo.lock",
			"--glob=!go.sum",
		)
		if strings.TrimSpace(globFilter) == "" {
			args = append(args,
				"--glob=!.build/**",
				"--glob=!dist/**",
				"--glob=!target/**",
				"--glob=!.next/**",
				"--glob=!__pycache__/**",
				"--glob=!.venv/**",
			)
		}
	} else {
		args = append(args, "--with-filename")
	}
	if literal {
		args = append(args, "--fixed-strings")
	}
	if !caseSensitive {
		args = append(args, "--ignore-case")
	}
	if isDir && strings.TrimSpace(globFilter) != "" {
		args = append(args, "--glob", strings.TrimSpace(globFilter))
	}
	switch outputMode {
	case "files_with_matches":
		args = append(args, "--files-with-matches")
	case "count":
		args = append(args, "--count")
	default:
		args = append(args, "--line-number")
		if contextLines > 0 {
			args = append(args, fmt.Sprintf("-C%d", contextLines))
		}
		args = append(args, fmt.Sprintf("--max-count=%d", maxResults))
	}
	cmdDir := root
	targetArg := "."
	if !isDir {
		cmdDir = filepath.Dir(root)
		targetArg = filepath.Base(root)
	}
	args = append(args, "--", pattern, targetArg)

	rgCtx, rgCancel := context.WithCancel(ctx)
	defer rgCancel()

	cmd := exec.CommandContext(rgCtx, rgBin, args...)
	cmd.Dir = cmdDir
	configureIsolatedProcess(cmd)
	cmd.Cancel = func() error {
		terminateProcessGroupGracefully(cmd.Process)
		return nil
	}
	cmd.WaitDelay = 500 * time.Millisecond

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", 0, false, fmt.Errorf("search_failed: %s", compactOneLine(err.Error(), 200))
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return "", 0, false, fmt.Errorf("search_failed: %s", compactOneLine(err.Error(), 200))
	}

	// Stream rg stdout and terminate early once maxResults (or 2x byte budget)
	// is reached so broad queries on large repositories finish in milliseconds
	// instead of buffering megabytes until timeout.
	lineCap := maxResults
	if outputMode == "content" && contextLines > 0 {
		lineCap = maxResults * (2*contextLines + 2)
	}
	byteCap := max(maxBytes*2, 16384)

	rawLines := make([]string, 0, min(lineCap, 256))
	truncated := false
	earlyStopped := false
	bytesRead := 0

	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 32*1024), 512*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if len(rawLines) >= lineCap || (len(rawLines) > 0 && bytesRead >= byteCap) {
			truncated = true
			earlyStopped = true
			rgCancel()
			break
		}
		rawLines = append(rawLines, line)
		bytesRead += len(line) + 1
	}
	_ = stdoutPipe.Close()
	waitErr := cmd.Wait()
	if waitErr != nil && !earlyStopped {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) && exitErr.ExitCode() == 1 {
			// rg exit code 1 means zero matches (not an error).
			return "", 0, false, nil
		}
		if ctx.Err() != nil {
			if len(rawLines) > 0 {
				truncated = true
			} else {
				return "", 0, false, fmt.Errorf("timeout: search timed out (narrow path or glob filter)")
			}
		} else {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = waitErr.Error()
			}
			return "", 0, false, fmt.Errorf("search_failed: %s", compactOneLine(msg, 200))
		}
	}
	if len(rawLines) > maxResults && (outputMode != "content" || contextLines == 0) {
		rawLines = rawLines[:maxResults]
		truncated = true
	}
	cleaned := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		cleaned = append(cleaned, strings.TrimPrefix(line, "./"))
	}
	joined := strings.Join(cleaned, "\n")
	if truncated {
		joined += fmt.Sprintf("\n... [capped at %d results]", maxResults)
	}
	text, byteTrunc := truncateFastUTF8(joined, maxBytes)
	return text, len(cleaned), truncated || byteTrunc, nil
}

func runRipgrepFileList(
	ctx context.Context,
	rgBin string,
	root string,
	extraGlobs []string,
	noIgnore bool,
	maxItems int,
	accept func(relSlash string) bool,
) (bool, error) {
	return runRipgrepFileListScoped(ctx, rgBin, root, ".", 0, extraGlobs, noIgnore, maxItems, accept)
}

func runRipgrepFileListScoped(
	ctx context.Context,
	rgBin string,
	root string,
	searchTarget string,
	maxDepth int,
	extraGlobs []string,
	noIgnore bool,
	maxItems int,
	accept func(relSlash string) bool,
) (bool, error) {
	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	args := []string{
		"--files",
		"--color=never",
		"--no-follow",
		"--hidden",
	}
	if noIgnore {
		args = append(args, "--no-ignore")
	}
	if maxDepth > 0 {
		args = append(args, "--max-depth", strconv.Itoa(maxDepth))
	}
	noiseGlobs := []struct {
		dir  string
		glob string
	}{
		{".git", "--glob=!.git/**"},
		{"node_modules", "--glob=!node_modules/**"},
		{".next", "--glob=!.next/**"},
		{"dist", "--glob=!dist/**"},
		{"build", "--glob=!build/**"},
		{"target", "--glob=!target/**"},
		{".build", "--glob=!.build/**"},
		{"DerivedData", "--glob=!DerivedData/**"},
		{"vendor", "--glob=!vendor/**"},
		{".venv", "--glob=!.venv/**"},
		{"venv", "--glob=!venv/**"},
		{"__pycache__", "--glob=!__pycache__/**"},
		{".gradle", "--glob=!.gradle/**"},
		{".idea", "--glob=!.idea/**"},
	}
	joinedExtra := strings.Join(extraGlobs, " ")
	for _, ng := range noiseGlobs {
		if !strings.Contains(joinedExtra, ng.dir) {
			args = append(args, ng.glob)
		}
	}
	for _, g := range extraGlobs {
		g = strings.TrimSpace(g)
		if g != "" {
			args = append(args, "--glob", g)
		}
	}
	if searchTarget == "" {
		searchTarget = "."
	}
	args = append(args, "--", searchTarget)

	cmd := exec.CommandContext(subCtx, rgBin, args...)
	cmd.Dir = root
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return false, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return false, err
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	accepted := 0
	capped := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		relSlash := filepath.ToSlash(strings.TrimPrefix(line, "./"))
		if relSlash == "" || relSlash == "." {
			continue
		}
		if accept != nil && !accept(relSlash) {
			continue
		}
		accepted++
		if maxItems > 0 && accepted >= maxItems {
			capped = true
			cancel()
			_ = stdout.Close()
			break
		}
	}
	scanErr := scanner.Err()
	waitErr := cmd.Wait()
	if capped {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, fmt.Errorf("timeout: search timed out")
	}
	if scanErr != nil {
		return false, fmt.Errorf("search_failed: %v", scanErr)
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) && exitErr.ExitCode() == 1 {
			// rg exit code 1 means zero matching files (not an error).
			return false, nil
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		return false, fmt.Errorf("search_failed: %s", compactOneLine(msg, 200))
	}
	return false, nil
}

func hasFastGlobMeta(s string) bool {
	return strings.ContainsAny(s, "*?[]{}")
}

// resolveFastGlobScope narrows glob scans to the longest existing literal
// directory prefix inside root and bounds traversal depth when the remainder
// contains no "**" or brace expansion. When a literal prefix does not exist
// (or traverses a symlinked directory), possible is false so callers can return
// zero matches immediately without scanning the full repository.
func resolveFastGlobScope(root, pat string) (searchTarget string, maxDepth int, possible bool) {
	cleanPat := filepath.ToSlash(strings.TrimSpace(pat))
	for strings.HasPrefix(cleanPat, "./") {
		cleanPat = strings.TrimPrefix(cleanPat, "./")
	}
	if cleanPat == "" || strings.HasPrefix(cleanPat, "!") || strings.HasPrefix(cleanPat, "/") || !strings.Contains(cleanPat, "/") {
		return ".", 0, true
	}

	trailingSlash := strings.HasSuffix(cleanPat, "/")
	trimmed := strings.TrimSuffix(cleanPat, "/")
	parts := strings.Split(trimmed, "/")

	prefixParts := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == ".." {
			return ".", 0, true
		}
		if seg == "" || seg == "." || hasFastGlobMeta(seg) {
			break
		}
		prefixParts = append(prefixParts, seg)
	}

	if len(prefixParts) == 0 {
		if !trailingSlash && !strings.Contains(trimmed, "**") && !strings.ContainsAny(trimmed, "{}") {
			return ".", len(parts), true
		}
		return ".", 0, true
	}

	isDirPrefix := len(prefixParts) < len(parts) || trailingSlash
	cur := root
	var lastInfo os.FileInfo
	for i, seg := range prefixParts {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || isDaemonNotDirError(err) {
				return "", 0, false
			}
			return ".", 0, true
		}
		mustBeDir := i < len(prefixParts)-1 || isDirPrefix
		if fi.Mode()&os.ModeSymlink != 0 {
			if mustBeDir {
				return "", 0, false
			}
			return ".", 0, true
		}
		if mustBeDir && !fi.IsDir() {
			return "", 0, false
		}
		lastInfo = fi
	}

	prefixRel := strings.Join(prefixParts, "/")
	if len(prefixParts) == len(parts) {
		if !trailingSlash && lastInfo != nil {
			if lastInfo.IsDir() {
				// runFastGlobSearch returns files only; a literal directory pattern
				// without wildcards or a trailing slash cannot match any file.
				return "", 0, false
			}
			return prefixRel, 1, true
		}
		return prefixRel, 0, true
	}

	remParts := parts[len(prefixParts):]
	rem := strings.Join(remParts, "/")
	if !trailingSlash && !strings.Contains(rem, "**") && !strings.ContainsAny(rem, "{}") {
		return prefixRel, len(remParts), true
	}
	return prefixRel, 0, true
}

func runFastDirList(ctx context.Context, dirPath, filter string, maxResults int) (string, int, bool, error) {
	info, err := os.Stat(dirPath)
	if err != nil || !info.IsDir() {
		return "", 0, false, errors.New("invalid_input: ls path must be an existing directory")
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return "", 0, false, fmt.Errorf("list_failed: %v", err)
	}
	filter = strings.TrimSpace(filter)
	if filter == "." || filter == "*" {
		filter = ""
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if ctx.Err() != nil {
			return "", 0, false, fmt.Errorf("timeout: list timed out")
		}
		name := entry.Name()
		if filter != "" && !matchGlobStar(filter, name) {
			continue
		}
		if entry.Type()&os.ModeSymlink == 0 && entry.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return strings.ToLower(names[i]) < strings.ToLower(names[j])
	})
	truncated := false
	if maxResults > 0 && len(names) > maxResults {
		names = names[:maxResults]
		truncated = true
	}
	out := strings.Join(names, "\n")
	if truncated {
		out += fmt.Sprintf("\n... [capped at %d entries]", maxResults)
	}
	return out, len(names), truncated, nil
}

func runFastGlobSearch(ctx context.Context, root, pattern string, maxResults int) (string, int, bool, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", 0, false, errors.New("invalid_input: glob path must be an existing directory")
	}
	pat := filepath.ToSlash(strings.TrimSpace(pattern))
	for strings.HasPrefix(pat, "./") {
		pat = strings.TrimPrefix(pat, "./")
	}
	patLower := strings.ToLower(pat)
	searchTarget, maxDepth, possible := resolveFastGlobScope(root, pat)
	if !possible {
		return "", 0, false, nil
	}
	var matches []string
	truncated := false

	if rg := findRipgrepBinary(); rg != "" && pat != "" && !strings.HasPrefix(pat, "!") {
		collect := func(noIgnore bool) (bool, error) {
			matches = matches[:0]
			return runRipgrepFileListScoped(ctx, rg, root, searchTarget, maxDepth, []string{pat}, noIgnore, maxResults, func(relSlash string) bool {
				base := filepath.Base(relSlash)
				if isFastNoiseFile(base) && !strings.Contains(patLower, strings.ToLower(base)) {
					return false
				}
				matches = append(matches, relSlash)
				return true
			})
		}
		var rgErr error
		truncated, rgErr = collect(false)
		if rgErr != nil {
			return "", 0, false, rgErr
		}
		if len(matches) == 0 && !truncated && ctx.Err() == nil {
			truncated, rgErr = collect(true)
			if rgErr != nil {
				return "", 0, false, rgErr
			}
		}
		sort.Strings(matches)
		out := strings.Join(matches, "\n")
		if truncated {
			out += fmt.Sprintf("\n... [capped at %d matches]", maxResults)
		}
		return out, len(matches), truncated, nil
	}

	walkRoot := root
	if searchTarget != "" && searchTarget != "." {
		walkRoot = filepath.Join(root, filepath.FromSlash(searchTarget))
	}
	walkErr := filepath.WalkDir(walkRoot, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if path == root {
			return nil
		}
		name := entry.Name()
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if maxDepth > 0 && path != walkRoot {
			if subRel, relErr := filepath.Rel(walkRoot, path); relErr == nil {
				depth := strings.Count(filepath.ToSlash(subRel), "/") + 1
				if entry.IsDir() && depth >= maxDepth {
					return filepath.SkipDir
				}
				if depth > maxDepth {
					return nil
				}
			}
		}
		if entry.IsDir() {
			if isFastNoiseDir(name) && !strings.Contains(pat, name) {
				return filepath.SkipDir
			}
			return nil
		}
		if isFastNoiseFile(name) && !strings.Contains(strings.ToLower(pat), strings.ToLower(name)) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if matchGlobStar(pat, relSlash) || (!strings.Contains(pat, "/") && matchGlobStar(pat, name)) {
			matches = append(matches, relSlash)
			if len(matches) >= maxResults {
				truncated = true
				return fs.SkipAll
			}
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.SkipAll) {
		return "", 0, false, fmt.Errorf("walk_failed: %v", walkErr)
	}
	sort.Strings(matches)
	out := strings.Join(matches, "\n")
	if truncated {
		out += fmt.Sprintf("\n... [capped at %d matches]", maxResults)
	}
	return out, len(matches), truncated, nil
}

func matchGlobStar(pattern, target string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := filepath.Match(pattern, target)
		return ok
	}
	parts := strings.Split(pattern, "**")
	return matchGlobParts(parts, target)
}

func matchGlobParts(parts []string, target string) bool {
	if len(parts) == 1 {
		ok, _ := filepath.Match(parts[0], target)
		return ok
	}
	prefix := strings.TrimSuffix(parts[0], "/")
	rest := parts[1:]
	if prefix != "" {
		if !strings.HasPrefix(target, prefix) {
			return false
		}
		target = strings.TrimPrefix(target[len(prefix):], "/")
	}
	suffix := strings.TrimPrefix(rest[0], "/")
	if len(rest) == 1 {
		if suffix == "" {
			return true
		}
		// Match suffix against every path tail segment boundary.
		if ok, _ := filepath.Match(suffix, target); ok {
			return true
		}
		for i := 0; i < len(target); i++ {
			if target[i] == '/' {
				if ok, _ := filepath.Match(suffix, target[i+1:]); ok {
					return true
				}
			}
		}
		return false
	}
	for i := 0; i <= len(target); i++ {
		if i == 0 || target[i-1] == '/' {
			if matchGlobParts(rest, target[i:]) {
				return true
			}
		}
	}
	return false
}

type fuzzyCandidate struct {
	path  string
	score int
}

func runFastFuzzySearch(ctx context.Context, root, query string, maxResults int) (string, int, bool, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", 0, false, errors.New("invalid_input: fuzzy path must be an existing directory")
	}
	qLower := strings.ToLower(strings.TrimSpace(query))
	var hits []fuzzyCandidate
	const maxScanFiles = 30000

	if rg := findRipgrepBinary(); rg != "" {
		scan := func(noIgnore bool) error {
			hits = hits[:0]
			_, rgErr := runRipgrepFileList(ctx, rg, root, nil, noIgnore, maxScanFiles, func(relSlash string) bool {
				base := filepath.Base(relSlash)
				if isFastNoiseFile(base) {
					return false
				}
				if score := fuzzyPathScore(qLower, relSlash, base); score > 0 {
					hits = append(hits, fuzzyCandidate{path: relSlash, score: score})
				}
				return true
			})
			return rgErr
		}
		if err := scan(false); err != nil {
			return "", 0, false, err
		}
		if len(hits) == 0 && ctx.Err() == nil {
			if err := scan(true); err != nil {
				return "", 0, false, err
			}
		}
	} else {
		scanned := 0
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if ctx.Err() != nil || scanned >= maxScanFiles {
				return fs.SkipAll
			}
			if err != nil || path == root {
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if entry.IsDir() {
				if isFastNoiseDir(name) {
					return filepath.SkipDir
				}
				return nil
			}
			if isFastNoiseFile(name) {
				return nil
			}
			scanned++
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if score := fuzzyPathScore(qLower, relSlash, name); score > 0 {
				hits = append(hits, fuzzyCandidate{path: relSlash, score: score})
			}
			return nil
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if len(hits[i].path) != len(hits[j].path) {
			return len(hits[i].path) < len(hits[j].path)
		}
		return hits[i].path < hits[j].path
	})

	truncated := false
	if len(hits) > maxResults {
		hits = hits[:maxResults]
		truncated = true
	}
	lines := make([]string, 0, len(hits))
	for _, h := range hits {
		lines = append(lines, h.path)
	}
	out := strings.Join(lines, "\n")
	if truncated {
		out += fmt.Sprintf("\n... [top %d fuzzy matches]", maxResults)
	}
	return out, len(lines), truncated, nil
}

func fuzzyPathScore(qLower, relSlash, baseName string) int {
	baseLower := strings.ToLower(baseName)
	pathLower := strings.ToLower(relSlash)
	if baseLower == qLower {
		return 1000
	}
	if strings.Contains(baseLower, qLower) {
		return 700 - len(baseLower)
	}
	if strings.Contains(pathLower, qLower) {
		return 500 - len(pathLower)
	}
	// Subsequence match on path.
	qi := 0
	consecutive := 0
	bonus := 0
	for pi := 0; pi < len(pathLower) && qi < len(qLower); pi++ {
		if pathLower[pi] == qLower[qi] {
			qi++
			consecutive++
			bonus += consecutive * 3
			if pi == 0 || pathLower[pi-1] == '/' || pathLower[pi-1] == '_' || pathLower[pi-1] == '-' || pathLower[pi-1] == '.' {
				bonus += 10
			}
		} else {
			consecutive = 0
		}
	}
	if qi != len(qLower) {
		return 0
	}
	score := 100 + bonus - len(pathLower)/2
	if score < 1 {
		score = 1
	}
	return score
}

// MARK: - Strictly Read-Only Git Queries

var allowedReadOnlyGitSubcommands = map[string]bool{
	"status":    true,
	"diff":      true,
	"log":       true,
	"show":      true,
	"branch":    true,
	"rev-parse": true,
	"ls-files":  true,
	"blame":     true,
	"grep":      true,
	"tag":       true,
	"stash":     true,
	"shortlog":  true,
	"describe":  true,
	"config":    true,
	"remote":    true,
	"worktree":  true,
}

func tokenizeGitArgs(raw string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hasToken := false

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			hasToken = true
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			hasToken = true
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
			} else if ch == '\\' {
				escaped = true
			} else {
				cur.WriteByte(ch)
			}
			hasToken = true
			continue
		}
		switch ch {
		case ' ', '\t', '\n', '\r':
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		case '\'':
			inSingle = true
			hasToken = true
		case '"':
			inDouble = true
			hasToken = true
		case '\\':
			escaped = true
			hasToken = true
		case '|', '(', ')':
			if isGitRegexOrFormatValueToken(args, cur.String(), hasToken, ch) {
				cur.WriteByte(ch)
				hasToken = true
			} else {
				return nil, errors.New("shell metacharacters are not allowed in git query")
			}
		case ';', '&', '`', '$', '<', '>':
			return nil, errors.New("shell metacharacters are not allowed in git query")
		default:
			cur.WriteByte(ch)
			hasToken = true
		}
	}
	if inSingle || inDouble || escaped {
		return nil, errors.New("unterminated quote or escape in git query")
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args, nil
}

// isGitRegexOrFormatValueToken allows unquoted regex/format alternation and
// grouping characters ('|', '(', ')') strictly inside regex/format option
// values (e.g. --grep=foo|bar, --format=%h(%an)), never as standalone pipes or
// shell operators. Git is executed directly without a shell.
func isGitRegexOrFormatValueToken(prevArgs []string, cur string, hasToken bool, ch byte) bool {
	for _, prefix := range []string{"--grep=", "--author=", "--committer=", "--format=", "--pretty=", "-G", "-S"} {
		if strings.HasPrefix(cur, prefix) {
			return true
		}
	}
	if len(prevArgs) > 0 {
		switch prevArgs[len(prevArgs)-1] {
		case "--grep", "--author", "--committer", "--format", "--pretty", "-G", "-S", "--get-regexp":
			// Reject standalone '|' right after a flag (e.g. "log --grep | cat"),
			// while allowing regex patterns like "log --grep foo|bar" or "(foo|bar)".
			return hasToken || ch == '('
		}
	}
	return false
}

func validateReadOnlyGitArgs(raw string) ([]string, error) {
	tokens, err := tokenizeGitArgs(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if len(tokens) > 0 && tokens[0] == "git" {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return nil, errors.New("empty git query")
	}
	sub := tokens[0]
	if strings.HasPrefix(sub, "-") {
		return nil, errors.New("top-level git flags are not allowed; start with a read-only subcommand (e.g. status, diff, log)")
	}
	if !allowedReadOnlyGitSubcommands[sub] {
		return nil, fmt.Errorf("git subcommand %q is not allowed in read-only batch_search", sub)
	}

	rest := tokens[1:]
	for _, arg := range rest {
		lower := strings.ToLower(arg)
		// Block flags that can invoke external binaries, alter git config, escape cwd, or write files.
		for _, forbiddenPrefix := range []string{
			"--exec-path", "--git-dir", "--work-tree", "--namespace", "--super-prefix",
			"--config-env", "--upload-pack", "--ext-diff", "--textconv", "--output=",
			"--delete", "--force", "--move", "--copy", "--set-upstream", "--unset-upstream",
			"--edit-description", "--create-reflog", "--sign", "--annotate",
		} {
			if lower == forbiddenPrefix || strings.HasPrefix(lower, forbiddenPrefix+"=") || strings.HasPrefix(lower, forbiddenPrefix) && strings.HasSuffix(forbiddenPrefix, "=") {
				return nil, fmt.Errorf("git flag %q is forbidden in read-only mode", arg)
			}
		}
		if arg == "-c" || arg == "-C" || arg == "-o" || arg == "--output" {
			return nil, fmt.Errorf("git flag %q is forbidden in read-only mode", arg)
		}
	}

	// Extra guardrails for dual-mode subcommands (branch, tag, stash).
	switch sub {
	case "branch":
		if err := validateReadOnlyGitBranch(rest); err != nil {
			return nil, err
		}
	case "tag":
		for _, arg := range rest {
			if arg == "-a" || arg == "-s" || arg == "-d" || arg == "-f" || arg == "-m" || arg == "-u" {
				return nil, fmt.Errorf("mutating git tag flag %q is forbidden", arg)
			}
		}
		if len(rest) == 0 {
			rest = []string{"--list"}
		} else if !strings.HasPrefix(rest[0], "-") {
			return nil, errors.New("git tag in batch_search requires --list / -l")
		}
	case "stash":
		if len(rest) == 0 || (rest[0] != "list" && rest[0] != "show") {
			return nil, errors.New("git stash in batch_search only allows 'stash list' or 'stash show'")
		}
	case "config":
		if err := validateReadOnlyGitConfig(rest); err != nil {
			return nil, err
		}
	case "remote":
		if err := validateReadOnlyGitRemote(rest); err != nil {
			return nil, err
		}
	case "worktree":
		if err := validateReadOnlyGitWorktree(rest); err != nil {
			return nil, err
		}
	}

	return append([]string{sub}, rest...), nil
}

func validateReadOnlyGitBranch(rest []string) error {
	valueRequiredFlags := map[string]bool{
		"--format": true,
		"--sort":   true,
	}
	optionalValueFlags := map[string]bool{
		"--contains":    true,
		"--no-contains": true,
		"--merged":      true,
		"--no-merged":   true,
		"--points-at":   true,
		"--abbrev":      true,
		"--color":       true,
		"--column":      true,
	}
	boolFlags := map[string]bool{
		"--list":         true,
		"--all":          true,
		"--remotes":      true,
		"--verbose":      true,
		"--quiet":        true,
		"--show-current": true,
		"--ignore-case":  true,
		"--no-color":     true,
		"--no-column":    true,
		"--no-abbrev":    true,
		"--omit-empty":   true,
	}

	hasListMode := false
	afterDoubleDash := false
	// First pass: validate every flag and detect explicit --list / -l mode.
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if afterDoubleDash {
			continue
		}
		if arg == "--" {
			afterDoubleDash = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			name, _, hasEq := strings.Cut(arg, "=")
			lowerName := strings.ToLower(name)
			if lowerName == "--list" && !hasEq {
				hasListMode = true
				continue
			}
			if hasEq {
				if !valueRequiredFlags[lowerName] && !optionalValueFlags[lowerName] {
					return fmt.Errorf("git branch flag %q is forbidden in read-only mode", arg)
				}
				continue
			}
			if valueRequiredFlags[lowerName] {
				if i+1 >= len(rest) {
					return fmt.Errorf("git branch flag %q requires a value", arg)
				}
				i++
				continue
			}
			if optionalValueFlags[lowerName] || boolFlags[lowerName] {
				continue
			}
			return fmt.Errorf("git branch flag %q is forbidden in read-only mode", arg)
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			for _, ch := range arg[1:] {
				switch ch {
				case 'a', 'r', 'v', 'q', 'i':
				case 'l':
					hasListMode = true
				default:
					return fmt.Errorf("mutating git branch flag %q is forbidden", arg)
				}
			}
		}
	}

	// Second pass: ensure positional tokens only appear as flag values or --list filter patterns.
	afterDoubleDash = false
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		if afterDoubleDash {
			if !hasListMode {
				return errors.New("git branch in batch_search only supports read-only listing flags (e.g. --show-current, -a, -v, --list <pattern>)")
			}
			continue
		}
		if arg == "--" {
			afterDoubleDash = true
			continue
		}
		if strings.HasPrefix(arg, "--") {
			name, _, hasEq := strings.Cut(arg, "=")
			lowerName := strings.ToLower(name)
			if !hasEq && valueRequiredFlags[lowerName] {
				i++
				continue
			}
			if !hasEq && (lowerName == "--contains" || lowerName == "--no-contains" || lowerName == "--merged" || lowerName == "--no-merged" || lowerName == "--points-at") {
				if i+1 < len(rest) && !strings.HasPrefix(rest[i+1], "-") {
					i++
				}
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			continue
		}
		if !hasListMode {
			return errors.New("git branch in batch_search only supports read-only listing flags (e.g. --show-current, -a, -v, --list <pattern>)")
		}
	}
	return nil
}

func validateReadOnlyGitConfig(rest []string) error {
	if len(rest) == 0 {
		return errors.New("git config in batch_search requires a read-only flag (--get, --get-all, --get-regexp, or --list)")
	}
	queryMode := ""
	positional := 0
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch arg {
		case "--get", "--get-all", "--get-regexp", "--list", "-l":
			if queryMode != "" {
				return errors.New("git config in batch_search accepts only one read-only query flag")
			}
			queryMode = arg
		case "--local", "--show-origin", "--show-scope", "--name-only", "--null", "-z",
			"--bool", "--int", "--bool-or-int", "--path", "--fixed-value", "--includes", "--no-includes":
			// Safe read-only modifiers scoped to the repository.
		case "--default":
			if i+1 >= len(rest) {
				return errors.New("git config --default requires a value")
			}
			i++
		default:
			if strings.HasPrefix(arg, "--default=") {
				continue
			}
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("git config flag %q is not allowed in read-only repo-scoped batch_search", arg)
			}
			positional++
		}
	}
	if queryMode == "" {
		return errors.New("git config in batch_search requires a read-only flag (--get, --get-all, --get-regexp, or --list)")
	}
	switch queryMode {
	case "--list", "-l":
		if positional != 0 {
			return errors.New("git config --list does not accept positional arguments")
		}
	case "--get", "--get-all", "--get-regexp":
		if positional < 1 || positional > 2 {
			return fmt.Errorf("git config %s requires 1 or 2 query arguments", queryMode)
		}
	}
	return nil
}

func validateReadOnlyGitRemote(rest []string) error {
	if len(rest) == 0 {
		return nil
	}
	if len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose") {
		return nil
	}
	if rest[0] == "get-url" {
		names := 0
		for _, arg := range rest[1:] {
			switch arg {
			case "--push", "--all":
			default:
				if strings.HasPrefix(arg, "-") {
					return fmt.Errorf("git remote get-url flag %q is not allowed", arg)
				}
				names++
			}
		}
		if names != 1 {
			return errors.New("git remote get-url requires exactly one remote name")
		}
		return nil
	}
	return errors.New("git remote in batch_search only allows 'remote', 'remote -v', or 'remote get-url <name>'")
}

func validateReadOnlyGitWorktree(rest []string) error {
	if len(rest) == 0 || rest[0] != "list" {
		return errors.New("git worktree in batch_search only allows 'worktree list'")
	}
	for _, arg := range rest[1:] {
		switch arg {
		case "--porcelain", "-v", "--verbose", "-z":
		default:
			return fmt.Errorf("git worktree list flag %q is not allowed in read-only batch_search", arg)
		}
	}
	return nil
}

func runFastReadOnlyGit(ctx context.Context, root, pattern string, maxBytes int) (string, bool, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", false, errors.New("invalid_input: git query path must be an existing directory")
	}
	validated, err := validateReadOnlyGitArgs(pattern)
	if err != nil {
		return "", false, fmt.Errorf("permission_denied: %s", err.Error())
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return "", false, errors.New("unavailable: git binary not found")
	}

	hardened := []string{
		"-c", "core.fsmonitor=false",
		"-c", "core.pager=cat",
		"-c", "core.hooksPath=/dev/null",
		"--no-pager",
	}
	switch validated[0] {
	case "diff", "show", "log":
		hardened = append(hardened, validated[0], "--no-ext-diff", "--no-textconv")
		hardened = append(hardened, validated[1:]...)
	case "stash":
		if len(validated) >= 2 && validated[1] == "show" {
			hardened = append(hardened, validated[0], validated[1], "--no-ext-diff", "--no-textconv")
			hardened = append(hardened, validated[2:]...)
		} else {
			hardened = append(hardened, validated...)
		}
	case "config":
		// Enforce --local so repo-scoped git config never reads outside granted roots.
		hasLocal := false
		for _, arg := range validated[1:] {
			if arg == "--local" {
				hasLocal = true
				break
			}
		}
		if hasLocal {
			hardened = append(hardened, validated...)
		} else {
			hardened = append(hardened, "config", "--local")
			hardened = append(hardened, validated[1:]...)
		}
	default:
		hardened = append(hardened, validated...)
	}

	cmd := exec.CommandContext(ctx, gitBin, hardened...)
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin",
		"HOME=" + os.Getenv("HOME"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_PAGER=cat",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", false, errors.New("timeout: git query timed out")
		}
		// git config --get/--get-regexp exits 1 with empty stderr when no key matches.
		var exitErr *exec.ExitError
		if validated[0] == "config" && errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && strings.TrimSpace(stderr.String()) == "" {
			return "", false, nil
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", false, fmt.Errorf("git_failed: %s", compactOneLine(msg, 200))
	}
	out, trunc := truncateFastUTF8(strings.TrimRight(stdout.String(), "\n"), maxBytes)
	return out, trunc, nil
}

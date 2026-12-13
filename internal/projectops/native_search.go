package projectops

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"
)

const maxNativeSearchPattern = 4096

type NativeFind struct {
	Path         string   `json:"path"`
	Entries      []string `json:"entries"`
	LimitReached bool     `json:"limit_reached"`
}

type NativeGrepMatch struct {
	Path   string   `json:"path"`
	Line   int      `json:"line"`
	Text   string   `json:"text"`
	Before []string `json:"before,omitempty"`
	After  []string `json:"after,omitempty"`
}

type NativeGrep struct {
	Path         string            `json:"path"`
	Matches      []NativeGrepMatch `json:"matches"`
	LimitReached bool              `json:"limit_reached"`
}

func compileNativeGlob(pattern string) (*regexp.Regexp, error) {
	if pattern == "" || len(pattern) > maxNativeSearchPattern || strings.ContainsRune(pattern, 0) {
		return nil, ErrInvalidInput
	}
	var out strings.Builder
	out.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					out.WriteString("(?:.*/)?")
				} else {
					out.WriteString(".*")
				}
			} else {
				out.WriteString("[^/]*")
			}
		case '?':
			out.WriteString("[^/]")
		case '[', ']':
			out.WriteByte(pattern[i])
		default:
			out.WriteString(regexp.QuoteMeta(string(pattern[i])))
		}
	}
	out.WriteString("$")
	re, err := regexp.Compile(out.String())
	if err != nil {
		return nil, ErrInvalidInput
	}
	return re, nil
}

func nativeSearchRoot(s *NativeFiles, name string) (string, error) {
	real, err := nativePath(name, false)
	if err != nil {
		return "", err
	}
	if !s.authorized(real) {
		return "", ErrPermission
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", nativeError(err)
	}
	if !info.IsDir() {
		return "", ErrInvalidInput
	}
	return real, nil
}

func skipNativeSearchDir(name string) bool {
	return name == ".git" || name == "node_modules"
}

func hasNativeGlobMeta(s string) bool {
	return strings.ContainsAny(s, "*?[]")
}

// resolveNativeFindScope narrows the WalkDir starting directory and depth for
// slash-containing patterns that start with static literal directory segments.
// It returns possible=false when the static prefix cannot exist inside root
// (missing, non-directory parent, symlinked directory, or skipped directory).
func resolveNativeFindScope(root, pattern string) (walkRoot string, maxDepth int, possible bool) {
	if !strings.Contains(pattern, "/") {
		return root, 0, true
	}
	if strings.HasPrefix(pattern, "/") {
		return "", 0, false
	}
	trailingSlash := strings.HasSuffix(pattern, "/")
	trimmed := strings.TrimSuffix(pattern, "/")
	parts := strings.Split(trimmed, "/")

	prefixParts := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == ".." {
			return "", 0, false
		}
		if seg == "" || seg == "." || hasNativeGlobMeta(seg) {
			break
		}
		prefixParts = append(prefixParts, seg)
	}

	if len(prefixParts) == 0 {
		if !trailingSlash && !strings.Contains(trimmed, "**") {
			return root, len(parts), true
		}
		return root, 0, true
	}

	isDirPrefix := len(prefixParts) < len(parts) || trailingSlash
	cur := root
	var lastInfo os.FileInfo
	for i, seg := range prefixParts {
		if skipNativeSearchDir(seg) {
			return "", 0, false
		}
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				return "", 0, false
			}
			return root, 0, true
		}
		mustBeDir := i < len(prefixParts)-1 || isDirPrefix
		if fi.Mode()&os.ModeSymlink != 0 {
			if mustBeDir {
				return "", 0, false
			}
			// Final literal segment is a symlink itself; walk from its parent or let WalkDir inspect it.
			return root, 0, true
		}
		if mustBeDir && !fi.IsDir() {
			return "", 0, false
		}
		lastInfo = fi
	}

	if len(prefixParts) == len(parts) {
		if !trailingSlash && lastInfo != nil {
			if lastInfo.IsDir() {
				// Exact directory pattern: visit walkRoot itself, skip all children.
				return cur, -1, true
			}
			return cur, 1, true
		}
		return cur, 0, true
	}

	remParts := parts[len(prefixParts):]
	rem := strings.Join(remParts, "/")
	if !trailingSlash && !strings.Contains(rem, "**") {
		return cur, len(remParts), true
	}
	return cur, 0, true
}

// Find walks an authorized canonical root without following directory symlinks.
// It intentionally shares NativeFiles authorization instead of invoking a shell.
func (s *NativeFiles) Find(ctx context.Context, name, pattern string, limit int) (NativeFind, error) {
	if limit == 0 {
		limit = 1000
	}
	if limit < 1 || limit > 10000 {
		return NativeFind{}, ErrInvalidInput
	}
	root, err := nativeSearchRoot(s, name)
	if err != nil {
		return NativeFind{}, err
	}
	matcher, err := compileNativeGlob(pattern)
	if err != nil {
		return NativeFind{}, err
	}
	out := NativeFind{Path: root}
	walkRoot, maxDepth, possible := resolveNativeFindScope(root, pattern)
	if !possible {
		return out, nil
	}
	matchByName := !strings.Contains(pattern, "/")
	rootPrefix := root
	if !strings.HasSuffix(rootPrefix, string(filepath.Separator)) {
		rootPrefix += string(filepath.Separator)
	}
	walkPrefix := walkRoot
	if !strings.HasSuffix(walkPrefix, string(filepath.Separator)) {
		walkPrefix += string(filepath.Separator)
	}
	err = filepath.WalkDir(walkRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			return nil
		}
		if path == root {
			return nil
		}
		if entry.IsDir() && skipNativeSearchDir(entry.Name()) {
			return filepath.SkipDir
		}
		depth := 0
		if maxDepth > 0 && path != walkRoot {
			if strings.HasPrefix(path, walkPrefix) {
				depth = strings.Count(filepath.ToSlash(path[len(walkPrefix):]), "/") + 1
			} else if subRel, relErr := filepath.Rel(walkRoot, path); relErr == nil {
				depth = strings.Count(filepath.ToSlash(subRel), "/") + 1
			}
			if depth > maxDepth {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}
		skipAfterMatch := entry.IsDir() && ((maxDepth < 0 && path == walkRoot) || (maxDepth > 0 && depth >= maxDepth))
		if matchByName && !matcher.MatchString(entry.Name()) {
			if skipAfterMatch {
				return filepath.SkipDir
			}
			return nil
		}
		var rel string
		if strings.HasPrefix(path, rootPrefix) {
			rel = path[len(rootPrefix):]
		} else {
			var relErr error
			rel, relErr = filepath.Rel(root, path)
			if relErr != nil {
				if skipAfterMatch {
					return filepath.SkipDir
				}
				return nil
			}
		}
		rel = filepath.ToSlash(rel)
		if !matchByName && !matcher.MatchString(rel) {
			if skipAfterMatch {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			real, resolveErr := nativePath(path, false)
			if resolveErr != nil || !s.authorized(real) {
				if skipAfterMatch {
					return filepath.SkipDir
				}
				return nil
			}
		}
		if len(out.Entries) >= limit {
			out.LimitReached = true
			return fs.SkipAll
		}
		if entry.IsDir() {
			rel += "/"
		}
		out.Entries = append(out.Entries, rel)
		if skipAfterMatch {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return NativeFind{}, err
		}
		return NativeFind{}, ErrUnavailable
	}
	sort.Slice(out.Entries, func(i, j int) bool { return strings.ToLower(out.Entries[i]) < strings.ToLower(out.Entries[j]) })
	return out, nil
}

// Grep searches bounded regular UTF-8 files under an authorized root. It does
// not follow directory symlinks and skips .git and node_modules.
func (s *NativeFiles) Grep(ctx context.Context, name, pattern, glob string, ignoreCase, literal bool, contextLines, limit int) (NativeGrep, error) {
	if pattern == "" || len(pattern) > maxNativeSearchPattern || contextLines < 0 || contextLines > 20 {
		return NativeGrep{}, ErrInvalidInput
	}
	if limit == 0 {
		limit = 100
	}
	if limit < 1 || limit > 10000 {
		return NativeGrep{}, ErrInvalidInput
	}
	root, err := nativeSearchRoot(s, name)
	if err != nil {
		return NativeGrep{}, err
	}
	if literal {
		pattern = regexp.QuoteMeta(pattern)
	}
	if ignoreCase {
		pattern = "(?i)" + pattern
	}
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return NativeGrep{}, ErrInvalidInput
	}
	var globMatcher *regexp.Regexp
	if glob != "" {
		globMatcher, err = compileNativeGlob(glob)
		if err != nil {
			return NativeGrep{}, err
		}
	}
	out := NativeGrep{Path: root}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			return nil
		}
		if path == root {
			return nil
		}
		if entry.IsDir() {
			if skipNativeSearchDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if globMatcher != nil && !globMatcher.MatchString(rel) && !globMatcher.MatchString(entry.Name()) {
			return nil
		}
		real, pathErr := nativePath(path, false)
		if pathErr != nil || !s.authorized(real) {
			return nil
		}
		dir, base, parentErr := nativeParent(real)
		if parentErr != nil {
			return nil
		}
		snap, readErr := nativeSnapshotAt(dir, base, false)
		_ = dir.Close()
		data := snap.data
		if readErr != nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil
		}
		lines := make([]string, 0, bytesToLineCapacity(len(data)))
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 64*1024), MaxFileBytes)
		for scanner.Scan() {
			lines = append(lines, scanner.Text())
		}
		if scanner.Err() != nil {
			return nil
		}
		for index, line := range lines {
			if !matcher.MatchString(line) {
				continue
			}
			if len(out.Matches) >= limit {
				out.LimitReached = true
				return fs.SkipAll
			}
			start, end := max(0, index-contextLines), min(len(lines), index+contextLines+1)
			match := NativeGrepMatch{Path: rel, Line: index + 1, Text: line}
			match.Before = append(match.Before, lines[start:index]...)
			match.After = append(match.After, lines[index+1:end]...)
			out.Matches = append(out.Matches, match)
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return NativeGrep{}, err
		}
		return NativeGrep{}, ErrUnavailable
	}
	return out, nil
}

func bytesToLineCapacity(size int) int {
	if size <= 0 {
		return 0
	}
	return min(size/40+1, 4096)
}

// Command appcleanup inspects, quarantines, restores and purges stale
// CodeBridge application bundles without ever touching the formal app.
//
// The tool takes an explicit candidate list. It refuses the protected
// /Applications/CodeBridge.app, paths outside the application root, nested
// paths, symlinks, unrelated bundle names, running bundles, and bundles that
// are still referenced by the configured operational roots.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	protectedAppName = "CodeBridge.app"
	manifestName     = ".codebridge-app-cleanup.json"
	maxReferenceFile = 2 << 20
)

var batchNamePattern = regexp.MustCompile(`^\d{8}T\d{6}Z-\d+$`)

type process struct {
	PID     int
	Command string
}

type candidateInfo struct {
	Path         string   `json:"path"`
	Present      bool     `json:"present"`
	SizeBytes    int64    `json:"size_bytes"`
	BundleID     string   `json:"bundle_id,omitempty"`
	ShortVersion string   `json:"short_version,omitempty"`
	BuildVersion string   `json:"build_version,omitempty"`
	Running      bool     `json:"running"`
	RunningPIDs  []int    `json:"running_pids,omitempty"`
	References   []string `json:"references,omitempty"`
}

type manifestEntry struct {
	Original     string `json:"original"`
	Quarantined  string `json:"quarantined"`
	SizeBytes    int64  `json:"size_bytes"`
	BundleID     string `json:"bundle_id,omitempty"`
	ShortVersion string `json:"short_version,omitempty"`
	BuildVersion string `json:"build_version,omitempty"`
}

type manifest struct {
	CreatedAt string          `json:"created_at"`
	Root      string          `json:"root"`
	Entries   []manifestEntry `json:"entries"`
}

type quarantineResult struct {
	Batch     string          `json:"batch,omitempty"`
	Moved     []manifestEntry `json:"moved,omitempty"`
	DryRun    bool            `json:"dry_run"`
	Inspected []candidateInfo `json:"inspected"`
}

type engine struct {
	root           string
	quarantineRoot string
	referenceRoots []string
	ignoreRefs     map[string]bool
	allowRollback  bool

	listProcesses func() ([]process, error)
	rename        func(string, string) error
	removeAll     func(string) error
	lstat         func(string) (os.FileInfo, error)
	stat          func(string) (os.FileInfo, error)
	readFile      func(string) ([]byte, error)
	writeFile     func(string, []byte, os.FileMode) error
	mkdirAll      func(string, os.FileMode) error
	now           func() time.Time
	pid           func() int
}

func newEngine(root, quarantineRoot string, referenceRoots []string) *engine {
	return &engine{
		root:           root,
		quarantineRoot: quarantineRoot,
		referenceRoots: referenceRoots,
		ignoreRefs:     map[string]bool{},
		listProcesses:  defaultProcesses,
		rename:         os.Rename,
		removeAll:      os.RemoveAll,
		lstat:          os.Lstat,
		stat:           os.Stat,
		readFile:       os.ReadFile,
		writeFile:      os.WriteFile,
		mkdirAll:       os.MkdirAll,
		now:            time.Now,
		pid:            os.Getpid,
	}
}

func defaultProcesses() ([]process, error) {
	out, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil {
		return nil, err
	}
	var procs []process
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.IndexByte(line, ' ')
		if idx < 0 {
			continue
		}
		pid, err := strconv.Atoi(line[:idx])
		if err != nil {
			continue
		}
		procs = append(procs, process{PID: pid, Command: strings.TrimSpace(line[idx+1:])})
	}
	return procs, nil
}

func (e *engine) resolve(raw string) (string, error) {
	return e.resolveCandidate(raw, e.allowRollback)
}

func (e *engine) resolveCandidate(raw string, allowRollback bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("candidate path is empty")
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.root, path)
	}
	path = filepath.Clean(path)
	rel, err := filepath.Rel(e.root, path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", raw, err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("candidate %s is outside %s", raw, e.root)
	}
	if strings.ContainsRune(rel, filepath.Separator) {
		return "", fmt.Errorf("candidate %s must be a direct child of %s", raw, e.root)
	}
	base := filepath.Base(path)
	if base == protectedAppName {
		return "", fmt.Errorf("refusing protected formal app %s", path)
	}
	if base == ".CodeBridge.app.previous" && !allowRollback {
		return "", fmt.Errorf("refusing rollback bundle %s without --allow-rollback", path)
	}
	if !allowedCandidateName(base) {
		return "", fmt.Errorf("candidate %q is not a CodeBridge temporary app or rollback bundle", base)
	}
	if info, err := e.lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlink candidate %s", path)
	}
	return path, nil
}

func allowedCandidateName(base string) bool {
	if base == ".CodeBridge.app.previous" {
		return true
	}
	return strings.HasPrefix(base, ".CodeBridge") && strings.HasSuffix(base, ".app")
}

func (e *engine) resolveBatch(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("--batch is required")
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.quarantineRoot, path)
	}
	path = filepath.Clean(path)
	rel, err := filepath.Rel(e.quarantineRoot, path)
	if err != nil {
		return "", fmt.Errorf("resolve batch: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("batch %s is outside %s", raw, e.quarantineRoot)
	}
	if strings.ContainsRune(rel, filepath.Separator) || !batchNamePattern.MatchString(rel) {
		return "", fmt.Errorf("batch %q is not a CodeBridge cleanup batch", rel)
	}
	return path, nil
}

func (e *engine) inspect(raw string) (candidateInfo, error) {
	path, err := e.resolve(raw)
	if err != nil {
		return candidateInfo{}, err
	}
	info := candidateInfo{Path: path}
	fileInfo, err := e.lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return info, nil
	}
	if err != nil {
		return candidateInfo{}, err
	}
	if !fileInfo.IsDir() {
		return candidateInfo{}, fmt.Errorf("candidate %s is not an application directory", path)
	}
	info.Present = true
	info.SizeBytes = dirSize(path)
	info.BundleID, info.ShortVersion, info.BuildVersion = bundleMetadata(e.readFile, path)
	pids, err := e.runningPIDs(path)
	if err != nil {
		return candidateInfo{}, err
	}
	if len(pids) > 0 {
		info.Running = true
		info.RunningPIDs = pids
	}
	refs, err := e.references(path)
	if err != nil {
		return candidateInfo{}, err
	}
	info.References = refs
	return info, nil
}

func (e *engine) runningPIDs(path string) ([]int, error) {
	procs, err := e.listProcesses()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var pids []int
	for _, proc := range procs {
		cmd := strings.TrimSpace(proc.Command)
		if cmd == path || strings.HasPrefix(cmd, path+string(filepath.Separator)) {
			pids = append(pids, proc.PID)
		}
	}
	sort.Ints(pids)
	return pids, nil
}

func (e *engine) references(path string) ([]string, error) {
	base := filepath.Base(path)
	seen := map[string]bool{}
	var found []string
	for _, root := range e.referenceRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		info, err := e.stat(root)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			if e.ignoreRefs[current] {
				return nil
			}
			info, err := entry.Info()
			if err != nil || info.Size() > maxReferenceFile {
				return nil
			}
			data, err := e.readFile(current)
			if err != nil {
				return nil
			}
			if bytes.Contains(data, []byte(path)) || bytes.Contains(data, []byte(base)) {
				if !seen[current] {
					seen[current] = true
					found = append(found, current)
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(found)
	return found, nil
}

func (e *engine) quarantine(rawCandidates []string, dryRun bool) (quarantineResult, error) {
	var infos []candidateInfo
	var present []candidateInfo
	for _, raw := range rawCandidates {
		info, err := e.inspect(raw)
		if err != nil {
			return quarantineResult{}, err
		}
		infos = append(infos, info)
		if info.Present {
			present = append(present, info)
		}
	}
	result := quarantineResult{DryRun: dryRun, Inspected: infos}
	if len(present) == 0 {
		return result, nil
	}
	for _, info := range present {
		if info.Running {
			return quarantineResult{}, fmt.Errorf("%s is running (pids %v)", info.Path, info.RunningPIDs)
		}
		if len(info.References) > 0 {
			return quarantineResult{}, fmt.Errorf("%s is referenced by %v", info.Path, info.References)
		}
	}
	if err := e.requireFormalApp(); err != nil {
		return quarantineResult{}, err
	}
	if dryRun {
		return result, nil
	}

	batchName := e.now().UTC().Format("20060102T150405Z") + "-" + strconv.Itoa(e.pid())
	batch := filepath.Join(e.quarantineRoot, batchName)
	if err := e.mkdirAll(batch, 0o700); err != nil {
		return quarantineResult{}, fmt.Errorf("create quarantine %s: %w", batch, err)
	}
	var moved []manifestEntry
	rollback := func(cause error) error {
		var failures []string
		for i := len(moved) - 1; i >= 0; i-- {
			entry := moved[i]
			if err := e.rename(entry.Quarantined, entry.Original); err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", entry.Original, err))
			}
		}
		if len(failures) == 0 {
			_ = e.removeAll(batch)
			return fmt.Errorf("%w (all moved bundles restored)", cause)
		}
		return fmt.Errorf("%w (rollback failures: %s; quarantine retained at %s)", cause, strings.Join(failures, "; "), batch)
	}
	for _, info := range present {
		entry := manifestEntry{
			Original:     info.Path,
			Quarantined:  filepath.Join(batch, filepath.Base(info.Path)),
			SizeBytes:    info.SizeBytes,
			BundleID:     info.BundleID,
			ShortVersion: info.ShortVersion,
			BuildVersion: info.BuildVersion,
		}
		if err := e.rename(entry.Original, entry.Quarantined); err != nil {
			return quarantineResult{}, rollback(fmt.Errorf("quarantine %s: %w", entry.Original, err))
		}
		moved = append(moved, entry)
	}
	if err := e.requireFormalApp(); err != nil {
		return quarantineResult{}, rollback(err)
	}
	doc := manifest{CreatedAt: e.now().UTC().Format(time.RFC3339), Root: e.root, Entries: moved}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return quarantineResult{}, rollback(err)
	}
	data = append(data, '\n')
	if err := e.writeFile(filepath.Join(batch, manifestName), data, 0o600); err != nil {
		return quarantineResult{}, rollback(fmt.Errorf("write manifest: %w", err))
	}
	result.Batch = batch
	result.Moved = moved
	return result, nil
}

func (e *engine) requireFormalApp() error {
	path := filepath.Join(e.root, protectedAppName)
	info, err := e.stat(path)
	if err != nil {
		return fmt.Errorf("formal app %s is missing: %w", path, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("formal app %s is not a directory", path)
	}
	return nil
}

func (e *engine) restore(rawBatch string) error {
	batch, err := e.resolveBatch(rawBatch)
	if err != nil {
		return err
	}
	data, err := e.readFile(filepath.Join(batch, manifestName))
	if err != nil {
		return fmt.Errorf("read batch manifest: %w", err)
	}
	var doc manifest
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("decode batch manifest: %w", err)
	}
	if doc.Root != e.root {
		return fmt.Errorf("batch root %s does not match %s", doc.Root, e.root)
	}
	for _, entry := range doc.Entries {
		if _, err := e.resolveCandidate(entry.Original, true); err != nil {
			return err
		}
		if _, err := e.stat(entry.Quarantined); err != nil {
			return fmt.Errorf("quarantined bundle missing: %s: %w", entry.Quarantined, err)
		}
		if _, err := e.lstat(entry.Original); err == nil {
			return fmt.Errorf("refusing to overwrite existing %s", entry.Original)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for i, entry := range doc.Entries {
		if err := e.rename(entry.Quarantined, entry.Original); err != nil {
			restored := 0
			for j := i - 1; j >= 0; j-- {
				if err := e.rename(doc.Entries[j].Original, doc.Entries[j].Quarantined); err == nil {
					restored++
				}
			}
			return fmt.Errorf("restore %s: %w (re-quarantined %d bundles)", entry.Original, err, restored)
		}
	}
	return e.removeAll(batch)
}

func (e *engine) purge(rawBatch string) error {
	batch, err := e.resolveBatch(rawBatch)
	if err != nil {
		return err
	}
	if _, err := e.stat(batch); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	info, err := e.stat(filepath.Join(batch, manifestName))
	if err != nil || info.IsDir() {
		return fmt.Errorf("refusing to purge %s without a cleanup manifest", batch)
	}
	return e.removeAll(batch)
}

func bundleMetadata(readFile func(string) ([]byte, error), path string) (id, short, build string) {
	data, err := readFile(filepath.Join(path, "Contents", "Info.plist"))
	if err != nil {
		return "", "", ""
	}
	pattern := regexp.MustCompile(`(?s)<key>(CFBundleIdentifier|CFBundleShortVersionString|CFBundleVersion)</key>\s*<string>([^<]*)</string>`)
	for _, match := range pattern.FindAllStringSubmatch(string(data), -1) {
		switch match[1] {
		case "CFBundleIdentifier":
			id = match[2]
		case "CFBundleShortVersionString":
			short = match[2]
		case "CFBundleVersion":
			build = match[2]
		}
	}
	return id, short, build
}

func dirSize(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(current string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	switch command {
	case "inspect", "quarantine", "restore", "purge":
	default:
		fmt.Fprintf(os.Stderr, "appcleanup: unknown command %q\n", command)
		usage()
		os.Exit(2)
	}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var candidates stringList
	var referenceRoots stringList
	var ignoreRefs stringList
	root := fs.String("root", "/Applications", "application root to clean")
	quarantineRoot := fs.String("quarantine-root", defaultQuarantineRoot(), "directory for cleanup batches")
	batch := fs.String("batch", "", "cleanup batch to restore or purge")
	jsonOut := fs.Bool("json", false, "print JSON")
	dryRun := fs.Bool("dry-run", false, "inspect without moving files")
	allowRollback := fs.Bool("allow-rollback", false, "allow the protected .CodeBridge.app.previous rollback bundle")
	fs.Var(&candidates, "candidate", "explicit app bundle name or absolute path (repeatable)")
	fs.Var(&referenceRoots, "reference-root", "operational root scanned for references (repeatable)")
	fs.Var(&ignoreRefs, "ignore-reference", "file to exclude from reference scanning (repeatable)")
	if len(referenceRoots) == 0 {
		referenceRoots = append(referenceRoots, defaultReferenceRoot())
	}
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}
	e := newEngine(*root, *quarantineRoot, referenceRoots)
	e.allowRollback = *allowRollback
	for _, path := range ignoreRefs {
		absolute, err := filepath.Abs(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "appcleanup:", err)
			os.Exit(2)
		}
		e.ignoreRefs[absolute] = true
	}

	switch command {
	case "inspect":
		if len(candidates) == 0 {
			fmt.Fprintln(os.Stderr, "appcleanup inspect: at least one --candidate is required")
			os.Exit(2)
		}
		var infos []candidateInfo
		for _, raw := range candidates {
			info, err := e.inspect(raw)
			if err != nil {
				fmt.Fprintln(os.Stderr, "appcleanup:", err)
				os.Exit(2)
			}
			infos = append(infos, info)
		}
		printInspected(*jsonOut, infos)
	case "quarantine":
		if len(candidates) == 0 {
			fmt.Fprintln(os.Stderr, "appcleanup quarantine: at least one --candidate is required")
			os.Exit(2)
		}
		result, err := e.quarantine(candidates, *dryRun)
		if err != nil {
			fmt.Fprintln(os.Stderr, "appcleanup:", err)
			os.Exit(1)
		}
		if *jsonOut {
			writeJSON(result)
		} else if result.Batch == "" {
			fmt.Println("nothing to quarantine")
		} else {
			fmt.Printf("quarantined %d bundle(s) in %s\n", len(result.Moved), result.Batch)
		}
	case "restore":
		if err := e.restore(*batch); err != nil {
			fmt.Fprintln(os.Stderr, "appcleanup:", err)
			os.Exit(1)
		}
		fmt.Println("restored", *batch)
	case "purge":
		if err := e.purge(*batch); err != nil {
			fmt.Fprintln(os.Stderr, "appcleanup:", err)
			os.Exit(1)
		}
		fmt.Println("purged", *batch)
	}
}

func printInspected(jsonOut bool, infos []candidateInfo) {
	if jsonOut {
		writeJSON(infos)
		return
	}
	for _, info := range infos {
		state := "absent"
		if info.Present {
			state = fmt.Sprintf("%d bytes, id=%s, version=%s (%s)", info.SizeBytes, info.BundleID, info.ShortVersion, info.BuildVersion)
		}
		fmt.Printf("%s\t%s\n", info.Path, state)
		if info.Running {
			fmt.Printf("  RUNNING pids=%v\n", info.RunningPIDs)
		}
		for _, ref := range info.References {
			fmt.Printf("  REFERENCED BY %s\n", ref)
		}
	}
}

func writeJSON(value any) {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func defaultQuarantineRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "codebridge-app-cleanup")
	}
	return filepath.Join(home, "Library", "Caches", "com.codebridge.app", "app-cleanup")
}

func defaultReferenceRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents")
}

func usage() {
	fmt.Fprint(os.Stderr, `appcleanup — safe cleanup for stale CodeBridge application bundles

usage:
  appcleanup inspect    --candidate <name-or-path> [--candidate ...] [--allow-rollback] [--json]
  appcleanup quarantine --candidate <name-or-path> [--candidate ...] [--allow-rollback] [--dry-run] [--json]
  appcleanup restore    --batch <batch-path>
  appcleanup purge      --batch <batch-path>

The formal CodeBridge.app, paths outside --root, nested paths, symlinks,
unrelated names, running bundles, and referenced bundles are refused.
The .CodeBridge.app.previous rollback bundle additionally requires
--allow-rollback.
`)
}

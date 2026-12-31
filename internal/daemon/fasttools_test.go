package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func setupFastToolsTestEnv(t *testing.T, withFileGrant, withShellGrant bool) (*Daemon, Store, *mcp.ClientSession, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	st, err := OpenRuntimeStore(dbPath)
	if err != nil {
		t.Fatalf("open runtime store: %v", err)
	}

	root := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}

	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = st
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.Enabled = true
		cfg.Tunnel.ControlPlaneTunnelID = "fasttools-owner"
		cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	})

	if withFileGrant {
		if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{
			CallerClass: CallerRemoteAI,
			Roots:       []string{realRoot},
			Actions:     []string{"read", "list", "write", "edit"},
		}); err != nil {
			t.Fatalf("create native file grant: %v", err)
		}
	}
	if withShellGrant {
		if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{
			CallerClass: CallerRemoteAI,
			ConfirmFull: true,
		}); err != nil {
			t.Fatalf("create native shell grant: %v", err)
		}
	}

	token, err := ReadTokenFile(d.Config().Tunnel.TokenFile)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	session := connectTestMCP(t, ctx, d.Config().MCPSocket, token)
	return d, st, session, realRoot
}

func decodeStructured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res == nil {
		t.Fatal("nil CallToolResult")
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content (%s): %v", string(raw), err)
	}
	return out
}

func TestFastToolsRegisteredAndRequireGrants(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, false, false)
	ctx := context.Background()

	names := listToolNames(t, ctx, session)
	nameSet := map[string]bool{}
	for _, n := range names {
		nameSet[n] = true
	}
	for _, want := range []string{"read", "search", "edit", "bash", "shell_wait"} {
		if !nameSet[want] {
			t.Fatalf("expected unified tool %q in tools/list, got %v", want, names)
		}
	}
	for _, legacy := range []string{"read_batch", "quick_outline", "batch_search", "apply_edits", "run_checks", "ls", "find", "grep", "write"} {
		if nameSet[legacy] {
			t.Fatalf("legacy split tool %q must not be exposed separately", legacy)
		}
	}

	// Without grants, all file and shell tools fail closed.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"cwd":   root,
			"files": []map[string]any{{"path": "a.txt"}},
		},
	})
	if err != nil {
		t.Fatalf("read rpc error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected read without grant to return error")
	}
	env := decodeStructured[fastToolErrorEnvelope](t, res)
	if env.Error == nil || env.Error.Reason != "native_files_grant_required" {
		t.Fatalf("unexpected error: %+v", env.Error)
	}

	checksRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":      root,
			"commands": []map[string]any{{"name": "echo", "command": "echo hi"}},
		},
	})
	if err != nil {
		t.Fatalf("bash(commands) rpc error: %v", err)
	}
	if !checksRes.IsError {
		t.Fatalf("expected bash(commands) without shell grant to fail")
	}
	chkOut := decodeStructured[runChecksOutput](t, checksRes)
	if chkOut.Failed != 1 || chkOut.Results[0].Error != "native_shell_grant_required" {
		t.Fatalf("expected native_shell_grant_required, got %+v", chkOut)
	}
}

func TestReadBatchSlicesScopeAndRedaction(t *testing.T) {
	d, st, session, root := setupFastToolsTestEnv(t, true, false)
	d.redactor.register("SUPER_SECRET_TOKEN_XYZ")

	if err := os.WriteFile(filepath.Join(root, "alpha.txt"), []byte("line1\nline2\nsecret=SUPER_SECRET_TOKEN_XYZ\nline4\nline5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "escape.txt")
	if err := os.WriteFile(outside, []byte("forbidden"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "alpha.txt", "start_line": 2, "end_line": 4},
				{"path": "missing.txt"},
				{"path": outside},
			},
		},
	})
	if err != nil {
		t.Fatalf("read batch: %v", err)
	}
	if res.IsError {
		t.Fatalf("expected partial success not IsError, got %+v", res.Content)
	}
	out := decodeStructured[readBatchOutput](t, res)
	if len(out.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(out.Items))
	}
	if out.Items[0].Error != "" || out.Items[0].StartLine != 2 || out.Items[0].EndLine != 4 || out.Items[0].TotalLines != 5 {
		t.Fatalf("unexpected first item: %+v", out.Items[0])
	}
	if strings.Contains(out.Items[0].Content, "SUPER_SECRET_TOKEN_XYZ") {
		t.Fatalf("secret leaked in read output: %q", out.Items[0].Content)
	}
	if !strings.Contains(out.Items[0].Content, "2: line2") || !strings.Contains(out.Items[0].Content, "4: line4") {
		t.Fatalf("missing expected line-numbered content: %q", out.Items[0].Content)
	}
	if !strings.Contains(out.Items[1].Error, "not_found") {
		t.Fatalf("expected not_found on missing file, got %+v", out.Items[1])
	}
	if !strings.Contains(out.Items[2].Error, "permission_denied") {
		t.Fatalf("expected permission_denied for path outside granted root, got %+v", out.Items[2])
	}

	// Verify tool call was persisted in mcp_tool_calls with concise target_summary.
	reader, ok := st.(runtimeInspectorStore)
	if !ok {
		t.Fatalf("store does not implement runtimeInspectorStore")
	}
	page, err := reader.RuntimeToolCalls(ctx, runtime.ToolCallsListArgs{ToolName: "read"}, d.redactor.redact)
	if err != nil {
		t.Fatalf("ListToolCalls: %v", err)
	}
	if len(page.Calls) != 1 || !strings.Contains(page.Calls[0].TargetSummary, "3 files") {
		t.Fatalf("unexpected audited read record: %+v", page.Calls)
	}
}

func TestQuickOutlineMultiLanguageAndSkeleton(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)

	goSrc := `package demo

type Widget struct {
	ID   string
	Name string
}

func (w *Widget) Label(prefix string) string {
	return prefix + ":" + w.Name
}

func Helper() int { return 42 }
`
	swiftSrc := `import Foundation

public struct SampleModel {
    let id: String
    func render() -> String {
        return id
    }
}
`
	pySrc := `class Runner:
    def start(self, x):
        return x + 1

def standalone():
    pass
`
	mdSrc := "# Overview\nSome text\n## Details\nMore text\n"

	for name, body := range map[string]string{
		"demo.go":     goSrc,
		"model.swift": swiftSrc,
		"runner.py":   pySrc,
		"README.md":   mdSrc,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "demo.go"},
				{"path": "model.swift"},
				{"path": "runner.py"},
				{"path": "README.md"},
			},
			"mode": "skeleton",
		},
	})
	if err != nil {
		t.Fatalf("read(skeleton): %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %+v", res.Content)
	}
	out := decodeStructured[quickOutlineOutput](t, res)
	if out.Mode != "skeleton" || len(out.Files) != 4 {
		t.Fatalf("unexpected read(skeleton) output: %+v", out)
	}
	if !strings.Contains(out.Files[0].Text, "func (w *Widget) Label(prefix string) string { ... }") {
		t.Fatalf("expected Go skeleton signature, got: %s", out.Files[0].Text)
	}
	if !strings.Contains(out.Files[1].Text, "SampleModel") || !strings.Contains(out.Files[1].Text, "render") {
		t.Fatalf("expected Swift symbols, got: %s", out.Files[1].Text)
	}
	if !strings.Contains(out.Files[2].Text, "Runner") || !strings.Contains(out.Files[2].Text, "standalone") {
		t.Fatalf("expected Python symbols, got: %s", out.Files[2].Text)
	}
	if !strings.Contains(out.Files[3].Text, "Overview") || !strings.Contains(out.Files[3].Text, "Details") {
		t.Fatalf("expected Markdown headings, got: %s", out.Files[3].Text)
	}
}

func TestBatchSearchParallelAndReadOnlyGitGuardrails(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)

	// Initialize a tiny git repo inside granted root.
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "pkg", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pkg", "auth", "token_checker.go"), []byte("package auth\nfunc CheckToken() bool { return true }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "package-lock.json"), []byte("CheckToken noise lockfile\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("init")
	runGit("add", "pkg/auth/token_checker.go")
	runGit("commit", "-m", "initial commit")

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				{"type": "text", "pattern": "CheckToken"},
				{"type": "regex", "pattern": `func\s+Check\w+`},
				{"type": "glob", "pattern": "**/*.go"},
				{"type": "fuzzy", "pattern": "tokchk"},
				{"type": "git", "pattern": "log -n 1 --oneline"},
				{"type": "git", "pattern": "push origin main"},
				{"type": "git", "pattern": "branch -D main"},
				{"type": "git", "pattern": "-c core.pager=id status"},
				{"type": "git", "pattern": "status; uname"},
			},
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 9 {
		t.Fatalf("expected 9 sections, got %d", len(out.Sections))
	}
	// Q1 text: finds token_checker.go, skips package-lock.json.
	if out.Sections[0].Error != "" || !strings.Contains(out.Sections[0].Output, "token_checker.go") || strings.Contains(out.Sections[0].Output, "package-lock.json") {
		t.Fatalf("unexpected text search section: %+v", out.Sections[0])
	}
	// Q2 regex
	if out.Sections[1].Error != "" || !strings.Contains(out.Sections[1].Output, "CheckToken") {
		t.Fatalf("unexpected regex section: %+v", out.Sections[1])
	}
	// Q3 glob
	if out.Sections[2].Error != "" || !strings.Contains(out.Sections[2].Output, "pkg/auth/token_checker.go") {
		t.Fatalf("unexpected glob section: %+v", out.Sections[2])
	}
	// Q4 fuzzy
	if out.Sections[3].Error != "" || !strings.Contains(out.Sections[3].Output, "token_checker.go") {
		t.Fatalf("unexpected fuzzy section: %+v", out.Sections[3])
	}
	// Q5 read-only git log
	if out.Sections[4].Error != "" || !strings.Contains(out.Sections[4].Output, "initial commit") {
		t.Fatalf("unexpected read-only git section: %+v", out.Sections[4])
	}
	// Q6-Q9 mutating/unsafe git must all be rejected!
	for _, idx := range []int{5, 6, 7, 8} {
		if !strings.Contains(out.Sections[idx].Error, "permission_denied") {
			t.Fatalf("expected section %d (%q) to be rejected with permission_denied, got %+v", idx, out.Sections[idx].Pattern, out.Sections[idx])
		}
	}
}

func TestApplyEditsAtomicBestEffortDryRunAndVerify(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, true)
	fileA := filepath.Join(root, "a.txt")
	fileB := filepath.Join(root, "b.txt")
	if err := os.WriteFile(fileA, []byte("hello world\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("foo\nbar\nfoo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Atomic preflight failure leaves fileA untouched!
	badRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "a.txt", "hunks": []map[string]any{{"target": "hello world", "replacement": "SHOULD NOT COMMIT"}}},
				{"path": "b.txt", "hunks": []map[string]any{{"target": "nonexistent", "replacement": "x"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("edit atomic failure rpc: %v", err)
	}
	if !badRes.IsError {
		t.Fatalf("expected atomic failure IsError")
	}
	gotA, _ := os.ReadFile(fileA)
	if string(gotA) != "hello world\nsecond line\n" {
		t.Fatalf("atomic preflight failed to protect a.txt: %q", string(gotA))
	}

	// 2. Dry-run with diff does not mutate disk.
	dryRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd":     root,
			"dry_run": true,
			"diff":    true,
			"files": []map[string]any{
				{"path": "a.txt", "hunks": []map[string]any{{"old_text": "hello world", "new_text": "hi earth"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("edit dry_run: %v", err)
	}
	dryOut := decodeStructured[applyEditsOutput](t, dryRes)
	if !dryOut.DryRun || dryOut.Applied != 1 || !strings.Contains(dryOut.Files[0].Diff, "+hi earth") {
		t.Fatalf("unexpected dry_run output: %+v", dryOut)
	}
	gotA, _ = os.ReadFile(fileA)
	if string(gotA) != "hello world\nsecond line\n" {
		t.Fatalf("dry_run modified disk: %q", string(gotA))
	}

	// 3. Multi-file commit (edit with line bounds + create new file + inline verify).
	okRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd":    root,
			"diff":   true,
			"verify": "cat a.txt && cat c.txt",
			"files": []map[string]any{
				{"path": "a.txt", "hunks": []map[string]any{{"target": "hello world", "replacement": "hello fast"}}},
				{"path": "b.txt", "hunks": []map[string]any{{"target": "foo", "replacement": "baz", "start_line": 3, "end_line": 3}}},
				{"path": "c.txt", "create": "created ok\n"},
			},
		},
	})
	if err != nil {
		t.Fatalf("edit commit+verify: %v", err)
	}
	if okRes.IsError {
		t.Fatalf("expected edit+verify success, got %+v", okRes.Content)
	}
	okOut := decodeStructured[applyEditsOutput](t, okRes)
	if okOut.Applied != 3 || okOut.Failed != 0 || okOut.Verify == nil || okOut.Verify.ExitCode != 0 {
		t.Fatalf("unexpected edit commit+verify output: %+v", okOut)
	}
	if !strings.Contains(okOut.Verify.Output, "hello fast") || !strings.Contains(okOut.Verify.Output, "created ok") {
		t.Fatalf("unexpected verify output: %q", okOut.Verify.Output)
	}
	gotB, _ := os.ReadFile(fileB)
	if string(gotB) != "foo\nbar\nbaz\n" {
		t.Fatalf("expected line-bounded hunk to replace only line 3, got %q", string(gotB))
	}
}

func TestRunChecksConcurrentCompactAndFailFast(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, true)
	ctx := context.Background()

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":         root,
			"concurrency": 3,
			"output_mode": "compact",
			"commands": []map[string]any{
				{"name": "ci-check", "command": "printf 'line1\\nline2\\nCI=%s\\n' \"$CI\""},
				{"name": "failing-check", "command": "echo 'boom details' >&2; exit 7"},
			},
		},
	})
	if err != nil {
		t.Fatalf("bash(commands): %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected IsError=true when one check fails")
	}
	out := decodeStructured[runChecksOutput](t, res)
	if out.Passed != 1 || out.Failed != 1 {
		t.Fatalf("unexpected pass/fail counts: %+v", out)
	}
	if !out.Results[0].Passed || out.Results[0].Output != "CI=1" {
		t.Fatalf("expected compact passed check to fold to last line CI=1, got %+v", out.Results[0])
	}
	if out.Results[1].Passed || out.Results[1].ExitCode != 7 || !strings.Contains(out.Results[1].Output, "boom details") {
		t.Fatalf("unexpected failed check result: %+v", out.Results[1])
	}

	// Verify fail_fast cancels a slow sibling command promptly.
	start := time.Now()
	ffRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":         root,
			"concurrency": 2,
			"fail_fast":   true,
			"commands": []map[string]any{
				{"name": "fast-fail", "command": "exit 2"},
				{"name": "slow-sibling", "command": "sleep 15"},
			},
		},
	})
	if err != nil {
		t.Fatalf("bash(commands fail_fast): %v", err)
	}
	if time.Since(start) > 6*time.Second {
		t.Fatalf("fail_fast did not cancel slow sibling promptly (%v)", time.Since(start))
	}
	ffOut := decodeStructured[runChecksOutput](t, ffRes)
	if ffOut.Failed != 2 || !ffOut.Results[1].Cancelled {
		t.Fatalf("expected slow sibling cancelled under fail_fast, got %+v", ffOut)
	}
}

func TestApplyEditsBestEffortAndReadOnlyGrantDenied(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	fileA := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(fileA, []byte("alpha\nbeta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// best_effort=true commits valid file even when another file fails.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd":         root,
			"best_effort": true,
			"files": []map[string]any{
				{"path": "keep.txt", "hunks": []map[string]any{{"target": "alpha", "replacement": "ALPHA"}}},
				{"path": "missing.txt", "hunks": []map[string]any{{"target": "x", "replacement": "y"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("edit best_effort: %v", err)
	}
	out := decodeStructured[applyEditsOutput](t, res)
	if out.Applied != 1 || out.Failed != 1 {
		t.Fatalf("expected 1 applied + 1 failed under best_effort, got %+v", out)
	}
	got, _ := os.ReadFile(fileA)
	if string(got) != "ALPHA\nbeta\n" {
		t.Fatalf("expected keep.txt updated under best_effort, got %q", string(got))
	}

	// Read-only grant rejects edit cleanly.
	d2, _, sess2, root2 := setupFastToolsTestEnv(t, false, false)
	if _, err := d2.createNativeFileTrust(nativeFileTrustGrantInput{
		CallerClass: CallerRemoteAI,
		Roots:       []string{root2},
		Actions:     []string{"read", "list"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "ro.txt"), []byte("immutable\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roRes, err := sess2.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd": root2,
			"files": []map[string]any{
				{"path": "ro.txt", "hunks": []map[string]any{{"target": "immutable", "replacement": "mutated"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("edit ro: %v", err)
	}
	if !roRes.IsError {
		t.Fatalf("expected read-only grant to reject edit")
	}
	roOut := decodeStructured[applyEditsOutput](t, roRes)
	if roOut.Applied != 0 || roOut.Failed != 1 || !strings.Contains(roOut.Files[0].Error, "permission_denied") {
		t.Fatalf("expected permission_denied on read-only grant, got %+v", roOut)
	}
}

func TestNativeFileReadToolsRunConcurrentlyUnderRace(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	for i := 0; i < 6; i++ {
		name := filepath.Join(root, fmt.Sprintf("f%d.txt", i))
		if err := os.WriteFile(name, []byte(fmt.Sprintf("content-%d\n", i)), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res *mcp.CallToolResult
			var err error
			switch i % 3 {
			case 0:
				res, err = session.CallTool(ctx, &mcp.CallToolParams{
					Name: "read",
					Arguments: map[string]any{
						"cwd":   root,
						"files": []map[string]any{{"path": fmt.Sprintf("f%d.txt", i%6)}},
					},
				})
			case 1:
				res, err = session.CallTool(ctx, &mcp.CallToolParams{
					Name: "search",
					Arguments: map[string]any{
						"cwd": root,
						"queries": []map[string]any{
							{"type": "text", "pattern": "content-"},
							{"type": "glob", "pattern": "*.txt"},
						},
					},
				})
			default:
				res, err = session.CallTool(ctx, &mcp.CallToolParams{
					Name:      "search",
					Arguments: map[string]any{"type": "ls", "path": root},
				})
			}
			if err != nil {
				errs <- err
				return
			}
			if res.IsError {
				errs <- fmt.Errorf("tool returned error: %+v", res.Content)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent read tool failed: %v", err)
	}
}

func TestBatchSearchGlobAndFuzzyGitignoreFallbackAndCap(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	if err := os.MkdirAll(filepath.Join(root, "bench", "evidence"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("bench/evidence/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := os.WriteFile(filepath.Join(root, "src", "sub", fmt.Sprintf("item_%d.go", i)), []byte("package sub\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "bench", "evidence", "LOCKING_REVIEW.md"), []byte("# Review\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("init")
	runGit("add", ".gitignore", "src")
	runGit("commit", "-m", "seed")

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				{"type": "glob", "pattern": "**/*.go", "max_results": 2},
				{"type": "glob", "pattern": "**/LOCKING_REVIEW.md"},
				{"type": "fuzzy", "pattern": "lockingreview"},
			},
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 3 {
		t.Fatalf("expected 3 sections, got %d", len(out.Sections))
	}
	if !out.Sections[0].Truncated || out.Sections[0].MatchCount != 2 {
		t.Fatalf("expected glob capped at 2 matches, got %+v", out.Sections[0])
	}
	if !strings.Contains(out.Sections[1].Output, "bench/evidence/LOCKING_REVIEW.md") {
		t.Fatalf("expected gitignored glob fallback match, got %+v", out.Sections[1])
	}
	if !strings.Contains(out.Sections[2].Output, "bench/evidence/LOCKING_REVIEW.md") {
		t.Fatalf("expected gitignored fuzzy fallback match, got %+v", out.Sections[2])
	}
}

func TestBatchSearchSingleFileAndGitDiffAndGrepAlternation(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	targetDir := filepath.Join(root, "pkg", "auth")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(targetDir, "token_checker.go")
	if err := os.WriteFile(targetFile, []byte("package auth\nfunc CheckToken() bool { return true }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("init")
	runGit("add", "pkg/auth/token_checker.go")
	runGit("commit", "-m", "initial auth commit")

	// Modify committed file so git diff produces non-empty output (regression test
	// for broken `-c diff.external=` causing external diff failure).
	if err := os.WriteFile(targetFile, []byte("package auth\nfunc CheckToken() bool { return false }\n// needleMarker\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				{"type": "text", "path": "pkg/auth/token_checker.go", "pattern": "needleMarker"},
				{"type": "regex", "path": targetFile, "pattern": `return\s+false`},
				{"type": "text", "path": "pkg/auth/token_checker.go", "pattern": "return", "output_mode": "count"},
				{"type": "git", "pattern": "diff"},
				{"type": "git", "pattern": "log -E --oneline --grep=initial|other"},
				{"type": "git", "pattern": "log -E --oneline --grep=(initial|other)"},
				{"type": "git", "pattern": "status | cat"},
				{"type": "git", "pattern": "log --grep | cat"},
				{"type": "git", "pattern": "log --grep=$(id)"},
			},
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 9 {
		t.Fatalf("expected 9 sections, got %d", len(out.Sections))
	}
	if out.Sections[0].Error != "" || !strings.Contains(out.Sections[0].Output, "needleMarker") {
		t.Fatalf("single-file relative text search failed: %+v", out.Sections[0])
	}
	if out.Sections[1].Error != "" || !strings.Contains(out.Sections[1].Output, "return false") {
		t.Fatalf("single-file absolute regex search failed: %+v", out.Sections[1])
	}
	if out.Sections[2].Error != "" || !strings.Contains(out.Sections[2].Output, "token_checker.go:1") {
		t.Fatalf("single-file count search failed: %+v", out.Sections[2])
	}
	if out.Sections[3].Error != "" || !strings.Contains(out.Sections[3].Output, "+// needleMarker") {
		t.Fatalf("git diff failed on modified file: %+v", out.Sections[3])
	}
	if out.Sections[4].Error != "" || !strings.Contains(out.Sections[4].Output, "initial auth commit") {
		t.Fatalf("git log --grep=A|B failed: %+v", out.Sections[4])
	}
	if out.Sections[5].Error != "" || !strings.Contains(out.Sections[5].Output, "initial auth commit") {
		t.Fatalf("git log -E --grep=(A|B) failed: %+v", out.Sections[5])
	}
	for _, idx := range []int{6, 7, 8} {
		if !strings.Contains(out.Sections[idx].Error, "permission_denied") {
			t.Fatalf("expected unsafe git query %d (%q) to be rejected, got %+v", idx, out.Sections[idx].Pattern, out.Sections[idx])
		}
	}

	// Also exercise the pure-Go single-file fallback directly.
	files := projectops.NewNativeFiles()
	pureOut, count, _, err := runPureGoSingleFileSearch(ctx, files, targetFile, true, "needleMarker", true, 0, "content", 10, 4096)
	if err != nil || count != 1 || !strings.Contains(pureOut, "token_checker.go:3:// needleMarker") {
		t.Fatalf("pure-Go single-file content fallback failed: out=%q count=%d err=%v", pureOut, count, err)
	}
	pureCount, count2, _, err := runPureGoSingleFileSearch(ctx, files, targetFile, false, `return\s+false`, false, 0, "count", 10, 4096)
	if err != nil || count2 != 1 || pureCount != "token_checker.go:1" {
		t.Fatalf("pure-Go single-file count fallback failed: out=%q count=%d err=%v", pureCount, count2, err)
	}
}

func TestRemoteShellWallClockCapKillsRunChecksAndBash(t *testing.T) {
	prevCap := remoteShellMaxWallClock
	remoteShellMaxWallClock = 450 * time.Millisecond
	t.Cleanup(func() { remoteShellMaxWallClock = prevCap })

	d, _, session, root := setupFastToolsTestEnv(t, true, true)
	ctx := context.Background()

	// 1. Remote bash(commands) with a long timeout_sec must stop at remoteShellMaxWallClock,
	// preserving completed check output and marking timed-out checks explicitly.
	start := time.Now()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":         root,
			"concurrency": 2,
			"commands": []map[string]any{
				{"name": "quick-pass", "command": "echo fast_ok", "timeout_sec": 30},
				{"name": "too-slow", "command": "sleep 30", "timeout_sec": 400},
			},
		},
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("bash(commands) transport error: %v", err)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("remote bash(commands) ignored wall-clock cap; elapsed=%v", elapsed)
	}
	checksOut := decodeStructured[runChecksOutput](t, res)
	if !res.IsError || checksOut.Passed != 1 || checksOut.Failed != 1 || len(checksOut.Results) != 2 {
		t.Fatalf("unexpected run_checks outcome: isErr=%v out=%+v", res.IsError, checksOut)
	}
	if !checksOut.Results[0].Passed || !strings.Contains(checksOut.Results[0].Output, "fast_ok") {
		t.Fatalf("expected quick-pass to succeed: %+v", checksOut.Results[0])
	}
	if !checksOut.Results[1].TimedOut || checksOut.Results[1].Error != "remote_deadline_exceeded" {
		t.Fatalf("expected too-slow to hit remote_deadline_exceeded: %+v", checksOut.Results[1])
	}

	// 2. Remote bash with a long timeout must also be capped at remoteShellMaxWallClock.
	startBash := time.Now()
	bashRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":     root,
			"command": "sleep 30",
			"timeout": 400,
		},
	})
	elapsedBash := time.Since(startBash)
	if err != nil {
		t.Fatalf("bash transport error: %v", err)
	}
	if elapsedBash > 4*time.Second {
		t.Fatalf("remote bash ignored wall-clock cap; elapsed=%v", elapsedBash)
	}
	bashOut := decodeStructured[nativeBashOutput](t, bashRes)
	if !bashRes.IsError || !bashOut.TimedOut || bashOut.Error != "command_timed_out" || !strings.Contains(bashOut.Output, "remote wall-clock limit") {
		t.Fatalf("unexpected remote bash cap result: %+v", bashOut)
	}

	// 3. Local MCP callers are NOT restricted by remoteShellMaxWallClock.
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{
		CallerClass: CallerLocalMCP,
		ConfirmFull: true,
	}); err != nil {
		t.Fatalf("grant local shell: %v", err)
	}
	localOut := d.executeNativeBash(ctx, CallerLocalMCP, nativeBashInput{
		Command: "sleep 0.65 && echo local_ok",
		Cwd:     root,
		Timeout: 5,
	})
	if localOut.Error != "" || localOut.TimedOut || !strings.Contains(localOut.Output, "local_ok") {
		t.Fatalf("local shell must not be cut off by remoteShellMaxWallClock: %+v", localOut)
	}
}

func TestNativeMCPToolsClampExcessLimits(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	sample := filepath.Join(root, "sample.txt")
	if err := os.WriteFile(sample, []byte("hello clamp world\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	lsRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{"type": "ls", "path": root, "max_results": 5000},
	})
	if err != nil || lsRes.IsError {
		t.Fatalf("search(ls) with max_results > 500 should clamp and succeed: err=%v res=%+v", err, lsRes)
	}
	readRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"path": sample, "limit": projectops.MaxReadBytes * 4},
	})
	if err != nil || readRes.IsError {
		t.Fatalf("read with limit > MaxReadBytes should clamp and succeed: err=%v res=%+v", err, readRes)
	}
	badRead, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"path": sample, "limit": -1},
	})
	if err != nil || !badRead.IsError {
		t.Fatalf("read with negative limit must still fail: err=%v res=%+v", err, badRead)
	}
}

func TestApplyEditsCreatesMissingParentsAndReportsSkippedCommitFailures(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	ctx := context.Background()

	// 1. Creating multiple files under nested missing parent dirs succeeds in one call.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "docs/reviews/2026/audit.json", "create": `{"status":"ok"}`},
				{"path": "docs/reviews/2026/README.md", "create": "# Audit\n"},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("edit nested create failed: err=%v res=%+v", err, res)
	}
	out := decodeStructured[applyEditsOutput](t, res)
	if out.Applied != 2 || out.Failed != 0 {
		t.Fatalf("unexpected nested create output: %+v", out)
	}
	if raw, err := os.ReadFile(filepath.Join(root, "docs", "reviews", "2026", "audit.json")); err != nil || string(raw) != `{"status":"ok"}` {
		t.Fatalf("created nested file mismatch: err=%v content=%q", err, string(raw))
	}

	// 2. Dry-run preflight rejects out-of-root create paths before commit.
	outside := filepath.Join(t.TempDir(), "nested", "blocked.txt")
	deniedRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd":     root,
			"dry_run": true,
			"files": []map[string]any{
				{"path": outside, "create": "nope"},
			},
		},
	})
	if err != nil || !deniedRes.IsError {
		t.Fatalf("expected dry_run out-of-root create to fail, err=%v res=%+v", err, deniedRes)
	}
	deniedOut := decodeStructured[applyEditsOutput](t, deniedRes)
	if len(deniedOut.Files) != 1 || !strings.Contains(deniedOut.Files[0].Error, "permission_denied") {
		t.Fatalf("expected permission_denied in preflight, got %+v", deniedOut)
	}

	// 3. Commit-phase failure populates remaining planned items cleanly (no empty path/action).
	if goruntime.GOOS == "windows" {
		return
	}
	roDir := filepath.Join(root, "readonly-dir")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Make directory read-only so preflight ValidateCreateTarget passes, then commit Mkdirat/Write fails.
	if err := os.Chmod(roDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })

	abortRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "newsub/first.txt", "create": "first"},
				{"path": "readonly-dir/sub/second.txt", "create": "second"},
				{"path": "newsub/third.txt", "create": "third"},
			},
		},
	})
	if err != nil || !abortRes.IsError {
		t.Fatalf("expected commit failure on read-only dir: err=%v res=%+v", err, abortRes)
	}
	abortOut := decodeStructured[applyEditsOutput](t, abortRes)
	if abortOut.Applied != 0 || abortOut.Failed != 1 || len(abortOut.Files) != 3 {
		t.Fatalf("unexpected commit abort output: %+v", abortOut)
	}
	for i, f := range abortOut.Files {
		if f.Path == "" || f.Action == "" {
			t.Fatalf("file[%d] has blank path or action after commit abort: %+v", i, f)
		}
	}
	if abortOut.Files[0].Action != "skipped" || abortOut.Files[1].Action != "failed" || abortOut.Files[2].Action != "skipped" {
		t.Fatalf("unexpected commit abort actions: %+v", abortOut.Files)
	}
	if strings.Contains(contentText(abortRes.Content), "- : FAILED") {
		t.Fatalf("blank failure line still present in summary: %s", contentText(abortRes.Content))
	}
	// First file and its newly created parent dir should be rolled back.
	if _, err := os.Stat(filepath.Join(root, "newsub", "first.txt")); !os.IsNotExist(err) {
		t.Fatalf("first file was not rolled back: %v", err)
	}
}

func TestReadBatchTailLinesAndNegativeStartLine(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "row-%02d\n", i)
	}
	if err := os.WriteFile(filepath.Join(root, "log.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "log.txt", "tail_lines": 3},
				{"path": "log.txt", "start_line": -2},
				{"path": "log.txt", "tail_lines": 3, "start_line": 1},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("read tail_lines: err=%v res=%+v", err, res)
	}
	out := decodeStructured[readBatchOutput](t, res)
	if len(out.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(out.Items))
	}
	if out.Items[0].Error != "" || out.Items[0].StartLine != 18 || out.Items[0].EndLine != 20 || !strings.Contains(out.Items[0].Content, "18: row-18") || !strings.Contains(out.Items[0].Content, "20: row-20") {
		t.Fatalf("unexpected tail_lines item: %+v", out.Items[0])
	}
	if out.Items[1].Error != "" || out.Items[1].StartLine != 19 || out.Items[1].EndLine != 20 || !strings.Contains(out.Items[1].Content, "19: row-19") {
		t.Fatalf("unexpected negative start_line item: %+v", out.Items[1])
	}
	if !strings.Contains(out.Items[2].Error, "invalid_input") {
		t.Fatalf("expected conflicting tail_lines+start_line to fail with invalid_input, got %+v", out.Items[2])
	}
}

func TestBatchSearchReadOnlyGitConfigAndRemote(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "--local", "user.name", "LocalTester")
	runGit("remote", "add", "origin", "https://example.com/repo.git")

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				{"type": "git", "pattern": "config --get user.name"},
				{"type": "git", "pattern": `config --get-regexp '^remote\.'`},
				{"type": "git", "pattern": "config --get nonexistent.key"},
				{"type": "git", "pattern": "remote -v"},
				{"type": "git", "pattern": "remote get-url origin"},
				// Unsafe / mutating / out-of-repo queries must be rejected:
				{"type": "git", "pattern": "config --global --list"},
				{"type": "git", "pattern": "config -f /etc/hosts --list"},
				{"type": "git", "pattern": "config user.name Hacker"},
				{"type": "git", "pattern": "remote add evil https://evil.example/x.git"},
				{"type": "git", "pattern": "remote show origin"},
			},
		},
	})
	if err != nil {
		t.Fatalf("search git config/remote: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 10 {
		t.Fatalf("expected 10 sections, got %d", len(out.Sections))
	}
	if out.Sections[0].Error != "" || strings.TrimSpace(out.Sections[0].Output) != "LocalTester" {
		t.Fatalf("config --get user.name: %+v", out.Sections[0])
	}
	if out.Sections[1].Error != "" || !strings.Contains(out.Sections[1].Output, "remote.origin.url") {
		t.Fatalf("config --get-regexp: %+v", out.Sections[1])
	}
	if out.Sections[2].Error != "" || out.Sections[2].Output != "" {
		t.Fatalf("missing git config key should return empty output without error: %+v", out.Sections[2])
	}
	if out.Sections[3].Error != "" || !strings.Contains(out.Sections[3].Output, "https://example.com/repo.git") {
		t.Fatalf("remote -v: %+v", out.Sections[3])
	}
	if out.Sections[4].Error != "" || strings.TrimSpace(out.Sections[4].Output) != "https://example.com/repo.git" {
		t.Fatalf("remote get-url origin: %+v", out.Sections[4])
	}
	for _, idx := range []int{5, 6, 7, 8, 9} {
		if !strings.Contains(out.Sections[idx].Error, "permission_denied") {
			t.Fatalf("expected unsafe git query %d (%q) to fail with permission_denied, got %+v", idx, out.Sections[idx].Pattern, out.Sections[idx])
		}
	}
}

func TestNativeBashRemoteOutputFoldingAndMaxOutputBytes(t *testing.T) {
	prev := remoteShellDefaultOutputBytes
	remoteShellDefaultOutputBytes = 2048
	t.Cleanup(func() { remoteShellDefaultOutputBytes = prev })

	_, _, session, root := setupFastToolsTestEnv(t, false, true)
	ctx := context.Background()

	// 1. Default remote soft cap folds > 2048B output with head+tail marker.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":     root,
			"command": `python3 -c 'for i in range(200): print(f"line-{i:03d}-" + "x"*30)'`,
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("bash folded output: err=%v res=%+v", err, res)
	}
	out := decodeStructured[nativeBashOutput](t, res)
	if !out.Truncated || !strings.Contains(out.Output, "... [truncated") || !strings.Contains(out.Output, "line-000-") || !strings.Contains(out.Output, "line-199-") {
		t.Fatalf("expected head+tail folded output, got truncated=%v len=%d output=%q", out.Truncated, len(out.Output), out.Output)
	}

	// 2. Explicit max_output_bytes expands above default soft cap.
	fullRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":              root,
			"command":          `python3 -c 'for i in range(200): print(f"line-{i:03d}-" + "x"*30)'`,
			"max_output_bytes": 16384,
		},
	})
	if err != nil || fullRes.IsError {
		t.Fatalf("bash expanded max_output_bytes: err=%v res=%+v", err, fullRes)
	}
	fullOut := decodeStructured[nativeBashOutput](t, fullRes)
	if fullOut.Truncated || strings.Contains(fullOut.Output, "... [truncated") || !strings.Contains(fullOut.Output, "line-100-") {
		t.Fatalf("expected unfolded output with max_output_bytes=16384, got truncated=%v len=%d", fullOut.Truncated, len(fullOut.Output))
	}

	// 3. Negative max_output_bytes is rejected.
	negRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"cwd":              root,
			"command":          "echo hi",
			"max_output_bytes": -10,
		},
	})
	if err != nil || !negRes.IsError {
		t.Fatalf("expected negative max_output_bytes error: err=%v res=%+v", err, negRes)
	}
}

func TestBatchSearchGlobPrefixPruningAliasesAndDirList(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	outside := t.TempDir()
	outside, _ = filepath.EvalSymlinks(outside)

	for _, rel := range []string{
		"docs/reviews/run1/report.md",
		"docs/reviews/run1/notes.txt",
		"docs/reviews/run1/deep/nested.md",
		"bench/evidence/run1/summary.json",
	} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("needle_alpha "+rel+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("outside secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				// 0: static prefix + depth-1 glob must not return deep/nested.md
				{"type": "glob", "pattern": "docs/reviews/run1/*"},
				// 1: static prefix + recursive glob
				{"type": "glob", "pattern": "docs/reviews/run1/**/*.md"},
				// 2: missing static prefix fast-path returns empty without error
				{"type": "glob", "pattern": "wt/missing-worktree/*"},
				// 3: symlinked prefix directory must not escape root
				{"type": "glob", "pattern": "escape/*"},
				// 4: grep alias -> regex
				{"type": "grep", "pattern": "needle_alpha.*report"},
				// 5: find alias -> glob
				{"type": "find", "pattern": "bench/evidence/run1/*.json"},
				// 6: ls with path only (pattern omitted)
				{"type": "ls", "path": "docs/reviews/run1"},
				// 7: ls with pattern as relative directory path
				{"type": "ls", "pattern": "bench/evidence/run1"},
				// 8: list alias with entry glob filter
				{"type": "list", "path": "docs/reviews/run1", "pattern": "*.md"},
				// 9: ls outside approved root must be denied
				{"type": "ls", "path": outside},
			},
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 10 {
		t.Fatalf("expected 10 sections, got %d", len(out.Sections))
	}

	// 0: depth-1 glob under docs/reviews/run1/*
	if out.Sections[0].Error != "" || !strings.Contains(out.Sections[0].Output, "docs/reviews/run1/report.md") || strings.Contains(out.Sections[0].Output, "deep/nested.md") {
		t.Fatalf("section 0 depth-1 glob unexpected: %+v", out.Sections[0])
	}
	// 1: recursive glob
	if out.Sections[1].Error != "" || !strings.Contains(out.Sections[1].Output, "docs/reviews/run1/deep/nested.md") || !strings.Contains(out.Sections[1].Output, "docs/reviews/run1/report.md") {
		t.Fatalf("section 1 recursive glob unexpected: %+v", out.Sections[1])
	}
	// 2 & 3: missing prefix and symlinked prefix both empty without error
	if out.Sections[2].Error != "" || out.Sections[2].MatchCount != 0 {
		t.Fatalf("section 2 missing prefix unexpected: %+v", out.Sections[2])
	}
	if out.Sections[3].Error != "" || out.Sections[3].MatchCount != 0 || strings.Contains(out.Sections[3].Output, "secret.md") {
		t.Fatalf("section 3 symlink escape unexpected: %+v", out.Sections[3])
	}
	// 4: grep alias normalized to regex
	if out.Sections[4].Error != "" || out.Sections[4].Type != "regex" || !strings.Contains(out.Sections[4].Output, "report.md") {
		t.Fatalf("section 4 grep alias unexpected: %+v", out.Sections[4])
	}
	// 5: find alias normalized to glob
	if out.Sections[5].Error != "" || out.Sections[5].Type != "glob" || !strings.Contains(out.Sections[5].Output, "summary.json") {
		t.Fatalf("section 5 find alias unexpected: %+v", out.Sections[5])
	}
	// 6: ls with path only (directories suffixed with '/')
	if out.Sections[6].Error != "" || out.Sections[6].Type != "ls" || out.Sections[6].Output != "deep/\nnotes.txt\nreport.md" {
		t.Fatalf("section 6 ls unexpected: %+v", out.Sections[6])
	}
	// 7: ls with relative dir in pattern
	if out.Sections[7].Error != "" || out.Sections[7].Output != "summary.json" {
		t.Fatalf("section 7 ls by pattern unexpected: %+v", out.Sections[7])
	}
	// 8: list alias filtered by *.md
	if out.Sections[8].Error != "" || out.Sections[8].Type != "ls" || out.Sections[8].Output != "report.md" {
		t.Fatalf("section 8 filtered ls unexpected: %+v", out.Sections[8])
	}
	// 9: ls outside root denied
	if !strings.Contains(out.Sections[9].Error, "permission_denied") {
		t.Fatalf("section 9 outside ls must be denied, got %+v", out.Sections[9])
	}

	// Verify audit target summary handles ls queries without pattern.
	if got := summarizeToolTarget("search", map[string]any{
		"cwd": root,
		"queries": []any{
			map[string]any{"type": "ls", "path": "docs/reviews/run1"},
			map[string]any{"type": "ls", "path": "bench/evidence/run1"},
		},
	}); !strings.Contains(got, "docs/reviews/run1") || !strings.Contains(got, "bench/evidence/run1") {
		t.Fatalf("summarizeToolTarget(search ls) = %q", got)
	}
}

func TestBatchSearchReadOnlyGitBranchListPatternsAndGuardrails(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	if err := os.WriteFile(filepath.Join(root, "seed.txt"), []byte("seed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("init", "-b", "main")
	runGit("add", "seed.txt")
	runGit("commit", "-m", "initial")
	runGit("branch", "feat-v9-routing")
	runGit("branch", "release-unified-final")

	ctx := context.Background()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				// Allowed read-only branch listing queries:
				{"type": "git", "pattern": "branch --list *v9* *unified-final*"},
				{"type": "git", "pattern": "branch -a --list '*v9*'"},
				{"type": "git", "pattern": "branch -al '*unified*'"},
				{"type": "git", "pattern": "branch --format=%(refname:short) --list 'feat*'"},
				{"type": "git", "pattern": "branch --merged main"},
				// Forbidden / mutating branch queries:
				{"type": "git", "pattern": "branch should-not-create"},
				{"type": "git", "pattern": "branch -d feat-v9-routing"},
				{"type": "git", "pattern": "branch -alD feat-v9-routing"},
				{"type": "git", "pattern": "branch -m feat-v9-routing renamed"},
				{"type": "git", "pattern": "branch --list --track new-branch"},
				{"type": "git", "pattern": "branch -- --list"},
				{"type": "git", "pattern": "branch -"},
			},
		},
	})
	if err != nil {
		t.Fatalf("search git branch: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 12 {
		t.Fatalf("expected 12 sections, got %d", len(out.Sections))
	}
	if out.Sections[0].Error != "" || !strings.Contains(out.Sections[0].Output, "feat-v9-routing") || !strings.Contains(out.Sections[0].Output, "release-unified-final") {
		t.Fatalf("branch --list multi-pattern failed: %+v", out.Sections[0])
	}
	if out.Sections[1].Error != "" || !strings.Contains(out.Sections[1].Output, "feat-v9-routing") {
		t.Fatalf("branch -a --list failed: %+v", out.Sections[1])
	}
	if out.Sections[2].Error != "" || !strings.Contains(out.Sections[2].Output, "release-unified-final") {
		t.Fatalf("branch -al failed: %+v", out.Sections[2])
	}
	if out.Sections[3].Error != "" || strings.TrimSpace(out.Sections[3].Output) != "feat-v9-routing" {
		t.Fatalf("branch --format --list failed: %+v", out.Sections[3])
	}
	if out.Sections[4].Error != "" || !strings.Contains(out.Sections[4].Output, "main") {
		t.Fatalf("branch --merged main failed: %+v", out.Sections[4])
	}
	for idx := 5; idx < 12; idx++ {
		if !strings.Contains(out.Sections[idx].Error, "permission_denied") {
			t.Fatalf("expected mutating git branch query %d (%q) to fail with permission_denied, got %+v", idx, out.Sections[idx].Pattern, out.Sections[idx])
		}
	}
}

func TestReadBatchDeduplicatesIdenticalRangesAndCachesFileReads(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	ctx := context.Background()

	filePath := filepath.Join(root, "sample.txt")
	var content strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&content, "line-%02d payload\n", i)
	}
	if err := os.WriteFile(filePath, []byte(content.String()), 0o600); err != nil {
		t.Fatalf("write sample: %v", err)
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"cwd": root,
			"files": []map[string]any{
				{"path": "sample.txt", "start_line": 1, "end_line": 5},
				{"path": "sample.txt", "start_line": 1, "end_line": 5},
				{"path": "sample.txt", "start_line": 10, "end_line": 12},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("read dedup: err=%v res=%+v", err, res)
	}
	out := decodeStructured[readBatchOutput](t, res)
	if len(out.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(out.Items))
	}
	if !strings.Contains(out.Items[0].Content, "line-01 payload") {
		t.Fatalf("item 0 missing content: %+v", out.Items[0])
	}
	if !strings.Contains(out.Items[1].Content, "duplicate of item #1") {
		t.Fatalf("item 1 should reference duplicate of item #1, got: %+v", out.Items[1])
	}
	if !strings.Contains(out.Items[2].Content, "line-10 payload") || !strings.Contains(out.Items[2].Content, "line-12 payload") {
		t.Fatalf("item 2 missing second slice from cached file: %+v", out.Items[2])
	}
}

func TestBatchSearchGitShorthandsWorktreeListLiteralAliasAndSchema(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("literal [bracket]+ needle\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("init", "-b", "main")
	runGit("add", "guide.md")
	runGit("commit", "-m", "first commit")
	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("literal [bracket]+ needle\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "guide.md")
	runGit("commit", "-m", "second commit")
	if err := os.WriteFile(filepath.Join(root, "guide.md"), []byte("literal [bracket]+ needle\nsecond line\nunstaged edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// Verify search InputSchema exposes field-level descriptions so MCP clients
	// (e.g. Gemini) see supported query types and read-only git pattern syntax.
	listRes, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var searchTool *mcp.Tool
	for _, tool := range listRes.Tools {
		if tool.Name == "search" {
			searchTool = tool
			break
		}
	}
	if searchTool == nil {
		t.Fatal("search tool not registered")
	}
	schemaBytes, err := json.Marshal(searchTool.InputSchema)
	if err != nil {
		t.Fatalf("marshal InputSchema: %v", err)
	}
	schemaStr := string(schemaBytes)
	if !strings.Contains(schemaStr, "git_status") || !strings.Contains(schemaStr, "worktree list") {
		t.Fatalf("search InputSchema missing git guidance descriptions: %s", schemaStr)
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"cwd": root,
			"queries": []map[string]any{
				// 0: bare git_status shorthand (no pattern)
				{"type": "git_status"},
				// 1: bare git_branch shorthand (no pattern)
				{"type": "git_branch"},
				// 2: bare git_log shorthand with max_results=1 (only 1 commit)
				{"type": "git_log", "max_results": 1},
				// 3: git_log shorthand with pattern + quoted format + max_results=1
				{"type": "git_log", "pattern": "--format='%s'", "max_results": 1},
				// 4: git_diff shorthand with --stat
				{"type": "git_diff", "pattern": "--stat"},
				// 5: git_rev_parse shorthand (underscore -> hyphen)
				{"type": "git_rev_parse", "pattern": "--abbrev-ref HEAD"},
				// 6: git_ls_files shorthand
				{"type": "git_ls_files"},
				// 7: bare git_worktree shorthand -> worktree list
				{"type": "git_worktree"},
				// 8: git_worktree with read-only flag -> worktree list --porcelain
				{"type": "git_worktree", "pattern": "--porcelain"},
				// 9: standard type="git" with worktree list
				{"type": "git", "pattern": "worktree list"},
				// 10: literal alias -> text (regex metacharacters matched literally)
				{"type": "literal", "pattern": "[bracket]+"},
				// 11..15: mutating / forbidden shorthands must all be rejected with permission_denied
				{"type": "git_push"},
				{"type": "git_reset", "pattern": "--hard HEAD"},
				{"type": "git_branch", "pattern": "-D main"},
				{"type": "git_worktree", "pattern": "add /tmp/escape"},
				{"type": "git", "pattern": "worktree prune"},
			},
		},
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	out := decodeStructured[batchSearchOutput](t, res)
	if len(out.Sections) != 16 {
		t.Fatalf("expected 16 sections, got %d", len(out.Sections))
	}

	if out.Sections[0].Error != "" || out.Sections[0].Type != "git" || !strings.Contains(out.Sections[0].Output, "guide.md") {
		t.Fatalf("section 0 git_status failed: %+v", out.Sections[0])
	}
	if out.Sections[1].Error != "" || !strings.Contains(out.Sections[1].Output, "main") {
		t.Fatalf("section 1 git_branch failed: %+v", out.Sections[1])
	}
	if out.Sections[2].Error != "" || !strings.Contains(out.Sections[2].Output, "second commit") || strings.Contains(out.Sections[2].Output, "first commit") {
		t.Fatalf("section 2 git_log(max_results=1) unexpected: %+v", out.Sections[2])
	}
	if out.Sections[3].Error != "" || strings.TrimSpace(out.Sections[3].Output) != "second commit" {
		t.Fatalf("section 3 git_log quoted format unexpected: %+v", out.Sections[3])
	}
	if out.Sections[4].Error != "" || !strings.Contains(out.Sections[4].Output, "guide.md") {
		t.Fatalf("section 4 git_diff --stat failed: %+v", out.Sections[4])
	}
	if out.Sections[5].Error != "" || strings.TrimSpace(out.Sections[5].Output) != "main" {
		t.Fatalf("section 5 git_rev_parse failed: %+v", out.Sections[5])
	}
	if out.Sections[6].Error != "" || !strings.Contains(out.Sections[6].Output, "guide.md") {
		t.Fatalf("section 6 git_ls_files failed: %+v", out.Sections[6])
	}
	if out.Sections[7].Error != "" || !strings.Contains(out.Sections[7].Output, "[main]") {
		t.Fatalf("section 7 git_worktree failed: %+v", out.Sections[7])
	}
	if out.Sections[8].Error != "" || !strings.Contains(out.Sections[8].Output, "branch refs/heads/main") {
		t.Fatalf("section 8 git_worktree --porcelain failed: %+v", out.Sections[8])
	}
	if out.Sections[9].Error != "" || !strings.Contains(out.Sections[9].Output, "[main]") {
		t.Fatalf("section 9 git worktree list failed: %+v", out.Sections[9])
	}
	if out.Sections[10].Error != "" || out.Sections[10].Type != "text" || !strings.Contains(out.Sections[10].Output, "[bracket]+") {
		t.Fatalf("section 10 literal alias failed: %+v", out.Sections[10])
	}
	for idx := 11; idx < 16; idx++ {
		if !strings.Contains(out.Sections[idx].Error, "permission_denied") {
			t.Fatalf("expected mutating query %d (%q) to fail with permission_denied, got %+v", idx, out.Sections[idx].Pattern, out.Sections[idx])
		}
	}

	// Verify audit target summary handles bare git_* shorthands without pattern/path.
	if got := summarizeToolTarget("search", map[string]any{
		"cwd": root,
		"queries": []any{
			map[string]any{"type": "git_status"},
			map[string]any{"type": "git_branch"},
		},
	}); !strings.Contains(got, "git_status") || !strings.Contains(got, "git_branch") {
		t.Fatalf("summarizeToolTarget(search git shorthands) = %q", got)
	}
}

func TestFastReadOnlyToolsProjectIDRelativePathsAndConfinement(t *testing.T) {
	d, _, session, grantRoot := setupFastToolsTestEnv(t, true, false)
	ctx := context.Background()

	// Layout inside the granted root:
	//   <grantRoot>/repo/pkg/main.go
	//   <grantRoot>/repo/escape_link.txt -> ../sibling/secret.txt
	//   <grantRoot>/sibling/secret.txt (inside NativeFileGrant, OUTSIDE project!)
	//   <grantRoot>/archived-repo/
	// Outside grantRoot:
	//   <outsideDir>/ungranted-repo/
	projRoot := filepath.Join(grantRoot, "repo")
	pkgDir := filepath.Join(projRoot, "pkg")
	siblingDir := filepath.Join(grantRoot, "sibling")
	archivedRoot := filepath.Join(grantRoot, "archived-repo")
	outsideRoot := t.TempDir()
	if realOutside, err := filepath.EvalSymlinks(outsideRoot); err == nil {
		outsideRoot = realOutside
	}
	for _, dir := range []string{pkgDir, siblingDir, archivedRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	goSrc := "package pkg\n\n// ProjectNeedleToken\nfunc Hello(name string) string {\n\treturn \"hi \" + name\n}\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "main.go"), []byte(goSrc), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siblingDir, "secret.txt"), []byte("sibling-only-content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(siblingDir, "secret.txt"), filepath.Join(projRoot, "escape_link.txt")); err != nil {
		t.Fatal(err)
	}

	// Initialize git repo inside projRoot to verify read-only git sanitization.
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = projRoot
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	runGit("add", "pkg/main.go")
	runGit("commit", "-m", "initial commit")

	// Register active project via MCP project_add.
	addRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_add",
		Arguments: map[string]any{"root": projRoot, "name": "DemoRepo"},
	})
	if err != nil || addRes.IsError {
		t.Fatalf("project_add active: err=%v res=%+v", err, addRes)
	}
	activeProjID := decodeStructured[projectManagementOutput](t, addRes).Project.ProjectID

	// Register and archive a second project.
	archAddRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_add",
		Arguments: map[string]any{"root": archivedRoot, "name": "ArchivedRepo"},
	})
	if err != nil || archAddRes.IsError {
		t.Fatalf("project_add archived: err=%v res=%+v", err, archAddRes)
	}
	archivedProjID := decodeStructured[projectManagementOutput](t, archAddRes).Project.ProjectID
	archRemRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_remove",
		Arguments: map[string]any{"project_id": archivedProjID},
	})
	if err != nil || archRemRes.IsError {
		t.Fatalf("project_remove: err=%v res=%+v", err, archRemRes)
	}

	// Register an ungranted project directly in the runtime store (outside grantRoot).
	adapter, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok {
		t.Fatal("expected runtimeStoreAdapter")
	}
	ungrantedMap, err := adapter.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "UngrantedRepo",
		Roots: []projectRootInput{{Path: outsideRoot, Writable: true}},
	})
	if err != nil {
		t.Fatalf("register ungranted project: %v", err)
	}
	ungrantedProjID, _ := ungrantedMap["project_id"].(string)

	assertNoHostPathLeak := func(label string, res *mcp.CallToolResult) {
		t.Helper()
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				if strings.Contains(tc.Text, projRoot) || strings.Contains(tc.Text, grantRoot) {
					t.Fatalf("%s leaked host path in text content: %s", label, tc.Text)
				}
			}
		}
		if res.StructuredContent != nil {
			if raw, err := json.Marshal(res.StructuredContent); err == nil {
				if strings.Contains(string(raw), projRoot) || strings.Contains(string(raw), grantRoot) {
					t.Fatalf("%s leaked host path in structured content: %s", label, string(raw))
				}
			}
		}
	}

	// 1. project_list(include_paths=false) returns only visible active project without host paths.
	listRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_list",
		Arguments: map[string]any{"include_paths": false},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("project_list include_paths=false: err=%v res=%+v", err, listRes)
	}
	assertNoHostPathLeak("project_list(include_paths=false)", listRes)
	listed := decodeStructured[projectManagementOutput](t, listRes)
	if len(listed.Projects) != 1 || listed.Projects[0].ProjectID != activeProjID || listed.Projects[0].Name != "DemoRepo" || len(listed.Projects[0].Roots) != 0 {
		t.Fatalf("unexpected project_list(include_paths=false) result: %+v", listed.Projects)
	}

	// 2. read with project_id accepts both relative and absolute paths inside the project and returns absolute paths.
	mainPath := filepath.Join(projRoot, "pkg", "main.go")
	rbRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"project_id": activeProjID,
			"files": []map[string]any{
				{"path": "pkg/main.go", "start_line": 1, "end_line": 6},
				{"path": "./pkg/main.go", "start_line": 1, "end_line": 6},
				{"path": "../sibling/secret.txt"},
				{"path": "escape_link.txt"},
				{"path": mainPath, "start_line": 1, "end_line": 6},
				{"path": filepath.Join(siblingDir, "secret.txt")},
			},
		},
	})
	if err != nil || rbRes.IsError {
		t.Fatalf("read project_id: err=%v res=%+v", err, rbRes)
	}
	rbOut := decodeStructured[readBatchOutput](t, rbRes)
	if len(rbOut.Items) != 6 {
		t.Fatalf("read items = %d, want 6", len(rbOut.Items))
	}
	if rbOut.Items[0].Path != mainPath || rbOut.Items[0].Error != "" || !strings.Contains(rbOut.Items[0].Content, "func Hello") {
		t.Fatalf("read item 0 unexpected: %+v", rbOut.Items[0])
	}
	if rbOut.Items[1].Path != mainPath || !strings.Contains(rbOut.Items[1].Content, "duplicate of item #1") {
		t.Fatalf("read item 1 unexpected: %+v", rbOut.Items[1])
	}
	if !strings.Contains(rbOut.Items[2].Error, "path_outside_project") {
		t.Fatalf("read traversal item 2 expected path_outside_project, got %+v", rbOut.Items[2])
	}
	if !strings.Contains(rbOut.Items[3].Error, "permission_denied") {
		t.Fatalf("read symlink escape item 3 expected permission_denied, got %+v", rbOut.Items[3])
	}
	if rbOut.Items[4].Path != mainPath || rbOut.Items[4].Error != "" {
		t.Fatalf("read absolute path inside project item 4 should succeed, got %+v", rbOut.Items[4])
	}
	if !strings.Contains(rbOut.Items[5].Error, "path_outside_project") {
		t.Fatalf("read absolute path outside project item 5 expected path_outside_project, got %+v", rbOut.Items[5])
	}

	rbSubRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"project_id": activeProjID,
			"cwd":        "pkg",
			"files":      []map[string]any{{"path": "main.go"}},
		},
	})
	if err != nil || rbSubRes.IsError {
		t.Fatalf("read project_id + rel cwd: err=%v res=%+v", err, rbSubRes)
	}
	if subOut := decodeStructured[readBatchOutput](t, rbSubRes); len(subOut.Items) != 1 || subOut.Items[0].Path != mainPath {
		t.Fatalf("read rel cwd unexpected: %+v", subOut)
	}

	rbAbsCwdRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"project_id": activeProjID,
			"cwd":        pkgDir,
			"files":      []map[string]any{{"path": "main.go"}},
		},
	})
	if err != nil || rbAbsCwdRes.IsError {
		t.Fatalf("read project_id + abs cwd inside project: err=%v res=%+v", err, rbAbsCwdRes)
	}
	if subOut := decodeStructured[readBatchOutput](t, rbAbsCwdRes); len(subOut.Items) != 1 || subOut.Items[0].Path != mainPath {
		t.Fatalf("read abs cwd unexpected: %+v", subOut)
	}

	// 3. read(mode='skeleton') with project_id returns absolute paths and enforces confinement.
	qoRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read",
		Arguments: map[string]any{
			"project_id": activeProjID,
			"cwd":        "pkg",
			"files": []map[string]any{
				{"path": "main.go"},
				{"path": "../../sibling/secret.txt"},
				{"path": "../escape_link.txt"},
			},
			"mode": "skeleton",
		},
	})
	if err != nil || qoRes.IsError {
		t.Fatalf("read(skeleton) project_id: err=%v res=%+v", err, qoRes)
	}
	qoOut := decodeStructured[quickOutlineOutput](t, qoRes)
	if len(qoOut.Files) != 3 {
		t.Fatalf("read(skeleton) files = %d, want 3", len(qoOut.Files))
	}
	if qoOut.Files[0].Path != mainPath || qoOut.Files[0].Error != "" || !strings.Contains(qoOut.Files[0].Text, "func Hello") {
		t.Fatalf("read(skeleton) file 0 unexpected: %+v", qoOut.Files[0])
	}
	if !strings.Contains(qoOut.Files[1].Error, "path_outside_project") {
		t.Fatalf("read(skeleton) file 1 expected path_outside_project, got %+v", qoOut.Files[1])
	}
	if !strings.Contains(qoOut.Files[2].Error, "permission_denied") {
		t.Fatalf("read(skeleton) symlink escape file 2 expected permission_denied, got %+v", qoOut.Files[2])
	}

	// 4. search with project_id across text, glob, fuzzy, ls, git, and traversal guardrails.
	bsRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"project_id": activeProjID,
			"queries": []map[string]any{
				{"type": "text", "pattern": "ProjectNeedleToken"},
				{"type": "glob", "pattern": "**/*.go"},
				{"type": "fuzzy", "pattern": "main.go"},
				{"type": "ls"},
				{"type": "ls", "path": "pkg"},
				{"type": "git_status"},
				{"type": "git_worktree"},
				{"type": "git_worktree", "pattern": "--porcelain"},
				{"type": "git_rev_parse", "pattern": "--show-toplevel"},
				{"type": "git", "pattern": "config --local --list --show-origin"},
				{"type": "text", "pattern": "sibling", "path": "../sibling"},
				{"type": "text", "pattern": "sibling", "path": "escape_link.txt"},
			},
		},
	})
	if err != nil || bsRes.IsError {
		t.Fatalf("search project_id: err=%v res=%+v", err, bsRes)
	}
	bsOut := decodeStructured[batchSearchOutput](t, bsRes)
	if len(bsOut.Sections) != 12 {
		t.Fatalf("search sections = %d, want 12", len(bsOut.Sections))
	}
	if bsOut.Sections[0].Path != projRoot || !strings.Contains(bsOut.Sections[0].Output, "pkg/main.go") {
		t.Fatalf("section 0 text unexpected: %+v", bsOut.Sections[0])
	}
	if bsOut.Sections[1].Path != projRoot || !strings.Contains(bsOut.Sections[1].Output, "pkg/main.go") {
		t.Fatalf("section 1 glob unexpected: %+v", bsOut.Sections[1])
	}
	if bsOut.Sections[2].Path != projRoot || !strings.Contains(bsOut.Sections[2].Output, "pkg/main.go") {
		t.Fatalf("section 2 fuzzy unexpected: %+v", bsOut.Sections[2])
	}
	if bsOut.Sections[3].Path != projRoot || bsOut.Sections[3].Pattern != projRoot || !strings.Contains(bsOut.Sections[3].Output, "pkg/") {
		t.Fatalf("section 3 bare ls unexpected: %+v", bsOut.Sections[3])
	}
	if bsOut.Sections[4].Path != pkgDir || !strings.Contains(bsOut.Sections[4].Output, "main.go") {
		t.Fatalf("section 4 subdir ls unexpected: %+v", bsOut.Sections[4])
	}
	if bsOut.Sections[5].Path != projRoot || bsOut.Sections[5].Error != "" {
		t.Fatalf("section 5 git_status unexpected: %+v", bsOut.Sections[5])
	}
	if bsOut.Sections[6].Error != "" || !strings.Contains(bsOut.Sections[6].Output, "[main]") {
		t.Fatalf("section 6 git_worktree unexpected: %+v", bsOut.Sections[6])
	}
	if bsOut.Sections[7].Error != "" || !strings.Contains(bsOut.Sections[7].Output, "worktree "+projRoot) {
		t.Fatalf("section 7 git_worktree --porcelain unexpected: %+v", bsOut.Sections[7])
	}
	if bsOut.Sections[8].Error != "" || strings.TrimSpace(bsOut.Sections[8].Output) != projRoot {
		t.Fatalf("section 8 git rev-parse --show-toplevel unexpected: %+v", bsOut.Sections[8])
	}
	if bsOut.Sections[9].Error != "" || !strings.Contains(bsOut.Sections[9].Output, ".git/config") {
		t.Fatalf("section 9 git config --show-origin unexpected: %+v", bsOut.Sections[9])
	}
	if !strings.Contains(bsOut.Sections[10].Error, "permission_denied: path_outside_project") {
		t.Fatalf("section 10 traversal expected permission_denied: path_outside_project, got %+v", bsOut.Sections[10])
	}
	if !strings.Contains(bsOut.Sections[11].Error, "permission_denied: path_outside_project") {
		t.Fatalf("section 11 symlink escape expected permission_denied: path_outside_project, got %+v", bsOut.Sections[11])
	}

	// 5. search with project_id + relative cwd ("pkg") and bare ls defaults to pkgDir.
	bsSubRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "search",
		Arguments: map[string]any{
			"project_id": activeProjID,
			"cwd":        "pkg",
			"queries":    []map[string]any{{"type": "ls"}},
		},
	})
	if err != nil || bsSubRes.IsError {
		t.Fatalf("search rel cwd: err=%v res=%+v", err, bsSubRes)
	}
	if subOut := decodeStructured[batchSearchOutput](t, bsSubRes); len(subOut.Sections) != 1 || subOut.Sections[0].Path != pkgDir || subOut.Sections[0].Pattern != pkgDir {
		t.Fatalf("search rel cwd unexpected: %+v", subOut)
	}

	// 6. Fail-closed project_id / cwd validation errors.
	errCases := []struct {
		name         string
		tool         string
		args         map[string]any
		wantCategory string
		wantReason   string
	}{
		{
			name:         "unknown_project",
			tool:         "read",
			args:         map[string]any{"project_id": "prj_missing", "files": []map[string]any{{"path": "pkg/main.go"}}},
			wantCategory: "not_found",
			wantReason:   "project_not_found",
		},
		{
			name:         "archived_project",
			tool:         "read",
			args:         map[string]any{"project_id": archivedProjID, "path": "main.go", "mode": "outline"},
			wantCategory: "conflict",
			wantReason:   "project_archived",
		},
		{
			name:         "ungranted_project",
			tool:         "search",
			args:         map[string]any{"project_id": ungrantedProjID, "queries": []map[string]any{{"type": "ls"}}},
			wantCategory: "permission_denied",
			wantReason:   "native_files_scope_denied",
		},
		{
			name:         "outside_absolute_cwd_with_project_id",
			tool:         "read",
			args:         map[string]any{"project_id": activeProjID, "cwd": siblingDir, "files": []map[string]any{{"path": "secret.txt"}}},
			wantCategory: "permission_denied",
			wantReason:   "path_outside_project",
		},
		{
			name:         "traversal_cwd_with_project_id",
			tool:         "search",
			args:         map[string]any{"project_id": activeProjID, "cwd": "../sibling", "queries": []map[string]any{{"type": "ls"}}},
			wantCategory: "permission_denied",
			wantReason:   "path_outside_project",
		},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
			if err != nil {
				t.Fatalf("%s rpc error: %v", tc.name, err)
			}
			if !res.IsError {
				t.Fatalf("%s expected IsError=true, got %+v", tc.name, res)
			}
			env := decodeStructured[fastToolErrorEnvelope](t, res)
			if env.Error == nil || env.Error.Category != tc.wantCategory || env.Error.Reason != tc.wantReason {
				t.Fatalf("%s got error %+v, want %s/%s", tc.name, env.Error, tc.wantCategory, tc.wantReason)
			}
		})
	}
}

func TestAllFileAndShellToolsProjectIDRelativePathsAndGuardrails(t *testing.T) {
	d, _, session, grantRoot := setupFastToolsTestEnv(t, true, true)
	ctx := context.Background()

	projRoot := filepath.Join(grantRoot, "repo")
	pkgDir := filepath.Join(projRoot, "pkg")
	siblingDir := filepath.Join(grantRoot, "sibling")
	archivedRoot := filepath.Join(grantRoot, "archived-repo")
	outsideRoot := t.TempDir()
	if realOutside, err := filepath.EvalSymlinks(outsideRoot); err == nil {
		outsideRoot = realOutside
	}
	for _, dir := range []string{pkgDir, siblingDir, archivedRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "main.go"), []byte("package pkg\n\nfunc Greet() string {\n\treturn \"hello\"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siblingDir, "secret.txt"), []byte("sibling-only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(siblingDir, "secret.txt"), filepath.Join(projRoot, "escape_link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(siblingDir, filepath.Join(projRoot, "escape_dir")); err != nil {
		t.Fatal(err)
	}

	addRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_add",
		Arguments: map[string]any{"root": projRoot, "name": "FullRepo"},
	})
	if err != nil || addRes.IsError {
		t.Fatalf("project_add active: err=%v res=%+v", err, addRes)
	}
	projID := decodeStructured[projectManagementOutput](t, addRes).Project.ProjectID

	archAdd, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_add",
		Arguments: map[string]any{"root": archivedRoot, "name": "ArchRepo"},
	})
	if err != nil || archAdd.IsError {
		t.Fatalf("project_add archived: err=%v res=%+v", err, archAdd)
	}
	archivedProjID := decodeStructured[projectManagementOutput](t, archAdd).Project.ProjectID
	if rem, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_remove",
		Arguments: map[string]any{"project_id": archivedProjID},
	}); err != nil || rem.IsError {
		t.Fatalf("project_remove: err=%v res=%+v", err, rem)
	}

	adapter := d.cfg.Store.(*runtimeStoreAdapter)
	ungrantedMap, err := adapter.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "OutsideRepo",
		Roots: []projectRootInput{{Path: outsideRoot, Writable: true}},
	})
	if err != nil {
		t.Fatalf("register outside project: %v", err)
	}
	ungrantedProjID, _ := ungrantedMap["project_id"].(string)

	mainPath := filepath.Join(pkgDir, "main.go")
	createdPath := filepath.Join(pkgDir, "created.txt")
	notePath := filepath.Join(pkgDir, "note.txt")

	// 1. edit(files) with project_id: edit + create + diff + inline verify returning absolute paths.
	aeRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"project_id": projID,
			"diff":       true,
			"verify":     "pwd && cat pkg/created.txt",
			"files": []map[string]any{
				{
					"path": "pkg/main.go",
					"hunks": []map[string]any{
						{"target": `return "hello"`, "replacement": `return "hi"`},
					},
				},
				{
					"path":   "pkg/created.txt",
					"create": "created-in-project\n",
				},
			},
		},
	})
	if err != nil || aeRes.IsError {
		t.Fatalf("edit(files) project_id: err=%v res=%+v", err, aeRes)
	}
	aeOut := decodeStructured[applyEditsOutput](t, aeRes)
	if aeOut.Applied != 2 || aeOut.Failed != 0 || len(aeOut.Files) != 2 {
		t.Fatalf("edit(files) output unexpected: %+v", aeOut)
	}
	if aeOut.Files[0].Path != mainPath || !strings.Contains(aeOut.Files[0].Diff, "--- "+mainPath) {
		t.Fatalf("edit(files) file 0 unexpected: %+v", aeOut.Files[0])
	}
	if aeOut.Files[1].Path != createdPath || aeOut.Files[1].Action != "created" {
		t.Fatalf("edit(files) file 1 unexpected: %+v", aeOut.Files[1])
	}
	if aeOut.Verify == nil || aeOut.Verify.ExitCode != 0 || aeOut.Verify.Cwd != projRoot || !strings.Contains(aeOut.Verify.Output, "created-in-project") {
		t.Fatalf("edit(files) verify unexpected: %+v", aeOut.Verify)
	}

	// edit confinement: traversal & symlink escape fail closed.
	aeEsc, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"project_id":  projID,
			"best_effort": true,
			"files": []map[string]any{
				{"path": "../sibling/secret.txt", "hunks": []map[string]any{{"target": "sibling", "replacement": "x"}}},
				{"path": "escape_link.txt", "hunks": []map[string]any{{"target": "sibling", "replacement": "x"}}},
			},
		},
	})
	if err != nil || !aeEsc.IsError {
		t.Fatalf("edit confinement expected error: err=%v res=%+v", err, aeEsc)
	}
	aeEscOut := decodeStructured[applyEditsOutput](t, aeEsc)
	if !strings.Contains(aeEscOut.Files[0].Error, "path_outside_project") || !strings.Contains(aeEscOut.Files[1].Error, "permission_denied") {
		t.Fatalf("edit confinement errors unexpected: %+v", aeEscOut.Files)
	}

	// 2. bash(commands) with project_id (root + per-command relative and absolute cwd inside project).
	rcRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"project_id":  projID,
			"output_mode": "full",
			"commands": []map[string]any{
				{"name": "root-pwd", "command": "pwd"},
				{"name": "pkg-pwd", "cwd": "pkg", "command": "pwd && ls main.go"},
				{"name": "abs-pkg-pwd", "cwd": pkgDir, "command": "pwd && ls main.go"},
			},
		},
	})
	if err != nil || rcRes.IsError {
		t.Fatalf("bash(commands) project_id: err=%v res=%+v", err, rcRes)
	}
	rcOut := decodeStructured[runChecksOutput](t, rcRes)
	if rcOut.Passed != 3 || rcOut.Failed != 0 || rcOut.Results[0].Cwd != projRoot || rcOut.Results[1].Cwd != pkgDir || rcOut.Results[2].Cwd != pkgDir {
		t.Fatalf("bash(commands) output unexpected: %+v", rcOut)
	}
	if strings.TrimSpace(rcOut.Results[0].Output) != projRoot || !strings.Contains(rcOut.Results[1].Output, "main.go") {
		t.Fatalf("bash(commands) output unexpected: %+v", rcOut.Results)
	}

	// bash(commands) rejects outside absolute cwd or traversal when project_id is set.
	if outRC, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": projID, "cwd": siblingDir, "commands": []map[string]any{{"command": "pwd"}}},
	}); err != nil || !outRC.IsError || decodeStructured[runChecksOutput](t, outRC).Results[0].Error != "path_outside_project" {
		t.Fatalf("bash(commands) outside abs cwd expected path_outside_project: err=%v res=%+v", err, outRC)
	}
	if travRC, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": projID, "commands": []map[string]any{{"cwd": "../sibling", "command": "pwd"}}},
	}); err != nil || !travRC.IsError || decodeStructured[runChecksOutput](t, travRC).Results[0].Error != "path_outside_project" {
		t.Fatalf("bash(commands) traversal expected path_outside_project: err=%v res=%+v", err, travRC)
	}

	// 3. Single-target unified tools (search ls/glob/regex, edit create/hunks, read) with project_id.
	lsRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{"project_id": projID, "type": "ls"},
	})
	if err != nil || lsRes.IsError {
		t.Fatalf("search(ls) project_id: err=%v res=%+v", err, lsRes)
	}
	if lsOut := decodeStructured[batchSearchOutput](t, lsRes); len(lsOut.Sections) != 1 || lsOut.Sections[0].Path != projRoot || !strings.Contains(lsOut.Sections[0].Output, "pkg/") {
		t.Fatalf("search(ls) output unexpected: %+v", lsOut)
	}

	findRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{"project_id": projID, "type": "glob", "pattern": "**/*.go"},
	})
	if err != nil || findRes.IsError {
		t.Fatalf("search(glob) project_id: err=%v res=%+v", err, findRes)
	}
	if fOut := decodeStructured[batchSearchOutput](t, findRes); len(fOut.Sections) != 1 || fOut.Sections[0].Path != projRoot || !strings.Contains(fOut.Sections[0].Output, "pkg/main.go") {
		t.Fatalf("search(glob) output unexpected: %+v", fOut)
	}

	grepRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{"project_id": projID, "pattern": "Greet"},
	})
	if err != nil || grepRes.IsError {
		t.Fatalf("search(default regex) project_id: err=%v res=%+v", err, grepRes)
	}
	if gOut := decodeStructured[batchSearchOutput](t, grepRes); len(gOut.Sections) != 1 || gOut.Sections[0].Type != "regex" || !strings.Contains(gOut.Sections[0].Output, "pkg/main.go") {
		t.Fatalf("search(default regex) output unexpected: %+v", gOut)
	}

	writeRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "edit",
		Arguments: map[string]any{"project_id": projID, "path": "pkg/note.txt", "create": "alpha\n"},
	})
	if err != nil || writeRes.IsError {
		t.Fatalf("edit(create) project_id: err=%v res=%+v", err, writeRes)
	}
	if wOut := decodeStructured[applyEditsOutput](t, writeRes); wOut.Applied != 1 || len(wOut.Files) != 1 || wOut.Files[0].Path != notePath {
		t.Fatalf("edit(create) output unexpected: %+v", wOut)
	}

	editRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "edit",
		Arguments: map[string]any{
			"project_id": projID,
			"path":       "pkg/note.txt",
			"hunks":      []map[string]any{{"target": "alpha", "replacement": "beta"}},
		},
	})
	if err != nil || editRes.IsError {
		t.Fatalf("edit(hunks) project_id: err=%v res=%+v", err, editRes)
	}
	if eOut := decodeStructured[applyEditsOutput](t, editRes); eOut.Applied != 1 || len(eOut.Files) != 1 || eOut.Files[0].Path != notePath {
		t.Fatalf("edit(hunks) output unexpected: %+v", eOut)
	}

	readRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"project_id": projID, "path": notePath},
	})
	if err != nil || readRes.IsError {
		t.Fatalf("read project_id + abs path: err=%v res=%+v", err, readRes)
	}
	if rOut := decodeStructured[readBatchOutput](t, readRes); len(rOut.Items) != 1 || rOut.Items[0].Path != notePath || !strings.Contains(rOut.Items[0].Content, "beta") {
		t.Fatalf("read output unexpected: %+v", rOut)
	}

	// Legacy byte-offset read still works through unified read when offset/limit is set.
	readByteRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"project_id": projID, "path": "pkg/note.txt", "offset": 0, "limit": 100},
	})
	if err != nil || readByteRes.IsError {
		t.Fatalf("read byte pagination: err=%v res=%+v", err, readByteRes)
	}
	if rOut := decodeStructured[nativeFileOutput](t, readByteRes); rOut.Read == nil || rOut.Read.Path != notePath || rOut.Read.Content != "beta\n" {
		t.Fatalf("read byte pagination output unexpected: %+v", rOut)
	}

	// Single-file confinement & validation.
	if travRead, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"project_id": projID, "path": "../sibling/secret.txt"},
	}); err != nil || !travRead.IsError || !strings.Contains(decodeStructured[readBatchOutput](t, travRead).Items[0].Error, "path_outside_project") {
		t.Fatalf("read traversal expected path_outside_project: err=%v res=%+v", err, travRead)
	}
	if symRead, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"project_id": projID, "path": "escape_link.txt"},
	}); err != nil || !symRead.IsError || !strings.Contains(decodeStructured[readBatchOutput](t, symRead).Items[0].Error, "permission_denied") {
		t.Fatalf("read symlink escape expected permission_denied: err=%v res=%+v", err, symRead)
	}
	if ungrLs, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{"project_id": ungrantedProjID, "type": "ls"},
	}); err != nil || !ungrLs.IsError || decodeStructured[fastToolErrorEnvelope](t, ungrLs).Error.Reason != "native_files_scope_denied" {
		t.Fatalf("search(ls) ungranted project expected native_files_scope_denied: err=%v res=%+v", err, ungrLs)
	}
	if emptySearch, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{},
	}); err != nil || !emptySearch.IsError || decodeStructured[fastToolErrorEnvelope](t, emptySearch).Error.Category != "invalid_input" {
		t.Fatalf("empty search without query params expected invalid_input: err=%v res=%+v", err, emptySearch)
	}

	// 4. bash (sync + async + shell_wait) with project_id (both relative and absolute cwd inside project).
	bashSync, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": projID, "cwd": "pkg", "command": "pwd && cat note.txt"},
	})
	if err != nil || bashSync.IsError {
		t.Fatalf("bash sync project_id: err=%v res=%+v", err, bashSync)
	}
	if bOut := decodeStructured[nativeBashOutput](t, bashSync); bOut.ExitCode != 0 || bOut.Cwd != pkgDir || !strings.Contains(bOut.Output, "beta") {
		t.Fatalf("bash sync output unexpected: %+v", bOut)
	}

	bashAbsCwd, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": projID, "cwd": pkgDir, "command": "pwd && cat note.txt"},
	})
	if err != nil || bashAbsCwd.IsError {
		t.Fatalf("bash sync project_id + abs cwd: err=%v res=%+v", err, bashAbsCwd)
	}
	if bOut := decodeStructured[nativeBashOutput](t, bashAbsCwd); bOut.ExitCode != 0 || bOut.Cwd != pkgDir || !strings.Contains(bOut.Output, "beta") {
		t.Fatalf("bash abs cwd output unexpected: %+v", bOut)
	}

	bashAsync, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": projID, "cwd": "pkg", "command": "pwd && echo async-ok", "async": true},
	})
	if err != nil || bashAsync.IsError {
		t.Fatalf("bash async project_id: err=%v res=%+v", err, bashAsync)
	}
	bAsyncOut := decodeStructured[nativeBashOutput](t, bashAsync)
	if !bAsyncOut.Backgrounded || bAsyncOut.JobID == "" || bAsyncOut.Cwd != pkgDir {
		t.Fatalf("bash async start unexpected: %+v", bAsyncOut)
	}

	waitRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "shell_wait",
		Arguments: map[string]any{"job_id": bAsyncOut.JobID, "max_wait_seconds": 10},
	})
	if err != nil || waitRes.IsError {
		t.Fatalf("shell_wait project_id: err=%v res=%+v", err, waitRes)
	}
	wJobOut := decodeStructured[shellWaitOutput](t, waitRes)
	if wJobOut.Status != "delivered" || len(wJobOut.DeliveredJobs) != 1 || wJobOut.DeliveredJobs[0].Cwd != pkgDir || !strings.Contains(wJobOut.DeliveredJobs[0].Output, "async-ok") {
		t.Fatalf("shell_wait output unexpected: %+v", wJobOut)
	}

	// bash confinement: traversal, symlink dir escape, archived project, outside absolute cwd.
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{name: "traversal_cwd", args: map[string]any{"project_id": projID, "cwd": "../sibling", "command": "pwd"}, want: "path_outside_project"},
		{name: "symlink_cwd", args: map[string]any{"project_id": projID, "cwd": "escape_dir", "command": "pwd"}, want: "path_outside_project"},
		{name: "archived_project", args: map[string]any{"project_id": archivedProjID, "command": "pwd"}, want: "project_archived"},
		{name: "outside_absolute_cwd", args: map[string]any{"project_id": projID, "cwd": siblingDir, "command": "pwd"}, want: "path_outside_project"},
		{name: "missing_project_and_cwd", args: map[string]any{"command": "pwd"}, want: "absolute_cwd_required"},
	} {
		t.Run("bash_"+tc.name, func(t *testing.T) {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "bash", Arguments: tc.args})
			if err != nil {
				t.Fatalf("bash %s rpc: %v", tc.name, err)
			}
			if !res.IsError {
				t.Fatalf("bash %s expected error", tc.name)
			}
			if got := decodeStructured[nativeBashOutput](t, res).Error; got != tc.want {
				t.Fatalf("bash %s error = %q, want %q", tc.name, got, tc.want)
			}
		})
	}

	// Verify audit target summaries work cleanly with project_id.
	if got := summarizeToolTarget("bash", map[string]any{"project_id": projID, "cwd": "pkg", "command": "go test ./..."}); !strings.Contains(got, projID+"/pkg") {
		t.Fatalf("summarizeToolTarget(bash project_id) = %q", got)
	}
	if got := summarizeToolTarget("search", map[string]any{"project_id": projID, "type": "ls"}); !strings.Contains(got, projID) {
		t.Fatalf("summarizeToolTarget(search ls project_id) = %q", got)
	}
}

func TestUnifiedToolsSingleBatchAndMutualExclusion(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, true)
	ctx := context.Background()

	if err := os.WriteFile(filepath.Join(root, "alpha.go"), []byte("package demo\n\nfunc Alpha() int {\n\treturn 1\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Single-file read outline mode works with flat top-level path.
	outlineRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"cwd": root, "path": "alpha.go", "mode": "outline"},
	})
	if err != nil || outlineRes.IsError {
		t.Fatalf("read single outline: err=%v res=%+v", err, outlineRes)
	}
	if out := decodeStructured[quickOutlineOutput](t, outlineRes); out.Mode != "outline" || len(out.Files) != 1 || !strings.Contains(out.Files[0].Text, "Alpha") {
		t.Fatalf("read single outline unexpected: %+v", out)
	}

	// Single-file search on one file with cwd succeeds (eliminating legacy grep/cwd mismatch).
	singleSearchRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "search",
		Arguments: map[string]any{"cwd": root, "path": "alpha.go", "pattern": `func\s+Alpha`},
	})
	if err != nil || singleSearchRes.IsError {
		t.Fatalf("search single file with cwd: err=%v res=%+v", err, singleSearchRes)
	}
	if sOut := decodeStructured[batchSearchOutput](t, singleSearchRes); len(sOut.Sections) != 1 || !strings.Contains(sOut.Sections[0].Output, "func Alpha") {
		t.Fatalf("search single file unexpected: %+v", sOut)
	}

	// Mutual exclusion guards across all 4 unified tools.
	invalidCases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"read_empty", "read", map[string]any{"cwd": root}},
		{"read_path_and_files", "read", map[string]any{"cwd": root, "path": "alpha.go", "files": []map[string]any{{"path": "alpha.go"}}}},
		{"read_files_with_top_start_line", "read", map[string]any{"cwd": root, "start_line": 1, "files": []map[string]any{{"path": "alpha.go"}}}},
		{"read_outline_with_start_line", "read", map[string]any{"cwd": root, "path": "alpha.go", "mode": "outline", "start_line": 1}},
		{"read_outline_file_item_range", "read", map[string]any{"cwd": root, "mode": "outline", "files": []map[string]any{{"path": "alpha.go", "start_line": 1}}}},
		{"read_offset_and_start_line", "read", map[string]any{"cwd": root, "path": "alpha.go", "offset": 0, "limit": 10, "start_line": 1}},
		{"search_single_and_queries", "search", map[string]any{"cwd": root, "pattern": "Alpha", "queries": []map[string]any{{"type": "text", "pattern": "Alpha"}}}},
		{"edit_empty", "edit", map[string]any{"cwd": root}},
		{"edit_path_and_files", "edit", map[string]any{"cwd": root, "path": "alpha.go", "files": []map[string]any{{"path": "alpha.go", "hunks": []map[string]any{{"target": "1", "replacement": "2"}}}}}},
		{"edit_files_with_top_hunks", "edit", map[string]any{"cwd": root, "hunks": []map[string]any{{"target": "1", "replacement": "2"}}, "files": []map[string]any{{"path": "alpha.go", "hunks": []map[string]any{{"target": "1", "replacement": "2"}}}}}},
		{"bash_empty", "bash", map[string]any{"cwd": root}},
		{"bash_command_and_commands", "bash", map[string]any{"cwd": root, "command": "echo hi", "commands": []map[string]any{{"command": "echo hi"}}}},
		{"bash_commands_with_async", "bash", map[string]any{"cwd": root, "async": true, "commands": []map[string]any{{"command": "echo hi"}}}},
		{"bash_command_with_fail_fast", "bash", map[string]any{"cwd": root, "command": "echo hi", "fail_fast": true}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: tc.args})
			if err != nil {
				t.Fatalf("%s rpc error: %v", tc.name, err)
			}
			if !res.IsError {
				t.Fatalf("%s expected IsError=true, got %+v", tc.name, res)
			}
			env := decodeStructured[fastToolErrorEnvelope](t, res)
			if env.Error == nil || env.Error.Category != "invalid_input" {
				t.Fatalf("%s expected invalid_input, got %+v", tc.name, env.Error)
			}
		})
	}
}

func TestNativeBashProjectIDDoesNotProbeBeforeAuthorityAndRespectsProjectSandbox(t *testing.T) {
	d, _, session, grantRoot := setupFastToolsTestEnv(t, true, false)
	ctx := context.Background()

	// Without Shell Access, calling bash with an unknown project_id must fail with
	// native_shell_grant_required (never probing the project registry first).
	noGrantRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": "prj_missing", "command": "pwd"},
	})
	if err != nil || !noGrantRes.IsError {
		t.Fatalf("expected error without shell grant: err=%v res=%+v", err, noGrantRes)
	}
	if got := decodeStructured[nativeBashOutput](t, noGrantRes).Error; got != "native_shell_grant_required" {
		t.Fatalf("shell probed project before authority: error=%q", got)
	}

	// Create two projects: allowedProj inside grantRoot, deniedProj outside.
	allowedRoot := filepath.Join(grantRoot, "allowed")
	if err := os.MkdirAll(allowedRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideRoot := t.TempDir()
	if realOut, err := filepath.EvalSymlinks(outsideRoot); err == nil {
		outsideRoot = realOut
	}
	adapter := d.cfg.Store.(*runtimeStoreAdapter)
	allowedMap, err := adapter.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "AllowedProj",
		Roots: []projectRootInput{{Path: allowedRoot, Writable: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	deniedMap, err := adapter.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "DeniedProj",
		Roots: []projectRootInput{{Path: outsideRoot, Writable: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	allowedID, _ := allowedMap["project_id"].(string)
	deniedID, _ := deniedMap["project_id"].(string)

	// Grant project-scoped (sandboxed) Shell Access ONLY to allowedRoot.
	principalID, principalLabel, err := d.resolvePrincipal(ctx, CallerRemoteAI)
	if err != nil {
		t.Fatalf("resolvePrincipal: %v", err)
	}
	if _, err := adapter.CreateNativeShellGrant(NativeShellGrant{
		CallerClass:    CallerRemoteAI,
		PrincipalID:    principalID,
		PrincipalLabel: principalLabel,
		Scope:          "project",
		Roots:          []string{allowedRoot},
	}); err != nil {
		t.Fatalf("create project-scoped shell grant: %v", err)
	}

	// Sandboxed bash on allowedID succeeds and returns absolute cwd.
	okRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": allowedID, "command": "echo sandbox-ok"},
	})
	if err != nil || okRes.IsError {
		t.Fatalf("sandboxed bash on allowed project failed: err=%v res=%+v", err, okRes)
	}
	if out := decodeStructured[nativeBashOutput](t, okRes); out.Cwd != allowedRoot || !strings.Contains(out.Output, "sandbox-ok") {
		t.Fatalf("sandboxed bash unexpected output: %+v", out)
	}

	// Sandboxed bash on deniedID fails closed with native_shell_scope_denied.
	denyRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "bash",
		Arguments: map[string]any{"project_id": deniedID, "command": "pwd"},
	})
	if err != nil || !denyRes.IsError {
		t.Fatalf("sandboxed bash on denied project expected error: err=%v res=%+v", err, denyRes)
	}
	if got := decodeStructured[nativeBashOutput](t, denyRes).Error; got != "native_shell_scope_denied" {
		t.Fatalf("sandboxed bash on denied project error = %q, want native_shell_scope_denied", got)
	}
}

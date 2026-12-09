package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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
	for _, want := range []string{"read_batch", "quick_outline", "batch_search", "apply_edits", "run_checks"} {
		if !nameSet[want] {
			t.Fatalf("expected fast tool %q in tools/list, got %v", want, names)
		}
	}

	// Without grants, all file and shell batch tools fail closed.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "read_batch",
		Arguments: map[string]any{
			"cwd":   root,
			"items": []map[string]any{{"path": "a.txt"}},
		},
	})
	if err != nil {
		t.Fatalf("read_batch rpc error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected read_batch without grant to return error")
	}
	env := decodeStructured[fastToolErrorEnvelope](t, res)
	if env.Error == nil || env.Error.Reason != "native_files_grant_required" {
		t.Fatalf("unexpected error: %+v", env.Error)
	}

	checksRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "run_checks",
		Arguments: map[string]any{
			"cwd":      root,
			"commands": []map[string]any{{"name": "echo", "command": "echo hi"}},
		},
	})
	if err != nil {
		t.Fatalf("run_checks rpc error: %v", err)
	}
	if !checksRes.IsError {
		t.Fatalf("expected run_checks without shell grant to fail")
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
		Name: "read_batch",
		Arguments: map[string]any{
			"cwd": root,
			"items": []map[string]any{
				{"path": "alpha.txt", "start_line": 2, "end_line": 4},
				{"path": "missing.txt"},
				{"path": outside},
			},
		},
	})
	if err != nil {
		t.Fatalf("read_batch: %v", err)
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
		t.Fatalf("secret leaked in read_batch output: %q", out.Items[0].Content)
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
	page, err := reader.RuntimeToolCalls(ctx, runtime.ToolCallsListArgs{ToolName: "read_batch"}, d.redactor.redact)
	if err != nil {
		t.Fatalf("ListToolCalls: %v", err)
	}
	if len(page.Calls) != 1 || !strings.Contains(page.Calls[0].TargetSummary, "3 files") {
		t.Fatalf("unexpected audited read_batch record: %+v", page.Calls)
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
		Name: "quick_outline",
		Arguments: map[string]any{
			"cwd":   root,
			"paths": []string{"demo.go", "model.swift", "runner.py", "README.md"},
			"mode":  "skeleton",
		},
	})
	if err != nil {
		t.Fatalf("quick_outline: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected error: %+v", res.Content)
	}
	out := decodeStructured[quickOutlineOutput](t, res)
	if out.Mode != "skeleton" || len(out.Files) != 4 {
		t.Fatalf("unexpected quick_outline output: %+v", out)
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
		Name: "batch_search",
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
		t.Fatalf("batch_search: %v", err)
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd": root,
			"edits": []map[string]any{
				{"path": "a.txt", "hunks": []map[string]any{{"target": "hello world", "replacement": "SHOULD NOT COMMIT"}}},
				{"path": "b.txt", "hunks": []map[string]any{{"target": "nonexistent", "replacement": "x"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("apply_edits atomic failure rpc: %v", err)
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd":     root,
			"dry_run": true,
			"diff":    true,
			"edits": []map[string]any{
				{"path": "a.txt", "hunks": []map[string]any{{"old_text": "hello world", "new_text": "hi earth"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("apply_edits dry_run: %v", err)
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd":    root,
			"diff":   true,
			"verify": "cat a.txt && cat c.txt",
			"edits": []map[string]any{
				{"path": "a.txt", "hunks": []map[string]any{{"target": "hello world", "replacement": "hello fast"}}},
				{"path": "b.txt", "hunks": []map[string]any{{"target": "foo", "replacement": "baz", "start_line": 3, "end_line": 3}}},
				{"path": "c.txt", "create": "created ok\n"},
			},
		},
	})
	if err != nil {
		t.Fatalf("apply_edits commit+verify: %v", err)
	}
	if okRes.IsError {
		t.Fatalf("expected apply_edits+verify success, got %+v", okRes.Content)
	}
	okOut := decodeStructured[applyEditsOutput](t, okRes)
	if okOut.Applied != 3 || okOut.Failed != 0 || okOut.Verify == nil || okOut.Verify.ExitCode != 0 {
		t.Fatalf("unexpected apply_edits commit+verify output: %+v", okOut)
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
		Name: "run_checks",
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
		t.Fatalf("run_checks: %v", err)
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
		Name: "run_checks",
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
		t.Fatalf("run_checks fail_fast: %v", err)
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd":         root,
			"best_effort": true,
			"edits": []map[string]any{
				{"path": "keep.txt", "hunks": []map[string]any{{"target": "alpha", "replacement": "ALPHA"}}},
				{"path": "missing.txt", "hunks": []map[string]any{{"target": "x", "replacement": "y"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("apply_edits best_effort: %v", err)
	}
	out := decodeStructured[applyEditsOutput](t, res)
	if out.Applied != 1 || out.Failed != 1 {
		t.Fatalf("expected 1 applied + 1 failed under best_effort, got %+v", out)
	}
	got, _ := os.ReadFile(fileA)
	if string(got) != "ALPHA\nbeta\n" {
		t.Fatalf("expected keep.txt updated under best_effort, got %q", string(got))
	}

	// Read-only grant rejects apply_edits cleanly.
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd": root2,
			"edits": []map[string]any{
				{"path": "ro.txt", "hunks": []map[string]any{{"target": "immutable", "replacement": "mutated"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("apply_edits ro: %v", err)
	}
	if !roRes.IsError {
		t.Fatalf("expected read-only grant to reject apply_edits")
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
					Name: "read_batch",
					Arguments: map[string]any{
						"cwd":   root,
						"items": []map[string]any{{"path": fmt.Sprintf("f%d.txt", i%6)}},
					},
				})
			case 1:
				res, err = session.CallTool(ctx, &mcp.CallToolParams{
					Name: "batch_search",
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
					Name:      "ls",
					Arguments: map[string]any{"path": root},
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
		Name: "batch_search",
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
		t.Fatalf("batch_search: %v", err)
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

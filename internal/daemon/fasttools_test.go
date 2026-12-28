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
		Name: "batch_search",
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
		t.Fatalf("batch_search: %v", err)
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

	// 1. Remote run_checks with a long timeout_sec must stop at remoteShellMaxWallClock,
	// preserving completed check output and marking timed-out checks explicitly.
	start := time.Now()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "run_checks",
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
		t.Fatalf("run_checks transport error: %v", err)
	}
	if elapsed > 4*time.Second {
		t.Fatalf("remote run_checks ignored wall-clock cap; elapsed=%v", elapsed)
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
		Name:      "ls",
		Arguments: map[string]any{"path": root, "limit": 5000},
	})
	if err != nil || lsRes.IsError {
		t.Fatalf("ls with limit > 1000 should clamp and succeed: err=%v res=%+v", err, lsRes)
	}
	readRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"path": sample, "limit": projectops.MaxReadBytes * 4},
	})
	if err != nil || readRes.IsError {
		t.Fatalf("read with limit > MaxReadBytes should clamp and succeed: err=%v res=%+v", err, readRes)
	}
	badLS, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "ls",
		Arguments: map[string]any{"path": root, "limit": -1},
	})
	if err != nil || !badLS.IsError {
		t.Fatalf("ls with negative limit must still fail: err=%v res=%+v", err, badLS)
	}
}

func TestApplyEditsCreatesMissingParentsAndReportsSkippedCommitFailures(t *testing.T) {
	_, _, session, root := setupFastToolsTestEnv(t, true, false)
	ctx := context.Background()

	// 1. Creating multiple files under nested missing parent dirs succeeds in one call.
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd": root,
			"edits": []map[string]any{
				{"path": "docs/reviews/2026/audit.json", "create": `{"status":"ok"}`},
				{"path": "docs/reviews/2026/README.md", "create": "# Audit\n"},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("apply_edits nested create failed: err=%v res=%+v", err, res)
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd":     root,
			"dry_run": true,
			"edits": []map[string]any{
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
		Name: "apply_edits",
		Arguments: map[string]any{
			"cwd": root,
			"edits": []map[string]any{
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
		Name: "read_batch",
		Arguments: map[string]any{
			"cwd": root,
			"items": []map[string]any{
				{"path": "log.txt", "tail_lines": 3},
				{"path": "log.txt", "start_line": -2},
				{"path": "log.txt", "tail_lines": 3, "start_line": 1},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("read_batch tail_lines: err=%v res=%+v", err, res)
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
		Name: "batch_search",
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
		t.Fatalf("batch_search git config/remote: %v", err)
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
		Name: "batch_search",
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
		t.Fatalf("batch_search: %v", err)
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
	if got := summarizeToolTarget("batch_search", map[string]any{
		"cwd": root,
		"queries": []any{
			map[string]any{"type": "ls", "path": "docs/reviews/run1"},
			map[string]any{"type": "ls", "path": "bench/evidence/run1"},
		},
	}); !strings.Contains(got, "docs/reviews/run1") || !strings.Contains(got, "bench/evidence/run1") {
		t.Fatalf("summarizeToolTarget(batch_search ls) = %q", got)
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
		Name: "batch_search",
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
		t.Fatalf("batch_search git branch: %v", err)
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
		Name: "read_batch",
		Arguments: map[string]any{
			"cwd": root,
			"items": []map[string]any{
				{"path": "sample.txt", "start_line": 1, "end_line": 5},
				{"path": "sample.txt", "start_line": 1, "end_line": 5},
				{"path": "sample.txt", "start_line": 10, "end_line": 12},
			},
		},
	})
	if err != nil || res.IsError {
		t.Fatalf("read_batch: err=%v res=%+v", err, res)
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

	// Verify batch_search InputSchema exposes field-level descriptions so MCP clients
	// (e.g. Gemini) see supported query types and read-only git pattern syntax.
	listRes, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var batchTool *mcp.Tool
	for _, tool := range listRes.Tools {
		if tool.Name == "batch_search" {
			batchTool = tool
			break
		}
	}
	if batchTool == nil {
		t.Fatal("batch_search tool not registered")
	}
	schemaBytes, err := json.Marshal(batchTool.InputSchema)
	if err != nil {
		t.Fatalf("marshal InputSchema: %v", err)
	}
	schemaStr := string(schemaBytes)
	if !strings.Contains(schemaStr, "git_status") || !strings.Contains(schemaStr, "worktree list") {
		t.Fatalf("batch_search InputSchema missing git guidance descriptions: %s", schemaStr)
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "batch_search",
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
		t.Fatalf("batch_search: %v", err)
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
	if got := summarizeToolTarget("batch_search", map[string]any{
		"cwd": root,
		"queries": []any{
			map[string]any{"type": "git_status"},
			map[string]any{"type": "git_branch"},
		},
	}); !strings.Contains(got, "git_status") || !strings.Contains(got, "git_branch") {
		t.Fatalf("summarizeToolTarget(batch_search git shorthands) = %q", got)
	}
}

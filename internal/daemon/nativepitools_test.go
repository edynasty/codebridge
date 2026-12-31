package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNativePiWriteAndMultiEditSemantics(t *testing.T) {
	root := t.TempDir()
	files := projectops.NewNativeFiles()
	path := filepath.Join(root, "sample.txt")
	created, err := nativePiWrite(context.Background(), files, path, "alpha beta gamma\n")
	if err != nil || !created.Created || !created.Committed {
		t.Fatalf("create: %+v %v", created, err)
	}
	replaced, err := nativePiWrite(context.Background(), files, path, "alpha beta gamma\nsecond\n")
	if err != nil || replaced.Created || !replaced.Committed {
		t.Fatalf("overwrite: %+v %v", replaced, err)
	}
	edited, err := nativePiEdit(context.Background(), files, nativeEditInput{Path: path, Edits: []nativeEditBlock{
		{OldText: "alpha", NewText: "one"},
		{OldText: "gamma", NewText: "three"},
	}})
	if err != nil || !edited.Committed {
		t.Fatalf("multi-edit: %+v %v", edited, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "one beta three\nsecond\n" {
		t.Fatalf("content = %q, %v", data, err)
	}
	if _, err := nativePiEdit(context.Background(), files, nativeEditInput{Path: path, Edits: []nativeEditBlock{{OldText: "e", NewText: "x"}}}); !errors.Is(err, projectops.ErrConflict) {
		t.Fatalf("non-unique edit: %v", err)
	}
	again, _ := os.ReadFile(path)
	if string(again) != string(data) {
		t.Fatal("failed edit mutated file")
	}
}

func TestNativeMCPRegistersPiSevenWithoutLegacyListAlias(t *testing.T) {
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.ControlPlaneTunnelID = "pi-tools-owner"
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitForPath(t, d.Config().MCPSocket)
	names := listMCPTools(t, context.Background(), d.Config().MCPSocket, d.Token())
	for _, name := range []string{"read", "search", "edit", "bash", "shell_wait"} {
		if !names[name] {
			t.Errorf("missing unified native tool %s", name)
		}
	}
	for _, legacy := range []string{"list", "ls", "find", "grep", "write", "read_batch", "quick_outline", "batch_search", "apply_edits", "run_checks"} {
		if names[legacy] {
			t.Errorf("legacy split tool %q should not be registered separately", legacy)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

func nativeToolText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			return text.Text
		}
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func callNativeTool(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s transport: %v", name, err)
	}
	return result
}

func TestNativePiSevenToolsOverRealUnixMCPRestartAndRevoke(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	root := t.TempDir()
	start := func() (*Daemon, context.CancelFunc, <-chan error) {
		store, err := OpenRuntimeStore(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		d := testDaemon(t, func(cfg *Config) {
			cfg.Store = store
			cfg.Secrets = newMemorySecretStore()
			cfg.Tunnel.ControlPlaneTunnelID = "pi-e2e-owner"
		})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Run(ctx) }()
		waitForPath(t, d.Config().MCPSocket)
		return d, cancel, done
	}
	d, cancel, done := start()
	fileGrant, err := d.createNativeFileTrust(nativeFileTrustGrantInput{CallerClass: CallerRemoteAI, Roots: []string{root}, Actions: []string{"read", "list", "write", "edit"}})
	if err != nil {
		t.Fatal(err)
	}
	shellGrant, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	session := connectTestMCP(t, ctx, d.Config().MCPSocket, d.Token())
	testFile := filepath.Join(root, "pi-native-acceptance.txt")
	write := callNativeTool(t, ctx, session, "edit", map[string]any{"path": testFile, "create": "alpha native needle\n"})
	if write.IsError {
		t.Fatal(nativeToolText(t, write))
	}
	read := callNativeTool(t, ctx, session, "read", map[string]any{"path": testFile})
	if read.IsError || !strings.Contains(nativeToolText(t, read), "alpha native needle") {
		t.Fatalf("read: %s", nativeToolText(t, read))
	}
	edit := callNativeTool(t, ctx, session, "edit", map[string]any{"path": testFile, "hunks": []any{map[string]any{"target": "alpha", "replacement": "beta"}}})
	if edit.IsError {
		t.Fatal(nativeToolText(t, edit))
	}
	read = callNativeTool(t, ctx, session, "read", map[string]any{"path": testFile})
	if read.IsError || !strings.Contains(nativeToolText(t, read), "beta native needle") {
		t.Fatalf("edited read: %s", nativeToolText(t, read))
	}
	for label, args := range map[string]map[string]any{
		"ls":   {"type": "ls", "path": root},
		"find": {"type": "glob", "path": root, "pattern": "*.txt"},
		"grep": {"type": "text", "path": root, "pattern": "native needle"},
	} {
		result := callNativeTool(t, ctx, session, "search", args)
		if result.IsError || !strings.Contains(nativeToolText(t, result), "pi-native-acceptance.txt") {
			t.Fatalf("search(%s): %s", label, nativeToolText(t, result))
		}
	}
	bash := callNativeTool(t, ctx, session, "bash", map[string]any{"command": "uname -s; pwd; cat pi-native-acceptance.txt", "cwd": root, "timeout": 20})
	text := nativeToolText(t, bash)
	if bash.IsError || !strings.Contains(text, "Darwin") || !strings.Contains(text, root) || !strings.Contains(text, "beta native needle") {
		t.Fatalf("bash: %s", text)
	}
	_ = session.Close()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	d, cancel, done = start()
	defer func() { cancel(); <-done }()
	session = connectTestMCP(t, ctx, d.Config().MCPSocket, d.Token())
	bash = callNativeTool(t, ctx, session, "bash", map[string]any{"command": "printf restart-ok", "cwd": root, "timeout": 20})
	if bash.IsError || !strings.Contains(nativeToolText(t, bash), "restart-ok") {
		t.Fatalf("restart bash: %s", nativeToolText(t, bash))
	}
	if _, err := d.revokeNativeShellTrust(shellGrant.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.revokeNativeFileTrust(fileGrant.ID); err != nil {
		t.Fatal(err)
	}
	bash = callNativeTool(t, ctx, session, "bash", map[string]any{"command": "printf forbidden", "cwd": root, "timeout": 20})
	if !bash.IsError || !strings.Contains(nativeToolText(t, bash), "native_shell_grant_required") {
		t.Fatalf("revoked bash: %s", nativeToolText(t, bash))
	}
	read = callNativeTool(t, ctx, session, "read", map[string]any{"path": testFile})
	if !read.IsError || !strings.Contains(nativeToolText(t, read), "native_files_grant_required") {
		t.Fatalf("revoked read: %s", nativeToolText(t, read))
	}
}

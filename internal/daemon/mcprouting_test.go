package daemon

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func extractJSONRPCPayload(raw string) ([]byte, error) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "data:"); ok {
			payload := strings.TrimSpace(after)
			if payload != "" {
				return []byte(payload), nil
			}
		}
	}
	trimmed := strings.TrimSpace(raw)
	return []byte(trimmed), nil
}

func rawMCPInitialize(t *testing.T, ctx context.Context, socket, auth string) mcp.InitializeResult {
	t.Helper()
	client := dialUnixClient(socket, auth)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"mcprouting-raw-test","version":"1.0"}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatalf("new initialize request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp initialize: %v", err)
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read initialize response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("initialize HTTP status = %d, want 200 (body=%s)", resp.StatusCode, string(respBytes))
	}
	payload, err := extractJSONRPCPayload(string(respBytes))
	if err != nil {
		t.Fatalf("extract initialize payload: %v", err)
	}
	var rpc struct {
		Result mcp.InitializeResult `json:"result"`
		Error  any                  `json:"error,omitempty"`
	}
	if err := json.Unmarshal(payload, &rpc); err != nil {
		t.Fatalf("unmarshal initialize response (%s): %v", string(payload), err)
	}
	if rpc.Error != nil {
		t.Fatalf("initialize RPC error: %+v", rpc.Error)
	}
	return rpc.Result
}

func schemaRequiredFields(t *testing.T, schema any) []string {
	t.Helper()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal inputSchema: %v", err)
	}
	var parsed struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal inputSchema (%s): %v", string(raw), err)
	}
	if parsed.Required == nil {
		return []string{}
	}
	return parsed.Required
}

func TestMCPInitializeAndToolsListRoutingContract(t *testing.T) {
	st, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("open runtime store: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = st
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.Enabled = true
		cfg.Tunnel.ControlPlaneTunnelID = "routing-contract-owner"
		cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	})
	token, err := ReadTokenFile(d.Config().Tunnel.TokenFile)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Verify raw HTTP JSON-RPC initialize responses for both caller classes.
	for _, tc := range []struct {
		name string
		auth string
	}{
		{name: "remote_ai", auth: "Bearer " + token},
		{name: "local_mcp", auth: ""},
	} {
		t.Run("raw_init_"+tc.name, func(t *testing.T) {
			initRes := rawMCPInitialize(t, ctx, d.Config().MCPSocket, tc.auth)
			if initRes.ServerInfo == nil || initRes.ServerInfo.Name != "CodeBridge" {
				t.Fatalf("unexpected serverInfo: %+v", initRes.ServerInfo)
			}
			if initRes.Instructions != mcpServerInstructions {
				t.Fatalf("initialize instructions mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.name, initRes.Instructions, mcpServerInstructions)
			}
		})
	}

	// 2. Verify via full MCP ClientSession (Streamable HTTP over Unix socket).
	session := connectTestMCP(t, ctx, d.Config().MCPSocket, token)
	initRes := session.InitializeResult()
	if initRes == nil || initRes.Instructions != mcpServerInstructions {
		t.Fatalf("client session InitializeResult instructions mismatch: %+v", initRes)
	}
	t.Logf("verified MCP initialize instructions (%d bytes, version=%s)", len(initRes.Instructions), initRes.ServerInfo.Version)

	listRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	tools := make(map[string]*mcp.Tool, len(listRes.Tools))
	for _, tool := range listRes.Tools {
		tools[tool.Name] = tool
	}

	type toolExpectation struct {
		desc        string
		required    []string
		readOnly    bool
		destructive bool
		idempotent  bool
		openWorld   bool
	}
	wantTools := map[string]toolExpectation{
		"batch_search":  {desc: toolDescBatchSearch, required: []string{"queries"}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"quick_outline": {desc: toolDescQuickOutline, required: []string{"paths"}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"read_batch":    {desc: toolDescReadBatch, required: []string{"items"}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"apply_edits":   {desc: toolDescApplyEdits, required: []string{"edits"}, readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"run_checks":    {desc: toolDescRunChecks, required: []string{"commands"}, readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"read":          {desc: toolDescRead, required: []string{"path"}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"write":         {desc: toolDescWrite, required: []string{"path", "content"}, readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"edit":          {desc: toolDescEdit, required: []string{"path", "edits"}, readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"ls":            {desc: toolDescList, required: []string{}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"find":          {desc: toolDescFind, required: []string{"pattern"}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"grep":          {desc: toolDescGrep, required: []string{"pattern"}, readOnly: true, destructive: false, idempotent: true, openWorld: false},
		"bash":          {desc: toolDescBash, required: []string{"command"}, readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"shell_wait":    {desc: toolDescShellWait, required: []string{}, readOnly: false, destructive: false, idempotent: false, openWorld: false},
	}

	for name, want := range wantTools {
		tool, ok := tools[name]
		if !ok {
			t.Fatalf("tools/list missing expected tool %q", name)
		}
		if tool.Description != want.desc {
			t.Fatalf("tool %q description mismatch:\ngot:\n%s\nwant:\n%s", name, tool.Description, want.desc)
		}
		gotReq := schemaRequiredFields(t, tool.InputSchema)
		if !slices.Equal(gotReq, want.required) {
			t.Fatalf("tool %q required = %v, want %v", name, gotReq, want.required)
		}
		if tool.Annotations == nil ||
			tool.Annotations.ReadOnlyHint != want.readOnly ||
			tool.Annotations.IdempotentHint != want.idempotent ||
			tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint != want.destructive ||
			tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint != want.openWorld {
			t.Fatalf("tool %q annotations = %+v, want readOnly=%v destructive=%v idempotent=%v openWorld=%v",
				name, tool.Annotations, want.readOnly, want.destructive, want.idempotent, want.openWorld)
		}
		t.Logf("verified tool=%s required=%v readOnly=%v desc_len=%d", name, gotReq, want.readOnly, len(tool.Description))
	}

	// Guard against regressions: every advertised read-only tool must explicitly
	// declare destructiveHint=false and openWorldHint=false so strict MCP hosts
	// (such as Gemini Connected Apps) never fall back to open-world/destructive defaults.
	for name, tool := range tools {
		if name == "host_list" {
			t.Fatalf("daemon tools/list must not expose host_list")
		}
		if rawSchema, err := json.Marshal(tool.InputSchema); err == nil {
			var schemaObj map[string]any
			if json.Unmarshal(rawSchema, &schemaObj) == nil {
				if props, ok := schemaObj["properties"].(map[string]any); ok {
					if _, has := props["host"]; has {
						t.Fatalf("tool %q exposed host property in MCP schema: %s", name, string(rawSchema))
					}
					if _, has := props["host_id"]; has {
						t.Fatalf("tool %q exposed host_id property in MCP schema: %s", name, string(rawSchema))
					}
				}
			}
		}
		if tool.Annotations == nil {
			t.Fatalf("tool %q missing annotations", name)
		}
		if tool.Annotations.ReadOnlyHint {
			if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint {
				t.Fatalf("read-only tool %q must explicitly set destructiveHint=false, got %+v", name, tool.Annotations)
			}
			if tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
				t.Fatalf("read-only tool %q must explicitly set openWorldHint=false, got %+v", name, tool.Annotations)
			}
		}
	}

	for _, disabled := range []string{"agent_start", "agent_status", "agent_result", "agent_cancel", "runs_list", "events_wait"} {
		if _, exists := tools[disabled]; exists {
			t.Fatalf("disabled local agent tool %q must not be exposed", disabled)
		}
	}

	// 3. Verify NativeFilesOnly mode omits full-server routing instructions.
	nfStore, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "nf-runtime.db"))
	if err != nil {
		t.Fatalf("open nf runtime store: %v", err)
	}
	nfDaemon := testDaemon(t, func(cfg *Config) {
		cfg.NativeFilesOnly = true
		cfg.Store = nfStore
		cfg.Secrets = newMemorySecretStore()
	})
	nfCtx, nfCancel := context.WithCancel(context.Background())
	nfDone := make(chan error, 1)
	go func() { nfDone <- nfDaemon.Run(nfCtx) }()
	waitForPath(t, nfDaemon.Config().MCPSocket)
	t.Cleanup(func() {
		nfCancel()
		select {
		case runErr := <-nfDone:
			if runErr != nil {
				t.Errorf("native-files-only daemon.Run: %v", runErr)
			}
		case <-time.After(10 * time.Second):
			t.Error("native-files-only daemon did not shut down")
		}
	})

	nfInit := rawMCPInitialize(t, ctx, nfDaemon.Config().MCPSocket, "")
	if nfInit.Instructions != "" {
		t.Fatalf("NativeFilesOnly daemon exposed non-empty instructions: %q", nfInit.Instructions)
	}
}

func TestMCPRoutingAuthorizationBoundariesNoCrossCapabilityFallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("file_grant_only_blocks_shell_tools", func(t *testing.T) {
		_, _, session, root := setupFastToolsTestEnv(t, true, false)
		target := filepath.Join(root, "sample.txt")
		if err := os.WriteFile(target, []byte("hello world\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		readRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "read_batch",
			Arguments: map[string]any{"cwd": root, "items": []map[string]any{{"path": "sample.txt"}}},
		})
		if err != nil || readRes.IsError {
			t.Fatalf("read_batch unexpectedly failed: %v %+v", err, readRes)
		}

		searchRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "batch_search",
			Arguments: map[string]any{"cwd": root, "queries": []map[string]any{{"type": "text", "pattern": "hello"}}},
		})
		if err != nil || searchRes.IsError {
			t.Fatalf("batch_search unexpectedly failed: %v %+v", err, searchRes)
		}

		bashRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "bash",
			Arguments: map[string]any{"command": "echo should_be_denied", "cwd": root},
		})
		if err != nil || !bashRes.IsError || !strings.Contains(contentText(bashRes.Content), "native_shell_grant_required") {
			t.Fatalf("bash should fail closed with native_shell_grant_required: err=%v res=%+v", err, bashRes)
		}

		waitRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "shell_wait",
			Arguments: map[string]any{},
		})
		if err != nil || !waitRes.IsError || !strings.Contains(contentText(waitRes.Content), "native_shell_grant_required") {
			t.Fatalf("shell_wait should fail closed with native_shell_grant_required: err=%v res=%+v", err, waitRes)
		}

		checksRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "run_checks",
			Arguments: map[string]any{"cwd": root, "commands": []map[string]any{{"command": "echo should_be_denied"}}},
		})
		if err != nil || !checksRes.IsError || !strings.Contains(contentText(checksRes.Content), "native_shell_grant_required") {
			t.Fatalf("run_checks should fail closed with native_shell_grant_required: err=%v res=%+v", err, checksRes)
		}

		editsRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "apply_edits",
			Arguments: map[string]any{
				"cwd": root,
				"edits": []map[string]any{{
					"path":  "sample.txt",
					"hunks": []map[string]any{{"target": "hello", "replacement": "hi"}},
				}},
				"verify": "echo should_be_denied",
			},
		})
		if err != nil || !editsRes.IsError || !strings.Contains(contentText(editsRes.Content), "native_shell_grant_required") {
			t.Fatalf("apply_edits.verify should fail closed with native_shell_grant_required: err=%v res=%+v", err, editsRes)
		}
	})

	t.Run("shell_grant_only_blocks_file_tools", func(t *testing.T) {
		_, _, session, root := setupFastToolsTestEnv(t, false, true)
		sample := filepath.Join(root, "file.txt")
		if err := os.WriteFile(sample, []byte("line one\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		bashRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "bash",
			Arguments: map[string]any{"command": "echo shell_ok", "cwd": root},
		})
		if err != nil || bashRes.IsError {
			t.Fatalf("bash with shell grant unexpectedly failed: %v %+v", err, bashRes)
		}

		deniedCalls := []struct {
			name string
			args map[string]any
		}{
			{"read", map[string]any{"path": sample}},
			{"write", map[string]any{"path": sample, "content": "replaced"}},
			{"edit", map[string]any{"path": sample, "edits": []map[string]any{{"oldText": "line one", "newText": "line two"}}}},
			{"ls", map[string]any{"path": root}},
			{"find", map[string]any{"pattern": "*.txt", "path": root}},
			{"grep", map[string]any{"pattern": "line", "path": root}},
			{"read_batch", map[string]any{"cwd": root, "items": []map[string]any{{"path": "file.txt"}}}},
			{"quick_outline", map[string]any{"cwd": root, "paths": []string{"file.txt"}}},
			{"batch_search", map[string]any{"cwd": root, "queries": []map[string]any{{"type": "text", "pattern": "line"}}}},
			{"apply_edits", map[string]any{"cwd": root, "edits": []map[string]any{{"path": "file.txt", "hunks": []map[string]any{{"target": "line one", "replacement": "line two"}}}}}},
		}
		for _, tc := range deniedCalls {
			res, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
			if callErr != nil {
				t.Fatalf("%s call failed at transport level: %v", tc.name, callErr)
			}
			if !res.IsError || !strings.Contains(contentText(res.Content), "native_files_grant_required") {
				t.Fatalf("%s should fail closed with native_files_grant_required, got: %s", tc.name, contentText(res.Content))
			}
		}
	})

	t.Run("readonly_file_grant_blocks_mutations", func(t *testing.T) {
		d, _, session, root := setupFastToolsTestEnv(t, false, false)
		target := filepath.Join(root, "ro.txt")
		if err := os.WriteFile(target, []byte("immutable\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{
			CallerClass: CallerRemoteAI,
			Roots:       []string{root},
			Actions:     []string{"read", "list"},
		}); err != nil {
			t.Fatalf("create readonly file grant: %v", err)
		}

		for _, okCall := range []struct {
			name string
			args map[string]any
		}{
			{"read_batch", map[string]any{"cwd": root, "items": []map[string]any{{"path": "ro.txt"}}}},
			{"batch_search", map[string]any{"cwd": root, "queries": []map[string]any{{"type": "text", "pattern": "immutable"}}}},
			{"ls", map[string]any{"path": root}},
		} {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: okCall.name, Arguments: okCall.args})
			if err != nil || res.IsError {
				t.Fatalf("%s failed under read/list grant: %v %+v", okCall.name, err, res)
			}
		}

		for _, deniedCall := range []struct {
			name string
			args map[string]any
		}{
			{"write", map[string]any{"path": target, "content": "mutated"}},
			{"edit", map[string]any{"path": target, "edits": []map[string]any{{"oldText": "immutable", "newText": "mutated"}}}},
			{"apply_edits", map[string]any{"cwd": root, "edits": []map[string]any{{"path": "ro.txt", "hunks": []map[string]any{{"target": "immutable", "replacement": "mutated"}}}}}},
		} {
			res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: deniedCall.name, Arguments: deniedCall.args})
			if err != nil || !res.IsError || !strings.Contains(contentText(res.Content), "permission_denied") {
				t.Fatalf("%s should fail with permission_denied under readonly grant: err=%v text=%s", deniedCall.name, err, contentText(res.Content))
			}
		}

		data, err := os.ReadFile(target)
		if err != nil || string(data) != "immutable\n" {
			t.Fatalf("readonly file was modified: %q (%v)", string(data), err)
		}
	})
}

func TestMCPRoutingUncertainOutcomesAndTimeoutsDoNotAutoReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t.Run("apply_edits_commit_uncertain_allows_state_inspection", func(t *testing.T) {
		root := t.TempDir()
		d, audit, _ := nativeDaemonFixture(root)
		target := filepath.Join(root, "target.txt")
		if err := os.WriteFile(target, []byte("before\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		audit.failPhase = "completed"

		res := d.callApplyEdits(ctx, CallerRemoteAI, applyEditsInput{
			Cwd: root,
			Edits: []applyFileEdit{{
				Path:  "target.txt",
				Hunks: []applyEditHunk{{Target: "before", Replacement: "after"}},
			}},
		})
		if !res.IsError {
			t.Fatal("expected IsError on commit_uncertain audit failure")
		}
		text := contentText(res.Content)
		if !strings.Contains(text, "commit_uncertain") || !strings.Contains(text, "file_committed_audit_failed") {
			t.Fatalf("expected commit_uncertain / file_committed_audit_failed, got: %s", text)
		}

		// Inspect actual state rather than blindly retrying mutation.
		audit.failPhase = ""
		readRes := d.callReadBatch(ctx, CallerRemoteAI, readBatchInput{
			Cwd:   root,
			Items: []readBatchItem{{Path: "target.txt"}},
		})
		if readRes.IsError || !strings.Contains(contentText(readRes.Content), "after") {
			t.Fatalf("expected state inspection to observe committed content 'after', got err=%v content=%s", readRes.IsError, contentText(readRes.Content))
		}
	})

	t.Run("timeout_does_not_auto_replay_in_bash_or_run_checks", func(t *testing.T) {
		_, _, session, root := setupFastToolsTestEnv(t, true, true)

		bashMarker := filepath.Join(root, "bash_hits.txt")
		bashRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "bash",
			Arguments: map[string]any{
				"command": "echo hit >> bash_hits.txt; sleep 5",
				"cwd":     root,
				"timeout": 0.3,
			},
		})
		if err != nil {
			t.Fatalf("bash call failed at transport level: %v", err)
		}
		bashOut := decodeStructured[nativeBashOutput](t, bashRes)
		if !bashRes.IsError || !bashOut.TimedOut || bashOut.Error != "command_timed_out" || bashOut.ExitCode == 0 {
			t.Fatalf("expected timed-out bash failure, got isError=%v out=%+v", bashRes.IsError, bashOut)
		}
		bashData, err := os.ReadFile(bashMarker)
		if err != nil {
			t.Fatalf("read bash marker: %v", err)
		}
		if got := strings.Count(string(bashData), "hit"); got != 1 {
			t.Fatalf("bash executed %d times on timeout, want 1 (no auto-replay)", got)
		}

		checksMarker := filepath.Join(root, "checks_hits.txt")
		checksRes, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "run_checks",
			Arguments: map[string]any{
				"cwd": root,
				"commands": []map[string]any{{
					"name":        "slow-check",
					"command":     "echo hit >> checks_hits.txt; sleep 5",
					"timeout_sec": 0.3,
				}},
			},
		})
		if err != nil {
			t.Fatalf("run_checks call failed at transport level: %v", err)
		}
		checksOut := decodeStructured[runChecksOutput](t, checksRes)
		if !checksRes.IsError || checksOut.Failed != 1 || len(checksOut.Results) != 1 || !checksOut.Results[0].TimedOut || checksOut.Results[0].Error != "command_timed_out" || checksOut.Results[0].ExitCode == 0 {
			t.Fatalf("expected timed-out run_checks failure, got isError=%v out=%+v", checksRes.IsError, checksOut)
		}
		checksData, err := os.ReadFile(checksMarker)
		if err != nil {
			t.Fatalf("read checks marker: %v", err)
		}
		if got := strings.Count(string(checksData), "hit"); got != 1 {
			t.Fatalf("run_checks executed %d times on timeout, want 1 (no auto-replay)", got)
		}
	})
}

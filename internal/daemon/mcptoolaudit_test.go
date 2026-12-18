package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPToolAuditRecordsCallsRedactsSecretsAndServesSignedIPC(t *testing.T) {
	var rejected atomic.Bool
	d := credentialIPCTestDaemon(t, func(int) error {
		if rejected.Load() {
			return errors.New("signature changed")
		}
		return nil
	})
	d.redactor.register("super-secret-value")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	remote := connectTestMCP(t, ctx, d.Config().MCPSocket, d.Token())

	// 1. Successful tool call: health
	res, err := remote.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || res.IsError {
		t.Fatalf("health call failed: err=%v res=%+v", err, res)
	}

	// 2. Denied tool call: bash without a shell grant, containing a secret and sensitive key.
	deniedRes, err := remote.CallTool(ctx, &mcp.CallToolParams{
		Name: "bash",
		Arguments: map[string]any{
			"command": "echo super-secret-value",
			"cwd":     t.TempDir(),
		},
	})
	if err != nil || !deniedRes.IsError {
		t.Fatalf("expected denied bash result, err=%v res=%+v", err, deniedRes)
	}

	// 3. App-only callback tool must NOT appear in the LLM call ledger.
	if _, err := remote.CallTool(ctx, &mcp.CallToolParams{Name: "approvals_pending"}); err != nil {
		t.Fatalf("approvals_pending: %v", err)
	}

	// Verify signed app Host IPC reads the recorded calls.
	app, ipcCtx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	var listed struct {
		OK     bool                        `json:"ok"`
		Detail runtime.ToolCallsListDetail `json:"detail"`
	}
	if err := app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_list",
		Args:    json.RawMessage(`{"limit":20}`),
	}, &listed); err != nil {
		t.Fatalf("tool_calls_list: %v", err)
	}
	if !listed.OK || listed.Detail.RuntimeViewVersion != 1 {
		t.Fatalf("unexpected list response: %+v", listed)
	}
	if len(listed.Detail.Calls) != 2 {
		t.Fatalf("recorded calls = %d, want 2 (health + bash, excluding approvals_pending): %+v", len(listed.Detail.Calls), listed.Detail.Calls)
	}
	if listed.Detail.Stats.TotalCount != 2 || listed.Detail.Stats.OKCount != 1 || listed.Detail.Stats.DeniedCount != 1 {
		t.Fatalf("stats mismatch: %+v", listed.Detail.Stats)
	}
	if listed.Detail.Stats.TotalTokens <= 0 || len(listed.Detail.Stats.RecentSeries) != 2 || len(listed.Detail.Stats.ToolBreakdown) != 2 {
		t.Fatalf("expected non-empty token telemetry stats: %+v", listed.Detail.Stats)
	}

	// Newest first: bash then health.
	bashRow := listed.Detail.Calls[0]
	healthRow := listed.Detail.Calls[1]
	if bashRow.ToolName != "bash" || bashRow.Status != "denied" || bashRow.CallerClass != "remote_ai" {
		t.Fatalf("bash row mismatch: %+v", bashRow)
	}
	if healthRow.ToolName != "health" || healthRow.Status != "ok" {
		t.Fatalf("health row mismatch: %+v", healthRow)
	}
	if strings.Contains(bashRow.TargetSummary, "super-secret-value") || strings.Contains(bashRow.ArgsPreview, "super-secret-value") {
		t.Fatalf("secret leaked in list summary: %+v", bashRow)
	}

	// Fetch detail for the bash call.
	var detail struct {
		OK     bool                       `json:"ok"`
		Detail runtime.ToolCallDetailView `json:"detail"`
	}
	rawArgs, _ := json.Marshal(map[string]any{"call_id": bashRow.CallID})
	if err := app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_call_detail",
		Args:    rawArgs,
	}, &detail); err != nil {
		t.Fatalf("tool_call_detail: %v", err)
	}
	if !detail.OK || detail.Detail.Call.CallID != bashRow.CallID {
		t.Fatalf("detail mismatch: %+v", detail)
	}
	if strings.Contains(detail.Detail.Call.ArgsJSON, "super-secret-value") {
		t.Fatalf("secret leaked in detail args_json: %s", detail.Detail.Call.ArgsJSON)
	}
	if !strings.Contains(strings.ToLower(detail.Detail.Call.ArgsJSON), "redacted") {
		t.Fatalf("expected redacted placeholder in args_json: %s", detail.Detail.Call.ArgsJSON)
	}
	if detail.Detail.Call.ArgsBytes == 0 || detail.Detail.Call.EstArgsTokens == 0 || detail.Detail.Call.ResultBytes == 0 || detail.Detail.Call.EstResultTokens == 0 {
		t.Fatalf("expected payload byte/token telemetry on detail: %+v", detail.Detail.Call)
	}

	// Verify signed app boundary on tool_calls_list / tool_call_detail / tool_calls_delete.
	rejected.Store(true)
	credentialIPCRequireError(t, app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_list",
		Args:    json.RawMessage(`{}`),
	}, &listed), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	credentialIPCRequireError(t, app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_delete",
		Args:    json.RawMessage(`{"delete_all":true}`),
	}, &listed), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejected.Store(false)

	// Fail-closed: empty delete payload is refused.
	var delResp struct {
		OK     bool                          `json:"ok"`
		Detail runtime.ToolCallsDeleteDetail `json:"detail"`
	}
	credentialIPCRequireError(t, app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_delete",
		Args:    json.RawMessage(`{}`),
	}, &delResp), hostipc.CodeInvalidParams, "runtime_inspector_refused")

	// Delete one call by call_id via signed app IPC.
	delOneArgs, _ := json.Marshal(map[string]any{"call_ids": []string{bashRow.CallID}})
	if err := app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_delete",
		Args:    delOneArgs,
	}, &delResp); err != nil {
		t.Fatalf("tool_calls_delete single: %v", err)
	}
	if !delResp.OK || delResp.Detail.DeletedCount != 1 || delResp.Detail.RemainingCount != 1 {
		t.Fatalf("unexpected single delete result: %+v", delResp)
	}

	// Clear remaining logs with delete_all.
	if err := app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_delete",
		Args:    json.RawMessage(`{"delete_all":true}`),
	}, &delResp); err != nil {
		t.Fatalf("tool_calls_delete all: %v", err)
	}
	if !delResp.OK || delResp.Detail.DeletedCount != 1 || delResp.Detail.RemainingCount != 0 {
		t.Fatalf("unexpected delete_all result: %+v", delResp)
	}

	// Verify signed app boundary + active run protection on runs_delete.
	storeAdapter, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok {
		t.Fatalf("expected runtimeStoreAdapter, got %T", d.cfg.Store)
	}
	if err := storeAdapter.store.UpdateContext(ipcCtx, func(tx *runtime.Tx) error {
		now := time.Now().UTC()
		if err := tx.PutProject(runtime.Project{ID: "prj_rundel", Name: "RunDel", Status: runtime.ProjectActive, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_rundel", ProjectID: "prj_rundel", CallerClass: runtime.CallerLocalUI, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if err := tx.PutRun(runtime.Run{ID: "run_hist_1", SessionID: "ses_rundel", ProjectID: "prj_rundel", Kind: runtime.RunAgent, Provider: "codex", Status: runtime.RunFailed, CreatedAt: now}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: "run_active_1", SessionID: "ses_rundel", ProjectID: "prj_rundel", Kind: runtime.RunAgent, Provider: "codex", Status: runtime.RunRunning, CreatedAt: now.Add(time.Second)})
	}); err != nil {
		t.Fatalf("seed runs: %v", err)
	}

	rejected.Store(true)
	var runDelResp struct {
		OK     bool                     `json:"ok"`
		Detail runtime.RunsDeleteDetail `json:"detail"`
	}
	credentialIPCRequireError(t, app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "runs_delete",
		Args:    json.RawMessage(`{"delete_all":true}`),
	}, &runDelResp), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejected.Store(false)

	credentialIPCRequireError(t, app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "runs_delete",
		Args:    json.RawMessage(`{"run_ids":["run_active_1"]}`),
	}, &runDelResp), hostipc.CodeInvalidParams, "runtime_run_active")

	if err := app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "runs_delete",
		Args:    json.RawMessage(`{"delete_all":true}`),
	}, &runDelResp); err != nil {
		t.Fatalf("runs_delete all: %v", err)
	}
	if !runDelResp.OK || runDelResp.Detail.DeletedCount != 1 || runDelResp.Detail.SkippedActiveCount != 1 || runDelResp.Detail.RemainingCount != 1 {
		t.Fatalf("unexpected runs_delete all result: %+v", runDelResp)
	}
}

func TestSanitizeJSONForAuditScrubsSensitiveKeys(t *testing.T) {
	raw := json.RawMessage(`{"path":"a.go","token":"tok_123","nested":{"api_key":"sk-abc","password":"pw","ok":true}}`)
	out, truncated := sanitizeJSONForAudit(raw, nil, 4096)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	for _, secret := range []string{"tok_123", "sk-abc", `"pw"`} {
		if strings.Contains(out, secret) {
			t.Fatalf("sensitive value %s leaked: %s", secret, out)
		}
	}
	if !strings.Contains(out, `"path": "a.go"`) || !strings.Contains(out, `[REDACTED]`) {
		t.Fatalf("unexpected sanitized JSON: %s", out)
	}
}

func TestBuildToolCallAuditRecordMeasuresUntruncatedTextAndImages(t *testing.T) {
	d := &Daemon{redactor: &secretRedactor{}}
	hugeText := strings.Repeat("func example() { return 42 }\n", 1200) // ~34.8 KB > 16 KB audit cap
	req := &mcp.CallToolRequest{
		Params: &mcp.CallToolParamsRaw{
			Name:      "read_batch",
			Arguments: json.RawMessage(`{"items":[{"path":"a.go"}]}`),
		},
	}
	res := &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: hugeText},
			&mcp.ImageContent{MIMEType: "image/png", Data: make([]byte, 2048)},
		},
		StructuredContent: map[string]any{"ignored_when_content_present": strings.Repeat("z", 5000)},
	}

	rec := d.buildToolCallAuditRecord(context.Background(), CallerRemoteAI, time.Now(), 42, req, res, nil)
	if !rec.ResultTruncated {
		t.Fatal("expected audit ResultSummary to be truncated for >16KB text")
	}
	wantBytes := int64(len(hugeText) + 2048)
	wantTokens := runtime.EstimateTextTokens(hugeText) + runtime.EstimateImagePayloadTokens
	if rec.ResultBytes != wantBytes {
		t.Fatalf("ResultBytes = %d, want %d (untruncated text + image bytes)", rec.ResultBytes, wantBytes)
	}
	if rec.EstResultTokens != wantTokens {
		t.Fatalf("EstResultTokens = %d, want %d", rec.EstResultTokens, wantTokens)
	}
	if rec.ArgsBytes != int64(len(req.Params.Arguments)) || rec.EstArgsTokens != runtime.EstimateTextTokens(string(req.Params.Arguments)) {
		t.Fatalf("args measurement mismatch: bytes=%d tok=%d", rec.ArgsBytes, rec.EstArgsTokens)
	}

	// StructuredContent fallback when Content is empty.
	structuredOnly := &mcp.CallToolResult{
		StructuredContent: map[string]any{"ok": true, "count": 3},
	}
	sBytes, sTok := measureCallToolResultPayload(structuredOnly)
	if sBytes == 0 || sTok == 0 {
		t.Fatalf("expected non-zero structured fallback telemetry, got bytes=%d tok=%d", sBytes, sTok)
	}

	// Forwarded downstream MCP client name in context overrides embedded-hub proxy ClientInfo.
	ctxWithClient := withCallerClientName(context.Background(), mcphub.SanitizeClientName("Muse\r\n"))
	recForwarded := d.buildToolCallAuditRecord(ctxWithClient, CallerRemoteAI, time.Now(), 5, req, res, nil)
	if recForwarded.ClientName != "Muse" {
		t.Fatalf("ClientName = %q, want Muse", recForwarded.ClientName)
	}
}

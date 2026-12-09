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
			"cwd":     "/tmp",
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

	// Verify signed app boundary on tool_calls_list / tool_call_detail.
	rejected.Store(true)
	credentialIPCRequireError(t, app.Call(ipcCtx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "tool_calls_list",
		Args:    json.RawMessage(`{}`),
	}, &listed), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejected.Store(false)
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

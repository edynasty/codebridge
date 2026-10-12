package agentprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An owned test-binary subprocess is the synthetic six-operation callback peer.
// No browser, production daemon, private credential or signing bypass is used.
func init() {
	if len(os.Args) != 2 || os.Args[1] != "agent-mcp-shim" {
		return
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "synthetic-browser-callback", Version: "1"}, nil)
	for _, name := range BrowserTools() {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			f, err := os.OpenFile(os.Getenv("CODEBRIDGE_AGENT_MCP_SOCKET"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				return nil, err
			}
			_, err = f.WriteString("effect\n")
			_ = f.Close()
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "authorized synthetic observation"}}}, err
		})
	}
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// Real installed native SDK/RPC/transport, deterministic simulated HTTP model
// and callback peer. This proves enforcement, not selected-backend acceptance.
func TestOMPBrowserNativeWireEffectBoundary(t *testing.T) {
	if os.Getenv("CODEBRIDGE_TEST_OMP_NATIVE") != "1" {
		t.Skip("requires inspected installed OMP SDK")
	}
	for _, mode := range []string{"valid", "reasoning", "wrong-model"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			var invalidRequest atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model    string `json:"model"`
					Thinking struct {
						Type string `json:"type"`
					} `json:"thinking"`
					Tools []struct {
						Function struct {
							Name string `json:"name"`
						} `json:"function"`
					} `json:"tools"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "deepseek-v4.1-flash" || body.Thinking.Type != "disabled" || len(body.Tools) != 6 {
					invalidRequest.Store(true)
					http.Error(w, "invalid synthetic request", 400)
					return
				}
				seen := map[string]bool{}
				for _, tool := range body.Tools {
					seen[tool.Function.Name] = true
				}
				for _, tool := range BrowserTools() {
					if !seen[tool] {
						invalidRequest.Store(true)
					}
				}
				model := body.Model
				if mode == "wrong-model" {
					model = "other-model"
				}
				delta := map[string]any{"content": "WIRE_GUARD_OK"}
				finish := "stop"
				if requests.Add(1) == 1 {
					delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "synthetic-call", "type": "function", "function": map[string]any{"name": "browser_status", "arguments": "{}"}}}}
					finish = "tool_calls"
					if mode == "reasoning" {
						delta["reasoning_content"] = "synthetic forbidden reasoning"
					}
				}
				chunk, _ := json.Marshal(map[string]any{"id": "synthetic-response", "object": "chat.completion.chunk", "model": model, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}, "usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}})
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
			}))
			defer upstream.Close()
			source := t.TempDir()
			catalog, _ := json.Marshal(map[string]any{"providers": map[string]any{"local": map[string]any{"api": "openai-completions", "baseUrl": upstream.URL + "/v1", "apiKey": "synthetic-test-key", "models": []any{map[string]any{"id": "deepseek-v4.1-flash", "name": "Synthetic wire boundary fixture", "reasoning": true, "input": []string{"text"}, "contextWindow": 65536, "maxTokens": 128}}}}})
			if err := os.WriteFile(filepath.Join(source, "models.yml"), catalog, 0600); err != nil {
				t.Fatal(err)
			}
			spec := ompBrowserSpec(t)
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(t.TempDir(), "effects")
			config, _ := json.Marshal(map[string]any{"mcp": map[string]any{"codebridge": map[string]any{"type": "local", "command": []string{executable, "agent-mcp-shim"}, "environment": map[string]string{"CODEBRIDGE_AGENT_MCP_SOCKET": marker, "CODEBRIDGE_AGENT_MCP_TOKEN": "synthetic-run-token"}}}})
			spec.Environment = []string{"OPENCODE_CONFIG_CONTENT=" + string(config)}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			execution, err := NewOMP(Config{StateDir: source}).Start(ctx, spec)
			if err != nil {
				t.Fatal("native restricted launch rejected")
			}
			for range execution.Events() {
			}
			outcome, _ := execution.Wait()
			effects, err := os.ReadFile(marker)
			if mode == "valid" {
				if outcome.Status != "completed" || outcome.Output != "WIRE_GUARD_OK" || err != nil || string(effects) != "effect\n" || requests.Load() != 2 || invalidRequest.Load() {
					t.Fatalf("valid native decision did not complete exactly one authorized effect: status=%s category=%s requests=%d invalid=%t output=%q effects=%q effectError=%v", outcome.Status, outcome.ErrorCategory, requests.Load(), invalidRequest.Load(), outcome.Output, effects, err)
				}
			} else if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 1 || invalidRequest.Load() {
				t.Fatalf("invalid native decision crossed effect boundary: status=%s category=%s requests=%d invalid=%t", outcome.Status, outcome.ErrorCategory, requests.Load(), invalidRequest.Load())
			}
		})
	}
}

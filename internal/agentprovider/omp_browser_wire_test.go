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
	for _, mode := range []string{"valid", "configured-high", "reasoning", "positive-usage", "wrong-model", "missing-model", "late-wrong-model", "forbidden-tool", "unavailable-model", "wrong-api"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			var invalidRequest atomic.Bool
			modelID, thinking := "configured-browser-fixture", "off"
			if mode == "configured-high" {
				thinking = "high"
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model           string `json:"model"`
					ReasoningEffort string `json:"reasoning_effort"`
					Tools           []struct {
						Function struct {
							Name string `json:"name"`
						} `json:"function"`
					} `json:"tools"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != modelID || (thinking == "high" && body.ReasoningEffort != "high") || (thinking == "off" && body.ReasoningEffort != "none") || len(body.Tools) != 6 {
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
					tool := "browser_status"
					if mode == "forbidden-tool" {
						tool = "bash"
					}
					delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "synthetic-call", "type": "function", "function": map[string]any{"name": tool, "arguments": "{}"}}}}
					finish = "tool_calls"
					if mode == "reasoning" {
						delta["reasoning_content"] = "synthetic ordinary reasoning"
					}
				}
				usage := map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
				if mode == "positive-usage" {
					usage["completion_tokens_details"] = map[string]any{"reasoning_tokens": 1}
				}
				response := map[string]any{"id": "synthetic-response", "object": "chat.completion.chunk", "model": model, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}, "usage": usage}
				if mode == "missing-model" {
					delete(response, "model")
				}
				chunk, _ := json.Marshal(response)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\n", chunk)
				if mode == "late-wrong-model" {
					w.(http.Flusher).Flush()
					fmt.Fprint(w, "data: {\"model\":\"other-model\",\"choices\":[]}\n\n")
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer upstream.Close()
			source := t.TempDir()
			api := "openai-completions"
			if mode == "wrong-api" {
				api = "openai-responses"
			}
			catalog, _ := json.Marshal(map[string]any{"providers": map[string]any{"local": map[string]any{"api": api, "baseUrl": upstream.URL + "/v1", "apiKey": "synthetic-test-key", "models": []any{map[string]any{"id": modelID, "name": "Synthetic wire boundary fixture", "reasoning": true, "compat": map[string]any{"reasoningDisableMode": "none-effort", "supportsReasoningEffort": true}, "input": []string{"text"}, "contextWindow": 65536, "maxTokens": 128}}}}})
			if err := os.WriteFile(filepath.Join(source, "models.yml"), catalog, 0600); err != nil {
				t.Fatal(err)
			}
			spec := ompBrowserSpec(t)
			spec.Model, spec.Thinking = "local/"+modelID, thinking
			if mode == "unavailable-model" {
				spec.Model = "local/unavailable-configured-model"
			}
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
			if mode == "unavailable-model" || mode == "wrong-api" {
				if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 0 {
					t.Fatal("unavailable or wrong API model did not fail before native dispatch")
				}
				return
			}
			if mode == "valid" || mode == "configured-high" || mode == "reasoning" || mode == "positive-usage" {
				if outcome.Status != "completed" || outcome.Output != "WIRE_GUARD_OK" || err != nil || string(effects) != "effect\n" || requests.Load() != 2 || invalidRequest.Load() {
					t.Fatalf("valid native decision did not complete exactly one authorized effect: status=%s category=%s requests=%d invalid=%t output=%q effects=%q effectError=%v", outcome.Status, outcome.ErrorCategory, requests.Load(), invalidRequest.Load(), outcome.Output, effects, err)
				}
			} else if mode == "forbidden-tool" {
				if !os.IsNotExist(err) || invalidRequest.Load() || requests.Load() != 2 {
					t.Fatal("forbidden native tool caused an effect or prevented native error continuation")
				}
			} else if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 1 || invalidRequest.Load() {
				t.Fatalf("invalid native decision crossed effect boundary: status=%s category=%s requests=%d invalid=%t", outcome.Status, outcome.ErrorCategory, requests.Load(), invalidRequest.Load())
			}
		})
	}
}

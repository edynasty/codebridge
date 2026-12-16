//go:build !windows

package agentprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	if os.Getenv("CODEBRIDGE_P20_QUALIFICATION_KEY") != "" {
		os.Exit(2)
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
	for _, mode := range []string{"valid", "configured-high", "deepseek-medium-history", "reasoning", "positive-usage", "repeated-actions", "wrong-model", "missing-model", "late-wrong-model", "forbidden-tool", "unavailable-model", "wrong-api", "request-limit", "http-retry", "redirect", "thinking-drift", "no-usage", "usage-snapshots", "evidence-failure", "auth-failure", "ordinary-no-evidence"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			var invalidRequest atomic.Bool
			modelID, thinking := "configured-browser-fixture", "off"
			if mode == "configured-high" {
				thinking = "high"
			}
			if mode == "deepseek-medium-history" {
				modelID, thinking = "deepseek-v4.1-flash", "medium"
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Model               string `json:"model"`
					ReasoningEffort     string `json:"reasoning_effort"`
					MaxCompletionTokens int    `json:"max_completion_tokens"`
					MaxTokens           int    `json:"max_tokens"`
					Messages            []struct {
						Role             string            `json:"role"`
						ReasoningContent string            `json:"reasoning_content"`
						ToolCalls        []json.RawMessage `json:"tool_calls"`
					} `json:"messages"`
					Tools []struct {
						Function struct {
							Name string `json:"name"`
						} `json:"function"`
					} `json:"tools"`
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != modelID || (thinking != "off" && body.ReasoningEffort != thinking) || (thinking == "off" && body.ReasoningEffort != "none") || len(body.Tools) != 6 {
					invalidRequest.Store(true)
					http.Error(w, "invalid synthetic request", 400)
					return
				}
				cap := body.MaxCompletionTokens
				if cap == 0 {
					cap = body.MaxTokens
				}
				if cap < 1 || cap > 2048 {
					invalidRequest.Store(true)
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
				request := requests.Add(1)
				if mode == "http-retry" {
					http.Error(w, "synthetic retryable unavailable", 503)
					return
				}
				if mode == "auth-failure" {
					http.Error(w, "synthetic unauthorized", 401)
					return
				}
				if mode == "redirect" {
					if r.URL.Path == "/v1/chat/completions" {
						http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
						return
					}
					invalidRequest.Store(true)
				}
				if mode == "deepseek-medium-history" && request > 1 {
					replayed := false
					for _, message := range body.Messages {
						if message.Role == "assistant" && len(message.ToolCalls) > 0 && message.ReasoningContent == "synthetic ordinary reasoning" {
							replayed = true
						}
					}
					if !replayed {
						invalidRequest.Store(true)
					}
				}
				if request == 1 || mode == "repeated-actions" && request <= 3 || mode == "request-limit" {
					tool := "browser_status"
					if mode == "forbidden-tool" {
						tool = "bash"
					}
					arguments := "{}"
					if mode == "repeated-actions" {
						tool = "browser_act"
						ref := "synthetic-ref-secret-one"
						if request == 3 {
							ref = "synthetic-ref-secret-two"
						}
						arguments = fmt.Sprintf(`{"operation":"click","ref":%q,"privateValue":"synthetic-argument-secret"}`, ref)
					}
					delta = map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("synthetic-call-%d", request), "type": "function", "function": map[string]any{"name": tool, "arguments": arguments}}}}
					finish = "tool_calls"
					if mode == "reasoning" || mode == "deepseek-medium-history" {
						delta["reasoning_content"] = "synthetic ordinary reasoning"
					}
				}
				usage := map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
				if mode == "positive-usage" {
					usage["completion_tokens_details"] = map[string]any{"reasoning_tokens": 1}
				}
				response := map[string]any{"id": "synthetic-response", "object": "chat.completion.chunk", "model": model, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}, "usage": usage}
				if mode == "no-usage" {
					delete(response, "usage")
				}
				if mode == "missing-model" {
					delete(response, "model")
				}
				chunk, _ := json.Marshal(response)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\n", chunk)
				if mode == "usage-snapshots" {
					snapshot, _ := json.Marshal(map[string]any{"id": "synthetic-response", "object": "chat.completion.chunk", "model": model, "choices": []any{}, "usage": usage})
					fmt.Fprintf(w, "data: %s\n\n", snapshot)
				}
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
			compat := map[string]any{"reasoningDisableMode": "none-effort", "supportsReasoningEffort": true}
			compat["alwaysSendMaxTokens"] = true
			if mode == "thinking-drift" {
				thinking = "medium"
				compat["reasoningEffortMap"] = map[string]string{"medium": "low"}
			}
			entry := map[string]any{"id": modelID, "name": "Synthetic wire boundary fixture", "reasoning": true, "compat": compat, "input": []string{"text"}, "contextWindow": 65536, "maxTokens": 128}
			if mode == "deepseek-medium-history" {
				compat["reasoningDisableMode"] = "lowest-effort"
				compat["reasoningContentField"] = "reasoning_content"
				compat["requiresReasoningContentForToolCalls"] = true
				compat["requiresReasoningContentForAllAssistantTurns"] = true
				compat["allowsSyntheticReasoningContentForToolCalls"] = false
				compat["replayReasoningContent"] = true
				entry["thinking"] = map[string]any{"mode": "effort", "efforts": []string{"low", "medium", "high", "xhigh", "max"}, "defaultLevel": "medium", "requiresEffort": false}
			}
			catalog, _ := json.Marshal(map[string]any{"providers": map[string]any{"local": map[string]any{"api": api, "baseUrl": upstream.URL + "/v1", "apiKey": "synthetic-test-key", "models": []any{entry}}}})
			if err := os.WriteFile(filepath.Join(source, "models.yml"), catalog, 0600); err != nil {
				t.Fatal(err)
			}
			spec := ompBrowserSpec(t)
			spec.RunID = "run_native_" + mode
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
			evidenceDir := t.TempDir()
			if err := os.Chmod(evidenceDir, 0700); err != nil {
				t.Fatal(err)
			}
			providerEnv := []string{"CODEBRIDGE_P20_QUALIFICATION_KEY=synthetic-qualification-env-secret"}
			storageFault := filepath.Join(t.TempDir(), "storage-fault")
			if mode == "evidence-failure" {
				realBun, err := exec.LookPath("bun")
				if err != nil {
					t.Fatal(err)
				}
				helper := t.TempDir()
				preload := filepath.Join(helper, "fault.cjs")
				// Fault the real evidence fd once between admission and fetch. Subsequent
				// writes recover, so the test detects retry-through-latched-failure bugs.
				patch := `const fs=require("node:fs");const {syncBuiltinESMExports}=require("node:module");
const open=fs.openSync,write=fs.writeSync,append=fs.appendFileSync;let target=-1,count=0;
fs.openSync=function(path,...args){const fd=open.call(this,path,...args);if(String(path).endsWith("run_native_evidence-failure.json"))target=fd;return fd;};
fs.writeSync=function(fd,...args){if(fd===target){count++;if(count===3){append(process.env.CODEBRIDGE_TEST_STORAGE_FAULT,"failed\\n");throw new Error("synthetic transient evidence failure");}if(count===4)append(process.env.CODEBRIDGE_TEST_STORAGE_FAULT,"recovered\\n");}return write.call(this,fd,...args);};syncBuiltinESMExports();`
				if err := os.WriteFile(preload, []byte(patch), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(helper, "bun"), []byte("#!/bin/sh\nexec \"$CODEBRIDGE_TEST_REAL_BUN\" --preload \"$CODEBRIDGE_TEST_PRELOAD\" \"$@\"\n"), 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", helper+string(os.PathListSeparator)+os.Getenv("PATH"))
				providerEnv = append(providerEnv, "CODEBRIDGE_TEST_REAL_BUN="+realBun, "CODEBRIDGE_TEST_PRELOAD="+preload, "CODEBRIDGE_TEST_STORAGE_FAULT="+storageFault)
			}
			if mode == "ordinary-no-evidence" {
				evidenceDir = ""
			}
			execution, err := NewOMP(Config{StateDir: source, BrowserEvidenceDir: evidenceDir, Environment: providerEnv}).Start(ctx, spec)
			if err != nil {
				t.Fatal("native restricted launch rejected")
			}
			for range execution.Events() {
			}
			outcome, _ := execution.Wait()
			effects, err := os.ReadFile(marker)
			if mode == "evidence-failure" {
				recovered, readErr := os.ReadFile(storageFault)
				if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 0 || readErr != nil || string(recovered) != "failed\\nrecovered\\n" {
					t.Fatalf("storage fault/recovery did not fail closed: status=%s requests=%d observed=%q readErr=%v", outcome.Status, requests.Load(), recovered, readErr)
				}
				return
			}
			if mode == "thinking-drift" {
				if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 0 {
					t.Fatal("thinking drift crossed dispatch boundary")
				}
				return
			}
			if mode == "http-retry" || mode == "redirect" || mode == "auth-failure" {
				if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 1 || invalidRequest.Load() {
					t.Fatal("failed/redirected request retried or crossed effect boundary")
				}
				return
			}
			if mode == "request-limit" {
				if outcome.Status == "completed" || err != nil || string(effects) != strings.Repeat("effect\n", 5) || requests.Load() != 5 || invalidRequest.Load() {
					t.Fatal("native acceptance failed to stop before sixth request")
				}
				return
			}
			if mode == "unavailable-model" || mode == "wrong-api" {
				if outcome.Status == "completed" || !os.IsNotExist(err) || requests.Load() != 0 {
					t.Fatal("unavailable or wrong API model did not fail before native dispatch")
				}
				return
			}
			if mode == "valid" || mode == "configured-high" || mode == "deepseek-medium-history" || mode == "reasoning" || mode == "positive-usage" || mode == "repeated-actions" || mode == "no-usage" || mode == "usage-snapshots" || mode == "ordinary-no-evidence" {
				calls, rounds, callback, repeats := 1, 2, "browser_status", 0
				if mode == "repeated-actions" {
					calls, rounds, callback, repeats = 3, 4, "browser_act", 1
				}
				if outcome.Status != "completed" || outcome.Output != "WIRE_GUARD_OK" || err != nil || string(effects) != strings.Repeat("effect\n", calls) || requests.Load() != int32(rounds) || invalidRequest.Load() {
					t.Fatalf("valid native decision did not complete authorized effects: status=%s category=%s requests=%d invalid=%t output=%q effects=%q effectError=%v", outcome.Status, outcome.ErrorCategory, requests.Load(), invalidRequest.Load(), outcome.Output, effects, err)
				}
				if mode == "ordinary-no-evidence" {
					return
				}
				raw, readErr := os.ReadFile(filepath.Join(evidenceDir, spec.RunID+".json"))
				var summary struct {
					Requests        int `json:"requests"`
					DecisionRounds  int `json:"decisionRounds"`
					HTTPAttempts    int `json:"httpAttempts"`
					NativeDecisions []struct {
						ElapsedMS    float64            `json:"elapsedMs"`
						FirstEventMS *float64           `json:"firstEventMs"`
						Verified     bool               `json:"verified"`
						Usage        map[string]float64 `json:"usage"`
					} `json:"nativeDecisions"`
					CallbackTimings []struct {
						Tool      string  `json:"tool"`
						ElapsedMS float64 `json:"elapsedMs"`
						Outcome   string  `json:"outcome"`
					} `json:"callbackTimings"`
					BrowserCalls             int `json:"browserCalls"`
					RepeatedCallbackRequests int `json:"repeatedCallbackRequests"`
					RepeatedExactActions     int `json:"repeatedExactActions"`
					Callbacks                map[string]struct {
						Attempted int `json:"attempted"`
						Completed int `json:"completed"`
						Refused   int `json:"refused"`
						Failed    int `json:"failed"`
					} `json:"callbacks"`
				}
				if readErr != nil || json.Unmarshal(raw, &summary) != nil {
					t.Fatal("native acceptance evidence missing or invalid")
				}
				counts := summary.Callbacks[callback]
				if summary.Requests != rounds || summary.DecisionRounds != rounds || summary.BrowserCalls != calls || counts.Attempted != calls || counts.Completed != calls || counts.Refused != 0 || counts.Failed != 0 || summary.RepeatedCallbackRequests != repeats || summary.RepeatedExactActions != repeats {
					t.Fatal("native evidence did not distinguish verified decisions, callback admission, completion, and exact repeats")
				}
				if summary.HTTPAttempts != rounds || len(summary.NativeDecisions) != rounds || len(summary.CallbackTimings) != calls {
					t.Fatal("native measurements lost attempts, decisions or callbacks")
				}
				for _, decision := range summary.NativeDecisions {
					if !decision.Verified || decision.ElapsedMS < 0 || decision.FirstEventMS == nil || *decision.FirstEventMS < 0 || *decision.FirstEventMS > decision.ElapsedMS {
						t.Fatal("invalid native decision timing boundary")
					}
					if mode == "no-usage" {
						if decision.Usage != nil {
							t.Fatal("missing usage fabricated as known")
						}
					} else if decision.Usage["prompt_tokens"] != 1 || decision.Usage["completion_tokens"] != 1 || decision.Usage["total_tokens"] != 2 {
						t.Fatal("cumulative streaming usage duplicated or lost")
					}
				}
				for _, callbackTime := range summary.CallbackTimings {
					if callbackTime.Outcome != "completed" || callbackTime.ElapsedMS < 0 {
						t.Fatal("invalid callback outcome or timing")
					}
				}
				for _, secret := range []string{"synthetic-test-key", "synthetic-run-token", "synthetic-qualification-env-secret", "synthetic ordinary reasoning", "synthetic-ref-secret", "synthetic-argument-secret", "WIRE_GUARD_OK", "authorized synthetic observation", "fingerprint", "arguments"} {
					if strings.Contains(string(raw), secret) {
						t.Fatal("native evidence persisted content or secret material")
					}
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

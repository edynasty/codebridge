package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise the consumer wire union, not broker-only structs: secure_fill
// has two field refs and must not require the unrelated single-action ref.
func TestSecureFillMCPActionRefUnion(t *testing.T) {
	for _, kind := range []string{"secure_fill", "click"} {
		t.Run(kind, func(t *testing.T) {
			f := newSecureFillFixture(t, true, "session")
			server := mcp.NewServer(&mcp.Implementation{Name: "secure-fill-regression", Version: "test"}, nil)
			f.d.registerBrowserTools(server, CallerLocalMCP)
			httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
			defer httpServer.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			client := mcp.NewClient(&mcp.Implementation{Name: "browser-consumer", Version: "test"}, nil)
			session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			action := map[string]any{"kind": kind}
			if kind == "secure_fill" {
				action["credential_id"] = f.credential.ID
				action["username_ref"] = f.input.Actions[0].UsernameRef
				action["password_ref"] = f.input.Actions[0].PasswordRef
			}
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "browser_act", Arguments: map[string]any{
				"browser_session_id": f.bws, "session_id": "ses_securefill", "page_id": f.page, "observation_id": f.input.ObservationID, "actions": []any{action},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if kind == "click" {
				if !result.IsError {
					t.Fatal("click without its target ref was accepted")
				}
				f.assertNoWrites(t)
				if len(f.journal(t)) != 0 {
					t.Fatal("invalid click reached dispatch journal")
				}
				return
			}
			if result.IsError {
				t.Fatalf("valid secure_fill rejected at MCP boundary: %+v", result.Content)
			}
			raw, err := json.Marshal(result.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			var out browserResultOutput
			if err := json.Unmarshal(raw, &out); err != nil {
				t.Fatal(err)
			}
			if len(out.Actions) != 1 || out.Actions[0].Status != "completed" {
				t.Fatalf("secure_fill did not complete: %+v", out)
			}
			f.fake.mu.Lock()
			user, pass := f.fake.filled[102], f.fake.filled[103]
			f.fake.mu.Unlock()
			if user != secureFillTestUser || pass != secureFillTestPassword {
				t.Fatal("secure_fill did not write the authorized credential pair")
			}
			f.assertPhases(t, out, "completed")
		})
	}
}

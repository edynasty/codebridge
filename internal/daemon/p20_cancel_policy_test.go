package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestP20MCPCancelPreservesRolePolicy(t *testing.T) {
	for _, deny := range []bool{true, false} {
		name := "role_allow"
		if deny {
			name = "role_deny_over_legacy_allow"
		}
		t.Run(name, func(t *testing.T) {
			d, store, agents, provider, spec := p20ManagedFixture(t)
			run, _ := p20Start(t, d, agents, provider, &spec)
			roleEffect := "allow"
			if deny {
				roleEffect = "deny"
			}
			projectTestRule(t, store, "role_cancel", roleEffect, "agent.cancel", agentSelector(spec))
			if deny {
				legacy := spec
				legacy.Role = ""
				projectTestRule(t, store, "legacy_cancel", "allow", "agent.cancel", agentSelector(legacy))
			}
			server := mcp.NewServer(&mcp.Implementation{Name: "p20-cancel", Version: "test"}, nil)
			d.registerAgentTools(server, CallerLocalMCP)
			httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
			defer httpServer.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			client := mcp.NewClient(&mcp.Implementation{Name: "consumer", Version: "test"}, nil)
			session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "agent_cancel", Arguments: map[string]any{"run_id": run.ID}})
			if err != nil {
				t.Fatal(err)
			}
			after, err := agents.Get(run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if deny {
				if !result.IsError || after.Terminal || !after.CancelRequestedAt.IsZero() {
					t.Fatal("role deny bypassed", result, after)
				}
			} else {
				if result.IsError || after.Status != "cancelled" || !after.Terminal {
					t.Fatal("explicit role cancellation did not terminate", result, after)
				}
			}
		})
	}
}

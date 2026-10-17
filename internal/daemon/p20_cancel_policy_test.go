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

func TestP20LocalAgentStartContinuesAfterSignedApproval(t *testing.T) {
	d, _, agents, provider, spec := p20ManagedFixture(t)
	spec.IdempotencyKey = "p20-local-approval-continuation"
	server := mcp.NewServer(&mcp.Implementation{Name: "p20-local-approval", Version: "test"}, nil)
	d.registerAgentTools(server, CallerLocalMCP)
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "consumer", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	type callOutcome struct {
		result *mcp.CallToolResult
		err    error
	}
	called := make(chan callOutcome, 1)
	go func() {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "agent_start", Arguments: spec})
		called <- callOutcome{result: result, err: err}
	}()

	var approvalID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		status, statusErr := d.approvals.status()
		if statusErr != nil {
			t.Fatal(statusErr)
		}
		if len(status.Pending) == 1 {
			approvalID = status.Pending[0].ApprovalID
			if status.Pending[0].Verb != "agent.start" || len(status.Pending[0].AllowedScopes) != 2 {
				t.Fatalf("agent approval = %+v", status.Pending[0])
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if approvalID == "" {
		t.Fatal("agent_start did not create a pending approval")
	}
	if _, err := d.approvals.decideLocal(approvalID, "allow", scopeSession); err != nil {
		t.Fatal(err)
	}
	result := <-called
	if result.err != nil || result.result == nil || result.result.IsError {
		t.Fatalf("continued agent_start = %+v, %v", result.result, result.err)
	}
	select {
	case launched := <-provider.launched:
		if launched.Role != spec.Role || launched.Model != spec.Model {
			t.Fatalf("provider launch binding = %+v", launched)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("approved request did not launch the provider")
	}
	var launchedRun struct {
		Run AgentRunRecord `json:"run"`
	}
	if err := json.Unmarshal(mustJSON(t, result.result.StructuredContent), &launchedRun); err != nil || launchedRun.Run.ID == "" {
		t.Fatalf("continued agent_start output = %+v, %v", launchedRun.Run, err)
	}
	got, err := agents.Get(launchedRun.Run.ID)
	if err != nil || got.ID != launchedRun.Run.ID || got.SessionID != spec.SessionID || got.ProjectID != spec.ProjectID {
		t.Fatalf("agent runtime did not retain approved run: %+v %v", got, err)
	}
}

package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type runtimeFixtureProvider struct{}

func (runtimeFixtureProvider) Describe() agentport.Description {
	return agentport.Description{ID: "fixture", ContractVersion: "1", Capabilities: agentport.Capabilities{Resume: true, Cancel: true, LiveEvents: true}, Autonomy: []agentport.AutonomyMode{{Name: "workspace-write", Ceiling: "workspace-write"}}}
}
func (runtimeFixtureProvider) Health(context.Context) agentport.Health {
	return agentport.Health{Status: "ok"}
}
func (runtimeFixtureProvider) Start(ctx context.Context, s agentport.StartSpec) (agentport.Execution, error) {
	ch := make(chan agentport.Event, 2)
	ch <- agentport.Event{Kind: "runtime", Session: &agentport.SessionRef{NativeID: "fixture-native"}, Raw: json.RawMessage(`{"secret":"raw-local-only"}`)}
	ch <- agentport.Event{Kind: "message", Text: "provider-final-known-secret", Raw: json.RawMessage(`{"reasoning":"hidden"}`)}
	close(ch)
	return &runtimeFixtureExecution{ctx: ctx, ch: ch}, nil
}

type runtimeFixtureExecution struct {
	ctx context.Context
	ch  chan agentport.Event
}

func (e *runtimeFixtureExecution) Events() <-chan agentport.Event { return e.ch }
func (e *runtimeFixtureExecution) Wait() (agentport.Outcome, error) {
	return agentport.Outcome{Status: "completed", Output: "provider-final-known-secret"}, nil
}
func (e *runtimeFixtureExecution) Cancel() error { return nil }
func (e *runtimeFixtureExecution) Process() agentport.ProcessIdentity {
	return agentport.ProcessIdentity{}
}

func TestRuntimeMCPAuthorityAndUIReplay(t *testing.T) {
	cfg := testConfig(t)
	raw, err := runtime.Open(filepath.Join(cfg.DataDir, "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cfg.DataDir, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	err = raw.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_mcp", Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		for _, class := range []runtime.CallerClass{runtime.CallerRemoteAI, runtime.CallerLocalMCP} {
			id := "ses_" + string(class)
			if err := tx.PutSession(runtime.Session{ID: id, ProjectID: "prj_mcp", CallerClass: class, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Store = &runtimeStoreAdapter{store: raw}
	cfg.EnableAgentTools = true
	cfg.Agents, err = NewAgentRuntime(cfg.Store, map[string]agentport.Provider{"fixture": runtimeFixtureProvider{}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.guardAllowForTests = true
	d.redactor.register("known-secret")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitForPath(t, cfg.MCPSocket)
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	remote := connectTestMCP(t, ctx, cfg.MCPSocket, d.Token())
	local := connectTestMCP(t, ctx, cfg.MCPSocket, "")
	args := map[string]any{"session_id": "ses_remote_ai", "project_id": "prj_mcp", "provider": "fixture", "autonomy": "workspace-write", "task": "work", "timeout_seconds": 30, "idempotency_key": "unique"}
	call := func(c *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := call(local, "agent_start", args); !r.IsError {
		t.Fatal("cross-class Session admitted")
	}
	denied := call(remote, "agent_start", args)
	if !denied.IsError {
		t.Fatal("unapproved execution admitted")
	}
	if stats, err := raw.Stats(); err != nil || stats.RunsTotal != 0 {
		t.Fatalf("approval refusal created execution: %+v %v", stats, err)
	}
	meta, err := json.Marshal(denied.Meta)
	if err != nil {
		t.Fatal(err)
	}
	var approval struct {
		Approval struct {
			ID    string `json:"approval_id"`
			Token string `json:"token"`
		} `json:"codebridge/approval"`
	}
	if err := json.Unmarshal(meta, &approval); err != nil {
		t.Fatal(err)
	}
	if approval.Approval.Token == "" {
		t.Fatal("UI-only approval token missing")
	}
	body, _ := json.Marshal(denied.StructuredContent)
	if strings.Contains(string(body), approval.Approval.Token) {
		t.Fatal("approval token leaked into model body")
	}
	allowed := call(remote, "approval_decide", map[string]any{"approval_id": approval.Approval.ID, "token": approval.Approval.Token, "decision": "allow", "scope": "once"})
	if allowed.IsError {
		t.Fatal("real approval path refused")
	}
	started := call(remote, "agent_start", args)
	if started.IsError {
		t.Fatalf("start refused: %v", started.StructuredContent)
	}
	var start agentOutput
	b, _ := json.Marshal(started.StructuredContent)
	if err := json.Unmarshal(b, &start); err != nil {
		t.Fatal(err)
	}
	if start.Run == nil {
		t.Fatal("missing accepted Run")
	}
	again := call(remote, "agent_start", args)
	var replay agentOutput
	b, _ = json.Marshal(again.StructuredContent)
	json.Unmarshal(b, &replay)
	if replay.Run == nil || replay.Run.ID != start.Run.ID {
		t.Fatal("idempotent retry spent another once grant or created a Run")
	}
	if cross := call(local, "agent_status", map[string]any{"run_id": start.Run.ID}); !cross.IsError {
		t.Fatal("cross-owner status exposed")
	}
	missing := call(remote, "events_wait", map[string]any{"session_id": "ses_remote_ai", "project_id": "prj_mcp", "token": "", "cursor": 0, "timeout_seconds": 1})
	if !missing.IsError {
		t.Fatal("UI visibility metadata treated as authorization")
	}
	var watch struct {
		Watch struct {
			Token string `json:"token"`
		} `json:"codebridge/runtime_watch"`
	}
	b, _ = json.Marshal(started.Meta)
	json.Unmarshal(b, &watch)
	cursor := int64(0)
	complete := false
	for !complete {
		waited := call(remote, "events_wait", map[string]any{"session_id": "ses_remote_ai", "project_id": "prj_mcp", "token": watch.Watch.Token, "cursor": cursor, "timeout_seconds": 1})
		if waited.IsError {
			t.Fatal("authorized UI replay refused")
		}
		b, _ = json.Marshal(waited.StructuredContent)
		if strings.Contains(string(b), "raw-local-only") || strings.Contains(string(b), "reasoning") || strings.Contains(string(b), "provider-final") {
			t.Fatal("raw/content/hidden output escaped journal metadata")
		}
		var events runtimeWaitOutput
		json.Unmarshal(b, &events)
		cursor = events.Cursor
		for _, event := range events.Events {
			if event.RunID == start.Run.ID && event.Kind == "run.completed" {
				complete = true
			}
		}
	}
	result := call(remote, "agent_result", map[string]any{"run_id": start.Run.ID})
	b, _ = json.Marshal(result.StructuredContent)
	if strings.Contains(string(b), "known-secret") || !strings.Contains(string(b), "provider-final-") {
		t.Fatalf("known-secret result boundary failed: %s", b)
	}
	if stats, err := raw.Stats(); err != nil || stats.RunsTotal != 1 || stats.RunsActive != 0 {
		t.Fatalf("Run durability: %+v %v", stats, err)
	}
	changed := map[string]any{}
	for key, value := range args {
		changed[key] = value
	}
	changed["task"] = "different work"
	conflict := call(remote, "agent_start", changed)
	b, _ = json.Marshal(conflict.StructuredContent)
	if !conflict.IsError || !strings.Contains(string(b), "idempotency_key_reused") {
		t.Fatalf("changed idempotency scope not rejected: %s", b)
	}
}

func TestAgentToolsDisabledByDefault(t *testing.T) {
	raw, err := runtime.Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	store := &runtimeStoreAdapter{store: raw}
	agents, err := NewAgentRuntime(store, map[string]agentport.Provider{"fixture": runtimeFixtureProvider{}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agents.Close() })

	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Agents = agents
		// EnableAgentTools intentionally left at default (false).
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	disabled := map[string]bool{
		"agent_start":  true,
		"agent_status": true,
		"agent_result": true,
		"agent_cancel": true,
		"runs_list":    true,
		"events_wait":  true,
	}
	for _, tc := range []struct {
		name  string
		token string
	}{
		{name: "remote_ai", token: d.Token()},
		{name: "local_mcp", token: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := connectTestMCP(t, ctx, d.Config().MCPSocket, tc.token)
			listed, err := client.ListTools(ctx, nil)
			if err != nil {
				t.Fatalf("ListTools: %v", err)
			}
			for _, tool := range listed.Tools {
				if disabled[tool.Name] {
					t.Fatalf("agent tool %q was exposed by default on %s", tool.Name, tc.name)
				}
			}
		})
	}
}

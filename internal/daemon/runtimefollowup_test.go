package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type runtimeFollowupObservedStore struct {
	*runtimeStoreAdapter
	read     chan struct{}
	readOnce sync.Once
}

func (s *runtimeFollowupObservedStore) EventsAfter(pos int64, limit int) ([]JournalEvent, error) {
	events, err := s.runtimeStoreAdapter.EventsAfter(pos, limit)
	s.readOnce.Do(func() { close(s.read) })
	return events, err
}

func runtimeFollowupFixture(t *testing.T, observeWait bool) (*runtime.Store, *runtimeFollowupObservedStore, *mcp.ClientSession, context.Context) {
	t.Helper()
	port, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = port.Close() })
	adapter := port.(*runtimeStoreAdapter)
	s := adapter.store
	if err := s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_followup"}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: "ses_followup", ProjectID: "prj_followup", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen})
	}); err != nil {
		t.Fatal(err)
	}
	agents, err := NewAgentRuntime(port, map[string]agentport.Provider{"fixture": runtimeFixtureProvider{}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agents.Close() })
	observed := &runtimeFollowupObservedStore{runtimeStoreAdapter: adapter, read: make(chan struct{})}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = port
		if observeWait {
			cfg.Store = observed
		}
		cfg.Agents = agents
		cfg.Secrets = newMemorySecretStore()
	})
	d.guardAllowForTests = true
	server := mcp.NewServer(&mcp.Implementation{Name: "runtime-followup-regression", Version: "test"}, nil)
	d.registerAgentTools(server, CallerRemoteAI)
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	t.Cleanup(httpServer.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "runtime-followup-consumer", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return s, observed, session, ctx
}

type runtimeFollowupWatch struct {
	Watch struct {
		RunID     string `json:"run_id"`
		SessionID string `json:"session_id"`
		ProjectID string `json:"project_id"`
		Token     string `json:"token"`
		Cursor    int64  `json:"cursor"`
	} `json:"codebridge/runtime_watch"`
}

func runtimeFollowupStatus(t *testing.T, ctx context.Context, client *mcp.ClientSession, runID string) (*mcp.CallToolResult, runtimeFollowupWatch) {
	t.Helper()
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "agent_status", Arguments: map[string]any{"run_id": runID}})
	if err != nil || result == nil || result.IsError {
		t.Fatalf("status refused: %+v, %v", result, err)
	}
	var watch runtimeFollowupWatch
	meta, err := json.Marshal(result.Meta)
	if err != nil || json.Unmarshal(meta, &watch) != nil || watch.Watch.Token == "" {
		t.Fatalf("missing private watch metadata: %+v, %v", result.Meta, err)
	}
	return result, watch
}

func TestRuntimeFollowupFastTerminalReplaysFromDeliveredMetadata(t *testing.T) {
	s, _, client, ctx := runtimeFollowupFixture(t, false)
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutRun(runtime.Run{ID: "run_fast_followup", SessionID: "ses_followup", ProjectID: "prj_followup", Kind: runtime.RunAgent, Status: runtime.RunRunning, Task: "private-task"})
	}); err != nil {
		t.Fatal(err)
	}
	run, err := s.FinishRun("run_fast_followup", runtime.RunCompleted, runtime.RunResult{Output: "private-output"}, "", time.Now(), false)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := s.EventsForStream(runtime.StreamRun(run.ID), run.LastSeq-1, 1)
	if err != nil || len(terminal) != 1 {
		t.Fatalf("terminal not durable: %+v %v", terminal, err)
	}
	if err := s.Update(func(tx *runtime.Tx) error {
		if _, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamRun(run.ID), SessionID: run.SessionID, ProjectID: run.ProjectID, Kind: "artifact.created", Payload: "private-artifact-path"}); err != nil {
			return err
		}
		_, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamSystem, Kind: "unrelated.after_terminal", Payload: "private-token"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	status, watch := runtimeFollowupStatus(t, ctx, client, run.ID)
	if watch.Watch.RunID != run.ID || watch.Watch.SessionID != run.SessionID || watch.Watch.ProjectID != run.ProjectID || watch.Watch.Cursor != terminal[0].Pos-1 {
		t.Fatalf("fast terminal placed behind sampled head: %+v", watch)
	}
	body, _ := json.Marshal(status.StructuredContent)
	content, _ := json.Marshal(status.Content)
	if strings.Contains(string(body), watch.Watch.Token) || strings.Contains(string(content), watch.Watch.Token) || strings.Contains(string(body), "private-task") || strings.Contains(string(body), "private-output") {
		t.Fatal("watch token or private Run content leaked into model-visible body")
	}
	waited, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "events_wait", Arguments: map[string]any{
		"session_id": watch.Watch.SessionID, "project_id": watch.Watch.ProjectID, "token": watch.Watch.Token, "cursor": watch.Watch.Cursor, "timeout_seconds": 1,
	}})
	if err != nil || waited.IsError {
		t.Fatalf("fast terminal replay refused: %+v %v", waited, err)
	}
	encoded, _ := json.Marshal(waited.StructuredContent)
	var out runtimeWaitOutput
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("invalid terminal replay: %s %v", encoded, err)
	}
	terminalCount := 0
	for _, event := range out.Events {
		if event.RunID == run.ID && event.Kind == "run.completed" && event.Pos == terminal[0].Pos {
			terminalCount++
		}
	}
	if terminalCount != 1 {
		t.Fatalf("fast terminal was skipped or duplicated behind artifact: %s", encoded)
	}
	for _, secret := range []string{watch.Watch.Token, "private-task", "private-output", "private-token", "private-artifact-path"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatal("replay exposed private metadata or payload")
		}
	}
}

func TestRuntimeFollowupClosingSessionInvalidatesActiveWait(t *testing.T) {
	s, observed, client, ctx := runtimeFollowupFixture(t, true)
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutRun(runtime.Run{ID: "run_wait_followup", SessionID: "ses_followup", ProjectID: "prj_followup", Kind: runtime.RunAgent, Status: runtime.RunCompleted})
	}); err != nil {
		t.Fatal(err)
	}
	_, watch := runtimeFollowupStatus(t, ctx, client, "run_wait_followup")
	type result struct {
		out *mcp.CallToolResult
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "events_wait", Arguments: map[string]any{
			"session_id": watch.Watch.SessionID, "project_id": watch.Watch.ProjectID, "token": watch.Watch.Token, "cursor": watch.Watch.Cursor, "timeout_seconds": 3,
		}})
		done <- result{out, err}
	}()
	select {
	case <-observed.read:
	case <-time.After(3 * time.Second):
		t.Fatal("wait did not reach its first authorized journal read")
	}
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutSession(runtime.Session{ID: "ses_followup", ProjectID: "prj_followup", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionArchived})
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.err != nil || result.out == nil || !result.out.IsError {
			t.Fatalf("closed Session retained active wait: %+v %v", result.out, result.err)
		}
		encoded, _ := json.Marshal(result.out.StructuredContent)
		var out runtimeWaitOutput
		if json.Unmarshal(encoded, &out) != nil || out.Error == nil || out.Error.Category != "permission_denied" || out.Error.Reason != "session_not_owned" || len(out.Events) != 0 || strings.Contains(string(encoded), watch.Watch.Token) {
			t.Fatalf("closed Session returned unsafe replay/refusal: %s", encoded)
		}
	case <-time.After(time.Second):
		t.Fatal("Session closure did not invalidate wait before normal timeout")
	}
}

package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
	storev1 "github.com/edynasty/codebridge/schema/store/v1"
	storev2 "github.com/edynasty/codebridge/schema/store/v2"
	storev3 "github.com/edynasty/codebridge/schema/store/v3"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise a real v3 database through forward migration and the unified MCP
// server, not a reconstructed v4 record or a broker-only ownership check.
// No browser, Keychain or production daemon is started by this regression.
func TestUnifiedBrowserLegacyIdentityBoundary(t *testing.T) {
	const legacyID = "bws_aaabbbcccdddeeefffaaabbb"
	const ownerSession = "ses_legacy"
	path := filepath.Join(t.TempDir(), "runtime.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`,
		storev1.SQL(), storev2.SQL(), storev3.SQL(),
		`INSERT INTO schema_version VALUES (1, 1), (2, 1), (3, 1)`,
		`INSERT INTO sessions (id, caller_class, status, created_at, updated_at)
			VALUES ('ses_legacy', 'local_ui', 'open', 1, 1)`,
		`INSERT INTO browser_sessions (id, session_id, profile_path, state, pid, created_ms, updated_ms)
			VALUES ('bws_aaabbbcccdddeeefffaaabbb', 'ses_legacy',
			'/data/browser/profiles/bws_aaabbbcccdddeeefffaaabbb', 'active', 123, 1, 1)`,
		`INSERT INTO grants (id, verb, selector, scope, session_id, channel, created_at)
			VALUES ('grt_legacy', 'browser.browse', '', 'always', 'ses_legacy', 'local_ui', 1)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.BrowserPolicy = BrowserPolicyAsk
	})
	d.guardAllowForTests = true
	d.newBrowserEngineForTests = func() browserEngine {
		t.Error("refused or retired identity reached browser construction")
		return newFakeBrowserEngine()
	}
	brokerStore := browserBrokerStore(store)
	record, err := brokerStore.GetBrowserSession(legacyID)
	if err != nil || record.State != "failed" || record.PID != 0 || record.ProfileID != legacyID {
		t.Fatalf("migrated audit record: %+v, %v", record, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connect := func(class CallerClass) *mcp.ClientSession {
		t.Helper()
		server := d.newMCPServer(class, false)
		httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
		t.Cleanup(httpServer.Close)
		client := mcp.NewClient(&mcp.Implementation{Name: "unified-browser-boundary", Version: "test"}, nil)
		session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	owner := connect(CallerClass(runtime.CallerLocalUI))
	foreign := connect(CallerLocalMCP)
	unboundDelegate := connect(CallerAgentInternal)
	call := func(t *testing.T, client *mcp.ClientSession, tool string, args map[string]any) (*mcp.CallToolResult, browserSessionOutput) {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var out browserSessionOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return result, out
	}
	refusal := func(t *testing.T, result *mcp.CallToolResult, out browserSessionOutput, category, reason string) {
		t.Helper()
		// Broker refusals use the SDK's textual failure envelope, while approval
		// requests carry structured output. Assert stable codes, not prose.
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError || !strings.Contains(string(raw), category) || (reason != "" && !strings.Contains(string(raw), reason)) {
			t.Fatalf("want %s/%s refusal, got result=%s output=%+v", category, reason, raw, out)
		}
	}
	t.Run("agent_internal_without_callback_lease", func(t *testing.T) {
		result, out := call(t, unboundDelegate, "browser_status", map[string]any{"browser_session_id": legacyID, "session_id": ownerSession})
		refusal(t, result, out, "permission_denied", "session_not_owned")
	})
	for _, tool := range []string{"browser_status", "browser_stop", "browser_navigate", "browser_observe", "browser_act", "browser_auth_required"} {
		t.Run("foreign_class_"+tool, func(t *testing.T) {
			args := map[string]any{"browser_session_id": legacyID, "session_id": ownerSession}
			switch tool {
			case "browser_navigate":
				args["url"] = "https://example.test/"
			case "browser_observe":
				args["page_id"] = "bpg_retired"
			case "browser_act":
				args["page_id"] = "bpg_retired"
				args["observation_id"] = "obs_retired"
				args["actions"] = []any{map[string]any{"kind": "click", "ref": "ref_retired"}}
			case "browser_auth_required":
				args["page_id"] = "bpg_retired"
				args["reason"] = "caller_declared"
			}
			result, out := call(t, foreign, tool, args)
			refusal(t, result, out, "permission_denied", "session_not_owned")
		})
	}
	t.Run("foreign_start_has_no_profile_side_effect", func(t *testing.T) {
		before, err := brokerStore.ListBrowserProfiles("")
		if err != nil {
			t.Fatal(err)
		}
		result, out := call(t, foreign, "browser_start", map[string]any{"session_id": ownerSession})
		// Check side effects even when the wire refusal is incorrect.
		after, err := brokerStore.ListBrowserProfiles("")
		if err != nil || len(after) != len(before) {
			t.Errorf("foreign start staged profile metadata: before=%d after=%d err=%v", len(before), len(after), err)
		}
		refusal(t, result, out, "permission_denied", "session_not_owned")
	})
	t.Run("owner_can_read_terminal_audit_metadata", func(t *testing.T) {
		result, out := call(t, owner, "browser_status", map[string]any{"browser_session_id": legacyID, "session_id": ownerSession})
		if result.IsError || out.Error != nil || out.State != "failed" || out.EngineLive || out.PID != 0 {
			t.Fatalf("owner terminal status: %+v", out)
		}
	})
	t.Run("legacy_identity_cannot_navigate_or_become_profile", func(t *testing.T) {
		result, out := call(t, owner, "browser_navigate", map[string]any{"browser_session_id": legacyID, "session_id": ownerSession, "url": "https://example.test/"})
		refusal(t, result, out, "invalid_state", "unknown_session")
		result, out = call(t, owner, "browser_start", map[string]any{"session_id": ownerSession, "profile_id": legacyID})
		refusal(t, result, out, "invalid_state", "invalid_params")
	})
	t.Run("legacy_grant_does_not_authorize_new_profile", func(t *testing.T) {
		result, out := call(t, owner, "browser_start", map[string]any{"session_id": ownerSession})
		refusal(t, result, out, "approval_required", "")
		if !validBrowserProfileID(out.ProfileID) || out.ProfileID == legacyID || out.Approval == nil {
			t.Fatalf("new identity must require its own approval: %+v", out)
		}
	})
	after, err := brokerStore.GetBrowserSession(legacyID)
	if err != nil || after.State != "failed" || after.PID != 0 || after.ProfileID != record.ProfileID {
		t.Fatalf("legacy audit identity changed: %+v, %v", after, err)
	}
}

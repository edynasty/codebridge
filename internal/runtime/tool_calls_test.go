package runtime

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestToolCallsRecordListFilterAndDetail(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	base := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	records := []ToolCallRecord{
		{
			At:            base,
			CallerClass:   string(CallerRemoteAI),
			ClientName:    "ChatGPT",
			ToolName:      "read",
			TargetSummary: "internal/daemon/mcpserver.go",
			ArgsJSON:      `{"path":"internal/daemon/mcpserver.go"}`,
			ResultSummary: "package daemon\n// secret-value",
			Status:        ToolCallOK,
			DurationMS:    12,
		},
		{
			At:            base.Add(2 * time.Second),
			CallerClass:   string(CallerRemoteAI),
			ClientName:    "ChatGPT",
			ToolName:      "bash",
			TargetSummary: "go test ./...",
			ArgsJSON:      `{"command":"go test ./...","cwd":"/repo"}`,
			ResultSummary: "native_shell_grant_required",
			Status:        ToolCallDenied,
			ErrorCategory: "permission_denied",
			ErrorMessage:  "native_shell_grant_required: grant shell access",
			DurationMS:    4,
		},
		{
			At:            base.Add(5 * time.Second),
			CallerClass:   string(CallerLocalMCP),
			ClientName:    "mcp-stdio",
			ToolName:      "browser_start",
			TargetSummary: "ses_abc",
			ArgsJSON:      `{"session_id":"ses_abc"}`,
			ResultSummary: "approval_required",
			Status:        ToolCallApprovalRequired,
			ErrorCategory: "approval_required",
			DurationMS:    30,
		},
	}

	ids := make([]string, 0, len(records))
	for _, rec := range records {
		id, err := store.RecordToolCall(context.Background(), rec)
		if err != nil {
			t.Fatalf("RecordToolCall(%s): %v", rec.ToolName, err)
		}
		ids = append(ids, id)
	}

	redact := func(s string) string {
		return strings.ReplaceAll(s, "secret-value", "[REDACTED]")
	}

	page1, err := store.ListToolCalls(context.Background(), ToolCallsListArgs{Limit: 2}, redact)
	if err != nil {
		t.Fatalf("ListToolCalls page1: %v", err)
	}
	if len(page1.Calls) != 2 || !page1.HasMore || page1.NextCursor == 0 {
		t.Fatalf("page1 pagination unexpected: %+v", page1)
	}
	if page1.Calls[0].CallID != ids[2] || page1.Calls[1].CallID != ids[1] {
		t.Fatalf("newest-first ordering wrong: got %s, %s", page1.Calls[0].CallID, page1.Calls[1].CallID)
	}
	if page1.Stats.TotalCount != 3 || page1.Stats.OKCount != 1 || page1.Stats.DeniedCount != 1 || page1.Stats.ApprovalCount != 1 {
		t.Fatalf("stats mismatch: %+v", page1.Stats)
	}
	if page1.Stats.AvgDurationMS != 15 {
		t.Fatalf("avg_duration_ms = %d, want 15", page1.Stats.AvgDurationMS)
	}
	if len(page1.Stats.DistinctTools) != 3 {
		t.Fatalf("distinct_tools = %v", page1.Stats.DistinctTools)
	}

	page2, err := store.ListToolCalls(context.Background(), ToolCallsListArgs{BeforeID: page1.NextCursor, Limit: 2}, redact)
	if err != nil {
		t.Fatalf("ListToolCalls page2: %v", err)
	}
	if len(page2.Calls) != 1 || page2.HasMore || page2.Calls[0].CallID != ids[0] {
		t.Fatalf("page2 unexpected: %+v", page2)
	}
	if strings.Contains(page2.Calls[0].ResultPreview, "secret-value") || !strings.Contains(page2.Calls[0].ResultPreview, "[REDACTED]") {
		t.Fatalf("redaction did not run on list preview: %q", page2.Calls[0].ResultPreview)
	}

	filtered, err := store.ListToolCalls(context.Background(), ToolCallsListArgs{
		ToolName:    "bash",
		Status:      "denied",
		CallerClass: "remote_ai",
		Query:       "go test",
	}, redact)
	if err != nil {
		t.Fatalf("ListToolCalls filtered: %v", err)
	}
	if len(filtered.Calls) != 1 || filtered.Calls[0].CallID != ids[1] {
		t.Fatalf("filtered calls = %+v", filtered.Calls)
	}

	detail, err := store.GetToolCall(context.Background(), ids[0], redact)
	if err != nil {
		t.Fatalf("GetToolCall: %v", err)
	}
	if detail.Call.CallID != ids[0] || !strings.Contains(detail.Call.ResultSummary, "[REDACTED]") || strings.Contains(detail.Call.ResultSummary, "secret-value") {
		t.Fatalf("detail redaction/payload mismatch: %+v", detail.Call)
	}
	if detail.Call.ArgsBytes == 0 || detail.Call.EstArgsTokens == 0 || detail.Call.ResultBytes == 0 || detail.Call.EstResultTokens == 0 {
		t.Fatalf("expected auto-populated payload telemetry on detail: %+v", detail.Call)
	}
}

func TestEstimateTextTokens(t *testing.T) {
	if got := EstimateTextTokens(""); got != 0 {
		t.Fatalf("empty string = %d, want 0", got)
	}
	ascii := EstimateTextTokens("hello world 1234") // 16 ASCII alnum/space -> 400/100 = 4
	if ascii != 4 {
		t.Fatalf("ascii tokens = %d, want 4", ascii)
	}
	cjk := EstimateTextTokens("代码统计测试") // 6 CJK runes -> 6 tokens
	if cjk != 6 {
		t.Fatalf("cjk tokens = %d, want 6", cjk)
	}
	jsonTok := EstimateTextTokens(`{"k":"v"}`)
	if jsonTok <= EstimateTextTokens("abcdefghi") {
		t.Fatalf("expected JSON punctuation (%d) to estimate higher than plain ASCII (%d)", jsonTok, EstimateTextTokens("abcdefghi"))
	}
}

func TestToolCallsTokenTelemetryAndAggregates(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	// Record 22 calls so RecentSeries (max 20) and ToolBreakdown are exercised.
	for i := 0; i < 20; i++ {
		_, err := store.RecordToolCall(context.Background(), ToolCallRecord{
			At:              base.Add(time.Duration(i) * time.Second),
			CallerClass:     string(CallerRemoteAI),
			ToolName:        "read",
			ArgsJSON:        `{"path":"a.go"}`,
			ResultSummary:   "package a",
			Status:          ToolCallOK,
			DurationMS:      10 + int64(i),
			ArgsBytes:       20,
			ResultBytes:     100,
			EstArgsTokens:   6,
			EstResultTokens: 24,
		})
		if err != nil {
			t.Fatalf("RecordToolCall read #%d: %v", i, err)
		}
	}
	// One huge truncated call whose untruncated telemetry must be preserved.
	hugeID, err := store.RecordToolCall(context.Background(), ToolCallRecord{
		At:              base.Add(30 * time.Second),
		CallerClass:     string(CallerRemoteAI),
		ToolName:        "read_batch",
		ArgsJSON:        `{"items":[{"path":"big.go"}]}`,
		ResultSummary:   strings.Repeat("x", 20000),
		ResultTruncated: true,
		Status:          ToolCallOK,
		DurationMS:      80,
		ArgsBytes:       40,
		ResultBytes:     40000,
		EstArgsTokens:   15,
		EstResultTokens: 10000,
	})
	if err != nil {
		t.Fatalf("RecordToolCall huge: %v", err)
	}
	lastID, err := store.RecordToolCall(context.Background(), ToolCallRecord{
		At:              base.Add(40 * time.Second),
		CallerClass:     string(CallerRemoteAI),
		ToolName:        "bash",
		ArgsJSON:        `{"command":"go test"}`,
		ResultSummary:   "FAIL",
		Status:          ToolCallError,
		DurationMS:      200,
		ArgsBytes:       25,
		ResultBytes:     4,
		EstArgsTokens:   8,
		EstResultTokens: 2,
	})
	if err != nil {
		t.Fatalf("RecordToolCall last: %v", err)
	}

	page, err := store.ListToolCalls(context.Background(), ToolCallsListArgs{Limit: 5}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls: %v", err)
	}
	st := page.Stats
	wantArgsTokens := int64(20*6 + 15 + 8)
	wantResultTokens := int64(20*24 + 10000 + 2)
	wantTotalTokens := wantArgsTokens + wantResultTokens
	if st.TotalArgsTokens != wantArgsTokens || st.TotalResultTokens != wantResultTokens || st.TotalTokens != wantTotalTokens {
		t.Fatalf("token totals mismatch: got args=%d res=%d total=%d; want %d/%d/%d",
			st.TotalArgsTokens, st.TotalResultTokens, st.TotalTokens, wantArgsTokens, wantResultTokens, wantTotalTokens)
	}
	if st.PeakCallTokens != 10015 {
		t.Fatalf("PeakCallTokens = %d, want 10015", st.PeakCallTokens)
	}
	if st.LastCallTokens != 10 {
		t.Fatalf("LastCallTokens = %d, want 10", st.LastCallTokens)
	}
	if st.TruncatedResultCount != 1 {
		t.Fatalf("TruncatedResultCount = %d, want 1", st.TruncatedResultCount)
	}
	if len(st.RecentSeries) != 20 {
		t.Fatalf("RecentSeries len = %d, want 20", len(st.RecentSeries))
	}
	// Chronological oldest -> newest: last point must be lastID, second-to-last must be hugeID.
	if st.RecentSeries[19].CallID != lastID || st.RecentSeries[18].CallID != hugeID {
		t.Fatalf("RecentSeries ordering mismatch: tail=%+v", st.RecentSeries[18:])
	}
	if len(st.ToolBreakdown) != 3 || st.ToolBreakdown[0].ToolName != "read_batch" || st.ToolBreakdown[0].TotalTokens != 10015 {
		t.Fatalf("ToolBreakdown unexpected: %+v", st.ToolBreakdown)
	}

	// Verify untruncated byte count survives GetToolCall even though ResultSummary was bounded to 16KB.
	detail, err := store.GetToolCall(context.Background(), hugeID, nil)
	if err != nil {
		t.Fatalf("GetToolCall huge: %v", err)
	}
	if !detail.Call.ResultTruncated || len(detail.Call.ResultSummary) > maxToolCallResultBytes {
		t.Fatalf("expected truncated summary <= %d, got len=%d truncated=%v", maxToolCallResultBytes, len(detail.Call.ResultSummary), detail.Call.ResultTruncated)
	}
	if detail.Call.ResultBytes != 40000 || detail.Call.EstResultTokens != 10000 {
		t.Fatalf("untruncated telemetry lost: bytes=%d tok=%d", detail.Call.ResultBytes, detail.Call.EstResultTokens)
	}
}

func TestMigrateV12ToV13BackfillsToolCallTokens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")

	// Build a v12 database by running migrations 1..12 directly.
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if _, err := tx.Exec(`CREATE TABLE ` + ledgerTable + ` (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("create ledger: %v", err)
	}
	for _, m := range migrations[:12] {
		if err := m.apply(tx); err != nil {
			t.Fatalf("apply v%d: %v", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO `+ledgerTable+` (version, applied_at) VALUES (?, 1)`, m.version); err != nil {
			t.Fatalf("ledger v%d: %v", m.version, err)
		}
	}
	args1 := `{"path":"README.md"}`
	res1 := "你好世界 hello world"
	if _, err := tx.Exec(`
		INSERT INTO mcp_tool_calls (
			call_id, at_ms, caller_class, client_name, tool_name, target_summary,
			args_json, args_truncated, result_summary, result_truncated,
			status, error_category, error_message, duration_ms
		) VALUES ('call_legacy01', 1765281600000, 'remote_ai', 'ChatGPT', 'read', 'README.md', ?, 0, ?, 0, 'ok', '', '', 15)`,
		args1, res1,
	); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit v12: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close v12: %v", err)
	}

	// Open with current binary -> must migrate v12 -> v13 and backfill legacy row.
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open (v12->v13): %v", err)
	}
	defer store.Close()

	ver, err := store.readVersion()
	if err != nil || ver != SchemaVersion {
		t.Fatalf("schema version = %d (err=%v), want %d", ver, err, SchemaVersion)
	}
	detail, err := store.GetToolCall(context.Background(), "call_legacy01", nil)
	if err != nil {
		t.Fatalf("GetToolCall legacy: %v", err)
	}
	if detail.Call.ArgsBytes != int64(len(args1)) || detail.Call.EstArgsTokens != EstimateTextTokens(args1) {
		t.Fatalf("backfilled args mismatch: bytes=%d tok=%d", detail.Call.ArgsBytes, detail.Call.EstArgsTokens)
	}
	if detail.Call.ResultBytes != int64(len(res1)) || detail.Call.EstResultTokens != EstimateTextTokens(res1) {
		t.Fatalf("backfilled result mismatch: bytes=%d tok=%d", detail.Call.ResultBytes, detail.Call.EstResultTokens)
	}
	page, err := store.ListToolCalls(context.Background(), ToolCallsListArgs{Limit: 10}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls: %v", err)
	}
	wantTotal := EstimateTextTokens(args1) + EstimateTextTokens(res1)
	if page.Stats.TotalTokens != wantTotal || page.Stats.LastCallTokens != wantTotal {
		t.Fatalf("migrated stats mismatch: %+v (want %d)", page.Stats, wantTotal)
	}
}

func TestListToolCallsUnchangedAndSkipStats(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	base := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if _, err := store.RecordToolCall(ctx, ToolCallRecord{
			At:            base.Add(time.Duration(i) * time.Second),
			CallerClass:   string(CallerRemoteAI),
			ToolName:      "read_batch",
			ArgsJSON:      `{"items":[{"path":"a.go"}]}`,
			ResultSummary: "1: package a",
			Status:        ToolCallOK,
			DurationMS:    10,
		}); err != nil {
			t.Fatalf("RecordToolCall %d: %v", i, err)
		}
	}

	first, err := store.ListToolCalls(ctx, ToolCallsListArgs{Limit: 2}, nil)
	if err != nil {
		t.Fatalf("first ListToolCalls: %v", err)
	}
	if first.LatestID != 3 || first.Unchanged || first.Stats.TotalCount != 3 || len(first.Calls) != 2 {
		t.Fatalf("unexpected first page: %+v", first)
	}

	// Polling with matching IfChangedAfterID returns unchanged without rows or stats.
	idle, err := store.ListToolCalls(ctx, ToolCallsListArgs{Limit: 2, IfChangedAfterID: first.LatestID}, nil)
	if err != nil {
		t.Fatalf("idle ListToolCalls: %v", err)
	}
	if !idle.Unchanged || idle.LatestID != 3 || len(idle.Calls) != 0 || idle.Stats.TotalCount != 0 {
		t.Fatalf("expected unchanged empty response, got %+v", idle)
	}

	// Pagination with SkipStats skips aggregate queries while returning the next slice.
	page2, err := store.ListToolCalls(ctx, ToolCallsListArgs{Limit: 2, BeforeID: first.NextCursor, SkipStats: true}, nil)
	if err != nil {
		t.Fatalf("page2 SkipStats: %v", err)
	}
	if page2.Unchanged || len(page2.Calls) != 1 || page2.Stats.TotalCount != 0 || len(page2.Stats.ToolBreakdown) != 0 {
		t.Fatalf("unexpected SkipStats page2: %+v", page2)
	}

	// New call advances LatestID so polling with stale IfChangedAfterID returns full fresh page.
	if _, err := store.RecordToolCall(ctx, ToolCallRecord{
		At:            base.Add(10 * time.Second),
		CallerClass:   string(CallerRemoteAI),
		ToolName:      "bash",
		ArgsJSON:      `{"command":"echo ok"}`,
		ResultSummary: "ok",
		Status:        ToolCallOK,
		DurationMS:    5,
	}); err != nil {
		t.Fatalf("RecordToolCall 4: %v", err)
	}
	fresh, err := store.ListToolCalls(ctx, ToolCallsListArgs{Limit: 2, IfChangedAfterID: first.LatestID}, nil)
	if err != nil {
		t.Fatalf("fresh ListToolCalls: %v", err)
	}
	if fresh.Unchanged || fresh.LatestID != 4 || fresh.Stats.TotalCount != 4 || len(fresh.Calls) != 2 || fresh.Calls[0].ToolName != "bash" {
		t.Fatalf("expected fresh page after new call, got %+v", fresh)
	}
}

func TestToolCallsPrincipalPersistenceFilterAndMigrationV14ToV15(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")

	// Build a v14 database directly using migrations[:14].
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if _, err := tx.Exec(`CREATE TABLE ` + ledgerTable + ` (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("create ledger: %v", err)
	}
	for _, m := range migrations[:14] {
		if err := m.apply(tx); err != nil {
			t.Fatalf("apply v%d: %v", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO `+ledgerTable+` (version, applied_at) VALUES (?, 1)`, m.version); err != nil {
			t.Fatalf("ledger v%d: %v", m.version, err)
		}
	}
	if _, err := tx.Exec(`
		INSERT INTO mcp_tool_calls (
			call_id, at_ms, caller_class, client_name, tool_name, target_summary,
			args_json, args_truncated, result_summary, result_truncated,
			status, error_category, error_message, duration_ms,
			args_bytes, result_bytes, est_args_tokens, est_result_tokens
		) VALUES ('call_v14legacy', 1765281600000, 'remote_ai', 'ChatGPT', 'read', 'a.go', '{}', 0, 'ok', 0, 'ok', '', '', 10, 2, 2, 1, 1)`); err != nil {
		t.Fatalf("insert v14 row: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit v14: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close v14: %v", err)
	}

	// Open with current binary -> must migrate v14 -> latest (>= v15) with backup.
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open (v14->v%d): %v", SchemaVersion, err)
	}
	defer store.Close()

	ver, err := store.readVersion()
	if err != nil || ver != SchemaVersion || SchemaVersion < 15 {
		t.Fatalf("schema version = %d (SchemaVersion=%d, err=%v), want %d (>=15)", ver, SchemaVersion, err, SchemaVersion)
	}
	if backups := backupsOf(path); len(backups) != 1 {
		t.Fatalf("expected 1 backup on v14->v%d migration, got %v", SchemaVersion, backups)
	}

	ctx := context.Background()
	legacy, err := store.GetToolCall(ctx, "call_v14legacy", nil)
	if err != nil {
		t.Fatalf("GetToolCall legacy: %v", err)
	}
	if legacy.Call.PrincipalID != "" {
		t.Fatalf("legacy principal_id = %q, want empty", legacy.Call.PrincipalID)
	}
	if legacy.Call.HostID != "" {
		t.Fatalf("legacy host_id = %q, want empty", legacy.Call.HostID)
	}

	base := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	idTunnel, err := store.RecordToolCall(ctx, ToolCallRecord{
		At:          base,
		CallerClass: string(CallerRemoteAI),
		PrincipalID: "tunnel:tun_1",
		ClientName:  "ChatGPT",
		ToolName:    "read",
		ArgsJSON:    `{"path":"a.go"}`,
		Status:      ToolCallOK,
	})
	if err != nil {
		t.Fatalf("RecordToolCall tunnel: %v", err)
	}
	idHub, err := store.RecordToolCall(ctx, ToolCallRecord{
		At:          base.Add(time.Second),
		CallerClass: string(CallerRemoteAI),
		PrincipalID: "hub:hub_home",
		ClientName:  "Gemini CLI",
		ToolName:    "bash",
		ArgsJSON:    `{"command":"ls"}`,
		Status:      ToolCallOK,
	})
	if err != nil {
		t.Fatalf("RecordToolCall hub: %v", err)
	}

	// Filter by PrincipalID.
	hubOnly, err := store.ListToolCalls(ctx, ToolCallsListArgs{PrincipalID: "hub:hub_home"}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls hubOnly: %v", err)
	}
	if len(hubOnly.Calls) != 1 || hubOnly.Calls[0].CallID != idHub || hubOnly.Calls[0].PrincipalID != "hub:hub_home" {
		t.Fatalf("unexpected hubOnly calls: %+v", hubOnly.Calls)
	}
	if len(hubOnly.Stats.DistinctPrincipals) != 2 {
		t.Fatalf("distinct_principals = %v, want 2 principals", hubOnly.Stats.DistinctPrincipals)
	}

	// Detail includes PrincipalID.
	detail, err := store.GetToolCall(ctx, idTunnel, nil)
	if err != nil {
		t.Fatalf("GetToolCall tunnel: %v", err)
	}
	if detail.Call.PrincipalID != "tunnel:tun_1" {
		t.Fatalf("detail principal_id = %q, want tunnel:tun_1", detail.Call.PrincipalID)
	}
}

func TestDeleteToolCallsAndClientFilter(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	base := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	idMuse, err := store.RecordToolCall(ctx, ToolCallRecord{
		At:          base,
		CallerClass: string(CallerRemoteAI),
		PrincipalID: "hub:embedded:emb_1",
		ClientName:  "Muse",
		ToolName:    "health",
		Status:      ToolCallOK,
	})
	if err != nil {
		t.Fatal(err)
	}
	idGemini, err := store.RecordToolCall(ctx, ToolCallRecord{
		At:          base.Add(time.Second),
		CallerClass: string(CallerRemoteAI),
		PrincipalID: "hub:embedded:emb_1",
		ClientName:  "Gemini Web",
		ToolName:    "project_list",
		Status:      ToolCallOK,
	})
	if err != nil {
		t.Fatal(err)
	}
	idChatGPT, err := store.RecordToolCall(ctx, ToolCallRecord{
		At:          base.Add(2 * time.Second),
		CallerClass: string(CallerRemoteAI),
		PrincipalID: "tunnel:tun_1",
		ClientName:  "openai-mcp 1.0.0",
		ToolName:    "read",
		Status:      ToolCallOK,
	})
	if err != nil {
		t.Fatal(err)
	}

	// DistinctClients and ClientName filter.
	museOnly, err := store.ListToolCalls(ctx, ToolCallsListArgs{ClientName: "Muse"}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls(ClientName=Muse): %v", err)
	}
	if len(museOnly.Calls) != 1 || museOnly.Calls[0].CallID != idMuse {
		t.Fatalf("unexpected museOnly calls: %+v", museOnly.Calls)
	}
	if len(museOnly.Stats.DistinctClients) != 3 {
		t.Fatalf("distinct_clients = %v, want 3", museOnly.Stats.DistinctClients)
	}

	// Fail-closed: empty delete without DeleteAll must be rejected.
	if _, err := store.DeleteToolCalls(ctx, ToolCallsDeleteArgs{}); err == nil {
		t.Fatal("expected empty DeleteToolCalls without DeleteAll to fail")
	}

	// Delete a single call by call_id.
	delOne, err := store.DeleteToolCalls(ctx, ToolCallsDeleteArgs{CallIDs: []string{idMuse}})
	if err != nil {
		t.Fatalf("DeleteToolCalls single: %v", err)
	}
	if delOne.DeletedCount != 1 || delOne.RemainingCount != 2 {
		t.Fatalf("delOne = %+v, want deleted=1 remaining=2", delOne)
	}

	// Delete by client_name filter.
	delClient, err := store.DeleteToolCalls(ctx, ToolCallsDeleteArgs{ClientName: "Gemini Web"})
	if err != nil {
		t.Fatalf("DeleteToolCalls by client: %v", err)
	}
	if delClient.DeletedCount != 1 || delClient.RemainingCount != 1 {
		t.Fatalf("delClient = %+v, want deleted=1 remaining=1", delClient)
	}

	// Only idChatGPT remains; verify DeleteAll clears the rest.
	remaining, err := store.ListToolCalls(ctx, ToolCallsListArgs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining.Calls) != 1 || remaining.Calls[0].CallID != idChatGPT {
		t.Fatalf("remaining calls = %+v, want only %s", remaining.Calls, idChatGPT)
	}
	delAll, err := store.DeleteToolCalls(ctx, ToolCallsDeleteArgs{DeleteAll: true})
	if err != nil {
		t.Fatalf("DeleteToolCalls all: %v", err)
	}
	if delAll.DeletedCount != 1 || delAll.RemainingCount != 0 {
		t.Fatalf("delAll = %+v, want deleted=1 remaining=0", delAll)
	}
	_ = idGemini
}

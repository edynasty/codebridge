package runtime

import (
	"context"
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
}

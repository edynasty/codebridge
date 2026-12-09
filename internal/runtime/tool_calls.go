package runtime

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxRetainedToolCalls bounds the number of rows retained in mcp_tool_calls.
	MaxRetainedToolCalls = 5000

	maxToolCallClientBytes = 256
	maxToolCallNameBytes   = 128
	maxToolCallTargetBytes = 1024
	maxToolCallArgsBytes   = 16384
	maxToolCallResultBytes = 16384
	maxToolCallErrCatBytes = 128
	maxToolCallErrMsgBytes = 2048
	maxToolCallPreviewLen  = 240
)

// ToolCallStatus classifies the outcome of one MCP tool invocation.
type ToolCallStatus string

const (
	ToolCallOK               ToolCallStatus = "ok"
	ToolCallError            ToolCallStatus = "error"
	ToolCallApprovalRequired ToolCallStatus = "approval_required"
	ToolCallDenied           ToolCallStatus = "denied"
)

// ToolCallRecord is the persistence payload for one MCP tools/call execution.
type ToolCallRecord struct {
	CallID          string
	At              time.Time
	CallerClass     string
	ClientName      string
	ToolName        string
	TargetSummary   string
	ArgsJSON        string
	ArgsTruncated   bool
	ResultSummary   string
	ResultTruncated bool
	Status          ToolCallStatus
	ErrorCategory   string
	ErrorMessage    string
	DurationMS      int64
}

// ToolCallsListArgs filters and paginates persisted MCP tool-call records.
type ToolCallsListArgs struct {
	ToolName    string `json:"tool_name,omitempty"`
	Status      string `json:"status,omitempty"`
	CallerClass string `json:"caller_class,omitempty"`
	Query       string `json:"query,omitempty"`
	BeforeID    int64  `json:"before_id,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}

// ToolCallDetailArgs requests one persisted MCP tool call by call_id.
type ToolCallDetailArgs struct {
	CallID string `json:"call_id"`
}

// ToolCallSummary is one compact row returned in the list view.
type ToolCallSummary struct {
	ID            int64     `json:"id"`
	CallID        string    `json:"call_id"`
	At            time.Time `json:"at"`
	CallerClass   string    `json:"caller_class"`
	ClientName    string    `json:"client_name,omitempty"`
	ToolName      string    `json:"tool_name"`
	TargetSummary string    `json:"target_summary,omitempty"`
	Status        string    `json:"status"`
	ErrorCategory string    `json:"error_category,omitempty"`
	DurationMS    int64     `json:"duration_ms"`
	ArgsPreview   string    `json:"args_preview,omitempty"`
	ResultPreview string    `json:"result_preview,omitempty"`
}

// ToolCallDetail is the full bounded record for one MCP tool call.
type ToolCallDetail struct {
	ToolCallSummary
	ArgsJSON        string `json:"args_json"`
	ArgsTruncated   bool   `json:"args_truncated"`
	ResultSummary   string `json:"result_summary"`
	ResultTruncated bool   `json:"result_truncated"`
	ErrorMessage    string `json:"error_message,omitempty"`
}

// ToolCallStats aggregates KPIs across the currently stored tool-call ledger.
type ToolCallStats struct {
	TotalCount    int64    `json:"total_count"`
	OKCount       int64    `json:"ok_count"`
	ErrorCount    int64    `json:"error_count"`
	ApprovalCount int64    `json:"approval_count"`
	DeniedCount   int64    `json:"denied_count"`
	AvgDurationMS int64    `json:"avg_duration_ms"`
	DistinctTools []string `json:"distinct_tools"`
}

// ToolCallsListDetail is the Host IPC payload for tool_calls_list.
type ToolCallsListDetail struct {
	RuntimeViewVersion int               `json:"runtime_view_version"`
	ServerTime         time.Time         `json:"server_time"`
	Calls              []ToolCallSummary `json:"calls"`
	Stats              ToolCallStats     `json:"stats"`
	HasMore            bool              `json:"has_more"`
	NextCursor         int64             `json:"next_cursor"`
}

// ToolCallDetailView is the Host IPC payload for tool_call_detail.
type ToolCallDetailView struct {
	RuntimeViewVersion int            `json:"runtime_view_version"`
	ServerTime         time.Time      `json:"server_time"`
	Call               ToolCallDetail `json:"call"`
}

func boundUTF8Bytes(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

func oneLinePreview(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	if len(s) <= maxBytes {
		return s
	}
	out, _ := boundUTF8Bytes(s, maxBytes-3)
	return out + "..."
}

func validToolCallStatus(status ToolCallStatus) bool {
	switch status {
	case ToolCallOK, ToolCallError, ToolCallApprovalRequired, ToolCallDenied:
		return true
	default:
		return false
	}
}

func validToolCallCallerClass(caller string) bool {
	return caller == string(CallerRemoteAI) || caller == string(CallerLocalMCP)
}

func newToolCallID() string {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return "call_" + hex.EncodeToString(raw[:])
}

// RecordToolCall persists one redacted, bounded MCP tool invocation and prunes
// rows beyond MaxRetainedToolCalls.
func (s *Store) RecordToolCall(ctx context.Context, rec ToolCallRecord) (string, error) {
	if s == nil || s.db == nil {
		return "", errors.New("runtime: store is not open")
	}
	callID := strings.TrimSpace(rec.CallID)
	if callID == "" {
		callID = newToolCallID()
	}
	if !strings.HasPrefix(callID, "call_") {
		return "", errors.New("runtime: tool call_id must start with call_")
	}
	toolName, _ := boundUTF8Bytes(strings.TrimSpace(rec.ToolName), maxToolCallNameBytes)
	if toolName == "" {
		return "", errors.New("runtime: tool_name is required")
	}
	caller := strings.TrimSpace(rec.CallerClass)
	if !validToolCallCallerClass(caller) {
		caller = string(CallerLocalMCP)
	}
	status := rec.Status
	if !validToolCallStatus(status) {
		status = ToolCallError
	}
	at := rec.At
	if at.IsZero() {
		at = s.now()
	}
	durationMS := rec.DurationMS
	if durationMS < 0 {
		durationMS = 0
	}
	clientName, _ := boundUTF8Bytes(strings.TrimSpace(rec.ClientName), maxToolCallClientBytes)
	targetSummary, _ := boundUTF8Bytes(strings.TrimSpace(rec.TargetSummary), maxToolCallTargetBytes)
	argsJSON, argsCut := boundUTF8Bytes(rec.ArgsJSON, maxToolCallArgsBytes)
	argsTruncated := rec.ArgsTruncated || argsCut
	resultSummary, resultCut := boundUTF8Bytes(rec.ResultSummary, maxToolCallResultBytes)
	resultTruncated := rec.ResultTruncated || resultCut
	errorCategory, _ := boundUTF8Bytes(strings.TrimSpace(rec.ErrorCategory), maxToolCallErrCatBytes)
	errorMessage, _ := boundUTF8Bytes(strings.TrimSpace(rec.ErrorMessage), maxToolCallErrMsgBytes)

	err := s.UpdateContext(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, `
			INSERT INTO mcp_tool_calls (
				call_id, at_ms, caller_class, client_name, tool_name, target_summary,
				args_json, args_truncated, result_summary, result_truncated,
				status, error_category, error_message, duration_ms
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			callID, ms(at), caller, clientName, toolName, targetSummary,
			argsJSON, boolInt(argsTruncated), resultSummary, boolInt(resultTruncated),
			string(status), errorCategory, errorMessage, durationMS,
		)
		if err != nil {
			return fmt.Errorf("runtime: insert mcp_tool_call: %w", err)
		}
		_, err = tx.tx.ExecContext(ctx, `
			DELETE FROM mcp_tool_calls
			WHERE id <= (
				SELECT id FROM mcp_tool_calls
				ORDER BY id DESC
				LIMIT 1 OFFSET ?
			)`, MaxRetainedToolCalls)
		if err != nil {
			return fmt.Errorf("runtime: prune mcp_tool_calls: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return callID, nil
}

// ListToolCalls returns one paginated, filtered slice of MCP tool call
// summaries along with aggregate ledger KPIs.
func (s *Store) ListToolCalls(ctx context.Context, in ToolCallsListArgs, redact func(string) string) (ToolCallsListDetail, error) {
	out := ToolCallsListDetail{
		RuntimeViewVersion: 1,
		ServerTime:         s.now().UTC(),
		Calls:              []ToolCallSummary{},
		Stats:              ToolCallStats{DistinctTools: []string{}},
	}
	limit, err := inspectorLimit(in.Limit)
	if err != nil {
		return out, err
	}
	if in.BeforeID < 0 || len(in.ToolName) > maxToolCallNameBytes || len(in.Query) > 512 {
		return out, ErrInspectorCursor
	}
	if in.Status != "" && !validToolCallStatus(ToolCallStatus(in.Status)) {
		return out, ErrInspectorCursor
	}
	if in.CallerClass != "" && !validToolCallCallerClass(in.CallerClass) {
		return out, ErrInspectorCursor
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	// Aggregate stats across the ledger (for header KPI cards & tool filter picker).
	var avgFloat sql.NullFloat64
	if err := tx.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'approval_required' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'denied' THEN 1 ELSE 0 END), 0),
			AVG(duration_ms)
		FROM mcp_tool_calls`,
	).Scan(
		&out.Stats.TotalCount,
		&out.Stats.OKCount,
		&out.Stats.ErrorCount,
		&out.Stats.ApprovalCount,
		&out.Stats.DeniedCount,
		&avgFloat,
	); err != nil {
		return out, fmt.Errorf("runtime: tool_calls stats: %w", err)
	}
	if avgFloat.Valid {
		out.Stats.AvgDurationMS = int64(avgFloat.Float64 + 0.5)
	}

	toolRows, err := tx.QueryContext(ctx, `SELECT DISTINCT tool_name FROM mcp_tool_calls ORDER BY tool_name ASC LIMIT 200`)
	if err != nil {
		return out, fmt.Errorf("runtime: distinct tools: %w", err)
	}
	for toolRows.Next() {
		var name string
		if err := toolRows.Scan(&name); err != nil {
			toolRows.Close()
			return out, err
		}
		out.Stats.DistinctTools = append(out.Stats.DistinctTools, inspectorText(name, maxToolCallNameBytes, redact))
	}
	if err := toolRows.Err(); err != nil {
		toolRows.Close()
		return out, err
	}
	toolRows.Close()

	// Build filtered list query with keyset pagination on id DESC.
	var clauses []string
	var args []any
	if in.BeforeID > 0 {
		clauses = append(clauses, "id < ?")
		args = append(args, in.BeforeID)
	}
	if in.ToolName != "" {
		clauses = append(clauses, "tool_name = ?")
		args = append(args, in.ToolName)
	}
	if in.Status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, in.Status)
	}
	if in.CallerClass != "" {
		clauses = append(clauses, "caller_class = ?")
		args = append(args, in.CallerClass)
	}
	if q := strings.TrimSpace(in.Query); q != "" {
		like := "%" + escapeLike(strings.ToLower(q)) + "%"
		clauses = append(clauses, `(
			LOWER(tool_name) LIKE ? ESCAPE '\' OR
			LOWER(target_summary) LIKE ? ESCAPE '\' OR
			LOWER(args_json) LIKE ? ESCAPE '\' OR
			LOWER(error_message) LIKE ? ESCAPE '\' OR
			LOWER(client_name) LIKE ? ESCAPE '\'
		)`)
		args = append(args, like, like, like, like, like)
	}

	query := `SELECT id, call_id, at_ms, caller_class, client_name, tool_name, target_summary,
		status, error_category, duration_ms, args_json, result_summary
		FROM mcp_tool_calls`
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit+1)

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("runtime: list tool_calls: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var row ToolCallSummary
		var atMS int64
		var argsJSON, resultSummary string
		if err := rows.Scan(
			&row.ID, &row.CallID, &atMS, &row.CallerClass, &row.ClientName,
			&row.ToolName, &row.TargetSummary, &row.Status, &row.ErrorCategory,
			&row.DurationMS, &argsJSON, &resultSummary,
		); err != nil {
			return out, err
		}
		if len(out.Calls) == limit {
			out.HasMore = true
			break
		}
		row.At = timeFromMS(atMS).UTC()
		row.ClientName = inspectorText(row.ClientName, maxToolCallClientBytes, redact)
		row.ToolName = inspectorText(row.ToolName, maxToolCallNameBytes, redact)
		row.TargetSummary = inspectorText(row.TargetSummary, maxToolCallTargetBytes, redact)
		row.ErrorCategory = inspectorText(row.ErrorCategory, maxToolCallErrCatBytes, redact)
		row.ArgsPreview = oneLinePreview(inspectorText(argsJSON, 1024, redact), maxToolCallPreviewLen)
		row.ResultPreview = oneLinePreview(inspectorText(resultSummary, 1024, redact), maxToolCallPreviewLen)
		out.Calls = append(out.Calls, row)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if out.HasMore && len(out.Calls) > 0 {
		out.NextCursor = out.Calls[len(out.Calls)-1].ID
	}
	return out, nil
}

// GetToolCall returns full redacted args, output summary, and metadata for one call.
func (s *Store) GetToolCall(ctx context.Context, callID string, redact func(string) string) (ToolCallDetailView, error) {
	out := ToolCallDetailView{
		RuntimeViewVersion: 1,
		ServerTime:         s.now().UTC(),
	}
	callID = strings.TrimSpace(callID)
	if !strings.HasPrefix(callID, "call_") || len(callID) > 128 {
		return out, ErrInspectorCursor
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	var d ToolCallDetail
	var atMS int64
	var argsTrunc, resultTrunc int
	err = tx.QueryRowContext(ctx, `
		SELECT id, call_id, at_ms, caller_class, client_name, tool_name, target_summary,
			status, error_category, duration_ms,
			args_json, args_truncated, result_summary, result_truncated, error_message
		FROM mcp_tool_calls
		WHERE call_id = ?`, callID,
	).Scan(
		&d.ID, &d.CallID, &atMS, &d.CallerClass, &d.ClientName,
		&d.ToolName, &d.TargetSummary, &d.Status, &d.ErrorCategory, &d.DurationMS,
		&d.ArgsJSON, &argsTrunc, &d.ResultSummary, &resultTrunc, &d.ErrorMessage,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, ErrNotFound
		}
		return out, err
	}
	d.At = timeFromMS(atMS).UTC()
	d.ClientName = inspectorText(d.ClientName, maxToolCallClientBytes, redact)
	d.ToolName = inspectorText(d.ToolName, maxToolCallNameBytes, redact)
	d.TargetSummary = inspectorText(d.TargetSummary, maxToolCallTargetBytes, redact)
	d.ErrorCategory = inspectorText(d.ErrorCategory, maxToolCallErrCatBytes, redact)
	d.ArgsJSON = inspectorText(d.ArgsJSON, maxToolCallArgsBytes, redact)
	d.ArgsTruncated = argsTrunc != 0
	d.ResultSummary = inspectorText(d.ResultSummary, maxToolCallResultBytes, redact)
	d.ResultTruncated = resultTrunc != 0
	d.ErrorMessage = inspectorText(d.ErrorMessage, maxToolCallErrMsgBytes, redact)
	d.ArgsPreview = oneLinePreview(d.ArgsJSON, maxToolCallPreviewLen)
	d.ResultPreview = oneLinePreview(d.ResultSummary, maxToolCallPreviewLen)
	out.Call = d
	return out, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

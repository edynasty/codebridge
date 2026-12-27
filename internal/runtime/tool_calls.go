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

	maxToolCallClientBytes    = 256
	maxToolCallPrincipalBytes = 300
	maxToolCallHostBytes      = 128
	maxToolCallNameBytes      = 128
	maxToolCallTargetBytes    = 1024
	maxToolCallArgsBytes      = 16384
	maxToolCallResultBytes    = 16384
	maxToolCallErrCatBytes    = 128
	maxToolCallErrMsgBytes    = 2048
	maxToolCallPreviewLen     = 240

	// EstimateImagePayloadTokens approximates medium-resolution vision tile cost
	// when an MCP tool returns an ImageContent screenshot.
	EstimateImagePayloadTokens int64 = 1100
)

// EstimateTextTokens estimates modern BPE (o200k_base-like) token count for
// UTF-8 code, JSON, prose, and CJK text without external dependencies:
//   - ASCII letters/digits/whitespace: ~0.25 tok/char (~4 chars/tok)
//   - ASCII punctuation/symbols/newlines: ~0.45 tok/char (JSON/code syntax)
//   - Non-ASCII / CJK runes: ~1.00 tok/rune
func EstimateTextTokens(s string) int64 {
	if len(s) == 0 {
		return 0
	}
	var units int64
	for _, r := range s {
		if r < 0x80 {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' {
				units += 25
			} else {
				units += 45
			}
		} else {
			units += 100
		}
	}
	if units == 0 {
		return 0
	}
	return (units + 99) / 100
}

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
	PrincipalID     string
	HostID          string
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
	ArgsBytes       int64
	ResultBytes     int64
	EstArgsTokens   int64
	EstResultTokens int64
}

// ToolCallsListArgs filters and paginates persisted MCP tool-call records.
type ToolCallsListArgs struct {
	ToolName         string `json:"tool_name,omitempty"`
	Status           string `json:"status,omitempty"`
	CallerClass      string `json:"caller_class,omitempty"`
	PrincipalID      string `json:"principal_id,omitempty"`
	HostID           string `json:"host_id,omitempty"`
	IncludeEmptyHost bool   `json:"-"`
	ClientName       string `json:"client_name,omitempty"`
	Query            string `json:"query,omitempty"`
	BeforeID         int64  `json:"before_id,omitempty"`
	Limit            int    `json:"limit,omitempty"`
	SkipStats        bool   `json:"skip_stats,omitempty"`
	IfChangedAfterID int64  `json:"if_changed_after_id,omitempty"`
}

// ToolCallDetailArgs requests one persisted MCP tool call by call_id.
type ToolCallDetailArgs struct {
	CallID string `json:"call_id"`
}

// ToolCallsDeleteArgs deletes persisted MCP tool call audit records by explicit
// call_ids, filter criteria, or DeleteAll. Fail-closed: at least one selector
// or DeleteAll=true is required.
type ToolCallsDeleteArgs struct {
	CallIDs     []string `json:"call_ids,omitempty"`
	BeforeID    int64    `json:"before_id,omitempty"`
	CallerClass string   `json:"caller_class,omitempty"`
	PrincipalID string   `json:"principal_id,omitempty"`
	HostID      string   `json:"host_id,omitempty"`
	ClientName  string   `json:"client_name,omitempty"`
	DeleteAll   bool     `json:"delete_all,omitempty"`
}

// ToolCallsDeleteDetail is the Host IPC payload for tool_calls_delete.
type ToolCallsDeleteDetail struct {
	RuntimeViewVersion int       `json:"runtime_view_version"`
	ServerTime         time.Time `json:"server_time"`
	DeletedCount       int64     `json:"deleted_count"`
	RemainingCount     int64     `json:"remaining_count"`
}

// ToolCallSummary is one compact row returned in the list view.
type ToolCallSummary struct {
	ID              int64     `json:"id"`
	CallID          string    `json:"call_id"`
	At              time.Time `json:"at"`
	CallerClass     string    `json:"caller_class"`
	PrincipalID     string    `json:"principal_id,omitempty"`
	HostID          string    `json:"host_id,omitempty"`
	ClientName      string    `json:"client_name,omitempty"`
	ToolName        string    `json:"tool_name"`
	TargetSummary   string    `json:"target_summary,omitempty"`
	Status          string    `json:"status"`
	ErrorCategory   string    `json:"error_category,omitempty"`
	DurationMS      int64     `json:"duration_ms"`
	ArgsPreview     string    `json:"args_preview,omitempty"`
	ResultPreview   string    `json:"result_preview,omitempty"`
	ArgsBytes       int64     `json:"args_bytes,omitempty"`
	ResultBytes     int64     `json:"result_bytes,omitempty"`
	EstArgsTokens   int64     `json:"est_args_tokens,omitempty"`
	EstResultTokens int64     `json:"est_result_tokens,omitempty"`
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

// ToolTokenBreakdown summarizes estimated MCP token volume per tool.
type ToolTokenBreakdown struct {
	ToolName      string `json:"tool_name"`
	CallCount     int64  `json:"call_count"`
	ArgsTokens    int64  `json:"args_tokens"`
	ResultTokens  int64  `json:"result_tokens"`
	TotalTokens   int64  `json:"total_tokens"`
	AvgDurationMS int64  `json:"avg_duration_ms"`
	ErrorCount    int64  `json:"error_count"`
}

// ToolCallTrendPoint is one chronological telemetry sample for trend charts.
type ToolCallTrendPoint struct {
	CallID       string    `json:"call_id"`
	ToolName     string    `json:"tool_name"`
	At           time.Time `json:"at"`
	ArgsTokens   int64     `json:"args_tokens"`
	ResultTokens int64     `json:"result_tokens"`
	TotalTokens  int64     `json:"total_tokens"`
	DurationMS   int64     `json:"duration_ms"`
	Status       string    `json:"status"`
}

// ToolCallStats aggregates KPIs across the currently stored tool-call ledger.
type ToolCallStats struct {
	TotalCount           int64                `json:"total_count"`
	OKCount              int64                `json:"ok_count"`
	ErrorCount           int64                `json:"error_count"`
	ApprovalCount        int64                `json:"approval_count"`
	DeniedCount          int64                `json:"denied_count"`
	AvgDurationMS        int64                `json:"avg_duration_ms"`
	DistinctTools        []string             `json:"distinct_tools"`
	DistinctPrincipals   []string             `json:"distinct_principals,omitempty"`
	DistinctHosts        []string             `json:"distinct_hosts,omitempty"`
	DistinctClients      []string             `json:"distinct_clients,omitempty"`
	TotalArgsBytes       int64                `json:"total_args_bytes,omitempty"`
	TotalResultBytes     int64                `json:"total_result_bytes,omitempty"`
	TotalArgsTokens      int64                `json:"total_args_tokens,omitempty"`
	TotalResultTokens    int64                `json:"total_result_tokens,omitempty"`
	TotalTokens          int64                `json:"total_tokens,omitempty"`
	AvgTokensPerCall     int64                `json:"avg_tokens_per_call,omitempty"`
	PeakCallTokens       int64                `json:"peak_call_tokens,omitempty"`
	LastCallTokens       int64                `json:"last_call_tokens,omitempty"`
	TruncatedResultCount int64                `json:"truncated_result_count,omitempty"`
	ToolBreakdown        []ToolTokenBreakdown `json:"tool_breakdown,omitempty"`
	RecentSeries         []ToolCallTrendPoint `json:"recent_series,omitempty"`
}

// ToolCallsListDetail is the Host IPC payload for tool_calls_list.
type ToolCallsListDetail struct {
	RuntimeViewVersion int               `json:"runtime_view_version"`
	ServerTime         time.Time         `json:"server_time"`
	Calls              []ToolCallSummary `json:"calls"`
	Stats              ToolCallStats     `json:"stats"`
	HasMore            bool              `json:"has_more"`
	NextCursor         int64             `json:"next_cursor"`
	LatestID           int64             `json:"latest_id,omitempty"`
	Unchanged          bool              `json:"unchanged,omitempty"`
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
	principalID, _ := boundUTF8Bytes(strings.TrimSpace(rec.PrincipalID), maxToolCallPrincipalBytes)
	hostID, _ := boundUTF8Bytes(strings.TrimSpace(rec.HostID), maxToolCallHostBytes)
	clientName, _ := boundUTF8Bytes(strings.TrimSpace(rec.ClientName), maxToolCallClientBytes)
	targetSummary, _ := boundUTF8Bytes(strings.TrimSpace(rec.TargetSummary), maxToolCallTargetBytes)
	argsJSON, argsCut := boundUTF8Bytes(rec.ArgsJSON, maxToolCallArgsBytes)
	argsTruncated := rec.ArgsTruncated || argsCut
	resultSummary, resultCut := boundUTF8Bytes(rec.ResultSummary, maxToolCallResultBytes)
	resultTruncated := rec.ResultTruncated || resultCut
	errorCategory, _ := boundUTF8Bytes(strings.TrimSpace(rec.ErrorCategory), maxToolCallErrCatBytes)
	errorMessage, _ := boundUTF8Bytes(strings.TrimSpace(rec.ErrorMessage), maxToolCallErrMsgBytes)

	argsBytes := rec.ArgsBytes
	if argsBytes < 0 {
		argsBytes = 0
	}
	if argsBytes == 0 && len(rec.ArgsJSON) > 0 {
		argsBytes = int64(len(rec.ArgsJSON))
	}
	resultBytes := rec.ResultBytes
	if resultBytes < 0 {
		resultBytes = 0
	}
	if resultBytes == 0 && len(rec.ResultSummary) > 0 {
		resultBytes = int64(len(rec.ResultSummary))
	}
	estArgsTokens := rec.EstArgsTokens
	if estArgsTokens < 0 {
		estArgsTokens = 0
	}
	if estArgsTokens == 0 && len(rec.ArgsJSON) > 0 {
		estArgsTokens = EstimateTextTokens(rec.ArgsJSON)
	}
	estResultTokens := rec.EstResultTokens
	if estResultTokens < 0 {
		estResultTokens = 0
	}
	if estResultTokens == 0 && len(rec.ResultSummary) > 0 {
		estResultTokens = EstimateTextTokens(rec.ResultSummary)
	}

	err := s.UpdateContext(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `
			INSERT INTO mcp_tool_calls (
				call_id, at_ms, caller_class, principal_id, host_id, client_name, tool_name, target_summary,
				args_json, args_truncated, result_summary, result_truncated,
				status, error_category, error_message, duration_ms,
				args_bytes, result_bytes, est_args_tokens, est_result_tokens
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			callID, ms(at), caller, principalID, hostID, clientName, toolName, targetSummary,
			argsJSON, boolInt(argsTruncated), resultSummary, boolInt(resultTruncated),
			string(status), errorCategory, errorMessage, durationMS,
			argsBytes, resultBytes, estArgsTokens, estResultTokens,
		)
		if err != nil {
			return fmt.Errorf("runtime: insert mcp_tool_call: %w", err)
		}
		lastID, _ := res.LastInsertId()
		if lastID > MaxRetainedToolCalls && s.toolCallInserts.Add(1)%50 == 1 {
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
	if in.BeforeID < 0 || in.IfChangedAfterID < 0 || len(in.ToolName) > maxToolCallNameBytes || len(in.PrincipalID) > maxToolCallPrincipalBytes || len(in.HostID) > maxToolCallHostBytes || len(in.Query) > 512 {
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

	// Fast primary-key head check so live polling skips all aggregates and row scans when idle.
	var latestID int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM mcp_tool_calls`).Scan(&latestID); err != nil {
		return out, fmt.Errorf("runtime: tool_calls latest id: %w", err)
	}
	out.LatestID = latestID
	if in.IfChangedAfterID > 0 && latestID == in.IfChangedAfterID {
		out.Unchanged = true
		return out, nil
	}

	if !in.SkipStats {
		// Aggregate stats across the ledger (for header KPI cards, telemetry chart & tool filter picker).
		var avgFloat sql.NullFloat64
		if err := tx.QueryRowContext(ctx, `
			SELECT
				COUNT(*),
				COALESCE(SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN status = 'approval_required' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN status = 'denied' THEN 1 ELSE 0 END), 0),
				AVG(duration_ms),
				COALESCE(SUM(args_bytes), 0),
				COALESCE(SUM(result_bytes), 0),
				COALESCE(SUM(est_args_tokens), 0),
				COALESCE(SUM(est_result_tokens), 0),
				COALESCE(MAX(est_args_tokens + est_result_tokens), 0),
				COALESCE(SUM(CASE WHEN result_truncated = 1 THEN 1 ELSE 0 END), 0)
			FROM mcp_tool_calls`,
		).Scan(
			&out.Stats.TotalCount,
			&out.Stats.OKCount,
			&out.Stats.ErrorCount,
			&out.Stats.ApprovalCount,
			&out.Stats.DeniedCount,
			&avgFloat,
			&out.Stats.TotalArgsBytes,
			&out.Stats.TotalResultBytes,
			&out.Stats.TotalArgsTokens,
			&out.Stats.TotalResultTokens,
			&out.Stats.PeakCallTokens,
			&out.Stats.TruncatedResultCount,
		); err != nil {
			return out, fmt.Errorf("runtime: tool_calls stats: %w", err)
		}
		if avgFloat.Valid {
			out.Stats.AvgDurationMS = int64(avgFloat.Float64 + 0.5)
		}
		out.Stats.TotalTokens = out.Stats.TotalArgsTokens + out.Stats.TotalResultTokens
		if out.Stats.TotalCount > 0 {
			out.Stats.AvgTokensPerCall = (out.Stats.TotalTokens + out.Stats.TotalCount/2) / out.Stats.TotalCount
		}

		breakdownRows, err := tx.QueryContext(ctx, `
			SELECT
				tool_name,
				COUNT(*),
				COALESCE(SUM(est_args_tokens), 0),
				COALESCE(SUM(est_result_tokens), 0),
				COALESCE(AVG(duration_ms), 0),
				COALESCE(SUM(CASE WHEN status != 'ok' THEN 1 ELSE 0 END), 0)
			FROM mcp_tool_calls
			GROUP BY tool_name
			ORDER BY (COALESCE(SUM(est_args_tokens), 0) + COALESCE(SUM(est_result_tokens), 0)) DESC, COUNT(*) DESC
			LIMIT 10`)
		if err != nil {
			return out, fmt.Errorf("runtime: tool_calls breakdown: %w", err)
		}
		for breakdownRows.Next() {
			var item ToolTokenBreakdown
			var avgDur float64
			if err := breakdownRows.Scan(
				&item.ToolName, &item.CallCount, &item.ArgsTokens, &item.ResultTokens, &avgDur, &item.ErrorCount,
			); err != nil {
				breakdownRows.Close()
				return out, err
			}
			item.ToolName = inspectorText(item.ToolName, maxToolCallNameBytes, redact)
			item.TotalTokens = item.ArgsTokens + item.ResultTokens
			item.AvgDurationMS = int64(avgDur + 0.5)
			out.Stats.ToolBreakdown = append(out.Stats.ToolBreakdown, item)
		}
		if err := breakdownRows.Err(); err != nil {
			breakdownRows.Close()
			return out, err
		}
		breakdownRows.Close()

		recentRows, err := tx.QueryContext(ctx, `
			SELECT call_id, tool_name, at_ms, est_args_tokens, est_result_tokens, duration_ms, status
			FROM mcp_tool_calls
			ORDER BY id DESC
			LIMIT 20`)
		if err != nil {
			return out, fmt.Errorf("runtime: tool_calls recent series: %w", err)
		}
		var recentRev []ToolCallTrendPoint
		for recentRows.Next() {
			var pt ToolCallTrendPoint
			var atMS int64
			if err := recentRows.Scan(
				&pt.CallID, &pt.ToolName, &atMS, &pt.ArgsTokens, &pt.ResultTokens, &pt.DurationMS, &pt.Status,
			); err != nil {
				recentRows.Close()
				return out, err
			}
			pt.ToolName = inspectorText(pt.ToolName, maxToolCallNameBytes, redact)
			pt.At = timeFromMS(atMS).UTC()
			pt.TotalTokens = pt.ArgsTokens + pt.ResultTokens
			recentRev = append(recentRev, pt)
		}
		if err := recentRows.Err(); err != nil {
			recentRows.Close()
			return out, err
		}
		recentRows.Close()
		if len(recentRev) > 0 {
			out.Stats.LastCallTokens = recentRev[0].TotalTokens
			series := make([]ToolCallTrendPoint, len(recentRev))
			for i := range recentRev {
				series[i] = recentRev[len(recentRev)-1-i]
			}
			out.Stats.RecentSeries = series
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

		principalRows, err := tx.QueryContext(ctx, `SELECT DISTINCT principal_id FROM mcp_tool_calls WHERE principal_id <> '' ORDER BY principal_id ASC LIMIT 100`)
		if err != nil {
			return out, fmt.Errorf("runtime: distinct principals: %w", err)
		}
		for principalRows.Next() {
			var pid string
			if err := principalRows.Scan(&pid); err != nil {
				principalRows.Close()
				return out, err
			}
			out.Stats.DistinctPrincipals = append(out.Stats.DistinctPrincipals, inspectorText(pid, maxToolCallPrincipalBytes, redact))
		}
		if err := principalRows.Err(); err != nil {
			principalRows.Close()
			return out, err
		}
		principalRows.Close()

		hostRows, err := tx.QueryContext(ctx, `SELECT DISTINCT host_id FROM mcp_tool_calls WHERE host_id <> '' ORDER BY host_id ASC LIMIT 100`)
		if err != nil {
			return out, fmt.Errorf("runtime: distinct hosts: %w", err)
		}
		for hostRows.Next() {
			var hid string
			if err := hostRows.Scan(&hid); err != nil {
				hostRows.Close()
				return out, err
			}
			out.Stats.DistinctHosts = append(out.Stats.DistinctHosts, inspectorText(hid, maxToolCallHostBytes, redact))
		}
		if err := hostRows.Err(); err != nil {
			hostRows.Close()
			return out, err
		}
		hostRows.Close()

		clientRows, err := tx.QueryContext(ctx, `SELECT DISTINCT client_name FROM mcp_tool_calls WHERE client_name <> '' ORDER BY client_name ASC LIMIT 100`)
		if err != nil {
			return out, fmt.Errorf("runtime: distinct clients: %w", err)
		}
		for clientRows.Next() {
			var cname string
			if err := clientRows.Scan(&cname); err != nil {
				clientRows.Close()
				return out, err
			}
			out.Stats.DistinctClients = append(out.Stats.DistinctClients, inspectorText(cname, maxToolCallClientBytes, redact))
		}
		if err := clientRows.Err(); err != nil {
			clientRows.Close()
			return out, err
		}
		clientRows.Close()
	}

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
	if pid := strings.TrimSpace(in.PrincipalID); pid != "" {
		clauses = append(clauses, "principal_id = ?")
		args = append(args, pid)
	}
	if hid := strings.TrimSpace(in.HostID); hid != "" {
		if in.IncludeEmptyHost {
			clauses = append(clauses, "(host_id = ? OR host_id = '')")
		} else {
			clauses = append(clauses, "host_id = ?")
		}
		args = append(args, hid)
	}
	if cname := strings.TrimSpace(in.ClientName); cname != "" {
		clauses = append(clauses, "client_name = ?")
		args = append(args, cname)
	}
	if q := strings.TrimSpace(in.Query); q != "" {
		like := "%" + escapeLike(strings.ToLower(q)) + "%"
		clauses = append(clauses, `(
			LOWER(tool_name) LIKE ? ESCAPE '\' OR
			LOWER(target_summary) LIKE ? ESCAPE '\' OR
			LOWER(args_json) LIKE ? ESCAPE '\' OR
			LOWER(error_message) LIKE ? ESCAPE '\' OR
			LOWER(client_name) LIKE ? ESCAPE '\' OR
			LOWER(principal_id) LIKE ? ESCAPE '\' OR
			LOWER(host_id) LIKE ? ESCAPE '\'
		)`)
		args = append(args, like, like, like, like, like, like, like)
	}

	query := `SELECT id, call_id, at_ms, caller_class, principal_id, host_id, client_name, tool_name, target_summary,
		status, error_category, duration_ms, SUBSTR(args_json, 1, 2048), SUBSTR(result_summary, 1, 2048),
		args_bytes, result_bytes, est_args_tokens, est_result_tokens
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
			&row.ID, &row.CallID, &atMS, &row.CallerClass, &row.PrincipalID, &row.HostID, &row.ClientName,
			&row.ToolName, &row.TargetSummary, &row.Status, &row.ErrorCategory,
			&row.DurationMS, &argsJSON, &resultSummary,
			&row.ArgsBytes, &row.ResultBytes, &row.EstArgsTokens, &row.EstResultTokens,
		); err != nil {
			return out, err
		}
		if len(out.Calls) == limit {
			out.HasMore = true
			break
		}
		row.At = timeFromMS(atMS).UTC()
		row.PrincipalID = inspectorText(row.PrincipalID, maxToolCallPrincipalBytes, redact)
		row.HostID = inspectorText(row.HostID, maxToolCallHostBytes, redact)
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
		SELECT id, call_id, at_ms, caller_class, principal_id, host_id, client_name, tool_name, target_summary,
			status, error_category, duration_ms,
			args_json, args_truncated, result_summary, result_truncated, error_message,
			args_bytes, result_bytes, est_args_tokens, est_result_tokens
		FROM mcp_tool_calls
		WHERE call_id = ?`, callID,
	).Scan(
		&d.ID, &d.CallID, &atMS, &d.CallerClass, &d.PrincipalID, &d.HostID, &d.ClientName,
		&d.ToolName, &d.TargetSummary, &d.Status, &d.ErrorCategory, &d.DurationMS,
		&d.ArgsJSON, &argsTrunc, &d.ResultSummary, &resultTrunc, &d.ErrorMessage,
		&d.ArgsBytes, &d.ResultBytes, &d.EstArgsTokens, &d.EstResultTokens,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, ErrNotFound
		}
		return out, err
	}
	d.At = timeFromMS(atMS).UTC()
	d.PrincipalID = inspectorText(d.PrincipalID, maxToolCallPrincipalBytes, redact)
	d.HostID = inspectorText(d.HostID, maxToolCallHostBytes, redact)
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

// DeleteToolCalls deletes persisted MCP tool-call audit records matching the
// supplied call_ids, filters, or DeleteAll. Fail-closed: an empty request
// without DeleteAll is rejected with ErrInspectorCursor.
func (s *Store) DeleteToolCalls(ctx context.Context, in ToolCallsDeleteArgs) (ToolCallsDeleteDetail, error) {
	out := ToolCallsDeleteDetail{
		RuntimeViewVersion: 1,
		ServerTime:         s.now().UTC(),
	}
	if in.BeforeID < 0 {
		return out, ErrInspectorCursor
	}
	callerClass := strings.TrimSpace(in.CallerClass)
	if callerClass != "" && !validToolCallCallerClass(callerClass) {
		return out, ErrInspectorCursor
	}
	principalID := strings.TrimSpace(in.PrincipalID)
	hostID := strings.TrimSpace(in.HostID)
	clientName := strings.TrimSpace(in.ClientName)

	if len(in.CallIDs) > 500 {
		return out, ErrInspectorCursor
	}
	seenIDs := make(map[string]struct{}, len(in.CallIDs))
	callIDs := make([]string, 0, len(in.CallIDs))
	for _, raw := range in.CallIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !strings.HasPrefix(id, "call_") || len(id) > 128 {
			return out, ErrInspectorCursor
		}
		if _, dup := seenIDs[id]; !dup {
			seenIDs[id] = struct{}{}
			callIDs = append(callIDs, id)
		}
	}

	hasFilter := len(callIDs) > 0 || in.BeforeID > 0 || callerClass != "" || principalID != "" || hostID != "" || clientName != ""
	if !in.DeleteAll && !hasFilter {
		return out, ErrInspectorCursor
	}

	err := s.UpdateContext(ctx, func(tx *Tx) error {
		var (
			res sql.Result
			err error
		)
		if in.DeleteAll && !hasFilter {
			res, err = tx.tx.ExecContext(ctx, `DELETE FROM mcp_tool_calls`)
		} else {
			var clauses []string
			var args []any
			if len(callIDs) > 0 {
				placeholders := make([]string, len(callIDs))
				for i, id := range callIDs {
					placeholders[i] = "?"
					args = append(args, id)
				}
				clauses = append(clauses, "call_id IN ("+strings.Join(placeholders, ",")+")")
			}
			if in.BeforeID > 0 {
				clauses = append(clauses, "id < ?")
				args = append(args, in.BeforeID)
			}
			if callerClass != "" {
				clauses = append(clauses, "caller_class = ?")
				args = append(args, callerClass)
			}
			if principalID != "" {
				clauses = append(clauses, "principal_id = ?")
				args = append(args, principalID)
			}
			if hostID != "" {
				clauses = append(clauses, "host_id = ?")
				args = append(args, hostID)
			}
			if clientName != "" {
				clauses = append(clauses, "client_name = ?")
				args = append(args, clientName)
			}
			q := `DELETE FROM mcp_tool_calls WHERE ` + strings.Join(clauses, " AND ")
			res, err = tx.tx.ExecContext(ctx, q, args...)
		}
		if err != nil {
			return fmt.Errorf("runtime: delete mcp_tool_calls: %w", err)
		}
		if n, rerr := res.RowsAffected(); rerr == nil {
			out.DeletedCount = n
		}
		if err := tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mcp_tool_calls`).Scan(&out.RemainingCount); err != nil {
			return fmt.Errorf("runtime: count remaining mcp_tool_calls: %w", err)
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	return out, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

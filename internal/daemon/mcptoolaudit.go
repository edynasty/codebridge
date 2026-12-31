package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type toolCallAuditStore interface {
	RecordMCPToolCall(context.Context, runtime.ToolCallRecord) (string, error)
}

// appOnlyAuditExcludedTools lists widget-internal callback tools that are
// plumbing (never model-invoked) or carry single-use approval tokens.
var appOnlyAuditExcludedTools = map[string]bool{
	"approval_decide":   true,
	"approvals_pending": true,
	"events_wait":       true,
	"preview_handoff":   true,
	"preview_signal":    true,
	"preview_status":    true,
	"preview_stop":      true,
}

func (d *Daemon) mcpToolAuditMiddleware(class CallerClass) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			callReq, ok := req.(*mcp.CallToolRequest)
			if !ok || callReq == nil || callReq.Params == nil {
				return next(ctx, method, req)
			}
			toolName := strings.TrimSpace(callReq.Params.Name)
			if toolName == "" || appOnlyAuditExcludedTools[toolName] {
				return next(ctx, method, req)
			}

			startedAt := time.Now()
			res, err := next(ctx, method, req)
			durationMS := time.Since(startedAt).Milliseconds()
			if durationMS < 0 {
				durationMS = 0
			}

			auditStore, wired := d.cfg.Store.(toolCallAuditStore)
			if !wired {
				return res, err
			}

			rec := d.buildToolCallAuditRecord(ctx, class, startedAt, durationMS, callReq, res, err)
			persistCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if _, werr := auditStore.RecordMCPToolCall(persistCtx, rec); werr != nil && d.log != nil {
				d.log.Warn("failed to record mcp tool call", "tool", toolName, "error", werr.Error())
			}
			return res, err
		}
	}
}

func (d *Daemon) buildToolCallAuditRecord(
	ctx context.Context,
	class CallerClass,
	startedAt time.Time,
	durationMS int64,
	req *mcp.CallToolRequest,
	res mcp.Result,
	callErr error,
) runtime.ToolCallRecord {
	toolName := strings.TrimSpace(req.Params.Name)
	clientName := extractMCPClientName(ctx, req)
	principalID, _, _ := d.resolvePrincipal(ctx, class)
	argsObj := decodeJSONObject(req.Params.Arguments)
	targetSummary := summarizeToolTarget(toolName, argsObj)

	argsJSON, argsTruncated := sanitizeJSONForAudit(req.Params.Arguments, d.redactor.redact, 16384)
	argsBytes, estArgsTokens := measureArgsPayload(req.Params.Arguments, argsJSON)
	resultSummary := ""
	resultTruncated := false
	var resultBytes int64
	var estResultTokens int64
	status := runtime.ToolCallOK
	errorCategory := ""
	errorMessage := ""

	if callErr != nil {
		status = runtime.ToolCallError
		errorCategory = "transport_error"
		errorMessage = d.redactor.redact(callErr.Error())
		resultSummary = errorMessage
		resultBytes = int64(len(errorMessage))
		estResultTokens = runtime.EstimateTextTokens(errorMessage)
	} else if toolRes, ok := res.(*mcp.CallToolResult); ok && toolRes != nil {
		resultBytes, estResultTokens = measureCallToolResultPayload(toolRes)
		resultSummary, resultTruncated = summarizeCallToolResult(toolRes, d.redactor.redact, 16384)
		status, errorCategory, errorMessage = classifyCallToolOutcome(toolRes, resultSummary, d.redactor.redact)
	}

	return runtime.ToolCallRecord{
		At:              startedAt.UTC(),
		CallerClass:     string(class),
		PrincipalID:     d.redactor.redact(principalID),
		HostID:          d.redactor.redact(d.localHostID()),
		ClientName:      d.redactor.redact(clientName),
		ToolName:        toolName,
		TargetSummary:   d.redactor.redact(targetSummary),
		ArgsJSON:        argsJSON,
		ArgsTruncated:   argsTruncated,
		ResultSummary:   resultSummary,
		ResultTruncated: resultTruncated,
		Status:          status,
		ErrorCategory:   errorCategory,
		ErrorMessage:    errorMessage,
		DurationMS:      durationMS,
		ArgsBytes:       argsBytes,
		ResultBytes:     resultBytes,
		EstArgsTokens:   estArgsTokens,
		EstResultTokens: estResultTokens,
	}
}

func (d *Daemon) recordRemoteHubToolCall(localHubID string, ev mcphub.RemoteCallAuditEvent) {
	auditStore, wired := d.cfg.Store.(toolCallAuditStore)
	if !wired {
		return
	}
	toolName := strings.TrimSpace(ev.ToolName)
	if toolName == "" || appOnlyAuditExcludedTools[toolName] {
		return
	}
	rawArgs, _ := json.Marshal(ev.Arguments)
	if len(rawArgs) == 0 {
		rawArgs = []byte("{}")
	}
	targetSummary := summarizeToolTarget(toolName, ev.Arguments)
	argsJSON, argsTruncated := sanitizeJSONForAudit(rawArgs, d.redactor.redact, 16384)
	argsBytes, estArgsTokens := measureArgsPayload(rawArgs, argsJSON)
	resultSummary := ""
	resultTruncated := false
	var resultBytes int64
	var estResultTokens int64
	status := runtime.ToolCallOK
	errorCategory := ""
	errorMessage := ""
	if ev.Err != nil {
		status = runtime.ToolCallError
		errorCategory = "transport_error"
		errorMessage = d.redactor.redact(ev.Err.Error())
		resultSummary = errorMessage
		resultBytes = int64(len(errorMessage))
		estResultTokens = runtime.EstimateTextTokens(errorMessage)
	} else if ev.Result != nil {
		resultBytes, estResultTokens = measureCallToolResultPayload(ev.Result)
		resultSummary, resultTruncated = summarizeCallToolResult(ev.Result, d.redactor.redact, 16384)
		status, errorCategory, errorMessage = classifyCallToolOutcome(ev.Result, resultSummary, d.redactor.redact)
	}
	rec := runtime.ToolCallRecord{
		At:              ev.StartedAt.UTC(),
		CallerClass:     string(CallerRemoteAI),
		PrincipalID:     d.redactor.redact("hub:embedded:" + localHubID),
		HostID:          d.redactor.redact(ev.HostID),
		ClientName:      d.redactor.redact(ev.ClientName),
		ToolName:        toolName,
		TargetSummary:   d.redactor.redact(targetSummary),
		ArgsJSON:        argsJSON,
		ArgsTruncated:   argsTruncated,
		ResultSummary:   resultSummary,
		ResultTruncated: resultTruncated,
		Status:          status,
		ErrorCategory:   errorCategory,
		ErrorMessage:    errorMessage,
		DurationMS:      ev.DurationMS,
		ArgsBytes:       argsBytes,
		ResultBytes:     resultBytes,
		EstArgsTokens:   estArgsTokens,
		EstResultTokens: estResultTokens,
	}
	persistCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, werr := auditStore.RecordMCPToolCall(persistCtx, rec); werr != nil && d.log != nil {
		d.log.Warn("failed to record remote mcp tool call", "host_id", ev.HostID, "tool", toolName, "error", werr.Error())
	}
}

func extractMCPClientName(ctx context.Context, req *mcp.CallToolRequest) string {
	if forwarded := callerClientNameFromContext(ctx); forwarded != "" {
		return forwarded
	}
	if req == nil {
		return ""
	}
	if req.Extra != nil && req.Extra.Header != nil {
		if forwarded := mcphub.SanitizeClientName(req.Extra.Header.Get(mcphub.HeaderClientName)); forwarded != "" {
			return forwarded
		}
	}
	ss, ok := req.GetSession().(*mcp.ServerSession)
	if !ok || ss == nil {
		return ""
	}
	init := ss.InitializeParams()
	if init == nil || init.ClientInfo == nil {
		return ""
	}
	name := strings.TrimSpace(init.ClientInfo.Name)
	ver := strings.TrimSpace(init.ClientInfo.Version)
	if name == "" {
		return ""
	}
	if ver == "" {
		return name
	}
	return name + " " + ver
}

func decodeJSONObject(raw json.RawMessage) map[string]any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil
	}
	return obj
}

func isSensitiveAuditKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	if lower == "" {
		return false
	}
	for _, needle := range []string{
		"token", "password", "passwd", "secret", "api_key", "apikey",
		"authorization", "cookie", "credential", "private_key",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func scrubAuditValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if isSensitiveAuditKey(k) {
				out[k] = "[REDACTED]"
				continue
			}
			out[k] = scrubAuditValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = scrubAuditValue(item)
		}
		return out
	default:
		return v
	}
}

func sanitizeJSONForAudit(raw json.RawMessage, redact func(string) string, maxBytes int) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "{}", false
	}
	var parsed any
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		text := string(trimmed)
		if redact != nil {
			text = redact(text)
		}
		return truncateAuditUTF8(text, maxBytes)
	}
	scrubbed := scrubAuditValue(parsed)
	encoded, err := json.MarshalIndent(scrubbed, "", "  ")
	if err != nil {
		return "{}", false
	}
	text := string(encoded)
	if redact != nil {
		text = redact(text)
	}
	return truncateAuditUTF8(text, maxBytes)
}

func measureArgsPayload(raw json.RawMessage, fallbackJSON string) (int64, int64) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 {
		return int64(len(trimmed)), runtime.EstimateTextTokens(string(trimmed))
	}
	if len(fallbackJSON) > 0 {
		return int64(len(fallbackJSON)), runtime.EstimateTextTokens(fallbackJSON)
	}
	return 0, 0
}

func measureCallToolResultPayload(res *mcp.CallToolResult) (int64, int64) {
	if res == nil {
		return 0, 0
	}
	var totalBytes int64
	var totalTokens int64
	hasContent := false
	for _, item := range res.Content {
		switch c := item.(type) {
		case *mcp.TextContent:
			if c != nil && len(c.Text) > 0 {
				totalBytes += int64(len(c.Text))
				totalTokens += runtime.EstimateTextTokens(c.Text)
				hasContent = true
			}
		case *mcp.ImageContent:
			if c != nil {
				totalBytes += int64(len(c.Data))
				totalTokens += runtime.EstimateImagePayloadTokens
				hasContent = true
			}
		case *mcp.AudioContent:
			if c != nil {
				totalBytes += int64(len(c.Data))
				if len(c.Data) > 0 {
					totalTokens += runtime.EstimateImagePayloadTokens
				}
				hasContent = true
			}
		case *mcp.EmbeddedResource:
			if c != nil && c.Resource != nil {
				if len(c.Resource.Text) > 0 {
					totalBytes += int64(len(c.Resource.Text))
					totalTokens += runtime.EstimateTextTokens(c.Resource.Text)
					hasContent = true
				} else if len(c.Resource.Blob) > 0 {
					totalBytes += int64(len(c.Resource.Blob))
					hasContent = true
				}
			}
		}
	}
	if !hasContent && res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil && len(raw) > 0 {
			totalBytes += int64(len(raw))
			totalTokens += runtime.EstimateTextTokens(string(raw))
		}
	}
	return totalBytes, totalTokens
}

func summarizeCallToolResult(res *mcp.CallToolResult, redact func(string) string, maxBytes int) (string, bool) {
	var parts []string
	for _, item := range res.Content {
		switch c := item.(type) {
		case *mcp.TextContent:
			if t := strings.TrimSpace(c.Text); t != "" {
				parts = append(parts, t)
			}
		case *mcp.ImageContent:
			mime := c.MIMEType
			if mime == "" {
				mime = "image"
			}
			parts = append(parts, fmt.Sprintf("[%s %d bytes]", mime, len(c.Data)))
		case *mcp.AudioContent:
			parts = append(parts, fmt.Sprintf("[audio/%s %d bytes]", c.MIMEType, len(c.Data)))
		case *mcp.EmbeddedResource:
			parts = append(parts, "[embedded resource]")
		}
	}
	text := strings.Join(parts, "\n")
	if text == "" && res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil {
			s, trunc := sanitizeJSONForAudit(raw, redact, maxBytes)
			return s, trunc
		}
	}
	if redact != nil {
		text = redact(text)
	}
	return truncateAuditUTF8(text, maxBytes)
}

func classifyCallToolOutcome(res *mcp.CallToolResult, summary string, redact func(string) string) (runtime.ToolCallStatus, string, string) {
	if res == nil {
		return runtime.ToolCallOK, "", ""
	}
	// Detect approval widget marker without reading or persisting its token value.
	_, hasApprovalMeta := res.Meta["codebridge/approval"]
	errCat, errReason := extractStructuredError(res.StructuredContent)

	if !res.IsError && !hasApprovalMeta {
		return runtime.ToolCallOK, "", ""
	}

	errMsg := strings.TrimSpace(summary)
	if errCat != "" && errReason != "" {
		errMsg = errCat + ": " + errReason
	} else if errReason != "" {
		errMsg = errReason
	}
	if redact != nil {
		errMsg = redact(errMsg)
	}
	errMsg, _ = truncateAuditUTF8(errMsg, 1024)

	lower := strings.ToLower(errCat + " " + errReason + " " + summary)
	if hasApprovalMeta || errCat == "approval_required" || strings.Contains(lower, "approval_required") {
		if errCat == "" {
			errCat = "approval_required"
		}
		return runtime.ToolCallApprovalRequired, errCat, errMsg
	}
	if errCat == "permission_denied" ||
		strings.Contains(lower, "native_shell_grant_required") ||
		strings.Contains(lower, "native_shell_trusted_principal_required") ||
		strings.Contains(lower, "native_files_grant_required") ||
		strings.Contains(lower, "native_files_trusted_principal_required") ||
		strings.Contains(lower, "native_files_scope_denied") ||
		strings.Contains(lower, "desktop_access_required") ||
		strings.Contains(lower, "permission_denied") ||
		strings.Contains(lower, "grant_required") ||
		strings.Contains(lower, "scope_denied") {
		if errCat == "" {
			errCat = "permission_denied"
		}
		return runtime.ToolCallDenied, errCat, errMsg
	}
	if errCat == "" {
		errCat = "tool_error"
	}
	return runtime.ToolCallError, errCat, errMsg
}

func extractStructuredError(structured any) (category, reason string) {
	if structured == nil {
		return "", ""
	}
	raw, err := json.Marshal(structured)
	if err != nil {
		return "", ""
	}
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || len(bytes.TrimSpace(env.Error)) == 0 {
		return "", ""
	}
	var obj struct {
		Category string `json:"category"`
		Reason   string `json:"reason"`
		Message  string `json:"message"`
	}
	if err := json.Unmarshal(env.Error, &obj); err == nil && (obj.Category != "" || obj.Reason != "" || obj.Message != "") {
		r := strings.TrimSpace(obj.Reason)
		if r == "" {
			r = strings.TrimSpace(obj.Message)
		}
		return strings.TrimSpace(obj.Category), r
	}
	var strErr string
	if err := json.Unmarshal(env.Error, &strErr); err == nil && strings.TrimSpace(strErr) != "" {
		return "", strings.TrimSpace(strErr)
	}
	return "", ""
}

func summarizeToolTarget(toolName string, args map[string]any) string {
	if len(args) == 0 {
		if toolName == "shell_wait" {
			return "wait (any)"
		}
		return ""
	}
	str := func(k string) string {
		if v, ok := args[k].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	switch toolName {
	case "read":
		modeSuffix := ""
		if m := strings.ToLower(str("mode")); m == "outline" || m == "skeleton" {
			modeSuffix = " [" + m + "]"
		}
		if files, ok := args["files"].([]any); ok && len(files) > 0 {
			var paths []string
			for _, it := range files {
				if m, ok := it.(map[string]any); ok {
					if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
						paths = append(paths, strings.TrimSpace(p))
					}
				}
			}
			return summarizeList(len(files), "files", paths) + modeSuffix
		}
		return firstNonEmpty(str("path"), str("project_id")) + modeSuffix
	case "search":
		if queries, ok := args["queries"].([]any); ok && len(queries) > 0 {
			var pats []string
			for _, it := range queries {
				if m, ok := it.(map[string]any); ok {
					if p, ok := m["pattern"].(string); ok && strings.TrimSpace(p) != "" {
						pats = append(pats, strings.TrimSpace(p))
					} else if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
						pats = append(pats, strings.TrimSpace(p))
					} else if qType, ok := m["type"].(string); ok && strings.TrimSpace(qType) != "" {
						pats = append(pats, strings.TrimSpace(qType))
					}
				}
			}
			return summarizeList(len(queries), "queries", pats)
		}
		p := firstNonEmpty(str("path"), str("cwd"), str("project_id"))
		pat := str("pattern")
		qType := str("type")
		if qType != "" && pat != "" && p != "" {
			return fmt.Sprintf("[%s] %q in %s", qType, pat, p)
		}
		if qType != "" && pat != "" {
			return fmt.Sprintf("[%s] %q", qType, pat)
		}
		if pat != "" && p != "" {
			return fmt.Sprintf("%q in %s", pat, p)
		}
		if qType != "" && p != "" {
			return fmt.Sprintf("[%s] %s", qType, p)
		}
		return firstNonEmpty(pat, p, qType)
	case "write", "ls":
		return firstNonEmpty(str("path"), str("project_id"))
	case "edit":
		suffix := ""
		if str("verify") != "" {
			suffix = " +verify"
		}
		if files, ok := args["files"].([]any); ok && len(files) > 0 {
			var paths []string
			for _, it := range files {
				if m, ok := it.(map[string]any); ok {
					if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
						paths = append(paths, strings.TrimSpace(p))
					}
				}
			}
			return summarizeList(len(files), "files", paths) + suffix
		}
		p := firstNonEmpty(str("path"), str("project_id"))
		if hunks, ok := args["hunks"].([]any); ok && len(hunks) > 0 {
			return fmt.Sprintf("%s (%d hunks)%s", p, len(hunks), suffix)
		}
		if edits, ok := args["edits"].([]any); ok && len(edits) > 0 {
			return fmt.Sprintf("%s (%d edits)%s", p, len(edits), suffix)
		}
		if _, hasCreate := args["create"]; hasCreate && p != "" {
			return fmt.Sprintf("%s (create)%s", p, suffix)
		}
		return p + suffix
	case "find", "grep":
		p := firstNonEmpty(str("path"), str("project_id"))
		pat := str("pattern")
		if pat != "" && p != "" {
			return fmt.Sprintf("%q in %s", pat, p)
		}
		return firstNonEmpty(pat, p)
	case "bash":
		if cmds, ok := args["commands"].([]any); ok && len(cmds) > 0 {
			var names []string
			for _, it := range cmds {
				if m, ok := it.(map[string]any); ok {
					n, _ := m["name"].(string)
					c, _ := m["command"].(string)
					label := firstNonEmpty(strings.TrimSpace(n), compactOneLine(c, 40))
					if label != "" {
						names = append(names, label)
					}
				}
			}
			return summarizeList(len(cmds), "checks", names)
		}
		cmd := str("command")
		loc := str("cwd")
		if pid := str("project_id"); pid != "" {
			if loc != "" {
				loc = pid + "/" + loc
			} else {
				loc = pid
			}
		}
		if loc != "" && cmd != "" {
			return fmt.Sprintf("%s  @ %s", compactOneLine(cmd, 140), loc)
		}
		return compactOneLine(cmd, 180)
	case "shell_wait":
		act := str("action")
		if act == "" {
			act = "wait"
		}
		jid := str("job_id")
		if jid != "" {
			return fmt.Sprintf("%s %s", act, jid)
		}
		if act == "wait" {
			if all, ok := args["wait_all"].(bool); ok && all {
				return "wait (all)"
			}
			return "wait (any)"
		}
		return act
	case "read_batch":
		if items, ok := args["items"].([]any); ok {
			var paths []string
			for _, it := range items {
				if m, ok := it.(map[string]any); ok {
					if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
						paths = append(paths, strings.TrimSpace(p))
					}
				}
			}
			return summarizeList(len(items), "files", paths)
		}
	case "quick_outline":
		if pathsRaw, ok := args["paths"].([]any); ok {
			var paths []string
			for _, it := range pathsRaw {
				if p, ok := it.(string); ok && strings.TrimSpace(p) != "" {
					paths = append(paths, strings.TrimSpace(p))
				}
			}
			return summarizeList(len(pathsRaw), "files", paths)
		}
	case "batch_search":
		if queries, ok := args["queries"].([]any); ok {
			var pats []string
			for _, it := range queries {
				if m, ok := it.(map[string]any); ok {
					if p, ok := m["pattern"].(string); ok && strings.TrimSpace(p) != "" {
						pats = append(pats, strings.TrimSpace(p))
					} else if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
						pats = append(pats, strings.TrimSpace(p))
					} else if qType, ok := m["type"].(string); ok && strings.TrimSpace(qType) != "" {
						pats = append(pats, strings.TrimSpace(qType))
					}
				}
			}
			return summarizeList(len(queries), "queries", pats)
		}
	case "apply_edits":
		if edits, ok := args["edits"].([]any); ok {
			var paths []string
			for _, it := range edits {
				if m, ok := it.(map[string]any); ok {
					if p, ok := m["path"].(string); ok && strings.TrimSpace(p) != "" {
						paths = append(paths, strings.TrimSpace(p))
					}
				}
			}
			suffix := ""
			if str("verify") != "" {
				suffix = " +verify"
			}
			return summarizeList(len(edits), "files", paths) + suffix
		}
	case "run_checks":
		if cmds, ok := args["commands"].([]any); ok {
			var names []string
			for _, it := range cmds {
				if m, ok := it.(map[string]any); ok {
					n, _ := m["name"].(string)
					c, _ := m["command"].(string)
					label := firstNonEmpty(strings.TrimSpace(n), compactOneLine(c, 40))
					if label != "" {
						names = append(names, label)
					}
				}
			}
			return summarizeList(len(cmds), "checks", names)
		}
	case "browser_navigate":
		return firstNonEmpty(str("url"), str("browser_session_id"))
	case "browser_start", "browser_observe", "browser_act", "browser_status", "browser_stop":
		return firstNonEmpty(str("browser_session_id"), str("session_id"))
	case "computer_start", "computer_observe", "computer_action", "computer_status", "computer_stop", "preview_view":
		return firstNonEmpty(str("computer_session_id"), str("target_display_id"), str("session_id"))
	case "project_get", "project_rename", "project_remove", "project_add":
		return firstNonEmpty(str("root"), str("project_id"), str("name"))
	case "session_open", "session_archive", "session_list":
		return firstNonEmpty(str("session_id"), str("project_id"))
	case "agent_start":
		return firstNonEmpty(str("provider")+" "+compactOneLine(str("task"), 100), str("project_id"))
	case "agent_status", "agent_result", "agent_cancel":
		return str("run_id")
	case "message_post":
		ch := firstNonEmpty(str("channel"), "default")
		st := firstNonEmpty(str("status"), "completed")
		label := fmt.Sprintf("[%s:%s]", ch, st)
		if tid := str("task_id"); tid != "" {
			label += " " + tid
		}
		if sum := compactOneLine(str("summary"), 120); sum != "" {
			return label + " " + sum
		}
		return label
	case "message_dispatch":
		ch := firstNonEmpty(str("channel"), "default")
		label := "[" + ch + "]"
		if tgt := str("target"); tgt != "" {
			label += " @" + tgt
		}
		if txt := compactOneLine(str("text"), 120); txt != "" {
			return label + " " + txt
		}
		return label
	case "message_get":
		return firstNonEmpty(str("message_id"), str("task_id"), str("channel"))
	case "message_list", "message_wait":
		return firstNonEmpty(str("task_id"), str("channel"), str("direction"))
	case "message_subscriptions":
		return "subscriptions"
	}
	for _, key := range []string{"path", "cwd", "url", "command", "project_id", "session_id", "run_id", "query", "pattern"} {
		if v := str(key); v != "" {
			return compactOneLine(v, 180)
		}
	}
	return ""
}

func summarizeList(count int, unit string, sample []string) string {
	if len(sample) == 0 {
		return fmt.Sprintf("%d %s", count, unit)
	}
	shown := sample
	more := ""
	if len(shown) > 3 {
		shown = shown[:3]
		more = ", ..."
	}
	return fmt.Sprintf("%d %s: %s%s", count, unit, strings.Join(shown, ", "), more)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func compactOneLine(s string, maxChars int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	if len(s) <= maxChars {
		return s
	}
	cut, _ := truncateAuditUTF8(s, maxChars-3)
	return cut + "..."
}

func truncateAuditUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

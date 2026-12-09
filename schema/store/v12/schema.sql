-- Runtime schema v12: bounded MCP LLM tool-call audit ledger for local
-- operator visibility in CodeBridge.app. All text fields are bounded and
-- redacted before persistence; widget capability tokens and image blobs are
-- never persisted.
CREATE TABLE mcp_tool_calls (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  call_id TEXT NOT NULL UNIQUE CHECK(call_id LIKE 'call_%'),
  at_ms INTEGER NOT NULL,
  caller_class TEXT NOT NULL CHECK(caller_class IN ('remote_ai', 'local_mcp')),
  client_name TEXT NOT NULL DEFAULT '' CHECK(length(CAST(client_name AS BLOB)) <= 256),
  tool_name TEXT NOT NULL CHECK(length(CAST(tool_name AS BLOB)) BETWEEN 1 AND 128),
  target_summary TEXT NOT NULL DEFAULT '' CHECK(length(CAST(target_summary AS BLOB)) <= 1024),
  args_json TEXT NOT NULL DEFAULT '' CHECK(length(CAST(args_json AS BLOB)) <= 32768),
  args_truncated INTEGER NOT NULL DEFAULT 0 CHECK(args_truncated IN (0,1)),
  result_summary TEXT NOT NULL DEFAULT '' CHECK(length(CAST(result_summary AS BLOB)) <= 32768),
  result_truncated INTEGER NOT NULL DEFAULT 0 CHECK(result_truncated IN (0,1)),
  status TEXT NOT NULL CHECK(status IN ('ok', 'error', 'approval_required', 'denied')),
  error_category TEXT NOT NULL DEFAULT '' CHECK(length(CAST(error_category AS BLOB)) <= 128),
  error_message TEXT NOT NULL DEFAULT '' CHECK(length(CAST(error_message AS BLOB)) <= 2048),
  duration_ms INTEGER NOT NULL DEFAULT 0 CHECK(duration_ms >= 0)
);
CREATE INDEX idx_mcp_tool_calls_at ON mcp_tool_calls(at_ms DESC, id DESC);
CREATE INDEX idx_mcp_tool_calls_tool ON mcp_tool_calls(tool_name, at_ms DESC, id DESC);
CREATE INDEX idx_mcp_tool_calls_status ON mcp_tool_calls(status, at_ms DESC, id DESC);

-- Runtime schema v13: records exact untruncated payload byte counts and
-- estimated MCP token counts for every persisted tool call. Existing rows are
-- backfilled from their stored args_json / result_summary during migration.
ALTER TABLE mcp_tool_calls ADD COLUMN args_bytes INTEGER NOT NULL DEFAULT 0 CHECK(args_bytes >= 0);
ALTER TABLE mcp_tool_calls ADD COLUMN result_bytes INTEGER NOT NULL DEFAULT 0 CHECK(result_bytes >= 0);
ALTER TABLE mcp_tool_calls ADD COLUMN est_args_tokens INTEGER NOT NULL DEFAULT 0 CHECK(est_args_tokens >= 0);
ALTER TABLE mcp_tool_calls ADD COLUMN est_result_tokens INTEGER NOT NULL DEFAULT 0 CHECK(est_result_tokens >= 0);

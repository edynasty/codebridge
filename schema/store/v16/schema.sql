-- Runtime schema v16: record target host_id on MCP tool calls so multi-host
-- Embedded Hub Activity / Session Logs can attribute and filter by host.
ALTER TABLE mcp_tool_calls ADD COLUMN host_id TEXT NOT NULL DEFAULT '' CHECK(length(CAST(host_id AS BLOB)) <= 128);
CREATE INDEX idx_mcp_tool_calls_host ON mcp_tool_calls(host_id, id DESC);

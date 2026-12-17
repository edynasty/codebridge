-- Runtime schema v15: record caller principal_id on MCP tool calls for
-- per-principal audit inspection and Activity filtering (Universal MCP Edition).
ALTER TABLE mcp_tool_calls ADD COLUMN principal_id TEXT NOT NULL DEFAULT '' CHECK(length(CAST(principal_id AS BLOB)) <= 300);
CREATE INDEX idx_mcp_tool_calls_principal ON mcp_tool_calls(principal_id, id DESC);

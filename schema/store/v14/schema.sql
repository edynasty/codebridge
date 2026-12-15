-- Runtime schema v14: persistent MCP Events webhook subscriptions and
-- bidirectional Dot / subagent message ledger for CodeBridge.
-- Subscription secrets are persisted for outbound Standard Webhooks signing
-- across daemon restarts and are never returned to UI, MCP tools, or logs.
CREATE TABLE mcp_event_subscriptions (
  id TEXT PRIMARY KEY CHECK(id LIKE 'sub_%'),
  caller_class TEXT NOT NULL CHECK(caller_class IN ('remote_ai', 'local_mcp')),
  principal_id TEXT NOT NULL CHECK(length(CAST(principal_id AS BLOB)) BETWEEN 1 AND 300),
  event_name TEXT NOT NULL CHECK(length(CAST(event_name AS BLOB)) BETWEEN 1 AND 128),
  args_json TEXT NOT NULL DEFAULT '{}' CHECK(length(CAST(args_json AS BLOB)) <= 8192),
  callback_url TEXT NOT NULL CHECK(length(CAST(callback_url AS BLOB)) BETWEEN 8 AND 2048),
  signing_secret TEXT NOT NULL CHECK(length(CAST(signing_secret AS BLOB)) BETWEEN 8 AND 512),
  prev_signing_secret TEXT NOT NULL DEFAULT '' CHECK(length(CAST(prev_signing_secret AS BLOB)) <= 512),
  prev_secret_until_ms INTEGER NOT NULL DEFAULT 0 CHECK(prev_secret_until_ms >= 0),
  expires_at_ms INTEGER,
  created_ms INTEGER NOT NULL,
  updated_ms INTEGER NOT NULL,
  last_delivered_ms INTEGER NOT NULL DEFAULT 0,
  last_delivery_status INTEGER NOT NULL DEFAULT 0,
  last_delivery_error TEXT NOT NULL DEFAULT '' CHECK(length(CAST(last_delivery_error AS BLOB)) <= 1024),
  delivery_count INTEGER NOT NULL DEFAULT 0 CHECK(delivery_count >= 0)
);
CREATE INDEX idx_mcp_event_subs_event ON mcp_event_subscriptions(event_name, expires_at_ms);
CREATE INDEX idx_mcp_event_subs_principal ON mcp_event_subscriptions(principal_id, event_name);

CREATE TABLE dot_messages (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  message_id TEXT NOT NULL UNIQUE CHECK(message_id LIKE 'msg_%'),
  direction TEXT NOT NULL CHECK(direction IN ('outbound', 'inbound')),
  channel TEXT NOT NULL DEFAULT 'default' CHECK(length(CAST(channel AS BLOB)) BETWEEN 1 AND 128),
  task_id TEXT NOT NULL DEFAULT '' CHECK(length(CAST(task_id AS BLOB)) <= 128),
  target_subagent TEXT NOT NULL DEFAULT '' CHECK(length(CAST(target_subagent AS BLOB)) <= 128),
  sender TEXT NOT NULL DEFAULT '' CHECK(length(CAST(sender AS BLOB)) <= 128),
  status TEXT NOT NULL DEFAULT '' CHECK(length(CAST(status AS BLOB)) <= 64),
  summary TEXT NOT NULL DEFAULT '' CHECK(length(CAST(summary AS BLOB)) <= 65536),
  payload_json TEXT NOT NULL DEFAULT '{}' CHECK(length(CAST(payload_json AS BLOB)) <= 65536),
  idempotency_key TEXT NOT NULL DEFAULT '' CHECK(length(CAST(idempotency_key AS BLOB)) <= 256),
  event_id TEXT NOT NULL DEFAULT '' CHECK(length(CAST(event_id AS BLOB)) <= 128),
  delivered_count INTEGER NOT NULL DEFAULT 0 CHECK(delivered_count >= 0),
  failed_count INTEGER NOT NULL DEFAULT 0 CHECK(failed_count >= 0),
  delivery_error TEXT NOT NULL DEFAULT '' CHECK(length(CAST(delivery_error AS BLOB)) <= 1024),
  created_ms INTEGER NOT NULL
);
CREATE UNIQUE INDEX idx_dot_messages_idempotency
  ON dot_messages(direction, idempotency_key)
  WHERE idempotency_key <> '';
CREATE INDEX idx_dot_messages_recent ON dot_messages(created_ms DESC, id DESC);
CREATE INDEX idx_dot_messages_task ON dot_messages(task_id, id DESC) WHERE task_id <> '';
CREATE INDEX idx_dot_messages_channel ON dot_messages(channel, direction, id DESC);

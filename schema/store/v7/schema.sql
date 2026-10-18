-- Runtime schema v7: durable owner-authorized Native Files delegation.
-- Authority is bound to an authenticated ingress principal, not caller_class alone.
CREATE TABLE native_file_grants (
 id TEXT PRIMARY KEY CHECK(id LIKE 'nfg_%'),
 caller_class TEXT NOT NULL CHECK(caller_class IN ('remote_ai', 'local_mcp')),
 principal_id TEXT NOT NULL CHECK(length(CAST(principal_id AS BLOB)) BETWEEN 1 AND 512),
 principal_label TEXT NOT NULL DEFAULT '' CHECK(length(CAST(principal_label AS BLOB)) <= 512),
 roots_json TEXT NOT NULL CHECK(length(CAST(roots_json AS BLOB)) <= 32768),
 actions_json TEXT NOT NULL CHECK(length(CAST(actions_json AS BLOB)) <= 1024),
 broad INTEGER NOT NULL CHECK(broad IN (0, 1)),
 created_ms INTEGER NOT NULL,
 revoked_ms INTEGER NOT NULL DEFAULT 0,
 revoke_reason TEXT NOT NULL DEFAULT '' CHECK(length(CAST(revoke_reason AS BLOB)) <= 128)
);
CREATE UNIQUE INDEX idx_native_file_grants_active_principal
 ON native_file_grants(caller_class, principal_id) WHERE revoked_ms = 0;
CREATE INDEX idx_native_file_grants_lifecycle
 ON native_file_grants(revoked_ms, created_ms, id);

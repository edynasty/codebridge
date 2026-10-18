-- Runtime schema v8: durable owner-authorized native shell delegation.
-- A shell grant is intentionally not path-scoped: commands run with the daemon's
-- macOS user identity and can reach everything that identity and TCC permit.
CREATE TABLE native_shell_grants (
 id TEXT PRIMARY KEY CHECK(id LIKE 'nsg_%'),
 caller_class TEXT NOT NULL CHECK(caller_class IN ('remote_ai', 'local_mcp')),
 principal_id TEXT NOT NULL CHECK(length(CAST(principal_id AS BLOB)) BETWEEN 1 AND 512),
 principal_label TEXT NOT NULL DEFAULT '' CHECK(length(CAST(principal_label AS BLOB)) <= 512),
 created_ms INTEGER NOT NULL,
 revoked_ms INTEGER NOT NULL DEFAULT 0,
 revoke_reason TEXT NOT NULL DEFAULT '' CHECK(length(CAST(revoke_reason AS BLOB)) <= 128)
);
CREATE UNIQUE INDEX idx_native_shell_grants_active_principal
 ON native_shell_grants(caller_class, principal_id) WHERE revoked_ms = 0;
CREATE INDEX idx_native_shell_grants_lifecycle
 ON native_shell_grants(revoked_ms, created_ms, id);

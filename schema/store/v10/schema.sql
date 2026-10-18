-- Runtime schema v10: durable owner-authorized native Computer delegation.
-- This is CodeBridge policy only. macOS Screen Recording, Accessibility and
-- Input Monitoring remain independent TCC grants held by CodeBridge.app.
CREATE TABLE native_computer_grants (
 id TEXT PRIMARY KEY CHECK(id LIKE 'ncg_%'),
 caller_class TEXT NOT NULL CHECK(caller_class IN ('remote_ai', 'local_mcp')),
 principal_id TEXT NOT NULL CHECK(length(CAST(principal_id AS BLOB)) BETWEEN 1 AND 512),
 principal_label TEXT NOT NULL DEFAULT '' CHECK(length(CAST(principal_label AS BLOB)) <= 512),
 can_observe INTEGER NOT NULL CHECK(can_observe = 1),
 can_input INTEGER NOT NULL CHECK(can_input IN (0,1)),
 displays_json TEXT NOT NULL CHECK(json_valid(displays_json)),
 app_selectors_json TEXT NOT NULL CHECK(json_valid(app_selectors_json)),
 created_ms INTEGER NOT NULL,
 revoked_ms INTEGER NOT NULL DEFAULT 0,
 revoke_reason TEXT NOT NULL DEFAULT '' CHECK(length(CAST(revoke_reason AS BLOB)) <= 128)
);
CREATE UNIQUE INDEX idx_native_computer_grants_active_principal
 ON native_computer_grants(caller_class, principal_id) WHERE revoked_ms = 0;
CREATE INDEX idx_native_computer_grants_lifecycle
 ON native_computer_grants(revoked_ms, created_ms, id);

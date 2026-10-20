-- Runtime schema v11: principal-bound Sessions and trusted unattended policy.
-- Existing full-user shell grants retain their explicit legacy scope. New
-- project-scoped grants carry canonical project roots and an explicit network
-- bit; enforcement remains in the daemon and is revalidated per invocation.
ALTER TABLE sessions ADD COLUMN principal_id TEXT NOT NULL DEFAULT ''
  CHECK(length(CAST(principal_id AS BLOB)) <= 512);

ALTER TABLE native_shell_grants ADD COLUMN scope TEXT NOT NULL DEFAULT 'macos_user_identity'
  CHECK(scope IN ('macos_user_identity', 'project'));
ALTER TABLE native_shell_grants ADD COLUMN roots_json TEXT NOT NULL DEFAULT '[]'
  CHECK(json_valid(roots_json));
ALTER TABLE native_shell_grants ADD COLUMN allow_network INTEGER NOT NULL DEFAULT 1
  CHECK(allow_network IN (0,1));

CREATE TABLE trusted_execution_policies (
  id TEXT PRIMARY KEY CHECK(id LIKE 'tep_%'),
  caller_class TEXT NOT NULL CHECK(caller_class IN ('remote_ai', 'local_mcp')),
  principal_id TEXT NOT NULL CHECK(length(CAST(principal_id AS BLOB)) BETWEEN 1 AND 512),
  principal_label TEXT NOT NULL DEFAULT '' CHECK(length(CAST(principal_label AS BLOB)) <= 512),
  mode TEXT NOT NULL CHECK(mode IN ('interactive', 'trusted_unattended', 'restricted_unattended')),
  project_ids_json TEXT NOT NULL CHECK(json_valid(project_ids_json)),
  file_access TEXT NOT NULL CHECK(file_access IN ('none', 'read_only', 'workspace_write')),
  shell_enabled INTEGER NOT NULL CHECK(shell_enabled IN (0,1)),
  shell_network INTEGER NOT NULL CHECK(shell_network IN (0,1)),
  agent_enabled INTEGER NOT NULL CHECK(agent_enabled IN (0,1)),
  agent_providers_json TEXT NOT NULL CHECK(json_valid(agent_providers_json)),
  agent_models_json TEXT NOT NULL CHECK(json_valid(agent_models_json)),
  agent_autonomy TEXT NOT NULL CHECK(agent_autonomy IN ('read-only', 'workspace-write')),
  agent_max_timeout_seconds INTEGER NOT NULL CHECK(agent_max_timeout_seconds BETWEEN 1 AND 86400),
  agent_max_concurrent INTEGER NOT NULL CHECK(agent_max_concurrent BETWEEN 1 AND 8),
  browser_enabled INTEGER NOT NULL CHECK(browser_enabled IN (0,1)),
  browser_ephemeral INTEGER NOT NULL CHECK(browser_ephemeral IN (0,1)),
  browser_sites_json TEXT NOT NULL CHECK(json_valid(browser_sites_json)),
  browser_profile_ids_json TEXT NOT NULL CHECK(json_valid(browser_profile_ids_json)),
  computer_observe INTEGER NOT NULL CHECK(computer_observe IN (0,1)),
  computer_input INTEGER NOT NULL CHECK(computer_input IN (0,1)),
  expires_ms INTEGER NOT NULL DEFAULT 0,
  revision INTEGER NOT NULL CHECK(revision > 0),
  created_ms INTEGER NOT NULL,
  updated_ms INTEGER NOT NULL,
  revoked_ms INTEGER NOT NULL DEFAULT 0,
  revoke_reason TEXT NOT NULL DEFAULT '' CHECK(length(CAST(revoke_reason AS BLOB)) <= 128),
  CHECK(computer_input = 0 OR computer_observe = 1),
  CHECK(mode <> 'restricted_unattended' OR (
    file_access IN ('none','read_only') AND shell_enabled = 0
    AND agent_autonomy = 'read-only' AND computer_input = 0
  ))
);
CREATE UNIQUE INDEX idx_trusted_execution_active_principal
  ON trusted_execution_policies(caller_class, principal_id) WHERE revoked_ms = 0;
CREATE INDEX idx_trusted_execution_lifecycle
  ON trusted_execution_policies(revoked_ms, updated_ms, id);

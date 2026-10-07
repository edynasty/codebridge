-- CodeBridge runtime store schema v4: browser profiles, BrowserSession
-- lifecycle and Policy v2 selector metadata (Phase 1.6 detailed design §8,
-- §11; docs/v2/reviews/2026-10-06-browser-contract-detailed-design.md).
--
-- v4 is applied forward-only on top of v3; earlier DDL is never edited, so a
-- v3 store migrates by adding and rebuilding only what follows.
--
-- Rules encoded here:
--   * browser_profiles are durable resource records of the daemon-owned
--     profile directories. A profile is `named` (durable user-level identity)
--     or `ephemeral` (deleted on close/recovery). The id is authority-free:
--     authorization lives in Policy grants whose selectors name the profile
--     and a BrowserSite, never in the profile row itself.
--   * browser_sessions gains profile_id/owner/run/reason/engine_epoch and a
--     widened state CHECK (starting|active|auth_required|login|closing|
--     closed|failed). Session ids and event positions are retained.
--   * One NONTERMINAL browser session exclusively owns one profile: the
--     partial unique index enforces the reservation atomically, before any
--     engine exists (design §8).
--   * Legacy per-session profile directories (bws_* under the managed root)
--     become ephemeral profile rows in lifecycle `deleting`, scheduled for
--     retirement; no old profile is silently promoted into durable identity.
--   * policy_meta persists the BrowserSite selector version so a future PSL /
--     IDNA dataset change can invalidate affected grants for reapproval
--     instead of silently widening stored grants.

-- One row per daemon-owned browser profile. New profiles are bpr_ ids
-- (random 128 bits); rows whose id is a legacy bws_ shape are RETIRED
-- metadata for Slice 1 per-session directories scheduled for deletion by the
-- v4 migration — they are never launchable profiles and never promoted into
-- durable identity (lifecycle starts at `deleting`).
-- browser_identity is compact JSON recorded at creation (team id, identifier,
-- qualified build range, protocol); every later launch of that profile must
-- present the same identity or fail closed. oscrypt_mode records the OSCrypt
-- key mode the profile was created under (login_keychain | mock_keychain).
CREATE TABLE IF NOT EXISTS browser_profiles (
	id              TEXT PRIMARY KEY CHECK (id LIKE 'bpr_%' OR id LIKE 'bws_%'),
	kind            TEXT NOT NULL CHECK (kind IN ('ephemeral', 'named')),
	label           TEXT NOT NULL DEFAULT '',
	lifecycle       TEXT NOT NULL CHECK (lifecycle IN ('ready', 'deleting', 'deleted', 'unavailable')),
	browser_identity TEXT NOT NULL DEFAULT '',
	oscrypt_mode    TEXT NOT NULL DEFAULT '',
	created_ms      INTEGER NOT NULL DEFAULT 0,
	last_used_ms    INTEGER NOT NULL DEFAULT 0,
	updated_ms      INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_browser_profiles_lifecycle ON browser_profiles(lifecycle);

-- browser_sessions is rebuilt: v3's shape gains profile_id (FK), owner
-- principal, optional run correlation, reason code, engine epoch and the
-- widened state machine. Legacy rows are copied with their ids and states;
-- nonterminal legacy rows are failed by the migration (design §11: terminate/
-- recover legacy sessions on upgrade), so the partial unique index below can
-- never see a legacy nonterminal owner.
CREATE TABLE browser_sessions_v4 (
	id           TEXT PRIMARY KEY,
	session_id   TEXT NOT NULL DEFAULT '',
	profile_id   TEXT REFERENCES browser_profiles(id),
	owner        TEXT NOT NULL DEFAULT '',
	run_id       TEXT REFERENCES runs(id) ON DELETE SET NULL,
	-- Retired column: v3 recorded the per-session profile path. New rows keep
	-- it empty (paths are daemon-derived and never authority); legacy rows
	-- keep it for audit.
	profile_path TEXT NOT NULL DEFAULT '',
	state        TEXT NOT NULL CHECK (state IN ('starting', 'active', 'auth_required', 'login', 'closing', 'closed', 'failed')),
	reason       TEXT NOT NULL DEFAULT '',
	engine_epoch INTEGER NOT NULL DEFAULT 0,
	pid          INTEGER NOT NULL DEFAULT 0,
	created_ms   INTEGER NOT NULL DEFAULT 0,
	updated_ms   INTEGER NOT NULL DEFAULT 0
);

INSERT INTO browser_sessions_v4 (id, session_id, profile_id, owner, run_id, profile_path, state, reason, engine_epoch, pid, created_ms, updated_ms)
	SELECT id, session_id, NULL, '', NULL, profile_path, state, '', 0, pid, created_ms, updated_ms
	FROM browser_sessions;

DROP TABLE browser_sessions;
ALTER TABLE browser_sessions_v4 RENAME TO browser_sessions;

-- One nonterminal session owns one profile (design §8). The partial unique
-- index makes the ownership reservation atomic with session creation.
CREATE UNIQUE INDEX IF NOT EXISTS idx_browser_sessions_profile_owner
	ON browser_sessions(profile_id)
	WHERE profile_id IS NOT NULL
	  AND state IN ('starting', 'active', 'auth_required', 'login', 'closing');

CREATE INDEX IF NOT EXISTS idx_browser_sessions_state ON browser_sessions(state);

-- Policy metadata: the BrowserSite selector version (PSL/IDNA behavior) and
-- its dataset identity. A dataset change that changes grouping invalidates
-- affected grants for local reapproval; a stored grant is never silently
-- widened (design §2, §11).
CREATE TABLE IF NOT EXISTS policy_meta (
	key         TEXT PRIMARY KEY,
	value       TEXT NOT NULL,
	updated_ms  INTEGER NOT NULL DEFAULT 0
);

INSERT OR REPLACE INTO policy_meta (key, value, updated_ms) VALUES
	('selector_version', '1', CAST(strftime('%s', 'now') AS INTEGER) * 1000),
	('selector_dataset', 'golang.org/x/net idna+publicsuffix (pinned, PRIVATE rules included)', CAST(strftime('%s', 'now') AS INTEGER) * 1000);

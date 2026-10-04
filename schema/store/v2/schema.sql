-- CodeBridge runtime store schema v2: durable Computer safety state.
--
-- v2 adds the daemon-owned projection of the App's acknowledged computer.state
-- reports (Host IPC 1.1, schema/hostipc/v1/computer-state.json). It is applied
-- forward-only on top of v1 (schema/store/v1/schema.sql); v1's DDL is never
-- edited, so a v1 store migrates by adding only what follows.
--
-- Authority: codebridged owns the durable projection; CodeBridge.app owns the
-- volatile controller and is the only reporter. A report is a state report, not
-- an operation and not a permission grant: nothing here grants input, frames or
-- approval, and no authority is ever inferred from this projection.
--
-- Rules encoded here:
--   * host_state is a singleton (id = 1) read-model of the last accepted report
--     plus the receipt of that report (journal_pos + payload_canonical), so a
--     duplicate can be answered while the original reporting connection is live;
--   * a retransmitted report is recognised by the canonical form of its decoded
--     semantics, and its original journal position is returned without appending
--     a second journal entry; restart/loss retires the UUID and requires a new reset;
--   * human_hold is durable and sticky across reset/restart (architecture
--     §11.4): only an explicit App report that releases the hold clears it;
--   * the journal stays in v1's events table; v2 only adds kinds/streams.

-- Host safety read-model + last accepted receipt. Singleton: the CHECK makes a
-- second row impossible, and the migration seeds the one row.
CREATE TABLE IF NOT EXISTS host_state (
	id                     INTEGER PRIMARY KEY CHECK (id = 1),
	-- arbiter_instance of the last accepted report; empty until the first one.
	arbiter_instance       TEXT NOT NULL DEFAULT '',
	-- sequence of the last accepted report; 0 until the first one.
	sequence               INTEGER NOT NULL DEFAULT 0,
	reason                 TEXT NOT NULL DEFAULT '',
	environment            TEXT NOT NULL DEFAULT 'unknown',
	perm_screen_recording  TEXT NOT NULL DEFAULT 'unknown',
	perm_accessibility     TEXT NOT NULL DEFAULT 'unknown',
	perm_input_monitoring  TEXT NOT NULL DEFAULT 'unknown',
	-- reporting is 1 only while an authenticated app connection is bound and its
	-- last report committed; a daemon restart or a connection loss clears it.
	reporting              INTEGER NOT NULL DEFAULT 0,
	-- journal_pos of the journal entry the last accepted report appended.
	journal_pos            INTEGER NOT NULL DEFAULT 0,
	-- Canonical (semantically decoded, deterministically serialized) payload of
	-- the last accepted report, for same-sequence duplicate detection.
	payload_canonical      TEXT NOT NULL DEFAULT '',
	updated_at             INTEGER NOT NULL DEFAULT 0
);

INSERT OR IGNORE INTO host_state (id) VALUES (1);

-- Every arbiter instance ever accepted. An instance is recorded the first time
-- it is accepted and marked retired when a different instance takes over, so a
-- reused instance (which would restart the sequence and epoch spaces) is
-- refused from durable state alone, for the whole life of the store.
CREATE TABLE IF NOT EXISTS host_instances (
	arbiter_instance TEXT PRIMARY KEY,
	first_seen_at    INTEGER NOT NULL DEFAULT 0,
	retired_at       INTEGER NOT NULL DEFAULT 0
);

-- Human hold is durable ComputerSession state (architecture §11.4): a human
-- originated transition, a lost human link, IPC loss or a daemon restart puts
-- the session on hold, and only an explicit App report that releases the hold
-- clears it. Reset and restart never clear it.
ALTER TABLE computer_sessions ADD COLUMN human_hold INTEGER NOT NULL DEFAULT 0;

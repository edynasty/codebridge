-- CodeBridge runtime store schema v3: execution channels and background
-- browser sessions.
--
-- v3 adds the execution-model foundation (architecture §5.8, frozen decision
-- F18/F19, docs/v2/reviews/2026-10-04-execution-model-review.md). It is applied
-- forward-only on top of v2; earlier DDL is never edited, so a v2 store
-- migrates by adding only what follows.
--
-- Rules encoded here:
--   * events.channel records which execution channel the capability ran on
--     (`background` | `interactive`). It is a per-event property of the
--     capability, never per-Run state; lifecycle and host-safety events carry
--     the empty channel. There is no AUTO mode and no routing component, so
--     nothing here decides a channel — callers state it from the capability.
--   * browser_sessions are durable records of managed background browser
--     instances for visibility, recovery and journal correlation only. A
--     browser session is not a leased desktop resource: no controller, no
--     arbiter, no human hold, and no authorization is ever derived from it.

-- The execution channel of a capability event ('' when not applicable).
ALTER TABLE events ADD COLUMN channel TEXT NOT NULL DEFAULT '';

-- One row per managed background browser session (daemon-internal engine).
CREATE TABLE IF NOT EXISTS browser_sessions (
	id           TEXT PRIMARY KEY,
	session_id   TEXT NOT NULL DEFAULT '',
	profile_path TEXT NOT NULL DEFAULT '',
	state        TEXT NOT NULL CHECK (state IN ('starting', 'active', 'closed', 'failed')),
	pid          INTEGER NOT NULL DEFAULT 0,
	created_ms   INTEGER NOT NULL DEFAULT 0,
	updated_ms   INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_browser_sessions_state ON browser_sessions(state);

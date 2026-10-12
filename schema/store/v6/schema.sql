-- Runtime schema v6: durable local Run inputs/results and bounded native raw retention.
-- Forward-only; existing browser, credential and journal behavior is unchanged.
ALTER TABLE runs ADD COLUMN root TEXT NOT NULL DEFAULT '' CHECK(length(CAST(root AS BLOB)) <= 4096);
ALTER TABLE runs ADD COLUMN task TEXT NOT NULL DEFAULT '' CHECK(length(CAST(task AS BLOB)) <= 65536);
ALTER TABLE runs ADD COLUMN thinking TEXT NOT NULL DEFAULT '' CHECK(length(CAST(thinking AS BLOB)) <= 128);
ALTER TABLE runs ADD COLUMN authority_descriptor TEXT NOT NULL DEFAULT '' CHECK(length(CAST(authority_descriptor AS BLOB)) <= 512);
ALTER TABLE runs ADD COLUMN deadline_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN timeout_seconds INTEGER NOT NULL DEFAULT 0 CHECK(timeout_seconds >= 0);
ALTER TABLE runs ADD COLUMN request_fingerprint TEXT NOT NULL DEFAULT '';
ALTER TABLE runs ADD COLUMN idempotency_key TEXT NOT NULL DEFAULT '' CHECK(length(CAST(idempotency_key AS BLOB)) <= 256);
ALTER TABLE runs ADD COLUMN cancel_requested_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN result_output TEXT NOT NULL DEFAULT '' CHECK(length(CAST(result_output AS BLOB)) <= 65536);
ALTER TABLE runs ADD COLUMN result_output_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN result_truncated INTEGER NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX idx_runs_idempotency ON runs(session_id, idempotency_key) WHERE idempotency_key <> '';

-- Raw records never enter events.payload. References may outlive retention.
CREATE TABLE run_raw_records (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
 at_ms INTEGER NOT NULL,
 data BLOB NOT NULL CHECK(length(data) <= 65536)
);
CREATE INDEX idx_run_raw_at ON run_raw_records(at_ms, id);
CREATE INDEX idx_run_raw_run ON run_raw_records(run_id, id);

-- Explicit read-only V1 import deduplication; no second runtime database.
CREATE TABLE v1_imports (
 source_key TEXT NOT NULL,
 project_id TEXT NOT NULL REFERENCES projects(id),
 session_id TEXT NOT NULL REFERENCES sessions(id),
 imported_at INTEGER NOT NULL,
 PRIMARY KEY(source_key,project_id)
);

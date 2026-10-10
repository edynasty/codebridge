-- CodeBridge runtime store schema v5: website credential metadata and the
-- store install identity (Phase 1.6 detailed design §7, §11;
-- docs/v2/reviews/2026-10-06-browser-contract-detailed-design.md).
--
-- v5 is applied forward-only on top of v4; earlier DDL is never edited, so a
-- v4 store migrates by adding only what follows.
--
-- Rules encoded here:
--   * credentials are durable METADATA records of Keychain-backed website
--     secrets. Secret material (username/password) NEVER lives in SQLite:
--     the Keychain payload holds it under a daemon-scoped service name
--     carrying the store install id (design §7). The id is authority-free:
--     authorization lives in secret.read Policy grants whose selector names
--     the credential id, never in the row itself.
--   * SQLite and the Keychain are not transactional together, so the
--     lifecycle is staged: create stages, the Keychain write follows the
--     commit, and only then the row becomes ready. Update and delete stage
--     likewise. An interrupted stage is resolved by the daemon's restart
--     recovery fail-closed (staged -> deleted tombstone, updating ->
--     unavailable with the item purged, deleting -> deleted); an unknown
--     Keychain item is never silently adopted (design §11).
--   * revision is the optimistic-concurrency token: every update/delete
--     cites expected_revision, and the revision recorded by an admitted
--     secure_fill must still match at dispatch ("secret revision change
--     invalidates pending fill").
--   * store_meta carries the store install identity. The daemon scopes its
--     Keychain service name with it, so items of one store install are
--     never read or adopted by another.

CREATE TABLE IF NOT EXISTS credentials (
	id           TEXT PRIMARY KEY CHECK (id LIKE 'sec_%'),
	label        TEXT NOT NULL DEFAULT '',
	origin       TEXT NOT NULL CHECK (origin LIKE 'https://%'),
	keychain_ref TEXT NOT NULL DEFAULT '',
	revision     INTEGER NOT NULL DEFAULT 0,
	lifecycle    TEXT NOT NULL CHECK (lifecycle IN
		('staged', 'ready', 'updating', 'deleting', 'deleted', 'unavailable')),
	reason       TEXT NOT NULL DEFAULT '',
	created_ms   INTEGER NOT NULL DEFAULT 0,
	updated_ms   INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_credentials_lifecycle ON credentials(lifecycle);

-- Store-level metadata. install_id is generated once by the v5 migration
-- step (crypto/rand, 128 bits hex) and never changes afterwards.
CREATE TABLE IF NOT EXISTS store_meta (
	key        TEXT PRIMARY KEY,
	value      TEXT NOT NULL,
	updated_ms INTEGER NOT NULL DEFAULT 0
);

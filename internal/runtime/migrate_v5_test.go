package runtime

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"
)

// Build the frozen v1-v4 ledger without invoking the current migration runner.
func buildV4CredentialStore(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, apply := range []func(*sql.Tx) error{schemaV1, schemaV2, schemaV3, schemaV4} {
		if err := apply(tx); err != nil {
			t.Fatalf("apply v%d: %v", i+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version (version, applied_at) VALUES (?, ?)`, i+1, ms(testNow)); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		`INSERT INTO browser_profiles (id, kind, label, lifecycle, created_ms, updated_ms) VALUES ('bpr_v4', 'named', 'Existing profile', 'ready', 123, 456)`,
		`INSERT INTO browser_sessions (id, profile_id, state, owner, engine_epoch, created_ms, updated_ms) VALUES ('bws_v4', 'bpr_v4', 'closed', 'existing_owner', 7, 123, 456)`,
		`INSERT INTO grants (id, verb, selector, scope, channel, created_at) VALUES ('grt_v4', 'browser.browse', 'existing_selector', 'always', 'local_ui', 123)`,
	} {
		if _, err := tx.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func assertCredentialInstallID(t *testing.T, s *Store) string {
	t.Helper()
	id, err := s.StoreInstallID()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := hex.DecodeString(id)
	if err != nil || len(id) != 32 || len(decoded) != 16 {
		t.Fatalf("install_id = %q, decode error = %v; want 128-bit hex", id, err)
	}
	return id
}

func TestMigrateV5PreservesV4AndStableInstallID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	buildV4CredentialStore(t, path)
	s := openAt(t, path)
	var version int
	if err := s.db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&version); err != nil || version != SchemaVersion {
		t.Fatalf("version = %d, err = %v; want %d", version, err, SchemaVersion)
	}
	credentials, err := s.ListCredentials(false)
	if err != nil || len(credentials) != 0 {
		t.Fatalf("credentials table = %+v, err = %v", credentials, err)
	}
	id := assertCredentialInstallID(t, s)
	var label, lifecycle string
	var created, updated int64
	if err := s.db.QueryRow(`SELECT label, lifecycle, created_ms, updated_ms FROM browser_profiles WHERE id = 'bpr_v4'`).Scan(&label, &lifecycle, &created, &updated); err != nil || label != "Existing profile" || lifecycle != "ready" || created != 123 || updated != 456 {
		t.Fatalf("preserved profile = %q %q %d %d, err = %v", label, lifecycle, created, updated, err)
	}
	var profile, state, owner string
	var epoch int
	if err := s.db.QueryRow(`SELECT profile_id, state, owner, engine_epoch, created_ms, updated_ms FROM browser_sessions WHERE id = 'bws_v4'`).Scan(&profile, &state, &owner, &epoch, &created, &updated); err != nil || profile != "bpr_v4" || state != "closed" || owner != "existing_owner" || epoch != 7 || created != 123 || updated != 456 {
		t.Fatalf("preserved browser = %q %q %q %d %d %d, err = %v", profile, state, owner, epoch, created, updated, err)
	}
	var verb, selector, scope, channel string
	var revoked int64
	if err := s.db.QueryRow(`SELECT verb, selector, scope, channel, created_at, revoked_at FROM grants WHERE id = 'grt_v4'`).Scan(&verb, &selector, &scope, &channel, &created, &revoked); err != nil || verb != "browser.browse" || selector != "existing_selector" || scope != "always" || channel != "local_ui" || created != 123 || revoked != 0 {
		t.Fatalf("preserved grant = %q %q %q %q %d %d, err = %v", verb, selector, scope, channel, created, revoked, err)
	}
	for range 2 {
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = openAt(t, path)
		if got := assertCredentialInstallID(t, s); got != id {
			t.Fatalf("install_id changed on reopen: %q -> %q", id, got)
		}
	}
}

func TestFreshStoreCredentialInstallID(t *testing.T) {
	s := openTemp(t)
	var version int
	if err := s.db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&version); err != nil || version != SchemaVersion {
		t.Fatalf("version = %d, err = %v; want %d", version, err, SchemaVersion)
	}
	assertCredentialInstallID(t, s)
}

func TestMigrateV5RejectsNewerLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	s := openAt(t, path)
	if _, err := s.db.Exec(`INSERT INTO schema_version (version, applied_at) VALUES (?, 1)`, SchemaVersion+1); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if newer, err := Open(path); !errors.Is(err, ErrSchemaNewer) {
		if newer != nil {
			_ = newer.Close()
		}
		t.Fatalf("newer ledger error = %v, want ErrSchemaNewer", err)
	}
}

package runtime

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeShellGrantLifecyclePersistsAndAudits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 19, 1, 2, 3, 0, time.UTC)
	s.now = func() time.Time { return now }
	grant, err := s.CreateNativeShellGrant(NativeShellGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:owner", PrincipalLabel: "Owner tunnel"})
	if err != nil || grant.ID == "" || grant.CreatedAt != now {
		t.Fatalf("create: %+v %v", grant, err)
	}
	if _, err := s.CreateNativeShellGrant(NativeShellGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:owner"}); err == nil {
		t.Fatal("duplicate live principal shell grant")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	live, err := s.LiveNativeShellGrant(CallerRemoteAI, "tunnel:owner")
	if err != nil || live == nil || live.ID != grant.ID {
		t.Fatalf("restart live: %+v %v", live, err)
	}
	now = now.Add(time.Hour)
	s.now = func() time.Time { return now }
	revoked, err := s.RevokeNativeShellGrant(grant.ID, "signed_owner_app")
	if err != nil || revoked.RevokedAt != now {
		t.Fatalf("revoke: %+v %v", revoked, err)
	}
	live, err = s.LiveNativeShellGrant(CallerRemoteAI, "tunnel:owner")
	if err != nil || live != nil {
		t.Fatalf("revoked remained live: %+v %v", live, err)
	}
	events, err := s.EventsForStream(StreamSystem, 0, 100)
	if err != nil || len(events) < 2 || events[len(events)-2].Kind != "native_shell.grant.created" || events[len(events)-1].Kind != "native_shell.grant.revoked" {
		t.Fatalf("audit: %+v %v", events, err)
	}
}

func TestNativeShellGrantValidationAndAuditRollback(t *testing.T) {
	s := openTemp(t)
	for _, grant := range []NativeShellGrant{
		{CallerClass: CallerRemoteAI, PrincipalID: ""},
		{CallerClass: CallerLocalUI, PrincipalID: "local"},
	} {
		if _, err := s.CreateNativeShellGrant(grant); err == nil {
			t.Fatalf("invalid grant accepted: %+v", grant)
		}
	}
	trigger := `CREATE TRIGGER fail_native_shell_grant_audit BEFORE INSERT ON events
		WHEN NEW.kind LIKE 'native_shell.grant.%' BEGIN SELECT RAISE(ABORT, 'injected audit failure'); END`
	if _, err := s.db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	spec := NativeShellGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:rollback", PrincipalLabel: "Owner"}
	if _, err := s.CreateNativeShellGrant(spec); err == nil {
		t.Fatal("grant committed without audit")
	}
	if got := rawCount(t, s.Path(), `SELECT COUNT(*) FROM native_shell_grants`); got != 0 {
		t.Fatalf("grant survived audit rollback: %d", got)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_native_shell_grant_audit`); err != nil {
		t.Fatal(err)
	}
	grant, err := s.CreateNativeShellGrant(spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevokeNativeShellGrant(grant.ID, "signed_owner_app"); err == nil {
		t.Fatal("revocation committed without audit")
	}
	live, err := s.LiveNativeShellGrant(CallerRemoteAI, "tunnel:rollback")
	if err != nil || live == nil {
		t.Fatalf("failed revocation removed authority: %+v %v", live, err)
	}
	if _, err := s.RevokeNativeShellGrant("nsg_missing", "signed_owner_app"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing revoke: %v", err)
	}
}

func TestFreshStoreAddsNoImplicitShellAuthority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	s := openAt(t, path)
	defer s.Close()
	root := t.TempDir()
	if _, err := s.CreateNativeFileGrant(NativeFileGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:files", Roots: []string{root}, Actions: []string{"read"}}); err != nil {
		t.Fatal(err)
	}
	if got := rawCount(t, path, `SELECT COUNT(*) FROM native_shell_grants`); got != 0 {
		t.Fatalf("file authority promoted to shell: %d", got)
	}
	if version := rawCount(t, path, `SELECT MAX(version) FROM schema_version`); version != SchemaVersion {
		t.Fatalf("schema version: %d", version)
	}
}

func TestV7ToCurrentMigrationBacksUpAndAddsNoAuthority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`CREATE TABLE schema_version(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations[:7] {
		if err := migration.apply(tx); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version VALUES (?, 1)`, migration.version); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openAt(t, path)
	defer s.Close()
	if version := rawCount(t, path, `SELECT MAX(version) FROM schema_version`); version != SchemaVersion {
		t.Fatalf("schema version: %d", version)
	}
	if count := rawCount(t, path, `SELECT COUNT(*) FROM native_shell_grants`); count != 0 {
		t.Fatalf("implicit shell grants: %d", count)
	}
	if backups := backupsOf(path); len(backups) != 1 {
		t.Fatalf("v7 backup count: %v", backups)
	}
}

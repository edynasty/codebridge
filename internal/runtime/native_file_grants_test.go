package runtime

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeFileGrantLifecyclePersistsAndAudits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 18, 1, 2, 3, 0, time.UTC)
	s.now = func() time.Time { return now }
	root := t.TempDir()
	g, err := s.CreateNativeFileGrant(NativeFileGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:owner", PrincipalLabel: "Owner tunnel", Roots: []string{root}, Actions: []string{"write", "read"}})
	if err != nil || g.ID == "" || g.Broad || len(g.Actions) != 2 || g.Actions[0] != "read" {
		t.Fatalf("create: %+v %v", g, err)
	}
	if _, err := s.CreateNativeFileGrant(NativeFileGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:owner", Roots: []string{root}, Actions: []string{"read"}}); err == nil {
		t.Fatal("duplicate live principal grant")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	live, err := s.LiveNativeFileGrant(CallerRemoteAI, "tunnel:owner")
	if err != nil || live == nil || live.ID != g.ID {
		t.Fatalf("restart live: %+v %v", live, err)
	}
	now = now.Add(time.Hour)
	s.now = func() time.Time { return now }
	revoked, err := s.RevokeNativeFileGrant(g.ID, "signed_owner_app")
	if err != nil || revoked.RevokedAt.IsZero() {
		t.Fatalf("revoke: %+v %v", revoked, err)
	}
	live, err = s.LiveNativeFileGrant(CallerRemoteAI, "tunnel:owner")
	if err != nil || live != nil {
		t.Fatalf("revoked remained live: %+v %v", live, err)
	}
	events, err := s.EventsForStream(StreamSystem, 0, 100)
	if err != nil || len(events) < 2 || events[len(events)-2].Kind != "native_file.grant.created" || events[len(events)-1].Kind != "native_file.grant.revoked" {
		t.Fatalf("audit: %+v %v", events, err)
	}
}

func TestNativeFileGrantRollbackAndValidation(t *testing.T) {
	s := openTemp(t)
	root := t.TempDir()
	for _, g := range []NativeFileGrant{
		{CallerClass: CallerRemoteAI, PrincipalID: "", Roots: []string{root}, Actions: []string{"read"}},
		{CallerClass: CallerRemoteAI, PrincipalID: "p", Roots: []string{"relative"}, Actions: []string{"read"}},
		{CallerClass: CallerRemoteAI, PrincipalID: "p", Roots: []string{root}, Actions: []string{"execute"}},
	} {
		if _, err := s.CreateNativeFileGrant(g); err == nil {
			t.Fatalf("invalid grant accepted: %+v", g)
		}
	}
	if _, err := s.RevokeNativeFileGrant("nfg_missing", "signed_owner_app"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing revoke: %v", err)
	}
	if got := rawCount(t, s.Path(), `SELECT COUNT(*) FROM native_file_grants`); got != 0 {
		t.Fatalf("failed mutations committed: %d", got)
	}
}

func TestNativeFileGrantAuditFailureRollsBackAuthorityChange(t *testing.T) {
	s := openTemp(t)
	root := t.TempDir()
	trigger := `CREATE TRIGGER fail_native_file_grant_audit BEFORE INSERT ON events
		WHEN NEW.kind LIKE 'native_file.grant.%' BEGIN SELECT RAISE(ABORT, 'injected audit failure'); END`
	if _, err := s.db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	spec := NativeFileGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:rollback", Roots: []string{root}, Actions: []string{"read"}}
	if _, err := s.CreateNativeFileGrant(spec); err == nil {
		t.Fatal("grant committed without its audit event")
	}
	if got := rawCount(t, s.Path(), `SELECT COUNT(*) FROM native_file_grants`); got != 0 {
		t.Fatalf("grant survived audit rollback: %d", got)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_native_file_grant_audit`); err != nil {
		t.Fatal(err)
	}
	grant, err := s.CreateNativeFileGrant(spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevokeNativeFileGrant(grant.ID, "signed_owner_app"); err == nil {
		t.Fatal("revocation committed without its audit event")
	}
	live, err := s.LiveNativeFileGrant(CallerRemoteAI, "tunnel:rollback")
	if err != nil || live == nil || live.ID != grant.ID {
		t.Fatalf("failed revocation removed authority: %+v %v", live, err)
	}
}

package runtime

import (
	"errors"
	"path/filepath"
	"testing"
)

func fullDevelopmentFixture() (NativeFileGrant, NativeShellGrant) {
	files := NativeFileGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:owner", PrincipalLabel: "Owner endpoint", Roots: []string{filepath.VolumeName("/") + "/"}, Actions: []string{"read", "list", "write", "edit"}}
	shell := NativeShellGrant{CallerClass: CallerRemoteAI, PrincipalID: "tunnel:owner", PrincipalLabel: "Owner endpoint"}
	return files, shell
}

func TestNativeDevelopmentGrantsAtomicCreateReplaceRevoke(t *testing.T) {
	s := openAt(t, filepath.Join(t.TempDir(), "runtime.db"))
	defer s.Close()
	files, shell := fullDevelopmentFixture()
	pair, err := s.ReplaceNativeDevelopmentGrants(files, shell)
	if err != nil || pair.Files.ID == "" || pair.Shell.ID == "" || pair.Files.CreatedAt != pair.Shell.CreatedAt {
		t.Fatalf("create pair: %+v, %v", pair, err)
	}
	if got, _ := s.LiveNativeFileGrant(CallerRemoteAI, files.PrincipalID); got == nil || got.ID != pair.Files.ID || !got.Broad {
		t.Fatalf("live files: %+v", got)
	}
	if got, _ := s.LiveNativeShellGrant(CallerRemoteAI, shell.PrincipalID); got == nil || got.ID != pair.Shell.ID {
		t.Fatalf("live shell: %+v", got)
	}

	replaced, err := s.ReplaceNativeDevelopmentGrants(files, shell)
	if err != nil || replaced.Files.ID == pair.Files.ID || replaced.Shell.ID == pair.Shell.ID {
		t.Fatalf("replace pair: %+v, %v", replaced, err)
	}
	var oldFilesRevoked, oldShellRevoked int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM native_file_grants WHERE id=? AND revoked_ms>0 AND revoke_reason='replaced_by_full_development_access'`, pair.Files.ID).Scan(&oldFilesRevoked); err != nil || oldFilesRevoked != 1 {
		t.Fatalf("old files not revoked: %d, %v", oldFilesRevoked, err)
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM native_shell_grants WHERE id=? AND revoked_ms>0 AND revoke_reason='replaced_by_full_development_access'`, pair.Shell.ID).Scan(&oldShellRevoked); err != nil || oldShellRevoked != 1 {
		t.Fatalf("old shell not revoked: %d, %v", oldShellRevoked, err)
	}

	revoked, err := s.RevokeNativeDevelopmentGrants(CallerRemoteAI, files.PrincipalID, "signed_owner_app")
	if err != nil || revoked.Files.ID != replaced.Files.ID || revoked.Shell.ID != replaced.Shell.ID || revoked.Files.RevokedAt.IsZero() || revoked.Shell.RevokedAt.IsZero() {
		t.Fatalf("revoke pair: %+v, %v", revoked, err)
	}
	if got, _ := s.LiveNativeFileGrant(CallerRemoteAI, files.PrincipalID); got != nil {
		t.Fatalf("files survived revoke: %+v", got)
	}
	if got, _ := s.LiveNativeShellGrant(CallerRemoteAI, files.PrincipalID); got != nil {
		t.Fatalf("shell survived revoke: %+v", got)
	}
}

func TestNativeDevelopmentGrantInsertFailureRollsBackBothHalves(t *testing.T) {
	s := openAt(t, filepath.Join(t.TempDir(), "runtime.db"))
	defer s.Close()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_combined_shell BEFORE INSERT ON native_shell_grants BEGIN SELECT RAISE(ABORT, 'injected shell failure'); END`); err != nil {
		t.Fatal(err)
	}
	files, shell := fullDevelopmentFixture()
	if _, err := s.ReplaceNativeDevelopmentGrants(files, shell); err == nil {
		t.Fatal("injected shell failure accepted")
	}
	for _, query := range []string{
		`SELECT COUNT(*) FROM native_file_grants`,
		`SELECT COUNT(*) FROM native_shell_grants`,
		`SELECT COUNT(*) FROM events WHERE kind IN ('native_file.grant.created','native_shell.grant.created')`,
	} {
		var count int
		if err := s.db.QueryRow(query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial combined grant for %q: %d, %v", query, count, err)
		}
	}
}

func TestNativeDevelopmentGrantFailedReplacementPreservesExistingPair(t *testing.T) {
	s := openAt(t, filepath.Join(t.TempDir(), "runtime.db"))
	defer s.Close()
	files, shell := fullDevelopmentFixture()
	original, err := s.ReplaceNativeDevelopmentGrants(files, shell)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_replacement_shell BEFORE INSERT ON native_shell_grants BEGIN SELECT RAISE(ABORT, 'injected shell failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReplaceNativeDevelopmentGrants(files, shell); err == nil {
		t.Fatal("failed replacement accepted")
	}
	liveFiles, fileErr := s.LiveNativeFileGrant(CallerRemoteAI, files.PrincipalID)
	liveShell, shellErr := s.LiveNativeShellGrant(CallerRemoteAI, shell.PrincipalID)
	if fileErr != nil || shellErr != nil || liveFiles == nil || liveShell == nil || liveFiles.ID != original.Files.ID || liveShell.ID != original.Shell.ID {
		t.Fatalf("original authority changed: files=%+v shell=%+v errors=%v/%v", liveFiles, liveShell, fileErr, shellErr)
	}
}

func TestNativeDevelopmentRevokeRepairsPartialState(t *testing.T) {
	s := openAt(t, filepath.Join(t.TempDir(), "runtime.db"))
	defer s.Close()
	files, _ := fullDevelopmentFixture()
	created, err := s.CreateNativeFileGrant(files)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := s.RevokeNativeDevelopmentGrants(CallerRemoteAI, files.PrincipalID, "signed_owner_app")
	if err != nil || pair.Files.ID != created.ID || pair.Shell.ID != "" {
		t.Fatalf("partial revoke: %+v, %v", pair, err)
	}
	if _, err := s.RevokeNativeDevelopmentGrants(CallerRemoteAI, files.PrincipalID, "signed_owner_app"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty revoke: %v", err)
	}
}

func TestNativeDevelopmentGrantsPersistAcrossStoreRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	files, shell := fullDevelopmentFixture()
	first := openAt(t, path)
	created, err := first.ReplaceNativeDevelopmentGrants(files, shell)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := openAt(t, path)
	liveFiles, fileErr := second.LiveNativeFileGrant(CallerRemoteAI, files.PrincipalID)
	liveShell, shellErr := second.LiveNativeShellGrant(CallerRemoteAI, shell.PrincipalID)
	if fileErr != nil || shellErr != nil || liveFiles == nil || liveShell == nil || liveFiles.ID != created.Files.ID || liveShell.ID != created.Shell.ID {
		t.Fatalf("persisted pair missing after restart: files=%+v shell=%+v errors=%v/%v", liveFiles, liveShell, fileErr, shellErr)
	}
	if _, err := second.RevokeNativeDevelopmentGrants(CallerRemoteAI, files.PrincipalID, "signed_owner_app"); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	third := openAt(t, path)
	defer third.Close()
	if got, _ := third.LiveNativeFileGrant(CallerRemoteAI, files.PrincipalID); got != nil {
		t.Fatalf("files revived after revoke and restart: %+v", got)
	}
	if got, _ := third.LiveNativeShellGrant(CallerRemoteAI, files.PrincipalID); got != nil {
		t.Fatalf("shell revived after revoke and restart: %+v", got)
	}
}

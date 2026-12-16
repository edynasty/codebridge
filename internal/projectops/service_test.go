package projectops

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

func testService(t *testing.T, writable bool, patterns ...string) (*Service, string, Scope) {
	t.Helper()
	root := t.TempDir()
	store, err := runtime.Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now().UTC()
	project := runtime.Project{ID: "prj_files", Name: "files", Roots: []runtime.ProjectRoot{{Path: root, Writable: writable}}, SensitivePaths: patterns, CreatedAt: now, UpdatedAt: now}
	scope := Scope{SessionID: "ses_files", RunID: "run_files"}
	if err := store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(project); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: scope.SessionID, ProjectID: project.ID, CallerClass: runtime.CallerLocalUI, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: scope.RunID, SessionID: scope.SessionID, ProjectID: project.ID, Kind: runtime.RunAgent, Status: runtime.RunRunning, CreatedAt: now, StartedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	service, err := New(project, root, filepath.Join(t.TempDir(), "artifacts"), store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	return service, root, scope
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	target := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
func content(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestProjectTraversalSymlinksAndSensitivePaths(t *testing.T) {
	s, root, scope := testService(t, true, "private/**", "config/*.json")
	outside := t.TempDir()
	put(t, outside, "data.txt", "outside")
	put(t, root, ".env", "secret")
	put(t, root, "private/token", "secret")
	put(t, root, "config/auth.json", "secret")
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".env", filepath.Join(root, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../data.txt", "a/../../data.txt", "a/../.env", "escape/data.txt", "escape/new/data.txt", "alias.txt", ".env", "private/token", "config/auth.json", ".git/config", "id_ed25519"} {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Read(name, 0, 100); err == nil {
				t.Fatal("read admitted forbidden path")
			}
			if _, err := s.Write(name, "new", "", scope); err == nil {
				t.Fatal("write admitted forbidden path")
			}
			if _, err := s.ApplyPatch([]FileEdit{{Path: name, NewText: "new"}}, false, scope); err == nil {
				t.Fatal("patch admitted forbidden path")
			}
		})
	}
	if got := content(t, outside, "data.txt"); got != "outside" {
		t.Fatalf("escaped write: %q", got)
	}
	if got := content(t, root, ".env"); got != "secret" {
		t.Fatalf("sensitive alias modified: %q", got)
	}
	if _, err := s.Write("new/deep/file.txt", "safe", "", scope); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(".env.example", "EXAMPLE=", "", scope); err != nil {
		t.Fatalf("safe V1 env example rejected: %v", err)
	}
}

func TestReadBoundsAndUTF8Pagination(t *testing.T) {
	s, root, _ := testService(t, true)
	put(t, root, "text", "a中文z")
	first, err := s.Read("text", 0, 4)
	if err != nil || first.Content != "a中" || first.NextOffset != 4 || first.EOF {
		t.Fatalf("first page %+v %v", first, err)
	}
	second, err := s.Read("text", first.NextOffset, 4)
	if err != nil || second.Content != "文z" || !second.EOF || first.Digest != second.Digest {
		t.Fatalf("second page %+v %v", second, err)
	}
	for _, bounds := range [][2]int64{{-1, 1}, {0, 0}, {0, MaxReadBytes + 1}, {2, 4}, {0, 1 << 30}} {
		if _, err := s.Read("text", bounds[0], int(bounds[1])); err == nil {
			t.Fatalf("invalid bounds accepted: %v", bounds)
		}
	}
	put(t, root, "large", strings.Repeat("x", MaxFileBytes+1))
	if _, err := s.Read("large", 0, 10); err == nil {
		t.Fatal("oversize file admitted")
	}
	put(t, root, "binary", "\x00secret")
	if _, err := s.Read("binary", 0, 10); err == nil {
		t.Fatal("binary output admitted")
	}
}

func TestPatchRollbackConflictAndDurableArtifact(t *testing.T) {
	s, root, scope := testService(t, true)
	put(t, root, "a.txt", "before")
	put(t, root, "b.txt", "remove")
	if err := os.Chmod(filepath.Join(root, "a.txt"), 0750); err != nil {
		t.Fatal(err)
	}
	edits := []FileEdit{{Path: "a.txt", OldText: "before", NewText: "after"}, {Path: "b.txt", OldText: "remove"}, {Path: "new.txt", NewText: "created"}}
	preview, err := s.ApplyPatch(edits, true, scope)
	if err != nil || !preview.Preview || preview.Artifact != nil || content(t, root, "a.txt") != "before" {
		t.Fatalf("preview changed workspace: %+v %v", preview, err)
	}
	applied, err := s.ApplyPatch(edits, false, scope)
	if err != nil || !applied.Applied || applied.Artifact == nil {
		t.Fatalf("apply: %+v %v", applied, err)
	}
	a, err := s.store.GetArtifact(applied.Artifact.ID)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(a.Reference)
	if err != nil {
		t.Fatal(err)
	}
	if a.Digest != digest(payload) || a.SizeBytes != int64(len(payload)) || a.Sensitivity == "" || a.Retention == "" {
		t.Fatalf("invalid metadata: %+v", a)
	}
	stat, err := os.Stat(a.Reference)
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" && stat.Mode().Perm() != 0600 {
		t.Fatalf("artifact mode %o", stat.Mode().Perm())
	}
	stat, err = os.Stat(filepath.Dir(a.Reference))
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" && stat.Mode().Perm() != 0700 {
		t.Fatalf("artifact directory mode %o", stat.Mode().Perm())
	}
	events, err := s.store.EventsForStream(runtime.StreamRun(scope.RunID), 0, 100)
	if err != nil || len(events) != 1 || events[0].Kind != "artifact.created" || strings.Contains(events[0].Payload, "before") || strings.Contains(events[0].Payload, s.rootPath) {
		t.Fatalf("artifact event %+v %v", events, err)
	}
	paths, err := s.PatchPaths(a.ID)
	if err != nil || len(paths) != 3 {
		t.Fatalf("authorization paths %v %v", paths, err)
	}
	put(t, root, "new.txt", "user changed")
	if _, err := s.RollbackPatch(a.ID, scope); !errors.Is(err, ErrConflict) {
		t.Fatalf("rollback conflict: %v", err)
	}
	if content(t, root, "a.txt") != "after" || content(t, root, "new.txt") != "user changed" {
		t.Fatal("conflicting rollback partially changed files")
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("conflicting rollback restored deleted file")
	}
	put(t, root, "new.txt", "created")
	rolled, err := s.RollbackPatch(a.ID, scope)
	if err != nil || !rolled.Applied {
		t.Fatalf("rollback: %+v %v", rolled, err)
	}
	if content(t, root, "a.txt") != "before" || content(t, root, "b.txt") != "remove" {
		t.Fatal("rollback failed to restore contents")
	}
	stat, err = os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS != "windows" && stat.Mode().Perm() != 0750 {
		t.Fatal("rollback lost file mode")
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rollback failed to remove created file")
	}
	if err := os.WriteFile(a.Reference, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PatchPaths(a.ID); err == nil {
		t.Fatal("corrupt artifact accepted")
	}
}

func TestWriteConflictAndRootWritable(t *testing.T) {
	s, root, scope := testService(t, true)
	created, err := s.Write("empty", "", "", scope)
	if err != nil || !created.Applied {
		t.Fatalf("empty create %+v %v", created, err)
	}
	if _, err := s.Write("empty", "replacement", "", scope); !errors.Is(err, ErrConflict) {
		t.Fatalf("create overwrote existing empty file: %v", err)
	}
	if _, err := s.Write("empty", "replacement", digest(nil), scope); err != nil {
		t.Fatal(err)
	}
	put(t, root, "empty", "user edit")
	if _, err := s.Write("empty", "overwrite", digest([]byte("replacement")), scope); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale digest admitted: %v", err)
	}
	readonly, _, readScope := testService(t, false)
	if _, err := readonly.Write("new", "data", "", readScope); err == nil {
		t.Fatal("read-only root admitted write")
	}
	if _, err := s.Write("other", "data", "", Scope{SessionID: "ses_other", RunID: scope.RunID}); err == nil {
		t.Fatal("cross-session producer admitted")
	}
}

func gitTest(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return out
}

func TestCheckpointPreservesUserIndexBranchAndExcludesSecrets(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	s, root, scope := testService(t, true, "private/**")
	gitTest(t, root, "init")
	gitTest(t, root, "config", "user.name", "Test")
	gitTest(t, root, "config", "user.email", "test@localhost")
	put(t, root, "chosen.txt", "base")
	put(t, root, "unrelated.txt", "base-unrelated")
	put(t, root, ".env", "committed secret")
	put(t, root, "private/token", "private committed")
	gitTest(t, root, "add", ".")
	gitTest(t, root, "commit", "-m", "base")
	originalHead := gitTest(t, root, "rev-parse", "HEAD")
	originalBranch := gitTest(t, root, "symbolic-ref", "HEAD")
	put(t, root, "chosen.txt", "staged")
	gitTest(t, root, "add", "chosen.txt")
	put(t, root, "chosen.txt", "WIP chosen")
	put(t, root, "unrelated.txt", "user dirty unrelated")
	put(t, root, "safe-untracked.txt", "allowlisted")
	put(t, root, "other-untracked.txt", "not selected")
	put(t, root, ".env.local", "untracked secret")
	put(t, root, "private/extra", "private dirty")
	indexPath := filepath.Join(root, ".git", "index")
	originalIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := s.Checkpoint(context.Background(), CheckpointSpec{Paths: []string{"chosen.txt"}, Untracked: []string{"safe-untracked.txt"}, Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	afterIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(originalIndex, afterIndex) {
		t.Fatal("checkpoint modified user's index")
	}
	if !bytes.Equal(originalHead, gitTest(t, root, "rev-parse", "HEAD")) || !bytes.Equal(originalBranch, gitTest(t, root, "symbolic-ref", "HEAD")) {
		t.Fatal("checkpoint changed user branch/HEAD")
	}
	if content(t, root, "chosen.txt") != "WIP chosen" || content(t, root, "unrelated.txt") != "user dirty unrelated" {
		t.Fatal("checkpoint changed worktree")
	}
	if string(gitTest(t, root, "show", checkpoint.Ref+":chosen.txt")) != "WIP chosen" {
		t.Fatal("checkpoint missed selected WIP")
	}
	if string(gitTest(t, root, "show", checkpoint.Ref+":unrelated.txt")) != "base-unrelated" {
		t.Fatal("checkpoint included unrelated dirty file")
	}
	if string(gitTest(t, root, "show", checkpoint.Ref+":safe-untracked.txt")) != "allowlisted" {
		t.Fatal("checkpoint missed allowlisted untracked")
	}
	names := string(gitTest(t, root, "ls-tree", "-r", "--name-only", checkpoint.Ref))
	for _, forbidden := range []string{".env", "private/token", "private/extra", "other-untracked.txt"} {
		if strings.Contains(names, forbidden) {
			t.Fatalf("checkpoint retained forbidden %q: %s", forbidden, names)
		}
	}
	for _, forbidden := range []string{"../outside", ".env.local", "private/extra"} {
		if _, err := s.Checkpoint(context.Background(), CheckpointSpec{Untracked: []string{forbidden}, Scope: scope}); err == nil {
			t.Fatalf("checkpoint admitted %q", forbidden)
		}
	}
	if err := os.Symlink(".env", filepath.Join(root, "secret-alias")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Checkpoint(context.Background(), CheckpointSpec{Untracked: []string{"secret-alias"}, Scope: scope}); err == nil {
		t.Fatal("checkpoint admitted sensitive symlink")
	}
	afterIndex, err = os.ReadFile(indexPath)
	if err != nil || !bytes.Equal(originalIndex, afterIndex) {
		t.Fatal("failed checkpoint modified user's index")
	}
}

func TestPatchInvalidLaterEditDoesNotApplyEarlierEdit(t *testing.T) {
	s, root, scope := testService(t, true)
	put(t, root, "first", "original")
	put(t, root, "second", "ambiguous ambiguous")
	_, err := s.ApplyPatch([]FileEdit{{Path: "first", OldText: "original", NewText: "changed"}, {Path: "second", OldText: "ambiguous", NewText: "replacement"}}, false, scope)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("ambiguous edit accepted: %v", err)
	}
	if content(t, root, "first") != "original" || content(t, root, "second") != "ambiguous ambiguous" {
		t.Fatal("failed planning applied partial patch")
	}
	events, err := s.store.EventsForStream(runtime.StreamRun(scope.RunID), 0, 100)
	if err != nil || len(events) != 0 {
		t.Fatalf("invalid plan created artifacts: %+v %v", events, err)
	}
}

func TestCheckpointDoesNotRunFiltersHooksOrUseInheritedIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	s, root, scope := testService(t, true)
	gitTest(t, root, "init")
	gitTest(t, root, "config", "user.name", "Test")
	gitTest(t, root, "config", "user.email", "test@localhost")
	put(t, root, "selected.txt", "base")
	gitTest(t, root, "add", ".")
	gitTest(t, root, "commit", "-m", "base")
	put(t, root, ".gitattributes", "selected.txt filter=replace\n")
	gitTest(t, root, "config", "filter.replace.clean", "printf FILTERED")
	hook := filepath.Join(root, ".git", "hooks", "reference-transaction")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nprintf hook-ran > \""+filepath.Join(root, "hook-result")+"\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, root, "selected.txt", "literal WIP")
	inherited := filepath.Join(t.TempDir(), "unrelated-index")
	if err := os.WriteFile(inherited, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	previous := os.Getenv("GIT_INDEX_FILE")
	t.Setenv("GIT_INDEX_FILE", inherited)
	checkpoint, err := s.Checkpoint(context.Background(), CheckpointSpec{Paths: []string{"selected.txt"}, Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_INDEX_FILE", previous)
	if string(gitTest(t, root, "show", checkpoint.Ref+":selected.txt")) != "literal WIP" {
		t.Fatal("checkpoint applied user clean filter")
	}
	if _, err := os.Stat(filepath.Join(root, "hook-result")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("checkpoint executed repository hook")
	}
	bytes, err := os.ReadFile(inherited)
	if err != nil || string(bytes) != "untouched" {
		t.Fatal("checkpoint modified inherited index")
	}
}

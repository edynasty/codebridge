package projectops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/edynasty/codebridge/internal/runtime"
)

func TestHardLinkAliasesCannotReadOrRetainSensitiveBytes(t *testing.T) {
	for _, source := range []string{"sensitive", "outside"} {
		t.Run(source, func(t *testing.T) {
			s, root, scope := testService(t, true)
			sourceRoot, sourceName := root, ".env"
			if source == "outside" {
				sourceRoot, sourceName = t.TempDir(), "private.txt"
			}
			put(t, sourceRoot, sourceName, "unregistered-secret")
			if err := os.Link(filepath.Join(sourceRoot, sourceName), filepath.Join(root, "allowed.txt")); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Read("allowed.txt", 0, 64); err == nil {
				t.Error("pathname grant exposed hard-linked secret through Read")
			}
			if _, err := s.ReadText("allowed.txt"); err == nil {
				t.Error("pathname grant exposed hard-linked secret through ReadText")
			}
			if _, err := s.Write("allowed.txt", "replacement", digest([]byte("unregistered-secret")), scope); err == nil {
				t.Error("write retained hard-linked secret in rollback artifact")
			}
			if _, err := s.ApplyPatch([]FileEdit{{Path: "allowed.txt", OldText: "unregistered-secret", NewText: "replacement"}}, false, scope); err == nil {
				t.Error("patch retained hard-linked secret in rollback artifact")
			}
			if got := content(t, sourceRoot, sourceName); got != "unregistered-secret" {
				t.Fatalf("source changed: %q", got)
			}
			events, err := s.store.EventsForStream(runtime.StreamRun(scope.RunID), 0, 100)
			if err != nil || len(events) != 0 {
				t.Fatalf("forbidden alias created artifacts: %+v %v", events, err)
			}
		})
	}
}

func TestCheckpointRejectsHardLinkedSensitiveAlias(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	s, root, scope := testService(t, true)
	gitTest(t, root, "init")
	gitTest(t, root, "config", "user.name", "Test")
	gitTest(t, root, "config", "user.email", "test@localhost")
	put(t, root, "base.txt", "base")
	gitTest(t, root, "add", "base.txt")
	gitTest(t, root, "commit", "-m", "base")
	put(t, root, ".env", "unregistered-secret")
	if err := os.Link(filepath.Join(root, ".env"), filepath.Join(root, "allowed.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Checkpoint(context.Background(), CheckpointSpec{Untracked: []string{"allowed.txt"}, Scope: scope}); err == nil {
		t.Fatal("checkpoint retained hard-linked sensitive bytes")
	}
}

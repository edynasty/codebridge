package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/projectops"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestProjectPreflightRejectsForeignRunGrantBeforeSpendingOnce(t *testing.T) {
	d, store, root, in := projectDaemonFixture(t)
	in.Edits = []projectops.FileEdit{{Path: "first", NewText: "one"}, {Path: "second", NewText: "two"}}
	projectTestGrant(t, store, "first-once", "filesystem.write", projectSelector(in.ProjectID, "first"), in.SessionID, "", runtime.ScopeOnce)
	bound := runtime.Grant{ID: "second-bound", Verb: runtime.Verb("filesystem.write"), Selector: projectSelector(in.ProjectID, "second"), Scope: runtime.ScopeOnce, SessionID: in.SessionID, ProjectID: in.ProjectID, RunID: "run_foreign", Channel: runtime.ApprovalLocalUI, CreatedAt: time.Now()}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutRun(runtime.Run{ID: "run_foreign", SessionID: in.SessionID, ProjectID: in.ProjectID, Kind: runtime.RunAgent, Status: runtime.RunCompleted, CreatedAt: time.Now()}); err != nil {
			return err
		}
		return tx.PutGrant(bound)
	}); err != nil {
		t.Fatal(err)
	}
	_, out, err := d.projectTool(context.Background(), CallerLocalMCP, "apply_patch", in)
	if err != nil || out.Error == nil || out.Error.Category != "approval_required" {
		t.Fatalf("foreign Run authority reached consumption: %+v %v", out, err)
	}
	for _, id := range []string{"first-once", "second-bound"} {
		g, err := store.store.GetGrant(id)
		if err != nil || !g.RevokedAt.IsZero() {
			t.Fatalf("preflight spent %s: %v", id, err)
		}
	}
	for _, name := range []string{"first", "second"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatal("unauthorized patch mutated Project")
		}
	}
	bound.RunID = in.RunID
	if err := store.store.Update(func(tx *runtime.Tx) error { return tx.PutGrant(bound) }); err != nil {
		t.Fatal(err)
	}
	_, out, err = d.projectTool(context.Background(), CallerLocalMCP, "apply_patch", in)
	if err != nil || out.Patch == nil || !out.Patch.Applied {
		t.Fatalf("matching Run grant refused: %+v %v", out, err)
	}
	for name, want := range map[string]string{"first": "one", "second": "two"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(data) != want {
			t.Fatalf("authorized patch outcome %s: %q %v", name, data, err)
		}
	}
}

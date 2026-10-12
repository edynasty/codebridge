package runtime

import (
	"context"
	"database/sql"
	"testing"
)

func TestV1ImportReplayIsScopedToSelectedWorkspace(t *testing.T) {
	store := openTemp(t)
	a, b := t.TempDir(), t.TempDir()
	if err := store.Update(func(tx *Tx) error {
		return tx.PutProject(Project{ID: "prj_import", Roots: []ProjectRoot{{Path: a}, {Path: b}}, CreatedAt: testNow, UpdatedAt: testNow})
	}); err != nil {
		t.Fatal(err)
	}
	source := v1ImportFixture(t, a, "completed")
	db, err := sql.Open("sqlite", source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE agent_runs SET workspace=? WHERE id='run_unrelated'", b)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	spec := ImportV1Spec{Source: source, ProjectID: "prj_import", Workspace: a, CallerClass: CallerLocalUI}
	first, err := store.ImportV1(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	spec.Workspace = b
	second, err := store.ImportV1(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if second.AlreadyImported || second.Runs != 1 || first.SessionID == second.SessionID {
		t.Fatalf("second Project root was mistaken for replay: %+v", second)
	}
	run, err := store.GetRun("run_unrelated")
	if err != nil {
		t.Fatal(err)
	}
	if run.SessionID != second.SessionID {
		t.Fatal("second root imported into the first root's Session")
	}
	for _, workspace := range []string{a, b} {
		spec.Workspace = workspace
		replay, err := store.ImportV1(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if !replay.AlreadyImported {
			t.Fatal("exact selected-root replay duplicated import")
		}
	}
}

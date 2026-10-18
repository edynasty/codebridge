package runtime

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestV8ProjectLifecycleMigrationPreservesRegistry(t *testing.T) {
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
	for _, migration := range migrations[:8] {
		if err := migration.apply(tx); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version VALUES (?, 1)`, migration.version); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO projects(id,name,created_at,updated_at) VALUES('prj_existing','Existing',1,1)`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store := openAt(t, path)
	defer store.Close()
	project, err := store.GetProject("prj_existing")
	if err != nil || project.Status != ProjectActive {
		t.Fatalf("migrated project: %+v %v", project, err)
	}
	if backups := backupsOf(path); len(backups) != 1 {
		t.Fatalf("v8 backup count: %v", backups)
	}
}

func TestProjectArchivePreservesHistoryAndClosesIdleSessions(t *testing.T) {
	store := openTemp(t)
	defer store.Close()
	ctx := context.Background()
	if err := store.Update(func(tx *Tx) error {
		if err := tx.PutProject(Project{ID: "prj_manage", Name: "Manage", Status: ProjectActive, Roots: []ProjectRoot{{Path: t.TempDir(), Writable: true}}, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		return tx.PutSession(Session{ID: "ses_manage", ProjectID: "prj_manage", Title: "Work", CallerClass: CallerRemoteAI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow})
	}); err != nil {
		t.Fatal(err)
	}
	archived, err := store.ArchiveProject(ctx, "prj_manage")
	if err != nil || archived.Status != ProjectArchived {
		t.Fatalf("archive: %+v %v", archived, err)
	}
	session, err := store.GetSession("ses_manage")
	if err != nil || session.Status != SessionArchived || session.ProjectID != "prj_manage" {
		t.Fatalf("historical session: %+v %v", session, err)
	}
	if projects, err := store.ListProjects(false); err != nil || len(projects) != 0 {
		t.Fatalf("active projects: %+v %v", projects, err)
	}
	if projects, err := store.ListProjects(true); err != nil || len(projects) != 1 || projects[0].Roots[0].Path == "" {
		t.Fatalf("historical project lost: %+v %v", projects, err)
	}
}

func TestProjectAndSessionArchiveRefuseActiveWork(t *testing.T) {
	store := openTemp(t)
	defer store.Close()
	if err := store.Update(func(tx *Tx) error {
		if err := tx.PutProject(Project{ID: "prj_busy", Name: "Busy", Status: ProjectActive, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		if err := tx.PutSession(Session{ID: "ses_busy", ProjectID: "prj_busy", CallerClass: CallerRemoteAI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		return tx.PutRun(Run{ID: "run_busy", SessionID: "ses_busy", ProjectID: "prj_busy", Kind: RunAgent, Status: RunRunning, CreatedAt: testNow})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ArchiveSession(context.Background(), "ses_busy", CallerRemoteAI); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("active session archive: %v", err)
	}
	if _, err := store.ArchiveProject(context.Background(), "prj_busy"); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("active project archive: %v", err)
	}
}

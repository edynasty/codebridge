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

func TestProjectAndSessionArchiveCloseSuspendedComputerSessions(t *testing.T) {
	store := openTemp(t)
	defer store.Close()
	ctx := context.Background()
	if err := store.Update(func(tx *Tx) error {
		if err := tx.PutProject(Project{ID: "prj_susp", Name: "Suspended", Status: ProjectActive, Roots: []ProjectRoot{{Path: t.TempDir(), Writable: true}}, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		if err := tx.PutSession(Session{ID: "ses_susp_1", ProjectID: "prj_susp", Title: "One", CallerClass: CallerRemoteAI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		if err := tx.PutSession(Session{ID: "ses_susp_2", ProjectID: "prj_susp", Title: "Two", CallerClass: CallerRemoteAI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		if err := tx.PutComputerSession(ComputerSession{ID: "cmp_susp_1", SessionID: "ses_susp_1", Target: "display:1", State: ComputerSuspended, Controller: Controller{Kind: ControllerNone}, ControllerEpoch: 2, ArbiterInstance: "arb_old_1", HumanHold: true, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
			return err
		}
		return tx.PutComputerSession(ComputerSession{ID: "cmp_susp_2", SessionID: "ses_susp_2", Target: "display:1", State: ComputerSuspended, Controller: Controller{Kind: ControllerNone}, ControllerEpoch: 4, ArbiterInstance: "arb_old_2", HumanHold: true, CreatedAt: testNow, UpdatedAt: testNow})
	}); err != nil {
		t.Fatal(err)
	}

	if ses, err := store.ArchiveSession(ctx, "ses_susp_1", CallerRemoteAI); err != nil || ses.Status != SessionArchived {
		t.Fatalf("archive session with suspended computer: %+v %v", ses, err)
	}
	comp1, err := store.GetComputerSession("cmp_susp_1")
	if err != nil || comp1.State != ComputerClosed || comp1.Controller.Kind != ControllerNone || !comp1.HumanHold || comp1.ControllerEpoch != 3 {
		t.Fatalf("cmp_susp_1 after session archive: %+v %v", comp1, err)
	}

	if proj, err := store.ArchiveProject(ctx, "prj_susp"); err != nil || proj.Status != ProjectArchived {
		t.Fatalf("archive project with suspended computer: %+v %v", proj, err)
	}
	comp2, err := store.GetComputerSession("cmp_susp_2")
	if err != nil || comp2.State != ComputerClosed || comp2.Controller.Kind != ControllerNone || !comp2.HumanHold || comp2.ControllerEpoch != 5 {
		t.Fatalf("cmp_susp_2 after project archive: %+v %v", comp2, err)
	}

	for _, id := range []string{"cmp_susp_1", "cmp_susp_2"} {
		events, err := store.EventsForStream(StreamComputer(id), 0, 10)
		if err != nil {
			t.Fatalf("read events %s: %v", id, err)
		}
		found := false
		for _, ev := range events {
			if ev.Kind == "computer.session.closed" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected computer.session.closed event for %s, got %+v", id, events)
		}
	}
}

func TestProjectAndSessionArchiveStillRefuseActiveComputerSessions(t *testing.T) {
	for _, state := range []ComputerSessionState{ComputerStarting, ComputerActive} {
		t.Run(string(state), func(t *testing.T) {
			store := openTemp(t)
			defer store.Close()
			if err := store.Update(func(tx *Tx) error {
				if err := tx.PutProject(Project{ID: "prj_live_cmp", Name: "LiveCmp", Status: ProjectActive, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
					return err
				}
				if err := tx.PutSession(Session{ID: "ses_live_cmp", ProjectID: "prj_live_cmp", CallerClass: CallerRemoteAI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
					return err
				}
				return tx.PutComputerSession(ComputerSession{ID: "cmp_live_cmp", SessionID: "ses_live_cmp", Target: "display:1", State: state, Controller: Controller{Kind: ControllerNone}, ControllerEpoch: 1, CreatedAt: testNow, UpdatedAt: testNow})
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.ArchiveSession(context.Background(), "ses_live_cmp", CallerRemoteAI); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("archive session with %s computer session: %v", state, err)
			}
			if _, err := store.ArchiveProject(context.Background(), "prj_live_cmp"); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("archive project with %s computer session: %v", state, err)
			}
		})
	}
}

package runtime

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMigrateV6PreservesExistingRuntimeAndCredentialIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	buildV4CredentialStore(t, path)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := schemaV5(tx); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_version(version,applied_at) VALUES(5,123)`); err != nil {
		t.Fatal(err)
	}
	var install string
	if err := tx.QueryRow(`SELECT value FROM store_meta WHERE key='install_id'`).Scan(&install); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO projects(id,name) VALUES('prj_old','old')`,
		`INSERT INTO sessions(id,project_id,caller_class,status) VALUES('ses_old','prj_old','local_ui','open')`,
		`INSERT INTO runs(id,session_id,project_id,kind,provider,status,created_at,finished_at) VALUES('run_old','ses_old','prj_old','agent','omp','completed',10,20)`,
	} {
		if _, err := tx.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	s := openAt(t, path)
	run, err := s.GetRun("run_old")
	if err != nil || run.Status != RunCompleted || run.CreatedAt.UnixMilli() != 10 || !run.Deadline.IsZero() || run.Task != "" {
		t.Fatalf("legacy lifecycle changed: %+v %v", run, err)
	}
	got, err := s.StoreInstallID()
	if err != nil || got != install {
		t.Fatal("migration changed credential namespace")
	}
	if len(backupsOf(path)) != 1 {
		t.Fatal("v5 store migration was not backed up")
	}
	var owner string
	if err := s.db.QueryRow(`SELECT owner FROM browser_sessions WHERE id='bws_v4'`).Scan(&owner); err != nil || owner != "existing_owner" {
		t.Fatal("v6 touched browser state")
	}
}

func TestRunAdmissionAndTerminalJournalFailureRollback(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_run_events BEFORE INSERT ON events WHEN NEW.kind='run.queued' BEGIN SELECT RAISE(ABORT,'journal unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	r := Run{ID: "run_atomic", SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Provider: "omp", Status: RunQueued, CreatedAt: testNow, Task: "bounded input"}
	if _, _, err := s.AdmitRun(r); err == nil {
		t.Fatal("admission succeeded without journal")
	}
	if _, err := s.GetRun(r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rolled-back admission survived: %v", err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_run_events`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AdmitRun(r); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BeginRun(r.ID, time.Time{}, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_terminal BEFORE INSERT ON events WHEN NEW.kind='run.completed' BEGIN SELECT RAISE(ABORT,'terminal unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishRun(r.ID, RunCompleted, RunResult{Output: "result", OutputBytes: 6}, "", testNow, false); err == nil {
		t.Fatal("terminal acknowledged without journal")
	}
	stored, err := s.GetRun(r.ID)
	if err != nil || stored.Status != RunRunning || stored.Result.Output != "" {
		t.Fatalf("partial terminal result committed: %+v %v", stored, err)
	}
	events, err := s.EventsForStream(StreamRun(r.ID), 0, 20)
	if err != nil || len(events) != 2 {
		t.Fatalf("journal/state diverged: %+v %v", events, err)
	}
}

func TestLocalRunRawRetentionHasByteAndAgeBounds(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutRun(Run{ID: "run_raw", SessionID: "ses_t", Kind: RunAgent, Status: RunRunning})
	})
	bytes := []byte(strings.Repeat("r", MaxRunRawBytes))
	now := time.Now()
	mustWrite(t, s, func(tx *Tx) error {
		if _, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES('run_raw',?,?)`, ms(now.Add(-8*24*time.Hour)), []byte("expired")); err != nil {
			return err
		}
		for range 300 {
			if _, err := tx.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES('run_raw',?,?)`, ms(now), bytes); err != nil {
				return err
			}
		}
		return nil
	})
	if err := s.PruneRunRaw(now); err != nil {
		t.Fatal(err)
	}
	var total, count int
	if err := s.db.QueryRow(`SELECT COALESCE(SUM(length(data)),0),COUNT(*) FROM run_raw_records`).Scan(&total, &count); err != nil || total > maxRawStoreBytes || count != maxRawStoreBytes/MaxRunRawBytes {
		t.Fatalf("retained bytes=%d count=%d err=%v", total, count, err)
	}
	if _, err := s.ReadRunRaw(1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired raw retained: %v", err)
	}
	before, _ := s.JournalHead()
	if err := s.RecordRunEvent("run_raw", "thinking", "", "", 10, []byte(`{"reasoning":"never retained"}`), true); err != nil {
		t.Fatal(err)
	}
	after, _ := s.JournalHead()
	if before != after {
		t.Fatal("hidden reasoning journaled")
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM run_raw_records`).Scan(&count); err != nil || count != maxRawStoreBytes/MaxRunRawBytes {
		t.Fatal("hidden reasoning retained as raw")
	}
}

func TestExactAgentGrantProjectScopeAndOnceConcurrency(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutSession(Session{ID: "ses_second", ProjectID: "prj_t", CallerClass: CallerLocalUI, Status: SessionOpen}); err != nil {
			return err
		}
		return tx.PutGrant(Grant{ID: "grant_project", Verb: VerbAgentStart, Selector: "exact-agent", Scope: ScopeProject, ProjectID: "prj_t", SessionID: "ses_t", Channel: ApprovalLocalUI, CreatedAt: testNow})
	})
	g, err := s.ConsumeExactGrant(VerbAgentStart, "exact-agent", "ses_second", "prj_t", "", testNow)
	if err != nil || g == nil {
		t.Fatalf("same project did not match: %+v %v", g, err)
	}
	if g, err := s.ConsumeExactGrant(VerbAgentStart, "exact-agent", "ses_second", "", "", testNow); err != nil || g != nil {
		t.Fatalf("project scope widened: %+v %v", g, err)
	}
	if g, err := s.ConsumeExactGrant(VerbAgentStart, "different-agent", "ses_second", "prj_t", "", testNow); err != nil || g != nil {
		t.Fatal("selector broadened")
	}
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutGrant(Grant{ID: "grant_once", Verb: VerbAgentStart, Selector: "once-agent", Scope: ScopeOnce, SessionID: "ses_t", Channel: ApprovalLocalUI, CreatedAt: testNow})
	})
	var wg sync.WaitGroup
	admitted := make(chan bool, 10)
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g, err := s.ConsumeExactGrant(VerbAgentStart, "once-agent", "ses_t", "prj_t", "", testNow)
			if err != nil {
				t.Error(err)
			}
			admitted <- g != nil
		}()
	}
	wg.Wait()
	close(admitted)
	count := 0
	for ok := range admitted {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("once grant admitted %d concurrent operations", count)
	}
}

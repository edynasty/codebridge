package runtime

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func v1ImportFixture(t *testing.T, workspace, status string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runs.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE agent_runs(id TEXT PRIMARY KEY,workspace TEXT,client TEXT,model TEXT,thinking TEXT,task TEXT,status TEXT,started_at INTEGER,finished_at INTEGER,output TEXT);
 CREATE TABLE agent_run_events(run_id TEXT,seq INTEGER,at_ms INTEGER,source TEXT,kind TEXT,payload TEXT,PRIMARY KEY(run_id,seq));`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO agent_runs VALUES('run_old',?,'omp','historical-model','off','old work',?,100,200,?);
 INSERT INTO agent_runs VALUES('run_unrelated','/unrelated','omp','','','unrelated','completed',100,200,'unrelated content');`, workspace, status, "result known-secret "+strings.Repeat("x", 256*1024))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO agent_run_events VALUES('run_old',1,100,'codebridge','run.queued','legacy task secret');INSERT INTO agent_run_events VALUES('run_old',2,150,'omp','harness.raw','hidden reasoning and legacy credential');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestV1ImportReadOnlyScopedTerminalAndReplay(t *testing.T) {
	s := openTemp(t)
	root := t.TempDir()
	if err := s.Update(func(tx *Tx) error {
		return tx.PutProject(Project{ID: "prj_import", Roots: []ProjectRoot{{Path: root, Writable: true}}, CreatedAt: testNow, UpdatedAt: testNow})
	}); err != nil {
		t.Fatal(err)
	}
	source := v1ImportFixture(t, root, "running")
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	spec := ImportV1Spec{Source: source, ProjectID: "prj_import", Workspace: root, CallerClass: CallerLocalUI, Redact: func(text string) string { return strings.ReplaceAll(text, "known-secret", "removed") }}
	result, err := s.ImportV1(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if result.Runs != 1 || result.Events != 3 || result.AlreadyImported {
		t.Fatalf("import result: %+v", result)
	}
	after, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("read-only import modified V1 database")
	}
	run, err := s.GetRun("run_old")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != RunInterrupted || run.SessionID != result.SessionID || run.ProjectID != "prj_import" || run.ProviderSessionID != "" || run.ProcessPID != 0 || run.LastSeq != 3 {
		t.Fatalf("historical execution was revived or misbound: %+v", run)
	}
	if !run.Result.Truncated || len(run.Result.Output) > MaxRunOutputBytes || strings.Contains(run.Result.Output, "known-secret") {
		t.Fatal("historical terminal output escaped bounds/redaction")
	}
	events, err := s.EventsForStream(StreamRun(run.ID), 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].Seq != 1 || events[1].Seq != 2 || events[2].Kind != "run.interrupted" {
		t.Fatalf("legacy sequence not preserved: %+v", events)
	}
	for _, event := range events {
		if event.SessionID != result.SessionID || strings.Contains(event.Payload, "legacy") || strings.Contains(event.Payload, "reasoning") || event.RawRef != "" {
			t.Fatal("historical content became V2 journal authority")
		}
	}
	if _, err := s.GetRun("run_unrelated"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unselected workspace imported")
	}
	replay, err := s.ImportV1(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.AlreadyImported || replay.SessionID != result.SessionID {
		t.Fatal("one-time import replay duplicated history")
	}
	stats, err := s.Stats()
	if err != nil || stats.RunsTotal != 1 || stats.RunsActive != 0 {
		t.Fatalf("import changed active runtime: %+v %v", stats, err)
	}
}
func TestV1ImportConflictAndEventGapAreAtomic(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "gap", true: "collision"}[conflict], func(t *testing.T) {
			s := openTemp(t)
			root := t.TempDir()
			if err := s.Update(func(tx *Tx) error {
				if err := tx.PutProject(Project{ID: "prj_import", Roots: []ProjectRoot{{Path: root}}, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
					return err
				}
				if conflict {
					if err := tx.PutSession(Session{ID: "ses_existing", ProjectID: "prj_import", CallerClass: CallerLocalUI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow}); err != nil {
						return err
					}
					return tx.PutRun(Run{ID: "run_old", SessionID: "ses_existing", ProjectID: "prj_import", Kind: RunAgent, Provider: "omp", Status: RunCompleted, CreatedAt: testNow})
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			source := v1ImportFixture(t, root, "completed")
			if !conflict {
				db, err := sql.Open("sqlite", source)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec(`UPDATE agent_run_events SET seq=3 WHERE seq=2`)
				db.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.ImportV1(context.Background(), ImportV1Spec{Source: source, ProjectID: "prj_import", Workspace: root, CallerClass: CallerLocalUI}); err == nil {
				t.Fatal("unsafe historical import accepted")
			}
			stats, err := s.Stats()
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if conflict {
				want = 1
			}
			if stats.RunsTotal != want || stats.SessionsOpen != want || stats.JournalPos != 0 {
				t.Fatalf("partial historical import committed: %+v", stats)
			}
		})
	}
}

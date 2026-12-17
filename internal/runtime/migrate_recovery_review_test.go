package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Simulate two openers that both observed v5 before the first acquired the
// writer lock. The second must use the ledger under its own BEGIN IMMEDIATE.
func TestMigrateV6StaleOpenerRechecksLockedLedger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	buildV4CredentialStore(t, path)
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := schemaV5(tx); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO schema_version VALUES (5, 1)`); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	store := &Store{db: db, path: path, now: func() time.Time { return testNow }}
	if err := store.migrate(5, migrations); err != nil {
		t.Fatal(err)
	}
	if err := store.migrate(5, migrations); err != nil {
		t.Fatalf("stale opener must accept completed peer migration: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version VALUES (?, 1)`, SchemaVersion+1); err != nil {
		t.Fatal(err)
	}
	if err := store.migrate(5, migrations); !errors.Is(err, ErrSchemaNewer) {
		t.Fatalf("stale opener must refuse newer peer migration: %v", err)
	}
}

func TestV1ImportEquivalentWorkspaceDoesNotPoisonReplay(t *testing.T) {
	store := openTemp(t)
	root := t.TempDir()
	if err := store.Update(func(tx *Tx) error {
		return tx.PutProject(Project{ID: "prj_import", Roots: []ProjectRoot{{Path: root}}, CreatedAt: testNow, UpdatedAt: testNow})
	}); err != nil {
		t.Fatal(err)
	}
	spec := ImportV1Spec{Source: v1ImportFixture(t, root, "completed"), ProjectID: "prj_import", Workspace: root + string(filepath.Separator) + ".", CallerClass: CallerLocalUI}
	result, err := store.ImportV1(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if result.Runs != 1 {
		t.Fatalf("equivalent authorized root imported no history and poisoned replay: %+v", result)
	}
	run, err := store.GetRun("run_old")
	if err != nil || run.Root != root {
		t.Fatalf("historical root is not canonical: %+v, %v", run, err)
	}
	spec.Workspace = root
	replay, err := store.ImportV1(context.Background(), spec)
	if err != nil || !replay.AlreadyImported || replay.SessionID != result.SessionID {
		t.Fatalf("canonical retry must match equivalent root: %+v, %v", replay, err)
	}
}

func TestMigrationBackupRefusesDanglingSymlink(t *testing.T) {
	store := openTemp(t)
	store.now = func() time.Time { return testNow }
	dst := fmt.Sprintf("%s.backup-v%d-%s", store.Path(), SchemaVersion, testNow.UTC().Format("20060102T150405.000000000Z"))
	target := filepath.Join(t.TempDir(), "unrelated.db")
	if err := os.Symlink(target, dst); err != nil {
		t.Fatal(err)
	}
	if _, err := store.backup(SchemaVersion); err == nil {
		t.Fatal("backup followed a dangling symlink instead of refusing existing destination")
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup wrote outside its destination: %v", err)
	}
}

func TestMigrateV7VersionMatrixRollbackAndReopen(t *testing.T) {
	for version := 1; version <= 6; version++ {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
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
			for _, m := range migrations[:version] {
				if err := m.apply(tx); err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(`INSERT INTO schema_version VALUES (?, 1)`, m.version); err != nil {
					t.Fatal(err)
				}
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
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("interrupt after v7 DDL")
			migs := append([]migration(nil), migrations...)
			migs[6].apply = func(tx *sql.Tx) error {
				if err := schemaV7(tx); err != nil {
					return err
				}
				return failure
			}
			if _, err := openStore(path, migs); !errors.Is(err, failure) {
				t.Fatalf("expected injected interruption: %v", err)
			}
			if got := rawCount(t, path, `SELECT MAX(version) FROM schema_version`); got != version {
				t.Fatalf("partial upgrade ledger: got %d, want %d", got, version)
			}
			if got := rawCount(t, path, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='native_file_grants'`); got != 0 {
				t.Fatal("v7 DDL survived failed transaction")
			}
			store := openAt(t, path)
			run, err := store.GetRun("run_old")
			if err != nil || run.Status != RunCompleted || run.CreatedAt.UnixMilli() != 10 || run.Task != "" || run.Result.Output != "" {
				t.Fatalf("legacy Run changed after retry: %+v, %v", run, err)
			}
			install := assertCredentialInstallID(t, store)
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			store = openAt(t, path)
			if got := assertCredentialInstallID(t, store); got != install {
				t.Fatal("reopen changed install identity")
			}
			if len(backupsOf(path)) != 2 {
				t.Fatal("failed upgrade and successful retry must each preserve a backup; current reopen must not create one")
			}
		})
	}
}

func TestV7MigrationPreservesV6RollbackSnapshot(t *testing.T) {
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
	for _, migration := range migrations[:6] {
		if err := migration.apply(tx); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version VALUES(?, 1)`, migration.version); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	backups := backupsOf(path)
	if len(backups) != 1 {
		t.Fatalf("v6 migration backups: %v", backups)
	}
	if got := rawCount(t, path, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='native_file_grants'`); got != 1 {
		t.Fatal("v7 trust table missing after migration")
	}
	if got := rawCount(t, backups[0], `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='native_file_grants'`); got != 0 {
		t.Fatal("v6 rollback snapshot contains v7 authority table")
	}
	if got := rawCount(t, backups[0], `SELECT MAX(version) FROM schema_version`); got != 6 {
		t.Fatalf("rollback snapshot version: %d", got)
	}
}

func TestPruneMigrationBackupsKeepsLatestAndSkipsSymlinks(t *testing.T) {
	store := openTemp(t)
	dir := filepath.Dir(store.Path())
	base := filepath.Base(store.Path())

	names := []string{
		base + ".backup-v1-20261004T095554.000000000Z",
		base + ".backup-v10-20261025T001208.000000000Z",
		base + ".backup-v13-20261215T014400.000000000Z",
		base + ".backup-v14-20261217T035221.000000000Z",
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("snap"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// An unrelated file and a symlink must never be deleted.
	unrelated := filepath.Join(dir, "runtime.db.keep")
	if err := os.WriteFile(unrelated, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	symTarget := filepath.Join(t.TempDir(), "external.db")
	if err := os.WriteFile(symTarget, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	symPath := filepath.Join(dir, base+".backup-v0-20260101T000000.000000000Z")
	if err := os.Symlink(symTarget, symPath); err != nil {
		t.Fatal(err)
	}

	if err := store.pruneMigrationBackups(2); err != nil {
		t.Fatalf("pruneMigrationBackups: %v", err)
	}

	for _, removed := range names[:2] {
		if _, err := os.Stat(filepath.Join(dir, removed)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected old backup %s removed, stat err=%v", removed, err)
		}
	}
	for _, kept := range names[2:] {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("expected recent backup %s kept, err=%v", kept, err)
		}
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated file touched: %v", err)
	}
	if _, err := os.Lstat(symPath); err != nil {
		t.Fatalf("symlink should not be removed by pruner: %v", err)
	}
}

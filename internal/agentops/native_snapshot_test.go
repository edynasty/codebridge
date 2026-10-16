package agentops

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCodeNativeReaderUsesSQLiteReadOnlyMode(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	writer, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(`CREATE TABLE readonly_probe (value TEXT)`); err != nil {
		writer.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	a := NewOpenCodeSessionAdapter(home)
	db, err := a.openReadOnly(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var queryOnly int
	if err := db.QueryRow(`PRAGMA query_only`).Scan(&queryOnly); err != nil || queryOnly != 1 {
		t.Fatalf("query_only=%d err=%v", queryOnly, err)
	}
	// Even disabling the additional query_only guard cannot enable native
	// writes: SQLite itself was opened with mode=ro, not the default rwc.
	if _, err := db.Exec(`PRAGMA query_only=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO readonly_probe VALUES ('must not persist')`); err == nil {
		t.Fatal("SQLite connection permits writes")
	}
}

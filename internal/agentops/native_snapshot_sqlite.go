package agentops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/edynasty/codebridge/internal/agentport"
)

// SQLite owns WAL coordination. We only open the exact configured database with
// mode=ro/query_only and fence both DB and WAL before and after the query. This
// is not isolation from a hostile same-UID writer performing filesystem ABA.
func (a *OpenCodeSessionAdapter) ReadSnapshot(ctx context.Context, ref HarnessSessionRef, req SessionReadRequest, expected string) (SessionPage, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ref.ID == "" {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	if (ref.Harness != "" && ref.Harness != SubagentClientOpencode) || req.After < 0 || req.After > maxSnapshotRecords || req.Limit < 0 || req.Limit > 50 {
		return SessionPage{}, "", agentport.ErrHistoryUnsafe
	}
	if ref.Locator != "" && filepath.Clean(ref.Locator) != filepath.Clean(a.dbPath) {
		return SessionPage{}, "", agentport.ErrHistoryUnsafe
	}
	if req.Limit == 0 {
		req.Limit = 20
	}
	// Resolve only the trusted configured root, never a client/database locator.
	base, err := filepath.EvalSymlinks(a.dataHome)
	if err != nil {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	base, err = filepath.Abs(base)
	if err != nil {
		return SessionPage{}, "", agentport.ErrHistoryUnsafe
	}
	path := filepath.Join(base, "opencode", "opencode.db")
	source, err := openSnapshotSource(base, path)
	if err != nil {
		return SessionPage{}, "", err
	}
	defer source.close()
	before, err := sqliteSnapshotRevision(source)
	if err != nil {
		return SessionPage{}, "", err
	}
	if expected != "" && expected != before {
		return SessionPage{}, "", agentport.ErrHistoryChanged
	}
	reader := &OpenCodeSessionAdapter{dataHome: base, dbPath: path}
	db, err := reader.openReadOnly(ctx)
	if err != nil {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	page, readErr := reader.readWithDB(ctx, db, ref, req)
	closeErr := db.Close()
	after, err := sqliteSnapshotRevision(source)
	if err != nil || before != after || !source.unchanged() {
		return SessionPage{}, "", agentport.ErrHistoryChanged
	}
	if readErr != nil || closeErr != nil {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	if page.Session.ID != ref.ID {
		return SessionPage{}, "", agentport.ErrHistoryUnsafe
	}
	page.Session = ref
	return page, before, nil
}

func sqliteSnapshotRevision(source *snapshotSource) (string, error) {
	// SQLite reopens names internally. Refuse all symlinks below the trusted
	// resolved root, including sidecars; recheck after SQLite has closed.
	components := strings.Split(source.name, string(filepath.Separator))
	var prefix string
	for _, component := range components {
		prefix = filepath.Join(prefix, component)
		info, err := source.root.Lstat(prefix)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", agentport.ErrHistoryUnsafe
		}
	}
	main, err := source.root.Stat(source.name)
	if err != nil || snapshotFileRevision(main) != source.before {
		return "", agentport.ErrHistoryChanged
	}
	parts := []string{source.before}
	for _, suffix := range []string{"-wal", "-journal", "-shm"} {
		name := source.name + suffix
		info, err := source.root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			if suffix != "-shm" {
				parts = append(parts, suffix+":absent")
			}
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSnapshotSourceBytes {
			return "", agentport.ErrHistoryUnsafe
		}
		f, err := source.root.Open(name)
		if err != nil {
			return "", agentport.ErrHistoryUnsafe
		}
		opened, statErr := f.Stat()
		f.Close()
		if statErr != nil || !os.SameFile(info, opened) {
			return "", agentport.ErrHistoryChanged
		}
		// Read-only SQLite may coordinate via shm, which is not content authority.
		if suffix != "-shm" {
			parts = append(parts, suffix+":"+snapshotFileRevision(opened))
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:]), nil
}

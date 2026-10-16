package agentops

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/edynasty/codebridge/internal/agentport"
)

const maxSnapshotSourceBytes int64 = 64 << 20
const maxSnapshotRecords int64 = 100000

// snapshotSource pins both the allowed root and the actual opened regular file.
// No check-then-open of an absolute locator is used for native JSONL reads.
type snapshotSource struct {
	root   *os.Root
	file   *os.File
	name   string
	before string
}

func openSnapshotSource(rootPath, locator string) (*snapshotSource, error) {
	if !snapshotSupported {
		return nil, agentport.ErrHistoryUnavailable
	}
	if rootPath == "" || locator == "" || !filepath.IsAbs(locator) {
		return nil, agentport.ErrHistoryUnavailable
	}
	base, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, agentport.ErrHistoryUnsafe
	}
	rel, err := filepath.Rel(base, filepath.Clean(locator))
	if err != nil || !filepath.IsLocal(rel) {
		return nil, agentport.ErrHistoryUnsafe
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, agentport.ErrHistoryUnavailable
	}
	f, err := snapshotOpenFile(root, rel)
	if err != nil {
		root.Close()
		if os.IsNotExist(err) {
			return nil, agentport.ErrHistoryUnavailable
		}
		return nil, agentport.ErrHistoryUnsafe
	}
	s := &snapshotSource{root: root, file: f, name: rel}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxSnapshotSourceBytes {
		s.close()
		return nil, agentport.ErrHistoryUnsafe
	}
	s.before = snapshotFileRevision(info)
	return s, nil
}

func snapshotFileRevision(info os.FileInfo) string {
	// ctime also invalidates same-size rewrites whose mtime was restored. It is
	// not an authenticity boundary against a malicious same-UID native writer.
	identity, changed := snapshotNativeIdentity(info)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%v:%d:%d:%v", identity, info.Size(), info.ModTime().UnixNano(), changed)))
	return hex.EncodeToString(sum[:])
}

func (s *snapshotSource) close() { s.file.Close(); s.root.Close() }

func (s *snapshotSource) unchanged() bool {
	opened, err := s.file.Stat()
	if err != nil || snapshotFileRevision(opened) != s.before {
		return false
	}
	current, err := s.root.Stat(s.name)
	return err == nil && current.Mode().IsRegular() && snapshotFileRevision(current) == s.before
}

func (a *OMPSessionAdapter) ReadSnapshot(ctx context.Context, ref HarnessSessionRef, req SessionReadRequest, expected string) (SessionPage, string, error) {
	return readJSONLSnapshot(ctx, a.sessionsDir, ref, req, expected, SubagentClientOMP, maxOMPRecordBytes, parseOMPDurableRecord)
}

func (a *CodexSessionAdapter) ReadSnapshot(ctx context.Context, ref HarnessSessionRef, req SessionReadRequest, expected string) (SessionPage, string, error) {
	if ref.ID == "" || ref.Locator == "" {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	// Both active and archived rollouts are trusted native authority, but no
	// other CODEX_HOME subtree is eligible for the history-only operation.
	for _, root := range []string{a.sessionsDir, a.archivedDir} {
		base, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(base, ref.Locator)
		if err == nil && filepath.IsLocal(rel) {
			return readJSONLSnapshot(ctx, root, ref, req, expected, SubagentClientCodex, maxCodexRecordBytes, parseCodexDurableRecord)
		}
	}
	return SessionPage{}, "", agentport.ErrHistoryUnsafe
}

func readJSONLSnapshot(ctx context.Context, root string, ref HarnessSessionRef, req SessionReadRequest, expected, harness string, maxRecord int, parse func([]byte, int64) (HarnessRawRecord, []SessionEntry, error)) (SessionPage, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ref.ID == "" || ref.Locator == "" {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	if (ref.Harness != "" && ref.Harness != harness) || !strings.HasSuffix(ref.Locator, ".jsonl") || req.After < 0 || req.After > maxSnapshotRecords || req.Limit < 0 || req.Limit > 50 {
		return SessionPage{}, "", agentport.ErrHistoryUnsafe
	}
	limit := req.Limit
	if limit == 0 {
		limit = 20
	}
	source, err := openSnapshotSource(root, ref.Locator)
	if err != nil {
		return SessionPage{}, "", err
	}
	defer source.close()
	if expected != "" && expected != source.before {
		return SessionPage{}, "", agentport.ErrHistoryChanged
	}
	page := SessionPage{Session: ref, Entries: []SessionEntry{}, NextCursor: req.After, EOF: true}
	scanner := bufio.NewScanner(io.LimitReader(source.file, maxSnapshotSourceBytes+1))
	scanner.Buffer(make([]byte, 64<<10), maxRecord)
	var seq int64
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return SessionPage{}, "", err
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		seq++
		if seq > maxSnapshotRecords {
			return SessionPage{}, "", agentport.ErrHistoryUnavailable
		}
		if seq == 1 && !snapshotHeaderMatches(line, harness, ref.ID) {
			return SessionPage{}, "", agentport.ErrHistoryUnsafe
		}
		if seq <= req.After {
			continue
		}
		if seq > req.After+int64(limit) {
			page.EOF = false
			break
		}
		_, entries, err := parse(line, seq)
		if err != nil {
			return SessionPage{}, "", agentport.ErrHistoryUnavailable
		}
		page.Entries = append(page.Entries, entries...)
		page.NextCursor = seq
	}
	if scanner.Err() != nil || seq == 0 || (page.EOF && req.After > seq) {
		return SessionPage{}, "", agentport.ErrHistoryUnavailable
	}
	if !source.unchanged() {
		return SessionPage{}, "", agentport.ErrHistoryChanged
	}
	return page, source.before, nil
}

func snapshotHeaderMatches(line []byte, harness, id string) bool {
	if harness == SubagentClientOMP {
		var header ompEnvelope
		return json.Unmarshal(line, &header) == nil && header.Type == "session" && header.ID == id
	}
	var header codexRolloutEnvelope
	if json.Unmarshal(line, &header) != nil || header.Type != "session_meta" {
		return false
	}
	var meta codexSessionMetaPayload
	if json.Unmarshal(header.Payload, &meta) != nil {
		return false
	}
	actual := meta.ID
	if actual == "" {
		actual = meta.SessionID
	}
	return actual == id && (meta.ID == "" || meta.SessionID == "" || meta.ID == meta.SessionID)
}

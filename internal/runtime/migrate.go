package runtime

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	storev1 "github.com/edynasty/codebridge/schema/store/v1"
	storev10 "github.com/edynasty/codebridge/schema/store/v10"
	storev11 "github.com/edynasty/codebridge/schema/store/v11"
	storev12 "github.com/edynasty/codebridge/schema/store/v12"
	storev13 "github.com/edynasty/codebridge/schema/store/v13"
	storev14 "github.com/edynasty/codebridge/schema/store/v14"
	storev15 "github.com/edynasty/codebridge/schema/store/v15"
	storev16 "github.com/edynasty/codebridge/schema/store/v16"
	storev2 "github.com/edynasty/codebridge/schema/store/v2"
	storev3 "github.com/edynasty/codebridge/schema/store/v3"
	storev4 "github.com/edynasty/codebridge/schema/store/v4"
	storev5 "github.com/edynasty/codebridge/schema/store/v5"
	storev6 "github.com/edynasty/codebridge/schema/store/v6"
	storev7 "github.com/edynasty/codebridge/schema/store/v7"
	storev8 "github.com/edynasty/codebridge/schema/store/v8"
	storev9 "github.com/edynasty/codebridge/schema/store/v9"
)

// migration is one forward-only step. apply receives a transaction already
// containing the ledger; the runner records the version after apply returns.
type migration struct {
	version int
	apply   func(*sql.Tx) error
}

// ledgerTable holds one row per applied schema version; its highest version is
// the store's current schema version.
const ledgerTable = "schema_version"

// migrations is the ordered migration list. It ends at SchemaVersion and gains
// one entry per schema version; there is no down migration.
var migrations = []migration{
	{version: 1, apply: schemaV1},
	{version: 2, apply: schemaV2},
	{version: 3, apply: schemaV3},
	{version: 4, apply: schemaV4},
	{version: 5, apply: schemaV5},
	{version: 6, apply: schemaV6},
	{version: 7, apply: schemaV7},
	{version: 8, apply: schemaV8},
	{version: 9, apply: schemaV9},
	{version: 10, apply: schemaV10},
	{version: 11, apply: schemaV11},
	{version: 12, apply: schemaV12},
	{version: 13, apply: schemaV13},
	{version: 14, apply: schemaV14},
	{version: 15, apply: schemaV15},
	{version: 16, apply: schemaV16},
}

func schemaV1(tx *sql.Tx) error {
	_, err := tx.Exec(storev1.SQL())
	return err
}

// schemaV2 adds the durable Computer safety state (host read-model + receipts
// and the sticky ComputerSession human_hold) on top of v1. v1's DDL is never
// edited: a v1 store migrates by adding only what v2 introduces.
func schemaV2(tx *sql.Tx) error {
	_, err := tx.Exec(storev2.SQL())
	return err
}

// schemaV3 adds the execution-model foundation (events.channel and the
// browser_sessions table) on top of v2. v2's DDL is never edited: a v2 store
// migrates by adding only what v3 introduces.
func schemaV3(tx *sql.Tx) error {
	_, err := tx.Exec(storev3.SQL())
	return err
}

// schemaV4 adds the Phase 1.6 browser profile/session lifecycle and Policy
// v2 selector metadata on top of v3 (design §8, §11). The DDL (storev4)
// rebuilds browser_sessions with profile_id/owner/run/reason/engine_epoch,
// widens the state CHECK, adds browser_profiles and policy_meta and enforces
// the one-nonterminal-owner partial unique index. This Go step then performs
// the data cutover the DDL cannot express:
//
//   - every legacy nonterminal browser session is terminated (failed,
//     reason daemon_restart): recovery is fail-closed, sessions are never
//     resurrected;
//   - a recognized legacy per-session profile directory (a bws_* basename
//     under the managed root) becomes an ephemeral profile row in lifecycle
//     deleting, linked to its sessions for audit and scheduled for the
//     restart sweep — no old profile is silently promoted into durable
//     identity; an unrecognized path stays NULL and is marked for local
//     review, never recursively deleted;
//   - legacy empty-selector or wildcard browser grants are revoked: they are
//     never interpreted as all-site grants;
//   - pending browser approvals are expired and journaled
//     (policy.approval.expired), so the read model and the journal agree.
func schemaV4(tx *sql.Tx) error {
	if _, err := tx.Exec(storev4.SQL()); err != nil {
		return err
	}
	now := ms(time.Now())
	// 1. Terminate legacy nonterminal sessions. The copy kept their states;
	//    the partial unique index would otherwise block the profile links.
	if _, err := tx.Exec(`UPDATE browser_sessions SET state = 'failed', reason = 'daemon_restart',
		pid = 0, updated_ms = ? WHERE state IN ('starting', 'active')`, now); err != nil {
		return fmt.Errorf("v4 terminate legacy sessions: %w", err)
	}
	// 2. Recognized legacy per-session profile dirs become retiring
	//    ephemeral profiles linked to their sessions for audit.
	rows, err := tx.Query(`SELECT id, profile_path FROM browser_sessions WHERE profile_path <> ''`)
	if err != nil {
		return fmt.Errorf("v4 select legacy profiles: %w", err)
	}
	type legacyLink struct{ sessionID, profileID string }
	var links []legacyLink
	var unrecognized []string
	for rows.Next() {
		var sessionID, path string
		if err := rows.Scan(&sessionID, &path); err != nil {
			rows.Close()
			return fmt.Errorf("v4 scan legacy profile: %w", err)
		}
		base := strings.TrimSpace(filepath.Base(strings.TrimRight(path, "/")))
		if !isLegacyBrowserProfileID(base) {
			unrecognized = append(unrecognized, sessionID)
			continue
		}
		links = append(links, legacyLink{sessionID: sessionID, profileID: base})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("v4 iterate legacy profiles: %w", err)
	}
	rows.Close()
	for _, link := range links {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO browser_profiles
			(id, kind, label, lifecycle, browser_identity, oscrypt_mode, created_ms, last_used_ms, updated_ms)
			VALUES (?, 'ephemeral', '', 'deleting', '', '', ?, ?, ?)`,
			link.profileID, now, now, now); err != nil {
			return fmt.Errorf("v4 retire legacy profile %s: %w", link.profileID, err)
		}
		if _, err := tx.Exec(`UPDATE browser_sessions SET profile_id = ? WHERE id = ?`,
			link.profileID, link.sessionID); err != nil {
			return fmt.Errorf("v4 link legacy session %s: %w", link.sessionID, err)
		}
	}
	// Quarantined for local review: session rows stay terminal with a
	// reason; the unknown paths are never recursively deleted.
	for _, sessionID := range unrecognized {
		if _, err := tx.Exec(`UPDATE browser_sessions SET reason = 'legacy_profile_quarantined' WHERE id = ?`,
			sessionID); err != nil {
			return fmt.Errorf("v4 quarantine legacy session %s: %w", sessionID, err)
		}
	}
	// 3. Retire legacy browser grants with an empty or wildcard selector:
	//    they are never interpreted as all-site grants.
	if _, err := tx.Exec(`UPDATE grants SET revoked_at = ? WHERE revoked_at = 0
		AND verb LIKE 'browser.%' AND (selector = '' OR selector = '*')`, now); err != nil {
		return fmt.Errorf("v4 retire legacy browser grants: %w", err)
	}
	// 4. Expire pending browser approvals and journal the expiry so the
	//    pending read model and the journal agree.
	pending, err := tx.Query(`SELECT id, session_id, project_id FROM approvals
		WHERE verb LIKE 'browser.%' AND status = 'pending' ORDER BY requested_at, id`)
	if err != nil {
		return fmt.Errorf("v4 select pending browser approvals: %w", err)
	}
	type pendingApproval struct{ id, sessionID, projectID string }
	var pendingList []pendingApproval
	for pending.Next() {
		var a pendingApproval
		var sessionID, projectID sql.NullString
		if err := pending.Scan(&a.id, &sessionID, &projectID); err != nil {
			pending.Close()
			return fmt.Errorf("v4 scan pending approval: %w", err)
		}
		a.sessionID, a.projectID = text(sessionID), text(projectID)
		pendingList = append(pendingList, a)
	}
	if err := pending.Err(); err != nil {
		pending.Close()
		return fmt.Errorf("v4 iterate pending approvals: %w", err)
	}
	pending.Close()
	t := &Tx{tx: tx}
	for _, a := range pendingList {
		if _, err := tx.Exec(`UPDATE approvals SET status = 'expired', decided_at = ? WHERE id = ?`,
			now, a.id); err != nil {
			return fmt.Errorf("v4 expire pending approval %s: %w", a.id, err)
		}
		stream := StreamSystem
		if a.sessionID != "" {
			stream = StreamSession(a.sessionID)
		}
		if _, err := t.AppendEvent(Event{
			Stream:    stream,
			At:        time.Now(),
			SessionID: a.sessionID,
			ProjectID: a.projectID,
			Source:    SourcePolicy,
			Kind:      EventApprovalExpired,
			Payload:   `{"approval_id":` + quoteJSON(a.id) + `,"note":"expired: store migration v4"}`,
		}); err != nil {
			return fmt.Errorf("v4 journal approval expiry %s: %w", a.id, err)
		}
	}
	return nil
}

// schemaV11 adds principal-bound Sessions, the product-level unattended
// policy, and project-scoped shell grant metadata. Existing owner grants keep
// their explicit full-user scope; no authority is created by migration.
func schemaV11(tx *sql.Tx) error {
	_, err := tx.Exec(storev11.SQL)
	return err
}

// schemaV12 adds the bounded MCP LLM tool-call audit ledger for local operator
// inspection. Existing runtime tables are untouched.
func schemaV12(tx *sql.Tx) error {
	_, err := tx.Exec(storev12.SQL)
	return err
}

// schemaV13 adds untruncated payload byte counts and estimated MCP token counts
// to mcp_tool_calls, backfilling existing rows from their persisted summaries.
func schemaV13(tx *sql.Tx) error {
	if _, err := tx.Exec(storev13.SQL); err != nil {
		return err
	}
	type rowData struct {
		id            int64
		argsJSON      string
		resultSummary string
	}
	rows, err := tx.Query(`SELECT id, args_json, result_summary FROM mcp_tool_calls`)
	if err != nil {
		return err
	}
	var pending []rowData
	for rows.Next() {
		var r rowData
		if err := rows.Scan(&r.id, &r.argsJSON, &r.resultSummary); err != nil {
			_ = rows.Close()
			return err
		}
		pending = append(pending, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	stmt, err := tx.Prepare(`UPDATE mcp_tool_calls
		SET args_bytes = ?, result_bytes = ?, est_args_tokens = ?, est_result_tokens = ?
		WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range pending {
		argsBytes := int64(len(r.argsJSON))
		resBytes := int64(len(r.resultSummary))
		estArgs := EstimateTextTokens(r.argsJSON)
		estRes := EstimateTextTokens(r.resultSummary)
		if _, err := stmt.Exec(argsBytes, resBytes, estArgs, estRes, r.id); err != nil {
			return err
		}
	}
	return nil
}

// schemaV14 adds durable MCP Events webhook subscriptions and the bidirectional
// Dot / subagent message ledger.
func schemaV14(tx *sql.Tx) error {
	_, err := tx.Exec(storev14.SQL)
	return err
}

// schemaV15 adds principal_id to mcp_tool_calls so local/remote Activity views
// can attribute and filter tool calls per principal (OpenAI tunnel, Embedded
// HTTP hub, Split remote hub, or local stdio).
func schemaV15(tx *sql.Tx) error {
	_, err := tx.Exec(storev15.SQL)
	return err
}

// schemaV16 adds host_id to mcp_tool_calls so multi-host Embedded Hub logs can
// attribute and filter calls by target host.
func schemaV16(tx *sql.Tx) error {
	_, err := tx.Exec(storev16.SQL)
	return err
}

// schemaV5 adds the Phase 1.6 credential vault metadata on top of v4
// (design §7, §11): the credentials table (staged lifecycle, revision,
// tombstones — SQLite and the Keychain are not transactional together) and
// store_meta carrying the store install identity. The install id is
// generated ONCE here (crypto/rand, 128 bits hex): the daemon scopes its
// Keychain service namespace with it, so items of one store install are
// never read or adopted by another, and a restored pre-migration backup
// orphans later Keychain items instead of adopting them.
func schemaV5(tx *sql.Tx) error {
	if _, err := tx.Exec(storev5.SQL()); err != nil {
		return err
	}
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Errorf("v5 generate store install id: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO store_meta (key, value, updated_ms)
		VALUES ('install_id', ?, ?)`, hex.EncodeToString(buf[:]), ms(time.Now())); err != nil {
		return fmt.Errorf("v5 record install id: %w", err)
	}
	return nil
}

// schemaV6 extends the same runtime database with bounded Run inputs, results,
// idempotency and local-only provider raw retention. Browser tables are untouched.
func schemaV6(tx *sql.Tx) error {
	_, err := tx.Exec(storev6.SQL())
	return err
}

// schemaV7 adds durable Native Files trust grants. Existing transient grants
// are deliberately not imported: only a signed owner action creates a row.
func schemaV7(tx *sql.Tx) error {
	_, err := tx.Exec(storev7.SQL())
	return err
}

// schemaV8 adds durable native shell trust. No file grant is promoted: shell
// authority always requires its own explicit signed-owner action.
func schemaV8(tx *sql.Tx) error {
	_, err := tx.Exec(storev8.SQL())
	return err
}

// schemaV9 adds reversible Project registration lifecycle. Existing Projects
// remain active; archiving never deletes files or historical runtime records.
func schemaV9(tx *sql.Tx) error {
	_, err := tx.Exec(storev9.SQL())
	return err
}

// schemaV10 adds persistent, principal-bound Computer observe/input policy.
// It does not grant or alter macOS TCC permissions.
func schemaV10(tx *sql.Tx) error {
	_, err := tx.Exec(storev10.SQL)
	return err
}

// isLegacyBrowserProfileID reports whether base is a recognized legacy
// per-session profile directory id: bws_ followed by exactly 24 lowercase hex
// characters (the Slice 1 session id shape).
func isLegacyBrowserProfileID(base string) bool {
	const prefix = "bws_"
	if !strings.HasPrefix(base, prefix) || len(base) != len(prefix)+24 {
		return false
	}
	for _, r := range base[len(prefix):] {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// quoteJSON renders s as a JSON string literal (best effort for migration
// payloads; ids are already validated opaque tokens).
func quoteJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

// readVersion returns the ledger version, or 0 when the store has no ledger yet
// (a new file, or a database created by an older build).
func (s *Store) readVersion() (int, error) {
	return readVersion(s.db)
}

func readVersion(q querier) (int, error) {
	var ledger int
	if err := q.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, ledgerTable,
	).Scan(&ledger); err != nil {
		return 0, fmt.Errorf("runtime: inspect store: %w", err)
	}
	if ledger == 0 {
		return 0, nil
	}
	var version int
	if err := q.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM ` + ledgerTable).Scan(&version); err != nil {
		return 0, fmt.Errorf("runtime: read schema version: %w", err)
	}
	return version, nil
}

// hasTables reports whether the database carries any user table, which
// distinguishes a fresh empty file from a store that needs a backup.
func (s *Store) hasTables() (bool, error) {
	var tables int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> ?`,
		ledgerTable,
	).Scan(&tables); err != nil {
		return false, fmt.Errorf("runtime: inspect store tables: %w", err)
	}
	return tables > 0, nil
}

// backup writes a consistent snapshot next to the store, before a migration
// touches it, and returns the snapshot path. VACUUM INTO is SQLite's own copy:
// it includes committed WAL content and cannot capture a torn page, unlike
// copying runtime.db / -wal / -shm while a writer is active.
func (s *Store) backup(fromVersion int) (string, error) {
	dst := fmt.Sprintf("%s.backup-v%d-%s", s.path, fromVersion, s.now().UTC().Format("20060102T150405.000000000Z"))
	// Reserve an empty private file before SQLite copies retained raw content.
	// O_EXCL also refuses dangling symlinks; Stat followed by VACUUM would follow
	// them and write outside the backup destination. VACUUM accepts an empty file.
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("runtime: reserve backup file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("runtime: close backup file: %w", err)
	}
	if _, err := s.db.Exec(`VACUUM INTO '` + strings.ReplaceAll(dst, "'", "''") + `'`); err != nil {
		return "", fmt.Errorf("runtime: back up store: %w", err)
	}
	if err := os.Chmod(dst, 0o600); err != nil {
		return "", fmt.Errorf("runtime: restrict backup file: %w", err)
	}
	return dst, nil
}

const defaultMigrationBackupKeep = 2

// pruneMigrationBackups retains at most `keep` most-recent schema migration
// backups next to the store (matching `<base>.backup-v<N>-<timestamp>`) and
// removes older snapshots so upgrades never grow disk usage without bound.
// Directories and symlinks are never removed.
func (s *Store) pruneMigrationBackups(keep int) error {
	_, err := s.pruneMigrationBackupsCount(keep)
	return err
}

func (s *Store) pruneMigrationBackupsCount(keep int) (int, error) {
	if keep < 1 || s.path == "" || s.path == ":memory:" {
		return 0, nil
	}
	dir := filepath.Dir(s.path)
	prefix := filepath.Base(s.path) + ".backup-v"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	type candidate struct {
		path      string
		name      string
		version   int
		timestamp string
		modTime   time.Time
	}
	var backups []candidate
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		// Never follow or remove directories or symlinks.
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		rest := strings.TrimPrefix(name, prefix)
		verPart, tsPart, _ := strings.Cut(rest, "-")
		ver, _ := strconv.Atoi(verPart)
		backups = append(backups, candidate{
			path:      filepath.Join(dir, name),
			name:      name,
			version:   ver,
			timestamp: tsPart,
			modTime:   info.ModTime(),
		})
	}
	if len(backups) <= keep {
		return 0, nil
	}
	// Newest first: timestamp (RFC3339-like UTC sortable string), then version,
	// then modTime, then name for complete determinism.
	sort.Slice(backups, func(i, j int) bool {
		if backups[i].timestamp != backups[j].timestamp {
			return backups[i].timestamp > backups[j].timestamp
		}
		if backups[i].version != backups[j].version {
			return backups[i].version > backups[j].version
		}
		if !backups[i].modTime.Equal(backups[j].modTime) {
			return backups[i].modTime.After(backups[j].modTime)
		}
		return backups[i].name > backups[j].name
	})
	var (
		removed  int
		firstErr error
	)
	for _, stale := range backups[keep:] {
		if err := os.Remove(stale.path); err != nil {
			if !os.IsNotExist(err) && firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed++
	}
	return removed, firstErr
}

// migrate applies every migration above from in one transaction, so a failed
// step leaves the store exactly as it was.
func (s *Store) migrate(from int, migs []migration) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("runtime: begin migration: %w", err)
	}
	defer tx.Rollback()
	// The version read before BEGIN IMMEDIATE can be stale when another opener
	// migrates first. Only the version observed under the writer lock is authority.
	current, err := readVersion(tx)
	if err != nil {
		return err
	}
	if current > SchemaVersion {
		return fmt.Errorf("%w: store is v%d, this binary supports v%d", ErrSchemaNewer, current, SchemaVersion)
	}
	if current == SchemaVersion {
		return nil
	}
	steps := pendingMigrations(current, migs)
	if len(steps) == 0 {
		return fmt.Errorf("runtime: no migration path from v%d to v%d", current, SchemaVersion)
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS ` + ledgerTable + ` (
		version    INTEGER PRIMARY KEY,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("runtime: create migration ledger: %w", err)
	}
	for _, m := range steps {
		if err := m.apply(tx); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("runtime: migrate to v%d: %w", m.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO `+ledgerTable+` (version, applied_at) VALUES (?, ?)`,
			m.version, s.now().UnixMilli()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("runtime: record migration v%d: %w", m.version, err)
		}
	}
	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("runtime: commit migration: %w", err)
	}
	return nil
}

// pendingMigrations returns the contiguous steps above from up to
// SchemaVersion, or nil when the list does not cover the path.
func pendingMigrations(from int, migs []migration) []migration {
	var steps []migration
	want := from + 1
	for _, m := range migs {
		if m.version < want {
			continue
		}
		if m.version != want {
			return nil
		}
		steps = append(steps, m)
		want++
	}
	if len(steps) == 0 || steps[len(steps)-1].version != SchemaVersion {
		return nil
	}
	return steps
}

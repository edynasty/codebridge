package runtime

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	storev1 "github.com/edynasty/codebridge/schema/store/v1"
)

// Phase 1.6 Slice 2 — store v4 migration tests (design §11).

// buildV3Store creates a store at exactly schema v3 with legacy Slice 1
// browser state: per-session profile paths, a live session, an empty-selector
// browser grant and a pending browser approval.
func buildV3Store(t *testing.T, path string) {
	t.Helper()
	// A v3 store cannot be built with the runner (its list must end at the
	// binary's SchemaVersion), so apply v1-v3 by hand with the ledger rows a
	// v3 binary would have written, then seed legacy Slice 1 browser state.
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = db.Close() }()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatalf("ledger: %v", err)
	}
	steps := []struct {
		version int
		apply   func(*sql.Tx) error
	}{
		{version: 1, apply: func(tx *sql.Tx) error {
			if _, err := tx.Exec(storev1.SQL()); err != nil {
				return err
			}
			_, err := tx.Exec(`CREATE TABLE legacy_marker (msg TEXT NOT NULL)`)
			return err
		}},
		{version: 2, apply: schemaV2},
		{version: 3, apply: schemaV3},
	}
	for _, step := range steps {
		if err := step.apply(tx); err != nil {
			_ = tx.Rollback()
			t.Fatalf("apply v%d: %v", step.version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_version (version, applied_at) VALUES (?, ?)`,
			step.version, ms(time.Now())); err != nil {
			_ = tx.Rollback()
			t.Fatalf("ledger v%d: %v", step.version, err)
		}
	}
	now := ms(time.Now())
	seed := []string{
		`INSERT INTO sessions (id, caller_class, status, created_at, updated_at)
			VALUES ('ses_m', 'local_ui', 'open', ` + strconv.FormatInt(now, 10) + `, ` + strconv.FormatInt(now, 10) + `)`,
		`INSERT INTO browser_sessions (id, session_id, profile_path, state, pid, created_ms, updated_ms)
			VALUES ('bws_aaabbbcccdddeeefffaaabbb', 'ses_m', '/data/browser/profiles/bws_aaabbbcccdddeeefffaaabbb', 'active', 123, ` + strconv.FormatInt(now, 10) + `, ` + strconv.FormatInt(now, 10) + `)`,
		`INSERT INTO browser_sessions (id, session_id, profile_path, state, pid, created_ms, updated_ms)
			VALUES ('bws_zzz', 'ses_m', '/somewhere/else/unknown', 'closed', 0, ` + strconv.FormatInt(now, 10) + `, ` + strconv.FormatInt(now, 10) + `)`,
		`INSERT INTO grants (id, verb, selector, scope, session_id, channel, created_at)
			VALUES ('grt_legacy', 'browser.browse', '', 'always', 'ses_m', 'local_ui', ` + strconv.FormatInt(now, 10) + `)`,
		`INSERT INTO grants (id, verb, selector, scope, channel, created_at)
			VALUES ('grt_keep', 'browser.browse', '{"v":1,"profile_id":"bpr_00000000000000000000000000000001","site":"https://example.com:443"}', 'always', 'local_ui', ` + strconv.FormatInt(now, 10) + `)`,
		`INSERT INTO approvals (id, session_id, verb, selector, status, channel, requested_at)
			VALUES ('apr_pending', 'ses_m', 'browser.browse', '', 'pending', 'local_ui', ` + strconv.FormatInt(now, 10) + `)`,
	}
	for _, q := range seed {
		if _, err := tx.Exec(q); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed v3 store: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit v3 store: %v", err)
	}
}

// TestMigrateV4LegacyBrowserCutover proves the §11 cutover: legacy nonterminal
// sessions are terminated, recognized legacy profile dirs become retiring
// ephemeral profiles, unrecognized paths are quarantined (never deleted),
// empty-selector browser grants are revoked, pending browser approvals expire
// with journal events, and the selector version is persisted.
func TestMigrateV4LegacyBrowserCutover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	buildV3Store(t, path)

	s, err := Open(path)
	if err != nil {
		t.Fatalf("migrate to v4: %v", err)
	}
	defer func() { _ = s.Close() }()

	// Legacy nonterminal session is failed with daemon_restart; the terminal
	// one keeps its id for audit.
	sessions, err := s.ListBrowserSessions(true)
	if err != nil {
		t.Fatalf("ListBrowserSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions: %+v", sessions)
	}
	for _, session := range sessions {
		if session.ID == "bws_aaabbbcccdddeeefffaaabbb" && session.State != BrowserFailed {
			t.Fatalf("legacy nonterminal session state = %s, want failed", session.State)
		}
		if session.ID == "bws_zzz" && session.State != BrowserClosed {
			t.Fatalf("legacy terminal session state = %s, want closed (kept for audit)", session.State)
		}
		if session.ProfileID != "" && session.ProfileID != "bws_aaabbbcccdddeeefffaaabbb" {
			t.Fatalf("session %s profile = %q", session.ID, session.ProfileID)
		}
	}
	byID := map[string]BrowserSession{}
	for _, session := range sessions {
		byID[session.ID] = session
	}
	if got := byID["bws_zzz"]; got.Reason != "legacy_profile_quarantined" || got.ProfileID != "" {
		t.Fatalf("unrecognized profile session: %+v", got)
	}
	if got := byID["bws_aaabbbcccdddeeefffaaabbb"]; got.Reason != "daemon_restart" || got.ProfileID != "bws_aaabbbcccdddeeefffaaabbb" {
		t.Fatalf("recognized profile session: %+v", got)
	}

	// The legacy dir became a retiring ephemeral profile (never a durable
	// identity).
	profiles, err := s.ListBrowserProfiles("")
	if err != nil {
		t.Fatalf("ListBrowserProfiles: %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("profiles: %+v", profiles)
	}
	if profiles[0].ID != "bws_aaabbbcccdddeeefffaaabbb" || profiles[0].Kind != BrowserProfileEphemeral || profiles[0].Lifecycle != BrowserProfileDeleting {
		t.Fatalf("retired legacy profile: %+v", profiles[0])
	}

	// The empty-selector grant is revoked; the canonical selector grant is
	// untouched.
	var revoked int64
	if err := s.db.QueryRow(`SELECT revoked_at FROM grants WHERE id = 'grt_legacy'`).Scan(&revoked); err != nil {
		t.Fatalf("legacy grant: %v", err)
	}
	if revoked == 0 {
		t.Fatal("legacy empty-selector browser grant survived the migration")
	}
	if err := s.db.QueryRow(`SELECT revoked_at FROM grants WHERE id = 'grt_keep'`).Scan(&revoked); err != nil {
		t.Fatalf("kept grant: %v", err)
	}
	if revoked != 0 {
		t.Fatal("a canonical selector grant was wrongly revoked")
	}

	// The pending browser approval is expired with a policy.approval.expired
	// journal event.
	var status string
	if err := s.db.QueryRow(`SELECT status FROM approvals WHERE id = 'apr_pending'`).Scan(&status); err != nil {
		t.Fatalf("pending approval: %v", err)
	}
	if status != "expired" {
		t.Fatalf("pending approval status = %q, want expired", status)
	}
	expired := 0
	events, err := s.EventsForStream(StreamSession("ses_m"), 0, 0)
	if err != nil {
		t.Fatalf("EventsForStream: %v", err)
	}
	for _, ev := range events {
		if ev.Kind == EventApprovalExpired {
			expired++
		}
	}
	if expired != 1 {
		t.Fatalf("policy.approval.expired events = %d, want 1", expired)
	}

	// The selector version is persisted.
	version, err := s.PolicyMeta("selector_version")
	if err != nil {
		t.Fatalf("PolicyMeta: %v", err)
	}
	if version != "1" {
		t.Fatalf("selector_version = %q, want 1", version)
	}
}

// TestMigrateV4OwnershipIndexEnforced proves the partial unique index: a
// second nonterminal session cannot own the same profile.
func TestMigrateV4OwnershipIndexEnforced(t *testing.T) {
	s := openTemp(t)
	if _, err := s.CreateBrowserProfile(BrowserProfile{ID: "bpr_00000000000000000000000000000002", Kind: BrowserProfileEphemeral}); err != nil {
		t.Fatalf("CreateBrowserProfile: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_own1", SessionID: "ses_t", ProfileID: "bpr_00000000000000000000000000000002"}); err != nil {
		t.Fatalf("first session: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_own2", SessionID: "ses_t", ProfileID: "bpr_00000000000000000000000000000002"}); err == nil {
		t.Fatal("a second nonterminal owner was accepted")
	} else if err != ErrProfileBusy {
		t.Fatalf("second session error = %v, want ErrProfileBusy", err)
	}
	// After the owner closes, the profile is free again.
	if _, err := s.TransitionBrowserSession("bws_own1", BrowserClosed, ""); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_own3", SessionID: "ses_t", ProfileID: "bpr_00000000000000000000000000000002"}); err != nil {
		t.Fatalf("session after terminal owner: %v", err)
	}
}

// TestMigrateFreshStoreIsCurrent proves a fresh store lands at the binary's
// schema version with the v4 additions (ownership index) in place; later
// migrations add tables but never drop them.
func TestMigrateFreshStoreIsCurrent(t *testing.T) {
	s := openTemp(t)
	defer func() { _ = s.Close() }()
	var version int
	if err := s.db.QueryRow(`SELECT MAX(version) FROM schema_version`).Scan(&version); err != nil {
		t.Fatalf("ledger: %v", err)
	}
	if version != SchemaVersion {
		t.Fatalf("schema version = %d, want %d", version, SchemaVersion)
	}
	var idx int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_browser_sessions_profile_owner'`).Scan(&idx); err != nil {
		t.Fatalf("index: %v", err)
	}
	if idx != 1 {
		t.Fatal("the one-nonterminal-owner index is missing")
	}
}

func TestMigratedLegacyProfileRetirementCompletes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	buildV3Store(t, path)
	s := openAt(t, path)
	const id = "bws_aaabbbcccdddeeefffaaabbb"
	if _, err := s.TransitionBrowserProfile(id, BrowserProfileReady, "repair"); err == nil {
		t.Fatal("legacy profile became usable")
	}
	if _, err := s.CreateBrowserProfile(BrowserProfile{ID: id, Kind: BrowserProfileEphemeral}); err == nil {
		t.Fatal("legacy ID accepted for new profile creation")
	}
	if _, err := s.TransitionBrowserProfile(id, BrowserProfileUnavailable, "cleanup_failed"); err != nil {
		t.Fatalf("retain failed cleanup: %v", err)
	}
	if _, err := s.TransitionBrowserProfile(id, BrowserProfileDeleting, "retry"); err != nil {
		t.Fatalf("retry cleanup: %v", err)
	}
	if _, err := s.TransitionBrowserProfile(id, BrowserProfileDeleted, "startup_cleanup"); err != nil {
		t.Fatalf("complete cleanup: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openAt(t, path)
	profile, err := s.GetBrowserProfile(id)
	if err != nil || profile.Lifecycle != BrowserProfileDeleted {
		t.Fatalf("durable legacy retirement: %+v %v", profile, err)
	}
	var events int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'browser.profile.deleted'`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("deleted event count: %d %v", events, err)
	}
	if _, err := s.TransitionBrowserProfile(id, BrowserProfileReady, "repair"); err != nil {
		t.Fatalf("sticky deletion: %v", err)
	}
	profile, err = s.GetBrowserProfile(id)
	if err != nil || profile.Lifecycle != BrowserProfileDeleted {
		t.Fatalf("legacy profile resurrected: %+v %v", profile, err)
	}
}

package runtime

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func exactBrowseStatus(t *testing.T, s *Store) BrowseGrantStatus {
	t.Helper()
	page, err := s.BrowseGrantsStatus("", testNow)
	if err != nil || len(page.Grants) != 1 {
		t.Fatalf("exact discovery: %+v %v", page, err)
	}
	return page.Grants[0]
}

func TestBrowseGrantUnpinnedRetirementExactLifecycleAndIdempotency(t *testing.T) {
	for _, lifecycle := range []string{"open", "archived", "expired"} {
		t.Run(lifecycle, func(t *testing.T) {
			s, a, _ := delegateFixture(t)
			if lifecycle == "archived" {
				session, _ := s.GetSession("ses_t")
				session.Status = SessionArchived
				mustWrite(t, s, func(tx *Tx) error { return tx.PutSession(*session) })
			}
			at := testNow.Add(time.Second)
			if lifecycle == "expired" {
				at = testNow.Add(3 * time.Minute)
			}
			page, err := s.BrowseGrantsStatus("", at)
			if err != nil || len(page.Grants) != 1 {
				t.Fatalf("discovery lost remnants: %+v %v", page, err)
			}
			status := page.Grants[0]
			if lifecycle == "expired" && status.State != "expired" {
				t.Fatal("expired reported active")
			}
			if lifecycle == "archived" && status.SessionStatus != "archived" {
				t.Fatal("archive hidden")
			}
			for name, mutate := range map[string]func(*BrowseGrantTarget){
				"grant":   func(v *BrowseGrantTarget) { v.GrantID = "different" },
				"session": func(v *BrowseGrantTarget) { v.SessionID = "ses_other" },
				"project": func(v *BrowseGrantTarget) { v.ProjectID = "prj_other" },
				"profile": func(v *BrowseGrantTarget) { v.ProfileID = "bpr_ffffffffffffffffffffffffffffffff" },
				"site":    func(v *BrowseGrantTarget) { v.Site = "https://other.example:443" },
				"scope":   func(v *BrowseGrantTarget) { v.Scope = ScopeAlways },
				"channel": func(v *BrowseGrantTarget) { v.Channel = ApprovalRemoteHuman },
				"expiry":  func(v *BrowseGrantTarget) { v.ExpiresAt = v.ExpiresAt.Add(time.Second) },
				"created": func(v *BrowseGrantTarget) { v.CreatedAt = v.CreatedAt.Add(time.Second) },
			} {
				t.Run(name, func(t *testing.T) {
					bad := status.Target
					mutate(&bad)
					if _, err := s.RevokeBrowseGrant(bad, nil, at); err == nil {
						t.Fatal("mismatched exact confirmation accepted")
					}
				})
			}
			out, err := s.RevokeBrowseGrant(status.Target, nil, at)
			if err != nil || !out.Revoked || len(out.AffectedRunIDs) != 0 || out.CleanupComplete {
				t.Fatalf("unpinned: %+v %v", out, err)
			}
			head, _ := s.JournalHead()
			if _, err := s.RevokeBrowseGrant(status.Target, nil, at.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			after, _ := s.JournalHead()
			if head != after {
				t.Fatal("repeat retirement duplicated audit")
			}
			events, err := s.EventsForStream(StreamSession("ses_t"), 0, 100)
			if err != nil || len(events) != 1 || events[0].Kind != "policy.grant.revoked" {
				t.Fatalf("missing exact audit: %+v %v", events, err)
			}
			if _, err := s.RevokeDelegateGrant("run_fabricated", a.Grants[0].ID, at); !errors.Is(err, ErrNotFound) {
				t.Fatal("legacy pinned control broadened", err)
			}
		})
	}
}

func TestBrowseGrantStaleFanoutAtomicJournalAndRegrant(t *testing.T) {
	s, a, r := delegateFixture(t)
	status := exactBrowseStatus(t, s)
	admitDelegate(t, s, r)
	if _, err := s.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatal("stale impact accepted", err)
	}
	status = exactBrowseStatus(t, s)
	if !reflect.DeepEqual(status.AffectedRunIDs, []string{r.ID}) {
		t.Fatal("queued Run missing")
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_exact_retirement BEFORE INSERT ON events WHEN NEW.kind='run.cancel_requested' BEGIN SELECT RAISE(ABORT,'isolated journal failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow); err == nil {
		t.Fatal("partial transaction acknowledged")
	}
	g, _ := s.GetGrant(status.Target.GrantID)
	stored, _ := s.GetRun(r.ID)
	if !g.RevokedAt.IsZero() || !stored.CancelRequestedAt.IsZero() {
		t.Fatal("partial retirement committed")
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_exact_retirement`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow); err != nil {
		t.Fatal(err)
	}
	g.ID = "grant_replacement"
	g.RevokedAt = time.Time{}
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(*g) })
	if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatal("replacement resurrected original snapshot", err)
	}
	replay, reused, err := s.AdmitRun(r)
	if err != nil || !reused || replay.ID != r.ID || replay.AuthorityDescriptor != r.AuthorityDescriptor {
		t.Fatal("replay repinned", err)
	}
	a.Grants[0].ID = g.ID
	newRun := delegateRun(t, a, "run_regrant")
	admitDelegate(t, s, newRun)
	original, _ := s.GetGrant(status.Target.GrantID)
	replacement, _ := s.GetGrant(g.ID)
	if original.RevokedAt.IsZero() || !replacement.RevokedAt.IsZero() {
		t.Fatal("regrant substituted retirement identity")
	}
}

func TestBrowseGrantConcurrentAdmissionRetirementSerializes(t *testing.T) {
	s, a, r := delegateFixture(t)
	status := exactBrowseStatus(t, s)
	var wg sync.WaitGroup
	wg.Add(2)
	var admissionErr, revokeErr error
	go func() { defer wg.Done(); _, _, admissionErr = s.AdmitRun(r) }()
	go func() {
		defer wg.Done()
		_, revokeErr = s.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow)
	}()
	wg.Wait()
	if revokeErr != nil { // Admission won; confirmation must be refreshed, never silently widened.
		if !errors.Is(revokeErr, ErrRunConflict) {
			t.Fatal(revokeErr)
		}
		status = exactBrowseStatus(t, s)
		if _, err := s.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow); err != nil {
			t.Fatal(err)
		}
	}
	if admissionErr == nil {
		stored, _ := s.GetRun(r.ID)
		if stored.CancelRequestedAt.IsZero() {
			t.Fatal("admitted queued Run escaped atomic fanout")
		}
	} else if !errors.Is(admissionErr, ErrRunConflict) {
		t.Fatal(admissionErr)
	}
	if _, _, err := s.AdmitRun(delegateRun(t, a, "run_after_revoke")); !errors.Is(err, ErrRunConflict) {
		t.Fatal("post-retirement admission accepted", err)
	}
}

func TestBrowseGrantArchiveMonotonicAndBoundedDiscovery(t *testing.T) {
	s, a, r := delegateFixture(t)
	g, _ := s.GetGrant(a.Grants[0].ID)
	g.Scope = ScopeSession
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(*g) })
	a.Grants[0].Scope = ScopeSession
	r = delegateRun(t, a, r.ID)
	admitDelegate(t, s, r)
	legacy := *g
	legacy.ID = "grant_legacy"
	legacy.Verb = VerbFilesystemRead
	legacy.Selector = "legacy-file-selector"
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(legacy) })
	session, _ := s.GetSession("ses_t")
	session.Status = SessionArchived
	mustWrite(t, s, func(tx *Tx) error { return tx.PutSession(*session) })
	session.Status = SessionOpen
	mustWrite(t, s, func(tx *Tx) error { return tx.PutSession(*session) })
	stored, _ := s.GetRun(r.ID)
	retired, _ := s.GetGrant(g.ID)
	old, _ := s.GetGrant(legacy.ID)
	if stored.CancelRequestedAt.IsZero() || retired.RevokedAt.IsZero() || !old.RevokedAt.IsZero() {
		t.Fatal("archive revived browse or changed legacy permission")
	}
	if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatal("reopen revived original authority")
	}
	for i := range 105 {
		copy := *g
		copy.ID = fmt.Sprintf("grant_paged_%03d", i)
		mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(copy) })
	}
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := s.BrowseGrantsStatus(cursor, testNow)
		if err != nil || len(page.Grants) > 100 {
			t.Fatal("unbounded page", err)
		}
		for _, entry := range page.Grants {
			if seen[entry.Target.GrantID] {
				t.Fatal("duplicate cursor row")
			}
			seen[entry.Target.GrantID] = true
		}
		if !page.HasMore {
			break
		}
		if page.NextAfter == cursor {
			t.Fatal("cursor did not advance")
		}
		cursor = page.NextAfter
	}
	if len(seen) != 106 {
		t.Fatal("retirement discovery dropped grant", len(seen))
	}
}

func TestSessionArchiveSurfacesPostCommitCleanupUnknown(t *testing.T) {
	s, a, r := delegateFixture(t)
	g, _ := s.GetGrant(a.Grants[0].ID)
	g.Scope = ScopeSession
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(*g) })
	a.Grants[0].Scope = ScopeSession
	r = delegateRun(t, a, r.ID)
	admitDelegate(t, s, r)

	var notified []string
	s.SetSessionCloseHandler(func(ids []string) error {
		notified = append(notified, ids...)
		return errors.New("isolated drain failure")
	})
	session, _ := s.GetSession("ses_t")
	session.Status = SessionArchived
	err := s.Update(func(tx *Tx) error { return tx.PutSession(*session) })
	if !errors.Is(err, ErrPostCommitCleanup) {
		t.Fatal("committed cleanup uncertainty was hidden", err)
	}
	if !reflect.DeepEqual(notified, []string{r.ID}) {
		t.Fatal("post-commit cleanup received wrong Runs", notified)
	}
	stored, _ := s.GetRun(r.ID)
	retired, _ := s.GetGrant(g.ID)
	archived, _ := s.GetSession(session.ID)
	if stored.CancelRequestedAt.IsZero() || retired.RevokedAt.IsZero() || archived.Status != SessionArchived {
		t.Fatal("cleanup failure rolled back durable authority termination")
	}
}

func TestBrowseGrantUnsupportedCandidatesRemainVisibleAndNonActionable(t *testing.T) {
	s, a, _ := delegateFixture(t)
	original, _ := s.GetGrant(a.Grants[0].ID)
	bound := delegateRun(t, a, "run_bound")
	bound.Role = ""
	mustWrite(t, s, func(tx *Tx) error { return tx.PutRun(bound) })
	for _, spec := range []struct {
		id              string
		scope           GrantScope
		verb            Verb
		selector, runID string
	}{
		{"grant_wildcard", ScopeSession, VerbBrowserBrowse, "*", ""},
		{"grant_once", ScopeOnce, VerbBrowserBrowse, original.Selector, ""},
		{"grant_run_bound", ScopeSession, VerbBrowserBrowse, original.Selector, "run_bound"},
		{"grant_secret", ScopeSession, VerbSecretRead, "sec_not_browser", ""},
	} {
		g := *original
		g.ID, g.Scope, g.Verb, g.Selector, g.RunID = spec.id, spec.scope, spec.verb, spec.selector, spec.runID
		mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(g) })
		fake := BrowseGrantTarget{GrantID: g.ID, SessionID: g.SessionID, ProjectID: g.ProjectID, ProfileID: a.ProfileID, Site: a.Site, Scope: g.Scope, Channel: g.Channel, CreatedAt: g.CreatedAt, ExpiresAt: g.ExpiresAt}
		if _, err := s.RevokeBrowseGrant(fake, nil, testNow); !errors.Is(err, ErrRunConflict) {
			t.Fatal("generic authority revoke accepted", g.ID, err)
		}
	}
	page, err := s.BrowseGrantsStatus("", testNow)
	if err != nil || len(page.Grants) != 1 || page.UnsupportedCount != 3 {
		t.Fatalf("unsupported authority hidden: %+v %v", page, err)
	}
	for _, id := range []string{"grant_wildcard", "grant_once", "grant_run_bound", "grant_secret"} {
		g, _ := s.GetGrant(id)
		if !g.RevokedAt.IsZero() {
			t.Fatal("legacy permission changed", id)
		}
	}
}

func TestBrowseGrantRetirementSurvivesStoreReopenAndOldReplay(t *testing.T) {
	s, _, r := delegateFixture(t)
	admitDelegate(t, s, r)
	status := exactBrowseStatus(t, s)
	if _, err := s.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishRun(r.ID, RunCancelled, RunResult{}, "", testNow.Add(time.Second), false); err != nil {
		t.Fatal(err)
	}
	head, _ := s.JournalHead()
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.now = func() time.Time { return testNow.Add(2 * time.Second) }
	replay, reused, err := reopened.AdmitRun(r)
	if err != nil || !reused || replay.ID != r.ID || replay.Status != RunCancelled || replay.AuthorityDescriptor != r.AuthorityDescriptor {
		t.Fatal("recovery replay resurrected Run", err)
	}
	if err := reopened.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow.Add(2*time.Second)); !errors.Is(err, ErrRunConflict) {
		t.Fatal("recovery revived grant", err)
	}
	// Repeating the original request after its impact drained is still exact and
	// idempotent; it neither needs nor fabricates a fresh Run pin.
	if _, err := reopened.RevokeBrowseGrant(status.Target, status.AffectedRunIDs, testNow.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	after, _ := reopened.JournalHead()
	if head != after {
		t.Fatal("recovery retry duplicated audit")
	}
}

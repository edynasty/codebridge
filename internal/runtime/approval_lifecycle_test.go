package runtime

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fixedLifecycleClock(at time.Time) func() time.Time { return func() time.Time { return at } }

func lifecycleRequest(t *testing.T, s *Store, id string, channel ApprovalChannel) Approval {
	t.Helper()
	a := Approval{ID: id, SessionID: "ses_t", ProjectID: "prj_t", Verb: VerbAgentStart, Selector: "exact-agent", Status: ApprovalPending, Channel: channel, RequestedAt: testNow}
	mustWrite(t, s, func(tx *Tx) error { return tx.PutApproval(a) })
	return a
}

func lifecycleAllow(t *testing.T, s *Store, id string) Grant {
	t.Helper()
	a := lifecycleRequest(t, s, id, ApprovalLocalUI)
	a.Status = ApprovalApproved
	g := Grant{ID: "grant-" + id, Scope: ScopeOnce, Channel: ApprovalLocalUI, ExpiresAt: testNow.Add(ApprovalOnceTTL)}
	if _, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(testNow), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetGrant(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	return *stored
}

func grantEventCount(t *testing.T, s *Store, id string) int {
	t.Helper()
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE kind LIKE 'policy.grant.%' AND json_extract(payload,'$.grant_id') = ?`, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func failLifecycleAudit(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`CREATE TRIGGER reject_policy_audit BEFORE INSERT ON events WHEN NEW.kind LIKE 'policy.%' BEGIN SELECT RAISE(ABORT,'injected audit failure'); END`); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalDecisionExactDeadlineAndCanonicalIdentity(t *testing.T) {
	for _, delta := range []time.Duration{-time.Millisecond, 0, time.Millisecond} {
		t.Run(delta.String(), func(t *testing.T) {
			s := openTemp(t)
			seedGraph(t, s)
			a := lifecycleRequest(t, s, "approval-deadline", ApprovalRemoteHuman)
			at := testNow.Add(10*time.Minute + delta)
			a.Status, a.Channel, a.Verb, a.Selector, a.SessionID = ApprovalApproved, ApprovalLocalUI, VerbSecretRead, "wrong", "ses_missing"
			g := Grant{ID: "grant-deadline", Scope: ScopeOnce, Channel: ApprovalLocalUI, ExpiresAt: at.Add(ApprovalOnceTTL)}
			out, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(at), 10*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if delta >= 0 {
				if out.Status != ApprovalExpired {
					t.Fatalf("deadline status: %+v", out)
				}
				if _, err := s.GetGrant(g.ID); err == nil {
					t.Fatal("expired decision granted")
				}
				var n int
				if err := s.db.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'policy.approval.expired'`).Scan(&n); err != nil || n != 1 {
					t.Fatalf("expiry audit: %d %v", n, err)
				}
			} else {
				stored, err := s.GetGrant(g.ID)
				if err != nil {
					t.Fatal(err)
				}
				if stored.Verb != VerbAgentStart || stored.Selector != "exact-agent" || stored.SessionID != "ses_t" {
					t.Fatalf("caller replaced identity: %+v", stored)
				}
				if out.Channel != ApprovalRemoteHuman {
					t.Fatal("request route overwritten")
				}
			}
		})
	}
}

func TestApprovalDecisionTransactionCeilingsAndTTL(t *testing.T) {
	for _, spec := range []struct {
		name   string
		scope  GrantScope
		expiry time.Duration
		verb   Verb
		want   string
	}{
		{"scope", ScopeAlways, ApprovalOnceTTL, VerbAgentStart, "approval_scope_widening"},
		{"verb", ScopeOnce, ApprovalOnceTTL, VerbSecretRead, "approval_verb_forbidden"},
	} {
		t.Run(spec.name, func(t *testing.T) {
			s := openTemp(t)
			seedGraph(t, s)
			a := lifecycleRequest(t, s, "approval-ceiling", ApprovalRemoteHuman)
			if spec.verb != a.Verb {
				a.Verb = spec.verb
				mustWrite(t, s, func(tx *Tx) error { return tx.PutApproval(a) })
			}
			a.Status, a.Channel = ApprovalApproved, ApprovalLocalUI
			g := Grant{ID: "grant-ceiling", Scope: spec.scope, Channel: ApprovalLocalUI, ExpiresAt: testNow.Add(spec.expiry)}
			if _, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(testNow), 10*time.Minute); err == nil || !strings.Contains(err.Error(), spec.want) {
				t.Fatalf("want %s: %v", spec.want, err)
			}
			original, err := s.GetApproval(a.ID)
			if err != nil || original.Status != ApprovalPending {
				t.Fatalf("changed refused request: %+v %v", original, err)
			}
		})
	}
}

func TestApprovalDecisionRaceAndAuditRollback(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	a := lifecycleRequest(t, s, "approval-race", ApprovalLocalUI)
	a.Status = ApprovalApproved
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g := Grant{ID: fmt.Sprintf("grant-race-%d", i), Scope: ScopeOnce, Channel: ApprovalLocalUI, ExpiresAt: testNow.Add(ApprovalOnceTTL)}
			_, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(testNow), 10*time.Minute)
			if err == nil {
				won.Add(1)
			} else if !strings.Contains(err.Error(), "approval_not_pending") {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("decisions won %d", won.Load())
	}
	a = lifecycleRequest(t, s, "approval-rollback", ApprovalLocalUI)
	a.Status = ApprovalApproved
	failLifecycleAudit(t, s)
	g := Grant{ID: "grant-rollback", Scope: ScopeOnce, Channel: ApprovalLocalUI, ExpiresAt: testNow.Add(ApprovalOnceTTL)}
	if _, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(testNow), 10*time.Minute); err == nil {
		t.Fatal("audit failure accepted")
	}
	original, err := s.GetApproval(a.ID)
	if err != nil || original.Status != ApprovalPending || !original.DecidedAt.IsZero() {
		t.Fatalf("decision rollback: %+v %v", original, err)
	}
	if _, err := s.GetGrant(g.ID); err == nil {
		t.Fatal("grant survived audit rollback")
	}
	if _, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(testNow.Add(10*time.Minute)), 10*time.Minute); err == nil {
		t.Fatal("expiry audit failure accepted")
	}
	original, _ = s.GetApproval(a.ID)
	if original.Status != ApprovalPending {
		t.Fatal("expiry state escaped rollback")
	}
}

func TestApprovalOnceEveryConsumptionPath(t *testing.T) {
	paths := map[string]func(*Store, Grant, time.Time) (*Grant, error){
		"generic": func(s *Store, g Grant, at time.Time) (*Grant, error) {
			return s.ConsumeGrant(g.Verb, g.Selector, g.SessionID, at)
		},
		"exact": func(s *Store, g Grant, at time.Time) (*Grant, error) {
			return s.ConsumeExactGrant(g.Verb, g.Selector, g.SessionID, g.ProjectID, "", at)
		},
		"browser": func(s *Store, g Grant, at time.Time) (*Grant, error) {
			return s.ConsumeBrowserGrant(g.Verb, g.SessionID, g.ProjectID, []string{g.Selector}, at)
		},
	}
	for name, consume := range paths {
		t.Run(name, func(t *testing.T) {
			for _, ending := range []string{"consume", "expiry", "legacy", "session", "audit"} {
				t.Run(ending, func(t *testing.T) {
					s := openTemp(t)
					seedGraph(t, s)
					g := lifecycleAllow(t, s, "approval-path")
					at := testNow
					if ending == "expiry" {
						at = g.ExpiresAt
					}
					if ending == "legacy" {
						if _, err := s.db.Exec(`UPDATE grants SET expires_at = 0 WHERE id = ?`, g.ID); err != nil {
							t.Fatal(err)
						}
					}
					if ending == "session" {
						session, _ := s.GetSession(g.SessionID)
						session.Status = SessionArchived
						mustWrite(t, s, func(tx *Tx) error { return tx.PutSession(*session) })
					}
					if ending == "audit" {
						failLifecycleAudit(t, s)
					}
					out, err := consume(s, g, at)
					if ending == "audit" {
						if err == nil || out != nil {
							t.Fatalf("failed audit admitted: %+v %v", out, err)
						}
						stored, _ := s.GetGrant(g.ID)
						if !stored.RevokedAt.IsZero() {
							t.Fatal("tombstone escaped rollback")
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if (out != nil) != (ending == "consume") {
						t.Fatalf("%s admitted %+v", ending, out)
					}
					if again, err := consume(s, g, at); err != nil || again != nil {
						t.Fatalf("second admission %+v %v", again, err)
					}
					if n := grantEventCount(t, s, g.ID); n != 1 {
						t.Fatalf("terminal audits %d", n)
					}
					// A schema-6 reader sees the old expiry/revoked_at predicate as closed.
					var oldReaderLive int
					if err := s.db.QueryRow(`SELECT COUNT(*) FROM grants WHERE id = ? AND revoked_at = 0 AND (expires_at = 0 OR expires_at > ?)`, g.ID, ms(at)).Scan(&oldReaderLive); err != nil || oldReaderLive != 0 {
						t.Fatalf("old reader: %d %v", oldReaderLive, err)
					}
				})
			}
		})
	}
}

func TestApprovalOnceRevokeConsumeRaceAndBinding(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	g := lifecycleAllow(t, s, "approval-revoke")
	if _, err := s.RevokeApprovalGrant(g.ID, "wrong", testNow); err == nil {
		t.Fatal("cross approval revoke")
	}
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutSession(Session{ID: "ses_other", CallerClass: CallerLocalUI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow})
	})
	if out, err := s.ConsumeExactGrant(g.Verb, g.Selector, "ses_other", g.ProjectID, "", testNow); err != nil || out != nil {
		t.Fatalf("cross session: %+v %v", out, err)
	}
	var consumed atomic.Bool
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		out, err := s.ConsumeGrant(g.Verb, g.Selector, g.SessionID, testNow)
		if err != nil {
			t.Error(err)
		}
		consumed.Store(out != nil)
	}()
	go func() {
		defer wg.Done()
		if _, err := s.RevokeApprovalGrant(g.ID, g.ApprovalID, testNow); err != nil {
			t.Error(err)
		}
	}()
	wg.Wait()
	out, err := s.RevokeApprovalGrant(g.ID, g.ApprovalID, testNow.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	want := "revoked"
	if consumed.Load() {
		want = "consumed"
	}
	if out.State != want {
		t.Fatalf("state %s want %s", out.State, want)
	}
	if n := grantEventCount(t, s, g.ID); n != 1 {
		t.Fatalf("race audit count %d", n)
	}
	g.RevokedAt = time.Time{}
	g.ExpiresAt = testNow.Add(24 * time.Hour)
	g.Scope = ScopeAlways
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(g) })
	stored, _ := s.GetGrant(g.ID)
	if stored.RevokedAt.IsZero() || stored.Scope != ScopeOnce || !stored.ExpiresAt.Equal(testNow.Add(ApprovalOnceTTL)) {
		t.Fatalf("terminal resurrected: %+v", stored)
	}
}

func TestApprovalReusableGrantStatusAndExactRevoke(t *testing.T) {
	for _, scope := range []GrantScope{ScopeSession} {
		t.Run(string(scope), func(t *testing.T) {
			s := openTemp(t)
			seedGraph(t, s)
			approval := Approval{ID: "approval-reusable-" + string(scope), SessionID: "ses_t", ProjectID: "prj_t",
				Verb: VerbBrowserBrowse, Selector: `{"v":1,"profile_id":"bpr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","site":"https://exact.test:443"}`,
				Status: ApprovalPending, Channel: ApprovalLocalUI, RequestedAt: testNow}
			mustWrite(t, s, func(tx *Tx) error { return tx.PutApproval(approval) })
			approval.Status = ApprovalApproved
			grant := Grant{ID: "grant-" + approval.ID, Scope: scope, Channel: ApprovalLocalUI}
			if scope == ScopeSession {
				grant.ExpiresAt = testNow.Add(time.Hour)
			} else {
				grant.ExpiresAt = time.Time{}
			}
			if _, err := s.DecideApproval(approval, &grant, nil, fixedLifecycleClock(testNow), 10*time.Minute); err != nil {
				t.Fatal(err)
			}
			rows, err := s.ListApprovalGrants(testNow.Add(time.Second), 20)
			if err != nil || len(rows) != 1 || rows[0].ID != grant.ID || rows[0].State != "live" {
				t.Fatalf("live reusable status: %+v %v", rows, err)
			}
			if !rows[0].ExpiresAt.Equal(grant.ExpiresAt) {
				t.Fatalf("session deadline changed: %+v", rows[0])
			}
			if _, err := s.RevokeApprovalGrant(grant.ID, "wrong", testNow.Add(2*time.Second)); err == nil {
				t.Fatal("cross-approval reusable revoke succeeded")
			}
			ended, err := s.RevokeApprovalGrant(grant.ID, approval.ID, testNow.Add(3*time.Second))
			if err != nil || ended.State != "revoked" || ended.EndReason != "user_revoke" {
				t.Fatalf("reusable revoke: %+v %v", ended, err)
			}
			live, err := s.LiveGrantsAt(grant.Verb, grant.Selector, grant.SessionID, testNow.Add(4*time.Second))
			if err != nil || len(live) != 0 {
				t.Fatalf("revoked reusable grant remained live: %+v %v", live, err)
			}
		})
	}
}

func TestApprovalOnceStartupSessionAndRevokeRollback(t *testing.T) {
	for _, operation := range []string{"startup", "session", "revoke", "expiry"} {
		t.Run(operation, func(t *testing.T) {
			s := openTemp(t)
			seedGraph(t, s)
			g := lifecycleAllow(t, s, "approval-failure")
			pending := lifecycleRequest(t, s, "approval-pending", ApprovalLocalUI)
			failLifecycleAudit(t, s)
			var err error
			switch operation {
			case "startup":
				err = s.InitializeApprovalLifecycle(testNow)
			case "session":
				session, _ := s.GetSession(g.SessionID)
				session.Status = SessionArchived
				err = s.Update(func(tx *Tx) error { return tx.PutSession(*session) })
			case "revoke":
				_, err = s.RevokeApprovalGrant(g.ID, g.ApprovalID, testNow)
			case "expiry":
				_, err = s.ListApprovalGrants(g.ExpiresAt, 20)
			}
			if err == nil {
				t.Fatal("audit failure swallowed")
			}
			stored, _ := s.GetGrant(g.ID)
			if !stored.RevokedAt.IsZero() {
				t.Fatal("grant changed on failure")
			}
			session, _ := s.GetSession(g.SessionID)
			if session.Status != SessionOpen {
				t.Fatal("archive escaped rollback")
			}
			a, _ := s.GetApproval(pending.ID)
			if a.Status != ApprovalPending {
				t.Fatal("startup pending escaped rollback")
			}
			if operation == "expiry" {
				live, err := s.LiveGrantsAt(g.Verb, g.Selector, g.SessionID, g.ExpiresAt)
				if err != nil || len(live) != 0 {
					t.Fatal("expired audit rollback reopened authority")
				}
			}
		})
	}
	s := openTemp(t)
	seedGraph(t, s)
	legacy := lifecycleAllow(t, s, "approval-legacy")
	finite := lifecycleAllow(t, s, "approval-finite")
	lifecycleRequest(t, s, "approval-startup-pending", ApprovalLocalUI)
	if _, err := s.db.Exec(`UPDATE grants SET expires_at = 0 WHERE id = ?`, legacy.ID); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutGrant(Grant{ID: "unrelated-project", Verb: VerbSecretRead, Selector: "credential", Scope: ScopeProject, ProjectID: "prj_t", Channel: ApprovalLocalUI, CreatedAt: testNow})
	})
	if err := s.InitializeApprovalLifecycle(testNow); err != nil {
		t.Fatal(err)
	}
	for _, g := range []Grant{legacy, finite} {
		out, err := s.RevokeApprovalGrant(g.ID, g.ApprovalID, testNow)
		if err != nil || out.State != "invalidated" {
			t.Fatalf("startup state %+v %v", out, err)
		}
		if grantEventCount(t, s, g.ID) != 1 {
			t.Fatal("startup repeated audit")
		}
	}
	unrelated, _ := s.GetGrant("unrelated-project")
	if !unrelated.RevokedAt.IsZero() {
		t.Fatal("startup revoked unrelated authority")
	}
	if err := s.InitializeApprovalLifecycle(testNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalDecisionClockRunsAfterWriteLock(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	a := lifecycleRequest(t, s, "approval-lock", ApprovalLocalUI)
	a.Status = ApprovalApproved
	locked, release := make(chan struct{}), make(chan struct{})
	blocker := make(chan error, 1)
	go func() { blocker <- s.Update(func(tx *Tx) error { close(locked); <-release; return nil }) }()
	<-locked
	var clockCalls atomic.Int32
	clock := func() time.Time { clockCalls.Add(1); return testNow.Add(10 * time.Minute) }
	result := make(chan error, 1)
	go func() {
		g := Grant{ID: "grant-lock", Scope: ScopeOnce, Channel: ApprovalLocalUI}
		out, err := s.DecideApproval(a, &g, nil, clock, 10*time.Minute)
		if err == nil && out.Status != ApprovalExpired {
			err = fmt.Errorf("stale decision admitted: %+v", out)
		}
		result <- err
	}()
	if clockCalls.Load() != 0 {
		t.Fatal("clock ran before lock acquisition")
	}
	close(release)
	if err := <-blocker; err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if clockCalls.Load() != 1 {
		t.Fatalf("clock calls %d", clockCalls.Load())
	}
	if _, err := s.GetGrant("grant-lock"); err == nil {
		t.Fatal("lock-waiting decision granted")
	}
}

func TestApprovalDecisionCanonicalTTLAndClosedSession(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	a := lifecycleRequest(t, s, "approval-canonical-ttl", ApprovalLocalUI)
	a.Status = ApprovalApproved
	g := Grant{ID: "grant-canonical-ttl", Scope: ScopeOnce, Channel: ApprovalLocalUI, ExpiresAt: testNow.Add(24 * time.Hour)}
	acquired := testNow.Add(time.Minute)
	if _, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(acquired), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	stored, _ := s.GetGrant(g.ID)
	if !stored.CreatedAt.Equal(acquired) || !stored.ExpiresAt.Equal(acquired.Add(ApprovalOnceTTL)) {
		t.Fatalf("noncanonical window %+v", stored)
	}
	closed := lifecycleRequest(t, s, "approval-closed", ApprovalLocalUI)
	closed.Status = ApprovalApproved
	if _, err := s.db.Exec(`UPDATE sessions SET status = 'archived' WHERE id = 'ses_t'`); err != nil {
		t.Fatal(err)
	}
	g.ID = "grant-closed"
	if _, err := s.DecideApproval(closed, &g, nil, fixedLifecycleClock(acquired), 10*time.Minute); err == nil || !strings.Contains(err.Error(), "approval_session_closed") {
		t.Fatalf("closed Session allowed: %v", err)
	}
}

func TestEveryAdmissionRejectsRawArchivedRequestSession(t *testing.T) {
	for _, path := range []string{"generic", "exact", "browser"} {
		for _, scope := range []GrantScope{ScopeOnce, ScopeSession, ScopeProject, ScopeAlways} {
			t.Run(path+"/"+string(scope), func(t *testing.T) {
				s := openTemp(t)
				seedGraph(t, s)
				mustWrite(t, s, func(tx *Tx) error {
					return tx.PutGrant(Grant{ID: "grant-archived", Verb: VerbAgentStart, Selector: "agent", Scope: scope, SessionID: "ses_t", ProjectID: "prj_t", Channel: ApprovalLocalUI, CreatedAt: testNow})
				})
				if _, err := s.db.Exec(`UPDATE sessions SET status = 'archived' WHERE id = 'ses_t'`); err != nil {
					t.Fatal(err)
				}
				var out *Grant
				var err error
				switch path {
				case "generic":
					out, err = s.ConsumeGrant(VerbAgentStart, "agent", "ses_t", testNow)
				case "exact":
					out, err = s.ConsumeExactGrant(VerbAgentStart, "agent", "ses_t", "prj_t", "", testNow)
				case "browser":
					out, err = s.ConsumeBrowserGrant(VerbAgentStart, "ses_t", "prj_t", []string{"agent"}, testNow)
				}
				if err != nil || out != nil {
					t.Fatalf("archived admission %+v %v", out, err)
				}
			})
		}
	}
}

func TestLegacyOnceCannotEnterAfterAuditRollback(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	g := lifecycleAllow(t, s, "approval-legacy-audit")
	if _, err := s.db.Exec(`UPDATE grants SET expires_at = 0 WHERE id = ?`, g.ID); err != nil {
		t.Fatal(err)
	}
	failLifecycleAudit(t, s)
	for _, consume := range []func() (*Grant, error){func() (*Grant, error) { return s.ConsumeGrant(g.Verb, g.Selector, g.SessionID, testNow) }, func() (*Grant, error) {
		return s.ConsumeExactGrant(g.Verb, g.Selector, g.SessionID, g.ProjectID, "", testNow)
	}, func() (*Grant, error) {
		return s.ConsumeBrowserGrant(g.Verb, g.SessionID, g.ProjectID, []string{g.Selector}, testNow)
	}} {
		if out, err := consume(); err == nil || out != nil {
			t.Fatalf("legacy entered %+v %v", out, err)
		}
	}
	stored, _ := s.GetGrant(g.ID)
	if !stored.RevokedAt.IsZero() || !stored.ExpiresAt.IsZero() {
		t.Fatal("legacy failure mutated fields")
	}
	if live, err := s.LiveGrantsAt(g.Verb, g.Selector, g.SessionID, testNow); err != nil || len(live) != 0 {
		t.Fatalf("legacy lookup %+v %v", live, err)
	}
	if live, err := s.LiveBrowserGrants(g.Verb, g.SessionID, g.ProjectID, []string{g.Selector}, testNow); err != nil || len(live) != 0 {
		t.Fatalf("legacy browser lookup %+v %v", live, err)
	}
}

func TestApprovalStatusBoundsHistoryAndPreservesUnknownOrigin(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	first := lifecycleAllow(t, s, "approval-ended-first")
	second := lifecycleAllow(t, s, "approval-ended-second")
	live := lifecycleAllow(t, s, "approval-still-live")
	if _, err := s.RevokeApprovalGrant(first.ID, first.ApprovalID, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevokeApprovalGrant(second.ID, second.ApprovalID, testNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListApprovalGrants(testNow.Add(2*time.Second), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("history not bounded: %+v", rows)
	}
	foundLive, foundRecent := false, false
	for _, row := range rows {
		foundLive = foundLive || row.ID == live.ID
		foundRecent = foundRecent || row.ID == second.ID
		if row.RequestChannel != "local_ui" {
			t.Fatal("new request origin lost")
		}
	}
	if !foundLive || !foundRecent {
		t.Fatalf("wrong status rows %+v", rows)
	}
	// Historical terminal rows do not prove their original request route.
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutApproval(Approval{ID: "approval-historical", SessionID: "ses_t", Verb: VerbAgentStart, Selector: "agent", Status: ApprovalApproved, Channel: ApprovalLocalUI, RequestedAt: testNow}); err != nil {
			return err
		}
		return tx.PutGrant(Grant{ID: "grant-historical", ApprovalID: "approval-historical", SessionID: "ses_t", Verb: VerbAgentStart, Selector: "agent", Scope: ScopeOnce, Channel: ApprovalLocalUI, CreatedAt: testNow, ExpiresAt: testNow.Add(ApprovalOnceTTL), RevokedAt: testNow})
	})
	historical, err := s.RevokeApprovalGrant("grant-historical", "approval-historical", testNow)
	if err != nil {
		t.Fatal(err)
	}
	if historical.RequestChannel != "unknown" || historical.EndReason != "historical_terminal" {
		t.Fatalf("guessed historical metadata %+v", historical)
	}
}

func TestApprovalOnceAcquisitionWaitDoesNotExtendWindow(t *testing.T) {
	for _, path := range []string{"generic", "exact", "browser", "revoke"} {
		t.Run(path, func(t *testing.T) {
			s := openTemp(t)
			seedGraph(t, s)
			g := lifecycleAllow(t, s, "approval-wait")
			locked, release := make(chan struct{}), make(chan struct{})
			blocker := make(chan error, 1)
			go func() { blocker <- s.Update(func(tx *Tx) error { close(locked); <-release; return nil }) }()
			<-locked
			sampled := make(chan struct{})
			var calls atomic.Int32
			s.now = func() time.Time {
				if calls.Add(1) == 1 {
					close(sampled)
					return testNow
				}
				return g.ExpiresAt
			}
			result := make(chan error, 1)
			go func() {
				var out *Grant
				var err error
				switch path {
				case "generic":
					out, err = s.ConsumeGrant(g.Verb, g.Selector, g.SessionID, testNow)
				case "exact":
					out, err = s.ConsumeExactGrant(g.Verb, g.Selector, g.SessionID, g.ProjectID, "", testNow)
				case "browser":
					out, err = s.ConsumeBrowserGrant(g.Verb, g.SessionID, g.ProjectID, []string{g.Selector}, testNow)
				case "revoke":
					var status ApprovalGrant
					status, err = s.RevokeApprovalGrant(g.ID, g.ApprovalID, testNow)
					if err == nil && status.State != "expired" {
						err = fmt.Errorf("late revoke claimed %s", status.State)
					}
				}
				if out != nil {
					err = fmt.Errorf("wait extended window: %+v", out)
				}
				result <- err
			}()
			<-sampled
			close(release)
			if err := <-blocker; err != nil {
				t.Fatal(err)
			}
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			stored, _ := s.GetGrant(g.ID)
			if !stored.ExpiresAt.Equal(g.ExpiresAt) || stored.RevokedAt.IsZero() {
				t.Fatalf("window renewed or expiry missing %+v", stored)
			}
			if n := grantEventCount(t, s, g.ID); n != 1 {
				t.Fatalf("wait expiry audits %d", n)
			}
		})
	}
}

func TestApprovalDecisionRejectsInvalidGrantInsideTransaction(t *testing.T) {
	for _, spec := range []struct {
		name, id string
		scope    GrantScope
	}{{"unknown_scope", "grant-invalid", GrantScope("invalid")}, {"empty_id", "", ScopeOnce}} {
		t.Run(spec.name, func(t *testing.T) {
			s := openTemp(t)
			seedGraph(t, s)
			a := lifecycleRequest(t, s, "approval-invalid", ApprovalLocalUI)
			a.Status = ApprovalApproved
			g := Grant{ID: spec.id, Scope: spec.scope, Channel: ApprovalLocalUI}
			if _, err := s.DecideApproval(a, &g, nil, fixedLifecycleClock(testNow), 10*time.Minute); err == nil || !strings.Contains(err.Error(), "approval_invalid_grant") {
				t.Fatalf("invalid grant accepted: %v", err)
			}
			original, err := s.GetApproval(a.ID)
			if err != nil || original.Status != ApprovalPending {
				t.Fatalf("refusal mutated request %+v %v", original, err)
			}
		})
	}
}

func TestMalformedHistoricalApprovalJournalDoesNotBlockLifecycle(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	s.now = fixedLifecycleClock(testNow)
	mustWrite(t, s, func(tx *Tx) error {
		for _, suffix := range []string{"legacy", "terminal"} {
			approvalID := "approval-malformed-" + suffix
			if err := tx.PutApproval(Approval{
				ID: approvalID, SessionID: "ses_t", Verb: VerbBrowserBrowse,
				Selector: selSiteA, Status: ApprovalApproved, Channel: ApprovalLocalUI,
				RequestedAt: testNow,
			}); err != nil {
				return err
			}
			grant := Grant{
				ID: "grant-malformed-" + suffix, ApprovalID: approvalID,
				SessionID: "ses_t", Verb: VerbBrowserBrowse, Selector: selSiteA,
				Scope: ScopeOnce, Channel: ApprovalLocalUI, CreatedAt: testNow,
			}
			if suffix == "terminal" {
				grant.RevokedAt = testNow
			}
			if err := tx.PutGrant(grant); err != nil {
				return err
			}
			// Old concatenation embedded selector quotes without escaping.
			malformed := `{"approval_id":"` + approvalID + `","selector":"` + selSiteA + `"}`
			for _, kind := range []string{EventApprovalDecided, "policy.grant.invalidated"} {
				if _, err := tx.AppendEvent(Event{
					Stream: StreamSession("ses_t"), SessionID: "ses_t", At: testNow,
					Source: SourcePolicy, Kind: kind, Payload: malformed,
				}); err != nil {
					return err
				}
			}
		}
		return tx.PutApproval(Approval{
			ID: "approval-pending-json", SessionID: "ses_t", Verb: VerbBrowserBrowse,
			Selector: selSiteA, Reason: "quoted \"summary\"\nnext line",
			Status: ApprovalPending, Channel: ApprovalLocalUI, RequestedAt: testNow,
		})
	})
	if err := s.InitializeApprovalLifecycle(testNow); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListApprovalGrants(testNow, 20)
	if err != nil || len(rows) != 2 {
		t.Fatalf("historical status: %+v %v", rows, err)
	}
	for _, row := range rows {
		if row.State != "invalidated" || row.RequestChannel != "unknown" {
			t.Fatalf("historical projection guessed authority: %+v", row)
		}
		wantReason := "historical_terminal"
		if row.ID == "grant-malformed-legacy" {
			wantReason = "legacy_unbounded"
		}
		if row.EndReason != wantReason {
			t.Fatalf("historical reason: %+v", row)
		}
	}
	var payload string
	if err := s.db.QueryRow(`SELECT payload FROM events WHERE kind = 'policy.approval.expired'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var decoded map[string]string
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("new expiry audit is malformed: %s: %v", payload, err)
	}
	if decoded["selector"] != boundText(selSiteA, 128) || decoded["summary"] != "quoted \"summary\"\nnext line" {
		t.Fatalf("expiry metadata was not escaped losslessly: %+v", decoded)
	}
}

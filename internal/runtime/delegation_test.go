package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func delegateFixture(t *testing.T) (*Store, DelegateAuthority, Run) {
	t.Helper()
	s := openTemp(t)
	seedGraph(t, s)
	s.now = func() time.Time { return testNow }
	g := Grant{ID: "grant_browse", Verb: VerbBrowserBrowse, Selector: selSiteA, Scope: ScopeProject, SessionID: "ses_t", ProjectID: "prj_t", Channel: ApprovalLocalUI, CreatedAt: testNow, ExpiresAt: testNow.Add(2 * time.Minute)}
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(g) })
	a := DelegateAuthority{V: 2, BrowserSessionID: "bws_test", ProfileID: profileA, Site: "https://a.example:443", Selector: selSiteA, Provider: "omp", Model: "local/test-model", Thinking: "off", BindingRevision: strings.Repeat("a", 64), MaxTaskBytes: 4096, MaxWallSeconds: 120, AdmittedAt: testNow, Deadline: testNow.Add(time.Minute), Grants: []DelegateGrant{{ID: g.ID, Verb: g.Verb, Selector: g.Selector, Scope: g.Scope, SessionID: g.SessionID, ProjectID: g.ProjectID, ExpiresAt: g.ExpiresAt}}}
	r := delegateRun(t, a, "run_delegate")
	return s, a, r
}

func delegateRun(t *testing.T, a DelegateAuthority, id string) Run {
	t.Helper()
	descriptor, err := EncodeDelegateAuthority(a)
	if err != nil {
		t.Fatal(err)
	}
	return Run{ID: id, SessionID: "ses_t", ProjectID: "prj_t", Kind: RunAgent, Provider: a.Provider, Model: a.Model, Thinking: a.Thinking, Autonomy: "browser-only", Role: "browser_executor", AuthorityDescriptor: descriptor, Deadline: a.Deadline, TimeoutSeconds: 60, Task: "bounded browser task", Status: RunQueued, CreatedAt: a.AdmittedAt, RequestFingerprint: "snapshot-fingerprint", IdempotencyKey: id}
}

func admitDelegate(t *testing.T, s *Store, r Run) Run {
	t.Helper()
	got, replay, err := s.AdmitRun(r)
	if err != nil || replay {
		t.Fatalf("admit: replay=%v err=%v", replay, err)
	}
	return got
}

func TestDelegateAuthorityStrictCanonicalBoundedCodec(t *testing.T) {
	_, a, r := delegateFixture(t)
	parsed, err := ParseDelegateAuthority(r.AuthorityDescriptor)
	if err != nil || !reflect.DeepEqual(a, parsed) {
		t.Fatalf("round trip: %+v %v", parsed, err)
	}
	for name, raw := range map[string]string{
		"legacy":          `{"browser_session_id":"bws_test"}`,
		"unknown_version": strings.Replace(r.AuthorityDescriptor, `"v":2`, `"v":1`, 1),
		"duplicate":       strings.Replace(r.AuthorityDescriptor, `"v":2`, `"v":2,"v":2`, 1),
		"unknown_field":   strings.Replace(r.AuthorityDescriptor, `"v":2`, `"v":2,"token":"private-token"`, 1),
		"trailing":        r.AuthorityDescriptor + `{}`,
		"whitespace":      " " + r.AuthorityDescriptor,
		"oversized":       strings.Repeat("x", MaxStoredDelegateAuthorityBytes+1),
		"missing_field":   strings.Replace(r.AuthorityDescriptor, `"t":"off",`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseDelegateAuthority(raw); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("accepted descriptor: %v", err)
			}
		})
	}
	for name, change := range map[string]func(*DelegateAuthority){
		"once":                  func(a *DelegateAuthority) { a.Grants[0].Scope = ScopeOnce },
		"scope":                 func(a *DelegateAuthority) { a.Grants[0].ProjectID = "" },
		"wildcard":              func(a *DelegateAuthority) { a.Site, a.Selector, a.Grants[0].Selector = "*", selWildcard, selWildcard },
		"selector_mismatch":     func(a *DelegateAuthority) { a.Selector = selSiteB },
		"duplicate_grant":       func(a *DelegateAuthority) { a.Grants = append(a.Grants, a.Grants[0]) },
		"empty_binding":         func(a *DelegateAuthority) { a.BindingRevision = "" },
		"non_digest_binding":    func(a *DelegateAuthority) { a.BindingRevision = "binding-revision" },
		"uppercase_binding":     func(a *DelegateAuthority) { a.BindingRevision = strings.Repeat("A", 64) },
		"wall":                  func(a *DelegateAuthority) { a.MaxWallSeconds = 121 },
		"task":                  func(a *DelegateAuthority) { a.MaxTaskBytes = 4097 },
		"deadline":              func(a *DelegateAuthority) { a.Deadline = a.AdmittedAt },
		"expiry":                func(a *DelegateAuthority) { a.Grants[0].ExpiresAt = a.Deadline.Add(-time.Millisecond) },
		"duplicate_credentials": func(a *DelegateAuthority) { a.CredentialIDs = []string{"sec_a", "sec_a"} },
	} {
		t.Run(name, func(t *testing.T) {
			copy := a
			copy.Grants = append([]DelegateGrant(nil), a.Grants...)
			change(&copy)
			if _, err := EncodeDelegateAuthority(copy); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("accepted invalid authority: %v", err)
			}
		})
	}
	large := a
	large.Grants = append([]DelegateGrant(nil), a.Grants...)
	for i := range 4 {
		id := "sec_" + strings.Repeat(string(rune('a'+i)), 252)
		large.CredentialIDs = append(large.CredentialIDs, id)
		large.Grants = append(large.Grants, DelegateGrant{ID: strings.Repeat(string(rune('a'+i)), 256), Verb: VerbSecretRead, Selector: id, Scope: ScopeProject, ProjectID: "prj_t"})
	}
	if _, err := EncodeDelegateAuthority(large); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("unbounded envelope accepted: %v", err)
	}
	precise := a
	precise.AdmittedAt = precise.AdmittedAt.Add(123 * time.Nanosecond)
	raw, err := EncodeDelegateAuthority(precise)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseDelegateAuthority(raw)
	if err != nil || !got.AdmittedAt.Equal(testNow) {
		t.Fatalf("timestamp resolution: %v %v", got.AdmittedAt, err)
	}
}

func TestDelegateRevokeRegrantNeverResurrectsPinnedRunOrReplay(t *testing.T) {
	s, a, r := delegateFixture(t)
	admitDelegate(t, s, r)
	result, err := s.RevokeDelegateGrant(r.ID, a.Grants[0].ID, testNow.Add(time.Second))
	if err != nil || !result.Revoked || result.CleanupComplete || !reflect.DeepEqual(result.AffectedRunIDs, []string{r.ID}) {
		t.Fatalf("revoke: %+v %v", result, err)
	}
	g, err := s.GetGrant(a.Grants[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	g.ID, g.RevokedAt = "grant_replacement", time.Time{}
	mustWrite(t, s, func(tx *Tx) error { return tx.PutGrant(*g) })
	if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow.Add(2*time.Second)); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("old authority resurrected: %v", err)
	}
	before, _ := s.JournalHead()
	replay, replayed, err := s.AdmitRun(r)
	if err != nil || !replayed || replay.AuthorityDescriptor != r.AuthorityDescriptor || !replay.Deadline.Equal(r.Deadline) || replay.CancelRequestedAt.IsZero() {
		t.Fatalf("replay changed original admission: %+v %v %v", replay, replayed, err)
	}
	after, _ := s.JournalHead()
	if before != after {
		t.Fatal("replay produced another event")
	}
	old := r
	old.ID, old.IdempotencyKey = "run_old_authority", "new-key"
	if _, _, err := s.AdmitRun(old); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("old grant admitted new execution: %v", err)
	}
	a.Grants[0].ID = g.ID
	admitDelegate(t, s, delegateRun(t, a, "run_fresh_authority"))
}

func TestDelegateAuthorityLivenessAndScopeDenyAtConsumer(t *testing.T) {
	for _, name := range []string{"session_archived", "session_project", "grant_revoked", "grant_scope", "grant_expiry_changed", "grant_run_bound", "policy_exact", "policy_global", "deadline"} {
		t.Run(name, func(t *testing.T) {
			s, a, r := delegateFixture(t)
			if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow); err != nil {
				t.Fatal(err)
			}
			at := testNow.Add(time.Second)
			mustWrite(t, s, func(tx *Tx) error {
				switch name {
				case "session_archived":
					session, _ := tx.GetSession(r.SessionID)
					session.Status = SessionArchived
					return tx.PutSession(*session)
				case "session_project":
					if err := tx.PutProject(Project{ID: "prj_other", Name: "other"}); err != nil {
						return err
					}
					session, _ := tx.GetSession(r.SessionID)
					session.ProjectID = "prj_other"
					return tx.PutSession(*session)
				case "policy_exact":
					return tx.PutPolicyRule(PolicyRule{ID: "deny_exact", Verb: VerbBrowserBrowse, Selector: a.Selector, Effect: EffectDeny})
				case "policy_global":
					return tx.PutPolicyRule(PolicyRule{ID: "deny_global", Verb: "*", Selector: "*", Effect: EffectDeny})
				case "deadline":
					at = a.Deadline
					return nil
				}
				g, _ := tx.GetGrant(a.Grants[0].ID)
				switch name {
				case "grant_revoked":
					g.RevokedAt = at
				case "grant_scope":
					g.Scope = ScopeSession
					g.ProjectID = ""
				case "grant_expiry_changed":
					g.ExpiresAt = at
				case "grant_run_bound":
					if err := tx.PutRun(Run{ID: "run_bound", SessionID: "ses_t", Kind: RunAgent, Status: RunRunning}); err != nil {
						return err
					}
					g.RunID = "run_bound"
				}
				return tx.PutGrant(*g)
			})
			s.now = func() time.Time { return at }
			if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, at); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("consumer admitted invalid authority: %v", err)
			}
			if _, _, err := s.AdmitRun(r); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("durable admission ignored liveness: %v", err)
			}
		})
	}
}

func TestDelegateCredentialRequiresPinnedLocalGrantAndNoPolicyDeny(t *testing.T) {
	s, a, _ := delegateFixture(t)
	a.CredentialIDs = []string{"sec_pinned"}
	pin := DelegateGrant{ID: "grant_secret", Verb: VerbSecretRead, Selector: "sec_pinned", Scope: ScopeProject, ProjectID: "prj_t"}
	a.Grants = append(a.Grants, pin)
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutGrant(Grant{ID: pin.ID, Verb: pin.Verb, Selector: pin.Selector, Scope: pin.Scope, ProjectID: pin.ProjectID, Channel: ApprovalLocalUI, CreatedAt: testNow})
	})
	r := delegateRun(t, a, "run_credential")
	if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow); err != nil {
		t.Fatal(err)
	}
	admitDelegate(t, s, r)
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutPolicyRule(PolicyRule{ID: "deny_secret", Verb: VerbSecretRead, Selector: "*", Effect: EffectDeny})
	})
	if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("credential deny ignored: %v", err)
	}
	admitErr := s.Update(func(tx *Tx) error {
		return tx.PutGrant(Grant{ID: "grant_remote_secret", Verb: VerbSecretRead, Selector: "sec_pinned", Scope: ScopeSession, SessionID: "ses_t", Channel: ApprovalRemoteHuman})
	})
	if admitErr == nil {
		t.Fatal("remote human created credential authority")
	}
	if _, err := s.RevokeDelegateGrant(r.ID, pin.ID, testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatal("pinned secret grant accepted by browse-only revoke")
	}
}

func TestDelegateConcurrentRevokeAndAdmissionSerialize(t *testing.T) {
	for i := range 12 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s, a, r := delegateFixture(t)
			admitDelegate(t, s, r)
			next := delegateRun(t, a, "run_racing")
			start := make(chan struct{})
			var wg sync.WaitGroup
			var admitErr, revokeErr error
			wg.Add(2)
			go func() { defer wg.Done(); <-start; _, _, admitErr = s.AdmitRun(next) }()
			go func() {
				defer wg.Done()
				<-start
				_, revokeErr = s.RevokeDelegateGrant(r.ID, a.Grants[0].ID, testNow.Add(time.Second))
			}()
			close(start)
			wg.Wait()
			if revokeErr != nil {
				t.Fatal(revokeErr)
			}
			stored, err := s.GetRun(next.ID)
			if admitErr == nil {
				if err != nil || stored.CancelRequestedAt.IsZero() {
					t.Fatalf("admit before revoke escaped fanout: %+v %v", stored, err)
				}
			} else if !errors.Is(admitErr, ErrRunConflict) || !errors.Is(err, ErrNotFound) {
				t.Fatalf("revoke-before-admit: admit=%v lookup=%v", admitErr, err)
			}
		})
	}
}

func TestDelegateRevokePersistentFanoutAndIdempotentCancellation(t *testing.T) {
	s, a, r := delegateFixture(t)
	admitDelegate(t, s, r)
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutSession(Session{ID: "ses_second", ProjectID: "prj_t", CallerClass: CallerRemoteAI, Status: SessionOpen})
	})
	queued := delegateRun(t, a, "run_second")
	queued.SessionID = "ses_second"
	admitDelegate(t, s, queued)
	terminal := delegateRun(t, a, "run_terminal")
	terminal.Status = RunCompleted
	ordinary := delegateRun(t, a, "run_ordinary")
	ordinary.Role = ""
	mustWrite(t, s, func(tx *Tx) error {
		if err := tx.PutRun(terminal); err != nil {
			return err
		}
		return tx.PutRun(ordinary)
	})
	first, err := s.RequestDelegateCancel(r.ID, testNow.Add(time.Second))
	if err != nil || first.CancelRequestedAt.IsZero() {
		t.Fatalf("operator cancel: %+v %v", first, err)
	}
	head, _ := s.JournalHead()
	if _, err := s.RequestDelegateCancel(r.ID, testNow.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	after, _ := s.JournalHead()
	if head != after {
		t.Fatal("repeat cancel journaled twice")
	}
	result, err := s.RevokeDelegateGrant(r.ID, a.Grants[0].ID, testNow.Add(3*time.Second))
	if err != nil || !reflect.DeepEqual(result.AffectedRunIDs, []string{r.ID, queued.ID}) || result.CleanupComplete {
		t.Fatalf("fanout: %+v %v", result, err)
	}
	head, _ = s.JournalHead()
	if _, err := s.RevokeDelegateGrant(r.ID, a.Grants[0].ID, testNow.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	after, _ = s.JournalHead()
	if head != after {
		t.Fatal("repeat revoke/cancel journaled twice")
	}
	for _, id := range []string{r.ID, queued.ID} {
		got, _ := s.GetRun(id)
		if got.CancelRequestedAt.IsZero() {
			t.Fatalf("persisted queued Run %s escaped", id)
		}
	}
	for _, id := range []string{terminal.ID, ordinary.ID} {
		got, _ := s.GetRun(id)
		if !got.CancelRequestedAt.IsZero() {
			t.Fatalf("unrelated Run %s cancelled", id)
		}
	}
	if _, err := s.RequestDelegateCancel(ordinary.ID, testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatal("ordinary operator cancellation accepted")
	}
	if _, err := s.RevokeDelegateGrant(r.ID, "arbitrary_grant", testNow); !errors.Is(err, ErrRunConflict) {
		t.Fatal("unrelated grant revoke accepted")
	}
	finished, err := s.FinishRun(r.ID, RunCancelled, RunResult{}, "deadline_before_execution", testNow.Add(5*time.Second), false)
	if err != nil || finished.Status != RunCancelled || finished.ErrorCategory != "" {
		t.Fatalf("durable cancel lost to expiry: %+v %v", finished, err)
	}
	head, _ = s.JournalHead()
	if _, err := s.RequestDelegateCancel(r.ID, testNow.Add(6*time.Second)); err != nil {
		t.Fatal(err)
	}
	after, _ = s.JournalHead()
	if head != after {
		t.Fatal("terminal cancellation journaled")
	}
}

func TestDelegateRevokeAndOperatorCancelJournalFailureAtomicity(t *testing.T) {
	for _, kind := range []string{"policy.grant.revoked", "run.cancel_requested"} {
		t.Run(kind, func(t *testing.T) {
			s, a, r := delegateFixture(t)
			admitDelegate(t, s, r)
			second := delegateRun(t, a, "run_second")
			admitDelegate(t, s, second)
			trigger := `CREATE TRIGGER reject_delegate_journal BEFORE INSERT ON events WHEN NEW.kind='` + kind + `' AND (NEW.kind='policy.grant.revoked' OR NEW.stream='run:run_second') BEGIN SELECT RAISE(ABORT,'journal unavailable'); END`
			if _, err := s.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			before, _ := s.JournalHead()
			if _, err := s.RevokeDelegateGrant(r.ID, a.Grants[0].ID, testNow.Add(time.Second)); err == nil {
				t.Fatal("revoke acknowledged without atomic journal")
			}
			g, _ := s.GetGrant(a.Grants[0].ID)
			if !g.RevokedAt.IsZero() {
				t.Fatal("revocation survived failed fanout journal")
			}
			for _, id := range []string{r.ID, second.ID} {
				got, _ := s.GetRun(id)
				if !got.CancelRequestedAt.IsZero() {
					t.Fatalf("partial cancel survived: %s", id)
				}
			}
			after, _ := s.JournalHead()
			if before != after {
				t.Fatal("partial revoke/cancel events committed")
			}
		})
	}
	s, _, r := delegateFixture(t)
	admitDelegate(t, s, r)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_operator_cancel BEFORE INSERT ON events WHEN NEW.kind='run.cancel_requested' BEGIN SELECT RAISE(ABORT,'journal unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequestDelegateCancel(r.ID, testNow.Add(time.Second)); err == nil {
		t.Fatal("operator cancel acknowledged without journal")
	}
	stored, _ := s.GetRun(r.ID)
	if !stored.CancelRequestedAt.IsZero() {
		t.Fatal("operator cancel survived failed journal")
	}
}

func TestDelegateInspectorBoundedPrivateProjectionAndUnknownLegacy(t *testing.T) {
	s, a, r := delegateFixture(t)
	a.CredentialIDs = []string{"sec_private_credential"}
	a.Grants = append(a.Grants, DelegateGrant{ID: "grant_private_secret", Verb: VerbSecretRead, Selector: a.CredentialIDs[0], Scope: ScopeProject, ProjectID: "prj_t"})
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutGrant(Grant{ID: "grant_private_secret", Verb: VerbSecretRead, Selector: a.CredentialIDs[0], Scope: ScopeProject, ProjectID: "prj_t", Channel: ApprovalLocalUI})
	})
	r = delegateRun(t, a, r.ID)
	admitDelegate(t, s, r)
	detail, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: r.ID}, nil)
	if err != nil || detail.DelegatedAuthority == nil || detail.DelegatedAuthority.State != "live" || !detail.DelegatedAuthority.CanRevoke || detail.DelegatedAuthority.RemainingSeconds != 60 || detail.Run.Role != "browser_executor" {
		t.Fatalf("live projection: %+v %v", detail.DelegatedAuthority, err)
	}
	data, _ := json.Marshal(detail.DelegatedAuthority)
	for _, private := range []string{"credential_ids", "sec_private_credential", "grant_private_secret", "provider", "model", "thinking", "admitted_at", "max_task_bytes"} {
		if strings.Contains(string(data), private) {
			t.Fatalf("private descriptor field projected: %s", private)
		}
	}
	mustWrite(t, s, func(tx *Tx) error {
		for i := range 104 {
			copy := r
			copy.ID, copy.IdempotencyKey = fmt.Sprintf("run_fanout_%03d", i), ""
			if err := tx.PutRun(copy); err != nil {
				return err
			}
		}
		return nil
	})
	detail, err = s.InspectRun(context.Background(), RunInspectArgs{RunID: r.ID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	projection := detail.DelegatedAuthority
	if len(projection.AffectedRunIDs) != 100 || projection.AffectedRunCount != 105 || !projection.AffectedRunsTruncated || projection.CanRevoke {
		t.Fatalf("unbounded or actionable truncated fanout: %+v", projection)
	}
	data, _ = json.Marshal(projection)
	if len(data) > 64*1024 {
		t.Fatalf("delegated projection exceeds bounded metadata: %d", len(data))
	}
	redact := func(text string) string { return strings.ReplaceAll(text, "a.example", "[REDACTED]") }
	detail, err = s.InspectRun(context.Background(), RunInspectArgs{RunID: r.ID}, redact)
	if err != nil || detail.DelegatedAuthority.State != "unknown" || detail.DelegatedAuthority.CanRevoke {
		t.Fatalf("redacted scope actionable: %+v %v", detail.DelegatedAuthority, err)
	}
	data, _ = json.Marshal(detail.DelegatedAuthority)
	if strings.Contains(string(data), "a.example") {
		t.Fatal("scope bypassed redactor")
	}
	mustWrite(t, s, func(tx *Tx) error {
		current, _ := tx.GetRun(r.ID)
		current.AuthorityDescriptor = `{"v":1,"token":"private-token"}`
		return tx.PutRun(*current)
	})
	detail, err = s.InspectRun(context.Background(), RunInspectArgs{RunID: r.ID}, nil)
	if err != nil || detail.DelegatedAuthority == nil || detail.DelegatedAuthority.State != "unknown" || detail.DelegatedAuthority.Grant != nil || detail.DelegatedAuthority.CanRevoke {
		t.Fatalf("legacy authority inferred: %+v %v", detail.DelegatedAuthority, err)
	}
	data, _ = json.Marshal(detail.DelegatedAuthority)
	if strings.Contains(string(data), "private-token") {
		t.Fatal("legacy descriptor leaked")
	}
	legacy := r
	legacy.ID, legacy.IdempotencyKey, legacy.AuthorityDescriptor = "run_legacy_admit", "legacy-key", `{"v":1,"token":"private-token"}`
	if _, _, err := s.AdmitRun(legacy); !errors.Is(err, ErrRunConflict) {
		t.Fatalf("legacy descriptor admitted execution: %v", err)
	}
	list, err := s.InspectorRuns(context.Background(), RunsListArgs{}, nil)
	if err != nil || len(list.Runs) == 0 || list.Runs[0].Role != "browser_executor" {
		t.Fatalf("summary missing role: %+v %v", list, err)
	}
}

func TestDelegateDurableCancelWinsCompletion(t *testing.T) {
	s, _, r := delegateFixture(t)
	admitDelegate(t, s, r)
	if _, err := s.BeginRun(r.ID, r.Deadline, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequestDelegateCancel(r.ID, testNow.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := s.FinishRun(r.ID, RunCompleted, RunResult{}, "", testNow.Add(2*time.Second), false)
	if err != nil || got.Status != RunCancelled {
		t.Fatalf("completion raced past durable cancel: %+v %v", got, err)
	}
}

func TestDelegateOriginalScopeCannotAuthorizeAnotherSessionOrProject(t *testing.T) {
	for _, scope := range []GrantScope{ScopeSession, ScopeProject} {
		t.Run(string(scope), func(t *testing.T) {
			s, a, _ := delegateFixture(t)
			mustWrite(t, s, func(tx *Tx) error {
				if err := tx.PutProject(Project{ID: "prj_other", Name: "other"}); err != nil {
					return err
				}
				if err := tx.PutSession(Session{ID: "ses_other", ProjectID: "prj_other", Status: SessionOpen, CallerClass: CallerLocalUI}); err != nil {
					return err
				}
				g, err := tx.GetGrant(a.Grants[0].ID)
				if err != nil {
					return err
				}
				g.Scope, g.SessionID, g.ProjectID = scope, "ses_other", "prj_other"
				a.Grants[0].Scope, a.Grants[0].SessionID, a.Grants[0].ProjectID = scope, g.SessionID, g.ProjectID
				return tx.PutGrant(*g)
			})
			r := delegateRun(t, a, "run_foreign_scope")
			if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("foreign %s scope accepted: %v", scope, err)
			}
			if _, _, err := s.AdmitRun(r); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("foreign %s scope durably admitted: %v", scope, err)
			}
		})
	}
}

func TestDelegateAgentStartDenyInvalidatesPinnedRunningAuthority(t *testing.T) {
	const roleSelector = `{"v":2,"project_id":"prj_t","provider":"omp","autonomy":"browser-only","role":"browser_executor"}`
	const legacySelector = `{"v":1,"project_id":"prj_t","provider":"omp","autonomy":"browser-only"}`
	for _, selector := range []string{roleSelector, legacySelector, "*"} {
		t.Run(selector, func(t *testing.T) {
			s, a, r := delegateFixture(t)
			admitDelegate(t, s, r)
			if _, err := s.BeginRun(r.ID, r.Deadline, testNow); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, s, func(tx *Tx) error {
				if err := tx.PutPolicyRule(PolicyRule{ID: "role_allow", Verb: VerbAgentStart, Selector: roleSelector, Effect: EffectAllow}); err != nil {
					return err
				}
				if err := tx.PutPolicyRule(PolicyRule{ID: "blanket_allow", Verb: VerbAgentStart, Selector: "*", Effect: EffectAllow}); err != nil {
					return err
				}
				return tx.PutPolicyRule(PolicyRule{ID: "agent_deny", Verb: VerbAgentStart, Selector: selector, Effect: EffectDeny})
			})
			if err := s.CheckDelegateAuthority(r.SessionID, r.ProjectID, r.AuthorityDescriptor, testNow.Add(time.Second)); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("running authority bypassed agent.start deny: %v", err)
			}
			fresh := delegateRun(t, a, "run_denied_admission")
			if _, _, err := s.AdmitRun(fresh); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("durable admission bypassed agent.start deny: %v", err)
			}
			detail, err := s.InspectRun(context.Background(), RunInspectArgs{RunID: r.ID}, nil)
			if err != nil || detail.DelegatedAuthority == nil || detail.DelegatedAuthority.State != "inactive" || detail.DelegatedAuthority.Reason != "policy_denied" {
				t.Fatalf("Inspector ignored live Policy drift: %+v %v", detail.DelegatedAuthority, err)
			}
		})
	}
}

func TestDelegateCompactAuthorityFitsSchemaSixAndRejectsLargerValidSnapshot(t *testing.T) {
	s, a, r := delegateFixture(t)
	logical, err := json.Marshal(a)
	if err != nil || len(logical) <= MaxStoredDelegateAuthorityBytes || len(logical) > MaxDelegateAuthorityBytes {
		t.Fatalf("fixture does not exercise compact-only schema-6 persistence: bytes=%d err=%v", len(logical), err)
	}
	if len(r.AuthorityDescriptor) > MaxStoredDelegateAuthorityBytes {
		t.Fatalf("compact snapshot exceeds schema-6: %d", len(r.AuthorityDescriptor))
	}
	// Grow a legitimate immutable model selector to exactly the storage bound.
	// One extra byte must fail explicitly; silently dropping any snapshot field
	// would turn the same request into a different authority contract.
	modelBytes := len(a.Model) + MaxStoredDelegateAuthorityBytes - len(r.AuthorityDescriptor)
	if modelBytes < 1 || modelBytes+1 > 256 {
		t.Fatalf("fixture cannot reach storage boundary within valid model size: %d", modelBytes)
	}
	a.Model = strings.Repeat("m", modelBytes)
	boundary := delegateRun(t, a, "run_storage_boundary")
	if len(boundary.AuthorityDescriptor) != MaxStoredDelegateAuthorityBytes {
		t.Fatalf("boundary bytes=%d", len(boundary.AuthorityDescriptor))
	}
	admitDelegate(t, s, boundary)
	stored, err := s.GetRun(boundary.ID)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseDelegateAuthority(stored.AuthorityDescriptor)
	if err != nil || !reflect.DeepEqual(a, parsed) {
		t.Fatalf("schema-6 storage lost snapshot: %+v %v", parsed, err)
	}
	a.Model += "m"
	if err := validateDelegateAuthority(a); err != nil {
		t.Fatalf("oversized fixture is not logically valid: %v", err)
	}
	if _, err := EncodeDelegateAuthority(a); err == nil {
		t.Fatal("valid but unpersistable snapshot silently admitted")
	} else {
		var denied delegateAuthorityError
		if !errors.As(err, &denied) || denied.reason != "oversized_descriptor" {
			t.Fatalf("wrong oversized error: %v", err)
		}
	}
}

func TestDelegateCompactGrantTuplePreservesExactCredentialAndScopeIdentity(t *testing.T) {
	_, a, _ := delegateFixture(t)
	a.CredentialIDs = []string{"sec_first", "sec_second"}
	browse := a.Grants[0]
	a.Grants = []DelegateGrant{
		{ID: "grant_second", Verb: VerbSecretRead, Selector: "sec_second", Scope: ScopeAlways, SessionID: "ses_t", ProjectID: "prj_t"},
		browse,
		{ID: "grant_first", Verb: VerbSecretRead, Selector: "sec_first", Scope: ScopeSession, SessionID: "ses_t", ProjectID: "prj_t", ExpiresAt: a.Deadline},
	}
	raw, err := EncodeDelegateAuthority(a)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseDelegateAuthority(raw)
	if err != nil || !reflect.DeepEqual(a, parsed) {
		t.Fatalf("compact tuple lost identity, order or original scope: %+v %v", parsed, err)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func([][]json.RawMessage) [][]json.RawMessage{
		"short_tuple": func(grants [][]json.RawMessage) [][]json.RawMessage { grants[0] = grants[0][:5]; return grants },
		"long_tuple": func(grants [][]json.RawMessage) [][]json.RawMessage {
			grants[0] = append(grants[0], json.RawMessage(`"extra"`))
			return grants
		},
		"unknown_credential": func(grants [][]json.RawMessage) [][]json.RawMessage {
			grants[0][1] = json.RawMessage(`5`)
			return grants
		},
		"wrong_verb_type": func(grants [][]json.RawMessage) [][]json.RawMessage {
			grants[0][1] = json.RawMessage(`"secret.read"`)
			return grants
		},
		"once_scope": func(grants [][]json.RawMessage) [][]json.RawMessage {
			grants[0][2] = json.RawMessage(`0`)
			return grants
		},
		"fractional_time": func(grants [][]json.RawMessage) [][]json.RawMessage {
			grants[0][5] = json.RawMessage(`1.5`)
			return grants
		},
	} {
		t.Run(name, func(t *testing.T) {
			var grants [][]json.RawMessage
			if err := json.Unmarshal(envelope["g"], &grants); err != nil {
				t.Fatal(err)
			}
			replacement, err := json.Marshal(mutate(grants))
			if err != nil {
				t.Fatal(err)
			}
			malformed := strings.Replace(raw, string(envelope["g"]), string(replacement), 1)
			if _, err := ParseDelegateAuthority(malformed); !errors.Is(err, ErrRunConflict) {
				t.Fatalf("malformed compact grant accepted: %v", err)
			}
		})
	}
}

package runtime

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func createTestCredential(t *testing.T, s *Store, id string) Credential {
	t.Helper()
	c, err := s.CreateCredential(Credential{ID: id, Label: "Private account", Origin: "https://private.example:443"}, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func readyTestCredential(t *testing.T, s *Store, id string) Credential {
	t.Helper()
	createTestCredential(t, s, id)
	c, err := s.FinalizeCredentialReady(id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCredentialCreateAndEntryGrant(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	c, err := s.CreateCredential(Credential{ID: "sec_entry", Label: "Private account", Origin: "https://private.example:443", Revision: 99, Lifecycle: CredentialReady, Reason: "old"}, "prj_t")
	if err != nil {
		t.Fatal(err)
	}
	if c.Lifecycle != CredentialStaged || c.Revision != 1 || c.KeychainRef != c.ID || c.Reason != "" {
		t.Fatalf("created metadata: %+v", c)
	}
	c.CreatedAt = timeFromMS(ms(c.CreatedAt))
	c.UpdatedAt = timeFromMS(ms(c.UpdatedAt))
	persisted, err := s.GetCredential(c.ID)
	if err != nil || !reflect.DeepEqual(persisted, c) {
		t.Fatalf("persisted = %+v, err = %v; want %+v", persisted, err, c)
	}
	events, err := s.EventsForStream(StreamSystem, 0, 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %+v, err = %v", events, err)
	}
	ev := events[0]
	if ev.Kind != SecretCreated || ev.Source != SourceRuntime || ev.Channel != ExecutionBackground {
		t.Fatalf("created event: %+v", ev)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(ev.Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["credential_id"] != c.ID || payload["lifecycle"] != "staged" || payload["revision"] != float64(1) {
		t.Fatalf("payload = %s", ev.Payload)
	}
	for key := range payload {
		switch key {
		case "credential_id", "lifecycle", "revision", "reason", "note":
		default:
			t.Fatalf("unexpected metadata/secret field %q in payload %s", key, ev.Payload)
		}
	}
	var verb, selector, scope, project, channel string
	var revoked int64
	if err := s.db.QueryRow(`SELECT verb, selector, scope, project_id, channel, revoked_at FROM grants`).Scan(&verb, &selector, &scope, &project, &channel, &revoked); err != nil {
		t.Fatal(err)
	}
	if verb != string(VerbSecretRead) || selector != c.ID || scope != string(ScopeProject) || project != "prj_t" || channel != string(ApprovalLocalUI) || revoked != 0 {
		t.Fatalf("entry grant = %s %s %s %s %s revoked=%d", verb, selector, scope, project, channel, revoked)
	}
	ready, err := s.FinalizeCredentialReady(c.ID)
	if err != nil || ready.Lifecycle != CredentialReady || ready.Revision != 1 {
		t.Fatalf("finalize = %+v, err = %v", ready, err)
	}
}

func TestCredentialUpdateRevisionConflict(t *testing.T) {
	s := openTemp(t)
	before := readyTestCredential(t, s, "sec_update")
	before.CreatedAt = timeFromMS(ms(before.CreatedAt))
	before.UpdatedAt = timeFromMS(ms(before.UpdatedAt))
	head, err := s.JournalHead()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StageCredentialUpdate(before.ID, 9, "wrong", "https://wrong.example:443"); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong revision error = %v", err)
	}
	unchanged, err := s.GetCredential(before.ID)
	if err != nil || !reflect.DeepEqual(before, unchanged) {
		t.Fatalf("conflict changed row: %+v, err = %v", unchanged, err)
	}
	if after, err := s.JournalHead(); err != nil || after != head {
		t.Fatalf("conflict changed journal: %d -> %d, err = %v", head, after, err)
	}
	updated, err := s.StageCredentialUpdate(before.ID, 1, "New label", "https://new.example:443")
	if err != nil || updated.Revision != 2 || updated.Lifecycle != CredentialUpdating || updated.Label != "New label" || updated.Origin != "https://new.example:443" {
		t.Fatalf("stage update = %+v, err = %v", updated, err)
	}
	ready, err := s.FinalizeCredentialUpdate(before.ID)
	if err != nil || ready.Lifecycle != CredentialReady || ready.Revision != 2 || ready.Label != updated.Label || ready.Origin != updated.Origin {
		t.Fatalf("finalize update = %+v, err = %v", ready, err)
	}
}

func TestCredentialDeleteRevokesAllGrantsAndKeepsTombstone(t *testing.T) {
	s := openTemp(t)
	c := readyTestCredential(t, s, "sec_delete")
	for _, id := range []string{"grt_first", "grt_second"} {
		if _, err := s.db.Exec(`INSERT INTO grants (id, verb, selector, scope, channel, created_at) VALUES (?, 'secret.read', ?, 'always', 'local_ui', 1)`, id, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	// Force revocation to fail after the tombstone write: both must roll back.
	if _, err := s.db.Exec(`CREATE TRIGGER reject_secret_revocation BEFORE UPDATE ON grants BEGIN SELECT RAISE(ABORT, 'revocation blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StageCredentialDelete(c.ID, c.Revision); err == nil {
		t.Fatal("delete succeeded despite failed grant revocation")
	}
	unchanged, err := s.GetCredential(c.ID)
	if err != nil || unchanged.Lifecycle != CredentialReady {
		t.Fatalf("failed revocation committed tombstone: %+v, %v", unchanged, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_secret_revocation`); err != nil {
		t.Fatal(err)
	}
	deleting, err := s.StageCredentialDelete(c.ID, c.Revision)
	if err != nil || deleting.Lifecycle != CredentialDeleting {
		t.Fatalf("stage delete = %+v, err = %v", deleting, err)
	}
	var revoked int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM grants WHERE selector = ? AND verb = 'secret.read' AND revoked_at > 0`, c.ID).Scan(&revoked); err != nil || revoked != 2 {
		t.Fatalf("revoked grants = %d, err = %v", revoked, err)
	}
	deleted, err := s.FinalizeCredentialDelete(c.ID)
	if err != nil || deleted.Lifecycle != CredentialDeleted {
		t.Fatalf("finalize delete = %+v, err = %v", deleted, err)
	}
	stored, err := s.GetCredential(c.ID)
	if err != nil || stored.Lifecycle != CredentialDeleted {
		t.Fatalf("tombstone = %+v, err = %v", stored, err)
	}
	if _, err := s.CreateCredential(c, ""); err == nil {
		t.Fatal("deleted credential id was reused")
	}
}

func TestCredentialFailStage(t *testing.T) {
	for _, lifecycle := range []CredentialLifecycle{CredentialStaged, CredentialUpdating} {
		t.Run(string(lifecycle), func(t *testing.T) {
			s := openTemp(t)
			c := createTestCredential(t, s, "sec_failure")
			if lifecycle == CredentialUpdating {
				if _, err := s.FinalizeCredentialReady(c.ID); err != nil {
					t.Fatal(err)
				}
				var err error
				c, err = s.StageCredentialUpdate(c.ID, 1, c.Label, c.Origin)
				if err != nil {
					t.Fatal(err)
				}
			}
			failed, err := s.FailCredentialStage(c.ID, "daemon_restart")
			if err != nil || failed.Lifecycle != CredentialUnavailable || failed.Reason != "daemon_restart" || failed.Revision != c.Revision {
				t.Fatalf("fail stage = %+v, err = %v", failed, err)
			}
			stored, err := s.GetCredential(c.ID)
			if err != nil || stored.Lifecycle != CredentialUnavailable || stored.Reason != failed.Reason {
				t.Fatalf("persisted failure = %+v, err = %v", stored, err)
			}
		})
	}
}

func TestCredentialUsableAndLists(t *testing.T) {
	s := openTemp(t)
	states := []CredentialLifecycle{CredentialStaged, CredentialReady, CredentialUpdating, CredentialDeleting, CredentialUnavailable, CredentialDeleted}
	for _, state := range states {
		if got := CredentialUsable(state); got != (state == CredentialReady) {
			t.Errorf("CredentialUsable(%q) = %v", state, got)
		}
		c := createTestCredential(t, s, "sec_"+string(state))
		c.Lifecycle = state
		if err := s.Update(func(tx *Tx) error { return tx.PutCredential(c) }); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []CredentialLifecycle{"", "unknown"} {
		if CredentialUsable(state) {
			t.Errorf("unknown lifecycle %q usable", state)
		}
	}
	all, err := s.ListCredentials(false)
	if err != nil || len(all) != len(states) {
		t.Fatalf("all credentials = %+v, err = %v", all, err)
	}
	usable, err := s.ListCredentials(true)
	if err != nil || len(usable) != 1 || usable[0].ID != "sec_ready" {
		t.Fatalf("usable credentials = %+v, err = %v", usable, err)
	}
	unfinished, err := s.ListUnfinishedCredentials()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range unfinished {
		ids = append(ids, c.ID)
	}
	if want := []string{"sec_deleting", "sec_staged", "sec_updating"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("unfinished = %v, want %v", ids, want)
	}
}

func TestCredentialGetMissing(t *testing.T) {
	if _, err := openTemp(t).GetCredential("sec_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing credential error = %v", err)
	}
}

func TestCredentialDeleteEndsApprovalOnceAtomically(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	s.now = fixedLifecycleClock(testNow)
	credential := readyTestCredential(t, s, "sec_approval_delete")
	beforeCredential, err := s.GetCredential(credential.ID)
	if err != nil {
		t.Fatal(err)
	}
	var beforeGrants []Grant
	for _, suffix := range []string{"first", "second"} {
		approval := Approval{
			ID: "approval-secret-" + suffix, SessionID: "ses_t", ProjectID: "prj_t",
			Verb: VerbSecretRead, Selector: credential.ID, Status: ApprovalPending,
			Channel: ApprovalLocalUI, RequestedAt: testNow,
		}
		mustWrite(t, s, func(tx *Tx) error { return tx.PutApproval(approval) })
		approval.Status = ApprovalApproved
		grant := Grant{ID: "grant-secret-" + suffix, Scope: ScopeOnce, Channel: ApprovalLocalUI}
		if _, err := s.DecideApproval(approval, &grant, nil, fixedLifecycleClock(testNow), 2*ApprovalOnceTTL); err != nil {
			t.Fatal(err)
		}
		stored, err := s.GetGrant(grant.ID)
		if err != nil {
			t.Fatal(err)
		}
		beforeGrants = append(beforeGrants, *stored)
	}
	for _, spec := range []struct{ id, selector string }{
		{"grant-project-matching", credential.ID},
		{"grant-project-unrelated", "sec_other"},
	} {
		mustWrite(t, s, func(tx *Tx) error {
			return tx.PutGrant(Grant{
				ID: spec.id, Verb: VerbSecretRead, Selector: spec.selector, Scope: ScopeProject,
				ProjectID: "prj_t", Channel: ApprovalLocalUI, CreatedAt: testNow,
			})
		})
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_second_approval_end BEFORE INSERT ON events
        WHEN NEW.kind = 'policy.grant.invalidated' AND json_extract(NEW.payload,'$.grant_id') = 'grant-secret-second'
        BEGIN SELECT RAISE(ABORT,'injected second grant audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StageCredentialDelete(credential.ID, credential.Revision); err == nil {
		t.Fatal("credential deletion accepted a failed grant audit")
	}
	afterCredential, err := s.GetCredential(credential.ID)
	if err != nil || !reflect.DeepEqual(beforeCredential, afterCredential) {
		t.Fatalf("credential escaped audit rollback: %+v %v", afterCredential, err)
	}
	for _, before := range beforeGrants {
		after, err := s.GetGrant(before.ID)
		if err != nil || !reflect.DeepEqual(before, *after) {
			t.Fatalf("grant escaped audit rollback: %+v %v", after, err)
		}
		if count := grantEventCount(t, s, before.ID); count != 0 {
			t.Fatalf("partial grant audit survived rollback: %d", count)
		}
	}
	project, err := s.GetGrant("grant-project-matching")
	if err != nil || !project.RevokedAt.IsZero() {
		t.Fatalf("Project grant escaped rollback: %+v %v", project, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_second_approval_end`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StageCredentialDelete(credential.ID, credential.Revision); err != nil {
		t.Fatal(err)
	}
	for _, before := range beforeGrants {
		ended, err := s.RevokeApprovalGrant(before.ID, before.ApprovalID, testNow)
		if err != nil || ended.State != "invalidated" || ended.EndReason != "credential_deleted" {
			t.Fatalf("credential grant end: %+v %v", ended, err)
		}
		if count := grantEventCount(t, s, before.ID); count != 1 {
			t.Fatalf("credential grant end audit count: %d", count)
		}
	}
	project, err = s.GetGrant("grant-project-matching")
	if err != nil || project.RevokedAt.IsZero() {
		t.Fatalf("matching Project grant not revoked: %+v %v", project, err)
	}
	unrelated, err := s.GetGrant("grant-project-unrelated")
	if err != nil || !unrelated.RevokedAt.IsZero() {
		t.Fatalf("unrelated Project grant changed: %+v %v", unrelated, err)
	}
	if _, err := s.FinalizeCredentialDelete(credential.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StageCredentialDelete(credential.ID, credential.Revision); err != nil {
		t.Fatal(err)
	}
	for _, before := range beforeGrants {
		if count := grantEventCount(t, s, before.ID); count != 1 {
			t.Fatalf("repeated deletion appended grant audit: %d", count)
		}
	}
}

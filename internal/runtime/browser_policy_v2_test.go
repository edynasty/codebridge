package runtime

import (
	"testing"
)

// Phase 1.6 Slice 2 — Policy v2 browser grant matching and profile
// lifecycle tests (design §2, §8, §9).

const (
	selSiteA     = `{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"https://a.example:443"}`
	selSiteB     = `{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"https://b.example:443"}`
	selStart     = `{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":null}`
	selWildcard  = `{"v":1,"profile_id":"bpr_0000000000000000000000000000000a","site":"*"}`
	profileA     = "bpr_0000000000000000000000000000000a"
	profileNamed = "bpr_0000000000000000000000000000000b"
)

func seedGrant(t *testing.T, s *Store, id, selector, scope, sessionID, projectID string) {
	t.Helper()
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutGrant(Grant{
			ID: id, Verb: "browser.browse", Selector: selector, Scope: GrantScope(scope),
			SessionID: sessionID, ProjectID: projectID, Channel: "local_ui", CreatedAt: testNow,
		})
	})
}

// TestBrowserGrantOnceConsumedAtomically proves `once` is one admitted API
// call: the consumption revokes the grant in the same transaction, so a
// second admission never sees it, while a non-consuming revalidation before
// the first admission still finds it.
func TestBrowserGrantOnceConsumedAtomically(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedGrant(t, s, "grt_once", selSiteA, "once", "ses_t", "")

	// Non-consuming revalidation (the engine gate's check) sees it.
	live, err := s.LiveBrowserGrants("browser.browse", "ses_t", "prj_t", []string{selSiteA}, testNow)
	if err != nil || len(live) != 1 {
		t.Fatalf("live before consume: %v %+v", err, live)
	}
	// First admission consumes.
	g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "prj_t", []string{selSiteA}, testNow)
	if err != nil || g == nil || g.ID != "grt_once" {
		t.Fatalf("consume: %v %+v", err, g)
	}
	// A second admission never sees the consumed once grant.
	g2, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "prj_t", []string{selSiteA}, testNow)
	if err != nil || g2 != nil {
		t.Fatalf("second consume: %v %+v", err, g2)
	}
	live2, err := s.LiveBrowserGrants("browser.browse", "ses_t", "prj_t", []string{selSiteA}, testNow)
	if err != nil || len(live2) != 0 {
		t.Fatalf("live after consume: %v %+v", err, live2)
	}
}

// TestBrowserGrantSessionScopeAttenuation proves a session-scoped grant binds
// to the requesting session: another session never matches.
func TestBrowserGrantSessionScopeAttenuation(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedGrant(t, s, "grt_ses", selSiteA, "session", "ses_t", "")

	if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "", []string{selSiteA}, testNow); err != nil || g == nil {
		t.Fatalf("owning session: %v %+v", err, g)
	}
	// seedGraph has only ses_t; create a second session for the mismatch.
	mustWrite(t, s, func(tx *Tx) error {
		return tx.PutSession(Session{ID: "ses_other", CallerClass: CallerLocalUI, Status: SessionOpen,
			CreatedAt: testNow, UpdatedAt: testNow})
	})
	if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_other", "", []string{selSiteA}, testNow); err != nil || g != nil {
		t.Fatalf("other session matched a session-scoped grant: %v %+v", err, g)
	}
}

// TestBrowserGrantProjectScopeRequiresMatchingProject proves `project`
// requires a nonempty matching Project: a grant scoped to prj_t never
// authorizes a session with no project or a different project.
func TestBrowserGrantProjectScopeRequiresMatchingProject(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s) // ses_t -> prj_t
	seedGrant(t, s, "grt_prj", selSiteA, "project", "", "prj_t")

	if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "prj_t", []string{selSiteA}, testNow); err != nil || g == nil {
		t.Fatalf("matching project: %v %+v", err, g)
	}
	// Empty session project: refused.
	if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "", []string{selSiteA}, testNow); err != nil || g != nil {
		t.Fatalf("empty project matched: %v %+v", err, g)
	}
	// Different project: refused.
	if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "prj_other", []string{selSiteA}, testNow); err != nil || g != nil {
		t.Fatalf("mismatched project matched: %v %+v", err, g)
	}
}

// TestBrowserGrantSelectorIsolation proves matching is exact-string against
// canonical selectors: a different site, the start/null selector, a malformed
// selector and a legacy empty selector never match a site grant.
func TestBrowserGrantSelectorIsolation(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	seedGrant(t, s, "grt_a", selSiteA, "always", "", "")

	for _, sel := range []string{selSiteB, selStart, selWildcard, "", "*", "not json"} {
		if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "", []string{sel}, testNow); err != nil || g != nil {
			t.Fatalf("selector %q matched: %v %+v", sel, err, g)
		}
	}
	// The canonical selector matches (non-destructively, always scope).
	if g, err := s.ConsumeBrowserGrant("browser.browse", "ses_t", "", []string{selSiteA}, testNow); err != nil || g == nil {
		t.Fatalf("canonical selector: %v %+v", err, g)
	}
	// And it is still live: an always grant is never consumed.
	live, err := s.LiveBrowserGrants("browser.browse", "ses_t", "", []string{selSiteA}, testNow)
	if err != nil || len(live) != 1 {
		t.Fatalf("always grant consumed: %v %+v", err, live)
	}
}

// Approval-created durable grants retain their originating caller class. This
// lets a human approve the same exact profile/site for later Sessions without
// turning a remote_ai approval into local_mcp authority. Legacy operator grants
// without approval provenance retain their existing compatibility behavior.
func TestBrowserApprovalDurableGrantBindsCallerClass(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	mustWrite(t, s, func(tx *Tx) error {
		for _, session := range []Session{
			{ID: "ses_same", ProjectID: "prj_t", CallerClass: CallerLocalUI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow},
			{ID: "ses_remote", ProjectID: "prj_t", CallerClass: CallerRemoteAI, Status: SessionOpen, CreatedAt: testNow, UpdatedAt: testNow},
		} {
			if err := tx.PutSession(session); err != nil {
				return err
			}
		}
		if err := tx.PutApproval(Approval{ID: "apr_durable", SessionID: "ses_t", ProjectID: "prj_t", Verb: VerbBrowserBrowse, Selector: selSiteA, Status: ApprovalApproved, Channel: ApprovalLocalUI, RequestedAt: testNow, DecidedAt: testNow}); err != nil {
			return err
		}
		if err := tx.PutGrant(Grant{ID: "grt_durable", Verb: VerbBrowserBrowse, Selector: selSiteA, Scope: ScopeAlways, SessionID: "ses_t", ProjectID: "prj_t", ApprovalID: "apr_durable", Channel: ApprovalLocalUI, CreatedAt: testNow}); err != nil {
			return err
		}
		return tx.PutGrant(Grant{ID: "grt_legacy_compatible", Verb: VerbBrowserBrowse, Selector: selSiteB, Scope: ScopeAlways, Channel: ApprovalLocalUI, CreatedAt: testNow})
	})
	if live, err := s.LiveBrowserGrants(VerbBrowserBrowse, "ses_same", "prj_t", []string{selSiteA}, testNow); err != nil || len(live) != 1 {
		t.Fatalf("same caller class: %+v %v", live, err)
	}
	if live, err := s.LiveBrowserGrants(VerbBrowserBrowse, "ses_remote", "prj_t", []string{selSiteA}, testNow); err != nil || len(live) != 0 {
		t.Fatalf("cross caller class: %+v %v", live, err)
	}
	if live, err := s.LiveBrowserGrants(VerbBrowserBrowse, "ses_remote", "prj_t", []string{selSiteB}, testNow); err != nil || len(live) != 1 {
		t.Fatalf("legacy operator grant compatibility: %+v %v", live, err)
	}
}

// TestBrowserProfileLifecycleStates proves the §9 profile state machine:
// ready -> deleting -> deleted, sticky deleted, and unavailable as the
// uncertain-state park.
func TestBrowserProfileLifecycleStates(t *testing.T) {
	s := openTemp(t)
	created, err := s.CreateBrowserProfile(BrowserProfile{ID: profileA, Kind: BrowserProfileEphemeral, BrowserIdentity: `{"v":1}`})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Lifecycle != BrowserProfileReady {
		t.Fatalf("created lifecycle = %s", created.Lifecycle)
	}
	deleting, err := s.TransitionBrowserProfile(profileA, BrowserProfileDeleting, "test")
	if err != nil || deleting.Lifecycle != BrowserProfileDeleting {
		t.Fatalf("deleting: %v %+v", err, deleting)
	}
	deleted, err := s.TransitionBrowserProfile(profileA, BrowserProfileDeleted, "test")
	if err != nil || deleted.Lifecycle != BrowserProfileDeleted {
		t.Fatalf("deleted: %v %+v", err, deleted)
	}
	// Deleted is sticky: a later transition is a no-op.
	sticky, err := s.TransitionBrowserProfile(profileA, BrowserProfileReady, "test")
	if err != nil || sticky.Lifecycle != BrowserProfileDeleted {
		t.Fatalf("sticky deleted: %v %+v", err, sticky)
	}
	// A named profile follows the same lifecycle machine; unavailable is the
	// uncertain-state park and can be repaired back to ready.
	if _, err := s.CreateBrowserProfile(BrowserProfile{ID: profileNamed, Kind: BrowserProfileNamed}); err != nil {
		t.Fatalf("named profile must be creatable: %v", err)
	}
	un, err := s.TransitionBrowserProfile(profileNamed, BrowserProfileUnavailable, "uncertain")
	if err != nil || un.Lifecycle != BrowserProfileUnavailable {
		t.Fatalf("unavailable: %v %+v", err, un)
	}
	if _, err := s.TransitionBrowserProfile(profileNamed, BrowserProfileReady, "repaired"); err != nil {
		t.Fatalf("repair to ready: %v", err)
	}
}

// TestRecoverSchedulesEphemeralDeletionOnly proves startup recovery marks the
// owned ephemeral profile deleting but never a named profile.
func TestRecoverSchedulesEphemeralDeletionOnly(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	for _, spec := range []struct{ id, kind string }{
		{profileA, "ephemeral"}, {profileNamed, "named"},
	} {
		if _, err := s.CreateBrowserProfile(BrowserProfile{ID: spec.id, Kind: BrowserProfileKind(spec.kind)}); err != nil {
			t.Fatalf("profile %s: %v", spec.id, err)
		}
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_eph", SessionID: "ses_t", ProfileID: profileA}); err != nil {
		t.Fatalf("ephemeral session: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_nam", SessionID: "ses_t", ProfileID: profileNamed}); err != nil {
		t.Fatalf("named session: %v", err)
	}
	recovered, err := s.RecoverBrowserSessionsOnStartup()
	if err != nil || recovered != 2 {
		t.Fatalf("recovered: %v %d", err, recovered)
	}
	eph, err := s.GetBrowserProfile(profileA)
	if err != nil || eph.Lifecycle != BrowserProfileDeleting {
		t.Fatalf("ephemeral after recovery: %v %+v", err, eph)
	}
	nam, err := s.GetBrowserProfile(profileNamed)
	if err != nil || nam.Lifecycle != BrowserProfileReady {
		t.Fatalf("named after recovery: %v %+v", err, nam)
	}
}

// TestNonterminalSessionStateTransitions proves the widened §9 session machine
// accepts auth_required/login/closing and refuses terminal states through the
// nonterminal-only transition.
func TestNonterminalSessionStateTransitions(t *testing.T) {
	s := openTemp(t)
	seedGraph(t, s)
	if _, err := s.CreateBrowserProfile(BrowserProfile{ID: profileA, Kind: BrowserProfileEphemeral}); err != nil {
		t.Fatalf("profile: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_st", SessionID: "ses_t", ProfileID: profileA}); err != nil {
		t.Fatalf("session: %v", err)
	}
	for _, state := range []string{"auth_required", "login", "closing", "active"} {
		out, err := s.UpdateBrowserSessionState("bws_st", BrowserSessionState(state), "test")
		if err != nil || string(out.State) != state {
			t.Fatalf("transition to %s: %v %+v", state, err, out)
		}
	}
	if _, err := s.UpdateBrowserSessionState("bws_st", BrowserClosed, ""); err == nil {
		t.Fatal("a terminal state through the nonterminal transition must be refused")
	}
	// The exclusive ownership survives every nonterminal state: a second
	// session on the same profile is still refused in auth_required.
	if _, err := s.UpdateBrowserSessionState("bws_st", BrowserAuthRequired, "http_auth"); err != nil {
		t.Fatalf("auth_required: %v", err)
	}
	if _, err := s.CreateBrowserSession(BrowserSession{ID: "bws_st2", SessionID: "ses_t", ProfileID: profileA}); err != ErrProfileBusy {
		t.Fatalf("second owner during auth_required: %v", err)
	}
}

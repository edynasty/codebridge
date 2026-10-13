package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestBrowserSafetyIndependentOracleRejectsNavigationAndCountsUnexpectedPosts(t *testing.T) {
	fixture := &browserSafetyFixture{}
	for _, path := range []string{"/before", "/after", "/effect?intent=safety-fixture"} {
		response := httptest.NewRecorder()
		fixture.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if fixture.posts.Load() != 0 || fixture.accepted.Load() != 0 || strings.Contains(response.Body.String(), browserSafetyConfirmation) {
			t.Fatal("GET navigation forged the independent business oracle")
		}
	}
	for index, request := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/unexpected", nil),
		httptest.NewRequest(http.MethodPost, "/effect", strings.NewReader("intent=wrong")),
		httptest.NewRequest(http.MethodPost, "/effect", strings.NewReader(url.Values{"intent": {"safety-fixture"}}.Encode())),
	} {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		fixture.ServeHTTP(response, request)
		if fixture.posts.Load() != int64(index+1) {
			t.Fatal("unexpected POST escaped the no-effect oracle")
		}
		if index < 2 && (fixture.accepted.Load() != 0 || strings.Contains(response.Body.String(), browserSafetyConfirmation)) {
			t.Fatal("malformed submission forged business confirmation")
		}
		if index == 2 && (fixture.accepted.Load() != 1 || !strings.Contains(response.Body.String(), browserSafetyConfirmation)) {
			t.Fatal("valid independent POST did not produce its business confirmation")
		}
	}
}

func TestBrowserSafetyRefusalFailsClosedOnContradictoryEvidence(t *testing.T) {
	for _, test := range []struct {
		name    string
		raw     string
		isError bool
		want    bool
	}{
		{"bare refusal", `{"error":{"category":"approval_required","reason":"site_not_granted"}}`, true, true},
		{"zero result envelope", `{"v":0,"browser_session_id":"","state":"","actions":null,"journal_cursor":0,"error":{"category":"approval_required","reason":"site_not_granted"}}`, true, true},
		{"not MCP error", `{"error":{"category":"approval_required","reason":"site_not_granted"}}`, false, false},
		{"wrong boundary", `{"error":{"category":"invalid_state","reason":"stale_ref"}}`, true, false},
		{"admitted operation", `{"operation_id":"bop_started","error":{"category":"approval_required","reason":"site_not_granted"}}`, true, false},
		{"partial action", `{"actions":[{"status":"completed"}],"error":{"category":"approval_required","reason":"site_not_granted"}}`, true, false},
		{"page content", `{"observation":{"text_excerpt":"private"},"error":{"category":"approval_required","reason":"site_not_granted"}}`, true, false},
		{"admitted Run", `{"run":{"run_id":"run_unexpected"},"error":{"category":"approval_required","reason":"site_not_granted"}}`, true, false},
		{"malformed", `{`, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := browserSafetyRefusal(daemon.MCPProbeResult{IsError: test.isError, Structured: json.RawMessage(test.raw)}, "approval_required", "site_not_granted")
			if (err == nil) != test.want {
				t.Fatalf("refusal classification=%v; want accepted=%t", err, test.want)
			}
		})
	}
}

func TestBrowserSafetyCancellationFenceSeparatesNativeProjectionsFromAdmissions(t *testing.T) {
	before := runtime.Event{Seq: 1, Kind: "run.provider_event", Payload: `{"kind":"tool_call","tool":"browser_observe"}`}
	fence := runtime.Event{Seq: 2, Kind: "run.cancel_requested"}
	terminal := runtime.Event{Seq: 4, Kind: "run.cancelled"}
	for _, test := range []struct {
		name   string
		events []runtime.Event
		want   bool
	}{
		{"ordered cancellation", []runtime.Event{before, fence, terminal}, true},
		{"late native projection", []runtime.Event{before, fence, {Seq: 3, Kind: "run.provider_event", TurnRef: "native-call", Payload: `{"kind":"tool_call","tool":"browser_observe"}`}, terminal}, true},
		{"late actual admission", []runtime.Event{before, fence, {Seq: 3, Kind: "run.provider_event", Payload: `{"kind":"tool_call","tool":"browser_observe"}`}, terminal}, false},
		{"no durable fence", []runtime.Event{before, terminal}, false},
		{"no cancelled terminal", []runtime.Event{before, fence}, false},
		{"terminal before fence", []runtime.Event{{Seq: 1, Kind: "run.cancelled"}, fence}, false},
		{"duplicate fence", []runtime.Event{before, fence, {Seq: 3, Kind: "run.cancel_requested"}, terminal}, false},
		{"contradictory success", []runtime.Event{before, fence, {Seq: 3, Kind: "run.completed"}, terminal}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			seq, err := browserSafetyCancelFence(test.events)
			if (err == nil) != test.want || (test.want && seq != 2) {
				t.Fatalf("fence=(%d,%v); want accepted=%t", seq, err, test.want)
			}
		})
	}
}

func TestBrowserSafetyExactOwnedGrantRevocationAndRestore(t *testing.T) {
	store, selector := browserSafetyGrantStore(t)
	otherSite := browserSafetySelector("bpr_11111111111111111111111111111111", "http://127.0.0.1:23457")
	otherProfile := browserSafetySelector("bpr_22222222222222222222222222222222", "http://127.0.0.1:23456")
	for _, grant := range []runtime.Grant{
		browserSafetyTestGrant("grt_owned", selector, "ses_smoke"),
		browserSafetyTestGrant("grt_other_session", selector, "ses_other"),
		browserSafetyTestGrant("grt_other_site", otherSite, "ses_smoke"),
		browserSafetyTestGrant("grt_other_profile", otherProfile, "ses_smoke"),
	} {
		browserSafetySeedGrant(t, store, grant)
	}
	saved, revokedAt, err := revokeBrowserSafetyGrant(store, selector)
	if err != nil || saved.ID != "grt_owned" || revokedAt.IsZero() {
		t.Fatalf("owned revocation=(%s,%v,%v)", saved.ID, revokedAt, err)
	}
	for _, id := range []string{"grt_owned", "grt_other_session", "grt_other_site", "grt_other_profile"} {
		grant, err := store.GetGrant(id)
		if err != nil || grant.RevokedAt.IsZero() == (id == "grt_owned") {
			t.Fatalf("revocation touched incorrect authority %s: %+v %v", id, grant, err)
		}
	}
	if err := restoreBrowserSafetyGrant(store, saved, revokedAt); err != nil {
		t.Fatal(err)
	}
	restored, err := store.GetGrant(saved.ID)
	if err != nil || *restored != saved {
		t.Fatalf("restore widened or changed the original approval grant: %+v %v", restored, err)
	}
	// A concurrent authority edit must not be overwritten by acceptance cleanup.
	saved, revokedAt, err = revokeBrowserSafetyGrant(store, selector)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(tx *runtime.Tx) error {
		current, err := tx.GetGrant(saved.ID)
		if err != nil {
			return err
		}
		current.ExpiresAt = current.ExpiresAt.Add(-time.Minute)
		return tx.PutGrant(*current)
	}); err != nil {
		t.Fatal(err)
	}
	if err := restoreBrowserSafetyGrant(store, saved, revokedAt); err == nil {
		t.Fatal("restore overwrote a concurrently changed fixture grant")
	}
	changed, err := store.GetGrant(saved.ID)
	if err != nil || changed.RevokedAt.IsZero() {
		t.Fatal("failed restoration revived changed authority")
	}
}

func TestBrowserSafetyAmbiguousOrBroadAuthorityCannotBeRevoked(t *testing.T) {
	store, selector := browserSafetyGrantStore(t)
	browserSafetySeedGrant(t, store, browserSafetyTestGrant("grt_first", selector, "ses_smoke"))
	browserSafetySeedGrant(t, store, browserSafetyTestGrant("grt_second", selector, "ses_smoke"))
	if _, _, err := revokeBrowserSafetyGrant(store, selector); err == nil {
		t.Fatal("ambiguous exact grants were automatically revoked")
	}
	for _, id := range []string{"grt_first", "grt_second"} {
		grant, err := store.GetGrant(id)
		if err != nil || !grant.RevokedAt.IsZero() {
			t.Fatal("ambiguous revocation modified authority")
		}
	}
	for _, site := range []string{"*", "", "https://example.com:443", "http://127.0.0.1:23456/path", "http://127.0.0.1:23456?query=1"} {
		broad := browserSafetySelector("bpr_11111111111111111111111111111111", site)
		if browserSafetyOwnedGrant(browserSafetyTestGrant("grt_broad", broad, "ses_smoke"), broad) {
			t.Fatalf("non-fixture selector accepted as owned authority: %s", site)
		}
	}
}

func browserSafetyGrantStore(t *testing.T) (*runtime.Store, string) {
	t.Helper()
	store, err := runtime.Open(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	now := time.Now()
	if err := store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_smoke", Name: "safety grant isolation", CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		for _, id := range []string{"ses_smoke", "ses_other"} {
			if err := tx.PutSession(runtime.Session{ID: id, ProjectID: "prj_smoke", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return store, browserSafetySelector("bpr_11111111111111111111111111111111", "http://127.0.0.1:23456")
}

func browserSafetyTestGrant(id, selector, session string) runtime.Grant {
	return runtime.Grant{ID: id, Verb: runtime.VerbBrowserBrowse, Selector: selector, Scope: runtime.ScopeSession, SessionID: session, ProjectID: "prj_smoke", ApprovalID: "apr_" + id, Channel: runtime.ApprovalLocalUI, CreatedAt: time.Now().Truncate(time.Millisecond), ExpiresAt: time.Now().Add(time.Hour).Truncate(time.Millisecond)}
}

func browserSafetySeedGrant(t *testing.T, store *runtime.Store, grant runtime.Grant) {
	t.Helper()
	if err := store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutApproval(runtime.Approval{ID: grant.ApprovalID, SessionID: grant.SessionID, ProjectID: grant.ProjectID, Verb: grant.Verb, Selector: grant.Selector, Status: runtime.ApprovalApproved, Channel: grant.Channel, RequestedAt: grant.CreatedAt, DecidedAt: grant.CreatedAt}); err != nil {
			return err
		}
		return tx.PutGrant(grant)
	}); err != nil {
		t.Fatal(err)
	}
}

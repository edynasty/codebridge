package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

const secureFillTestUser = "vault-user-unique@example.test"
const secureFillTestPassword = "vault-password-unique-739!"

type secureFillFixture struct {
	d                  *Daemon
	fake               *fakeBrowserEngine
	bws, page, session string
	credential         credentialMetadata
	input              browserActInput
	journalBaseline    int
}

func newSecureFillFixture(t *testing.T, grant bool, scope string) *secureFillFixture {
	t.Helper()
	fake := newFakeBrowserEngine()
	bws, page, session := slice3Session(t, fake, "ses_securefill", "https://secure.example:443/login")
	d := fakeLastDaemon(t)
	d.cfg.Secrets = newMemorySecretStore()
	credential, cerr := d.credentialCreate("Test login", "https://secure.example:443", secureFillTestUser, secureFillTestPassword, "")
	if cerr != nil {
		t.Fatalf("credential create: %v", cerr)
	}
	rec, err := credentialStore(d.cfg.Store).GetCredential(credential.ID)
	if err != nil || rec.Lifecycle != "ready" {
		t.Fatalf("ready credential: %+v, %v", rec, err)
	}
	slice3MutateNode(t, fake, session, "Search", func(n *fakeDOMNode) { n.formID = "login" })
	slice3MutateNode(t, fake, session, "Passcode", func(n *fakeDOMNode) { n.formID = "login" })
	if grant {
		seedApprovalSession(t, d.cfg.Store, "ses_securefill", testCallerLocalUI)
		req, err := d.approvals.requestApproval("ses_securefill", testCallerLocalUI, verbSecretRead, credential.ID, "Read test login")
		if err != nil {
			t.Fatalf("request secret approval: %v", err)
		}
		if _, err := d.approvals.decideLocal(req.ApprovalID, "allow", scope); err != nil {
			t.Fatalf("decide secret approval: %v", err)
		}
		live, err := approvalStore(d.cfg.Store).LiveGrants(verbSecretRead, credential.ID, "ses_securefill", time.Now())
		if err != nil || len(live) != 1 || live[0].Channel != "local_ui" {
			t.Fatalf("local secret grant: %+v, %v", live, err)
		}
	}
	obs := slice3ObserveOne(t, d, bws, "ses_securefill", page)
	var user, pass string
	for _, target := range obs.Targets {
		if target.Name == "Search" {
			user = target.Ref
		}
		if target.InputKind == "password" {
			pass = target.Ref
		}
	}
	if user == "" || pass == "" {
		t.Fatalf("missing credential field refs: %+v", obs.Targets)
	}
	return &secureFillFixture{d: d, fake: fake, bws: bws, page: page, session: session, credential: credential, journalBaseline: len(readActionJournal(t, d, bws)),
		input: browserActInput{BrowserSessionID: bws, SessionID: "ses_securefill", PageID: page, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "secure_fill", CredentialID: credential.ID, UsernameRef: user, PasswordRef: pass}}}}
}

func (f *secureFillFixture) journal(t *testing.T) []actionJournalEntry {
	t.Helper()
	return readActionJournal(t, f.d, f.bws)[f.journalBaseline:]
}

func (f *secureFillFixture) assertNoWrites(t *testing.T) {
	t.Helper()
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	if len(f.fake.filled) != 0 {
		t.Fatalf("unexpected field writes: %+v", f.fake.filled)
	}
}

func (f *secureFillFixture) assertPhases(t *testing.T, res browserResultOutput, terminal string) {
	t.Helper()
	entries := f.journal(t)
	if len(entries) != 2 || !reflect.DeepEqual(phasesOf(entries, res.OperationID, 0), []string{"started", terminal}) {
		t.Fatalf("action journal: %+v", entries)
	}
	assertJournalClosed(t, entries, 0)
	events, err := f.d.cfg.Store.EventsForStream(runtime.StreamBrowser(f.bws), 0, 0)
	if err != nil {
		t.Fatalf("journal metadata: %v", err)
	}
	for _, ev := range events {
		if ev.Kind != "browser.action" {
			continue
		}
		var payload struct {
			CredentialID string `json:"credential_id"`
			OperationID  string `json:"operation_id"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("credential journal payload: %v", err)
		}
		if payload.OperationID != res.OperationID {
			continue
		}
		if payload.CredentialID != f.credential.ID {
			t.Fatalf("credential journal metadata: %s", ev.Payload)
		}
		if strings.Contains(string(ev.Payload), secureFillTestUser) || strings.Contains(string(ev.Payload), secureFillTestPassword) {
			t.Fatalf("secret in journal: %s", ev.Payload)
		}
	}
}

func TestSecureFillHappyPath(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	// Simulate page reflection after the write, not a mock Result echo.
	f.fake.secureFillHook = func() {
		f.fake.mu.Lock()
		f.fake.titles[f.session] = secureFillTestUser + " " + secureFillTestPassword
		f.fake.mu.Unlock()
	}
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || len(res.Actions) != 1 || res.Actions[0].Status != "completed" || !reflect.DeepEqual(res.Actions[0].Effects, []string{"value_changed"}) || res.Error != nil {
		t.Fatalf("secure fill result: %+v, %v", res, cerr)
	}
	f.fake.mu.Lock()
	user, pass := f.fake.filled[102], f.fake.filled[103]
	f.fake.mu.Unlock()
	if user != secureFillTestUser || pass != secureFillTestPassword {
		t.Fatalf("field values: username=%q password=%q", user, pass)
	}
	f.assertPhases(t, res, "completed")
	if res.Observation == nil {
		t.Fatalf("fresh observation missing: %+v", res)
	}
	fresh := slice3ObserveOne(t, f.d, f.bws, "ses_securefill", f.page)
	for name, value := range map[string]any{"result": res, "fresh observation": fresh} {
		wire, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		if strings.Contains(string(wire), secureFillTestUser) || strings.Contains(string(wire), secureFillTestPassword) {
			t.Fatalf("secret exposed in %s: %s", name, wire)
		}
		if name == "result" && strings.Contains(string(wire), `"dispatch"`) {
			t.Fatalf("successful result has dispatch error field: %s", wire)
		}
	}
}

func TestSecureFillShortCredentialReflection(t *testing.T) {
	for _, tc := range []struct{ name, username, password string }{
		{"one_byte", "Q", "Z"},
		{"two_bytes", "UV", "XY"},
		{"three_bytes", "UVW", "XYZ"},
		{"two_byte_unicode", "λ", "π"},
		{"three_byte_unicode", "界", "密"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSecureFillFixture(t, true, "session")
			updated, cerr := f.d.credentialUpdate(f.credential.ID, f.credential.Revision, "Synthetic short login", f.credential.Origin, tc.username, tc.password)
			if cerr != nil {
				t.Fatal("valid short synthetic credential update refused", cerr)
			}
			f.credential = updated
			f.fake.secureFillHook = func() {
				f.fake.mu.Lock()
				f.fake.titles[f.session] = tc.username + " / " + tc.password
				f.fake.mu.Unlock()
			}
			res, cerr := f.d.actBrowser(context.Background(), f.input)
			if cerr != nil || res.Error != nil || len(res.Actions) != 1 || res.Actions[0].Status != "completed" {
				t.Fatal("authorized synthetic fill failed", cerr)
			}
			f.fake.mu.Lock()
			filled := f.fake.filled[102] == tc.username && f.fake.filled[103] == tc.password
			f.fake.mu.Unlock()
			if !filled {
				t.Fatal("authorized fill did not preserve exact synthetic input")
			}
			fresh := slice3ObserveOne(t, f.d, f.bws, "ses_securefill", f.page)
			for _, obs := range []*observationOutput{res.Observation, fresh} {
				if obs == nil || obs.Title != redactedPlaceholder+" / "+redactedPlaceholder {
					t.Fatal("accepted short credential reflected into immediate or subsequent observation")
				}
			}
			f.assertPhases(t, res, "completed")
		})
	}
}

func TestKnownSecretRedactionSinglePass(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		values            []string
	}{
		{"empty_ignored", "public", "public", []string{""}},
		{"placeholder_not_rescanned", "a e d r c t", strings.TrimSpace(strings.Repeat(redactedPlaceholder+" ", 6)), []string{"a", "e", "d", "r", "c", "t"}},
		{"overlap_longest_first", "abc abc", redactedPlaceholder + " " + redactedPlaceholder, []string{"a", "abc", "bc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newSecretRedactor()
			for _, value := range tc.values {
				r.register(value)
			}
			if got := r.redact(tc.input); got != tc.want {
				t.Fatalf("single-pass redaction: %q, want %q", got, tc.want)
			}
		})
	}
	r := newSecretRedactor()
	r.max = 2
	r.register("first-value")
	r.register("second-value")
	r.register("second-value")
	r.register("third-value")
	if got := r.redact("first-value second-value third-value"); got != "first-value "+redactedPlaceholder+" "+redactedPlaceholder {
		t.Fatal("bounded cache did not retire exactly the evicted value")
	}
}

func TestSecureFillPreflightRefusals(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		grant        bool
	}{
		{"duplicate", "invalid_params", true}, {"staged", "credential_unavailable", true},
		{"unavailable", "credential_unavailable", true}, {"origin", "origin_mismatch", true},
		{"no_grant", "credential_not_granted", false}, {"non_password", "form_mismatch", true},
		{"different_forms", "form_mismatch", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSecureFillFixture(t, tc.grant, "session")
			switch tc.name {
			case "duplicate":
				f.input.Actions = append(f.input.Actions, f.input.Actions[0])
			case "staged":
				_, err := credentialStore(f.d.cfg.Store).StageCredentialUpdate(f.credential.ID, f.credential.Revision, "Updating", f.credential.Origin)
				if err != nil {
					t.Fatalf("stage: %v", err)
				}
			case "unavailable":
				if _, err := credentialStore(f.d.cfg.Store).StageCredentialUpdate(f.credential.ID, f.credential.Revision, "Updating", f.credential.Origin); err != nil {
					t.Fatalf("stage unavailable: %v", err)
				}
				_, err := credentialStore(f.d.cfg.Store).FailCredentialStage(f.credential.ID, "test_unavailable")
				if err != nil {
					t.Fatalf("fail credential: %v", err)
				}
			case "origin":
				seedV2GrantUnique(t, f.d, "ses_securefill", mustSelector(t, slice3ProfileID(t, f.d, f.bws), "https://other.example:443"), "securefill_other")
				if _, err := f.d.navigateBrowser(context.Background(), f.bws, "ses_securefill", "https://other.example:443/login"); err != nil {
					t.Fatalf("navigate other origin: %v", err)
				}
				f.journalBaseline = len(readActionJournal(t, f.d, f.bws))
				obs := slice3ObserveOne(t, f.d, f.bws, "ses_securefill", f.page)
				f.input.ObservationID = obs.ObservationID
				for _, target := range obs.Targets {
					if target.Name == "Search" {
						f.input.Actions[0].UsernameRef = target.Ref
					}
					if target.InputKind == "password" {
						f.input.Actions[0].PasswordRef = target.Ref
					}
				}
			case "non_password":
				obs := slice3ObserveOne(t, f.d, f.bws, "ses_securefill", f.page)
				f.input.ObservationID = obs.ObservationID
				f.input.Actions[0].UsernameRef = refByName(t, obs, "textbox", "Search")
				f.input.Actions[0].PasswordRef = refByName(t, obs, "button", "Submit")
			case "different_forms":
				slice3MutateNode(t, f.fake, f.session, "Passcode", func(n *fakeDOMNode) { n.formID = "other" })
			}
			res, cerr := f.d.actBrowser(context.Background(), f.input)
			if tc.name == "different_forms" {
				// Form ownership is checked by the read-only engine probe after shape preflight.
				if cerr != nil || res.Error == nil || res.Error.Reason != tc.reason || res.Error.Dispatch != "none" || res.Actions[0].Status != "refused" {
					t.Fatalf("probe refusal: %+v, %v", res, cerr)
				}
			} else {
				if cerr == nil || cerr.Reason != tc.reason || res.OperationID != "" || res.Error != nil {
					t.Fatalf("preflight refusal: %+v, %v", res, cerr)
				}
				// A pre-admission broker error has no Result/dispatch field: no dispatch occurred.
				if tc.name == "no_grant" && cerr.Category != "approval_required" {
					t.Fatalf("approval category: %+v", cerr)
				}
			}
			if entries := f.journal(t); len(entries) != 0 {
				t.Fatalf("refusal journaled actions: %+v", entries)
			}
			f.assertNoWrites(t)
			if tc.name == "no_grant" {
				pending, err := approvalStore(f.d.cfg.Store).ListPendingApprovals()
				if err != nil || len(pending) != 1 || pending[0].Verb != verbSecretRead || pending[0].Selector != f.credential.ID || pending[0].Status != "pending" {
					t.Fatalf("pending secret approval: %+v, %v", pending, err)
				}
			}
		})
	}
}

// The seam revokes a real once grant atomically immediately before dispatch's
// consumption, then delegates again to prove the durable grant is now absent.
type secureFillRevokeStore struct {
	Store
	BrowserBrokerStore
	CredentialStore
	ApprovalStore
	revoked *GrantRecord
}

func (s *secureFillRevokeStore) JournalHead() (int64, error) { return s.Store.JournalHead() }

func (s *secureFillRevokeStore) ConsumeBrowserGrant(verb, session, project string, selectors []string, at time.Time) (*GrantRecord, error) {
	if verb == verbSecretRead {
		grant, err := s.BrowserBrokerStore.ConsumeBrowserGrant(verb, session, project, selectors, at)
		if err != nil {
			return nil, err
		}
		s.revoked = grant
	}
	return s.BrowserBrokerStore.ConsumeBrowserGrant(verb, session, project, selectors, at)
}

func TestSecureFillRevokedBeforeEffect(t *testing.T) {
	f := newSecureFillFixture(t, true, "once")
	base := f.d.cfg.Store
	seam := &secureFillRevokeStore{Store: base, BrowserBrokerStore: browserBrokerStore(base), CredentialStore: credentialStore(base), ApprovalStore: approvalStore(base)}
	f.d.cfg.Store = seam
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error == nil || res.Error.Reason != "credential_not_granted" || res.Error.Dispatch != "none" || res.Actions[0].Status != "refused" {
		t.Fatalf("revoked result: %+v, %v", res, cerr)
	}
	if seam.revoked == nil {
		t.Fatal("real once grant was not revoked at dispatch")
	}
	live, err := seam.LiveGrants(verbSecretRead, f.credential.ID, "ses_securefill", time.Now())
	if err != nil || len(live) != 0 {
		t.Fatalf("revoked store state: %+v, %v", live, err)
	}
	entries := f.journal(t)
	assertNoRecordFor(t, entries, res.OperationID)
	if len(entries) != 0 {
		t.Fatalf("revoked fill journal: %+v", entries)
	}
	f.assertNoWrites(t)
}

func TestSecureFillPostBoundaryGuardRefusal(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	f.fake.secureFillHook = func() { f.fake.mu.Lock(); f.fake.secureFillMode = "stale_user"; f.fake.mu.Unlock() }
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error == nil || res.Error.Dispatch != "started" || res.Error.Reason != "stale_ref" || res.Actions[0].Status != "refused" || !reflect.DeepEqual(res.Actions[0].Effects, []string{"no_observable_change"}) {
		t.Fatalf("post-boundary refusal: %+v, %v", res, cerr)
	}
	f.assertPhases(t, res, "completed")
	f.assertNoWrites(t)
	entries := f.journal(t)
	if !reflect.DeepEqual(entries[1].Effects, []string{"no_observable_change"}) {
		t.Fatalf("confirmed no-effect journal: %+v", entries)
	}
}

func TestSecureFillUnknownOutcome(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	f.fake.secureFillMode = "unknown"
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Actions[0].Status != "unknown" || res.Error == nil || res.Error.Dispatch != "unknown" {
		t.Fatalf("unknown result: %+v, %v", res, cerr)
	}
	f.assertPhases(t, res, "unknown")
	f.fake.mu.Lock()
	dispatched := f.fake.dispatchCount
	f.fake.mu.Unlock()
	if dispatched != 1 {
		t.Fatalf("unknown dispatch count: %d", dispatched)
	}
}

func TestSecureFillMissingKeychainItem(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	rec, err := credentialStore(f.d.cfg.Store).GetCredential(f.credential.ID)
	if err != nil {
		t.Fatalf("read credential: %v", err)
	}
	if err := f.d.cfg.Secrets.Delete(rec.KeychainRef); err != nil {
		t.Fatalf("delete secret: %v", err)
	}
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Actions[0].Status != "refused" || res.Error == nil || res.Error.Reason != "keychain_item_missing" || res.Error.Dispatch != "none" {
		t.Fatalf("missing keychain result: %+v, %v", res, cerr)
	}
	session, err := browserBrokerStore(f.d.cfg.Store).GetBrowserSession(f.bws)
	if err != nil || session.State == "auth_required" {
		t.Fatalf("missing item must not look like a lock: %+v, %v", session, err)
	}
	after, gerr := credentialStore(f.d.cfg.Store).GetCredential(f.credential.ID)
	if gerr != nil {
		t.Fatalf("re-read credential: %v", gerr)
	}
	if after.Lifecycle != "unavailable" || after.Reason != "keychain_item_missing" {
		t.Fatalf("a ready credential whose Keychain item is gone must fail closed, got %+v", after)
	}
	entries := f.journal(t)
	assertNoRecordFor(t, entries, res.OperationID)
	if len(entries) != 0 {
		t.Fatalf("missing keychain journal: %+v", entries)
	}
	f.assertNoWrites(t)
}

func TestSecureFillAncestorChainReadsNothing(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	secrets := f.d.cfg.Secrets.(*memorySecretStore)
	f.fake.originChain = []string{"https://cdn.example.test:443/middle", "https://secure.example:443/login"}
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error == nil || res.Error.Reason != "origin_mismatch" || res.Error.Dispatch != "none" {
		t.Fatalf("ancestor refusal: %+v, %v", res, cerr)
	}
	if secrets.countReads() != 0 {
		t.Fatalf("pre-effect refusal read the secret %d times", secrets.countReads())
	}
	f.assertNoWrites(t)
	if entries := f.journal(t); len(entries) != 0 {
		t.Fatalf("ancestor refusal journaled: %+v", entries)
	}
}

func TestSecureFillLockedDistinctFromMissing(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	f.d.cfg.Secrets.(*memorySecretStore).failRead = true
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error == nil || res.Error.Reason != "auth_required" || res.Error.Dispatch != "none" {
		t.Fatalf("locked result: %+v, %v", res, cerr)
	}
	session, err := browserBrokerStore(f.d.cfg.Store).GetBrowserSession(f.bws)
	if err != nil || session.State != "auth_required" || session.Reason != "keychain_locked" {
		t.Fatalf("lock transition: %+v, %v", session, err)
	}
	after, err := credentialStore(f.d.cfg.Store).GetCredential(f.credential.ID)
	if err != nil || after.Lifecycle != "ready" {
		t.Fatalf("a lock must not fail the row closed: %+v, %v", after, err)
	}
}

func TestSecureFillRevisionChangeAfterRead(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	secrets := f.d.cfg.Secrets.(*memorySecretStore)
	secrets.readDelay = func() {
		if _, err := credentialStore(f.d.cfg.Store).StageCredentialUpdate(f.credential.ID, f.credential.Revision, "Changed", f.credential.Origin); err != nil {
			t.Errorf("stage during read: %v", err)
		}
	}
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error == nil || res.Error.Dispatch != "none" || res.Actions[0].Status != "refused" {
		t.Fatalf("revision race: %+v, %v", res, cerr)
	}
	if secrets.countReads() != 1 {
		t.Fatalf("reads = %d, want 1", secrets.countReads())
	}
	f.assertNoWrites(t)
	if entries := f.journal(t); len(entries) != 0 {
		t.Fatalf("revision race journaled: %+v", entries)
	}
}

func TestSecureFillApprovalOmitsLabel(t *testing.T) {
	f := newSecureFillFixture(t, false, "session")
	_, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr == nil || cerr.Reason != "credential_not_granted" {
		t.Fatalf("missing grant: %+v", cerr)
	}
	pending, err := approvalStore(f.d.cfg.Store).ListPendingApprovals()
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %+v, %v", pending, err)
	}
	if strings.Contains(pending[0].Reason, "Test login") || !strings.Contains(pending[0].Reason, f.credential.ID) {
		t.Fatalf("approval metadata must name the id only: %+v", pending[0])
	}
}

func TestBrowserCredentialsRejectsOtherCallerSession(t *testing.T) {
	d, store := browserTestDaemon(t, BrowserPolicyAsk, func() browserEngine { return newFakeBrowserEngine() })
	d.cfg.Secrets = newMemorySecretStore()
	seedApprovalSession(t, store, "ses_owner", string(CallerLocalMCP))
	seedApprovalSession(t, store, "ses_other", string(CallerRemoteAI))
	seedApprovalSession(t, store, "ses_ui", testCallerLocalUI)
	adapter := store.(*runtimeStoreAdapter)
	now := time.Now().UTC()
	if err := adapter.store.Update(func(tx *runtime.Tx) error {
		return tx.PutSession(runtime.Session{
			ID: "ses_closed", CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionArchived,
			CreatedAt: now, UpdatedAt: now,
		})
	}); err != nil {
		t.Fatalf("archive session: %v", err)
	}
	created, cerr := d.credentialCreate("Owned", "https://owned.example:443", "owned-user", "owned-secret-value", "")
	if cerr != nil {
		t.Fatalf("create: %v", cerr)
	}
	out, cerr := d.browserCredentialsForCaller(CallerLocalMCP, "ses_owner")
	if cerr != nil || len(out.Credentials) != 1 || out.Credentials[0].ID != created.ID {
		t.Fatalf("owner list: %+v, %v", out, cerr)
	}
	wire, err := json.Marshal(out)
	if err != nil || strings.Contains(string(wire), "owned-secret-value") || strings.Contains(string(wire), "owned-user") {
		t.Fatalf("metadata leaked a secret: %s", wire)
	}
	for _, tc := range []struct {
		class CallerClass
		id    string
	}{
		{CallerRemoteAI, "ses_owner"},
		{CallerLocalMCP, "ses_other"},
		{CallerLocalMCP, "ses_ui"},
		{CallerLocalMCP, "ses_closed"},
		{CallerLocalMCP, "ses_missing"},
	} {
		if _, cerr := d.browserCredentialsForCaller(tc.class, tc.id); cerr == nil || cerr.Reason != "session_not_owned" {
			t.Fatalf("cite %s as %s: %+v", tc.id, tc.class, cerr)
		}
	}
}

func TestSecureFillBoundaryMutationBeforeEffect(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		mutate       func(*testing.T, *secureFillFixture)
	}{
		{"update", "stale_ref", func(t *testing.T, f *secureFillFixture) {
			if _, err := credentialStore(f.d.cfg.Store).StageCredentialUpdate(f.credential.ID, f.credential.Revision, "Changed", f.credential.Origin); err != nil {
				t.Errorf("stage update: %v", err)
			}
		}},
		{"delete", "stale_ref", func(t *testing.T, f *secureFillFixture) {
			if _, err := credentialStore(f.d.cfg.Store).StageCredentialDelete(f.credential.ID, f.credential.Revision); err != nil {
				t.Errorf("stage delete: %v", err)
			}
		}},
		{"revoke_session", "credential_not_granted", func(t *testing.T, f *secureFillFixture) {
			live, err := approvalStore(f.d.cfg.Store).LiveGrants(verbSecretRead, f.credential.ID, "ses_securefill", time.Now())
			if err != nil || len(live) != 1 {
				t.Errorf("live grant: %+v, %v", live, err)
				return
			}
			revoked := live[0]
			revoked.RevokedAt = time.Now()
			if err := f.d.cfg.Store.(*runtimeStoreAdapter).store.Update(func(tx *runtime.Tx) error {
				return tx.PutGrant(toRuntimeGrant(revoked))
			}); err != nil {
				t.Errorf("revoke: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSecureFillFixture(t, true, "session")
			f.fake.secureFillPreBoundary = func() { tc.mutate(t, f) }
			res, cerr := f.d.actBrowser(context.Background(), f.input)
			if cerr != nil || res.Error == nil || res.Error.Dispatch != "none" || res.Error.Reason != tc.reason || res.Actions[0].Status != "refused" {
				t.Fatalf("boundary refusal: %+v, %v", res, cerr)
			}
			f.assertNoWrites(t)
			f.fake.mu.Lock()
			dispatched := f.fake.dispatchCount
			f.fake.mu.Unlock()
			if dispatched != 0 {
				t.Fatalf("effect boundary crossed: dispatchCount=%d", dispatched)
			}
			if entries := f.journal(t); len(entries) != 0 {
				t.Fatalf("pre-effect mutation journaled started: %+v", entries)
			}
		})
	}
}

func TestSecureFillOnceGrantStillDispatches(t *testing.T) {
	f := newSecureFillFixture(t, true, "once")
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error != nil || res.Actions[0].Status != "completed" {
		t.Fatalf("once grant must still dispatch: %+v, %v", res, cerr)
	}
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	if f.fake.filled[103] != secureFillTestPassword {
		t.Fatalf("once grant wrote nothing: %+v", f.fake.filled)
	}
}

type secureFillJournalStore struct {
	Store
	BrowserBrokerStore
	CredentialStore
	ApprovalStore
	failPhase string
}

func (s *secureFillJournalStore) JournalHead() (int64, error) { return s.Store.JournalHead() }

func (s *secureFillJournalStore) BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase string, index int, effects []string) error {
	if s.failPhase == phase && actionKind == "secure_fill" {
		return errors.New("injected: secure_fill journal failure for phase " + phase)
	}
	return s.BrowserBrokerStore.BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase, index, effects)
}

func TestSecureFillJournalFailureBeforeEffect(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	base := f.d.cfg.Store
	f.d.cfg.Store = &secureFillJournalStore{
		Store: base, BrowserBrokerStore: browserBrokerStore(base),
		CredentialStore: credentialStore(base), ApprovalStore: approvalStore(base),
		failPhase: "started",
	}
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Error == nil || res.Error.Reason != "journal_unavailable" || res.Error.Dispatch != "none" || res.Actions[0].Status != "skipped" {
		t.Fatalf("pre-effect journal failure: %+v, %v", res, cerr)
	}
	f.assertNoWrites(t)
}

func TestSecureFillJournalFailureAfterDispatch(t *testing.T) {
	f := newSecureFillFixture(t, true, "session")
	base := f.d.cfg.Store
	f.d.cfg.Store = &secureFillJournalStore{
		Store: base, BrowserBrokerStore: browserBrokerStore(base),
		CredentialStore: credentialStore(base), ApprovalStore: approvalStore(base),
		failPhase: "completed",
	}
	res, cerr := f.d.actBrowser(context.Background(), f.input)
	if cerr != nil || res.Actions[0].Status != "unknown" || res.Error == nil || res.Error.Reason != "journal_unavailable" || res.Error.Dispatch != "unknown" {
		t.Fatalf("post-dispatch journal failure: %+v, %v", res, cerr)
	}
	if res.Observation != nil || res.ObservationUnavailable == "" {
		t.Fatalf("page output was not withheld: %+v", res)
	}
	f.fake.mu.Lock()
	writes := len(f.fake.filled)
	f.fake.mu.Unlock()
	if writes == 0 {
		t.Fatal("post-dispatch fault must be a real write, not a skipped action")
	}
	if _, aerr := f.d.actBrowser(context.Background(), f.input); aerr == nil {
		t.Fatal("unknown secure_fill was replayed")
	}
	f.fake.mu.Lock()
	defer f.fake.mu.Unlock()
	if len(f.fake.filled) != writes {
		t.Fatalf("replay wrote again: %+v", f.fake.filled)
	}
}

type countingSecretStore struct {
	SecretStore
	purges int
}

func (c *countingSecretStore) PurgeForeignNamespaces() error {
	c.purges++
	return c.SecretStore.PurgeForeignNamespaces()
}

func TestStartupDoesNotPurgeForeignCredentialNamespaces(t *testing.T) {
	d, _ := browserTestDaemon(t, BrowserPolicyAsk, nil)
	own := newMemorySecretStore()
	foreign := newMemorySecretStore()
	if err := foreign.Write("sec_other_install", SecretMaterial{Username: []byte("other-user"), Password: []byte("other-secret")}); err != nil {
		t.Fatalf("foreign write: %v", err)
	}
	counter := &countingSecretStore{SecretStore: own}
	d.cfg.Secrets = counter
	d.recoverCredentialsOnStartup()
	if counter.purges != 0 {
		t.Fatalf("startup purged foreign namespaces %d times", counter.purges)
	}
	got, err := foreign.Read("sec_other_install")
	if err != nil || string(got.Password) != "other-secret" {
		t.Fatalf("other install was destroyed: %+v, %v", got, err)
	}
	if _, err := own.Read("sec_other_install"); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("current install adopted a foreign item: %v", err)
	}
}

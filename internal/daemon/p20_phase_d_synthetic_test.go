package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

// This exercises the product callback and durable authority with synthetic
// material and a fake engine. It is not Chromium, Keychain or native-model
// qualification; those gates must retain separate evidence.
func phaseDSyntheticDelegate(t *testing.T) (*secureFillFixture, *runtimeStoreAdapter, AgentStartSpec, AgentRunRecord) {
	t.Helper()
	d, store, spec, run := delegateFixture(t)
	d.cfg.Secrets = newMemorySecretStore()
	credential, cerr := d.credentialCreate("Synthetic D login", "https://example.test:443", secureFillTestUser, secureFillTestPassword, "")
	if cerr != nil {
		t.Fatal(cerr)
	}
	projectTestGrant(t, store, "gr_d_secret", verbSecretRead, credential.ID, spec.SessionID, spec.ProjectID, runtime.ScopeSession)
	spec.CredentialIDs = []string{credential.ID}
	scope := browserDelegateScope{spec.BrowserSessionID, spec.ProfileID, spec.Site, spec.CredentialIDs}
	if err := d.bindDelegateAdmission(&spec, d.cfg.ModelPolicy.BrowserExecutor.effective(), scope); err != nil {
		t.Fatal(err)
	}
	run.AuthorityDescriptor, run.Deadline = spec.AuthorityDescriptor, spec.Deadline
	d.cfg.Agents.(*delegateTestAgents).runs[run.ID] = run
	if err := store.store.Update(func(tx *runtime.Tx) error {
		r, err := tx.GetRun(run.ID)
		if err != nil {
			return err
		}
		r.AuthorityDescriptor, r.Deadline = run.AuthorityDescriptor, run.Deadline
		return tx.PutRun(*r)
	}); err != nil {
		t.Fatal(err)
	}
	if _, cerr := d.navigateBrowser(context.Background(), spec.BrowserSessionID, spec.SessionID, "https://example.test/login"); cerr != nil {
		t.Fatal(cerr)
	}
	d.browser.mu.Lock()
	open := d.browser.engines[spec.BrowserSessionID]
	d.browser.mu.Unlock()
	fake := open.engine.(*fakeBrowserEngine)
	fake.mu.Lock()
	fake.dom[open.session] = slice3TestPage()
	fake.mu.Unlock()
	slice3MutateNode(t, fake, open.session, "Search", func(n *fakeDOMNode) { n.formID = "login" })
	slice3MutateNode(t, fake, open.session, "Passcode", func(n *fakeDOMNode) { n.formID = "login" })
	obs := slice3ObserveOne(t, d, spec.BrowserSessionID, spec.SessionID, open.pageID)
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
		t.Fatal("synthetic login fields missing")
	}
	f := &secureFillFixture{d: d, fake: fake, bws: spec.BrowserSessionID, page: open.pageID, session: open.session, credential: credential,
		journalBaseline: len(readActionJournal(t, d, spec.BrowserSessionID)),
		input: browserActInput{SessionID: spec.SessionID, BrowserSessionID: spec.BrowserSessionID, PageID: open.pageID, ObservationID: obs.ObservationID,
			Actions: []browserAction{{Kind: "secure_fill", CredentialID: credential.ID, UsernameRef: user, PasswordRef: pass}}}}
	return f, store, spec, run
}

func phaseDCallbackArgs(t *testing.T, value any) map[string]any {
	t.Helper()
	wire, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(wire, &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func TestPhaseDSyntheticCredentialCallbackRedaction(t *testing.T) {
	f, _, spec, run := phaseDSyntheticDelegate(t)
	f.fake.secureFillHook = func() {
		f.fake.mu.Lock()
		f.fake.titles[f.session] = secureFillTestUser + " " + secureFillTestPassword
		f.fake.mu.Unlock()
	}
	socket, token, _, cleanup := delegateCallback(t, f.d, spec, run)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := ProbeMCP(ctx, socket, token, "browser_act", phaseDCallbackArgs(t, f.input))
	if err != nil || result.IsError {
		t.Fatalf("synthetic delegated fill: %+v %v", result, err)
	}
	var out browserResultOutput
	wire := result.Structured
	if json.Unmarshal(wire, &out) != nil || len(out.Actions) != 1 || out.Actions[0].Status != "completed" || out.Error != nil {
		t.Fatalf("fill result: %s %v", wire, err)
	}
	f.assertPhases(t, out, "completed")
	f.fake.mu.Lock()
	filled := f.fake.filled[102] == secureFillTestUser && f.fake.filled[103] == secureFillTestPassword
	f.fake.mu.Unlock()
	if !filled || f.d.cfg.Secrets.(*memorySecretStore).countReads() != 1 {
		t.Fatal("synthetic fill did not execute exactly one authorized secret read")
	}
	for _, value := range []any{result, f.journal(t)} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), secureFillTestUser) || strings.Contains(string(encoded), secureFillTestPassword) {
			t.Fatal("synthetic credential escaped model-visible result or journal")
		}
	}
	// A previously dispatched action is never automatically replayed when
	// its observation is reused, even with the same valid secret grant.
	replay, err := ProbeMCP(ctx, socket, token, "browser_act", phaseDCallbackArgs(t, f.input))
	if err == nil && !replay.IsError {
		t.Fatal("stale secure-fill observation replayed")
	}
	if f.d.cfg.Secrets.(*memorySecretStore).countReads() != 1 {
		t.Fatal("replay read the credential again")
	}
	cleanup()
	if _, err := ListMCPTools(ctx, socket, token); err == nil {
		t.Fatal("credential callback survived lease cleanup")
	}
}

func TestPhaseDSyntheticCredentialBoundaryRevocation(t *testing.T) {
	for _, mode := range []string{"revoke_regrant", "revision", "session_archive", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			f, store, spec, run := phaseDSyntheticDelegate(t)
			socket, token, _, _ := delegateCallback(t, f.d, spec, run)
			f.fake.secureFillPreBoundary = func() {
				switch mode {
				case "revoke_regrant":
					live, err := approvalStore(store).LiveGrants(verbSecretRead, f.credential.ID, spec.SessionID, time.Now())
					if err != nil || len(live) != 1 {
						t.Errorf("secret grant: %+v %v", live, err)
						return
					}
					g := live[0]
					g.RevokedAt = time.Now()
					if err := store.store.Update(func(tx *runtime.Tx) error { return tx.PutGrant(toRuntimeGrant(g)) }); err != nil {
						t.Error(err)
					}
					g.ID, g.RevokedAt = "gr_d_replacement", time.Time{}
					if err := store.store.Update(func(tx *runtime.Tx) error { return tx.PutGrant(toRuntimeGrant(g)) }); err != nil {
						t.Error(err)
					}
				case "revision":
					if _, err := credentialStore(store).StageCredentialUpdate(f.credential.ID, f.credential.Revision, "Updated", f.credential.Origin); err != nil {
						t.Error(err)
					}
				case "session_archive":
					if err := store.store.Update(func(tx *runtime.Tx) error {
						s, err := tx.GetSession(spec.SessionID)
						if err != nil {
							return err
						}
						s.Status = runtime.SessionArchived
						return tx.PutSession(*s)
					}); err != nil {
						t.Error(err)
					}
				case "cancel":
					agents := f.d.cfg.Agents.(*delegateTestAgents)
					r := agents.runs[run.ID]
					r.CancelRequestedAt = time.Now()
					agents.runs[run.ID] = r
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, err := ProbeMCP(ctx, socket, token, "browser_act", phaseDCallbackArgs(t, f.input))
			if err != nil {
				t.Fatalf("boundary callback did not settle: %v", err)
			}
			var out browserResultOutput
			wire := result.Structured
			if json.Unmarshal(wire, &out) != nil || out.Error == nil || out.Error.Dispatch != "none" {
				t.Fatalf("boundary refusal: %s %v", wire, err)
			}
			f.assertNoWrites(t)
			if len(f.journal(t)) != 0 {
				t.Fatal("revoked boundary journaled an effect")
			}
			if mode == "revoke_regrant" || mode == "session_archive" || mode == "cancel" {
				if f.d.browserDelegateLive(f.d.delegateForBrowser(spec.BrowserSessionID)) {
					t.Fatal("invalidated delegated authority remained live")
				}
			}
		})
	}
}

func TestPhaseDSyntheticCredentialScopeRefusals(t *testing.T) {
	for _, mode := range []string{"wrong_session", "unlisted_credential", "wrong_origin"} {
		t.Run(mode, func(t *testing.T) {
			f, store, spec, run := phaseDSyntheticDelegate(t)
			socket, token, _, _ := delegateCallback(t, f.d, spec, run)
			switch mode {
			case "wrong_session":
				f.input.SessionID = "ses_other"
			case "unlisted_credential":
				other, cerr := f.d.credentialCreate("Other synthetic login", f.credential.Origin, "other-synthetic-user", "other-synthetic-password", "")
				if cerr != nil {
					t.Fatal(cerr)
				}
				projectTestGrant(t, store, "gr_d_unlisted_secret", verbSecretRead, other.ID, spec.SessionID, spec.ProjectID, runtime.ScopeSession)
				f.input.Actions[0].CredentialID = other.ID
			case "wrong_origin":
				f.fake.mu.Lock()
				f.fake.pages[f.session] = "https://sibling.example.test/login"
				f.fake.mu.Unlock()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, err := ProbeMCP(ctx, socket, token, "browser_act", phaseDCallbackArgs(t, f.input))
			if err == nil && !result.IsError {
				t.Fatalf("credential scope bypass: %+v", result)
			}
			f.assertNoWrites(t)
			if f.d.cfg.Secrets.(*memorySecretStore).countReads() != 0 || len(f.journal(t)) != 0 {
				t.Fatal("scope refusal read a secret or journaled an effect")
			}
		})
	}
}

func TestPhaseDSyntheticCredentialAuthRequiredDoesNotReplay(t *testing.T) {
	f, store, spec, run := phaseDSyntheticDelegate(t)
	socket, token, _, _ := delegateCallback(t, f.d, spec, run)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := ProbeMCP(ctx, socket, token, "browser_auth_required", map[string]any{
		"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID, "page_id": f.page, "reason": "caller_declared",
	})
	if err != nil || result.IsError {
		t.Fatalf("auth_required declaration: %+v %v", result, err)
	}
	record, err := store.GetBrowserSession(spec.BrowserSessionID)
	if err != nil || record.State != "auth_required" {
		t.Fatalf("auth_required state: %+v %v", record, err)
	}
	result, err = ProbeMCP(ctx, socket, token, "browser_act", phaseDCallbackArgs(t, f.input))
	if err == nil && !result.IsError {
		t.Fatal("secure_fill ran while waiting for local human login")
	}
	result, err = ProbeMCP(ctx, socket, token, "browser_status", map[string]any{
		"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID,
	})
	if err != nil || result.IsError {
		t.Fatalf("bounded status unavailable during auth_required: %+v %v", result, err)
	}
	f.assertNoWrites(t)
	if f.d.cfg.Secrets.(*memorySecretStore).countReads() != 0 || len(f.journal(t)) != 0 {
		t.Fatal("auth_required replayed or read a credential")
	}
}

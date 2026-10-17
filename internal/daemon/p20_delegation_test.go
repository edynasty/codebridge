package daemon

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

func p20ManagedFixture(t *testing.T) (*Daemon, *runtimeStoreAdapter, *agentRuntimeAdapter, *delegateLifecycleProvider, AgentStartSpec) {
	t.Helper()
	d, store, spec, seed := delegateFixture(t)
	if _, err := store.store.FinishRun(seed.ID, runtime.RunCancelled, runtime.RunResult{}, "isolated_fixture_replaced", time.Now(), false); err != nil {
		t.Fatal(err)
	}
	provider := &delegateLifecycleProvider{launched: make(chan agentport.StartSpec, 8)}
	raw, err := NewAgentRuntime(store, map[string]agentport.Provider{"omp": provider}, 1)
	if err != nil {
		t.Fatal(err)
	}
	agents := raw.(*agentRuntimeAdapter)
	t.Cleanup(func() {
		if err := agents.Close(); err != nil {
			t.Error(err)
		}
	})
	d.cfg.Agents = agents
	if err := agents.SetPrepareExecution(d.prepareBrowserExecution); err != nil {
		t.Fatal(err)
	}
	spec.IdempotencyKey = "p20-managed"
	spec.AuthorityDescriptor = ""
	spec.Deadline = time.Time{}
	return d, store, agents, provider, spec
}
func p20Start(t *testing.T, d *Daemon, a *agentRuntimeAdapter, p *delegateLifecycleProvider, spec *AgentStartSpec) (AgentRunRecord, agentport.StartSpec) {
	t.Helper()
	if err := d.prepareAgentStart(CallerLocalMCP, spec); err != nil {
		t.Fatal(err)
	}
	run, err := a.Start(context.Background(), *spec)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case execution := <-p.launched:
		return run, execution
	case <-time.After(5 * time.Second):
		t.Fatal("controlled provider never launched")
	}
	return AgentRunRecord{}, agentport.StartSpec{}
}
func p20CallbackTransport(t *testing.T, execution agentport.StartSpec) (string, string) {
	t.Helper()
	var cfg struct {
		MCP map[string]struct {
			Environment map[string]string `json:"environment"`
		} `json:"mcp"`
	}
	const prefix = "OPENCODE_CONFIG_CONTENT="
	if len(execution.Environment) != 1 || len(execution.Environment[0]) < len(prefix) || json.Unmarshal([]byte(execution.Environment[0][len(prefix):]), &cfg) != nil {
		t.Fatal("missing callback transport")
	}
	env := cfg.MCP["codebridge"].Environment
	return env[AgentMCPSocketEnv], env[AgentMCPTokenEnv]
}

func TestP20ReplayNeverAcquiresRegrantOrExtendsDeadline(t *testing.T) {
	d, store, a, p, spec := p20ManagedFixture(t)
	run, execution := p20Start(t, d, a, p, &spec)
	original, err := runtime.ParseDelegateAuthority(spec.AuthorityDescriptor)
	if err != nil {
		t.Fatal(err)
	}
	grantID := original.Grants[0].ID
	if err := store.store.Update(func(tx *runtime.Tx) error {
		g, e := tx.GetGrant(grantID)
		if e != nil {
			return e
		}
		g.RevokedAt = time.Now()
		return tx.PutGrant(*g)
	}); err != nil {
		t.Fatal(err)
	}
	projectTestGrant(t, store, "gr_new_equivalent", verbBrowserBrowse, original.Selector, spec.SessionID, spec.ProjectID, runtime.ScopeSession)
	replay := spec
	if err := d.prepareAgentStart(CallerLocalMCP, &replay); err != nil {
		t.Fatal("status replay refused", err)
	}
	prior, err := a.Lookup(replay)
	if err != nil || prior == nil || prior.ID != run.ID || replay.AuthorityDescriptor != spec.AuthorityDescriptor || !replay.Deadline.Equal(spec.Deadline) {
		t.Fatal("replay changed admission facts", err)
	}
	socket, token := p20CallbackTransport(t, execution)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := ListMCPTools(ctx, socket, token); err == nil {
		t.Fatal("equivalent new grant revived old callback")
	}
	terminal, err := a.manager.Wait(ctx, run.ID)
	if err != nil || terminal.Status != runtime.RunCancelled {
		t.Fatal("invalidated Run did not drain", terminal.Status, err)
	}
	if _, err := os.Stat(execution.Root); !os.IsNotExist(err) {
		t.Fatal("invalidated root survived terminal")
	}
	select {
	case <-p.launched:
		t.Fatal("replay launched second execution")
	default:
	}
	replacement, err := store.store.GetGrant("gr_new_equivalent")
	if err != nil || !replacement.RevokedAt.IsZero() {
		t.Fatal("old Run affected new authority")
	}
}

func TestP20ArchivedSessionInvalidatesLiveInternalCallback(t *testing.T) {
	d, store, a, p, spec := p20ManagedFixture(t)
	run, execution := p20Start(t, d, a, p, &spec)
	socket, token := p20CallbackTransport(t, execution)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := ListMCPTools(ctx, socket, token); err != nil {
		t.Fatal(err)
	}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		s, e := tx.GetSession(spec.SessionID)
		if e != nil {
			return e
		}
		s.Status = runtime.SessionArchived
		return tx.PutSession(*s)
	}); err != nil {
		t.Fatal(err)
	}
	persisted, err := store.store.GetRun(run.ID)
	if err != nil || persisted.CancelRequestedAt.IsZero() {
		t.Fatal("archive did not durably cancel live role Run", err)
	}
	// Even an internal metadata reopen before the next callback must not mask
	// that persisted cancellation or strand the Provider/lease until deadline.
	if err := store.store.Update(func(tx *runtime.Tx) error {
		s, e := tx.GetSession(spec.SessionID)
		if e != nil {
			return e
		}
		s.Status = runtime.SessionOpen
		return tx.PutSession(*s)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ListMCPTools(ctx, socket, token); err == nil {
		t.Fatal("archived Session kept delegate authority")
	}
	terminal, err := a.manager.Wait(ctx, run.ID)
	if err != nil || terminal.Status != runtime.RunCancelled {
		t.Fatal("callback invalidation self-waited or failed to cancel", err)
	}
	if d.delegateForBrowser(spec.BrowserSessionID) != nil {
		t.Fatal("invalidated lease survived")
	}
	if _, err := os.Stat(execution.Root); !os.IsNotExist(err) {
		t.Fatal("archive cancellation retained Provider workspace", err)
	}
}

func TestP20ConcurrentReplayHasOneExecution(t *testing.T) {
	d, _, a, p, original := p20ManagedFixture(t)
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spec := original
			d.agentAdmission.Lock()
			defer d.agentAdmission.Unlock()
			if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
				errs <- err
				return
			}
			run, err := a.Start(context.Background(), spec)
			if err != nil {
				errs <- err
				return
			}
			ids <- run.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	unique := map[string]bool{}
	for id := range ids {
		unique[id] = true
	}
	if len(unique) != 1 {
		t.Fatal("duplicate admissions", unique)
	}
	select {
	case <-p.launched:
	case <-time.After(5 * time.Second):
		t.Fatal("no execution")
	}
	for id := range unique {
		if err := a.Cancel(id); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-p.launched:
		t.Fatal("duplicate execution")
	default:
	}
}

func TestP20RolePolicyPreservesDenyWithoutLegacyAllow(t *testing.T) {
	for _, kind := range []string{"legacy_allow", "blanket_allow", "legacy_deny", "role_allow", "role_deny"} {
		t.Run(kind, func(t *testing.T) {
			d, store, spec, _ := delegateFixture(t)
			legacy := spec
			legacy.Role = ""
			selector := agentSelector(spec)
			effect := "allow"
			switch kind {
			case "legacy_allow":
				selector = agentSelector(legacy)
			case "blanket_allow":
				selector = "*"
			case "legacy_deny":
				selector = agentSelector(legacy)
				effect = "deny"
			case "role_deny":
				effect = "deny"
			}
			projectTestRule(t, store, "p20_role_rule", effect, "agent.start", selector)
			approval, err := d.authorizeAgent(CallerLocalMCP, spec, "agent.start", "")
			switch kind {
			case "legacy_allow", "blanket_allow":
				if err != nil || approval == nil {
					t.Fatal("old allow bypassed role approval", err)
				}
			case "legacy_deny", "role_deny":
				if err == nil || approval != nil {
					t.Fatal("deny was not preserved")
				}
			case "role_allow":
				if err != nil || approval != nil {
					t.Fatal("explicit role binding not honored", err)
				}
			}
		})
	}
}

func TestP20SignedOperatorControlRequiresActualAppRoleAndCapability(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	for _, command := range []string{"model_policy_status", "run_cancel", "browser_delegate_revoke", "browser_grants_status", "browser_grant_revoke"} {
		for _, role := range []hostipc.Role{hostipc.RoleDiagnostics, hostipc.RoleHarness} {
			client, ctx := credentialIPCTestDial(t, d, role, hostipc.CapRuntime)
			var out runtimeCommandOutput
			err := client.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: command, Args: json.RawMessage(`{}`)}, &out)
			if err == nil {
				t.Fatalf("%s accepted %s", command, role)
			}
		}
	}
	noCap, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp)
	var out runtimeCommandOutput
	credentialIPCRequireError(t, noCap.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "model_policy_status", Args: json.RawMessage(`{}`)}, &out), hostipc.CodeRoleForbidden, "runtime_command_app_only")
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "model_policy_status", Args: json.RawMessage(`{}`)}, &out); err != nil {
		t.Fatal(err)
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "model_policy_status", Args: json.RawMessage(`{"caller_class":"remote_ai"}`)}, &out); err == nil {
		t.Fatal("caller-controlled operator identity accepted")
	}
}

func TestP20ExactBrowseRetirementWhileDisabledAndStrictArgs(t *testing.T) {
	d, store, agents, provider, spec := p20ManagedFixture(t)
	// A synthetic grant exists before any new role Run; disabled/off does not
	// remove the signed operator's ability to retire it.
	d.cfg.ModelPolicy.BrowserExecutor.Enabled = false
	page, err := d.browseGrantsStatus(browseGrantsInput{})
	if err != nil || len(page.Grants) != 1 {
		t.Fatalf("unpinned discovery: %+v %v", page, err)
	}
	status := page.Grants[0]
	if len(status.AffectedRunIDs) != 0 {
		t.Fatal("fixture did not begin unpinned")
	}
	out, err := d.revokeBrowseGrant(browseGrantRevokeInput{Target: status.Target, AffectedRunIDs: status.AffectedRunIDs})
	if err != nil || !out.Revoked || !out.CleanupComplete {
		t.Fatalf("disabled retirement: %+v %v", out, err)
	}
	d.cfg.ModelPolicy.BrowserExecutor.Enabled = true
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err == nil {
		t.Fatal("off/on revived revoked grant")
	}
	g, _ := store.store.GetGrant(status.Target.GrantID)
	if g.RevokedAt.IsZero() {
		t.Fatal("retirement not durable")
	}
	select {
	case <-provider.launched:
		t.Fatal("retirement or enable transition launched Provider")
	default:
	}
	_ = agents
	for _, raw := range []string{`{"after":"","caller_class":"local_ui"}`, `null`, `{} {}`} {
		var args browseGrantsInput
		if perr := decodeDelegateParams(json.RawMessage(raw), &args); perr == nil {
			t.Fatal("nonexact typed args accepted", raw)
		}
	}
	var input browseGrantRevokeInput
	if perr := decodeDelegateParams(json.RawMessage(`{"target":{"grant_id":"x","selector":"*"},"affected_run_ids":[]}`), &input); perr == nil {
		t.Fatal("caller selector accepted")
	}
}

func TestP20EnabledRoleRequiresExplicitCompleteOperatorBinding(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, missing := range []string{"provider", "model", "thinking"} {
		t.Run(missing, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Version = "isolated-p20-config"
			fs := flag.NewFlagSet("p20", flag.ContinueOnError)
			cfg.RegisterFlags(fs)
			args := []string{"-agent-browser-shim", executable}
			for _, entry := range [][2]string{{"provider", "omp"}, {"model", "local/operator-selected"}, {"thinking", "high"}} {
				if entry[0] != missing {
					args = append(args, "-agent-browser-"+entry[0], entry[1])
				}
			}
			if err := fs.Parse(args); err != nil {
				t.Fatal(err)
			}
			if err := cfg.Validate(); err == nil {
				t.Fatal("incomplete operator binding silently defaulted")
			}
		})
	}
}

// This controlled provider exposes the real callback transport; only the DOM
// and its transition are scripted. No native inference or browser is launched.
func TestP20NativeAcceptanceUsesDecodedActionObservation(t *testing.T) {
	for _, mode := range []string{"fresh", "transition", "absent", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			d, _, agents, provider, spec := p20ManagedFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, cerr := d.navigateBrowser(ctx, spec.BrowserSessionID, spec.SessionID, "https://example.test/"); cerr != nil {
				t.Fatal(cerr)
			}
			d.browser.mu.Lock()
			open := d.browser.engines[spec.BrowserSessionID]
			d.browser.mu.Unlock()
			fake := open.engine.(*fakeBrowserEngine)
			node := &fakeDOMNode{backendNodeID: 101, tag: "button", name: "Commit task", visible: true, enabled: true}
			if mode == "transition" {
				node.behavior = "navigate"
			}
			fake.mu.Lock()
			fake.dom[open.session] = []*fakeDOMNode{node}
			fake.clickHook = func() {
				fake.mu.Lock()
				defer fake.mu.Unlock()
				if mode != "absent" {
					fake.titles[open.session] = "P20_NATIVE_TASK_COMPLETE"
				}
			}
			fake.mu.Unlock()
			run, execution := p20Start(t, d, agents, provider, &spec)
			socket, token := p20CallbackTransport(t, execution)
			calls, results := map[string]int{}, map[string]int{}
			callback := func(tool string, args map[string]any, out any) {
				t.Helper()
				args["session_id"], args["browser_session_id"] = spec.SessionID, spec.BrowserSessionID
				calls[tool]++
				result, err := ProbeMCP(ctx, socket, token, tool, args)
				if err != nil || result.IsError {
					t.Fatalf("%s callback failed: %+v %v", tool, result, err)
				}
				results[tool]++
				if out != nil {
					if err := json.Unmarshal(result.Structured, out); err != nil {
						t.Fatal(err)
					}
				}
			}
			callback("browser_status", map[string]any{}, nil)
			var observed observationOutput
			observe := func() {
				callback("browser_observe", map[string]any{"page_id": open.pageID, "scope": map[string]any{"kind": "page"}}, &observed)
			}
			observe()
			act := func() browserResultOutput {
				target := slice3FindTarget(t, &observed, "button", "Commit task")
				var result browserResultOutput
				callback("browser_act", map[string]any{"page_id": open.pageID, "observation_id": observed.ObservationID, "actions": []any{map[string]any{"kind": "click", "ref": target.Ref}}}, &result)
				return result
			}
			action := act()
			if mode == "transition" {
				if action.Observation != nil || action.ObservationUnavailable == "" {
					t.Fatal("transition did not exercise withheld action observation")
				}
			} else if action.Observation == nil {
				t.Fatal("stable action did not return fresh observation")
			}
			// The decoded broker result, not the scripted mode, chooses fallback.
			verification := action.Observation
			if !p20NativeMarkerPresent(verification) {
				observe()
				verification = &observed
			}
			if mode == "duplicate" {
				observed = *action.Observation
				act()
			}
			// Parent observation must wait until the live delegation releases its
			// exclusive Browser lease; never bypass the callback authority context.
			if err := agents.Cancel(run.ID); err != nil {
				t.Fatal(err)
			}
			if terminal, err := agents.manager.Wait(ctx, run.ID); err != nil || terminal.Status != runtime.RunCancelled {
				t.Fatal("controlled execution did not release its lease", err)
			}
			oracle, cerr := d.observeBrowser(ctx, spec.BrowserSessionID, spec.SessionID, open.pageID, observationScope{Kind: "page"}, 0, 0)
			if cerr != nil {
				t.Fatal(cerr)
			}
			markerState := "absent"
			if p20NativeMarkerPresent(oracle) && p20NativeMarkerPresent(verification) {
				markerState = "present"
			}
			accepted := p20NativeCallbacksAccepted(calls, results, 1, markerState)
			if accepted != (mode == "fresh" || mode == "transition") {
				t.Fatalf("semantic acceptance=%v calls=%v marker=%s", accepted, calls, markerState)
			}
			wantObserves, wantEffects := 1, 1
			if mode == "transition" || mode == "absent" {
				wantObserves = 2
			}
			if mode == "duplicate" {
				wantEffects = 2
			}
			fake.mu.Lock()
			actualEffects := fake.dispatchCount
			fake.mu.Unlock()
			if calls["browser_observe"] != wantObserves || actualEffects != wantEffects {
				t.Fatalf("observes=%d effects=%d", calls["browser_observe"], actualEffects)
			}
			for _, missing := range []string{"unknown", "unavailable", "absent"} {
				if p20NativeCallbacksAccepted(calls, results, 1, missing) {
					t.Fatalf("accepted missing independent DOM evidence: %s", missing)
				}
			}
		})
	}
}

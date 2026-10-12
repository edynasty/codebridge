package daemon

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

type delegateTestAgents struct {
	*projectTestAgents
	store *runtime.Store
}

func (*delegateTestAgents) Validate(AgentStartSpec) error { return nil }
func (*delegateTestAgents) Describe(string) (agentport.Description, error) {
	return agentport.Description{}, nil
}
func (a *delegateTestAgents) RecordBrowserCallback(id, tool, kind string) error {
	return a.store.RecordRunEvent(id, kind, "", tool, 0, nil, false)
}

// This fixture controls only the existing browser engine. Callback transport,
// ownership, grants, policy and lifecycle are real daemon/store operations.
func delegateFixture(t *testing.T) (*Daemon, *runtimeStoreAdapter, AgentStartSpec, AgentRunRecord) {
	t.Helper()
	d, store, _, in := projectDaemonFixture(t)
	d.cfg.BrowserPolicy = BrowserPolicyAllow
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	record, cerr := d.startBrowserSession(context.Background(), in.SessionID, string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatal(cerr)
	}
	t.Cleanup(func() { d.shutdownBrowser(context.Background()) })
	site := "https://example.test:443"
	site, err := canonicalBrowserSite("https://example.test/")
	if err != nil {
		t.Fatal(err)
	}
	selector, err := encodeBrowserSelector(record.ProfileID, site)
	if err != nil {
		t.Fatal(err)
	}
	projectTestGrant(t, store, "gr_delegate_browse", verbBrowserBrowse, selector, in.SessionID, in.ProjectID, runtime.ScopeSession)
	d.cfg.BrowserPolicy = BrowserPolicyAsk
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d.cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: executable}
	run := AgentRunRecord{ID: "run_delegate", SessionID: in.SessionID, ProjectID: in.ProjectID, Provider: "omp", Model: "local/deepseek-v4.1-flash", Role: "browser_executor", Autonomy: "browser-only", Status: "running", Deadline: time.Now().Add(time.Minute)}
	d.cfg.Agents = &delegateTestAgents{projectTestAgents: &projectTestAgents{runs: map[string]AgentRunRecord{run.ID: run}}, store: store.store}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		return tx.PutRun(runtime.Run{ID: run.ID, SessionID: run.SessionID, ProjectID: run.ProjectID, Kind: runtime.RunAgent, Provider: run.Provider, Model: run.Model, Role: run.Role, Autonomy: run.Autonomy, Status: runtime.RunRunning, CreatedAt: time.Now(), StartedAt: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	spec := AgentStartSpec{SessionID: in.SessionID, ProjectID: in.ProjectID, Role: "browser_executor", Task: "Observe the page", TimeoutSeconds: 60, IdempotencyKey: "delegate", BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: site}
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
		t.Fatal(err)
	}
	return d, store, spec, run
}
func delegateCallback(t *testing.T, d *Daemon, spec AgentStartSpec, run AgentRunRecord) (string, string, string, func()) {
	t.Helper()
	execution := agentport.StartSpec{RunID: run.ID, Role: run.Role, Model: run.Model, Thinking: "off", Autonomy: run.Autonomy}
	cleanup, err := d.prepareBrowserExecution(run, spec.AuthorityDescriptor, &execution)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	var config struct {
		MCP map[string]struct {
			Environment map[string]string `json:"environment"`
		} `json:"mcp"`
	}
	if len(execution.Environment) != 1 || json.Unmarshal([]byte(strings.TrimPrefix(execution.Environment[0], "OPENCODE_CONFIG_CONTENT=")), &config) != nil {
		t.Fatal("invalid isolated config")
	}
	env := config.MCP["codebridge"].Environment
	if len(env) != 2 || len(env["CODEBRIDGE_AGENT_MCP_TOKEN"]) != 64 {
		t.Fatal("callback secret not isolated")
	}
	entries, err := os.ReadDir(execution.Root)
	if err != nil || len(entries) != 0 {
		t.Fatal("delegate root is not empty")
	}
	return env["CODEBRIDGE_AGENT_MCP_SOCKET"], env["CODEBRIDGE_AGENT_MCP_TOKEN"], execution.Root, cleanup
}
func TestBrowserDelegateAdmissionAttenuation(t *testing.T) {
	d, _, original, _ := delegateFixture(t)
	cases := []struct {
		name   string
		change func(*AgentStartSpec)
	}{
		{"session", func(s *AgentStartSpec) { s.SessionID = "ses_other" }},
		{"project", func(s *AgentStartSpec) { s.ProjectID = "prj_other" }},
		{"site", func(s *AgentStartSpec) { s.Site = "https://other.test:443" }},
		{"profile", func(s *AgentStartSpec) { s.ProfileID = "bpr_00000000000000000000000000000000" }},
		{"browser", func(s *AgentStartSpec) { s.BrowserSessionID = "bws_other" }},
		{"secret", func(s *AgentStartSpec) { s.CredentialIDs = []string{"sec_00000000000000000000000000000000"} }},
		{"model", func(s *AgentStartSpec) { s.Model = "local/other" }},
		{"provider", func(s *AgentStartSpec) { s.Provider = "opencode" }},
		{"thinking", func(s *AgentStartSpec) { s.Thinking = "high" }},
		{"wall", func(s *AgentStartSpec) { s.TimeoutSeconds = 121 }},
		{"task", func(s *AgentStartSpec) { s.Task = strings.Repeat("x", 4097) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := original
			tc.change(&s)
			if err := d.prepareAgentStart(CallerLocalMCP, &s); err == nil {
				t.Fatal("widened authority admitted")
			}
		})
	}
	d.cfg.ModelPolicy.BrowserExecutor.Enabled = false
	if err := d.prepareAgentStart(CallerLocalMCP, &original); err == nil {
		t.Fatal("disabled role admitted")
	}
}
func TestBrowserDelegateActualCallbackLeaseAndCleanup(t *testing.T) {
	d, _, spec, run := delegateFixture(t)
	socket, token, root, cleanup := delegateCallback(t, d, spec, run)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tools, err := ListMCPTools(ctx, socket, token)
	if err != nil || len(tools) != 6 {
		t.Fatalf("callback tools=%v err=%v", tools, err)
	}
	args := map[string]any{"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID}
	result, err := ProbeMCP(ctx, socket, token, "browser_status", args)
	if err != nil || result.IsError {
		t.Fatalf("status: %+v %v", result, err)
	}
	navigation := map[string]any{"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID, "url": "https://example.test/"}
	result, err = ProbeMCP(ctx, socket, token, "browser_navigate", navigation)
	if err != nil || result.IsError {
		t.Fatalf("navigation: %+v %v", result, err)
	}
	if _, cerr := d.navigateBrowser(ctx, spec.BrowserSessionID, spec.SessionID, "https://example.test/"); cerr == nil {
		t.Fatal("parent mutated leased browser")
	}
	execution := agentport.StartSpec{}
	if _, err := d.prepareBrowserExecution(run, spec.AuthorityDescriptor, &execution); err == nil {
		t.Fatal("second lease admitted")
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"browser_credentials", args}, {"agent_start", args},
		{"browser_status", map[string]any{"session_id": "ses_other", "browser_session_id": spec.BrowserSessionID}},
		{"browser_status", map[string]any{"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID, "unexpected": true}},
		{"browser_navigate", map[string]any{"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID, "url": "https://other.test/"}},
	} {
		result, err := ProbeMCP(ctx, socket, token, tc.tool, tc.args)
		if err == nil && !result.IsError {
			t.Fatalf("callback bypass %s", tc.tool)
		}
	}
	if _, err := ListMCPTools(ctx, socket, "wrong"); err == nil {
		t.Fatal("wrong bearer accepted")
	}
	cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("empty root not disposed")
	}
	if _, err := ListMCPTools(ctx, socket, token); err == nil {
		t.Fatal("callback survived cleanup")
	}
	if d.delegateForBrowser(spec.BrowserSessionID) != nil {
		t.Fatal("lease survived cleanup")
	}
}
func TestBrowserDelegatePolicyAndTerminalInvalidation(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		t.Run(map[bool]string{false: "revoked_policy", true: "terminal"}[terminal], func(t *testing.T) {
			d, store, spec, run := delegateFixture(t)
			socket, token, _, _ := delegateCallback(t, d, spec, run)
			if terminal {
				agents := d.cfg.Agents.(*delegateTestAgents)
				r := agents.runs[run.ID]
				r.Terminal = true
				r.Status = "cancelled"
				agents.runs[run.ID] = r
			} else {
				selector, _ := encodeBrowserSelector(spec.ProfileID, spec.Site)
				projectTestRule(t, store, "deny_delegate", "deny", verbBrowserBrowse, selector)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := ListMCPTools(ctx, socket, token); err == nil {
				t.Fatal("inactive callback accepted")
			}
			d.browser.mu.Lock()
			open := d.browser.engines[spec.BrowserSessionID]
			d.browser.mu.Unlock()
			if d.browserSiteGate(open, spec.BrowserSessionID).Decide(spec.Site) {
				t.Fatal("inactive site gate accepted")
			}
		})
	}
}
func TestBrowserDelegateRejectsOnceInheritance(t *testing.T) {
	d, store, spec, _ := delegateFixture(t)
	// A distinct canonical site is granted once, never inherited by the delegate.
	site, _ := canonicalBrowserSite("https://once.test/")
	selector, _ := encodeBrowserSelector(spec.ProfileID, site)
	projectTestGrant(t, store, "gr_delegate_once", verbBrowserBrowse, selector, spec.SessionID, spec.ProjectID, runtime.ScopeOnce)
	spec.Site = site
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err == nil {
		t.Fatal("once browse authority inherited")
	}
}

func TestBrowserDelegateOperatorBindingCannotFallback(t *testing.T) {
	d, _, original, _ := delegateFixture(t)
	for _, change := range []func(*BrowserExecutorPolicy){
		func(p *BrowserExecutorPolicy) { p.Model = "local/other" },
		func(p *BrowserExecutorPolicy) { p.Provider = "codex" },
		func(p *BrowserExecutorPolicy) { p.Thinking = "low" },
	} {
		policy := d.cfg.ModelPolicy.BrowserExecutor
		change(&policy)
		d.cfg.ModelPolicy.BrowserExecutor = policy
		spec := original
		if err := d.prepareAgentStart(CallerLocalMCP, &spec); err == nil {
			t.Fatal("unsafe operator binding admitted")
		}
		d.cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: policy.ShimExecutable}
	}
	// Explicit legacy selection remains usable, but cannot inherit OMP's model.
	d.cfg.ModelPolicy.BrowserExecutor.Provider = "opencode"
	d.cfg.ModelPolicy.BrowserExecutor.Model = "ark-coding-plan/deepseek-v4.1-flash"
	spec := original
	spec.Provider, spec.Model = "", ""
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Provider != "opencode" || spec.Model != "ark-coding-plan/deepseek-v4.1-flash" || spec.Thinking != "off" || spec.Autonomy != "browser-only" {
		t.Fatal("explicit legacy binding lost")
	}
}

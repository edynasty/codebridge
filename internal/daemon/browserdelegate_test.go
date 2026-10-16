package daemon

import (
	"context"
	"encoding/json"
	"flag"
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
func (a *delegateTestAgents) RequestCancel(id string) error {
	_, err := a.store.RequestDelegateCancel(id, time.Now())
	return err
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
	d.cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: executable, Provider: "omp", Model: "local/operator-browser-model", Thinking: "high"}
	run := AgentRunRecord{ID: "run_delegate", SessionID: in.SessionID, ProjectID: in.ProjectID, Provider: d.cfg.ModelPolicy.BrowserExecutor.Provider, Model: d.cfg.ModelPolicy.BrowserExecutor.Model, Role: "browser_executor", Autonomy: "browser-only", Status: "running", Deadline: time.Now().Add(time.Minute)}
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
	run.Deadline, run.AuthorityDescriptor = spec.Deadline, spec.AuthorityDescriptor
	d.cfg.Agents.(*delegateTestAgents).runs[run.ID] = run
	if err := store.store.Update(func(tx *runtime.Tx) error {
		r, err := tx.GetRun(run.ID)
		if err != nil {
			return err
		}
		r.AuthorityDescriptor, r.Deadline = spec.AuthorityDescriptor, spec.Deadline
		return tx.PutRun(*r)
	}); err != nil {
		t.Fatal(err)
	}
	return d, store, spec, run
}
func delegateCallback(t *testing.T, d *Daemon, spec AgentStartSpec, run AgentRunRecord) (string, string, string, func()) {
	t.Helper()
	run.Deadline = spec.Deadline
	execution := agentport.StartSpec{RunID: run.ID, Role: run.Role, Model: run.Model, Thinking: spec.Thinking, Autonomy: run.Autonomy}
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
		{"thinking", func(s *AgentStartSpec) { s.Thinking = "off" }},
		{"autonomy", func(s *AgentStartSpec) { s.Autonomy = "host-full" }},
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
	execution := agentport.StartSpec{RunID: run.ID, Role: run.Role, Model: spec.Model, Thinking: spec.Thinking, Autonomy: spec.Autonomy}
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
	base := d.cfg.ModelPolicy.BrowserExecutor
	for _, change := range []func(*BrowserExecutorPolicy){
		func(p *BrowserExecutorPolicy) { p.Model = "local/" },
		func(p *BrowserExecutorPolicy) { p.Model = "ark/other" },
		func(p *BrowserExecutorPolicy) { p.Provider = "codex" },
		func(p *BrowserExecutorPolicy) { p.Thinking = "automatic" },
	} {
		policy := base
		change(&policy)
		d.cfg.ModelPolicy.BrowserExecutor = policy
		spec := original
		spec.Provider, spec.Model, spec.Thinking = "", "", ""
		if err := d.prepareAgentStart(CallerLocalMCP, &spec); err == nil {
			t.Fatal("unsafe operator binding admitted")
		}
	}
	// Explicit legacy selection remains usable with its original off contract.
	d.cfg.ModelPolicy.BrowserExecutor = base
	d.cfg.ModelPolicy.BrowserExecutor.Provider = "opencode"
	d.cfg.ModelPolicy.BrowserExecutor.Model = "ark-coding-plan/operator-browser-model"
	d.cfg.ModelPolicy.BrowserExecutor.Thinking = "off"
	spec := original
	spec.Provider, spec.Model, spec.Thinking = "", "", ""
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Provider != "opencode" || spec.Model != d.cfg.ModelPolicy.BrowserExecutor.Model || spec.Thinking != "off" || spec.Autonomy != "browser-only" {
		t.Fatal("explicit legacy binding lost")
	}
}

func TestBrowserExecutorPolicyBindings(t *testing.T) {
	for _, thinking := range []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if !(BrowserExecutorPolicy{Provider: "omp", Model: "local/operator-selected-model", Thinking: thinking}).validBinding() {
			t.Fatalf("supported OMP thinking %q rejected", thinking)
		}
	}
	for _, model := range []string{"", "local/", "other/model", "local/model/extra", "local/model\\extra", "local/model name", "local/model\tname", "local/model\x00name", "local/model\u00a0name", "local/" + strings.Repeat("x", 129)} {
		if (BrowserExecutorPolicy{Provider: "omp", Model: model, Thinking: "high"}).validBinding() {
			t.Fatalf("malformed OMP selector %q admitted", model)
		}
	}
	for _, policy := range []BrowserExecutorPolicy{
		{Provider: "codex", Model: "local/model", Thinking: "high"},
		{Provider: "local", Model: "local/model", Thinking: "high"},
		{Provider: "omp", Model: "local/model", Thinking: "automatic"},
		{Provider: "opencode", Model: "ark/model", Thinking: "high"},
	} {
		if policy.validBinding() {
			t.Fatalf("unsupported binding admitted: %+v", policy)
		}
	}
}

func TestBrowserDelegateConfiguredModelAndThinking(t *testing.T) {
	d, _, spec, run := delegateFixture(t)
	policy := d.cfg.ModelPolicy.BrowserExecutor
	if spec.Provider != policy.Provider || spec.Model != policy.Model || spec.Thinking != policy.Thinking || spec.Autonomy != "browser-only" {
		t.Fatal("operator model/thinking policy did not reach admitted start")
	}
	delegateCallback(t, d, spec, run)
}

func TestBrowserDelegateExecutionRechecksBinding(t *testing.T) {
	d, _, admitted, run := delegateFixture(t)
	base := agentport.StartSpec{RunID: run.ID, Role: run.Role, Model: admitted.Model, Thinking: admitted.Thinking, Autonomy: admitted.Autonomy}
	for _, change := range []func(*agentport.StartSpec){
		func(s *agentport.StartSpec) { s.RunID = "run_other" },
		func(s *agentport.StartSpec) { s.Role = "main" },
		func(s *agentport.StartSpec) { s.Model = "local/other" },
		func(s *agentport.StartSpec) { s.Thinking = "off" },
		func(s *agentport.StartSpec) { s.Autonomy = "host-full" },
	} {
		spec := base
		change(&spec)
		cleanup, err := d.prepareBrowserExecution(run, admitted.AuthorityDescriptor, &spec)
		if cleanup != nil {
			cleanup()
		}
		if err == nil {
			t.Fatal("execution binding override admitted")
		}
	}
	d.cfg.ModelPolicy.BrowserExecutor.Thinking = "low"
	if cleanup, err := d.prepareBrowserExecution(run, admitted.AuthorityDescriptor, &base); err == nil {
		cleanup()
		t.Fatal("changed operator thinking not rechecked")
	}
}

func TestBrowserExecutorOperatorFlags(t *testing.T) {
	cfg := DefaultConfig()
	fs := flag.NewFlagSet("browser-policy", flag.ContinueOnError)
	cfg.RegisterFlags(fs)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.Parse([]string{"-agent-browser-shim", executable, "-agent-browser-provider", "omp", "-agent-browser-model", "local/operator-selected-model", "-agent-browser-thinking", "high"}); err != nil {
		t.Fatal(err)
	}
	p := cfg.ModelPolicy.BrowserExecutor
	if p.Provider != "omp" || p.Model != "local/operator-selected-model" || p.Thinking != "high" || !p.validBinding() {
		t.Fatal("operator flags did not set the complete binding")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.ModelPolicy.BrowserExecutor.Thinking = "automatic"
	if err := cfg.Validate(); err == nil {
		t.Fatal("unsupported thinking admitted at startup")
	}
}

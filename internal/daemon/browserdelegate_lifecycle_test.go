package daemon

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runtime"
)

// This is lifecycle/authority acceptance, NOT an actual model or benchmark.
type delegateLifecycleProvider struct{ launched chan agentport.StartSpec }

func (*delegateLifecycleProvider) Describe() agentport.Description {
	return agentport.Description{ID: "omp", Capabilities: agentport.Capabilities{Cancel: true, LiveEvents: true}, Autonomy: []agentport.AutonomyMode{{Name: "browser-only"}}}
}
func (*delegateLifecycleProvider) Health(context.Context) agentport.Health {
	return agentport.Health{Status: "ok"}
}
func (p *delegateLifecycleProvider) Start(_ context.Context, s agentport.StartSpec) (agentport.Execution, error) {
	e := &delegateLifecycleExecution{events: make(chan agentport.Event), stop: make(chan struct{})}
	p.launched <- s
	return e, nil
}

type delegateLifecycleExecution struct {
	events chan agentport.Event
	stop   chan struct{}
	once   sync.Once
}

func (e *delegateLifecycleExecution) Events() <-chan agentport.Event { return e.events }
func (*delegateLifecycleExecution) Process() agentport.ProcessIdentity {
	return agentport.ProcessIdentity{}
}
func (e *delegateLifecycleExecution) Cancel() error { e.once.Do(func() { close(e.stop) }); return nil }
func (e *delegateLifecycleExecution) Wait() (agentport.Outcome, error) {
	<-e.stop
	close(e.events)
	return agentport.Outcome{Status: "cancelled"}, nil
}

func TestBrowserDelegateRunOwnedCancellationCleanup(t *testing.T) {
	baseline, store, _, in := projectDaemonFixture(t)
	provider := &delegateLifecycleProvider{launched: make(chan agentport.StartSpec, 1)}
	agents, err := NewAgentRuntime(store, map[string]agentport.Provider{"omp": provider}, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agents.Close() })
	cfg := baseline.cfg
	cfg.Agents = agents
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: executable, Provider: "omp", Model: "local/operator-browser-model", Thinking: "high"}
	cfg.BrowserPolicy = BrowserPolicyAllow
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.guardAllowForTests = true
	d.newBrowserEngineForTests = func() browserEngine { return newFakeBrowserEngine() }
	d.verifyBrowserSigningForTests = func(string, qualifiedBrowserIdentity) error { return nil }
	t.Cleanup(func() { d.shutdownBrowser(context.Background()) })
	record, cerr := d.startBrowserSession(context.Background(), in.SessionID, string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatal(cerr)
	}
	site, _ := canonicalBrowserSite("https://example.test/")
	selector, _ := encodeBrowserSelector(record.ProfileID, site)
	projectTestGrant(t, store, "gr_lifecycle", verbBrowserBrowse, selector, in.SessionID, in.ProjectID, runtime.ScopeSession)
	d.cfg.BrowserPolicy = BrowserPolicyAsk
	spec := AgentStartSpec{SessionID: in.SessionID, ProjectID: in.ProjectID, Role: "browser_executor", Task: "observe controlled page", TimeoutSeconds: 60, IdempotencyKey: "lifecycle", BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: site}
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
		t.Fatal(err)
	}
	run, err := agents.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	var execution agentport.StartSpec
	select {
	case execution = <-provider.launched:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not launch")
	}
	if execution.RunID != run.ID || execution.Root == "" || len(execution.Tools) != 6 {
		t.Fatal("runtime hook was not applied")
	}
	replay := spec
	if err := d.prepareAgentStart(CallerLocalMCP, &replay); err != nil {
		t.Fatal("active idempotent replay refused", err)
	}
	if prior, err := agents.Lookup(replay); err != nil || prior == nil || prior.ID != run.ID {
		t.Fatal("active replay lost run identity")
	}
	widened := spec
	widened.AuthorityDescriptor = `{"browser_session_id":"other","profile_id":"other","site":"https://other.test:443"}`
	if _, err := agents.Lookup(widened); err == nil {
		t.Fatal("idempotency fingerprint accepted widened descriptor")
	}
	persisted, err := store.store.GetRun(run.ID)
	if err != nil || persisted.Root != "" || persisted.AuthorityDescriptor != spec.AuthorityDescriptor {
		t.Fatal("persisted browser authority/root mismatch")
	}
	var config struct {
		MCP map[string]struct {
			Environment map[string]string `json:"environment"`
		} `json:"mcp"`
	}
	if len(execution.Environment) != 1 || json.Unmarshal([]byte(strings.TrimPrefix(execution.Environment[0], "OPENCODE_CONFIG_CONTENT=")), &config) != nil {
		t.Fatal("callback config missing")
	}
	env := config.MCP["codebridge"].Environment
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Consume only the delegate-visible brief, not the parent's full spec.
	lines := strings.SplitN(execution.Task, "\n", 3)
	var binding struct {
		SessionID string `json:"session_id"`
		browserDelegateScope
	}
	if len(lines) != 3 || json.Unmarshal([]byte(lines[1]), &binding) != nil {
		t.Fatal("delegate cannot identify its bounded browser authority")
	}
	result, err := ProbeMCP(ctx, env["CODEBRIDGE_AGENT_MCP_SOCKET"], env["CODEBRIDGE_AGENT_MCP_TOKEN"], "browser_navigate", map[string]any{"session_id": binding.SessionID, "browser_session_id": binding.BrowserSessionID, "url": binding.Site + "/"})
	if err != nil || result.IsError {
		t.Fatalf("actual callback: %+v %v", result, err)
	}
	if err := agents.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	if err := agents.Close(); err != nil {
		t.Fatal(err)
	}
	terminal, err := agents.Get(run.ID)
	if err != nil || !terminal.Terminal || terminal.Status != "cancelled" {
		t.Fatalf("terminal: %+v %v", terminal, err)
	}
	if _, err := os.Stat(execution.Root); !os.IsNotExist(err) {
		t.Fatal("terminal ack preceded root disposal")
	}
	if d.delegateForBrowser(spec.BrowserSessionID) != nil {
		t.Fatal("terminal ack preceded lease disposal")
	}
	if _, err := ListMCPTools(ctx, env["CODEBRIDGE_AGENT_MCP_SOCKET"], env["CODEBRIDGE_AGENT_MCP_TOKEN"]); err == nil {
		t.Fatal("callback valid after terminal")
	}
}

func TestBrowserDelegateGrantRevocationExpiryAndCancellation(t *testing.T) {
	for _, mode := range []string{"revoke", "expire", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			d, store, spec, run := delegateFixture(t)
			socket, token, _, _ := delegateCallback(t, d, spec, run)
			if mode == "cancel" {
				agents := d.cfg.Agents.(*delegateTestAgents)
				r := agents.runs[run.ID]
				r.CancelRequestedAt = time.Now()
				agents.runs[run.ID] = r
			} else if err := store.store.Update(func(tx *runtime.Tx) error {
				g, err := tx.GetGrant("gr_delegate_browse")
				if err != nil {
					return err
				}
				if mode == "revoke" {
					g.RevokedAt = time.Now()
				} else {
					g.ExpiresAt = time.Now().Add(-time.Second)
				}
				return tx.PutGrant(*g)
			}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := ListMCPTools(ctx, socket, token); err == nil {
				t.Fatal("inactive authority accepted")
			}
		})
	}
}
func TestBrowserDelegateExplicitSecretIntersection(t *testing.T) {
	d, store, spec, run := delegateFixture(t)
	allowed := "sec_00000000000000000000000000000001"
	outside := "sec_00000000000000000000000000000002"
	projectTestGrant(t, store, "gr_secret_allowed", verbSecretRead, allowed, spec.SessionID, spec.ProjectID, runtime.ScopeSession)
	projectTestGrant(t, store, "gr_secret_outside", verbSecretRead, outside, spec.SessionID, spec.ProjectID, runtime.ScopeSession)
	spec.CredentialIDs = []string{allowed}
	if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
		t.Fatal(err)
	}
	socket, token, _, _ := delegateCallback(t, d, spec, run)
	lease := d.delegateForBrowser(spec.BrowserSessionID)
	if grant, cerr := d.delegateSecretGrant(lease, allowed); cerr != nil || grant == nil || grant.Channel != "local_ui" || grant.Scope == "once" {
		t.Fatal("explicit secret authority missing")
	}
	if _, cerr := d.delegateSecretGrant(lease, outside); cerr == nil {
		t.Fatal("parent secret authority widened delegate")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result, err := ProbeMCP(ctx, socket, token, "browser_act", map[string]any{"session_id": spec.SessionID, "browser_session_id": spec.BrowserSessionID, "page_id": "page", "observation_id": "obs", "actions": []any{map[string]any{"kind": "secure_fill", "credential_id": outside, "username_ref": "u", "password_ref": "p"}}})
	if err == nil && !result.IsError {
		t.Fatal("unexpected credential reached browser operation")
	}
	if err := store.store.Update(func(tx *runtime.Tx) error {
		g, err := tx.GetGrant("gr_secret_allowed")
		if err != nil {
			return err
		}
		g.RevokedAt = time.Now()
		return tx.PutGrant(*g)
	}); err != nil {
		t.Fatal(err)
	}
	if _, cerr := d.delegateSecretGrant(lease, allowed); cerr == nil {
		t.Fatal("revoked secret remained usable")
	}
}

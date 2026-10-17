package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/runengine"
	"github.com/edynasty/codebridge/internal/runtime"
)

// NewAgentRuntime is the composition adapter over the existing runtime store.
// Providers are supplied by cmd/codebridged, never selected inside the kernel.
func NewAgentRuntime(store Store, providers map[string]agentport.Provider, maxConcurrent int) (AgentRuntime, error) {
	a, ok := store.(*runtimeStoreAdapter)
	if !ok {
		return nil, explicitAgentError("unavailable", "agent_store_unwired")
	}
	manager, err := runengine.New(runengine.Config{Store: a.store, Providers: providers, MaxConcurrent: maxConcurrent})
	if err != nil {
		return nil, err
	}
	a.store.SetSessionCloseHandler(func(ids []string) error {
		for _, id := range ids {
			if err := manager.Cancel(id); err != nil {
				return err
			}
		}
		return nil
	})
	return &agentRuntimeAdapter{manager: manager, providers: providers, store: a.store}, nil
}

type agentRuntimeAdapter struct {
	manager   *runengine.Manager
	providers map[string]agentport.Provider
	store     *runtime.Store
}

func (a *agentRuntimeAdapter) Describe(id string) (agentport.Description, error) {
	p := a.providers[id]
	if p == nil {
		return agentport.Description{}, explicitAgentError("unsupported", "provider_unknown")
	}
	return p.Describe(), nil
}
func agentEngineSpec(s AgentStartSpec) runengine.StartSpec {
	return runengine.StartSpec{SessionID: s.SessionID, ProjectID: s.ProjectID, Root: s.Root, Task: s.Task, Provider: s.Provider, Model: s.Model, Thinking: s.Thinking, Autonomy: s.Autonomy, Role: s.Role, ContinuesRunID: s.ContinuesRunID, TimeoutSeconds: s.TimeoutSeconds, IdempotencyKey: s.IdempotencyKey, AuthorityDescriptor: s.AuthorityDescriptor, Deadline: s.Deadline}
}
func (a *agentRuntimeAdapter) Validate(s AgentStartSpec) error {
	return a.manager.Validate(agentEngineSpec(s))
}

// LookupAdmission reads existing private facts before any fresh grant or clock selection.
func (a *agentRuntimeAdapter) LookupAdmission(sessionID, key string) (*AgentRunRecord, error) {
	if key == "" {
		return nil, nil
	}
	r, err := a.manager.Lookup(sessionID, key)
	if errors.Is(err, runtime.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := agentRecord(r)
	return &out, nil
}
func (a *agentRuntimeAdapter) Lookup(s AgentStartSpec) (*AgentRunRecord, error) {
	r, err := a.manager.Lookup(s.SessionID, s.IdempotencyKey)
	if errors.Is(err, runtime.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := a.manager.ValidateReplay(agentEngineSpec(s), r); err != nil {
		return nil, explicitAgentError("conflict", "idempotency_key_reused")
	}
	out := agentRecord(r)
	return &out, nil
}
func (a *agentRuntimeAdapter) Start(ctx context.Context, s AgentStartSpec) (AgentRunRecord, error) {
	r, err := a.manager.Start(ctx, agentEngineSpec(s))
	return agentRecord(r), err
}
func (a *agentRuntimeAdapter) Get(id string) (AgentRunRecord, error) {
	r, err := a.manager.Get(id)
	return agentRecord(r), err
}
func (a *agentRuntimeAdapter) List(id string, limit int) ([]AgentRunRecord, error) {
	runs, err := a.manager.List(id, limit)
	if err != nil {
		return nil, err
	}
	out := make([]AgentRunRecord, 0, len(runs))
	for _, r := range runs {
		out = append(out, agentRecord(r))
	}
	return out, nil
}
func (a *agentRuntimeAdapter) Cancel(id string) error        { return a.manager.Cancel(id) }
func (a *agentRuntimeAdapter) RequestCancel(id string) error { return a.manager.RequestCancel(id) }
func (a *agentRuntimeAdapter) Close() error {
	a.store.SetSessionCloseHandler(nil)
	return a.manager.Close()
}
func (a *agentRuntimeAdapter) SetRedact(redact func(string) string) error {
	return a.manager.SetRedact(redact)
}
func (a *agentRuntimeAdapter) SetPrepareExecution(fn func(AgentRunRecord, string, *agentport.StartSpec) (func(), error)) error {
	return a.manager.SetPrepareExecution(func(r runtime.Run, s *agentport.StartSpec) (func(), error) {
		return fn(agentRecord(r), r.AuthorityDescriptor, s)
	})
}
func (a *agentRuntimeAdapter) RecordBrowserCallback(runID, tool, kind string) error {
	return a.store.RecordRunEvent(runID, kind, "", tool, 0, nil, false)
}
func agentRecord(r runtime.Run) AgentRunRecord {
	return AgentRunRecord{ID: r.ID, SessionID: r.SessionID, ProjectID: r.ProjectID, Provider: r.Provider, Model: r.Model, Autonomy: r.Autonomy, Role: r.Role, ContinuesRunID: r.ContinuesRunID, ProviderSessionID: r.ProviderSessionID, Status: string(r.Status), Terminal: r.Status.Terminal(), LastSeq: r.LastSeq, CreatedAt: r.CreatedAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, ErrorCategory: r.ErrorCategory, Output: r.Result.Output, Deadline: r.Deadline, CancelRequestedAt: r.CancelRequestedAt, AuthorityDescriptor: r.AuthorityDescriptor}
}
func (a *runtimeStoreAdapter) AgentProject(id string) (AgentProject, error) {
	p, err := a.store.GetProject(id)
	if err != nil {
		return AgentProject{}, err
	}
	out := AgentProject{ID: p.ID}
	for _, root := range p.Roots {
		out.Roots = append(out.Roots, AgentProjectRoot{root.Path, root.Writable})
	}
	return out, nil
}
func (a *runtimeStoreAdapter) AgentPolicyEffect(verb, selector string) (string, error) {
	rules, err := a.store.ListPolicyRules(runtime.Verb(verb))
	if err != nil {
		return "", err
	}
	var roleSelector struct {
		V    int    `json:"v"`
		Role string `json:"role"`
	}
	_ = json.Unmarshal([]byte(selector), &roleSelector)
	roleScoped := roleSelector.V == 2 && roleSelector.Role != ""
	effect := "ask"
	for _, rule := range rules {
		if rule.Selector != selector && rule.Selector != "*" {
			continue
		}
		switch rule.Effect {
		case runtime.EffectDeny:
			return "deny", nil
		case runtime.EffectAllow:
			if !roleScoped || rule.Selector == selector {
				effect = "allow"
			}
		}
	}
	return effect, nil
}
func (a *runtimeStoreAdapter) ConsumeAgentGrant(verb, selector, sessionID, projectID, runID string) (bool, error) {
	g, err := a.store.ConsumeExactGrant(runtime.Verb(verb), selector, sessionID, projectID, runID, time.Now())
	return g != nil, err
}

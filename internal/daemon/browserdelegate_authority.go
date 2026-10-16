package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

type delegateAuthorityStore interface {
	CheckDelegateAuthority(string, string, string, time.Time) error
}

func (p BrowserExecutorPolicy) revision() string {
	data, _ := json.Marshal(p.effective())
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (d *Daemon) restoreDelegateAdmission(s *AgentStartSpec, p BrowserExecutorPolicy, scope browserDelegateScope) (bool, error) {
	reader, ok := d.cfg.Agents.(interface {
		LookupAdmission(string, string) (*AgentRunRecord, error)
	})
	if !ok || s.IdempotencyKey == "" {
		return false, nil
	}
	prior, err := reader.LookupAdmission(s.SessionID, s.IdempotencyKey)
	if err != nil {
		return false, err
	}
	if prior == nil {
		return false, nil
	}
	a, err := runtime.ParseDelegateAuthority(prior.AuthorityDescriptor)
	if err != nil || prior.Role != s.Role || prior.ProjectID != s.ProjectID || a.BindingRevision != p.revision() || a.BrowserSessionID != scope.BrowserSessionID || a.ProfileID != scope.ProfileID || a.Site != scope.Site || !slices.Equal(a.CredentialIDs, scope.CredentialIDs) {
		return true, errors.New("conflict: idempotency_key_reused")
	}
	s.AuthorityDescriptor, s.Deadline = prior.AuthorityDescriptor, prior.Deadline
	// Lookup checks the original task, timeout, continuation and every resolved static input.
	// It returns only the old Run: revoked authority never becomes a fresh admission.
	found, err := d.cfg.Agents.Lookup(*s)
	if err != nil {
		return true, err
	}
	if found == nil || found.ID != prior.ID {
		return true, errors.New("conflict: idempotency_key_reused")
	}
	return true, nil
}

func (d *Daemon) bindDelegateAdmission(s *AgentStartSpec, p BrowserExecutorPolicy, scope browserDelegateScope) error {
	now := time.Now().UTC().Truncate(time.Millisecond)
	selector, err := encodeBrowserSelector(scope.ProfileID, scope.Site)
	if err != nil {
		return errors.New("permission_denied: browser_delegate_scope")
	}
	a := runtime.DelegateAuthority{V: 2, BrowserSessionID: scope.BrowserSessionID, ProfileID: scope.ProfileID, Site: scope.Site, Selector: selector, CredentialIDs: scope.CredentialIDs, Provider: p.Provider, Model: p.Model, Thinking: p.Thinking, BindingRevision: p.revision(), MaxTaskBytes: p.MaxTaskBytes, MaxWallSeconds: p.MaxWallSeconds, AdmittedAt: now, Deadline: now.Add(time.Duration(s.TimeoutSeconds) * time.Second)}
	pin := func(verb, target string) bool {
		grants := d.delegateGrants(s.SessionID, s.ProjectID, verb, target)
		if len(grants) == 0 {
			return false
		}
		g := grants[0]
		a.Grants = append(a.Grants, runtime.DelegateGrant{ID: g.ID, Verb: runtime.Verb(verb), Selector: g.Selector, Scope: runtime.GrantScope(g.Scope), SessionID: g.SessionID, ProjectID: g.ProjectID, ExpiresAt: g.ExpiresAt})
		if !g.ExpiresAt.IsZero() && g.ExpiresAt.Before(a.Deadline) {
			a.Deadline = g.ExpiresAt
		}
		return true
	}
	if !pin(verbBrowserBrowse, selector) {
		return errors.New("permission_denied: browser_delegate_scope")
	}
	for _, id := range scope.CredentialIDs {
		if !pin(verbSecretRead, id) {
			return errors.New("permission_denied: credential_scope")
		}
	}
	descriptor, err := runtime.EncodeDelegateAuthority(a)
	if err != nil {
		return errors.New("invalid_state: browser_authority")
	}
	if !d.delegateAuthorityLive(s.SessionID, s.ProjectID, descriptor) {
		return errors.New("permission_denied: browser_delegate_scope")
	}
	s.AuthorityDescriptor, s.Deadline = descriptor, a.Deadline
	return nil
}

func (d *Daemon) delegateAuthorityLive(session, project, descriptor string) bool {
	store, ok := d.cfg.Store.(delegateAuthorityStore)
	return ok && store.CheckDelegateAuthority(session, project, descriptor, time.Now()) == nil
}

// This never waits for Manager.Cancel: callers can be inside a counted callback
// or a browser operation lock. A single Run-owned observer performs the request.
func (d *Daemon) invalidateDelegate(lease *browserDelegateLease) {
	lease.mu.Lock()
	lease.closed = true
	lease.mu.Unlock()
	if lease.invalid != nil {
		lease.invalidOnce.Do(func() { close(lease.invalid) })
	}
}

func (a *runtimeStoreAdapter) CheckDelegateAuthority(session, project, descriptor string, at time.Time) error {
	return a.store.CheckDelegateAuthority(session, project, descriptor, at)
}

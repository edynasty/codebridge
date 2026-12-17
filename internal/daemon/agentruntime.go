package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

// AgentRuntime is the Run domain port; only the composition adapter knows the
// concrete scheduler and store. No request owns the lifetime of a Run.
type AgentRuntime interface {
	Describe(string) (agentport.Description, error)
	Validate(AgentStartSpec) error
	Lookup(AgentStartSpec) (*AgentRunRecord, error)
	Start(context.Context, AgentStartSpec) (AgentRunRecord, error)
	Get(string) (AgentRunRecord, error)
	List(string, int) ([]AgentRunRecord, error)
	Cancel(string) error
	Close() error
}
type AgentStartSpec struct {
	SessionID           string    `json:"session_id"`
	ProjectID           string    `json:"project_id"`
	Provider            string    `json:"provider"`
	Model               string    `json:"model,omitempty"`
	Task                string    `json:"task"`
	Thinking            string    `json:"thinking,omitempty"`
	Autonomy            string    `json:"autonomy"`
	Role                string    `json:"role,omitempty"`
	ContinuesRunID      string    `json:"continues_run_id,omitempty"`
	TimeoutSeconds      int       `json:"timeout_seconds"`
	IdempotencyKey      string    `json:"idempotency_key"`
	Root                string    `json:"-"`
	BrowserSessionID    string    `json:"browser_session_id,omitempty"`
	ProfileID           string    `json:"profile_id,omitempty"`
	Site                string    `json:"site,omitempty"`
	CredentialIDs       []string  `json:"credential_ids,omitempty"`
	AuthorityDescriptor string    `json:"-"`
	Deadline            time.Time `json:"-"`
}
type AgentRunRecord struct {
	ID                  string    `json:"run_id"`
	SessionID           string    `json:"session_id"`
	ProjectID           string    `json:"project_id"`
	Provider            string    `json:"provider"`
	Model               string    `json:"model,omitempty"`
	Autonomy            string    `json:"autonomy"`
	Role                string    `json:"role,omitempty"`
	ContinuesRunID      string    `json:"continues_run_id,omitempty"`
	ProviderSessionID   string    `json:"provider_session_id,omitempty"`
	Status              string    `json:"status"`
	Terminal            bool      `json:"terminal"`
	LastSeq             int64     `json:"last_seq"`
	Deadline            time.Time `json:"-"`
	CancelRequestedAt   time.Time `json:"-"`
	CreatedAt           time.Time `json:"created_at"`
	StartedAt           time.Time `json:"started_at"`
	FinishedAt          time.Time `json:"finished_at"`
	ErrorCategory       string    `json:"error_category,omitempty"`
	Output              string    `json:"-"`
	AuthorityDescriptor string    `json:"-"`
}
type AgentProjectRoot struct {
	Path     string
	Writable bool
}
type AgentProject struct {
	ID    string
	Roots []AgentProjectRoot
}
type AgentPolicyStore interface {
	OwnedSession(string, string) error
	SessionProject(string) (string, error)
	AgentProject(string) (AgentProject, error)
	AgentPolicyEffect(verb, selector string) (string, error)
	ConsumeAgentGrant(verb, selector, sessionID, projectID, runID string) (bool, error)
}

func autonomyRank(mode string) int {
	switch mode {
	case "read-only":
		return 1
	case "workspace-write":
		return 2
	case "host-full":
		return 3
	}
	return 0
}
func agentSelector(spec AgentStartSpec) string {
	if spec.Role == "browser_executor" {
		b, _ := json.Marshal(struct {
			V         int    `json:"v"`
			ProjectID string `json:"project_id"`
			Provider  string `json:"provider"`
			Autonomy  string `json:"autonomy"`
			Role      string `json:"role"`
		}{2, spec.ProjectID, spec.Provider, spec.Autonomy, spec.Role})
		return string(b)
	}
	b, _ := json.Marshal(struct {
		V         int    `json:"v"`
		ProjectID string `json:"project_id"`
		Provider  string `json:"provider"`
		Autonomy  string `json:"autonomy"`
	}{1, spec.ProjectID, spec.Provider, spec.Autonomy})
	return string(b)
}
func (d *Daemon) agentPolicyStore() AgentPolicyStore {
	s, _ := d.cfg.Store.(AgentPolicyStore)
	return s
}
func (d *Daemon) ownedAgentSession(class CallerClass, sessionID, projectID string) error {
	return d.ownedAgentSessionCtx(context.Background(), class, sessionID, projectID)
}

func (d *Daemon) ownedAgentSessionCtx(ctx context.Context, class CallerClass, sessionID, projectID string) error {
	s := d.agentPolicyStore()
	if s == nil {
		return errors.New("unavailable: agent_store_unwired")
	}
	if nativeFileClass(class) {
		if _, err := d.ownedPrincipalSessionCtx(ctx, class, sessionID, true); err != nil {
			return errors.New("permission_denied: session_not_owned")
		}
	} else if err := s.OwnedSession(sessionID, string(class)); err != nil {
		return errors.New("permission_denied: session_not_owned")
	}
	bound, err := s.SessionProject(sessionID)
	if err != nil || bound == "" || bound != projectID {
		return errors.New("permission_denied: project_not_bound")
	}
	return nil
}
func (d *Daemon) prepareAgentStart(class CallerClass, spec *AgentStartSpec) error {
	return d.prepareAgentStartCtx(context.Background(), class, spec)
}

func (d *Daemon) prepareAgentStartCtx(ctx context.Context, class CallerClass, spec *AgentStartSpec) error {
	if d.cfg.Agents == nil {
		return errors.New("unavailable: agent_runtime_unwired")
	}
	if err := d.ownedAgentSessionCtx(ctx, class, spec.SessionID, spec.ProjectID); err != nil {
		return err
	}
	if !d.guardAllowForTests {
		if state := d.computerTCCGuard(); state == nil || !state.Safe {
			return errors.New("permission_denied: host_permission_conflict")
		}
	}
	if spec.Role != "" {
		return d.prepareBrowserDelegate(class, spec)
	}
	if spec.BrowserSessionID != "" || spec.ProfileID != "" || spec.Site != "" || len(spec.CredentialIDs) != 0 || spec.AuthorityDescriptor != "" {
		return errors.New("invalid_state: browser_scope_requires_role")
	}
	ceiling := d.cfg.AgentAutonomyCeiling
	if ceiling == "" {
		ceiling = "workspace-write"
	}
	if autonomyRank(spec.Autonomy) == 0 || autonomyRank(spec.Autonomy) > autonomyRank(ceiling) {
		return errors.New("permission_denied: autonomy_ceiling")
	}
	desc, err := d.cfg.Agents.Describe(spec.Provider)
	if err != nil {
		return err
	}
	supported := false
	for _, mode := range desc.Autonomy {
		if mode.Name == spec.Autonomy {
			supported = true
		}
	}
	if !supported {
		return errors.New("unsupported: provider_autonomy")
	}
	project, err := d.agentPolicyStore().AgentProject(spec.ProjectID)
	if err != nil || len(project.Roots) == 0 {
		return errors.New("permission_denied: project_unavailable")
	}
	// A Project's first registered root is the execution root, never a caller path.
	root := project.Roots[0]
	if spec.Autonomy != "read-only" && !root.Writable {
		return errors.New("permission_denied: project_read_only")
	}
	real, err := filepath.EvalSymlinks(root.Path)
	if err != nil {
		return errors.New("permission_denied: host_permission_required")
	}
	spec.Root = real
	if spec.TimeoutSeconds <= 0 || spec.TimeoutSeconds > 86400 {
		return errors.New("invalid_state: timeout_out_of_range")
	}
	return d.cfg.Agents.Validate(*spec)
}
func (d *Daemon) authorizeAgent(class CallerClass, spec AgentStartSpec, verb, runID string) (*ApprovalRequest, error) {
	return d.authorizeAgentMode(class, spec, verb, runID, true)
}

// authorizeAgentMode lets a caller that already waited for a human decision
// revalidate and consume only the resulting authority. requestMissing=false
// must never create a second approval after denial, revoke, expiry, or a race.
func (d *Daemon) authorizeAgentMode(class CallerClass, spec AgentStartSpec, verb, runID string, requestMissing bool) (*ApprovalRequest, error) {
	return d.authorizeAgentModeCtx(context.Background(), class, spec, verb, runID, requestMissing)
}

func (d *Daemon) authorizeAgentModeCtx(ctx context.Context, class CallerClass, spec AgentStartSpec, verb, runID string, requestMissing bool) (*ApprovalRequest, error) {
	s := d.agentPolicyStore()
	selector := agentSelector(spec)
	if spec.Role != "" {
		legacy := spec
		legacy.Role = ""
		legacyEffect, legacyErr := s.AgentPolicyEffect(verb, agentSelector(legacy))
		if legacyErr != nil {
			return nil, errors.New("unavailable: policy_store_failed")
		}
		if legacyEffect == "deny" {
			return nil, errors.New("permission_denied: policy_deny")
		}
	}
	effect, err := s.AgentPolicyEffect(verb, selector)
	if err != nil {
		return nil, errors.New("unavailable: policy_store_failed")
	}
	if effect == "deny" {
		return nil, errors.New("permission_denied: policy_deny")
	}
	if effect == "allow" {
		return nil, nil
	}
	trusted, trustedErr := d.trustedAgentAllowsCtx(ctx, class, spec, verb)
	if trustedErr != nil {
		return nil, errors.New("unavailable: trusted_execution_store_failed")
	}
	if trusted {
		return nil, nil
	}
	allowed, err := s.ConsumeAgentGrant(verb, selector, spec.SessionID, spec.ProjectID, runID)
	if err != nil {
		return nil, errors.New("unavailable: policy_store_failed")
	}
	if allowed {
		return nil, nil
	}
	if !requestMissing {
		return nil, errors.New("permission_denied: approval_grant_unavailable")
	}
	if d.approvals == nil {
		return nil, errors.New("unavailable: approval_store_unwired")
	}
	principalID := ""
	if nativeFileClass(class) {
		if registry, registryErr := d.projectRegistry(); registryErr == nil {
			if session, sessionErr := registry.store.GetSession(spec.SessionID); sessionErr == nil {
				principalID = session.PrincipalID
			}
		}
	}
	req, err := d.approvals.requestApprovalBound(spec.SessionID, string(class), principalID, verb, selector, fmt.Sprintf("%s %s on Project %s with %s autonomy", verb, spec.Provider, spec.ProjectID, spec.Autonomy))
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// UI tokens are scoped to one Session, delivered ONLY through tool-result
// _meta, expire, and disappear at restart. Visibility metadata is not auth.
type runtimeWatch struct {
	SessionID string
	Expires   time.Time
}
type runtimeWatchGate struct {
	mu     sync.Mutex
	tokens map[[32]byte]runtimeWatch
}

func (g *runtimeWatchGate) mint(sessionID string) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b[:])
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tokens == nil {
		g.tokens = map[[32]byte]runtimeWatch{}
	}
	now := time.Now()
	for key, watch := range g.tokens {
		if !now.Before(watch.Expires) {
			delete(g.tokens, key)
		}
	}
	if len(g.tokens) >= 1024 {
		return "", errors.New("runtime watch capacity reached")
	}
	g.tokens[sha256.Sum256([]byte(token))] = runtimeWatch{sessionID, now.Add(time.Hour)}
	return token, nil
}
func (g *runtimeWatchGate) valid(sessionID, token string) bool {
	if len(token) != 64 {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	watch, ok := g.tokens[sha256.Sum256([]byte(token))]
	return ok && watch.SessionID == sessionID && time.Now().Before(watch.Expires)
}

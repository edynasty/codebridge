package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

type trustedExecutionApplyInput struct {
	CallerClass            CallerClass `json:"caller_class"`
	PrincipalID            string      `json:"principal_id,omitempty"`
	Mode                   string      `json:"mode"`
	ProjectIDs             []string    `json:"project_ids"`
	FileAccess             string      `json:"file_access"`
	ShellEnabled           bool        `json:"shell_enabled"`
	ShellNetwork           bool        `json:"shell_network"`
	AgentEnabled           bool        `json:"agent_enabled"`
	AgentProviders         []string    `json:"agent_providers"`
	AgentModels            []string    `json:"agent_models"`
	AgentAutonomy          string      `json:"agent_autonomy"`
	AgentMaxTimeoutSeconds int         `json:"agent_max_timeout_seconds"`
	AgentMaxConcurrent     int         `json:"agent_max_concurrent"`
	BrowserEnabled         bool        `json:"browser_enabled"`
	BrowserEphemeral       bool        `json:"browser_ephemeral"`
	BrowserSites           []string    `json:"browser_sites"`
	BrowserProfileIDs      []string    `json:"browser_profile_ids"`
	// LegacyComputer* are accepted only for rolling compatibility with the
	// previous App. They are intentionally ignored: Desktop Access is the sole
	// Computer authority and the persisted policy bits remain false.
	LegacyComputerObserve bool      `json:"computer_observe"`
	LegacyComputerInput   bool      `json:"computer_input"`
	ExpiresAt             time.Time `json:"expires_at,omitempty"`
	Confirm               bool      `json:"confirm_trusted_execution"`
}

type trustedExecutionStatus struct {
	State          string                          `json:"state"`
	PrincipalID    string                          `json:"principal_id,omitempty"`
	PrincipalLabel string                          `json:"principal_label,omitempty"`
	Policy         *runtime.TrustedExecutionPolicy `json:"policy,omitempty"`
	Files          *NativeFileGrant                `json:"files,omitempty"`
	Shell          *NativeShellGrant               `json:"shell,omitempty"`
	Computer       *NativeComputerGrant            `json:"computer,omitempty"`
}

func (d *Daemon) trustedExecutionStore() (*runtime.Store, error) {
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || store == nil || store.store == nil || d.nativeFiles == nil || d.nativeShell == nil {
		return nil, errors.New("trusted_execution_unwired")
	}
	return store.store, nil
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func (d *Daemon) trustedExecutionPolicy(class CallerClass) (*runtime.TrustedExecutionPolicy, error) {
	return d.trustedExecutionPolicyCtx(context.Background(), class)
}

func (d *Daemon) trustedExecutionPolicyCtx(ctx context.Context, class CallerClass) (*runtime.TrustedExecutionPolicy, error) {
	store, err := d.trustedExecutionStore()
	if err != nil {
		return nil, err
	}
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		return nil, err
	}
	policy, err := store.TrustedExecutionPolicy(runtime.CallerClass(class), principalID, time.Now())
	if err != nil || policy != nil {
		return policy, err
	}
	if class == CallerRemoteAI && principalID != PrincipalAllRemote {
		return store.TrustedExecutionPolicy(runtime.CallerClass(CallerRemoteAI), PrincipalAllRemote, time.Now())
	}
	return nil, nil
}

func (d *Daemon) trustedExecutionStatusFor(class CallerClass) (trustedExecutionStatus, error) {
	return d.trustedExecutionStatusForPrincipal(class, "")
}

func (d *Daemon) trustedExecutionStatusForPrincipal(class CallerClass, explicitPrincipalID string) (trustedExecutionStatus, error) {
	store, err := d.trustedExecutionStore()
	if err != nil || !nativeFileClass(class) {
		return trustedExecutionStatus{}, errors.New("trusted_execution_unwired")
	}
	principalID, label, err := d.resolveOperatorPrincipal(class, explicitPrincipalID)
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	policy, err := store.TrustedExecutionPolicy(runtime.CallerClass(class), principalID, time.Now())
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	files, err := d.nativeFiles.liveGrant(class, principalID)
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	shell, err := d.nativeShell.trust.LiveNativeShellGrant(class, principalID)
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	var computer *NativeComputerGrant
	if d.nativeComputer != nil && d.nativeComputer.trust != nil {
		computer, err = d.nativeComputer.trust.LiveNativeComputerGrant(class, principalID)
		if err != nil {
			return trustedExecutionStatus{}, err
		}
	}
	state := "disabled"
	if policy != nil {
		state = string(policy.Mode)
	}
	return trustedExecutionStatus{State: state, PrincipalID: principalID, PrincipalLabel: label, Policy: policy, Files: files, Shell: shell, Computer: computer}, nil
}

func (d *Daemon) trustedProjectRoots(projectIDs []string, access string) ([]string, error) {
	if len(projectIDs) == 0 {
		return nil, errors.New("trusted_execution_project_required")
	}
	registry, err := d.projectRegistry()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var roots []string
	for _, id := range projectIDs {
		project, err := registry.store.GetProject(strings.TrimSpace(id))
		if err != nil || project.Status != runtime.ProjectActive || len(project.Roots) == 0 {
			return nil, errors.New("trusted_execution_project_unavailable")
		}
		for _, root := range project.Roots {
			real, err := filepath.EvalSymlinks(filepath.Clean(root.Path))
			if err != nil || real != filepath.Clean(root.Path) {
				return nil, errors.New("trusted_execution_project_unavailable")
			}
			info, err := os.Stat(real)
			if err != nil || !info.IsDir() {
				return nil, errors.New("trusted_execution_project_unavailable")
			}
			if access == "workspace_write" && !root.Writable {
				return nil, errors.New("trusted_execution_project_read_only")
			}
			if !seen[real] {
				seen[real] = true
				roots = append(roots, real)
			}
		}
	}
	sort.Strings(roots)
	return roots, nil
}

func (d *Daemon) applyTrustedExecution(in trustedExecutionApplyInput) (trustedExecutionStatus, error) {
	store, err := d.trustedExecutionStore()
	if err != nil || !nativeFileClass(in.CallerClass) {
		return trustedExecutionStatus{}, errors.New("trusted_execution_unwired")
	}
	if !in.Confirm {
		return trustedExecutionStatus{}, errors.New("trusted_execution_confirmation_required")
	}
	principalID, label, err := d.resolveOperatorPrincipal(in.CallerClass, in.PrincipalID)
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	if in.AgentMaxTimeoutSeconds == 0 {
		in.AgentMaxTimeoutSeconds = 3600
	}
	if in.AgentMaxConcurrent == 0 {
		in.AgentMaxConcurrent = 1
	}
	if in.AgentAutonomy == "" {
		in.AgentAutonomy = "read-only"
	}
	if in.FileAccess == "" {
		in.FileAccess = "none"
	}
	for i, site := range in.BrowserSites {
		canonical, err := canonicalBrowserSite(site)
		if err != nil {
			return trustedExecutionStatus{}, errors.New("trusted_execution_browser_site_invalid")
		}
		in.BrowserSites[i] = canonical
	}
	if in.BrowserEnabled {
		broker := browserBrokerStore(d.cfg.Store)
		for _, profileID := range in.BrowserProfileIDs {
			profile, err := broker.GetBrowserProfile(profileID)
			if err != nil || profile.Kind != "named" || profile.Lifecycle != "ready" {
				return trustedExecutionStatus{}, errors.New("trusted_execution_browser_profile_unavailable")
			}
		}
	}
	policy := runtime.TrustedExecutionPolicy{
		CallerClass: runtime.CallerClass(in.CallerClass), PrincipalID: principalID, PrincipalLabel: label,
		Mode: runtime.ExecutionMode(in.Mode), ProjectIDs: append([]string(nil), in.ProjectIDs...), FileAccess: in.FileAccess,
		ShellEnabled: in.ShellEnabled, ShellNetwork: in.ShellNetwork,
		AgentEnabled: in.AgentEnabled, AgentProviders: append([]string(nil), in.AgentProviders...), AgentModels: append([]string(nil), in.AgentModels...),
		AgentAutonomy: in.AgentAutonomy, AgentMaxTimeoutSeconds: in.AgentMaxTimeoutSeconds, AgentMaxConcurrent: in.AgentMaxConcurrent,
		BrowserEnabled: in.BrowserEnabled, BrowserEphemeral: in.BrowserEphemeral, BrowserSites: append([]string(nil), in.BrowserSites...), BrowserProfileIDs: append([]string(nil), in.BrowserProfileIDs...),
		ExpiresAt: in.ExpiresAt,
	}
	var fileGrant *runtime.NativeFileGrant
	var shellGrant *runtime.NativeShellGrant
	if in.FileAccess != "none" {
		roots, err := d.trustedProjectRoots(in.ProjectIDs, in.FileAccess)
		if err != nil {
			return trustedExecutionStatus{}, err
		}
		actions := []string{"read", "list"}
		if in.FileAccess == "workspace_write" {
			actions = append(actions, "write", "edit")
		}
		fileGrant = &runtime.NativeFileGrant{CallerClass: runtime.CallerClass(in.CallerClass), PrincipalID: principalID, PrincipalLabel: label, Roots: roots, Actions: actions}
		if in.ShellEnabled {
			shellGrant = &runtime.NativeShellGrant{CallerClass: runtime.CallerClass(in.CallerClass), PrincipalID: principalID, PrincipalLabel: label, Scope: "project", Roots: roots, AllowNetwork: in.ShellNetwork}
		}
	}
	// Reconfiguration is a revocation boundary: stop every shell descendant and
	// serialize file admissions around the single durable replacement.
	d.nativeShell.stopActive(false)
	defer d.nativeShell.resumeAdmissions()
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	if _, err := store.ReplaceTrustedExecutionAuthority(policy, fileGrant, shellGrant); err != nil {
		return trustedExecutionStatus{}, err
	}
	d.nativeFiles.generation++
	d.nativeShell.mu.Lock()
	d.nativeShell.generation++
	d.nativeShell.mu.Unlock()
	return d.trustedExecutionStatusForPrincipal(in.CallerClass, principalID)
}

func (d *Daemon) revokeTrustedExecution(ctx context.Context, class CallerClass) (trustedExecutionStatus, error) {
	return d.revokeTrustedExecutionFor(ctx, class, "")
}

func (d *Daemon) revokeTrustedExecutionFor(ctx context.Context, class CallerClass, explicitPrincipalID string) (trustedExecutionStatus, error) {
	store, err := d.trustedExecutionStore()
	if err != nil || !nativeFileClass(class) {
		return trustedExecutionStatus{}, errors.New("trusted_execution_unwired")
	}
	principalID, label, err := d.resolveOperatorPrincipal(class, explicitPrincipalID)
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	d.nativeShell.stopActive(false)
	defer d.nativeShell.resumeAdmissions()
	d.nativeFiles.mu.Lock()
	if _, err = store.RevokeTrustedExecutionAuthority(runtime.CallerClass(class), principalID, "signed_owner_app_emergency_revoke"); err == nil {
		d.nativeFiles.generation++
		d.nativeShell.mu.Lock()
		d.nativeShell.generation++
		d.nativeShell.mu.Unlock()
	}
	d.nativeFiles.mu.Unlock()
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	// Revocation stops already-admitted work as well as future admission. Match
	// the authenticated principal, never just the caller class or project.
	runs, err := store.ActiveRuns()
	if err != nil {
		return trustedExecutionStatus{}, err
	}
	for _, run := range runs {
		session, getErr := store.GetSession(run.SessionID)
		if getErr != nil {
			return trustedExecutionStatus{}, getErr
		}
		if session.CallerClass == runtime.CallerClass(class) && session.PrincipalID == principalID && d.cfg.Agents != nil {
			if err := d.cfg.Agents.Cancel(run.ID); err != nil {
				return trustedExecutionStatus{}, err
			}
		}
	}
	if broker := browserBrokerStore(d.cfg.Store); broker != nil {
		browsers, err := broker.ListBrowserSessions(true)
		if err != nil {
			return trustedExecutionStatus{}, err
		}
		for _, browser := range browsers {
			session, err := store.GetSession(browser.SessionID)
			if err != nil {
				return trustedExecutionStatus{}, err
			}
			if session.CallerClass == runtime.CallerClass(class) && session.PrincipalID == principalID {
				if _, cerr := d.stopBrowser(ctx, browser.ID, browser.SessionID); cerr != nil {
					return trustedExecutionStatus{}, cerr
				}
			}
		}
	}
	if d.nativeComputer != nil && d.nativeComputer.trust != nil {
		grant, err := d.nativeComputer.trust.LiveNativeComputerGrant(class, principalID)
		if err != nil {
			return trustedExecutionStatus{}, err
		}
		if grant != nil {
			if _, err := d.revokeNativeComputerTrust(ctx, grant.ID); err != nil {
				return trustedExecutionStatus{}, err
			}
		}
	}
	return trustedExecutionStatus{State: "disabled", PrincipalID: principalID, PrincipalLabel: label}, nil
}

func (d *Daemon) trustedAgentAllows(class CallerClass, spec AgentStartSpec, verb string) (bool, error) {
	return d.trustedAgentAllowsCtx(context.Background(), class, spec, verb)
}

func (d *Daemon) trustedAgentAllowsCtx(ctx context.Context, class CallerClass, spec AgentStartSpec, verb string) (bool, error) {
	if !nativeFileClass(class) || spec.Role != "" {
		return false, nil
	}
	policy, err := d.trustedExecutionPolicyCtx(ctx, class)
	if err != nil {
		if err.Error() == "remote_principal_unconfigured" {
			return false, nil
		}
		return false, err
	}
	if policy == nil {
		return false, nil
	}
	if policy.Mode == runtime.ExecutionModeInteractive || !policy.AgentEnabled || !containsString(policy.ProjectIDs, spec.ProjectID) || !containsString(policy.AgentProviders, spec.Provider) {
		return false, nil
	}
	if verb == "agent.cancel" {
		return true, nil
	}
	if len(policy.AgentModels) == 0 {
		if strings.TrimSpace(spec.Model) != "" {
			return false, nil
		}
	} else if !containsString(policy.AgentModels, spec.Model) {
		return false, nil
	}
	if autonomyRank(spec.Autonomy) == 0 || autonomyRank(spec.Autonomy) > autonomyRank(policy.AgentAutonomy) || spec.TimeoutSeconds > policy.AgentMaxTimeoutSeconds {
		return false, nil
	}
	if spec.Autonomy != "read-only" && policy.FileAccess != "workspace_write" {
		return false, nil
	}
	store, err := d.trustedExecutionStore()
	if err != nil {
		return false, err
	}
	active, err := store.ActiveAgentRunCount(runtime.CallerClass(class), policy.PrincipalID)
	if err != nil {
		return false, err
	}
	return active < policy.AgentMaxConcurrent, nil
}

func (d *Daemon) trustedBrowserAllows(sessionID, profileID, site string, ephemeral bool) bool {
	registry, err := d.projectRegistry()
	if err != nil {
		return false
	}
	session, err := registry.store.GetSession(sessionID)
	if err != nil || session.Status != runtime.SessionOpen || session.ProjectID == "" || session.PrincipalID == "" {
		return false
	}
	policy, err := registry.store.TrustedExecutionPolicy(session.CallerClass, session.PrincipalID, time.Now())
	if err != nil || policy == nil || policy.Mode == runtime.ExecutionModeInteractive || !policy.BrowserEnabled || !containsString(policy.ProjectIDs, session.ProjectID) {
		return false
	}
	if ephemeral {
		if !policy.BrowserEphemeral {
			return false
		}
	} else if !containsString(policy.BrowserProfileIDs, profileID) {
		return false
	}
	return site == "" || containsString(policy.BrowserSites, site)
}

func trustedExecutionHostError(err error) *hostipc.Error {
	if err == nil {
		return nil
	}
	reason := err.Error()
	switch reason {
	case "trusted_execution_confirmation_required", "trusted_execution_project_required", "trusted_execution_project_unavailable", "trusted_execution_project_read_only", "trusted_execution_browser_site_invalid", "trusted_execution_browser_profile_unavailable", "native_computer_grant_required", "remote_principal_unconfigured", "invalid_principal_id":
		return hostipc.NewError(hostipc.CodeInvalidParams, reason, "trusted execution request was refused")
	default:
		return hostipc.NewError(hostipc.CodeInternal, "trusted_execution_failed", "trusted execution state could not be changed")
	}
}

func (d *Daemon) sessionPrincipal(class CallerClass) (string, string, error) {
	return d.sessionPrincipalFor(class, "")
}

func (d *Daemon) sessionPrincipalFor(class CallerClass, explicitPrincipalID string) (string, string, error) {
	if class == CallerClass(runtime.CallerLocalUI) {
		return fmt.Sprintf("uid:%d:local_ui", os.Getuid()), fmt.Sprintf("Signed CodeBridge app for macOS user %d", os.Getuid()), nil
	}
	return d.resolveOperatorPrincipal(class, explicitPrincipalID)
}

type principalSessionStore interface {
	RuntimeSession(id string) (*runtime.Session, error)
	RuntimeProject(id string) (*runtime.Project, error)
}

func (d *Daemon) ownedPrincipalSession(class CallerClass, sessionID string, requireOpen bool) (*runtime.Session, error) {
	return d.ownedPrincipalSessionCtx(context.Background(), class, sessionID, requireOpen)
}

func (d *Daemon) ownedPrincipalSessionCtx(ctx context.Context, class CallerClass, sessionID string, requireOpen bool) (*runtime.Session, error) {
	if !nativeFileClass(class) {
		return nil, runtime.ErrNotFound
	}
	store, ok := d.cfg.Store.(principalSessionStore)
	if !ok || store == nil {
		return nil, runtime.ErrNotFound
	}
	session, err := store.RuntimeSession(strings.TrimSpace(sessionID))
	if err != nil || session.CallerClass != runtime.CallerClass(class) || requireOpen && session.Status != runtime.SessionOpen {
		return nil, runtime.ErrNotFound
	}
	if session.PrincipalID == "" && d.guardAllowForTests {
		return session, nil
	}
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil || session.PrincipalID == "" || session.PrincipalID != principalID {
		return nil, runtime.ErrNotFound
	}
	if session.ProjectID != "" {
		project, err := store.RuntimeProject(session.ProjectID)
		if err != nil || requireOpen && project.Status != runtime.ProjectActive {
			return nil, runtime.ErrNotFound
		}
	}
	return session, nil
}

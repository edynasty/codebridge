package daemon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

func trustedExecutionDaemonFixture(t *testing.T) (*Daemon, *runtimeStoreAdapter, string, string) {
	t.Helper()
	d := nativeFileTrustIPCTestDaemon(t, "trusted-owner", func(int) error { return nil })
	store := d.cfg.Store.(*runtimeStoreAdapter)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const projectID = "prj_trusted"
	const sessionID = "ses_trusted"
	now := time.Now()
	if err := store.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: projectID, Name: "Trusted test", Status: runtime.ProjectActive, Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: sessionID, ProjectID: projectID, CallerClass: runtime.CallerRemoteAI, PrincipalID: "tunnel:trusted-owner", Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	return d, store, projectID, sessionID
}

func trustedExecutionInput(projectID string) trustedExecutionApplyInput {
	return trustedExecutionApplyInput{
		CallerClass: CallerRemoteAI, Mode: string(runtime.ExecutionModeTrustedUnattended), ProjectIDs: []string{projectID},
		FileAccess: "workspace_write", ShellEnabled: true,
		AgentEnabled: true, AgentProviders: []string{"codex"}, AgentModels: []string{"gpt-5.4"}, AgentAutonomy: "workspace-write", AgentMaxTimeoutSeconds: 600, AgentMaxConcurrent: 1,
		BrowserEnabled: true, BrowserEphemeral: true, BrowserSites: []string{"https://example.com/path"},
		Confirm: true,
	}
}

func TestTrustedExecutionAppliesBoundedAuthorityAndEnforcesAgentBrowserCeilings(t *testing.T) {
	d, store, projectID, sessionID := trustedExecutionDaemonFixture(t)
	status, err := d.applyTrustedExecution(trustedExecutionInput(projectID))
	if err != nil {
		t.Fatal(err)
	}
	if status.State != string(runtime.ExecutionModeTrustedUnattended) || status.Policy == nil || status.Files == nil || status.Shell == nil {
		t.Fatalf("incomplete trusted status: %+v", status)
	}
	if status.Files.Broad || status.Shell.Scope != "project" || status.Shell.AllowNetwork || len(status.Files.Roots) != 1 || status.Files.Roots[0] != status.Shell.Roots[0] {
		t.Fatalf("trusted authority widened: %+v", status)
	}

	allowed := AgentStartSpec{SessionID: sessionID, ProjectID: projectID, Provider: "codex", Model: "gpt-5.4", Autonomy: "workspace-write", TimeoutSeconds: 600}
	if ok, err := d.trustedAgentAllows(CallerRemoteAI, allowed, "agent.start"); err != nil || !ok {
		t.Fatalf("bounded Agent refused: %t, %v", ok, err)
	}
	if req, err := d.authorizeAgent(CallerRemoteAI, allowed, "agent.start", ""); err != nil || req != nil {
		t.Fatalf("trusted admission still required a human decision: %+v, %v", req, err)
	}
	cases := map[string]func(*AgentStartSpec){
		"project":  func(s *AgentStartSpec) { s.ProjectID = "prj_other" },
		"provider": func(s *AgentStartSpec) { s.Provider = "other" },
		"model":    func(s *AgentStartSpec) { s.Model = "other" },
		"autonomy": func(s *AgentStartSpec) { s.Autonomy = "full" },
		"timeout":  func(s *AgentStartSpec) { s.TimeoutSeconds = 601 },
	}
	for name, mutate := range cases {
		t.Run("agent rejects "+name, func(t *testing.T) {
			spec := allowed
			mutate(&spec)
			if ok, err := d.trustedAgentAllows(CallerRemoteAI, spec, "agent.start"); err != nil || ok {
				t.Fatalf("Agent ceiling bypassed: %t, %v", ok, err)
			}
		})
	}

	if !d.trustedBrowserAllows(sessionID, "", "https://example.com:443", true) {
		t.Fatal("pre-authorized ephemeral Browser site refused")
	}
	if d.trustedBrowserAllows(sessionID, "", "https://other.example:443", true) {
		t.Fatal("unlisted Browser site accepted")
	}
	if d.trustedBrowserAllows(sessionID, "bpr_00000000000000000000000000000000", "https://example.com:443", false) {
		t.Fatal("unlisted named Browser profile accepted")
	}

	projectTestRule(t, store, "deny-trusted-agent", "deny", "agent.start", agentSelector(allowed))
	if _, err := d.authorizeAgent(CallerRemoteAI, allowed, "agent.start", ""); err == nil || err.Error() != "permission_denied: policy_deny" {
		t.Fatalf("explicit deny did not override trusted policy: %v", err)
	}
}

func TestTrustedExecutionPrincipalIsolationExpiryAndEmergencyRevoke(t *testing.T) {
	d, _, projectID, sessionID := trustedExecutionDaemonFixture(t)
	input := trustedExecutionInput(projectID)
	input.ExpiresAt = time.Now().Add(150 * time.Millisecond)
	if _, err := d.applyTrustedExecution(input); err != nil {
		t.Fatal(err)
	}
	if !d.trustedBrowserAllows(sessionID, "", "https://example.com:443", true) {
		t.Fatal("fresh policy unavailable")
	}

	d.cfg.Tunnel.ControlPlaneTunnelID = "different-owner"
	if _, err := d.trustedExecutionPolicy(CallerRemoteAI); err != nil {
		t.Fatal(err)
	} else if policy, _ := d.trustedExecutionPolicy(CallerRemoteAI); policy != nil {
		t.Fatalf("policy crossed principal boundary: %+v", policy)
	}
	d.cfg.Tunnel.ControlPlaneTunnelID = "trusted-owner"
	time.Sleep(200 * time.Millisecond)
	if policy, err := d.trustedExecutionPolicy(CallerRemoteAI); err != nil || policy != nil {
		t.Fatalf("expired policy remained effective: %+v, %v", policy, err)
	}

	input.ExpiresAt = time.Time{}
	if _, err := d.applyTrustedExecution(input); err != nil {
		t.Fatal(err)
	}
	status, err := d.revokeTrustedExecution(context.Background(), CallerRemoteAI)
	if err != nil || status.State != "disabled" {
		t.Fatalf("emergency revoke: %+v, %v", status, err)
	}
	if policy, _ := d.trustedExecutionPolicy(CallerRemoteAI); policy != nil {
		t.Fatalf("policy survived emergency revoke: %+v", policy)
	}
	if grant, _ := d.nativeFiles.trust.LiveNativeFileGrant(CallerRemoteAI, "tunnel:trusted-owner"); grant != nil {
		t.Fatalf("file grant survived emergency revoke: %+v", grant)
	}
	if grant, _ := d.nativeShell.trust.LiveNativeShellGrant(CallerRemoteAI, "tunnel:trusted-owner"); grant != nil {
		t.Fatalf("shell grant survived emergency revoke: %+v", grant)
	}
	if _, err := d.revokeTrustedExecution(context.Background(), CallerRemoteAI); err != nil {
		t.Fatalf("idempotent emergency revoke: %v", err)
	}
}

func TestTrustedExecutionBrowserAdmitsOnlyListedEphemeralSiteWithoutApproval(t *testing.T) {
	d, store := approvalTestDaemon(t, BrowserPolicyAsk)
	now := time.Now()
	principalID := "tunnel:browser-owner"
	if err := store.(*runtimeStoreAdapter).store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_browser", Name: "Browser", Status: runtime.ProjectActive, Roots: []runtime.ProjectRoot{{Path: t.TempDir(), Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: "ses_browser", ProjectID: "prj_browser", CallerClass: runtime.CallerRemoteAI, PrincipalID: principalID, Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	policy := runtime.TrustedExecutionPolicy{
		CallerClass: runtime.CallerRemoteAI, PrincipalID: principalID, PrincipalLabel: "Browser owner",
		Mode: runtime.ExecutionModeTrustedUnattended, ProjectIDs: []string{"prj_browser"}, FileAccess: "read_only",
		AgentAutonomy: "read-only", AgentMaxTimeoutSeconds: 60, AgentMaxConcurrent: 1,
		BrowserEnabled: true, BrowserEphemeral: true, BrowserSites: []string{"https://example.com:443"},
	}
	files := runtime.NativeFileGrant{CallerClass: policy.CallerClass, PrincipalID: principalID, PrincipalLabel: policy.PrincipalLabel, Roots: []string{root}, Actions: []string{"list", "read"}}
	if _, err := store.(*runtimeStoreAdapter).store.ReplaceTrustedExecutionAuthority(policy, &files, nil); err != nil {
		t.Fatal(err)
	}

	gate, berr := d.browserStartGate("ses_browser", string(CallerRemoteAI), "", true)
	if berr != nil || gate.required != nil || !gate.allow {
		t.Fatalf("trusted ephemeral start still needed an approval: %+v, %+v", gate, berr)
	}
	if !d.trustedBrowserAllows("ses_browser", "", "https://example.com:443", true) {
		t.Fatal("listed site refused")
	}
	if d.trustedBrowserAllows("ses_browser", "", "https://other.example:443", true) {
		t.Fatal("unlisted site admitted")
	}
	if d.trustedBrowserAllows("ses_browser", "", "https://example.com:443", false) {
		t.Fatal("named profile admitted while policy allows only ephemeral")
	}
}

func TestTrustedExecutionComputerNeedsBothPolicyAndNativeGrant(t *testing.T) {
	d, _, projectID, sessionID := trustedExecutionDaemonFixture(t)
	input := trustedExecutionInput(projectID)
	input.ComputerObserve = true
	if _, err := d.applyTrustedExecution(input); err == nil || err.Error() != "native_computer_grant_required" {
		t.Fatalf("policy granted Computer observation without a Native Computer grant: %v", err)
	}
	if configured, allowed := d.trustedComputerAllows(CallerRemoteAI, sessionID, verbComputerObserve); configured || allowed {
		t.Fatalf("absent policy reported Computer authority: %t/%t", configured, allowed)
	}

	input.ComputerObserve = false
	input.ComputerInput = false
	if _, err := d.applyTrustedExecution(input); err != nil {
		t.Fatal(err)
	}
	if configured, allowed := d.trustedComputerAllows(CallerRemoteAI, sessionID, verbComputerObserve); !configured || allowed {
		t.Fatalf("policy without Computer bits: configured=%t allowed=%t", configured, allowed)
	}
	if configured, allowed := d.trustedComputerAllows(CallerRemoteAI, sessionID, verbComputerInput); !configured || allowed {
		t.Fatalf("policy without Computer input admitted input: %t/%t", configured, allowed)
	}
}

func TestTrustedExecutionSurvivesDaemonRestartForANewSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	d1 := testDaemon(t, func(cfg *Config) {
		cfg.Store = first
		cfg.Tunnel.ControlPlaneTunnelID = "trusted-owner"
	})
	d1.guardAllowForTests = true
	if err := first.(*runtimeStoreAdapter).store.Update(func(tx *runtime.Tx) error {
		return tx.PutProject(runtime.Project{ID: "prj_restart", Name: "Restart", Status: runtime.ProjectActive, Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}})
	}); err != nil {
		t.Fatal(err)
	}
	input := trustedExecutionInput("prj_restart")
	if _, err := d1.applyTrustedExecution(input); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	d2 := testDaemon(t, func(cfg *Config) {
		cfg.Store = second
		cfg.Tunnel.ControlPlaneTunnelID = "trusted-owner"
	})
	d2.guardAllowForTests = true
	status, err := d2.trustedExecutionStatusFor(CallerRemoteAI)
	if err != nil || status.Policy == nil || status.Files == nil || status.Shell == nil {
		t.Fatalf("authority did not survive restart: %+v, %v", status, err)
	}
	if status.Policy.Revision != 1 || status.Shell.Scope != "project" {
		t.Fatalf("restarted authority changed: %+v", status)
	}

	// A new Session opened after the restart inherits the same ceiling without
	// any local click, while a different Project remains outside it.
	if err := second.(*runtimeStoreAdapter).store.Update(func(tx *runtime.Tx) error {
		return tx.PutSession(runtime.Session{ID: "ses_after_restart", ProjectID: "prj_restart", CallerClass: runtime.CallerRemoteAI, PrincipalID: "tunnel:trusted-owner", Status: runtime.SessionOpen})
	}); err != nil {
		t.Fatal(err)
	}
	spec := AgentStartSpec{SessionID: "ses_after_restart", ProjectID: "prj_restart", Provider: "codex", Model: "gpt-5.4", Autonomy: "workspace-write", TimeoutSeconds: 600}
	if req, err := d2.authorizeAgent(CallerRemoteAI, spec, "agent.start", ""); err != nil || req != nil {
		t.Fatalf("new Session after restart needed a human decision: %+v, %v", req, err)
	}
	outside := spec
	outside.ProjectID = "prj_outside"
	if ok, err := d2.trustedAgentAllows(CallerRemoteAI, outside, "agent.start"); err != nil || ok {
		t.Fatalf("unlisted Project admitted after restart: %t, %v", ok, err)
	}
}

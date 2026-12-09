package runtime

import (
	"path/filepath"
	"testing"
	"time"
)

func trustedExecutionFixture(root string) (TrustedExecutionPolicy, NativeFileGrant, NativeShellGrant) {
	policy := TrustedExecutionPolicy{
		CallerClass:            CallerRemoteAI,
		PrincipalID:            "tunnel:trusted-owner",
		PrincipalLabel:         "Trusted owner endpoint",
		Mode:                   ExecutionModeTrustedUnattended,
		ProjectIDs:             []string{"prj_trusted"},
		FileAccess:             "workspace_write",
		ShellEnabled:           true,
		AgentEnabled:           true,
		AgentProviders:         []string{"codex"},
		AgentModels:            []string{"gpt-5.4"},
		AgentAutonomy:          "workspace-write",
		AgentMaxTimeoutSeconds: 1800,
		AgentMaxConcurrent:     2,
		BrowserEnabled:         true,
		BrowserEphemeral:       true,
		BrowserSites:           []string{"https://example.com:443"},
		ComputerObserve:        true,
	}
	files := NativeFileGrant{
		CallerClass: policy.CallerClass, PrincipalID: policy.PrincipalID, PrincipalLabel: policy.PrincipalLabel,
		Roots: []string{root}, Actions: []string{"read", "list", "write", "edit"},
	}
	shell := NativeShellGrant{
		CallerClass: policy.CallerClass, PrincipalID: policy.PrincipalID, PrincipalLabel: policy.PrincipalLabel,
		Scope: "project", Roots: []string{root},
	}
	return policy, files, shell
}

func TestTrustedExecutionAuthorityReplacePersistsAndRevokesAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	root := t.TempDir()
	firstStore := openAt(t, path)
	policy, files, shell := trustedExecutionFixture(root)
	first, err := firstStore.ReplaceTrustedExecutionAuthority(policy, &files, &shell)
	if err != nil || first.Policy.Revision != 1 || first.Files == nil || first.Shell == nil {
		t.Fatalf("create trusted authority: %+v, %v", first, err)
	}
	if first.Files.Broad || first.Shell.Scope != "project" || len(first.Shell.Roots) != 1 || first.Shell.Roots[0] != root {
		t.Fatalf("authority widened: %+v", first)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}

	secondStore := openAt(t, path)
	live, err := secondStore.TrustedExecutionPolicy(CallerRemoteAI, policy.PrincipalID, time.Now())
	if err != nil || live == nil || live.ID != first.Policy.ID || live.Revision != 1 {
		t.Fatalf("policy did not persist: %+v, %v", live, err)
	}
	policy.AgentMaxConcurrent = 1
	second, err := secondStore.ReplaceTrustedExecutionAuthority(policy, &files, &shell)
	if err != nil || second.Policy.ID != first.Policy.ID || second.Policy.Revision != 2 || second.Files.ID == first.Files.ID || second.Shell.ID == first.Shell.ID {
		t.Fatalf("replace trusted authority: %+v, %v", second, err)
	}
	var oldFileRevoked, oldShellRevoked int
	if err := secondStore.db.QueryRow(`SELECT COUNT(*) FROM native_file_grants WHERE id=? AND revoked_ms>0`, first.Files.ID).Scan(&oldFileRevoked); err != nil || oldFileRevoked != 1 {
		t.Fatalf("old file grant survived: %d, %v", oldFileRevoked, err)
	}
	if err := secondStore.db.QueryRow(`SELECT COUNT(*) FROM native_shell_grants WHERE id=? AND revoked_ms>0`, first.Shell.ID).Scan(&oldShellRevoked); err != nil || oldShellRevoked != 1 {
		t.Fatalf("old shell grant survived: %d, %v", oldShellRevoked, err)
	}

	revoked, err := secondStore.RevokeTrustedExecutionAuthority(CallerRemoteAI, policy.PrincipalID, "owner_emergency_stop")
	if err != nil || revoked.Policy.ID != second.Policy.ID || revoked.Files.ID != second.Files.ID || revoked.Shell.ID != second.Shell.ID {
		t.Fatalf("revoke trusted authority: %+v, %v", revoked, err)
	}
	if _, err := secondStore.RevokeTrustedExecutionAuthority(CallerRemoteAI, policy.PrincipalID, "owner_emergency_stop"); err != nil {
		t.Fatalf("idempotent revoke: %v", err)
	}
	if got, _ := secondStore.TrustedExecutionPolicy(CallerRemoteAI, policy.PrincipalID, time.Now()); got != nil {
		t.Fatalf("policy survived revoke: %+v", got)
	}
	if got, _ := secondStore.LiveNativeFileGrant(CallerRemoteAI, policy.PrincipalID); got != nil {
		t.Fatalf("file grant survived revoke: %+v", got)
	}
	if got, _ := secondStore.LiveNativeShellGrant(CallerRemoteAI, policy.PrincipalID); got != nil {
		t.Fatalf("shell grant survived revoke: %+v", got)
	}
	_ = secondStore.Close()
}

func TestTrustedExecutionPolicyExpiryAndRestrictedCeiling(t *testing.T) {
	s := openAt(t, filepath.Join(t.TempDir(), "runtime.db"))
	defer s.Close()
	root := t.TempDir()
	policy, files, shell := trustedExecutionFixture(root)
	policy.ExpiresAt = time.Now().Add(time.Minute)
	created, err := s.ReplaceTrustedExecutionAuthority(policy, &files, &shell)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TrustedExecutionPolicy(CallerRemoteAI, policy.PrincipalID, created.Policy.ExpiresAt); got != nil {
		t.Fatalf("expired policy remained effective: %+v", got)
	}
	s.now = func() time.Time { return created.Policy.ExpiresAt }
	if got, err := s.LiveNativeFileGrant(policy.CallerClass, policy.PrincipalID); err != nil || got != nil {
		t.Fatalf("expired policy retained file authority: %+v %v", got, err)
	}
	if got, err := s.LiveNativeShellGrant(policy.CallerClass, policy.PrincipalID); err != nil || got != nil {
		t.Fatalf("expired policy retained shell authority: %+v %v", got, err)
	}

	policy.Mode = ExecutionModeRestrictedUnattended
	policy.FileAccess = "read_only"
	policy.ShellEnabled = false
	policy.AgentAutonomy = "read-only"
	policy.ComputerInput = false
	readOnlyFiles := files
	readOnlyFiles.Actions = []string{"read", "list"}
	if _, _, _, err := validateTrustedExecutionAuthority(policy, &readOnlyFiles, nil); err != nil {
		t.Fatalf("valid restricted policy rejected: %v", err)
	}
	for name, mutate := range map[string]func(*TrustedExecutionPolicy){
		"workspace write": func(p *TrustedExecutionPolicy) { p.FileAccess = "workspace_write" },
		"shell":           func(p *TrustedExecutionPolicy) { p.ShellEnabled = true },
		"agent write":     func(p *TrustedExecutionPolicy) { p.AgentAutonomy = "workspace-write" },
		"computer input":  func(p *TrustedExecutionPolicy) { p.ComputerInput = true },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := policy
			mutate(&candidate)
			if _, err := validateTrustedExecutionPolicy(candidate); err == nil {
				t.Fatal("restricted policy accepted write authority")
			}
		})
	}
}

func TestTrustedExecutionAuthorityRejectsScopeAndPrincipalMismatch(t *testing.T) {
	root := t.TempDir()
	policy, files, shell := trustedExecutionFixture(root)
	files.Roots = []string{t.TempDir()}
	if _, _, _, err := validateTrustedExecutionAuthority(policy, &files, &shell); err == nil {
		t.Fatal("mismatched file and shell roots accepted")
	}
	policy, files, shell = trustedExecutionFixture(root)
	shell.PrincipalID = "tunnel:other"
	if _, _, _, err := validateTrustedExecutionAuthority(policy, &files, &shell); err == nil {
		t.Fatal("cross-principal shell grant accepted")
	}
}

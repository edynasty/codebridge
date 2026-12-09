package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

func nativeShellStoreDaemon(t *testing.T, dbPath, root string) (*Daemon, Store) {
	t.Helper()
	store, err := OpenRuntimeStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.ControlPlaneTunnelID = "native-shell-owner"
	})
	if root != "" {
		if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{CallerClass: CallerRemoteAI, Roots: []string{root}, Actions: []string{"read", "list", "write", "edit"}}); err != nil {
			t.Fatal(err)
		}
	}
	return d, store
}

func decodeNativeBashResult(t *testing.T, result any) nativeBashOutput {
	t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var out nativeBashOutput
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestNativeBashRealHostExecutionPersistenceAndRevocation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	root := t.TempDir()
	d, store := nativeShellStoreDaemon(t, dbPath, root)
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI}); err == nil || err.Error() != "full_user_shell_confirmation_required" {
		t.Fatalf("missing full-shell confirmation accepted: %v", err)
	}
	grant, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	if err != nil {
		t.Fatal(err)
	}
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "uname -s; pwd", Cwd: root, Timeout: 20})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if result.IsError || out.ExitCode != 0 || !strings.Contains(out.Output, "Darwin") || !strings.Contains(out.Output, root) {
		t.Fatalf("native host bash: %+v", out)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	d, store = nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf persisted", Cwd: root, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if result.IsError || out.Output != "persisted" {
		t.Fatalf("restart grant: %+v", out)
	}
	if _, err := d.revokeNativeShellTrust(grant.ID); err != nil {
		t.Fatal(err)
	}
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf forbidden", Cwd: root, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || out.Error != "native_shell_grant_required" || strings.Contains(out.Output, "forbidden") {
		t.Fatalf("revoked command executed: %+v", out)
	}
}

func TestNativeBashExitTimeoutCancellationAndProcessReaping(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf out; printf err >&2; exit 7", Cwd: root, Timeout: 20})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || out.ExitCode != 7 || !strings.Contains(out.Output, "out") || !strings.Contains(out.Output, "err") || out.Error != "command_exited_nonzero" {
		t.Fatalf("nonzero result: %+v", out)
	}

	pidFile := filepath.Join(root, "pids")
	command := "echo $$ > " + shellQuote(pidFile) + "; sleep 30 & echo $! >> " + shellQuote(pidFile) + "; wait"
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: command, Cwd: root, Timeout: 2})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || !out.TimedOut || out.Error != "command_timed_out" {
		t.Fatalf("timeout result: %+v", out)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(data)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Fatalf("process %d survived timeout: %v", pid, err)
		}
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func TestNativeBashRevocationCancelsInFlightBeforeAcknowledgement(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	grant, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	started := filepath.Join(root, "started")
	resultCh := make(chan nativeBashOutput, 1)
	go func() {
		result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "touch " + shellQuote(started) + "; sleep 30", Cwd: root})
		resultCh <- decodeNativeBashResult(t, result.StructuredContent)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("command did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := d.revokeNativeShellTrust(grant.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-resultCh:
		if !out.Cancelled || out.Error != "command_cancelled" {
			t.Fatalf("active command not cancelled: %+v", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("revocation returned before command was reaped")
	}
}

func TestNativeBashAuditStoresDigestNotCommand(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	secretCommand := "printf command-must-not-enter-journal"
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: secretCommand, Cwd: t.TempDir(), Timeout: 20})
	if result.IsError {
		t.Fatalf("command failed: %+v", decodeNativeBashResult(t, result.StructuredContent))
	}
	events, err := store.EventsAfter(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var shellEvents int
	for _, event := range events {
		if strings.HasPrefix(event.Kind, "native_shell.") && !strings.Contains(event.Kind, ".grant.") {
			shellEvents++
			if strings.Contains(string(event.Payload), secretCommand) || !strings.Contains(string(event.Payload), nativeShellCommandDigest(secretCommand)) {
				t.Fatalf("unsafe shell audit payload: %s", event.Payload)
			}
		}
	}
	if shellEvents != 2 {
		t.Fatalf("shell events = %d, want request + completed", shellEvents)
	}
}

func TestNativeBashDoesNotProbeCwdBeforeAuthority(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	missing := filepath.Join(t.TempDir(), "missing")
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "pwd", Cwd: missing, Timeout: 5})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if out.Error != "native_shell_grant_required" {
		t.Fatalf("cwd state leaked before authority: %+v", out)
	}
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "pwd", Cwd: missing, Timeout: 5})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if out.Error != "cwd_unavailable" {
		t.Fatalf("authorized cwd validation: %+v", out)
	}
}

func TestNativeBashKillsBackgroundDescendantsAfterShellExit(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "sleep 30 </dev/null >/dev/null 2>&1 & echo $!", Cwd: root, Timeout: 10})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if result.IsError || out.ExitCode != 0 {
		t.Fatalf("background command: %+v", out)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out.Output))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background descendant %d survived", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNativeBashProjectSandboxBlocksOutsideFilesNetworkAndSymlinkCwd(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	adapter := store.(*runtimeStoreAdapter)
	policy := runtime.TrustedExecutionPolicy{
		CallerClass: runtime.CallerRemoteAI, PrincipalID: "tunnel:native-shell-owner", PrincipalLabel: "Native shell owner",
		Mode: runtime.ExecutionModeTrustedUnattended, ProjectIDs: []string{"prj_shell"}, FileAccess: "workspace_write",
		ShellEnabled: true, AgentAutonomy: "read-only", AgentMaxTimeoutSeconds: 60, AgentMaxConcurrent: 1,
	}
	files := runtime.NativeFileGrant{
		CallerClass: policy.CallerClass, PrincipalID: policy.PrincipalID, PrincipalLabel: policy.PrincipalLabel,
		Roots: []string{root}, Actions: []string{"read", "list", "write", "edit"},
	}
	shell := runtime.NativeShellGrant{
		CallerClass: policy.CallerClass, PrincipalID: policy.PrincipalID, PrincipalLabel: policy.PrincipalLabel,
		Scope: "project", Roots: []string{root},
	}
	if _, err := adapter.store.ReplaceTrustedExecutionAuthority(policy, &files, &shell); err != nil {
		t.Fatal(err)
	}

	inside := filepath.Join(root, "inside.txt")
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf bounded > " + shellQuote(inside) + "; cat " + shellQuote(inside), Cwd: root, Timeout: 20})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if result.IsError || out.ExitCode != 0 || strings.TrimSpace(out.Output) != "bounded" {
		t.Fatalf("project command failed: %+v", out)
	}

	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outside, []byte("must-not-escape"), 0o600); err != nil {
		t.Fatal(err)
	}
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "cat " + shellQuote(outside), Cwd: root, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || strings.Contains(out.Output, "must-not-escape") {
		t.Fatalf("sandbox disclosed outside file: %+v", out)
	}

	link := filepath.Join(root, "outside-link")
	if err := os.Symlink(outsideDir, link); err != nil {
		t.Fatal(err)
	}
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "pwd", Cwd: link, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || out.Error != "native_shell_scope_denied" {
		t.Fatalf("symlink cwd escaped project scope: %+v", out)
	}

	hit := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit <- struct{}{} }))
	defer server.Close()
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "/usr/bin/curl --max-time 2 " + shellQuote(server.URL), Cwd: root, Timeout: 10})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError {
		t.Fatalf("network-disabled sandbox allowed request: %+v", out)
	}
	select {
	case <-hit:
		t.Fatal("network-disabled sandbox reached listener")
	default:
	}
}

// TestNativeShellLegacyGrantIsIndependentOfTrustedExecutionPolicy proves the
// independent native Shell path: a legacy full-user grant created without any
// Trusted Execution policy admits exactly its own caller class and
// authenticated principal, and revocation closes admission on its own.
func TestNativeShellLegacyGrantIsIndependentOfTrustedExecutionPolicy(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	d, store := nativeShellStoreDaemon(t, dbPath, "")
	defer store.Close()
	if policy, err := d.trustedExecutionPolicy(CallerRemoteAI); err != nil || policy != nil {
		t.Fatalf("fixture trusted execution policy = %+v, %v", policy, err)
	}
	grant, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	if err != nil || grant.Scope != "macos_user_identity" {
		t.Fatalf("legacy shell grant = %+v, %v", grant, err)
	}
	root := t.TempDir()
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf legacy-grant", Cwd: root, Timeout: 20})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if result.IsError || out.ExitCode != 0 || out.Output != "legacy-grant" {
		t.Fatalf("legacy grant without policy did not admit its principal: %+v", out)
	}

	// A same-user local MCP caller is a different authenticated principal.
	result = d.callNativeBash(context.Background(), CallerLocalMCP, nativeBashInput{Command: "printf cross-class", Cwd: root, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || out.Error != "native_shell_grant_required" || strings.Contains(out.Output, "cross-class") {
		t.Fatalf("legacy grant crossed the caller-class boundary: %+v", out)
	}
	// A different tunnel principal of the same class is equally refused.
	d.cfg.Tunnel.ControlPlaneTunnelID = "another-shell-owner"
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf cross-principal", Cwd: root, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || out.Error != "native_shell_grant_required" || strings.Contains(out.Output, "cross-principal") {
		t.Fatalf("legacy grant crossed the principal boundary: %+v", out)
	}
	d.cfg.Tunnel.ControlPlaneTunnelID = "native-shell-owner"

	if _, err := d.revokeNativeShellTrust(grant.ID); err != nil {
		t.Fatal(err)
	}
	result = d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{Command: "printf after-revoke", Cwd: root, Timeout: 20})
	out = decodeNativeBashResult(t, result.StructuredContent)
	if !result.IsError || out.Error != "native_shell_grant_required" || strings.Contains(out.Output, "after-revoke") {
		t.Fatalf("revocation did not close admission: %+v", out)
	}
	if policy, err := d.trustedExecutionPolicy(CallerRemoteAI); err != nil || policy != nil {
		t.Fatalf("revocation depended on policy state: %+v, %v", policy, err)
	}
	events, err := store.EventsAfter(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	denied := 0
	for _, event := range events {
		if event.Kind == "native_shell.denied" {
			denied++
		}
	}
	if denied != 3 {
		t.Fatalf("denied admissions recorded = %d, want 3", denied)
	}
}

func TestNativeBashUsesNonLoginBashAndResolvesDevTools(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "runtime.db")
	root := t.TempDir()
	d, store := nativeShellStoreDaemon(t, dbPath, root)
	defer store.Close()
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}

	// Previously failed under zsh with `zsh: === not found` and `zsh: no matches found`.
	result := d.callNativeBash(context.Background(), CallerRemoteAI, nativeBashInput{
		Command: "echo ====; printf '%s' \"$BASH_VERSION\"; command -v shasum >/dev/null && command -v git >/dev/null && command -v python3 >/dev/null && echo tools-ok",
		Cwd:     root,
		Timeout: 10,
	})
	out := decodeNativeBashResult(t, result.StructuredContent)
	if result.IsError || out.ExitCode != 0 {
		t.Fatalf("non-login bash failed: %+v", out)
	}
	if !strings.Contains(out.Output, "====") || !strings.Contains(out.Output, "tools-ok") {
		t.Fatalf("unexpected output: %q", out.Output)
	}
	lines := strings.Split(strings.TrimSpace(out.Output), "\n")
	if len(lines) < 2 || strings.TrimSpace(strings.TrimSuffix(lines[1], "tools-ok")) == "" {
		t.Fatalf("expected non-empty BASH_VERSION, got %q", out.Output)
	}
}

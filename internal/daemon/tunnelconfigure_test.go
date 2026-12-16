package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// tunnelIPCTestDaemon starts a real daemon with a fake tunnel-client child and
// a placeholder control-plane target, and substitutes the live app-signature
// verifier so an in-process test client can act as the signed app.
func tunnelIPCTestDaemon(t *testing.T, mutate func(*Config)) (*Daemon, string) {
	t.Helper()
	keyFile := filepath.Join(t.TempDir(), "api-key")
	if err := os.WriteFile(keyFile, []byte("sk-test-key\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Tunnel.Enabled = true
		cfg.Tunnel.Binary = writeFakeTunnel(t, "exec sleep 300\n")
		cfg.Tunnel.ControlPlaneTunnelID = "tunnel_original"
		cfg.Tunnel.ControlPlaneAPIKeyFile = keyFile
		if mutate != nil {
			mutate(cfg)
		}
	})
	d.verifyAppPeerForTests = func(int) error { return nil }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("daemon.Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("daemon did not shut down")
		}
	})
	waitForPath(t, d.Config().HostSocket)
	return d, keyFile
}

func tunnelIPCCall[T any](t *testing.T, client *hostipc.Client, ctx context.Context, method string, params any) T {
	t.Helper()
	var out T
	if err := client.Call(ctx, method, params, &out); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return out
}

// TestTunnelConfigureSwitchesOnlyTheChild proves the operator switch:
//   - the daemon keeps running (same PID, same Host IPC connection),
//   - the tunnel-client child is replaced and inherits the new target,
//   - the durable override is written 0600 and wins on the next daemon start,
//   - a non-app peer and an insecure key file are refused.
func TestTunnelConfigureSwitchesOnlyTheChild(t *testing.T) {
	d, keyFile := tunnelIPCTestDaemon(t, nil)
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp)

	before := tunnelIPCCall[tunnelStatusResult](t, app, ctx, hostipc.MethodTunnelStatus, nil)
	if before.Source != tunnelSourceLaunchd {
		t.Fatalf("initial source = %q, want %q", before.Source, tunnelSourceLaunchd)
	}
	if before.TunnelID != "tunnel_original" {
		t.Fatalf("initial tunnel_id = %q, want tunnel_original", before.TunnelID)
	}
	if before.PID == 0 {
		t.Fatalf("initial status has no child pid: %+v", before)
	}
	daemonPID := os.Getpid() // the daemon runs in this process

	switched := tunnelIPCCall[tunnelStatusResult](t, app, ctx, hostipc.MethodTunnelConfigure,
		tunnelConfigureParams{TunnelID: "tunnel_switched", APIKeyFile: keyFile})
	// Start reports the child as restarting until it is running.
	deadline := time.Now().Add(5 * time.Second)
	for switched.State != TunnelRunning && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		switched = tunnelIPCCall[tunnelStatusResult](t, app, ctx, hostipc.MethodTunnelStatus, nil)
	}
	if switched.TunnelID != "tunnel_switched" || switched.Source != tunnelSourceOverride {
		t.Fatalf("configured status = %+v, want tunnel_switched from the override", switched)
	}
	if switched.State != TunnelRunning {
		t.Fatalf("tunnel state after switch = %q, want running", switched.State)
	}
	if switched.PID == 0 || switched.PID == before.PID {
		t.Fatalf("child pid %d, before %d: the tunnel-client child must be replaced", switched.PID, before.PID)
	}
	// The old child is gone: the supervisor stopped it before starting the new one.
	if processAlive(before.PID) {
		t.Fatalf("previous tunnel-client pid %d still exists", before.PID)
	}
	// The daemon itself never restarted.
	if os.Getpid() != daemonPID {
		t.Fatal("daemon pid changed: a tunnel switch must not restart the daemon")
	}
	// The same authenticated connection still serves requests.
	after := tunnelIPCCall[tunnelStatusResult](t, app, ctx, hostipc.MethodTunnelStatus, nil)
	if after.TunnelID != "tunnel_switched" {
		t.Fatalf("status after switch = %+v, want the new target", after)
	}

	// Durable override: 0600, parseable, and authoritative on the next start.
	path := tunnelOverridePath(d.Config().DataDir)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("override file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("override mode = %04o, want 0600", perm)
		}
	}
	var ov tunnelOverride
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read override: %v", err)
	}
	if err := json.Unmarshal(body, &ov); err != nil {
		t.Fatalf("parse override: %v", err)
	}
	if ov.TunnelID != "tunnel_switched" || ov.APIKeyFile != keyFile {
		t.Fatalf("override = %+v, want the switched target", ov)
	}

	// A daemon built with the launchd default but the same data dir adopts the
	// override: the switch survives a daemon restart without touching the plist.
	restarted := testDaemon(t, func(cfg *Config) {
		cfg.DataDir = d.Config().DataDir
		cfg.Tunnel.ControlPlaneTunnelID = "tunnel_from_launchd"
		cfg.Tunnel.ControlPlaneAPIKeyFile = keyFile
	})
	if id, _, _ := restarted.tunnelTarget(); id != "tunnel_switched" {
		t.Fatalf("restarted tunnel target = %q, want tunnel_switched", id)
	}
	if got := restarted.tunnelSourceName(); got != tunnelSourceOverride {
		t.Fatalf("restarted source = %q, want override", got)
	}

	// Diagnostics (unsigned local tooling) may not reconfigure the tunnel.
	diagnostics, dctx := credentialIPCTestDial(t, d, hostipc.RoleDiagnostics)
	var raw json.RawMessage
	err = diagnostics.Call(dctx, hostipc.MethodTunnelConfigure,
		tunnelConfigureParams{TunnelID: "tunnel_unsigned", APIKeyFile: keyFile}, &raw)
	// The frozen method table refuses a non-app role before the handler runs.
	credentialIPCRequireError(t, err, hostipc.CodeRoleForbidden, "role_forbidden")

	// A world-readable key file is refused and the live target is unchanged.
	insecure := filepath.Join(t.TempDir(), "loose-key")
	if err := os.WriteFile(insecure, []byte("sk-loose\n"), 0o644); err != nil {
		t.Fatalf("write insecure key: %v", err)
	}
	err = app.Call(ctx, hostipc.MethodTunnelConfigure,
		tunnelConfigureParams{TunnelID: "tunnel_loose", APIKeyFile: insecure}, &raw)
	var ipcErr *hostipc.Error
	if !errors.As(err, &ipcErr) || ipcErr.Data == nil || ipcErr.Data.Reason != "tunnel_target_refused" {
		t.Fatalf("insecure key file: err = %v, want tunnel_target_refused", err)
	}
	final := tunnelIPCCall[tunnelStatusResult](t, app, ctx, hostipc.MethodTunnelStatus, nil)
	if final.TunnelID != "tunnel_switched" {
		t.Fatalf("refused switch changed the target: %+v", final)
	}
}

// TestTunnelConfigureRejectsMalformedTargets locks the shape checks that keep a
// caller-supplied tunnel id from becoming an arbitrary argv element.
func TestTunnelConfigureRejectsMalformedTargets(t *testing.T) {
	cases := []struct {
		name string
		id   string
	}{
		{"empty", ""},
		{"whitespace", "tunnel two"},
		{"flag-like", "--control-plane.base-url=https://evil.example"},
	}
	keyFile := filepath.Join(t.TempDir(), "api-key")
	if err := os.WriteFile(keyFile, []byte("sk-test\n"), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateTunnelID(tc.id); err == nil {
				t.Fatalf("validateTunnelID(%q) accepted an invalid id", tc.id)
			}
		})
	}
	if err := validateTunnelID("tunnel_6ace4001a774819190343c58e84f70c0"); err != nil {
		t.Fatalf("validateTunnelID refused a real tunnel id: %v", err)
	}
	if err := validateTunnelAPIKeyFile(keyFile); err != nil {
		t.Fatalf("validateTunnelAPIKeyFile refused a 0600 file: %v", err)
	}
	if err := validateTunnelAPIKeyFile("relative/key"); err == nil {
		t.Fatal("validateTunnelAPIKeyFile accepted a relative path")
	}
}

// TestTunnelMethodTable keeps the Go method table and the machine-readable
// schema in agreement, mirroring TestCredentialMethodTable.
func TestTunnelMethodTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "hostipc", "v1", "methods.json"))
	if err != nil {
		t.Fatalf("read methods schema: %v", err)
	}
	var schema struct {
		Methods []struct {
			Name      string   `json:"name"`
			Direction string   `json:"direction"`
			Roles     []string `json:"roles"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("parse methods schema: %v", err)
	}
	for _, name := range []string{hostipc.MethodTunnelStatus, hostipc.MethodTunnelConfigure} {
		t.Run(name, func(t *testing.T) {
			spec, ok := hostipc.LookupMethod(name)
			if !ok || spec.Direction != hostipc.AppToDaemon || len(spec.Roles) != 1 || spec.Roles[0] != hostipc.RoleApp || !spec.Implemented {
				t.Fatalf("method spec = %+v (exists=%v), want implemented app-only app_to_daemon", spec, ok)
			}
			matches := 0
			for _, row := range schema.Methods {
				if row.Name != name {
					continue
				}
				matches++
				if row.Direction != string(spec.Direction) || len(row.Roles) != 1 || row.Roles[0] != string(hostipc.RoleApp) {
					t.Fatalf("schema method = %+v, disagrees with Go method table", row)
				}
			}
			if matches != 1 {
				t.Fatalf("schema contains %d rows for %s, want exactly one", matches, name)
			}
		})
	}
}

// TestTunnelOverrideMalformedFallsBackToLaunchd: a corrupt or unusable override must never stop the
// daemon or silently disable the tunnel — startup keeps the launchd environment in effect.
func TestTunnelOverrideMalformedFallsBackToLaunchd(t *testing.T) {
	cases := map[string]string{
		"not-json":        "{not json",
		"empty-tunnel-id": `{"tunnel_id":"","api_key_file":"/tmp/key"}`,
		"missing-key":     `{"tunnel_id":"tunnel_broken"}`,
		"relative-key":    `{"tunnel_id":"tunnel_broken","api_key_file":"relative/key"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			keyFile := filepath.Join(t.TempDir(), "api-key")
			if err := os.WriteFile(keyFile, []byte("sk-test\n"), 0o600); err != nil {
				t.Fatalf("write key file: %v", err)
			}
			d := testDaemon(t, func(cfg *Config) {
				cfg.Tunnel.ControlPlaneTunnelID = "tunnel_from_launchd"
				cfg.Tunnel.ControlPlaneAPIKeyFile = keyFile
			})
			if err := os.MkdirAll(d.Config().DataDir, 0o700); err != nil {
				t.Fatalf("data dir: %v", err)
			}
			if err := os.WriteFile(tunnelOverridePath(d.Config().DataDir), []byte(body), 0o600); err != nil {
				t.Fatalf("write override: %v", err)
			}
			retry := testDaemon(t, func(cfg *Config) {
				cfg.DataDir = d.Config().DataDir
				cfg.Tunnel.ControlPlaneTunnelID = "tunnel_from_launchd"
				cfg.Tunnel.ControlPlaneAPIKeyFile = keyFile
			})
			if id, _, _ := retry.tunnelTarget(); id != "tunnel_from_launchd" {
				t.Fatalf("tunnel target = %q, want the launchd value", id)
			}
			if got := retry.tunnelSourceName(); got != tunnelSourceLaunchd {
				t.Fatalf("source = %q, want launchd", got)
			}
		})
	}
}

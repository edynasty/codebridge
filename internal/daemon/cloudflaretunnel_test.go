package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func writeFakeCloudflared(t *testing.T, dir, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell fake cloudflared helper is unix-only")
	}
	path := filepath.Join(dir, "fake-cloudflared")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write fake cloudflared: %v", err)
	}
	return path
}

func waitForCFStatus(t *testing.T, d *Daemon, timeout time.Duration, pred func(CloudflareTunnelStatus) bool) CloudflareTunnelStatus {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		st := d.CloudflareTunnelStatus()
		if pred(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for cloudflare status; last=%+v", st)
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func TestCloudflareQuickTunnelLifecycleAndEmbeddedHubSync(t *testing.T) {
	d := startDaemon(t, nil)
	d.verifyAppPeerForTests = func(int) error { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Enable Embedded HTTP MCP on ephemeral loopback port.
	emb, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil || !emb.Running {
		t.Fatalf("ConfigureEmbeddedHub: st=%+v err=%v", emb, err)
	}

	argsRecord := filepath.Join(t.TempDir(), "args.txt")
	fakeBin := writeFakeCloudflared(t, t.TempDir(), `
printf "%s\n" "$@" > "`+argsRecord+`"
echo "2026-12-17T00:00:00Z INF +------------------------------------------------------------+" >&2
echo "2026-12-17T00:00:00Z INF |  https://alpha-demo-42.trycloudflare.com                   |" >&2
echo "2026-12-17T00:00:00Z INF +------------------------------------------------------------+" >&2
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app: %v", err)
	}
	defer app.Close()

	var configured CloudflareTunnelStatus
	if herr := app.Call(ctx, hostipc.MethodHubCloudflareConfigure, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeQuick,
		BinaryPath: fakeBin,
	}, &configured); herr != nil {
		t.Fatalf("hub.cloudflare_configure quick: %v", herr)
	}
	if !configured.Enabled || configured.Mode != CFModeQuick || !configured.BinaryFound {
		t.Fatalf("unexpected initial configured status: %+v", configured)
	}

	running := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.DetectedURL == "https://alpha-demo-42.trycloudflare.com"
	})
	if running.EffectiveURL != "https://alpha-demo-42.trycloudflare.com" {
		t.Fatalf("effective_url = %q, want detected quick URL", running.EffectiveURL)
	}
	if running.PID <= 0 {
		t.Fatalf("expected live child PID, got %+v", running)
	}
	wantTarget := "http://" + emb.EffectiveAddr
	if running.TargetURL != wantTarget {
		t.Fatalf("target_url = %q, want %q", running.TargetURL, wantTarget)
	}
	gotArgs, err := os.ReadFile(argsRecord)
	if err != nil {
		t.Fatalf("read recorded args: %v", err)
	}
	if !strings.Contains(string(gotArgs), "--url\n"+wantTarget) {
		t.Fatalf("fake cloudflared args = %q, want --url %s", string(gotArgs), wantTarget)
	}

	// Stopping Embedded Hub pauses CF Tunnel cleanly into waiting_for_hub.
	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{Enabled: false}); err != nil {
		t.Fatalf("disable embedded hub: %v", err)
	}
	waiting := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateWaitingForHub && st.PID == 0
	})
	if waiting.EffectiveURL != "" || waiting.DetectedURL != "" {
		t.Fatalf("waiting state should clear live URLs: %+v", waiting)
	}

	// Re-enabling Embedded Hub resumes CF Tunnel targeting the new loopback port.
	emb2, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil || !emb2.Running {
		t.Fatalf("re-enable embedded hub: st=%+v err=%v", emb2, err)
	}
	resumed := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.TargetURL == "http://"+emb2.EffectiveAddr
	})
	if resumed.EffectiveURL != "https://alpha-demo-42.trycloudflare.com" {
		t.Fatalf("resumed effective_url = %q", resumed.EffectiveURL)
	}

	// Disabling CF Tunnel stops child and persists enabled=false.
	var stopped CloudflareTunnelStatus
	if herr := app.Call(ctx, hostipc.MethodHubCloudflareConfigure, CloudflareTunnelConfig{
		Enabled:    false,
		Mode:       CFModeQuick,
		BinaryPath: fakeBin,
	}, &stopped); herr != nil {
		t.Fatalf("disable cloudflare tunnel: %v", herr)
	}
	if stopped.Enabled || stopped.State != CFStateStopped || stopped.PID != 0 {
		t.Fatalf("expected clean stop, got %+v", stopped)
	}
}

func TestCloudflareNamedTunnelEnvOnlySecretAndAuthGates(t *testing.T) {
	d := startDaemon(t, nil)
	d.verifyAppPeerForTests = func(int) error { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Auth gate: diagnostics role cannot call hub.cloudflare_status.
	diag, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleDiagnostics,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial diag: %v", err)
	}
	defer diag.Close()
	if herr := diag.Call(ctx, hostipc.MethodHubCloudflareStatus, nil, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics hub.cloudflare_status = %v, want role_forbidden", herr)
	}

	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}

	secretToken := "eyJhIjoiY2YtdGVzdC1zZWNyZXQtdG9rZW4ifQ=="
	envRecord := filepath.Join(t.TempDir(), "env-and-args.txt")
	fakeBin := writeFakeCloudflared(t, t.TempDir(), `
printf "ARGS=%s\nENV=%s\n" "$*" "$TUNNEL_TOKEN" > "`+envRecord+`"
echo "2026-12-17T00:00:00Z INF Registered tunnel connection connIndex=0" >&2
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)

	// World-readable token file must be rejected fail-closed.
	badTokenFile := filepath.Join(t.TempDir(), "world-readable-token")
	if err := os.WriteFile(badTokenFile, []byte(secretToken), 0o644); err != nil {
		t.Fatalf("write bad token: %v", err)
	}
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "https://mcp.example.com",
		TokenFile:  badTokenFile,
		BinaryPath: fakeBin,
	}); err == nil {
		t.Fatal("expected world-readable token file to be rejected")
	}

	// Non-https public_url must be rejected.
	goodTokenFile := filepath.Join(d.Config().DataDir, "private", cloudflareTokenFilename)
	if err := os.MkdirAll(filepath.Dir(goodTokenFile), 0o700); err != nil {
		t.Fatalf("mkdir private: %v", err)
	}
	if err := os.WriteFile(goodTokenFile, []byte(secretToken+"\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "http://insecure.example.com",
		TokenFile:  goodTokenFile,
		BinaryPath: fakeBin,
	}); err == nil {
		t.Fatal("expected non-https public_url to be rejected")
	}

	// Valid 0600 token file + https public_url starts Named Tunnel and injects token ONLY via TUNNEL_TOKEN env.
	st, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "https://mcp.example.com/",
		TokenFile:  goodTokenFile,
		BinaryPath: fakeBin,
	})
	if err != nil {
		t.Fatalf("ConfigureCloudflareTunnel named: %v", err)
	}
	if !st.HasToken || st.PublicURL != "https://mcp.example.com" {
		t.Fatalf("unexpected named status: %+v", st)
	}

	running := waitForCFStatus(t, d, 5*time.Second, func(s CloudflareTunnelStatus) bool {
		return s.State == CFStateRunning
	})
	if running.EffectiveURL != "https://mcp.example.com" {
		t.Fatalf("effective_url = %q, want https://mcp.example.com", running.EffectiveURL)
	}

	// Verify token was passed via TUNNEL_TOKEN env and NEVER in argv.
	recorded, err := os.ReadFile(envRecord)
	if err != nil {
		t.Fatalf("read env record: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(recorded)), "\n")
	if len(lines) < 2 {
		t.Fatalf("unexpected env record: %q", string(recorded))
	}
	if strings.Contains(lines[0], secretToken) {
		t.Fatalf("secret token leaked into argv: %q", lines[0])
	}
	if lines[1] != "ENV="+secretToken {
		t.Fatalf("TUNNEL_TOKEN env = %q, want ENV=%s", lines[1], secretToken)
	}

	// Verify neither status JSON nor persisted cloudflare-tunnel.json leaks the token.
	statusJSON, _ := json.Marshal(running)
	if strings.Contains(string(statusJSON), secretToken) {
		t.Fatalf("status JSON leaked secret token: %s", string(statusJSON))
	}
	cfgBytes, err := os.ReadFile(cloudflareConfigPath(d.Config().DataDir))
	if err != nil {
		t.Fatalf("read persisted config: %v", err)
	}
	if strings.Contains(string(cfgBytes), secretToken) {
		t.Fatalf("persisted cloudflare-tunnel.json leaked secret token: %s", string(cfgBytes))
	}

	// Cleanly stop before test exits.
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    false,
		Mode:       CFModeNamed,
		PublicURL:  "https://mcp.example.com",
		TokenFile:  goodTokenFile,
		BinaryPath: fakeBin,
	}); err != nil {
		t.Fatalf("stop named tunnel: %v", err)
	}
}

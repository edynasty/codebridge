package daemon

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func TestNetworkChangeDetector(t *testing.T) {
	det := newNetworkChangeDetector(2*time.Second, 10*time.Second, 15*time.Second)
	t0 := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

	// 1. Initial baseline must never trigger a spurious reconnect.
	if reason, ok := det.Observe("en0=192.168.1.10", t0); ok || reason != "" {
		t.Fatalf("baseline triggered: reason=%q ok=%v", reason, ok)
	}
	if reason, ok := det.Observe("en0=192.168.1.10", t0.Add(3*time.Second)); ok {
		t.Fatalf("unchanged fingerprint triggered: reason=%q", reason)
	}

	// 2. Switching Wi-Fi (IP change) debounces 2s before firing.
	t1 := t0.Add(6 * time.Second)
	if _, ok := det.Observe("en0=10.0.0.42", t1); ok {
		t.Fatal("should wait for debounce before triggering")
	}
	if reason, ok := det.Observe("en0=10.0.0.42", t1.Add(2*time.Second)); !ok || reason != "network_change" {
		t.Fatalf("expected network_change after debounce, got reason=%q ok=%v", reason, ok)
	}

	// 3. Cooldown prevents immediate re-trigger on rapid Wi-Fi flap.
	t2 := t1.Add(4 * time.Second)
	if _, ok := det.Observe("en0=172.16.0.9", t2); ok {
		t.Fatal("cooldown should suppress immediate flap")
	}
	if _, ok := det.Observe("en0=172.16.0.9", t2.Add(3*time.Second)); ok {
		t.Fatal("still within 10s cooldown")
	}
	// Once cooldown elapses, the settled new network triggers cleanly.
	if reason, ok := det.Observe("en0=172.16.0.9", t1.Add(13*time.Second)); !ok || reason != "network_change" {
		t.Fatalf("expected network_change after cooldown, got reason=%q ok=%v", reason, ok)
	}

	// 4. Going offline never triggers; returning online (even with same IP) triggers after debounce.
	t3 := t1.Add(30 * time.Second)
	if _, ok := det.Observe("", t3); ok {
		t.Fatal("going offline must not trigger reconnect")
	}
	if _, ok := det.Observe("en0=172.16.0.9", t3.Add(3*time.Second)); ok {
		t.Fatal("return online should debounce first")
	}
	if reason, ok := det.Observe("en0=172.16.0.9", t3.Add(5*time.Second)); !ok || reason != "network_change" {
		t.Fatalf("expected network_change on offline->online recovery, got reason=%q ok=%v", reason, ok)
	}

	// 5. System sleep/wake jump (>15s wall-clock jump) triggers "wake" even with identical IP.
	tWake := t3.Add(45 * time.Second)
	if _, ok := det.Observe("en0=172.16.0.9", tWake); ok {
		t.Fatal("wake should debounce before firing")
	}
	if reason, ok := det.Observe("en0=172.16.0.9", tWake.Add(2*time.Second)); !ok || reason != "wake" {
		t.Fatalf("expected wake reconnect after sleep jump, got reason=%q ok=%v", reason, ok)
	}
}

func TestTunnelSupervisorDisconnectAndRecoveryFromLogs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}
	signalDir := t.TempDir()
	recoverFlag := filepath.Join(signalDir, "recover")
	fakeBin := writeFakeTunnel(t, `
echo "2026/12/18 08:00:00 INFO tunnel metadata fetched tunnel_id=tun_test" >&2
sleep 0.15
echo '2026/12/18 08:00:01 WARN poll failed; backing off error="controlplane client: poll transport failed (network_error)" retry_in_ms=1000' >&2
while [ ! -f "`+recoverFlag+`" ]; do sleep 0.05; done
echo "2026/12/18 08:00:05 INFO poller recovered; polling operational" >&2
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)

	cfg := testConfig(t)
	cfg.Tunnel.Enabled = true
	cfg.Tunnel.Binary = fakeBin
	sup := NewTunnelSupervisor(cfg, "secret-token", testLogger())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sup.Start(ctx)
	defer sup.Stop()

	waitUntil(t, 4*time.Second, func() bool {
		h := sup.Health()
		return h.State == TunnelRestarting && strings.Contains(h.LastError, "network_error")
	}, "tunnel should downgrade to restarting on poll network_error")

	if err := os.WriteFile(recoverFlag, []byte("ok"), 0o600); err != nil {
		t.Fatalf("write recover flag: %v", err)
	}

	waitUntil(t, 4*time.Second, func() bool {
		h := sup.Health()
		return h.State == TunnelRunning && h.LastError == ""
	}, "tunnel should return to running after poller recovered")
}

func TestCloudflareQuickTunnelDisconnectAndExpiredAutoRecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}
	d := startDaemon(t, nil)
	d.cfTunnel.initialBackoff = 120 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}

	stateDir := t.TempDir()
	counterFile := filepath.Join(stateDir, "count")
	recoverFlag := filepath.Join(stateDir, "recover")
	expireFlag := filepath.Join(stateDir, "expire")
	fakeBin := writeFakeCloudflared(t, stateDir, `
COUNT=0
if [ -f "`+counterFile+`" ]; then COUNT=$(cat "`+counterFile+`"); fi
COUNT=$((COUNT + 1))
echo "$COUNT" > "`+counterFile+`"
if [ "$COUNT" -eq 1 ]; then
  echo "2026-12-18T00:00:00Z INF |  https://first-wifi-tunnel.trycloudflare.com  |" >&2
  echo "2026-12-18T00:00:01Z INF Registered tunnel connection connIndex=0" >&2
  sleep 0.15
  echo '2026-12-18T00:00:02Z ERR Failed to dial a quic connection error="timeout"' >&2
  while [ ! -f "`+recoverFlag+`" ]; do sleep 0.05; done
  echo "2026-12-18T00:00:03Z INF Registered tunnel connection connIndex=0" >&2
  while [ ! -f "`+expireFlag+`" ]; do sleep 0.05; done
  echo '2026-12-18T00:00:04Z ERR Register tunnel error from server side error="Unauthorized: Tunnel not found" connIndex=0' >&2
  trap 'exit 0' TERM INT
  sleep 30 &
  wait $!
else
  echo "2026-12-18T00:00:06Z INF |  https://fresh-after-wifi-switch.trycloudflare.com  |" >&2
  echo "2026-12-18T00:00:07Z INF Registered tunnel connection connIndex=0" >&2
  trap 'exit 0' TERM INT
  sleep 30 &
  wait $!
fi
`)

	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeQuick,
		BinaryPath: fakeBin,
	}); err != nil {
		t.Fatalf("configure cloudflare quick tunnel: %v", err)
	}

	// 1. Transient QUIC dial error downgrades running -> backoff and clears effective_url.
	stBackoff := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateBackoff && st.EffectiveURL == "" && st.LastError != ""
	})
	firstPID := stBackoff.PID

	// 2. Registered tunnel connection restores running with the original URL.
	if err := os.WriteFile(recoverFlag, []byte("1"), 0o600); err != nil {
		t.Fatalf("write recover flag: %v", err)
	}
	waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.EffectiveURL == "https://first-wifi-tunnel.trycloudflare.com"
	})

	// 3. Permanent Quick Tunnel expiration ("Unauthorized: Tunnel not found") auto-recycles cloudflared to a fresh URL.
	if err := os.WriteFile(expireFlag, []byte("1"), 0o600); err != nil {
		t.Fatalf("write expire flag: %v", err)
	}
	recycled := waitForCFStatus(t, d, 6*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning &&
			st.EffectiveURL == "https://fresh-after-wifi-switch.trycloudflare.com" &&
			st.PID > 0 && st.PID != firstPID
	})
	if recycled.LastError != "" {
		t.Fatalf("expected cleared last_error after recycle, got %+v", recycled)
	}
}

func TestHostIPCHubReconnectAndCoalescing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}
	fakeTunnel := writeFakeTunnel(t, "trap 'exit 0' TERM INT\nsleep 30 &\nwait $!\n")
	d := startDaemon(t, func(cfg *Config) {
		cfg.Tunnel.Enabled = true
		cfg.Tunnel.Binary = fakeTunnel
	})
	d.verifyAppPeerForTests = func(int) error { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Auth gate: diagnostics role cannot call hub.reconnect.
	diag, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleDiagnostics,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial diag: %v", err)
	}
	defer diag.Close()
	if herr := diag.Call(ctx, hostipc.MethodHubReconnect, ChannelsReconnectRequest{Targets: []string{"all"}}, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics hub.reconnect = %v, want role_forbidden", herr)
	}

	// Enable Embedded Hub + fake Cloudflare Tunnel so both tunnel & cloudflare are active.
	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}
	fakeCF := writeFakeCloudflared(t, t.TempDir(), `
echo "2026-12-18T00:00:00Z INF |  https://reconnect-demo.trycloudflare.com  |" >&2
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)
	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeQuick,
		BinaryPath: fakeCF,
	}); err != nil {
		t.Fatalf("configure cloudflare: %v", err)
	}

	waitUntil(t, 5*time.Second, func() bool {
		return d.tunnelStatus().PID > 0 && d.CloudflareTunnelStatus().State == CFStateRunning
	}, "initial tunnel and cloudflare running")

	beforeTunnelPID := d.tunnelStatus().PID
	beforeCFPID := d.CloudflareTunnelStatus().PID

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app: %v", err)
	}
	defer app.Close()

	// Manual reconnect replaces both tunnel-client and cloudflared PIDs while skipping unconfigured hub_link.
	var res ChannelsReconnectResult
	if herr := app.Call(ctx, hostipc.MethodHubReconnect, ChannelsReconnectRequest{
		Targets: []string{"all"},
		Reason:  "manual",
	}, &res); herr != nil {
		t.Fatalf("hub.reconnect manual: %v", herr)
	}
	if len(res.Reconnected) != 2 || res.Reconnected[0] != "cloudflare" || res.Reconnected[1] != "tunnel" {
		t.Fatalf("reconnected = %v, want [cloudflare tunnel]", res.Reconnected)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != "hub_link" {
		t.Fatalf("skipped = %v, want [hub_link]", res.Skipped)
	}

	waitUntil(t, 5*time.Second, func() bool {
		tPID := d.tunnelStatus().PID
		cf := d.CloudflareTunnelStatus()
		return tPID > 0 && tPID != beforeTunnelPID && cf.PID > 0 && cf.PID != beforeCFPID && cf.State == CFStateRunning
	}, "both tunnel and cloudflare should run with fresh PIDs after reconnect")

	// Automatic reconnects within coalesce window are deduplicated.
	var auto1, auto2 ChannelsReconnectResult
	if herr := app.Call(ctx, hostipc.MethodHubReconnect, ChannelsReconnectRequest{
		Targets: []string{"all"},
		Reason:  "network_change",
	}, &auto1); herr != nil {
		t.Fatalf("first auto reconnect: %v", herr)
	}
	if len(auto1.Reconnected) != 2 {
		t.Fatalf("first auto reconnect expected 2 reconnected channels, got %+v", auto1)
	}
	if herr := app.Call(ctx, hostipc.MethodHubReconnect, ChannelsReconnectRequest{
		Targets: []string{"all"},
		Reason:  "network_change",
	}, &auto2); herr != nil {
		t.Fatalf("second coalesced auto reconnect: %v", herr)
	}
	if len(auto2.Reconnected) != 0 {
		t.Fatalf("expected duplicate auto reconnect to be coalesced, got %+v", auto2)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if pred() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting: %s", desc)
		}
		time.Sleep(40 * time.Millisecond)
	}
}

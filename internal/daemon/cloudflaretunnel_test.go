package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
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

func TestCloudflareNamedTunnelWatchdogAutoReconnectsOnStuckBackoffAndHTTP2Fallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}
	d := startDaemon(t, nil)
	d.cfTunnel.initialBackoff = 80 * time.Millisecond
	d.cfTunnel.maxBackoff = 200 * time.Millisecond
	d.cfTunnel.healthCheckInterval = 50 * time.Millisecond
	d.cfTunnel.backoffRecycleDelay = 220 * time.Millisecond
	d.cfTunnel.startupTimeout = 450 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}

	tokenFile := filepath.Join(d.Config().DataDir, "private", cloudflareTokenFilename)
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		t.Fatalf("mkdir private: %v", err)
	}
	if err := os.WriteFile(tokenFile, []byte("eyJ0ZXN0IjoidG9rZW4ifQ==\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	stateDir := t.TempDir()
	counterFile := filepath.Join(stateDir, "count")
	protoLog := filepath.Join(stateDir, "protos.txt")
	fakeBin := writeFakeCloudflared(t, stateDir, `
COUNT=0
if [ -f "`+counterFile+`" ]; then COUNT=$(cat "`+counterFile+`"); fi
COUNT=$((COUNT + 1))
echo "$COUNT" > "`+counterFile+`"
printf "%s:%s\n" "$COUNT" "${TUNNEL_TRANSPORT_PROTOCOL:-auto}" >> "`+protoLog+`"
echo "2026-12-18T00:00:00Z INF Starting tunnel tunnelID=test-tunnel" >&2
if [ "$COUNT" -eq 1 ]; then
  echo "2026-12-18T00:00:00Z INF Initial protocol quic" >&2
  echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=0 protocol=quic" >&2
  sleep 0.12
  echo '2026-12-18T00:00:01Z ERR Failed to serve quic connection error="timeout" connIndex=0' >&2
  # Stay wedged forever (never exits on its own) until watchdog recycles us.
  trap 'exit 0' TERM INT
  sleep 30 &
  wait $!
elif [ "$COUNT" -eq 2 ]; then
  echo "2026-12-18T00:00:02Z INF Initial protocol quic" >&2
  echo '2026-12-18T00:00:02Z ERR Failed to dial a quic connection error="UDP 7844 blocked"' >&2
  # Never connects on QUIC; watchdog must recycle and trigger HTTP/2 fallback.
  trap 'exit 0' TERM INT
  sleep 30 &
  wait $!
else
  echo "2026-12-18T00:00:03Z INF Initial protocol http2" >&2
  echo "2026-12-18T00:00:03Z INF Registered tunnel connection connIndex=0 protocol=http2" >&2
  trap 'exit 0' TERM INT
  sleep 30 &
  wait $!
fi
`)

	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "https://cb.example.com",
		TokenFile:  tokenFile,
		BinaryPath: fakeBin,
	}); err != nil {
		t.Fatalf("configure named tunnel: %v", err)
	}

	// Watchdog should recycle attempt 1 (wedged in backoff), recycle attempt 2 (QUIC dial failure),
	// and automatically recover on attempt 3 with HTTP/2 transport fallback.
	recovered := waitForCFStatus(t, d, 8*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.Protocol == "http2" && st.ReadyConnections >= 1
	})
	if recovered.EffectiveURL != "https://cb.example.com" {
		t.Fatalf("effective_url = %q, want https://cb.example.com", recovered.EffectiveURL)
	}
	if recovered.LastError != "" {
		t.Fatalf("expected cleared last_error after recovery, got %q", recovered.LastError)
	}
	protoBytes, err := os.ReadFile(protoLog)
	if err != nil {
		t.Fatalf("read proto log: %v", err)
	}
	if !strings.Contains(string(protoBytes), "1:auto\n") || !strings.Contains(string(protoBytes), "3:http2\n") {
		t.Fatalf("unexpected transport sequence:\n%s", string(protoBytes))
	}
}

func TestCloudflareNamedTunnelReadyMetricsAndPartialChurn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}

	var readyConns atomic.Int32
	readyConns.Store(4)
	metricsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		n := int(readyConns.Load())
		if n > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": 200, "readyConnections": n})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": 503, "readyConnections": 0})
	}))
	defer metricsSrv.Close()
	metricsAddr := metricsSrv.Listener.Addr().String()

	d := startDaemon(t, nil)
	d.cfTunnel.initialBackoff = 80 * time.Millisecond
	d.cfTunnel.healthCheckInterval = 50 * time.Millisecond
	d.cfTunnel.backoffRecycleDelay = 200 * time.Millisecond
	d.cfTunnel.startupTimeout = 2 * time.Second

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}

	tokenFile := filepath.Join(d.Config().DataDir, "private", cloudflareTokenFilename)
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		t.Fatalf("mkdir private: %v", err)
	}
	if err := os.WriteFile(tokenFile, []byte("eyJ0ZXN0IjoidG9rZW4ifQ==\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	stateDir := t.TempDir()
	counterFile := filepath.Join(stateDir, "count")
	churnFlag := filepath.Join(stateDir, "churn")
	fakeBin := writeFakeCloudflared(t, stateDir, `
COUNT=0
if [ -f "`+counterFile+`" ]; then COUNT=$(cat "`+counterFile+`"); fi
COUNT=$((COUNT + 1))
echo "$COUNT" > "`+counterFile+`"
echo "2026-12-18T00:00:00Z INF Starting tunnel tunnelID=test-metrics" >&2
echo "2026-12-18T00:00:00Z INF Starting metrics server on `+metricsAddr+`/metrics" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=0 protocol=quic" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=1 protocol=quic" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=2 protocol=quic" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=3 protocol=quic" >&2
if [ "$COUNT" -eq 1 ]; then
  while [ ! -f "`+churnFlag+`" ]; do sleep 0.03; done
  echo "2026-12-18T00:00:01Z INF Unregistered tunnel connection connIndex=2 event=0" >&2
fi
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)

	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "https://cb.example.com",
		TokenFile:  tokenFile,
		BinaryPath: fakeBin,
	}); err != nil {
		t.Fatalf("configure named tunnel: %v", err)
	}

	initial := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.ReadyConnections == 4 && st.PID > 0
	})
	firstPID := initial.PID

	// Single-connection churn while 3 other edge connections remain active must NOT falsely drop to backoff.
	if err := os.WriteFile(churnFlag, []byte("1"), 0o600); err != nil {
		t.Fatalf("write churn flag: %v", err)
	}
	time.Sleep(180 * time.Millisecond)
	afterChurn := d.CloudflareTunnelStatus()
	if afterChurn.State != CFStateRunning || afterChurn.PID != firstPID {
		t.Fatalf("single-connection churn should keep tunnel running on same PID; got %+v", afterChurn)
	}

	// Dropping /ready readyConnections to 0 must transition to backoff and, once prolonged past
	// backoffRecycleDelay, automatically recycle cloudflared onto a fresh PID.
	readyConns.Store(0)
	waitForCFStatus(t, d, 4*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateBackoff && st.ReadyConnections == 0
	})
	waitForCFStatus(t, d, 4*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.Restarts >= 1 && st.PID != firstPID
	})

	// Restore /ready healthy connections -> recycled child comes back live on a fresh PID.
	readyConns.Store(4)
	recovered := waitForCFStatus(t, d, 6*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.PID > 0 && st.PID != firstPID && st.ReadyConnections == 4
	})
	if recovered.LastError != "" {
		t.Fatalf("expected cleared last_error after /ready recovery, got %+v", recovered)
	}
}

func TestCloudflarePublicEdgeZombieProbeAutoReconnect(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture is unix-only")
	}

	// Verify pure HTTP response classification rules (strict zero-false-positive policy).
	cfHeaders := http.Header{"Cf-Ray": []string{"9123456789abcdef-LAX"}}
	if got := classifyCloudflarePublicProbeResponse(http.StatusOK, nil); got != cfPublicProbeHealthy {
		t.Fatalf("200 classification = %v, want healthy", got)
	}
	if got := classifyCloudflarePublicProbeResponse(530, nil); got != cfPublicProbeEdgeDown {
		t.Fatalf("530 classification = %v, want edgeDown", got)
	}
	if got := classifyCloudflarePublicProbeResponse(http.StatusBadGateway, cfHeaders); got != cfPublicProbeEdgeDown {
		t.Fatalf("502+Cf-Ray classification = %v, want edgeDown", got)
	}
	if got := classifyCloudflarePublicProbeResponse(http.StatusBadGateway, http.Header{}); got != cfPublicProbeInconclusive {
		t.Fatalf("non-Cloudflare 502 classification = %v, want inconclusive", got)
	}

	d := startDaemon(t, nil)
	d.cfTunnel.initialBackoff = 80 * time.Millisecond
	d.cfTunnel.healthCheckInterval = 50 * time.Millisecond
	d.cfTunnel.publicProbeWarmup = 50 * time.Millisecond
	d.cfTunnel.publicProbeInterval = 50 * time.Millisecond

	var edgeDown atomic.Bool
	edgeDown.Store(true)
	var probeCalls atomic.Int32
	d.cfTunnel.publicHealthProbeFn = func(_ context.Context, publicURL, localTargetURL string) cfPublicProbeOutcome {
		probeCalls.Add(1)
		if edgeDown.Load() {
			return cfPublicProbeEdgeDown
		}
		return cfPublicProbeHealthy
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if _, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	}); err != nil {
		t.Fatalf("enable embedded hub: %v", err)
	}

	tokenFile := filepath.Join(d.Config().DataDir, "private", cloudflareTokenFilename)
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		t.Fatalf("mkdir private: %v", err)
	}
	if err := os.WriteFile(tokenFile, []byte("eyJ0ZXN0IjoidG9rZW4ifQ==\n"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	stateDir := t.TempDir()
	counterFile := filepath.Join(stateDir, "count")
	fakeBin := writeFakeCloudflared(t, stateDir, `
COUNT=0
if [ -f "`+counterFile+`" ]; then COUNT=$(cat "`+counterFile+`"); fi
COUNT=$((COUNT + 1))
echo "$COUNT" > "`+counterFile+`"
echo "2026-12-18T00:00:00Z INF Starting tunnel tunnelID=test-zombie" >&2
echo "2026-12-18T00:00:00Z INF Registered tunnel connection connIndex=0 protocol=quic" >&2
trap 'exit 0' TERM INT
sleep 30 &
wait $!
`)

	if _, err := d.ConfigureCloudflareTunnel(ctx, CloudflareTunnelConfig{
		Enabled:    true,
		Mode:       CFModeNamed,
		PublicURL:  "https://cb.example.com",
		TokenFile:  tokenFile,
		BinaryPath: fakeBin,
	}); err != nil {
		t.Fatalf("configure named tunnel: %v", err)
	}

	initial := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.PID > 0
	})
	firstPID := initial.PID

	// Wait until consecutive edge-down probes recycle attempt 1 into a fresh PID.
	waitForCFStatus(t, d, 6*time.Second, func(st CloudflareTunnelStatus) bool {
		if st.PID > 0 && st.PID != firstPID {
			edgeDown.Store(false)
			return true
		}
		return false
	})

	recovered := waitForCFStatus(t, d, 5*time.Second, func(st CloudflareTunnelStatus) bool {
		return st.State == CFStateRunning && st.PID > 0 && st.PID != firstPID && st.LastError == ""
	})
	if probeCalls.Load() < 2 {
		t.Fatalf("expected >= 2 public edge probe calls, got %d", probeCalls.Load())
	}
	if recovered.EffectiveURL != "https://cb.example.com" {
		t.Fatalf("effective_url = %q, want https://cb.example.com", recovered.EffectiveURL)
	}
}

package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func TestCloudflareLatencyProbeOverHostIPCAndMetrics(t *testing.T) {
	d := startDaemon(t, nil)
	d.verifyAppPeerForTests = func(int) error { return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Auth gate: diagnostics role cannot invoke hub.cloudflare_probe.
	diag, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleDiagnostics,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial diagnostics: %v", err)
	}
	defer diag.Close()
	if herr := diag.Call(ctx, hostipc.MethodHubCloudflareProbe, nil, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics hub.cloudflare_probe = %v, want role_forbidden", herr)
	}

	// Start Embedded HTTP MCP server so local /healthz succeeds.
	emb, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil || !emb.Running {
		t.Fatalf("ConfigureEmbeddedHub: st=%+v err=%v", emb, err)
	}

	var publicHits atomic.Int32
	pubSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		hit := publicHits.Add(1)
		if hit == 1 {
			time.Sleep(12 * time.Millisecond)
		} else {
			time.Sleep(3 * time.Millisecond)
		}
		w.Header().Set("Cf-Ray", "8f9123456789abcd-LAX")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer pubSrv.Close()

	d.cfTunnel.mu.Lock()
	d.cfTunnel.latencyProbeClient = pubSrv.Client()
	d.cfTunnel.mu.Unlock()

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app: %v", err)
	}
	defer app.Close()

	var res CloudflareLatencyProbeResult
	if herr := app.Call(ctx, hostipc.MethodHubCloudflareProbe, CloudflareLatencyProbeRequest{
		PublicURL: pubSrv.URL,
		ProxyURL:  "http://alice:supersecret@127.0.0.1:7897",
		Samples:   3,
	}, &res); herr != nil {
		t.Fatalf("hub.cloudflare_probe: %v", herr)
	}

	if !res.OK || !res.LocalOK || !res.PublicOK {
		t.Fatalf("expected ok/local_ok/public_ok=true, got %+v", res)
	}
	if res.LocalStatus != http.StatusOK || res.LocalMS < 1 {
		t.Fatalf("unexpected local probe metrics: %+v", res)
	}
	if res.PublicStatus != http.StatusOK || len(res.PublicSamplesMS) != 3 {
		t.Fatalf("unexpected public probe samples: %+v", res)
	}
	if res.PublicColdMS < 1 || res.PublicWarmMS < 1 || res.PublicMinMS < 1 || res.PublicMaxMS < res.PublicMinMS {
		t.Fatalf("unexpected latency stats: %+v", res)
	}
	if res.CFRay != "8f9123456789abcd-LAX" || res.CFPOP != "LAX" {
		t.Fatalf("expected Cf-Ray POP LAX, got ray=%q pop=%q", res.CFRay, res.CFPOP)
	}
	if !res.UsedProxy || strings.Contains(res.ProxyURL, "supersecret") || !strings.Contains(res.ProxyURL, "127.0.0.1:7897") {
		t.Fatalf("proxy URL should be marked used and redacted, got used=%v proxy=%q", res.UsedProxy, res.ProxyURL)
	}
	if publicHits.Load() != 3 {
		t.Fatalf("expected 3 public /healthz requests, got %d", publicHits.Load())
	}
}

func TestCloudflareLatencyProbePublicFailureAndValidation(t *testing.T) {
	d := startDaemon(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Invalid public URL (http instead of https) must be rejected.
	if _, err := d.ProbeCloudflareLatency(ctx, CloudflareLatencyProbeRequest{
		PublicURL: "http://insecure.example.com",
	}); err == nil {
		t.Fatalf("expected error for non-https public_url")
	}

	// Invalid proxy URL must be rejected.
	if _, err := d.ProbeCloudflareLatency(ctx, CloudflareLatencyProbeRequest{
		PublicURL: "https://cb.example.com",
		ProxyURL:  "ftp://127.0.0.1:7897",
	}); err == nil {
		t.Fatalf("expected error for unsupported proxy_url scheme")
	}

	emb, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
	})
	if err != nil || !emb.Running {
		t.Fatalf("ConfigureEmbeddedHub: st=%+v err=%v", emb, err)
	}

	var hits atomic.Int32
	failingSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Cf-Ray", "9a00001-SJC")
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer failingSrv.Close()

	d.cfTunnel.mu.Lock()
	d.cfTunnel.latencyProbeClient = failingSrv.Client()
	d.cfTunnel.mu.Unlock()

	res, err := d.ProbeCloudflareLatency(ctx, CloudflareLatencyProbeRequest{
		PublicURL: failingSrv.URL,
		Samples:   3,
	})
	if err != nil {
		t.Fatalf("ProbeCloudflareLatency unexpected error: %v", err)
	}
	if res.OK || res.PublicOK || !res.LocalOK {
		t.Fatalf("expected local_ok=true public_ok=false ok=false, got %+v", res)
	}
	if res.PublicStatus != http.StatusBadGateway || !strings.Contains(res.PublicError, "502") {
		t.Fatalf("expected HTTP 502 error, got %+v", res)
	}
	if res.CFPOP != "SJC" {
		t.Fatalf("expected POP SJC even on 502, got %q", res.CFPOP)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected fast-abort after 1 failed attempt, got %d hits", hits.Load())
	}
}

func TestCloudflareLatencyHelpers(t *testing.T) {
	if got := parseCloudflareRayPOP("8f1234567890abcd-NRT"); got != "NRT" {
		t.Fatalf("parseCloudflareRayPOP NRT = %q", got)
	}
	if got := parseCloudflareRayPOP("8f1234567890abcd-hkg"); got != "HKG" {
		t.Fatalf("parseCloudflareRayPOP hkg = %q", got)
	}
	if got := parseCloudflareRayPOP("invalid"); got != "" {
		t.Fatalf("parseCloudflareRayPOP invalid = %q", got)
	}
	if got := medianInt64([]int64{300, 100, 200}); got != 200 {
		t.Fatalf("median odd = %d, want 200", got)
	}
	if got := medianInt64([]int64{400, 100}); got != 250 {
		t.Fatalf("median even = %d, want 250", got)
	}
}

package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/webui"
)

func TestDaemonWebUIListenAddressPolicy(t *testing.T) {
	allowed := []string{
		"127.0.0.1:8091",
		"localhost:8091",
		"[::1]:8091",
		"10.0.0.5:8091",
		"192.168.1.10:8091",
		"100.64.0.42:8091",
		"tailscale:8091",
		"Tailscale:8091",
	}
	for _, addr := range allowed {
		if err := validateWebUIListenAddr(addr, false); err != nil {
			t.Fatalf("expected %q allowed, got error: %v", addr, err)
		}
	}
	if err := validateWebUIListenAddr("tailscale:badport", false); err == nil {
		t.Fatal("expected tailscale:badport denied")
	}
	denied := []string{
		":8091",
		"0.0.0.0:8091",
		"[::]:8091",
		"8.8.8.8:8091",
		"example.com:8091",
	}
	for _, addr := range denied {
		if err := validateWebUIListenAddr(addr, false); err == nil {
			t.Fatalf("expected %q denied without -web-allow-remote", addr)
		}
		if addr != "example.com:8091" {
			if err := validateWebUIListenAddr(addr, true); err != nil {
				t.Fatalf("expected %q allowed with -web-allow-remote, got %v", addr, err)
			}
		}
	}
}

func TestDaemonEmbeddedWebUIFlow(t *testing.T) {
	dir := t.TempDir()
	runDir, err := os.MkdirTemp("", "cbw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runDir) })
	logPath := filepath.Join(dir, "codebridged.log")
	_ = os.WriteFile(logPath, []byte("level=INFO msg=\"daemon up\"\n"), 0o600)

	rtStore, err := OpenRuntimeStore(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	defer rtStore.Close()

	cfg := DefaultConfig()
	cfg.DataDir = dir
	cfg.RunDir = runDir
	cfg.LogFile = logPath
	cfg.MCPSocket = filepath.Join(runDir, "mcp.sock")
	cfg.HostSocket = filepath.Join(runDir, "hostipc.sock")
	cfg.Tunnel.Enabled = false
	cfg.Tunnel.TokenFile = filepath.Join(runDir, "tunnel-token")
	cfg.Tunnel.HealthSocket = filepath.Join(runDir, "tunnel-health.sock")
	cfg.Store = rtStore
	cfg.EmbeddedHub.ListenAddr = "127.0.0.1:0"
	cfg.EmbeddedHub.AcceptPeers = true
	cfg.WebUI.ListenAddr = "127.0.0.1:0"

	d, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d.disableNetWatchForTests = true

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- d.Run(ctx)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for d.WebUIAddr() == "" && time.Now().Before(deadline) {
		select {
		case err := <-done:
			cancel()
			t.Fatalf("daemon exited before web ui started: %v", err)
		default:
			time.Sleep(25 * time.Millisecond)
		}
	}
	addr := d.WebUIAddr()
	if addr == "" {
		cancel()
		t.Fatal("web ui did not start in time")
	}
	baseURL := "http://" + addr

	defer func() {
		cancel()
		<-done
	}()

	// Initial password file created with 0600 permissions.
	initPath := filepath.Join(dir, webui.InitialPasswordFile)
	info, err := os.Stat(initPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("initial password file mode=%v err=%v, want 0600", info.Mode().Perm(), err)
	}
	pwRaw, _ := os.ReadFile(initPath)
	pw := strings.TrimSpace(string(pwRaw))

	// Unauthenticated API blocked.
	resp, err := http.Get(baseURL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth /api/overview = %d, want 401", resp.StatusCode)
	}

	// Sign in.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	body, _ := json.Marshal(map[string]string{"password": pw})
	resp, err = client.Post(baseURL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var loginRes struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || loginRes.CSRFToken == "" {
		t.Fatalf("login failed: status=%d", resp.StatusCode)
	}

	// Overview returns live daemon + embedded hub state.
	resp, err = client.Get(baseURL + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	var ov map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&ov)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || ov["connected"] != true {
		t.Fatalf("overview failed: status=%d body=%+v", resp.StatusCode, ov)
	}

	// Update local host name & remark via Web UI.
	localID := d.localHostID()
	metaBody, _ := json.Marshal(map[string]string{
		"host_id": localID,
		"name":    "WebUI Local Node",
		"note":    "linux-test",
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/hub/embedded/host/update", bytes.NewReader(metaBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var metaRes map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&metaRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || metaRes["name"] != "WebUI Local Node" || metaRes["note"] != "linux-test" {
		t.Fatalf("host update failed: status=%d body=%+v", resp.StatusCode, metaRes)
	}

	// Grant and revoke a native files grant.
	grantBody, _ := json.Marshal(map[string]any{
		"caller_class": "remote_ai",
		"roots":        []string{dir},
		"actions":      []string{"read", "list"},
	})
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/permissions/files/grant", bytes.NewReader(grantBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var grantRes struct {
		GrantID string `json:"grant_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&grantRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || grantRes.GrantID == "" {
		t.Fatalf("files grant failed: status=%d res=%+v", resp.StatusCode, grantRes)
	}

	revBody, _ := json.Marshal(map[string]string{"grant_id": grantRes.GrantID})
	req, _ = http.NewRequest(http.MethodPost, baseURL+"/api/permissions/files/revoke", bytes.NewReader(revBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files revoke failed: status=%d", resp.StatusCode)
	}

	// Activity host_id filtering works end-to-end.
	resp, err = client.Get(baseURL + "/api/activity?host_id=" + localID + "&limit=10")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("activity host filter failed: status=%d", resp.StatusCode)
	}

	// Logs endpoint works.
	resp, err = client.Get(baseURL + "/api/logs")
	if err != nil {
		t.Fatal(err)
	}
	var logsOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&logsOut)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(logsOut["text"].(string), "daemon up") {
		t.Fatalf("logs failed: status=%d out=%+v", resp.StatusCode, logsOut)
	}
}

func TestResolveWebUIListenAddrTailscale(t *testing.T) {
	orig := listInterfaceAddrs
	t.Cleanup(func() { listInterfaceAddrs = orig })

	listInterfaceAddrs = func() ([]net.Addr, error) {
		_, lo, _ := net.ParseCIDR("127.0.0.1/8")
		_, lan, _ := net.ParseCIDR("10.0.0.85/24")
		_, ts6, _ := net.ParseCIDR("fd7a:115c:a1e0::6e2a:e65c/128")
		_, ts4, _ := net.ParseCIDR("100.64.0.42/32")
		return []net.Addr{lo, lan, ts6, ts4}, nil
	}
	got, err := resolveWebUIListenAddr("tailscale:8091")
	if err != nil {
		t.Fatalf("resolveWebUIListenAddr(tailscale:8091) err: %v", err)
	}
	if got != "100.64.0.42:8091" {
		t.Fatalf("resolveWebUIListenAddr = %q, want 100.64.0.42:8091", got)
	}

	gotPass, err := resolveWebUIListenAddr("127.0.0.1:8091")
	if err != nil || gotPass != "127.0.0.1:8091" {
		t.Fatalf("passthrough failed: got=%q err=%v", gotPass, err)
	}

	listInterfaceAddrs = func() ([]net.Addr, error) {
		_, lo, _ := net.ParseCIDR("127.0.0.1/8")
		_, lan, _ := net.ParseCIDR("192.168.1.5/24")
		return []net.Addr{lo, lan}, nil
	}
	if _, err := resolveWebUIListenAddr("tailscale:8091"); err == nil {
		t.Fatal("expected error when no Tailscale IPv4 interface is present")
	}
}

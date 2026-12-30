package webui

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/updater"
)

type fakeIPC struct {
	hubCalls     []map[string]any
	runtimeCalls []map[string]any
}

func (f *fakeIPC) Call(_ context.Context, method string, params any, out any) error {
	var payload any
	switch method {
	case hostipc.MethodHealth:
		payload = map[string]any{"status": "ok", "daemon_version": "0.4.4-test", "pid": 1234}
	case hostipc.MethodTunnelStatus:
		payload = map[string]any{"configured": false, "state": "not_configured"}
	case hostipc.MethodHubStatus:
		payload = map[string]any{"configured": true, "connected": true, "state": "connected", "hub_id": "hub_1", "host_id": "arm-free-1"}
	case hostipc.MethodHubEmbeddedStatus:
		payload = map[string]any{"enabled": true, "running": true, "accept_peers": true, "local_hub_id": "emb_1", "listen_addr": "127.0.0.1:8090"}
	case hostipc.MethodHubCloudflareStatus:
		payload = map[string]any{"enabled": true, "mode": "named", "state": "running", "public_url": "https://mcp.example.com", "ready_connections": 4}
	case hostipc.MethodHubCloudflareConfigure:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"enabled": m["enabled"], "mode": m["mode"], "state": "running", "public_url": m["public_url"], "token_file": m["token_file"], "has_token": m["token_file"] != ""}
	case hostipc.MethodHubCloudflareProbe:
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method})
		payload = map[string]any{"ok": true, "local_ok": true, "local_ms": 4, "public_ok": true, "public_warm_ms": 82, "cf_pop": "SIN"}
	case hostipc.MethodHubEmbeddedConfigure:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"enabled": m["enabled"], "running": m["enabled"], "oauth_username": m["oauth_username"]}
	case hostipc.MethodHubOAuthClientCreate:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"client": map[string]any{"client_id": "cb_oauth_1", "name": m["name"], "note": m["note"]}, "client_secret": "sec_once"}
	case hostipc.MethodHubOAuthClientUpdate:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"client": map[string]any{"client_id": m["client_id"], "name": m["name"], "note": m["note"]}}
	case hostipc.MethodHubOAuthClientDelete:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"deleted": true}
	case hostipc.MethodHubExportPackage:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		if outPath, ok := m["output_path"].(string); ok && outPath != "" {
			_ = os.WriteFile(outPath, []byte("PK\x03\x04fakezip"), 0o600)
		}
		payload = map[string]any{"kind": m["kind"], "sha256": "deadbeef", "file_count": 3, "version": "1.0.0"}
	case hostipc.MethodHubEmbeddedPeerEnroll:
		payload = map[string]any{"enrollment_code": "enr_test_once", "expires_at": "2026-12-26T12:00:00Z", "hub_id": "emb_1", "hub_url": "https://hub.example.com"}
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method})
	case hostipc.MethodHubEmbeddedPeerRevoke:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"revoked": true, "host_id": m["host_id"]}
	case hostipc.MethodHubEmbeddedHostUpdate:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"host_id": m["host_id"], "name": m["name"], "note": m["note"]}
	case hostipc.MethodHubReconnect:
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method})
		payload = map[string]any{"ok": true}
	case hostipc.MethodRuntimeCommand:
		m := params.(map[string]any)
		cmd := m["command"].(string)
		var args map[string]any
		if raw, ok := m["args"].(json.RawMessage); ok {
			_ = json.Unmarshal(raw, &args)
		}
		f.runtimeCalls = append(f.runtimeCalls, map[string]any{"command": cmd, "args": args})
		if cmd == "tool_calls_list" {
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"calls": []any{}, "stats": map[string]any{"total_count": 0, "distinct_hosts": []string{"arm-free-1"}, "distinct_clients": []string{"gemini"}}}}
		} else {
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"ok": true}}
		}
	default:
		payload = map[string]any{"ok": true}
	}
	b, _ := json.Marshal(payload)
	return json.Unmarshal(b, out)
}

func (f *fakeIPC) Close() error { return nil }

func TestSessionAuthSecurityAndHubRoutes(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "codebridged.log")
	_ = os.WriteFile(logPath, []byte("daemon ready\n"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "cloudflare-tunnel.log"), []byte("cf tunnel connected\n"), 0o600)

	ipc := &fakeIPC{}
	srv, err := New(Options{
		Version:  "0.4.4-test",
		DataDir:  dir,
		LogFile:  logPath,
		Platform: "linux",
		AuthMode: AuthModeSession,
		DialIPC:  func(context.Context) (IPCClient, error) { return ipc, nil },
	})
	if err != nil {
		t.Fatalf("New session server: %v", err)
	}
	defer srv.Close()

	initPath := srv.InitialPasswordFile()
	if initPath == "" {
		t.Fatal("expected initial password file to be generated")
	}
	credInfo, err := os.Stat(filepath.Join(dir, AdminCredentialFile))
	if err != nil || credInfo.Mode().Perm() != 0o600 {
		t.Fatalf("web-admin.json mode = %v, err=%v, want 0600", credInfo.Mode().Perm(), err)
	}
	initInfo, err := os.Stat(initPath)
	if err != nil || initInfo.Mode().Perm() != 0o600 {
		t.Fatalf("web-admin-initial.txt mode = %v, err=%v, want 0600", initInfo.Mode().Perm(), err)
	}
	pwBytes, _ := os.ReadFile(initPath)
	initPW := strings.TrimSpace(string(pwBytes))
	if !strings.HasPrefix(initPW, "cbweb_") {
		t.Fatalf("unexpected initial password prefix")
	}

	// Root serves HTML with CSP nonce and without leaking any desktop token.
	resp, err := http.Get(srv.BaseURL() + "/")
	if err != nil {
		t.Fatal(err)
	}
	htmlBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", resp.StatusCode)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'nonce-") || strings.Contains(string(htmlBody), "__CODEBRIDGE_NONCE__") {
		t.Fatalf("missing or unreplaced CSP nonce: %q", csp)
	}

	// Unauthenticated API returns 401.
	resp, _ = http.Get(srv.BaseURL() + "/api/overview")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/overview unauth = %d, want 401", resp.StatusCode)
	}

	// Cross-site Fetch Metadata blocked before auth with 403.
	req, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/overview", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site GET = %d, want 403", resp.StatusCode)
	}

	// Bad Origin blocked on POST.
	req, _ = http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/auth/login", bytes.NewBufferString(`{"password":"wrong"}`))
	req.Header.Set("Origin", "https://evil.example")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin POST = %d, want 403", resp.StatusCode)
	}

	// Wrong password returns 401.
	resp, _ = http.Post(srv.BaseURL()+"/api/auth/login", "application/json", bytes.NewBufferString(`{"password":"wrong-password"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password = %d, want 401", resp.StatusCode)
	}

	// Successful login yields HttpOnly cookie and CSRF token.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	loginBody, _ := json.Marshal(map[string]string{"password": initPW})
	resp, err = client.Post(srv.BaseURL()+"/api/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatal(err)
	}
	var loginRes struct {
		Authenticated bool   `json:"authenticated"`
		CSRFToken     string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginRes)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !loginRes.Authenticated || loginRes.CSRFToken == "" {
		t.Fatalf("login failed: status=%d res=%+v", resp.StatusCode, loginRes)
	}
	foundHttpOnly := false
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookiePlain && c.HttpOnly && c.SameSite == http.SameSiteLaxMode {
			foundHttpOnly = true
		}
	}
	if !foundHttpOnly {
		t.Fatal("expected HttpOnly SameSite=Lax session cookie")
	}

	// Missing CSRF on mutating endpoint returns 403.
	req, _ = http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/hub/embedded/peer/enroll", bytes.NewBufferString(`{}`))
	resp, _ = client.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF POST = %d, want 403", resp.StatusCode)
	}

	// Authenticated Hub routes + host_id filter work with CSRF.
	doPost := func(path, body string) int {
		r, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+path, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
		res, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := doPost("/api/hub/embedded/peer/enroll", `{}`); code != http.StatusOK {
		t.Fatalf("enroll = %d, want 200", code)
	}
	if code := doPost("/api/hub/embedded/host/update", `{"host_id":"arm-free-1","name":"OCI ARM","note":"prod"}`); code != http.StatusOK {
		t.Fatalf("host update = %d, want 200", code)
	}
	if code := doPost("/api/hub/embedded/peer/revoke", `{"host_id":"arm-free-1"}`); code != http.StatusOK {
		t.Fatalf("peer revoke = %d, want 200", code)
	}
	if code := doPost("/api/hub/reconnect", `{}`); code != http.StatusOK {
		t.Fatalf("reconnect = %d, want 200", code)
	}

	resp, _ = client.Get(srv.BaseURL() + "/api/activity?host_id=arm-free-1&limit=20")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/activity?host_id=arm-free-1 = %d, want 200", resp.StatusCode)
	}
	gotHostFilter := false
	for _, rc := range ipc.runtimeCalls {
		if rc["command"] == "tool_calls_list" {
			args, _ := rc["args"].(map[string]any)
			if args["host_id"] == "arm-free-1" {
				gotHostFilter = true
			}
		}
	}
	if !gotHostFilter {
		t.Fatalf("expected host_id=arm-free-1 forwarded to tool_calls_list, got %+v", ipc.runtimeCalls)
	}

	// Multi-host project endpoints forward host_id across list/register/rename/archive.
	resp, _ = client.Get(srv.BaseURL() + "/api/projects?host_id=*")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/projects?host_id=* = %d, want 200", resp.StatusCode)
	}
	if code := doPost("/api/projects/register", `{"host_id":"arm-free-1","name":"RemoteApp","path":"/data/projects/remote","writable":true}`); code != http.StatusOK {
		t.Fatalf("register remote project = %d, want 200", code)
	}
	if code := doPost("/api/projects/rename", `{"host_id":"arm-free-1","project_id":"prj_1","name":"RemoteRenamed"}`); code != http.StatusOK {
		t.Fatalf("rename remote project = %d, want 200", code)
	}
	if code := doPost("/api/projects/archive", `{"host_id":"arm-free-1","project_id":"prj_1"}`); code != http.StatusOK {
		t.Fatalf("archive remote project = %d, want 200", code)
	}
	wantProjectHosts := map[string]string{
		"project_list":     "*",
		"project_register": "arm-free-1",
		"project_update":   "arm-free-1",
		"project_archive":  "arm-free-1",
	}
	for cmd, wantHost := range wantProjectHosts {
		found := false
		for _, rc := range ipc.runtimeCalls {
			if rc["command"] == cmd {
				args, _ := rc["args"].(map[string]any)
				if args["host_id"] == wantHost {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("expected %s with host_id=%q, got %+v", cmd, wantHost, ipc.runtimeCalls)
		}
	}

	// fs_browse and cloudflare endpoints forward cleanly.
	resp, _ = client.Get(srv.BaseURL() + "/api/fs/browse?host_id=arm-free-1&path=%2Fdata%2Fprojects&show_hidden=1")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fs/browse = %d, want 200", resp.StatusCode)
	}
	foundBrowse := false
	for _, rc := range ipc.runtimeCalls {
		if rc["command"] == "fs_browse" {
			args, _ := rc["args"].(map[string]any)
			if args["host_id"] == "arm-free-1" && args["path"] == "/data/projects" && args["show_hidden"] == true {
				foundBrowse = true
			}
		}
	}
	if !foundBrowse {
		t.Fatalf("expected fs_browse forwarded with host_id/path/show_hidden, got %+v", ipc.runtimeCalls)
	}
	if code := doPost("/api/hub/cloudflare/configure", `{"enabled":true,"mode":"named","public_url":"https://mcp.example.com","token":"cloudflared service install eyJfakeToken"}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/cloudflare/configure = %d, want 200", code)
	}
	cfTokenPath := filepath.Join(dir, "private", "cf-tunnel-token")
	cfTokInfo, err := os.Stat(cfTokenPath)
	if err != nil || cfTokInfo.Mode().Perm() != 0o600 {
		t.Fatalf("cf-tunnel-token mode = %v, err=%v, want 0600", cfTokInfo.Mode().Perm(), err)
	}
	cfTokBytes, _ := os.ReadFile(cfTokenPath)
	if strings.TrimSpace(string(cfTokBytes)) != "eyJfakeToken" {
		t.Fatalf("cf-tunnel-token = %q, want eyJfakeToken", string(cfTokBytes))
	}
	for _, hc := range ipc.hubCalls {
		if hc["method"] == hostipc.MethodHubCloudflareConfigure {
			params, _ := hc["params"].(map[string]any)
			if _, leaked := params["token"]; leaked {
				t.Fatalf("plaintext token must never be forwarded to IPC: %+v", params)
			}
			if params["token_file"] != cfTokenPath {
				t.Fatalf("expected token_file=%q, got %+v", cfTokenPath, params)
			}
		}
	}
	if code := doPost("/api/hub/cloudflare/probe", `{"samples":2}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/cloudflare/probe = %d, want 200", code)
	}
	if code := doPost("/api/hub/embedded/configure", `{"enabled":true,"auth_mode":"both","oauth_username":"admin","oauth_password":"secret-password"}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/embedded/configure = %d, want 200", code)
	}
	if code := doPost("/api/hub/oauth/clients/create", `{"name":"Gemini","note":"personal","redirect_uris":["https://gemini.google.com/callback"]}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/oauth/clients/create = %d, want 200", code)
	}
	if code := doPost("/api/hub/oauth/clients/update", `{"client_id":"cb_oauth_1","name":"Gemini Pro","note":"updated"}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/oauth/clients/update = %d, want 200", code)
	}
	if code := doPost("/api/hub/oauth/clients/delete", `{"client_id":"cb_oauth_1"}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/oauth/clients/delete = %d, want 200", code)
	}

	// Activity client_name filter + delete endpoint.
	resp, _ = client.Get(srv.BaseURL() + "/api/activity?client_name=gemini&limit=10")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/activity?client_name=gemini = %d, want 200", resp.StatusCode)
	}
	if code := doPost("/api/activity/delete", `{"call_ids":["call_abc"]}`); code != http.StatusOK {
		t.Fatalf("POST /api/activity/delete = %d, want 200", code)
	}

	// Project session routes forward cleanly.
	resp, _ = client.Get(srv.BaseURL() + "/api/projects/sessions?host_id=arm-free-1&project_id=prj_1")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/projects/sessions = %d, want 200", resp.StatusCode)
	}
	if code := doPost("/api/projects/sessions/open", `{"host_id":"arm-free-1","project_id":"prj_1","title":"Web Session"}`); code != http.StatusOK {
		t.Fatalf("POST /api/projects/sessions/open = %d, want 200", code)
	}
	if code := doPost("/api/projects/sessions/archive", `{"host_id":"arm-free-1","session_id":"ses_1"}`); code != http.StatusOK {
		t.Fatalf("POST /api/projects/sessions/archive = %d, want 200", code)
	}

	// Export package streams zip bytes with attachment headers.
	expReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/hub/export", bytes.NewBufferString(`{"kind":"gemini_skills"}`))
	expReq.Header.Set("Content-Type", "application/json")
	expReq.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	expResp, err := client.Do(expReq)
	if err != nil {
		t.Fatal(err)
	}
	expData, _ := io.ReadAll(expResp.Body)
	expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK || !strings.Contains(expResp.Header.Get("Content-Disposition"), "codebridge-gemini-skills.zip") || len(expData) == 0 {
		t.Fatalf("export unexpected: status=%d cd=%q len=%d", expResp.StatusCode, expResp.Header.Get("Content-Disposition"), len(expData))
	}

	// Export Gemini Chrome Guardian extension ZIP.
	extReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/hub/export", bytes.NewBufferString(`{"kind":"gemini_chrome_ext"}`))
	extReq.Header.Set("Content-Type", "application/json")
	extReq.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	extResp, err := client.Do(extReq)
	if err != nil {
		t.Fatal(err)
	}
	extData, _ := io.ReadAll(extResp.Body)
	extResp.Body.Close()
	if extResp.StatusCode != http.StatusOK || !strings.Contains(extResp.Header.Get("Content-Disposition"), "codebridge-gemini-guardian.zip") || len(extData) == 0 {
		t.Fatalf("chrome ext export unexpected: status=%d cd=%q len=%d", extResp.StatusCode, extResp.Header.Get("Content-Disposition"), len(extData))
	}

	// Logs source=cloudflare reads sibling cloudflare-tunnel.log.
	resp, _ = client.Get(srv.BaseURL() + "/api/logs?source=cloudflare")
	var logOut struct {
		Source string `json:"source"`
		Text   string `json:"text"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&logOut)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || logOut.Source != "cloudflare" || !strings.Contains(logOut.Text, "cf tunnel connected") {
		t.Fatalf("cloudflare logs unexpected: status=%d out=%+v", resp.StatusCode, logOut)
	}

	// Change password removes web-admin-initial.txt.
	pwChangeBody, _ := json.Marshal(map[string]string{
		"current_password": initPW,
		"new_password":     "custom-strong-password-123",
	})
	if code := doPost("/api/auth/password", string(pwChangeBody)); code != http.StatusOK {
		t.Fatalf("password change = %d, want 200", code)
	}
	if _, err := os.Stat(initPath); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be deleted after password change", initPath)
	}

	// Logout clears session and sends Clear-Site-Data.
	req, _ = http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/auth/logout", bytes.NewBufferString(`{}`))
	req.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	resp, _ = client.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout = %d, want 200", resp.StatusCode)
	}
	if csd := resp.Header.Get("Clear-Site-Data"); !strings.Contains(csd, "cookies") {
		t.Fatalf("expected Clear-Site-Data header on logout, got %q", csd)
	}
	resp, _ = client.Get(srv.BaseURL() + "/api/overview")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/overview after logout = %d, want 401", resp.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Options{
		Version:  "0.4.4-test",
		DataDir:  dir,
		Platform: "linux",
		AuthMode: AuthModeSession,
		DialIPC:  func(context.Context) (IPCClient, error) { return &fakeIPC{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	// Pre-populate 10 failures on loopback to avoid slow repeated bcrypt runs.
	for i := 0; i < loginMaxFailures; i++ {
		srv.limiter.recordFailure("127.0.0.1")
	}
	resp, err := http.Post(srv.BaseURL()+"/api/auth/login", "application/json", bytes.NewBufferString(`{"password":"wrong"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate limited login = %d, want 429", resp.StatusCode)
	}
}

func TestWebUIGzipETagConditionalAndActivityPolling(t *testing.T) {
	dir := t.TempDir()
	ipc := &fakeIPC{}
	srv, err := New(Options{
		Version:  "0.4.4-test",
		DataDir:  dir,
		Platform: "linux",
		AuthMode: AuthModeSession,
		DialIPC:  func(context.Context) (IPCClient, error) { return ipc, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	pwRaw, err := os.ReadFile(filepath.Join(dir, InitialPasswordFile))
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{DisableCompression: true}
	client := &http.Client{Jar: jar, Transport: tr}

	loginBody, _ := json.Marshal(map[string]string{"password": strings.TrimSpace(string(pwRaw))})
	resp, err := client.Post(srv.BaseURL()+"/api/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatal(err)
	}
	var loginRes struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginRes)
	resp.Body.Close()

	// 1. Gzip compression on /, /assets/app.js, and /api/activity; verify gunzip decodes cleanly.
	for _, path := range []string{"/", "/assets/app.js"} {
		req, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", path, resp.StatusCode)
		}
		if resp.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("GET %s Content-Encoding = %q, want gzip", path, resp.Header.Get("Content-Encoding"))
		}
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("GET %s invalid gzip: %v", path, err)
		}
		unpacked, err := io.ReadAll(gr)
		_ = gr.Close()
		if err != nil || len(unpacked) <= len(raw) {
			t.Fatalf("GET %s gunzip check failed: raw=%d unpacked=%d err=%v", path, len(raw), len(unpacked), err)
		}
	}

	// 2. /assets/app.js returns ETag + private, no-cache and honors If-None-Match -> 304.
	req, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, _ = client.Do(req)
	resp.Body.Close()
	assetETag := resp.Header.Get("ETag")
	if assetETag == "" || resp.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("unexpected asset cache headers: ETag=%q Cache-Control=%q", assetETag, resp.Header.Get("Cache-Control"))
	}
	req304, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/assets/app.js", nil)
	req304.Header.Set("If-None-Match", assetETag)
	resp, _ = client.Do(req304)
	body304, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotModified || len(body304) != 0 {
		t.Fatalf("asset conditional GET = %d len=%d, want 304 empty", resp.StatusCode, len(body304))
	}

	// 3. /api/overview and /api/hub honor ETag -> 304 while preserving Cache-Control: no-store.
	for _, path := range []string{"/api/overview", "/api/hub"} {
		r1, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+path, nil)
		r1.Header.Set("Accept-Encoding", "gzip")
		resp, _ = client.Do(r1)
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", path, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("GET %s Cache-Control = %q, want no-store", path, cc)
		}
		tag := resp.Header.Get("ETag")
		if tag == "" || len(raw) == 0 {
			t.Fatalf("GET %s missing ETag or body: tag=%q len=%d", path, tag, len(raw))
		}
		r2, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+path, nil)
		r2.Header.Set("If-None-Match", tag)
		resp, _ = client.Do(r2)
		b2, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotModified || len(b2) != 0 {
			t.Fatalf("GET %s conditional = %d len=%d, want 304 empty", path, resp.StatusCode, len(b2))
		}
	}

	// 4. POST /api/hub/export attachment MUST NOT be double-gzipped.
	expReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/hub/export", bytes.NewBufferString(`{"kind":"gemini_skills"}`))
	expReq.Header.Set("Content-Type", "application/json")
	expReq.Header.Set("X-CodeBridge-CSRF", loginRes.CSRFToken)
	expReq.Header.Set("Accept-Encoding", "gzip")
	resp, err = client.Do(expReq)
	if err != nil {
		t.Fatal(err)
	}
	expBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/hub/export = %d", resp.StatusCode)
	}
	if ce := resp.Header.Get("Content-Encoding"); ce != "" {
		t.Fatalf("export attachment must not be gzip-encoded, got Content-Encoding=%q", ce)
	}
	if !bytes.HasPrefix(expBody, []byte("PK\x03\x04")) {
		t.Fatalf("unexpected export body prefix: %q", string(expBody))
	}

	// 5. GET /api/activity forwards if_changed_after_id and skip_stats to tool_calls_list.
	ipc.runtimeCalls = nil
	actReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/activity?if_changed_after_id=42&skip_stats=1&limit=50", nil)
	actReq.Header.Set("Accept-Encoding", "gzip")
	resp, err = client.Do(actReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/activity = %d", resp.StatusCode)
	}
	found := false
	for _, rc := range ipc.runtimeCalls {
		if rc["command"] == "tool_calls_list" {
			args := rc["args"].(map[string]any)
			if args["if_changed_after_id"] == float64(42) && args["skip_stats"] == true && args["limit"] == float64(50) {
				found = true
			}
		}
	}
	if found == false {
		t.Fatalf("expected if_changed_after_id=42 and skip_stats=true forwarded, got %+v", ipc.runtimeCalls)
	}

	// 6. Volatile fields (uptime_ms, server_time, checked_at) do not churn weak ETag.
	a, _ := json.Marshal(stripVolatileETagFields(map[string]any{"health": map[string]any{"status": "ok", "uptime_ms": 100}, "activity_summary": map[string]any{"server_time": "t1", "calls": []any{}}}))
	b, _ := json.Marshal(stripVolatileETagFields(map[string]any{"health": map[string]any{"status": "ok", "uptime_ms": 999}, "activity_summary": map[string]any{"server_time": "t2", "calls": []any{}}}))
	if string(a) != string(b) {
		t.Fatalf("volatile fields leaked into ETag normalization: %s vs %s", a, b)
	}
}

func TestUpdateEndpointsUseDirectReleaseWithoutGitHubAPI(t *testing.T) {
	assetName := "codebridged_v0.9.0_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	if runtime.GOOS == "windows" {
		assetName = "codebridged_v0.9.0_windows_" + runtime.GOARCH + ".zip"
	}
	releaseSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/edynasty/codebridge/releases/latest":
			w.Header().Set("Location", "/edynasty/codebridge/releases/tag/v0.9.0")
			w.WriteHeader(http.StatusFound)
		case "/edynasty/codebridge/releases/download/v0.9.0/SHA256SUMS":
			_, _ = w.Write([]byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  " + assetName + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer releaseSrv.Close()

	dir := t.TempDir()
	mgr := updater.NewManager(updater.ManagerOptions{
		CurrentVersion: "0.5.3",
		DataDir:        dir,
		RepoURL:        releaseSrv.URL + "/edynasty/codebridge",
		HTTPClient:     releaseSrv.Client(),
	})
	srv, err := New(Options{
		Version:    "0.5.3",
		DataDir:    dir,
		ListenAddr: "127.0.0.1:0",
		AuthMode:   AuthModeDesktopToken,
		Updater:    mgr,
		DialIPC:    func(context.Context) (IPCClient, error) { return &fakeIPC{}, nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()

	// Unauthenticated check must fail.
	unauthResp, err := http.Post(srv.BaseURL()+"/api/update/check", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated, got %d", unauthResp.StatusCode)
	}

	// Authenticated POST /api/update/check resolves v0.9.0 directly from release redirect.
	req, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/update/check", strings.NewReader("{}"))
	req.Header.Set("X-CodeBridge-Token", srv.Token())
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/update/check = %d", resp.StatusCode)
	}
	var snap updater.StatusSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	if snap.State != updater.StateAvailable || snap.Result == nil || snap.Result.LatestTag != "v0.9.0" || snap.Result.Source != "github_release_direct" {
		t.Fatalf("unexpected update check snapshot: %+v", snap)
	}
	if snap.Result.Asset == nil || snap.Result.Asset.Name != assetName {
		t.Fatalf("unexpected matched asset: %+v", snap.Result.Asset)
	}

	// GET /api/update/status returns the cached check result.
	stReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/update/status", nil)
	stReq.Header.Set("X-CodeBridge-Token", srv.Token())
	stResp, err := http.DefaultClient.Do(stReq)
	if err != nil {
		t.Fatal(err)
	}
	defer stResp.Body.Close()
	if stResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/update/status = %d", stResp.StatusCode)
	}
	var cached updater.StatusSnapshot
	if err := json.NewDecoder(stResp.Body).Decode(&cached); err != nil {
		t.Fatal(err)
	}
	if cached.State != updater.StateAvailable || cached.Result == nil || cached.Result.LatestTag != "v0.9.0" {
		t.Fatalf("unexpected cached status: %+v", cached)
	}
}

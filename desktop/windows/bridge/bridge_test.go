package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
)

type fakeIPC struct {
	calls        []string
	runtimeCalls []map[string]any
	hubCalls     []map[string]any
}

func (f *fakeIPC) Call(_ context.Context, method string, params any, out any) error {
	f.calls = append(f.calls, method)
	var payload any
	switch method {
	case hostipc.MethodHealth:
		payload = map[string]any{"status": "ok", "daemon_version": "0.3.0-test", "pid": 4242, "uptime_ms": 12000}
	case hostipc.MethodTunnelStatus:
		payload = map[string]any{"configured": true, "state": "running", "tunnel_id": "tun_test"}
	case hostipc.MethodHubStatus:
		payload = map[string]any{"configured": true, "connected": true, "state": "connected", "hub_id": "hub_test", "host_id": "win-1", "principal_id": "hub:hub_test"}
	case hostipc.MethodHubConfigure:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"configured": true, "connected": true, "state": "connected", "hub_id": "hub_test", "host_id": "win-1", "principal_id": "hub:hub_test"}
	case hostipc.MethodHubDisconnect:
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method})
		payload = map[string]any{"configured": false, "connected": false, "state": "not_configured"}
	case hostipc.MethodHubEmbeddedStatus:
		payload = map[string]any{"enabled": true, "running": true, "listen_addr": "127.0.0.1:8090", "effective_addr": "127.0.0.1:8090", "principal_id": "hub:embedded-1", "active_token_count": 1}
	case hostipc.MethodHubCloudflareStatus:
		payload = map[string]any{"enabled": false, "mode": "named", "state": "stopped"}
	case hostipc.MethodHubCloudflareConfigure:
		payload = map[string]any{"enabled": true, "mode": "named", "state": "running", "public_url": "https://cb.example.com"}
	case hostipc.MethodHubEmbeddedConfigure:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{"enabled": m["enabled"], "running": m["enabled"], "listen_addr": m["listen_addr"], "principal_id": "hub:embedded-1"}
	case hostipc.MethodHubTokenRotate:
		b, _ := json.Marshal(params)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		f.hubCalls = append(f.hubCalls, map[string]any{"method": method, "params": m})
		payload = map[string]any{
			"token":           "cb_win_rotated_secret",
			"record":          map[string]any{"token_id": "cbtok_win", "scope_channel": m["scope_channel"]},
			"embedded_status": map[string]any{"enabled": true, "running": true, "listen_addr": "127.0.0.1:8090"},
		}
	case hostipc.MethodRuntimeCommand:
		m := params.(map[string]any)
		cmd := m["command"].(string)
		var args map[string]any
		if raw, ok := m["args"].(json.RawMessage); ok {
			_ = json.Unmarshal(raw, &args)
		}
		f.runtimeCalls = append(f.runtimeCalls, map[string]any{"command": cmd, "args": args})
		switch cmd {
		case "principals_list":
			payload = map[string]any{
				"command": cmd,
				"ok":      true,
				"detail": map[string]any{
					"principals": []any{
						map[string]any{"caller_class": "remote_ai", "principal_id": "hub:hub_test", "label": "Test Hub", "kind": "hub_split", "active": true},
						map[string]any{"caller_class": "local_mcp", "principal_id": "local:local_mcp", "label": "Local MCP", "kind": "local_mcp", "active": true},
					},
				},
			}
		case "project_list":
			payload = map[string]any{"command": cmd, "ok": true, "detail": []any{map[string]any{"project_id": "prj_1", "name": "demo"}}}
		case "tool_calls_list":
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"calls": []any{}, "stats": map[string]any{"total_count": 3, "distinct_principals": []string{"hub:hub_test"}}}}
		case "message_list":
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"messages": []any{}, "latest_seq": 0}}
		case "message_subscriptions":
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"subscriptions": []any{}}}
		default:
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"ok": true}}
		}
	default:
		payload = map[string]any{"ok": true}
	}
	b, _ := json.Marshal(payload)
	return json.Unmarshal(b, out)
}

func (f *fakeIPC) Close() error { return nil }

type fakeActions struct {
	running   bool
	autostart bool
}

func (a *fakeActions) DaemonState() DaemonState {
	return DaemonState{Running: a.running, Managed: true, PID: 4242}
}
func (a *fakeActions) StartDaemon(context.Context) error   { a.running = true; return nil }
func (a *fakeActions) StopDaemon(context.Context) error    { a.running = false; return nil }
func (a *fakeActions) RestartDaemon(context.Context) error { a.running = true; return nil }
func (a *fakeActions) AutostartEnabled() (bool, error)     { return a.autostart, nil }
func (a *fakeActions) SetAutostart(v bool) error           { a.autostart = v; return nil }
func (a *fakeActions) OpenFolder(string) error             { return nil }

func TestBridgeAuthAndEndpoints(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "codebridged.log")
	_ = os.WriteFile(logPath, []byte("level=INFO msg=\"daemon started\"\n"), 0o600)

	ipc := &fakeIPC{}
	actions := &fakeActions{running: true}
	srv, err := New(Options{
		Version:  "0.3.0-test",
		DataDir:  dir,
		RunDir:   filepath.Join(dir, "run"),
		LogFile:  logPath,
		Platform: "windows",
		Actions:  actions,
		DialIPC: func(context.Context) (IPCClient, error) {
			return ipc, nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()

	// Root without token must be rejected.
	resp, err := http.Get(srv.BaseURL() + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("GET / without token = %d, want 403", resp.StatusCode)
	}

	// Root with token must serve index.html with injected token.
	resp, err = http.Get(srv.URL())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), srv.Token()) {
		t.Fatalf("GET /?t=token failed: status=%d", resp.StatusCode)
	}

	// API without header must be 401.
	resp, err = http.Get(srv.BaseURL() + "/api/overview")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/overview without token = %d, want 401", resp.StatusCode)
	}

	// Authorized overview call succeeds.
	req, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/overview", nil)
	req.Header.Set("X-CodeBridge-Token", srv.Token())
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var ov map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&ov)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || ov["connected"] != true {
		t.Fatalf("overview unexpected: status=%d body=%+v", resp.StatusCode, ov)
	}

	// Autostart toggle round-trip.
	postReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/settings/autostart", bytes.NewBufferString(`{"enabled":true}`))
	postReq.Header.Set("X-CodeBridge-Token", srv.Token())
	resp, err = http.DefaultClient.Do(postReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !actions.autostart {
		t.Fatalf("autostart toggle failed: status=%d enabled=%v", resp.StatusCode, actions.autostart)
	}

	// Logs endpoint returns tail text.
	logReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/logs", nil)
	logReq.Header.Set("X-CodeBridge-Token", srv.Token())
	resp, err = http.DefaultClient.Do(logReq)
	if err != nil {
		t.Fatal(err)
	}
	var logOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&logOut)
	resp.Body.Close()
	if !strings.Contains(logOut["text"].(string), "daemon started") {
		t.Fatalf("unexpected logs output: %+v", logOut)
	}
}

func TestBridgeHubAndMultiPrincipalEndpoints(t *testing.T) {
	ipc := &fakeIPC{}
	srv, err := New(Options{
		Version:  "0.4.0-test",
		DataDir:  t.TempDir(),
		Platform: "windows",
		Actions:  &fakeActions{running: true},
		DialIPC: func(context.Context) (IPCClient, error) {
			return ipc, nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer srv.Close()

	doReq := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, srv.BaseURL()+path, reader)
		req.Header.Set("X-CodeBridge-Token", srv.Token())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// GET /api/hub returns link, embedded, and principals.
	code, hubOut := doReq(http.MethodGet, "/api/hub", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/hub = %d", code)
	}
	if link, ok := hubOut["link"].(map[string]any); !ok || link["hub_id"] != "hub_test" {
		t.Fatalf("unexpected hub link payload: %+v", hubOut)
	}
	if emb, ok := hubOut["embedded"].(map[string]any); !ok || emb["running"] != true {
		t.Fatalf("unexpected embedded payload: %+v", hubOut)
	}

	// POST /api/hub/configure forwards enrollment params and rejects empty hub_url.
	code, _ = doReq(http.MethodPost, "/api/hub/configure", `{"hub_url":""}`)
	if code != http.StatusBadRequest {
		t.Fatalf("empty hub_url should be 400, got %d", code)
	}
	code, cfgOut := doReq(http.MethodPost, "/api/hub/configure", `{"hub_url":"https://hub.example.com","enrollment_code":"cbenroll_abc","host_name":"WinPC"}`)
	if code != http.StatusOK || cfgOut["connected"] != true {
		t.Fatalf("POST /api/hub/configure failed: %d %+v", code, cfgOut)
	}

	// POST /api/hub/embedded/configure & /api/hub/token/rotate & /api/hub/disconnect.
	code, embCfg := doReq(http.MethodPost, "/api/hub/embedded/configure", `{"enabled":true,"listen_addr":"127.0.0.1:8090","accept_peers":true}`)
	if code != http.StatusOK || embCfg["running"] != true {
		t.Fatalf("POST /api/hub/embedded/configure failed: %d %+v", code, embCfg)
	}
	code, rotOut := doReq(http.MethodPost, "/api/hub/token/rotate", `{"scope_channel":"local_mcp","label":"Win"}`)
	if code != http.StatusOK || rotOut["token"] != "cb_win_rotated_secret" {
		t.Fatalf("POST /api/hub/token/rotate failed: %d %+v", code, rotOut)
	}
	code, discOut := doReq(http.MethodPost, "/api/hub/disconnect", `{}`)
	if code != http.StatusOK || discOut["configured"] != false {
		t.Fatalf("POST /api/hub/disconnect failed: %d %+v", code, discOut)
	}

	// Per-principal permissions & activity filtering forward principal_id.
	ipc.runtimeCalls = nil
	code, permOut := doReq(http.MethodGet, "/api/permissions?caller_class=remote_ai&principal_id=hub:hub_test", "")
	if code != http.StatusOK || permOut["principal_id"] != "hub:hub_test" {
		t.Fatalf("GET /api/permissions failed: %d %+v", code, permOut)
	}
	code, _ = doReq(http.MethodPost, "/api/permissions/files/grant", `{"caller_class":"remote_ai","principal_id":"hub:hub_test","roots":["C:\\Work"],"actions":["read"]}`)
	if code != http.StatusOK {
		t.Fatalf("POST /api/permissions/files/grant = %d", code)
	}
	code, _ = doReq(http.MethodPost, "/api/permissions/shell/grant", `{"caller_class":"remote_ai","principal_id":"hub:hub_test","confirm_full_user_shell":true}`)
	if code != http.StatusOK {
		t.Fatalf("POST /api/permissions/shell/grant = %d", code)
	}
	code, _ = doReq(http.MethodGet, "/api/activity?principal_id=hub:hub_test&host_id=arm-free-1", "")
	if code != http.StatusOK {
		t.Fatalf("GET /api/activity = %d", code)
	}
	if code, _ = doReq(http.MethodPost, "/api/hub/embedded/peer/enroll", `{}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/embedded/peer/enroll = %d", code)
	}
	if code, _ = doReq(http.MethodPost, "/api/hub/embedded/host/update", `{"host_id":"arm-free-1","name":"ARM","note":"node"}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/embedded/host/update = %d", code)
	}
	if code, _ = doReq(http.MethodPost, "/api/hub/embedded/peer/revoke", `{"host_id":"arm-free-1"}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/embedded/peer/revoke = %d", code)
	}
	if code, _ = doReq(http.MethodPost, "/api/hub/reconnect", `{}`); code != http.StatusOK {
		t.Fatalf("POST /api/hub/reconnect = %d", code)
	}

	seen := map[string]string{}
	gotHost := ""
	for _, rc := range ipc.runtimeCalls {
		cmd := rc["command"].(string)
		args, _ := rc["args"].(map[string]any)
		if pid, ok := args["principal_id"].(string); ok {
			seen[cmd] = pid
		}
		if cmd == "tool_calls_list" {
			if hid, ok := args["host_id"].(string); ok {
				gotHost = hid
			}
		}
	}
	if gotHost != "arm-free-1" {
		t.Fatalf("expected host_id=arm-free-1 forwarded to tool_calls_list, got %q", gotHost)
	}
	for _, wantCmd := range []string{"native_files_trust_status", "native_shell_trust_status", "native_files_trust_grant", "native_shell_trust_grant", "tool_calls_list"} {
		if seen[wantCmd] != "hub:hub_test" {
			t.Fatalf("expected principal_id=hub:hub_test forwarded to %s, got %q (seen=%+v)", wantCmd, seen[wantCmd], seen)
		}
	}

	// Multi-host projects forwarding.
	ipc.runtimeCalls = nil
	req, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/projects?host_id=arm-free-1", nil)
	req.Header.Set("X-CodeBridge-Token", srv.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/projects?host_id=arm-free-1: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/projects?host_id=arm-free-1 = %d", resp.StatusCode)
	}
	if code, _ = doReq(http.MethodPost, "/api/projects/register", `{"host_id":"arm-free-1","name":"arm","path":"/data/projects/arm","writable":true}`); code != http.StatusOK {
		t.Fatalf("POST /api/projects/register = %d", code)
	}
	projHosts := map[string]string{}
	for _, rc := range ipc.runtimeCalls {
		args, _ := rc["args"].(map[string]any)
		if hid, ok := args["host_id"].(string); ok {
			projHosts[rc["command"].(string)] = hid
		}
	}
	if projHosts["project_list"] != "arm-free-1" || projHosts["project_register"] != "arm-free-1" {
		t.Fatalf("expected host_id=arm-free-1 forwarded to project_list & project_register, got %+v", projHosts)
	}
	// Directory browser forwarding.
	ipc.runtimeCalls = nil
	req, _ = http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/fs/browse?host_id=arm-free-1&path=%2Fdata", nil)
	req.Header.Set("X-CodeBridge-Token", srv.Token())
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/fs/browse: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fs/browse = %d", resp.StatusCode)
	}
	if len(ipc.runtimeCalls) != 1 || ipc.runtimeCalls[0]["command"] != "fs_browse" {
		t.Fatalf("expected fs_browse command, got %+v", ipc.runtimeCalls)
	}
}

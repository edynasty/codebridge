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
	calls []string
}

func (f *fakeIPC) Call(_ context.Context, method string, params any, out any) error {
	f.calls = append(f.calls, method)
	var payload any
	switch method {
	case hostipc.MethodHealth:
		payload = map[string]any{"status": "ok", "daemon_version": "0.3.0-test", "pid": 4242, "uptime_ms": 12000}
	case hostipc.MethodTunnelStatus:
		payload = map[string]any{"configured": true, "state": "running", "tunnel_id": "tun_test"}
	case hostipc.MethodRuntimeCommand:
		m := params.(map[string]any)
		cmd := m["command"].(string)
		switch cmd {
		case "project_list":
			payload = map[string]any{"command": cmd, "ok": true, "detail": []any{map[string]any{"project_id": "prj_1", "name": "demo"}}}
		case "tool_calls_list":
			payload = map[string]any{"command": cmd, "ok": true, "detail": map[string]any{"items": []any{}, "stats": map[string]any{"total_count": 3}}}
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

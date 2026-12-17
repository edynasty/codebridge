package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestIngressDistinctTokensAndPrincipals(t *testing.T) {
	cfg := DefaultConfig()
	cfg.RunDir = t.TempDir()
	cfg.DataDir = t.TempDir()
	cfg.HostSocket = filepath.Join(cfg.RunDir, "host.sock")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.Tunnel.ControlPlaneTunnelID = "tun_1"
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d.SetLocalHubID("local_1")
	d.SetRemoteHubID("hub_split_1")

	if d.Token() == "" || d.EmbeddedHubToken() == "" || d.SplitHubToken() == "" {
		t.Fatalf("expected all three ingress tokens to be non-empty")
	}
	if d.Token() == d.EmbeddedHubToken() || d.Token() == d.SplitHubToken() || d.EmbeddedHubToken() == d.SplitHubToken() {
		t.Fatalf("expected distinct per-launch ingress tokens")
	}

	var gotClass CallerClass
	var gotPrincipal CallerPrincipal
	var gotHasPrincipal bool
	probe := d.ingressAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotClass = callerClassFrom(r)
		gotPrincipal, gotHasPrincipal = callerPrincipalFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	peer := hostipc.PeerCred{UID: uint32(os.Getuid()), PID: os.Getpid()}
	send := func(auth string) *httptest.ResponseRecorder {
		gotClass = ""
		gotPrincipal = CallerPrincipal{}
		gotHasPrincipal = false
		req := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", nil)
		req = req.WithContext(context.WithValue(req.Context(), connCredKey{}, peer))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		probe.ServeHTTP(w, req)
		return w
	}

	// OpenAI tunnel token -> remote_ai, tunnel:tun_1 (not universal)
	if w := send("Bearer " + d.Token()); w.Code != http.StatusOK {
		t.Fatalf("tunnel token status=%d", w.Code)
	} else if gotClass != CallerRemoteAI {
		t.Fatalf("tunnel class=%q, want remote_ai", gotClass)
	} else if pid, _, err := d.resolvePrincipal(withCallerPrincipal(context.Background(), gotPrincipal), gotClass); err != nil || pid != "tunnel:tun_1" {
		t.Fatalf("tunnel principal=%q err=%v", pid, err)
	} else if gotPrincipal.Universal {
		t.Fatalf("tunnel principal must not be marked universal")
	}

	// Embedded Hub token -> remote_ai, hub:embedded:local_1 (universal)
	if w := send("Bearer " + d.EmbeddedHubToken()); w.Code != http.StatusOK {
		t.Fatalf("embedded hub token status=%d", w.Code)
	} else if gotClass != CallerRemoteAI || !gotHasPrincipal || gotPrincipal.ID != "hub:embedded:local_1" || !gotPrincipal.Universal {
		t.Fatalf("embedded hub principal mismatch: class=%q has=%v p=%+v", gotClass, gotHasPrincipal, gotPrincipal)
	}

	// Split Hub token -> remote_ai, hub:hub_split_1 (universal)
	if w := send("Bearer " + d.SplitHubToken()); w.Code != http.StatusOK {
		t.Fatalf("split hub token status=%d", w.Code)
	} else if gotClass != CallerRemoteAI || !gotHasPrincipal || gotPrincipal.ID != "hub:hub_split_1" || !gotPrincipal.Universal {
		t.Fatalf("split hub principal mismatch: class=%q has=%v p=%+v", gotClass, gotHasPrincipal, gotPrincipal)
	}

	// No token -> local_mcp
	if w := send(""); w.Code != http.StatusOK {
		t.Fatalf("local_mcp status=%d", w.Code)
	} else if gotClass != CallerLocalMCP || gotPrincipal.Universal {
		t.Fatalf("local_mcp mismatch: class=%q p=%+v", gotClass, gotPrincipal)
	}

	// Wrong token -> 401
	if w := send("Bearer wrong-secret"); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status=%d, want 401", w.Code)
	}

	// Unconfigured hub IDs must fail closed with 401 even if the launch secret is presented.
	d.SetLocalHubID("")
	if w := send("Bearer " + d.EmbeddedHubToken()); w.Code != http.StatusUnauthorized {
		t.Fatalf("embedded token without localHubID status=%d, want 401", w.Code)
	}
	d.SetRemoteHubID("")
	if w := send("Bearer " + d.SplitHubToken()); w.Code != http.StatusUnauthorized {
		t.Fatalf("split token without remoteHubID status=%d, want 401", w.Code)
	}
}

func TestPrincipalIsolationAcrossFilesShellAndAudit(t *testing.T) {
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	filePath := filepath.Join(workDir, "hello.txt")
	if err := os.WriteFile(filePath, []byte("hello universal mcp\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	rtStore, err := runtime.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	defer func() { _ = rtStore.Close() }()

	cfg := DefaultConfig()
	cfg.RunDir = filepath.Join(dir, "run")
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "host.sock")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.Store = &runtimeStoreAdapter{store: rtStore}
	cfg.Tunnel.ControlPlaneTunnelID = "tun_iso"
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d.SetLocalHubID("emb_iso")
	d.SetRemoteHubID("hub_iso")

	// Grant Native Files + Shell ONLY to split hub principal "hub:hub_iso".
	if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{
		CallerClass: CallerRemoteAI,
		PrincipalID: "hub:hub_iso",
		Roots:       []string{workDir},
		Actions:     []string{"read", "list"},
	}); err != nil {
		t.Fatalf("createNativeFileTrust hub: %v", err)
	}
	if _, err := d.createNativeShellTrust(nativeShellTrustGrantInput{
		CallerClass: CallerRemoteAI,
		PrincipalID: "hub:hub_iso",
		ConfirmFull: true,
	}); err != nil {
		t.Fatalf("createNativeShellTrust hub: %v", err)
	}

	handler := d.ingressHandler()
	peer := hostipc.PeerCred{UID: uint32(os.Getuid()), PID: os.Getpid()}
	callTool := func(token, toolName string, args map[string]any) map[string]any {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      toolName,
				"arguments": args,
			},
		})
		req := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", bytes.NewReader(payload))
		req = req.WithContext(context.WithValue(req.Context(), connCredKey{}, peer))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("tools/call %s status=%d body=%s", toolName, w.Code, w.Body.String())
		}
		body := w.Body.String()
		// Streamable HTTP may wrap as SSE "data: {...}".
		for _, line := range strings.Split(body, "\n") {
			if cut, ok := strings.CutPrefix(strings.TrimSpace(line), "data:"); ok {
				body = strings.TrimSpace(cut)
				break
			}
		}
		var env map[string]any
		if err := json.Unmarshal([]byte(body), &env); err != nil {
			t.Fatalf("decode rpc response %q: %v", body, err)
		}
		res, _ := env["result"].(map[string]any)
		return res
	}

	// Split hub principal MUST succeed on read & bash.
	hubRead := callTool(d.SplitHubToken(), "read", map[string]any{"path": filePath})
	if isErr, _ := hubRead["isError"].(bool); isErr {
		t.Fatalf("split hub read failed unexpectedly: %+v", hubRead)
	}
	hubBash := callTool(d.SplitHubToken(), "bash", map[string]any{"command": "printf ok", "cwd": workDir})
	if isErr, _ := hubBash["isError"].(bool); isErr {
		t.Fatalf("split hub bash failed unexpectedly: %+v", hubBash)
	}

	// OpenAI tunnel principal MUST be denied on both read & bash (isolated!).
	tunRead := callTool(d.Token(), "read", map[string]any{"path": filePath})
	if isErr, _ := tunRead["isError"].(bool); !isErr {
		t.Fatalf("tunnel read must be denied when only hub:hub_iso is granted: %+v", tunRead)
	}
	tunBash := callTool(d.Token(), "bash", map[string]any{"command": "printf ok", "cwd": workDir})
	if isErr, _ := tunBash["isError"].(bool); !isErr {
		t.Fatalf("tunnel bash must be denied when only hub:hub_iso is granted: %+v", tunBash)
	}

	// Embedded hub principal MUST also be denied.
	embRead := callTool(d.EmbeddedHubToken(), "read", map[string]any{"path": filePath})
	if isErr, _ := embRead["isError"].(bool); !isErr {
		t.Fatalf("embedded hub read must be denied when only hub:hub_iso is granted: %+v", embRead)
	}

	// Audit ledger must attribute each call to its exact PrincipalID.
	hubCalls, err := rtStore.ListToolCalls(context.Background(), runtime.ToolCallsListArgs{PrincipalID: "hub:hub_iso"}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls hub_iso: %v", err)
	}
	if len(hubCalls.Calls) != 2 {
		t.Fatalf("hub:hub_iso audit calls = %d, want 2 (%+v)", len(hubCalls.Calls), hubCalls.Calls)
	}
	tunCalls, err := rtStore.ListToolCalls(context.Background(), runtime.ToolCallsListArgs{PrincipalID: "tunnel:tun_iso"}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls tun_iso: %v", err)
	}
	if len(tunCalls.Calls) != 2 {
		t.Fatalf("tunnel:tun_iso audit calls = %d, want 2", len(tunCalls.Calls))
	}

	// Even when ControlPlaneTunnelID is cleared, operator trust status must work for active hub principal.
	d.cfg.Tunnel.ControlPlaneTunnelID = ""
	st, err := d.nativeFileTrustStatusFor(CallerRemoteAI, "")
	if err != nil {
		t.Fatalf("nativeFileTrustStatusFor fallback without tunnel: %v", err)
	}
	if st.PrincipalID != "hub:hub_iso" {
		t.Fatalf("fallback remote principal = %q, want hub:hub_iso", st.PrincipalID)
	}
}

func TestUniversalHubApprovalRequiredIsClientNeutral(t *testing.T) {
	req := ApprovalRequest{
		ApprovalID:    "apr_test1",
		Token:         "secret-approval-token-never-leak",
		ExpiresAt:     time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
		Verb:          "browser.navigate",
		Selector:      "https://example.com",
		SessionID:     "ses_1",
		Summary:       "Navigate to example.com",
		AllowedScopes: []string{"once", "session"},
	}

	// OpenAI tunnel caller keeps _meta["codebridge/approval"].
	tunCtx := withCallerPrincipal(context.Background(), CallerPrincipal{ID: "tunnel:tun_1", Label: "Tunnel", Universal: false})
	tunRes, _, err := approvalRequiredResultForContext(tunCtx, map[string]any{"status": "pending"}, req)
	if err != nil {
		t.Fatalf("tunnel approval result err: %v", err)
	}
	if _, ok := tunRes.Meta["codebridge/approval"]; !ok {
		t.Fatalf("expected OpenAI tunnel result to keep _meta[codebridge/approval]")
	}

	// Universal Hub caller strips widget metadata and never leaks the approval token.
	hubCtx := withCallerPrincipal(context.Background(), CallerPrincipal{ID: "hub:hub_home", Label: "Hub", Universal: true})
	hubRes, _, err := approvalRequiredResultForContext(hubCtx, map[string]any{"status": "pending"}, req)
	if err != nil {
		t.Fatalf("hub approval result err: %v", err)
	}
	if !hubRes.IsError {
		t.Fatalf("expected IsError=true for hub approval_required")
	}
	if len(hubRes.Meta) != 0 {
		t.Fatalf("expected no OpenAI widget _meta for universal hub caller, got %+v", hubRes.Meta)
	}
	raw, _ := json.Marshal(hubRes)
	if strings.Contains(string(raw), req.Token) {
		t.Fatalf("approval token leaked into universal hub result: %s", string(raw))
	}
	if strings.Contains(strings.ToLower(string(raw)), "widget") {
		t.Fatalf("universal hub approval result should not reference ChatGPT widget: %s", string(raw))
	}
	hint := approvalHintForContext(hubCtx, req)
	if strings.Contains(strings.ToLower(hint.Instructions), "widget") {
		t.Fatalf("universal hub approval hint should be client-neutral, got %q", hint.Instructions)
	}
}

func TestRemoteAllSharedPrincipalCoversAllRemoteEndpointsAndRevokesCleanly(t *testing.T) {
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	filePath := filepath.Join(workDir, "shared.txt")
	if err := os.WriteFile(filePath, []byte("shared remote ok\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	rtStore, err := runtime.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	defer func() { _ = rtStore.Close() }()

	cfg := DefaultConfig()
	cfg.RunDir = filepath.Join(dir, "run")
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "host.sock")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.Store = &runtimeStoreAdapter{store: rtStore}
	cfg.Tunnel.ControlPlaneTunnelID = "tun_shared"
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	d.SetLocalHubID("emb_shared")
	d.SetRemoteHubID("hub_shared")

	// configuredPrincipals must expose PrincipalAllRemote with kind "remote_all".
	var foundShared bool
	for _, p := range d.configuredPrincipals() {
		if p.PrincipalID == PrincipalAllRemote && p.CallerClass == CallerRemoteAI && p.Kind == "remote_all" {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("expected PrincipalAllRemote in configuredPrincipals()")
	}

	handler := d.ingressHandler()
	peer := hostipc.PeerCred{UID: uint32(os.Getuid()), PID: os.Getpid()}
	callTool := func(token, toolName string, args map[string]any) map[string]any {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      toolName,
				"arguments": args,
			},
		})
		req := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", bytes.NewReader(payload))
		req = req.WithContext(context.WithValue(req.Context(), connCredKey{}, peer))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("tools/call %s status=%d body=%s", toolName, w.Code, w.Body.String())
		}
		body := w.Body.String()
		for _, line := range strings.Split(body, "\n") {
			if cut, ok := strings.CutPrefix(strings.TrimSpace(line), "data:"); ok {
				body = strings.TrimSpace(cut)
				break
			}
		}
		var env map[string]any
		if err := json.Unmarshal([]byte(body), &env); err != nil {
			t.Fatalf("decode rpc response %q: %v", body, err)
		}
		res, _ := env["result"].(map[string]any)
		return res
	}

	// Before granting remote:all, embedded hub is denied for both read and project_list.
	if isErr, _ := callTool(d.EmbeddedHubToken(), "read", map[string]any{"path": filePath})["isError"].(bool); !isErr {
		t.Fatalf("expected embedded hub read denied before remote:all grant")
	}
	if isErr, _ := callTool(d.EmbeddedHubToken(), "project_list", map[string]any{})["isError"].(bool); !isErr {
		t.Fatalf("expected embedded hub project_list denied before remote:all grant")
	}

	// Grant Files, Shell, and Computer on PrincipalAllRemote.
	fg, err := d.createNativeFileTrust(nativeFileTrustGrantInput{
		CallerClass: CallerRemoteAI,
		PrincipalID: PrincipalAllRemote,
		Roots:       []string{workDir},
		Actions:     []string{"read", "list", "write", "edit"},
	})
	if err != nil {
		t.Fatalf("createNativeFileTrust remote:all: %v", err)
	}
	sg, err := d.createNativeShellTrust(nativeShellTrustGrantInput{
		CallerClass: CallerRemoteAI,
		PrincipalID: PrincipalAllRemote,
		ConfirmFull: true,
	})
	if err != nil {
		t.Fatalf("createNativeShellTrust remote:all: %v", err)
	}
	cg, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass:   CallerRemoteAI,
		PrincipalID:   PrincipalAllRemote,
		CanInput:      true,
		Displays:      []string{"*"},
		AppSelectors:  []string{"*"},
		ConfirmAccess: true,
		ConfirmInput:  true,
	})
	if err != nil {
		t.Fatalf("createNativeComputerTrust remote:all: %v", err)
	}

	// All 3 remote endpoints (Embedded Hub, Split Hub, OpenAI Tunnel) MUST now succeed on read, project_list, and bash!
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"embedded_hub", d.EmbeddedHubToken()},
		{"split_hub", d.SplitHubToken()},
		{"openai_tunnel", d.Token()},
	} {
		res := callTool(tc.token, "read", map[string]any{"path": filePath})
		if isErr, _ := res["isError"].(bool); isErr {
			t.Fatalf("%s read failed after remote:all grant: %+v", tc.name, res)
		}
		res = callTool(tc.token, "project_list", map[string]any{})
		if isErr, _ := res["isError"].(bool); isErr {
			t.Fatalf("%s project_list failed after remote:all grant: %+v", tc.name, res)
		}
		res = callTool(tc.token, "bash", map[string]any{"command": "printf ok", "cwd": workDir})
		if isErr, _ := res["isError"].(bool); isErr {
			t.Fatalf("%s bash failed after remote:all grant: %+v", tc.name, res)
		}
	}

	// Computer grant lock must succeed for embedded hub via remote:all fallback.
	embCtx := withCallerPrincipal(context.Background(), CallerPrincipal{ID: "hub:embedded:emb_shared", Label: "Emb", Universal: true})
	cGrant, release, err := d.lockNativeComputerGrantCtx(embCtx, CallerRemoteAI, verbComputerInput, "display:main")
	if err != nil || cGrant == nil || cGrant.ID != cg.ID {
		t.Fatalf("lockNativeComputerGrantCtx embedded fallback got (%+v, %v), want %s", cGrant, err, cg.ID)
	}
	release()

	// nativeComputerTrustStatusFor on embedded hub should include live shared grant.
	cStatus, err := d.nativeComputerTrustStatusFor(CallerRemoteAI, "hub:embedded:emb_shared")
	if err != nil || len(cStatus.Grants) != 1 || cStatus.Grants[0].PrincipalID != PrincipalAllRemote {
		t.Fatalf("nativeComputerTrustStatusFor embedded hub = %+v, err=%v", cStatus, err)
	}

	// Local MCP (no token) MUST NOT inherit remote:all!
	localRes := callTool("", "read", map[string]any{"path": filePath})
	if isErr, _ := localRes["isError"].(bool); !isErr {
		t.Fatalf("local_mcp must NOT inherit remote:all file grant: %+v", localRes)
	}

	// Revoking remote:all immediately blocks embedded hub again.
	if _, err := d.revokeNativeFileTrust(fg.ID); err != nil {
		t.Fatalf("revokeNativeFileTrust: %v", err)
	}
	if _, err := d.revokeNativeShellTrust(sg.ID); err != nil {
		t.Fatalf("revokeNativeShellTrust: %v", err)
	}
	if _, err := d.revokeNativeComputerTrust(context.Background(), cg.ID); err != nil {
		t.Fatalf("revokeNativeComputerTrust: %v", err)
	}

	afterRead := callTool(d.EmbeddedHubToken(), "read", map[string]any{"path": filePath})
	if isErr, _ := afterRead["isError"].(bool); !isErr {
		t.Fatalf("expected embedded hub read denied after remote:all revoke: %+v", afterRead)
	}
	afterBash := callTool(d.EmbeddedHubToken(), "bash", map[string]any{"command": "printf ok", "cwd": workDir})
	if isErr, _ := afterBash["isError"].(bool); !isErr {
		t.Fatalf("expected embedded hub bash denied after remote:all revoke: %+v", afterBash)
	}
	if _, _, err := d.lockNativeComputerGrantCtx(embCtx, CallerRemoteAI, verbComputerObserve, "display:main"); err == nil {
		t.Fatalf("expected embedded hub computer denied after remote:all revoke")
	}
}

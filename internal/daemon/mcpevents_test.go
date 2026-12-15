package daemon

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testWebhookSecret(fill byte) string {
	key := bytes.Repeat([]byte{fill}, 32)
	return "whsec_" + base64.StdEncoding.EncodeToString(key)
}

func verifyTestStandardWebhookSig(t *testing.T, secret, msgID, ts string, body []byte, sigHeader string) bool {
	t.Helper()
	key, err := validateWebhookSecret(secret)
	if err != nil {
		t.Fatalf("invalid test secret: %v", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msgID + "." + ts + "."))
	mac.Write(body)
	want := "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
	for _, token := range strings.Fields(sigHeader) {
		if token == want {
			return true
		}
	}
	return false
}

func rawMCPCall(t *testing.T, ctx context.Context, socket, auth string, headers map[string]string, reqBody any) (int, http.Header, []byte) {
	t.Helper()
	raw, err := json.Marshal(reqBody)
	if err != nil {
		t.Fatalf("marshal rpc request: %v", err)
	}
	client := dialUnixClient(socket, auth)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/mcp", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, resp.Header, body
}

func TestWebhookSecurityAndProxyResolution(t *testing.T) {
	// Public IP validation checks.
	for _, tc := range []struct {
		ip   string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"127.0.0.1", false},
		{"10.0.0.1", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false},
		{"100.64.0.1", false},
		{"198.18.0.1", false}, // Clash Fake-IP range
		{"::1", false},
		{"fc00::1", false},
		{"2001:db8::1", false},
		{"2606:4700:4700::1111", true},
	} {
		ip := netip.MustParseAddr(tc.ip)
		if got := publicWebhookAddress(ip); got != tc.want {
			t.Errorf("publicWebhookAddress(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}

	// Callback URL validation checks.
	for _, bad := range []string{
		"",
		"http://example.com/hook",
		"https://localhost/hook",
		"https://sub.localhost/hook",
		"https://mybox.local/hook",
		"https://127.0.0.1/hook",
		"https://192.168.1.5/hook",
		"https://198.18.0.10/hook",
		"https://user:pass@example.com/hook",
		"https://example.com/hook#frag",
	} {
		if _, err := validateWebhookURL(bad, false); err == nil {
			t.Errorf("validateWebhookURL(%q) unexpectedly succeeded", bad)
		}
	}
	if _, err := validateWebhookURL("https://hooks.openai.com/mcp-events/cb_1", false); err != nil {
		t.Fatalf("valid public HTTPS URL rejected: %v", err)
	}

	// Secret validation checks.
	for _, bad := range []string{
		"",
		"notwhsec_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"whsec_short",
		"whsec_!!!invalid-base64!!!",
		"whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16)), // < 24 bytes
		"whsec_" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 80)), // > 64 bytes
	} {
		if _, err := validateWebhookSecret(bad); err == nil {
			t.Errorf("validateWebhookSecret(%q) unexpectedly succeeded", bad)
		}
	}
	if key, err := validateWebhookSecret(testWebhookSecret(0x42)); err != nil || len(key) != 32 {
		t.Fatalf("valid secret failed: len=%d err=%v", len(key), err)
	}

	// Proxy resolution priority checks.
	t.Setenv(EnvWebhookProxy, "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("http_proxy", "")

	// Extract from --control-plane.http-proxy=...
	u := resolveWebhookProxyURL([]string{"--log-level=info", "--control-plane.http-proxy=http://127.0.0.1:7897"})
	if u == nil || u.String() != "http://127.0.0.1:7897" {
		t.Fatalf("expected tunnel proxy http://127.0.0.1:7897, got %v", u)
	}
	// Separate flag token form.
	u = resolveWebhookProxyURL([]string{"--control-plane.http-proxy", "http://127.0.0.1:7898"})
	if u == nil || u.String() != "http://127.0.0.1:7898" {
		t.Fatalf("expected tunnel proxy http://127.0.0.1:7898, got %v", u)
	}
	// Explicit CODEBRIDGE_WEBHOOK_PROXY=direct overrides tunnel flag.
	t.Setenv(EnvWebhookProxy, "direct")
	if got := resolveWebhookProxyURL([]string{"--control-plane.http-proxy=http://127.0.0.1:7897"}); got != nil {
		t.Fatalf("expected direct mode to disable proxy, got %v", got)
	}
	// Explicit CODEBRIDGE_WEBHOOK_PROXY URL wins.
	t.Setenv(EnvWebhookProxy, "http://127.0.0.1:9999")
	if got := resolveWebhookProxyURL([]string{"--control-plane.http-proxy=http://127.0.0.1:7897"}); got == nil || got.String() != "http://127.0.0.1:9999" {
		t.Fatalf("expected CODEBRIDGE_WEBHOOK_PROXY override, got %v", got)
	}
}

func TestMCPEventsCapabilitiesDiscoveryAndEndToEndDotFlow(t *testing.T) {
	st, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("open runtime store: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = st
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.Enabled = true
		cfg.Tunnel.ControlPlaneTunnelID = "dot-events-tunnel-1"
		cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	})
	d.verifyAppPeerForTests = func(int) error { return nil }
	d.mcpEvents.allowLoopbackForTests = true
	d.mcpEvents.retryBackoffForTests = []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}

	token, err := ReadTokenFile(d.Config().Tunnel.TokenFile)
	if err != nil {
		t.Fatalf("read token file: %v", err)
	}
	remoteAuth := "Bearer " + token
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Verify BOTH initialize AND server/discover (2026-07-28) advertise capabilities.events = {}.
	for _, tc := range []struct {
		name    string
		headers map[string]string
		body    map[string]any
	}{
		{
			name: "initialize_2025",
			body: map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "initialize",
				"params": map[string]any{
					"protocolVersion": "2025-11-25",
					"capabilities":    map[string]any{},
					"clientInfo":      map[string]any{"name": "chatgpt-test", "version": "1.0"},
				},
			},
		},
		{
			name: "server_discover_2026",
			headers: map[string]string{
				"Mcp-Protocol-Version": "2026-07-28",
				"Mcp-Method":           "server/discover",
			},
			body: map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"method":  "server/discover",
				"params": map[string]any{
					"_meta": map[string]any{
						"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
						"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "chatgpt-test", "version": "1.0"},
						"io.modelcontextprotocol/clientCapabilities": map[string]any{},
					},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _, body := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, tc.headers, tc.body)
			if status != http.StatusOK {
				t.Fatalf("%s HTTP status=%d body=%s", tc.name, status, string(body))
			}
			payload, err := extractJSONRPCPayload(string(body))
			if err != nil {
				t.Fatalf("extract payload: %v", err)
			}
			var parsed struct {
				Result struct {
					Capabilities map[string]any `json:"capabilities"`
				} `json:"result"`
				Error any `json:"error"`
			}
			if err := json.Unmarshal(payload, &parsed); err != nil {
				t.Fatalf("unmarshal %s (%s): %v", tc.name, string(payload), err)
			}
			if parsed.Error != nil {
				t.Fatalf("%s returned error: %+v", tc.name, parsed.Error)
			}
			if _, ok := parsed.Result.Capabilities["events"]; !ok {
				t.Fatalf("%s missing capabilities.events: %+v", tc.name, parsed.Result.Capabilities)
			}
		})
	}

	// 2. Verify tool exposure isolation: remote_ai only sees message_post & message_get, NOT message_dispatch/message_subscriptions.
	remoteTools, err := ListMCPTools(ctx, d.Config().MCPSocket, token)
	if err != nil {
		t.Fatalf("ListMCPTools remote: %v", err)
	}
	remoteToolSet := map[string]bool{}
	for _, name := range remoteTools {
		remoteToolSet[name] = true
	}
	for _, want := range []string{"message_post", "message_get"} {
		if !remoteToolSet[want] {
			t.Fatalf("remote_ai missing expected tool %q", want)
		}
	}
	for _, forbidden := range []string{"message_dispatch", "message_list", "message_wait", "message_subscriptions", "dot_send", "dot_reply"} {
		if remoteToolSet[forbidden] {
			t.Fatalf("remote_ai must NOT expose local-only or removed tool %q", forbidden)
		}
	}

	localTools, err := ListMCPTools(ctx, d.Config().MCPSocket, "")
	if err != nil {
		t.Fatalf("ListMCPTools local: %v", err)
	}
	localToolSet := map[string]bool{}
	for _, name := range localTools {
		localToolSet[name] = true
	}
	for _, want := range []string{"message_post", "message_get", "message_dispatch", "message_list", "message_wait", "message_subscriptions"} {
		if !localToolSet[want] {
			t.Fatalf("local_mcp missing expected tool %q", want)
		}
	}

	// 3. Verify events/list returns host.message definition.
	status, _, rawList := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "events/list",
		"params":  map[string]any{},
	})
	if status != http.StatusOK {
		t.Fatalf("events/list status=%d body=%s", status, string(rawList))
	}
	var listResp struct {
		Result mcpEventsListResult `json:"result"`
		Error  *jsonRPCErrorObj    `json:"error"`
	}
	if err := json.Unmarshal(rawList, &listResp); err != nil || listResp.Error != nil {
		t.Fatalf("events/list decode=%v rpcErr=%+v raw=%s", err, listResp.Error, string(rawList))
	}
	if len(listResp.Result.Events) != 1 || listResp.Result.Events[0].Name != hostMessageEventName {
		t.Fatalf("unexpected events/list result: %+v", listResp.Result)
	}

	// 4. Spin up a real HTTPS callback receiver mimicking ChatGPT MCP Events webhook endpoint.
	secretA := testWebhookSecret(0x11)
	secretB := testWebhookSecret(0x22)
	var (
		mu              sync.Mutex
		verifyCalls     int
		failNextEvent   atomic.Int32
		returnGone      atomic.Bool
		mismatchVerify  atomic.Bool
		redirectVerify  atomic.Bool
		receivedEvents  []struct {
			Path      string
			EventID   string
			SubID     string
			Timestamp string
			Signature string
			RawBody   []byte
			Envelope  map[string]any
		}
	)
	webhookSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(body, &parsed)
		if parsed["type"] == "verification" {
			if redirectVerify.Load() {
				http.Redirect(w, r, "/other", http.StatusFound)
				return
			}
			mu.Lock()
			verifyCalls++
			mu.Unlock()
			ch, _ := parsed["challenge"].(string)
			if mismatchVerify.Load() {
				ch = "wrong-challenge"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"challenge": ch})
			return
		}
		if returnGone.Load() && r.URL.Path == "/gone" {
			w.WriteHeader(http.StatusGone)
			return
		}
		if failNextEvent.Add(-1) >= 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		mu.Lock()
		receivedEvents = append(receivedEvents, struct {
			Path      string
			EventID   string
			SubID     string
			Timestamp string
			Signature string
			RawBody   []byte
			Envelope  map[string]any
		}{
			Path:      r.URL.Path,
			EventID:   r.Header.Get("webhook-id"),
			SubID:     r.Header.Get("X-MCP-Subscription-Id"),
			Timestamp: r.Header.Get("webhook-timestamp"),
			Signature: r.Header.Get("webhook-signature"),
			RawBody:   body,
			Envelope:  parsed,
		})
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer webhookSrv.Close()

	// Use test server's TLS client with redirect blocking preserved!
	tlsClient := webhookSrv.Client()
	tlsClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	d.mcpEvents.setHTTPClientForTests(tlsClient)

	// 4a. Challenge mismatch -> -32015 with reason=challenge_failed.
	mismatchVerify.Store(true)
	_, _, badChallengeRaw := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      11,
		"method":  "events/subscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"channel": "code"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code", "secret": secretA},
		},
	})
	mismatchVerify.Store(false)
	var errResp struct {
		Error *jsonRPCErrorObj `json:"error"`
	}
	if err := json.Unmarshal(badChallengeRaw, &errResp); err != nil || errResp.Error == nil || errResp.Error.Code != jsonRPCCallbackEndpointError {
		t.Fatalf("expected -32015 on challenge mismatch, got %s", string(badChallengeRaw))
	}

	// 4b. Redirect during verification -> -32015 with reason=redirect_blocked.
	redirectVerify.Store(true)
	_, _, redirectRaw := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      12,
		"method":  "events/subscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"channel": "code"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code", "secret": secretA},
		},
	})
	redirectVerify.Store(false)
	errResp.Error = nil
	if err := json.Unmarshal(redirectRaw, &errResp); err != nil || errResp.Error == nil || errResp.Error.Code != jsonRPCCallbackEndpointError {
		t.Fatalf("expected -32015 on redirect, got %s", string(redirectRaw))
	}

	// 4c. Subscribe to channel=code + target=reviewer with ttlMs: null (non-expiring).
	mu.Lock()
	verifyCalls = 0
	mu.Unlock()
	_, _, subRaw := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      13,
		"method":  "events/subscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"channel": "code", "target": "reviewer"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code", "secret": secretA},
			"ttlMs":     nil,
		},
	})
	var subResp struct {
		Result mcpEventSubscribeResult `json:"result"`
		Error  *jsonRPCErrorObj        `json:"error"`
	}
	if err := json.Unmarshal(subRaw, &subResp); err != nil || subResp.Error != nil {
		t.Fatalf("events/subscribe failed: err=%v rpcErr=%+v raw=%s", err, subResp.Error, string(subRaw))
	}
	if !strings.HasPrefix(subResp.Result.ID, "sub_") || subResp.Result.RefreshBefore != nil || subResp.Result.Cursor != nil || subResp.Result.Truncated {
		t.Fatalf("unexpected non-expiring subscribe result: %+v (raw=%s)", subResp.Result, string(subRaw))
	}
	subCodeID := subResp.Result.ID

	// Re-subscribing with reversed argument order hits verification cache and returns identical sub ID!
	_, _, subRaw2 := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      14,
		"method":  "events/subscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"target": "reviewer", "channel": "code"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code", "secret": secretA},
			"ttlMs":     3600000,
		},
	})
	var subResp2 struct {
		Result mcpEventSubscribeResult `json:"result"`
		Error  *jsonRPCErrorObj        `json:"error"`
	}
	if err := json.Unmarshal(subRaw2, &subResp2); err != nil || subResp2.Error != nil {
		t.Fatalf("re-subscribe failed: %s", string(subRaw2))
	}
	if subResp2.Result.ID != subCodeID || subResp2.Result.RefreshBefore == nil {
		t.Fatalf("expected deterministic ID %s with finite refreshBefore, got %+v", subCodeID, subResp2.Result)
	}
	mu.Lock()
	if verifyCalls != 1 {
		mu.Unlock()
		t.Fatalf("expected cached verification (verifyCalls=1), got %d", verifyCalls)
	}
	mu.Unlock()

	// Rotate signing secret on the same subscription -> triggers re-verification & dual signing!
	_, _, rotRaw := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      15,
		"method":  "events/subscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"channel": "code", "target": "reviewer"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code", "secret": secretB},
		},
	})
	if strings.Contains(string(rotRaw), `"error"`) {
		t.Fatalf("secret rotation subscribe failed: %s", string(rotRaw))
	}
	mu.Lock()
	if verifyCalls != 2 {
		mu.Unlock()
		t.Fatalf("expected re-verification on secret rotation (verifyCalls=2), got %d", verifyCalls)
	}
	mu.Unlock()

	// Subscribe a second endpoint on channel=ops (must NOT receive channel=code messages)
	// and a third endpoint /gone on channel=code that returns 410 Gone and gets auto-deleted!
	for _, extra := range []struct {
		path string
		args map[string]any
	}{
		{"/ops", map[string]any{"channel": "ops"}},
		{"/gone", map[string]any{"channel": "code"}},
	} {
		_, _, raw := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
			"jsonrpc": "2.0",
			"id":      16,
			"method":  "events/subscribe",
			"params": map[string]any{
				"name":      "host.message",
				"arguments": extra.args,
				"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + extra.path, "secret": secretA},
			},
		})
		if strings.Contains(string(raw), `"error"`) {
			t.Fatalf("extra subscribe %s failed: %s", extra.path, string(raw))
		}
	}

	// 5. Local caller sends a message via message_dispatch; /code fails once (503) then succeeds (202),
	//    /gone returns 410 and is pruned, /ops is filtered out.
	failNextEvent.Store(1)
	returnGone.Store(true)
	sendRes, err := ProbeMCP(ctx, d.Config().MCPSocket, "", "message_dispatch", map[string]any{
		"channel":  "code",
		"target":   "reviewer",
		"task_id":  "task_e2e_1",
		"text":     "Please review internal/daemon/mcpevents.go",
		"metadata": map[string]any{"repo": "codebridge"},
	})
	if err != nil || sendRes.IsError {
		t.Fatalf("message_dispatch failed: err=%v res=%+v", err, sendRes)
	}
	var sendOut dotSendOutput
	if err := json.Unmarshal(sendRes.Structured, &sendOut); err != nil {
		t.Fatalf("decode message_dispatch structured: %v (%s)", err, string(sendRes.Structured))
	}
	if sendOut.MatchedSubscriptions != 2 || sendOut.Delivered != 1 || sendOut.Failed != 1 {
		t.Fatalf("unexpected delivery stats: %+v", sendOut)
	}

	mu.Lock()
	if len(receivedEvents) != 1 {
		mu.Unlock()
		t.Fatalf("expected exactly 1 accepted webhook delivery (to /code), got %d", len(receivedEvents))
	}
	ev := receivedEvents[0]
	mu.Unlock()
	if ev.Path != "/code" || ev.SubID != subCodeID || ev.EventID != sendOut.EventID {
		t.Fatalf("unexpected webhook delivery metadata: path=%s sub=%s evt=%s wantSub=%s wantEvt=%s", ev.Path, ev.SubID, ev.EventID, subCodeID, sendOut.EventID)
	}
	// Dual-signed during rotation window: BOTH new secretB AND old secretA must verify!
	if !verifyTestStandardWebhookSig(t, secretB, ev.EventID, ev.Timestamp, ev.RawBody, ev.Signature) {
		t.Fatalf("webhook signature failed verification against new secretB: %q", ev.Signature)
	}
	if !verifyTestStandardWebhookSig(t, secretA, ev.EventID, ev.Timestamp, ev.RawBody, ev.Signature) {
		t.Fatalf("webhook signature failed dual-sign verification against old secretA: %q", ev.Signature)
	}

	// Verify /gone subscription was auto-deleted; 2 subscriptions remain (/code and /ops).
	subsRes, err := ProbeMCP(ctx, d.Config().MCPSocket, "", "message_subscriptions", map[string]any{})
	if err != nil || subsRes.IsError {
		t.Fatalf("message_subscriptions failed: err=%v res=%+v", err, subsRes)
	}
	if strings.Contains(string(subsRes.Structured), "whsec_") {
		t.Fatalf("message_subscriptions leaked secret: %s", string(subsRes.Structured))
	}
	var subsOut dotSubscriptionsOutput
	if err := json.Unmarshal(subsRes.Structured, &subsOut); err != nil {
		t.Fatalf("decode message_subscriptions: %v", err)
	}
	if len(subsOut.Subscriptions) != 2 {
		t.Fatalf("expected 2 remaining subscriptions after 410 cleanup, got %d: %+v", len(subsOut.Subscriptions), subsOut.Subscriptions)
	}

	// 6. Connect a signed Host IPC App client to verify notify.post on inbound message_post.
	notifiedCh := make(chan json.RawMessage, 4)
	appClient, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		AppVersion:   "0.1.0-test",
		Capabilities: []hostipc.Capability{hostipc.CapRuntime},
		OnNotification: func(method string, params json.RawMessage) {
			if method == hostipc.MethodNotifyPost && strings.Contains(string(params), `"host.message.received"`) {
				select {
				case notifiedCh <- params:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("hostipc.Dial app: %v", err)
	}
	defer func() { _ = appClient.Close() }()

	// Start local message_wait BEFORE remote replies to prove event-driven instant wakeup.
	waitDone := make(chan MCPProbeResult, 1)
	waitErr := make(chan error, 1)
	go func() {
		r, e := ProbeMCP(ctx, d.Config().MCPSocket, "", "message_wait", map[string]any{
			"task_id":     "task_e2e_1",
			"timeout_sec": 5,
		})
		if e != nil {
			waitErr <- e
			return
		}
		waitDone <- r
	}()
	time.Sleep(80 * time.Millisecond)

	// Remote caller posts via message_post!
	replyRes, err := ProbeMCP(ctx, d.Config().MCPSocket, token, "message_post", map[string]any{
		"task_id":         "task_e2e_1",
		"channel":         "code",
		"sender":          "dot:reviewer",
		"status":          "completed",
		"summary":         "Audit complete: no issues found.",
		"payload":         map[string]any{"findings": 0},
		"idempotency_key": "reply-task-e2e-1",
	})
	if err != nil || replyRes.IsError {
		t.Fatalf("message_post failed: err=%v res=%+v", err, replyRes)
	}

	// message_wait must wake up immediately with the inbound message.
	select {
	case err := <-waitErr:
		t.Fatalf("message_wait error: %v", err)
	case wr := <-waitDone:
		var waitOut dotWaitOutput
		if err := json.Unmarshal(wr.Structured, &waitOut); err != nil {
			t.Fatalf("decode message_wait: %v", err)
		}
		if !waitOut.Found || len(waitOut.Messages) != 1 || waitOut.Messages[0].Summary != "Audit complete: no issues found." {
			t.Fatalf("unexpected message_wait output: %+v", waitOut)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("message_wait did not wake up when message_post arrived")
	}

	// App must receive notify.post for host.message.received.
	select {
	case note := <-notifiedCh:
		if !strings.Contains(string(note), "task_e2e_1") {
			t.Fatalf("notify.post missing task_id: %s", string(note))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Host IPC App did not receive host.message.received notification")
	}

	// Duplicate message_post returns duplicate=true and triggers ZERO outbound webhooks (no feedback loop!).
	dupRes, err := ProbeMCP(ctx, d.Config().MCPSocket, token, "message_post", map[string]any{
		"task_id":         "task_e2e_1",
		"channel":         "code",
		"summary":         "duplicate retry",
		"idempotency_key": "reply-task-e2e-1",
	})
	if err != nil || dupRes.IsError {
		t.Fatalf("duplicate message_post failed: err=%v res=%+v", err, dupRes)
	}
	var dupOut dotReplyOutput
	if err := json.Unmarshal(dupRes.Structured, &dupOut); err != nil || !dupOut.Duplicate {
		t.Fatalf("expected duplicate=true, got %+v err=%v", dupOut, err)
	}
	mu.Lock()
	if len(receivedEvents) != 1 {
		mu.Unlock()
		t.Fatalf("feedback loop detected! message_post triggered extra outbound events (got %d)", len(receivedEvents))
	}
	mu.Unlock()

	// Remote caller can fetch full outbound message via message_get.
	getRes, err := ProbeMCP(ctx, d.Config().MCPSocket, token, "message_get", map[string]any{
		"message_id": sendOut.MessageID,
	})
	if err != nil || getRes.IsError {
		t.Fatalf("message_get failed: err=%v res=%+v", err, getRes)
	}
	if !strings.Contains(string(getRes.Structured), "Please review internal/daemon/mcpevents.go") {
		t.Fatalf("message_get missing expected body: %s", string(getRes.Structured))
	}

	// 7. Signed App Host IPC runtime.command (message_list, message_subscriptions, message_dispatch, message_subscription_delete).
	var cmdOut runtimeCommandOutput
	if err := appClient.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "message_list",
		Args:    json.RawMessage(`{"task_id":"task_e2e_1"}`),
	}, &cmdOut); err != nil || !cmdOut.OK {
		t.Fatalf("runtime.command message_list: err=%v out=%+v", err, cmdOut)
	}

	// 8. Unsubscribe isolation: local caller cannot unsubscribe remote_ai's subscription; remote_ai can.
	_, _, wrongUnsub := rawMCPCall(t, ctx, d.Config().MCPSocket, "", nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      20,
		"method":  "events/unsubscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"channel": "code", "target": "reviewer"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code"},
		},
	})
	if strings.Contains(string(wrongUnsub), `"error"`) {
		t.Fatalf("idempotent unsubscribe should not error: %s", string(wrongUnsub))
	}
	// Still 2 subscriptions active!
	subsRes, _ = ProbeMCP(ctx, d.Config().MCPSocket, "", "message_subscriptions", map[string]any{})
	_ = json.Unmarshal(subsRes.Structured, &subsOut)
	if len(subsOut.Subscriptions) != 2 {
		t.Fatalf("wrong principal should not have deleted remote subscription; remaining=%d", len(subsOut.Subscriptions))
	}

	// Remote owner unsubscribes /code.
	_, _, ownerUnsub := rawMCPCall(t, ctx, d.Config().MCPSocket, remoteAuth, nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      21,
		"method":  "events/unsubscribe",
		"params": map[string]any{
			"name":      "host.message",
			"arguments": map[string]any{"channel": "code", "target": "reviewer"},
			"delivery":  map[string]any{"mode": "webhook", "url": webhookSrv.URL + "/code"},
		},
	})
	if strings.Contains(string(ownerUnsub), `"error"`) {
		t.Fatalf("owner unsubscribe failed: %s", string(ownerUnsub))
	}
	subsRes, _ = ProbeMCP(ctx, d.Config().MCPSocket, "", "message_subscriptions", map[string]any{})
	_ = json.Unmarshal(subsRes.Structured, &subsOut)
	if len(subsOut.Subscriptions) != 1 {
		t.Fatalf("expected 1 subscription after owner unsubscribe, got %d", len(subsOut.Subscriptions))
	}

	// Signed App deletes the remaining subscription via runtime.command message_subscription_delete.
	if err := appClient.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "message_subscription_delete",
		Args:    json.RawMessage(`{"subscription_id":"` + subsOut.Subscriptions[0].ID + `"}`),
	}, &cmdOut); err != nil || !cmdOut.OK {
		t.Fatalf("runtime.command message_subscription_delete: err=%v out=%+v", err, cmdOut)
	}
	subsRes, _ = ProbeMCP(ctx, d.Config().MCPSocket, "", "message_subscriptions", map[string]any{})
	_ = json.Unmarshal(subsRes.Structured, &subsOut)
	if len(subsOut.Subscriptions) != 0 {
		t.Fatalf("expected 0 subscriptions after operator delete, got %d", len(subsOut.Subscriptions))
	}

	// Verify MCP SDK ClientSession still works seamlessly with capabilities.events injected!
	session := connectTestMCP(t, ctx, d.Config().MCPSocket, token)
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "message_get",
		Arguments: map[string]any{"task_id": "task_e2e_1"},
	}); err != nil {
		t.Fatalf("MCP SDK ClientSession CallTool failed: %v", err)
	}

	// 9. Signed App clears one channel via runtime.command message_channel_clear without touching other channels.
	if _, err := d.mcpEvents.dispatchDotMessage(ctx, dotSendInput{
		Text:    "keep default channel message",
		Channel: "default",
	}, "codebridge_app"); err != nil {
		t.Fatalf("dispatch default message: %v", err)
	}
	if err := appClient.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{
		Command: "message_channel_clear",
		Args:    json.RawMessage(`{"channel":"code"}`),
	}, &cmdOut); err != nil || !cmdOut.OK {
		t.Fatalf("runtime.command message_channel_clear: err=%v out=%+v", err, cmdOut)
	}
	clearDetailJSON, _ := json.Marshal(cmdOut.Detail)
	var clearDetail struct {
		Channel      string `json:"channel"`
		DeletedCount int    `json:"deleted_count"`
	}
	if err := json.Unmarshal(clearDetailJSON, &clearDetail); err != nil {
		t.Fatalf("unmarshal clear detail: %v", err)
	}
	if clearDetail.Channel != "code" || clearDetail.DeletedCount < 2 {
		t.Fatalf("unexpected clear detail: %+v", clearDetail)
	}
	codeAfterClear, err := d.mcpEvents.store.ListDotMessages(ctx, runtime.DotMessageListArgs{Channel: "code", Limit: 20})
	if err != nil {
		t.Fatalf("list code after clear: %v", err)
	}
	if len(codeAfterClear) != 0 {
		t.Fatalf("expected 0 messages in #code after clear, got %d", len(codeAfterClear))
	}
	defaultAfterClear, err := d.mcpEvents.store.ListDotMessages(ctx, runtime.DotMessageListArgs{Channel: "default", Limit: 20})
	if err != nil {
		t.Fatalf("list default after clear: %v", err)
	}
	if len(defaultAfterClear) == 0 {
		t.Fatalf("expected #default messages to remain intact after clearing #code")
	}

	// Verify NativeFilesOnly daemon does NOT advertise capabilities.events.
	nfStore, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "nf-runtime.db"))
	if err != nil {
		t.Fatalf("open nf runtime store: %v", err)
	}
	nfDaemon := testDaemon(t, func(cfg *Config) {
		cfg.NativeFilesOnly = true
		cfg.Store = nfStore
		cfg.Secrets = newMemorySecretStore()
	})
	nfCtx, nfCancel := context.WithCancel(context.Background())
	nfDone := make(chan error, 1)
	go func() { nfDone <- nfDaemon.Run(nfCtx) }()
	waitForPath(t, nfDaemon.Config().MCPSocket)
	t.Cleanup(func() {
		nfCancel()
		<-nfDone
	})
	nfStatus, _, nfBody := rawMCPCall(t, ctx, nfDaemon.Config().MCPSocket, "", nil, map[string]any{
		"jsonrpc": "2.0",
		"id":      30,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-11-25",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "nf-test", "version": "1.0"},
		},
	})
	if nfStatus != http.StatusOK {
		t.Fatalf("NativeFilesOnly initialize status=%d body=%s", nfStatus, string(nfBody))
	}
	nfPayload, _ := extractJSONRPCPayload(string(nfBody))
	var nfParsed struct {
		Result struct {
			Capabilities map[string]any `json:"capabilities"`
		} `json:"result"`
	}
	if err := json.Unmarshal(nfPayload, &nfParsed); err != nil {
		t.Fatalf("unmarshal NativeFilesOnly init: %v", err)
	}
	if _, hasEvents := nfParsed.Result.Capabilities["events"]; hasEvents {
		t.Fatalf("NativeFilesOnly daemon must NOT advertise capabilities.events: %+v", nfParsed.Result.Capabilities)
	}
}

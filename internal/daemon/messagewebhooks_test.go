package daemon

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestValidateStaticWebhookURL(t *testing.T) {
	valid := []string{
		"https://hooks.example.com/dot/events",
		"http://127.0.0.1:9000/hook",
		"http://localhost:8787/webhook",
		"http://192.168.1.50:8080/notify",
		"https://10.0.0.5/hook",
	}
	for _, raw := range valid {
		if _, err := validateStaticWebhookURL(raw); err != nil {
			t.Errorf("expected %q to be valid, got err=%v", raw, err)
		}
	}
	invalid := []string{
		"",
		"ftp://example.com/hook",
		"http://example.com/insecure-public",
		"http://169.254.169.254/latest/meta-data",
		"https://hooks.example.com/a#frag",
		"not-a-url",
	}
	for _, raw := range invalid {
		if _, err := validateStaticWebhookURL(raw); err == nil {
			t.Errorf("expected %q to be rejected", raw)
		}
	}
}

func TestStaticWebhooksCRUDDeliveryAndHMACSignature(t *testing.T) {
	dir := t.TempDir()
	rtStore, err := runtime.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	defer func() { _ = rtStore.Close() }()

	var mu sync.Mutex
	var gotBodies [][]byte
	var gotSigs []string
	var gotEvents []string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotBodies = append(gotBodies, body)
		gotSigs = append(gotSigs, r.Header.Get("X-CodeBridge-Signature"))
		gotEvents = append(gotEvents, r.Header.Get("X-CodeBridge-Event"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer receiver.Close()

	mgr := newMCPEventsManager(&runtimeStoreAdapter{store: rtStore}, nil, nil, nil, nil)
	mgr.webhooks = newMessageWebhookStore(dir)
	mgr.retryBackoffForTests = []time.Duration{}

	secret := "my-dot-hmac-secret-123"
	created, err := mgr.upsertStaticWebhook(MessageWebhookUpsertInput{
		Name:    "Local Dot Bridge",
		URL:     receiver.URL,
		Secret:  secret,
		Channel: "tasks",
	})
	if err != nil {
		t.Fatalf("upsertStaticWebhook: %v", err)
	}
	if !strings.HasPrefix(created.ID, "whk_") || !created.HasSecret || !created.Enabled {
		t.Fatalf("unexpected created view: %+v", created)
	}

	// Verify 0600 file permissions and reload persistence.
	st, err := os.Stat(filepath.Join(dir, "private", messageWebhooksFileName))
	if err != nil {
		t.Fatalf("stat webhooks file: %v", err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("webhooks file perm = %o, want 0600", st.Mode().Perm())
	}
	reloaded := newMessageWebhookStore(dir)
	listed, err := reloaded.List()
	if err != nil || len(listed) != 1 || listed[0].ID != created.ID || !listed[0].HasSecret {
		t.Fatalf("reloaded list = %+v, err=%v", listed, err)
	}

	// Non-matching channel should NOT trigger the webhook.
	miss, err := mgr.dispatchDotMessage(context.Background(), dotSendInput{
		Text:    "wrong channel",
		Channel: "other",
	}, "test")
	if err != nil {
		t.Fatalf("dispatch miss: %v", err)
	}
	if miss.MatchedSubscriptions != 0 || miss.Delivered != 0 {
		t.Fatalf("expected 0 matches for wrong channel, got %+v", miss)
	}

	// Matching channel triggers static webhook with valid HMAC-SHA256 signature.
	hit, err := mgr.dispatchDotMessage(context.Background(), dotSendInput{
		Text:     "Build succeeded on Mac",
		Channel:  "tasks",
		TaskID:   "task_build_1",
		Status:   "completed",
		Metadata: map[string]any{"exit_code": 0},
	}, "ci_hook")
	if err != nil {
		t.Fatalf("dispatch hit: %v", err)
	}
	if hit.MatchedSubscriptions != 1 || hit.Delivered != 1 || hit.Failed != 0 {
		t.Fatalf("expected 1 delivered, got %+v", hit)
	}
	if len(hit.Deliveries) != 1 || hit.Deliveries[0].Kind != "static_webhook" || hit.Deliveries[0].Name != "Local Dot Bridge" {
		t.Fatalf("unexpected delivery metadata: %+v", hit.Deliveries)
	}

	mu.Lock()
	if len(gotBodies) != 1 {
		mu.Unlock()
		t.Fatalf("received %d webhook requests, want 1", len(gotBodies))
	}
	body := gotBodies[0]
	sig := gotSigs[0]
	evName := gotEvents[0]
	mu.Unlock()

	if evName != hostMessageEventName {
		t.Fatalf("X-CodeBridge-Event = %q, want %q", evName, hostMessageEventName)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if sig != wantSig {
		t.Fatalf("signature mismatch: got %q want %q", sig, wantSig)
	}

	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("unmarshal webhook body: %v", err)
	}
	if parsed["status"] != "completed" || parsed["text"] != "Build succeeded on Mac" || parsed["task_id"] != "task_build_1" {
		t.Fatalf("unexpected webhook payload: %+v", parsed)
	}

	// Test connectivity probe endpoint.
	testRes, err := mgr.testStaticWebhook(context.Background(), created.ID)
	if err != nil || !testRes.Accepted || testRes.Status != 200 {
		t.Fatalf("testStaticWebhook = %+v, err=%v", testRes, err)
	}

	// Updating without providing Secret preserves existing secret.
	disabled := false
	updated, err := mgr.upsertStaticWebhook(MessageWebhookUpsertInput{
		ID:      created.ID,
		Name:    "Renamed Dot",
		URL:     receiver.URL,
		Channel: "tasks",
		Enabled: &disabled,
	})
	if err != nil || !updated.HasSecret || updated.Enabled || updated.Name != "Renamed Dot" {
		t.Fatalf("updated webhook = %+v, err=%v", updated, err)
	}

	// Delete works.
	deleted, err := mgr.deleteStaticWebhook(created.ID)
	if err != nil || !deleted {
		t.Fatalf("deleteStaticWebhook = (%v, %v)", deleted, err)
	}
}

func TestEmbeddedHubHooksAndMCPEvents(t *testing.T) {
	dir := t.TempDir()
	rtStore, err := runtime.Open(filepath.Join(dir, "runtime.db"))
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	defer func() { _ = rtStore.Close() }()

	var mu sync.Mutex
	var webhookPayloads []map[string]any
	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		webhookPayloads = append(webhookPayloads, p)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer webhookSrv.Close()

	cfg := DefaultConfig()
	cfg.RunDir = filepath.Join(dir, "run")
	cfg.DataDir = filepath.Join(dir, "data")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "host.sock")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.Store = &runtimeStoreAdapter{store: rtStore}
	cfg.EmbeddedHub.ListenAddr = "127.0.0.1:0"
	cfg.EmbeddedHub.AuthMode = "bearer"
	d, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	var notifiedMsgs []runtime.DotMessage
	d.mcpEvents.notify = func(msg runtime.DotMessage) {
		mu.Lock()
		notifiedMsgs = append(notifiedMsgs, msg)
		mu.Unlock()
	}
	d.mcpEvents.retryBackoffForTests = []time.Duration{}

	if _, err := d.mcpEvents.upsertStaticWebhook(MessageWebhookUpsertInput{
		Name: "Dot Receiver",
		URL:  webhookSrv.URL,
	}); err != nil {
		t.Fatalf("upsertStaticWebhook: %v", err)
	}

	if err := d.startEmbeddedHub(); err != nil {
		t.Fatalf("startEmbeddedHub: %v", err)
	}
	defer d.stopEmbeddedHub(context.Background())

	d.embeddedHub.mu.Lock()
	addr := d.embeddedHub.effectiveA
	d.embeddedHub.mu.Unlock()

	bearerToken, _, err := d.CreateEmbeddedToken(mcphub.CreateTokenRequest{
		Label:        "hook-test",
		AccountID:    authstore.DefaultAccount,
		ScopeChannel: mcphub.ScopeChannelLocalMCP,
	})
	if err != nil {
		t.Fatalf("CreateEmbeddedToken: %v", err)
	}
	baseURL := "http://" + addr

	// 1. Unauthenticated POST /hooks/task-complete MUST fail with 401.
	unauthResp, err := http.Post(baseURL+"/hooks/task-complete", "application/json", strings.NewReader(`{"text":"nope"}`))
	if err != nil {
		t.Fatalf("unauth post: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth hook status = %d, want 401", unauthResp.StatusCode)
	}

	// 2. Authenticated POST /hooks/task-complete dispatches to static webhook AND triggers Mac notify!
	reqBody := `{"text":"Deploy v2 finished","task_id":"deploy_42","sender":"deploy_script","metadata":{"env":"prod"}}`
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/hooks/task-complete", strings.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("auth hook post: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("auth hook status = %d body=%s", resp.StatusCode, string(b))
	}
	var hookOut dotSendOutput
	if err := json.NewDecoder(resp.Body).Decode(&hookOut); err != nil {
		t.Fatalf("decode hook response: %v", err)
	}
	if hookOut.Channel != "tasks" || hookOut.TaskID != "deploy_42" || hookOut.Delivered != 1 {
		t.Fatalf("unexpected hook output: %+v", hookOut)
	}

	mu.Lock()
	gotWh := len(webhookPayloads)
	gotNotify := len(notifiedMsgs)
	var firstNotify runtime.DotMessage
	if gotNotify > 0 {
		firstNotify = notifiedMsgs[0]
	}
	mu.Unlock()
	if gotWh != 1 {
		t.Fatalf("expected 1 webhook delivery, got %d", gotWh)
	}
	if gotNotify != 1 || firstNotify.Status != "completed" || firstNotify.Summary != "Deploy v2 finished" {
		t.Fatalf("expected Mac notify for task-complete hook, got count=%d first=%+v", gotNotify, firstNotify)
	}

	// 3. Authenticated GET /hooks/health reports enabled_webhooks=1.
	hReq, _ := http.NewRequest(http.MethodGet, baseURL+"/hooks/health", nil)
	hReq.Header.Set("Authorization", "Bearer "+bearerToken)
	hResp, err := http.DefaultClient.Do(hReq)
	if err != nil {
		t.Fatalf("hooks health: %v", err)
	}
	defer func() { _ = hResp.Body.Close() }()
	var health map[string]any
	_ = json.NewDecoder(hResp.Body).Decode(&health)
	if hResp.StatusCode != http.StatusOK || health["enabled_webhooks"] != float64(1) {
		t.Fatalf("hooks health status=%d body=%+v", hResp.StatusCode, health)
	}

	// 4. Embedded HTTP /mcp supports MCP Events: events/list returns host.message!
	evPayload := []byte(`{"jsonrpc":"2.0","id":7,"method":"events/list","params":{}}`)
	evReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", bytes.NewReader(evPayload))
	evReq.Header.Set("Authorization", "Bearer "+bearerToken)
	evReq.Header.Set("Content-Type", "application/json")
	evReq.Header.Set("Accept", "application/json, text/event-stream")
	evResp, err := http.DefaultClient.Do(evReq)
	if err != nil {
		t.Fatalf("embedded events/list: %v", err)
	}
	defer func() { _ = evResp.Body.Close() }()
	evBytes, _ := io.ReadAll(evResp.Body)
	if evResp.StatusCode != http.StatusOK || !strings.Contains(string(evBytes), `"host.message"`) {
		t.Fatalf("embedded events/list status=%d body=%s", evResp.StatusCode, string(evBytes))
	}

	// 5. Run completion bridge delivers terminal run event to static webhook without double-notifying Mac.
	d.dispatchRunCompletionMessage(context.Background(), runtime.CompletionEvent{
		NotificationID: "run:run_99:1",
		RunID:          "run_99",
		SessionID:      "ses_1",
		ProjectID:      "proj_demo",
		Status:         "succeeded",
		Pos:            10,
		At:             time.Now(),
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(webhookPayloads)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(webhookPayloads) != 2 {
		t.Fatalf("expected run completion bridge to deliver 2nd webhook, got %d", len(webhookPayloads))
	}
	if webhookPayloads[1]["channel"] != "runs" || webhookPayloads[1]["task_id"] != "run_99" || webhookPayloads[1]["status"] != "succeeded" {
		t.Fatalf("unexpected run completion webhook payload: %+v", webhookPayloads[1])
	}
	if len(notifiedMsgs) != 1 {
		t.Fatalf("run completion bridge must not double-notify Mac (got %d)", len(notifiedMsgs))
	}
}

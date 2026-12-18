package mcphub

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAcceptsGzipParsing(t *testing.T) {
	cases := []struct {
		headers []string
		want    bool
	}{
		{nil, false},
		{[]string{""}, false},
		{[]string{"deflate, br"}, false},
		{[]string{"gzip"}, true},
		{[]string{"br, gzip, deflate"}, true},
		{[]string{"gzip;q=0"}, false},
		{[]string{"gzip;q=0, *;q=1"}, false},
		{[]string{"*;q=0.5"}, true},
		{[]string{"x-gzip;q=0.8"}, true},
	}
	for _, tc := range cases {
		if got := acceptsGzip(tc.headers); got != tc.want {
			t.Errorf("acceptsGzip(%v) = %v, want %v", tc.headers, got, tc.want)
		}
	}
}

func TestGzipMiddlewareNeverCompressesSSEOrSmallPayloads(t *testing.T) {
	h := gzipMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data: " + strings.Repeat("x", 2048) + "\n\n"))
		case "/stream-post":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data: " + strings.Repeat("y", 2048) + "\n\n"))
		case "/small":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/large":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-cache, no-transform")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"payload":"` + strings.Repeat("codebridge-tool-schema-", 200) + `"}`))
		}
	}))

	for _, path := range []string{"/sse", "/stream-post", "/small"} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if ce := rec.Header().Get("Content-Encoding"); ce != "" {
			t.Fatalf("path %s unexpectedly compressed: Content-Encoding=%q", path, ce)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/large", nil)
	req.Header.Set("Accept-Encoding", "gzip, br")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("/large Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("/large Vary = %q, want Accept-Encoding", rec.Header().Get("Vary"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer gr.Close()
	decoded, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	if !strings.Contains(string(decoded), "codebridge-tool-schema-") {
		t.Fatalf("unexpected decoded payload: %q", string(decoded))
	}
}

type countingProvider struct {
	*fakeProvider
	listCalls atomic.Int32
}

func (c *countingProvider) ListTools(ctx context.Context, id AuthIdentity, fixedHostID string) ([]*mcp.Tool, error) {
	c.listCalls.Add(1)
	return c.fakeProvider.ListTools(ctx, id, fixedHostID)
}

func TestServerStreamableJSONResponseGzipAndSyncCache(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatalf("OpenTokenStore: %v", err)
	}
	tok, _, err := store.CreateToken(CreateTokenRequest{
		Label:        "gemini-web",
		AccountID:    "alice",
		ScopeChannel: ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	auth, err := NewAuthenticator(AuthConfig{
		Mode:        AuthModeBearer,
		Tokens:      store,
		AccountMode: AccountModeSingleUser,
	})
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}

	tools := make([]*mcp.Tool, 0, 20)
	for i := range 20 {
		tools = append(tools, &mcp.Tool{
			Name:        fmt.Sprintf("tool_%02d", i),
			Description: strings.Repeat("Inspect workspace files and symbols quickly. ", 6),
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Workspace relative path"},
				},
			},
		})
	}
	prov := &countingProvider{
		fakeProvider: &fakeProvider{tools: tools},
	}

	srv, err := NewServer(ServerConfig{
		Version:       "0.2.0-test",
		HubID:         "hub-gzip-test",
		Authenticator: auth,
		Provider:      prov,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Disable stdlib auto-decompression so we can verify raw Content-Encoding: gzip on the wire.
	rawClient := &http.Client{
		Transport: &http.Transport{
			DisableCompression: true,
		},
	}

	postMCP := func(sessionID, acceptEncoding, body string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if acceptEncoding != "" {
			req.Header.Set("Accept-Encoding", acceptEncoding)
		}
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		resp, err := rawClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, b
	}

	// 1. Initialize returns application/json and assigns Mcp-Session-Id.
	initResp, initRaw := postMCP("", "gzip", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"gemini-web","version":"1.0"}}}`)
	if initResp.StatusCode != http.StatusOK {
		t.Fatalf("initialize status = %d body=%s", initResp.StatusCode, string(initRaw))
	}
	if ct := initResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("initialize Content-Type = %q, want application/json", ct)
	}
	sessionID := initResp.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("expected Mcp-Session-Id")
	}

	// 2. notifications/initialized -> 202 Accepted, no gzip needed.
	notifResp, _ := postMCP(sessionID, "gzip", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if notifResp.StatusCode != http.StatusAccepted {
		t.Fatalf("notifications/initialized status = %d, want 202", notifResp.StatusCode)
	}

	// 3. tools/list returns gzipped application/json AND reuses recent initialize sync (listCalls stays 1).
	listResp, listWire := postMCP(sessionID, "gzip", `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("tools/list status = %d", listResp.StatusCode)
	}
	if ct := listResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("tools/list Content-Type = %q, want application/json", ct)
	}
	if ce := listResp.Header.Get("Content-Encoding"); ce != "gzip" {
		t.Fatalf("tools/list Content-Encoding = %q, want gzip", ce)
	}
	gr, err := gzip.NewReader(strings.NewReader(string(listWire)))
	if err != nil {
		t.Fatalf("gzip.NewReader tools/list: %v", err)
	}
	listDecoded, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil {
		t.Fatalf("read gzipped tools/list: %v", err)
	}
	if len(listWire)*3 >= len(listDecoded) {
		t.Fatalf("expected >=3x compression ratio: wire=%d decoded=%d", len(listWire), len(listDecoded))
	}
	var rpc map[string]any
	if err := json.Unmarshal(listDecoded, &rpc); err != nil {
		t.Fatalf("unmarshal decoded tools/list JSON: %v", err)
	}
	if got := prov.listCalls.Load(); got != 1 {
		t.Fatalf("provider ListTools calls after initialize + immediate tools/list = %d, want 1", got)
	}

	// 4. OnCatalogChanged invalidates cached tool sync and immediately reflects added tools.
	prov.fakeProvider.mu.Lock()
	prov.fakeProvider.tools = append(prov.fakeProvider.tools, &mcp.Tool{
		Name:        "tool_dynamic_new",
		Description: "Added dynamically",
		InputSchema: map[string]any{"type": "object"},
	})
	var cbs []func()
	for _, fn := range prov.fakeProvider.listeners {
		cbs = append(cbs, fn)
	}
	prov.fakeProvider.mu.Unlock()
	for _, cb := range cbs {
		cb()
	}
	// Allow async catalog sync goroutine to complete or next tools/list to resync.
	time.Sleep(30 * time.Millisecond)

	listResp2, listWire2 := postMCP(sessionID, "", `{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`)
	if listResp2.StatusCode != http.StatusOK {
		t.Fatalf("tools/list #2 status = %d", listResp2.StatusCode)
	}
	if ce := listResp2.Header.Get("Content-Encoding"); ce != "" {
		t.Fatalf("without Accept-Encoding gzip, got Content-Encoding=%q", ce)
	}
	if !strings.Contains(string(listWire2), "tool_dynamic_new") {
		t.Fatalf("expected dynamically added tool after catalog change, got: %s", string(listWire2))
	}
}

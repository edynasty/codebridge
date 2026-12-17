package mcphub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authserver"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/crypto/bcrypt"
)

type fakeProvider struct {
	mu        sync.Mutex
	multiHost bool
	hosts     []HostInfo
	tools     []*mcp.Tool
	calls     []fakeCall
	listeners map[int]func()
	nextSubID int
}

type fakeCall struct {
	AccountID    string
	ScopeChannel ScopeChannel
	FixedHostID  string
	ToolName     string
	Args         map[string]any
}

func (f *fakeProvider) IsMultiHost() bool { return f.multiHost }

func (f *fakeProvider) ListHosts(_ context.Context, id AuthIdentity) ([]HostInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []HostInfo
	for _, h := range f.hosts {
		if h.AccountID == id.AccountID && id.AllowsHost(h.HostID) {
			out = append(out, h)
		}
	}
	return out, nil
}

func (f *fakeProvider) ListTools(_ context.Context, id AuthIdentity, fixedHostID string) ([]*mcp.Tool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fixedHostID != "" && !id.AllowsHost(fixedHostID) {
		return nil, ErrHostForbidden
	}
	var out []*mcp.Tool
	for _, t := range f.tools {
		if !compat.IsUniversalAllowedTool(t, id.AllowComputer) {
			continue
		}
		out = append(out, compat.SanitizeTool(t, compat.ProfileUniversal))
	}
	return out, nil
}

func (f *fakeProvider) CallTool(_ context.Context, id AuthIdentity, fixedHostID, toolName string, args map[string]any) (*mcp.CallToolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{
		AccountID:    id.AccountID,
		ScopeChannel: id.ScopeChannel,
		FixedHostID:  fixedHostID,
		ToolName:     toolName,
		Args:         args,
	})
	f.mu.Unlock()

	if fixedHostID != "" && !id.AllowsHost(fixedHostID) {
		return nil, ErrHostForbidden
	}
	if toolName == "computer_observe" {
		return compat.SanitizeResult(&mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.ImageContent{Data: []byte("PNGDATA"), MIMEType: "image/png"},
			},
			StructuredContent: map[string]any{"frame_id": "frm_test"},
		}), nil
	}
	return compat.SanitizeResult(&mcp.CallToolResult{
		StructuredContent: map[string]any{
			"ok":            true,
			"account_id":    id.AccountID,
			"scope_channel": string(id.ScopeChannel),
			"fixed_host_id": fixedHostID,
			"tool":          toolName,
			"echo":          args["msg"],
		},
		Meta: mcp.Meta{"codebridge/approval": map[string]any{"token": "must-strip"}},
	}), nil
}

func (f *fakeProvider) OnCatalogChanged(fn func()) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listeners == nil {
		f.listeners = map[int]func(){}
	}
	id := f.nextSubID
	f.nextSubID++
	f.listeners[id] = fn
	return func() {
		f.mu.Lock()
		delete(f.listeners, id)
		f.mu.Unlock()
	}
}

func (f *fakeProvider) Close() error { return nil }

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (b bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cp := req.Clone(req.Context())
	if b.token != "" {
		cp.Header.Set("Authorization", "Bearer "+b.token)
	}
	tr := b.base
	if tr == nil {
		tr = http.DefaultTransport
	}
	return tr.RoundTrip(cp)
}

func TestServerStreamableHTTPSSEHostScopedAndSecurity(t *testing.T) {
	dir := t.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("hubpw"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	as, err := authserver.New(authserver.Config{
		Issuer:    "https://hub.example.com",
		Resource:  "https://hub.example.com/mcp",
		Users:     map[string]string{"alice": string(hash)},
		KeyPath:   filepath.Join(dir, "as.pem"),
		StorePath: filepath.Join(dir, "as.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	tokAlice, _, err := tokens.CreateToken(CreateTokenRequest{
		Label:         "alice-remote",
		AccountID:     "default",
		ScopeChannel:  ScopeChannelRemoteAI,
		AllowComputer: true,
		AllowedHosts:  []string{"mac-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tokBob, _, err := tokens.CreateToken(CreateTokenRequest{
		Label:        "bob-remote",
		AccountID:    "bob",
		ScopeChannel: ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatal(err)
	}

	auth, err := NewAuthenticator(AuthConfig{
		Mode:         AuthModeBoth,
		PublicURL:    "https://hub.example.com",
		EmbeddedMode: true,
		Tokens:       tokens,
		EmbeddedAS:   as,
		AccountMode:  AccountModeSingleUser,
	})
	if err != nil {
		t.Fatal(err)
	}

	prov := &fakeProvider{
		multiHost: true,
		hosts: []HostInfo{
			{HostID: "mac-1", Name: "MacBook", OS: "darwin", AccountID: "default", Online: true},
		},
		tools: []*mcp.Tool{
			{
				Name:        "echo_tool",
				Description: "Echoes msg",
				InputSchema: map[string]any{
					"$schema":              "https://json-schema.org/draft/2020-12/schema",
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"msg": map[string]any{"type": []any{"string", "null"}},
					},
				},
			},
			{
				Name:        "computer_observe",
				Description: "Capture screen",
				InputSchema: map[string]any{"type": "object"},
			},
			{
				Name:        "preview_view",
				Description: "Must be hidden",
				InputSchema: map[string]any{"type": "object"},
			},
		},
	}

	srv, err := NewServer(ServerConfig{
		Version:        "test-1.0",
		PublicURL:      "https://hub.example.com",
		Authenticator:  auth,
		EmbeddedAS:     as,
		Provider:       prov,
		SessionTimeout: 5 * time.Minute,
		MaxSessions:    2,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. /healthz works without auth.
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", resp.StatusCode)
	}

	// 2. Unauthenticated /mcp returns 401 + RFC 9728 WWW-Authenticate.
	resp, err = http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
		t.Fatalf("unauth /mcp = %d hdr=%q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	// 3. DNS Rebinding evil Host header returns 403.
	evilReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{}`))
	evilReq.Host = "evil.attacker.test:8090"
	evilReq.Header.Set("Authorization", "Bearer "+tokAlice)
	resp, err = http.DefaultClient.Do(evilReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("evil Host status = %d, want 403", resp.StatusCode)
	}

	// 4. Stateful Streamable HTTP /mcp end-to-end with Bearer token.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	aliceHTTP := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: tokAlice}}
	client := mcp.NewClient(&mcp.Implementation{Name: "muse-test", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: aliceHTTP,
	}, nil)
	if err != nil {
		t.Fatalf("StreamableClientTransport connect: %v", err)
	}
	if session.ID() == "" {
		t.Fatal("expected stateful Mcp-Session-Id to be assigned")
	}

	// Verify cross-account session hijack is rejected (Bob presenting Alice's Mcp-Session-Id).
	hijackReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	hijackReq.Header.Set("Authorization", "Bearer "+tokBob)
	hijackReq.Header.Set("Content-Type", "application/json")
	hijackReq.Header.Set("Accept", "application/json, text/event-stream")
	hijackReq.Header.Set("Mcp-Session-Id", session.ID())
	resp, err = http.DefaultClient.Do(hijackReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-account session reuse status = %d, want 403 or 404", resp.StatusCode)
	}

	listRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range listRes.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "echo_tool") || !slices.Contains(names, "computer_observe") || slices.Contains(names, "preview_view") {
		t.Fatalf("unexpected tools: %v", names)
	}

	callRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo_tool",
		Arguments: map[string]any{"msg": "hello-universal"},
	})
	if err != nil || callRes.IsError {
		t.Fatalf("CallTool echo_tool: err=%v res=%+v", err, callRes)
	}
	if len(callRes.Meta) != 0 {
		t.Fatalf("sensitive meta leaked: %+v", callRes.Meta)
	}
	if len(callRes.Content) == 0 {
		t.Fatal("expected TextContent fallback")
	}

	imgRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "computer_observe"})
	if err != nil || imgRes.IsError {
		t.Fatalf("CallTool computer_observe: err=%v res=%+v", err, imgRes)
	}
	if len(imgRes.Content) != 2 {
		t.Fatalf("expected ImageContent + TextContent, got %d items", len(imgRes.Content))
	}

	// 5. Legacy SSE /sse + /messages works end-to-end (uses 2nd session slot).
	sseClient := mcp.NewClient(&mcp.Implementation{Name: "legacy-sse-test", Version: "1.0"}, nil)
	sseSession, err := sseClient.Connect(ctx, &mcp.SSEClientTransport{
		Endpoint:   ts.URL + "/sse",
		HTTPClient: aliceHTTP,
	}, nil)
	if err != nil {
		t.Fatalf("SSEClientTransport connect: %v", err)
	}
	sseRes, err := sseSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo_tool",
		Arguments: map[string]any{"msg": "via-sse"},
	})
	if err != nil || sseRes.IsError {
		t.Fatalf("SSE CallTool: err=%v res=%+v", err, sseRes)
	}

	// Verify ConnectedClients exposes both Streamable HTTP and SSE app identities without leaking raw Mcp-Session-Id.
	liveClients := srv.ConnectedClients()
	if len(liveClients) != 2 {
		t.Fatalf("ConnectedClients count = %d, want 2 (%+v)", len(liveClients), liveClients)
	}
	seenApps := map[string]string{}
	for _, c := range liveClients {
		if c.SessionID == session.ID() || !strings.HasPrefix(c.SessionID, "sess_") {
			t.Fatalf("session fingerprint leaked raw ID or malformed: %+v", c)
		}
		seenApps[c.ClientName] = c.Transport
	}
	if seenApps["muse-test"] != "streamable_http" || seenApps["legacy-sse-test"] != "sse" {
		t.Fatalf("unexpected connected clients map: %+v", seenApps)
	}

	// 6. MaxSessions=2 enforced on 3rd concurrent stateful session.
	thirdClient := mcp.NewClient(&mcp.Implementation{Name: "third-test", Version: "1.0"}, nil)
	if _, err := thirdClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: aliceHTTP,
		MaxRetries: -1,
	}, nil); err == nil {
		t.Fatal("expected 3rd concurrent session to be rejected by MaxSessions=2")
	}

	// Close previous sessions to free slots.
	_ = sseSession.Close()
	_ = session.Close()

	// Wait briefly for SSE defer cleanup.
	time.Sleep(50 * time.Millisecond)

	// 7. Host-scoped /hosts/mac-1/mcp routes fixedHostID="mac-1" and OAuth token works too.
	jwtTok := mintTestOAuthToken(t, as, "alice", "hubpw", "https://hub.example.com/hosts/mac-1/mcp")
	oauthHTTP := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: jwtTok}}
	hostClient := mcp.NewClient(&mcp.Implementation{Name: "gemini-oauth", Version: "1.0"}, nil)
	hostSession, err := hostClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/hosts/mac-1/mcp",
		HTTPClient: oauthHTTP,
	}, nil)
	if err != nil {
		t.Fatalf("host-scoped OAuth connect: %v", err)
	}
	defer hostSession.Close()

	hostCall, err := hostSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo_tool",
		Arguments: map[string]any{"msg": "scoped"},
	})
	if err != nil || hostCall.IsError {
		t.Fatalf("host-scoped CallTool: err=%v res=%+v", err, hostCall)
	}
	raw, _ := json.Marshal(hostCall.StructuredContent)
	if !strings.Contains(string(raw), `"fixed_host_id":"mac-1"`) {
		t.Fatalf("expected fixed_host_id=mac-1, got %s", string(raw))
	}
}

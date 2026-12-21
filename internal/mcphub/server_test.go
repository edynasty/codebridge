package mcphub

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	ClientName   string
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

func (f *fakeProvider) CallTool(ctx context.Context, id AuthIdentity, fixedHostID, toolName string, args map[string]any) (*mcp.CallToolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{
		AccountID:    id.AccountID,
		ScopeChannel: id.ScopeChannel,
		FixedHostID:  fixedHostID,
		ToolName:     toolName,
		ClientName:   CallerClientNameFromContext(ctx),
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

func TestServerRootPathMCPCompatibilityAndUnknownPath404(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatalf("OpenTokenStore: %v", err)
	}
	remoteTok, _, err := store.CreateToken(CreateTokenRequest{
		Label:        "muse-root",
		AccountID:    "alice",
		ScopeChannel: ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}

	pwHash, err := bcrypt.GenerateFromPassword([]byte("hubpw"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	as, err := authserver.New(authserver.Config{
		Issuer:    "https://hub.example.com",
		Users:     map[string]string{"alice": string(pwHash)},
		KeyPath:   filepath.Join(dir, "as.pem"),
		StorePath: filepath.Join(dir, "as-store.json"),
	})
	if err != nil {
		t.Fatalf("authserver.New: %v", err)
	}

	auth, err := NewAuthenticator(AuthConfig{
		Mode:        AuthModeBoth,
		PublicURL:   "https://hub.example.com",
		Tokens:      store,
		EmbeddedAS:  as,
		AccountMode: AccountModeSingleUser,
	})
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}

	prov := &fakeProvider{
		tools: []*mcp.Tool{
			{
				Name:        "echo_tool",
				Description: "Echo test tool",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"msg":{"type":"string"}}}`),
			},
		},
	}

	srv, err := NewServer(ServerConfig{
		Version:       "test-root",
		HubID:         "hub_root",
		PublicURL:     "https://hub.example.com",
		Authenticator: auth,
		EmbeddedAS:    as,
		Provider:      prov,
		MaxSessions:   8,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Unauthenticated POST / triggers RFC 9728 401 with root resource metadata.
	unauthResp, err := http.Post(ts.URL+"/", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("unauth POST /: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth POST / status = %d, want 401", unauthResp.StatusCode)
	}
	wwwAuth := unauthResp.Header.Get("WWW-Authenticate")
	if !strings.Contains(wwwAuth, `resource_metadata="https://hub.example.com/.well-known/oauth-protected-resource"`) {
		t.Fatalf("unexpected WWW-Authenticate for root /: %q", wwwAuth)
	}

	// 2. Non-root unknown paths still fail closed with 404 Not Found.
	notFoundResp, err := http.Get(ts.URL + "/does-not-exist")
	if err != nil {
		t.Fatalf("GET /does-not-exist: %v", err)
	}
	_ = notFoundResp.Body.Close()
	if notFoundResp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /does-not-exist status = %d, want 404", notFoundResp.StatusCode)
	}

	// 3. Untrusted Host on / is blocked by HostAndOriginGuard (403).
	evilReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/", strings.NewReader(`{}`))
	evilReq.Host = "evil.example"
	evilResp, err := ts.Client().Do(evilReq)
	if err != nil {
		t.Fatalf("evil Host POST /: %v", err)
	}
	_ = evilResp.Body.Close()
	if evilResp.StatusCode != http.StatusForbidden {
		t.Fatalf("evil Host POST / status = %d, want 403", evilResp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 4. OAuth token with root audience (https://hub.example.com) works on "/".
	rootJWT := mintTestOAuthToken(t, as, "alice", "hubpw", "https://hub.example.com")
	rootClient := mcp.NewClient(&mcp.Implementation{Name: "muse-root-aud", Version: "1.0"}, nil)
	rootSession, err := rootClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: rootJWT}},
	}, nil)
	if err != nil {
		t.Fatalf("Connect / with root aud JWT: %v", err)
	}
	res1, err := rootSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo_tool",
		Arguments: map[string]any{"msg": "from-root-aud"},
	})
	_ = rootSession.Close()
	if err != nil || res1.IsError {
		t.Fatalf("CallTool via / (root aud): err=%v res=%+v", err, res1)
	}

	// 5. OAuth token with /mcp audience (https://hub.example.com/mcp) also works on "/".
	mcpJWT := mintTestOAuthToken(t, as, "alice", "hubpw", "https://hub.example.com/mcp")
	mcpAudClient := mcp.NewClient(&mcp.Implementation{Name: "muse-mcp-aud", Version: "1.0"}, nil)
	mcpAudSession, err := mcpAudClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL,
		HTTPClient: &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: mcpJWT}},
	}, nil)
	if err != nil {
		t.Fatalf("Connect / with /mcp aud JWT: %v", err)
	}
	res2, err := mcpAudSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo_tool",
		Arguments: map[string]any{"msg": "from-mcp-aud"},
	})
	_ = mcpAudSession.Close()
	if err != nil || res2.IsError {
		t.Fatalf("CallTool via / (/mcp aud): err=%v res=%+v", err, res2)
	}

	// 6. Static remote Bearer token also works on "/".
	bearerClient := mcp.NewClient(&mcp.Implementation{Name: "bearer-root", Version: "1.0"}, nil)
	bearerSession, err := bearerClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: remoteTok}},
	}, nil)
	if err != nil {
		t.Fatalf("Connect / with Bearer token: %v", err)
	}
	res3, err := bearerSession.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo_tool",
		Arguments: map[string]any{"msg": "from-bearer"},
	})
	_ = bearerSession.Close()
	if err != nil || res3.IsError {
		t.Fatalf("CallTool via / (Bearer): err=%v res=%+v", err, res3)
	}
}

func TestServerConnectedClientsDeduplicatesRepeatedSessionsAndPropagatesCallerName(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	museTok, _, err := store.CreateToken(CreateTokenRequest{
		Label:        "Muse",
		AccountID:    "alice",
		ScopeChannel: ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatal(err)
	}
	geminiTok, _, err := store.CreateToken(CreateTokenRequest{
		Label:        "Gemini Web",
		AccountID:    "alice",
		ScopeChannel: ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatal(err)
	}

	auth, err := NewAuthenticator(AuthConfig{
		Mode:      AuthModeBearer,
		PublicURL: "https://hub.example.com",
		Tokens:    store,
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{
		tools: []*mcp.Tool{{
			Name:        "echo_tool",
			Description: "echo",
			InputSchema: map[string]any{"type": "object"},
		}},
	}
	srv, err := NewServer(ServerConfig{
		Version:       "0.2.0-test",
		PublicURL:     "https://hub.example.com",
		Authenticator: auth,
		Provider:      provider,
		MaxSessions:   10,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Open 3 separate Streamable HTTP sessions for Muse (generic MCP client name falls back to token label "Muse").
	museHTTP := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: museTok}}
	var museSessions []*mcp.ClientSession
	for range 3 {
		c := mcp.NewClient(&mcp.Implementation{Name: "python-sdk", Version: "1.0"}, nil)
		s, err := c.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:   ts.URL + "/mcp",
			HTTPClient: museHTTP,
		}, nil)
		if err != nil {
			t.Fatalf("muse Connect: %v", err)
		}
		museSessions = append(museSessions, s)
		if _, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "echo_tool"}); err != nil {
			t.Fatalf("muse CallTool: %v", err)
		}
	}
	defer func() {
		for _, s := range museSessions {
			_ = s.Close()
		}
	}()

	// Open 1 session for Gemini Web.
	geminiHTTP := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: geminiTok}}
	gc := mcp.NewClient(&mcp.Implementation{Name: "mcp-client", Version: "2.0"}, nil)
	gs, err := gc.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: geminiHTTP,
	}, nil)
	if err != nil {
		t.Fatalf("gemini Connect: %v", err)
	}
	defer gs.Close()
	if _, err := gs.CallTool(ctx, &mcp.CallToolParams{Name: "echo_tool"}); err != nil {
		t.Fatalf("gemini CallTool: %v", err)
	}

	// ConnectedClients must deduplicate the 3 Muse sessions into 1 entry with SessionCount=3,
	// alongside 1 Gemini Web entry -> 2 unique apps total (while ActiveSessions == 4).
	if active := srv.ActiveSessions(); active != 4 {
		t.Fatalf("ActiveSessions = %d, want 4", active)
	}
	live := srv.ConnectedClients()
	if len(live) != 2 {
		t.Fatalf("ConnectedClients count = %d, want 2 deduplicated apps: %+v", len(live), live)
	}
	byName := map[string]ConnectedClientInfo{}
	for _, c := range live {
		byName[c.ClientName] = c
	}
	if byName["Muse"].SessionCount != 3 {
		t.Fatalf("Muse SessionCount = %d, want 3 (%+v)", byName["Muse"].SessionCount, byName["Muse"])
	}
	if byName["Muse"].RequestCount < 6 {
		t.Fatalf("Muse aggregated RequestCount = %d, want >= 6", byName["Muse"].RequestCount)
	}
	if byName["Gemini Web"].SessionCount != 1 {
		t.Fatalf("Gemini Web SessionCount = %d, want 1 (%+v)", byName["Gemini Web"].SessionCount, byName["Gemini Web"])
	}

	// Verify ToolProvider received resolved caller names via context.
	provider.mu.Lock()
	calls := append([]fakeCall(nil), provider.calls...)
	provider.mu.Unlock()
	if len(calls) != 4 {
		t.Fatalf("provider calls = %d, want 4", len(calls))
	}
	for i := range 3 {
		if calls[i].ClientName != "Muse 1.0" {
			t.Fatalf("call[%d].ClientName = %q, want Muse 1.0", i, calls[i].ClientName)
		}
	}
	if calls[3].ClientName != "Gemini Web 2.0" {
		t.Fatalf("call[3].ClientName = %q, want Gemini Web 2.0", calls[3].ClientName)
	}
}

func TestResolvedClientIdentityFallbacksAndGenericSDKNames(t *testing.T) {
	t.Run("oauth client overrides generic typescript-sdk name", func(t *testing.T) {
		ms := &sessionMCPServer{
			id:            AuthIdentity{Kind: "oauth", ClientID: "cb-1", ClientName: "Gemini Web"},
			clientName:    "mcp-typescript-sdk",
			clientVersion: "1.2.3",
		}
		name, ver := ms.resolvedClientIdentityLocked()
		if name != "Gemini Web" || ver != "1.2.3" {
			t.Fatalf("got (%q, %q), want (Gemini Web, 1.2.3)", name, ver)
		}
	})

	t.Run("non-generic User-Agent beats generic desktop token label", func(t *testing.T) {
		ms := &sessionMCPServer{
			id:            AuthIdentity{Kind: "bearer", TokenLabel: "macOS Desktop (Remote AI)"},
			clientName:    "mcp-client",
			clientVersion: "1.0",
			userAgent:     "Muse/2.1",
		}
		name, ver := ms.resolvedClientIdentityLocked()
		if name != "Muse/2.1" || ver != "1.0" {
			t.Fatalf("got (%q, %q), want (Muse/2.1, 1.0)", name, ver)
		}
	})

	t.Run("generic HTTP User-Agent falls back to token label", func(t *testing.T) {
		ms := &sessionMCPServer{
			id:            AuthIdentity{Kind: "bearer", TokenLabel: "macOS Desktop (Remote AI)"},
			clientName:    "python-sdk",
			clientVersion: "0.9",
			userAgent:     "python-httpx/0.28",
		}
		name, ver := ms.resolvedClientIdentityLocked()
		if name != "macOS Desktop (Remote AI)" || ver != "0.9" {
			t.Fatalf("got (%q, %q), want (macOS Desktop (Remote AI), 0.9)", name, ver)
		}
	})

	t.Run("custom non-generic token label still beats User-Agent", func(t *testing.T) {
		ms := &sessionMCPServer{
			id:            AuthIdentity{Kind: "bearer", TokenLabel: "Muse"},
			clientName:    "mcp-client",
			clientVersion: "1.0",
			userAgent:     "CustomProxy/1.0",
		}
		name, ver := ms.resolvedClientIdentityLocked()
		if name != "Muse" || ver != "1.0" {
			t.Fatalf("got (%q, %q), want (Muse, 1.0)", name, ver)
		}
	})
}

func TestServerStatelessModeCachesClientAndTracksConnectedClients(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), true)
	if err != nil {
		t.Fatalf("OpenTokenStore: %v", err)
	}
	tok, _, err := store.CreateToken(CreateTokenRequest{
		Label:        "Gemini Stateless",
		AccountID:    "alice",
		ScopeChannel: ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	auth, err := NewAuthenticator(AuthConfig{
		Mode:         AuthModeBearer,
		EmbeddedMode: true,
		Tokens:       store,
		AccountMode:  AccountModeSingleUser,
	})
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	prov := &fakeProvider{
		tools: []*mcp.Tool{
			{
				Name:        "echo_tool",
				Description: "Echoes msg",
				InputSchema: map[string]any{"type": "object"},
			},
		},
	}
	srv, err := NewServer(ServerConfig{
		Version:       "test",
		HubID:         "hub-stateless",
		Authenticator: auth,
		Provider:      prov,
		Stateless:     true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	httpClient := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: tok}}
	client := mcp.NewClient(&mcp.Implementation{Name: "Gemini Web", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   ts.URL + "/mcp",
		HTTPClient: httpClient,
	}, nil)
	if err != nil {
		t.Fatalf("stateless connect: %v", err)
	}
	defer session.Close()

	for range 2 {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name:      "echo_tool",
			Arguments: map[string]any{"msg": "hi"},
		})
		if err != nil || res.IsError {
			t.Fatalf("stateless CallTool: err=%v res=%+v", err, res)
		}
	}

	if got := srv.ActiveSessions(); got != 1 {
		t.Fatalf("ActiveSessions() = %d, want 1 cached stateless client", got)
	}
	clients := srv.ConnectedClients()
	if len(clients) != 1 {
		t.Fatalf("ConnectedClients() = %+v, want 1 entry", clients)
	}
}

func mintEmbeddedOAuthAccessToken(t *testing.T, as *authserver.Server, clientID, clientSecret, redirectURI, resource string) string {
	t.Helper()
	verifier := "test-pkce-verifier-0123456789abcdef0123456789abcdef"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	authForm := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"response_type":         {"code"},
		"scope":                 {"codebridge.mcp"},
		"state":                 {"st-revoke"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"resource":              {resource},
		"username":              {"admin"},
		"password":              {"pw-test"},
		"decision":              {"approve"},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(authForm.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	as.Authorize()(authRec, authReq)
	if authRec.Code != http.StatusFound {
		t.Fatalf("authorize status = %d, body = %s", authRec.Code, authRec.Body.String())
	}
	loc, err := url.Parse(authRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect: %v", err)
	}
	code := loc.Query().Get("code")
	if code == "" {
		t.Fatalf("missing authorization code in redirect: %s", loc.String())
	}

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code_verifier": {verifier},
		"resource":      {resource},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	as.Token()(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("token status = %d, body = %s", tokRec.Code, tokRec.Body.String())
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &out); err != nil || out.AccessToken == "" {
		t.Fatalf("decode token response: err=%v body=%s", err, tokRec.Body.String())
	}
	return out.AccessToken
}

func TestServerRevokedOAuthClientEvictedImmediately(t *testing.T) {
	for _, stateless := range []bool{true, false} {
		name := "stateful"
		if stateless {
			name = "stateless"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			hash, err := bcrypt.GenerateFromPassword([]byte("pw-test"), bcrypt.MinCost)
			if err != nil {
				t.Fatal(err)
			}
			const issuer = "https://hub.example.com"
			const redirectURI = "https://oauth-redirect.googleusercontent.com/r/test"
			as, err := authserver.New(authserver.Config{
				Issuer:    issuer,
				Resource:  issuer,
				Users:     map[string]string{"admin": string(hash)},
				KeyPath:   filepath.Join(dir, "as-key.pem"),
				StorePath: filepath.Join(dir, "as-store.json"),
			})
			if err != nil {
				t.Fatalf("authserver.New: %v", err)
			}
			auth, err := NewAuthenticator(AuthConfig{
				Mode:            AuthModeOAuth,
				PublicURL:       issuer,
				EmbeddedMode:    true,
				EmbeddedAS:      as,
				AccountMode:     AccountModeSingleUser,
				AllowedSubjects: []string{"admin"},
			})
			if err != nil {
				t.Fatalf("NewAuthenticator: %v", err)
			}
			prov := &fakeProvider{
				tools: []*mcp.Tool{{
					Name:        "echo_tool",
					Description: "Echoes msg",
					InputSchema: map[string]any{"type": "object"},
				}},
			}
			srv, err := NewServer(ServerConfig{
				Version:       "test",
				HubID:         "hub-revoke",
				PublicURL:     issuer,
				Authenticator: auth,
				EmbeddedAS:    as,
				Provider:      prov,
				Stateless:     stateless,
			})
			if err != nil {
				t.Fatalf("NewServer: %v", err)
			}
			defer srv.Close()

			ts := httptest.NewServer(srv.Handler())
			defer ts.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			// 1. Create and connect old Gemini Web client.
			oldClient, oldSecret, err := as.CreateStaticClient("Gemini Web", []string{redirectURI})
			if err != nil {
				t.Fatalf("CreateStaticClient old: %v", err)
			}
			oldTok := mintEmbeddedOAuthAccessToken(t, as, oldClient.ClientID, oldSecret, redirectURI, issuer+"/mcp")
			oldHTTP := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: oldTok}}
			c1 := mcp.NewClient(&mcp.Implementation{Name: "Gemini", Version: "1.0.0"}, nil)
			s1, err := c1.Connect(ctx, &mcp.StreamableClientTransport{
				Endpoint:   ts.URL + "/mcp",
				HTTPClient: oldHTTP,
			}, nil)
			if err != nil {
				t.Fatalf("old client connect: %v", err)
			}
			defer s1.Close()
			if res, err := s1.CallTool(ctx, &mcp.CallToolParams{Name: "echo_tool"}); err != nil || res.IsError {
				t.Fatalf("old client CallTool: err=%v res=%+v", err, res)
			}
			if clients := srv.ConnectedClients(); len(clients) != 1 || clients[0].OAuthClientID != oldClient.ClientID {
				t.Fatalf("ConnectedClients before revoke = %+v, want 1 old client", clients)
			}

			// 2. Revoke old Gemini Web client and evict sessions.
			if !as.DeleteClient(oldClient.ClientID) {
				t.Fatal("DeleteClient(old) returned false")
			}
			srv.EvictOAuthClient(oldClient.ClientID)
			if got := srv.ActiveSessions(); got != 0 {
				t.Fatalf("ActiveSessions after revoke = %d, want 0", got)
			}
			if clients := srv.ConnectedClients(); len(clients) != 0 {
				t.Fatalf("ConnectedClients after revoke = %+v, want empty", clients)
			}

			// 3. Old unexpired access token must immediately fail with 401 and must NOT resurrect a ghost session.
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"tools/list","params":{}}`))
			req.Header.Set("Authorization", "Bearer "+oldTok)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatalf("revoked token request: %v", err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("revoked client token status = %d, want 401", resp.StatusCode)
			}
			if clients := srv.ConnectedClients(); len(clients) != 0 {
				t.Fatalf("revoked client resurrected ghost session: %+v", clients)
			}

			// 4. Add and connect new Gemini Web client -> ConnectedClients must show ONLY 1 Gemini Web.
			newClient, newSecret, err := as.CreateStaticClient("Gemini Web", []string{redirectURI})
			if err != nil {
				t.Fatalf("CreateStaticClient new: %v", err)
			}
			newTok := mintEmbeddedOAuthAccessToken(t, as, newClient.ClientID, newSecret, redirectURI, issuer+"/mcp")
			newHTTP := &http.Client{Transport: bearerRoundTripper{base: ts.Client().Transport, token: newTok}}
			c2 := mcp.NewClient(&mcp.Implementation{Name: "Gemini", Version: "1.0.0"}, nil)
			s2, err := c2.Connect(ctx, &mcp.StreamableClientTransport{
				Endpoint:   ts.URL + "/mcp",
				HTTPClient: newHTTP,
			}, nil)
			if err != nil {
				t.Fatalf("new client connect: %v", err)
			}
			defer s2.Close()
			if res, err := s2.CallTool(ctx, &mcp.CallToolParams{Name: "echo_tool"}); err != nil || res.IsError {
				t.Fatalf("new client CallTool: err=%v res=%+v", err, res)
			}
			clients := srv.ConnectedClients()
			if len(clients) != 1 || clients[0].OAuthClientID != newClient.ClientID {
				t.Fatalf("ConnectedClients after re-add = %+v, want ONLY 1 new Gemini Web", clients)
			}
		})
	}
}

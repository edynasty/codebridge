package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type testBearerTransport struct {
	token string
}

func (t testBearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cp := req.Clone(req.Context())
	if t.token != "" {
		cp.Header.Set("Authorization", "Bearer "+t.token)
	}
	return http.DefaultTransport.RoundTrip(cp)
}

func TestEmbeddedHubDisabledByDefault(t *testing.T) {
	d := startDaemon(t, nil)
	st := d.EmbeddedHubStatus()
	if st.Enabled || st.Running || st.EffectiveAddr != "" {
		t.Fatalf("expected embedded hub disabled by default, got %+v", st)
	}
}

func TestEmbeddedHubRefusesUnprotectedNonLoopback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.RunDir = t.TempDir()
	cfg.DataDir = t.TempDir()
	cfg.DerivePaths(map[string]bool{})
	cfg.Tunnel.Enabled = false
	cfg.EmbeddedHub.ListenAddr = "0.0.0.0:8099"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected Validate to fail closed on 0.0.0.0 without TLS/reverse-proxy/insecure-lan")
	}
}

func TestEmbeddedHubDualChannelLocalAndRemotePrincipalsAndSSE(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_emb_hub"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.EmbeddedHub.ListenAddr = "127.0.0.1:0"
		cfg.EmbeddedHub.AuthMode = "bearer"
	})

	var st EmbeddedHubStatus
	deadline := time.Now().Add(3 * time.Second)
	for {
		st = d.EmbeddedHubStatus()
		if st.Running || st.LastError != "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !st.Enabled || !st.Running || st.EffectiveAddr == "" || st.LocalHubID == "" {
		t.Fatalf("embedded hub not running as expected: %+v", st)
	}
	wantRemotePrincipal := "hub:embedded:" + st.LocalHubID
	if st.PrincipalID != wantRemotePrincipal {
		t.Fatalf("PrincipalID = %q, want %q", st.PrincipalID, wantRemotePrincipal)
	}

	baseURL := "http://" + st.EffectiveAddr

	// Unauthenticated /mcp must fail closed with 401.
	resp, err := http.Post(baseURL+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("unauth POST /mcp: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d, want 401", resp.StatusCode)
	}

	// Mint local_mcp token and remote_ai token.
	localTok, _, err := d.RotateEmbeddedLocalToken(nil)
	if err != nil {
		t.Fatalf("RotateEmbeddedLocalToken: %v", err)
	}
	remoteTok, _, err := d.CreateEmbeddedToken(mcphub.CreateTokenRequest{
		Label:        "muse-remote",
		AccountID:    "default",
		ScopeChannel: mcphub.ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatalf("CreateEmbeddedToken: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. local_mcp token over Streamable HTTP /mcp -> CallerLocalMCP.
	localClient := mcp.NewClient(&mcp.Implementation{Name: "local-http-test", Version: "1.0"}, nil)
	localSess, err := localClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: &http.Client{Transport: testBearerTransport{token: localTok}},
	}, nil)
	if err != nil {
		t.Fatalf("connect local_mcp /mcp: %v", err)
	}
	defer localSess.Close()

	hLocal, err := localSess.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || hLocal.IsError {
		t.Fatalf("health (local_mcp): err=%v res=%+v", err, hLocal)
	}
	rawLocal, _ := json.Marshal(hLocal.StructuredContent)
	var outLocal healthOutput
	_ = json.Unmarshal(rawLocal, &outLocal)
	if outLocal.CallerClass != string(CallerLocalMCP) {
		t.Fatalf("local_mcp caller_class = %q, want %q", outLocal.CallerClass, CallerLocalMCP)
	}

	// 2. remote_ai token over Legacy SSE /sse -> CallerRemoteAI with principal hub:embedded:<localHubID>.
	remoteClient := mcp.NewClient(&mcp.Implementation{Name: "muse-sse-test", Version: "1.0"}, nil)
	remoteSess, err := remoteClient.Connect(ctx, &mcp.SSEClientTransport{
		Endpoint:   baseURL + "/sse",
		HTTPClient: &http.Client{Transport: testBearerTransport{token: remoteTok}},
	}, nil)
	if err != nil {
		t.Fatalf("connect remote_ai /sse: %v", err)
	}
	defer remoteSess.Close()

	hRemote, err := remoteSess.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || hRemote.IsError {
		t.Fatalf("health (remote_ai): err=%v res=%+v", err, hRemote)
	}
	rawRemote, _ := json.Marshal(hRemote.StructuredContent)
	var outRemote healthOutput
	_ = json.Unmarshal(rawRemote, &outRemote)
	if outRemote.CallerClass != string(CallerRemoteAI) {
		t.Fatalf("remote_ai caller_class = %q, want %q", outRemote.CallerClass, CallerRemoteAI)
	}

	// Verify schema v15 mcp_tool_calls persisted the distinct embedded hub principal!
	adapter := store.(*runtimeStoreAdapter)
	listRes, err := adapter.store.ListToolCalls(ctx, runtime.ToolCallsListArgs{
		PrincipalID: wantRemotePrincipal,
		Limit:       10,
	}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls: %v", err)
	}
	if len(listRes.Calls) == 0 {
		t.Fatalf("expected audited tool call under principal %q, got 0", wantRemotePrincipal)
	}
	t.Logf("SSE audited client_name=%q principal=%q tool=%q", listRes.Calls[0].ClientName, listRes.Calls[0].PrincipalID, listRes.Calls[0].ToolName)
	if !strings.Contains(listRes.Calls[0].ClientName, "muse-sse-test") {
		t.Fatalf("audited client_name = %q, want to contain muse-sse-test (NOT codebridge-embedded-hub)", listRes.Calls[0].ClientName)
	}

	// 3. Rotating local_mcp token immediately invalidates the old local token.
	newLocalTok, _, err := d.RotateEmbeddedLocalToken(nil)
	if err != nil || newLocalTok == localTok {
		t.Fatalf("RotateEmbeddedLocalToken second call failed: err=%v", err)
	}
	oldReq, _ := http.NewRequest(http.MethodPost, baseURL+"/mcp", strings.NewReader(`{}`))
	oldReq.Header.Set("Authorization", "Bearer "+localTok)
	resp, err = http.DefaultClient.Do(oldReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("rotated old token status = %d, want 401", resp.StatusCode)
	}

	// 4. Live disable via ConfigureEmbeddedHub shuts down listener cleanly.
	disabledSt, err := d.ConfigureEmbeddedHub(ctx, EmbeddedHubOverride{Enabled: false})
	if err != nil {
		t.Fatalf("ConfigureEmbeddedHub disable: %v", err)
	}
	if disabledSt.Enabled || disabledSt.Running {
		t.Fatalf("expected disabled status, got %+v", disabledSt)
	}
}

type testHostBearerTransport struct {
	token string
	host  string
}

func (t testHostBearerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cp := req.Clone(req.Context())
	if t.token != "" {
		cp.Header.Set("Authorization", "Bearer "+t.token)
	}
	if t.host != "" {
		cp.Host = t.host
	}
	return http.DefaultTransport.RoundTrip(cp)
}

func TestEmbeddedHubOAuthClientNameAttributionForMuseAndGeminiWeb(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_emb_oauth_attr"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
	})
	d.verifyAppPeerForTests = func(int) error { return nil }

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app: %v", err)
	}
	defer app.Close()

	var embSt EmbeddedHubStatus
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedConfigure, EmbeddedHubConfigureRequest{
		EmbeddedHubOverride: EmbeddedHubOverride{
			Enabled:     true,
			ListenAddr:  "127.0.0.1:0",
			PublicURL:   "https://cb.edynasty.asia",
			AuthMode:    "both",
			AcceptPeers: true,
		},
		OAuthUsername: "admin",
		OAuthPassword: "test-oauth-password",
	}, &embSt); herr != nil {
		t.Fatalf("hub.embedded_configure: %v", herr)
	}
	base := "http://" + embSt.EffectiveAddr
	noRedir := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// 1. Register DCR client "Muse" (exact Meta AI hatch pattern: public PKCE + resource=https://cb.edynasty.asia)
	dcrReq, _ := http.NewRequest(http.MethodPost, base+"/register", strings.NewReader(`{"client_name":"Muse","redirect_uris":["https://agent.meta.ai/api/hatch/oauth/callback"],"token_endpoint_auth_method":"none"}`))
	dcrReq.Host = "cb.edynasty.asia"
	dcrReq.Header.Set("Content-Type", "application/json")
	dcrResp, err := noRedir.Do(dcrReq)
	if err != nil {
		t.Fatalf("POST /register: %v", err)
	}
	dcrBody, _ := io.ReadAll(dcrResp.Body)
	dcrResp.Body.Close()
	if dcrResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /register status=%d body=%s", dcrResp.StatusCode, string(dcrBody))
	}
	var museReg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(dcrBody, &museReg)

	verifier := "muse-pkce-verifier-0123456789abcdefghijklmnopqrstuvwxyz"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	museAuthForm := url.Values{
		"response_type":         {"code"},
		"client_id":             {museReg.ClientID},
		"redirect_uri":          {"https://agent.meta.ai/api/hatch/oauth/callback"},
		"scope":                 {"codebridge.mcp codebridge.read"},
		"resource":              {"https://cb.edynasty.asia"},
		"code_challenge_method": {"S256"},
		"code_challenge":        {challenge},
		"state":                 {"m-state"},
		"username":              {"admin"},
		"password":              {"test-oauth-password"},
	}
	museAuthReq, _ := http.NewRequest(http.MethodPost, base+"/authorize", strings.NewReader(museAuthForm.Encode()))
	museAuthReq.Host = "cb.edynasty.asia"
	museAuthReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	museAuthResp, err := noRedir.Do(museAuthReq)
	if err != nil {
		t.Fatalf("Muse POST /authorize: %v", err)
	}
	museAuthResp.Body.Close()
	museLoc, _ := url.Parse(museAuthResp.Header.Get("Location"))
	museCode := museLoc.Query().Get("code")

	museTokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {museCode},
		"client_id":     {museReg.ClientID},
		"redirect_uri":  {"https://agent.meta.ai/api/hatch/oauth/callback"},
		"code_verifier": {verifier},
	}
	museTokReq, _ := http.NewRequest(http.MethodPost, base+"/token", strings.NewReader(museTokForm.Encode()))
	museTokReq.Host = "cb.edynasty.asia"
	museTokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	museTokResp, err := noRedir.Do(museTokReq)
	if err != nil {
		t.Fatalf("Muse POST /token: %v", err)
	}
	museTokBody, _ := io.ReadAll(museTokResp.Body)
	museTokResp.Body.Close()
	var museTok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(museTokBody, &museTok)

	// 2. Create static confidential client "Gemini Web" (exact Gemini Web pattern: /mcp resource)
	var gemCreated hubOAuthClientCreateResult
	if herr := app.Call(ctx, hostipc.MethodHubOAuthClientCreate, hubOAuthClientCreateParams{
		Name:         "Gemini Web",
		RedirectURIs: []string{"https://oauth-redirect.googleusercontent.com/r/test"},
	}, &gemCreated); herr != nil {
		t.Fatalf("hub.oauth_client_create: %v", herr)
	}
	gemAuthForm := url.Values{
		"response_type": {"code"},
		"client_id":     {gemCreated.Client.ClientID},
		"redirect_uri":  {"https://oauth-redirect.googleusercontent.com/r/test"},
		"scope":         {"codebridge.mcp"},
		"resource":      {"https://cb.edynasty.asia/mcp"},
		"state":         {"g-state"},
		"username":      {"admin"},
		"password":      {"test-oauth-password"},
	}
	gemAuthReq, _ := http.NewRequest(http.MethodPost, base+"/authorize", strings.NewReader(gemAuthForm.Encode()))
	gemAuthReq.Host = "cb.edynasty.asia"
	gemAuthReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	gemAuthResp, err := noRedir.Do(gemAuthReq)
	if err != nil {
		t.Fatalf("Gemini POST /authorize: %v", err)
	}
	gemAuthResp.Body.Close()
	gemLoc, _ := url.Parse(gemAuthResp.Header.Get("Location"))
	gemCode := gemLoc.Query().Get("code")

	gemTokForm := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {gemCode},
		"redirect_uri": {"https://oauth-redirect.googleusercontent.com/r/test"},
	}
	gemTokReq, _ := http.NewRequest(http.MethodPost, base+"/token", strings.NewReader(gemTokForm.Encode()))
	gemTokReq.Host = "cb.edynasty.asia"
	gemTokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	gemTokReq.SetBasicAuth(gemCreated.Client.ClientID, gemCreated.ClientSecret)
	gemTokResp, err := noRedir.Do(gemTokReq)
	if err != nil {
		t.Fatalf("Gemini POST /token: %v", err)
	}
	gemTokBody, _ := io.ReadAll(gemTokResp.Body)
	gemTokResp.Body.Close()
	var gemTok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(gemTokBody, &gemTok)

	// Refresh Gemini Web token once to verify refreshed JWTs preserve client_id attribution.
	gemRefForm := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {gemTok.RefreshToken},
	}
	gemRefReq, _ := http.NewRequest(http.MethodPost, base+"/token", strings.NewReader(gemRefForm.Encode()))
	gemRefReq.Host = "cb.edynasty.asia"
	gemRefReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	gemRefReq.SetBasicAuth(gemCreated.Client.ClientID, gemCreated.ClientSecret)
	gemRefResp, err := noRedir.Do(gemRefReq)
	if err != nil {
		t.Fatalf("Gemini refresh POST /token: %v", err)
	}
	gemRefBody, _ := io.ReadAll(gemRefResp.Body)
	gemRefResp.Body.Close()
	if gemRefResp.StatusCode != http.StatusOK {
		t.Fatalf("Gemini refresh status=%d body=%s", gemRefResp.StatusCode, string(gemRefBody))
	}
	var gemRefTok struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(gemRefBody, &gemRefTok)

	// 3. Connect Muse to root "/" with generic clientInfo ("mcp-client") and call health!
	museClient := mcp.NewClient(&mcp.Implementation{Name: "mcp-client", Version: "1.0"}, nil)
	museSess, err := museClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   base + "/",
		HTTPClient: &http.Client{Transport: testHostBearerTransport{token: museTok.AccessToken, host: "cb.edynasty.asia"}},
	}, nil)
	if err != nil {
		t.Fatalf("Muse connect /: %v", err)
	}
	defer museSess.Close()
	if res, err := museSess.CallTool(ctx, &mcp.CallToolParams{Name: "health"}); err != nil || res.IsError {
		t.Fatalf("Muse health: err=%v res=%+v", err, res)
	}

	// 4. Connect Gemini Web to "/mcp" using the REFRESHED access token and generic clientInfo ("python-sdk")!
	gemClient := mcp.NewClient(&mcp.Implementation{Name: "python-sdk", Version: "2.0"}, nil)
	gemSess, err := gemClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   base + "/mcp",
		HTTPClient: &http.Client{Transport: testHostBearerTransport{token: gemRefTok.AccessToken, host: "cb.edynasty.asia"}},
	}, nil)
	if err != nil {
		t.Fatalf("Gemini connect /mcp: %v", err)
	}
	defer gemSess.Close()
	if res, err := gemSess.CallTool(ctx, &mcp.CallToolParams{Name: "health"}); err != nil || res.IsError {
		t.Fatalf("Gemini health: err=%v res=%+v", err, res)
	}

	// 5. Inspect runtime.db tool_calls: must record BOTH "Muse 1.0" and "Gemini Web 2.0", NEVER codebridge-embedded-hub!
	adapter := store.(*runtimeStoreAdapter)
	listRes, err := adapter.store.ListToolCalls(ctx, runtime.ToolCallsListArgs{
		PrincipalID: embSt.PrincipalID,
		Limit:       10,
	}, nil)
	if err != nil {
		t.Fatalf("ListToolCalls: %v", err)
	}
	if len(listRes.Calls) != 2 {
		t.Fatalf("expected 2 audited calls, got %d: %+v", len(listRes.Calls), listRes.Calls)
	}
	var gotNames []string
	for _, c := range listRes.Calls {
		t.Logf("audited call: id=%s client_name=%q tool=%q", c.CallID, c.ClientName, c.ToolName)
		gotNames = append(gotNames, c.ClientName)
	}
	joined := strings.Join(gotNames, " | ")
	if !strings.Contains(joined, "Muse") || !strings.Contains(joined, "Gemini Web") {
		t.Fatalf("audited client_names = %q, want both Muse and Gemini Web", joined)
	}
}

func TestExtractMCPClientNameHeaderFallback(t *testing.T) {
	hdr := make(http.Header)
	hdr.Set(mcphub.HeaderClientName, "Gemini Web (google-mcp-client) 1.0")
	req := &mcp.CallToolRequest{
		Extra: &mcp.RequestExtra{
			Header: hdr,
		},
	}
	if got := extractMCPClientName(context.Background(), req); got != "Gemini Web (google-mcp-client) 1.0" {
		t.Fatalf("extractMCPClientName header fallback = %q, want Gemini Web (google-mcp-client) 1.0", got)
	}
	ctx := withCallerClientName(context.Background(), "Muse 1.0")
	if got := extractMCPClientName(ctx, req); got != "Muse 1.0" {
		t.Fatalf("extractMCPClientName context precedence = %q, want Muse 1.0", got)
	}
}

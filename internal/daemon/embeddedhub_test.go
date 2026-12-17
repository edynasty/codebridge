package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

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

	st := d.EmbeddedHubStatus()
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

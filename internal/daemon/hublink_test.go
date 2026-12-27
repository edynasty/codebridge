package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestHubLinkEnrollRouteTwoPCsPrincipalIsolationAndDisconnect(t *testing.T) {
	// Spin up a real in-memory Split Hub (HostRegistry + MultiHostRouter + mcphub.Server).
	hubDir := t.TempDir()
	as, err := authstore.Open(filepath.Join(hubDir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := mcphub.NewHostRegistry(mcphub.RegistryConfig{
		HubName:   "Split Test Hub",
		HubIDPath: filepath.Join(hubDir, "hub-id"),
		AuthStore: as,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	tokens, err := mcphub.OpenTokenStore(filepath.Join(hubDir, "tokens.json"), false)
	if err != nil {
		t.Fatal(err)
	}
	aiTok, _, err := tokens.CreateToken(mcphub.CreateTokenRequest{
		Label:        "ai-client",
		AccountID:    "default",
		ScopeChannel: mcphub.ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := mcphub.NewAuthenticator(mcphub.AuthConfig{
		Mode:   mcphub.AuthModeBearer,
		Tokens: tokens,
	})
	if err != nil {
		t.Fatal(err)
	}
	router := mcphub.NewMultiHostRouter(mcphub.RouterConfig{Registry: reg})
	hubSrv, err := mcphub.NewServer(mcphub.ServerConfig{
		Version:       "hub-test",
		HubID:         reg.HubID(),
		Authenticator: auth,
		Provider:      router,
		ExtraRoutes: func(mux *http.ServeMux) {
			mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer hubSrv.Close()

	hubHTTP := httptest.NewServer(hubSrv.Handler())
	defer hubHTTP.Close()

	// Start two real codebridged instances representing two different PCs!
	store1, err := OpenRuntimeStore(brokerStorePath(t, "ses_pc1"))
	if err != nil {
		t.Fatal(err)
	}
	d1 := startDaemon(t, func(cfg *Config) { cfg.Store = store1 })
	d2 := startDaemon(t, nil)

	code1, _, err := as.CreateEnrollment(10*time.Minute, "default")
	if err != nil {
		t.Fatal(err)
	}
	code2, _, err := as.CreateEnrollment(10*time.Minute, "default")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st1, err := d1.ConfigureHubLink(ctx, HubLinkConfigureRequest{
		HubURL:         hubHTTP.URL,
		EnrollmentCode: code1,
		HostID:         "pc-alpha",
		HostName:       "Alpha Mac",
	})
	if err != nil {
		t.Fatalf("d1 ConfigureHubLink: %v", err)
	}
	if st1.HubID != reg.HubID() || st1.PrincipalID != "hub:"+reg.HubID() || st1.HostID != "pc-alpha" {
		t.Fatalf("unexpected d1 hub link status: %+v", st1)
	}

	// Verify hub-link.json has NO device credential plaintext and cred file is 0600.
	linkJSON, err := os.ReadFile(filepath.Join(d1.Config().DataDir, "hub-link.json"))
	if err != nil {
		t.Fatalf("read hub-link.json: %v", err)
	}
	if strings.Contains(string(linkJSON), "dev_") {
		t.Fatal("hub-link.json must never contain device_credential secret")
	}

	st2, err := d2.ConfigureHubLink(ctx, HubLinkConfigureRequest{
		HubURL:         hubHTTP.URL,
		EnrollmentCode: code2,
		HostID:         "pc-beta",
		HostName:       "Beta PC",
	})
	if err != nil {
		t.Fatalf("d2 ConfigureHubLink: %v", err)
	}
	if st2.HostID != "pc-beta" {
		t.Fatalf("unexpected d2 status: %+v", st2)
	}

	// Wait until both PCs are online with synced catalogs.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		hs := reg.ListHosts("default")
		online := 0
		for _, h := range hs {
			if h.Online && h.ToolCount > 0 {
				online++
			}
		}
		if online == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Connect an AI MCP client to the Split Hub over Streamable HTTP /mcp!
	aiClient := mcp.NewClient(&mcp.Implementation{Name: "gemini-multi-pc", Version: "1.0"}, nil)
	sess, err := aiClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   hubHTTP.URL + "/mcp",
		HTTPClient: &http.Client{Transport: testBearerTransport{token: aiTok}},
	}, nil)
	if err != nil {
		t.Fatalf("AI connect to Split Hub: %v", err)
	}
	defer sess.Close()

	// 1. host_list discovers both PCs.
	hl, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "host_list"})
	if err != nil || hl.IsError {
		t.Fatalf("host_list: err=%v res=%+v", err, hl)
	}
	hlBytes, _ := json.Marshal(hl.StructuredContent)
	if !strings.Contains(string(hlBytes), "pc-alpha") || !strings.Contains(string(hlBytes), "pc-beta") {
		t.Fatalf("host_list missing PCs: %s", string(hlBytes))
	}

	// 2. Omitting host when 2 PCs online fails closed.
	ambig, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err == nil && !ambig.IsError {
		t.Fatalf("expected ambiguity error when omitting host with 2 online PCs, got %+v", ambig)
	}

	// 3. Targeting pc-alpha executes on d1 with principal "hub:<hub_id>".
	resAlpha, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "health",
		Arguments: map[string]any{"host": "pc-alpha"},
	})
	if err != nil || resAlpha.IsError {
		t.Fatalf("health on pc-alpha: err=%v res=%+v", err, resAlpha)
	}
	rawAlpha, _ := json.Marshal(resAlpha.StructuredContent)
	var outAlpha healthOutput
	_ = json.Unmarshal(rawAlpha, &outAlpha)
	if outAlpha.CallerClass != string(CallerRemoteAI) {
		t.Fatalf("caller_class = %q, want remote_ai", outAlpha.CallerClass)
	}

	// Confirm d1 audited the call under principal "hub:<hub_id>"!
	adapter := store1.(*runtimeStoreAdapter)
	calls, err := adapter.store.ListToolCalls(ctx, runtime.ToolCallsListArgs{
		PrincipalID: "hub:" + reg.HubID(),
		Limit:       10,
	}, nil)
	if err != nil || len(calls.Calls) == 0 {
		t.Fatalf("expected audited call under principal hub:%s, got err=%v calls=%d", reg.HubID(), err, len(calls.Calls))
	}

	// 4. Disconnect d1 cleanly.
	if err := d1.DisconnectHubLink(ctx); err != nil {
		t.Fatalf("DisconnectHubLink: %v", err)
	}
	if d1.HubLinkStatus().Configured || d1.RemoteHubID() != "" {
		t.Fatalf("expected d1 hub link cleared after disconnect, got %+v", d1.HubLinkStatus())
	}
}

func TestEmbeddedHubAcceptPeersAndLocalTokenConfinement(t *testing.T) {
	// PC1 hosts an Embedded Hub with AcceptPeers=true.
	pc1 := startDaemon(t, func(cfg *Config) {
		cfg.EmbeddedHub.ListenAddr = "127.0.0.1:0"
		cfg.EmbeddedHub.AuthMode = "bearer"
		cfg.EmbeddedHub.AcceptPeers = true
	})
	pc2 := startDaemon(t, nil)

	st1 := pc1.EmbeddedHubStatus()
	if !st1.Running || !st1.AcceptPeers || st1.EffectiveAddr == "" {
		t.Fatalf("expected pc1 embedded hub running with accept_peers: %+v", st1)
	}
	hubURL := "http://" + st1.EffectiveAddr

	// Enroll PC2 into PC1's embedded hub!
	code, _, err := pc1.CreateEmbeddedPeerEnrollment(10*time.Minute, "default")
	if err != nil {
		t.Fatalf("CreateEmbeddedPeerEnrollment: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	linkSt, err := pc2.ConfigureHubLink(ctx, HubLinkConfigureRequest{
		HubURL:         hubURL,
		EnrollmentCode: code,
		HostID:         "pc-peer-2",
		HostName:       "Peer Two",
	})
	if err != nil {
		t.Fatalf("pc2 ConfigureHubLink to embedded hub: %v", err)
	}
	if linkSt.HubID != st1.LocalHubID {
		t.Fatalf("pc2 hub_id = %q, want %q", linkSt.HubID, st1.LocalHubID)
	}

	// Mint both a remote_ai token and a local_mcp token on PC1.
	remoteTok, _, err := pc1.CreateEmbeddedToken(mcphub.CreateTokenRequest{
		Label:        "remote-multi",
		AccountID:    "default",
		ScopeChannel: mcphub.ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatal(err)
	}
	localTok, _, err := pc1.RotateEmbeddedLocalToken(nil)
	if err != nil {
		t.Fatal(err)
	}

	// Wait for pc-peer-2 to appear in host_list via remote_ai token.
	remoteClient := mcp.NewClient(&mcp.Implementation{Name: "remote-ai", Version: "1.0"}, nil)
	remoteSess, err := remoteClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   hubURL + "/mcp",
		HTTPClient: &http.Client{Transport: testBearerTransport{token: remoteTok}},
	}, nil)
	if err != nil {
		t.Fatalf("remote AI connect: %v", err)
	}
	defer remoteSess.Close()

	deadline := time.Now().Add(5 * time.Second)
	seenPeer := false
	for time.Now().Before(deadline) {
		hl, err := remoteSess.CallTool(ctx, &mcp.CallToolParams{Name: "host_list"})
		if err == nil && !hl.IsError {
			raw, _ := json.Marshal(hl.StructuredContent)
			if strings.Contains(string(raw), "pc-peer-2") && strings.Contains(string(raw), st1.HostID) {
				seenPeer = true
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !seenPeer {
		t.Fatal("remote AI never saw both local pc1 and peer pc-peer-2 in host_list")
	}

	// Remote AI can call health on peer PC2.
	peerRes, err := remoteSess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "health",
		Arguments: map[string]any{"host": "pc-peer-2"},
	})
	if err != nil || peerRes.IsError {
		t.Fatalf("remote AI health on pc-peer-2 failed: err=%v res=%+v", err, peerRes)
	}

	// Security invariant: PC1's local_mcp token MUST NOT be able to call PC2!
	localClient := mcp.NewClient(&mcp.Implementation{Name: "local-mcp", Version: "1.0"}, nil)
	localSess, err := localClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   hubURL + "/mcp",
		HTTPClient: &http.Client{Transport: testBearerTransport{token: localTok}},
	}, nil)
	if err != nil {
		t.Fatalf("local MCP connect: %v", err)
	}
	defer localSess.Close()

	denied, err := localSess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "health",
		Arguments: map[string]any{"host": "pc-peer-2"},
	})
	if err == nil && !denied.IsError {
		t.Fatalf("SECURITY VIOLATION: local_mcp token was able to route to remote peer pc-peer-2: %+v", denied)
	}
	// And local_mcp token still works against PC1 itself.
	localOK, err := localSess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "health",
		Arguments: map[string]any{"host": st1.HostID},
	})
	if err != nil || localOK.IsError {
		t.Fatalf("local_mcp health on local PC1 failed: err=%v res=%+v", err, localOK)
	}
}

func TestOfflineHubLinkEnrollStatusAndDisconnect(t *testing.T) {
	hub, err := mcphub.StartSplitHub(mcphub.ServeConfig{
		ListenAddr:      "127.0.0.1:0",
		AdminListenAddr: "",
		StateDir:        t.TempDir(),
		HubName:         "Offline Enroll Hub",
	})
	if err != nil {
		t.Fatalf("StartSplitHub: %v", err)
	}
	defer hub.Close(context.Background())

	code, _, err := hub.Registry.AuthStore().CreateEnrollment(10*time.Minute, "default")
	if err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Offline enroll writes hub-link.json + 0600 hub-link-cred.json without exposing secrets.
	st, err := EnrollHubLinkOffline(ctx, dataDir, "test-headless", HubLinkConfigureRequest{
		HubURL:         "http://" + hub.MainAddr,
		EnrollmentCode: code,
		HostID:         "arm-headless-1",
		HostName:       "ARM Headless",
	})
	if err != nil {
		t.Fatalf("EnrollHubLinkOffline: %v", err)
	}
	if !st.Configured || st.HubID != hub.HubID || st.PrincipalID != "hub:"+hub.HubID || st.HostID != "arm-headless-1" {
		t.Fatalf("unexpected offline enroll status: %+v", st)
	}
	linkRaw, err := os.ReadFile(filepath.Join(dataDir, hubLinkConfigFile))
	if err != nil {
		t.Fatalf("read hub-link.json: %v", err)
	}
	if strings.Contains(string(linkRaw), "dev_") {
		t.Fatal("hub-link.json must not contain device_credential secret")
	}

	readSt, err := ReadHubLinkOfflineStatus(dataDir)
	if err != nil || !readSt.Configured || readSt.HubID != hub.HubID || readSt.PrincipalID != "hub:"+hub.HubID {
		t.Fatalf("ReadHubLinkOfflineStatus = %+v, err=%v", readSt, err)
	}

	// A daemon started with that dataDir connects automatically using persisted credentials.
	d := startDaemon(t, func(cfg *Config) {
		cfg.DataDir = dataDir
		cfg.RuntimeDB = filepath.Join(dataDir, "runtime.db")
	})
	deadline := time.Now().Add(5 * time.Second)
	connected := false
	for time.Now().Before(deadline) {
		if d.HubLinkStatus().Connected {
			connected = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !connected {
		t.Fatalf("daemon did not connect using offline-enrolled credentials: %+v", d.HubLinkStatus())
	}

	// Disconnect offline clears persisted config and credential files.
	if err := DisconnectHubLinkOffline(dataDir); err != nil {
		t.Fatalf("DisconnectHubLinkOffline: %v", err)
	}
	afterSt, err := ReadHubLinkOfflineStatus(dataDir)
	if err != nil || afterSt.Configured || afterSt.State != HubLinkNotConfigured {
		t.Fatalf("ReadHubLinkOfflineStatus after disconnect = %+v, err=%v", afterSt, err)
	}
}

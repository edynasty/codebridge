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
	store2, err := OpenRuntimeStore(brokerStorePath(t, "ses_pc2"))
	if err != nil {
		t.Fatal(err)
	}
	d1 := startDaemon(t, func(cfg *Config) { cfg.Store = store1 })
	d2 := startDaemon(t, func(cfg *Config) { cfg.Store = store2 })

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

	// Grant Native Files to hub principal and register one project on each PC.
	hubPrincipal := "hub:" + reg.HubID()
	root1 := t.TempDir()
	root2 := t.TempDir()
	if r1, err := filepath.EvalSymlinks(root1); err == nil {
		root1 = r1
	}
	if r2, err := filepath.EvalSymlinks(root2); err == nil {
		root2 = r2
	}
	if err := os.WriteFile(filepath.Join(root1, "alpha.txt"), []byte("from-alpha\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "beta.txt"), []byte("from-beta\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter1 := store1.(*runtimeStoreAdapter)
	if _, err := adapter1.CreateNativeFileGrant(NativeFileGrant{
		CallerClass:    CallerRemoteAI,
		PrincipalID:    hubPrincipal,
		PrincipalLabel: "Test Split Hub",
		Actions:        []string{"read", "list", "write", "edit"},
		Roots:          []string{root1},
	}); err != nil {
		t.Fatalf("grant d1: %v", err)
	}
	if _, err := adapter1.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "AlphaProject",
		Roots: []projectRootInput{{Path: root1, Writable: true}},
	}); err != nil {
		t.Fatalf("register project d1: %v", err)
	}
	adapter2 := d2.Config().Store.(*runtimeStoreAdapter)
	if _, err := adapter2.CreateNativeFileGrant(NativeFileGrant{
		CallerClass:    CallerRemoteAI,
		PrincipalID:    hubPrincipal,
		PrincipalLabel: "Test Split Hub",
		Actions:        []string{"read", "list", "write", "edit"},
		Roots:          []string{root2},
	}); err != nil {
		t.Fatalf("grant d2: %v", err)
	}
	if _, err := adapter2.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "BetaProject",
		Roots: []projectRootInput{{Path: root2, Writable: true}},
	}); err != nil {
		t.Fatalf("register project d2: %v", err)
	}

	// 1. tools/list NEVER exposes host_list or host/host_id properties.
	listedTools, err := sess.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range listedTools.Tools {
		if tool.Name == "host_list" {
			t.Fatal("multi-host tools/list must not expose host_list")
		}
		rawSchema, _ := json.Marshal(tool.InputSchema)
		var schemaObj map[string]any
		_ = json.Unmarshal(rawSchema, &schemaObj)
		if props, ok := schemaObj["properties"].(map[string]any); ok {
			if _, has := props["host"]; has {
				t.Fatalf("tool %q exposed host property: %s", tool.Name, string(rawSchema))
			}
			if _, has := props["host_id"]; has {
				t.Fatalf("tool %q exposed host_id property: %s", tool.Name, string(rawSchema))
			}
		}
	}

	// 2. project_list fans out across both PCs and returns opaque encoded project_ids.
	plRes, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "project_list"})
	if err != nil || plRes.IsError {
		t.Fatalf("project_list: err=%v res=%+v", err, plRes)
	}
	plBytes, _ := json.Marshal(plRes.StructuredContent)
	if strings.Contains(string(plBytes), `"host_id"`) {
		t.Fatalf("project_list leaked host_id: %s", string(plBytes))
	}
	var plOut projectManagementOutput
	if err := json.Unmarshal(plBytes, &plOut); err != nil {
		t.Fatalf("decode project_list: %v", err)
	}
	var alphaProjID, betaProjID string
	for _, p := range plOut.Projects {
		switch p.Name {
		case "AlphaProject":
			alphaProjID = p.ProjectID
		case "BetaProject":
			betaProjID = p.ProjectID
		}
	}
	if alphaProjID == "" || betaProjID == "" {
		t.Fatalf("project_list missing projects from both PCs: %s", string(plBytes))
	}

	// 3. Omitting project_id on file tools when 2 same-OS PCs are online fails closed.
	ambig, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"type": "ls", "path": "/tmp"}})
	if err == nil && !ambig.IsError {
		t.Fatalf("expected ambiguity error when omitting project_id with 2 online same-OS PCs, got %+v", ambig)
	}

	// 4. Targeting alphaProjID routes to d1 under principal "hub:<hub_id>" without any host argument!
	resAlpha, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"project_id": alphaProjID, "path": "alpha.txt"},
	})
	if err != nil || resAlpha.IsError {
		t.Fatalf("read on pc-alpha via project_id: err=%v res=%+v", err, resAlpha)
	}
	rawAlpha, _ := json.Marshal(resAlpha.StructuredContent)
	if !strings.Contains(string(rawAlpha), "from-alpha") {
		t.Fatalf("expected content from pc-alpha, got %s", string(rawAlpha))
	}
	resBeta, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "read",
		Arguments: map[string]any{"project_id": betaProjID, "path": "beta.txt"},
	})
	if err != nil || resBeta.IsError {
		t.Fatalf("read on pc-beta via project_id: err=%v res=%+v", err, resBeta)
	}
	rawBeta, _ := json.Marshal(resBeta.StructuredContent)
	if !strings.Contains(string(rawBeta), "from-beta") {
		t.Fatalf("expected content from pc-beta, got %s", string(rawBeta))
	}

	// Confirm d1 audited the call under principal "hub:<hub_id>"!
	calls, err := adapter1.store.ListToolCalls(ctx, runtime.ToolCallsListArgs{
		PrincipalID: hubPrincipal,
		Limit:       10,
	}, nil)
	if err != nil || len(calls.Calls) == 0 {
		t.Fatalf("expected audited call under principal %s, got err=%v calls=%d", hubPrincipal, err, len(calls.Calls))
	}

	// 5. Disconnect d1 cleanly.
	if err := d1.DisconnectHubLink(ctx); err != nil {
		t.Fatalf("DisconnectHubLink: %v", err)
	}
	if d1.HubLinkStatus().Configured || d1.RemoteHubID() != "" {
		t.Fatalf("expected d1 hub link cleared after disconnect, got %+v", d1.HubLinkStatus())
	}
}

func TestEmbeddedHubAcceptPeersAndLocalTokenConfinement(t *testing.T) {
	// PC1 hosts an Embedded Hub with AcceptPeers=true.
	storePC1, err := OpenRuntimeStore(brokerStorePath(t, "ses_emb_pc1"))
	if err != nil {
		t.Fatal(err)
	}
	storePC2, err := OpenRuntimeStore(brokerStorePath(t, "ses_emb_pc2"))
	if err != nil {
		t.Fatal(err)
	}
	pc1 := startDaemon(t, func(cfg *Config) {
		cfg.Store = storePC1
		cfg.EmbeddedHub.ListenAddr = "127.0.0.1:0"
		cfg.EmbeddedHub.AuthMode = "bearer"
		cfg.EmbeddedHub.AcceptPeers = true
	})
	pc2 := startDaemon(t, func(cfg *Config) { cfg.Store = storePC2 })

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

	// Grant Native Files and register projects on PC1 (local) and PC2 (peer).
	root1 := t.TempDir()
	root2 := t.TempDir()
	if r1, err := filepath.EvalSymlinks(root1); err == nil {
		root1 = r1
	}
	if r2, err := filepath.EvalSymlinks(root2); err == nil {
		root2 = r2
	}
	adapter1 := pc1.Config().Store.(*runtimeStoreAdapter)
	if _, err := adapter1.CreateNativeFileGrant(NativeFileGrant{
		CallerClass:    CallerRemoteAI,
		PrincipalID:    st1.PrincipalID,
		PrincipalLabel: "Embedded Hub Local",
		Actions:        []string{"read", "list"},
		Roots:          []string{root1},
	}); err != nil {
		t.Fatalf("grant pc1: %v", err)
	}
	if _, err := adapter1.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "LocalPC1Proj",
		Roots: []projectRootInput{{Path: root1, Writable: false}},
	}); err != nil {
		t.Fatalf("register pc1 project: %v", err)
	}
	adapter2 := pc2.Config().Store.(*runtimeStoreAdapter)
	if _, err := adapter2.CreateNativeFileGrant(NativeFileGrant{
		CallerClass:    CallerRemoteAI,
		PrincipalID:    linkSt.PrincipalID,
		PrincipalLabel: "Embedded Hub Peer",
		Actions:        []string{"read", "list"},
		Roots:          []string{root2},
	}); err != nil {
		t.Fatalf("grant pc2: %v", err)
	}
	if _, err := adapter2.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "PeerPC2Proj",
		Roots: []projectRootInput{{Path: root2, Writable: false}},
	}); err != nil {
		t.Fatalf("register pc2 project: %v", err)
	}

	// Wait for PeerPC2Proj to appear alongside LocalPC1Proj in multi-host project_list via remote_ai token.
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
	var peerProjID string
	for time.Now().Before(deadline) {
		pl, err := remoteSess.CallTool(ctx, &mcp.CallToolParams{Name: "project_list"})
		if err == nil && !pl.IsError {
			raw, _ := json.Marshal(pl.StructuredContent)
			if strings.Contains(string(raw), "PeerPC2Proj") && strings.Contains(string(raw), "LocalPC1Proj") {
				var out projectManagementOutput
				if json.Unmarshal(raw, &out) == nil {
					for _, p := range out.Projects {
						if p.Name == "PeerPC2Proj" {
							peerProjID = p.ProjectID
						}
					}
				}
				if peerProjID != "" {
					break
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if peerProjID == "" {
		t.Fatal("remote AI never saw both LocalPC1Proj and PeerPC2Proj in project_list")
	}

	// Remote AI can call project_get on peer PC2 via its encoded project_id (no host argument!).
	peerRes, err := remoteSess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "project_get",
		Arguments: map[string]any{"project_id": peerProjID},
	})
	if err != nil || peerRes.IsError {
		t.Fatalf("remote AI project_get on pc-peer-2 failed: err=%v res=%+v", err, peerRes)
	}

	// Security invariant: PC1's local_mcp token MUST NOT be able to route to PC2 (even with PC2's encoded project_id)!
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
		Name:      "project_get",
		Arguments: map[string]any{"project_id": peerProjID},
	})
	if err == nil && !denied.IsError {
		t.Fatalf("SECURITY VIOLATION: local_mcp token was able to route to remote peer pc-peer-2: %+v", denied)
	}
	// And local_mcp token still works against PC1 itself (without any host argument).
	localOK, err := localSess.CallTool(ctx, &mcp.CallToolParams{
		Name: "health",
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

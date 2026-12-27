package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/runtime"
)

// TestHubMethodTableContract verifies the 6 hub.* Host IPC methods match
// schema/hostipc/v1/methods.json (mirroring TestTunnelMethodTable).
func TestHubMethodTableContract(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schema", "hostipc", "v1", "methods.json"))
	if err != nil {
		t.Fatalf("read methods.json: %v", err)
	}
	var schema struct {
		Methods []struct {
			Name      string   `json:"name"`
			Direction string   `json:"direction"`
			Roles     []string `json:"roles"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("parse methods.json: %v", err)
	}
	methods := []string{
		hostipc.MethodHubStatus,
		hostipc.MethodHubConfigure,
		hostipc.MethodHubDisconnect,
		hostipc.MethodHubEmbeddedStatus,
		hostipc.MethodHubEmbeddedConfigure,
		hostipc.MethodHubEmbeddedPeerEnroll,
		hostipc.MethodHubEmbeddedPeerRevoke,
		hostipc.MethodHubEmbeddedHostUpdate,
		hostipc.MethodHubTokenRotate,
		hostipc.MethodHubCloudflareStatus,
		hostipc.MethodHubCloudflareConfigure,
		hostipc.MethodHubCloudflareProbe,
		hostipc.MethodHubOAuthClientCreate,
		hostipc.MethodHubOAuthClientUpdate,
		hostipc.MethodHubOAuthClientDelete,
		hostipc.MethodHubReconnect,
		hostipc.MethodHubExportPackage,
	}
	for _, name := range methods {
		t.Run(name, func(t *testing.T) {
			spec, ok := hostipc.LookupMethod(name)
			if !ok || spec.Direction != hostipc.AppToDaemon || len(spec.Roles) != 1 || spec.Roles[0] != hostipc.RoleApp || !spec.Implemented {
				t.Fatalf("method spec = %+v (exists=%v), want implemented app-only app_to_daemon", spec, ok)
			}
			matches := 0
			for _, row := range schema.Methods {
				if row.Name != name {
					continue
				}
				matches++
				if row.Direction != string(spec.Direction) || len(row.Roles) != 1 || row.Roles[0] != string(hostipc.RoleApp) {
					t.Fatalf("schema row = %+v disagrees with Go method table", row)
				}
			}
			if matches != 1 {
				t.Fatalf("schema has %d entries for %s, want 1", matches, name)
			}
		})
	}
}

func TestHubIPCAuthGatesAndEndToEndLifecycle(t *testing.T) {
	d := startDaemon(t, nil)
	var verifyErr error
	d.verifyAppPeerForTests = func(int) error { return verifyErr }

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// 1. Diagnostics role is forbidden.
	diag, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleDiagnostics,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial diagnostics: %v", err)
	}
	defer diag.Close()
	if herr := diag.Call(ctx, hostipc.MethodHubEmbeddedStatus, nil, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics hub.embedded_status = %v, want role_forbidden", herr)
	}

	// 2. App role WITHOUT CapHub is rejected fail-closed.
	appNoCap, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost},
	})
	if err != nil {
		t.Fatalf("dial app without CapHub: %v", err)
	}
	defer appNoCap.Close()
	if herr := appNoCap.Call(ctx, hostipc.MethodHubStatus, nil, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("app without CapHub hub.status = %v, want role_forbidden", herr)
	}

	// 3. Signed App WITH CapHub works for Embedded Hub + Token Rotate + Split Hub Pair/Disconnect!
	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   d.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app with CapHub: %v", err)
	}
	defer app.Close()

	// Embedded hub starts disabled and includes all required hub.json wire keys.
	var rawEmb map[string]any
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedStatus, nil, &rawEmb); herr != nil {
		t.Fatalf("hub.embedded_status raw: %v", herr)
	}
	for _, key := range []string{"enabled", "running", "accept_peers", "stateless", "allow_computer", "active_sessions", "has_local_token", "active_token_count", "source"} {
		if _, ok := rawEmb[key]; !ok {
			t.Fatalf("hub.embedded_status missing required wire key %q: %+v", key, rawEmb)
		}
	}
	var embSt EmbeddedHubStatus
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedStatus, nil, &embSt); herr != nil {
		t.Fatalf("hub.embedded_status: %v", herr)
	}
	if embSt.Enabled || embSt.Running {
		t.Fatalf("expected embedded hub disabled initially: %+v", embSt)
	}

	// Hub link starts unconfigured and includes all required hub.json wire keys.
	var rawLink map[string]any
	if herr := app.Call(ctx, hostipc.MethodHubStatus, nil, &rawLink); herr != nil {
		t.Fatalf("hub.status raw: %v", herr)
	}
	for _, key := range []string{"configured", "connected", "state", "allow_computer", "restarts", "source"} {
		if _, ok := rawLink[key]; !ok {
			t.Fatalf("hub.status missing required wire key %q: %+v", key, rawLink)
		}
	}
	if rawLink["state"] != string(HubLinkNotConfigured) || rawLink["source"] != "none" || rawLink["connected"] != false {
		t.Fatalf("unexpected initial hub.status wire payload: %+v", rawLink)
	}

	// Enable Embedded Hub live over Host IPC.
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedConfigure, EmbeddedHubOverride{
		Enabled:    true,
		ListenAddr: "127.0.0.1:0",
		AuthMode:   "bearer",
	}, &embSt); herr != nil {
		t.Fatalf("hub.embedded_configure enable: %v", herr)
	}
	if !embSt.Running || embSt.LocalHubID == "" || !embSt.HasLocalToken {
		t.Fatalf("expected embedded hub running with local token: %+v", embSt)
	}
	if embSt.HasRemoteToken || embSt.RemoteTokenCount != 0 {
		t.Fatalf("expected zero remote tokens initially: %+v", embSt)
	}

	// Rotate local token over Host IPC (returns plaintext once).
	var rot hubTokenRotateResult
	if herr := app.Call(ctx, hostipc.MethodHubTokenRotate, map[string]any{}, &rot); herr != nil {
		t.Fatalf("hub.token_rotate: %v", herr)
	}
	if !strings.HasPrefix(rot.Token, "cbk_") || rot.Record.ScopeChannel != mcphub.ScopeChannelLocalMCP {
		t.Fatalf("unexpected token_rotate result: %+v", rot)
	}
	if rot.EmbeddedStatus.HasRemoteToken || rot.EmbeddedStatus.RemoteTokenCount != 0 {
		t.Fatalf("local rotation must not mark remote token active: %+v", rot.EmbeddedStatus)
	}

	// Create a remote_ai token over Host IPC and verify EmbeddedHubStatus reflects it.
	var remoteRot hubTokenRotateResult
	if herr := app.Call(ctx, hostipc.MethodHubTokenRotate, map[string]any{
		"scope_channel": "remote_ai",
		"label":         "Remote AI Test",
	}, &remoteRot); herr != nil {
		t.Fatalf("hub.token_rotate remote_ai: %v", herr)
	}
	if !strings.HasPrefix(remoteRot.Token, "cbk_") || remoteRot.Record.ScopeChannel != mcphub.ScopeChannelRemoteAI {
		t.Fatalf("unexpected remote token_rotate result: %+v", remoteRot)
	}
	if !remoteRot.EmbeddedStatus.HasRemoteToken || remoteRot.EmbeddedStatus.RemoteTokenCount != 1 {
		t.Fatalf("expected has_remote_token=true remote_token_count=1 after remote token creation: %+v", remoteRot.EmbeddedStatus)
	}

	// Pair to a real Split Hub over Host IPC (hub.configure / hub.status / hub.disconnect).
	splitHub, err := mcphub.StartSplitHub(mcphub.ServeConfig{
		ListenAddr:      "127.0.0.1:0",
		AdminListenAddr: "",
		StateDir:        t.TempDir(),
		HubName:         "IPC Split Hub",
	})
	if err != nil {
		t.Fatalf("StartSplitHub: %v", err)
	}
	defer splitHub.Close(context.Background())

	enrCode, _, err := splitHub.Registry.AuthStore().CreateEnrollment(10*time.Minute, "default")
	if err != nil {
		t.Fatal(err)
	}
	var linkSt HubLinkStatus
	if herr := app.Call(ctx, hostipc.MethodHubConfigure, HubLinkConfigureRequest{
		HubURL:         "http://" + splitHub.MainAddr,
		EnrollmentCode: enrCode,
		HostID:         "ipc-mac-01",
		HostName:       "IPC Mac",
	}, &linkSt); herr != nil {
		t.Fatalf("hub.configure: %v", herr)
	}
	if !linkSt.Configured || linkSt.HubID != splitHub.HubID || linkSt.HostID != "ipc-mac-01" {
		t.Fatalf("unexpected hub.configure status: %+v", linkSt)
	}

	if herr := app.Call(ctx, hostipc.MethodHubStatus, nil, &linkSt); herr != nil {
		t.Fatalf("hub.status: %v", herr)
	}
	if linkSt.PrincipalID != "hub:"+splitHub.HubID {
		t.Fatalf("principal_id = %q, want hub:%s", linkSt.PrincipalID, splitHub.HubID)
	}
	if linkSt.Source != "override" {
		t.Fatalf("source = %q, want override", linkSt.Source)
	}

	if herr := app.Call(ctx, hostipc.MethodHubDisconnect, nil, &linkSt); herr != nil {
		t.Fatalf("hub.disconnect: %v", herr)
	}
	if linkSt.Configured || linkSt.Connected || linkSt.Source != "none" || linkSt.State != HubLinkNotConfigured {
		t.Fatalf("expected hub link unconfigured after disconnect: %+v", linkSt)
	}

	// 4. Live signature revocation blocks subsequent hub.* calls even on an open connection.
	verifyErr = errors.New("signature revoked")
	if herr := app.Call(ctx, hostipc.MethodHubStatus, nil, nil); herr == nil || herr.Code != hostipc.CodeUnauthorizedPeer {
		t.Fatalf("expected unauthorized_peer after live signature failure, got %v", herr)
	}
}

func TestEmbeddedHubCloudflareDynamicHostAndOAuth21Flow(t *testing.T) {
	d := startDaemon(t, nil)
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

	// Enabling OAuth without a password fails closed cleanly.
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedConfigure, EmbeddedHubConfigureRequest{
		EmbeddedHubOverride: EmbeddedHubOverride{
			Enabled:    true,
			ListenAddr: "127.0.0.1:0",
			AuthMode:   "both",
		},
	}, nil); herr == nil {
		t.Fatal("expected error when enabling OAuth without oauth_password")
	}

	// Enable Embedded Hub with auth_mode=both and an OAuth login password.
	var embSt EmbeddedHubStatus
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedConfigure, EmbeddedHubConfigureRequest{
		EmbeddedHubOverride: EmbeddedHubOverride{
			Enabled:    true,
			ListenAddr: "127.0.0.1:0",
			AuthMode:   "both",
		},
		OAuthUsername: "admin",
		OAuthPassword: "gemini-test-password",
	}, &embSt); herr != nil {
		t.Fatalf("hub.embedded_configure oauth: %v", herr)
	}
	if !embSt.Running || !embSt.OAuthEnabled || !embSt.OAuthHasPassword || embSt.OAuthUsername != "admin" {
		t.Fatalf("unexpected oauth embedded status: %+v", embSt)
	}

	// Verify plaintext password NEVER appears in embedded-hub.json or private/embedded-oauth-users.json.
	if b, err := os.ReadFile(embeddedHubOverridePath(d.Config().DataDir)); err == nil && strings.Contains(string(b), "gemini-test-password") {
		t.Fatal("plaintext oauth password leaked into embedded-hub.json")
	}
	if b, err := os.ReadFile(embeddedOAuthUsersPath(d.Config().DataDir)); err != nil || strings.Contains(string(b), "gemini-test-password") || !strings.Contains(string(b), "$2") {
		t.Fatalf("unexpected embedded-oauth-users.json: err=%v content=%q", err, string(b))
	}

	// Simulate Cloudflare Quick Tunnel publishing a trycloudflare.com URL live (without restarting Embedded Hub!).
	d.cfTunnel.mu.Lock()
	d.cfTunnel.cfg.Enabled = true
	d.cfTunnel.cfg.Mode = CFModeQuick
	d.cfTunnel.state = CFStateRunning
	d.cfTunnel.detectedURL = "https://mock-gemini.trycloudflare.com"
	d.cfTunnel.mu.Unlock()

	base := "http://" + embSt.EffectiveAddr
	httpClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	// 1. Unauthenticated /mcp with Cloudflare Tunnel Host must return 401 (NOT 403 forbidden host) with RFC 9728 WWW-Authenticate!
	req401, _ := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(`{}`))
	req401.Host = "mock-gemini.trycloudflare.com"
	resp401, err := httpClient.Do(req401)
	if err != nil {
		t.Fatalf("POST /mcp unauthenticated: %v", err)
	}
	resp401.Body.Close()
	if resp401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST /mcp with active CF host = %d, want 401 (not 403)", resp401.StatusCode)
	}
	www := resp401.Header.Get("WWW-Authenticate")
	if !strings.Contains(www, `resource_metadata="https://mock-gemini.trycloudflare.com/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("unexpected WWW-Authenticate: %q", www)
	}

	// 2. Discovery endpoints return live Cloudflare HTTPS issuer.
	for _, path := range []string{
		"/.well-known/oauth-protected-resource/mcp",
		"/.well-known/oauth-authorization-server",
		"/.well-known/oauth-authorization-server/mcp",
		"/.well-known/openid-configuration",
	} {
		req, _ := http.NewRequest(http.MethodGet, base+path, nil)
		req.Host = "mock-gemini.trycloudflare.com"
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "https://mock-gemini.trycloudflare.com") {
			t.Fatalf("GET %s -> %d: %s", path, resp.StatusCode, string(body))
		}
	}

	// 3. Create a static confidential OAuth client with an account note via Host IPC.
	var created hubOAuthClientCreateResult
	if herr := app.Call(ctx, hostipc.MethodHubOAuthClientCreate, hubOAuthClientCreateParams{
		Name:         "Gemini Web",
		Note:         "Work Account",
		RedirectURIs: []string{"https://gemini.google.com/u/0/oauth/callback"},
	}, &created); herr != nil {
		t.Fatalf("hub.oauth_client_create: %v", herr)
	}
	if !strings.HasPrefix(created.Client.ClientID, "cb-client-") || !strings.HasPrefix(created.ClientSecret, "cbs_") || created.Client.Note != "Work Account" {
		t.Fatalf("unexpected created client: %+v", created)
	}
	if created.EmbeddedStatus.OAuthIssuer != "https://mock-gemini.trycloudflare.com" || len(created.EmbeddedStatus.OAuthClients) != 1 {
		t.Fatalf("unexpected embedded status after client create: %+v", created.EmbeddedStatus)
	}

	// Update account note via signed app Host IPC.
	newNote := "Personal Account"
	var updated hubOAuthClientUpdateResult
	if herr := app.Call(ctx, hostipc.MethodHubOAuthClientUpdate, hubOAuthClientUpdateParams{
		ClientID: created.Client.ClientID,
		Note:     &newNote,
	}, &updated); herr != nil {
		t.Fatalf("hub.oauth_client_update: %v", herr)
	}
	if updated.Client.Note != "Personal Account" || len(updated.EmbeddedStatus.OAuthClients) != 1 || updated.EmbeddedStatus.OAuthClients[0].Note != "Personal Account" {
		t.Fatalf("unexpected updated client: %+v", updated)
	}

	// 4. Complete /authorize + /token with Basic Auth and verify /mcp accepts the minted JWT!
	authForm := url.Values{
		"response_type": {"code"},
		"client_id":     {created.Client.ClientID},
		"redirect_uri":  {"https://gemini.google.com/u/0/oauth/callback"},
		"state":         {"g-state"},
		"username":      {"admin"},
		"password":      {"gemini-test-password"},
	}
	authReq, _ := http.NewRequest(http.MethodPost, base+"/authorize", strings.NewReader(authForm.Encode()))
	authReq.Host = "mock-gemini.trycloudflare.com"
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authResp, err := httpClient.Do(authReq)
	if err != nil {
		t.Fatalf("POST /authorize: %v", err)
	}
	authResp.Body.Close()
	if authResp.StatusCode != http.StatusFound {
		t.Fatalf("POST /authorize status = %d, want 302", authResp.StatusCode)
	}
	loc, _ := url.Parse(authResp.Header.Get("Location"))
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("iss") != "https://mock-gemini.trycloudflare.com" {
		t.Fatalf("unexpected redirect: %s", loc.String())
	}

	tokForm := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {"https://gemini.google.com/u/0/oauth/callback"},
	}
	tokReq, _ := http.NewRequest(http.MethodPost, base+"/token", strings.NewReader(tokForm.Encode()))
	tokReq.Host = "mock-gemini.trycloudflare.com"
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokReq.SetBasicAuth(created.Client.ClientID, created.ClientSecret)
	tokResp, err := httpClient.Do(tokReq)
	if err != nil {
		t.Fatalf("POST /token: %v", err)
	}
	tokBody, _ := io.ReadAll(tokResp.Body)
	tokResp.Body.Close()
	if tokResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /token status = %d: %s", tokResp.StatusCode, string(tokBody))
	}
	var tokOut struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tokBody, &tokOut)

	// Send MCP initialize request over Streamable HTTP with OAuth Bearer JWT and CF Host!
	initPayload := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"Gemini Web","version":"1.0"}}}`
	mcpReq, _ := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(initPayload))
	mcpReq.Host = "mock-gemini.trycloudflare.com"
	mcpReq.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Accept", "application/json, text/event-stream")
	mcpResp, err := httpClient.Do(mcpReq)
	if err != nil {
		t.Fatalf("POST /mcp with OAuth JWT: %v", err)
	}
	mcpBody, _ := io.ReadAll(mcpResp.Body)
	mcpResp.Body.Close()
	if mcpResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /mcp initialize with OAuth JWT status = %d: %s", mcpResp.StatusCode, string(mcpBody))
	}

	// 5. Delete static client via Host IPC.
	var delRes hubOAuthClientDeleteResult
	if herr := app.Call(ctx, hostipc.MethodHubOAuthClientDelete, hubOAuthClientDeleteParams{
		ClientID: created.Client.ClientID,
	}, &delRes); herr != nil {
		t.Fatalf("hub.oauth_client_delete: %v", herr)
	}
	if !delRes.Deleted || len(delRes.EmbeddedStatus.OAuthClients) != 0 {
		t.Fatalf("unexpected delete result: %+v", delRes)
	}
}

func TestEmbeddedHubPeerEnrollListAndRevokeIPC(t *testing.T) {
	rtStore, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	t.Cleanup(func() { _ = rtStore.Close() })
	pc1 := startDaemon(t, func(cfg *Config) {
		cfg.Store = rtStore
	})
	pc1.verifyAppPeerForTests = func(int) error { return nil }
	pc2 := startDaemon(t, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// 1. Diagnostics role and app without CapHub are forbidden.
	diag, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   pc1.Config().HostSocket,
		Role:         hostipc.RoleDiagnostics,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial diagnostics: %v", err)
	}
	defer diag.Close()
	if herr := diag.Call(ctx, hostipc.MethodHubEmbeddedPeerEnroll, nil, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics enroll = %v, want role_forbidden", herr)
	}
	if herr := diag.Call(ctx, hostipc.MethodHubEmbeddedPeerRevoke, hubEmbeddedPeerRevokeParams{HostID: "pc-2"}, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics revoke = %v, want role_forbidden", herr)
	}
	if herr := diag.Call(ctx, hostipc.MethodHubEmbeddedHostUpdate, hubEmbeddedHostUpdateParams{HostID: "pc-2", Name: "X"}, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("diagnostics host update = %v, want role_forbidden", herr)
	}

	appNoCap, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   pc1.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost},
	})
	if err != nil {
		t.Fatalf("dial app without CapHub: %v", err)
	}
	defer appNoCap.Close()
	if herr := appNoCap.Call(ctx, hostipc.MethodHubEmbeddedPeerEnroll, nil, nil); herr == nil || herr.Code != hostipc.CodeRoleForbidden {
		t.Fatalf("app without CapHub enroll = %v, want role_forbidden", herr)
	}

	app, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   pc1.Config().HostSocket,
		Role:         hostipc.RoleApp,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapHub},
	})
	if err != nil {
		t.Fatalf("dial app: %v", err)
	}
	defer app.Close()

	// 2. Enroll fails when accept_peers is disabled.
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedPeerEnroll, nil, nil); herr == nil {
		t.Fatal("expected enroll failure when accept_peers is false")
	}

	// 3. Enable Embedded Hub with accept_peers=true.
	var embSt EmbeddedHubStatus
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedConfigure, EmbeddedHubOverride{
		Enabled:     true,
		ListenAddr:  "127.0.0.1:0",
		AuthMode:    "bearer",
		AcceptPeers: true,
	}, &embSt); herr != nil {
		t.Fatalf("enable embedded hub with accept_peers: %v", herr)
	}
	if !embSt.Running || !embSt.AcceptPeers {
		t.Fatalf("unexpected embedded status: %+v", embSt)
	}

	// 4. Mint enrollment code via Host IPC.
	var enrollRes hubEmbeddedPeerEnrollResult
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedPeerEnroll, hubEmbeddedPeerEnrollParams{
		TTLSeconds: 600,
	}, &enrollRes); herr != nil {
		t.Fatalf("hub.embedded_peer_enroll: %v", herr)
	}
	if !strings.HasPrefix(enrollRes.EnrollmentCode, "enr_") || enrollRes.HubID != embSt.LocalHubID || enrollRes.HubURL != "http://"+embSt.EffectiveAddr {
		t.Fatalf("unexpected enroll result: %+v", enrollRes)
	}
	if _, err := time.Parse(time.RFC3339, enrollRes.ExpiresAt); err != nil {
		t.Fatalf("invalid expires_at %q: %v", enrollRes.ExpiresAt, err)
	}

	// 5. Pair pc2 and verify it shows online in hub.embedded_status.peers.
	if _, err := pc2.ConfigureHubLink(ctx, HubLinkConfigureRequest{
		HubURL:         enrollRes.HubURL,
		EnrollmentCode: enrollRes.EnrollmentCode,
		HostID:         "arm-peer-1",
		HostName:       "ARM Peer",
	}); err != nil {
		t.Fatalf("pc2 ConfigureHubLink: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	foundOnline := false
	for time.Now().Before(deadline) {
		var cur EmbeddedHubStatus
		if herr := app.Call(ctx, hostipc.MethodHubEmbeddedStatus, nil, &cur); herr != nil {
			t.Fatalf("hub.embedded_status: %v", herr)
		}
		for _, p := range cur.Peers {
			if p.HostID == "arm-peer-1" && p.Online {
				foundOnline = true
				break
			}
		}
		if foundOnline {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !foundOnline {
		t.Fatal("arm-peer-1 did not appear online in hub.embedded_status.peers")
	}

	// 5b. Verify local_host is returned and update custom name + note for BOTH local host and remote peer.
	var statusWithLocal EmbeddedHubStatus
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedStatus, nil, &statusWithLocal); herr != nil {
		t.Fatalf("hub.embedded_status local_host: %v", herr)
	}
	if statusWithLocal.LocalHost == nil || !statusWithLocal.LocalHost.IsLocal || statusWithLocal.LocalHost.HostID == "" {
		t.Fatalf("expected local_host in embedded status, got %+v", statusWithLocal.LocalHost)
	}
	localID := statusWithLocal.LocalHost.HostID

	var localUpdate hubEmbeddedHostUpdateResult
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedHostUpdate, hubEmbeddedHostUpdateParams{
		HostID: localID,
		Name:   "主力 Mac",
		Note:   "本地开发机",
	}, &localUpdate); herr != nil {
		t.Fatalf("update local host meta: %v", herr)
	}
	if localUpdate.Name != "主力 Mac" || localUpdate.Note != "本地开发机" || localUpdate.EmbeddedStatus.LocalHost == nil || localUpdate.EmbeddedStatus.LocalHost.Name != "主力 Mac" || localUpdate.EmbeddedStatus.LocalHost.Note != "本地开发机" {
		t.Fatalf("unexpected local host update result: %+v", localUpdate)
	}
	ov, ok, err := loadEmbeddedHubOverride(pc1.Config().DataDir)
	if err != nil || !ok || ov.LocalHostName != "主力 Mac" || ov.LocalHostNote != "本地开发机" {
		t.Fatalf("local host meta not persisted to override: ok=%v err=%v ov=%+v", ok, err, ov)
	}

	var peerUpdate hubEmbeddedHostUpdateResult
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedHostUpdate, hubEmbeddedHostUpdateParams{
		HostID: "arm-peer-1",
		Name:   "Oracle ARM 节点",
		Note:   "后端与 Docker",
	}, &peerUpdate); herr != nil {
		t.Fatalf("update peer host meta: %v", herr)
	}
	if peerUpdate.Name != "Oracle ARM 节点" || peerUpdate.Note != "后端与 Docker" {
		t.Fatalf("unexpected peer update result: %+v", peerUpdate)
	}
	if len(peerUpdate.EmbeddedStatus.Peers) != 1 || peerUpdate.EmbeddedStatus.Peers[0].Name != "Oracle ARM 节点" || peerUpdate.EmbeddedStatus.Peers[0].ReportedName != "ARM Peer" || peerUpdate.EmbeddedStatus.Peers[0].Note != "后端与 Docker" {
		t.Fatalf("peer list missing custom meta/reported_name: %+v", peerUpdate.EmbeddedStatus.Peers)
	}

	// 5c. Remote peer audit + host_id filtering (including legacy empty host_id matching local host).
	pc1.recordRemoteHubToolCall(embSt.LocalHubID, mcphub.RemoteCallAuditEvent{
		StartedAt:  time.Now().UTC(),
		DurationMS: 42,
		ClientName: "Muse",
		HostID:     "arm-peer-1",
		ToolName:   "read",
		Arguments:  map[string]any{"path": "/data/projects/demo/main.go"},
	})
	auditStore := pc1.Config().Store.(toolCallAuditStore)
	if _, err := auditStore.RecordMCPToolCall(ctx, runtime.ToolCallRecord{
		At:          time.Now().UTC(),
		CallerClass: string(CallerLocalMCP),
		PrincipalID: "uid:501:local_mcp",
		HostID:      "",
		ToolName:    "ping",
		Status:      runtime.ToolCallOK,
	}); err != nil {
		t.Fatalf("record legacy local call: %v", err)
	}
	reader := pc1.Config().Store.(runtimeInspectorStore)
	peerCalls, err := reader.RuntimeToolCalls(ctx, runtime.ToolCallsListArgs{HostID: "arm-peer-1"}, pc1.redactor.redact)
	if err != nil {
		t.Fatalf("RuntimeToolCalls arm-peer-1: %v", err)
	}
	if len(peerCalls.Calls) != 1 || peerCalls.Calls[0].HostID != "arm-peer-1" || peerCalls.Calls[0].ToolName != "read" {
		t.Fatalf("unexpected peerCalls: %+v", peerCalls.Calls)
	}
	localCalls, err := reader.RuntimeToolCalls(ctx, runtime.ToolCallsListArgs{HostID: localID, IncludeEmptyHost: true}, pc1.redactor.redact)
	if err != nil {
		t.Fatalf("RuntimeToolCalls local: %v", err)
	}
	if len(localCalls.Calls) != 1 || localCalls.Calls[0].ToolName != "ping" {
		t.Fatalf("expected legacy empty host_id call under local host, got %+v", localCalls.Calls)
	}

	// 6. Revoke peer via Host IPC and verify it disappears.
	var revokeRes hubEmbeddedPeerRevokeResult
	if herr := app.Call(ctx, hostipc.MethodHubEmbeddedPeerRevoke, hubEmbeddedPeerRevokeParams{
		HostID: "arm-peer-1",
	}, &revokeRes); herr != nil {
		t.Fatalf("hub.embedded_peer_revoke: %v", herr)
	}
	if !revokeRes.Revoked || revokeRes.HostID != "arm-peer-1" || len(revokeRes.EmbeddedStatus.Peers) != 0 {
		t.Fatalf("unexpected revoke result: %+v", revokeRes)
	}
}

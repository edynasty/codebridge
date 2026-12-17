package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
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
		hostipc.MethodHubTokenRotate,
		hostipc.MethodHubCloudflareStatus,
		hostipc.MethodHubCloudflareConfigure,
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

	// Rotate local token over Host IPC (returns plaintext once).
	var rot hubTokenRotateResult
	if herr := app.Call(ctx, hostipc.MethodHubTokenRotate, map[string]any{}, &rot); herr != nil {
		t.Fatalf("hub.token_rotate: %v", herr)
	}
	if !strings.HasPrefix(rot.Token, "cbk_") || rot.Record.ScopeChannel != mcphub.ScopeChannelLocalMCP {
		t.Fatalf("unexpected token_rotate result: %+v", rot)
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

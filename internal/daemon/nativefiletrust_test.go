package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func nativeFileTrustIPCTestDaemon(t *testing.T, tunnelID string, verify func(int) error) *Daemon {
	t.Helper()
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.ControlPlaneTunnelID = tunnelID
	})
	d.verifyAppPeerForTests = verify
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("daemon.Run: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("daemon did not shut down")
		}
	})
	waitForPath(t, d.Config().HostSocket)
	return d
}

func TestNativeFileTrustSignedAppIPCGrantStatusRevoke(t *testing.T) {
	var rejectSignature atomic.Bool
	d := nativeFileTrustIPCTestDaemon(t, "owner-endpoint", func(int) error {
		if rejectSignature.Load() {
			return errors.New("signature changed")
		}
		return nil
	})
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	statusInput := runtimeCommandInput{Command: "native_files_trust_status", Args: json.RawMessage(`{"caller_class":"remote_ai"}`)}
	var statusOut struct {
		Command string                `json:"command"`
		OK      bool                  `json:"ok"`
		Detail  nativeFileTrustStatus `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, statusInput, &statusOut); err != nil {
		t.Fatal(err)
	}
	if !statusOut.OK || statusOut.Detail.PrincipalID != "tunnel:owner-endpoint" || len(statusOut.Detail.Grants) != 0 {
		t.Fatalf("initial status = %+v", statusOut)
	}

	for _, peer := range []struct {
		role   hostipc.Role
		caps   []hostipc.Capability
		reason string
	}{
		{role: hostipc.RoleDiagnostics, caps: []hostipc.Capability{hostipc.CapRuntime}, reason: "role_forbidden"},
		{role: hostipc.RoleApp, reason: "runtime_command_app_only"},
	} {
		client, peerCtx := credentialIPCTestDial(t, d, peer.role, peer.caps...)
		credentialIPCRequireError(t, client.Call(peerCtx, hostipc.MethodRuntimeCommand, statusInput, &statusOut), hostipc.CodeRoleForbidden, peer.reason)
	}
	rejectSignature.Store(true)
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, statusInput, &statusOut), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejectSignature.Store(false)

	broadArgs, _ := json.Marshal(nativeFileTrustGrantInput{CallerClass: CallerRemoteAI, Roots: []string{"/"}, Actions: []string{"read"}})
	var grantOut struct {
		Command string          `json:"command"`
		OK      bool            `json:"ok"`
		Detail  NativeFileGrant `json:"detail"`
	}
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_files_trust_grant", Args: broadArgs}, &grantOut), hostipc.CodeInvalidParams, "broad_scope_confirmation_required")

	root := t.TempDir()
	grantArgs, _ := json.Marshal(nativeFileTrustGrantInput{CallerClass: CallerRemoteAI, Roots: []string{root}, Actions: []string{"read", "list"}})
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_files_trust_grant", Args: grantArgs}, &grantOut); err != nil {
		t.Fatal(err)
	}
	grant := grantOut.Detail
	if !grantOut.OK || grant.ID == "" || grant.PrincipalID != "tunnel:owner-endpoint" || grant.Broad || len(grant.Actions) != 2 {
		t.Fatalf("grant = %+v", grantOut)
	}
	live, err := d.nativeFiles.trust.LiveNativeFileGrant(CallerRemoteAI, "tunnel:owner-endpoint")
	if err != nil || live == nil || live.ID != grant.ID {
		t.Fatalf("durable live grant = %+v, %v", live, err)
	}

	revokeArgs, _ := json.Marshal(nativeFileTrustRevokeInput{GrantID: grant.ID})
	var revokeOut struct {
		Command string          `json:"command"`
		OK      bool            `json:"ok"`
		Detail  NativeFileGrant `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_files_trust_revoke", Args: revokeArgs}, &revokeOut); err != nil {
		t.Fatal(err)
	}
	if !revokeOut.OK || revokeOut.Detail.RevokedAt.IsZero() || revokeOut.Detail.RevokeReason != "signed_owner_app" {
		t.Fatalf("revoke = %+v", revokeOut)
	}
	live, err = d.nativeFiles.trust.LiveNativeFileGrant(CallerRemoteAI, "tunnel:owner-endpoint")
	if err != nil || live != nil {
		t.Fatalf("revoked grant remained live: %+v, %v", live, err)
	}

	events, err := d.cfg.Store.EventsAfter(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var created, revoked bool
	for _, event := range events {
		created = created || event.Kind == "native_file.grant.created"
		revoked = revoked || event.Kind == "native_file.grant.revoked"
	}
	if !created || !revoked {
		t.Fatalf("grant audit events missing: created=%t revoked=%t", created, revoked)
	}
}

func TestNativeFileTrustRejectsUnconfiguredRemotePrincipal(t *testing.T) {
	d := nativeFileTrustIPCTestDaemon(t, "", func(int) error { return nil })
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	var out runtimeCommandOutput
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_files_trust_status", Args: json.RawMessage(`{"caller_class":"remote_ai"}`)}, &out), hostipc.CodeInvalidParams, "remote_principal_unconfigured")
}

package daemon

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func TestNativeShellTrustSignedAppIPCGrantStatusRevoke(t *testing.T) {
	var rejectSignature atomic.Bool
	d := nativeFileTrustIPCTestDaemon(t, "shell-owner-endpoint", func(int) error {
		if rejectSignature.Load() {
			return errors.New("signature changed")
		}
		return nil
	})
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	statusInput := runtimeCommandInput{Command: "native_shell_trust_status", Args: json.RawMessage(`{"caller_class":"remote_ai"}`)}
	var statusOut struct {
		Command string                 `json:"command"`
		OK      bool                   `json:"ok"`
		Detail  nativeShellTrustStatus `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, statusInput, &statusOut); err != nil {
		t.Fatal(err)
	}
	if !statusOut.OK || statusOut.Detail.PrincipalID != "tunnel:shell-owner-endpoint" || statusOut.Detail.Scope != "macos_user_identity" || len(statusOut.Detail.Grants) != 0 {
		t.Fatalf("initial status: %+v", statusOut)
	}
	rejectSignature.Store(true)
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, statusInput, &statusOut), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejectSignature.Store(false)

	grantArgs, _ := json.Marshal(nativeShellTrustGrantInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	var grantOut struct {
		Command string           `json:"command"`
		OK      bool             `json:"ok"`
		Detail  NativeShellGrant `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_shell_trust_grant", Args: grantArgs}, &grantOut); err != nil {
		t.Fatal(err)
	}
	if !grantOut.OK || grantOut.Detail.ID == "" || grantOut.Detail.PrincipalID != "tunnel:shell-owner-endpoint" {
		t.Fatalf("grant: %+v", grantOut)
	}
	var badGrant runtimeCommandOutput
	badArgs, _ := json.Marshal(nativeShellTrustGrantInput{CallerClass: CallerLocalMCP})
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_shell_trust_grant", Args: badArgs}, &badGrant), hostipc.CodeInvalidParams, "full_user_shell_confirmation_required")

	revokeArgs, _ := json.Marshal(nativeShellTrustRevokeInput{GrantID: grantOut.Detail.ID})
	var revokeOut struct {
		Command string           `json:"command"`
		OK      bool             `json:"ok"`
		Detail  NativeShellGrant `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_shell_trust_revoke", Args: revokeArgs}, &revokeOut); err != nil {
		t.Fatal(err)
	}
	if !revokeOut.OK || revokeOut.Detail.RevokedAt.IsZero() || revokeOut.Detail.RevokeReason != "signed_owner_app" {
		t.Fatalf("revoke: %+v", revokeOut)
	}
}

package daemon

import (
	"encoding/json"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func TestNativeDevelopmentAccessSignedAppAtomicLifecycle(t *testing.T) {
	d := nativeFileTrustIPCTestDaemon(t, "development-owner-endpoint", func(int) error { return nil })
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)

	statusArgs := json.RawMessage(`{"caller_class":"remote_ai"}`)
	var status struct {
		Command string                        `json:"command"`
		OK      bool                          `json:"ok"`
		Detail  nativeDevelopmentAccessStatus `json:"detail"`
	}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_development_access_status", Args: statusArgs}, &status); err != nil {
		t.Fatal(err)
	}
	if !status.OK || status.Detail.State != "disabled" || status.Detail.PrincipalID != "tunnel:development-owner-endpoint" {
		t.Fatalf("initial status: %+v", status)
	}

	badArgs, _ := json.Marshal(nativeDevelopmentAccessInput{CallerClass: CallerRemoteAI})
	var ignored runtimeCommandOutput
	credentialIPCRequireError(t, app.Call(ctx, hostipc.MethodRuntimeCommand,
		runtimeCommandInput{Command: "native_development_access_grant", Args: badArgs}, &ignored),
		hostipc.CodeInvalidParams, "full_development_confirmation_required")

	grantArgs, _ := json.Marshal(nativeDevelopmentAccessInput{CallerClass: CallerRemoteAI, ConfirmFull: true})
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_development_access_grant", Args: grantArgs}, &status); err != nil {
		t.Fatal(err)
	}
	if !status.OK || status.Detail.State != "enabled" || !fullNativeFileGrant(status.Detail.Files) || status.Detail.Shell == nil || status.Detail.Files.PrincipalID != status.Detail.Shell.PrincipalID {
		t.Fatalf("enabled status: %+v", status)
	}
	firstFiles, firstShell := status.Detail.Files.ID, status.Detail.Shell.ID

	// A repeated explicit owner decision atomically replaces both records rather
	// than returning a misleading half-success.
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_development_access_grant", Args: grantArgs}, &status); err != nil {
		t.Fatal(err)
	}
	if status.Detail.Files.ID == firstFiles || status.Detail.Shell.ID == firstShell {
		t.Fatalf("combined replacement reused old grants: %+v", status.Detail)
	}

	status.Detail = nativeDevelopmentAccessStatus{}
	if err := app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "native_development_access_revoke", Args: statusArgs}, &status); err != nil {
		t.Fatal(err)
	}
	if !status.OK || status.Detail.State != "disabled" || status.Detail.Files != nil || status.Detail.Shell != nil {
		t.Fatalf("revoked status: %+v", status)
	}
	if file, _ := d.nativeFiles.trust.LiveNativeFileGrant(CallerRemoteAI, status.Detail.PrincipalID); file != nil {
		t.Fatalf("file authority survived: %+v", file)
	}
	if shell, _ := d.nativeShell.trust.LiveNativeShellGrant(CallerRemoteAI, status.Detail.PrincipalID); shell != nil {
		t.Fatalf("shell authority survived: %+v", shell)
	}
}

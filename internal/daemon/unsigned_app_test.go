//go:build !windows

package daemon

import (
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func TestAppUnsignedDevConfigPrecedenceAndFailClosed(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.AppSigningConfigured() {
		t.Fatalf("default config must not report AppSigningConfigured")
	}
	if cfg.AppUnsignedDevConfigured() {
		t.Fatalf("default config must not report AppUnsignedDevConfigured")
	}
	if appRoleConfigured(cfg) {
		t.Fatalf("default config must fail closed for app role")
	}

	// Explicit unsigned-dev opt-in without Team ID enables unsigned-dev mode on macOS only.
	cfg.AllowUnsignedApp = true
	cfg.AppBundleID = "com.codebridge.app"
	if !cfg.AppUnsignedDevConfigured() {
		t.Fatalf("expected AppUnsignedDevConfigured when AllowUnsignedApp=true and AppTeamID is empty")
	}
	if runtime.GOOS == "darwin" && !appRoleConfigured(cfg) {
		t.Fatalf("expected appRoleConfigured on darwin when unsigned-dev mode is explicitly configured")
	}

	// Signed mode ALWAYS takes precedence over AllowUnsignedApp!
	cfg.AppTeamID = "HXAV5ALQQG"
	if !cfg.AppSigningConfigured() {
		t.Fatalf("expected AppSigningConfigured when AppTeamID and AppBundleID are set")
	}
	if cfg.AppUnsignedDevConfigured() {
		t.Fatalf("signed AppTeamID MUST disable AppUnsignedDevConfigured even when AllowUnsignedApp=true")
	}

	// Verify verifyAppPeerPlatform never falls back to unsigned mode when AppTeamID is set.
	d := &Daemon{cfg: cfg}
	err := d.verifyAppPeerPlatform(os.Getpid())
	var sigErr *hostipc.SignatureError
	if !errors.As(err, &sigErr) {
		t.Fatalf("expected SignatureError for go test process under signed AppTeamID, got %v", err)
	}
	if runtime.GOOS == "darwin" && sigErr.Reason != "app_signature_invalid" {
		t.Fatalf("expected strict SecCodeCheckValidity failure (app_signature_invalid), got %+v", sigErr)
	}

	// Even with AppTeamID set and missing AppBundleID, AllowUnsignedApp must never bypass.
	dIncomplete := &Daemon{cfg: Config{AppTeamID: "HXAV5ALQQG", AllowUnsignedApp: true}}
	err = dIncomplete.verifyAppPeerPlatform(os.Getpid())
	if !errors.As(err, &sigErr) || sigErr.Reason != "signing_identity_not_configured" {
		t.Fatalf("expected signing_identity_not_configured when AppTeamID set without AppBundleID, got %v", err)
	}
}

func TestApplyEnvReadsAllowUnsignedApp(t *testing.T) {
	t.Setenv(EnvAllowUnsignedApp, "1")
	t.Setenv(EnvAppBundleID, "com.codebridge.app")
	t.Setenv(EnvAppTeamID, "")

	cfg := DefaultConfig()
	cfg.ApplyEnv()
	if !cfg.AllowUnsignedApp {
		t.Fatalf("expected ApplyEnv to enable AllowUnsignedApp from %s=1", EnvAllowUnsignedApp)
	}
	if !cfg.AppUnsignedDevConfigured() {
		t.Fatalf("expected AppUnsignedDevConfigured after ApplyEnv")
	}
}

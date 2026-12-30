//go:build darwin && cgo

package hostipc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProcessStartTimeSelfAndInvalidPID(t *testing.T) {
	sec, usec, ok := processStartTime(os.Getpid())
	if !ok || sec == 0 {
		t.Fatalf("expected valid start time for self pid, got ok=%v sec=%d usec=%d", ok, sec, usec)
	}
	if _, _, ok := processStartTime(-1); ok {
		t.Fatalf("expected invalid pid -1 to fail processStartTime")
	}
}

func TestVerifyPeerCodeSignatureRejectsInvalidPIDWithoutCaching(t *testing.T) {
	err := VerifyPeerCodeSignature(-1, "identifier \"com.example.none\"")
	var sigErr *SignatureError
	if !errors.As(err, &sigErr) || sigErr.Reason != "app_signature_invalid" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUnsignedDevAppBundlePathParsing(t *testing.T) {
	if bundle, ok := unsignedDevAppBundleFromExecutable("/Applications/CodeBridge.app/Contents/MacOS/CodeBridge"); !ok || bundle != "/Applications/CodeBridge.app" {
		t.Fatalf("expected /Applications/CodeBridge.app, got %q ok=%v", bundle, ok)
	}
	for _, bad := range []string{
		"",
		"CodeBridge.app/Contents/MacOS/CodeBridge",
		"/Applications/CodeBridge.app/Contents/MacOS/OtherBin",
		"/Applications/CodeBridge/Contents/MacOS/CodeBridge",
		"/usr/local/bin/CodeBridge",
		"/.app/Contents/MacOS/CodeBridge",
	} {
		if bundle, ok := unsignedDevAppBundleFromExecutable(bad); ok {
			t.Fatalf("expected %q to be rejected, got %q", bad, bundle)
		}
	}
}

func TestReadUnsignedAppBundleInfoAndVerifyRejectsNonAppProcess(t *testing.T) {
	tmp := t.TempDir()
	unsignedApp := filepath.Join(tmp, "CodeBridge.app")
	if err := os.MkdirAll(filepath.Join(unsignedApp, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	unsignedPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.codebridge.app</string>
  <key>CodeBridgeBuildKind</key><string>unsigned-dev</string>
  <key>CodeBridgeUnsignedDevBuild</key><true/>
  <key>CodeBridgeExpectedTeamIdentifier</key><string></string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(unsignedApp, "Contents", "Info.plist"), []byte(unsignedPlist), 0o644); err != nil {
		t.Fatal(err)
	}
	bid, kind, team, uflag, ok := readUnsignedAppBundleInfo(unsignedApp)
	if !ok || bid != "com.codebridge.app" || kind != "unsigned-dev" || team != "" || !uflag {
		t.Fatalf("unexpected unsigned plist read: ok=%v bid=%q kind=%q team=%q uflag=%v", ok, bid, kind, team, uflag)
	}

	// Self (go test binary) is not inside a CodeBridge.app bundle and must be rejected.
	err := VerifyUnsignedAppPeer(os.Getpid(), "com.codebridge.app")
	var sigErr *SignatureError
	if !errors.As(err, &sigErr) || sigErr.Reason != "app_signature_invalid" {
		t.Fatalf("expected go test binary to be rejected by VerifyUnsignedAppPeer, got: %v", err)
	}
	if err := VerifyUnsignedAppPeer(-1, "com.codebridge.app"); err == nil {
		t.Fatalf("expected invalid pid to fail")
	}
	if err := VerifyUnsignedAppPeer(os.Getpid(), ""); err == nil {
		t.Fatalf("expected empty bundle id to fail")
	}
}

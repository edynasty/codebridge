//go:build windows

package hostipc

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// SignatureError reports an unavailable or failed live peer identity check.
type SignatureError struct {
	PID    int
	Status int32
	Reason string
	Detail string
}

func (e *SignatureError) Error() string {
	return fmt.Sprintf("hostipc: %s (pid %d): %s", e.Reason, e.PID, e.Detail)
}

// AppRequirement formats a diagnostic description of the app identity policy.
func AppRequirement(teamID, bundleID string) string {
	if teamID == "" && bundleID == "" {
		return "windows-same-user-sibling-app"
	}
	return fmt.Sprintf("anchor apple generic and certificate leaf[subject.OU] = %q and identifier %q", teamID, bundleID)
}

func queryProcessImagePath(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d", pid)
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:size]), nil
}

func canonicalWinPath(p string) string {
	if p == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return strings.ToLower(filepath.Clean(p))
}

// VerifyPeerCodeSignature verifies on Windows that the live app-role peer runs
// under the same Windows user SID and is the sibling CodeBridge.exe desktop
// application (or explicitly configured CODEBRIDGE_WIN_APP_PATH).
func VerifyPeerCodeSignature(pid int, _ string) error {
	if err := verifyWindowsSameUser(pid); err != nil {
		return &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: err.Error()}
	}
	peerPath, err := queryProcessImagePath(pid)
	if err != nil {
		return &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: "query peer executable: " + err.Error()}
	}
	selfPath, err := os.Executable()
	if err != nil {
		return &SignatureError{PID: pid, Reason: "app_signature_unavailable", Detail: "query daemon executable: " + err.Error()}
	}
	peerNorm := canonicalWinPath(peerPath)
	selfNorm := canonicalWinPath(selfPath)
	siblingApp := canonicalWinPath(filepath.Join(filepath.Dir(selfPath), "CodeBridge.exe"))

	if peerNorm == siblingApp || peerNorm == selfNorm {
		return nil
	}
	if envApp := strings.TrimSpace(os.Getenv("CODEBRIDGE_WIN_APP_PATH")); envApp != "" && filepath.IsAbs(envApp) {
		if peerNorm == canonicalWinPath(envApp) {
			return nil
		}
	}
	return &SignatureError{
		PID:    pid,
		Reason: "app_signature_invalid",
		Detail: fmt.Sprintf("peer executable %q is not sibling CodeBridge.exe", peerPath),
	}
}

// VerifyUnsignedAppPeer is macOS-only; Windows always uses VerifyPeerCodeSignature.
func VerifyUnsignedAppPeer(pid int, _ string) error {
	return &SignatureError{
		PID:    pid,
		Reason: "app_signature_unavailable",
		Detail: "unsigned-dev macOS bundle verification is unavailable on Windows",
	}
}

// PeerSignatureInfo reports the resolved Windows executable path for pid.
func PeerSignatureInfo(pid int) (string, error) {
	if err := verifyWindowsSameUser(pid); err != nil {
		return "", &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: err.Error()}
	}
	p, err := queryProcessImagePath(pid)
	if err != nil {
		return "", &SignatureError{PID: pid, Reason: "app_signature_unavailable", Detail: err.Error()}
	}
	return p, nil
}

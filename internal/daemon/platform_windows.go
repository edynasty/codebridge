//go:build windows

package daemon

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/edynasty/codebridge/internal/hostipc"
	"golang.org/x/sys/windows"
)

const windowsStillActive = 259

func configureIsolatedProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == windowsStillActive
}

func isDaemonNotDirError(err error) bool {
	return errors.Is(err, windows.ERROR_DIRECTORY)
}

func checkPrivateKeyModeAndOwner(_ os.FileInfo, _ bool) string {
	return ""
}

func checkPrivateFileModePerm(_ os.FileInfo) bool {
	return true
}

func openPrivateFileNoFollow(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, errors.New("private preview ICE configuration rejected")
	}
	return os.Open(path)
}

func defaultPlatformPaths() (dataDir, runDir, logFile string, pingCommand []string) {
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		dataDir = filepath.Join(localAppData, "CodeBridge")
	} else if dir, err := os.UserCacheDir(); err == nil {
		dataDir = filepath.Join(dir, "CodeBridge")
	} else if dir, err := os.UserConfigDir(); err == nil {
		dataDir = filepath.Join(dir, "CodeBridge")
	} else {
		home, _ := os.UserHomeDir()
		dataDir = filepath.Join(home, "AppData", "Local", "CodeBridge")
	}
	runDir = filepath.Join(dataDir, "run")
	logFile = filepath.Join(dataDir, "logs", "codebridged.log")
	pingCommand = []string{"cmd.exe", "/C", "echo", "codebridge-native-host"}
	return dataDir, runDir, logFile, pingCommand
}

func (d *Daemon) verifyAppPeerPlatform(pid int) error {
	return hostipc.VerifyPeerCodeSignature(pid, hostipc.AppRequirement(d.cfg.AppTeamID, d.cfg.AppBundleID))
}

func ensureRunDirPermissions(_ string) error {
	return nil
}

func isExecutableInfo(info os.FileInfo) bool {
	return info.Mode().IsRegular()
}

func pathWithinRoot(cleanPath, cleanRoot string) bool {
	if cleanRoot == string(filepath.Separator) || cleanRoot == "/" || cleanRoot == "*" {
		return true
	}
	p := strings.ToLower(cleanPath)
	r := strings.ToLower(cleanRoot)
	if p == r {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(r, sep) {
		r += sep
	}
	return strings.HasPrefix(p, r)
}

func terminateProcessGracefully(proc *os.Process) {
	if proc != nil {
		_ = proc.Kill()
	}
}

func terminateProcessGroupGracefully(proc *os.Process) {
	if proc != nil {
		_ = proc.Kill()
	}
}

func killProcessGroup(proc *os.Process) {
	if proc != nil {
		_ = proc.Kill()
	}
}

func appRoleConfigured(_ Config) bool {
	return true
}

func platformNativeHostChecks() []SmokeCheck {
	return []SmokeCheck{
		{Name: "shell", Argv: []string{"cmd.exe", "/C", "echo", "codebridge-native-host"}},
		{Name: "git", Argv: []string{"git", "--version"}},
		{Name: "docker", Argv: []string{"docker", "version"}},
		{Name: "ssh", Argv: []string{"ssh", "-V"}},
		{Name: "kubectl", Argv: []string{"kubectl", "version", "--client"}},
		{Name: "path", Argv: []string{"where.exe", "git"}},
	}
}

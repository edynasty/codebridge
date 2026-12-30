//go:build !windows

package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/edynasty/codebridge/internal/hostipc"
)

func configureIsolatedProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func isDaemonNotDirError(err error) bool {
	return errors.Is(err, syscall.ENOTDIR)
}

func checkPrivateKeyModeAndOwner(fi os.FileInfo, exact0600 bool) string {
	if exact0600 {
		if fi.Mode().Perm() != 0o600 {
			return fmt.Sprintf("mode %04o is not 0600", fi.Mode().Perm())
		}
	} else {
		if perm := fi.Mode().Perm(); perm&0o077 != 0 {
			return fmt.Sprintf("mode is %04o; 0600 is required", perm)
		}
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok && sys.Uid != uint32(os.Getuid()) {
		return fmt.Sprintf("owner uid %d is not %d", sys.Uid, os.Getuid())
	}
	return ""
}

func checkPrivateFileModePerm(info os.FileInfo) bool {
	return info.Mode().Perm()&0077 == 0
}

func openPrivateFileNoFollow(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "private preview ICE configuration"), nil
}

func defaultPlatformPaths() (dataDir, runDir, logFile string, pingCommand []string) {
	if dir, err := os.UserConfigDir(); err == nil {
		dataDir = filepath.Join(dir, "CodeBridge")
	} else {
		home, _ := os.UserHomeDir()
		dataDir = filepath.Join(home, "Library", "Application Support", "CodeBridge")
	}
	runDir = filepath.Join(dataDir, "run")
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			logFile = filepath.Join(home, "Library", "Logs", "CodeBridge", "codebridged.log")
		}
	} else {
		logFile = filepath.Join(dataDir, "logs", "codebridged.log")
	}
	pingCommand = []string{"/usr/bin/printf", "codebridge-native-host"}
	return dataDir, runDir, logFile, pingCommand
}

func (d *Daemon) verifyAppPeerPlatform(pid int) error {
	// Signed mode ALWAYS takes precedence whenever an Apple Team ID is configured.
	if strings.TrimSpace(d.cfg.AppTeamID) != "" {
		if !d.cfg.AppSigningConfigured() {
			return &hostipc.SignatureError{PID: pid, Reason: "signing_identity_not_configured",
				Detail: "app-team-id configured without app-bundle-id"}
		}
		requirement := hostipc.AppRequirement(d.cfg.AppTeamID, d.cfg.AppBundleID)
		return hostipc.VerifyPeerCodeSignature(pid, requirement)
	}
	if runtime.GOOS == "darwin" && d.cfg.AppUnsignedDevConfigured() {
		return hostipc.VerifyUnsignedAppPeer(pid, d.cfg.AppBundleID)
	}
	return &hostipc.SignatureError{PID: pid, Reason: "signing_identity_not_configured",
		Detail: "no -app-team-id/-app-bundle-id configured"}
}

func ensureRunDirPermissions(dir string) error {
	return os.Chmod(dir, 0o700)
}

func isExecutableInfo(info os.FileInfo) bool {
	return info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func pathWithinRoot(cleanPath, cleanRoot string) bool {
	if cleanRoot == string(filepath.Separator) || cleanPath == cleanRoot {
		return true
	}
	return strings.HasPrefix(cleanPath, cleanRoot+string(filepath.Separator))
}

func terminateProcessGracefully(proc *os.Process) {
	if proc != nil {
		_ = proc.Signal(syscall.SIGTERM)
	}
}

func terminateProcessGroupGracefully(proc *os.Process) {
	if proc != nil && proc.Pid > 0 {
		_ = syscall.Kill(-proc.Pid, syscall.SIGTERM)
		_ = proc.Signal(syscall.SIGTERM)
	}
}

func killProcessGroup(proc *os.Process) {
	if proc != nil && proc.Pid > 0 {
		_ = syscall.Kill(-proc.Pid, syscall.SIGKILL)
		_ = proc.Kill()
	}
}

func appRoleConfigured(cfg Config) bool {
	if cfg.AppSigningConfigured() {
		return true
	}
	return runtime.GOOS == "darwin" && cfg.AppUnsignedDevConfigured()
}

func platformNativeHostChecks() []SmokeCheck {
	return []SmokeCheck{
		{Name: "shell", Argv: []string{"/bin/sh", "-c", "printf codebridge-native-host"}},
		{Name: "git", Argv: []string{"git", "--version"}},
		// `docker version` contacts the Docker Desktop daemon, so the check proves
		// SERVER access, not just that a client binary exists.
		{Name: "docker", Argv: []string{"docker", "version"}},
		{Name: "ssh", Argv: []string{"ssh", "-V"}},
		{Name: "kubectl", Argv: []string{"kubectl", "version", "--client"}},
		{Name: "path", Argv: []string{"/usr/bin/which", "-a", "git"}},
	}
}

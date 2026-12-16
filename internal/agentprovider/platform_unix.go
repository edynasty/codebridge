//go:build !windows

package agentprovider

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureIsolatedProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func configureProbeProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func killUnstartedGroup(cmd *exec.Cmd) {
	if group, groupErr := syscall.Getpgid(cmd.Process.Pid); groupErr == nil && group == cmd.Process.Pid {
		_ = syscall.Kill(-group, syscall.SIGKILL)
	} else {
		_ = cmd.Process.Kill()
	}
}

func isProcessMissingErr(err error) bool {
	return errors.Is(err, syscall.ESRCH)
}

func verifyEvidenceDirOwner(info os.FileInfo) error {
	if info.Mode().Perm()&0077 != 0 {
		return errors.New("browser evidence directory must be private")
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) {
		return errors.New("browser evidence directory must be owned by this user")
	}
	return nil
}

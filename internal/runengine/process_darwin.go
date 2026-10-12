//go:build darwin

package runengine

import (
	"errors"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"golang.org/x/sys/unix"
)

func inspectNative(pid int) (agentport.ProcessIdentity, bool, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.ENOENT) {
		return agentport.ProcessIdentity{}, false, nil
	}
	// x/sys reports EIO when kern.proc.pid returns an empty buffer after exit.
	// Confirm absence with a non-signalling kernel query; never reinterpret an
	// inspection error for a live or reused PID as permission to signal it.
	if errors.Is(err, syscall.EIO) {
		if _, presenceErr := syscall.Getpgid(pid); errors.Is(presenceErr, syscall.ESRCH) {
			return agentport.ProcessIdentity{}, false, nil
		}
	}
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	if info.Proc.P_pid == 0 {
		return agentport.ProcessIdentity{}, false, nil
	}
	group, err := syscall.Getpgid(pid)
	if errors.Is(err, syscall.ESRCH) {
		return agentport.ProcessIdentity{}, false, nil
	}
	if err != nil {
		return agentport.ProcessIdentity{}, false, err
	}
	start := info.Proc.P_starttime
	return agentport.ProcessIdentity{PID: pid, StartedAt: time.Unix(start.Sec, int64(start.Usec)*1000).UTC(), GroupID: group}, true, nil
}

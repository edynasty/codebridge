//go:build darwin

package agentprovider

import (
	"errors"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"golang.org/x/sys/unix"
)

func processStartedAt(pid int) (time.Time, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(info.Proc.P_starttime.Sec, int64(info.Proc.P_starttime.Usec)*1000).UTC(), nil
}

func processIdentityMatches(id agentport.ProcessIdentity) (bool, error) {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", id.PID)
	if err != nil {
		return false, err
	}
	start := info.Proc.P_starttime
	return int(info.Proc.P_pid) == id.PID && int(info.Eproc.Pgid) == id.GroupID &&
		time.Unix(start.Sec, int64(start.Usec)*1000).UTC().Equal(id.StartedAt), nil
}

func signalProcessGroup(group int) error {
	err := syscall.Kill(-group, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if !errors.Is(err, syscall.EPERM) {
		return err
	}
	// Darwin reports EPERM for a group containing only an unreaped zombie.
	// Confirm that no signalable member remains; a live permission failure
	// must still fail closed. SZOMB=5 is defined by Darwin sys/proc.h.
	members, inspectErr := unix.SysctlKinfoProcSlice("kern.proc.pgrp", group)
	if inspectErr != nil {
		return inspectErr
	}
	for _, member := range members {
		if member.Proc.P_stat != 5 {
			return err
		}
	}
	return nil
}

// Observe exit without reaping: the owned child PID cannot be reused until Wait.
func waitProcessExit(pid int) error {
	fd, err := unix.Kqueue()
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	change := unix.Kevent_t{Ident: uint64(pid), Filter: unix.EVFILT_PROC, Flags: unix.EV_ADD | unix.EV_ONESHOT, Fflags: unix.NOTE_EXIT}
	if _, err = unix.Kevent(fd, []unix.Kevent_t{change}, nil, nil); err != nil {
		// An already exited, unreaped child is still pinned by our exec.Cmd.
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	var events [1]unix.Kevent_t
	for {
		n, err := unix.Kevent(fd, nil, events[:], nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
	}
}

//go:build windows

package agentprovider

import (
	"errors"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"golang.org/x/sys/windows"
)

const windowsStillActive = 259

func processStartedAt(pid int) (time.Time, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return time.Time{}, err
	}
	defer windows.CloseHandle(h)
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, creation.Nanoseconds()).UTC(), nil
}

func processIdentityMatches(id agentport.ProcessIdentity) (bool, error) {
	if id.PID <= 1 || id.GroupID != id.PID {
		return false, nil
	}
	started, err := processStartedAt(id.PID)
	if err != nil {
		return false, err
	}
	return started.Truncate(time.Millisecond).Equal(id.StartedAt.UTC().Truncate(time.Millisecond)), nil
}

func signalProcessGroup(group int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(group))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err == nil && code != windowsStillActive {
		return nil
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		if getErr := windows.GetExitCodeProcess(h, &code); getErr == nil && code != windowsStillActive {
			return nil
		}
		return err
	}
	return nil
}

func waitProcessExit(pid int) error {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	_, err = windows.WaitForSingleObject(h, windows.INFINITE)
	return err
}

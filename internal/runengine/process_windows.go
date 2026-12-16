//go:build windows

package runengine

import (
	"errors"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"golang.org/x/sys/windows"
)

const windowsStillActive = 259

// osProcesses signals only a verified kernel start identity on Windows.
type osProcesses struct{}

func inspectWindowsProcess(pid int) (time.Time, bool, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, err
	}
	defer windows.CloseHandle(h)
	return processTimesFromHandle(h)
}

func processTimesFromHandle(h windows.Handle) (time.Time, bool, error) {
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return time.Time{}, false, err
	}
	if code != windowsStillActive {
		return time.Time{}, false, nil
	}
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return time.Time{}, false, err
	}
	return time.Unix(0, creation.Nanoseconds()).UTC(), true, nil
}

func (osProcesses) Inspect(expected agentport.ProcessIdentity) (bool, error) {
	if expected.PID <= 1 || expected.GroupID != expected.PID || expected.StartedAt.IsZero() {
		return false, errors.New("runengine: incomplete or unsafe recorded identity")
	}
	started, present, err := inspectWindowsProcess(expected.PID)
	if err != nil {
		return false, err
	}
	if !present || !started.Truncate(time.Millisecond).Equal(expected.StartedAt.UTC().Truncate(time.Millisecond)) {
		return false, nil
	}
	return true, nil
}

func (p osProcesses) Stop(expected agentport.ProcessIdentity) error {
	verified, err := p.Inspect(expected)
	if err != nil {
		return err
	}
	if !verified {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(expected.PID))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	started, present, err := processTimesFromHandle(h)
	if err != nil {
		return err
	}
	if !present || !started.Truncate(time.Millisecond).Equal(expected.StartedAt.UTC().Truncate(time.Millisecond)) {
		return nil
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		var code uint32
		if getErr := windows.GetExitCodeProcess(h, &code); getErr == nil && code != windowsStillActive {
			return nil
		}
		return err
	}
	event, err := windows.WaitForSingleObject(h, 5000)
	if err != nil {
		return err
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("runengine: verified orphan process not disposed")
	}
	return nil
}

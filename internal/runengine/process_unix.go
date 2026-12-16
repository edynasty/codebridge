//go:build !windows

package runengine

import (
	"errors"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

// osProcesses signals only a verified kernel start identity and isolated group.
type osProcesses struct{}

func (osProcesses) Inspect(expected agentport.ProcessIdentity) (bool, error) {
	if expected.PID <= 1 || expected.GroupID != expected.PID || expected.StartedAt.IsZero() {
		return false, errors.New("runengine: incomplete or unsafe recorded identity")
	}
	actual, present, err := inspectNative(expected.PID)
	if err != nil {
		return false, err
	}
	if !present || actual.GroupID != expected.GroupID || !actual.StartedAt.UTC().Truncate(time.Millisecond).Equal(expected.StartedAt.UTC().Truncate(time.Millisecond)) {
		// Leader absence/reuse does not prove the old group was disposed.
		// Surviving members cannot be attributed by the leader identity alone.
		if groupErr := syscall.Kill(-expected.GroupID, 0); errors.Is(groupErr, syscall.ESRCH) {
			return false, nil
		} else if groupErr != nil {
			return false, groupErr
		}
		return false, errors.New("runengine: recorded leader unverified but process group remains; manual reconciliation required")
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
	// One signal after verification; a reused identity is never hit by retries.
	if err := syscall.Kill(-expected.GroupID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(-expected.GroupID, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("runengine: verified orphan group not disposed")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

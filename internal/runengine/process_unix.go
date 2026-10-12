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
	if err != nil || !present {
		return false, err
	}
	return actual.GroupID == expected.GroupID && actual.StartedAt.UTC().Truncate(time.Millisecond).Equal(expected.StartedAt.UTC().Truncate(time.Millisecond)), nil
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

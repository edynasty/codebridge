//go:build darwin

package runengine

import (
	"os/exec"
	"testing"

	"github.com/edynasty/codebridge/internal/agentport"
)

func TestReapedDarwinProcessIsAbsentNotInspectionFailure(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	identity, present, err := inspectNative(pid)
	if err != nil || present || identity != (agentport.ProcessIdentity{}) {
		t.Fatalf("reaped process falsely retained runtime ownership: present=%v identity=%+v err=%v", present, identity, err)
	}
}

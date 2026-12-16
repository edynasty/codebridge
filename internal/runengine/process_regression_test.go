//go:build !windows

package runengine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRecoveryAbsentLeaderDoesNotReleaseSurvivingGroup(t *testing.T) {
	childFile := filepath.Join(t.TempDir(), "child")
	cmd := exec.Command("sh", "-c", fmt.Sprintf("sleep 30 &\necho $! > '%s'\nread gate\nexit 0\n", childFile))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}()
	identity, present, err := inspectNative(cmd.Process.Pid)
	if err != nil || !present {
		t.Fatalf("leader identity: %+v present=%v err=%v", identity, present, err)
	}
	if _, err := stdin.Write([]byte("exit\n")); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(childFile)
	if err != nil {
		t.Fatal(err)
	}
	var child int
	if _, err := fmt.Sscanf(string(data), "%d", &child); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(child, 0); err != nil {
		t.Fatal("fixture descendant did not survive its leader", err)
	}
	if live, err := (osProcesses{}).Inspect(identity); err == nil {
		t.Fatalf("absent leader silently released surviving group: live=%v", live)
	}
	if err := (osProcesses{}).Stop(identity); err == nil {
		t.Fatal("unattributable descendants acknowledged as disposed")
	}
	if err := syscall.Kill(child, 0); err != nil {
		t.Fatal("unverified descendant was signalled", err)
	}
}

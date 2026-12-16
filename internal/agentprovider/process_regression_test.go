//go:build !windows

package agentprovider

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

func TestFreshRunRejectsSecondNativeIdentityAndWithholdsOutput(t *testing.T) {
	for _, id := range []string{"codex", "opencode"} {
		t.Run(id, func(t *testing.T) {
			p := NewCodex(Config{})
			frames := []string{
				`{"type":"thread.started","thread_id":"owned"}`,
				`{"type":"thread.started","thread_id":"foreign"}`,
				`{"type":"item.completed","item":{"type":"agent_message","text":"foreign-secret"}}`,
			}
			if id == "opencode" {
				p = NewOpenCode(Config{})
				frames = []string{
					`{"type":"text","sessionID":"owned","part":{"type":"text","text":"owned output"}}`,
					`{"type":"text","sessionID":"foreign","part":{"type":"text","text":"foreign-secret"}}`,
					`{"type":"text","sessionID":"owned","part":{"type":"text","text":"later-secret"}}`,
				}
			}
			e := &execution{provider: p, ready: make(chan struct{}), events: make(chan agentport.Event, eventCapacity), identity: agentport.ProcessIdentity{PID: 1, GroupID: 2147483647}}
			close(e.ready)
			for _, frame := range frames {
				e.record([]byte(frame))
			}
			if e.protocolErr == nil || e.bound != "owned" || e.output != "" {
				t.Fatalf("identity change accepted: bound=%q output=%q err=%v", e.bound, e.output, e.protocolErr)
			}
			close(e.events)
			for event := range e.events {
				if strings.Contains(event.Text, "secret") {
					t.Fatalf("foreign output projected: %+v", event)
				}
			}
		})
	}
}

func TestNormalLeaderExitRetiresPipeHoldingDescendantsBeforeWait(t *testing.T) {
	childFile := filepath.Join(t.TempDir(), "child")
	exe := fixture(t, fmt.Sprintf(`sleep 60 &
echo $! > '%s'
printf '%%s\n' '{"type":"thread.started","thread_id":"owned"}'
sleep 0.1
exit 0
`, childFile))
	e, err := NewCodex(Config{Executable: exe}).Start(context.Background(), spec(t))
	if err != nil {
		t.Fatal(err)
	}
	defer e.Cancel()
	out, err := waitBounded(t, e)
	if err != nil || out.Status != "completed" {
		t.Fatalf("normal exit was not completed after descendant cleanup: %+v %v", out, err)
	}
	b, err := os.ReadFile(childFile)
	if err != nil {
		t.Fatal(err)
	}
	var child int
	if _, err := fmt.Sscanf(string(b), "%d", &child); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(child, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatal("descendant still exists after normal leader exit")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCancelRejectsMismatchedOwnedIdentityBeforeSignal(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	started, err := processStartedAt(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	e := &execution{done: make(chan struct{}), identity: agentport.ProcessIdentity{PID: cmd.Process.Pid, GroupID: cmd.Process.Pid, StartedAt: started.Add(time.Second)}}
	result := make(chan error, 1)
	go func() { result <- e.Cancel() }()
	// Release the old unchecked implementation's wait without a fake finish
	// goroutine, so the baseline fails an assertion rather than hanging.
	time.AfterFunc(100*time.Millisecond, func() { close(e.done) })
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("mismatched identity was signalled without refusal")
		}
		if err := syscall.Kill(cmd.Process.Pid, 0); err != nil {
			t.Fatal("identity mismatch signalled unrelated live process", err)
		}
	case <-time.After(time.Second):
		t.Fatal("identity refusal blocked")
	}
}

func TestConcurrentCancellationReapsOwnedGroupOnce(t *testing.T) {
	exe := fixture(t, "printf '%s\\n' '{\"type\":\"thread.started\",\"thread_id\":\"owned\"}'\nsleep 30\n")
	e, err := NewCodex(Config{Executable: exe}).Start(context.Background(), spec(t))
	if err != nil {
		t.Fatal(err)
	}
	for event := range e.Events() {
		if event.Session != nil {
			break
		}
	}
	var calls sync.WaitGroup
	results := make(chan error, 16)
	for range cap(results) {
		calls.Add(1)
		go func() {
			defer calls.Done()
			results <- e.Cancel()
		}()
	}
	joined := make(chan struct{})
	go func() { calls.Wait(); close(joined) }()
	select {
	case <-joined:
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent cancellation blocked")
	}
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	out, err := waitBounded(t, e)
	if err != nil || out.Status != "cancelled" {
		t.Fatalf("concurrent cancellation: %+v %v", out, err)
	}
}

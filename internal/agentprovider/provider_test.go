//go:build !windows

package agentprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

func fixture(t *testing.T, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "harness")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}
func spec(t *testing.T) agentport.StartSpec {
	return agentport.StartSpec{Root: t.TempDir(), Task: "task", Autonomy: "host-full"}
}
func waitBounded(t *testing.T, e agentport.Execution) (agentport.Outcome, error) {
	t.Helper()
	type result struct {
		o   agentport.Outcome
		err error
	}
	ch := make(chan result, 1)
	go func() { o, err := e.Wait(); ch <- result{o, err} }()
	select {
	case r := <-ch:
		return r.o, r.err
	case <-time.After(5 * time.Second):
		t.Fatal("Wait blocked")
		return agentport.Outcome{}, nil
	}
}
func TestStreamingBackpressurePreservesEarlyBindingAndOutput(t *testing.T) {
	exe := fixture(t, `printf '%s\n' '{"type":"thread.started","thread_id":"actual-native"}'
 i=0; while [ "$i" -lt 1200 ]; do printf '%s\n' '{"type":"item.completed","item":{"type":"reasoning","text":"hidden-secret"}}'; i=$((i+1)); done
 printf '%s\n' '{"type":"item.completed","item":{"type":"agent_message","text":"visible answer"}}'
 sleep 0.1
 `)
	e, err := NewCodex(Config{Executable: exe}).Start(context.Background(), spec(t))
	if err != nil {
		t.Fatal(err)
	}
	// Intentionally do not consume Events until Wait completes.
	out, err := waitBounded(t, e)
	if err != nil || out.Status != "completed" || out.Output != "visible answer" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	bound := false
	for ev := range e.Events() {
		if ev.Session != nil {
			bound = ev.Session.NativeID == "actual-native"
		}
		if strings.Contains(ev.Text, "hidden-secret") {
			t.Fatal("reasoning projected")
		}
		b, _ := json.Marshal(ev)
		if strings.Contains(string(b), "hidden-secret") {
			t.Fatal("raw escaped JSON")
		}
	}
	if !bound {
		t.Fatal("native binding lost on backpressure")
	}
}
func TestOMPRPCBindingsPrecedePromptAndProviderErrorsFail(t *testing.T) {
	for _, status := range []string{"completed", "error"} {
		t.Run(status, func(t *testing.T) {
			exe := fixture(t, fmt.Sprintf(`read request
 case "$request" in *get_state*) ;; *) exit 41;; esac
 printf '%%s\n' '{"type":"response","id":"binding","command":"get_state","success":true,"data":{"sessionId":"native-rpc","sessionFile":"/native/session.jsonl"}}'
 read request
 case "$request" in *'"type":"prompt"'*) ;; *) exit 42;; esac
 printf '%%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hidden-secret"},{"type":"text","text":"RPC answer"}]}}'
 printf '%%s\n' '{"type":"prompt_result","id":"prompt","status":"%s","sessionSettled":false,"error":{"message":"provider failure"}}'
 printf '%%s\n' '{"type":"session_settled"}'
 while read request; do :; done
 `, status))
			e, err := NewOMP(Config{Executable: exe}).Start(context.Background(), spec(t))
			if err != nil {
				t.Fatal(err)
			}
			out, err := waitBounded(t, e)
			want := "completed"
			if status == "error" {
				want = "failed"
			}
			if out.Status != want {
				t.Fatalf("%+v %v", out, err)
			}
			if out.Output != "RPC answer" {
				t.Fatalf("output=%q", out.Output)
			}
			bound := false
			for ev := range e.Events() {
				if ev.Session != nil {
					bound = ev.Session.NativeID == "native-rpc" && ev.Session.Locator == "/native/session.jsonl"
				}
				if strings.Contains(ev.Text, "hidden-secret") {
					t.Fatal("hidden thinking leaked")
				}
			}
			if !bound {
				t.Fatal("missing actual RPC binding")
			}
		})
	}
}
func TestCancellationKillsDescendantsAndWaits(t *testing.T) {
	childFile := filepath.Join(t.TempDir(), "child")
	exe := fixture(t, fmt.Sprintf(`sleep 60 &
 echo $! > '%s'
 printf '%%s\n' '{"type":"thread.started","thread_id":"cancel-native"}'
 wait
 `, childFile))
	e, err := NewCodex(Config{Executable: exe}).Start(context.Background(), spec(t))
	if err != nil {
		t.Fatal(err)
	}
	for ev := range e.Events() {
		if ev.Session != nil {
			break
		}
	}
	identity := e.Process()
	actual, err := processStartedAt(identity.PID)
	if err != nil {
		t.Fatal(err)
	}
	if !actual.Equal(identity.StartedAt) || identity.GroupID != identity.PID {
		t.Fatalf("untruthful identity %+v actual %v", identity, actual)
	}
	if err = e.Cancel(); err != nil {
		t.Fatal(err)
	}
	if err = e.Cancel(); err != nil {
		t.Fatal("repeat cancel", err)
	}
	out, _ := waitBounded(t, e)
	if out.Status != "cancelled" {
		t.Fatalf("%+v", out)
	}
	b, err := os.ReadFile(childFile)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err = fmt.Sscanf(string(b), "%d", &pid); err != nil {
		t.Fatal(err)
	}
	// A killed descendant may briefly be a zombie; it cannot still be running.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for {
		err = syscall.Kill(pid, 0)
		if err == syscall.ESRCH {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("descendant still exists after cancellation")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
func TestDeadlineAndMissingNativeBindingAreNotSuccess(t *testing.T) {
	exe := fixture(t, "sleep 60\n")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	e, err := NewCodex(Config{Executable: exe}).Start(ctx, spec(t))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := waitBounded(t, e)
	if out.Status != "timeout" {
		t.Fatalf("%+v", out)
	}
	exe = fixture(t, "sleep 0.1\nprintf '%s\\n' '{\"type\":\"turn.completed\"}'\n")
	e, err = NewCodex(Config{Executable: exe}).Start(context.Background(), spec(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err = waitBounded(t, e)
	if out.Status != "failed" || out.ErrorCategory != "missing_native_binding" || err == nil {
		t.Fatalf("%+v %v", out, err)
	}
}
func TestOpenCodeBindsNativeIDAndResumesWithoutFork(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "argv")
	exe := fixture(t, fmt.Sprintf(`printf '%%s\n' "$@" > '%s'
 printf '%%s\n' '{"type":"text","sessionID":"existing-session","part":{"type":"text","text":"continued"}}'
 sleep 0.1
 `, argsFile))
	s := spec(t)
	s.Session = &agentport.SessionRef{NativeID: "existing-session"}
	e, err := NewOpenCode(Config{Executable: exe}).Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	out, err := waitBounded(t, e)
	if err != nil || out.Status != "completed" {
		t.Fatalf("%+v %v", out, err)
	}
	b, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "--session\nexisting-session\n") || strings.Contains(string(b), "--fork") {
		t.Fatalf("resume argv %s", b)
	}
	found := false
	for ev := range e.Events() {
		if ev.Session != nil {
			found = ev.Session.NativeID == s.Session.NativeID
		}
	}
	if !found {
		t.Fatal("binding missing")
	}
}
func TestRejectsPermissionWideningBeforeSpawn(t *testing.T) {
	for _, p := range []*Provider{NewOMP(Config{}), NewCodex(Config{}), NewOpenCode(Config{})} {
		s := spec(t)
		s.Role = "unsafe-profile"
		if _, err := p.Start(context.Background(), s); err == nil {
			t.Fatal("profile accepted")
		}
		s.Role = ""
		s.Tools = []string{"browser"}
		if _, err := p.Start(context.Background(), s); err == nil {
			t.Fatal("unenforced tool attenuation accepted")
		}
	}
	for _, p := range []*Provider{NewOMP(Config{}), NewOpenCode(Config{})} {
		s := spec(t)
		s.Autonomy = "read-only"
		if _, err := p.Start(context.Background(), s); err == nil {
			t.Fatal("host execution mislabeled read-only")
		}
	}
}
func TestSubprocessCannotRecoverDaemonTokensViaOverride(t *testing.T) {
	exe := fixture(t, `if [ -n "$CODEBRIDGE_TUNNEL_TOKEN" ] || [ -n "$CUSTOM_TUNNEL_SECRET" ]; then exit 91; fi
 if [ "$1" = "--version" ]; then exit 0; fi
 printf '%s\n' '{"type":"thread.started","thread_id":"safe"}'
 sleep 0.1
 `)
	t.Setenv("CODEBRIDGE_TUNNEL_TOKEN", "inherited-secret")
	t.Setenv("CUSTOM_TUNNEL_SECRET", "inherited-custom-secret")
	p := NewCodex(Config{Executable: exe, Environment: []string{"CODEBRIDGE_TUNNEL_TOKEN=operator-override", "CUSTOM_TUNNEL_SECRET=operator-override"}, DeniedEnvironment: []string{"CUSTOM_TUNNEL_SECRET"}})
	if health := p.Health(context.Background()); health.Status != "healthy" {
		t.Fatalf("health subprocess inherited daemon authority: %+v", health)
	}
	s := spec(t)
	s.Environment = []string{"CODEBRIDGE_TUNNEL_TOKEN=override", "CUSTOM_TUNNEL_SECRET=override"}
	e, err := p.Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	out, err := waitBounded(t, e)
	if err != nil || out.Status != "completed" {
		t.Fatalf("%+v %v", out, err)
	}
}
func TestResumeCannotSilentlyCreateDifferentConversation(t *testing.T) {
	exe := fixture(t, "printf '%s\\n' '{\"type\":\"thread.started\",\"thread_id\":\"wrong-thread\"}'\nsleep 1\n")
	s := spec(t)
	s.Session = &agentport.SessionRef{NativeID: "expected-thread"}
	e, err := NewCodex(Config{Executable: exe}).Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := waitBounded(t, e)
	if out.Status != "failed" {
		t.Fatalf("false continuation succeeded: %+v", out)
	}
	for ev := range e.Events() {
		if ev.Session != nil {
			t.Fatal("wrong conversation was bound")
		}
	}
}
func TestOversizeNativeRecordFailsInsteadOfDroppingIntoSuccess(t *testing.T) {
	exe := fixture(t, `printf '%s\n' '{"type":"thread.started","thread_id":"bounded-native"}'
 printf '{"type":"item.completed","item":{"type":"agent_message","text":"'
 dd if=/dev/zero bs=1048576 count=2 2>/dev/null | tr '\000' x
 printf '"}}\n'
 sleep 0.1
 `)
	e, err := NewCodex(Config{Executable: exe}).Start(context.Background(), spec(t))
	if err != nil {
		t.Fatal(err)
	}
	out, err := waitBounded(t, e)
	if out.Status != "failed" || out.ErrorCategory != "provider_protocol" || err == nil {
		t.Fatalf("%+v %v", out, err)
	}
}

package agentprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

const eventCapacity = 256
const maxRecord = 1024 * 1024
const maxOutput = 256 * 1024

type execution struct {
	provider       *Provider
	ctx            context.Context
	cmd            *exec.Cmd
	stdin          io.WriteCloser
	stdout         *recordWriter
	stderr         *recordWriter
	identity       agentport.ProcessIdentity
	events         chan agentport.Event
	done           chan struct{}
	ready          chan struct{}
	cleanup        func()
	mu             sync.Mutex
	bound          string
	expectedNative string
	rejectBinding  bool
	output         string
	outcome        agentport.Outcome
	waitErr        error
	cancelled      bool
	protocolErr    error
	reaped         bool
	groupSignalled bool
	promptSent     bool
	promptFinished bool
	task           string
}

func launch(ctx context.Context, p *Provider, cmd *exec.Cmd, s agentport.StartSpec, cleanup func()) (*execution, error) {
	e := &execution{provider: p, ctx: ctx, cmd: cmd, events: make(chan agentport.Event, eventCapacity), done: make(chan struct{}), ready: make(chan struct{}), task: s.Task, cleanup: cleanup}
	if s.Session != nil {
		e.expectedNative = s.Session.NativeID
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	e.stdout = &recordWriter{onLine: e.record, onOversize: func() { e.mu.Lock(); e.protocolErr = errors.New("provider record exceeded local limit"); e.mu.Unlock() }}
	e.stderr = &recordWriter{onLine: func(b []byte) { raw, _ := json.Marshal(string(b)); e.emit(agentport.Event{Raw: raw}) }}
	cmd.Stdout = e.stdout
	cmd.Stderr = e.stderr
	if p.id == "omp" {
		var err error
		e.stdin, err = cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	started, err := processStartedAt(cmd.Process.Pid)
	if err != nil {
		// Start owns an unreaped child, so this PID cannot be reused. Check
		// its isolated group even when reading its start timestamp failed.
		if group, groupErr := syscall.Getpgid(cmd.Process.Pid); groupErr == nil && group == cmd.Process.Pid {
			_ = syscall.Kill(-group, syscall.SIGKILL)
		} else {
			_ = cmd.Process.Kill()
		}
		close(e.ready)
		_ = cmd.Wait()
		return nil, fmt.Errorf("read OS process identity: %w", err)
	}
	e.identity = agentport.ProcessIdentity{PID: cmd.Process.Pid, GroupID: cmd.Process.Pid, StartedAt: started.UTC()}
	close(e.ready)
	go e.finish()
	go func() {
		select {
		case <-ctx.Done():
			_ = e.Cancel()
		case <-e.done:
		}
	}()
	if p.id == "omp" {
		if err := e.rpc(map[string]any{"id": "binding", "type": "get_state"}); err != nil {
			_ = e.Cancel()
			return nil, err
		}
	}
	return e, nil
}
func (e *execution) Events() <-chan agentport.Event     { return e.events }
func (e *execution) Process() agentport.ProcessIdentity { return e.identity }
func (e *execution) Wait() (agentport.Outcome, error)   { <-e.done; return e.outcome, e.waitErr }
func (e *execution) Cancel() error {
	e.mu.Lock()
	select {
	case <-e.done:
		e.mu.Unlock()
		return nil
	default:
	}
	e.cancelled = true
	err := e.signalOwnedGroup()
	e.mu.Unlock()
	if err != nil {
		return err
	}
	<-e.done
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
func (e *execution) finish() {
	// Do not reap before retiring descendants: Wait can wait on inherited
	// pipes, and reaping would let the group leader PID be reused.
	exitErr := waitProcessExit(e.identity.PID)
	e.mu.Lock()
	stopErr := e.signalOwnedGroup()
	e.reaped = true // Fence all later signal attempts before cmd.Wait reaps.
	e.mu.Unlock()
	err := e.cmd.Wait()
	e.stdout.flush()
	e.stderr.flush()
	if exitErr != nil || stopErr != nil {
		err = errors.Join(err, exitErr, stopErr)
	}
	if e.cleanup != nil {
		e.cleanup()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	status, category := "completed", ""
	if exitErr != nil || stopErr != nil {
		status, category = "failed", "process_cleanup"
	} else if e.ctx.Err() == context.DeadlineExceeded {
		status, category = "timeout", "deadline"
	} else if e.cancelled || e.ctx.Err() != nil {
		status, category = "cancelled", "cancelled"
	} else if err != nil {
		status, category = "failed", "process_exit"
	} else if e.protocolErr != nil {
		status, category = "failed", "provider_protocol"
		err = e.protocolErr
	} else if e.bound == "" {
		status, category = "failed", "missing_native_binding"
		err = errors.New("provider exited without native session binding")
	} else if e.provider.id == "omp" && !e.promptFinished {
		status, category = "failed", "provider_protocol"
		err = errors.New("OMP exited without prompt result")
	}
	e.outcome = agentport.Outcome{Status: status, Output: e.output, ErrorCategory: category}
	// Native subprocess errors remain local. Runtime uses the stable category.
	if status == "failed" {
		e.waitErr = err
	}
	close(e.events)
	close(e.done)
}

// Caller holds mu. The exec.Cmd child stays unreaped until this signal is
// finished, preventing PID/group-number reuse between inspection and Kill.
func (e *execution) signalOwnedGroup() error {
	if e.reaped || e.groupSignalled {
		return nil
	}
	id := e.identity
	if id.PID <= 1 || id.GroupID != id.PID || id.StartedAt.IsZero() {
		return errors.New("provider: unsafe process identity")
	}
	verified, err := processIdentityMatches(id)
	if err != nil {
		return err
	}
	if !verified {
		return errors.New("provider: process identity mismatch")
	}
	if err := signalProcessGroup(id.GroupID); err != nil {
		return err
	}
	e.groupSignalled = true
	return nil
}
func (e *execution) emit(v agentport.Event) {
	// Reserve a slot for the first native binding even if ordinary output floods.
	if v.Session == nil && len(e.events) >= eventCapacity-1 {
		return
	}
	select {
	case e.events <- v:
	default:
	}
}
func (e *execution) rpc(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = e.stdin.Write(b)
	return err
}
func (e *execution) record(b []byte) {
	<-e.ready
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rejectBinding {
		return
	}
	var frame struct {
		Type           string          `json:"type"`
		ID             string          `json:"id"`
		Command        string          `json:"command"`
		Success        bool            `json:"success"`
		Error          json.RawMessage `json:"error"`
		Status         string          `json:"status"`
		ThreadID       string          `json:"thread_id"`
		SessionID      string          `json:"sessionID"`
		SessionSettled bool            `json:"sessionSettled"`
		Data           struct {
			SessionID   string `json:"sessionId"`
			SessionFile string `json:"sessionFile"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &frame) != nil {
		raw, _ := json.Marshal(string(b))
		e.emit(agentport.Event{Raw: raw})
		return
	}
	native, locator := "", ""
	switch e.provider.id {
	case "codex":
		if frame.Type == "thread.started" {
			native = frame.ThreadID
		}
		if frame.Type == "turn.failed" || frame.Type == "error" {
			e.protocolErr = errors.New("Codex reported failed turn")
		}
	case "opencode":
		native = frame.SessionID
		if frame.Type == "error" {
			e.protocolErr = errors.New("OpenCode reported error")
		}
	case "omp":
		if frame.Type == "response" && frame.ID == "binding" {
			if !frame.Success || frame.Data.SessionID == "" {
				e.protocolErr = errors.New("OMP get_state did not bind session")
				_ = e.stdin.Close()
			} else {
				native = frame.Data.SessionID
				locator = frame.Data.SessionFile
			}
		}
		if frame.Type == "response" && frame.ID == "prompt" && !frame.Success {
			e.protocolErr = errors.New("OMP rejected prompt")
			_ = e.stdin.Close()
		}
		if frame.Type == "prompt_result" && frame.ID == "prompt" {
			e.promptFinished = true
			if frame.Status != "completed" {
				e.protocolErr = fmt.Errorf("OMP prompt status %s", frame.Status)
				_ = e.stdin.Close()
			} else if frame.SessionSettled {
				_ = e.stdin.Close()
			}
		}
		if frame.Type == "session_settled" && e.promptFinished {
			_ = e.stdin.Close()
		}
	}
	if native != "" && ((e.expectedNative != "" && native != e.expectedNative) || (e.bound != "" && native != e.bound)) {
		e.protocolErr = errors.New("provider changed native session identity")
		e.rejectBinding = true
		e.output = ""
		_ = e.signalOwnedGroup()
		return
	}
	if native != "" && e.bound == "" {
		e.bound = native
		e.emit(agentport.Event{Kind: "runtime", Session: &agentport.SessionRef{NativeID: native, Locator: locator}, Raw: append(json.RawMessage(nil), b...)})
	}
	if e.provider.id == "omp" && e.bound != "" && !e.promptSent {
		e.promptSent = true
		if err := e.rpc(map[string]any{"id": "prompt", "type": "prompt", "message": e.task}); err != nil {
			e.protocolErr = err
			_ = e.stdin.Close()
		}
	}
	live, err := e.provider.history.NormalizeLive(b)
	if err != nil {
		e.emit(agentport.Event{Raw: append(json.RawMessage(nil), b...)})
		return
	}
	e.emit(agentport.Event{Raw: live.Record.Payload})
	for _, entry := range live.Entries {
		if v, ok := projection(entry); ok {
			e.emit(v)
			if v.Kind == "message" && entry.Role == "assistant" {
				if len(v.Text) > maxOutput {
					e.output = v.Text[:maxOutput]
				} else {
					e.output = v.Text
				}
			}
			if v.Kind == "error" {
				e.protocolErr = errors.New("provider reported error")
			}
		}
	}
}

// recordWriter bounds every record independently and continues draining stdout
// even when the event consumer is stopped. Oversize records fail the protocol,
// rather than parsing a misleading truncated JSON document.
type recordWriter struct {
	pending    []byte
	dropping   bool
	onLine     func([]byte)
	onOversize func()
}

func (w *recordWriter) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		end := len(b)
		if i >= 0 {
			end = i
		}
		part := b[:end]
		if !w.dropping {
			if len(w.pending)+len(part) > maxRecord {
				w.pending = nil
				w.dropping = true
				if w.onOversize != nil {
					w.onOversize()
				}
			} else {
				w.pending = append(w.pending, part...)
			}
		}
		if i < 0 {
			break
		}
		if !w.dropping {
			w.onLine(w.pending)
		}
		w.pending = nil
		w.dropping = false
		b = b[i+1:]
	}
	return n, nil
}
func (w *recordWriter) flush() {
	if !w.dropping && len(w.pending) > 0 {
		w.onLine(w.pending)
	}
	w.pending = nil
}

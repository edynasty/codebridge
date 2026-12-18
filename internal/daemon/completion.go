package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

type runtimeCompletionStore interface {
	RuntimeCompletions(context.Context, runtime.CompletionEventsArgs, func(string) string) (runtime.CompletionEventsDetail, error)
}

func (a *runtimeStoreAdapter) RuntimeCompletions(ctx context.Context, in runtime.CompletionEventsArgs, redact func(string) string) (runtime.CompletionEventsDetail, error) {
	return a.store.CompletionEvents(ctx, in, redact)
}

// completionArgs refuses null, unknown and mistyped fields rather than turning
// malformed replay into a successful bootstrap that discards missed events.
func completionArgs(raw json.RawMessage) (runtime.CompletionEventsArgs, *hostipc.Error) {
	var in runtime.CompletionEventsArgs
	bad := func() (runtime.CompletionEventsArgs, *hostipc.Error) {
		return runtime.CompletionEventsArgs{}, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_completion_args_invalid", "completion arguments must be a store identity, integer cursor and bounded limit")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return in, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return bad()
	}
	for key, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return bad()
		}
		switch key {
		case "store_id":
			if json.Unmarshal(value, &in.StoreID) != nil || in.StoreID == "" {
				return bad()
			}
		case "after_pos":
			if json.Unmarshal(value, &in.AfterPos) != nil {
				return bad()
			}
		case "limit":
			if json.Unmarshal(value, &in.Limit) != nil {
				return bad()
			}
		default:
			return bad()
		}
	}
	return in, nil
}

type completionNotifyParams struct {
	Kind           string    `json:"kind"`
	NotificationID string    `json:"notification_id"`
	RunID          string    `json:"run_id"`
	SessionID      string    `json:"session_id"`
	ProjectID      string    `json:"project_id"`
	Status         string    `json:"status"`
	JournalPos     int64     `json:"journal_pos"`
	At             time.Time `json:"at"`
	Title          string    `json:"title"`
	Body           string    `json:"body"`
	Urgency        string    `json:"urgency"`
}

const (
	completionPollInterval        = 500 * time.Millisecond
	completionMaxTransientErrors  = 20
	completionMaxTransientBackoff = 3 * time.Second
)

var completionTransientBackoffStep = 500 * time.Millisecond

func isTransientCompletionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, runtime.ErrCompletionBusy) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database is busy") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database table is locked")
}

// startCompletionTail captures a baseline before the IPC listener accepts peers.
// Hints are best effort; each App owns durable replay via completion_events.
func (d *Daemon) startCompletionTail(parent context.Context) error {
	reader, wired := d.cfg.Store.(runtimeCompletionStore)
	if !wired || d.cfg.NativeFilesOnly {
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	readCtx, readCancel := context.WithTimeout(ctx, 5*time.Second)
	baseline, err := reader.RuntimeCompletions(readCtx, runtime.CompletionEventsArgs{}, d.redactor.redact)
	readCancel()
	if err != nil {
		cancel()
		return errors.New("daemon: completion journal baseline unavailable")
	}
	d.completionCancel = cancel
	d.completionDone = make(chan struct{})
	go func() {
		defer close(d.completionDone)
		ticker := time.NewTicker(completionPollInterval)
		defer ticker.Stop()
		pos := baseline.NextPos
		consecutiveTransient := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			readCtx, readCancel := context.WithTimeout(ctx, 5*time.Second)
			page, err := reader.RuntimeCompletions(readCtx, runtime.CompletionEventsArgs{StoreID: baseline.StoreID, AfterPos: &pos}, d.redactor.redact)
			readCancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				if isTransientCompletionError(err) && consecutiveTransient < completionMaxTransientErrors {
					consecutiveTransient++
					if d.log != nil {
						d.log.Warn("completion journal tail transient error; retrying", "attempt", consecutiveTransient)
					}
					backoffDur := min(time.Duration(consecutiveTransient)*completionTransientBackoffStep, completionMaxTransientBackoff)
					backoff := time.NewTimer(backoffDur)
					select {
					case <-ctx.Done():
						backoff.Stop()
						return
					case <-backoff.C:
					}
					continue
				}
				// Do not silently advance, rebaseline, or keep serving a stale
				// tail. Run observes this safe fatal error and shuts down.
				d.reportErr(errors.New("daemon: completion journal tail unavailable"))
				return
			}
			consecutiveTransient = 0
			for _, ev := range page.Events {
				if ctx.Err() != nil {
					return
				}
				if err := d.hostSrv.Broadcast(hostipc.MethodNotifyPost, completionNotifyParams{
					Kind: "run", NotificationID: ev.NotificationID, RunID: ev.RunID,
					SessionID: ev.SessionID, ProjectID: ev.ProjectID, Status: ev.Status,
					JournalPos: ev.Pos, At: ev.At, Title: "Run finished",
					Body: "Open CodeBridge to view the completion.", Urgency: "passive",
				}); err != nil {
					d.log.Warn("completion wake hint unavailable")
				}
				d.dispatchRunCompletionMessage(ctx, ev)
			}
			pos = page.NextPos
		}
	}()
	return nil
}

func (d *Daemon) dispatchRunCompletionMessage(parent context.Context, ev runtime.CompletionEvent) {
	if d.mcpEvents == nil || !d.mcpEvents.hasOutboundTargets(parent) {
		return
	}
	go func(event runtime.CompletionEvent) {
		dispatchCtx, cancel := context.WithTimeout(parent, 15*time.Second)
		defer cancel()
		status := strings.TrimSpace(event.Status)
		if status == "" {
			status = "completed"
		}
		summary := fmt.Sprintf("Run %s finished with status: %s", event.RunID, status)
		if strings.TrimSpace(event.ProjectID) != "" {
			summary = fmt.Sprintf("Run %s (%s) finished with status: %s", event.RunID, event.ProjectID, status)
		}
		meta := map[string]any{
			"kind":            "run_completion",
			"notification_id": event.NotificationID,
			"run_id":          event.RunID,
			"session_id":      event.SessionID,
			"project_id":      event.ProjectID,
			"status":          status,
			"journal_pos":     event.Pos,
			"at":              event.At.UTC().Format(time.RFC3339),
		}
		if _, err := d.mcpEvents.dispatchDotMessage(dispatchCtx, dotSendInput{
			Text:           summary,
			Channel:        "runs",
			TaskID:         event.RunID,
			Sender:         "codebridge_run",
			Status:         status,
			Metadata:       meta,
			IdempotencyKey: "run_completion:" + event.NotificationID,
			NotifyMac:      false,
		}, "codebridge_run"); err != nil && d.log != nil {
			d.log.Warn("run completion webhook bridge failed", "run_id", event.RunID, "error", err.Error())
		}
	}(ev)
}

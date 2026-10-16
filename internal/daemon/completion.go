package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

const completionPollInterval = 250 * time.Millisecond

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
				// Do not silently advance, rebaseline, or keep serving a stale
				// tail. Run observes this safe fatal error and shuts down.
				d.reportErr(errors.New("daemon: completion journal tail unavailable"))
				return
			}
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
			}
			pos = page.NextPos
		}
	}()
	return nil
}

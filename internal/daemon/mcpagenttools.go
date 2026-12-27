package daemon

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type agentOutput struct {
	Run      *AgentRunRecord      `json:"run,omitempty"`
	Output   string               `json:"output,omitempty"`
	Error    *computerErrorOutput `json:"error,omitempty"`
	Approval *approvalHintOutput  `json:"approval,omitempty"`
}
type agentIDInput struct {
	RunID string `json:"run_id"`
}
type runsListInput struct {
	SessionID string `json:"session_id"`
	ProjectID string `json:"project_id"`
	Limit     int    `json:"limit,omitempty"`
}
type runsListOutput struct {
	Runs  []AgentRunRecord     `json:"runs"`
	Error *computerErrorOutput `json:"error,omitempty"`
}
type runtimeWaitInput struct {
	SessionID      string `json:"session_id"`
	ProjectID      string `json:"project_id"`
	Token          string `json:"token"`
	Cursor         int64  `json:"cursor"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}
type runtimeWaitEvent struct {
	Pos   int64     `json:"pos"`
	Seq   int64     `json:"seq"`
	RunID string    `json:"run_id,omitempty"`
	Kind  string    `json:"kind"`
	At    time.Time `json:"at"`
}
type runtimeWaitOutput struct {
	Cursor int64                `json:"cursor"`
	Events []runtimeWaitEvent   `json:"events"`
	Error  *computerErrorOutput `json:"error,omitempty"`
}

func agentError(err error) *computerErrorOutput {
	// Backend errors may contain local locators or provider records; do not echo.
	parts := strings.SplitN(err.Error(), ": ", 2)
	if len(parts) == 2 {
		switch parts[0] {
		case "permission_denied", "unsupported", "unavailable", "invalid_state", "conflict":
			if !strings.ContainsAny(parts[1], "/\\\n\r") && len(parts[1]) <= 96 {
				return &computerErrorOutput{Category: parts[0], Reason: parts[1]}
			}
		}
	}
	return &computerErrorOutput{Category: "unavailable", Reason: "runtime_operation_failed"}
}
func agentRefusal(err error) (*mcp.CallToolResult, agentOutput, error) {
	out := agentOutput{Error: agentError(err)}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: out.Error.Category + ": " + out.Error.Reason}}}, out, nil
}
func (d *Daemon) agentRead(class CallerClass, id string) (AgentRunRecord, error) {
	return d.agentReadCtx(context.Background(), class, id)
}

func (d *Daemon) agentReadCtx(ctx context.Context, class CallerClass, id string) (AgentRunRecord, error) {
	if d.cfg.Agents == nil {
		return AgentRunRecord{}, errors.New("unavailable: agent_runtime_unwired")
	}
	run, err := d.cfg.Agents.Get(id)
	if err != nil {
		return AgentRunRecord{}, errors.New("permission_denied: run_not_owned")
	}
	if nativeFileClass(class) {
		session, ownershipErr := d.ownedPrincipalSessionCtx(ctx, class, run.SessionID, false)
		if ownershipErr != nil || session.ProjectID != run.ProjectID {
			return AgentRunRecord{}, errors.New("permission_denied: run_not_owned")
		}
	} else if err = d.ownedAgentSessionCtx(ctx, class, run.SessionID, run.ProjectID); err != nil {
		return AgentRunRecord{}, err
	}
	return run, nil
}
func (d *Daemon) runtimeWatchMeta(run AgentRunRecord) mcp.Meta {
	// Replay from this Run's first observed event. Later artifacts can advance
	// LastSeq beyond the terminal event; sampling the latest event would then
	// permanently hide completion from a newly mounted client.
	cursor := int64(0)
	if run.LastSeq > 0 {
		events, err := d.cfg.Store.EventsForStream("run:"+run.ID, 0, 1)
		if err != nil || len(events) != 1 || events[0].Pos < 1 {
			return nil
		}
		cursor = events[0].Pos - 1
	}
	token, err := d.runtimeWatch.mint(run.SessionID)
	if err != nil {
		return nil
	}
	return mcp.Meta{"codebridge/runtime_watch": map[string]any{
		"session_id": run.SessionID, "project_id": run.ProjectID, "run_id": run.ID,
		"cursor": cursor, "token": token, "expires_in_seconds": 3600,
	}}
}
func (d *Daemon) registerAgentTools(s *mcp.Server, class CallerClass) {
	if d.cfg.Agents == nil || d.agentPolicyStore() == nil {
		return
	}
	mcp.AddTool(s, &mcp.Tool{Name: "agent_start", Meta: d.approvalEntryMeta(class), Description: "Start durable agent work on a registered Project and owned Session. Requires exact provider/autonomy Policy approval, or an active Trusted Unattended policy whose Project, provider, model, autonomy, timeout and concurrency ceilings admit the request. A continuation creates a NEW Run on the prior ProviderSession. Request disconnects do not cancel work.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in AgentStartSpec) (*mcp.CallToolResult, agentOutput, error) {
		admit := func(requestMissing bool) (*AgentRunRecord, *ApprovalRequest, error) {
			if err := d.prepareAgentStartCtx(ctx, class, &in); err != nil {
				return nil, nil, err
			}
			prior, err := d.cfg.Agents.Lookup(in)
			if err != nil {
				return nil, nil, err
			}
			if prior != nil {
				return prior, nil, nil
			}
			if in.ContinuesRunID != "" {
				if _, err := d.agentReadCtx(ctx, class, in.ContinuesRunID); err != nil {
					return nil, nil, err
				}
			}
			approval, err := d.authorizeAgentModeCtx(ctx, class, in, "agent.start", "", requestMissing)
			if err != nil || approval != nil {
				return nil, approval, err
			}
			run, err := d.cfg.Agents.Start(ctx, in)
			return &run, nil, err
		}

		d.agentAdmission.Lock()
		run, approval, err := admit(true)
		d.agentAdmission.Unlock()
		if err != nil {
			return agentRefusal(err)
		}
		if approval != nil {
			if class == CallerRemoteAI {
				return approvalRequiredResultForContext(ctx, agentOutput{Error: approvalRequiredErrorOutput(), Approval: approvalHintForContext(ctx, *approval)}, *approval)
			}
			if class != CallerLocalMCP {
				return agentRefusal(errors.New("permission_denied: approval_channel_unavailable"))
			}
			if _, err := d.approvals.waitForDecision(ctx, *approval); err != nil {
				return agentRefusal(err)
			}
			d.agentAdmission.Lock()
			run, approval, err = admit(false)
			d.agentAdmission.Unlock()
			if err != nil {
				return agentRefusal(err)
			}
			if approval != nil {
				return agentRefusal(errors.New("permission_denied: approval_grant_unavailable"))
			}
		}
		if run == nil {
			return agentRefusal(errors.New("unavailable: agent_runtime_failed"))
		}
		return &mcp.CallToolResult{Meta: d.runtimeWatchMeta(*run)}, agentOutput{Run: run}, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "agent_status", Description: "Explicitly inspect an owned Run. No provider raw records or local paths are returned; do not poll this tool.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in agentIDInput) (*mcp.CallToolResult, agentOutput, error) {
		run, err := d.agentReadCtx(ctx, class, in.RunID)
		if err != nil {
			return agentRefusal(err)
		}
		return &mcp.CallToolResult{Meta: d.runtimeWatchMeta(run)}, agentOutput{Run: &run}, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "agent_result", Description: "Read the bounded final output of an owned terminal Run. No raw records or hidden reasoning.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in agentIDInput) (*mcp.CallToolResult, agentOutput, error) {
		run, err := d.agentReadCtx(ctx, class, in.RunID)
		if err != nil {
			return agentRefusal(err)
		}
		if !run.Terminal {
			return agentRefusal(errors.New("invalid_state: run_not_terminal"))
		}
		output := boundApprovalText(d.redactor.redact(run.Output), 256*1024)
		return nil, agentOutput{Run: &run, Output: output}, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "agent_cancel", Description: "Cancel an owned Run without a new approval, including after trust revocation. Idempotent; returns only after the process is stopped and terminal state is durable.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in agentIDInput) (*mcp.CallToolResult, agentOutput, error) {
		run, err := d.agentReadCtx(ctx, class, in.RunID)
		if err != nil {
			return agentRefusal(err)
		}
		if !run.Terminal {
			if err := d.cfg.Agents.Cancel(run.ID); err != nil {
				return agentRefusal(err)
			}
			run, err = d.cfg.Agents.Get(run.ID)
			if err != nil {
				return agentRefusal(err)
			}
		}
		return nil, agentOutput{Run: &run}, nil
	})
	mcp.AddTool(s, &mcp.Tool{Name: "runs_list", Description: "List bounded Run metadata within one owned Project-bound Session.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in runsListInput) (*mcp.CallToolResult, runsListOutput, error) {
		if err := d.ownedAgentSessionCtx(ctx, class, in.SessionID, in.ProjectID); err != nil {
			return &mcp.CallToolResult{IsError: true}, runsListOutput{Runs: []AgentRunRecord{}, Error: agentError(err)}, nil
		}
		runs, err := d.cfg.Agents.List(in.SessionID, in.Limit)
		if err != nil {
			return &mcp.CallToolResult{IsError: true}, runsListOutput{Runs: []AgentRunRecord{}, Error: agentError(err)}, nil
		}
		if runs == nil {
			runs = []AgentRunRecord{}
		}
		return nil, runsListOutput{Runs: runs}, nil
	})
	if class != CallerRemoteAI {
		return
	}
	mcp.AddTool(s, &mcp.Tool{Name: "events_wait", Description: "UI-only bounded journal wait. Requires a Session-scoped capability token delivered ONLY through tool-result _meta. Models must never poll.", Meta: mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}, "openai/widgetAccessible": true}, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in runtimeWaitInput) (*mcp.CallToolResult, runtimeWaitOutput, error) {
		out := runtimeWaitOutput{Cursor: in.Cursor, Events: []runtimeWaitEvent{}}
		err := d.ownedAgentSessionCtx(ctx, class, in.SessionID, in.ProjectID)
		if err == nil && !d.runtimeWatch.valid(in.SessionID, in.Token) {
			err = errors.New("permission_denied: ui_capability_required")
		}
		if err == nil && (in.Cursor < 0 || in.TimeoutSeconds < 1 || in.TimeoutSeconds > 25) {
			err = errors.New("invalid_state: wait_bounds")
		}
		if err != nil {
			out.Error = agentError(err)
			return &mcp.CallToolResult{IsError: true}, out, nil
		}
		timer := time.NewTimer(time.Duration(in.TimeoutSeconds) * time.Second)
		defer timer.Stop()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			// Full unrelated pages must not postpone timeout/cancellation forever.
			select {
			case <-ctx.Done():
				return nil, out, ctx.Err()
			case <-timer.C:
				return nil, out, nil
			default:
			}
			if !d.runtimeWatch.valid(in.SessionID, in.Token) {
				out.Error = agentError(errors.New("permission_denied: ui_capability_expired"))
				return &mcp.CallToolResult{IsError: true}, out, nil
			}
			if err := d.ownedAgentSessionCtx(ctx, class, in.SessionID, in.ProjectID); err != nil {
				out.Error = agentError(err)
				return &mcp.CallToolResult{IsError: true}, out, nil
			}
			events, err := d.cfg.Store.EventsAfter(out.Cursor, 200)
			if err != nil {
				out.Error = agentError(err)
				return &mcp.CallToolResult{IsError: true}, out, nil
			}
			for _, event := range events {
				out.Cursor = event.Pos
				if event.SessionID == in.SessionID && strings.HasPrefix(event.Stream, "run:") {
					out.Events = append(out.Events, runtimeWaitEvent{event.Pos, event.Seq, event.RunID, event.Kind, event.At})
				}
			}
			if len(out.Events) > 0 {
				return nil, out, nil
			}
			// Drain full pages without delaying, preserving replay over other Sessions.
			if len(events) == 200 {
				continue
			}
			select {
			case <-ctx.Done():
				return nil, out, ctx.Err()
			case <-timer.C:
				return nil, out, nil
			case <-ticker.C:
			}
		}
	})
}

// explicitAgentError is used by the integration adapter, never embeds a path.
func explicitAgentError(category, reason string) error { return errors.New(category + ": " + reason) }

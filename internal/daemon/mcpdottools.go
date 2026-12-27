package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	toolDescMessagePost = `Post a message, status update, or task completion result from ChatGPT, Dot, or a subagent to CodeBridge on the connected Mac.

Persists the inbound message, notifies CodeBridge.app, and wakes any local message_wait callers. Never triggers outbound host.message webhook events (no feedback loop). Supply a stable idempotency_key so retried or out-of-order deliveries do not duplicate records.`

	toolDescMessageGet = `Fetch one persisted host message by message_id (for example when a host.message event payload was truncated) or list recent messages filtered by task_id, channel, or direction.`

	toolDescMessageDispatch = `Dispatch a message or task payload from the connected Mac (CodeBridge or a local agent) to subscribed ChatGPT chats, Dot, or subagents via active MCP Events host.message webhook subscriptions.

Returns the persisted message_id, task_id, event_id, and per-subscription delivery status. Available to local_mcp callers only.`

	toolDescMessageList = `List persisted host messages (outbound dispatches and inbound messages from ChatGPT, Dot, or subagents), filtered by direction, channel, task_id, or after_seq. Available to local_mcp callers only.`

	toolDescMessageWait = `Wait up to timeout_sec (default 25, max 60) for an inbound message_post from ChatGPT, Dot, or a subagent matching optional task_id, channel, and after_seq. Event-driven with zero polling. Available to local_mcp callers only.`

	toolDescMessageSubscriptions = `List active (or all) MCP Events webhook subscriptions registered with CodeBridge. Signing secrets are never exposed. Available to local_mcp callers only.`
)

type dotMessageGetInput struct {
	MessageID string `json:"message_id,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Direction string `json:"direction,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type dotMessageGetOutput struct {
	Message  *runtime.DotMessage  `json:"message,omitempty"`
	Messages []runtime.DotMessage `json:"messages,omitempty"`
}

type dotInboxInput struct {
	Direction string `json:"direction,omitempty"`
	Channel   string `json:"channel,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	AfterSeq  int64  `json:"after_seq,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type dotInboxOutput struct {
	Messages  []runtime.DotMessage `json:"messages"`
	LatestSeq int64                `json:"latest_seq,omitempty"`
}

type dotSubscriptionsInput struct {
	IncludeExpired bool `json:"include_expired,omitempty"`
}

type dotSubscriptionsOutput struct {
	Subscriptions []runtime.MCPEventSubscriptionView `json:"subscriptions"`
}

func (d *Daemon) registerDotTools(s *mcp.Server, class CallerClass) {
	if d.cfg.NativeFilesOnly || d.mcpEvents == nil {
		return
	}

	// Exposed to both remote_ai (ChatGPT chats, Dot, subagents) and local_mcp:
	// inbound host message post and persisted message fetch.
	mcp.AddTool(s, &mcp.Tool{
		Name:        "message_post",
		Description: toolDescMessagePost,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dotReplyInput) (*mcp.CallToolResult, any, error) {
		out, err := d.mcpEvents.receiveDotReply(ctx, in)
		if err != nil {
			return fastErrorResult("invalid_input", err.Error()), nil, nil
		}
		summary := fmt.Sprintf("Recorded inbound message %s (seq=%d, channel=%s, status=%s, duplicate=%v)",
			out.MessageID, out.Seq, out.Channel, out.Status, out.Duplicate)
		return fastToolResult(summary, out, false), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "message_get",
		Description: toolDescMessageGet,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dotMessageGetInput) (*mcp.CallToolResult, any, error) {
		if id := strings.TrimSpace(in.MessageID); id != "" {
			msg, err := d.mcpEvents.store.GetDotMessage(ctx, id)
			if err != nil {
				if errors.Is(err, runtime.ErrNotFound) {
					return fastErrorResult("not_found", "message not found: "+id), nil, nil
				}
				return fastErrorResult("internal_error", err.Error()), nil, nil
			}
			return fastToolResult("", dotMessageGetOutput{Message: &msg}, false), nil, nil
		}
		msgs, err := d.mcpEvents.store.ListDotMessages(ctx, runtime.DotMessageListArgs{
			Direction: in.Direction,
			Channel:   in.Channel,
			TaskID:    in.TaskID,
			Limit:     in.Limit,
		})
		if err != nil {
			return fastErrorResult("internal_error", err.Error()), nil, nil
		}
		if msgs == nil {
			msgs = []runtime.DotMessage{}
		}
		return fastToolResult("", dotMessageGetOutput{Messages: msgs}, false), nil, nil
	})

	// Local-only dispatch, listing, waiter, and subscription inspection tools.
	// Never exposed to CallerRemoteAI so remote models cannot self-trigger
	// outbound webhook events or enumerate callback URLs.
	if class != CallerLocalMCP {
		return
	}

	mcp.AddTool(s, &mcp.Tool{
		Name:        "message_dispatch",
		Description: toolDescMessageDispatch,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: new(false),
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dotSendInput) (*mcp.CallToolResult, any, error) {
		out, err := d.mcpEvents.dispatchDotMessage(ctx, in, "local_mcp")
		if err != nil {
			return fastErrorResult("invalid_input", err.Error()), nil, nil
		}
		summary := fmt.Sprintf("Dispatched %s (task_id=%s, channel=%s, matched=%d, delivered=%d, failed=%d)",
			out.MessageID, out.TaskID, out.Channel, out.MatchedSubscriptions, out.Delivered, out.Failed)
		if out.Note != "" {
			summary += " — " + out.Note
		}
		return fastToolResult(summary, out, false), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "message_list",
		Description: toolDescMessageList,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dotInboxInput) (*mcp.CallToolResult, any, error) {
		msgs, err := d.mcpEvents.store.ListDotMessages(ctx, runtime.DotMessageListArgs{
			Direction: in.Direction,
			Channel:   in.Channel,
			TaskID:    in.TaskID,
			AfterSeq:  in.AfterSeq,
			Limit:     in.Limit,
		})
		if err != nil {
			return fastErrorResult("internal_error", err.Error()), nil, nil
		}
		if msgs == nil {
			msgs = []runtime.DotMessage{}
		}
		var latest int64
		for _, msg := range msgs {
			if msg.Seq > latest {
				latest = msg.Seq
			}
		}
		return fastToolResult("", dotInboxOutput{Messages: msgs, LatestSeq: latest}, false), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "message_wait",
		Description: toolDescMessageWait,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dotWaitInput) (*mcp.CallToolResult, any, error) {
		out, err := d.mcpEvents.waitDotReply(ctx, in)
		if err != nil {
			return fastErrorResult("internal_error", err.Error()), nil, nil
		}
		return fastToolResult("", out, false), nil, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "message_subscriptions",
		Description: toolDescMessageSubscriptions,
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in dotSubscriptionsInput) (*mcp.CallToolResult, any, error) {
		views, err := d.mcpEvents.listSubscriptions(ctx, in.IncludeExpired)
		if err != nil {
			return fastErrorResult("internal_error", err.Error()), nil, nil
		}
		return fastToolResult("", dotSubscriptionsOutput{Subscriptions: views}, false), nil, nil
	})
}

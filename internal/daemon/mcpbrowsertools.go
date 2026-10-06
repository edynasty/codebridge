package daemon

import (
	"context"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP browser tools: the first real BACKGROUND capability family
// (architecture §5.8, F19). Registration follows the computer pattern: the
// tools exist only when the durable browser store is wired, and the result
// carries either the success shape or an {error:{category, reason}} object
// with IsError=true so the model sees the refusal and can self-correct.
//
// The background browser runs headless in the daemon's own process domain:
// no Computer TCC, no arbiter, no visible desktop occupation. Its profile is
// a distinct trust domain and file: URLs are refused.

type browserStartInput struct {
	SessionID string `json:"session_id"`
}

type browserSessionOutput struct {
	BrowserSessionID string               `json:"browser_session_id"`
	State            string               `json:"state"`
	EngineLive       bool                 `json:"engine_live"`
	PID              int                  `json:"pid,omitempty"`
	Error            *computerErrorOutput `json:"error,omitempty"`
	// Approval is set only on an approval_required refusal; it names the
	// pending approval and never carries the token.
	Approval *approvalHintOutput `json:"approval,omitempty"`
}

type browserNavigateInput struct {
	BrowserSessionID string `json:"browser_session_id"`
	URL              string `json:"url"`
	ReadText         bool   `json:"read_text"`
}

type browserNavigateOutput struct {
	BrowserSessionID string               `json:"browser_session_id"`
	URL              string               `json:"url"`
	Title            string               `json:"title"`
	TextExcerpt      string               `json:"text_excerpt,omitempty"`
	Error            *computerErrorOutput `json:"error,omitempty"`
}

type browserStatusInput struct {
	BrowserSessionID string `json:"browser_session_id"`
}

type browserStopInput struct {
	BrowserSessionID string `json:"browser_session_id"`
}

// registerBrowserTools installs the background browser MCP tools.
func (d *Daemon) registerBrowserTools(s *mcp.Server, class CallerClass) {
	if browserBrokerStore(d.cfg.Store) == nil {
		return
	}
	d.registerBrowserStart(s, class)
	d.registerBrowserNavigate(s, class)
	d.registerBrowserStatus(s, class)
	d.registerBrowserStop(s, class)
}

func browserRecordOutput(r BrowserSessionRecord, live bool) browserSessionOutput {
	return browserSessionOutput{
		BrowserSessionID: r.ID,
		State:            r.State,
		EngineLive:       live,
		PID:              r.PID,
	}
}

func (d *Daemon) registerBrowserStart(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_start",
		Description: "Start a managed headless background browser with its own dedicated profile " +
			"(a trust domain separate from the user's daily browser; the user's sessions are never read, imported or attached). " +
			"Returns a browser_session_id for browser_navigate. Executes on the background channel: it never touches the visible desktop. " +
			"URL schemes allowed later: http, https, about, data.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(true)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserStartInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		sessionID := strings.TrimSpace(in.SessionID)
		if sessionID == "" {
			return toolErrorResult[browserSessionOutput](browserErr("invalid_state", "invalid_params", "session_id is required"))
		}
		if cerr := d.browserReady(); cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		// Resolve the parent Session before the gate: a durable approval
		// references it, and a session record is working context, not a
		// capability side effect. The later broker resolution is idempotent.
		if err := browserBrokerStore(d.cfg.Store).ResolveSession(sessionID, string(class)); err != nil {
			return toolErrorResult[browserSessionOutput](browserErr("invalid_state", "invalid_params", err.Error()))
		}
		// The gate runs before any durable side effect: under the ask policy it
		// passes through on a live grant, or creates the approval the human must
		// decide and returns approval_required without starting anything.
		gate := d.approvalGate(d.cfg.BrowserPolicy != BrowserPolicyAllow, verbBrowserBrowse, "", sessionID, string(class),
			"start a managed background browser")
		if gate.err != nil {
			return toolErrorResult[browserSessionOutput](gate.err)
		}
		if gate.required != nil {
			out := browserSessionOutput{
				Error:    approvalRequiredErrorOutput(),
				Approval: approvalHint(*gate.required),
			}
			return approvalRequiredResult(out, *gate.required)
		}
		result, cerr := d.startBrowserSession(ctx, sessionID, string(class))
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		return nil, browserRecordOutput(result, true), nil
	})
}

func (d *Daemon) registerBrowserNavigate(s *mcp.Server, _ CallerClass) {
	tool := &mcp.Tool{
		Name: "browser_navigate",
		Description: "Navigate the managed background browser to an http(s) URL or internal about:blank (file/data/external schemes are refused; caller data: navigation is rejected) " +
			"and return the page title only when the committed origin matches the admitted site. Redirects, popups and any other document transition are denied at the CDP pipe before the request continues; on an unsafe transition all page content is withheld and the session fails closed. The bounded text excerpt is gated the same way. Cookies persist inside this managed profile only.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(true)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserNavigateInput) (*mcp.CallToolResult, browserNavigateOutput, error) {
		id := strings.TrimSpace(in.BrowserSessionID)
		if id == "" {
			return toolErrorResult[browserNavigateOutput](browserErr("invalid_state", "invalid_params", "browser_session_id is required"))
		}
		title, _, cerr := d.navigateBrowser(ctx, id, in.URL)
		if cerr != nil {
			return toolErrorResult[browserNavigateOutput](cerr)
		}
		out := browserNavigateOutput{
			BrowserSessionID: id,
			URL:              strings.TrimSpace(in.URL),
			Title:            title,
		}
		if in.ReadText {
			text, terr := d.readBrowserPageText(ctx, id, 0)
			if terr == nil {
				out.TextExcerpt = text
			}
		}
		return nil, out, nil
	})
}

func (d *Daemon) registerBrowserStatus(s *mcp.Server, _ CallerClass) {
	tool := &mcp.Tool{
		Name:        "browser_status",
		Description: "Read the durable background browser session record and whether its engine is live.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(_ context.Context, _ *mcp.CallToolRequest, in browserStatusInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		record, live, cerr := d.statusBrowser(strings.TrimSpace(in.BrowserSessionID))
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		return nil, browserRecordOutput(record, live), nil
	})
}

func (d *Daemon) registerBrowserStop(s *mcp.Server, _ CallerClass) {
	tool := &mcp.Tool{
		Name:        "browser_stop",
		Description: "Stop the managed background browser engine and close the durable session (terminal; sessions are never resurrected).",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(true), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in browserStopInput) (*mcp.CallToolResult, browserSessionOutput, error) {
		record, cerr := d.stopBrowser(ctx, strings.TrimSpace(in.BrowserSessionID))
		if cerr != nil {
			return toolErrorResult[browserSessionOutput](cerr)
		}
		return nil, browserRecordOutput(record, false), nil
	})
}

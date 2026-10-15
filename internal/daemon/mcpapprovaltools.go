package daemon

import (
	"context"
	_ "embed"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// UI-only approval tools. They are registered on the remote_ai server only: a
// local_mcp connection can never see or drive the approval surface, and no
// model-visible tool can create or widen a grant (architecture §13.2).
//
// approval_decide is the remote-human decision path. The verb and selector are
// never accepted from the caller: they come from the stored pending approval.
// approvals_pending is a read-only listing that never returns a token.

// approvalHintOutput is the model-visible half of an approval_required result:
// which approval is pending and what to do. The token is NEVER in this shape.
type approvalHintOutput struct {
	ApprovalID   string `json:"approval_id"`
	ExpiresAt    string `json:"expires_at"`
	Instructions string `json:"instructions"`
}

// approvalInstructions is the human-facing instruction carried by an
// approval_required result.
const approvalInstructions = "A human must approve this request in the CodeBridge approval widget " +
	"before the capability can run. Only the widget receives the approval token; " +
	"re-issue the same call after the human decision."

// approvalRequiredErrorOutput is the {error:{category,reason}} block of an
// approval_required result.
func approvalRequiredErrorOutput() *computerErrorOutput {
	return &computerErrorOutput{Category: "approval_required", Reason: "policy_ask"}
}

// approvalHint projects one minted approval onto the model-visible hint.
func approvalHint(req ApprovalRequest) *approvalHintOutput {
	return &approvalHintOutput{
		ApprovalID:   req.ApprovalID,
		ExpiresAt:    req.ExpiresAt.UTC().Format(time.RFC3339),
		Instructions: approvalInstructions,
	}
}

// approvalRequiredText is the TEXT of an approval_required result. It names the
// approval and the human action but NEVER the token: the token travels only in
// CallToolResult.Meta["codebridge/approval"].
func approvalRequiredText(req ApprovalRequest) string {
	return "approval_required: policy_ask — approval " + req.ApprovalID +
		" is pending until " + req.ExpiresAt.UTC().Format(time.RFC3339) +
		". " + approvalInstructions
}

// approvalRequiredResult renders an approval_required tool result. The third
// return value is deliberately nil: the response must be a successful JSON-RPC
// result so CallToolResult.Meta survives the tunnel and reaches the approval
// widget. IsError=true still tells the model the capability did not run.
func approvalRequiredResult[Out any](out Out, req ApprovalRequest) (*mcp.CallToolResult, Out, error) {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: approvalRequiredText(req)}},
		IsError: true,
		Meta: mcp.Meta{
			"codebridge/approval": map[string]any{
				"approval_id": req.ApprovalID,
				"token":       req.Token,
				"expires_at":  req.ExpiresAt.UTC().Format(time.RFC3339),
				"verb":        req.Verb,
				"selector":    req.Selector,
				"session_id":  req.SessionID,
				"summary":     req.Summary,
			},
		},
	}, out, nil
}

// approvalDecideInput is the UI-only approval_decide input. There is no verb or
// selector field on purpose: a decision can only decide the stored request.
type approvalDecideInput struct {
	ApprovalID string `json:"approval_id"`
	Token      string `json:"token"`
	Decision   string `json:"decision"`
	Scope      string `json:"scope"`
}

type approvalDecideOutput struct {
	ApprovalID string `json:"approval_id"`
	Status     string `json:"status"`
}

type approvalsPendingOutput struct {
	Approvals []ApprovalSummary `json:"approvals"`
}

// approvalWidgetURI is versioned because hosts cache HTML by resource URI.
// Bump it whenever the embedded HTML/JS/CSS contract changes; never reuse an
// old URI for changed bytes in a released candidate.
const approvalWidgetURI = "ui://codebridge/approval-v2.html"

//go:embed approvalwidget.html
var approvalWidgetHTML string

// Only model-visible approval-producing tools launch the widget. Private tools
// service its callbacks; they must not advertise a ChatGPT rendering entry.
func (d *Daemon) approvalEntryMeta(class CallerClass) mcp.Meta {
	if class != CallerRemoteAI || approvalStore(d.cfg.Store) == nil {
		return nil
	}
	return mcp.Meta{
		"ui":                    map[string]any{"visibility": []string{"model", "app"}, "resourceUri": approvalWidgetURI},
		"openai/outputTemplate": approvalWidgetURI,
	}
}

// registerApprovalTools installs the UI-only approval tools and the
// approval-only widget resource on the remote_ai server. It is a no-op
// without a durable approval store.
func (d *Daemon) registerApprovalTools(s *mcp.Server) {
	if approvalStore(d.cfg.Store) == nil {
		return
	}
	// The approval-only widget resource (MIME per the Apps SDK widget
	// contract; connectDomains empty: the widget only calls approval_decide
	// through the host bridge, never the network).
	s.AddResource(&mcp.Resource{
		URI:      approvalWidgetURI,
		Name:     "CodeBridge approval",
		MIMEType: "text/html;profile=mcp-app",
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      approvalWidgetURI,
			MIMEType: "text/html;profile=mcp-app",
			Text:     approvalWidgetHTML,
			Meta: mcp.Meta{"ui": map[string]any{
				"csp":           map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}},
				"prefersBorder": true,
			}},
		}}}, nil
	})
	decisionSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"approval_id": map[string]any{"type": "string"},
			"token":       map[string]any{"type": "string"},
			"decision":    map[string]any{"type": "string", "enum": []string{"allow", "deny"}},
			"scope":       map[string]any{"type": "string", "enum": []string{"once", "session"}},
		},
		"required": []string{"approval_id", "token", "decision", "scope"},
	}
	callbackMeta := func() mcp.Meta {
		return mcp.Meta{
			"ui":                      map[string]any{"visibility": []string{"app"}},
			"openai/widgetAccessible": true,
		}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name: "approval_decide",
		Description: "UI-only: decide a pending CodeBridge approval using the token delivered in the " +
			"approval_required _meta. The verb and selector come from the stored pending approval, never from " +
			"this call. Remote decisions are limited to once or session scope.",
		InputSchema: decisionSchema,
		Meta:        callbackMeta(),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in approvalDecideInput) (*mcp.CallToolResult, approvalDecideOutput, error) {
		rec, err := d.approvals.decideRemote(in.ApprovalID, in.Token, in.Decision, in.Scope)
		if err != nil {
			return nil, approvalDecideOutput{}, err
		}
		return nil, approvalDecideOutput{ApprovalID: rec.ID, Status: rec.Status}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "approvals_pending",
		Description: "UI-only: list the pending CodeBridge approvals (id, verb, selector, session, summary, expiry). Never returns approval tokens.",
		Meta:        callbackMeta(),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, approvalsPendingOutput, error) {
		return nil, approvalsPendingOutput{Approvals: d.ApprovalSummaries()}, nil
	})
}

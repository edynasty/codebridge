package daemon

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// Host IPC approval surface (schema/hostipc/v1/methods.json).
//
// approval.decision is the app -> daemon path a signature-verified
// CodeBridge.app uses to decide an approval on the LOCAL UI channel. The daemon
// never serves approval.present/approval.cancel (those are daemon -> app
// requests) and does not send them in this cutover: notify.post is the refresh
// signal every connected App receives after a decision.

// approvalDecisionParams is the wire shape of approval.decision.
type approvalDecisionParams struct {
	ApprovalID string `json:"approval_id"`
	Decision   string `json:"decision"`
	Scope      string `json:"scope,omitempty"`
	Note       string `json:"note,omitempty"`
}

// approvalDecisionResult is the wire shape of a successful approval.decision.
type approvalDecisionResult struct {
	ApprovalID string `json:"approval_id"`
	Decision   string `json:"decision"`
	Scope      string `json:"scope,omitempty"`
	Status     string `json:"status"`
}

// approvalNotifyParams is the notify.post payload after an approval decision.
// It never carries a token.
type approvalNotifyParams struct {
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	ApprovalID string `json:"approval_id,omitempty"`
}

// handleApprovalDecision serves approval.decision for a live Host IPC
// connection. The frozen method table already restricts it to the app role; the
// signature check is repeated here so an unsigned connection can never decide an
// approval even if a future table row widened the role set.
func (d *Daemon) handleApprovalDecision(_ context.Context, c *hostipc.Conn, params json.RawMessage) (any, *hostipc.Error) {
	if c == nil || c.Role() != hostipc.RoleApp || !c.SignatureVerified() || !connHasCapability(c, hostipc.CapRuntime) {
		return nil, hostipc.NewError(hostipc.CodeRoleForbidden, "approval_decision_app_only",
			"approval.decision is app-only and requires a signature-verified app peer")
	}
	if err := d.verifyAppPeer(c.Peer().PID); err != nil {
		return nil, hostipc.NewError(hostipc.CodeUnauthorizedPeer, "approval_decision_signature_invalid", "the live peer no longer satisfies the designated requirement")
	}
	if d.approvals == nil || d.approvals.store == nil {
		return nil, hostipc.NewError(hostipc.CodeUnsupported, "unsupported", "the approval service is not wired")
	}
	var in approvalDecisionParams
	if perr := hostipc.DecodeParams(params, &in); perr != nil {
		return nil, perr
	}
	rec, err := d.approvals.decideLocal(in.ApprovalID, in.Decision, in.Scope)
	if err != nil {
		var aerr *approvalError
		if errors.As(err, &aerr) {
			return nil, hostipc.NewError(approvalErrorCode(aerr.category), aerr.reason, aerr.detail)
		}
		return nil, hostipc.NewError(hostipc.CodeInternal, "internal", err.Error())
	}
	decision := "deny"
	if rec.Status == approvalApproved {
		decision = "allow"
	}
	scope := ""
	if rec.Status == approvalApproved {
		scope = in.Scope
		if scope == "" {
			scope = scopeOnce
		}
	}
	return approvalDecisionResult{
		ApprovalID: rec.ID,
		Decision:   decision,
		Scope:      scope,
		Status:     rec.Status,
	}, nil
}

// approvalErrorCode maps an approval service refusal onto the Host IPC error
// code space.
func approvalErrorCode(category string) int {
	switch category {
	case "permission_denied":
		return hostipc.CodeUnauthorizedPeer
	case "invalid_state", "invalid_params":
		return hostipc.CodeInvalidParams
	case "unavailable":
		return hostipc.CodeUnsupported
	default:
		return hostipc.CodeInternal
	}
}

// broadcastApprovalNotify signals every connected App that the approval
// surface changed. Request notifications make the Native App proactive;
// decision notifications close the loop. Neither carries a token or selector.
func (d *Daemon) broadcastApprovalNotify(rec ApprovalRecord, scope string) {
	if d.hostSrv == nil {
		return
	}
	body := "Approval " + rec.ID + " was " + rec.Status + "."
	if rec.Status == approvalPending {
		body = "A CodeBridge approval is ready for review in the signed App."
	} else if scope != "" && scope != "pending" {
		body += " Scope: " + scope + "."
	}
	if err := d.hostSrv.Broadcast(hostipc.MethodNotifyPost, approvalNotifyParams{
		Kind:       "approval",
		Title:      "CodeBridge approval",
		Body:       body,
		ApprovalID: rec.ID,
	}); err != nil {
		d.log.Warn("approval notification broadcast failed", "approval_id", rec.ID, "error", err.Error())
	}
}

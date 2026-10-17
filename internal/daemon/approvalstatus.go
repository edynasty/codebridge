package daemon

import (
	"fmt"
	"strings"
	"time"
)

const approvalRecentGrantLimit = 100

// Native management context is not part of the existing MCP Widget descriptor.
type approvalPendingSummary struct {
	ApprovalID         string   `json:"approval_id"`
	Verb               string   `json:"verb"`
	Selector           string   `json:"selector"`
	SessionID          string   `json:"session_id"`
	Summary            string   `json:"summary"`
	ExpiresAt          string   `json:"expires_at"`
	RequestChannel     string   `json:"request_channel"`
	SessionCallerClass string   `json:"session_caller_class"`
	AllowedScopes      []string `json:"allowed_scopes"`
	ProjectID          string   `json:"project_id,omitempty"`
	RunID              string   `json:"run_id,omitempty"`
}

type approvalStatusResult struct {
	APIVersion     int                      `json:"approval_api_version"`
	ServerTime     string                   `json:"server_time"`
	OnceTTLSeconds int                      `json:"once_ttl_seconds"`
	Pending        []approvalPendingSummary `json:"pending"`
	Grants         []approvalGrantSummary   `json:"grants"`
}

type approvalGrantSummary struct {
	GrantID            string `json:"grant_id"`
	ApprovalID         string `json:"approval_id"`
	Verb               string `json:"verb"`
	Selector           string `json:"selector"`
	SessionID          string `json:"session_id"`
	Scope              string `json:"scope"`
	RequestChannel     string `json:"request_channel"`
	DecisionChannel    string `json:"decision_channel"`
	SessionCallerClass string `json:"session_caller_class"`
	ExpiresAt          string `json:"expires_at"`
	State              string `json:"state"`
	EndedAt            string `json:"ended_at,omitempty"`
	EndReason          string `json:"end_reason,omitempty"`
}

type approvalRevokeInput struct {
	GrantID    string `json:"grant_id"`
	ApprovalID string `json:"approval_id"`
}

func approvalGrantSummaryOf(rec ApprovalGrantRecord) approvalGrantSummary {
	out := approvalGrantSummary{
		GrantID: rec.ID, ApprovalID: rec.ApprovalID, Verb: rec.Verb,
		Selector: rec.Selector, SessionID: rec.SessionID, Scope: rec.Scope,
		RequestChannel: rec.RequestChannel, DecisionChannel: rec.Channel,
		SessionCallerClass: rec.SessionCallerClass, State: rec.State,
		EndReason: rec.EndReason,
	}
	if !rec.ExpiresAt.IsZero() {
		out.ExpiresAt = rec.ExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	if !rec.EndedAt.IsZero() {
		out.EndedAt = rec.EndedAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}

// status fails explicitly on either projection error; an unreachable store is
// never represented as an empty approval surface.
func (a *approvalService) status() (approvalStatusResult, error) {
	if a == nil || a.store == nil {
		return approvalStatusResult{}, fmt.Errorf("approval_store_unwired")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if _, err := a.store.ExpirePendingApprovals(now.Add(-approvalTTL)); err != nil {
		return approvalStatusResult{}, err
	}
	pending, err := a.store.ListPendingApprovals()
	if err != nil {
		return approvalStatusResult{}, err
	}
	grants, err := a.store.ListApprovalGrants(a.now(), approvalRecentGrantLimit)
	if err != nil {
		return approvalStatusResult{}, err
	}
	out := approvalStatusResult{APIVersion: 1, ServerTime: a.now().UTC().Format(time.RFC3339Nano), OnceTTLSeconds: int(approvalOnceTTL / time.Second), Pending: make([]approvalPendingSummary, 0, len(pending)), Grants: make([]approvalGrantSummary, 0, len(grants))}
	for _, rec := range pending {
		summary := summaryOf(rec)
		out.Pending = append(out.Pending, approvalPendingSummary{ApprovalID: summary.ApprovalID, Verb: summary.Verb, Selector: summary.Selector, SessionID: summary.SessionID, Summary: summary.Summary, ExpiresAt: summary.ExpiresAt, RequestChannel: rec.Channel, SessionCallerClass: rec.SessionCallerClass, AllowedScopes: approvalAllowedScopes(rec, channelLocalUI), ProjectID: rec.ProjectID, RunID: rec.RunID})
	}
	for _, rec := range grants {
		out.Grants = append(out.Grants, approvalGrantSummaryOf(rec))
	}
	return out, nil
}

func (a *approvalService) revoke(in approvalRevokeInput) (approvalGrantSummary, error) {
	if a == nil || a.store == nil {
		return approvalGrantSummary{}, fmt.Errorf("approval_store_unwired")
	}
	if in.GrantID == "" || in.ApprovalID == "" {
		return approvalGrantSummary{}, approvalErr("invalid_params", "invalid_params", "grant_id and approval_id are required")
	}
	rec, err := a.store.RevokeApprovalGrant(in.GrantID, in.ApprovalID, a.now())
	if err != nil {
		if strings.Contains(err.Error(), "approval_grant_binding_mismatch") {
			return approvalGrantSummary{}, approvalErr("invalid_params", "approval_grant_binding_mismatch", "grant_id and approval_id must bind the same approval-bound Once grant")
		}
		return approvalGrantSummary{}, err
	}
	return approvalGrantSummaryOf(rec), nil
}

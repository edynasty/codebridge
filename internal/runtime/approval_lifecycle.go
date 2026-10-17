package runtime

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ApprovalOnceTTL is the fixed admission window for approval-bound Once grants.
const ApprovalOnceTTL = 5 * time.Minute

const approvalOncePredicate = `(scope <> 'once' OR approval_id IS NULL OR approval_id = '' OR
 (expires_at > 0 AND EXISTS (SELECT 1 FROM sessions WHERE sessions.id = grants.session_id AND sessions.status = 'open')))`

type approvalBrowserSelector struct {
	V         int     `json:"v"`
	ProfileID string  `json:"profile_id"`
	Site      *string `json:"site"`
}

// persistentApprovalBrowserSelector accepts only the exact canonical v1
// profile+site selector already enforced by the Browser broker. site:null and
// wildcard requests can never become persistent authorization.
func persistentApprovalBrowserSelector(raw string) bool {
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields()
	var selector approvalBrowserSelector
	if dec.Decode(&selector) != nil || dec.More() || selector.V != 1 || len(selector.ProfileID) != 36 || !strings.HasPrefix(selector.ProfileID, "bpr_") || selector.Site == nil || *selector.Site == "" || *selector.Site == "*" {
		return false
	}
	for _, char := range selector.ProfileID[4:] {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	site := *selector.Site
	separator := strings.Index(site, "://")
	if separator < 1 || (site[:separator] != "http" && site[:separator] != "https") {
		return false
	}
	hostPort := site[separator+3:]
	return hostPort != "" && strings.Contains(hostPort, ":") && !strings.ContainsAny(hostPort, "/?#@")
}

// ApprovalGrant is a token-free management projection. Terminal causes are
// durable journal facts; revoked_at remains compatible with schema-6 readers.
type ApprovalGrant struct {
	Grant
	RequestChannel     string
	SessionCallerClass string
	State              string
	EndReason          string
	EndedAt            time.Time
}

func (t *Tx) admissionSessionOpen(sessionID string) (bool, error) {
	s, err := t.GetSession(sessionID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.Status == SessionOpen, nil
}

func (t *Tx) approvalRequestChannel(a Approval) (string, error) {
	if a.Status == ApprovalPending {
		return string(a.Channel), nil
	}
	var channel sql.NullString
	err := t.tx.QueryRow(`SELECT json_extract(payload,'$.request_channel') FROM events
  WHERE kind = 'policy.approval.decided' AND json_valid(payload)
    AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.approval_id') END = ?
    AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.request_channel') END IS NOT NULL
  ORDER BY pos DESC LIMIT 1`, a.ID).Scan(&channel)
	if errors.Is(err, sql.ErrNoRows) {
		return "unknown", nil
	}
	if err != nil {
		return "", err
	}
	return channel.String, nil
}

func (t *Tx) grantEvent(g Grant, kind, reason string, at time.Time) error {
	requestChannel, caller := "", ""
	if g.ApprovalID != "" {
		a, err := t.GetApproval(g.ApprovalID)
		if err != nil {
			return err
		}
		requestChannel, err = t.approvalRequestChannel(*a)
		if err != nil {
			return err
		}
	}
	if g.SessionID != "" {
		s, err := t.GetSession(g.SessionID)
		if err != nil {
			return err
		}
		caller = string(s.CallerClass)
	}
	payload, err := json.Marshal(map[string]any{"grant_id": g.ID, "approval_id": g.ApprovalID, "session_id": g.SessionID, "verb": g.Verb, "selector": g.Selector, "request_channel": requestChannel, "decision_channel": g.Channel, "session_caller_class": caller, "reason": reason, "expires_at": g.ExpiresAt, "observed_at": at})
	if err != nil {
		return err
	}
	stream := StreamSystem
	if g.SessionID != "" {
		stream = StreamSession(g.SessionID)
	}
	_, err = t.AppendEvent(Event{Stream: stream, SessionID: g.SessionID, ProjectID: g.ProjectID, Source: SourcePolicy, Kind: kind, At: at, Payload: string(payload)})
	return err
}

func (t *Tx) endGrant(g *Grant, state, reason string, at time.Time) error {
	result, err := t.tx.Exec(`UPDATE grants SET revoked_at = ? WHERE id = ? AND revoked_at = 0`, ms(at), g.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	if err := t.grantEvent(*g, "policy.grant."+state, reason, at); err != nil {
		return err
	}
	g.RevokedAt = at
	return nil
}

// closeApprovalManaged observes terminal conditions for approval-bound Once and
// Session grants before admission or status reads. Project/Always browse grants
// use their separately paged exact retirement surface.
func (t *Tx) closeApprovalManaged(at time.Time, sessionID, startup string) error {
	query := `SELECT id FROM grants WHERE scope IN ('once','session') AND approval_id IS NOT NULL AND approval_id <> '' AND revoked_at = 0`
	args := []any{}
	if sessionID != "" {
		query += ` AND session_id = ?`
		args = append(args, sessionID)
	}
	rows, err := t.tx.Query(query, args...)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		g, err := t.GetGrant(id)
		if err != nil {
			return err
		}
		state, reason := "", ""
		switch {
		case g.ExpiresAt.IsZero():
			state, reason = "invalidated", "legacy_unbounded"
		case g.Scope == ScopeOnce && startup != "":
			state, reason = "invalidated", startup
		case !at.Before(g.ExpiresAt):
			state, reason = "expired", "ttl_elapsed"
		default:
			session, err := t.GetSession(g.SessionID)
			if err != nil {
				return err
			}
			if session.Status != SessionOpen {
				state, reason = "invalidated", "session_closed"
			}
		}
		if state != "" {
			if err := t.endGrant(g, state, reason, at); err != nil {
				return err
			}
		}
	}
	return nil
}

// InitializeApprovalLifecycle fails startup closed if cleanup cannot commit.
func (s *Store) InitializeApprovalLifecycle(at time.Time) error {
	started := s.now()
	return s.Update(func(t *Tx) error {
		at = at.Add(s.now().Sub(started))
		rows, err := t.tx.Query(`SELECT ` + approvalColumns + ` FROM approvals WHERE status = 'pending'`)
		if err != nil {
			return err
		}
		pending, err := scanApprovals(rows)
		if err != nil {
			return err
		}
		for _, a := range pending {
			if err := t.expireApproval(&a, at, "daemon_restart"); err != nil {
				return err
			}
		}
		return t.closeApprovalManaged(at, "", "daemon_restart")
	})
}

func (t *Tx) expireApproval(a *Approval, at time.Time, reason string) error {
	a.Status, a.DecidedAt = ApprovalExpired, at
	if err := t.PutApproval(*a); err != nil {
		return err
	}
	stream := StreamSystem
	if a.SessionID != "" {
		stream = StreamSession(a.SessionID)
	}
	_, err := t.AppendEvent(Event{Stream: stream, SessionID: a.SessionID, ProjectID: a.ProjectID, Source: SourcePolicy, Kind: EventApprovalExpired, At: at, Payload: approvalPayload(*a, reason)})
	return err
}

// DecideApproval reads the durable request inside the write transaction. Caller
// supplied identity fields never replace its Session, selector, verb or route.
func (s *Store) DecideApproval(request Approval, grant *Grant, events []Event, clock func() time.Time, pendingTTL time.Duration) (Approval, error) {
	var out Approval
	err := s.Update(func(t *Tx) error {
		if clock == nil {
			clock = time.Now
		}
		at := clock()
		original, err := t.GetApproval(request.ID)
		if err != nil {
			return err
		}
		out = *original
		if original.Status != ApprovalPending {
			return fmt.Errorf("approval_not_pending")
		}
		if pendingTTL <= 0 || !at.Before(original.RequestedAt.Add(pendingTTL)) {
			if err := t.expireApproval(original, at, "deadline_elapsed"); err != nil {
				return err
			}
			out = *original
			return nil
		}
		session, err := t.GetSession(original.SessionID)
		if err != nil {
			return err
		}
		if session.Status != SessionOpen {
			return fmt.Errorf("approval_session_closed")
		}
		if original.Channel != "local_ui" && original.Channel != "remote_human" {
			return fmt.Errorf("approval_invalid_channel")
		}
		if request.Channel != ApprovalLocalUI && request.Channel != ApprovalRemoteHuman {
			return fmt.Errorf("approval_invalid_channel")
		}
		if original.Channel == ApprovalLocalUI && request.Channel == ApprovalRemoteHuman {
			return fmt.Errorf("approval_invalid_channel")
		}
		if request.Status != ApprovalApproved && request.Status != ApprovalDenied {
			return fmt.Errorf("approval_invalid_grant: invalid decision")
		}
		var issued *Grant
		if request.Status == ApprovalApproved {
			if grant == nil {
				return fmt.Errorf("approval_invalid_grant: missing grant")
			}
			if grant.Channel != request.Channel {
				return fmt.Errorf("approval_invalid_channel")
			}
			switch grant.Scope {
			case ScopeOnce, ScopeSession, ScopeProject, ScopeAlways:
			default:
				return fmt.Errorf("approval_invalid_grant: invalid scope")
			}
			if err := requireText("grant id", grant.ID); err != nil {
				return fmt.Errorf("approval_invalid_grant: %w", err)
			}
			remoteRequest := original.Channel == ApprovalRemoteHuman
			remoteDecision := request.Channel == ApprovalRemoteHuman
			if remoteRequest || remoteDecision {
				persistentLocalBrowse := remoteRequest && !remoteDecision &&
					(grant.Scope == ScopeProject || grant.Scope == ScopeAlways) &&
					original.Verb == "browser.browse" && persistentApprovalBrowserSelector(original.Selector)
				if grant.Scope != ScopeOnce && grant.Scope != ScopeSession && !persistentLocalBrowse {
					return fmt.Errorf("approval_scope_widening")
				}
				if (remoteRequest || remoteDecision) && (original.Verb == "secret.read" || original.Verb == "cloud.upload") {
					return fmt.Errorf("approval_verb_forbidden")
				}
			}
			if grant.Scope == ScopeProject && original.ProjectID == "" {
				return fmt.Errorf("approval_invalid_grant: project required")
			}
			g := *grant
			g.Verb, g.Selector, g.SessionID, g.ProjectID, g.RunID, g.ApprovalID = original.Verb, original.Selector, original.SessionID, original.ProjectID, original.RunID, original.ID
			g.CreatedAt, g.RevokedAt = at, time.Time{}
			if g.Scope == ScopeOnce {
				g.ExpiresAt = at.Add(ApprovalOnceTTL)
			}
			if g.Scope == ScopeSession {
				g.ExpiresAt = at.Add(time.Hour)
			}
			if _, err := getGrant(t.tx, g.ID); err == nil {
				return fmt.Errorf("approval_invalid_grant: existing grant id")
			} else if !errors.Is(err, ErrNotFound) {
				return err
			}
			if err := t.PutGrant(g); err != nil {
				return err
			}
			issued = &g
		} else if grant != nil {
			return fmt.Errorf("approval_invalid_grant: denied grant")
		}
		original.Status, original.DecidedAt = request.Status, at
		if err := t.PutApproval(*original); err != nil {
			return err
		}
		metadata := map[string]any{"approval_id": original.ID, "session_id": original.SessionID, "verb": original.Verb, "selector": original.Selector, "status": original.Status, "request_channel": original.Channel, "decision_channel": request.Channel, "session_caller_class": session.CallerClass}
		if issued != nil {
			metadata["grant_id"], metadata["scope"], metadata["expires_at"] = issued.ID, issued.Scope, issued.ExpiresAt
		}
		decisionPayload, err := json.Marshal(metadata)
		if err != nil {
			return err
		}
		if _, err := t.AppendEvent(Event{At: at, SessionID: original.SessionID, ProjectID: original.ProjectID, Stream: StreamSession(original.SessionID), Source: SourcePolicy, Kind: EventApprovalDecided, Payload: string(decisionPayload)}); err != nil {
			return err
		}
		for _, event := range events {
			if event.Kind == EventApprovalDecided {
				continue
			}
			event.At = at
			event.SessionID = original.SessionID
			event.ProjectID = original.ProjectID
			event.Source = SourcePolicy
			event.Stream = StreamSession(original.SessionID)
			if _, err := t.AppendEvent(event); err != nil {
				return err
			}
		}
		out = *original
		return nil
	})
	return out, err
}

// ListApprovalGrants includes every live approval-bound Once/Session grant and
// a bounded recent terminal history, observing expiry atomically. Durable
// Project/Always browse grants use BrowseGrantsStatus pagination.
func (s *Store) ListApprovalGrants(at time.Time, recentLimit int) ([]ApprovalGrant, error) {
	var out []ApprovalGrant
	started := s.now()
	if recentLimit < 0 {
		recentLimit = 0
	}
	if recentLimit > 200 {
		recentLimit = 200
	}
	err := s.Update(func(t *Tx) error {
		at = at.Add(s.now().Sub(started))
		if err := t.closeApprovalManaged(at, "", ""); err != nil {
			return err
		}
		rows, err := t.tx.Query(`SELECT id FROM grants WHERE scope IN ('once','session') AND approval_id IS NOT NULL AND approval_id <> '' AND revoked_at = 0
   UNION ALL SELECT id FROM (SELECT id FROM grants WHERE scope IN ('once','session') AND approval_id IS NOT NULL AND approval_id <> '' AND revoked_at <> 0 ORDER BY revoked_at DESC, created_at DESC, id LIMIT ?)`, recentLimit)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, id := range ids {
			g, err := t.GetGrant(id)
			if err != nil {
				return err
			}
			p, err := t.approvalGrant(*g)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

func (t *Tx) approvalGrant(g Grant) (ApprovalGrant, error) {
	p := ApprovalGrant{Grant: g, State: "live"}
	a, err := t.GetApproval(g.ApprovalID)
	if err != nil {
		return p, err
	}
	p.RequestChannel, err = t.approvalRequestChannel(*a)
	if err != nil {
		return p, err
	}
	session, err := t.GetSession(g.SessionID)
	if err != nil {
		return p, err
	}
	p.SessionCallerClass = string(session.CallerClass)
	if !g.RevokedAt.IsZero() {
		p.State, p.EndReason, p.EndedAt = "invalidated", "historical_terminal", g.RevokedAt
		rows, err := t.tx.Query(`SELECT kind,payload FROM events
   WHERE kind IN ('policy.grant.consumed','policy.grant.revoked','policy.grant.expired','policy.grant.invalidated')
     AND json_valid(payload)
     AND CASE WHEN json_valid(payload) THEN json_extract(payload,'$.grant_id') END = ?
   ORDER BY pos DESC LIMIT 1`, g.ID)
		if err != nil {
			return p, err
		}
		defer rows.Close()
		for rows.Next() {
			var kind, payload string
			if err := rows.Scan(&kind, &payload); err != nil {
				return p, err
			}
			var v struct {
				GrantID string `json:"grant_id"`
				Reason  string `json:"reason"`
			}
			if err := json.Unmarshal([]byte(payload), &v); err != nil {
				return p, err
			}
			if v.GrantID == g.ID {
				p.State = kind[len("policy.grant."):]
				p.EndReason = v.Reason
				break
			}
		}
		if err := rows.Err(); err != nil {
			return p, err
		}
	}
	return p, nil
}

// RevokeApprovalGrant retires one exact approval-bound grant. Binding the grant
// to its immutable approval id prevents a stale UI from revoking a substitute.
func (s *Store) RevokeApprovalGrant(grantID, approvalID string, at time.Time) (ApprovalGrant, error) {
	var out ApprovalGrant
	started := s.now()
	err := s.Update(func(t *Tx) error {
		at = at.Add(s.now().Sub(started))
		g, err := t.GetGrant(grantID)
		if err != nil {
			return err
		}
		if approvalID == "" || g.ApprovalID != approvalID || (g.Scope != ScopeOnce && g.Scope != ScopeSession) {
			return fmt.Errorf("approval_grant_binding_mismatch")
		}
		if err := t.closeApprovalManaged(at, g.SessionID, ""); err != nil {
			return err
		}
		g, err = t.GetGrant(grantID)
		if err != nil {
			return err
		}
		if g.RevokedAt.IsZero() {
			if err := t.endGrant(g, "revoked", "user_revoke", at); err != nil {
				return err
			}
		}
		out, err = t.approvalGrant(*g)
		return err
	})
	return out, err
}

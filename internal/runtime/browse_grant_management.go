package runtime

import (
	"encoding/json"
	"time"
)

// BrowseGrantTarget is an exact immutable retirement identity, not a permission
// request. Session/Project are original provenance, even for broader scopes.
type BrowseGrantTarget struct {
	GrantID   string          `json:"grant_id"`
	SessionID string          `json:"session_id"`
	ProjectID string          `json:"project_id"`
	ProfileID string          `json:"profile_id"`
	Site      string          `json:"site"`
	Scope     GrantScope      `json:"scope"`
	Channel   ApprovalChannel `json:"channel"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
}

type BrowseGrantStatus struct {
	Target                BrowseGrantTarget `json:"target"`
	SessionStatus         string            `json:"session_status"`
	State                 string            `json:"state"`
	RevokedAt             time.Time         `json:"revoked_at"`
	AffectedRunIDs        []string          `json:"affected_run_ids"`
	AffectedRunCount      int               `json:"affected_run_count"`
	AffectedRunsTruncated bool              `json:"affected_runs_truncated"`
}

type BrowseGrantsPage struct {
	Grants           []BrowseGrantStatus `json:"grants"`
	NextAfter        string              `json:"next_after"`
	HasMore          bool                `json:"has_more"`
	UnsupportedCount int                 `json:"unsupported_count"`
}

func browseGrantTarget(g Grant) (BrowseGrantTarget, error) {
	out := BrowseGrantTarget{GrantID: g.ID, SessionID: g.SessionID, ProjectID: g.ProjectID, Scope: g.Scope, Channel: g.Channel, CreatedAt: g.CreatedAt, ExpiresAt: g.ExpiresAt}
	var selector struct {
		V         int    `json:"v"`
		ProfileID string `json:"profile_id"`
		Site      string `json:"site"`
	}
	if json.Unmarshal([]byte(g.Selector), &selector) != nil || selector.V != 1 {
		return out, delegateDenied("invalid_binding")
	}
	out.ProfileID, out.Site = selector.ProfileID, selector.Site
	if err := validateBrowseBinding(out.ProfileID, out.Site); err != nil {
		return out, err
	}
	pin := DelegateGrant{ID: g.ID, Verb: VerbBrowserBrowse, Selector: delegateBrowseSelector(out.ProfileID, out.Site), Scope: g.Scope, SessionID: g.SessionID, ProjectID: g.ProjectID, ExpiresAt: g.ExpiresAt}
	if g.Verb != VerbBrowserBrowse || !delegateGrantMatches(g, pin) || !delegateID(g.ID, "") || !delegateID(g.SessionID, "ses_") || !delegateID(g.ProjectID, "prj_") || !delegateTime(g.CreatedAt, false) || !delegateTime(g.ExpiresAt, true) || (g.Scope != ScopeSession && g.Scope != ScopeProject && g.Scope != ScopeAlways) {
		return out, delegateDenied("grant_binding_mismatch")
	}
	return out, nil
}

// BrowseGrantsStatus discovers exact non-Once human browse authorities without a
// fabricated Run. Raw candidates are paged before decoding; malformed/legacy or
// unrelated grants never become actionable and are counted as unsupported on
// their page, never disguised as an empty authority inventory. Expired/revoked/
// closed remnants stay visible. An empty page may still have a next cursor.
func (s *Store) BrowseGrantsStatus(after string, at time.Time) (BrowseGrantsPage, error) {
	out := BrowseGrantsPage{Grants: []BrowseGrantStatus{}}
	if after != "" && !delegateID(after, "") {
		return out, delegateDenied("invalid_cursor")
	}
	err := s.Update(func(t *Tx) error {
		rows, err := t.tx.Query(`SELECT id FROM grants WHERE verb='browser.browse' AND id>? ORDER BY id LIMIT 101`, after)
		if err != nil {
			return err
		}
		ids := []string{}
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
		out.HasMore = len(ids) > 100
		if out.HasMore {
			ids = ids[:100]
		}
		if out.HasMore {
			out.NextAfter = ids[len(ids)-1]
		}
		for _, id := range ids {
			g, err := t.GetGrant(id)
			if err != nil {
				return err
			}
			target, err := browseGrantTarget(*g)
			if err != nil {
				out.UnsupportedCount++
				continue
			}
			session, err := t.GetSession(g.SessionID)
			if err != nil {
				return err
			}
			if session.ProjectID != g.ProjectID {
				out.UnsupportedCount++
				continue
			}
			ids, count, err := delegateAffectedRuns(t.tx, id, 100)
			if err != nil {
				return err
			}
			state := "active"
			if !g.RevokedAt.IsZero() {
				state = "revoked"
			} else if !g.ExpiresAt.IsZero() && !at.Before(g.ExpiresAt) {
				state = "expired"
			}
			out.Grants = append(out.Grants, BrowseGrantStatus{Target: target, SessionStatus: string(session.Status), State: state, RevokedAt: g.RevokedAt, AffectedRunIDs: ids, AffectedRunCount: count, AffectedRunsTruncated: count > len(ids)})
		}
		return nil
	})
	return out, err
}

// RevokeBrowseGrant compares the complete confirmation and current fanout inside
// the admission transaction. Session closure, expiry and role disablement never
// prevent retirement. Regrant cannot substitute an equivalent GrantID.
func (s *Store) RevokeBrowseGrant(target BrowseGrantTarget, expectedRunIDs []string, at time.Time) (DelegateRevokeResult, error) {
	out := DelegateRevokeResult{GrantID: target.GrantID, AffectedRunIDs: []string{}}
	at = at.UTC().Truncate(time.Millisecond)
	if !delegateTime(at, false) || len(expectedRunIDs) > 100 {
		return out, delegateDenied("invalid_confirmation")
	}
	err := s.Update(func(t *Tx) error {
		g, err := t.GetGrant(target.GrantID)
		if err != nil {
			return err
		}
		actual, err := browseGrantTarget(*g)
		if err != nil {
			return err
		}
		if !actual.CreatedAt.Equal(target.CreatedAt) || !actual.ExpiresAt.Equal(target.ExpiresAt) {
			return delegateDenied("grant_binding_mismatch")
		}
		actual.CreatedAt, actual.ExpiresAt = target.CreatedAt, target.ExpiresAt
		if actual != target {
			return delegateDenied("grant_binding_mismatch")
		}
		session, err := t.GetSession(target.SessionID)
		if err != nil {
			return err
		}
		if session.ProjectID != target.ProjectID {
			return delegateDenied("grant_binding_mismatch")
		}
		ids, count, err := delegateAffectedRuns(t.tx, g.ID, 100)
		if err != nil {
			return err
		}
		if count > 100 {
			return delegateDenied("stale_confirmation")
		}
		// A durable tombstone cannot acquire new admissions. Retrying the same
		// exact target after its previously affected Runs drain is idempotent.
		if g.RevokedAt.IsZero() {
			if len(ids) != len(expectedRunIDs) {
				return delegateDenied("stale_confirmation")
			}
			for i, id := range ids {
				if id != expectedRunIDs[i] {
					return delegateDenied("stale_confirmation")
				}
			}
		}
		return revokeBrowseGrant(t, *g, StreamSession(target.SessionID), target.SessionID, target.ProjectID, "local_ui", "delegate_revoke", at, &out)
	})
	return out, err
}

// Archive is monotonic for exact session browse authority and already-admitted
// role Runs. Reopening metadata cannot resurrect either; broader project/always
// grants remain available to their other Sessions and legacy permissions stay as-is.
func (t *Tx) closeSessionBrowseAuthority(session Session, at time.Time) error {
	rows, err := t.tx.Query(`SELECT id FROM grants WHERE verb='browser.browse' AND scope='session' AND session_id=? AND revoked_at=0`, session.ID)
	if err != nil {
		return err
	}
	grantIDs := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		grantIDs = append(grantIDs, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range grantIDs {
		g, err := t.GetGrant(id)
		if err != nil {
			return err
		}
		if _, err := browseGrantTarget(*g); err != nil {
			continue
		}
		out := DelegateRevokeResult{}
		if err := revokeBrowseGrant(t, *g, StreamSession(session.ID), session.ID, g.ProjectID, "runtime", "session_closed", at, &out); err != nil {
			return err
		}
	}
	rows, err = t.tx.Query(`SELECT id FROM runs WHERE role='browser_executor' AND session_id=? AND status IN ('queued','running') ORDER BY id`, session.ID)
	if err != nil {
		return err
	}
	runIDs := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		runIDs = append(runIDs, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range runIDs {
		r, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if err := requestRunCancel(t, r, at, `{"actor":"runtime","reason":"session_closed"}`); err != nil {
			return err
		}
		t.addSessionCloseRun(id)
	}
	return nil
}

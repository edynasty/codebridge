package runtime

import (
	"time"
)

// ListPolicyRules returns exact verb and universal-verb rules. The caller owns
// selector semantics and deny > allow > ask precedence; this performs no glob.
func (s *Store) ListPolicyRules(verb Verb) ([]PolicyRule, error) {
	rows, err := s.db.Query(`SELECT id,effect,verb,selector,created_at,updated_at FROM policy_rules WHERE verb = ? OR verb = '*' ORDER BY id`, string(verb))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PolicyRule
	for rows.Next() {
		var r PolicyRule
		var created, updated int64
		if err := rows.Scan(&r.ID, &r.Effect, &r.Verb, &r.Selector, &created, &updated); err != nil {
			return nil, err
		}
		r.CreatedAt, r.UpdatedAt = timeFromMS(created), timeFromMS(updated)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ConsumeExactGrant never broadens selectors. Session/once grants belong to
// their minting Session; Project grants may be shared only inside that Project.
func (s *Store) ConsumeExactGrant(verb Verb, selector, sessionID, projectID, runID string, at time.Time) (*Grant, error) {
	var out *Grant
	started := s.now()
	err := s.Update(func(t *Tx) error {
		at = at.Add(s.now().Sub(started))
		if err := t.closeApprovalManaged(at, sessionID, ""); err != nil {
			return err
		}
		open, err := t.admissionSessionOpen(sessionID)
		if err != nil {
			return err
		}
		if !open {
			return nil
		}
		rows, err := t.tx.Query(`SELECT id FROM grants WHERE verb = ? AND selector = ? AND revoked_at = 0
   AND (expires_at = 0 OR expires_at > ?)
   AND `+approvalOncePredicate+`
   AND (run_id IS NULL OR run_id = '' OR run_id = ?)
   AND ((scope IN ('once','session') AND session_id = ?) OR (scope = 'project' AND project_id IS NOT NULL AND project_id <> '' AND project_id = ?) OR scope = 'always')
   ORDER BY CASE scope WHEN 'once' THEN 0 WHEN 'session' THEN 1 WHEN 'project' THEN 2 ELSE 3 END, created_at DESC,id LIMIT 1`, string(verb), selector, ms(at), runID, sessionID, projectID)
		if err != nil {
			return err
		}
		var id string
		if rows.Next() {
			err = rows.Scan(&id)
		}
		iterationErr := rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if iterationErr != nil {
			return iterationErr
		}
		if id == "" {
			return nil
		}
		g, err := t.GetGrant(id)
		if err != nil {
			return err
		}
		if g.Scope == ScopeOnce {
			if err := t.endGrant(g, "consumed", "admission", at); err != nil {
				return err
			}
		}
		out = g
		return nil
	})
	return out, err
}

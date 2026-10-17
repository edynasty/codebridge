package runtime

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ------------------------------------------------------------- browser profiles --

const browserProfileColumns = `id, kind, label, lifecycle, browser_identity, oscrypt_mode, created_ms, last_used_ms, updated_ms`

// ErrBrowserProfileExists guards the bpr_ id namespace.
var ErrBrowserProfileExists = errors.New("runtime: browser profile already exists")

func putBrowserProfile(q querier, p BrowserProfile) error {
	if err := checkID(p.ID, idBrowserProfile); err != nil {
		return err
	}
	if !p.Kind.valid() {
		return fmt.Errorf("runtime: invalid browser profile kind %q", p.Kind)
	}
	if !p.Lifecycle.valid() {
		return fmt.Errorf("runtime: invalid browser profile lifecycle %q", p.Lifecycle)
	}
	if _, err := q.Exec(`INSERT INTO browser_profiles (`+browserProfileColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind = excluded.kind,
			label = excluded.label,
			lifecycle = excluded.lifecycle,
			browser_identity = excluded.browser_identity,
			oscrypt_mode = excluded.oscrypt_mode,
			last_used_ms = excluded.last_used_ms,
			updated_ms = excluded.updated_ms`,
		p.ID, string(p.Kind), p.Label, string(p.Lifecycle), p.BrowserIdentity,
		p.OSCryptMode, ms(p.CreatedAt), ms(p.LastUsedAt), ms(p.UpdatedAt)); err != nil {
		return fmt.Errorf("runtime: put browser profile: %w", err)
	}
	return nil
}

func scanBrowserProfile(row rowScanner) (*BrowserProfile, error) {
	var (
		p                            BrowserProfile
		createdMS, usedMS, updatedMS int64
	)
	if err := row.Scan(&p.ID, &p.Kind, &p.Label, &p.Lifecycle, &p.BrowserIdentity,
		&p.OSCryptMode, &createdMS, &usedMS, &updatedMS); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("runtime: scan browser profile: %w", err)
	}
	if !p.Kind.valid() || !p.Lifecycle.valid() {
		return nil, fmt.Errorf("runtime: invalid browser profile %s (kind %q lifecycle %q)", p.ID, p.Kind, p.Lifecycle)
	}
	p.CreatedAt, p.LastUsedAt, p.UpdatedAt = timeFromMS(createdMS), timeFromMS(usedMS), timeFromMS(updatedMS)
	return &p, nil
}

// browserProfilePayload renders a bounded metadata payload for profile
// lifecycle events on the system stream (design §10): profile_id, kind,
// lifecycle and reason only — never a label, path or browser identity blob.
func browserProfilePayload(p BrowserProfile, reason string) string {
	payload := fmt.Sprintf(
		`{"profile_id":%q,"kind":%q,"lifecycle":%q,"reason":%q}`,
		p.ID, string(p.Kind), string(p.Lifecycle), boundText(reason, 160),
	)
	const maxPayload = 512
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	return payload
}

// CreateBrowserProfile records a new browser profile (lifecycle ready) and
// journals browser.profile.created on the system stream in one transaction.
// The id must be new; a profile is never resurrected after deleted.
func (s *Store) CreateBrowserProfile(spec BrowserProfile) (BrowserProfile, error) {
	if err := checkID(spec.ID, idBrowserProfile); err != nil {
		return BrowserProfile{}, err
	}
	now := time.Now()
	spec.Lifecycle = BrowserProfileReady
	spec.CreatedAt, spec.LastUsedAt, spec.UpdatedAt = now, now, now
	err := s.Update(func(t *Tx) error {
		if existing, err := t.GetBrowserProfile(spec.ID); err == nil && existing != nil {
			return ErrBrowserProfileExists
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := t.PutBrowserProfile(spec); err != nil {
			return err
		}
		_, err := t.AppendEvent(Event{
			Stream:  StreamSystem,
			At:      now,
			Source:  SourceRuntime,
			Kind:    BrowserProfileCreated,
			Payload: browserProfilePayload(spec, "created"),
		})
		return err
	})
	if err != nil {
		return BrowserProfile{}, err
	}
	return spec, nil
}

// GetBrowserProfile returns one profile by id.
func (s *Store) GetBrowserProfile(id string) (*BrowserProfile, error) {
	return getBrowserProfile(s.db, id)
}

// GetBrowserProfile returns one profile by id inside the transaction.
func (t *Tx) GetBrowserProfile(id string) (*BrowserProfile, error) {
	return getBrowserProfile(t.tx, id)
}

func getBrowserProfile(q querier, id string) (*BrowserProfile, error) {
	row := q.QueryRow(`SELECT `+browserProfileColumns+` FROM browser_profiles WHERE id = ?`, id)
	return scanBrowserProfile(row)
}

// PutBrowserProfile stores the profile row inside the caller's transaction.
func (t *Tx) PutBrowserProfile(p BrowserProfile) error { return putBrowserProfile(t.tx, p) }

// TouchBrowserProfile records last use without an event.
func (t *Tx) TouchBrowserProfile(id string, at time.Time) error {
	if _, err := t.tx.Exec(`UPDATE browser_profiles SET last_used_ms = ?, updated_ms = ? WHERE id = ?`,
		ms(at), ms(at), id); err != nil {
		return fmt.Errorf("runtime: touch browser profile: %w", err)
	}
	return nil
}

// putBrowserProfileLifecycle applies one lifecycle transition inside the
// caller's transaction and journals the matching browser.profile.* event on
// the system stream. deleted is sticky.
func (t *Tx) putBrowserProfileLifecycle(p BrowserProfile, lifecycle BrowserProfileLifecycle, reason string, now time.Time) error {
	if p.Lifecycle == BrowserProfileDeleted {
		return nil // sticky
	}
	updated := p
	updated.Lifecycle = lifecycle
	updated.UpdatedAt = now
	if isLegacyBrowserProfileID(p.ID) {
		// Migration creates legacy IDs only as retiring ephemeral profiles.
		// They may finish cleanup, but must never become usable identities.
		if p.Kind != BrowserProfileEphemeral || lifecycle == BrowserProfileReady ||
			(p.Lifecycle != BrowserProfileDeleting && p.Lifecycle != BrowserProfileUnavailable) {
			return fmt.Errorf("runtime: legacy browser profile %q is retirement-only", p.ID)
		}
	} else if err := checkID(p.ID, idBrowserProfile); err != nil {
		return err
	}
	if _, err := t.tx.Exec(`UPDATE browser_profiles SET lifecycle = ?, updated_ms = ? WHERE id = ?`,
		string(lifecycle), ms(now), p.ID); err != nil {
		return fmt.Errorf("runtime: update browser profile lifecycle: %w", err)
	}
	kind := map[BrowserProfileLifecycle]string{
		BrowserProfileDeleting:    "browser.profile.deleting",
		BrowserProfileDeleted:     "browser.profile.deleted",
		BrowserProfileUnavailable: "browser.profile.unavailable",
		BrowserProfileReady:       "browser.profile.created",
	}[lifecycle]
	if kind == "" {
		kind = "browser.profile.unavailable"
	}
	_, err := t.AppendEvent(Event{
		Stream:  StreamSystem,
		At:      now,
		Source:  SourceRuntime,
		Kind:    kind,
		Payload: browserProfilePayload(updated, reason),
	})
	return err
}

// TransitionBrowserProfile moves a profile to a lifecycle state (deleting,
// deleted, unavailable, or back to ready after verified local repair) and
// journals the matching browser.profile.* event on the system stream in one
// transaction. deleted is sticky.
func (s *Store) TransitionBrowserProfile(id string, lifecycle BrowserProfileLifecycle, reason string) (BrowserProfile, error) {
	if !lifecycle.valid() {
		return BrowserProfile{}, fmt.Errorf("runtime: invalid browser profile lifecycle %q", lifecycle)
	}
	var out BrowserProfile
	err := s.Update(func(t *Tx) error {
		profile, err := t.GetBrowserProfile(id)
		if err != nil {
			return err
		}
		now := time.Now()
		if err := t.putBrowserProfileLifecycle(*profile, lifecycle, reason, now); err != nil {
			return err
		}
		updated, err := t.GetBrowserProfile(id)
		if err != nil {
			return err
		}
		out = *updated
		return nil
	})
	if err != nil {
		return BrowserProfile{}, err
	}
	return out, nil
}

// ListBrowserProfiles returns profiles ordered by id. lifecycle "" lists all
// profiles (the visibility view); otherwise only profiles in that lifecycle.
func (s *Store) ListBrowserProfiles(lifecycle BrowserProfileLifecycle) ([]BrowserProfile, error) {
	query := `SELECT ` + browserProfileColumns + ` FROM browser_profiles`
	args := []any{}
	if lifecycle != "" {
		if !lifecycle.valid() {
			return nil, fmt.Errorf("runtime: invalid browser profile lifecycle %q", lifecycle)
		}
		query += ` WHERE lifecycle = ?`
		args = append(args, string(lifecycle))
	}
	query += ` ORDER BY id`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("runtime: list browser profiles: %w", err)
	}
	defer rows.Close()
	var out []BrowserProfile
	for rows.Next() {
		profile, err := scanBrowserProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *profile)
	}
	return out, rows.Err()
}

// ------------------------------------------------ browser grant matching (v2) --

// browserGrantOrder is the SQL preference among matching grants: the least
// destructive scope first (session, project, always) and the destructive
// `once` last, then by creation time and id for determinism.
const browserGrantOrder = `ORDER BY CASE scope
	WHEN 'session' THEN 0 WHEN 'project' THEN 1 WHEN 'always' THEN 2 ELSE 3 END, created_at, id`

// selectBrowserGrants returns the live grants matching verb and any of the
// candidate selectors, applying the Policy scope/attenuation rules (design
// §2): a once- or session-scoped grant must be bound to the requesting
// sessionID (a once admission is one API call of the session whose approval
// minted it — a different session must never spend it); a project-scoped
// grant must carry a nonempty project_id equal to projectID (the requesting
// session's project). always is local-only (the grants CHECK refuses
// remote_human always at creation). The caller validates selector shape;
// a malformed stored selector simply never matches, fail closed.
func selectBrowserGrants(q querier, verb Verb, sessionID, projectID string, selectors []string, at time.Time) ([]Grant, error) {
	if len(selectors) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(selectors))
	args := []any{string(verb)}
	for i, sel := range selectors {
		placeholders[i] = "?"
		args = append(args, sel)
	}
	args = append(args, ms(at), sessionID, projectID, sessionID)
	rows, err := q.Query(`SELECT id, verb, selector, scope, session_id, project_id, run_id,
		approval_id, channel, expires_at, created_at, revoked_at FROM grants
		WHERE verb = ? AND selector IN (`+strings.Join(placeholders, ",")+`) AND revoked_at = 0
		  AND (expires_at = 0 OR expires_at > ?)
          AND `+approvalOncePredicate+`
		  AND (scope NOT IN ('once', 'session') OR session_id = ?)
		  AND (scope <> 'project' OR (project_id IS NOT NULL AND project_id <> '' AND project_id = ?))
		  AND (approval_id IS NULL OR approval_id = '' OR scope NOT IN ('project', 'always') OR EXISTS (
			SELECT 1 FROM sessions origin_session, sessions requesting_session
			WHERE origin_session.id = grants.session_id AND requesting_session.id = ?
			  AND origin_session.caller_class = requesting_session.caller_class))
		`+browserGrantOrder,
		args...)
	if err != nil {
		return nil, fmt.Errorf("runtime: list browser grants: %w", err)
	}
	defer rows.Close()
	var out []Grant
	for rows.Next() {
		var (
			g                               Grant
			sid, pid, rid, aid              sql.NullString
			expiresAt, createdAt, revokedAt int64
		)
		if err := rows.Scan(&g.ID, &g.Verb, &g.Selector, &g.Scope, &sid, &pid, &rid, &aid,
			&g.Channel, &expiresAt, &createdAt, &revokedAt); err != nil {
			return nil, fmt.Errorf("runtime: scan browser grant: %w", err)
		}
		g.SessionID, g.ProjectID = text(sid), text(pid)
		g.RunID, g.ApprovalID = text(rid), text(aid)
		g.ExpiresAt, g.CreatedAt, g.RevokedAt = timeFromMS(expiresAt), timeFromMS(createdAt), timeFromMS(revokedAt)
		out = append(out, g)
	}
	return out, rows.Err()
}

// LiveBrowserGrants returns the live grants matching verb and any candidate
// selector for the requesting session (non-consuming revalidation, used
// before every paused Document request).
func (s *Store) LiveBrowserGrants(verb Verb, sessionID, projectID string, selectors []string, at time.Time) ([]Grant, error) {
	return selectBrowserGrants(s.db, verb, sessionID, projectID, selectors, at)
}

// ConsumeBrowserGrant atomically admits one operation: inside a single
// transaction it selects the best matching live grant for the candidate
// selectors and, when that grant's scope is once, revokes it. A once grant
// can therefore never be consumed twice. It returns a nil grant (nil error)
// when nothing matches.
func (s *Store) ConsumeBrowserGrant(verb Verb, sessionID, projectID string, selectors []string, at time.Time) (*Grant, error) {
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
		grants, err := selectBrowserGrants(t.tx, verb, sessionID, projectID, selectors, at)
		if err != nil {
			return err
		}
		if len(grants) == 0 {
			return nil
		}
		g := grants[0]
		if g.Scope == ScopeOnce {
			if err := t.endGrant(&g, "consumed", "admission", at); err != nil {
				return err
			}
		}
		out = &g
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SessionProject returns the project id of one Session ("" when it has
// none): the attenuation input for project-scoped browser grants (design §2:
// `project` requires a nonempty matching Project).
func (s *Store) SessionProject(sessionID string) (string, error) {
	var project sql.NullString
	err := s.db.QueryRow(`SELECT project_id FROM sessions WHERE id = ?`, sessionID).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("runtime: session project: %w", err)
	}
	return text(project), nil
}

// PolicyMeta returns one policy metadata value ("" when unset).
func (s *Store) PolicyMeta(key string) (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM policy_meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("runtime: policy meta: %w", err)
	}
	return value, nil
}

// BrowserProfileReferenced reports whether any browser session row, live
// browser grant or pending browser approval still references the profile id
// (design §2: an expired or cancelled staged ephemeral id has its staged
// metadata deleted; a still-referenced one is kept). It backs the startup
// sweep that retires orphaned staged ephemeral profiles.
func (s *Store) BrowserProfileReferenced(profileID string) (bool, error) {
	if !strings.HasPrefix(profileID, "bpr_") {
		return true, fmt.Errorf("runtime: profile reference check requires a bpr_ id, got %q", profileID)
	}
	pattern := `%"` + profileID + `"%`
	var referenced bool
	err := s.db.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM browser_sessions WHERE profile_id = ?)
		OR EXISTS(SELECT 1 FROM grants
			WHERE verb LIKE 'browser.%' AND revoked_at = 0
			  AND (expires_at = 0 OR expires_at > ?) AND selector LIKE ?)
		OR EXISTS(SELECT 1 FROM approvals
			WHERE status = 'pending' AND verb LIKE 'browser.%' AND selector LIKE ?)`,
		profileID, ms(time.Now()), pattern, pattern).Scan(&referenced)
	if err != nil {
		return true, fmt.Errorf("runtime: profile reference check: %w", err)
	}
	return referenced, nil
}

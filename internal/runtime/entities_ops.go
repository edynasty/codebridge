package runtime

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// This file holds the entity putters and getters plus their Tx and Store
// wrappers. The querier-level functions are the implementation; a Tx wraps a
// transaction so a caller can compose several writes (and their journal events)
// into one commit, and a Store wrapper is the same write in its own
// transaction.

// orderedText reads one text column of an ordered child table.
func orderedText(q querier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- projects --

func putProject(q querier, p Project) error {
	if err := checkID(p.ID, idProject); err != nil {
		return err
	}
	if p.Status == "" {
		p.Status = ProjectActive
	}
	if p.Status != ProjectActive && p.Status != ProjectArchived {
		return fmt.Errorf("runtime: invalid project status %q", p.Status)
	}
	if _, err := q.Exec(`INSERT INTO projects (id, name, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, status = excluded.status, updated_at = excluded.updated_at`,
		p.ID, p.Name, string(p.Status), ms(p.CreatedAt), ms(p.UpdatedAt)); err != nil {
		return fmt.Errorf("runtime: put project: %w", err)
	}
	if _, err := q.Exec(`DELETE FROM project_roots WHERE project_id = ?`, p.ID); err != nil {
		return fmt.Errorf("runtime: replace project roots: %w", err)
	}
	for i, root := range p.Roots {
		if _, err := q.Exec(`INSERT INTO project_roots (project_id, position, path, writable)
			VALUES (?, ?, ?, ?)`, p.ID, i, root.Path, boolInt(root.Writable)); err != nil {
			return fmt.Errorf("runtime: put project root: %w", err)
		}
	}
	if _, err := q.Exec(`DELETE FROM project_sensitive_paths WHERE project_id = ?`, p.ID); err != nil {
		return fmt.Errorf("runtime: replace project sensitive paths: %w", err)
	}
	for i, pattern := range p.SensitivePaths {
		if _, err := q.Exec(`INSERT INTO project_sensitive_paths (project_id, position, pattern)
			VALUES (?, ?, ?)`, p.ID, i, pattern); err != nil {
			return fmt.Errorf("runtime: put project sensitive path: %w", err)
		}
	}
	return nil
}

func getProject(q querier, id string) (*Project, error) {
	var (
		p                    Project
		createdAt, updatedAt int64
	)
	err := q.QueryRow(`SELECT id, name, status, created_at, updated_at FROM projects WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Status, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: project %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: get project: %w", err)
	}
	p.CreatedAt, p.UpdatedAt = timeFromMS(createdAt), timeFromMS(updatedAt)

	roots, err := q.Query(`SELECT path, writable FROM project_roots WHERE project_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, fmt.Errorf("runtime: read project roots: %w", err)
	}
	defer roots.Close()
	for roots.Next() {
		var (
			root     ProjectRoot
			writable int
		)
		if err := roots.Scan(&root.Path, &writable); err != nil {
			return nil, fmt.Errorf("runtime: read project root: %w", err)
		}
		root.Writable = writable != 0
		p.Roots = append(p.Roots, root)
	}
	if err := roots.Err(); err != nil {
		return nil, fmt.Errorf("runtime: read project roots: %w", err)
	}

	p.SensitivePaths, err = orderedText(q,
		`SELECT pattern FROM project_sensitive_paths WHERE project_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, fmt.Errorf("runtime: read project sensitive paths: %w", err)
	}
	return &p, nil
}

// PutProject stores a Project and its ordered roots and sensitive paths inside
// the caller's transaction, replacing the previous lists.
func (t *Tx) PutProject(p Project) error { return putProject(t.tx, p) }

// GetProject returns one Project with its roots and sensitive paths.
func (t *Tx) GetProject(id string) (*Project, error) { return getProject(t.tx, id) }

// GetProject returns one Project.
func (s *Store) GetProject(id string) (*Project, error) { return getProject(s.db, id) }

// ---------------------------------------------------------------- sessions --

func putSession(q querier, s Session) error {
	if err := checkID(s.ID, idSession); err != nil {
		return err
	}
	result, err := q.Exec(`INSERT INTO sessions
		(id, project_id, title, caller_class, principal_id, external_conversation, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id = excluded.project_id,
			title = excluded.title,
			external_conversation = excluded.external_conversation,
			status = excluded.status,
			updated_at = excluded.updated_at
		WHERE sessions.caller_class = excluded.caller_class
		  AND sessions.principal_id = excluded.principal_id`,
		s.ID, nullText(s.ProjectID), s.Title, string(s.CallerClass), s.PrincipalID, s.ExternalConversation,
		string(s.Status), ms(s.CreatedAt), ms(s.UpdatedAt))
	if err != nil {
		return fmt.Errorf("runtime: put session: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("runtime: put session: %w", err)
	} else if n == 0 {
		return fmt.Errorf("runtime: session caller class and principal are immutable: %s", s.ID)
	}
	return nil
}

func scanSession(row rowScanner) (*Session, error) {
	var (
		s                    Session
		projectID            sql.NullString
		createdAt, updatedAt int64
	)
	if err := row.Scan(&s.ID, &projectID, &s.Title, &s.CallerClass, &s.PrincipalID, &s.ExternalConversation,
		&s.Status, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	s.ProjectID = text(projectID)
	s.CreatedAt, s.UpdatedAt = timeFromMS(createdAt), timeFromMS(updatedAt)
	return &s, nil
}

func getSession(q querier, id string) (*Session, error) {
	session, err := scanSession(q.QueryRow(`SELECT id, project_id, title, caller_class, principal_id,
		external_conversation, status, created_at, updated_at FROM sessions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: session %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: get session: %w", err)
	}
	return session, nil
}

// PutSession stores a Session inside the caller's transaction. CallerClass is
// immutable once inserted; lifecycle and context updates retain that identity.
func (t *Tx) PutSession(s Session) error {
	if err := putSession(t.tx, s); err != nil {
		return err
	}
	if s.Status != SessionOpen {
		at := time.Now().UTC().Truncate(time.Millisecond)
		if err := t.closeApprovalManaged(at, s.ID, "session_closed"); err != nil {
			return err
		}
		return t.closeSessionBrowseAuthority(s, at)
	}
	return nil
}

// GetSession returns one Session.
func (t *Tx) GetSession(id string) (*Session, error) { return getSession(t.tx, id) }

// GetSession returns one Session.
func (s *Store) GetSession(id string) (*Session, error) { return getSession(s.db, id) }

// -------------------------------------------------------- provider sessions --

func putProviderSession(q querier, p ProviderSession) error {
	if err := checkID(p.ID, idProviderSession); err != nil {
		return err
	}
	if _, err := q.Exec(`INSERT INTO provider_sessions
		(id, provider, native_id, locator, project_id, can_resume, can_history, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			provider = excluded.provider,
			native_id = excluded.native_id,
			locator = excluded.locator,
			project_id = excluded.project_id,
			can_resume = excluded.can_resume,
			can_history = excluded.can_history,
			updated_at = excluded.updated_at`,
		p.ID, p.Provider, p.NativeID, p.Locator, nullText(p.ProjectID),
		boolInt(p.CanResume), boolInt(p.CanHistory), ms(p.CreatedAt), ms(p.UpdatedAt)); err != nil {
		return fmt.Errorf("runtime: put provider session: %w", err)
	}
	return nil
}

func getProviderSession(q querier, id string) (*ProviderSession, error) {
	var (
		p                     ProviderSession
		projectID             sql.NullString
		canResume, canHistory int
		createdAt, updatedAt  int64
	)
	err := q.QueryRow(`SELECT id, provider, native_id, locator, project_id, can_resume, can_history,
		created_at, updated_at FROM provider_sessions WHERE id = ?`, id).
		Scan(&p.ID, &p.Provider, &p.NativeID, &p.Locator, &projectID, &canResume, &canHistory,
			&createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: provider session %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("runtime: get provider session: %w", err)
	}
	p.ProjectID = text(projectID)
	p.CanResume, p.CanHistory = canResume != 0, canHistory != 0
	p.CreatedAt, p.UpdatedAt = timeFromMS(createdAt), timeFromMS(updatedAt)
	return &p, nil
}

// PutProviderSession stores a ProviderSession inside the caller's transaction.
func (t *Tx) PutProviderSession(p ProviderSession) error { return putProviderSession(t.tx, p) }

// GetProviderSession returns one ProviderSession.
func (t *Tx) GetProviderSession(id string) (*ProviderSession, error) {
	return getProviderSession(t.tx, id)
}

// GetProviderSession returns one ProviderSession.
func (s *Store) GetProviderSession(id string) (*ProviderSession, error) {
	return getProviderSession(s.db, id)
}

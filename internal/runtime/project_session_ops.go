package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ListProjects returns the durable registry in stable user-facing order.
func (s *Store) ListProjects(includeArchived bool) ([]Project, error) {
	query := `SELECT id FROM projects`
	if !includeArchived {
		query += ` WHERE status = 'active'`
	}
	query += ` ORDER BY lower(name), id LIMIT 500`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("runtime: list projects: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("runtime: list projects: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runtime: list projects: %w", err)
	}
	out := make([]Project, 0, len(ids))
	for _, id := range ids {
		project, err := s.GetProject(id)
		if err != nil {
			return nil, err
		}
		out = append(out, *project)
	}
	return out, nil
}

// ListSessions returns only Sessions owned by callerClass when it is nonempty.
func (s *Store) ListSessions(projectID string, callerClass CallerClass, includeArchived bool) ([]Session, error) {
	query := `SELECT id, project_id, title, caller_class, principal_id, external_conversation, status, created_at, updated_at FROM sessions WHERE 1=1`
	var args []any
	if projectID != "" {
		if err := checkID(projectID, idProject); err != nil {
			return nil, err
		}
		query += ` AND project_id = ?`
		args = append(args, projectID)
	}
	if callerClass != "" {
		query += ` AND caller_class = ?`
		args = append(args, string(callerClass))
	}
	if !includeArchived {
		query += ` AND status = 'open'`
	}
	query += ` ORDER BY updated_at DESC, id DESC LIMIT 500`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("runtime: list sessions: %w", err)
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("runtime: list sessions: %w", err)
		}
		out = append(out, *session)
	}
	return out, rows.Err()
}

func activeWorkCount(tx *sql.Tx, column, id string) (int, error) {
	if column != "project_id" && column != "session_id" {
		return 0, errors.New("runtime: invalid active work scope")
	}
	var runs, computers int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM runs WHERE `+column+` = ? AND status IN ('queued','running')`, id).Scan(&runs); err != nil {
		return 0, err
	}
	computerQuery := `SELECT COUNT(*) FROM computer_sessions WHERE session_id = ? AND state IN ('starting','active')`
	if column == "project_id" {
		computerQuery = `SELECT COUNT(*) FROM computer_sessions c JOIN sessions s ON s.id = c.session_id WHERE s.project_id = ? AND c.state IN ('starting','active')`
	}
	if err := tx.QueryRow(computerQuery, id).Scan(&computers); err != nil {
		return 0, err
	}
	return runs + computers, nil
}

func closeSuspendedComputerSessionsLocked(tx *Tx, column, id string, now time.Time) error {
	if column != "project_id" && column != "session_id" {
		return errors.New("runtime: invalid active work scope")
	}
	query := `SELECT id FROM computer_sessions WHERE session_id = ? AND state = 'suspended' ORDER BY id`
	if column == "project_id" {
		query = `SELECT c.id FROM computer_sessions c JOIN sessions s ON s.id = c.session_id WHERE s.project_id = ? AND c.state = 'suspended' ORDER BY c.id`
	}
	rows, err := tx.tx.Query(query, id)
	if err != nil {
		return err
	}
	var computerIDs []string
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			rows.Close()
			return err
		}
		computerIDs = append(computerIDs, cid)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, cid := range computerIDs {
		comp, err := tx.GetComputerSession(cid)
		if err != nil {
			return err
		}
		if comp.State != ComputerSuspended {
			continue
		}
		updated := *comp
		updated.State = ComputerClosed
		updated.Controller = Controller{Kind: ControllerNone}
		updated.ControllerEpoch++
		updated.HumanHold = true
		updated.UpdatedAt = now
		clearComputerAuthority(&updated)
		if err := tx.PutComputerSession(updated); err != nil {
			return err
		}
		if _, err := tx.AppendEvent(Event{
			Stream:    StreamComputer(cid),
			At:        now,
			SessionID: updated.SessionID,
			Source:    SourceRuntime,
			Kind:      "computer.session.closed",
			Channel:   ExecutionInteractive,
			Payload:   computerBrokerPayload(updated, "closed"),
		}); err != nil {
			return err
		}
	}
	return nil
}

// ListLiveSuspendedComputerSessions returns suspended computer sessions in scope
// belonging to the currently reporting arbiter instance, or nil when archive
// would be refused due to active work or no arbiter is actively reporting.
func (s *Store) ListLiveSuspendedComputerSessions(column, id string) ([]string, error) {
	if column != "project_id" && column != "session_id" {
		return nil, errors.New("runtime: invalid active work scope")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	active, err := activeWorkCount(tx, column, id)
	if err != nil {
		return nil, err
	}
	if active != 0 {
		return nil, nil
	}
	var arbiterInstance string
	var reporting int
	err = tx.QueryRow(`SELECT arbiter_instance, reporting FROM host_state WHERE id = 1`).Scan(&arbiterInstance, &reporting)
	if errors.Is(err, sql.ErrNoRows) || reporting == 0 || arbiterInstance == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	query := `SELECT id FROM computer_sessions WHERE session_id = ? AND state = 'suspended' AND arbiter_instance = ? ORDER BY id`
	if column == "project_id" {
		query = `SELECT c.id FROM computer_sessions c JOIN sessions s ON s.id = c.session_id WHERE s.project_id = ? AND c.state = 'suspended' AND c.arbiter_instance = ? ORDER BY c.id`
	}
	rows, err := tx.Query(query, id, arbiterInstance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var cid string
		if err := rows.Scan(&cid); err != nil {
			return nil, err
		}
		ids = append(ids, cid)
	}
	return ids, rows.Err()
}

// RenameProject changes display metadata only; roots and authority stay fixed.
func (s *Store) RenameProject(ctx context.Context, id, name string) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 {
		return Project{}, errors.New("runtime: invalid project name")
	}
	var out Project
	err := s.UpdateContext(ctx, func(tx *Tx) error {
		project, err := tx.GetProject(id)
		if err != nil {
			return err
		}
		if project.Status != ProjectActive {
			return fmt.Errorf("%w: project archived", ErrRunConflict)
		}
		if project.Name == name {
			out = *project
			return nil
		}
		project.Name, project.UpdatedAt = name, s.now().UTC()
		if err := tx.PutProject(*project); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"project_id": id})
		if _, err := tx.AppendEvent(Event{Stream: StreamSystem, ProjectID: id, Source: SourceRuntime, Kind: "project.renamed", At: project.UpdatedAt, Payload: string(payload)}); err != nil {
			return err
		}
		out = *project
		return nil
	})
	return out, err
}

// ArchiveSession ends an idle Session without deleting its history.
func (s *Store) ArchiveSession(ctx context.Context, id string, owner CallerClass) (Session, error) {
	var out Session
	err := s.UpdateContext(ctx, func(tx *Tx) error {
		session, err := tx.GetSession(id)
		if err != nil {
			return err
		}
		if owner != "" && session.CallerClass != owner {
			return ErrNotFound
		}
		if session.Status == SessionArchived {
			out = *session
			return nil
		}
		active, err := activeWorkCount(tx.tx, "session_id", id)
		if err != nil {
			return err
		}
		if active != 0 {
			return fmt.Errorf("%w: session has active work", ErrRunConflict)
		}
		now := s.now().UTC().Truncate(time.Millisecond)
		if err := closeSuspendedComputerSessionsLocked(tx, "session_id", id, now); err != nil {
			return err
		}
		session.Status, session.UpdatedAt = SessionArchived, now
		if err := tx.PutSession(*session); err != nil {
			return err
		}
		if _, err := tx.AppendEvent(Event{Stream: StreamSession(id), SessionID: id, ProjectID: session.ProjectID, Source: SourceRuntime, Kind: "session.archived", At: session.UpdatedAt, Payload: `{"status":"archived"}`}); err != nil {
			return err
		}
		out = *session
		return nil
	})
	return out, err
}

// ArchiveProject unregisters an idle Project while preserving files and history.
// Every open child Session is archived in the same transaction.
func (s *Store) ArchiveProject(ctx context.Context, id string) (Project, error) {
	var out Project
	err := s.UpdateContext(ctx, func(tx *Tx) error {
		project, err := tx.GetProject(id)
		if err != nil {
			return err
		}
		if project.Status == ProjectArchived {
			out = *project
			return nil
		}
		active, err := activeWorkCount(tx.tx, "project_id", id)
		if err != nil {
			return err
		}
		if active != 0 {
			return fmt.Errorf("%w: project has active work", ErrRunConflict)
		}
		now := s.now().UTC().Truncate(time.Millisecond)
		if err := closeSuspendedComputerSessionsLocked(tx, "project_id", id, now); err != nil {
			return err
		}
		rows, err := tx.tx.Query(`SELECT id FROM sessions WHERE project_id = ? AND status = 'open' ORDER BY id`, id)
		if err != nil {
			return err
		}
		var sessionIDs []string
		for rows.Next() {
			var sessionID string
			if err := rows.Scan(&sessionID); err != nil {
				rows.Close()
				return err
			}
			sessionIDs = append(sessionIDs, sessionID)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, sessionID := range sessionIDs {
			session, err := tx.GetSession(sessionID)
			if err != nil {
				return err
			}
			session.Status, session.UpdatedAt = SessionArchived, now
			if err := tx.PutSession(*session); err != nil {
				return err
			}
		}
		project.Status, project.UpdatedAt = ProjectArchived, now
		if err := tx.PutProject(*project); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"project_id": id, "sessions_archived": len(sessionIDs), "files_deleted": false})
		if _, err := tx.AppendEvent(Event{Stream: StreamSystem, ProjectID: id, Source: SourceRuntime, Kind: "project.archived", At: now, Payload: string(payload)}); err != nil {
			return err
		}
		out = *project
		return nil
	})
	return out, err
}

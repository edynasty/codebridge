package runtime

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// -------------------------------------------------------- browser sessions --

// Browser session journal kinds (stream browser:<id>, channel background).
const (
	BrowserSessionOpened = "browser.session.opened"
	BrowserSessionActive = "browser.session.active"
	BrowserSessionClosed = "browser.session.closed"
	BrowserSessionFailed = "browser.session.failed"
	BrowserPageNavigated = "browser.page.navigated"
)

// ErrBrowserSessionExists guards the bws_ id namespace the same way
// computer sessions guard cmp_.
var ErrBrowserSessionExists = errors.New("runtime: browser session already exists")

const browserSessionColumns = `id, session_id, profile_path, state, pid, created_ms, updated_ms`

func putBrowserSession(q querier, b BrowserSession) error {
	if err := checkID(b.ID, idBrowserSession); err != nil {
		return err
	}
	if !b.State.valid() {
		return fmt.Errorf("runtime: invalid browser session state %q", b.State)
	}
	if _, err := q.Exec(`INSERT INTO browser_sessions (`+browserSessionColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			session_id = excluded.session_id,
			profile_path = excluded.profile_path,
			state = excluded.state,
			pid = excluded.pid,
			updated_ms = excluded.updated_ms`,
		b.ID, b.SessionID, b.ProfilePath, string(b.State), b.PID,
		ms(b.CreatedAt), ms(b.UpdatedAt)); err != nil {
		return fmt.Errorf("runtime: put browser session: %w", err)
	}
	return nil
}

func scanBrowserSession(row rowScanner) (*BrowserSession, error) {
	var (
		b                    BrowserSession
		createdMS, updatedMS int64
	)
	if err := row.Scan(&b.ID, &b.SessionID, &b.ProfilePath, &b.State, &b.PID,
		&createdMS, &updatedMS); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("runtime: scan browser session: %w", err)
	}
	if !b.State.valid() {
		return nil, fmt.Errorf("runtime: invalid browser session state %q on %s", b.State, b.ID)
	}
	b.CreatedAt, b.UpdatedAt = timeFromMS(createdMS), timeFromMS(updatedMS)
	return &b, nil
}

// CreateBrowserSession records a new managed background browser session
// (state starting) and journals browser.session.opened with
// channel = background in one transaction. The id must be new; sessions are
// never resurrected.
func (s *Store) CreateBrowserSession(spec BrowserSession) (BrowserSession, error) {
	if err := checkID(spec.ID, idBrowserSession); err != nil {
		return BrowserSession{}, err
	}
	now := time.Now()
	spec.State = BrowserStarting
	spec.CreatedAt, spec.UpdatedAt = now, now
	err := s.Update(func(t *Tx) error {
		if existing, err := t.GetBrowserSession(spec.ID); err == nil && existing != nil {
			return ErrBrowserSessionExists
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := t.PutBrowserSession(spec); err != nil {
			return err
		}
		_, err := t.AppendEvent(Event{
			Stream:    StreamBrowser(spec.ID),
			At:        now,
			SessionID: spec.SessionID,
			Source:    SourceRuntime,
			Kind:      BrowserSessionOpened,
			Channel:   ExecutionBackground,
			Payload:   browserPayload(spec, "opened"),
		})
		return err
	})
	if err != nil {
		return BrowserSession{}, err
	}
	return spec, nil
}

// UpdateBrowserSessionEngine records the engine attachment: state active with
// the engine pid, and journals browser.session.active with
// channel = background in one transaction. Terminal sessions are refused.
func (s *Store) UpdateBrowserSessionEngine(id string, pid int) (BrowserSession, error) {
	var out BrowserSession
	err := s.Update(func(t *Tx) error {
		session, err := t.GetBrowserSession(id)
		if err != nil {
			return err
		}
		if session.State.Terminal() {
			return fmt.Errorf("runtime: browser session %s is terminal (%s)", id, session.State)
		}
		now := time.Now()
		updated := *session
		updated.State = BrowserActive
		updated.PID = pid
		updated.UpdatedAt = now
		if err := t.PutBrowserSession(updated); err != nil {
			return err
		}
		if _, err := t.AppendEvent(Event{
			Stream:    StreamBrowser(id),
			At:        now,
			SessionID: updated.SessionID,
			Source:    SourceRuntime,
			Kind:      BrowserSessionActive,
			Channel:   ExecutionBackground,
			Payload:   browserPayload(updated, "active"),
		}); err != nil {
			return err
		}
		out = updated
		return nil
	})
	if err != nil {
		return BrowserSession{}, err
	}
	return out, nil
}

// BrowserPageEvent journals one navigation on the browser session stream with
// channel = background. It records only metadata (url and title), never page
// content.
func (s *Store) BrowserPageEvent(id, url, title string) error {
	now := time.Now()
	return s.Update(func(t *Tx) error {
		session, err := t.GetBrowserSession(id)
		if err != nil {
			return err
		}
		_, err = t.AppendEvent(Event{
			Stream:    StreamBrowser(id),
			At:        now,
			SessionID: session.SessionID,
			Source:    SourceRuntime,
			Kind:      BrowserPageNavigated,
			Channel:   ExecutionBackground,
			Payload:   browserPagePayload(url, title),
		})
		return err
	})
}

// TransitionBrowserSession moves the session to a terminal state (closed or
// failed) and journals the matching browser.session.* event with
// channel = background in one transaction. Terminal sessions are sticky.
func (s *Store) TransitionBrowserSession(id string, state BrowserSessionState, reason string) (BrowserSession, error) {
	if state != BrowserClosed && state != BrowserFailed {
		return BrowserSession{}, fmt.Errorf("runtime: terminal browser session state must be closed or failed, got %q", state)
	}
	var out BrowserSession
	err := s.Update(func(t *Tx) error {
		session, err := t.GetBrowserSession(id)
		if err != nil {
			return err
		}
		if session.State.Terminal() {
			out = *session
			return nil
		}
		now := time.Now()
		updated := *session
		updated.State = state
		updated.PID = 0
		updated.UpdatedAt = now
		if err := t.PutBrowserSession(updated); err != nil {
			return err
		}
		kind := BrowserSessionClosed
		note := "closed"
		if state == BrowserFailed {
			kind, note = BrowserSessionFailed, "failed"
		}
		if reason != "" {
			note += ": " + reason
		}
		if _, err := t.AppendEvent(Event{
			Stream:    StreamBrowser(id),
			At:        now,
			SessionID: updated.SessionID,
			Source:    SourceRuntime,
			Kind:      kind,
			Channel:   ExecutionBackground,
			Payload:   browserPayload(updated, note),
		}); err != nil {
			return err
		}
		out = updated
		return nil
	})
	if err != nil {
		return BrowserSession{}, err
	}
	return out, nil
}

// RecoverBrowserSessionsOnStartup implements fail-closed startup recovery: a
// daemon that starts does not trust browser sessions it left behind. Every
// nonterminal browser session becomes failed (reason daemon_restart) and
// journals browser.session.failed with channel = background. The engine
// child is gone by then (daemon death closed the CDP pipe, which exits
// Chrome), so no process cleanup is attempted from a stale pid.
func (s *Store) RecoverBrowserSessionsOnStartup() (int, error) {
	recovered := 0
	err := s.Update(func(t *Tx) error {
		rows, err := t.tx.Query(`SELECT ` + browserSessionColumns + ` FROM browser_sessions
			WHERE state IN ('starting', 'active') ORDER BY id`)
		if err != nil {
			return fmt.Errorf("runtime: list browser sessions for recovery: %w", err)
		}
		var stale []BrowserSession
		for rows.Next() {
			session, err := scanBrowserSession(rows)
			if err != nil {
				rows.Close()
				return err
			}
			stale = append(stale, *session)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		now := time.Now()
		for _, session := range stale {
			updated := session
			updated.State = BrowserFailed
			updated.PID = 0
			updated.UpdatedAt = now
			if err := t.PutBrowserSession(updated); err != nil {
				return err
			}
			if _, err := t.AppendEvent(Event{
				Stream:    StreamBrowser(session.ID),
				At:        now,
				SessionID: session.SessionID,
				Source:    SourceRuntime,
				Kind:      BrowserSessionFailed,
				Channel:   ExecutionBackground,
				Payload:   browserPayload(updated, "failed: daemon_restart"),
			}); err != nil {
				return err
			}
			recovered++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return recovered, nil
}

// ListBrowserSessions returns browser sessions ordered by id. terminal=false
// returns only nonterminal sessions (the "what is running" view).
func (s *Store) ListBrowserSessions(terminal bool) ([]BrowserSession, error) {
	query := `SELECT ` + browserSessionColumns + ` FROM browser_sessions`
	if !terminal {
		query += ` WHERE state IN ('starting', 'active')`
	}
	query += ` ORDER BY id`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("runtime: list browser sessions: %w", err)
	}
	defer rows.Close()
	var out []BrowserSession
	for rows.Next() {
		session, err := scanBrowserSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *session)
	}
	return out, rows.Err()
}

// ListNonTerminalComputerSessions returns the nonterminal ComputerSessions
// ordered by id: the Client's "who controls the desktop" view. getComputerSession
// is reused row-by-row because its column list and child-table joins are the
// single codec; the page is bounded by construction (nonterminal sessions are
// few and each holds desktop state).
func (s *Store) ListNonTerminalComputerSessions() ([]ComputerSession, error) {
	rows, err := s.db.Query(`SELECT id FROM computer_sessions
		WHERE state IN ('starting', 'active', 'suspended') ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list computer sessions: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := make([]ComputerSession, 0, len(ids))
	for _, id := range ids {
		session, err := getComputerSession(s.db, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *session)
	}
	return out, nil
}

func (t *Tx) PutBrowserSession(b BrowserSession) error { return putBrowserSession(t.tx, b) }

func (t *Tx) GetBrowserSession(id string) (*BrowserSession, error) {
	return getBrowserSession(t.tx, id)
}

func (s *Store) GetBrowserSession(id string) (*BrowserSession, error) {
	return getBrowserSession(s.db, id)
}

func getBrowserSession(q querier, id string) (*BrowserSession, error) {
	row := q.QueryRow(`SELECT `+browserSessionColumns+` FROM browser_sessions WHERE id = ?`, id)
	return scanBrowserSession(row)
}

// browserPayload renders a bounded metadata payload for browser lifecycle
// events, metadata-only like computerBrokerPayload.
func browserPayload(b BrowserSession, note string) string {
	payload := fmt.Sprintf(`{"action":%q,"state":%q,"pid":%d}`,
		note, b.State, b.PID)
	const maxPayload = 512
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	return payload
}

// boundText truncates a journaled string from the tail, keeping it printable.
func boundText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

// browserPagePayload renders one navigation event's metadata. Page content is
// never journaled; title is bounded.
func browserPagePayload(url, title string) string {
	const maxEach = 256
	payload := fmt.Sprintf(`{"url":%q,"title":%q}`,
		boundText(url, maxEach), boundText(title, maxEach))
	const maxPayload = 512
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	return payload
}

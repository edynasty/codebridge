package runtime

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// -------------------------------------------------------- browser sessions --

// Browser session journal kinds (stream browser:<id>, channel background).
const (
	BrowserSessionOpened       = "browser.session.opened"
	BrowserSessionActive       = "browser.session.active"
	BrowserSessionAuthRequired = "browser.session.auth_required"
	BrowserSessionLogin        = "browser.session.login"
	BrowserSessionClosing      = "browser.session.closing"
	BrowserSessionClosed       = "browser.session.closed"
	BrowserSessionFailed       = "browser.session.failed"
	BrowserPageNavigated       = "browser.page.navigated"
	BrowserAction              = "browser.action"
)

// Browser profile journal kinds (stream system, source runtime). Payloads
// carry profile_id, kind, lifecycle and a bounded reason only — never labels,
// paths or any page-derived content (design §10).
const (
	BrowserProfileCreated = "browser.profile.created"
)

// ErrBrowserSessionExists guards the bws_ id namespace the same way
// computer sessions guard cmp_.
var ErrBrowserSessionExists = errors.New("runtime: browser session already exists")

// ErrProfileBusy reports the one-nonterminal-owner rule: another nonterminal
// session already owns the profile (design §8).
var ErrProfileBusy = errors.New("runtime: profile is owned by another nonterminal browser session")

// ErrProfileNotReady reports a profile whose lifecycle cannot serve a launch
// (deleting, deleted or unavailable).
var ErrProfileNotReady = errors.New("runtime: browser profile is not ready")

const browserSessionColumns = `id, session_id, profile_id, owner, run_id, profile_path, state, reason, engine_epoch, pid, created_ms, updated_ms`

func putBrowserSession(q querier, b BrowserSession) error {
	if err := checkID(b.ID, idBrowserSession); err != nil {
		return err
	}
	if !b.State.valid() {
		return fmt.Errorf("runtime: invalid browser session state %q", b.State)
	}
	if _, err := q.Exec(`INSERT INTO browser_sessions (`+browserSessionColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			session_id = excluded.session_id,
			profile_id = excluded.profile_id,
			owner = excluded.owner,
			run_id = excluded.run_id,
			profile_path = excluded.profile_path,
			state = excluded.state,
			reason = excluded.reason,
			engine_epoch = excluded.engine_epoch,
			pid = excluded.pid,
			updated_ms = excluded.updated_ms`,
		b.ID, b.SessionID, nullText(b.ProfileID), b.Owner, nullText(b.RunID),
		b.ProfilePath, string(b.State), b.Reason, b.EngineEpoch, b.PID,
		ms(b.CreatedAt), ms(b.UpdatedAt)); err != nil {
		if isProfileOwnerConflict(err) {
			return ErrProfileBusy
		}
		return fmt.Errorf("runtime: put browser session: %w", err)
	}
	return nil
}

// isProfileOwnerConflict reports whether err is the partial unique index
// idx_browser_sessions_profile_owner rejecting a second nonterminal owner.
func isProfileOwnerConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "idx_browser_sessions_profile_owner") ||
		strings.Contains(msg, "UNIQUE constraint failed: browser_sessions.profile_id")
}

func scanBrowserSession(row rowScanner) (*BrowserSession, error) {
	var (
		b                    BrowserSession
		profileID, runID     sql.NullString
		createdMS, updatedMS int64
	)
	if err := row.Scan(&b.ID, &b.SessionID, &profileID, &b.Owner, &runID, &b.ProfilePath,
		&b.State, &b.Reason, &b.EngineEpoch, &b.PID, &createdMS, &updatedMS); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("runtime: scan browser session: %w", err)
	}
	if !b.State.valid() {
		return nil, fmt.Errorf("runtime: invalid browser session state %q on %s", b.State, b.ID)
	}
	b.ProfileID, b.RunID = text(profileID), text(runID)
	b.CreatedAt, b.UpdatedAt = timeFromMS(createdMS), timeFromMS(updatedMS)
	return &b, nil
}

// CreateBrowserSession records a new managed background browser session
// (state starting) and journals browser.session.opened with
// channel = background in one transaction. The id must be new; sessions are
// never resurrected. The profile must exist and be ready, and the insert
// atomically reserves it: the partial unique index idx_browser_sessions_profile_owner
// refuses a second nonterminal owner with ErrProfileBusy before any engine
// exists (design §8).
func (s *Store) CreateBrowserSession(spec BrowserSession) (BrowserSession, error) {
	if err := checkID(spec.ID, idBrowserSession); err != nil {
		return BrowserSession{}, err
	}
	if spec.ProfileID == "" {
		return BrowserSession{}, fmt.Errorf("runtime: browser session %s has no profile", spec.ID)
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
		profile, err := t.GetBrowserProfile(spec.ProfileID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return fmt.Errorf("%w: %s", ErrProfileNotReady, spec.ProfileID)
			}
			return err
		}
		if profile.Lifecycle != BrowserProfileReady {
			return fmt.Errorf("%w: %s is %s", ErrProfileNotReady, spec.ProfileID, profile.Lifecycle)
		}
		if err := t.PutBrowserSession(spec); err != nil {
			return err
		}
		if err := t.TouchBrowserProfile(spec.ProfileID, now); err != nil {
			return err
		}
		_, err = t.AppendEvent(Event{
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
		// Resume is a new attachment, not just a state label. Persist its PID
		// with the existing epoch/reason transition in this same transaction.
		if session.State == BrowserStarting && session.Reason == "human_window_closed" {
			updated.EngineEpoch++
			updated.Reason = "headless_resumed"
		}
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
// channel = background. It records only the canonical BrowserSite metadata:
// no title and no URL path/query/fragment ever enter the journal (design §10).
func (s *Store) BrowserPageEvent(id, site string) error {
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
			Payload:   browserPagePayload(site),
		})
		return err
	})
}

// BrowserOperationEvent journals one admitted operation's phase on the
// browser session stream (design §10: browser.action events carry
// operation_id, index, kind, observation_id, credential_id if applicable,
// origin and phase with effect codes — never observation content, refs,
// typed strings, page text or credentials). phase is started|completed|
// unknown. credentialID is "" for every action except secure_fill, whose
// cited credential id is metadata (never its secret material).
func (s *Store) BrowserOperationEvent(id, operationID, actionKind, observationID, credentialID, origin, phase string, index int, effects []string) error {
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
			Kind:      BrowserAction,
			Channel:   ExecutionBackground,
			Payload:   browserActionPayload(operationID, actionKind, observationID, credentialID, origin, phase, index, effects),
		})
		return err
	})
}

// browserActionPayload renders the bounded browser.action metadata. All
// fields are daemon ids/kinds or the canonical origin — never page-derived
// strings. credential_id appears only when nonempty (secure_fill).
func browserActionPayload(operationID, actionKind, observationID, credentialID, origin, phase string, index int, effects []string) string {
	if len(effects) > 8 {
		effects = effects[:8]
	}
	cred := ""
	if credentialID != "" {
		cred = `,"credential_id":` + quoteJSON(boundText(credentialID, 64))
	}
	payload := fmt.Sprintf(
		`{"operation_id":%q,"index":%d,"kind":%q,"observation_id":%q%s,"origin":%q,"phase":%q,"effects":[%s]}`,
		boundText(operationID, 64), index, boundText(actionKind, 32), boundText(observationID, 64),
		cred, boundText(origin, 512), boundText(phase, 32), quoteList(effects),
	)
	const maxPayload = 1024
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	return payload
}

// quoteList renders a bounded JSON string array.
func quoteList(items []string) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, fmt.Sprintf("%q", boundText(it, 48)))
	}
	return strings.Join(parts, ",")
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
		updated.Reason = reason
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

// UpdateBrowserSessionState performs one NONTERMINAL transition of the §9
// state machine (auth_required, login, closing or back to starting/active)
// and journals the matching browser.session.* event. Terminal states are
// refused: they are sticky and reached only through TransitionBrowserSession.
func (s *Store) UpdateBrowserSessionState(id string, state BrowserSessionState, reason string) (BrowserSession, error) {
	if state.Terminal() {
		return BrowserSession{}, fmt.Errorf("runtime: nonterminal browser session state required, got %q", state)
	}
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
		updated.State = state
		updated.Reason = reason
		updated.UpdatedAt = now
		if state == BrowserActive && session.State == BrowserStarting {
			updated.EngineEpoch++
		}
		if err := t.PutBrowserSession(updated); err != nil {
			return err
		}
		var kind, note string
		switch state {
		case BrowserAuthRequired:
			kind, note = BrowserSessionAuthRequired, "auth_required"
		case BrowserLogin:
			kind, note = BrowserSessionLogin, "login"
		case BrowserClosing:
			kind, note = BrowserSessionClosing, "closing"
		case BrowserActive:
			kind, note = BrowserSessionActive, "active"
		default:
			kind, note = BrowserSessionOpened, "starting"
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
// Chrome), so no process cleanup is attempted from a stale pid — a pid is
// never identity. Ephemeral profiles owned by the recovered sessions are
// marked deleting in the same transaction so the daemon's restart sweep can
// remove their directories once processes have exited; a named profile is
// never deleted by session lifecycle (design §8).
func (s *Store) RecoverBrowserSessionsOnStartup() (int, error) {
	recovered := 0
	err := s.Update(func(t *Tx) error {
		rows, err := t.tx.Query(`SELECT ` + browserSessionColumns + ` FROM browser_sessions
			WHERE state IN ` + browserNonterminalStates + ` ORDER BY id`)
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
			updated.Reason = "daemon_restart"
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
			// Only the owned ephemeral profile is scheduled for deletion; a
			// named profile survives its session (design §8).
			if session.ProfileID != "" {
				profile, err := t.GetBrowserProfile(session.ProfileID)
				if err != nil {
					if errors.Is(err, ErrNotFound) {
						continue
					}
					return err
				}
				if profile.Kind == BrowserProfileEphemeral && profile.Lifecycle == BrowserProfileReady {
					if err := t.putBrowserProfileLifecycle(*profile, BrowserProfileDeleting, "daemon_restart", now); err != nil {
						return err
					}
				}
			}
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
		query += ` WHERE state IN ` + browserNonterminalStates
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
// events, metadata-only like computerBrokerPayload. It never carries a
// profile path, label or any page-derived content.
func browserPayload(b BrowserSession, note string) string {
	payload := fmt.Sprintf(
		`{"browser_session_id":%q,"state":%q,"note":%q,"profile_id":%q,"reason":%q,"engine_epoch":%d}`,
		b.ID, string(b.State), boundText(note, 160), b.ProfileID, boundText(b.Reason, 160), b.EngineEpoch,
	)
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
	return strings.ToValidUTF8(s[:max], "")
}

// browserPagePayload renders one navigation event's metadata: only the
// canonical BrowserSite, never a title, URL path, query or fragment (design
// §10).
func browserPagePayload(site string) string {
	payload := fmt.Sprintf(`{"site":%q}`, boundText(site, 512))
	const maxPayload = 512
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	return payload
}

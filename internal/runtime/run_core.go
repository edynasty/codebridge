package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
	"unicode/utf8"
)

const MaxRunTaskBytes = 65536
const MaxRunOutputBytes = 65536
const MaxRunRawBytes = 65536
const maxRawStoreBytes = 16 * 1024 * 1024
const maxRawStoreRecords = 4096

var ErrRunConflict = errors.New("runtime: run conflict")
var ErrIdempotencyConflict = errors.New("runtime: idempotency request mismatch")

func runEvent(t *Tx, r *Run, kind string, at time.Time, payload string, rawRef string) error {
	ev, err := t.AppendEvent(Event{Stream: StreamRun(r.ID), At: at, SessionID: r.SessionID,
		ProjectID: r.ProjectID, Source: SourceRuntime, Kind: kind, Payload: payload, RawRef: rawRef})
	if err == nil {
		r.LastSeq = ev.Seq
	}
	return err
}

// LookupRun scopes keys to the durable Session; a key never authorizes a Run.
func (s *Store) LookupRun(sessionID, key string) (*Run, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	r, err := scanRun(s.db.QueryRow(`SELECT `+runColumns+` FROM runs WHERE session_id = ? AND idempotency_key = ?`, sessionID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// AdmitRun atomically reserves native ownership including queued Runs. Replays
// never write another event or allocate another execution.
func (s *Store) AdmitRun(r Run) (Run, bool, error) {
	var replay bool
	err := s.Update(func(t *Tx) error {
		if r.IdempotencyKey != "" {
			existing, err := scanRun(t.tx.QueryRow(`SELECT `+runColumns+` FROM runs WHERE session_id = ? AND idempotency_key = ?`, r.SessionID, r.IdempotencyKey))
			if err == nil {
				if existing.RequestFingerprint != r.RequestFingerprint {
					return ErrIdempotencyConflict
				}
				r, replay = *existing, true
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if r.Role == "browser_executor" {
			if err := checkDelegateRunAdmission(t, r, s.now()); err != nil {
				return err
			}
		}
		session, err := t.GetSession(r.SessionID)
		if err != nil {
			return err
		}
		if session.Status != SessionOpen || session.ProjectID != r.ProjectID {
			return fmt.Errorf("%w: session/project", ErrRunConflict)
		}
		if r.ContinuesRunID != "" {
			previous, err := t.GetRun(r.ContinuesRunID)
			if err != nil {
				return err
			}
			if !previous.Status.Terminal() || previous.SessionID != r.SessionID || previous.ProjectID != r.ProjectID || previous.Provider != r.Provider || previous.ProviderSessionID == "" || previous.AuthorityDescriptor != r.AuthorityDescriptor || (previous.Root != "" && previous.Root != r.Root) {
				return fmt.Errorf("%w: continuation scope or state", ErrRunConflict)
			}
			native, err := t.GetProviderSession(previous.ProviderSessionID)
			if err != nil {
				return err
			}
			if native.Provider != r.Provider || native.ProjectID != r.ProjectID || !native.CanResume || native.NativeID == "" {
				return fmt.Errorf("%w: native session cannot resume", ErrRunConflict)
			}
			r.ProviderSessionID = native.ID
			var active int
			if err := t.tx.QueryRow(`SELECT COUNT(*) FROM runs WHERE provider_session_id = ? AND status IN ('queued','running')`, native.ID).Scan(&active); err != nil {
				return err
			}
			if active != 0 {
				return fmt.Errorf("%w: native conversation active", ErrRunConflict)
			}
		}
		if r.Status != RunQueued {
			return ErrIllegalTransition
		}
		if err := t.PutRun(r); err != nil {
			return err
		}
		return runEvent(t, &r, "run.queued", r.CreatedAt, `{}`, "")
	})
	return r, replay, err
}

func (s *Store) ListRuns(sessionID string, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(`SELECT `+runColumns+` FROM runs WHERE (? = '' OR session_id = ?) ORDER BY created_at DESC, id DESC LIMIT ?`, sessionID, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// ActiveRuns is bounded in pages internally but returns all recovery candidates.
func (s *Store) ActiveRuns() ([]Run, error) {
	rows, err := s.db.Query(`SELECT ` + runColumns + ` FROM runs WHERE status IN ('queued','running') ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) BeginRun(id string, deadline time.Time, at time.Time) (Run, error) {
	var r Run
	err := s.Update(func(t *Tx) error {
		current, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if !canTransition(current.Status, RunRunning) {
			return ErrIllegalTransition
		}
		current.Status, current.StartedAt, current.Deadline = RunRunning, at, deadline
		if err := t.PutRun(*current); err != nil {
			return err
		}
		if err := runEvent(t, current, "run.running", at, `{}`, ""); err != nil {
			return err
		}
		r = *current
		return nil
	})
	return r, err
}

func (s *Store) SetRunProcess(id string, pid int, started time.Time, group int) error {
	return s.Update(func(t *Tx) error {
		r, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if r.Status != RunRunning {
			return ErrIllegalTransition
		}
		r.ProcessPID, r.ProcessStartedAt, r.ProcessGroupID = pid, started, group
		if err := t.PutRun(*r); err != nil {
			return err
		}
		return runEvent(t, r, "run.process_bound", time.Now(), `{}`, "")
	})
}

// BindRunProviderSession checks both native identity and durable owner scope.
// A native conversation may not migrate across Projects or Sessions.
func (s *Store) BindRunProviderSession(id string, p ProviderSession) error {
	return s.Update(func(t *Tx) error {
		r, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if r.Status != RunRunning || p.Provider != r.Provider || p.NativeID == "" || len(p.NativeID) > 1024 || len(p.Locator) > 4096 || p.ProjectID != r.ProjectID {
			return ErrRunConflict
		}
		var existingID string
		err = t.tx.QueryRow(`SELECT id FROM provider_sessions WHERE provider = ? AND native_id = ?`, p.Provider, p.NativeID).Scan(&existingID)
		if err == nil {
			existing, err := t.GetProviderSession(existingID)
			if err != nil {
				return err
			}
			if existing.ProjectID != r.ProjectID {
				return ErrRunConflict
			}
			var foreign, active int
			if err := t.tx.QueryRow(`SELECT COUNT(*) FROM runs WHERE provider_session_id = ? AND session_id <> ?`, existingID, r.SessionID).Scan(&foreign); err != nil {
				return err
			}
			if err := t.tx.QueryRow(`SELECT COUNT(*) FROM runs WHERE provider_session_id = ? AND id <> ? AND status IN ('queued','running')`, existingID, id).Scan(&active); err != nil {
				return err
			}
			if foreign != 0 || active != 0 {
				return ErrRunConflict
			}
			p.ID, p.CreatedAt = existing.ID, existing.CreatedAt
			if p.Locator == "" {
				p.Locator = existing.Locator
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if r.ProviderSessionID != "" && r.ProviderSessionID != p.ID {
			return ErrRunConflict
		}
		if err := t.PutProviderSession(p); err != nil {
			return err
		}
		r.ProviderSessionID = p.ID
		if err := t.PutRun(*r); err != nil {
			return err
		}
		return runEvent(t, r, "run.provider_session_bound", p.UpdatedAt, `{}`, "")
	})
}

func (s *Store) RequestRunCancel(id string, at time.Time) (Run, error) {
	var out Run
	err := s.Update(func(t *Tx) error {
		r, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if err := requestRunCancel(t, r, at, `{}`); err != nil {
			return err
		}
		out = *r
		return nil
	})
	return out, err
}

// requestRunCancel is shared by ordinary cancellation and atomic operator
// revoke fanout; it never opens a nested transaction or signals a Manager.
func requestRunCancel(t *Tx, r *Run, at time.Time, payload string) error {
	if r.Status.Terminal() || !r.CancelRequestedAt.IsZero() {
		return nil
	}
	r.CancelRequestedAt = at
	if err := t.PutRun(*r); err != nil {
		return err
	}
	return runEvent(t, r, "run.cancel_requested", at, payload, "")
}

// FinishRun commits bounded result and lifecycle together. Queued interruption
// is restricted to explicit recovery/shutdown, not added to ordinary transitions.
func (s *Store) FinishRun(id string, status RunStatus, result RunResult, category string, at time.Time, interruptQueued bool) (Run, error) {
	var out Run
	err := s.Update(func(t *Tx) error {
		r, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if r.Status.Terminal() {
			out = *r
			return nil
		}
		// A signed operator revoke can commit while execution is finishing.
		// Durable cancellation wins that race without changing ordinary Runs.
		if r.Role == "browser_executor" && !r.CancelRequestedAt.IsZero() && status != RunInterrupted {
			status, category = RunCancelled, ""
		}
		if !status.Terminal() || (!canTransition(r.Status, status) && !(interruptQueued && r.Status == RunQueued && status == RunInterrupted)) {
			return ErrIllegalTransition
		}
		result.Output = BoundRunText(result.Output, MaxRunOutputBytes)
		r.Status, r.Result, r.ErrorCategory, r.FinishedAt = status, result, BoundRunText(category, 128), at
		if err := t.PutRun(*r); err != nil {
			return err
		}
		payload, _ := json.Marshal(struct {
			Bytes     int64  `json:"output_bytes"`
			Truncated bool   `json:"truncated"`
			Category  string `json:"error_category,omitempty"`
		}{result.OutputBytes, result.Truncated, r.ErrorCategory})
		if err := runEvent(t, r, "run."+string(status), at, string(payload), ""); err != nil {
			return err
		}
		out = *r
		return nil
	})
	return out, err
}

// BoundRunText keeps valid UTF-8 and a hard byte bound.
func BoundRunText(s string, max int) string {
	if len(s) > max {
		s = s[:max]
	}
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// RecordRunEvent journals metadata only. The caller supplies normalized kind,
// content byte count and tool/turn identifiers, never task/output/thinking text.
func (s *Store) RecordRunEvent(id, kind, turn, tool string, bytes int, raw []byte, hidden bool) error {
	if hidden {
		return nil
	} // Hidden reasoning has neither journal nor local raw copy.
	return s.Update(func(t *Tx) error {
		r, err := t.GetRun(id)
		if err != nil {
			return err
		}
		if r.Status != RunRunning {
			return ErrIllegalTransition
		}
		at := time.Now()
		ref := ""
		if len(raw) != 0 {
			if len(raw) > MaxRunRawBytes {
				raw = raw[:MaxRunRawBytes]
			}
			res, err := t.tx.Exec(`INSERT INTO run_raw_records(run_id,at_ms,data) VALUES(?,?,?)`, id, ms(at), raw)
			if err != nil {
				return err
			}
			rawID, err := res.LastInsertId()
			if err != nil {
				return err
			}
			ref = "local:run_raw:" + strconv.FormatInt(rawID, 10)
			if err := pruneRunRaw(t.tx, at); err != nil {
				return err
			}
		}
		if hidden {
			return nil
		}
		payload, _ := json.Marshal(struct {
			Kind  string `json:"kind"`
			Bytes int    `json:"content_bytes"`
			Tool  string `json:"tool,omitempty"`
		}{BoundRunText(kind, 64), bytes, BoundRunText(tool, 128)})
		ev, err := t.AppendEvent(Event{Stream: StreamRun(id), At: at, SessionID: r.SessionID, ProjectID: r.ProjectID, Source: SourceRuntime,
			Kind: "run.provider_event", TurnRef: BoundRunText(turn, 128), Payload: string(payload), RawRef: ref})
		if err == nil {
			r.LastSeq = ev.Seq
		}
		return err
	})
}

func pruneRunRaw(q querier, at time.Time) error {
	if _, err := q.Exec(`DELETE FROM run_raw_records WHERE at_ms < ? OR id NOT IN (SELECT id FROM run_raw_records ORDER BY id DESC LIMIT ?)`, ms(at.Add(-7*24*time.Hour)), maxRawStoreRecords); err != nil {
		return err
	}
	// Keep the newest suffix whose cumulative bytes fit the global local budget.
	_, err := q.Exec(`DELETE FROM run_raw_records WHERE id IN (SELECT id FROM (SELECT id, SUM(length(data)) OVER (ORDER BY id DESC) AS retained FROM run_raw_records) WHERE retained > ?)`, maxRawStoreBytes)
	return err
}

func (s *Store) PruneRunRaw(at time.Time) error {
	return s.Update(func(t *Tx) error { return pruneRunRaw(t.tx, at) })
}

// ReadRunRaw is explicitly local-only. No daemon/MCP replay endpoint calls it.
func (s *Store) ReadRunRaw(id int64) ([]byte, error) {
	var b []byte
	err := s.db.QueryRow(`SELECT data FROM run_raw_records WHERE id = ?`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return b, err
}

package runtime

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CompletionEventsArgs is a journal cursor, not an execution or watch grant.
// A nil AfterPos bootstraps at the current head without returning history.
type CompletionEventsArgs struct {
	StoreID  string `json:"store_id,omitempty"`
	AfterPos *int64 `json:"after_pos,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// CompletionEvent deliberately excludes every task, output, provider and token field.
type CompletionEvent struct {
	NotificationID string    `json:"notification_id"`
	Pos            int64     `json:"pos"`
	RunID          string    `json:"run_id"`
	SessionID      string    `json:"session_id"`
	ProjectID      string    `json:"project_id"`
	Status         string    `json:"status"`
	At             time.Time `json:"at"`
}

type CompletionEventsDetail struct {
	RuntimeViewVersion int               `json:"runtime_view_version"`
	StoreID            string            `json:"store_id"`
	ServerTime         time.Time         `json:"server_time"`
	HeadPos            int64             `json:"head_pos"`
	NextPos            int64             `json:"next_pos"`
	HasMore            bool              `json:"has_more"`
	Events             []CompletionEvent `json:"events"`
}

var (
	ErrCompletionCursor = errors.New("runtime: invalid completion cursor")
	ErrCompletionStore  = errors.New("runtime: completion store identity mismatch")
	ErrCompletionRead   = errors.New("runtime: completion snapshot unavailable")
	ErrCompletionBusy   = errors.New("runtime: completion snapshot busy")
)

func isTransientCompletionSQLiteErr(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return true
	}
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "database table is locked")
}

func completionReadErr(ctx context.Context, err error) error {
	if isTransientCompletionSQLiteErr(ctx, err) {
		return fmt.Errorf("%w: %w", ErrCompletionRead, ErrCompletionBusy)
	}
	return ErrCompletionRead
}

const (
	CompletionMaxEvents = 200
	// Bound global page rows, not just matching terminal events. A page may
	// contain no events while still advancing over unrelated/foreign rows.
	completionScanRows = 1000
)

func completionID(id, prefix string) bool {
	if len(id) <= len(prefix) || len(id) > 256 || !strings.HasPrefix(id, prefix) {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// CompletionEvents reads identity, head, Run state and a bounded journal page in
// one read-only transaction. It never reads event payloads or mutates any row.
// An error discards the entire snapshot; callers must not advance a stale cursor.
func (s *Store) CompletionEvents(ctx context.Context, in CompletionEventsArgs, redact func(string) string) (CompletionEventsDetail, error) {
	fail := func(err error) (CompletionEventsDetail, error) { return CompletionEventsDetail{}, err }
	limit := in.Limit
	if limit == 0 {
		limit = CompletionMaxEvents
	}
	if limit < 1 || limit > CompletionMaxEvents || len(in.StoreID) > 256 || (in.AfterPos != nil && *in.AfterPos < 0) {
		return fail(ErrCompletionCursor)
	}
	if s == nil || s.db == nil {
		return fail(ErrCompletionRead)
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fail(completionReadErr(ctx, err))
	}
	defer tx.Rollback()
	out := CompletionEventsDetail{RuntimeViewVersion: 1, ServerTime: time.Now().UTC(), Events: []CompletionEvent{}}
	if err := tx.QueryRowContext(ctx, `SELECT substr(value,1,257), (SELECT COALESCE(MAX(pos),0) FROM events) FROM store_meta WHERE key='install_id'`).Scan(&out.StoreID, &out.HeadPos); err != nil {
		return fail(completionReadErr(ctx, err))
	}
	decoded, err := hex.DecodeString(out.StoreID)
	if err != nil || len(decoded) != 16 || len(out.StoreID) != 32 || out.HeadPos < 0 || (redact != nil && redact(out.StoreID) != out.StoreID) {
		return fail(ErrCompletionRead)
	}
	if (in.StoreID != "" && in.StoreID != out.StoreID) || (in.AfterPos != nil && in.StoreID == "") {
		return fail(ErrCompletionStore)
	}
	if in.AfterPos == nil {
		out.NextPos = out.HeadPos
	} else {
		if *in.AfterPos > out.HeadPos {
			return fail(ErrCompletionCursor)
		}
		out.NextPos = *in.AfterPos
		// MATERIALIZED bounds the global page, including unrelated/foreign rows.
		// Canonical terminal lookup uses the existing (stream,seq) index; it can
		// inspect earlier rows of a selected Run stream and obeys ctx cancellation.
		// Later artifact events must not hide a valid completion. The first exact
		// terminal lifecycle claim is canonical even if duplicate claims follow.
		rows, err := tx.QueryContext(ctx, `WITH page AS MATERIALIZED (
			SELECT pos,substr(stream,1,261) AS stream,seq,at_ms,
				substr(session_id,1,257) AS session_id,substr(project_id,1,257) AS project_id,
				substr(source,1,32) AS source,substr(kind,1,64) AS kind FROM events
			WHERE pos>? AND pos<=? ORDER BY pos LIMIT ?
		) SELECT e.pos,e.stream,e.seq,e.at_ms,e.session_id,e.project_id,e.source,e.kind,
			substr(COALESCE(r.id,''),1,257),substr(COALESCE(r.session_id,''),1,257),substr(COALESCE(r.project_id,''),1,257),
			substr(COALESCE(r.status,''),1,32),
			CASE WHEN e.seq<=r.last_seq AND e.source='runtime' AND e.kind='run.'||r.status
				AND e.at_ms=r.finished_at AND e.session_id=r.session_id AND e.project_id=COALESCE(r.project_id,'')
			THEN COALESCE((SELECT terminal.seq FROM events terminal
				WHERE terminal.stream=e.stream AND terminal.source='runtime' AND terminal.kind=e.kind
				AND terminal.at_ms=e.at_ms AND terminal.session_id=e.session_id AND terminal.project_id=e.project_id
				ORDER BY terminal.seq LIMIT 1),0) ELSE 0 END,COALESCE(r.finished_at,0)
			FROM page e LEFT JOIN runs r ON r.id=substr(e.stream,5) ORDER BY e.pos`, *in.AfterPos, out.HeadPos, completionScanRows)
		if err != nil {
			return fail(completionReadErr(ctx, err))
		}
		for rows.Next() {
			var ev CompletionEvent
			var stream, source, kind, eventSession, eventProject string
			var seq, atMS, terminalSeq, finishedMS int64
			if err := rows.Scan(&ev.Pos, &stream, &seq, &atMS, &eventSession, &eventProject, &source, &kind,
				&ev.RunID, &ev.SessionID, &ev.ProjectID, &ev.Status, &terminalSeq, &finishedMS); err != nil {
				_ = rows.Close()
				return fail(completionReadErr(ctx, err))
			}
			out.NextPos = ev.Pos
			if source != string(SourceRuntime) || !RunStatus(ev.Status).Terminal() || kind != "run."+ev.Status ||
				stream != StreamRun(ev.RunID) || seq <= 0 || seq != terminalSeq || atMS <= 0 || atMS > 253402300799999 || atMS != finishedMS ||
				eventSession != ev.SessionID || eventProject != ev.ProjectID || !completionID(ev.RunID, idRun) ||
				!completionID(ev.SessionID, idSession) || (ev.ProjectID != "" && !completionID(ev.ProjectID, idProject)) ||
				!inspectorIDSafe(ev.RunID, redact) || !inspectorIDSafe(ev.SessionID, redact) || !inspectorIDSafe(ev.ProjectID, redact) {
				continue
			}
			ev.At = timeFromMS(atMS).UTC()
			ev.NotificationID = stream + ":" + strconv.FormatInt(seq, 10)
			out.Events = append(out.Events, ev)
			if len(out.Events) == limit {
				break
			}
		}
		readErr := rows.Err()
		closeErr := rows.Close()
		if readErr != nil {
			return fail(completionReadErr(ctx, readErr))
		}
		if closeErr != nil {
			return fail(completionReadErr(ctx, closeErr))
		}
		out.HasMore = out.NextPos < out.HeadPos
	}
	if err := tx.Commit(); err != nil {
		return fail(completionReadErr(ctx, err))
	}
	return out, nil
}

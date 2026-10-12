package runtime

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

// ImportV1Spec is an explicit local-user operation, not an implicit migration.
// It imports only the selected registered workspace and never V1 permissions.
type ImportV1Spec struct {
	Source      string
	ProjectID   string
	Workspace   string
	CallerClass CallerClass
	Redact      func(string) string
}
type ImportV1Result struct {
	SessionID       string
	Runs            int
	Events          int
	AlreadyImported bool
}
type v1ImportRun struct {
	Run       Run
	Events    []Event
	Recovered bool
}

// ImportV1 opens the historical database in SQLite read-only/query-only mode.
// Native conversations and raw payloads are deliberately not reinterpreted as
// V2 authority: conversation history remains at its original provider/source.
func (s *Store) ImportV1(ctx context.Context, spec ImportV1Spec) (ImportV1Result, error) {
	if spec.CallerClass != CallerLocalUI && spec.CallerClass != CallerRemoteAI && spec.CallerClass != CallerLocalMCP {
		return ImportV1Result{}, errors.New("runtime: invalid import owner")
	}
	source, err := filepath.Abs(spec.Source)
	if err != nil {
		return ImportV1Result{}, err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return ImportV1Result{}, err
	}
	if source == s.Path() {
		return ImportV1Result{}, errors.New("runtime: source and destination are the same database")
	}
	info, err := os.Stat(source)
	if err != nil {
		return ImportV1Result{}, err
	}
	if !info.Mode().IsRegular() {
		return ImportV1Result{}, errors.New("runtime: import source is not a regular database")
	}
	project, err := s.GetProject(spec.ProjectID)
	if err != nil {
		return ImportV1Result{}, err
	}
	allowed := false
	for _, root := range project.Roots {
		if filepath.Clean(root.Path) == filepath.Clean(spec.Workspace) {
			allowed = true
		}
	}
	if !allowed {
		return ImportV1Result{}, errors.New("runtime: imported workspace is outside Project roots")
	}
	keyInput, err := json.Marshal(struct{ Source, Workspace string }{source, filepath.Clean(spec.Workspace)})
	if err != nil {
		return ImportV1Result{}, err
	}
	keySum := sha256.Sum256(keyInput)
	key := hex.EncodeToString(keySum[:])
	var existing string
	err = s.db.QueryRowContext(ctx, `SELECT session_id FROM v1_imports WHERE source_key=? AND project_id=?`, key, spec.ProjectID).Scan(&existing)
	if err == nil {
		return ImportV1Result{SessionID: existing, AlreadyImported: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ImportV1Result{}, err
	}
	uri := url.URL{Scheme: "file", Path: source}
	q := url.Values{"mode": {"ro"}, "_pragma": {"query_only(1)", "busy_timeout(5000)"}}
	uri.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return ImportV1Result{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	sourceTx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ImportV1Result{}, err
	}
	defer sourceTx.Rollback()
	rows, err := sourceTx.QueryContext(ctx, `SELECT id,client,model,thinking,task,status,started_at,finished_at,output FROM agent_runs WHERE workspace=? ORDER BY started_at,id LIMIT 10001`, spec.Workspace)
	if err != nil {
		return ImportV1Result{}, fmt.Errorf("runtime: unsupported V1 import schema: %w", err)
	}
	imported := []v1ImportRun{}
	now := time.Now().UTC()
	for rows.Next() {
		var r Run
		var started, finished int64
		var output string
		if err := rows.Scan(&r.ID, &r.Provider, &r.Model, &r.Thinking, &r.Task, &r.Status, &started, &finished, &output); err != nil {
			rows.Close()
			return ImportV1Result{}, err
		}
		if len(imported) == 10000 {
			rows.Close()
			return ImportV1Result{}, errors.New("runtime: V1 import exceeds 10000 Runs")
		}
		if err := checkID(r.ID, idRun); err != nil {
			rows.Close()
			return ImportV1Result{}, err
		}
		if !r.Status.valid() || !utf8.ValidString(r.Task) || len(r.Task) > 64*1024 || len(r.Provider) > 96 || len(r.Model) > 256 {
			rows.Close()
			return ImportV1Result{}, errors.New("runtime: invalid historical Run")
		}
		recovered := !r.Status.Terminal()
		if recovered {
			r.Status = RunInterrupted
			finished = ms(now)
			r.ErrorCategory = "unavailable"
		} else if r.Status != RunCompleted {
			r.ErrorCategory = "terminal"
		}
		if spec.Redact != nil {
			output = spec.Redact(output)
		}
		if !utf8.ValidString(output) {
			rows.Close()
			return ImportV1Result{}, errors.New("runtime: historical output is not UTF-8")
		}
		r.Result = RunResult{Output: output, OutputBytes: int64(len(output))}
		if len(output) > MaxRunOutputBytes {
			r.Result.Output = BoundRunText(output, MaxRunOutputBytes)
			r.Result.Truncated = true
		}
		r.ProjectID = spec.ProjectID
		r.Kind = RunAgent
		r.Root = spec.Workspace
		r.Autonomy = "host-full"
		r.CreatedAt = timeFromMS(started)
		r.StartedAt = timeFromMS(started)
		r.FinishedAt = timeFromMS(finished)
		imported = append(imported, v1ImportRun{Run: r, Recovered: recovered})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return ImportV1Result{}, err
	}
	eventsTotal := 0
	for index := range imported {
		r := &imported[index]
		events, err := sourceTx.QueryContext(ctx, `SELECT seq,at_ms,kind FROM agent_run_events WHERE run_id=? ORDER BY seq LIMIT 100001`, r.Run.ID)
		if err != nil {
			return ImportV1Result{}, err
		}
		previous := int64(0)
		for events.Next() {
			var seq, at int64
			var kind string
			if err := events.Scan(&seq, &at, &kind); err != nil {
				events.Close()
				return ImportV1Result{}, err
			}
			if seq != previous+1 || len(r.Events) == 100000 || eventsTotal == 1000000 {
				events.Close()
				return ImportV1Result{}, errors.New("runtime: V1 journal has gaps or exceeds import limits")
			}
			previous = seq
			eventsTotal++
			switch kind {
			case "run.queued", "run.running", "run.completed", "run.failed", "run.cancelled", "run.timeout", "run.interrupted":
			default:
				kind = "agent.runtime"
			}
			r.Events = append(r.Events, Event{Stream: StreamRun(r.Run.ID), Seq: seq, At: timeFromMS(at), ProjectID: spec.ProjectID, Source: SourceRuntime, Kind: kind, Payload: `{"imported":true,"content_withheld":true}`})
		}
		err = events.Err()
		events.Close()
		if err != nil {
			return ImportV1Result{}, err
		}
		r.Run.LastSeq = previous
	}
	if err := sourceTx.Commit(); err != nil {
		return ImportV1Result{}, err
	}
	sessionSum := sha256.Sum256([]byte(key + ":" + spec.ProjectID))
	sessionID := "ses_" + hex.EncodeToString(sessionSum[:16])
	result := ImportV1Result{SessionID: sessionID, Runs: len(imported), Events: eventsTotal}
	err = s.UpdateContext(ctx, func(tx *Tx) error {
		var existing string
		err := tx.tx.QueryRow(`SELECT session_id FROM v1_imports WHERE source_key=? AND project_id=?`, key, spec.ProjectID).Scan(&existing)
		if err == nil {
			result = ImportV1Result{SessionID: existing, AlreadyImported: true}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.GetSession(sessionID); !errors.Is(err, ErrNotFound) {
			return errors.New("runtime: import Session identifier collision")
		}
		if err := tx.PutSession(Session{ID: sessionID, ProjectID: spec.ProjectID, Title: "Imported V1 history", CallerClass: spec.CallerClass, Status: SessionOpen, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		for _, item := range imported {
			r := item.Run
			r.SessionID = sessionID
			if _, err := tx.GetRun(r.ID); !errors.Is(err, ErrNotFound) {
				return errors.New("runtime: import Run identifier collision")
			}
			if err := tx.PutRun(r); err != nil {
				return err
			}
			for _, event := range item.Events {
				if _, err := tx.tx.Exec(`INSERT INTO events(stream,seq,at_ms,session_id,project_id,source,kind,channel,turn_ref,correlation_id,payload,raw_ref) VALUES(?,?,?,?,?,?,?,'','','',?,'')`, event.Stream, event.Seq, ms(event.At), sessionID, spec.ProjectID, string(event.Source), event.Kind, event.Payload); err != nil {
					return err
				}
			}
			if item.Recovered {
				if _, err := tx.AppendEvent(Event{Stream: StreamRun(r.ID), SessionID: sessionID, ProjectID: spec.ProjectID, Source: SourceRuntime, Kind: "run.interrupted", At: now, Payload: `{"reason":"v1_import_unfinished"}`}); err != nil {
					return err
				}
				result.Events++
			}
		}
		if _, err := tx.tx.Exec(`INSERT INTO v1_imports(source_key,project_id,session_id,imported_at) VALUES(?,?,?,?)`, key, spec.ProjectID, sessionID, ms(now)); err != nil {
			return err
		}
		_, err = tx.AppendEvent(Event{Stream: StreamSession(sessionID), SessionID: sessionID, ProjectID: spec.ProjectID, Source: SourceRuntime, Kind: "runtime.v1.imported", At: now, Payload: fmt.Sprintf(`{"runs":%d,"events":%d}`, result.Runs, result.Events)})
		return err
	})
	return result, err
}

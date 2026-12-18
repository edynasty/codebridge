package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Inspector DTOs are explicit allowlists, never persisted entities. They carry no
// authority, filesystem references, native session locators or input/screen data.
type RunsListArgs struct {
	SessionID   string `json:"session_id,omitempty"`
	BeforeRunID string `json:"before_run_id,omitempty"`
	Limit       int    `json:"limit,omitempty"`
}
type RunsDeleteArgs struct {
	RunIDs    []string `json:"run_ids,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	DeleteAll bool     `json:"delete_all,omitempty"`
}
type RunsDeleteDetail struct {
	RuntimeViewVersion int       `json:"runtime_view_version"`
	ServerTime         time.Time `json:"server_time"`
	DeletedCount       int64     `json:"deleted_count"`
	SkippedActiveCount int64     `json:"skipped_active_count"`
	RemainingCount     int64     `json:"remaining_count"`
}
type RunInspectArgs struct {
	RunID    string `json:"run_id"`
	AfterSeq int64  `json:"after_seq,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}
type RunSummary struct {
	RunID     string    `json:"run_id"`
	SessionID string    `json:"session_id"`
	ProjectID string    `json:"project_id"`
	Provider  string    `json:"provider"`
	Model     string    `json:"model"`
	Autonomy  string    `json:"autonomy"`
	Role      string    `json:"role,omitempty"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	LastSeq   int64     `json:"last_seq"`
}
type InspectorRun struct {
	RunSummary
	Task              string    `json:"task"`
	TaskTruncated     bool      `json:"task_truncated"`
	Output            string    `json:"output"`
	OutputBytes       int64     `json:"output_bytes"`
	OutputTruncated   bool      `json:"output_truncated"`
	ErrorCategory     string    `json:"error_category"`
	ProviderSessionID string    `json:"provider_session_id"`
	StartedAt         time.Time `json:"started_at"`
	FinishedAt        time.Time `json:"finished_at"`
	Deadline          time.Time `json:"deadline"`
	Thinking          string    `json:"thinking"`
}
type InspectorEvent struct {
	Seq              int64     `json:"seq"`
	Kind             string    `json:"kind"`
	At               time.Time `json:"at"`
	Channel          string    `json:"channel"`
	Payload          string    `json:"payload"`
	PayloadTruncated bool      `json:"payload_truncated"`
}
type InspectorRaw struct {
	Seq       int64  `json:"seq"`
	Available bool   `json:"available"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
}
type InspectorArtifact struct {
	ArtifactID string `json:"artifact_id"`
	Kind       string `json:"kind"`
	MIMEType   string `json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	Digest     string `json:"digest"`
}
type InspectorComputer struct {
	ComputerSessionID string `json:"computer_session_id"`
	RunID             string `json:"run_id"`
	State             string `json:"state"`
	ControllerKind    string `json:"controller_kind"`
	HumanHold         bool   `json:"human_hold"`
}
type RunsListDetail struct {
	RuntimeViewVersion int          `json:"runtime_view_version"`
	ServerTime         time.Time    `json:"server_time"`
	Runs               []RunSummary `json:"runs"`
	HasMore            bool         `json:"has_more"`
	NextCursor         string       `json:"next_cursor"`
}
type RunInspectDetail struct {
	RuntimeViewVersion        int                         `json:"runtime_view_version"`
	ServerTime                time.Time                   `json:"server_time"`
	Run                       InspectorRun                `json:"run"`
	Events                    []InspectorEvent            `json:"events"`
	Raw                       []InspectorRaw              `json:"raw"`
	Artifacts                 []InspectorArtifact         `json:"artifacts"`
	ComputerSessions          []InspectorComputer         `json:"computer_sessions"`
	ArtifactsTruncated        bool                        `json:"artifacts_truncated"`
	ComputerSessionsTruncated bool                        `json:"computer_sessions_truncated"`
	NextSeq                   int64                       `json:"next_seq"`
	HasMore                   bool                        `json:"has_more"`
	DelegatedAuthority        *InspectorDelegateAuthority `json:"delegated_authority,omitempty"`
}

// InspectorDelegateAuthority is an allowlisted observation of durable facts,
// not a lease, full descriptor, credential list or authorization response.
type InspectorDelegateAuthority struct {
	Version               int            `json:"version"`
	State                 string         `json:"state"`
	Reason                string         `json:"reason"`
	BindingRevision       string         `json:"binding_revision"`
	BrowserSessionID      string         `json:"browser_session_id"`
	ProfileID             string         `json:"profile_id"`
	Site                  string         `json:"site"`
	Deadline              time.Time      `json:"deadline"`
	RemainingSeconds      int            `json:"remaining_seconds"`
	Grant                 *DelegateGrant `json:"grant,omitempty"`
	AffectedRunIDs        []string       `json:"affected_run_ids"`
	AffectedRunCount      int            `json:"affected_run_count"`
	AffectedRunsTruncated bool           `json:"affected_runs_truncated"`
	CanRevoke             bool           `json:"can_revoke"`
}

var ErrInspectorCursor = errors.New("runtime: invalid inspector pagination")

const InspectorMaxDetailBytes = 480 * 1024 // leaves envelope room below 512 KiB

func inspectorLimit(n int) (int, error) {
	if n == 0 {
		return 50, nil
	}
	if n < 0 || n > 100 {
		return 0, ErrInspectorCursor
	}
	return n, nil
}
func inspectorText(s string, n int, redact func(string) string) string {
	if redact != nil {
		s = redact(s)
	}
	return BoundRunText(s, n)
}
func inspectorIDSafe(id string, redact func(string) string) bool {
	return len(id) <= 256 && (redact == nil || redact(id) == id)
}

// Match runengine.safeLocalMetadata's ingestion contract, retaining all eight
// keys. Original JSON formatting survives only if decoded values are unchanged.
func inspectorRawText(text string, redact func(string) string) (string, bool) {
	var record map[string]any
	if json.Unmarshal([]byte(text), &record) != nil || len(record) == 0 {
		return "{}", true
	}
	changed := false
	for key, value := range record {
		switch key {
		case "kind", "type", "event", "session_id", "thread_id", "id", "status", "pid":
		default:
			return "{}", true
		}
		switch v := value.(type) {
		case string:
			if (key == "kind" || key == "type" || key == "event") && (strings.Contains(strings.ToLower(v), "think") || strings.Contains(strings.ToLower(v), "reason")) {
				return "{}", true
			}
			if redact != nil {
				clean := redact(v)
				if clean != v {
					record[key] = clean
					changed = true
				}
			}
		case float64, bool, nil:
		default:
			return "{}", true
		}
	}
	if changed {
		data, err := json.Marshal(record)
		if err != nil {
			return "{}", true
		}
		text = string(data)
	}
	bounded := BoundRunText(text, 8192)
	return bounded, changed || len(bounded) < len(text)
}

const inspectorSummaryColumns = `substr(id,1,257),substr(session_id,1,257),substr(COALESCE(project_id,''),1,257),CASE WHEN length(CAST(provider AS BLOB))<=65536 THEN provider ELSE NULL END,CASE WHEN length(CAST(model AS BLOB))<=65536 THEN model ELSE NULL END,CASE WHEN length(CAST(autonomy AS BLOB))<=65536 THEN autonomy ELSE NULL END,CASE WHEN length(CAST(status AS BLOB))<=65536 THEN status ELSE NULL END,created_at,last_seq,substr(role,1,129)`

func scanInspectorSummary(row rowScanner) (RunSummary, error) {
	var r RunSummary
	var at int64
	err := row.Scan(&r.RunID, &r.SessionID, &r.ProjectID, &r.Provider, &r.Model, &r.Autonomy, &r.Status, &at, &r.LastSeq, &r.Role)
	if len(r.RunID) > 256 || len(r.SessionID) > 256 || len(r.ProjectID) > 256 {
		return r, errors.New("runtime: oversized inspector identity")
	}
	r.CreatedAt = timeFromMS(at)
	return r, err
}
func cleanSummary(r *RunSummary, redact func(string) string) {
	r.Provider = inspectorText(r.Provider, 256, redact)
	r.Model = inspectorText(r.Model, 256, redact)
	r.Autonomy = inspectorText(r.Autonomy, 256, redact)
	r.Status = inspectorText(r.Status, 64, redact)
	r.Role = inspectorText(r.Role, 128, redact)
}

// InspectorRuns uses an existing, filter-matching Run as its keyset cursor.
func (s *Store) InspectorRuns(ctx context.Context, in RunsListArgs, redact func(string) string) (RunsListDetail, error) {
	out := RunsListDetail{RuntimeViewVersion: 1, ServerTime: s.now().UTC(), Runs: []RunSummary{}}
	limit, err := inspectorLimit(in.Limit)
	if err != nil {
		return out, err
	}
	if len(in.SessionID) > 256 || len(in.BeforeRunID) > 256 || (in.SessionID != "" && checkID(in.SessionID, idSession) != nil) || (in.BeforeRunID != "" && checkID(in.BeforeRunID, idRun) != nil) {
		return out, ErrInspectorCursor
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var cursorAt int64
	if in.BeforeRunID != "" {
		var session string
		if err := tx.QueryRowContext(ctx, `SELECT created_at,substr(session_id,1,257) FROM runs WHERE id=?`, in.BeforeRunID).Scan(&cursorAt, &session); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				err = ErrInspectorCursor
			}
			return out, err
		}
		if in.SessionID != "" && session != in.SessionID {
			return out, ErrInspectorCursor
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+inspectorSummaryColumns+` FROM runs WHERE (?='' OR session_id=?) AND (?='' OR created_at<? OR (created_at=? AND id<?)) ORDER BY created_at DESC,id DESC LIMIT ?`, in.SessionID, in.SessionID, in.BeforeRunID, cursorAt, cursorAt, in.BeforeRunID, limit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanInspectorSummary(rows)
		if err != nil {
			return out, err
		}
		if len(out.Runs) == limit {
			out.HasMore = true
			break
		}
		if !inspectorIDSafe(r.RunID, redact) || !inspectorIDSafe(r.SessionID, redact) || !inspectorIDSafe(r.ProjectID, redact) {
			return out, errors.New("runtime: unsafe inspector identity")
		}
		cleanSummary(&r, redact)
		out.Runs = append(out.Runs, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	for {
		if out.HasMore && len(out.Runs) > 0 {
			out.NextCursor = out.Runs[len(out.Runs)-1].RunID
		}
		b, err := json.Marshal(out)
		if err != nil {
			return out, err
		}
		if len(b) <= InspectorMaxDetailBytes {
			break
		}
		if len(out.Runs) <= 1 {
			return out, ErrInspectorCursor
		}
		out.Runs = out.Runs[:len(out.Runs)-1]
		out.HasMore = true
	}
	return out, nil
}

// inspectorMetadata exposes only normalized scalar metadata. Historical payloads
// are not trusted: nested bodies, native transcripts and authority keys are omitted.
func inspectorMetadata(text string, redact func(string) string) (string, bool) {
	var values map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &values) != nil {
		return "{}", text != "{}"
	}
	out := map[string]any{}
	omitted := false
	for key, value := range values {
		allowed := false
		switch key {
		case "kind", "content_bytes", "output_bytes", "truncated", "error_category", "imported", "content_withheld", "reason":
			allowed = true
		}
		if !allowed {
			omitted = true
			continue
		}
		var scalar any
		if json.Unmarshal(value, &scalar) != nil {
			omitted = true
			continue
		}
		switch v := scalar.(type) {
		case string:
			if (key == "kind" || key == "type" || key == "event") && (strings.Contains(strings.ToLower(v), "think") || strings.Contains(strings.ToLower(v), "reason")) {
				omitted = true
				continue
			}
			clean := inspectorText(v, 256, redact)
			out[key] = clean
			omitted = omitted || clean != v
		case float64, bool, nil:
			out[key] = v
		default:
			omitted = true
		}
	}
	b, _ := json.Marshal(out)
	return string(b), omitted
}

// InspectRun reads one consistent snapshot. Raw is joined only through this Run's
// paged journal references AND raw ownership; expiration is absence, never a read
// of another Run or an on-read retention mutation.
func (s *Store) InspectRun(ctx context.Context, in RunInspectArgs, redact func(string) string) (RunInspectDetail, error) {
	out := RunInspectDetail{RuntimeViewVersion: 1, ServerTime: s.now().UTC(), Events: []InspectorEvent{}, Raw: []InspectorRaw{}, Artifacts: []InspectorArtifact{}, ComputerSessions: []InspectorComputer{}, NextSeq: in.AfterSeq}
	limit, err := inspectorLimit(in.Limit)
	if err != nil || in.AfterSeq < 0 || len(in.RunID) > 256 || checkID(in.RunID, idRun) != nil {
		return out, ErrInspectorCursor
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var r InspectorRun
	var created, started, finished, deadline int64
	var taskBytes, outputStoredBytes int
	var truncated int
	err = tx.QueryRowContext(ctx, `SELECT `+inspectorSummaryColumns+`,CASE WHEN length(CAST(task AS BLOB))<=65536 THEN task ELSE NULL END,length(CAST(task AS BLOB)),CASE WHEN length(CAST(result_output AS BLOB))<=65536 THEN result_output ELSE NULL END,length(CAST(result_output AS BLOB)),result_output_bytes,result_truncated,CASE WHEN length(CAST(error_category AS BLOB))<=65536 THEN error_category ELSE NULL END,substr(COALESCE(provider_session_id,''),1,257),started_at,finished_at,deadline_at,substr(thinking,1,64) FROM runs WHERE id=?`, in.RunID).Scan(&r.RunID, &r.SessionID, &r.ProjectID, &r.Provider, &r.Model, &r.Autonomy, &r.Status, &created, &r.LastSeq, &r.Role, &r.Task, &taskBytes, &r.Output, &outputStoredBytes, &r.OutputBytes, &truncated, &r.ErrorCategory, &r.ProviderSessionID, &started, &finished, &deadline, &r.Thinking)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if len(r.RunID) > 256 || len(r.SessionID) > 256 || len(r.ProjectID) > 256 || len(r.ProviderSessionID) > 256 {
		return out, errors.New("runtime: oversized inspector identity")
	}
	if !inspectorIDSafe(r.RunID, redact) || !inspectorIDSafe(r.SessionID, redact) || !inspectorIDSafe(r.ProjectID, redact) || !inspectorIDSafe(r.ProviderSessionID, redact) {
		return out, errors.New("runtime: unsafe inspector identity")
	}
	if in.AfterSeq > r.LastSeq {
		return out, ErrInspectorCursor
	}
	r.CreatedAt, r.StartedAt, r.FinishedAt, r.Deadline = timeFromMS(created), timeFromMS(started), timeFromMS(finished), timeFromMS(deadline)
	if r.Role == "browser_executor" {
		out.DelegatedAuthority, err = inspectorDelegateAuthority(tx, r, out.ServerTime, redact)
		if err != nil {
			return out, err
		}
	}
	cleanSummary(&r.RunSummary, redact)
	r.TaskTruncated = taskBytes > len(r.Task)
	r.OutputTruncated = truncated != 0 || outputStoredBytes > len(r.Output)
	if redact != nil {
		r.Task = redact(r.Task)
		r.Output = redact(r.Output)
	}
	r.TaskTruncated = r.TaskTruncated || len(r.Task) > 8192
	r.OutputTruncated = r.OutputTruncated || len(r.Output) > 8192
	r.Task = BoundRunText(r.Task, 8192)
	r.Output = BoundRunText(r.Output, 8192)
	r.ErrorCategory = inspectorText(r.ErrorCategory, 256, redact)
	// Thinking is an effort label, not free-form provider reasoning.
	switch r.Thinking {
	case "", "off", "none", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		r.Thinking = ""
	}
	out.Run = r
	rows, err := tx.QueryContext(ctx, `SELECT e.seq,CASE WHEN length(CAST(e.kind AS BLOB))<=65536 THEN e.kind ELSE NULL END,e.at_ms,CASE WHEN length(CAST(e.channel AS BLOB))<=65536 THEN e.channel ELSE NULL END,CASE WHEN length(CAST(e.payload AS BLOB))<=65536 THEN e.payload ELSE NULL END,substr(e.raw_ref,1,80),CASE WHEN length(rr.data)<=65536 THEN rr.data ELSE NULL END,length(rr.data) FROM events e LEFT JOIN run_raw_records rr ON e.raw_ref='local:run_raw:'||CAST(rr.id AS TEXT) AND rr.run_id=? AND rr.at_ms>=? WHERE e.stream=? AND e.seq>? ORDER BY e.seq LIMIT ?`, in.RunID, ms(out.ServerTime.Add(-7*24*time.Hour)), StreamRun(in.RunID), in.AfterSeq, limit+1)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var ev InspectorEvent
		var at int64
		var ref string
		var data []byte
		var size sql.NullInt64
		if err := rows.Scan(&ev.Seq, &ev.Kind, &at, &ev.Channel, &ev.Payload, &ref, &data, &size); err != nil {
			rows.Close()
			return out, err
		}
		if len(out.Events) == limit {
			out.HasMore = true
			break
		}
		ev.At = timeFromMS(at)
		ev.Kind = inspectorText(ev.Kind, 128, redact)
		ev.Channel = inspectorText(ev.Channel, 64, redact)
		ev.Payload, ev.PayloadTruncated = inspectorMetadata(ev.Payload, redact)
		out.Events = append(out.Events, ev)
		out.NextSeq = ev.Seq
		if strings.HasPrefix(ref, "local:run_raw:") {
			raw := InspectorRaw{Seq: ev.Seq, Available: size.Valid}
			if raw.Available {
				if size.Int64 > MaxRunRawBytes {
					rows.Close()
					return out, errors.New("runtime: oversized retained raw record")
				}
				raw.Text, raw.Truncated = inspectorRawText(string(data), redact)
			}
			out.Raw = append(out.Raw, raw)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT substr(a.id,1,257),CASE WHEN length(CAST(a.kind AS BLOB))<=65536 THEN a.kind ELSE NULL END,a.size_bytes,CASE WHEN length(CAST(a.digest AS BLOB))<=65536 THEN a.digest ELSE NULL END FROM artifacts a WHERE (a.producer_kind='run' AND a.producer_id=?) OR (a.producer_kind='computer_session' AND a.producer_id IN (SELECT id FROM computer_sessions WHERE run_id=?)) ORDER BY a.created_at DESC,a.id DESC LIMIT 33`, in.RunID, in.RunID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var a InspectorArtifact
		if err := rows.Scan(&a.ArtifactID, &a.Kind, &a.SizeBytes, &a.Digest); err != nil {
			rows.Close()
			return out, err
		}
		if !inspectorIDSafe(a.ArtifactID, redact) {
			rows.Close()
			return out, errors.New("runtime: unsafe artifact identity")
		}
		if len(out.Artifacts) == 32 {
			out.ArtifactsTruncated = true
			break
		}
		a.Kind = inspectorText(a.Kind, 64, redact)
		a.Digest = inspectorText(a.Digest, 256, redact)
		out.Artifacts = append(out.Artifacts, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT substr(id,1,257),substr(run_id,1,257),CASE WHEN length(CAST(state AS BLOB))<=65536 THEN state ELSE NULL END,CASE WHEN length(CAST(controller_kind AS BLOB))<=65536 THEN controller_kind ELSE NULL END,human_hold FROM computer_sessions WHERE run_id=? ORDER BY created_at DESC,id DESC LIMIT 33`, in.RunID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c InspectorComputer
		var hold int
		if err := rows.Scan(&c.ComputerSessionID, &c.RunID, &c.State, &c.ControllerKind, &hold); err != nil {
			rows.Close()
			return out, err
		}
		if !inspectorIDSafe(c.ComputerSessionID, redact) || !inspectorIDSafe(c.RunID, redact) {
			rows.Close()
			return out, errors.New("runtime: unsafe computer identity")
		}
		if len(out.ComputerSessions) == 32 {
			out.ComputerSessionsTruncated = true
			break
		}
		c.HumanHold = hold != 0
		c.State = inspectorText(c.State, 64, redact)
		c.ControllerKind = inspectorText(c.ControllerKind, 64, redact)
		out.ComputerSessions = append(out.ComputerSessions, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	for {
		b, err := json.Marshal(out)
		if err != nil {
			return out, err
		}
		if len(b) <= InspectorMaxDetailBytes {
			break
		}
		if len(out.Events) > 1 {
			out.Events = out.Events[:len(out.Events)-1]
			out.NextSeq = out.Events[len(out.Events)-1].Seq
			out.HasMore = true
			for len(out.Raw) > 0 && out.Raw[len(out.Raw)-1].Seq > out.NextSeq {
				out.Raw = out.Raw[:len(out.Raw)-1]
			}
			continue
		}
		if len(out.Artifacts) > 0 {
			out.Artifacts = out.Artifacts[:len(out.Artifacts)-1]
			out.ArtifactsTruncated = true
			continue
		}
		if len(out.ComputerSessions) > 0 {
			out.ComputerSessions = out.ComputerSessions[:len(out.ComputerSessions)-1]
			out.ComputerSessionsTruncated = true
			continue
		}
		return out, errors.New("runtime: inspector response exceeds bound")
	}
	return out, nil
}

func inspectorDelegateAuthority(q querier, r InspectorRun, at time.Time, redact func(string) string) (*InspectorDelegateAuthority, error) {
	out := &InspectorDelegateAuthority{State: "unknown", Reason: "unsupported_descriptor", AffectedRunIDs: []string{}}
	var descriptor string
	var cancelAt int64
	if err := q.QueryRow(`SELECT CASE WHEN length(CAST(authority_descriptor AS BLOB))<=? THEN authority_descriptor ELSE '' END,cancel_requested_at FROM runs WHERE id=?`, MaxStoredDelegateAuthorityBytes, r.RunID).Scan(&descriptor, &cancelAt); err != nil {
		return nil, err
	}
	a, err := ParseDelegateAuthority(descriptor)
	if err != nil {
		return out, nil
	}
	if a.Provider != r.Provider || a.Model != r.Model || a.Thinking != r.Thinking || r.Autonomy != "browser-only" || !a.Deadline.Equal(r.Deadline) {
		out.Reason = "snapshot_mismatch"
		return out, nil
	}
	out.Version, out.State, out.Reason = 2, "live", "authority_live"
	out.BindingRevision, out.BrowserSessionID, out.ProfileID, out.Site, out.Deadline = a.BindingRevision, a.BrowserSessionID, a.ProfileID, a.Site, a.Deadline
	if remaining := a.Deadline.Sub(at); remaining > 0 {
		out.RemainingSeconds = int((remaining + time.Second - 1) / time.Second)
	}
	for i := range a.Grants {
		if a.Grants[i].Verb == VerbBrowserBrowse {
			grant := a.Grants[i]
			out.Grant = &grant
			break
		}
	}
	if err := checkDelegateAuthority(q, r.SessionID, r.ProjectID, a, at); err != nil {
		var denied delegateAuthorityError
		if !errors.As(err, &denied) {
			return nil, err
		}
		out.State, out.Reason = "inactive", denied.reason
	} else if RunStatus(r.Status).Terminal() {
		out.State, out.Reason = "inactive", "run_terminal"
	} else if cancelAt != 0 {
		out.State, out.Reason = "inactive", "cancel_requested"
	}
	ids, count, err := delegateAffectedRuns(q, out.Grant.ID, 100)
	if err != nil {
		return nil, err
	}
	out.AffectedRunIDs, out.AffectedRunCount, out.AffectedRunsTruncated = ids, count, count > len(ids)
	g, err := getGrant(q, out.Grant.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	out.CanRevoke = err == nil && delegateGrantMatches(*g, *out.Grant) && g.RevokedAt.IsZero() && !out.AffectedRunsTruncated && (g.Scope != ScopeSession || g.SessionID == r.SessionID) && (g.Scope != ScopeProject || g.ProjectID == r.ProjectID)
	// Redaction/truncation makes the confirmation scope uncertain, never an
	// actionable partial identity. Empty unknown values reveal no descriptor.
	unsafe := false
	for _, field := range []*string{&out.BindingRevision, &out.BrowserSessionID, &out.ProfileID, &out.Site, &out.Grant.ID, &out.Grant.Selector, &out.Grant.SessionID, &out.Grant.ProjectID} {
		clean := inspectorText(*field, 1024, redact)
		unsafe = unsafe || clean != *field
		*field = clean
	}
	for i, id := range out.AffectedRunIDs {
		if !inspectorIDSafe(id, redact) {
			out.AffectedRunIDs[i] = inspectorText(id, 256, redact)
			unsafe = true
		}
	}
	if unsafe {
		out.State, out.Reason, out.CanRevoke = "unknown", "redacted_scope", false
	}
	return out, nil
}

// DeleteRuns removes terminal historical Agent runs (and their per-run journal
// events, run-produced artifacts, and raw provider records) matching run_ids,
// session_id, or delete_all. Active runs (queued/running) are never deleted.
// Fail-closed: an empty request without delete_all is rejected with ErrInspectorCursor.
func (s *Store) DeleteRuns(ctx context.Context, in RunsDeleteArgs) (RunsDeleteDetail, error) {
	out := RunsDeleteDetail{
		RuntimeViewVersion: 1,
		ServerTime:         s.now().UTC(),
	}
	sessionID := strings.TrimSpace(in.SessionID)
	if sessionID != "" && (len(sessionID) > 256 || checkID(sessionID, idSession) != nil) {
		return out, ErrInspectorCursor
	}
	if len(in.RunIDs) > 500 {
		return out, ErrInspectorCursor
	}
	seenIDs := make(map[string]struct{}, len(in.RunIDs))
	runIDs := make([]string, 0, len(in.RunIDs))
	for _, raw := range in.RunIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if len(id) > 256 || checkID(id, idRun) != nil {
			return out, ErrInspectorCursor
		}
		if _, dup := seenIDs[id]; !dup {
			seenIDs[id] = struct{}{}
			runIDs = append(runIDs, id)
		}
	}

	hasFilter := len(runIDs) > 0 || sessionID != ""
	if !in.DeleteAll && !hasFilter {
		return out, ErrInspectorCursor
	}

	err := s.UpdateContext(ctx, func(tx *Tx) error {
		var (
			clauses []string
			args    []any
		)
		if len(runIDs) > 0 {
			placeholders := make([]string, len(runIDs))
			for i, id := range runIDs {
				placeholders[i] = "?"
				args = append(args, id)
			}
			clauses = append(clauses, "id IN ("+strings.Join(placeholders, ",")+")")
		}
		if sessionID != "" {
			clauses = append(clauses, "session_id = ?")
			args = append(args, sessionID)
		}

		selectQ := `SELECT id, status FROM runs`
		if len(clauses) > 0 {
			selectQ += ` WHERE ` + strings.Join(clauses, " AND ")
		}
		rows, err := tx.tx.QueryContext(ctx, selectQ, args...)
		if err != nil {
			return err
		}
		var deletableIDs []string
		var skippedActive int64
		for rows.Next() {
			var id, status string
			if err := rows.Scan(&id, &status); err != nil {
				_ = rows.Close()
				return err
			}
			if RunStatus(status).Terminal() {
				deletableIDs = append(deletableIDs, id)
			} else {
				skippedActive++
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}

		if !in.DeleteAll && len(runIDs) > 0 && len(deletableIDs) == 0 && skippedActive > 0 {
			return ErrRunConflict
		}

		var totalDeleted int64
		const chunkSize = 200
		for start := 0; start < len(deletableIDs); start += chunkSize {
			end := start + chunkSize
			if end > len(deletableIDs) {
				end = len(deletableIDs)
			}
			chunk := deletableIDs[start:end]
			placeholders := make([]string, len(chunk))
			idArgs := make([]any, len(chunk))
			streamArgs := make([]any, len(chunk))
			for i, id := range chunk {
				placeholders[i] = "?"
				idArgs[i] = id
				streamArgs[i] = StreamRun(id)
			}
			inList := "(" + strings.Join(placeholders, ",") + ")"

			if _, err := tx.tx.ExecContext(ctx, `DELETE FROM events WHERE stream IN `+inList, streamArgs...); err != nil {
				return err
			}
			if _, err := tx.tx.ExecContext(ctx, `DELETE FROM artifacts WHERE producer_kind = 'run' AND producer_id IN `+inList, idArgs...); err != nil {
				return err
			}
			if _, err := tx.tx.ExecContext(ctx, `DELETE FROM run_raw_records WHERE run_id IN `+inList, idArgs...); err != nil {
				return err
			}
			res, err := tx.tx.ExecContext(ctx, `DELETE FROM runs WHERE id IN `+inList+` AND status NOT IN ('queued', 'running')`, idArgs...)
			if err != nil {
				return err
			}
			if n, rerr := res.RowsAffected(); rerr == nil {
				totalDeleted += n
			}
		}

		out.DeletedCount = totalDeleted
		out.SkippedActiveCount = skippedActive
		if err := tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs`).Scan(&out.RemainingCount); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	return out, nil
}

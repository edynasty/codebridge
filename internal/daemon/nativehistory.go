package daemon

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

type nativeHistoryArgs struct {
	RunID  string `json:"run_id"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}
type nativeHistoryEntry struct {
	Sequence   int64  `json:"sequence"`
	Index      int    `json:"index"`
	Kind       string `json:"kind"`
	Role       string `json:"role"`
	At         string `json:"at"`
	ToolName   string `json:"tool_name"`
	ToolCallID string `json:"tool_call_id"`
	Status     string `json:"status"`
	Text       string `json:"text"`
	Truncated  bool   `json:"truncated"`
}
type nativeHistoryDetail struct {
	RuntimeViewVersion int                  `json:"runtime_view_version"`
	RunID              string               `json:"run_id"`
	SessionID          string               `json:"session_id"`
	ProjectID          string               `json:"project_id"`
	ProviderSessionID  string               `json:"provider_session_id"`
	Provider           string               `json:"provider"`
	ServerTime         time.Time            `json:"server_time"`
	Status             string               `json:"status"`
	Reason             string               `json:"reason"`
	Scope              string               `json:"scope"`
	Coverage           string               `json:"coverage"`
	SourceEOF          bool                 `json:"source_eof"`
	NextCursor         string               `json:"next_cursor"`
	Entries            []nativeHistoryEntry `json:"entries"`
	Truncated          bool                 `json:"truncated"`
}
type nativeHistoryReader interface {
	nativeHistoryBinding(context.Context, string) (runtime.NativeHistoryBinding, error)
	nativeHistorySnapshot(context.Context, runtime.NativeHistoryBinding, int64, int, string) (agentport.SessionSnapshot, error)
}

func (a *agentRuntimeAdapter) nativeHistoryBinding(ctx context.Context, id string) (runtime.NativeHistoryBinding, error) {
	return a.store.ResolveNativeHistoryBinding(ctx, id)
}
func (a *agentRuntimeAdapter) nativeHistorySnapshot(ctx context.Context, b runtime.NativeHistoryBinding, pos int64, limit int, rev string) (agentport.SessionSnapshot, error) {
	p, ok := a.providers[b.Provider].(agentport.SnapshotHistory)
	if !ok || !b.CanHistory {
		return agentport.SessionSnapshot{}, errNativeHistoryUnsupported
	}
	return p.ReadSessionSnapshot(ctx, agentport.SessionRef{NativeID: b.NativeID, Locator: b.Locator}, pos, limit, rev)
}

var errNativeHistoryUnsupported = errors.New("native history unsupported")

type nativeHistoryCursor struct {
	Binding  string `json:"b"`
	Revision string `json:"r"`
	Position int64  `json:"p"`
}
type nativeHistoryGate struct {
	once sync.Once
	key  [32]byte
	err  error
}

func (g *nativeHistoryGate) mac(body []byte) ([]byte, error) {
	g.once.Do(func() { _, g.err = rand.Read(g.key[:]) })
	if g.err != nil {
		return nil, g.err
	}
	h := hmac.New(sha256.New, g.key[:])
	h.Write([]byte("codebridge.native-history.v1\x00"))
	h.Write(body)
	return h.Sum(nil), nil
}
func (g *nativeHistoryGate) encode(c nativeHistoryCursor) (string, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sig, err := g.mac(body)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(append(body, sig...)), nil
}
func (g *nativeHistoryGate) decode(text string) (nativeHistoryCursor, error) {
	var c nativeHistoryCursor
	data, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil || len(data) < 33 {
		return c, errors.New("cursor")
	}
	body, sig := data[:len(data)-32], data[len(data)-32:]
	want, err := g.mac(body)
	if err != nil || !hmac.Equal(sig, want) {
		return c, errors.New("cursor")
	}
	if json.Unmarshal(body, &c) != nil || c.Position < 0 || c.Binding == "" || c.Revision == "" {
		return c, errors.New("cursor")
	}
	return c, nil
}
func nativeBindingHash(b runtime.NativeHistoryBinding) string {
	data, _ := json.Marshal(b)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func nativeHistoryParams(raw json.RawMessage) (nativeHistoryArgs, *hostipc.Error) {
	var in nativeHistoryArgs
	fail := func() (nativeHistoryArgs, *hostipc.Error) {
		return in, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_history_args_invalid", "run_history accepts only run_id, cursor and limit")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return fail()
	}
	for k, v := range fields {
		if k != "run_id" && k != "cursor" && k != "limit" || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return fail()
		}
	}
	keys := json.NewDecoder(bytes.NewReader(raw))
	if token, e := keys.Token(); e != nil || token != json.Delim('{') {
		return fail()
	}
	seen := map[string]bool{}
	for keys.More() {
		token, e := keys.Token()
		if e != nil {
			return fail()
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return fail()
		}
		seen[key] = true
		var value json.RawMessage
		if keys.Decode(&value) != nil {
			return fail()
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil {
		return fail()
	}
	if dec.Decode(new(any)) != io.EOF {
		return fail()
	}
	if !strings.HasPrefix(in.RunID, "run_") || len(in.RunID) <= 4 || len(in.RunID) > 256 || len(in.Cursor) > 8192 {
		return fail()
	}
	for _, r := range in.RunID[4:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return fail()
		}
	}
	if _, ok := fields["limit"]; ok && (in.Limit < 1 || in.Limit > 50) {
		return fail()
	}
	if in.Limit == 0 {
		in.Limit = 20
	}
	return in, nil
}
func (d *Daemon) runNativeHistory(ctx context.Context, in nativeHistoryArgs) (nativeHistoryDetail, *hostipc.Error) {
	out := nativeHistoryDetail{RuntimeViewVersion: 1, RunID: in.RunID, ServerTime: time.Now().UTC(), Status: "unavailable", Scope: "provider_session", Coverage: "partial", Entries: []nativeHistoryEntry{}}
	refusal := func(reason string) (nativeHistoryDetail, *hostipc.Error) {
		return out, hostipc.NewError(hostipc.CodeInvalidParams, reason, "native history cursor or source changed; refresh the selected Run")
	}
	if d.redactor.redact(in.RunID) != in.RunID {
		return nativeHistoryDetail{}, hostipc.NewError(hostipc.CodeInvalidParams, "runtime_history_args_invalid", "the selected Run identity is unsafe")
	}
	reader, ok := d.cfg.Agents.(nativeHistoryReader)
	if !ok || d.cfg.NativeFilesOnly {
		out.Reason = "reader_unavailable"
		return out, nil
	}
	b, err := reader.nativeHistoryBinding(ctx, in.RunID)
	if err != nil {
		if in.Cursor != "" {
			return refusal("runtime_history_binding_changed")
		}
		out.Reason = "unsafe_binding"
		if errors.Is(err, runtime.ErrNotFound) {
			out.Reason = "run_not_found"
		}
		return out, nil
	}
	for _, s := range []string{b.RunID, b.SessionID, b.ProjectID, b.ProviderSessionID, b.Provider} {
		if len(s) > 256 || d.redactor.redact(s) != s || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			out.Reason = "unsafe_binding"
			return out, nil
		}
	}
	out.SessionID, out.ProjectID, out.ProviderSessionID, out.Provider = b.SessionID, b.ProjectID, b.ProviderSessionID, b.Provider
	if b.ProviderSessionID == "" {
		if in.Cursor != "" {
			return refusal("runtime_history_binding_changed")
		}
		out.Reason = "no_binding"
		return out, nil
	}
	hash := nativeBindingHash(b)
	cur := nativeHistoryCursor{Binding: hash}
	if in.Cursor != "" {
		cur, err = d.nativeHistory.decode(in.Cursor)
		if err != nil {
			return refusal("runtime_history_cursor_invalid")
		}
		if cur.Binding != hash {
			return refusal("runtime_history_cursor_stale")
		}
	}
	snap, err := reader.nativeHistorySnapshot(ctx, b, cur.Position, in.Limit, cur.Revision)
	after, bindErr := reader.nativeHistoryBinding(ctx, in.RunID)
	if bindErr != nil || nativeBindingHash(after) != hash {
		return refusal("runtime_history_binding_changed")
	}
	if errors.Is(err, agentport.ErrHistoryChanged) {
		return refusal("runtime_history_source_changed")
	}
	if err != nil {
		out.Reason = "source_unavailable"
		if errors.Is(err, errNativeHistoryUnsupported) {
			out.Reason = "unsupported"
		} else if errors.Is(err, agentport.ErrHistoryUnsafe) {
			out.Reason = "unsafe_source"
		}
		return out, nil
	}
	page := snap.Page
	if page.Provider != b.Provider || page.Session.NativeID != b.NativeID || page.Session.Locator != b.Locator || snap.Revision == "" || len(snap.Revision) > 256 || page.NextCursor < cur.Position || page.NextCursor-cur.Position > int64(in.Limit) || (!page.EOF && page.NextCursor == cur.Position) {
		out.Reason = "unsafe_source"
		return out, nil
	}
	if cur.Revision != "" && cur.Revision != snap.Revision {
		return refusal("runtime_history_source_changed")
	}
	// Revisions are SHA256 fingerprints, never provider locators or native IDs.
	if decoded, e := hex.DecodeString(snap.Revision); e != nil || len(decoded) != 32 {
		out.Reason = "unsafe_source"
		return out, nil
	}
	out.Status = "available"
	out.SourceEOF = page.EOF
	if !page.EOF {
		out.NextCursor, err = d.nativeHistory.encode(nativeHistoryCursor{Binding: hash, Revision: snap.Revision, Position: page.NextCursor})
		if err != nil {
			return out, hostipc.NewError(hostipc.CodeInternal, "runtime_history_failed", "native history could not be read")
		}
	}
	var sequence int64
	index := -1
	base, _ := json.Marshal(out)
	totalBytes := len(base)
	for _, ev := range page.Entries {
		if ev.Source == nil || ev.Source.Sequence <= cur.Position || ev.Source.Sequence > page.NextCursor || ev.Source.Index < 0 || ev.Source.Sequence < sequence || (ev.Source.Sequence == sequence && ev.Source.Index <= index) {
			out.Status = "unavailable"
			out.Reason = "unsafe_source"
			out.Entries = []nativeHistoryEntry{}
			out.NextCursor = ""
			out.SourceEOF = false
			return out, nil
		}
		sequence, index = ev.Source.Sequence, ev.Source.Index
		if len(out.Entries) >= 200 {
			out.Truncated = true
			continue
		}
		row := nativeHistoryEntry{Sequence: sequence, Index: index}
		clean := func(s string) string {
			redacted := d.redactor.redact(s)
			for _, private := range []string{b.NativeID, b.Locator} {
				if private != "" {
					redacted = strings.ReplaceAll(redacted, private, "[redacted]")
				}
			}
			safe := strings.Map(func(r rune) rune {
				if unicode.IsControl(r) && r != '\n' && r != '\t' {
					return '\uFFFD'
				}
				return r
			}, redacted)
			bounded := runtime.BoundRunText(safe, 8192)
			row.Truncated = row.Truncated || bounded != s
			return bounded
		}
		row.Kind = clean(ev.Kind)
		row.Role = clean(ev.Role)
		row.ToolName = clean(ev.ToolName)
		row.ToolCallID = clean(ev.ToolCallID)
		row.Status = clean(ev.Status)
		row.Text = clean(ev.Text)
		if ev.At != nil && !ev.At.IsZero() {
			row.At = clean(ev.At.UTC().Format(time.RFC3339Nano))
		}
		wire, e := json.Marshal(row)
		extra := len(wire)
		if len(out.Entries) > 0 {
			extra++
		}
		if e != nil || totalBytes+extra > 480*1024 {
			out.Truncated = true
			continue
		}
		totalBytes += extra
		out.Entries = append(out.Entries, row)
		out.Truncated = out.Truncated || row.Truncated
	}
	return out, nil
}

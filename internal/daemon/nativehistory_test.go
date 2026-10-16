package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

type nativeHistoryFixtureProvider struct {
	calls int
	read  func(context.Context, agentport.SessionRef, int64, int, string) (agentport.SessionSnapshot, error)
}

func (p *nativeHistoryFixtureProvider) Describe() agentport.Description {
	panic("history called Describe")
}
func (p *nativeHistoryFixtureProvider) Health(context.Context) agentport.Health {
	panic("history called Health")
}
func (p *nativeHistoryFixtureProvider) Start(context.Context, agentport.StartSpec) (agentport.Execution, error) {
	panic("history called Start")
}
func (p *nativeHistoryFixtureProvider) ReadSessionSnapshot(ctx context.Context, r agentport.SessionRef, pos int64, limit int, rev string) (agentport.SessionSnapshot, error) {
	p.calls++
	return p.read(ctx, r, pos, limit, rev)
}

func nativeHistoryFixture(t *testing.T, d *Daemon) *nativeHistoryFixtureProvider {
	t.Helper()
	s := d.cfg.Store.(*runtimeStoreAdapter).store
	if err := s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_history", Name: "fixture"}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{ID: "ses_history", ProjectID: "prj_history", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{ID: "run_history", SessionID: "ses_history", ProjectID: "prj_history", Kind: runtime.RunAgent, Provider: "omp", Status: runtime.RunRunning, CreatedAt: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.BindRunProviderSession("run_history", runtime.ProviderSession{ID: "psn_history", Provider: "omp", ProjectID: "prj_history", NativeID: "native-private-history", Locator: "/private/native-history", CanHistory: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishRun("run_history", runtime.RunCompleted, runtime.RunResult{}, "", time.Now(), false); err != nil {
		t.Fatal(err)
	}
	p := &nativeHistoryFixtureProvider{}
	p.read = func(_ context.Context, r agentport.SessionRef, pos int64, limit int, rev string) (agentport.SessionSnapshot, error) {
		if r.NativeID != "native-private-history" || r.Locator != "/private/native-history" || limit < 1 {
			t.Fatal("untrusted source selection")
		}
		if rev != "" && rev != strings.Repeat("a", 64) {
			return agentport.SessionSnapshot{}, agentport.ErrHistoryChanged
		}
		at := time.Date(2026, 10, 16, 1, 2, 3, 0, time.UTC)
		return agentport.SessionSnapshot{Revision: strings.Repeat("a", 64), Page: agentport.SessionPage{Provider: "omp", Session: r, NextCursor: pos + 1, EOF: pos > 0, Entries: []agentport.Event{{Kind: "tool_result", Role: "tool", At: &at, ToolName: "shell", ToolCallID: "call_fixture", Status: "completed", Text: "fixture known-secret", Source: &agentport.SourcePosition{Sequence: pos + 1, Index: 0}}}}}, nil
	}
	agents, err := NewAgentRuntime(d.cfg.Store, map[string]agentport.Provider{"omp": p}, 1)
	if err != nil {
		t.Fatal(err)
	}
	d.cfg.Agents = agents
	d.redactor.register("known-secret")
	return p
}

func TestNativeHistorySignedIPCBindingCursorAndNoMutation(t *testing.T) {
	var rejected atomic.Bool
	d := credentialIPCTestDaemon(t, func(int) error {
		if rejected.Load() {
			return errors.New("signature changed")
		}
		return nil
	})
	p := nativeHistoryFixture(t, d)
	s := d.cfg.Store.(*runtimeStoreAdapter).store
	app, ctx := credentialIPCTestDial(t, d, hostipc.RoleApp, hostipc.CapRuntime)
	var out struct {
		Detail nativeHistoryDetail `json:"detail"`
	}
	request := func(args string) *hostipc.Error {
		return app.Call(ctx, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "run_history", Args: json.RawMessage(args)}, &out)
	}
	before, _ := s.JournalHead()
	stats, _ := s.Stats()
	if err := request(`{"run_id":"run_history","limit":1}`); err != nil {
		t.Fatal(err)
	}
	first := out.Detail
	if first.Status != "available" || first.ProviderSessionID != "psn_history" || first.SessionID != "ses_history" || first.ProjectID != "prj_history" || first.SourceEOF || first.NextCursor == "" || len(first.Entries) != 1 {
		t.Fatalf("wrong bound page: %+v", first)
	}
	row := first.Entries[0]
	if row.Text != "fixture [redacted]" || !row.Truncated || row.At != "2026-10-16T01:02:03Z" || row.Role != "tool" || row.ToolName != "shell" || row.ToolCallID != "call_fixture" || row.Status != "completed" {
		t.Fatalf("lost projection metadata: %+v", row)
	}
	wire, _ := json.Marshal(first)
	for _, secret := range []string{"native-private-history", "/private/native-history", "known-secret"} {
		if strings.Contains(string(wire), secret) {
			t.Fatal("private source leaked")
		}
	}
	args, _ := json.Marshal(nativeHistoryArgs{RunID: "run_history", Cursor: first.NextCursor, Limit: 1})
	if err := request(string(args)); err != nil || !out.Detail.SourceEOF || out.Detail.NextCursor != "" || out.Detail.Entries[0].Sequence != 2 {
		t.Fatalf("page two: %+v %v", out, err)
	}
	for _, raw := range []string{`{"run_id":"run_history","locator":"/elsewhere"}`, `{"run_id":"run_history","native_id":"foreign"}`, `{"run_id":"run_history","limit":0}`, `{"run_id":"run_history","limit":51}`, `{"run_id":"run_history","cursor":null}`, `{"run_id":"run_history","run_id":"run_foreign"}`, `{"run_id":"run_history","cursor":"tampered"}`} {
		if err := request(raw); err == nil {
			t.Fatalf("accepted unsafe arguments %s", raw)
		}
	}
	// A legitimate cursor cannot be replayed against another Run or daemon key.
	afterReads, _ := s.JournalHead()
	statsAfterReads, _ := s.Stats()
	if before != afterReads || stats != statsAfterReads {
		t.Fatal("history read mutated durable state")
	}
	if err := s.Update(func(tx *runtime.Tx) error {
		return tx.PutRun(runtime.Run{ID: "run_history_other", SessionID: "ses_history", ProjectID: "prj_history", Provider: "omp", Kind: runtime.RunAgent, Status: runtime.RunCompleted, ProviderSessionID: "psn_history", CreatedAt: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	args, _ = json.Marshal(nativeHistoryArgs{RunID: "run_history_other", Cursor: first.NextCursor, Limit: 1})
	if err := request(string(args)); err == nil {
		t.Fatal("cross Run cursor accepted")
	}
	var fresh nativeHistoryGate
	if _, err := fresh.decode(first.NextCursor); err == nil {
		t.Fatal("cross daemon cursor accepted")
	}
	if _, err := d.nativeHistory.decode(first.NextCursor + "A"); err == nil {
		t.Fatal("tampered cursor accepted")
	}
	binding, bindErr := s.ResolveNativeHistoryBinding(ctx, "run_history")
	if bindErr != nil {
		t.Fatal(bindErr)
	}
	binding.StoreID = strings.Repeat("f", 32)
	foreignCursor, encodeErr := d.nativeHistory.encode(nativeHistoryCursor{Binding: nativeBindingHash(binding), Revision: strings.Repeat("a", 64), Position: 1})
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	args, _ = json.Marshal(nativeHistoryArgs{RunID: "run_history", Cursor: foreignCursor, Limit: 1})
	if err := request(string(args)); err == nil {
		t.Fatal("cursor for different Store installation was accepted")
	}
	for _, role := range []hostipc.Role{hostipc.RoleDiagnostics, hostipc.RoleHarness} {
		peer, pc := credentialIPCTestDial(t, d, role, hostipc.CapRuntime)
		credentialIPCRequireError(t, peer.Call(pc, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "run_history", Args: json.RawMessage(`{"run_id":"run_history"}`)}, &out), hostipc.CodeRoleForbidden, "")
	}
	noCap, nc := credentialIPCTestDial(t, d, hostipc.RoleApp)
	credentialIPCRequireError(t, noCap.Call(nc, hostipc.MethodRuntimeCommand, runtimeCommandInput{Command: "run_history", Args: json.RawMessage(`{"run_id":"run_history"}`)}, &out), hostipc.CodeRoleForbidden, "runtime_command_app_only")
	rejected.Store(true)
	credentialIPCRequireError(t, request(`{"run_id":"run_history"}`), hostipc.CodeUnauthorizedPeer, "runtime_command_signature_invalid")
	rejected.Store(false)
	after, _ := s.JournalHead()
	if before != after {
		t.Fatal("history read mutated journal")
	}
	if p.calls != 2 {
		t.Fatalf("refused requests accessed provider: %d", p.calls)
	}
}

func TestNativeHistorySourceErrorsClosureAndBindingRecheck(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	p := nativeHistoryFixture(t, d)
	s := d.cfg.Store.(*runtimeStoreAdapter).store
	for _, test := range []struct {
		err     error
		reason  string
		refused bool
	}{{errors.New("/private/raw known-secret"), "source_unavailable", false}, {agentport.ErrHistoryUnavailable, "source_unavailable", false}, {agentport.ErrHistoryUnsafe, "unsafe_source", false}, {agentport.ErrHistoryChanged, "", true}} {
		p.read = func(context.Context, agentport.SessionRef, int64, int, string) (agentport.SessionSnapshot, error) {
			return agentport.SessionSnapshot{}, test.err
		}
		out, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Limit: 1})
		if (err != nil) != test.refused || out.Reason != test.reason || len(out.Entries) != 0 || out.NextCursor != "" {
			t.Fatalf("unsafe error response %+v %v", out, err)
		}
	}
	// A valid read result must still be discarded if durable ownership changes.
	p.read = func(_ context.Context, r agentport.SessionRef, _ int64, _ int, _ string) (agentport.SessionSnapshot, error) {
		err := s.Update(func(tx *runtime.Tx) error {
			b, e := tx.GetProviderSession("psn_history")
			if e != nil {
				return e
			}
			b.Locator = "/private/replaced"
			return tx.PutProviderSession(*b)
		})
		if err != nil {
			t.Fatal(err)
		}
		return agentport.SessionSnapshot{Revision: strings.Repeat("a", 64), Page: agentport.SessionPage{Provider: "omp", Session: r, EOF: true}}, nil
	}
	if _, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Limit: 1}); err == nil || err.Data.Reason != "runtime_history_binding_changed" {
		t.Fatal("binding changed during read was accepted")
	}
	// Foreign linked Runs reject before touching the native source.
	if err := s.Update(func(tx *runtime.Tx) error {
		if e := tx.PutSession(runtime.Session{ID: "ses_foreign_history", ProjectID: "prj_history", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen}); e != nil {
			return e
		}
		return tx.PutRun(runtime.Run{ID: "run_foreign_history", SessionID: "ses_foreign_history", ProjectID: "prj_history", Provider: "omp", Kind: runtime.RunAgent, Status: runtime.RunCompleted, ProviderSessionID: "psn_history", CreatedAt: time.Now()})
	}); err != nil {
		t.Fatal(err)
	}
	calls := p.calls
	out, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Limit: 1})
	if err != nil || out.Reason != "unsafe_binding" || p.calls != calls {
		t.Fatal("foreign ownership read native store")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	out, err = d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Limit: 1})
	if err != nil || out.Status != "unavailable" || p.calls != calls {
		t.Fatal("closed store reached native source")
	}
}

func TestNativeHistoryBoundsArchivedScopeAndRevisionFence(t *testing.T) {
	d := credentialIPCTestDaemon(t, func(int) error { return nil })
	p := nativeHistoryFixture(t, d)
	s := d.cfg.Store.(*runtimeStoreAdapter).store
	if err := s.Update(func(tx *runtime.Tx) error {
		session, e := tx.GetSession("ses_history")
		if e != nil {
			return e
		}
		session.Status = runtime.SessionArchived
		return tx.PutSession(*session)
	}); err != nil {
		t.Fatal(err)
	}
	p.read = func(_ context.Context, r agentport.SessionRef, pos int64, _ int, rev string) (agentport.SessionSnapshot, error) {
		if rev != "" {
			return agentport.SessionSnapshot{}, agentport.ErrHistoryChanged
		}
		page := agentport.SessionPage{Provider: "omp", Session: r, NextCursor: pos + 1}
		for i := range 250 {
			page.Entries = append(page.Entries, agentport.Event{Kind: "tool_result", Role: "known-secret", Text: strings.Repeat("x", 8185) + "known-secret" + strings.Repeat("z", 10000), ToolName: "known-secret", ToolCallID: "known-secret", Status: "known-secret", Source: &agentport.SourcePosition{Sequence: pos + 1, Index: i}})
		}
		return agentport.SessionSnapshot{Page: page, Revision: strings.Repeat("a", 64)}, nil
	}
	out, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Limit: 1})
	if err != nil || out.Status != "available" || !out.Truncated || len(out.Entries) == 0 || len(out.Entries) > 200 || out.NextCursor == "" {
		t.Fatalf("bounded archived projection failed: %+v %v", out, err)
	}
	wire, _ := json.Marshal(out)
	if len(wire) > 480*1024 || strings.Contains(string(wire), "known-secret") {
		t.Fatal("history byte bound or decoded metadata redaction failed")
	}
	for _, row := range out.Entries {
		if len(row.Text) > 8192 || !row.Truncated || row.Role != "[redacted]" || row.ToolName != "[redacted]" || row.Status != "[redacted]" || row.ToolCallID != "[redacted]" || row.At != "" {
			t.Fatal("field bound or redaction failed")
		}
		if strings.HasSuffix(row.Text, "known-s") {
			t.Fatal("secret was truncated before redaction")
		}
	}
	if _, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Cursor: out.NextCursor, Limit: 1}); err == nil || err.Data.Reason != "runtime_history_source_changed" {
		t.Fatal("revision replacement was accepted")
	}
	calls := p.calls
	if err := s.Update(func(tx *runtime.Tx) error {
		b, e := tx.GetProviderSession("psn_history")
		if e != nil {
			return e
		}
		b.CanHistory = false
		return tx.PutProviderSession(*b)
	}); err != nil {
		t.Fatal(err)
	}
	unavailable, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Limit: 1})
	if err != nil || unavailable.Reason != "unsupported" || p.calls != calls || len(unavailable.Entries) != 0 || unavailable.SourceEOF || unavailable.NextCursor != "" {
		t.Fatal("unsupported source was executed")
	}
	if _, err := d.runNativeHistory(context.Background(), nativeHistoryArgs{RunID: "run_history", Cursor: out.NextCursor, Limit: 1}); err == nil || err.Data.Reason != "runtime_history_cursor_stale" {
		t.Fatal("changed full binding accepted old cursor")
	}
}

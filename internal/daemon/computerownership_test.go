package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

func computerOwnershipFixture(t *testing.T, engine bool) (*Daemon, *runtimeStoreAdapter, *engineApp) {
	t.Helper()
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_local"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Tunnel.ControlPlaneTunnelID = "ownership"
	})
	d.guardAllowForTests = true
	adapter := store.(*runtimeStoreAdapter)
	if err := adapter.ResolveSession("ses_remote", string(CallerRemoteAI)); err != nil {
		t.Fatal(err)
	}
	var app *engineApp
	if engine {
		app = newEngineApp(t, d)
		grantComputerAccess(t, d, CallerLocalMCP, true)
		grantComputerAccess(t, d, CallerRemoteAI, true)
	}
	return d, adapter, app
}

func seedOwnedComputer(t *testing.T, store *runtimeStoreAdapter, id, parent string) {
	t.Helper()
	if _, err := store.CreateComputerSession(ComputerSessionSpec{
		ID: id, SessionID: parent, Target: "display:main", CanObserve: true, CanInput: true,
		GrantedVerbs: []string{verbComputerObserve, verbComputerInput},
		LeaseHolder:  "caller:test", LeaseExpires: time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
}

func ownershipProbe(t *testing.T, d *Daemon, class CallerClass, tool, id string, extra map[string]any) MCPProbeResult {
	t.Helper()
	token := ""
	if class == CallerRemoteAI {
		token = d.token
	}
	args := map[string]any{"computer_session_id": id}
	if tool == "computer_stop" {
		args["idempotency_key"] = "ownership-stop-" + id
	}
	for key, value := range extra {
		args[key] = value
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := ProbeMCP(ctx, d.cfg.MCPSocket, token, tool, args)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func requireComputerForeign(t *testing.T, out MCPProbeResult) {
	t.Helper()
	if !out.IsError || !strings.Contains(out.Text, "permission_denied") || !strings.Contains(out.Text, "session_not_owned") {
		t.Fatalf("foreign operation was not refused by ownership: %+v", out)
	}
	if len(out.Structured) != 0 && string(out.Structured) != "null" && string(out.Structured) != "{}" {
		t.Fatalf("foreign operation leaked protected structured output: %s", out.Structured)
	}
}

func computerDurableSnapshot(t *testing.T, store *runtimeStoreAdapter, id string) (*runtime.ComputerSession, []runtime.Event) {
	t.Helper()
	record, err := store.store.GetComputerSession(id)
	if err != nil {
		t.Fatal(err)
	}
	events, err := store.store.EventsAfter(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return record, events
}

func TestComputerOwnershipUnixIngressWithoutApp(t *testing.T) {
	d, store, _ := computerOwnershipFixture(t, false)
	for _, tc := range []struct {
		owner   CallerClass
		foreign CallerClass
		parent  string
	}{
		{CallerLocalMCP, CallerRemoteAI, "ses_local"},
		{CallerRemoteAI, CallerLocalMCP, "ses_remote"},
	} {
		for _, parentStatus := range []runtime.SessionStatus{runtime.SessionOpen, runtime.SessionArchived} {
			for _, state := range []runtime.ComputerSessionState{runtime.ComputerStarting, runtime.ComputerSuspended, runtime.ComputerClosed, runtime.ComputerFailed} {
				t.Run(fmt.Sprintf("%s/%s/%s", tc.owner, parentStatus, state), func(t *testing.T) {
					id := fmt.Sprintf("cmp_%s_%s_%s", tc.owner, parentStatus, state)
					seedOwnedComputer(t, store, id, tc.parent)
					if err := store.store.Update(func(tx *runtime.Tx) error {
						parent, err := tx.GetSession(tc.parent)
						if err != nil {
							return err
						}
						parent.Status = parentStatus
						if err := tx.PutSession(*parent); err != nil {
							return err
						}
						computer, err := tx.GetComputerSession(id)
						if err != nil {
							return err
						}
						computer.State = state
						return tx.PutComputerSession(*computer)
					}); err != nil {
						t.Fatal(err)
					}
					before, eventsBefore := computerDurableSnapshot(t, store, id)
					for _, tool := range []string{"computer_status", "computer_stop", "computer_observe", "computer_action"} {
						var extra map[string]any
						if tool == "computer_action" {
							extra = map[string]any{"frame_id": "foreign-frame", "actions": []map[string]any{{"kind": "move", "x": 1, "y": 1}}}
						}
						requireComputerForeign(t, ownershipProbe(t, d, tc.foreign, tool, id, extra))
					}
					after, eventsAfter := computerDurableSnapshot(t, store, id)
					if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(eventsBefore, eventsAfter) {
						t.Fatal("foreign calls changed durable SQLite state or journal")
					}
					if out := ownershipProbe(t, d, tc.owner, "computer_status", id, nil); out.IsError {
						t.Fatalf("owner historical status: %+v", out)
					}
					if out := ownershipProbe(t, d, tc.owner, "computer_stop", id, nil); out.IsError {
						t.Fatalf("owner stop without App/grant: %+v", out)
					}
					closed, _ := computerDurableSnapshot(t, store, id)
					if state != runtime.ComputerFailed && closed.State != runtime.ComputerClosed {
						t.Fatalf("owner stop did not close: %+v", closed)
					}
				})
			}
		}
	}
}

func TestComputerOwnershipUnixIngressBeforeEngine(t *testing.T) {
	d, store, app := computerOwnershipFixture(t, true)
	for _, tc := range []struct {
		owner, foreign CallerClass
		parent         string
	}{
		{CallerLocalMCP, CallerRemoteAI, "ses_local"},
		{CallerRemoteAI, CallerLocalMCP, "ses_remote"},
	} {
		t.Run(string(tc.owner), func(t *testing.T) {
			id := "cmp_engine_" + string(tc.owner)
			seedOwnedComputer(t, store, id, tc.parent)
			before, eventsBefore := computerDurableSnapshot(t, store, id)
			callsBefore := app.calls.Load()
			for _, tool := range []string{"computer_status", "computer_stop", "computer_observe", "computer_action"} {
				var extra map[string]any
				if tool == "computer_action" {
					extra = map[string]any{"frame_id": "foreign-frame", "actions": []map[string]any{{"kind": "move", "x": 1, "y": 1}}}
				}
				requireComputerForeign(t, ownershipProbe(t, d, tc.foreign, tool, id, extra))
			}
			after, eventsAfter := computerDurableSnapshot(t, store, id)
			if app.calls.Load() != callsBefore || !reflect.DeepEqual(before, after) || !reflect.DeepEqual(eventsBefore, eventsAfter) {
				t.Fatal("foreign call reached engine/control/close or changed durable state")
			}
			// Preserve the owner's existing engine policy for a suspended child
			// under an archived parent; only the App decides volatile readiness.
			if err := store.store.Update(func(tx *runtime.Tx) error {
				parent, err := tx.GetSession(tc.parent)
				if err != nil {
					return err
				}
				parent.Status = runtime.SessionArchived
				if err := tx.PutSession(*parent); err != nil {
					return err
				}
				computer, err := tx.GetComputerSession(id)
				if err != nil {
					return err
				}
				computer.State = runtime.ComputerSuspended
				return tx.PutComputerSession(*computer)
			}); err != nil {
				t.Fatal(err)
			}
			out := ownershipProbe(t, d, tc.owner, "computer_observe", id, nil)
			if out.IsError {
				t.Fatalf("owner observe: %+v", out)
			}
			var observation computerObserveOutput
			if err := json.Unmarshal([]byte(out.Text), &observation); err != nil || observation.Frame == nil {
				t.Fatalf("owner frame metadata: %s (%v)", out.Text, err)
			}
			out = ownershipProbe(t, d, tc.owner, "computer_action", id, map[string]any{
				"frame_id": observation.Frame.FrameID, "actions": []map[string]any{{"kind": "move", "x": 1, "y": 1}},
			})
			if out.IsError {
				t.Fatalf("owner input/acquisition: %+v", out)
			}
			if app.calls.Load() != callsBefore+3 {
				t.Fatal("owner observe/control/act did not reach engine")
			}
			if out := ownershipProbe(t, d, tc.owner, "computer_stop", id, nil); out.IsError {
				t.Fatalf("owner stop: %+v", out)
			}
			if app.calls.Load() != callsBefore+4 {
				t.Fatal("owner stop did not reach engine")
			}
			if out := ownershipProbe(t, d, tc.owner, "computer_observe", id, nil); !out.IsError || !strings.Contains(out.Text, "session_terminal") {
				t.Fatalf("owner terminal observe: %+v", out)
			}
		})
	}
}

func TestComputerOwnershipInFlightParentLifecycle(t *testing.T) {
	d, store, app := computerOwnershipFixture(t, true)
	id := "cmp_inflight"
	seedOwnedComputer(t, store, id, "ses_local")
	entered, release := make(chan struct{}), make(chan struct{})
	app.client.Handle(hostipc.MethodComputerAct, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		app.calls.Add(1)
		close(entered)
		select {
		case <-release:
			return hostipc.ComputerActResult{Results: []hostipc.ComputerActionResult{{Kind: "wait", Accepted: true}}}, nil
		case <-ctx.Done():
			return nil, hostipc.NewError(-32603, "cancelled", "test cancelled")
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan *computerError, 1)
	go func() {
		_, _, cerr := d.actComputer(ctx, CallerLocalMCP, id, "frame-inflight", []hostipc.ComputerAction{{Kind: "wait"}}, false)
		done <- cerr
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("owner action did not reach engine")
	}
	defer close(release)
	parent, err := store.store.GetSession("ses_local")
	if err != nil {
		t.Fatal(err)
	}
	parent.CallerClass = runtime.CallerRemoteAI
	if err := store.store.Update(func(tx *runtime.Tx) error { return tx.PutSession(*parent) }); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("in-flight parent identity change: %v", err)
	}
	computer, err := store.store.GetComputerSession(id)
	if err != nil {
		t.Fatal(err)
	}
	computer.SessionID = "ses_remote"
	if err := store.store.Update(func(tx *runtime.Tx) error { return tx.PutComputerSession(*computer) }); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("in-flight child parent change: %v", err)
	}
	parent.CallerClass, parent.Status = runtime.CallerLocalMCP, runtime.SessionArchived
	if err := store.store.Update(func(tx *runtime.Tx) error { return tx.PutSession(*parent) }); err != nil {
		t.Fatal(err)
	}
	if err := store.OwnedSession("ses_local", string(CallerLocalMCP)); err == nil {
		t.Fatal("Browser open-only ownership changed")
	}
	requireComputerForeign(t, ownershipProbe(t, d, CallerRemoteAI, "computer_stop", id, nil))
	if out := ownershipProbe(t, d, CallerLocalMCP, "computer_status", id, nil); out.IsError {
		t.Fatalf("owner in-flight archived status: %+v", out)
	}
	if app.calls.Load() != 1 {
		t.Fatal("foreign stop reached engine while owner operation in flight")
	}
	// Complete the already-owned operation after the permitted lifecycle change.
	release <- struct{}{}
	select {
	case cerr := <-done:
		if cerr != nil {
			t.Fatalf("owner in-flight action: %+v", cerr)
		}
	case <-ctx.Done():
		t.Fatal("owner action did not complete")
	}
	if out := ownershipProbe(t, d, CallerLocalMCP, "computer_stop", id, nil); out.IsError {
		t.Fatalf("owner archived cleanup: %+v", out)
	}
}

func TestComputerStartForeignParentBeforeDesktopAuthorizationAndEngine(t *testing.T) {
	d, store, app := computerOwnershipFixture(t, true)
	for _, tc := range []struct {
		foreign CallerClass
		parent  string
	}{
		{CallerRemoteAI, "ses_local"},
		{CallerLocalMCP, "ses_remote"},
	} {
		before, err := store.store.EventsAfter(0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		token := ""
		if tc.foreign == CallerRemoteAI {
			token = d.token
		}
		out, err := ProbeMCP(context.Background(), d.cfg.MCPSocket, token, "computer_start", map[string]any{
			"session_id": tc.parent, "target_display_id": "main", "input": true, "idempotency_key": "foreign-start",
		})
		if err != nil {
			t.Fatal(err)
		}
		requireComputerForeign(t, out)
		_, cerr := d.startComputerSession(context.Background(), string(tc.foreign), tc.parent, "main", true, nil, "foreign-broker-start")
		if cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "session_not_owned" {
			t.Fatalf("foreign broker start: %+v", cerr)
		}
		after, err := store.store.EventsAfter(0, 1000)
		if err != nil {
			t.Fatal(err)
		}
		children, err := store.ListNonTerminalComputerSessions()
		if err != nil {
			t.Fatal(err)
		}
		var metadata map[string]json.RawMessage
		if len(out.Meta) != 0 {
			if err := json.Unmarshal(out.Meta, &metadata); err != nil {
				t.Fatal(err)
			}
		}
		if app.calls.Load() != 0 || len(children) != 0 || !reflect.DeepEqual(before, after) || metadata["codebridge/approval"] != nil {
			t.Fatalf("foreign start side effects: engine=%d children=%d journal_equal=%t approval_metadata=%t", app.calls.Load(), len(children), reflect.DeepEqual(before, after), metadata["codebridge/approval"] != nil)
		}
	}
}

func TestComputerStartDesktopOnlyStandaloneEmbeddedHub(t *testing.T) {
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Tunnel.ControlPlaneTunnelID = "tun_desktop_only"
	})
	d.guardAllowForTests = true
	d.SetLocalHubID("emb_desktop")
	d.SetRemoteHubID("hub_split_desktop")
	app := newEngineApp(t, d)
	adapter := store.(*runtimeStoreAdapter)
	ctx := context.Background()

	// Seed a project-bound session owned by the same embedded hub principal to
	// verify a Desktop-only caller never sees project-bound sessions via session_list.
	projRoot := t.TempDir()
	projRes, err := adapter.RegisterRuntimeProject(ctx, projectRegisterInput{
		Name:  "Hidden Project",
		Roots: []projectRootInput{{Path: projRoot, Writable: false}},
	})
	if err != nil {
		t.Fatal(err)
	}
	projID, _ := projRes["project_id"].(string)
	projSesRes, err := adapter.OpenRuntimeSession(ctx, sessionOpenInput{
		ProjectID:   projID,
		Title:       "Project Bound Secret",
		CallerClass: string(CallerRemoteAI),
		PrincipalID: "hub:embedded:emb_desktop",
	})
	if err != nil {
		t.Fatal(err)
	}
	projSesID, _ := projSesRes["session_id"].(string)

	// 1. Before any grant: computer_start (omitted session_id) and session_open({})
	// fail closed with zero DB or journal side effects.
	eventsBefore, err := adapter.store.EventsAfter(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	deniedStart, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !deniedStart.IsError || !strings.Contains(deniedStart.Text, "desktop_access_not_granted") {
		t.Fatalf("expected desktop_access_not_granted before grant, got %+v", deniedStart)
	}
	deniedOpen, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "session_open", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if !deniedOpen.IsError || !strings.Contains(deniedOpen.Text, "permission_denied") || !strings.Contains(deniedOpen.Text, "desktop_or_native_files_grant_required") {
		t.Fatalf("expected desktop_or_native_files_grant_required before grant, got %+v", deniedOpen)
	}
	eventsAfter, err := adapter.store.EventsAfter(0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(eventsBefore, eventsAfter) {
		t.Fatal("ungranted omitted session_id start/open mutated journal")
	}
	if sesList, err := adapter.store.ListSessions("", runtime.CallerRemoteAI, true); err != nil {
		t.Fatal(err)
	} else if len(sesList) != 1 || sesList[0].ID != projSesID {
		t.Fatalf("ungranted start/open created unexpected sessions: %+v", sesList)
	}

	// 2. Grant Desktop Access (observe-only, display "main") on remote:all only.
	if _, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass:   CallerRemoteAI,
		PrincipalID:   PrincipalAllRemote,
		CanInput:      false,
		Displays:      []string{"main"},
		AppSelectors:  []string{"*"},
		ConfirmAccess: true,
	}); err != nil {
		t.Fatal(err)
	}

	// Out-of-scope calls omitting session_id must fail closed before creating any session.
	eventsBefore, _ = adapter.store.EventsAfter(0, 1000)
	for _, args := range []map[string]any{
		{"target_display_id": "other", "input": false},
		{"target_display_id": "main", "input": true},
	} {
		out, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", args)
		if err != nil {
			t.Fatal(err)
		}
		if !out.IsError || !strings.Contains(out.Text, "native_computer_scope_denied") {
			t.Fatalf("expected native_computer_scope_denied for %v, got %+v", args, out)
		}
	}
	eventsAfter, _ = adapter.store.EventsAfter(0, 1000)
	if !reflect.DeepEqual(eventsBefore, eventsAfter) {
		t.Fatal("out-of-scope omitted session_id start mutated journal")
	}
	if sesList, err := adapter.store.ListSessions("", runtime.CallerRemoteAI, true); err != nil {
		t.Fatal(err)
	} else if len(sesList) != 1 || sesList[0].ID != projSesID {
		t.Fatalf("out-of-scope start created unexpected sessions: %+v", sesList)
	}

	// 3. Explicit fabricated session_id must fail closed AND preserve err.Detail on wire.
	callsBefore := app.calls.Load()
	eventsBefore, _ = adapter.store.EventsAfter(0, 1000)
	fabricated, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"session_id":        "gemini-cb-screen-inspect",
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil {
		t.Fatal(err)
	}
	requireComputerForeign(t, fabricated)
	if !strings.Contains(fabricated.Text, "omit session_id") || !strings.Contains(fabricated.Text, "session_open") {
		t.Fatalf("fabricated session_id error lost detail guidance: %q", fabricated.Text)
	}
	eventsAfter, _ = adapter.store.EventsAfter(0, 1000)
	if app.calls.Load() != callsBefore || !reflect.DeepEqual(eventsBefore, eventsAfter) {
		t.Fatal("fabricated session_id had engine or journal side effects")
	}

	// 4. Desktop-only Embedded Hub computer_start with omitted session_id and idempotency_key.
	started1, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil || started1.IsError {
		t.Fatalf("computer_start omitted session_id failed: err=%v out=%+v", err, started1)
	}
	var out1 computerSessionOutput
	if err := json.Unmarshal(started1.Structured, &out1); err != nil {
		t.Fatalf("decode started1: %v (%s)", err, started1.Structured)
	}
	if !strings.HasPrefix(out1.ComputerSessionID, "cmp_") || !strings.HasPrefix(out1.SessionID, "ses_") {
		t.Fatalf("unexpected ids in started1: %+v", out1)
	}
	parentRec, err := adapter.store.GetSession(out1.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if parentRec.ProjectID != "" || parentRec.CallerClass != runtime.CallerRemoteAI || parentRec.PrincipalID != "hub:embedded:emb_desktop" || parentRec.Status != runtime.SessionOpen {
		t.Fatalf("unexpected standalone parent session: %+v", parentRec)
	}
	if obs := ownershipProbe(t, d, CallerRemoteAI, "computer_observe", out1.ComputerSessionID, nil); !obs.IsError {
		t.Fatalf("expected tunnel caller denied observe on embedded hub session: %+v", obs)
	}
	embObs, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_observe", map[string]any{
		"computer_session_id": out1.ComputerSessionID,
	})
	if err != nil || embObs.IsError {
		t.Fatalf("embedded hub computer_observe failed: err=%v out=%+v", err, embObs)
	}

	// 5. Second computer_start with omitted session_id reuses the same standalone ses_...
	started2, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil || started2.IsError {
		t.Fatalf("second computer_start failed: err=%v out=%+v", err, started2)
	}
	var out2 computerSessionOutput
	if err := json.Unmarshal(started2.Structured, &out2); err != nil {
		t.Fatal(err)
	}
	if out2.SessionID != out1.SessionID {
		t.Fatalf("expected reused standalone session %s, got %s", out1.SessionID, out2.SessionID)
	}

	// 6. Foreign principals (OpenAI tunnel, Split Hub, local MCP) cannot status/observe/stop.
	for _, foreignToken := range []string{d.Token(), d.SplitHubToken(), ""} {
		for _, tool := range []string{"computer_status", "computer_observe", "computer_stop"} {
			args := map[string]any{"computer_session_id": out1.ComputerSessionID}
			if tool == "computer_stop" {
				args["idempotency_key"] = "foreign-stop"
			}
			res, err := ProbeMCP(ctx, d.cfg.MCPSocket, foreignToken, tool, args)
			if err != nil {
				t.Fatal(err)
			}
			requireComputerForeign(t, res)
		}
	}

	// 7. session_list via Embedded Hub (no Native Files grant) returns ONLY standalone session.
	listed, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "session_list", map[string]any{})
	if err != nil || listed.IsError {
		t.Fatalf("session_list desktop-only failed: err=%v out=%+v", err, listed)
	}
	var listOut projectManagementOutput
	if err := json.Unmarshal(listed.Structured, &listOut); err != nil {
		t.Fatalf("decode session_list: %v (%s)", err, listed.Structured)
	}
	if len(listOut.Sessions) != 1 || listOut.Sessions[0].SessionID != out1.SessionID || listOut.Sessions[0].ProjectID != "" {
		t.Fatalf("session_list leaked project-bound or wrong sessions: %+v", listOut.Sessions)
	}

	// 8. Stop both computer sessions, archive standalone session, confirm next start creates a new one.
	for _, cmpID := range []string{out1.ComputerSessionID, out2.ComputerSessionID} {
		stopped, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_stop", map[string]any{
			"computer_session_id": cmpID,
			"idempotency_key":     "stop-" + cmpID,
		})
		if err != nil || stopped.IsError {
			t.Fatalf("computer_stop %s failed: err=%v out=%+v", cmpID, err, stopped)
		}
	}
	archived, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "session_archive", map[string]any{
		"session_id": out1.SessionID,
	})
	if err != nil || archived.IsError {
		t.Fatalf("session_archive standalone failed: err=%v out=%+v", err, archived)
	}
	started3, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil || started3.IsError {
		t.Fatalf("third computer_start after archive failed: err=%v out=%+v", err, started3)
	}
	var out3 computerSessionOutput
	if err := json.Unmarshal(started3.Structured, &out3); err != nil {
		t.Fatal(err)
	}
	if out3.SessionID == out1.SessionID {
		t.Fatalf("expected new standalone session after archive, reused %s", out1.SessionID)
	}
	if stopped, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_stop", map[string]any{
		"computer_session_id": out3.ComputerSessionID,
		"idempotency_key":     "stop-out3",
	}); err != nil || stopped.IsError {
		t.Fatalf("computer_stop out3 failed: err=%v out=%+v", err, stopped)
	}

	// 9. Explicit standalone session_open({}) under Desktop Access works and is usable by computer_start.
	manualOpen, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "session_open", map[string]any{
		"title": "Standalone manual",
	})
	if err != nil || manualOpen.IsError {
		t.Fatalf("session_open({}) desktop-only failed: err=%v out=%+v", err, manualOpen)
	}
	var manualOut projectManagementOutput
	if err := json.Unmarshal(manualOpen.Structured, &manualOut); err != nil || manualOut.Session == nil {
		t.Fatalf("decode manual session_open: %v (%s)", err, manualOpen.Structured)
	}
	if manualOut.Session.ProjectID != "" || !strings.HasPrefix(manualOut.Session.SessionID, "ses_") {
		t.Fatalf("unexpected manual standalone session: %+v", manualOut.Session)
	}
	started4, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"session_id":        manualOut.Session.SessionID,
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil || started4.IsError {
		t.Fatalf("computer_start with manual standalone session failed: err=%v out=%+v", err, started4)
	}
	var out4 computerSessionOutput
	if err := json.Unmarshal(started4.Structured, &out4); err != nil {
		t.Fatal(err)
	}
	if out4.SessionID != manualOut.Session.SessionID {
		t.Fatalf("expected manual session %s, got %s", manualOut.Session.SessionID, out4.SessionID)
	}
}

func TestRevokeNativeComputerTrustMultiPrincipal(t *testing.T) {
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Tunnel.ControlPlaneTunnelID = "tun_dedicated"
	})
	d.guardAllowForTests = true
	d.SetLocalHubID("emb_revoke")
	newEngineApp(t, d)
	adapter := store.(*runtimeStoreAdapter)
	ctx := context.Background()

	if _, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass:   CallerRemoteAI,
		PrincipalID:   "tunnel:tun_dedicated",
		CanInput:      false,
		Displays:      []string{"*"},
		AppSelectors:  []string{"*"},
		ConfirmAccess: true,
	}); err != nil {
		t.Fatal(err)
	}
	allGrant, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass:   CallerRemoteAI,
		PrincipalID:   PrincipalAllRemote,
		CanInput:      false,
		Displays:      []string{"*"},
		AppSelectors:  []string{"*"},
		ConfirmAccess: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	embStart, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.EmbeddedHubToken(), "computer_start", map[string]any{
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil || embStart.IsError {
		t.Fatalf("embedded hub start failed: err=%v out=%+v", err, embStart)
	}
	var embOut computerSessionOutput
	if err := json.Unmarshal(embStart.Structured, &embOut); err != nil {
		t.Fatal(err)
	}

	tunStart, err := ProbeMCP(ctx, d.cfg.MCPSocket, d.Token(), "computer_start", map[string]any{
		"target_display_id": "main",
		"input":             false,
	})
	if err != nil || tunStart.IsError {
		t.Fatalf("tunnel start failed: err=%v out=%+v", err, tunStart)
	}
	var tunOut computerSessionOutput
	if err := json.Unmarshal(tunStart.Structured, &tunOut); err != nil {
		t.Fatal(err)
	}

	if _, err := d.revokeNativeComputerTrust(ctx, allGrant.ID); err != nil {
		t.Fatalf("revokeNativeComputerTrust(remote:all): %v", err)
	}

	embRec, err := adapter.store.GetComputerSession(embOut.ComputerSessionID)
	if err != nil {
		t.Fatal(err)
	}
	if embRec.State != runtime.ComputerClosed {
		t.Fatalf("embedded hub computer session should be closed after remote:all revoke, got %s", embRec.State)
	}
	tunRec, err := adapter.store.GetComputerSession(tunOut.ComputerSessionID)
	if err != nil {
		t.Fatal(err)
	}
	if tunRec.State == runtime.ComputerClosed || tunRec.State == runtime.ComputerFailed {
		t.Fatalf("dedicated tunnel computer session must remain active after remote:all revoke, got %s", tunRec.State)
	}
}

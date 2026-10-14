package daemon

import (
	"context"
	"encoding/json"
	"fmt"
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
		if engine {
			cfg.ComputerPolicy = ComputerPolicyAllow
		}
	})
	d.guardAllowForTests = true
	adapter := store.(*runtimeStoreAdapter)
	if err := adapter.ResolveSession("ses_remote", string(CallerRemoteAI)); err != nil {
		t.Fatal(err)
	}
	var app *engineApp
	if engine {
		app = newEngineApp(t, d)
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
			if err := json.Unmarshal(out.Structured, &observation); err != nil || observation.Frame == nil {
				t.Fatalf("owner frame: %s (%v)", out.Structured, err)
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

func TestComputerStartForeignParentBeforeApprovalAndEngine(t *testing.T) {
	for _, policy := range []ComputerPolicy{ComputerPolicyAsk, ComputerPolicyAllow} {
		t.Run(string(policy), func(t *testing.T) {
			d, store, app := computerOwnershipFixture(t, policy == ComputerPolicyAllow)
			if app == nil {
				app = newEngineApp(t, d)
			}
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
				// The broker entry point also refuses before consuming any grant.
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
		})
	}
}

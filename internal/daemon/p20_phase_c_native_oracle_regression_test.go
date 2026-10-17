package daemon

import (
	"encoding/json"
	"testing"

	"github.com/edynasty/codebridge/internal/agentprovider"
	"github.com/edynasty/codebridge/internal/runtime"
)

func TestP20NativeToolOracleRequiresObservedSuccessfulSingleClick(t *testing.T) {
	for _, test := range []struct {
		name       string
		actions    []browserAction
		result     browserResultOutput
		followUp   bool
		wantError  bool
		wantMarker bool
	}{
		{name: "action_observation", actions: []browserAction{{Kind: "click", Ref: "commit"}}, result: browserResultOutput{BrowserSessionID: "bws_native", OperationID: "op_commit", Actions: []browserActionResult{{Index: 0, Status: "completed"}}, Observation: &observationOutput{BrowserSessionID: "bws_native", ObservationID: "obs_after", Title: "P20_NATIVE_TASK_COMPLETE"}}, wantMarker: true},
		{name: "transition_requires_followup", actions: []browserAction{{Kind: "click", Ref: "commit"}}, result: browserResultOutput{BrowserSessionID: "bws_native", OperationID: "op_commit", Actions: []browserActionResult{{Index: 0, Status: "completed"}}, ObservationUnavailable: "transition"}, followUp: true, wantMarker: true},
		{name: "parent_dom_cannot_substitute_for_missing_model_observation", actions: []browserAction{{Kind: "click", Ref: "commit"}}, result: browserResultOutput{BrowserSessionID: "bws_native", OperationID: "op_commit", Actions: []browserActionResult{{Index: 0, Status: "completed"}}, ObservationUnavailable: "transition"}},
		{name: "extra_action_in_one_callback", actions: []browserAction{{Kind: "click", Ref: "commit"}, {Kind: "click", Ref: "commit"}}, wantError: true},
		{name: "unobserved_target", actions: []browserAction{{Kind: "click", Ref: "other"}}, wantError: true},
		{name: "post_admission_error_not_transport_success", actions: []browserAction{{Kind: "click", Ref: "commit"}}, result: browserResultOutput{BrowserSessionID: "bws_native", OperationID: "op_commit", Actions: []browserActionResult{{Index: 0, Status: "unknown"}}, Error: &browserOperationError{Category: "unavailable"}}, wantError: true},
		{name: "wrong_browser_result", actions: []browserAction{{Kind: "click", Ref: "commit"}}, result: browserResultOutput{BrowserSessionID: "bws_foreign", OperationID: "op_commit", Actions: []browserActionResult{{Index: 0, Status: "completed"}}}, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			oracle := newP20NativeToolOracle()
			emit := func(kind, id, tool string, args, result any) error {
				raw, err := json.Marshal(map[string]any{"type": kind, "toolCallId": id, "toolName": tool, "args": args, "result": result})
				if err != nil {
					t.Fatal(err)
				}
				return oracle.record(raw, "bws_native")
			}
			result := func(body any) map[string]any {
				text, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				return map[string]any{"content": []map[string]string{{"type": "text", "text": string(text)}}}
			}
			before := observationOutput{BrowserSessionID: "bws_native", ObservationID: "obs_before", Targets: []obsTargetOutput{{Name: "Commit task", Ref: "commit"}}}
			if emit("tool_execution_start", "observe", "browser_observe", nil, nil) != nil || emit("tool_execution_end", "observe", "browser_observe", nil, result(before)) != nil {
				t.Fatal("legitimate initial observation rejected")
			}
			err := emit("tool_execution_start", "act", "browser_act", browserActInput{Actions: test.actions}, nil)
			if err == nil {
				err = emit("tool_execution_end", "act", "browser_act", nil, result(test.result))
			}
			if err == nil && test.followUp {
				err = emit("tool_execution_start", "verify", "browser_observe", nil, nil)
				if err == nil {
					err = emit("tool_execution_end", "verify", "browser_observe", nil, result(observationOutput{BrowserSessionID: "bws_native", ObservationID: "obs_after", Title: "P20_NATIVE_TASK_COMPLETE"}))
				}
			}
			if (err != nil) != test.wantError || oracle.CommitVisible != test.wantMarker {
				t.Fatalf("unsafe qualification verdict: error=%v visible=%t", err, oracle.CommitVisible)
			}
		})
	}
}

func TestP20NativeAttemptsCannotHideBeforeBrokerJournal(t *testing.T) {
	calls := map[string]int{"browser_status": 1, "browser_observe": 1, "browser_act": 1}
	oracle := newP20NativeToolOracle()
	oracle.Calls, oracle.Results = calls, calls
	measured := map[string]p20NativeCallbackCounts{}
	for _, name := range agentprovider.BrowserTools() {
		measured[name] = p20NativeCallbackCounts{Attempted: calls[name], Completed: calls[name]}
	}
	if !p20NativeCallbacksReconciled(calls, calls, oracle, measured) {
		t.Fatal("legitimate exact native callbacks rejected")
	}
	measured["browser_navigate"] = p20NativeCallbackCounts{Attempted: 1, Failed: 1}
	if p20NativeCallbacksReconciled(calls, calls, oracle, measured) {
		t.Fatal("pre-Journal forbidden attempt was hidden by later successful callbacks")
	}
}

func TestP20NativeJournalReachesTerminalBeyondDefaultPage(t *testing.T) {
	_, store, _, in := projectDaemonFixture(t)
	err := store.store.Update(func(tx *runtime.Tx) error {
		for index := range 600 {
			kind := "run.provider_event"
			if index == 599 {
				kind = "run.completed"
			}
			if _, err := tx.AppendEvent(runtime.Event{Stream: runtime.StreamRun("run_paged_native"), SessionID: in.SessionID, ProjectID: in.ProjectID, Kind: kind, Payload: `{}`}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	events, err := p20NativeJournal(store.store, runtime.StreamRun("run_paged_native"), 0)
	if err != nil || len(events) != 600 || events[len(events)-1].Kind != "run.completed" {
		t.Fatal("native qualification lost the terminal event at a page boundary")
	}
	tail, err := p20NativeJournal(store.store, runtime.StreamRun("run_paged_native"), events[598].Seq)
	if err != nil || len(tail) != 1 || tail[0].Kind != "run.completed" {
		t.Fatal("native qualification included prior operations beyond its watermark")
	}
}

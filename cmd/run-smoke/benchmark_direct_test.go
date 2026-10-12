package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/edynasty/codebridge/internal/daemon"
)

func TestDirectBaselineCitesFreshObservationAndStopsUnknownEffect(t *testing.T) {
	observes, acts := 0, 0
	measurement := benchmarkExecution{}
	caller := &directBenchmarkCaller{browser: "bws_owned", page: "page_owned", measurement: &measurement}
	caller.call = func(tool string, args map[string]any) (daemon.MCPProbeResult, error) {
		if args["session_id"] != "ses_smoke" || args["browser_session_id"] != "bws_owned" || args["page_id"] != "page_owned" {
			t.Fatal("lost owned caller binding")
		}
		if tool == "browser_observe" {
			observes++
			return daemon.MCPProbeResult{Structured: json.RawMessage(fmt.Sprintf(`{"observation_id":"obs_%d","targets":[{"ref":"ref_%d","name":"Save","enabled":true,"visible":true,"allowed_actions":["click"]}]}`, observes, observes))}, nil
		}
		if tool != "browser_act" {
			t.Fatalf("unexpected authority %s", tool)
		}
		acts++
		if args["observation_id"] != fmt.Sprintf("obs_%d", observes) {
			t.Fatal("reused stale observation")
		}
		actions := args["actions"].([]any)
		if actions[0].(map[string]any)["ref"] != fmt.Sprintf("ref_%d", observes) {
			t.Fatal("reused stale target")
		}
		status := "completed"
		if acts == 2 {
			status = "unknown"
		}
		return daemon.MCPProbeResult{Structured: json.RawMessage(fmt.Sprintf(`{"actions":[{"status":%q}]}`, status))}, nil
	}
	if err := caller.action("click", "Save", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := caller.action("click", "Save", "", ""); err == nil {
		t.Fatal("unknown effect was credited as complete")
	}
	if observes != 2 || acts != 2 || measurement.BrowserCalls != 4 {
		t.Fatal("unknown effect replayed or call accounting lost")
	}
}

func TestDirectBaselineRefusesAmbiguousOrIneligibleObservedTarget(t *testing.T) {
	for _, targets := range []string{
		`[{"ref":"r1","name":"Save","enabled":true,"visible":true,"allowed_actions":["click"]},{"ref":"r2","name":"Save","enabled":true,"visible":true,"allowed_actions":["click"]}]`,
		`[{"ref":"r1","name":"Save","enabled":false,"visible":true,"allowed_actions":["click"]}]`,
		`[{"ref":"r1","name":"Save","enabled":true,"visible":true,"allowed_actions":["fill"]}]`,
	} {
		measurement := benchmarkExecution{}
		caller := &directBenchmarkCaller{measurement: &measurement}
		caller.call = func(tool string, _ map[string]any) (daemon.MCPProbeResult, error) {
			if tool != "browser_observe" {
				t.Fatal("ambiguous/ineligible target dispatched")
			}
			return daemon.MCPProbeResult{Structured: json.RawMessage(`{"observation_id":"obs","targets":` + targets + `}`)}, nil
		}
		if err := caller.action("click", "Save", "", ""); err == nil {
			t.Fatal("ambiguous/ineligible target accepted")
		}
	}
}

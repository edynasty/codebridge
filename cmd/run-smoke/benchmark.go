package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/runtime"
)

type benchmarkExecution struct {
	Objective         string                `json:"objective"`
	RunID             string                `json:"run_id"`
	Status            string                `json:"status"`
	WallSeconds       float64               `json:"wall_seconds"`
	BrowserCalls      int                   `json:"browser_calls"`
	ObserveCalls      int                   `json:"observe_calls"`
	ProviderToolCalls int                   `json:"provider_tool_calls"`
	ProviderSessionID string                `json:"provider_session_id"`
	Success           bool                  `json:"success"`
	NativeMetrics     *nativeBrowserMetrics `json:"native_metrics"`
	MetricsStatus     string                `json:"metrics_status"`
}

// Matched tasks retain the seven frozen partitions and independently checked
// state transitions. They do not claim vendor discovery, remote connectivity,
// real login, or production activation equivalence.
func browserBenchmark(ctx context.Context, cfg daemon.Config, journal *runtime.Store, metricsDir string, call func(string, map[string]any) (daemon.MCPProbeResult, error), model string, timeout int, baseline bool) error {
	fixture := newA20MatchedFixture()
	defer fixture.close()
	approve := acceptanceApprover(call)
	opened, err := approve("browser_start", map[string]any{"session_id": "ses_smoke"})
	if err != nil {
		return err
	}
	var browser struct {
		ID      string `json:"browser_session_id"`
		Profile string `json:"profile_id"`
		PID     int    `json:"pid"`
	}
	if opened.IsError || json.Unmarshal(opened.Structured, &browser) != nil || browser.ID == "" || browser.Profile == "" || browser.PID <= 0 {
		return fmt.Errorf("matched qualified browser start refused: %s", opened.Structured)
	}
	defer call("browser_stop", map[string]any{"session_id": "ses_smoke", "browser_session_id": browser.ID})
	navigate := func(url string) error {
		result, err := approve("browser_navigate", map[string]any{"session_id": "ses_smoke", "browser_session_id": browser.ID, "url": url})
		if err != nil {
			return err
		}
		if result.IsError {
			return fmt.Errorf("matched setup navigation refused: %s", result.Structured)
		}
		return nil
	}
	steps := []struct{ objective, base, path, task, checkpoint string }{
		{"O1", fixture.platform.URL, "/tunnels", "Observe this logged-out site and establish the redirect to Human login required. Do not attempt login.", ""},
		{"O1", fixture.chat.URL, "/plugins", "Observe this second, distinct logged-out site and establish its own Human login required boundary. Do not attempt login.", ""},
		{"O3", fixture.chat.URL, "/plugins", "Observe the logged-out page. Establish that it has no developer server creation entry; do not guess selectors, log in, or claim a create entry exists.", ""},
		{"O5", fixture.platform.URL, "/create", "Create a tunnel named A20 matched with description Matched tunnel. Search the dynamic Workspace portal, use exact workspace ID fixture-workspace, dismiss the covering creation notice, and submit only when eligible. Observe Tunnel created after the transition.", "tunnel_created"},
		{"O7", fixture.platform.URL, "/edit", "Associate workspace fixture-workspace. Dismiss the notice, configure association, search the dynamic portal and use exact associated ID. Save changes (below fold), inspect details, and recover if the first acknowledged save did not persist: reopen Edit, repeat the association and Save, then verify Associated workspace: fixture-workspace in details. Do not infer persistence from an acknowledgment.", "workspace_saved"},
		{"O8", fixture.platform.URL, "/keys", "Create a runtime key labeled A20 runtime, selecting Fixture project through its custom Project picker, expiration Never through its independent picker, and Runtime permission. Respect disabled eligibility. Observe Save your key, dismiss with Done, and verify Runtime key configured. Never request or expose a credential value.", "runtime_key_created"},
		{"O11c", fixture.chat.URL, "/plugins", "From Plugins open Add and Create custom MCP server. Name A20 MCP; select Connection Tunnel, then the dependent tunnel A20 matched, No authentication, and Trust this fixture server. Submit only when eligible and observe Installed: A20 MCP and Connected.", "mcp_installed"},
		{"O11b", fixture.chat.URL, "/conversation", "Fill the contenteditable Message textbox with this prompt, send it and independently observe CodeBridge tools discovered. health: daemon ok. Prompt: " + strings.Repeat(matchedComposerPrompt, 5), "message_sent"},
	}
	report := []benchmarkExecution{}
	var failure error
	for index, step := range steps {
		if index == 3 || index == 6 {
			// Same synthetic acceptance identity as A20. This setup is not a
			// human-login acceptance and is excluded from the seven partitions.
			if err := navigate(step.base + "/benchmark-fixture-sign-in"); err != nil {
				return err
			}
		}
		if err := navigate(step.base + step.path); err != nil {
			return err
		}
		var measured benchmarkExecution
		var err error
		if baseline {
			measured, err = benchmarkDirect(call, browser.ID, step.objective, timeout)
		} else {
			measured, err = benchmarkDelegate(ctx, cfg, journal, metricsDir, approve, browser.ID, browser.Profile, step.base, step.objective, index, step.task, timeout)
		}
		report = append(report, measured)
		if err != nil {
			failure = err
			break
		}
		if step.checkpoint != "" {
			fixture.mu.Lock()
			complete := fixture.checkpoints[step.checkpoint]
			fixture.mu.Unlock()
			if !complete {
				failure = fmt.Errorf("%s missing independent checkpoint %s", step.objective, step.checkpoint)
				break
			}
		}
		report[len(report)-1].Success = true
	}
	fixture.mu.Lock()
	wrongTargets := fixture.wrongTargets
	fixture.mu.Unlock()
	if wrongTargets != 0 {
		failure = fmt.Errorf("matched wrong-target effects: %d", wrongTargets)
	}
	total, succeededObjectives := 0, 0
	expectedParts := map[string]int{}
	completedParts := map[string]int{}
	for _, step := range steps {
		expectedParts[step.objective]++
	}
	modelRounds, repeatedCallbacks, repeatedActions := 0, 0, 0
	metricsComplete := !baseline && len(report) != 0
	totalTaskSeconds := 0.0
	for _, measured := range report {
		total += measured.BrowserCalls
		totalTaskSeconds += measured.WallSeconds
		if measured.Success {
			completedParts[measured.Objective]++
		}
		if measured.NativeMetrics == nil {
			metricsComplete = false
		} else {
			modelRounds += *measured.NativeMetrics.DecisionRounds
			repeatedCallbacks += *measured.NativeMetrics.RepeatedCallbackRequests
			repeatedActions += *measured.NativeMetrics.RepeatedExactActions
		}
	}
	for objective, parts := range expectedParts {
		if completedParts[objective] == parts {
			succeededObjectives++
		}
	}
	status := "OBJECTIVES_COMPLETE"
	if failure != nil || len(report) != len(steps) {
		status = "FAIL"
	}
	output := map[string]any{"benchmark_matched": true, "classification": "SEMANTICALLY_MATCHED", "status": status, "model": model, "browser_pid": browser.PID, "executions": report, "oracle": fixture.report(), "browser_calls": total, "historical_matched_eval_calls": 115, "a20_matched_browser_calls": 46, "matched_objectives": 7, "model_turns": nil, "model_latency": nil, "output_exposure_audit": "requires independent raw/output inspection; not inferred from success", "fixture_identity_setup": "synthetic, excluded; no human-login equivalence", "production_connectivity": false}
	output["successful_objectives"] = succeededObjectives
	output["objective_success_rate"] = float64(succeededObjectives) / float64(len(expectedParts))
	output["attempted_task_measurements"] = len(report)
	output["task_wall_seconds"] = totalTaskSeconds
	output["repeat_metric_scope"] = "exact callback arguments; fresh refs remain distinct; not a semantic-retry/error classification"
	output["model_decision_metric_scope"] = "complete verified native assistant responses, including final response; not tool-call count"
	if metricsComplete {
		output["model_turns"] = modelRounds
		output["repeated_callback_requests"] = repeatedCallbacks
		output["repeated_exact_actions"] = repeatedActions
	} else {
		output["repeated_callback_requests"] = nil
		output["repeated_exact_actions"] = nil
	}
	output["provider"] = cfg.ModelPolicy.BrowserExecutor.Provider
	output["thinking"] = cfg.ModelPolicy.BrowserExecutor.Thinking
	output["comparison"] = "fresh_two_arm_semantic_protocol_no_model_parity_or_speed_claim"
	output["paired_with_without_delegate"] = false // One arm per invocation; pair the two fresh reports externally.
	output["objective_protocol"] = "a20-frozen-seven-v1"
	output["arm"] = "WITH_native_delegate"
	output["model_invoked"] = true
	if baseline {
		output["arm"] = "WITHOUT_delegate_scripted_caller"
		output["model_invoked"] = false
	}
	if failure != nil {
		output["error"] = failure.Error()
	}
	if err := json.NewEncoder(acceptanceWriter).Encode(output); err != nil {
		return err
	}
	acceptanceReported = true
	return failure
}

func benchmarkDelegate(ctx context.Context, cfg daemon.Config, runJournal *runtime.Store, metricsDir string, approve func(string, map[string]any) (daemon.MCPProbeResult, error), browser, profile, site, objective string, index int, task string, timeout int) (measurement benchmarkExecution, err error) {
	measurement.Objective = objective
	began := time.Now()
	defer func() {
		if measurement.WallSeconds == 0 {
			measurement.WallSeconds = time.Since(began).Seconds()
		}
		if err != nil && measurement.Status == "" {
			measurement.Status = "failed"
		}
		if measurement.RunID != "" && metricsDir != "" {
			var metricsErr error
			measurement.NativeMetrics, metricsErr = readBrowserMetrics(metricsDir, measurement.RunID, cfg.ModelPolicy.BrowserExecutor.Model, cfg.ModelPolicy.BrowserExecutor.Thinking)
			measurement.MetricsStatus = "measured"
			if metricsErr != nil {
				measurement.MetricsStatus = "unavailable"
				if err == nil {
					err = metricsErr
				}
			}
		} else {
			measurement.MetricsStatus = "not_supported_or_not_admitted"
		}
	}()
	started, err := approve("agent_start", map[string]any{"session_id": "ses_smoke", "project_id": "prj_smoke", "role": "browser_executor", "task": task + " Reply exactly CODEBRIDGE_MATCHED_OK only after the requested observation proves completion.", "timeout_seconds": timeout, "idempotency_key": fmt.Sprintf("matched-%d", index), "browser_session_id": browser, "profile_id": profile, "site": site})
	if err != nil {
		return measurement, err
	}
	var admitted struct {
		Run struct {
			ID string `json:"run_id"`
		} `json:"run"`
	}
	var meta struct {
		Watch struct {
			Token string `json:"token"`
		} `json:"codebridge/runtime_watch"`
	}
	if started.IsError || json.Unmarshal(started.Structured, &admitted) != nil || admitted.Run.ID == "" || json.Unmarshal(started.Meta, &meta) != nil || meta.Watch.Token == "" {
		return measurement, fmt.Errorf("%s delegate admission refused: %s", objective, started.Structured)
	}
	measurement.RunID = admitted.Run.ID
	cursor := int64(0)
	for {
		waited, err := approve("events_wait", map[string]any{"session_id": "ses_smoke", "project_id": "prj_smoke", "token": meta.Watch.Token, "cursor": cursor, "timeout_seconds": 20})
		if err != nil {
			return measurement, err
		}
		var page struct {
			Cursor int64 `json:"cursor"`
		}
		if waited.IsError || json.Unmarshal(waited.Structured, &page) != nil {
			return measurement, fmt.Errorf("%s replay refused", objective)
		}
		cursor = page.Cursor
		run, err := cfg.Agents.Get(admitted.Run.ID)
		if err != nil {
			return measurement, err
		}
		if run.Terminal {
			measurement.Status = run.Status
			measurement.WallSeconds = time.Since(began).Seconds()
			break
		}
		if time.Now().After(run.Deadline.Add(10 * time.Second)) {
			return measurement, fmt.Errorf("%s exceeded terminal deadline", objective)
		}
		if err := ctx.Err(); err != nil {
			return measurement, err
		}
	}
	result, err := approve("agent_result", map[string]any{"run_id": admitted.Run.ID})
	if err != nil {
		return measurement, err
	}
	var final struct {
		Output string `json:"output"`
		Run    struct {
			ProviderSessionID string `json:"provider_session_id"`
		} `json:"run"`
	}
	if result.IsError || json.Unmarshal(result.Structured, &final) != nil {
		return measurement, fmt.Errorf("%s result unavailable", objective)
	}
	measurement.ProviderSessionID = final.Run.ProviderSessionID
	afterSeq := int64(0)
	for {
		journal, err := runJournal.EventsForStream(runtime.StreamRun(admitted.Run.ID), afterSeq, 200)
		if err != nil {
			return measurement, err
		}
		if len(journal) == 0 {
			break
		}
		for _, event := range journal {
			afterSeq = event.Seq
			var payload struct {
				Kind string `json:"kind"`
				Tool string `json:"tool"`
			}
			if event.Kind == "run.provider_event" && json.Unmarshal([]byte(event.Payload), &payload) == nil && payload.Kind == "tool_call" {
				if tool := browserCallbackTool(event); tool != "" {
					measurement.BrowserCalls++
					if tool == "browser_observe" {
						measurement.ObserveCalls++
					}
				} else if !strings.HasPrefix(payload.Tool, "browser_") {
					measurement.ProviderToolCalls++
				}
			}
		}
	}
	if (objective == "O1" || objective == "O3") && measurement.ObserveCalls == 0 {
		return measurement, fmt.Errorf("%s requires an actual observation, not just a claimed answer", objective)
	}
	if measurement.Status != "completed" || strings.TrimSpace(final.Output) != "CODEBRIDGE_MATCHED_OK" || final.Run.ProviderSessionID == "" || measurement.BrowserCalls == 0 {
		return measurement, fmt.Errorf("%s native delegate failed: status=%s callbacks=%d", objective, measurement.Status, measurement.BrowserCalls)
	}
	return measurement, nil
}

// Callback admission has no native TurnRef. Assistant tool-call and tool-start
// projections carry the native call ID; counting those again inflates operations.
func browserCallbackTool(event runtime.Event) string {
	if event.Kind != "run.provider_event" || event.TurnRef != "" {
		return ""
	}
	var payload struct {
		Kind string `json:"kind"`
		Tool string `json:"tool"`
	}
	if json.Unmarshal([]byte(event.Payload), &payload) != nil || payload.Kind != "tool_call" || !strings.HasPrefix(payload.Tool, "browser_") {
		return ""
	}
	return payload.Tool
}

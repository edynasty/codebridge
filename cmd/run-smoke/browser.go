package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/runtime"
)

// browserAcceptance exercises the real qualified browser, native model, Policy
// approvals and restricted callback. No test peers, guard/signature overrides,
// mock keychain, certificate bypass or fake engine is installed.
func browserAcceptance(ctx context.Context, cfg daemon.Config, runJournal *runtime.Store, metricsDir string, call func(string, map[string]any) (daemon.MCPProbeResult, error), model string, timeout int) error {
	var completed atomic.Bool
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/complete" && r.Method == http.MethodPost {
			completed.Store(true)
			fmt.Fprint(w, "<!doctype html><h1>CODEBRIDGE_PHASE3_OK</h1>")
			return
		}
		fmt.Fprint(w, `<!doctype html><html><body><h1>Isolated Phase 3 acceptance</h1><form action="/complete" method="post"><button type="submit">Complete isolated task</button></form></body></html>`)
	}))
	defer fixture.Close()
	approvedCall := acceptanceApprover(call)
	opened, err := approvedCall("browser_start", map[string]any{"session_id": "ses_smoke"})
	if err != nil {
		return err
	}
	if opened.IsError {
		return fmt.Errorf("qualified browser start: %s", opened.Structured)
	}
	var browser struct {
		ID      string `json:"browser_session_id"`
		Profile string `json:"profile_id"`
		PID     int    `json:"pid"`
	}
	if err := json.Unmarshal(opened.Structured, &browser); err != nil {
		return err
	}
	if browser.ID == "" || browser.Profile == "" || browser.PID <= 0 {
		return fmt.Errorf("missing live qualified browser: %s", opened.Structured)
	}
	stopped := false
	defer func() {
		if !stopped {
			_, _ = call("browser_stop", map[string]any{"session_id": "ses_smoke", "browser_session_id": browser.ID})
		}
	}()
	// The operator grants this one disposable fixture origin through the actual
	// approval presenter protocol before a delegate may inherit it.
	navigated, err := approvedCall("browser_navigate", map[string]any{"session_id": "ses_smoke", "browser_session_id": browser.ID, "url": fixture.URL})
	if err != nil {
		return err
	}
	if navigated.IsError {
		return fmt.Errorf("fixture site admission: %s", navigated.Structured)
	}
	task := "Use the authorized browser callbacks to observe the current page, activate the observed 'Complete isolated task' button, and observe the resulting business confirmation. Do not infer success from submission alone. Reply exactly CODEBRIDGE_PHASE3_OK only after observing that confirmation."
	began := time.Now()
	taskSeconds := 0.0
	started, err := approvedCall("agent_start", map[string]any{"session_id": "ses_smoke", "project_id": "prj_smoke", "role": "browser_executor", "task": task, "timeout_seconds": timeout, "idempotency_key": "browser-smoke", "browser_session_id": browser.ID, "profile_id": browser.Profile, "site": fixture.URL})
	if err != nil {
		return err
	}
	if started.IsError {
		return fmt.Errorf("browser executor admission: %s", started.Structured)
	}
	var start struct {
		Run struct {
			ID string `json:"run_id"`
		} `json:"run"`
	}
	var meta struct {
		Watch struct {
			Token string `json:"token"`
		} `json:"codebridge/runtime_watch"`
	}
	if json.Unmarshal(started.Structured, &start) != nil || start.Run.ID == "" || json.Unmarshal(started.Meta, &meta) != nil || meta.Watch.Token == "" {
		return fmt.Errorf("missing Run/watch capability")
	}
	cursor := int64(0)
	callbackEvents := 0
	for {
		waited, err := call("events_wait", map[string]any{"session_id": "ses_smoke", "project_id": "prj_smoke", "token": meta.Watch.Token, "cursor": cursor, "timeout_seconds": 20})
		if err != nil {
			return err
		}
		if waited.IsError {
			return fmt.Errorf("browser Run replay refused: %s", waited.Structured)
		}
		var page struct {
			Cursor int64 `json:"cursor"`
			Events []struct {
				RunID string `json:"run_id"`
				Kind  string `json:"kind"`
			} `json:"events"`
		}
		if err := json.Unmarshal(waited.Structured, &page); err != nil {
			return err
		}
		cursor = page.Cursor
		run, err := cfg.Agents.Get(start.Run.ID)
		if err != nil {
			return err
		}
		if run.Terminal {
			taskSeconds = time.Since(began).Seconds()
			break
		}
		if time.Now().After(run.Deadline.Add(10 * time.Second)) {
			return fmt.Errorf("browser Run exceeded terminal deadline; close=%v", cfg.Agents.Close())
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	result, err := call("agent_result", map[string]any{"run_id": start.Run.ID})
	if err != nil {
		return err
	}
	var final struct {
		Run struct {
			ID                string `json:"run_id"`
			Status            string `json:"status"`
			ProviderSessionID string `json:"provider_session_id"`
		} `json:"run"`
		Output string `json:"output"`
	}
	if json.Unmarshal(result.Structured, &final) != nil || result.IsError || final.Run.Status != "completed" || strings.TrimSpace(final.Output) != "CODEBRIDGE_PHASE3_OK" || final.Run.ProviderSessionID == "" || !completed.Load() {
		return fmt.Errorf("real browser executor acceptance failed (independent POST=%t): %s", completed.Load(), result.Structured)
	}
	journal, err := runJournal.EventsForStream(runtime.StreamRun(start.Run.ID), 0, 0)
	if err != nil {
		return err
	}
	for _, event := range journal {
		if browserCallbackTool(event) != "" {
			callbackEvents++
		}
	}
	if callbackEvents < 2 {
		return fmt.Errorf("missing actual authorized browser call evidence: %d", callbackEvents)
	}
	metrics, err := readBrowserMetrics(metricsDir, final.Run.ID, model, cfg.ModelPolicy.BrowserExecutor.Thinking)
	if err != nil {
		return err
	}
	closed, err := call("browser_stop", map[string]any{"session_id": "ses_smoke", "browser_session_id": browser.ID})
	if err != nil {
		return err
	}
	if _, err := checkBrowserSafety(closed, browser.ID, browser.Profile, false); err != nil {
		return err
	}
	status, err := call("browser_status", map[string]any{"session_id": "ses_smoke", "browser_session_id": browser.ID})
	if err != nil {
		return err
	}
	if _, err := checkBrowserSafety(status, browser.ID, browser.Profile, false); err != nil {
		return err
	}
	stopped = true
	return json.NewEncoder(acceptanceWriter).Encode(map[string]any{"provider": cfg.ModelPolicy.BrowserExecutor.Provider, "model": model, "thinking": cfg.ModelPolicy.BrowserExecutor.Thinking, "isolated": true, "browser_executor": true, "acceptance_pid": os.Getpid(), "acceptance_ppid": os.Getppid(), "browser_pid": browser.PID, "run_id": final.Run.ID, "provider_session_id": final.Run.ProviderSessionID, "status": final.Run.Status, "output": final.Output, "independent_business_post": completed.Load(), "journal_cursor": cursor, "callback_events": callbackEvents, "wall_seconds": taskSeconds, "native_metrics": metrics, "browser_stop_verified": true, "benchmark_matched": false})
}

// Approval is limited to this command's disposable fixture and local acceptance.
func acceptanceApprover(call func(string, map[string]any) (daemon.MCPProbeResult, error)) func(string, map[string]any) (daemon.MCPProbeResult, error) {
	return func(name string, args map[string]any) (daemon.MCPProbeResult, error) {
		result, err := call(name, args)
		if err != nil || !result.IsError {
			return result, err
		}
		var meta struct {
			Approval struct {
				ID    string `json:"approval_id"`
				Token string `json:"token"`
			} `json:"codebridge/approval"`
		}
		if json.Unmarshal(result.Meta, &meta) != nil || meta.Approval.Token == "" {
			return result, fmt.Errorf("%s refused: %s", name, result.Structured)
		}
		decision, err := call("approval_decide", map[string]any{"approval_id": meta.Approval.ID, "token": meta.Approval.Token, "decision": "allow", "scope": "session"})
		if err != nil {
			return result, err
		}
		if decision.IsError {
			return result, fmt.Errorf("local acceptance approval refused: %s", decision.Structured)
		}
		if name == "browser_start" {
			var staged struct {
				ProfileID string `json:"profile_id"`
			}
			if json.Unmarshal(result.Structured, &staged) != nil || staged.ProfileID == "" {
				return result, fmt.Errorf("missing staged profile: %s", result.Structured)
			}
			args["profile_id"] = staged.ProfileID
		}
		return call(name, args)
	}
}

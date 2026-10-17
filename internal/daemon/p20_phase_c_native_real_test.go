package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/agentprovider"
	"github.com/edynasty/codebridge/internal/runtime"
)

// This is an explicitly authorized native-inference qualification, not a mock
// provider smoke. Serial isolated samples share an operator-owned request cap;
// unavailable upstream/pricing metadata is advisory, not an execution gate.
func TestP20PhaseCNativeRealBrowser(t *testing.T) {
	if os.Getenv("CODEBRIDGE_RUN_P20_NATIVE") != "1" {
		t.Skip("requires explicit isolated native inference opt-in")
	}
	if os.Getenv("CODEBRIDGE_PHASE_C_NO_KEYCHAIN_TEST_MODE") != "1" {
		t.Fatal("explicit no-Keychain mode required")
	}
	binary, evidence := os.Getenv("CODEBRIDGE_PHASE_C_BINARY"), os.Getenv("CODEBRIDGE_PHASE_C_EVIDENCE")
	source, executable, shim := os.Getenv("P20_NATIVE_SOURCE"), os.Getenv("P20_NATIVE_EXECUTABLE"), os.Getenv("P20_NATIVE_SHIM")
	for _, path := range []string{binary, evidence, source, executable, shim} {
		if !filepath.IsAbs(path) {
			t.Fatal("absolute isolated browser, evidence, native source, executable and shim paths required")
		}
	}
	fixtureStarted := time.Now()
	// Qualification uses a private JSON catalog (also valid YAML), never the
	// operator's broad catalog or a relay that silently changes the transport.
	catalog, err := os.ReadFile(filepath.Join(source, "models.yml"))
	if err != nil || !p20NativeDeepSeekCatalog(catalog) {
		t.Fatal("private exact DeepSeek transport/model catalog required before Browser launch")
	}
	if err := os.MkdirAll(evidence, 0700); err != nil {
		t.Fatal("private evidence directory unavailable")
	}
	metrics, err := os.MkdirTemp(evidence, "native-metrics-")
	if err != nil {
		t.Fatal("private native metrics directory unavailable")
	}
	var posts, processed atomic.Int64
	var selectedSample atomic.Int64
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/commit" {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			posts.Add(1)
			if r.URL.Query().Get("sample") != fmt.Sprint(selectedSample.Load()) {
				w.WriteHeader(http.StatusConflict)
				return
			}
			processed.Add(1)
			marker := fmt.Sprintf("P20_NATIVE_TASK_COMPLETE_%d", selectedSample.Load())
			fmt.Fprintf(w, "<!doctype html><title>%s</title><p>%s</p>", marker, marker)
			return
		}
		if r.URL.Path != "/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprintf(w, `<!doctype html><title>Native isolated task</title><form method="POST" action="/commit?sample=%d"><button type="submit">Commit task</button></form>`, selectedSample.Load())
	}))
	t.Cleanup(site.Close)
	deny := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	t.Cleanup(deny.Close)
	target, err := url.Parse(site.URL)
	if err != nil {
		t.Fatal("invalid local oracle address")
	}
	providerEnv := []string{}
	if key := os.Getenv("CODEBRIDGE_P20_QUALIFICATION_KEY"); key != "" {
		providerEnv = append(providerEnv, "CODEBRIDGE_P20_QUALIFICATION_KEY="+key)
		// Browser and other fixture subprocesses must not inherit this entitlement.
		_ = os.Unsetenv("CODEBRIDGE_P20_QUALIFICATION_KEY")
	}
	baseline, store, _, in := projectDaemonFixture(t)
	provider := agentprovider.NewOMP(agentprovider.Config{Executable: executable, StateDir: source, BrowserEvidenceDir: metrics, Environment: providerEnv})
	nativeObserver := &p20NativeEventObserver{Provider: provider, runs: map[string]*p20NativeToolOracle{}, failures: map[string]error{}}
	raw, err := NewAgentRuntime(store, map[string]agentport.Provider{"omp": nativeObserver}, 1)
	if err != nil {
		t.Fatal("native runtime construction failed")
	}
	agents := raw.(*agentRuntimeAdapter)
	cfg := baseline.cfg
	cfg.Agents = agents
	cfg.BrowserBinary, cfg.BrowserTeamID, cfg.BrowserIdentifier = binary, "HXAV5ALQQG", "com.codebridge.chromium"
	cfg.BrowserProduct, cfg.BrowserProtocol = "Chrome", "1.3"
	cfg.BrowserMinBuild, cfg.BrowserMaxBuild = "154.0.8037.92", "154.0.8037.92"
	cfg.BrowserOSCryptMode, cfg.BrowserPolicy = "mock_keychain", BrowserPolicyAllow
	cfg.Secrets = newMemorySecretStore()
	cfg.ModelPolicy.BrowserExecutor = BrowserExecutorPolicy{Enabled: true, ShimExecutable: shim, Provider: "omp", Model: "local/deepseek-v4.1-flash", Thinking: "medium", MaxWallSeconds: 120}
	d, err := New(cfg, nil)
	if err != nil {
		_ = agents.Close()
		t.Fatal("native daemon construction failed")
	}
	var runID, browserID, profilePath string
	var cleanupOnce sync.Once
	cleanupOK := true
	var cleanupElapsed time.Duration
	const grantID = "gr_p20_native_browse"
	cleanup := func() {
		cleanupOnce.Do(func() {
			cleanupStarted := time.Now()
			defer func() { cleanupElapsed = time.Since(cleanupStarted) }()
			if runID != "" {
				if err := agents.Cancel(runID); err != nil {
					cleanupOK = false
				}
			}
			// Stop Run-owned native execution and callback before Browser teardown.
			if err := agents.Close(); err != nil {
				cleanupOK = false
			}
			if browserID != "" {
				stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
				if _, cerr := d.stopBrowser(stopCtx, browserID, in.SessionID); cerr != nil {
					cleanupOK = false
				}
				stopCancel()
			}
			d.shutdownBrowser(context.Background())
			if err := store.store.Update(func(tx *runtime.Tx) error {
				g, err := tx.GetGrant(grantID)
				if err == runtime.ErrNotFound {
					return nil
				}
				if err != nil {
					return err
				}
				g.RevokedAt = time.Now()
				return tx.PutGrant(*g)
			}); err != nil {
				cleanupOK = false
			}
			active, err := store.store.ActiveRuns()
			if err != nil || len(active) != 0 {
				cleanupOK = false
			}
			if profilePath != "" {
				if _, err := os.Stat(profilePath); !os.IsNotExist(err) {
					cleanupOK = false
				}
			}
		})
	}
	passed := false
	var completedSamples []map[string]any
	facts := map[string]any{"qualification": "native-omp-real-signed-chromium-local-http-oracle", "model": "local/deepseek-v4.1-flash", "thinking": "medium", "expected_transport": "http://localhost:8080/v1", "expected_api": "openai-completions", "secret_backend": "synthetic-memory-unused", "oscrypt": "mock_keychain", "os_network_sandbox": false, "independent_keychain_trace": false}
	facts["independent_dom_marker"] = "unknown"
	t.Cleanup(func() {
		cleanup()
		summary := make(map[string]any, len(facts)+5)
		for key, value := range facts {
			summary[key] = value
		}
		summary["cleanup_ms"] = float64(cleanupElapsed) / float64(time.Millisecond)
		summary["passed"], summary["cleanup_complete"] = passed && !t.Failed(), cleanupOK
		summary["independent_local_posts"], summary["oracle_processed_posts"] = posts.Load(), processed.Load()
		summary["samples"] = completedSamples
		name := "p20-phase-c-native-failure.json"
		if passed && !t.Failed() && cleanupOK {
			name = "p20-phase-c-native.json"
		}
		data, err := json.MarshalIndent(summary, "", "  ")
		if err != nil || os.WriteFile(filepath.Join(evidence, name), append(data, '\n'), 0600) != nil {
			t.Error("native qualification evidence write failed")
		}
		if !cleanupOK {
			t.Error("native qualification resource cleanup incomplete")
		}
	})
	if guard := d.computerTCCGuard(); guard == nil || !guard.Safe {
		t.Fatal("signed launchd fixture required: passive TCC guard refused")
	}
	engine, ok := d.newBrowserEngine().(*cdpBrowser)
	if !ok {
		t.Fatal("real product CDP constructor required")
	}
	engine.testHostResolverRules = "MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"
	engine.testProxyServer, engine.testProxyBypass = deny.URL, "<-loopback>;"+target.Host
	d.newBrowserEngineForTests = func() browserEngine { return engine }
	sampleCount := 1
	switch os.Getenv("CODEBRIDGE_P20_NATIVE_SAMPLES") {
	case "", "1":
	case "2":
		sampleCount = 2
	case "3":
		sampleCount = 3
	default:
		t.Fatal("native qualification accepts one to three serial samples only")
	}
	// Allow every admitted Run its full deadline plus bounded fixture/oracle work.
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(sampleCount)*120*time.Second+90*time.Second)
	defer cancel()
	record, cerr := d.startBrowserSession(ctx, in.SessionID, string(CallerLocalMCP), "")
	if cerr != nil {
		t.Fatalf("real browser launch refused: %s/%s", cerr.Category, cerr.Reason)
	}
	browserID, profilePath = record.ID, browserProfileDir(cfg.DataDir, record.ProfileID)
	nativeObserver.browserID = browserID
	facts["browser_session_id"], facts["session_id"] = record.ID, in.SessionID
	canonical, err := canonicalBrowserSite(site.URL)
	if err != nil {
		t.Fatal("local site canonicalization failed")
	}
	selector, err := encodeBrowserSelector(record.ProfileID, canonical)
	if err != nil {
		t.Fatal("local browser selector failed")
	}
	projectTestGrant(t, store, grantID, verbBrowserBrowse, selector, in.SessionID, in.ProjectID, runtime.ScopeSession)
	if _, cerr := d.navigateBrowser(ctx, record.ID, in.SessionID, site.URL+"/"); cerr != nil {
		t.Fatal("local task navigation failed")
	}
	facts["fixture_browser_startup_ms"] = float64(time.Since(fixtureStarted)) / float64(time.Millisecond)
	facts["condition"] = "cold_isolated_daemon_provider_browser"
	facts["matched_arm_comparison"] = false
	facts["applicable_cost_usd"], facts["physical_upstream"] = nil, "UNKNOWN"
	sharedFacts := facts
	seenNativeSessions := map[string]bool{}
	for sampleIndex := range sampleCount {
		facts = make(map[string]any, len(sharedFacts)+32)
		for key, value := range sharedFacts {
			facts[key] = value
		}
		selectedSample.Store(int64(sampleIndex))
		if sampleIndex > 0 {
			resetStarted := time.Now()
			if _, cerr := d.navigateBrowser(ctx, record.ID, in.SessionID, site.URL+"/"); cerr != nil {
				t.Fatal("warm sample initial-page reset failed")
			}
			facts["condition"] = "warm_daemon_browser_fresh_provider_session"
			facts["fixture_browser_startup_ms"] = 0
			facts["warm_page_reset_ms"] = float64(time.Since(resetStarted)) / float64(time.Millisecond)
		}
		marker := fmt.Sprintf("P20_NATIVE_TASK_COMPLETE_%d", sampleIndex)
		nativeObserver.mu.Lock()
		nativeObserver.marker = marker
		nativeObserver.mu.Unlock()
		beforePosts, beforeProcessed := posts.Load(), processed.Load()
		facts["sample_index"], facts["expected_marker"] = sampleIndex, marker
		browserJournalAfter, journalErr := store.store.StreamHead(runtime.StreamBrowser(record.ID))
		if journalErr != nil {
			t.Fatal("native Browser journal watermark unavailable")
		}
		taskStarted := time.Now()
		d.cfg.BrowserPolicy = BrowserPolicyAsk
		spec := AgentStartSpec{SessionID: in.SessionID, ProjectID: in.ProjectID, Role: "browser_executor", Task: "Use browser_status to obtain the current page ID. Observe that page. Click the Commit task button exactly once. If the fresh action observation contains P20_NATIVE_TASK_COMPLETE, use it as verification; otherwise obtain a new observation and verify that marker. Then reply exactly P20_NATIVE_OK. Do not navigate, submit again, perform any other operation, use credentials, or wait for human action. Stop if any required operation is refused.", TimeoutSeconds: 120, IdempotencyKey: fmt.Sprintf("p20-native-isolated-%d", sampleIndex), BrowserSessionID: record.ID, ProfileID: record.ProfileID, Site: canonical}
		if err := d.prepareAgentStart(CallerLocalMCP, &spec); err != nil {
			t.Fatal("native delegation admission refused")
		}
		authority, err := runtime.ParseDelegateAuthority(spec.AuthorityDescriptor)
		if err != nil || len(authority.Grants) != 1 || authority.Grants[0].ID != grantID || len(authority.CredentialIDs) != 0 {
			t.Fatal("native admission did not pin exact empty-credential authority")
		}
		run, err := agents.Start(ctx, spec)
		if err != nil {
			t.Fatal("native execution start failed")
		}
		runID = run.ID
		facts["run_id"], facts["pinned_grant_id"], facts["deadline"] = run.ID, grantID, spec.Deadline.UTC().Format(time.RFC3339Nano)
		terminal, err := agents.manager.Wait(ctx, run.ID)
		facts["admission_to_run_terminal_ms"] = float64(time.Since(taskStarted)) / float64(time.Millisecond)
		// Collect independently before any acceptance assertion can abort the test.
		// Missing ownership/capture is unavailable, not evidence of an absent marker.
		d.browser.mu.Lock()
		open := d.browser.engines[record.ID]
		d.browser.mu.Unlock()
		markerState := "unavailable"
		if open != nil {
			oracleCtx, oracleCancel := context.WithTimeout(context.Background(), 10*time.Second)
			oracleObservation, oracleErr := d.observeBrowser(oracleCtx, record.ID, in.SessionID, open.pageID, observationScope{Kind: "page"}, 0, 0)
			oracleCancel()
			if oracleErr == nil && oracleObservation != nil {
				markerState = "absent"
				if p20NativeMarkerPresent(oracleObservation) && strings.Contains(oracleObservation.Title, marker) {
					markerState = "present"
				}
			}
		}
		facts["independent_dom_marker"] = markerState
		facts["independent_dom_observed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
		facts["admission_to_final_dom_ms"] = float64(time.Since(taskStarted)) / float64(time.Millisecond)
		facts["provider_session_id"] = terminal.ProviderSessionID
		facts["run_status"] = terminal.Status
		facts["run_error_category"] = terminal.ErrorCategory
		facts["provider_session_bound"] = terminal.ProviderSessionID != ""
		if err != nil || terminal.Status != runtime.RunCompleted || strings.TrimSpace(terminal.Result.Output) != "P20_NATIVE_OK" || terminal.ProviderSessionID == "" {
			t.Fatal("native execution did not produce required completed output and session binding")
		}
		ps, err := store.store.GetProviderSession(terminal.ProviderSessionID)
		if err != nil || ps.Provider != "omp" || ps.NativeID == "" || ps.ProjectID != in.ProjectID {
			t.Fatal("native provider session binding missing")
		}
		if seenNativeSessions[ps.NativeID] {
			t.Fatal("warm native Run reused an earlier ProviderSession")
		}
		seenNativeSessions[ps.NativeID] = true
		facts["provider_native_id"] = ps.NativeID
		if posts.Load() != beforePosts+1 || processed.Load() != beforeProcessed+1 {
			t.Fatal("independent POST oracle requires exactly one processed commit")
		}
		if terminal.AuthorityDescriptor != spec.AuthorityDescriptor || !terminal.Deadline.Equal(spec.Deadline) {
			t.Fatal("native execution changed pinned authority or deadline")
		}
		replay := spec
		if err := d.prepareAgentStart(CallerLocalMCP, &replay); err != nil {
			t.Fatal("terminal replay lookup failed")
		}
		prior, err := agents.Start(ctx, replay)
		if err != nil || prior.ID != run.ID || replay.AuthorityDescriptor != spec.AuthorityDescriptor || !replay.Deadline.Equal(spec.Deadline) || posts.Load() != beforePosts+1 {
			t.Fatal("idempotent replay changed execution or immutable authority")
		}
		inspected, err := store.store.InspectRun(ctx, runtime.RunInspectArgs{RunID: run.ID, Limit: 100}, func(s string) string { return s })
		if err != nil || inspected.DelegatedAuthority == nil || inspected.DelegatedAuthority.State != "inactive" || inspected.DelegatedAuthority.Grant == nil || inspected.DelegatedAuthority.Grant.ID != grantID {
			t.Fatal("terminal Inspector authority projection invalid")
		}
		if inspected.Run.RunID != run.ID || inspected.Run.SessionID != in.SessionID || inspected.Run.ProjectID != in.ProjectID || inspected.Run.Status != string(terminal.Status) || inspected.Run.ProviderSessionID != ps.ID || inspected.Run.Provider != "omp" || inspected.Run.Model != spec.Model || inspected.Run.Thinking != "medium" || inspected.Run.Output != "P20_NATIVE_OK" || !inspected.Run.Deadline.Equal(terminal.Deadline) {
			t.Fatal("Inspector does not match the actual terminal native Run")
		}
		if d.delegateForBrowser(record.ID) != nil {
			t.Fatal("terminal native callback lease remained live")
		}
		events, err := p20NativeJournal(store.store, runtime.StreamRun(run.ID), 0)
		if err != nil {
			t.Fatal("native run journal unavailable")
		}
		calls, results := map[string]int{}, map[string]int{}
		terminals := 0
		nativeTools, oracleErr := nativeObserver.snapshot(run.ID)
		if oracleErr != nil || nativeTools == nil {
			t.Fatal("native model-facing callback evidence failed qualification")
		}
		boundEvents := 0
		for _, event := range events {
			if event.SessionID != in.SessionID || event.ProjectID != in.ProjectID {
				t.Fatal("native Run journal has foreign ownership")
			}
			if event.Kind == "run.provider_session_bound" {
				boundEvents++
			}
			switch event.Kind {
			case "run.failed", "run.cancelled", "run.interrupted":
				t.Fatal("completed native Run has a conflicting terminal event")
			}
			if event.Kind == "run.completed" {
				terminals++
			}
			if event.Kind != "run.provider_event" || event.TurnRef != "" {
				continue
			}
			var payload struct {
				Kind string `json:"kind"`
				Tool string `json:"tool"`
			}
			if json.Unmarshal([]byte(event.Payload), &payload) != nil {
				t.Fatal("invalid callback journal payload")
			}
			if !browserOnlyTool(payload.Tool) {
				continue
			}
			switch payload.Kind {
			case "tool_call":
				calls[payload.Tool]++
			case "tool_result":
				results[payload.Tool]++
			}
		}
		facts["callback_calls"], facts["callback_results"], facts["matching_terminal_events"] = calls, results, terminals
		facts["model_visible_commit"], facts["commit_operation_id"] = nativeTools.CommitVisible, nativeTools.OperationID
		if boundEvents != 1 || !nativeTools.CommitVisible || nativeTools.OperationID == "" || len(nativeTools.started) != 0 {
			t.Fatal("native model did not receive verified completion or unique provider binding")
		}
		clickPhases := []string{}
		browserEvents, journalErr := p20NativeJournal(store.store, runtime.StreamBrowser(record.ID), browserJournalAfter)
		if journalErr != nil {
			t.Fatal("native Browser action interval unavailable")
		}
		for _, event := range browserEvents {
			if event.Kind != "browser.action" {
				continue
			}
			var action actionJournalEntry
			if json.Unmarshal([]byte(event.Payload), &action) != nil {
				t.Fatal("native Browser action journal malformed")
			}
			if action.Kind != "click" || action.OperationID != nativeTools.OperationID || action.Index != 0 {
				t.Fatal("unexpected actual Browser action in native qualification")
			}
			clickPhases = append(clickPhases, action.Phase)
		}
		if len(clickPhases) != 2 || clickPhases[0] != "started" || clickPhases[1] != "completed" {
			t.Fatal("native commit click lacks exactly one durable successful action pair")
		}
		facts["commit_action_phases"] = clickPhases
		// A stable action may return a fresh observation; transitions can withhold
		// it, requiring another observe. Accept behavior, never a literal trace.
		if !p20NativeCallbacksAccepted(calls, results, terminals, markerState) {
			t.Fatal("native callback journal lacks required observation or exact single effect")
		}
		for tool, count := range calls {
			if results[tool] != count || (tool != "browser_status" && tool != "browser_observe" && tool != "browser_act") {
				t.Fatal("native callback result count or allowed operation mismatch")
			}
		}
		var measured struct {
			RequestedModel     string                             `json:"requestedModel"`
			Thinking           string                             `json:"thinking"`
			SimulatedModel     bool                               `json:"simulatedModel"`
			WireBoundaryFailed bool                               `json:"wireBoundaryFailed"`
			Requests           int                                `json:"requests"`
			HTTPAttempts       int                                `json:"httpAttempts"`
			ReturnedModels     []string                           `json:"returnedModels"`
			Callbacks          map[string]p20NativeCallbackCounts `json:"callbacks"`
		}
		metricBytes, err := os.ReadFile(filepath.Join(metrics, run.ID+".json"))
		if err != nil || json.Unmarshal(metricBytes, &measured) != nil || measured.RequestedModel != spec.Model || measured.Thinking != "medium" || measured.SimulatedModel || measured.WireBoundaryFailed || measured.Requests < 1 || measured.Requests > 5 || measured.HTTPAttempts < 1 || measured.HTTPAttempts > 5 || measured.HTTPAttempts > measured.Requests || len(measured.ReturnedModels) != 1 || measured.ReturnedModels[0] != "deepseek-v4.1-flash" {
			t.Fatal("native wire identity or bounded request evidence invalid")
		}
		if !p20NativeCallbacksReconciled(calls, results, nativeTools, measured.Callbacks) {
			t.Fatal("native attempts, actual callback results and Journal are inconsistent")
		}
		facts["verified_native_requests"], facts["admitted_native_requests"], facts["required_callbacks_succeeded"] = measured.HTTPAttempts, measured.Requests, true
		facts["run_status"], facts["provider_session_bound"], facts["native_output_exact"] = terminal.Status, true, true
		facts["journal_callback_accounting"] = "broker_events_without_native_turn_projection"
		facts["immutable_replay"], facts["inspector_inactive"] = true, true
		facts["independent_local_posts"], facts["oracle_processed_posts"] = posts.Load()-beforePosts, processed.Load()-beforeProcessed
		facts["process_family_peak_rss_bytes"] = nil
		facts["cleanup_scope"] = "run_callback_retired_browser_and_session_grant_retained_for_series"
		if sampleIndex == sampleCount-1 {
			engine.mu.Lock()
			process := engine.cmd
			engine.mu.Unlock()
			cleanup()
			if !cleanupOK || process == nil || process.ProcessState == nil {
				t.Fatal("native owned processes, callback, profile or grant cleanup incomplete")
			}
			facts["browser_main_process_cpu_user_ms"] = float64(process.ProcessState.UserTime()) / float64(time.Millisecond)
			facts["browser_main_process_cpu_system_ms"] = float64(process.ProcessState.SystemTime()) / float64(time.Millisecond)
			facts["browser_cpu_scope"] = "whole_browser_lifetime_including_all_serial_samples"
			facts["cleanup_scope"] = "all_owned_resources_stopped_grant_revoked"
			facts["browser_process_wait_completed"], facts["residual_active_runs"], facts["owned_grant_revoked"] = true, 0, true
		}
		completedSamples = append(completedSamples, facts)
	}
	passed = true
}

func p20NativeMarkerPresent(obs *observationOutput) bool {
	return obs != nil && (strings.Contains(obs.Title, "P20_NATIVE_TASK_COMPLETE") || strings.Contains(obs.TextExcerpt, "P20_NATIVE_TASK_COMPLETE"))
}

func p20NativeCallbacksAccepted(calls, results map[string]int, terminals int, markerState string) bool {
	if terminals != 1 || markerState != "present" || calls["browser_status"] < 1 || calls["browser_observe"] < 1 || calls["browser_act"] != 1 {
		return false
	}
	for tool, count := range calls {
		if (tool != "browser_status" && tool != "browser_observe" && tool != "browser_act") || count != results[tool] {
			return false
		}
	}
	for tool, count := range results {
		if count != calls[tool] {
			return false
		}
	}
	return true
}

func p20NativeDeepSeekCatalog(raw []byte) bool {
	// Map lookup deliberately matches SDK property access exactly. Go struct
	// decoding is case-insensitive and could validate a different property.
	if len(raw) > 65536 {
		return false
	}
	var catalog map[string]json.RawMessage
	if json.Unmarshal(raw, &catalog) != nil {
		return false
	}
	allowedTransport := func(fields map[string]json.RawMessage) bool {
		return len(fields["transport"])+len(fields["discovery"])+len(fields["modelOverrides"]) == 0
	}
	text := func(fields map[string]json.RawMessage, key string) string {
		var value string
		_ = json.Unmarshal(fields[key], &value)
		return value
	}
	var providers map[string]json.RawMessage
	if !allowedTransport(catalog) || json.Unmarshal(catalog["providers"], &providers) != nil || len(providers) != 1 {
		return false
	}
	var provider map[string]json.RawMessage
	if json.Unmarshal(providers["local"], &provider) != nil || !allowedTransport(provider) || text(provider, "baseUrl") != "http://localhost:8080/v1" || text(provider, "api") != "openai-completions" {
		return false
	}
	var models []map[string]json.RawMessage
	if json.Unmarshal(provider["models"], &models) != nil || len(models) != 1 {
		return false
	}
	model := models[0]
	base, api := text(model, "baseUrl"), text(model, "api")
	return allowedTransport(model) && text(model, "id") == "deepseek-v4.1-flash" && (base == "" || base == text(provider, "baseUrl")) && (api == "" || api == text(provider, "api"))
}

func TestP20NativeCatalogRejectsIdentityDrift(t *testing.T) {
	for _, test := range []struct {
		name, provider, model, base, api, modelBase, modelAPI string
		allowed                                               bool
		topExtra, providerExtra, modelExtra                   map[string]any
	}{
		{name: "exact", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", allowed: true},
		{name: "different_model", provider: "local", model: "step-3.7-flash", base: "http://localhost:8080/v1", api: "openai-completions"},
		{name: "different_provider", provider: "other", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions"},
		{name: "relay_transport", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:18080/v1", api: "openai-completions"},
		{name: "different_protocol", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-responses"},
		{name: "model_transport_override", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", modelBase: "https://example.test/v1"},
		{name: "model_protocol_override", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", modelAPI: "anthropic-messages"},
		{name: "native_transport", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", providerExtra: map[string]any{"transport": "pi-native"}},
		{name: "model_native_transport", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", modelExtra: map[string]any{"transport": "pi-native"}},
		{name: "provider_discovery", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", providerExtra: map[string]any{"discovery": map[string]any{"url": "https://example.test/models"}}},
		{name: "model_override", provider: "local", model: "deepseek-v4.1-flash", base: "http://localhost:8080/v1", api: "openai-completions", topExtra: map[string]any{"modelOverrides": map[string]any{"deepseek-v4.1-flash": map[string]any{"baseUrl": "https://example.test/v1"}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			model := map[string]any{"id": test.model, "baseUrl": test.modelBase, "api": test.modelAPI}
			for key, value := range test.modelExtra {
				model[key] = value
			}
			provider := map[string]any{"baseUrl": test.base, "api": test.api, "models": []any{model}}
			for key, value := range test.providerExtra {
				provider[key] = value
			}
			catalog := map[string]any{"providers": map[string]any{test.provider: provider}}
			for key, value := range test.topExtra {
				catalog[key] = value
			}
			wire, err := json.Marshal(catalog)
			if err != nil {
				t.Fatal(err)
			}
			if p20NativeDeepSeekCatalog(wire) != test.allowed {
				t.Fatal("qualification admitted a different model or transport")
			}
		})
	}
}

func TestP20NativeCatalogRejectsCaseShadowing(t *testing.T) {
	for _, raw := range []string{
		`{"providers":{"local":{"baseUrl":"https://example.test/v1","BASEURL":"http://localhost:8080/v1","api":"openai-completions","models":[{"id":"deepseek-v4.1-flash"}]}}}`,
		`{"providers":{"local":{"baseUrl":"http://localhost:8080/v1","api":"openai-responses","API":"openai-completions","models":[{"id":"deepseek-v4.1-flash"}]}}}`,
		`{"providers":{"local":{"baseUrl":"http://localhost:8080/v1","api":"openai-completions","models":[{"id":"other-model","ID":"deepseek-v4.1-flash"}]}}}`,
	} {
		if p20NativeDeepSeekCatalog([]byte(raw)) {
			t.Fatal("case-insensitive identity shadowing bypassed qualification")
		}
	}
}

// Command run-smoke proves one real provider Run and same-session continuation
// through an isolated daemon's MCP ingress. It never opens production data.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/agentprovider"
	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/runtime"
)

func main() {
	err := smoke()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if acceptanceConn != nil && !acceptanceReported {
			_ = json.NewEncoder(acceptanceConn).Encode(map[string]string{"error": err.Error()})
		}
	}
	if acceptanceConn != nil {
		_ = acceptanceConn.Close()
	}
	if err != nil {
		os.Exit(1)
	}
}
func smoke() error {
	provider := flag.String("provider", "omp", "installed provider to exercise")
	model := flag.String("model", "", "provider model selection")
	autonomy := flag.String("autonomy", "host-full", "explicit provider autonomy (not a sandbox claim)")
	binary := flag.String("binary", "", "explicit supported provider binary (operator only)")
	providerState := flag.String("provider-state-dir", "", "private acceptance provider catalog/state directory; does not modify global configuration")
	thinking := flag.String("thinking", "off", "provider-supported thinking setting")
	timeout := flag.Int("timeout-seconds", 90, "per-Run execution ceiling for acceptance")
	restart := flag.Bool("restart-between-runs", false, "restart the isolated daemon before native continuation")
	browserBinary := flag.String("browser-binary", "", "operator-owned qualified browser for a real browser_executor acceptance Run")
	browserShim := flag.String("browser-shim", "", "isolated codebridged executable for the browser-only MCP shim")
	matchedBenchmark := flag.Bool("browser-matched-benchmark", false, "explicitly authorized seven-objective B15.5/A20 fixture benchmark through real browser_executor Runs")
	browserBaseline := flag.Bool("browser-baseline", false, "WITHOUT-delegate scripted direct caller arm; requires -browser-matched-benchmark, not a model-parity or speed claim")
	browserSafety := flag.Bool("browser-safety-checks", false, "authorized real-browser stale observation, revoke and cancellation checks")
	authorizeBrowser := flag.Bool("authorize-real-browser", false, "operator authorization to launch the qualified browser after inspecting its Keychain request")
	launchd := flag.Bool("launchd", false, "run acceptance in a separate temporary launchd-owned process, retaining the TCC guard")
	resultSocket := flag.String("result-socket", "", "internal owned acceptance completion socket")
	home := flag.String("acceptance-home", "", "internal provider HOME preservation")
	path := flag.String("acceptance-path", "", "internal provider PATH preservation")
	flag.Parse()
	if *browserBaseline && !*matchedBenchmark {
		return fmt.Errorf("-browser-baseline requires -browser-matched-benchmark")
	}
	if *browserSafety && (*browserBinary == "" || *matchedBenchmark || *restart) {
		return fmt.Errorf("-browser-safety-checks requires an explicit qualified browser and a separate non-benchmark invocation")
	}
	if (*browserBinary != "" || *matchedBenchmark) && !*authorizeBrowser {
		return fmt.Errorf("real browser execution requires explicit -authorize-real-browser; no browser has been launched")
	}
	if *launchd {
		return launchdAcceptance()
	}
	if err := connectAcceptanceReporter(*resultSocket); err != nil {
		return err
	}
	if *home != "" {
		_ = os.Setenv("HOME", *home)
	}
	if *path != "" {
		_ = os.Setenv("PATH", *path)
	}
	base, err := os.MkdirTemp("", "cbr")
	if err != nil {
		return err
	}
	defer os.RemoveAll(base)
	root := filepath.Join(base, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	cfg := daemon.DefaultConfig()
	cfg.DataDir = filepath.Join(base, "data")
	cfg.RunDir = filepath.Join(base, "run")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "host.sock")
	cfg.RuntimeDB = filepath.Join(cfg.DataDir, "runtime.db")
	cfg.Tunnel.Enabled = false
	cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "token")
	cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "tunnel.sock")
	cfg.AgentAutonomyCeiling = *autonomy
	if *matchedBenchmark && *browserBinary == "" {
		return fmt.Errorf("matched benchmark requires an explicit qualified browser")
	}
	if *browserBinary != "" {
		if (*provider != "omp" && *provider != "opencode") || *model == "" || *browserShim == "" || *restart {
			return fmt.Errorf("browser acceptance requires omp or opencode, explicit model/shim, supported operator thinking and no restart flag")
		}
		cfg.BrowserBinary = *browserBinary
		cfg.ModelPolicy.BrowserExecutor = daemon.BrowserExecutorPolicy{Enabled: true, ShimExecutable: *browserShim, Provider: *provider, Model: *model, Thinking: *thinking, MaxWallSeconds: *timeout}
	}
	s, err := runtime.Open(cfg.RuntimeDB)
	if err != nil {
		return err
	}
	now := time.Now()
	err = s.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{ID: "prj_smoke", Name: "isolated smoke", Roots: []runtime.ProjectRoot{{Path: root, Writable: true}}, CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		return tx.PutSession(runtime.Session{ID: "ses_smoke", ProjectID: "prj_smoke", CallerClass: runtime.CallerRemoteAI, Status: runtime.SessionOpen, Title: "isolated provider acceptance", CreatedAt: now, UpdatedAt: now})
	})
	s.Close()
	if err != nil {
		return err
	}
	cfg.Store, err = daemon.OpenRuntimeStore(cfg.RuntimeDB)
	if err != nil {
		return err
	}
	defer cfg.Store.Close()
	metricsDir := ""
	if *browserBinary != "" && *provider == "omp" && !*browserBaseline {
		metricsDir = filepath.Join(base, "native-metrics")
		if err := os.Mkdir(metricsDir, 0700); err != nil {
			return err
		}
	}
	pc := agentprovider.Config{Executable: *binary, StateDir: *providerState, BrowserEvidenceDir: metricsDir}
	providers := map[string]agentport.Provider{}
	switch *provider {
	case "omp":
		providers[*provider] = agentprovider.NewOMP(pc)
	case "codex":
		providers[*provider] = agentprovider.NewCodex(pc)
	case "opencode":
		providers[*provider] = agentprovider.NewOpenCode(pc)
	default:
		return fmt.Errorf("unsupported provider %q", *provider)
	}
	cfg.Agents, err = daemon.NewAgentRuntime(cfg.Store, providers, 1)
	if err != nil {
		return err
	}
	defer cfg.Agents.Close()
	d, err := daemon.New(cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	if *matchedBenchmark {
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), 25*time.Minute)
	}
	defer cancel()
	done := make(chan error, 1)
	instanceCtx, stopInstance := context.WithCancel(ctx)
	go func(live *daemon.Daemon, liveCtx context.Context, result chan error) { result <- live.Run(liveCtx) }(d, instanceCtx, done)
	defer func() { stopInstance(); <-done }()
	if err := waitDaemonSocket(ctx, cfg.MCPSocket, done); err != nil {
		return err
	}
	call := func(name string, args map[string]any) (daemon.MCPProbeResult, error) {
		return daemon.ProbeMCP(ctx, cfg.MCPSocket, d.Token(), name, args)
	}
	if *browserBinary != "" {
		// The acceptance-only raw metadata port retains TurnRef, which separates
		// actual callback admission from native assistant/tool-start projections.
		journal, err := runtime.Open(cfg.RuntimeDB)
		if err != nil {
			return err
		}
		defer journal.Close()
		if *browserSafety {
			return browserSafetyAcceptance(ctx, cfg, journal, call, *model, *timeout)
		}
		if *matchedBenchmark {
			return browserBenchmark(ctx, cfg, journal, metricsDir, call, *model, *timeout, *browserBaseline)
		}
		return browserAcceptance(ctx, cfg, journal, metricsDir, call, *model, *timeout)
	}
	previous := ""
	providerSession := ""
	report := []map[string]any{}
	for index := range 2 {
		task := "Do not call any tools or read/write any files. Reply exactly CODEBRIDGE_PHASE3_OK."
		if index == 1 {
			task = "Do not call tools. What exact marker did you return in the previous turn? Reply with that marker only."
		}
		args := map[string]any{"session_id": "ses_smoke", "project_id": "prj_smoke", "provider": *provider, "model": *model, "task": task, "thinking": *thinking, "autonomy": *autonomy, "timeout_seconds": *timeout, "idempotency_key": fmt.Sprintf("smoke-%d", index)}
		if previous != "" {
			args["continues_run_id"] = previous
		}
		started, err := call("agent_start", args)
		if err != nil {
			return err
		}
		if started.IsError {
			var meta struct {
				Approval struct {
					ID    string `json:"approval_id"`
					Token string `json:"token"`
				} `json:"codebridge/approval"`
			}
			if json.Unmarshal(started.Meta, &meta) != nil || meta.Approval.Token == "" {
				return fmt.Errorf("agent_start refused: %s", started.Structured)
			}
			// This executable is an explicit local operator acceptance harness: it
			// uses the real out-of-band approval token, never a Policy allow bypass.
			decision, err := call("approval_decide", map[string]any{"approval_id": meta.Approval.ID, "token": meta.Approval.Token, "decision": "allow", "scope": "session"})
			if err != nil {
				return err
			}
			if decision.IsError {
				return fmt.Errorf("approval refused: %s", decision.Structured)
			}
			started, err = call("agent_start", args)
			if err != nil {
				return err
			}
		}
		if started.IsError {
			return fmt.Errorf("agent_start failed: %s", started.Structured)
		}
		var out struct {
			Run struct {
				ID string `json:"run_id"`
			} `json:"run"`
		}
		if err := json.Unmarshal(started.Structured, &out); err != nil {
			return err
		}
		if out.Run.ID == "" {
			return fmt.Errorf("missing Run: %s", started.Structured)
		}
		var meta struct {
			Watch struct {
				Token string `json:"token"`
			} `json:"codebridge/runtime_watch"`
		}
		if err := json.Unmarshal(started.Meta, &meta); err != nil {
			return err
		}
		cursor := int64(0)
		trace := []string{}
		terminal := false
		lastRun, _ := cfg.Agents.Get(out.Run.ID)
		for !terminal {
			waited, err := call("events_wait", map[string]any{"session_id": "ses_smoke", "project_id": "prj_smoke", "token": meta.Watch.Token, "cursor": cursor, "timeout_seconds": 20})
			if err != nil {
				run, getErr := cfg.Agents.Get(out.Run.ID)
				if getErr != nil {
					run = lastRun
				}
				return fmt.Errorf("%w; run=%s status=%s deadline=%s last_seq=%d native_bound=%t category=%s lookup_error=%v cursor=%d trace=%v", err, run.ID, run.Status, run.Deadline.Format(time.RFC3339), run.LastSeq, run.ProviderSessionID != "", run.ErrorCategory, getErr, cursor, trace)
			}
			if waited.IsError {
				return fmt.Errorf("wait refused: %s", waited.Structured)
			}
			var events struct {
				Cursor int64 `json:"cursor"`
				Events []struct {
					RunID string `json:"run_id"`
					Kind  string `json:"kind"`
				} `json:"events"`
			}
			if err := json.Unmarshal(waited.Structured, &events); err != nil {
				return err
			}
			cursor = events.Cursor
			if run, err := cfg.Agents.Get(out.Run.ID); err == nil {
				lastRun = run
			}
			if !lastRun.Deadline.IsZero() && !lastRun.Terminal && time.Now().After(lastRun.Deadline.Add(10*time.Second)) {
				return fmt.Errorf("Run remained %s beyond deadline=%s; runtime_close=%v", lastRun.Status, lastRun.Deadline.Format(time.RFC3339), cfg.Agents.Close())
			}
			for _, event := range events.Events {
				if len(trace) < 64 {
					trace = append(trace, event.Kind+"/"+event.RunID)
				}
				if event.RunID != out.Run.ID {
					continue
				}
				switch event.Kind {
				case "run.completed", "run.failed", "run.cancelled", "run.timeout", "run.interrupted":
					terminal = true
				}
			}
		}
		result, err := call("agent_result", map[string]any{"run_id": out.Run.ID})
		if err != nil {
			return err
		}
		if result.IsError {
			return fmt.Errorf("result refused: %s", result.Structured)
		}
		var final struct {
			Run struct {
				ID        string `json:"run_id"`
				Status    string `json:"status"`
				PS        string `json:"provider_session_id"`
				Continues string `json:"continues_run_id"`
			} `json:"run"`
			Output string `json:"output"`
		}
		if err := json.Unmarshal(result.Structured, &final); err != nil {
			return err
		}
		if final.Run.Status != "completed" || strings.TrimSpace(final.Output) != "CODEBRIDGE_PHASE3_OK" || final.Run.PS == "" {
			return fmt.Errorf("actual provider outcome failed acceptance: %s", result.Structured)
		}
		if index == 1 && (final.Run.PS != providerSession || final.Run.Continues != previous || final.Run.ID == previous) {
			return fmt.Errorf("continuation identity invariant failed")
		}
		report = append(report, map[string]any{"run_id": final.Run.ID, "provider_session_id": final.Run.PS, "continues_run_id": final.Run.Continues, "status": final.Run.Status, "output": final.Output, "journal_cursor": cursor})
		previous = final.Run.ID
		providerSession = final.Run.PS
		if index == 0 && *restart {
			stopInstance()
			stopped := <-done
			done <- stopped
			if stopped != nil {
				return fmt.Errorf("isolated daemon shutdown: %w", stopped)
			}
			cfg.Store, err = daemon.OpenRuntimeStore(cfg.RuntimeDB)
			if err != nil {
				return err
			}
			cfg.Agents, err = daemon.NewAgentRuntime(cfg.Store, providers, 1)
			if err != nil {
				cfg.Store.Close()
				return err
			}
			d, err = daemon.New(cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)))
			if err != nil {
				cfg.Agents.Close()
				cfg.Store.Close()
				return err
			}
			instanceCtx, stopInstance = context.WithCancel(ctx)
			defer stopInstance()
			done = make(chan error, 1)
			go func(live *daemon.Daemon, liveCtx context.Context, result chan error) { result <- live.Run(liveCtx) }(d, instanceCtx, done)
			if err := waitDaemonSocket(ctx, cfg.MCPSocket, done); err != nil {
				return err
			}
		}
	}
	return json.NewEncoder(acceptanceWriter).Encode(map[string]any{"provider": *provider, "model": *model, "isolated": true, "daemon_restarted": *restart, "acceptance_pid": os.Getpid(), "acceptance_ppid": os.Getppid(), "runs": report})
}

func waitDaemonSocket(ctx context.Context, socket string, done chan error) error {
	for {
		if _, err := os.Stat(socket); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-done:
			done <- err
			return fmt.Errorf("isolated daemon exited: %w", err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Command codebridged is the CodeBridge V2 daemon: the per-user authority that
// owns the MCP ingress, the Host IPC listener, tunnel-client supervision and
// the runtime store and durable agent execution. Run it in the foreground or
// under a per-user LaunchAgent.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
	"github.com/edynasty/codebridge/internal/agentprovider"
	"github.com/edynasty/codebridge/internal/approvalspike"
	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
)

// version is overridden at link time: -X main.version=...
var version = daemon.Version

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	switch cmd {
	case "run":
		os.Exit(runDaemon(args))
	case "files-only":
		os.Exit(runFilesOnly(args))
	case "smoke":
		os.Exit(runSmoke(args))
	case "probe":
		os.Exit(runProbe(args))
	case "ctl":
		os.Exit(runCtl(args))
	case "tunnel":
		os.Exit(runTunnel(args))
	case "mcp-stdio":
		os.Exit(runMCPStdio(args))
	case "hub":
		os.Exit(mcphub.RunCLI(args, version))
	case "hub-link":
		os.Exit(runHubLink(args))
	case "trust":
		os.Exit(runTrust(args))
	case "web":
		os.Exit(runWeb(args))
	case "update":
		os.Exit(runUpdate(args))
	case "files":
		os.Exit(runFileAccess(args))
	case "msg", "message":
		os.Exit(runMessage(args))
	case "agent-mcp-shim":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := daemon.RunAgentMCPShim(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "codebridged agent callback:", err)
			os.Exit(1)
		}
	case "version", "-version", "--version", "-v":
		fmt.Println(version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "codebridged: unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `codebridged — CodeBridge V2 daemon (Run Core)

Usage:
  codebridged run [flags]                 run the daemon in the foreground (launchd authority)
  codebridged mcp-stdio [flags]           bridge MCP stdio to local daemon socket or remote Universal Hub (-hub-url)
  codebridged hub <cmd> [flags]           run or administer the Universal Multi-PC MCP Hub (serve|enroll|hosts|tokens|doctor)
  codebridged hub-link <cmd> [flags]      pair/status/disconnect this node with a Multi-PC Hub (enroll|status|disconnect)
  codebridged trust <cmd> [flags]         manage headless Linux Files/Shell grants (status|grant-files|grant-shell|revoke)
  codebridged web <cmd> [flags]           manage embedded Web Management Console password (status|set-password|reset-password)
  codebridged update [check|apply]        check for or install updates directly from GitHub Releases (no GitHub API)
  codebridged files-only [flags]          isolated native files + health; no Host IPC, agents or browser
  codebridged smoke native-host [flags]   run the daemon's fixed harmless host checks, print the JSON report
  codebridged probe ingress [flags]       call any MCP tool on the ingress over its Unix socket (-tool/-args, bearer auth)
  codebridged ctl health [flags]          ask a RUNNING daemon over Host IPC (role diagnostics)
  codebridged ctl smoke [flags]           ask a RUNNING daemon to run its native-host smoke
  codebridged ctl probe [flags]           ask a RUNNING daemon to run a fixed harness or native probe
  codebridged ctl call -method M [flags]  ask a RUNNING daemon any Host IPC method (debugging)
  codebridged tunnel doctor [flags]       print the resolved tunnel-client configuration (no secrets)
  codebridged files status|revoke         inspect or revoke native-file grants (grant via CodeBridge.app or 'codebridged trust' on Linux)
  codebridged msg send|list|wait|subs     send/receive bidirectional messages via MCP Events (host.message)
  codebridged agent-mcp-shim              internal run-scoped browser MCP stdio bridge
  codebridged version

Run "codebridged <command> -h" for the flags of each command.
`)
}

// newLogger builds the daemon logger. Lines are stable key=value text.
func newLogger(logFile string) (*slog.Logger, func(), error) {
	var w io.Writer = os.Stderr
	cleanup := func() {}
	if strings.TrimSpace(logFile) != "" {
		rw, err := daemon.NewRotatingLogWriter(logFile, daemon.DefaultRotatingLogMaxBytes)
		if err != nil {
			return nil, cleanup, err
		}
		w = rw
		cleanup = func() { _ = rw.Close() }
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})), cleanup, nil
}

// configWithEnv builds the default config, applies environment overrides, then
// parses flags so explicit flags win over the environment.
func configWithEnv(name string, args []string, extra func(*flag.FlagSet)) (daemon.Config, *flag.FlagSet, error) {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfg.RegisterFlags(fs)
	if extra != nil {
		extra(fs)
	}
	if err := fs.Parse(args); err != nil {
		return cfg, fs, err
	}
	// Re-derive the socket paths from -run-dir unless they were set explicitly
	// by a flag or the environment.
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	for key, envName := range daemon.DerivedFlagEnv() {
		if envName != "" && strings.TrimSpace(os.Getenv(envName)) != "" {
			explicit[key] = true
		}
	}
	cfg.DerivePaths(explicit)
	cfg.Version = version
	return cfg, fs, cfg.Validate()
}

func runDaemon(args []string) int {
	cfg, _, err := configWithEnv("run", args, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged run: %v\n", err)
		return 2
	}
	logger, cleanup, err := newLogger(cfg.LogFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged run: %v\n", err)
		return 2
	}
	defer cleanup()
	if cfg.WidgetSpike {
		daemon.SetWidgetSpikeRegistrar(approvalspike.Register)
		logger.Info("widget spike enabled", "tools", "phase0_approval,phase0_approval_decide,phase0_signal")
	}
	if !cfg.NoStore {
		store, err := daemon.OpenRuntimeStore(cfg.RuntimeDB)
		if err != nil {
			logger.Error("runtime store unavailable", "path", cfg.RuntimeDB, "error", err.Error())
			return 1
		}
		cfg.Store = store
		defer store.Close()
		providerConfig := agentprovider.Config{
			Environment:       agentEnvironment(cfg.Tunnel.TokenEnv),
			DeniedEnvironment: []string{cfg.Tunnel.TokenEnv, "CODEBRIDGE_TUNNEL_TOKEN_FILE", "CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE"},
		}
		ompConfig, codexConfig, openCodeConfig := providerConfig, providerConfig, providerConfig
		ompConfig.Executable = cfg.AgentOMPBinary
		codexConfig.Executable = cfg.AgentCodexBinary
		openCodeConfig.Executable = cfg.AgentOpenCodeBinary
		providers := map[string]agentport.Provider{
			"omp":      agentprovider.NewOMP(ompConfig),
			"codex":    agentprovider.NewCodex(codexConfig),
			"opencode": agentprovider.NewOpenCode(openCodeConfig),
		}
		cfg.Agents, err = daemon.NewAgentRuntime(store, providers, 2)
		if err != nil {
			logger.Error("agent runtime recovery failed", "error", err.Error())
			return 1
		}
		defer cfg.Agents.Close()
		logger.Info("runtime store opened", "path", cfg.RuntimeDB, "schema_version", store.SchemaVersion())
	}
	d, err := daemon.New(cfg, logger)
	if err != nil {
		logger.Error("startup failed", "error", err.Error())
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := d.Run(ctx); err != nil {
		logger.Error("daemon exited with error", "error", err.Error())
		return 1
	}
	return 0
}

func runSmoke(args []string) int {
	if len(args) == 0 || args[0] != "native-host" {
		fmt.Fprintln(os.Stderr, "codebridged smoke: expected subcommand \"native-host\"")
		return 2
	}
	var only string
	cfg, _, err := configWithEnv("smoke native-host", args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&only, "only", "", "comma-separated check names to run (default: all)")
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged smoke: %v\n", err)
		return 2
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	d, err := daemon.New(cfg, logger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged smoke: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	report, err := d.RunNativeHostSmoke(ctx, splitList(only))
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged smoke: %v\n", err)
		return 1
	}
	return printJSON(report)
}

func runProbe(args []string) int {
	if len(args) == 0 || args[0] != "ingress" {
		fmt.Fprintln(os.Stderr, "codebridged probe: expected subcommand \"ingress\"")
		return 2
	}
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("probe ingress", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", cfg.MCPSocket, "MCP ingress Unix socket")
	tokenFile := fs.String("token-file", cfg.Tunnel.TokenFile, "file holding the per-launch bearer secret (0600)")
	tool := fs.String("tool", "ping", "tool to call (e.g. ping, health, browser_start, computer_start, approval_decide, approvals_pending)")
	argsRaw := fs.String("args", "", "JSON object of tool arguments, e.g. '{\"session_id\":\"ses_x\"}'")
	expect := fs.String("expect", "authorized", "expected outcome: authorized|unauthorized")
	noToken := fs.Bool("no-token", false, "send no Authorization header (local_mcp path)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	toolArgs, err := parseProbeArgs(*argsRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged probe: %v\n", err)
		return 2
	}
	token := ""
	if !*noToken {
		var err error
		token, err = daemon.ReadTokenFile(*tokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged probe: read token file: %v\n", err)
			return 2
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := daemon.ProbeMCP(ctx, *socket, token, *tool, toolArgs)
	observed := "authorized"
	if err != nil {
		observed = "unauthorized"
		lower := strings.ToLower(err.Error())
		if !strings.Contains(lower, "401") && !strings.Contains(lower, "unauthorized") {
			fmt.Fprintf(os.Stderr, "codebridged probe: %v\n", err)
			return 1
		}
	}
	if observed != *expect {
		fmt.Fprintf(os.Stderr, "codebridged probe: expected %s but observed %s\n", *expect, observed)
		return 1
	}
	if err != nil {
		return printJSON(map[string]any{"tool": *tool, "observed": observed, "expected": *expect})
	}
	out := map[string]any{
		"tool":     *tool,
		"observed": observed,
		"expected": *expect,
		"is_error": res.IsError,
	}
	if len(res.Structured) > 0 {
		out["result"] = json.RawMessage(res.Structured)
	}
	// The tool result _meta verbatim: for an approval_required result this is
	// where the approval token arrives (the local operator's stand-in for the
	// approval widget). The bearer secret is never printed.
	if len(res.Meta) > 0 {
		out["meta"] = json.RawMessage(res.Meta)
	}
	if res.Text != "" {
		out["text"] = res.Text
	}
	return printJSON(out)
}

// parseProbeArgs decodes the probe's -args JSON object. An empty string means
// no arguments; anything that is not a single JSON object is refused.
func parseProbeArgs(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil, fmt.Errorf("-args must be a single JSON object: %w", err)
	}
	if args == nil {
		return nil, fmt.Errorf("-args must be a JSON object, got %q", raw)
	}
	return args, nil
}

func runCtl(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "codebridged ctl: expected health|smoke|probe|call")
		return 2
	}
	sub := args[0]
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("ctl "+sub, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("host-socket", cfg.HostSocket, "running daemon's Host IPC socket")
	timeout := fs.Duration("timeout", 120*time.Second, "request timeout")
	role := fs.String("role", "diagnostics", "Host IPC role to connect with: diagnostics|app|harness")
	only := fs.String("only", "", "comma-separated smoke checks (ctl smoke)")
	probe := fs.String("probe", "permissions", "probe name (ctl probe)")
	timeoutMS := fs.Int("timeout-ms", 0, "probe timeout in milliseconds (ctl probe)")
	method := fs.String("method", "", "Host IPC method to invoke (ctl call; debugging)")
	params := fs.String("params", "", "JSON object of params for -method (ctl call)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	client, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath:   *socket,
		Role:         hostipc.Role(*role),
		AppVersion:   version,
		Capabilities: []hostipc.Capability{hostipc.CapHost, hostipc.CapNativeHostSmoke},
		Timeout:      *timeout,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged ctl: connect %s: %v\n", *socket, err)
		return 1
	}
	defer func() { _ = client.Close() }()
	hello := client.Hello()
	fmt.Fprintf(os.Stderr, "handshake: role=%s class=%s signature_verified=%t protocol=%d.%d daemon=%s\n",
		hello.Role, hostipc.Role(hello.Role).CallerClass(), hello.SignatureVerified,
		hello.Protocol.Major, hello.Protocol.Minor, hello.DaemonVersion)

	switch sub {
	case "health", "ping":
		var out json.RawMessage
		if herr := client.Call(ctx, hostipc.MethodHealth, nil, &out); herr != nil {
			fmt.Fprintf(os.Stderr, "ctl %s: %v\n", sub, herr)
			return 1
		}
		return printJSON(out)
	case "smoke":
		var params map[string]any
		if list := splitList(*only); len(list) > 0 {
			params = map[string]any{"only": list}
		}
		var out json.RawMessage
		if herr := client.Call(ctx, hostipc.MethodNativeHostSmoke, params, &out); herr != nil {
			fmt.Fprintf(os.Stderr, "ctl smoke: %v\n", herr)
			return 1
		}
		return printJSON(out)
	case "probe":
		params := map[string]any{"probe": *probe}
		if *timeoutMS > 0 {
			params["timeout_ms"] = *timeoutMS
		}
		var out json.RawMessage
		if herr := client.Call(ctx, hostipc.MethodPhase0Probe, params, &out); herr != nil {
			fmt.Fprintf(os.Stderr, "ctl probe: %v\n", herr)
			return 1
		}
		return printJSON(out)
	case "call":
		if *method == "" {
			fmt.Fprintln(os.Stderr, "codebridged ctl call: -method is required")
			return 2
		}
		var in json.RawMessage
		if *params != "" {
			if !json.Valid([]byte(*params)) {
				fmt.Fprintf(os.Stderr, "codebridged ctl call: -params is not valid JSON\n")
				return 2
			}
			in = json.RawMessage(*params)
		}
		var out json.RawMessage
		if herr := client.Call(ctx, *method, in, &out); herr != nil {
			fmt.Fprintf(os.Stderr, "ctl call %s: %v\n", *method, herr)
			return 1
		}
		return printJSON(out)
	default:
		fmt.Fprintf(os.Stderr, "codebridged ctl: unknown subcommand %q\n", sub)
		return 2
	}
}

func runTunnel(args []string) int {
	if len(args) == 0 || args[0] != "doctor" {
		fmt.Fprintln(os.Stderr, "codebridged tunnel: expected subcommand \"doctor\"")
		return 2
	}
	var execHelp bool
	cfg, _, err := configWithEnv("tunnel doctor", args[1:], func(fs *flag.FlagSet) {
		fs.BoolVar(&execHelp, "exec", false, "run <binary> --help to prove the binary and args are usable")
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged tunnel doctor: %v\n", err)
		return 2
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	sup := daemon.NewTunnelSupervisor(cfg, "", logger)

	type doctorReport struct {
		Binary       string `json:"binary"`
		BinaryExists bool   `json:"binary_exists"`
		Executable   bool   `json:"binary_executable"`
		ServerURL    string `json:"server_url"`
		HealthSocket string `json:"health_socket"`
		TokenEnv     string `json:"token_env"`
		TokenFile    string `json:"token_file"`
		// Control-plane posture: presence only. The API key value is never
		// read, rendered or logged — only the configured path reference.
		TunnelIDPresent  bool     `json:"tunnel_id_present"`
		APIKeyFile       string   `json:"api_key_file"`
		APIKeyFileExists bool     `json:"api_key_file_exists"`
		APIKeyFileMode   string   `json:"api_key_file_mode"`
		APIKeyFileError  string   `json:"api_key_file_error,omitempty"`
		Args             []string `json:"args"`
		ExecError        string   `json:"exec_error,omitempty"`
		ExecExit         *int     `json:"exec_exit_code,omitempty"`
		ExecStdout       string   `json:"exec_stdout,omitempty"`
		ExecStderr       string   `json:"exec_stderr,omitempty"`
	}
	keyFile := cfg.ControlPlaneKeyFile()
	report := doctorReport{
		Binary:           cfg.Tunnel.Binary,
		ServerURL:        sup.ServerURL(),
		HealthSocket:     cfg.Tunnel.HealthSocket,
		TokenEnv:         cfg.Tunnel.TokenEnv,
		TokenFile:        cfg.Tunnel.TokenFile,
		TunnelIDPresent:  strings.TrimSpace(cfg.Tunnel.ControlPlaneTunnelID) != "",
		APIKeyFile:       keyFile.Path,
		APIKeyFileExists: keyFile.Exists,
		APIKeyFileMode:   keyFile.Mode,
		APIKeyFileError:  keyFile.Error,
		Args:             sup.BuildArgs(),
	}
	if cfg.Tunnel.Binary != "" {
		if fi, err := os.Stat(cfg.Tunnel.Binary); err == nil {
			report.BinaryExists = true
			report.Executable = !fi.IsDir() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0)
		} else {
			report.ExecError = err.Error()
		}
	}
	if execHelp && report.BinaryExists && report.Executable {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, cfg.Tunnel.Binary, "--help")
		cmd.Env = append(os.Environ(), cfg.Tunnel.TokenEnv+"=Bearer <redacted>")
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		code := 0
		if runErr != nil {
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				report.ExecError = runErr.Error()
				code = -1
			}
		}
		report.ExecExit = &code
		report.ExecStdout = stdout.String()
		report.ExecStderr = stderr.String()
	}
	return printJSON(report)
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }

func newStdioLogger(logFile string) (*slog.Logger, func(), error) {
	var w io.Writer = os.Stderr
	cleanup := func() {}
	if strings.TrimSpace(logFile) != "" {
		rw, err := daemon.NewRotatingLogWriter(logFile, daemon.DefaultRotatingLogMaxBytes)
		if err != nil {
			return nil, cleanup, err
		}
		w = rw
		cleanup = func() { _ = rw.Close() }
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelWarn})), cleanup, nil
}

func parseMCPStdioArgs(args []string) (daemon.MCPStdioOptions, string, error) {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	explicit := map[string]bool{}
	for key, envName := range daemon.DerivedFlagEnv() {
		if envName != "" && strings.TrimSpace(os.Getenv(envName)) != "" {
			explicit[key] = true
		}
	}
	cfg.DerivePaths(explicit)

	fs := flag.NewFlagSet("mcp-stdio", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("socket", cfg.MCPSocket, "running daemon's MCP ingress Unix socket (local mode)")
	hubURL := fs.String("hub-url", strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_URL")), "optional remote Universal MCP Hub URL (switches mcp-stdio to remote multi-PC mode)")
	hubTokenFile := fs.String("hub-token-file", strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_TOKEN_FILE")), "0600 file containing the Hub Bearer token (or set CODEBRIDGE_HUB_TOKEN; remote mode only)")
	hubHost := fs.String("hub-host", strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_HOST")), "optional fixed host_id to target /hosts/{host_id}/mcp (remote mode only)")
	allowComputer := fs.Bool("allow-computer", false, "expose computer_* tools to this local stdio client (default false; local_ui approval still applies)")
	schemaProfile := fs.String("schema-profile", string(compat.ProfileUniversal), "tool JSON Schema compatibility profile: universal|raw")
	connectTimeout := fs.Duration("connect-timeout", daemon.DefaultMCPStdioConnectTimeout, "timeout for connecting to the daemon MCP socket or Hub")
	callTimeout := fs.Duration("call-timeout", daemon.DefaultMCPStdioCallTimeout, "per-tool-call timeout")
	maxFrameBytes := fs.Int("max-frame-bytes", daemon.DefaultMCPStdioMaxFrameBytes, "maximum inbound JSON-RPC frame size in bytes")
	logFile := fs.String("log", "", "optional log file path (empty logs warnings/errors to stderr only; never stdout)")
	if err := fs.Parse(args); err != nil {
		return daemon.MCPStdioOptions{}, "", err
	}
	if fs.NArg() > 0 {
		return daemon.MCPStdioOptions{}, "", fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	trimmedHubURL := strings.TrimSpace(*hubURL)
	trimmedHubTokenFile := strings.TrimSpace(*hubTokenFile)
	trimmedHubHost := strings.TrimSpace(*hubHost)
	hubToken := ""
	sock := strings.TrimSpace(*socket)
	if trimmedHubURL != "" {
		if trimmedHubTokenFile != "" {
			tok, err := daemon.ReadTokenFile(trimmedHubTokenFile)
			if err != nil {
				return daemon.MCPStdioOptions{}, "", fmt.Errorf("read -hub-token-file: %w", err)
			}
			hubToken = tok
		} else {
			hubToken = strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_TOKEN"))
		}
		if hubToken == "" {
			return daemon.MCPStdioOptions{}, "", errors.New("-hub-url requires a token via -hub-token-file or CODEBRIDGE_HUB_TOKEN")
		}
		sock = ""
	} else {
		if trimmedHubTokenFile != "" || trimmedHubHost != "" {
			return daemon.MCPStdioOptions{}, "", errors.New("-hub-token-file and -hub-host require -hub-url")
		}
		if sock == "" || !filepath.IsAbs(sock) {
			return daemon.MCPStdioOptions{}, "", errors.New("-socket must be a non-empty absolute path")
		}
	}
	if *connectTimeout <= 0 {
		return daemon.MCPStdioOptions{}, "", errors.New("-connect-timeout must be positive")
	}
	if *callTimeout <= 0 {
		return daemon.MCPStdioOptions{}, "", errors.New("-call-timeout must be positive")
	}
	if *maxFrameBytes <= 0 || *maxFrameBytes > 16<<20 {
		return daemon.MCPStdioOptions{}, "", fmt.Errorf("-max-frame-bytes must be between 1 and %d", 16<<20)
	}
	profile, err := compat.ParseSchemaProfile(*schemaProfile)
	if err != nil {
		return daemon.MCPStdioOptions{}, "", fmt.Errorf("-schema-profile: %w", err)
	}
	return daemon.MCPStdioOptions{
		SocketPath:     sock,
		HubURL:         trimmedHubURL,
		HubToken:       hubToken,
		HubHost:        trimmedHubHost,
		AllowComputer:  *allowComputer,
		SchemaProfile:  profile,
		MaxFrameBytes:  *maxFrameBytes,
		ConnectTimeout: *connectTimeout,
		CallTimeout:    *callTimeout,
		Version:        version,
	}, strings.TrimSpace(*logFile), nil
}

func runMCPStdio(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runMCPStdioWithIO(ctx, args, os.Stdin, nopWriteCloser{os.Stdout})
}

func runMCPStdioWithIO(ctx context.Context, args []string, in io.ReadCloser, out io.WriteCloser) int {
	opts, logFile, err := parseMCPStdioArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged mcp-stdio: %v\n", err)
		return 2
	}
	logger, cleanup, err := newStdioLogger(logFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged mcp-stdio: %v\n", err)
		return 2
	}
	defer cleanup()
	opts.Logger = logger
	if err := daemon.ServeMCPStdio(ctx, in, out, opts); err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			return 0
		}
		fmt.Fprintf(os.Stderr, "codebridged mcp-stdio: %v\n", err)
		return 1
	}
	return 0
}

func splitList(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func printJSON(v any) int {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(os.Stderr, "encode: %v\n", err)
		return 1
	}
	return 0
}

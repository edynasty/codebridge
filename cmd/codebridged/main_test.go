package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestParseProbeArgs pins the -args plumbing: an empty flag means no arguments,
// a JSON object passes through verbatim, and anything that is not a single JSON
// object is refused before any connection is attempted.
func TestParseProbeArgs(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantNil bool
		wantErr bool
		check   func(t *testing.T, args map[string]any)
	}{
		{name: "empty means no arguments", raw: "", wantNil: true},
		{name: "whitespace means no arguments", raw: "  \n ", wantNil: true},
		{
			name: "object passes through",
			raw:  `{"session_id":"ses_x","read_text":true,"limit":5}`,
			check: func(t *testing.T, args map[string]any) {
				if args["session_id"] != "ses_x" {
					t.Fatalf("session_id = %v, want ses_x", args["session_id"])
				}
				if args["read_text"] != true {
					t.Fatalf("read_text = %v, want true", args["read_text"])
				}
				if args["limit"] != float64(5) {
					t.Fatalf("limit = %#v, want 5", args["limit"])
				}
			},
		},
		{name: "nested object", raw: `{"actions":[{"kind":"move","x":1}]}`, check: func(t *testing.T, args map[string]any) {
			if _, ok := args["actions"].([]any); !ok {
				t.Fatalf("actions = %#v, want an array", args["actions"])
			}
		}},
		{name: "empty object is allowed", raw: "{}", check: func(t *testing.T, args map[string]any) {
			if len(args) != 0 {
				t.Fatalf("args = %#v, want empty", args)
			}
		}},
		{name: "invalid json", raw: "{not json", wantErr: true},
		{name: "array is not an object", raw: `["ses_x"]`, wantErr: true},
		{name: "string is not an object", raw: `"ses_x"`, wantErr: true},
		{name: "null is not an object", raw: "null", wantErr: true},
		{name: "trailing content", raw: `{"a":1} {"b":2}`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, err := parseProbeArgs(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseProbeArgs(%q) = %#v, want an error", tc.raw, args)
				}
				if !strings.Contains(err.Error(), "-args") {
					t.Fatalf("error = %v, want it to name -args", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseProbeArgs(%q): %v", tc.raw, err)
			}
			if tc.wantNil {
				if args != nil {
					t.Fatalf("args = %#v, want nil", args)
				}
				return
			}
			if args == nil {
				t.Fatal("args = nil, want an object")
			}
			if tc.check != nil {
				tc.check(t, args)
			}
		})
	}
}

// TestRunProbeRejectsBadArgs verifies the CLI refuses a malformed -args before
// it tries to reach the daemon, so a typo cannot look like an auth failure.
func TestRunProbeRejectsBadArgs(t *testing.T) {
	if code := runProbe([]string{"ingress", "-no-token", "-args", "{not json"}); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}

func TestParseMCPStdioArgs(t *testing.T) {
	t.Run("defaults and env precedence", func(t *testing.T) {
		tmp := t.TempDir()
		runDir := filepath.Join(tmp, "cb-run")
		wantDefaultSock := filepath.Join(runDir, "mcp.sock")
		customSock := filepath.Join(tmp, "custom", "mcp.sock")
		flagSock := filepath.Join(tmp, "flag", "mcp.sock")
		flagLog := filepath.Join(tmp, "flag", "stdio.log")

		t.Setenv(daemon.EnvRunDir, runDir)
		t.Setenv(daemon.EnvMCPSocket, "")
		opts, logFile, err := parseMCPStdioArgs(nil)
		if err != nil {
			t.Fatalf("parseMCPStdioArgs(nil): %v", err)
		}
		if opts.SocketPath != wantDefaultSock {
			t.Fatalf("SocketPath = %q, want %q", opts.SocketPath, wantDefaultSock)
		}
		if opts.AllowComputer {
			t.Fatal("AllowComputer defaulted to true, want false")
		}
		if opts.SchemaProfile != compat.ProfileUniversal {
			t.Fatalf("SchemaProfile = %q, want %q", opts.SchemaProfile, compat.ProfileUniversal)
		}
		if logFile != "" {
			t.Fatalf("logFile = %q, want empty", logFile)
		}

		// Explicit CODEBRIDGE_MCP_SOCKET overrides CODEBRIDGE_RUN_DIR.
		t.Setenv(daemon.EnvMCPSocket, customSock)
		opts, _, err = parseMCPStdioArgs(nil)
		if err != nil {
			t.Fatalf("parseMCPStdioArgs with CODEBRIDGE_MCP_SOCKET: %v", err)
		}
		if opts.SocketPath != customSock {
			t.Fatalf("SocketPath = %q, want %q", opts.SocketPath, customSock)
		}

		// Explicit -socket flag overrides environment.
		opts, logFile, err = parseMCPStdioArgs([]string{
			"-socket", flagSock,
			"-allow-computer",
			"-schema-profile", "raw",
			"-connect-timeout", "5s",
			"-call-timeout", "45s",
			"-max-frame-bytes", "1048576",
			"-log", flagLog,
		})
		if err != nil {
			t.Fatalf("parseMCPStdioArgs flags: %v", err)
		}
		if opts.SocketPath != flagSock || !opts.AllowComputer || opts.SchemaProfile != compat.ProfileRaw {
			t.Fatalf("opts = %+v", opts)
		}
		if opts.ConnectTimeout != 5*time.Second || opts.CallTimeout != 45*time.Second || opts.MaxFrameBytes != 1048576 {
			t.Fatalf("timeouts/limits = %+v", opts)
		}
		if logFile != flagLog {
			t.Fatalf("logFile = %q", logFile)
		}
	})

	absSock := filepath.Join(t.TempDir(), "mcp.sock")
	badCases := []struct {
		name string
		args []string
	}{
		{name: "rejects token flag", args: []string{"-token", "secret"}},
		{name: "rejects token-file flag", args: []string{"-token-file", filepath.Join(t.TempDir(), "token")}},
		{name: "rejects hub-url without token", args: []string{"-hub-url", "https://hub.example.com/mcp"}},
		{name: "rejects hub-host without hub-url", args: []string{"-socket", absSock, "-hub-host", "mac-1"}},
		{name: "rejects relative socket", args: []string{"-socket", "relative/mcp.sock"}},
		{name: "rejects empty socket", args: []string{"-socket", "   "}},
		{name: "rejects zero connect timeout", args: []string{"-socket", absSock, "-connect-timeout", "0s"}},
		{name: "rejects negative call timeout", args: []string{"-socket", absSock, "-call-timeout", "-1s"}},
		{name: "rejects zero max frame bytes", args: []string{"-socket", absSock, "-max-frame-bytes", "0"}},
		{name: "rejects oversized max frame bytes", args: []string{"-socket", absSock, "-max-frame-bytes", "33554432"}},
		{name: "rejects invalid schema profile", args: []string{"-socket", absSock, "-schema-profile", "bogus"}},
		{name: "rejects positional args", args: []string{"-socket", absSock, "extra"}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			r, w := io.Pipe()
			_ = r.Close()
			_ = w.Close()
			if code := runMCPStdioWithIO(context.Background(), tc.args, r, w); code != 2 {
				t.Fatalf("runMCPStdioWithIO(%v) exit code = %d, want 2", tc.args, code)
			}
		})
	}
}

type captureWriteCloser struct {
	dst io.WriteCloser
	mu  sync.Mutex
	buf bytes.Buffer
}

func (c *captureWriteCloser) Write(p []byte) (int, error) {
	c.mu.Lock()
	_, _ = c.buf.Write(p)
	c.mu.Unlock()
	return c.dst.Write(p)
}

func (c *captureWriteCloser) Close() error { return c.dst.Close() }

func (c *captureWriteCloser) Lines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw := strings.TrimSpace(c.buf.String())
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

// TestRunMCPStdioEndToEndAndStdoutPurity exercises the CLI entrypoint against a
// live daemon socket, proving clean exit code 0 on client EOF and ensuring
// every line emitted to stdout is valid JSON-RPC (no stray log lines).
func TestRunMCPStdioEndToEndAndStdoutPurity(t *testing.T) {
	base, err := os.MkdirTemp("", "cbcli")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })

	cfg := daemon.DefaultConfig()
	cfg.DataDir = filepath.Join(base, "data")
	cfg.RunDir = filepath.Join(base, "run")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "hostipc.sock")
	cfg.Tunnel.Enabled = false
	cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "tunnel-health.sock")
	cfg.LogFile = ""

	d, err := daemon.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("daemon.New: %v", err)
	}
	dCtx, cancelDaemon := context.WithCancel(context.Background())
	daemonDone := make(chan error, 1)
	go func() { daemonDone <- d.Run(dCtx) }()
	t.Cleanup(func() {
		cancelDaemon()
		if err := <-daemonDone; err != nil {
			t.Errorf("daemon.Run: %v", err)
		}
	})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(cfg.MCPSocket); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	capturedOut := &captureWriteCloser{dst: outW}

	cliDone := make(chan int, 1)
	go func() {
		cliDone <- runMCPStdioWithIO(context.Background(), []string{"-socket", cfg.MCPSocket}, inR, capturedOut)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "cli-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || res.IsError {
		t.Fatalf("health: err=%v res=%+v", err, res)
	}

	_ = session.Close()
	_ = inW.Close()
	_ = outR.Close()

	select {
	case code := <-cliDone:
		if code != 0 {
			t.Fatalf("runMCPStdioWithIO exit code = %d, want 0 on clean client EOF", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runMCPStdioWithIO hung after stdin closed")
	}

	lines := capturedOut.Lines()
	if len(lines) == 0 {
		t.Fatal("expected JSON-RPC frames on stdout, got none")
	}
	for i, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("stdout line %d is not valid JSON-RPC (%v): %q", i, err, line)
		}
		if obj["jsonrpc"] != "2.0" {
			t.Fatalf("stdout line %d missing jsonrpc=2.0: %q", i, line)
		}
	}
}

func TestRotatingLogWriterRotatesAndPreservesPermissions(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "daemon.log")

	rw, err := daemon.NewRotatingLogWriter(logPath, 64)
	if err != nil {
		t.Fatalf("NewRotatingLogWriter: %v", err)
	}
	defer rw.Close()

	chunk1 := strings.Repeat("a", 40) + "\n"
	chunk2 := strings.Repeat("b", 40) + "\n"
	if _, err := rw.Write([]byte(chunk1)); err != nil {
		t.Fatalf("write chunk1: %v", err)
	}
	if _, err := rw.Write([]byte(chunk2)); err != nil {
		t.Fatalf("write chunk2: %v", err)
	}

	backupData, err := os.ReadFile(logPath + ".1")
	if err != nil {
		t.Fatalf("expected rotated backup .1 file: %v", err)
	}
	if string(backupData) != chunk1 {
		t.Fatalf("backup content = %q, want %q", string(backupData), chunk1)
	}
	activeData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read active log: %v", err)
	}
	if string(activeData) != chunk2 {
		t.Fatalf("active content = %q, want %q", string(activeData), chunk2)
	}
	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat active log: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("log permissions = %o, want 0600", info.Mode().Perm())
	}
}

func TestRunMCPStdioRemoteMultiPCHub(t *testing.T) {
	base, err := os.MkdirTemp("", "cbhubstdio")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })

	// 1. Start a real Split Hub.
	hub, err := mcphub.StartSplitHub(mcphub.ServeConfig{
		ListenAddr:      "127.0.0.1:0",
		AdminListenAddr: "",
		StateDir:        filepath.Join(base, "hub-state"),
		HubName:         "Stdio Remote Hub",
		Version:         "test",
	})
	if err != nil {
		t.Fatalf("StartSplitHub: %v", err)
	}
	defer hub.Close(context.Background())

	// 2. Start a real codebridged daemon and attach it to the Split Hub.
	cfg := daemon.DefaultConfig()
	cfg.DataDir = filepath.Join(base, "data")
	cfg.RunDir = filepath.Join(base, "run")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "hostipc.sock")
	cfg.Tunnel.Enabled = false
	cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "tunnel-health.sock")
	cfg.LogFile = ""
	d, err := daemon.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	dCtx, cancelDaemon := context.WithCancel(context.Background())
	daemonDone := make(chan error, 1)
	go func() { daemonDone <- d.Run(dCtx) }()
	t.Cleanup(func() {
		cancelDaemon()
		<-daemonDone
	})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(cfg.MCPSocket); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	enrCode, _, err := hub.Registry.AuthStore().CreateEnrollment(10*time.Minute, "default")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := d.ConfigureHubLink(ctx, daemon.HubLinkConfigureRequest{
		HubURL:         "http://" + hub.MainAddr,
		EnrollmentCode: enrCode,
		HostID:         "mac-remote-1",
		HostName:       "Mac Remote",
	}); err != nil {
		t.Fatalf("ConfigureHubLink: %v", err)
	}
	waitUntil := time.Now().Add(5 * time.Second)
	for time.Now().Before(waitUntil) {
		hs := hub.Registry.ListHosts("default")
		if len(hs) == 1 && hs[0].Online && hs[0].ToolCount > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// 3. Create a revocable Bearer token stored in a 0600 file.
	tokPlain, _, err := hub.Tokens.CreateToken(mcphub.CreateTokenRequest{
		Label:        "stdio-remote",
		AccountID:    "default",
		ScopeChannel: mcphub.ScopeChannelRemoteAI,
	})
	if err != nil {
		t.Fatal(err)
	}
	tokFile := filepath.Join(base, "hub-token")
	if err := os.WriteFile(tokFile, []byte(tokPlain+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. Bridge stdio -> remote Hub via -hub-url + -hub-token-file.
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	cliDone := make(chan int, 1)
	go func() {
		cliDone <- runMCPStdioWithIO(context.Background(), []string{
			"-hub-url", "http://" + hub.MainAddr,
			"-hub-token-file", tokFile,
		}, inR, outW)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "muse-stdio", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatalf("client.Connect remote stdio: %v", err)
	}

	// Verify tools/list has no host_list and no host/host_id properties, and call health over remote Hub stdio bridge.
	tl, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools over remote stdio: %v", err)
	}
	for _, tool := range tl.Tools {
		if tool.Name == "host_list" {
			t.Fatal("remote stdio tools/list must not expose host_list")
		}
		rawSchema, _ := json.Marshal(tool.InputSchema)
		var schemaObj map[string]any
		_ = json.Unmarshal(rawSchema, &schemaObj)
		if props, ok := schemaObj["properties"].(map[string]any); ok {
			if _, has := props["host"]; has {
				t.Fatalf("tool %q exposed host property over remote stdio: %s", tool.Name, string(rawSchema))
			}
			if _, has := props["host_id"]; has {
				t.Fatalf("tool %q exposed host_id property over remote stdio: %s", tool.Name, string(rawSchema))
			}
		}
	}

	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "health",
	})
	if err != nil || res.IsError {
		t.Fatalf("health over remote stdio: err=%v res=%+v", err, res)
	}

	_ = session.Close()
	_ = inW.Close()
	_ = outR.Close()
	select {
	case code := <-cliDone:
		if code != 0 {
			t.Fatalf("remote mcp-stdio exit code = %d, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("remote mcp-stdio hung on EOF")
	}
}

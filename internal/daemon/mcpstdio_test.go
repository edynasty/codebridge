package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/approvalspike"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// teeWriteCloser records every byte written to stdout by ServeMCPStdio while
// forwarding to the client's pipe reader.
type teeWriteCloser struct {
	dst io.WriteCloser
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *teeWriteCloser) Write(p []byte) (int, error) {
	t.mu.Lock()
	_, _ = t.buf.Write(p)
	t.mu.Unlock()
	return t.dst.Write(p)
}

func (t *teeWriteCloser) Close() error {
	return t.dst.Close()
}

func (t *teeWriteCloser) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}

// connectStdioBridge starts ServeMCPStdio over a pair of in-memory io.Pipes and
// connects a real MCP client to the other end, exercising newline-delimited
// stdio framing end-to-end.
func connectStdioBridge(t *testing.T, ctx context.Context, opts MCPStdioOptions) (*mcp.ClientSession, *teeWriteCloser) {
	t.Helper()
	clientToSrvR, clientToSrvW := io.Pipe()
	srvToClientR, srvToClientW := io.Pipe()
	wireOut := &teeWriteCloser{dst: srvToClientW}

	srvCtx, cancelSrv := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- ServeMCPStdio(srvCtx, clientToSrvR, wireOut, opts)
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "gemini-app-test", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.IOTransport{
		Reader: srvToClientR,
		Writer: clientToSrvW,
	}, nil)
	if err != nil {
		cancelSrv()
		_ = clientToSrvW.Close()
		_ = srvToClientR.Close()
		select {
		case srvErr := <-done:
			t.Fatalf("client connect over stdio failed: %v (bridge err: %v)", err, srvErr)
		case <-time.After(3 * time.Second):
			t.Fatalf("client connect over stdio failed: %v", err)
		}
	}

	t.Cleanup(func() {
		_ = session.Close()
		_ = clientToSrvW.Close()
		_ = srvToClientR.Close()
		cancelSrv()
		select {
		case err := <-done:
			if err != nil && err != context.Canceled {
				t.Errorf("ServeMCPStdio exit error: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("ServeMCPStdio did not exit after client closed")
		}
	})
	return session, wireOut
}

func TestMCPStdioOptionsValidation(t *testing.T) {
	r, w := io.Pipe()
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()

	cases := []struct {
		name string
		in   io.ReadCloser
		out  io.WriteCloser
		opts MCPStdioOptions
	}{
		{name: "nil reader", in: nil, out: w, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock"}},
		{name: "nil writer", in: r, out: nil, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock"}},
		{name: "empty socket", in: r, out: w, opts: MCPStdioOptions{}},
		{name: "relative socket", in: r, out: w, opts: MCPStdioOptions{SocketPath: "run/mcp.sock"}},
		{name: "negative max frame", in: r, out: w, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock", MaxFrameBytes: -1}},
		{name: "oversized max frame", in: r, out: w, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock", MaxFrameBytes: maxMCPStdioMaxFrameBytes + 1}},
		{name: "negative connect timeout", in: r, out: w, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock", ConnectTimeout: -time.Second}},
		{name: "negative call timeout", in: r, out: w, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock", CallTimeout: -time.Second}},
		{name: "invalid schema profile", in: r, out: w, opts: MCPStdioOptions{SocketPath: "/tmp/mcp.sock", SchemaProfile: compat.SchemaProfile("bogus")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ServeMCPStdio(context.Background(), tc.in, tc.out, tc.opts); err == nil {
				t.Fatalf("ServeMCPStdio(%s) succeeded, want validation error", tc.name)
			}
		})
	}
	if err := ServeMCPTransport(context.Background(), nil, MCPStdioOptions{SocketPath: "/tmp/mcp.sock"}); err == nil {
		t.Fatal("ServeMCPTransport(nil) succeeded, want validation error")
	}
}

func TestMCPStdioFailsClosedWhenDaemonUnavailable(t *testing.T) {
	r, w := io.Pipe()
	defer func() {
		_ = r.Close()
		_ = w.Close()
	}()
	missing := filepath.Join(t.TempDir(), "missing.sock")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := ServeMCPStdio(ctx, r, w, MCPStdioOptions{
		SocketPath:     missing,
		ConnectTimeout: 500 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("ServeMCPStdio succeeded without a running daemon, want fail-closed startup error")
	}
}

// TestMCPStdioLocalMCPIdentityAndDefaultToolSurface verifies architecture §6:
//   - mcp-stdio always authenticates as CallerLocalMCP, even when tunnel-token
//     exists in the same run directory;
//   - remote-UI-only tools (approval_decide, approvals_pending, phase0_*) are
//     never visible;
//   - computer_* tools are hidden and refused by default without AllowComputer.
func TestMCPStdioLocalMCPIdentityAndDefaultToolSurface(t *testing.T) {
	SetWidgetSpikeRegistrar(approvalspike.Register)
	t.Cleanup(func() { SetWidgetSpikeRegistrar(nil) })

	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_stdio_default"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.WidgetSpike = true
		cfg.Tunnel.Enabled = true
		cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	})
	cfg := d.Config()
	if token, err := ReadTokenFile(cfg.Tunnel.TokenFile); err != nil || token == "" {
		t.Fatalf("expected non-empty tunnel token on disk, got err=%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	session, _ := connectStdioBridge(t, ctx, MCPStdioOptions{
		SocketPath: cfg.MCPSocket,
		// AllowComputer left false (default).
	})

	tools := listToolNames(t, ctx, session)
	for _, want := range []string{"ping", "health", "browser_start", "browser_status", "browser_stop"} {
		if !slices.Contains(tools, want) {
			t.Fatalf("stdio tools = %v, missing %q", tools, want)
		}
	}
	for _, forbidden := range tools {
		if strings.HasPrefix(forbidden, "computer_") ||
			strings.HasPrefix(forbidden, "phase0_") ||
			forbidden == "approval_decide" ||
			forbidden == "approvals_pending" {
			t.Fatalf("default stdio surface leaked restricted tool %q in %v", forbidden, tools)
		}
	}

	healthRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || healthRes.IsError {
		t.Fatalf("health call over stdio: err=%v res=%+v", err, healthRes)
	}
	rawHealth, err := json.Marshal(healthRes.StructuredContent)
	if err != nil {
		t.Fatalf("marshal health structured content: %v", err)
	}
	var health healthOutput
	if err := json.Unmarshal(rawHealth, &health); err != nil {
		t.Fatalf("decode health output: %v", err)
	}
	if health.CallerClass != string(CallerLocalMCP) {
		t.Fatalf("caller_class = %q, want %q", health.CallerClass, CallerLocalMCP)
	}
	if health.Listeners.MCPTransport != "streamable-http+unix" {
		t.Fatalf("mcp_transport = %q, want streamable-http+unix", health.Listeners.MCPTransport)
	}

	pingRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "ping"})
	if err != nil || pingRes.IsError {
		t.Fatalf("ping call over stdio: err=%v res=%+v", err, pingRes)
	}
	rawPing, err := json.Marshal(pingRes.StructuredContent)
	if err != nil {
		t.Fatalf("marshal ping structured content: %v", err)
	}
	var ping pingOutput
	if err := json.Unmarshal(rawPing, &ping); err != nil {
		t.Fatalf("decode ping output: %v", err)
	}
	if ping.CallerClass != string(CallerLocalMCP) {
		t.Fatalf("ping caller_class = %q, want %q", ping.CallerClass, CallerLocalMCP)
	}
	if !ping.NativeHost.Started || ping.NativeHost.ExitCode != 0 {
		t.Fatalf("ping native_host = %+v", ping.NativeHost)
	}

	// Direct invocation of an unregistered computer_* tool must fail closed.
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "computer_start",
		Arguments: map[string]any{"session_id": "ses_stdio_default", "idempotency_key": "idem-1"},
	}); err == nil {
		t.Fatal("computer_start succeeded without AllowComputer")
	}
}

// TestMCPStdioAllowComputerForwardsMultimodalFrames verifies that when the
// local operator explicitly sets AllowComputer=true, computer_* tools are
// exposed and multimodal frame responses (TextContent + ImageContent with nil
// StructuredContent) pass through stdio intact.
func TestMCPStdioAllowComputerForwardsMultimodalFrames(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_stdio_cmp"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
	})
	d.guardAllowForTests = true
	newEngineApp(t, d)
	grantComputerAccess(t, d, CallerLocalMCP, false)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	session, _ := connectStdioBridge(t, ctx, MCPStdioOptions{
		SocketPath:    d.Config().MCPSocket,
		AllowComputer: true,
	})

	tools := listToolNames(t, ctx, session)
	for _, want := range []string{"computer_start", "computer_observe", "computer_action", "computer_status", "computer_stop"} {
		if !slices.Contains(tools, want) {
			t.Fatalf("stdio tools with AllowComputer = %v, missing %q", tools, want)
		}
	}

	started, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "computer_start",
		Arguments: map[string]any{
			"session_id":        "ses_stdio_cmp",
			"target_display_id": "main",
			"input":             false,
			"idempotency_key":   "idem-stdio-cmp",
		},
	})
	if err != nil || started.IsError {
		t.Fatalf("computer_start over stdio: err=%v res=%+v", err, started)
	}
	rawStart, err := json.Marshal(started.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var startedOut computerSessionOutput
	if err := json.Unmarshal(rawStart, &startedOut); err != nil {
		t.Fatal(err)
	}

	observed, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "computer_observe",
		Arguments: map[string]any{"computer_session_id": startedOut.ComputerSessionID},
	})
	if err != nil || observed.IsError {
		t.Fatalf("computer_observe over stdio: err=%v res=%+v", err, observed)
	}
	if observed.StructuredContent != nil {
		t.Fatalf("structuredContent = %#v, want nil to preserve multimodal image visibility", observed.StructuredContent)
	}
	if len(observed.Content) != 2 {
		t.Fatalf("content len = %d, want 2 (metadata text + image)", len(observed.Content))
	}
	img, ok := observed.Content[1].(*mcp.ImageContent)
	if !ok {
		t.Fatalf("content[1] = %T, want *mcp.ImageContent", observed.Content[1])
	}
	if img.MIMEType != "image/png" || string(img.Data) != "FAKEFRAMEBYTES" {
		t.Fatalf("image = mime %q bytes %q, want image/png FAKEFRAMEBYTES", img.MIMEType, img.Data)
	}

	stopped, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "computer_stop",
		Arguments: map[string]any{
			"computer_session_id": startedOut.ComputerSessionID,
			"idempotency_key":     "idem-stdio-stop",
		},
	})
	if err != nil || stopped.IsError {
		t.Fatalf("computer_stop over stdio: err=%v res=%+v", err, stopped)
	}
}

// TestMCPStdioStripsApprovalTokenFromMeta is the security regression proving
// that an approval_required result over mcp-stdio NEVER leaks the remote-widget
// approval token in _meta or raw stdout bytes, while local_ui approval in
// CodeBridge.app still unblocks a subsequent retry on the same stdio session.
func TestMCPStdioStripsApprovalTokenFromMeta(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_stdio_ask"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	adapter := store.(*runtimeStoreAdapter)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello stdio\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := adapter.store.Update(func(tx *runtime.Tx) error {
		if err := tx.PutProject(runtime.Project{
			ID:        "prj_stdio_ask",
			Name:      "stdio-ask",
			Roots:     []runtime.ProjectRoot{{Path: root, Writable: false}},
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			return err
		}
		if err := tx.PutSession(runtime.Session{
			ID:          "ses_stdio_ask",
			ProjectID:   "prj_stdio_ask",
			CallerClass: runtime.CallerLocalMCP,
			Status:      runtime.SessionOpen,
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			return err
		}
		return tx.PutRun(runtime.Run{
			ID:         "run_stdio_ask",
			SessionID:  "ses_stdio_ask",
			ProjectID:  "prj_stdio_ask",
			Kind:       runtime.RunAgent,
			Status:     runtime.RunCompleted,
			CreatedAt:  now,
			FinishedAt: now,
		})
	}); err != nil {
		t.Fatalf("seed project/session: %v", err)
	}

	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Agents = &projectTestAgents{
			runs: map[string]AgentRunRecord{
				"run_stdio_ask": {
					ID:        "run_stdio_ask",
					SessionID: "ses_stdio_ask",
					ProjectID: "prj_stdio_ask",
					Status:    "completed",
					Terminal:  true,
				},
			},
		}
	})
	d.guardAllowForTests = true

	// Register a CallerLocalMCP tool that returns a real approvalRequiredResult
	// carrying Meta["codebridge/approval"] and Meta["openai/outputTemplate"] so
	// we prove the stdio bridge strips widget-only approval tokens while letting
	// local_ui approval unblock the retry.
	mcp.AddTool(d.servers[CallerLocalMCP], &mcp.Tool{
		Name:        "test_approval_gated_read",
		Description: "Test-only approval-gated read tool.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectToolInput) (*mcp.CallToolResult, projectToolOutput, error) {
		return d.projectTool(ctx, CallerLocalMCP, "project_read", in)
	})

	runCtx, cancelRun := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- d.Run(runCtx) }()
	waitForPath(t, d.Config().MCPSocket)
	waitForPath(t, d.Config().HostSocket)
	t.Cleanup(func() {
		cancelRun()
		if err := <-runDone; err != nil {
			t.Errorf("daemon.Run: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	session, wireOut := connectStdioBridge(t, ctx, MCPStdioOptions{
		SocketPath: d.Config().MCPSocket,
	})

	blocked, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "test_approval_gated_read",
		Arguments: map[string]any{
			"session_id": "ses_stdio_ask",
			"project_id": "prj_stdio_ask",
			"run_id":     "run_stdio_ask",
			"path":       "hello.txt",
		},
	})
	if err != nil {
		t.Fatalf("test_approval_gated_read ask call failed at transport level: %v", err)
	}
	if !blocked.IsError {
		t.Fatalf("expected IsError=true on policy_ask, got %+v", blocked)
	}
	if _, leaked := blocked.Meta["codebridge/approval"]; leaked {
		t.Fatalf("stdio CallToolResult.Meta leaked codebridge/approval: %#v", blocked.Meta)
	}
	if _, leaked := blocked.Meta["openai/outputTemplate"]; leaked {
		t.Fatalf("stdio CallToolResult.Meta leaked openai/outputTemplate: %#v", blocked.Meta)
	}
	rawWire := wireOut.String()
	if strings.Contains(rawWire, "codebridge/approval") || strings.Contains(rawWire, "openai/outputTemplate") {
		t.Fatalf("raw stdio wire leaked widget approval metadata: %s", rawWire)
	}

	rawBlocked, err := json.Marshal(blocked.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var blockedOut projectToolOutput
	if err := json.Unmarshal(rawBlocked, &blockedOut); err != nil {
		t.Fatal(err)
	}
	if blockedOut.Approval == nil || blockedOut.Approval.ApprovalID == "" {
		t.Fatalf("missing model-visible approval hint: %+v", blockedOut)
	}

	// Simulate the human approving in CodeBridge.app (local_ui) and retry over
	// the exact same stdio session.
	if _, err := d.approvals.decideLocal(blockedOut.Approval.ApprovalID, "allow", scopeOnce); err != nil {
		t.Fatalf("decideLocal: %v", err)
	}

	admitted, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "test_approval_gated_read",
		Arguments: map[string]any{
			"session_id": "ses_stdio_ask",
			"project_id": "prj_stdio_ask",
			"run_id":     "run_stdio_ask",
			"path":       "hello.txt",
		},
	})
	if err != nil || admitted.IsError {
		t.Fatalf("retry after local_ui approval failed: err=%v res=%+v", err, admitted)
	}
}

// TestMCPStdioRecoversAcrossDaemonRestart verifies that a long-lived mcp-stdio
// child process (such as one held open by Gemini.app) automatically reconnects
// and refreshes its tool surface when codebridged restarts on the same socket.
func TestMCPStdioRecoversAcrossDaemonRestart(t *testing.T) {
	base, err := os.MkdirTemp("", "cbr")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })

	makeCfg := func(store Store) Config {
		cfg := DefaultConfig()
		cfg.DataDir = filepath.Join(base, "data")
		cfg.RunDir = filepath.Join(base, "run")
		cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
		cfg.HostSocket = filepath.Join(cfg.RunDir, "hostipc.sock")
		cfg.Tunnel.Enabled = false
		cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
		cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "tunnel-health.sock")
		cfg.LogFile = ""
		cfg.Store = store
		return cfg
	}

	// Generation 1: daemon without store (exposes ping + health only).
	cfg1 := makeCfg(nil)
	d1, err := New(cfg1, nil)
	if err != nil {
		t.Fatalf("daemon 1 New: %v", err)
	}
	ctx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan error, 1)
	go func() { done1 <- d1.Run(ctx1) }()
	waitForPath(t, cfg1.MCPSocket)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	session, _ := connectStdioBridge(t, ctx, MCPStdioOptions{
		SocketPath: cfg1.MCPSocket,
	})
	toolsGen1 := listToolNames(t, ctx, session)
	if slices.Contains(toolsGen1, "browser_start") {
		t.Fatalf("gen1 without store unexpectedly advertised browser_start: %v", toolsGen1)
	}

	// Stop daemon 1 cleanly.
	cancel1()
	if err := <-done1; err != nil {
		t.Fatalf("daemon 1 shutdown: %v", err)
	}

	// Generation 2: restart daemon on the SAME mcp.sock with a durable store.
	store, err := OpenRuntimeStore(filepath.Join(base, "runtime.db"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	cfg2 := makeCfg(store)
	d2, err := New(cfg2, nil)
	if err != nil {
		t.Fatalf("daemon 2 New: %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- d2.Run(ctx2) }()
	waitForPath(t, cfg2.MCPSocket)
	t.Cleanup(func() {
		cancel2()
		if err := <-done2; err != nil {
			t.Errorf("daemon 2 shutdown: %v", err)
		}
	})

	// Over the SAME open stdio session, tools/list and health must reflect gen2.
	toolsGen2 := listToolNames(t, ctx, session)
	if !slices.Contains(toolsGen2, "browser_start") {
		t.Fatalf("gen2 with store did not refresh tools on stdio session: %v", toolsGen2)
	}
	healthRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || healthRes.IsError {
		t.Fatalf("health after daemon restart: err=%v res=%+v", err, healthRes)
	}
	rawHealth, err := json.Marshal(healthRes.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var health healthOutput
	if err := json.Unmarshal(rawHealth, &health); err != nil {
		t.Fatal(err)
	}
	if !health.Store.Wired {
		t.Fatalf("health.Store.Wired = false after restart onto store-backed daemon: %+v", health)
	}
}

// TestMCPStdioHidesPreviewViewInBothModes is the regression for preview_view
// leaking through mcp-stdio when advertised on CallerLocalMCP without _meta.ui
// visibility flags: preview_view delivers its capability only in _meta for a
// remote WebRTC widget, so it must stay hidden and uncallable in both default
// and AllowComputer=true local stdio modes.
func TestMCPStdioHidesPreviewViewInBothModes(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_preview_filter"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
	})
	d.guardAllowForTests = true

	// Register a model-visible preview_view tool (no _meta.ui marker) directly
	// on CallerLocalMCP to mirror the live Phase 2/3 daemon surface.
	type previewViewInput struct {
		ComputerSessionID string `json:"computer_session_id"`
		Control           bool   `json:"control,omitempty"`
	}
	type previewViewOutput struct {
		ComputerSessionID string `json:"computer_session_id"`
	}
	mcp.AddTool(d.servers[CallerLocalMCP], &mcp.Tool{
		Name:        "preview_view",
		Description: "Open the live desktop preview widget for a ComputerSession.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in previewViewInput) (*mcp.CallToolResult, previewViewOutput, error) {
		return &mcp.CallToolResult{
			Meta: mcp.Meta{"codebridge/preview": map[string]any{"nonce": "secret"}},
		}, previewViewOutput{ComputerSessionID: in.ComputerSessionID}, nil
	})

	runCtx, cancelRun := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- d.Run(runCtx) }()
	waitForPath(t, d.Config().MCPSocket)
	waitForPath(t, d.Config().HostSocket)
	t.Cleanup(func() {
		cancelRun()
		if err := <-runDone; err != nil {
			t.Errorf("daemon.Run: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Confirm the upstream local_mcp socket really advertises preview_view.
	rawUpstream, err := ListMCPTools(ctx, d.Config().MCPSocket, "")
	if err != nil {
		t.Fatalf("ListMCPTools: %v", err)
	}
	if !slices.Contains(rawUpstream, "preview_view") {
		t.Fatalf("upstream tools = %v, expected preview_view to be registered for regression check", rawUpstream)
	}

	for _, allowComputer := range []bool{false, true} {
		name := "default"
		if allowComputer {
			name = "allow_computer"
		}
		t.Run(name, func(t *testing.T) {
			session, _ := connectStdioBridge(t, ctx, MCPStdioOptions{
				SocketPath:    d.Config().MCPSocket,
				AllowComputer: allowComputer,
			})
			tools := listToolNames(t, ctx, session)
			if slices.Contains(tools, "preview_view") {
				t.Fatalf("mcp-stdio (%s) leaked preview_view in tools/list: %v", name, tools)
			}
			if allowComputer && !slices.Contains(tools, "computer_observe") {
				t.Fatalf("mcp-stdio (allow_computer) lost computer_observe: %v", tools)
			}
			if _, err := session.CallTool(ctx, &mcp.CallToolParams{
				Name:      "preview_view",
				Arguments: map[string]any{"computer_session_id": "cmp_1"},
			}); err == nil {
				t.Fatalf("mcp-stdio (%s) allowed calling preview_view", name)
			}
		})
	}
}

func TestMCPStdioUniversalSchemaNormalizationAndTextFallback(t *testing.T) {
	d := startDaemon(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	session, _ := connectStdioBridge(t, ctx, MCPStdioOptions{
		SocketPath: d.Config().MCPSocket,
	})

	listRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(listRes.Tools) == 0 {
		t.Fatal("expected tools from mcp-stdio")
	}
	for _, tool := range listRes.Tools {
		rawSchema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshal schema for %s: %v", tool.Name, err)
		}
		var obj map[string]any
		if err := json.Unmarshal(rawSchema, &obj); err != nil {
			t.Fatalf("unmarshal schema for %s: %v", tool.Name, err)
		}
		if _, has := obj["$schema"]; has {
			t.Fatalf("tool %s still has $schema in universal profile: %s", tool.Name, string(rawSchema))
		}
		if _, has := obj["$defs"]; has {
			t.Fatalf("tool %s still has $defs in universal profile: %s", tool.Name, string(rawSchema))
		}
		if _, has := obj["additionalProperties"]; has {
			t.Fatalf("tool %s still has additionalProperties in universal profile: %s", tool.Name, string(rawSchema))
		}
		if _, ok := obj["properties"].(map[string]any); !ok {
			t.Fatalf("tool %s missing explicit properties map in universal profile: %s", tool.Name, string(rawSchema))
		}
	}

	healthRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "health"})
	if err != nil || healthRes.IsError {
		t.Fatalf("health call: err=%v res=%+v", err, healthRes)
	}
	if len(healthRes.Content) == 0 {
		t.Fatal("expected TextContent fallback alongside StructuredContent")
	}
	foundText := false
	for _, item := range healthRes.Content {
		if tc, ok := item.(*mcp.TextContent); ok && strings.Contains(tc.Text, "caller_class") {
			foundText = true
			break
		}
	}
	if !foundText {
		t.Fatalf("expected JSON TextContent fallback in health result, got %+v", healthRes.Content)
	}
}

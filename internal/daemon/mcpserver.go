package daemon

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CallerClass classifies the ingress caller.
type CallerClass string

const (
	// CallerRemoteAI is a request authenticated with the per-launch tunnel
	// bearer secret: the remote model path through tunnel-client.
	CallerRemoteAI CallerClass = "remote_ai"
	// CallerLocalMCP is a same-user local connection without the tunnel secret.
	CallerLocalMCP CallerClass = "local_mcp"
)

type callerClassKey struct{}

func withCallerClass(ctx context.Context, class CallerClass) context.Context {
	return context.WithValue(ctx, callerClassKey{}, class)
}

func callerClassFrom(r *http.Request) CallerClass {
	if v, ok := r.Context().Value(callerClassKey{}).(CallerClass); ok {
		return v
	}
	return CallerLocalMCP
}

type emptyInput struct{}

type pingOutput struct {
	Status        string     `json:"status"`
	Tool          string     `json:"tool"`
	DaemonVersion string     `json:"daemon_version"`
	Protocol      string     `json:"protocol"`
	UptimeMS      int64      `json:"uptime_ms"`
	CallerClass   string     `json:"caller_class"`
	CheckedAt     string     `json:"checked_at"`
	NativeHost    ExecResult `json:"native_host"`
}

type healthStore struct {
	Wired         bool        `json:"wired"`
	SchemaVersion int         `json:"schema_version,omitempty"`
	Error         string      `json:"error,omitempty"`
	Stats         *StoreStats `json:"stats,omitempty"`
}

type healthListeners struct {
	MCPSocket    string `json:"mcp_socket"`
	HostSocket   string `json:"host_socket"`
	MCPTransport string `json:"mcp_transport"`
}

type healthNativeHost struct {
	GOOS        string `json:"goos"`
	GOARCH      string `json:"goarch"`
	Cwd         string `json:"cwd"`
	HomePresent bool   `json:"home_present"`
	PathEntries int    `json:"path_entries"`
}

type healthOutput struct {
	Status        string           `json:"status"`
	DaemonVersion string           `json:"daemon_version"`
	Protocol      string           `json:"protocol"`
	UptimeMS      int64            `json:"uptime_ms"`
	DaemonPID     int              `json:"daemon_pid"`
	CallerClass   string           `json:"caller_class"`
	Store         healthStore      `json:"store"`
	Computer      computerHealth   `json:"computer"`
	Tunnel        TunnelHealth     `json:"tunnel"`
	Listeners     healthListeners  `json:"listeners"`
	NativeHost    healthNativeHost `json:"native_host"`
}

// buildMCPServers creates the two long-lived MCP servers: one for the
// authenticated remote_ai caller class and one for same-user local_mcp.
//
// They are built once per daemon, not per request: tool state (approval tokens,
// widget sessions, leases) must survive across HTTP requests, and an ingress
// that rebuilt the server every request would silently lose it. Building them
// here also makes a broken tool registration fail loudly at startup instead of
// turning every request into a recovered panic.
func (d *Daemon) buildMCPServers() {
	if d.servers != nil {
		return
	}
	d.servers = map[CallerClass]*mcp.Server{
		CallerRemoteAI: d.newMCPServer(CallerRemoteAI, true),
		CallerLocalMCP: d.newMCPServer(CallerLocalMCP, false),
	}
}

const mcpServerInstructions = `CodeBridge operates on the connected real macOS host.
Prefer the narrowest native tool that satisfies the task.
Batch independent operations within a single call when helpful to reduce tunnel round trips.

Tool routing:

- Project workspace operations (preferred for registered projects):
  Call project_list to discover registered projects and their project_id,
  then pass project_id to file, shell, and session tools (read, search,
  edit, bash, session_list, session_open). Paths may be project-relative
  or absolute within the project.

- Discovery and supported read-only Git:
  Use search with top-level type/pattern/path for a single search,
  directory listing (type='ls'), glob/fuzzy lookup, or read-only Git
  query (type='git'), or pass queries=[...] (up to 20) to run multiple
  independent queries in one call.

- Inspection:
  Use read with path (and optional start_line/end_line/tail_lines) for
  one file, or files=[...] (up to 40) for multiple slices.
  Set mode='outline' or mode='skeleton' when file structure helps before
  reading full slices.

- Changes:
  Use edit with path + hunks/create for one file, or files=[...] (up to
  30) for multi-file edits, creations, dry_run, diff, or bounded inline
  verify.

- Verification and shell commands:
  Use bash with command for a single shell command, or commands=[...]
  (up to 12) for independent short or noisy build, lint, and test
  checks with compact summaries.
  Reserve bash for necessary commands not covered by read, search, or edit.
  Single long-running bash commands auto-background after 30s (or
  immediately with async=true) as bg_N; use shell_wait to await
  completion, inspect progress, or cancel.

Do not use shell commands or scripts to duplicate
supported native reads, searches, read-only Git,
or edits.

The observed tunnel response limit is about 60 seconds.
Aim for total call time below 45 seconds,
including all command waves.
bash(commands=...) and edit(verify=...) do not bypass
this deadline; for single slow commands, let bash
auto-background (or pass async=true) and collect
results with shell_wait (bounded to <=25s per wait).

Never skip, weaken, or falsely pass required
validation gates.

Native file grants and Shell Access are separate.
Respect authorization denials and scope boundaries.
Never bypass a denial using another tool.

Inspect actual state before retrying an operation
with an uncertain outcome.

Local coding-agent delegation is disabled:
do not invoke agent_* tools or autonomously delegate
your own coding work to local coding agents via bash.
Exception: when the user explicitly requests building,
testing, qualifying, or running an agent/runtime binary,
launcher, or container (such as omp/opencode/codex in
Docker or a test harness) as the subject under test,
executing that user-requested command via bash/shell_wait
is allowed.

Host messaging and MCP Events:
- To send a notification, progress update, or task completion
  result from ChatGPT, Dot, or a subagent back to CodeBridge on
  the Mac, call message_post with summary, optional task_id,
  channel, sender, status, payload, and a stable idempotency_key.
- When a delivered host.message event has truncated=true (or to
  inspect recent host messages), call message_get(message_id).`

func (d *Daemon) newMCPServer(class CallerClass, widgetSpike bool) *mcp.Server {
	var opts *mcp.ServerOptions
	if !d.cfg.NativeFilesOnly {
		opts = &mcp.ServerOptions{
			Instructions: mcpServerInstructions,
		}
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "CodeBridge", Version: d.cfg.Version}, opts)
	s.AddReceivingMiddleware(d.mcpToolAuditMiddleware(class))
	if d.cfg.NativeFilesOnly {
		d.registerHealth(s, class)
		d.registerNativeFileTools(s, class)
		return s
	}
	d.registerPing(s, class)
	d.registerHealth(s, class)
	if widgetSpike && d.cfg.WidgetSpike {
		// The opt-in widget/approval spike is remote_ai only: a local_mcp
		// connection can never see or drive approval surfaces.
		registerWidgetSpike(s)
	}
	// Phase 1 LOCAL Computer tools: registered only when the durable broker
	// store is wired; both caller classes see them, gated per call by the
	// policy gate and the engine connection.
	d.registerComputerTools(s, class)
	// Background browser tools (Phase 1.5 execution-model foundation): same
	// registration discipline; gated per call by the browser policy gate.
	d.registerBrowserTools(s, class)
	if d.cfg.EnableAgentTools {
		d.registerAgentTools(s, class)
	}
	d.registerProjectManagementTools(s, class)
	// Project file/patch/checkpoint implementations remain available to
	// internal Runtime code, while unified native file (read/search/edit) and
	// shell (bash/shell_wait) tools own public IO.
	d.registerNativeFileTools(s, class)
	d.registerNativeShellTool(s, class)
	d.registerDotTools(s, class)
	// UI-only approval tools (approval_decide, approvals_pending): remote_ai
	// only, because they are driven by the approval widget on the remote path.
	// A local_mcp connection never sees or drives the approval surface.
	if class == CallerRemoteAI {
		d.registerApprovalTools(s)
	}
	return s
}

// serverForRequest selects the caller class's cached MCP server. It never
// constructs a server, so per-request identity is stable for the daemon's life.
func (d *Daemon) serverForRequest(r *http.Request) *mcp.Server {
	if s, ok := d.servers[callerClassFrom(r)]; ok {
		return s
	}
	return d.servers[CallerLocalMCP]
}

func (d *Daemon) registerPing(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "ping",
		Description: "Prove the CodeBridge daemon is alive on the native host. Runs the daemon's own fixed, " +
			"harmless command (no caller input, no shell) and returns its argv, exit code and captured output. " +
			"Use it to confirm the daemon process, not the client, executed the command. Phase 0 exposes no " +
			"Computer Use or arbitrary shell tool.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, pingOutput, error) {
		res := d.PingNativeHost(ctx)
		out := pingOutput{
			Status:        "ok",
			Tool:          "ping",
			DaemonVersion: d.cfg.Version,
			Protocol:      fmt.Sprintf("hostipc/%d.%d", 1, d.cfg.ProtocolMinor),
			UptimeMS:      time.Since(d.started).Milliseconds(),
			CallerClass:   string(class),
			CheckedAt:     time.Now().UTC().Format(time.RFC3339Nano),
			NativeHost:    res,
		}
		if !res.Started || res.ExitCode != 0 || res.TimedOut {
			out.Status = "degraded"
		}
		return nil, out, nil
	})
}

func (d *Daemon) registerHealth(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "health",
		Description: "Report CodeBridge daemon health without executing host commands: version, negotiated " +
			"protocol, uptime, runtime store state, tunnel-client supervision state and the Unix-socket " +
			"listeners (the daemon opens no TCP listener).",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, healthOutput, error) {
		cwd, _ := os.Getwd()
		out := healthOutput{
			Status:        "ok",
			DaemonVersion: d.cfg.Version,
			Protocol:      fmt.Sprintf("hostipc/%d.%d", 1, d.cfg.ProtocolMinor),
			UptimeMS:      time.Since(d.started).Milliseconds(),
			DaemonPID:     os.Getpid(),
			CallerClass:   string(class),
			Store:         healthStore{Wired: d.cfg.Store != nil},
			Computer:      computerHealth{},
			Tunnel:        d.tunnelHealth(),
			Listeners: healthListeners{
				MCPSocket:    d.cfg.MCPSocket,
				HostSocket:   d.cfg.HostSocket,
				MCPTransport: "streamable-http+unix",
			},
			NativeHost: healthNativeHost{
				GOOS:        runtime.GOOS,
				GOARCH:      runtime.GOARCH,
				Cwd:         cwd,
				HomePresent: os.Getenv("HOME") != "",
				PathEntries: len(strings.Split(os.Getenv("PATH"), ":")),
			},
		}
		if d.cfg.NativeFilesOnly {
			out.Protocol = "native-files/1"
			out.Listeners.HostSocket = ""
		} else {
			out.Computer = d.computerHealth()
		}
		if d.cfg.Store != nil {
			out.Store.SchemaVersion = d.cfg.Store.SchemaVersion()
			if stats, err := d.cfg.Store.Stats(); err == nil {
				out.Store.Stats = &stats
			} else {
				out.Store.Error = err.Error()
				out.Status = "degraded"
			}
		}
		if d.tunnelHealth().Configured && d.tunnelHealth().State == TunnelFailed {
			out.Status = "degraded"
		}
		if out.Computer.Error != "" {
			out.Status = "degraded"
		}
		return nil, out, nil
	})
}

// registerWidgetSpike is replaced by the parent-owned approvalspike registration
// when the widget spike is enabled. It is a package-level hook so the daemon
// core never imports the spike package unless the feature is built in.
var registerWidgetSpike = func(s *mcp.Server) {}

// SetWidgetSpikeRegistrar installs the opt-in widget spike registration. The
// parent integration calls it from main before Run.
func SetWidgetSpikeRegistrar(fn func(s *mcp.Server)) {
	if fn == nil {
		registerWidgetSpike = func(s *mcp.Server) {}
		return
	}
	registerWidgetSpike = fn
}

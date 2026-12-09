package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// DefaultMCPStdioMaxFrameBytes bounds a single inbound JSON-RPC line on
	// stdio, matching the daemon ingress's 4 MiB HTTP body limit.
	DefaultMCPStdioMaxFrameBytes = 4 << 20
	// maxMCPStdioMaxFrameBytes is the hard ceiling accepted for MaxFrameBytes.
	maxMCPStdioMaxFrameBytes = mcp.DefaultMaxLineLength
	// DefaultMCPStdioConnectTimeout bounds connecting to and listing tools from
	// the local daemon's MCP Unix socket.
	DefaultMCPStdioConnectTimeout = 10 * time.Second
	// DefaultMCPStdioCallTimeout bounds a single forwarded tools/call request.
	DefaultMCPStdioCallTimeout = 2 * time.Minute
)

// MCPStdioOptions configures the local stdio-to-Unix-socket MCP bridge
// (architecture §6: local_mcp ingress shim).
//
// Security invariants:
//   - Never accepts or sends a bearer token: the connection is always
//     authenticated by kernel peer UID as CallerLocalMCP, never CallerRemoteAI.
//   - Never opens a TCP listener or connects over TCP: always dials the
//     configured Unix-domain socket with Host fixed to localhost.
//   - Disables computer_* capabilities by default unless AllowComputer is
//     explicitly set by the local operator; even when enabled, the daemon's own
//     ComputerPolicy gate and InputArbiter remain in force.
//   - Hides remote-widget-only tools (approval_*, preview_*, events_wait,
//     phase0_*) and strips remote-widget-only _meta fields (including
//     codebridge/approval tokens) before returning any result to stdout.
type MCPStdioOptions struct {
	// SocketPath is the absolute path to the running daemon's MCP Unix socket.
	SocketPath string
	// AllowComputer explicitly exposes computer_* tools on this stdio bridge.
	// False by default (architecture §6 confused-deputy boundary).
	AllowComputer bool
	// MaxFrameBytes caps inbound stdio JSON-RPC line buffering (default 4 MiB).
	MaxFrameBytes int
	// ConnectTimeout bounds initial/reconnect handshakes against SocketPath.
	ConnectTimeout time.Duration
	// CallTimeout bounds each forwarded tools/call invocation.
	CallTimeout time.Duration
	// Version is advertised in the MCP ServerInfo (defaults to daemon.Version).
	Version string
	// Logger receives diagnostics (must never write to stdout). Nil discards.
	Logger *slog.Logger
}

func normalizeMCPStdioOptions(opts MCPStdioOptions) (MCPStdioOptions, error) {
	opts.SocketPath = strings.TrimSpace(opts.SocketPath)
	if opts.SocketPath == "" {
		return opts, errors.New("mcp-stdio: socket path is required")
	}
	if !filepath.IsAbs(opts.SocketPath) {
		return opts, errors.New("mcp-stdio: socket path must be an absolute path")
	}
	if opts.MaxFrameBytes == 0 {
		opts.MaxFrameBytes = DefaultMCPStdioMaxFrameBytes
	}
	if opts.MaxFrameBytes < 0 || opts.MaxFrameBytes > maxMCPStdioMaxFrameBytes {
		return opts, fmt.Errorf("mcp-stdio: max frame bytes must be between 1 and %d", maxMCPStdioMaxFrameBytes)
	}
	if opts.ConnectTimeout == 0 {
		opts.ConnectTimeout = DefaultMCPStdioConnectTimeout
	}
	if opts.ConnectTimeout < 0 {
		return opts, errors.New("mcp-stdio: connect timeout must not be negative")
	}
	if opts.CallTimeout == 0 {
		opts.CallTimeout = DefaultMCPStdioCallTimeout
	}
	if opts.CallTimeout < 0 {
		return opts, errors.New("mcp-stdio: call timeout must not be negative")
	}
	if strings.TrimSpace(opts.Version) == "" {
		opts.Version = Version
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return opts, nil
}

// ServeMCPStdio bridges newline-delimited MCP JSON-RPC on in/out to the
// running daemon's Unix-domain MCP socket as CallerLocalMCP.
func ServeMCPStdio(ctx context.Context, in io.ReadCloser, out io.WriteCloser, opts MCPStdioOptions) error {
	if in == nil {
		return errors.New("mcp-stdio: nil input reader")
	}
	if out == nil {
		return errors.New("mcp-stdio: nil output writer")
	}
	norm, err := normalizeMCPStdioOptions(opts)
	if err != nil {
		return err
	}
	transport := &mcp.IOTransport{
		Reader:        in,
		Writer:        out,
		MaxLineLength: norm.MaxFrameBytes,
	}
	return serveMCPTransportNormalized(ctx, transport, norm)
}

// ServeMCPTransport bridges an arbitrary MCP downstream transport to the
// running daemon's Unix-domain MCP socket as CallerLocalMCP.
func ServeMCPTransport(ctx context.Context, downstream mcp.Transport, opts MCPStdioOptions) error {
	if downstream == nil {
		return errors.New("mcp-stdio: nil downstream transport")
	}
	norm, err := normalizeMCPStdioOptions(opts)
	if err != nil {
		return err
	}
	return serveMCPTransportNormalized(ctx, downstream, norm)
}

func serveMCPTransportNormalized(ctx context.Context, downstream mcp.Transport, opts MCPStdioOptions) error {
	bridge := newMCPStdioBridge(opts)
	defer bridge.close()

	// Fail closed at startup when the daemon socket is unreachable or refuses
	// our peer UID, rather than advertising an empty MCP server.
	initCtx, cancel := context.WithTimeout(ctx, opts.ConnectTimeout)
	err := bridge.syncTools(initCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("mcp-stdio: connect to daemon ingress: %w", err)
	}

	err = bridge.server.Run(ctx, downstream)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

type mcpStdioBridge struct {
	opts       MCPStdioOptions
	httpClient *http.Client
	closeHTTP  func()
	server     *mcp.Server

	mu         sync.Mutex
	upstream   *mcp.ClientSession
	registered map[string]bool
}

func newMCPStdioBridge(opts MCPStdioOptions) *mcpStdioBridge {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", opts.SocketPath)
		},
		DisableCompression:    true,
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: opts.CallTimeout,
	}
	b := &mcpStdioBridge{
		opts:       opts,
		httpClient: &http.Client{Transport: tr},
		closeHTTP:  tr.CloseIdleConnections,
		registered: make(map[string]bool),
	}
	b.server = mcp.NewServer(
		&mcp.Implementation{Name: "CodeBridge", Version: opts.Version},
		&mcp.ServerOptions{
			Logger:   opts.Logger,
			HasTools: true,
		},
	)
	b.server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/list" {
				syncCtx, cancel := context.WithTimeout(ctx, opts.ConnectTimeout)
				err := b.syncTools(syncCtx)
				cancel()
				if err != nil {
					opts.Logger.Warn("mcp-stdio tools/list sync failed", "error", err)
					return nil, &jsonrpc.Error{
						Code:    jsonrpc.CodeInternalError,
						Message: "codebridged mcp ingress unavailable",
					}
				}
			}
			return next(ctx, method, req)
		}
	})
	return b
}

func (b *mcpStdioBridge) close() {
	b.mu.Lock()
	up := b.upstream
	b.upstream = nil
	b.mu.Unlock()
	if up != nil {
		_ = up.Close()
	}
	if b.closeHTTP != nil {
		b.closeHTTP()
	}
}

func (b *mcpStdioBridge) getUpstream(ctx context.Context) (*mcp.ClientSession, error) {
	b.mu.Lock()
	if b.upstream != nil {
		s := b.upstream
		b.mu.Unlock()
		return s, nil
	}
	b.mu.Unlock()

	connectCtx, cancel := context.WithTimeout(ctx, b.opts.ConnectTimeout)
	defer cancel()

	// Never set Authorization: local_mcp relies strictly on same-UID Unix
	// socket credentials and must never impersonate remote_ai.
	client := mcp.NewClient(
		&mcp.Implementation{Name: "codebridged-mcp-stdio", Version: b.opts.Version},
		&mcp.ClientOptions{Logger: b.opts.Logger},
	)
	session, err := client.Connect(connectCtx, &mcp.StreamableClientTransport{
		Endpoint:             "http://localhost/mcp",
		HTTPClient:           b.httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		return nil, err
	}

	b.mu.Lock()
	if b.upstream != nil {
		winner := b.upstream
		b.mu.Unlock()
		_ = session.Close()
		return winner, nil
	}
	b.upstream = session
	b.mu.Unlock()
	return session, nil
}

func (b *mcpStdioBridge) resetUpstream(failed *mcp.ClientSession) {
	if failed == nil {
		return
	}
	b.mu.Lock()
	if b.upstream == failed {
		b.upstream = nil
	}
	b.mu.Unlock()
	_ = failed.Close()
}

func (b *mcpStdioBridge) listUpstreamTools(ctx context.Context) ([]*mcp.Tool, error) {
	session, err := b.getUpstream(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := collectAllUpstreamTools(ctx, session)
	if err == nil || ctx.Err() != nil {
		return tools, err
	}
	// ListTools is read-only: if a cached session broke across a daemon restart,
	// drop it once and reconnect cleanly.
	b.resetUpstream(session)
	session, err = b.getUpstream(ctx)
	if err != nil {
		return nil, err
	}
	return collectAllUpstreamTools(ctx, session)
}

func collectAllUpstreamTools(ctx context.Context, session *mcp.ClientSession) ([]*mcp.Tool, error) {
	var (
		all    []*mcp.Tool
		cursor string
	)
	for range 32 {
		res, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		all = append(all, res.Tools...)
		if res.NextCursor == "" {
			return all, nil
		}
		cursor = res.NextCursor
	}
	return nil, errors.New("upstream tools/list exceeded pagination cap")
}

func (b *mcpStdioBridge) syncTools(ctx context.Context) error {
	tools, err := b.listUpstreamTools(ctx)
	if err != nil {
		return err
	}
	next := make(map[string]bool, len(tools))
	for _, t := range tools {
		if !b.allowTool(t) {
			continue
		}
		clean := sanitizeLocalMCPTool(t)
		b.server.AddTool(clean, b.makeToolHandler(clean.Name))
		next[clean.Name] = true
	}

	b.mu.Lock()
	var stale []string
	for name := range b.registered {
		if !next[name] {
			stale = append(stale, name)
		}
	}
	b.registered = next
	b.mu.Unlock()

	if len(stale) > 0 {
		b.server.RemoveTools(stale...)
	}
	return nil
}

func (b *mcpStdioBridge) allowTool(t *mcp.Tool) bool {
	if t == nil || strings.TrimSpace(t.Name) == "" {
		return false
	}
	if isRemoteUIOnlyTool(t) {
		return false
	}
	if !b.opts.AllowComputer && isComputerTool(t.Name) {
		return false
	}
	return true
}

func (b *mcpStdioBridge) makeToolHandler(toolName string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if isRemoteUIOnlyTool(&mcp.Tool{Name: toolName}) {
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{
					Text: "preview error unsupported: remote_widget_only (live preview widgets are not available over local mcp-stdio; use computer_observe)",
				}},
				IsError: true,
			}, nil
		}
		if !b.opts.AllowComputer && isComputerTool(toolName) {
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{
					Text: "computer error permission_denied: local_mcp_computer_disabled (start codebridged mcp-stdio with -allow-computer to enable computer tools)",
				}},
				IsError: true,
			}, nil
		}

		args, err := decodeForwardedArguments(req.Params.Arguments)
		if err != nil {
			var invalid mcp.CallToolResult
			invalid.SetError(err)
			return &invalid, nil
		}

		callCtx, cancel := context.WithTimeout(ctx, b.opts.CallTimeout)
		defer cancel()

		session, err := b.getUpstream(callCtx)
		if err != nil {
			b.opts.Logger.Warn("mcp-stdio upstream connect failed", "tool", toolName, "error", err)
			return nil, &jsonrpc.Error{
				Code:    jsonrpc.CodeInternalError,
				Message: "codebridged mcp ingress unavailable",
			}
		}

		// Never auto-retry tools/call on failure: mutating capabilities (browser_act,
		// computer_action, browser_navigate) must not be replayed automatically.
		res, err := session.CallTool(callCtx, &mcp.CallToolParams{
			Name:      toolName,
			Arguments: args,
		})
		if err != nil {
			if callCtx.Err() == nil {
				b.resetUpstream(session)
			}
			b.opts.Logger.Warn("mcp-stdio upstream call failed", "tool", toolName, "error", err)
			var wireErr *jsonrpc.Error
			if errors.As(err, &wireErr) {
				return nil, &jsonrpc.Error{
					Code:    wireErr.Code,
					Message: sanitizeBridgeErrorMessage(wireErr.Message, b.opts.SocketPath),
				}
			}
			if callCtx.Err() != nil {
				return nil, callCtx.Err()
			}
			return nil, &jsonrpc.Error{
				Code:    jsonrpc.CodeInternalError,
				Message: fmt.Sprintf("upstream tool %q call failed", toolName),
			}
		}
		return sanitizeLocalMCPResult(res), nil
	}
}

func decodeForwardedArguments(raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return nil, errors.New("invalid arguments: must be a JSON object")
	}
	return json.RawMessage(trimmed), nil
}

func sanitizeBridgeErrorMessage(msg, socketPath string) string {
	if socketPath != "" {
		msg = strings.ReplaceAll(msg, socketPath, "<mcp-socket>")
	}
	return msg
}

func isComputerTool(name string) bool {
	return name == "computer" ||
		strings.HasPrefix(name, "computer_") ||
		strings.HasPrefix(name, "computer.")
}

func isRemoteUIOnlyTool(t *mcp.Tool) bool {
	name := strings.TrimSpace(t.Name)
	switch name {
	case "approval_decide", "approvals_pending", "events_wait",
		"preview_view", "preview_handoff", "preview_signal", "preview_status", "preview_stop":
		return true
	}
	if strings.HasPrefix(name, "phase0_") ||
		strings.HasPrefix(name, "preview_") ||
		strings.HasPrefix(name, "preview.") {
		return true
	}
	if ui, ok := t.Meta["ui"].(map[string]any); ok {
		if vis, ok := ui["visibility"].([]any); ok && len(vis) > 0 {
			appOnly := true
			for _, item := range vis {
				if s, _ := item.(string); s != "app" {
					appOnly = false
					break
				}
			}
			if appOnly {
				return true
			}
		}
	}
	return false
}

func sanitizeLocalMCPTool(t *mcp.Tool) *mcp.Tool {
	cp := *t
	if cp.InputSchema == nil {
		cp.InputSchema = map[string]any{"type": "object"}
	}
	if len(t.Meta) > 0 {
		meta := maps.Clone(t.Meta)
		delete(meta, "ui")
		delete(meta, "openai/widgetAccessible")
		delete(meta, "openai/outputTemplate")
		if len(meta) == 0 {
			cp.Meta = nil
		} else {
			cp.Meta = meta
		}
	}
	return &cp
}

// sanitizeLocalMCPResult removes remote-widget-only metadata — specifically the
// in-memory approval token under Meta["codebridge/approval"] — so secret
// approval tokens never cross stdout to a local MCP client.
func sanitizeLocalMCPResult(res *mcp.CallToolResult) *mcp.CallToolResult {
	if res == nil {
		return &mcp.CallToolResult{Content: []mcp.Content{}}
	}
	cp := *res
	if len(res.Meta) > 0 {
		meta := maps.Clone(res.Meta)
		delete(meta, "codebridge/approval")
		delete(meta, "codebridge/preview")
		delete(meta, "approval_token")
		delete(meta, "openai/outputTemplate")
		if len(meta) == 0 {
			cp.Meta = nil
		} else {
			cp.Meta = meta
		}
	}
	return &cp
}

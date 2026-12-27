package mcphub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultLocalConnectTimeout  = 10 * time.Second
	defaultLocalCallTimeout     = 2 * time.Minute
	defaultLocalCatalogCacheTTL = 10 * time.Second
)

// LocalProviderConfig configures the in-process Embedded Hub provider that
// dials the local codebridged MCP Unix socket.
type LocalProviderConfig struct {
	SocketPath       string
	EmbeddedHubToken string // per-launch daemon token for remote_ai channel (hub:embedded:<id>)
	HostID           string
	HostName         string
	CustomHostName   string
	HostNote         string
	AccountID        string
	DaemonVersion    string
	SchemaProfile    compat.SchemaProfile
	ConnectTimeout   time.Duration
	CallTimeout      time.Duration
	CatalogCacheTTL  time.Duration // 0 uses defaultLocalCatalogCacheTTL; <0 disables caching
	Logger           *slog.Logger
}

type cachedToolCatalog struct {
	tools     []*mcp.Tool
	fetchedAt time.Time
}

// LocalProvider implements ToolProvider by forwarding to a local codebridged
// Unix socket, strictly preserving caller-channel separation:
//   - ScopeChannelLocalMCP -> dials mcp.sock without Authorization (CallerLocalMCP)
//   - ScopeChannelRemoteAI -> dials mcp.sock with EmbeddedHubToken (CallerRemoteAI, hub:embedded:<id>)
type LocalProvider struct {
	cfg        LocalProviderConfig
	httpClient *http.Client
	closeHTTP  func()
	startedAt  time.Time

	mu            sync.Mutex
	customName    string
	note          string
	localSession  *mcp.ClientSession
	remoteSession *mcp.ClientSession
	localCatalog  cachedToolCatalog
	remoteCatalog cachedToolCatalog
}

// NewLocalProvider validates cfg and returns a LocalProvider.
func NewLocalProvider(cfg LocalProviderConfig) (*LocalProvider, error) {
	cfg.SocketPath = strings.TrimSpace(cfg.SocketPath)
	if cfg.SocketPath == "" {
		return nil, errors.New("local provider: socket path is required")
	}
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = defaultLocalConnectTimeout
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = defaultLocalCallTimeout
	}
	if cfg.CatalogCacheTTL == 0 {
		cfg.CatalogCacheTTL = defaultLocalCatalogCacheTTL
	}
	profile, err := compat.ParseSchemaProfile(string(cfg.SchemaProfile))
	if err != nil {
		return nil, err
	}
	cfg.SchemaProfile = profile
	if strings.TrimSpace(cfg.AccountID) == "" {
		cfg.AccountID = authstore.DefaultAccount
	}
	if strings.TrimSpace(cfg.HostName) == "" {
		if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
			cfg.HostName = strings.TrimSpace(hn)
		} else {
			cfg.HostName = "local-host"
		}
	}
	if strings.TrimSpace(cfg.HostID) == "" {
		cfg.HostID = NormalizeHostID(cfg.HostName)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", cfg.SocketPath)
		},
		DisableCompression:    true,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: cfg.CallTimeout,
	}
	return &LocalProvider{
		cfg:        cfg,
		httpClient: &http.Client{Transport: tr},
		closeHTTP:  tr.CloseIdleConnections,
		startedAt:  time.Now().UTC(),
		customName: clampMetaRunes(strings.TrimSpace(cfg.CustomHostName), 80),
		note:       clampMetaRunes(strings.TrimSpace(cfg.HostNote), 200),
	}, nil
}

func clampMetaRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// HostID returns the local host's identifier.
func (p *LocalProvider) HostID() string { return p.cfg.HostID }

// HostName returns the local host's effective display name (custom override when set).
func (p *LocalProvider) HostName() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.customName != "" {
		return p.customName
	}
	return p.cfg.HostName
}

// UpdateMeta updates the local host's operator-assigned display name and remark live.
func (p *LocalProvider) UpdateMeta(customName, note string) {
	p.mu.Lock()
	p.customName = clampMetaRunes(strings.TrimSpace(customName), 80)
	p.note = clampMetaRunes(strings.TrimSpace(note), 200)
	p.mu.Unlock()
}

// HostSnapshot returns a non-blocking HostInfo view using cached tool metadata.
func (p *LocalProvider) HostSnapshot() HostInfo {
	p.mu.Lock()
	name := p.cfg.HostName
	if p.customName != "" {
		name = p.customName
	}
	note := p.note
	tools := p.remoteCatalog.tools
	if len(tools) == 0 {
		tools = p.localCatalog.tools
	}
	p.mu.Unlock()
	now := time.Now().UTC()
	started := p.startedAt
	return HostInfo{
		HostID:        p.cfg.HostID,
		Name:          name,
		ReportedName:  p.cfg.HostName,
		Note:          note,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		DaemonVersion: p.cfg.DaemonVersion,
		AccountID:     p.cfg.AccountID,
		Online:        true,
		IsLocal:       true,
		IsDefault:     true,
		ConnectedAt:   &started,
		LastSeen:      &now,
		ToolCount:     len(tools),
		Capabilities:  SummarizeCapabilities(tools),
	}
}

// AccountID returns the tenant account owning the local host.
func (p *LocalProvider) AccountID() string { return p.cfg.AccountID }

// IsMultiHost reports false for a standalone local-only provider.
func (p *LocalProvider) IsMultiHost() bool { return false }

// ListHosts returns the single local host if visible to id.
func (p *LocalProvider) ListHosts(ctx context.Context, id AuthIdentity) ([]HostInfo, error) {
	if id.AccountID != p.cfg.AccountID || !id.AllowsHost(p.cfg.HostID) {
		return nil, nil
	}
	tools, _ := p.ListTools(ctx, id, p.cfg.HostID)
	p.mu.Lock()
	name := p.cfg.HostName
	if p.customName != "" {
		name = p.customName
	}
	note := p.note
	p.mu.Unlock()
	now := time.Now().UTC()
	started := p.startedAt
	return []HostInfo{{
		HostID:        p.cfg.HostID,
		Name:          name,
		ReportedName:  p.cfg.HostName,
		Note:          note,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		DaemonVersion: p.cfg.DaemonVersion,
		AccountID:     p.cfg.AccountID,
		Online:        true,
		IsLocal:       true,
		IsDefault:     true,
		ConnectedAt:   &started,
		LastSeen:      &now,
		ToolCount:     len(tools),
		Capabilities:  SummarizeCapabilities(tools),
	}}, nil
}

// ListTools lists sanitized universal tools from the local daemon over the
// caller's appropriate channel (local_mcp or remote_ai).
func (p *LocalProvider) ListTools(ctx context.Context, id AuthIdentity, fixedHostID string) ([]*mcp.Tool, error) {
	if err := p.checkAccess(id, fixedHostID); err != nil {
		return nil, err
	}
	rawTools, err := p.listUpstream(ctx, id.ScopeChannel)
	if err != nil {
		return nil, fmt.Errorf("local daemon unavailable: %s", sanitizeSocketErr(err, p.cfg.SocketPath))
	}
	out := make([]*mcp.Tool, 0, len(rawTools))
	for _, t := range rawTools {
		if !compat.IsUniversalAllowedTool(t, id.AllowComputer) {
			continue
		}
		out = append(out, compat.SanitizeTool(t, p.cfg.SchemaProfile))
	}
	return out, nil
}

// CallTool invokes toolName on the local daemon over the caller's appropriate
// channel and sanitizes the result for universal MCP clients.
func (p *LocalProvider) CallTool(ctx context.Context, id AuthIdentity, fixedHostID, toolName string, args map[string]any) (*mcp.CallToolResult, error) {
	if err := p.checkAccess(id, fixedHostID); err != nil {
		return nil, err
	}
	if !compat.IsUniversalAllowedTool(&mcp.Tool{Name: toolName}, id.AllowComputer) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{
				Text: fmt.Sprintf("tool %q is not permitted on this universal MCP channel", toolName),
			}},
			IsError: true,
		}, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, p.cfg.CallTimeout)
	defer cancel()

	sess, err := p.getSession(callCtx, id.ScopeChannel)
	if err != nil {
		return nil, fmt.Errorf("local daemon unavailable: %s", sanitizeSocketErr(err, p.cfg.SocketPath))
	}
	// Never auto-retry tools/call: mutating actions must not be replayed.
	res, err := sess.CallTool(callCtx, &mcp.CallToolParams{
		Name:      toolName,
		Arguments: args,
	})
	if err != nil {
		if callCtx.Err() == nil {
			p.resetSession(id.ScopeChannel, sess)
		}
		return nil, fmt.Errorf("tool %q failed: %s", toolName, sanitizeSocketErr(err, p.cfg.SocketPath))
	}
	return compat.SanitizeResult(res), nil
}

// OnCatalogChanged is a no-op for a single static local daemon.
func (p *LocalProvider) OnCatalogChanged(func()) func() {
	return func() {}
}

// Close shuts down cached upstream sessions and idle transport connections.
func (p *LocalProvider) Close() error {
	p.mu.Lock()
	ls := p.localSession
	rs := p.remoteSession
	p.localSession = nil
	p.remoteSession = nil
	p.localCatalog = cachedToolCatalog{}
	p.remoteCatalog = cachedToolCatalog{}
	p.mu.Unlock()
	if ls != nil {
		_ = ls.Close()
	}
	if rs != nil {
		_ = rs.Close()
	}
	if p.closeHTTP != nil {
		p.closeHTTP()
	}
	return nil
}

func (p *LocalProvider) checkAccess(id AuthIdentity, fixedHostID string) error {
	if id.AccountID != p.cfg.AccountID {
		return ErrHostForbidden
	}
	if fixedHostID != "" && !strings.EqualFold(strings.TrimSpace(fixedHostID), p.cfg.HostID) {
		return ErrHostNotFound
	}
	if !id.AllowsHost(p.cfg.HostID) {
		return ErrHostForbidden
	}
	return nil
}

func (p *LocalProvider) listUpstream(ctx context.Context, ch ScopeChannel) ([]*mcp.Tool, error) {
	if ttl := p.cfg.CatalogCacheTTL; ttl > 0 {
		p.mu.Lock()
		var cached cachedToolCatalog
		if ch == ScopeChannelLocalMCP {
			cached = p.localCatalog
		} else {
			cached = p.remoteCatalog
		}
		p.mu.Unlock()
		if !cached.fetchedAt.IsZero() && len(cached.tools) > 0 && time.Since(cached.fetchedAt) < ttl {
			return cached.tools, nil
		}
	}

	sess, err := p.getSession(ctx, ch)
	if err != nil {
		return nil, err
	}
	tools, err := collectAllTools(ctx, sess)
	if err != nil && ctx.Err() == nil {
		// Read-only ListTools reconnects once across daemon restarts.
		p.resetSession(ch, sess)
		sess, err = p.getSession(ctx, ch)
		if err != nil {
			return nil, err
		}
		tools, err = collectAllTools(ctx, sess)
	}
	if err != nil {
		return nil, err
	}
	if p.cfg.CatalogCacheTTL > 0 && len(tools) > 0 {
		entry := cachedToolCatalog{
			tools:     tools,
			fetchedAt: time.Now(),
		}
		p.mu.Lock()
		if ch == ScopeChannelLocalMCP {
			p.localCatalog = entry
		} else {
			p.remoteCatalog = entry
		}
		p.mu.Unlock()
	}
	return tools, nil
}

func (p *LocalProvider) getSession(ctx context.Context, ch ScopeChannel) (*mcp.ClientSession, error) {
	p.mu.Lock()
	var existing *mcp.ClientSession
	if ch == ScopeChannelLocalMCP {
		existing = p.localSession
	} else {
		existing = p.remoteSession
	}
	p.mu.Unlock()
	if existing != nil {
		return existing, nil
	}

	httpClient := &http.Client{
		Transport: localIngressTransport{
			base: p.httpClient.Transport,
		},
	}
	if ch != ScopeChannelLocalMCP {
		tok := strings.TrimSpace(p.cfg.EmbeddedHubToken)
		if tok == "" {
			return nil, errors.New("embedded hub remote ingress token not configured")
		}
		httpClient = &http.Client{
			Transport: localIngressTransport{
				base:  p.httpClient.Transport,
				token: tok,
			},
		}
	}

	connectCtx, cancel := context.WithTimeout(ctx, p.cfg.ConnectTimeout)
	defer cancel()
	client := mcp.NewClient(
		&mcp.Implementation{Name: "codebridge-embedded-hub", Version: p.cfg.DaemonVersion},
		&mcp.ClientOptions{Logger: p.cfg.Logger},
	)
	sess, err := client.Connect(connectCtx, &mcp.StreamableClientTransport{
		Endpoint:             "http://localhost/mcp",
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	if ch == ScopeChannelLocalMCP {
		if p.localSession != nil {
			winner := p.localSession
			p.mu.Unlock()
			_ = sess.Close()
			return winner, nil
		}
		p.localSession = sess
	} else {
		if p.remoteSession != nil {
			winner := p.remoteSession
			p.mu.Unlock()
			_ = sess.Close()
			return winner, nil
		}
		p.remoteSession = sess
	}
	p.mu.Unlock()
	return sess, nil
}

func (p *LocalProvider) resetSession(ch ScopeChannel, failed *mcp.ClientSession) {
	if failed == nil {
		return
	}
	p.mu.Lock()
	if ch == ScopeChannelLocalMCP {
		if p.localSession == failed {
			p.localSession = nil
		}
		p.localCatalog = cachedToolCatalog{}
	} else {
		if p.remoteSession == failed {
			p.remoteSession = nil
		}
		p.remoteCatalog = cachedToolCatalog{}
	}
	p.mu.Unlock()
	_ = failed.Close()
}

type localIngressTransport struct {
	base  http.RoundTripper
	token string
}

func (t localIngressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cp := req.Clone(req.Context())
	if t.token != "" {
		cp.Header.Set("Authorization", "Bearer "+t.token)
	}
	if clientName := CallerClientNameFromContext(req.Context()); clientName != "" {
		cp.Header.Set(HeaderClientName, clientName)
	}
	return t.base.RoundTrip(cp)
}

func collectAllTools(ctx context.Context, session *mcp.ClientSession) ([]*mcp.Tool, error) {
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

func sanitizeSocketErr(err error, socketPath string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if socketPath != "" {
		msg = strings.ReplaceAll(msg, socketPath, "<mcp-socket>")
	}
	return msg
}

// NormalizeHostID produces a safe, stable, lowercase URL-friendly host ID.
func NormalizeHostID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == '.' || r == ' ':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
		if b.Len() >= 48 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "host-local"
	}
	return out
}

package mcphub

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/authserver"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// DefaultSessionTimeout is the idle timeout for stateful Streamable HTTP sessions
	// and cached stateless client entries. Two hours prevents unnecessary mid-conversation
	// 404 reconnect cycles for long cloud agent sessions while staying strictly bounded.
	DefaultSessionTimeout = 2 * time.Hour
	// DefaultMaxSessions caps concurrent stateful MCP sessions (Streamable HTTP + SSE).
	DefaultMaxSessions = 256
	// DefaultMaxRequestBodyBytes caps inbound HTTP MCP JSON-RPC request bodies (4 MiB).
	DefaultMaxRequestBodyBytes int64 = 4 << 20
)

// ServerConfig wires the unified MCP Hub HTTP server (shared by Embedded and Split modes).
type ServerConfig struct {
	Version             string
	HubID               string
	PublicURL           string
	DynamicPublicURL    func() string
	AllowedHosts        []string
	AllowedOrigins      []string
	Authenticator       *Authenticator
	EmbeddedAS          *authserver.Server
	Provider            ToolProvider
	Stateless           bool
	SessionTimeout      time.Duration
	MaxSessions         int
	MaxRequestBodyBytes int64
	EventsMiddleware    func(http.Handler) http.Handler
	ExtraRoutes         func(mux *http.ServeMux)
	Logger              *slog.Logger
}

// Server serves Streamable HTTP (/mcp), Legacy SSE (/sse + /messages),
// host-scoped routes (/hosts/{host_id}/mcp and /hosts/{host_id}/sse), OAuth
// discovery/AS endpoints, and /healthz on a single HTTP handler.
type Server struct {
	cfg         ServerConfig
	handler     http.Handler
	streamable  *mcp.StreamableHTTPHandler
	sse         *mcp.SSEHandler
	protoServer *mcp.Server
	unsub       func()

	mu               sync.Mutex
	streamSessions   map[string]*trackedSession
	statelessServers map[statelessClientKey]*trackedSession
	sseSessionOwners map[string]sessionOwner
	liveServers      map[*sessionMCPServer]struct{}
	activeSSECount   int
}

type statelessClientKey struct {
	AccountID     string
	ScopeChannel  ScopeChannel
	FixedHostID   string
	AuthKind      string
	TokenID       string
	OAuthClientID string
	Subject       string
	UserAgent     string
}

type sessionOwner struct {
	AccountID    string
	ScopeChannel ScopeChannel
	FixedHostID  string
}

type trackedSession struct {
	owner      sessionOwner
	lastActive time.Time
	srv        *sessionMCPServer
}

// ConnectedClientInfo is a secret-free snapshot of one live MCP client app
// connected to the Hub over Streamable HTTP or Legacy SSE. Multiple sessions
// opened by the same app/transport/identity are aggregated into one entry with
// SessionCount > 1.
type ConnectedClientInfo struct {
	SessionID     string       `json:"session_id"`
	SessionCount  int          `json:"session_count,omitempty"`
	ClientName    string       `json:"client_name"`
	ClientVersion string       `json:"client_version,omitempty"`
	Transport     string       `json:"transport"`
	ScopeChannel  ScopeChannel `json:"scope_channel"`
	AuthKind      string       `json:"auth_kind"`
	TokenID       string       `json:"token_id,omitempty"`
	TokenLabel    string       `json:"token_label,omitempty"`
	OAuthClientID string       `json:"oauth_client_id,omitempty"`
	Subject       string       `json:"subject,omitempty"`
	FixedHostID   string       `json:"fixed_host_id,omitempty"`
	ConnectedAt   time.Time    `json:"connected_at"`
	LastActiveAt  time.Time    `json:"last_active_at"`
	RequestCount  int64        `json:"request_count"`
}

type requestTarget struct {
	Identity    AuthIdentity
	FixedHostID string
	Transport   string
	UserAgent   string
	SessionID   string
	Slot        **sessionMCPServer
	CaptureSrv  func(*sessionMCPServer)
}

type requestTargetCtxKey struct{}

// NewServer validates cfg and constructs the unified MCP Hub HTTP Server.
func NewServer(cfg ServerConfig) (*Server, error) {
	if cfg.Authenticator == nil {
		return nil, errors.New("mcphub server: authenticator is required (unauthenticated HTTP is forbidden)")
	}
	if cfg.Provider == nil {
		return nil, errors.New("mcphub server: tool provider is required")
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "dev"
	}
	if cfg.SessionTimeout <= 0 {
		cfg.SessionTimeout = DefaultSessionTimeout
	}
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = DefaultMaxSessions
	}
	if cfg.MaxRequestBodyBytes <= 0 {
		cfg.MaxRequestBodyBytes = DefaultMaxRequestBodyBytes
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	s := &Server{
		cfg:              cfg,
		streamSessions:   make(map[string]*trackedSession),
		statelessServers: make(map[statelessClientKey]*trackedSession),
		sseSessionOwners: make(map[string]sessionOwner),
		liveServers:      make(map[*sessionMCPServer]struct{}),
		protoServer:      mcp.NewServer(&mcp.Implementation{Name: "CodeBridge", Version: cfg.Version}, nil),
	}

	s.streamable = mcp.NewStreamableHTTPHandler(s.serverForRequest, &mcp.StreamableHTTPOptions{
		Stateless:                  cfg.Stateless,
		SessionTimeout:             cfg.SessionTimeout,
		Logger:                     cfg.Logger,
		JSONResponse:               true,
		DisableLocalhostProtection: true, // enforced uniformly by HostAndOriginGuard (supports reverse proxy)
		MaxRequestBodyBytes:        cfg.MaxRequestBodyBytes,
	})
	s.sse = mcp.NewSSEHandler(s.serverForRequest, &mcp.SSEOptions{
		DisableLocalhostProtection: true, // enforced uniformly by HostAndOriginGuard
		MaxRequestBodyBytes:        cfg.MaxRequestBodyBytes,
	})

	s.unsub = cfg.Provider.OnCatalogChanged(s.notifyCatalogChanged)
	s.handler = s.buildHandler()
	return s, nil
}

// Handler returns the root http.Handler for this hub server.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// Close releases internal subscriptions.
func (s *Server) Close() error {
	if s.unsub != nil {
		s.unsub()
		s.unsub = nil
	}
	return nil
}

// ActiveSessions returns the current number of tracked stateful sessions.
func (s *Server) ActiveSessions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredLocked(time.Now())
	return len(s.streamSessions) + len(s.statelessServers) + s.activeSSECount
}

// ConnectedClients returns secret-free snapshots of currently connected stateful
// MCP clients (Streamable HTTP and Legacy SSE), deduplicated per logical app
// and ordered by most recently active. Session IDs are hashed fingerprints so
// live Mcp-Session-Id tokens are never leaked.
func (s *Server) ConnectedClients() []ConnectedClientInfo {
	s.mu.Lock()
	s.pruneExpiredLocked(time.Now())
	servers := make([]*sessionMCPServer, 0, len(s.liveServers))
	for srv := range s.liveServers {
		servers = append(servers, srv)
	}
	s.mu.Unlock()

	type appKey struct {
		clientName    string
		transport     string
		authKind      string
		tokenID       string
		oauthClientID string
		subject       string
		scopeChannel  ScopeChannel
		fixedHostID   string
	}
	grouped := make(map[appKey]ConnectedClientInfo, len(servers))
	for _, srv := range servers {
		snap := srv.snapshot()
		key := appKey{
			clientName:    strings.ToLower(strings.TrimSpace(snap.ClientName)),
			transport:     snap.Transport,
			authKind:      snap.AuthKind,
			tokenID:       snap.TokenID,
			oauthClientID: snap.OAuthClientID,
			subject:       snap.Subject,
			scopeChannel:  snap.ScopeChannel,
			fixedHostID:   snap.FixedHostID,
		}
		if existing, ok := grouped[key]; ok {
			existing.SessionCount += max(1, snap.SessionCount)
			existing.RequestCount += snap.RequestCount
			if snap.ConnectedAt.Before(existing.ConnectedAt) {
				existing.ConnectedAt = snap.ConnectedAt
			}
			if snap.LastActiveAt.After(existing.LastActiveAt) {
				existing.LastActiveAt = snap.LastActiveAt
				existing.SessionID = snap.SessionID
				if snap.ClientVersion != "" {
					existing.ClientVersion = snap.ClientVersion
				}
			} else if existing.ClientVersion == "" && snap.ClientVersion != "" {
				existing.ClientVersion = snap.ClientVersion
			}
			if existing.TokenLabel == "" && snap.TokenLabel != "" {
				existing.TokenLabel = snap.TokenLabel
			}
			grouped[key] = existing
		} else {
			if snap.SessionCount <= 0 {
				snap.SessionCount = 1
			}
			grouped[key] = snap
		}
	}

	out := make([]ConnectedClientInfo, 0, len(grouped))
	for _, item := range grouped {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastActiveAt.Equal(out[j].LastActiveAt) {
			return out[i].LastActiveAt.After(out[j].LastActiveAt)
		}
		if !out[i].ConnectedAt.Equal(out[j].ConnectedAt) {
			return out[i].ConnectedAt.After(out[j].ConnectedAt)
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out
}

func sessionFingerprint(rawID string) string {
	sum := sha256.Sum256([]byte(rawID))
	return "sess_" + hex.EncodeToString(sum[:6])
}

func sanitizeUserAgentName(ua string) string {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return ""
	}
	// Take first product token (e.g. "GeminiCLI/0.5" or "Muse/1.2").
	if idx := strings.IndexAny(ua, " \t\r\n"); idx > 0 {
		ua = ua[:idx]
	}
	if len(ua) > 64 {
		ua = ua[:64]
	}
	return ua
}

func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Health check (unauthenticated, metadata-only, zero secrets).
	mux.HandleFunc("/healthz", s.handleHealthz)

	// RFC 9728 OAuth Protected Resource Metadata.
	prm := s.cfg.Authenticator.ProtectedResourceMetadataHandler()
	mux.HandleFunc("/.well-known/oauth-protected-resource", prm)
	mux.HandleFunc("/.well-known/oauth-protected-resource/", prm)

	// Embedded OAuth 2.1 Authorization Server endpoints (when enabled).
	if s.cfg.EmbeddedAS != nil {
		asMeta := s.cfg.EmbeddedAS.Metadata()
		mux.HandleFunc("/.well-known/oauth-authorization-server", asMeta)
		mux.HandleFunc("/.well-known/oauth-authorization-server/", asMeta)
		mux.HandleFunc("/.well-known/openid-configuration", asMeta)
		mux.HandleFunc("/authorize", s.cfg.EmbeddedAS.Authorize())
		mux.HandleFunc("/token", s.cfg.EmbeddedAS.Token())
		mux.HandleFunc("/register", s.cfg.EmbeddedAS.Register())
		mux.HandleFunc("/jwks.json", s.cfg.EmbeddedAS.JWKS())
	}

	// Host & Origin guard wraps all MCP endpoints against DNS Rebinding & CSRF.
	allowedHosts := append([]string(nil), s.cfg.AllowedHosts...)
	if s.cfg.PublicURL != "" {
		allowedHosts = append(allowedHosts, s.cfg.PublicURL)
	}
	var dynamicHosts func() []string
	if s.cfg.DynamicPublicURL != nil || s.cfg.EmbeddedAS != nil {
		dynFn := s.cfg.DynamicPublicURL
		embeddedAS := s.cfg.EmbeddedAS
		dynamicHosts = func() []string {
			var out []string
			if dynFn != nil {
				if u := strings.TrimSpace(dynFn()); u != "" {
					out = append(out, u)
				}
			}
			if embeddedAS != nil {
				if iss := strings.TrimSpace(embeddedAS.Issuer()); iss != "" {
					out = append(out, iss)
				}
			}
			return out
		}
	}
	guard := HostAndOriginGuardWithDynamic(allowedHosts, s.cfg.AllowedOrigins, dynamicHosts)

	rootMCP := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleStreamable(w, r, "", "/")
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		rootMCP.ServeHTTP(w, r)
	})
	mux.Handle("/mcp", guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleStreamable(w, r, "", "/mcp")
	})))
	mux.Handle("/sse", guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleSSE(w, r, "", "/sse")
	})))
	mux.Handle("/messages", guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleSSE(w, r, "", "/sse")
	})))
	mux.Handle("/hosts/", guard(http.HandlerFunc(s.handleHostScoped)))

	if s.cfg.ExtraRoutes != nil {
		s.cfg.ExtraRoutes(mux)
	}
	return gzipMiddleware(mux)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":          "ok",
		"version":         s.cfg.Version,
		"hub_id":          s.cfg.HubID,
		"multi_host":      s.cfg.Provider.IsMultiHost(),
		"stateless":       s.cfg.Stateless,
		"active_sessions": s.ActiveSessions(),
	})
}

func (s *Server) handleHostScoped(w http.ResponseWriter, r *http.Request) {
	// Expected paths:
	//   /hosts/{host_id}/mcp
	//   /hosts/{host_id}/sse
	//   /hosts/{host_id}/messages
	trimmed := strings.TrimPrefix(r.URL.Path, "/hosts/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		http.NotFound(w, r)
		return
	}
	hostID := strings.TrimSpace(parts[0])
	switch parts[1] {
	case "mcp":
		s.handleStreamable(w, r, hostID, "/hosts/"+hostID+"/mcp")
	case "sse", "messages":
		s.handleSSE(w, r, hostID, "/hosts/"+hostID+"/sse")
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleStreamable(w http.ResponseWriter, r *http.Request, fixedHostID, resourcePath string) {
	id, ok := s.cfg.Authenticator.AuthenticateRequest(w, r, resourcePath)
	if !ok {
		hasAuth := strings.TrimSpace(r.Header.Get("Authorization")) != "" || strings.TrimSpace(r.Header.Get("X-API-Key")) != ""
		hasSessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id")) != ""
		// Cloud MCP clients (e.g. Gemini Web) routinely send unauthenticated
		// DELETE /mcp teardown probes with only Mcp-Session-Id; still reject
		// fail-closed with 401, but log at Debug to avoid noisy warnings.
		logFn := s.cfg.Logger.Warn
		if r.Method == http.MethodDelete && !hasAuth && hasSessionID {
			logFn = s.cfg.Logger.Debug
		}
		logFn("mcphub auth rejected",
			"transport", "streamable_http",
			"method", r.Method,
			"path", r.URL.Path,
			"has_auth", hasAuth,
			"has_session_id", hasSessionID,
			"user_agent", sanitizeUserAgentName(r.UserAgent()),
		)
		return
	}
	if fixedHostID != "" && !id.AllowsHost(fixedHostID) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}

	owner := sessionOwner{
		AccountID:    id.AccountID,
		ScopeChannel: id.ScopeChannel,
		FixedHostID:  fixedHostID,
	}

	var createdSrv *sessionMCPServer
	reqSessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))

	if !s.cfg.Stateless {
		now := time.Now()
		s.mu.Lock()
		s.pruneExpiredLocked(now)
		if reqSessionID != "" {
			if existing, exists := s.streamSessions[reqSessionID]; exists {
				if existing.owner != owner {
					s.mu.Unlock()
					http.Error(w, "forbidden session", http.StatusForbidden)
					return
				}
				existing.lastActive = now
			}
		} else if r.Method == http.MethodPost {
			if len(s.streamSessions)+s.activeSSECount >= s.cfg.MaxSessions {
				s.mu.Unlock()
				w.Header().Set("Retry-After", "5")
				http.Error(w, "maximum concurrent MCP sessions reached", http.StatusServiceUnavailable)
				return
			}
		}
		s.mu.Unlock()
	}

	ctx := WithAuthIdentity(r.Context(), id)
	ctx = context.WithValue(ctx, requestTargetCtxKey{}, requestTarget{
		Identity:    id,
		FixedHostID: fixedHostID,
		Transport:   "streamable_http",
		UserAgent:   r.UserAgent(),
		SessionID:   reqSessionID,
		Slot:        &createdSrv,
		CaptureSrv: func(ms *sessionMCPServer) {
			createdSrv = ms
		},
	})
	r = r.WithContext(ctx)

	streamHandler := http.Handler(s.streamable)
	if s.cfg.EventsMiddleware != nil {
		streamHandler = s.cfg.EventsMiddleware(streamHandler)
	}

	if s.cfg.Stateless {
		streamHandler.ServeHTTP(w, r)
		return
	}

	if r.Method == http.MethodDelete && reqSessionID != "" {
		streamHandler.ServeHTTP(w, r)
		s.mu.Lock()
		if old, exists := s.streamSessions[reqSessionID]; exists {
			delete(s.streamSessions, reqSessionID)
			if old.srv != nil {
				delete(s.liveServers, old.srv)
			}
		}
		s.mu.Unlock()
		return
	}

	cw := &headerCaptureWriter{ResponseWriter: w}
	streamHandler.ServeHTTP(cw, r)
	if cw.statusCode >= 400 {
		s.cfg.Logger.Warn("mcphub http error",
			"transport", "streamable_http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", cw.statusCode,
			"auth_kind", id.Kind,
			"oauth_client_id", id.ClientID,
			"oauth_client_name", id.ClientName,
			"token_label", id.TokenLabel,
			"has_session_id", reqSessionID != "",
			"user_agent", sanitizeUserAgentName(r.UserAgent()),
		)
	}

	if reqSessionID == "" {
		if newID := strings.TrimSpace(cw.Header().Get("Mcp-Session-Id")); newID != "" {
			if createdSrv != nil {
				createdSrv.setSessionFingerprint(sessionFingerprint(newID))
			}
			s.mu.Lock()
			s.streamSessions[newID] = &trackedSession{
				owner:      owner,
				lastActive: time.Now(),
				srv:        createdSrv,
			}
			if createdSrv != nil {
				s.liveServers[createdSrv] = struct{}{}
			}
			s.mu.Unlock()
		}
	}
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request, fixedHostID, resourcePath string) {
	id, ok := s.cfg.Authenticator.AuthenticateRequest(w, r, resourcePath)
	if !ok {
		s.cfg.Logger.Warn("mcphub auth rejected",
			"transport", "sse",
			"method", r.Method,
			"path", r.URL.Path,
			"has_auth", strings.TrimSpace(r.Header.Get("Authorization")) != "" || strings.TrimSpace(r.Header.Get("X-API-Key")) != "",
			"has_session_id", strings.TrimSpace(r.URL.Query().Get("sessionid")) != "",
			"user_agent", sanitizeUserAgentName(r.UserAgent()),
		)
		return
	}
	if fixedHostID != "" && !id.AllowsHost(fixedHostID) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}
	owner := sessionOwner{
		AccountID:    id.AccountID,
		ScopeChannel: id.ScopeChannel,
		FixedHostID:  fixedHostID,
	}

	if r.Method == http.MethodPost {
		sid := strings.TrimSpace(r.URL.Query().Get("sessionid"))
		if sid != "" {
			s.mu.Lock()
			if expected, exists := s.sseSessionOwners[sid]; exists && expected != owner {
				s.mu.Unlock()
				http.Error(w, "forbidden session", http.StatusForbidden)
				return
			}
			s.mu.Unlock()
		}
		ctx := WithAuthIdentity(r.Context(), id)
		ctx = context.WithValue(ctx, requestTargetCtxKey{}, requestTarget{
			Identity:    id,
			FixedHostID: fixedHostID,
		})
		s.sse.ServeHTTP(w, r.WithContext(ctx))
		return
	}

	if r.Method == http.MethodGet {
		s.mu.Lock()
		s.pruneExpiredLocked(time.Now())
		if len(s.streamSessions)+s.activeSSECount >= s.cfg.MaxSessions {
			s.mu.Unlock()
			w.Header().Set("Retry-After", "5")
			http.Error(w, "maximum concurrent MCP sessions reached", http.StatusServiceUnavailable)
			return
		}
		s.activeSSECount++
		s.mu.Unlock()

		var (
			createdSrv *sessionMCPServer
			capturedID string
			idMu       sync.Mutex
		)
		defer func() {
			idMu.Lock()
			sid := capturedID
			idMu.Unlock()
			s.mu.Lock()
			s.activeSSECount--
			if sid != "" {
				delete(s.sseSessionOwners, sid)
			}
			if createdSrv != nil {
				delete(s.liveServers, createdSrv)
			}
			s.mu.Unlock()
		}()

		ctx := WithAuthIdentity(r.Context(), id)
		ctx = context.WithValue(ctx, requestTargetCtxKey{}, requestTarget{
			Identity:    id,
			FixedHostID: fixedHostID,
			Transport:   "sse",
			UserAgent:   r.UserAgent(),
			CaptureSrv: func(ms *sessionMCPServer) {
				createdSrv = ms
				s.mu.Lock()
				s.liveServers[ms] = struct{}{}
				s.mu.Unlock()
			},
		})

		sw := &sseEndpointCaptureWriter{
			ResponseWriter: w,
			onSessionID: func(sid string) {
				idMu.Lock()
				capturedID = sid
				srv := createdSrv
				idMu.Unlock()
				if srv != nil {
					srv.setSessionFingerprint(sessionFingerprint(sid))
				}
				s.mu.Lock()
				s.sseSessionOwners[sid] = owner
				s.mu.Unlock()
			},
		}
		s.sse.ServeHTTP(sw, r.WithContext(ctx))
		return
	}

	w.Header().Set("Allow", "GET, POST")
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

// EvictOAuthClient immediately removes all tracked stateful, stateless, and
// live MCP sessions authenticated by the given revoked OAuth client_id so it
// never lingers in ActiveSessions() or ConnectedClients().
func (s *Server) EvictOAuthClient(clientID string) int {
	clientID = strings.TrimSpace(clientID)
	if s == nil || clientID == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	evicted := 0
	for id, ts := range s.streamSessions {
		if ts != nil && ts.srv != nil && ts.srv.id.Kind == "oauth" && strings.TrimSpace(ts.srv.id.ClientID) == clientID {
			delete(s.streamSessions, id)
			delete(s.liveServers, ts.srv)
			evicted++
		}
	}
	for key, ts := range s.statelessServers {
		if key.AuthKind == "oauth" && strings.TrimSpace(key.OAuthClientID) == clientID {
			delete(s.statelessServers, key)
			if ts != nil && ts.srv != nil {
				delete(s.liveServers, ts.srv)
			}
			evicted++
		}
	}
	for srv := range s.liveServers {
		if srv != nil && srv.id.Kind == "oauth" && strings.TrimSpace(srv.id.ClientID) == clientID {
			delete(s.liveServers, srv)
			evicted++
		}
	}
	return evicted
}

// EvictToken immediately removes all tracked sessions authenticated by a
// revoked Bearer tokenID.
func (s *Server) EvictToken(tokenID string) int {
	tokenID = strings.TrimSpace(tokenID)
	if s == nil || tokenID == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	evicted := 0
	for id, ts := range s.streamSessions {
		if ts != nil && ts.srv != nil && ts.srv.id.Kind == "bearer" && strings.TrimSpace(ts.srv.id.TokenID) == tokenID {
			delete(s.streamSessions, id)
			delete(s.liveServers, ts.srv)
			evicted++
		}
	}
	for key, ts := range s.statelessServers {
		if key.AuthKind == "bearer" && strings.TrimSpace(key.TokenID) == tokenID {
			delete(s.statelessServers, key)
			if ts != nil && ts.srv != nil {
				delete(s.liveServers, ts.srv)
			}
			evicted++
		}
	}
	for srv := range s.liveServers {
		if srv != nil && srv.id.Kind == "bearer" && strings.TrimSpace(srv.id.TokenID) == tokenID {
			delete(s.liveServers, srv)
			evicted++
		}
	}
	return evicted
}

func (s *Server) isRevokedOAuthSession(kind, clientID string) bool {
	if s.cfg.EmbeddedAS == nil || kind != "oauth" {
		return false
	}
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return false
	}
	return !s.cfg.EmbeddedAS.IsClientActive(clientID)
}

func (s *Server) pruneExpiredLocked(now time.Time) {
	cutoff := now.Add(-s.cfg.SessionTimeout)
	for id, ts := range s.streamSessions {
		revoked := ts != nil && ts.srv != nil && s.isRevokedOAuthSession(ts.srv.id.Kind, ts.srv.id.ClientID)
		if ts.lastActive.Before(cutoff) || revoked {
			delete(s.streamSessions, id)
			if ts.srv != nil {
				delete(s.liveServers, ts.srv)
			}
		}
	}
	for key, ts := range s.statelessServers {
		revoked := s.isRevokedOAuthSession(key.AuthKind, key.OAuthClientID)
		if ts.lastActive.Before(cutoff) || revoked {
			delete(s.statelessServers, key)
			if ts.srv != nil {
				delete(s.liveServers, ts.srv)
			}
		}
	}
	if s.cfg.EmbeddedAS != nil {
		for srv := range s.liveServers {
			if srv != nil && s.isRevokedOAuthSession(srv.id.Kind, srv.id.ClientID) {
				delete(s.liveServers, srv)
			}
		}
	}
}

func (s *Server) notifyCatalogChanged() {
	s.mu.Lock()
	targets := make([]*sessionMCPServer, 0, len(s.liveServers))
	for srv := range s.liveServers {
		targets = append(targets, srv)
	}
	s.mu.Unlock()

	for _, srv := range targets {
		srv.invalidateToolSync()
		go func(ms *sessionMCPServer) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = ms.syncTools(ctx)
		}(srv)
	}
}

func (s *Server) serverForRequest(r *http.Request) *mcp.Server {
	target, ok := r.Context().Value(requestTargetCtxKey{}).(requestTarget)
	if !ok || target.Identity.AccountID == "" {
		return nil
	}
	if target.Slot != nil && *target.Slot != nil {
		return (*target.Slot).server
	}
	if s.cfg.Stateless && target.Transport == "streamable_http" {
		key := statelessClientKey{
			AccountID:     target.Identity.AccountID,
			ScopeChannel:  target.Identity.ScopeChannel,
			FixedHostID:   target.FixedHostID,
			AuthKind:      target.Identity.Kind,
			TokenID:       target.Identity.TokenID,
			OAuthClientID: target.Identity.ClientID,
			Subject:       target.Identity.Subject,
			UserAgent:     sanitizeUserAgentName(target.UserAgent),
		}
		now := time.Now()
		s.mu.Lock()
		s.pruneExpiredLocked(now)
		if existing, exists := s.statelessServers[key]; exists && existing.srv != nil {
			existing.lastActive = now
			s.mu.Unlock()
			return existing.srv.server
		}
		s.mu.Unlock()

		ms := newSessionMCPServer(
			s.cfg.Provider,
			s.cfg.Authenticator,
			s.cfg.Version,
			target.Identity,
			target.FixedHostID,
			target.Transport,
			target.UserAgent,
			s.cfg.Logger,
		)
		initCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		_ = ms.syncTools(initCtx)
		cancel()

		s.mu.Lock()
		if existing, exists := s.statelessServers[key]; exists && existing.srv != nil {
			existing.lastActive = time.Now()
			s.mu.Unlock()
			return existing.srv.server
		}
		if len(s.statelessServers) >= s.cfg.MaxSessions {
			var oldestKey statelessClientKey
			var oldestAt time.Time
			for k, v := range s.statelessServers {
				if oldestAt.IsZero() || v.lastActive.Before(oldestAt) {
					oldestKey = k
					oldestAt = v.lastActive
				}
			}
			if old, exists := s.statelessServers[oldestKey]; exists {
				delete(s.statelessServers, oldestKey)
				if old.srv != nil {
					delete(s.liveServers, old.srv)
				}
			}
		}
		s.statelessServers[key] = &trackedSession{
			owner: sessionOwner{
				AccountID:    target.Identity.AccountID,
				ScopeChannel: target.Identity.ScopeChannel,
				FixedHostID:  target.FixedHostID,
			},
			lastActive: time.Now(),
			srv:        ms,
		}
		s.liveServers[ms] = struct{}{}
		s.mu.Unlock()
		return ms.server
	}
	if !s.cfg.Stateless && target.Transport == "streamable_http" && target.SessionID != "" {
		s.mu.Lock()
		existing, exists := s.streamSessions[target.SessionID]
		s.mu.Unlock()
		if exists && existing.srv != nil {
			return existing.srv.server
		}
		// Unknown or expired stateful session ID: return lightweight server
		// with default protocolVersions so StreamableHTTPHandler emits 404
		// without paying a throwaway syncTools round-trip.
		return s.protoServer
	}
	ms := newSessionMCPServer(
		s.cfg.Provider,
		s.cfg.Authenticator,
		s.cfg.Version,
		target.Identity,
		target.FixedHostID,
		target.Transport,
		target.UserAgent,
		s.cfg.Logger,
	)
	// Initial tool sync so initialize + tools/call even without prior tools/list works.
	initCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	_ = ms.syncTools(initCtx)
	cancel()
	if target.Slot != nil {
		*target.Slot = ms
	}
	if target.CaptureSrv != nil {
		target.CaptureSrv(ms)
	}
	return ms.server
}

// sessionMCPServer wraps one per-session *mcp.Server bound to an authenticated
// caller identity and optional fixed host scope.
type sessionMCPServer struct {
	provider    ToolProvider
	auth        *Authenticator
	id          AuthIdentity
	fixedHostID string
	transport   string
	userAgent   string
	connectedAt time.Time
	logger      *slog.Logger
	server      *mcp.Server

	mu            sync.Mutex
	registered    map[string]string // toolName -> schema digest
	lastSyncedAt  time.Time
	sessionFP     string
	clientName    string
	clientVersion string
	lastActiveAt  time.Time
	requestCount  int64
}

func newSessionMCPServer(provider ToolProvider, auth *Authenticator, version string, id AuthIdentity, fixedHostID, transport, userAgent string, logger *slog.Logger) *sessionMCPServer {
	now := time.Now().UTC()
	if transport == "" {
		transport = "streamable_http"
	}
	ms := &sessionMCPServer{
		provider:     provider,
		auth:         auth,
		id:           id,
		fixedHostID:  fixedHostID,
		transport:    transport,
		userAgent:    sanitizeUserAgentName(userAgent),
		connectedAt:  now,
		lastActiveAt: now,
		registered:   make(map[string]string),
		logger:       logger,
	}
	ms.sessionFP = sessionFingerprint(id.AccountID + "|" + id.Subject + "|" + now.Format(time.RFC3339Nano))
	multiHost := provider.IsMultiHost() && fixedHostID == ""
	ms.server = mcp.NewServer(
		&mcp.Implementation{Name: "CodeBridge", Version: version},
		&mcp.ServerOptions{
			Logger:       logger,
			Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{ListChanged: true}},
			Instructions: compat.UniversalInstructions(multiHost),
		},
	)
	ms.server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			ms.recordActivity(method, req)
			if method == "tools/list" && ms.needsToolSync(5*time.Second) {
				if err := ms.syncTools(ctx); err != nil {
					ms.logger.Warn("mcphub tools/list sync failed",
						"account_id", ms.id.AccountID,
						"fixed_host_id", ms.fixedHostID,
						"error", err.Error(),
					)
					return nil, &jsonrpc.Error{
						Code:    jsonrpc.CodeInternalError,
						Message: "failed to list tools from upstream host",
					}
				}
			}
			return next(ctx, method, req)
		}
	})
	return ms
}

func (ms *sessionMCPServer) setSessionFingerprint(fp string) {
	if fp == "" {
		return
	}
	ms.mu.Lock()
	ms.sessionFP = fp
	ms.mu.Unlock()
}

func (ms *sessionMCPServer) recordActivity(method string, req mcp.Request) {
	var info *mcp.Implementation
	if req != nil {
		if ip, ok := req.GetParams().(*mcp.InitializeParams); ok && ip != nil && ip.ClientInfo != nil {
			info = ip.ClientInfo
		} else if ss, ok := req.GetSession().(*mcp.ServerSession); ok && ss != nil {
			if ip := ss.InitializeParams(); ip != nil && ip.ClientInfo != nil {
				info = ip.ClientInfo
			}
		}
	}
	now := time.Now().UTC()
	ms.mu.Lock()
	ms.lastActiveAt = now
	if !strings.HasPrefix(method, "notifications/") {
		ms.requestCount++
	}
	if info != nil {
		if name := strings.TrimSpace(info.Name); name != "" {
			if len(name) > 128 {
				name = name[:128]
			}
			ms.clientName = name
		}
		if ver := strings.TrimSpace(info.Version); ver != "" {
			if len(ver) > 64 {
				ver = ver[:64]
			}
			ms.clientVersion = ver
		}
	}
	var (
		resolvedName string
		resolvedVer  string
		mcpName      string
	)
	if method == "initialize" {
		resolvedName, resolvedVer = ms.resolvedClientIdentityLocked()
		mcpName = ms.clientName
	}
	ms.mu.Unlock()
	if method == "initialize" {
		ms.logger.Info("mcphub session initialized",
			"client_name", resolvedName,
			"client_version", resolvedVer,
			"mcp_client_name", mcpName,
			"oauth_client_name", ms.id.ClientName,
			"oauth_client_id", ms.id.ClientID,
			"auth_kind", ms.id.Kind,
			"token_label", ms.id.TokenLabel,
			"user_agent", ms.userAgent,
			"transport", ms.transport,
			"scope_channel", string(ms.id.ScopeChannel),
		)
	}
}

func isGenericMCPClientName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "", "mcp", "mcp-client", "mcp client", "client", "python-sdk", "fastmcp",
		"mcp-python", "mcp-sdk", "mcp-typescript-sdk", "typescript-sdk", "ts-sdk",
		"mcp-go", "go-sdk", "java-sdk", "modelcontextprotocol", "streamable-http",
		"python-httpx", "python-urllib", "http-client", "curl", "node", "undici",
		"dcr client", "oauth client", "default", "agent", "browser", "unknown":
		return true
	default:
		return false
	}
}

func isGenericTokenLabel(label string) bool {
	lower := strings.ToLower(strings.TrimSpace(label))
	switch lower {
	case "", "embedded-local", "macos desktop (remote ai)", "remote ai", "remote_ai", "local_mcp", "default":
		return true
	default:
		return false
	}
}

func isGenericUserAgent(ua string) bool {
	lower := strings.ToLower(strings.TrimSpace(ua))
	if lower == "" {
		return true
	}
	for _, prefix := range []string{
		"go-http-client", "python-httpx", "python-urllib", "python-requests",
		"aiohttp", "curl", "wget", "undici", "node", "okhttp",
		"apache-httpclient", "axios", "mozilla", "safari", "chrome",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func (ms *sessionMCPServer) resolvedClientIdentityLocked() (name string, version string) {
	mcpName := SanitizeClientName(ms.clientName)
	mcpVer := SanitizeClientName(ms.clientVersion)
	oauthName := SanitizeClientName(ms.id.ClientName)
	if ms.auth != nil && ms.id.ClientID != "" {
		if liveName := SanitizeClientName(ms.auth.ClientDisplayName(ms.id.ClientID)); liveName != "" {
			oauthName = liveName
		}
	}
	tokenLabel := SanitizeClientName(ms.id.TokenLabel)
	ua := SanitizeClientName(ms.userAgent)

	if oauthName != "" && !isGenericMCPClientName(oauthName) {
		switch {
		case mcpName == "" || isGenericMCPClientName(mcpName):
			return oauthName, mcpVer
		case strings.Contains(strings.ToLower(mcpName), strings.ToLower(oauthName)):
			return mcpName, mcpVer
		case strings.Contains(strings.ToLower(oauthName), strings.ToLower(mcpName)):
			return oauthName, mcpVer
		default:
			return SanitizeClientName(oauthName + " (" + mcpName + ")"), mcpVer
		}
	}

	if mcpName != "" && !isGenericMCPClientName(mcpName) {
		return mcpName, mcpVer
	}
	if tokenLabel != "" && !isGenericTokenLabel(tokenLabel) {
		return tokenLabel, mcpVer
	}
	if ua != "" && !isGenericUserAgent(ua) {
		return ua, mcpVer
	}
	if tokenLabel != "" {
		return tokenLabel, mcpVer
	}
	if mcpName != "" {
		return mcpName, mcpVer
	}
	if ua != "" {
		return ua, ""
	}
	return "MCP Client", ""
}

func (ms *sessionMCPServer) resolvedAuditClientName() string {
	ms.mu.Lock()
	name, ver := ms.resolvedClientIdentityLocked()
	ms.mu.Unlock()
	if name == "" || name == "MCP Client" {
		return name
	}
	if ver != "" && !strings.Contains(name, ver) {
		return SanitizeClientName(name + " " + ver)
	}
	return name
}

func (ms *sessionMCPServer) snapshot() ConnectedClientInfo {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	name, ver := ms.resolvedClientIdentityLocked()
	return ConnectedClientInfo{
		SessionID:     ms.sessionFP,
		SessionCount:  1,
		ClientName:    name,
		ClientVersion: ver,
		Transport:     ms.transport,
		ScopeChannel:  ms.id.ScopeChannel,
		AuthKind:      ms.id.Kind,
		TokenID:       ms.id.TokenID,
		TokenLabel:    ms.id.TokenLabel,
		OAuthClientID: ms.id.ClientID,
		Subject:       ms.id.Subject,
		FixedHostID:   ms.fixedHostID,
		ConnectedAt:   ms.connectedAt,
		LastActiveAt:  ms.lastActiveAt,
		RequestCount:  ms.requestCount,
	}
}

func (ms *sessionMCPServer) syncTools(ctx context.Context) error {
	tools, err := ms.provider.ListTools(ctx, ms.id, ms.fixedHostID)
	if err != nil {
		return err
	}

	nextDigests := make(map[string]string, len(tools))
	toAdd := make([]*mcp.Tool, 0, len(tools))

	ms.mu.Lock()
	for _, t := range tools {
		if t == nil || strings.TrimSpace(t.Name) == "" {
			continue
		}
		dig := toolDigest(t)
		nextDigests[t.Name] = dig
		if prev, ok := ms.registered[t.Name]; !ok || prev != dig {
			toAdd = append(toAdd, t)
		}
	}
	var stale []string
	for name := range ms.registered {
		if _, ok := nextDigests[name]; !ok {
			stale = append(stale, name)
		}
	}
	ms.registered = nextDigests
	ms.lastSyncedAt = time.Now()
	ms.mu.Unlock()

	for _, t := range toAdd {
		ms.server.AddTool(t, ms.makeToolHandler(t.Name))
	}
	if len(stale) > 0 {
		ms.server.RemoveTools(stale...)
	}
	return nil
}

func (ms *sessionMCPServer) invalidateToolSync() {
	ms.mu.Lock()
	ms.lastSyncedAt = time.Time{}
	ms.mu.Unlock()
}

func (ms *sessionMCPServer) needsToolSync(maxAge time.Duration) bool {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.lastSyncedAt.IsZero() || len(ms.registered) == 0 {
		return true
	}
	return time.Since(ms.lastSyncedAt) >= maxAge
}

func (ms *sessionMCPServer) makeToolHandler(toolName string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		started := time.Now()
		args, err := decodeToolArgs(req.Params.Arguments)
		if err != nil {
			var invalid mcp.CallToolResult
			invalid.SetError(err)
			return &invalid, nil
		}
		callerName := ms.resolvedAuditClientName()
		if callerName != "" {
			ctx = WithCallerClientName(ctx, callerName)
		}
		res, err := ms.provider.CallTool(ctx, ms.id, ms.fixedHostID, toolName, args)
		durMS := time.Since(started).Milliseconds()
		if err != nil {
			// Metadata-only audit log (never log arguments, source, or secrets).
			ms.logger.Warn("mcphub tool call failed",
				"tool", toolName,
				"client_name", callerName,
				"auth_kind", ms.id.Kind,
				"oauth_client_id", ms.id.ClientID,
				"account_id", ms.id.AccountID,
				"scope_channel", string(ms.id.ScopeChannel),
				"fixed_host_id", ms.fixedHostID,
				"duration_ms", durMS,
				"error", err.Error(),
			)
			var out mcp.CallToolResult
			out.SetError(err)
			return &out, nil
		}
		clean := compat.SanitizeResult(res)
		ms.logger.Info("mcphub tool call",
			"tool", toolName,
			"client_name", callerName,
			"auth_kind", ms.id.Kind,
			"oauth_client_id", ms.id.ClientID,
			"account_id", ms.id.AccountID,
			"scope_channel", string(ms.id.ScopeChannel),
			"fixed_host_id", ms.fixedHostID,
			"duration_ms", durMS,
			"is_error", clean.IsError,
		)
		return clean, nil
	}
}

func decodeToolArgs(raw json.RawMessage) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]any{}, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return nil, errors.New("invalid tool arguments: must be a JSON object")
	}
	return obj, nil
}

func toolDigest(t *mcp.Tool) string {
	b, _ := json.Marshal(t)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

type headerCaptureWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *headerCaptureWriter) WriteHeader(code int) {
	if w.statusCode == 0 {
		w.statusCode = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *headerCaptureWriter) Write(p []byte) (int, error) {
	if w.statusCode == 0 {
		w.statusCode = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *headerCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *headerCaptureWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type sseEndpointCaptureWriter struct {
	http.ResponseWriter
	onSessionID func(string)
	captured    bool
	buf         bytes.Buffer
}

func (w *sseEndpointCaptureWriter) Write(p []byte) (int, error) {
	if !w.captured {
		w.buf.Write(p)
		if idx := bytes.Index(w.buf.Bytes(), []byte("sessionid=")); idx >= 0 {
			rest := string(w.buf.Bytes()[idx+len("sessionid="):])
			if end := strings.IndexAny(rest, "\r\n& "); end >= 0 {
				rest = rest[:end]
			}
			rest = strings.TrimSpace(rest)
			if rest != "" {
				w.captured = true
				w.buf.Reset()
				if w.onSessionID != nil {
					w.onSessionID(rest)
				}
			}
		} else if w.buf.Len() > 4096 {
			w.captured = true
			w.buf.Reset()
		}
	}
	return w.ResponseWriter.Write(p)
}

func (w *sseEndpointCaptureWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *sseEndpointCaptureWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

func (w *sseEndpointCaptureWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

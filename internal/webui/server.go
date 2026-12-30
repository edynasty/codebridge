// Package webui hosts the shared embedded CodeBridge Web Management Console
// used by both the Windows desktop shell (loopback token mode) and headless
// Linux codebridged daemons (session cookie + bcrypt + CSRF mode).
//
// It imports only the Go standard library, golang.org/x/crypto/bcrypt, and
// internal/hostipc so callers such as internal/daemon can embed it without
// import cycles.
package webui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/updater"
)

//go:embed ui/*
var uiAssets embed.FS

// DaemonState describes the local codebridged process managed by a host shell.
type DaemonState struct {
	Running    bool   `json:"running"`
	Managed    bool   `json:"managed"`
	PID        int    `json:"pid,omitempty"`
	BinaryPath string `json:"binary_path,omitempty"`
	LastError  string `json:"last_error,omitempty"`
}

// HostActions abstracts OS-specific desktop operations so webui stays testable
// on any platform and cleanly disables unavailable actions on headless hosts.
type HostActions interface {
	DaemonState() DaemonState
	StartDaemon(ctx context.Context) error
	StopDaemon(ctx context.Context) error
	RestartDaemon(ctx context.Context) error
	AutostartEnabled() (bool, error)
	SetAutostart(enabled bool) error
	OpenFolder(path string) error
}

// IPCClient is the minimal Host IPC request interface used by webui.
type IPCClient interface {
	Call(ctx context.Context, method string, params any, out any) error
	Close() error
}

// Capabilities advertises which host-specific actions the Web UI should expose.
type Capabilities struct {
	DaemonControl bool `json:"daemon_control"`
	Autostart     bool `json:"autostart"`
	OpenFolder    bool `json:"open_folder"`
	SessionAuth   bool `json:"session_auth"`
}

// Options configures the embedded Web Management Console server.
type Options struct {
	Version           string
	DataDir           string
	RunDir            string
	HostSocket        string
	MCPSocket         string
	LogFile           string
	Platform          string
	ListenAddr        string
	AuthMode          AuthMode
	TrustProxyHeaders bool
	Capabilities      *Capabilities
	Actions           HostActions
	// Updater overrides the default GitHub-Release direct updater (used in tests).
	Updater *updater.Manager
	// ReleaseRepoURL overrides the default GitHub release repository URL.
	ReleaseRepoURL string
	// OnRequestRestart is called asynchronously after an in-place self-update
	// succeeds so the host shell or daemon can cleanly exit/restart.
	OnRequestRestart func()
	// DialIPC overrides the default Host IPC Unix-socket dialer (used by
	// in-process daemon hosting and unit tests).
	DialIPC func(ctx context.Context) (IPCClient, error)
}

// Server serves the embedded workspace UI and authenticated JSON API.
type Server struct {
	opt                 Options
	caps                Capabilities
	token               string
	initialPasswordFile string
	sessions            *sessionManager
	limiter             *loginLimiter

	ln   net.Listener
	http *http.Server

	ipcMu  sync.Mutex
	client IPCClient

	updater *updater.Manager

	etagMu     sync.RWMutex
	assetETags map[string]string

	closeOnce sync.Once
}

// New creates and starts the Web Management Console server.
func New(opt Options) (*Server, error) {
	if opt.Version == "" {
		opt.Version = "dev"
	}
	if opt.Platform == "" {
		opt.Platform = "windows"
	}
	if strings.TrimSpace(opt.ListenAddr) == "" {
		opt.ListenAddr = "127.0.0.1:0"
	}
	if opt.AuthMode == "" {
		opt.AuthMode = AuthModeDesktopToken
	}
	if opt.AuthMode != AuthModeDesktopToken && opt.AuthMode != AuthModeSession {
		return nil, fmt.Errorf("webui: unsupported auth mode %q", opt.AuthMode)
	}

	var caps Capabilities
	if opt.Capabilities != nil {
		caps = *opt.Capabilities
		caps.SessionAuth = opt.AuthMode == AuthModeSession
	} else if opt.AuthMode == AuthModeSession {
		caps = Capabilities{
			DaemonControl: false,
			Autostart:     false,
			OpenFolder:    false,
			SessionAuth:   true,
		}
	} else {
		caps = Capabilities{
			DaemonControl: true,
			Autostart:     true,
			OpenFolder:    true,
			SessionAuth:   false,
		}
	}

	upd := opt.Updater
	if upd == nil {
		onRestart := opt.OnRequestRestart
		if onRestart == nil {
			onRestart = updater.DefaultSelfRestart
		}
		upd = updater.NewManager(updater.ManagerOptions{
			CurrentVersion:  opt.Version,
			DataDir:         opt.DataDir,
			RepoURL:         opt.ReleaseRepoURL,
			OnBeforeRestart: onRestart,
		})
	}

	s := &Server{
		opt:      opt,
		caps:     caps,
		sessions: newSessionManager(),
		limiter:  newLoginLimiter(),
		updater:  upd,
	}

	if opt.AuthMode == AuthModeDesktopToken {
		tokBytes := make([]byte, 32)
		if _, err := rand.Read(tokBytes); err != nil {
			return nil, fmt.Errorf("webui: generate session token: %w", err)
		}
		s.token = hex.EncodeToString(tokBytes)
	} else {
		_, initPath, generated, err := EnsureAdminCredential(opt.DataDir)
		if err != nil {
			return nil, err
		}
		if generated {
			s.initialPasswordFile = initPath
		}
	}

	ln, err := net.Listen("tcp", opt.ListenAddr)
	if err != nil {
		return nil, fmt.Errorf("webui: listen %s: %w", opt.ListenAddr, err)
	}
	s.ln = ln
	if s.opt.DialIPC == nil {
		s.opt.DialIPC = s.dialHostIPC
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRoot)
	mux.HandleFunc("/assets/", s.handleAssets)

	mux.HandleFunc("/api/auth/me", s.handleAuthMe)
	mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("/api/auth/logout", s.withAuth(s.handleAuthLogout))
	mux.HandleFunc("/api/auth/password", s.withAuth(s.handleAuthPassword))

	mux.HandleFunc("/api/overview", s.withAuth(s.handleOverview))
	mux.HandleFunc("/api/activity", s.withAuth(s.handleActivity))
	mux.HandleFunc("/api/activity/detail", s.withAuth(s.handleActivityDetail))
	mux.HandleFunc("/api/activity/delete", s.withAuth(s.handleActivityDelete))
	mux.HandleFunc("/api/messages", s.withAuth(s.handleMessages))
	mux.HandleFunc("/api/messages/send", s.withAuth(s.handleMessageSend))
	mux.HandleFunc("/api/messages/clear", s.withAuth(s.handleMessageClear))
	mux.HandleFunc("/api/messages/subscription/delete", s.withAuth(s.handleMessageSubDelete))
	mux.HandleFunc("/api/projects", s.withAuth(s.handleProjects))
	mux.HandleFunc("/api/projects/register", s.withAuth(s.handleProjectRegister))
	mux.HandleFunc("/api/projects/rename", s.withAuth(s.handleProjectRename))
	mux.HandleFunc("/api/projects/archive", s.withAuth(s.handleProjectArchive))
	mux.HandleFunc("/api/projects/sessions", s.withAuth(s.handleProjectSessions))
	mux.HandleFunc("/api/projects/sessions/open", s.withAuth(s.handleProjectSessionOpen))
	mux.HandleFunc("/api/projects/sessions/archive", s.withAuth(s.handleProjectSessionArchive))
	mux.HandleFunc("/api/fs/browse", s.withAuth(s.handleFSBrowse))
	mux.HandleFunc("/api/permissions", s.withAuth(s.handlePermissions))
	mux.HandleFunc("/api/permissions/files/grant", s.withAuth(s.handleFilesGrant))
	mux.HandleFunc("/api/permissions/files/revoke", s.withAuth(s.handleFilesRevoke))
	mux.HandleFunc("/api/permissions/shell/grant", s.withAuth(s.handleShellGrant))
	mux.HandleFunc("/api/permissions/shell/revoke", s.withAuth(s.handleShellRevoke))
	mux.HandleFunc("/api/tunnel", s.withAuth(s.handleTunnel))
	mux.HandleFunc("/api/tunnel/configure", s.withAuth(s.handleTunnelConfigure))
	mux.HandleFunc("/api/hub", s.withAuth(s.handleHub))
	mux.HandleFunc("/api/hub/configure", s.withAuth(s.handleHubConfigure))
	mux.HandleFunc("/api/hub/disconnect", s.withAuth(s.handleHubDisconnect))
	mux.HandleFunc("/api/hub/reconnect", s.withAuth(s.handleHubReconnect))
	mux.HandleFunc("/api/hub/embedded/configure", s.withAuth(s.handleHubEmbeddedConfigure))
	mux.HandleFunc("/api/hub/embedded/peer/enroll", s.withAuth(s.handleHubEmbeddedPeerEnroll))
	mux.HandleFunc("/api/hub/embedded/peer/revoke", s.withAuth(s.handleHubEmbeddedPeerRevoke))
	mux.HandleFunc("/api/hub/embedded/host/update", s.withAuth(s.handleHubEmbeddedHostUpdate))
	mux.HandleFunc("/api/hub/oauth/clients/create", s.withAuth(s.handleHubOAuthClientCreate))
	mux.HandleFunc("/api/hub/oauth/clients/update", s.withAuth(s.handleHubOAuthClientUpdate))
	mux.HandleFunc("/api/hub/oauth/clients/delete", s.withAuth(s.handleHubOAuthClientDelete))
	mux.HandleFunc("/api/hub/cloudflare/configure", s.withAuth(s.handleHubCloudflareConfigure))
	mux.HandleFunc("/api/hub/cloudflare/probe", s.withAuth(s.handleHubCloudflareProbe))
	mux.HandleFunc("/api/hub/export", s.withAuth(s.handleHubExport))
	mux.HandleFunc("/api/hub/token/rotate", s.withAuth(s.handleHubTokenRotate))
	mux.HandleFunc("/api/daemon/start", s.withAuth(s.handleDaemonStart))
	mux.HandleFunc("/api/daemon/stop", s.withAuth(s.handleDaemonStop))
	mux.HandleFunc("/api/daemon/restart", s.withAuth(s.handleDaemonRestart))
	mux.HandleFunc("/api/settings/autostart", s.withAuth(s.handleAutostart))
	mux.HandleFunc("/api/settings/open-folder", s.withAuth(s.handleOpenFolder))
	mux.HandleFunc("/api/update/status", s.withAuth(s.handleUpdateStatus))
	mux.HandleFunc("/api/update/check", s.withAuth(s.handleUpdateCheck))
	mux.HandleFunc("/api/update/apply", s.withAuth(s.handleUpdateApply))
	mux.HandleFunc("/api/logs", s.withAuth(s.handleLogs))

	s.http = &http.Server{
		Handler:           gzipMiddleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.http.Serve(ln)
	}()
	return s, nil
}

// URL returns the authenticated entry URL (includes ?t= only in desktop token mode).
func (s *Server) URL() string {
	if s.opt.AuthMode == AuthModeSession {
		return s.BaseURL() + "/"
	}
	return fmt.Sprintf("http://%s/?t=%s", s.ln.Addr().String(), s.token)
}

// BaseURL returns the base URL without any query token.
func (s *Server) BaseURL() string {
	return "http://" + s.ln.Addr().String()
}

// Addr returns the effective listener host:port.
func (s *Server) Addr() string {
	return s.ln.Addr().String()
}

// Token returns the session bearer token used in desktop token mode.
func (s *Server) Token() string {
	return s.token
}

// InitialPasswordFile returns the 0600 file path if a fresh initial password
// was generated during New, or empty otherwise.
func (s *Server) InitialPasswordFile() string {
	return s.initialPasswordFile
}

// Close shuts down the HTTP server and closes any cached Host IPC connection.
func (s *Server) Close() error {
	return s.CloseContext(context.Background())
}

// CloseContext shuts down the HTTP server bounded by parent.
func (s *Server) CloseContext(parent context.Context) error {
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(parent, 2*time.Second)
		defer cancel()
		_ = s.http.Shutdown(ctx)
		_ = s.ln.Close()
		s.resetIPC()
	})
	return nil
}

type hostIPCAdapter struct {
	c *hostipc.Client
}

func (a *hostIPCAdapter) Call(ctx context.Context, method string, params any, out any) error {
	if herr := a.c.Call(ctx, method, params, out); herr != nil {
		return herr
	}
	return nil
}

func (a *hostIPCAdapter) Close() error { return a.c.Close() }

func (s *Server) dialHostIPC(ctx context.Context) (IPCClient, error) {
	c, err := hostipc.Dial(ctx, hostipc.ClientOptions{
		SocketPath: s.opt.HostSocket,
		Role:       hostipc.RoleApp,
		AppVersion: s.opt.Version,
		Capabilities: []hostipc.Capability{
			hostipc.CapHost,
			hostipc.CapRuntime,
			hostipc.CapHub,
			hostipc.CapNativeHostSmoke,
			hostipc.CapNotify,
		},
		Timeout: 8 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &hostIPCAdapter{c: c}, nil
}

func (s *Server) resetIPC() {
	s.ipcMu.Lock()
	if s.client != nil {
		_ = s.client.Close()
		s.client = nil
	}
	s.ipcMu.Unlock()
}

func (s *Server) callIPC(ctx context.Context, method string, params any, out any) error {
	s.ipcMu.Lock()
	defer s.ipcMu.Unlock()

	for attempt := 0; attempt < 2; attempt++ {
		if s.client == nil {
			c, err := s.opt.DialIPC(ctx)
			if err != nil {
				return err
			}
			s.client = c
		}
		err := s.client.Call(ctx, method, params, out)
		if err == nil {
			return nil
		}
		var protoErr *hostipc.Error
		if errors.As(err, &protoErr) && protoErr.Code != hostipc.CodeInternal {
			return err
		}
		_ = s.client.Close()
		s.client = nil
		if attempt == 1 {
			return err
		}
	}
	return errors.New("hostipc unavailable")
}

func (s *Server) runtimeCommand(ctx context.Context, command string, args any, detailOut any) error {
	var rawArgs json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		rawArgs = b
	} else {
		rawArgs = json.RawMessage("{}")
	}
	var resp struct {
		Command string          `json:"command"`
		OK      bool            `json:"ok"`
		Detail  json.RawMessage `json:"detail"`
	}
	err := s.callIPC(ctx, hostipc.MethodRuntimeCommand, map[string]any{
		"command": command,
		"args":    rawArgs,
	}, &resp)
	if err != nil {
		return err
	}
	if detailOut != nil && len(resp.Detail) > 0 {
		return json.Unmarshal(resp.Detail, detailOut)
	}
	return nil
}

func (s *Server) validToken(candidate string) bool {
	if s.token == "" || len(candidate) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(s.token)) == 1
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		applySecurityHeaders(w, "", false)
		w.Header().Set("Cache-Control", "no-store")
		if !checkFetchMetadataAndOrigin(w, r) {
			return
		}
		if s.opt.AuthMode == AuthModeDesktopToken {
			if !s.validToken(r.Header.Get("X-CodeBridge-Token")) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
				return
			}
			next(w, r)
			return
		}
		sid := readSessionCookie(r)
		csrf, ok := s.sessions.get(sid)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !validCSRF(csrf, r.Header.Get("X-CodeBridge-CSRF")) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "invalid CSRF token"})
				return
			}
		}
		next(w, r)
	}
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	applySecurityHeaders(w, "", false)
	w.Header().Set("Cache-Control", "no-store")
	if !checkFetchMetadataAndOrigin(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	resp := map[string]any{
		"authenticated": false,
		"auth_mode":     string(s.opt.AuthMode),
		"platform":      s.opt.Platform,
		"version":       s.opt.Version,
		"capabilities":  s.caps,
	}
	if s.opt.AuthMode == AuthModeDesktopToken {
		if s.validToken(r.Header.Get("X-CodeBridge-Token")) {
			resp["authenticated"] = true
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if csrf, ok := s.sessions.get(readSessionCookie(r)); ok {
		resp["authenticated"] = true
		resp["csrf_token"] = csrf
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	applySecurityHeaders(w, "", false)
	w.Header().Set("Cache-Control", "no-store")
	if !checkFetchMetadataAndOrigin(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.opt.AuthMode != AuthModeSession {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "session login disabled"})
		return
	}
	ip := clientIPFromRequest(r)
	if allowed, retryAfter := s.limiter.allow(ip); !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too many failed attempts; try again later"})
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	if !VerifyAdminPassword(s.opt.DataDir, in.Password) {
		s.limiter.recordFailure(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid password"})
		return
	}
	s.limiter.reset(ip)
	sid, csrf, err := s.sessions.create()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to create session"})
		return
	}
	setSessionCookie(w, r, s.opt.TrustProxyHeaders, sid)
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"auth_mode":     string(s.opt.AuthMode),
		"platform":      s.opt.Platform,
		"version":       s.opt.Version,
		"csrf_token":    csrf,
		"capabilities":  s.caps,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.opt.AuthMode == AuthModeSession {
		s.sessions.delete(readSessionCookie(r))
		clearSessionCookies(w, r, s.opt.TrustProxyHeaders)
		w.Header().Set("Clear-Site-Data", `"cookies", "storage", "cache"`)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.opt.AuthMode != AuthModeSession {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "session auth disabled"})
		return
	}
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid request body"})
		return
	}
	if !VerifyAdminPassword(s.opt.DataDir, in.CurrentPassword) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "current password is incorrect"})
		return
	}
	if err := SetAdminPassword(s.opt.DataDir, in.NewPassword); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.sessions.revokeAllExcept(readSessionCookie(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	var nonceBytes [16]byte
	_, _ = rand.Read(nonceBytes[:])
	nonce := base64.StdEncoding.EncodeToString(nonceBytes[:])
	applySecurityHeaders(w, nonce, true)
	w.Header().Set("Cache-Control", "no-store")
	if !checkFetchMetadataAndOrigin(w, r) {
		return
	}
	if s.opt.AuthMode == AuthModeDesktopToken && !s.validToken(r.URL.Query().Get("t")) {
		http.Error(w, "CodeBridge Desktop: invalid session token", http.StatusForbidden)
		return
	}
	raw, err := uiAssets.ReadFile("ui/index.html")
	if err != nil {
		http.Error(w, "UI asset missing", http.StatusInternalServerError)
		return
	}
	tokenVal := ""
	if s.opt.AuthMode == AuthModeDesktopToken {
		tokenVal = s.token
	}
	page := string(raw)
	page = strings.ReplaceAll(page, "__CODEBRIDGE_NONCE__", html.EscapeString(nonce))
	page = strings.ReplaceAll(page, "__CODEBRIDGE_TOKEN__", html.EscapeString(tokenVal))
	page = strings.ReplaceAll(page, "__CODEBRIDGE_VERSION__", html.EscapeString(s.opt.Version))
	page = strings.ReplaceAll(page, "__CODEBRIDGE_PLATFORM__", html.EscapeString(s.opt.Platform))
	page = strings.ReplaceAll(page, "__CODEBRIDGE_AUTH_MODE__", html.EscapeString(string(s.opt.AuthMode)))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, page)
}

func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
	applySecurityHeaders(w, "", false)
	rel := strings.TrimPrefix(r.URL.Path, "/assets/")
	if rel == "" || strings.Contains(rel, "..") || strings.Contains(rel, "/") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(uiAssets, "ui/"+rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	etag := s.cachedAssetETag(rel, data)
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	switch filepath.Ext(rel) {
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".js":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	}
	_, _ = w.Write(data)
}

func (s *Server) cachedAssetETag(rel string, data []byte) string {
	s.etagMu.RLock()
	if tag, ok := s.assetETags[rel]; ok {
		s.etagMu.RUnlock()
		return tag
	}
	s.etagMu.RUnlock()

	sum := sha256.Sum256(data)
	tag := `"` + hex.EncodeToString(sum[:8]) + `"`
	s.etagMu.Lock()
	if s.assetETags == nil {
		s.assetETags = make(map[string]string)
	}
	s.assetETags[rel] = tag
	s.etagMu.Unlock()
	return tag
}

func etagMatches(header, target string) bool {
	if header == "" || target == "" {
		return false
	}
	stripWeak := func(s string) string {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "W/") {
			s = strings.TrimSpace(s[2:])
		}
		return s
	}
	want := stripWeak(target)
	for _, part := range strings.Split(header, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" || stripWeak(cand) == want {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func stripVolatileETagFields(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if k == "uptime_ms" || k == "server_time" || k == "checked_at" {
				continue
			}
			out[k] = stripVolatileETagFields(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = stripVolatileETagFields(val)
		}
		return out
	default:
		return v
	}
}

func writeJSONConditional(w http.ResponseWriter, r *http.Request, status int, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	hashInput := encoded
	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err == nil {
		if stable, err := json.Marshal(stripVolatileETagFields(normalized)); err == nil {
			hashInput = stable
		}
	}
	sum := sha256.Sum256(hashInput)
	etag := `W/"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(encoded)
}

func decodeBody(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var daemonState DaemonState
	var autostart bool
	if s.opt.Actions != nil {
		daemonState = s.opt.Actions.DaemonState()
		if s.caps.Autostart {
			autostart, _ = s.opt.Actions.AutostartEnabled()
		}
	}

	out := map[string]any{
		"version":      s.opt.Version,
		"platform":     s.opt.Platform,
		"capabilities": s.caps,
		"data_dir":     s.opt.DataDir,
		"run_dir":      s.opt.RunDir,
		"host_socket":  s.opt.HostSocket,
		"mcp_socket":   s.opt.MCPSocket,
		"log_file":     s.opt.LogFile,
		"daemon":       daemonState,
		"autostart":    autostart,
		"connected":    false,
	}

	var health json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHealth, nil, &health); err != nil {
		out["ipc_error"] = err.Error()
		writeJSON(w, http.StatusOK, out)
		return
	}
	out["connected"] = true
	out["health"] = health

	var tunnel json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodTunnelStatus, nil, &tunnel); err == nil {
		out["tunnel"] = tunnel
	}
	var hubLink json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubStatus, nil, &hubLink); err == nil {
		out["hub_link"] = hubLink
	}
	var embeddedHub json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedStatus, nil, &embeddedHub); err == nil {
		out["embedded_hub"] = embeddedHub
	}
	var cloudflare json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubCloudflareStatus, nil, &cloudflare); err == nil {
		out["cloudflare"] = cloudflare
	}
	var principals json.RawMessage
	if err := s.runtimeCommand(ctx, "principals_list", map[string]any{}, &principals); err == nil {
		out["principals"] = principals
	}
	var projects json.RawMessage
	if err := s.runtimeCommand(ctx, "project_list", map[string]any{"include_archived": false}, &projects); err == nil {
		out["projects"] = projects
	}
	var filesStatus json.RawMessage
	if err := s.runtimeCommand(ctx, "native_files_trust_status", map[string]any{"caller_class": "remote_ai"}, &filesStatus); err == nil {
		out["files_trust"] = filesStatus
	} else if err := s.runtimeCommand(ctx, "native_files_trust_status", map[string]any{"caller_class": "remote_ai", "principal_id": "remote:all"}, &filesStatus); err == nil {
		out["files_trust"] = filesStatus
	}
	var shellStatus json.RawMessage
	if err := s.runtimeCommand(ctx, "native_shell_trust_status", map[string]any{"caller_class": "remote_ai"}, &shellStatus); err == nil {
		out["shell_trust"] = shellStatus
	} else if err := s.runtimeCommand(ctx, "native_shell_trust_status", map[string]any{"caller_class": "remote_ai", "principal_id": "remote:all"}, &shellStatus); err == nil {
		out["shell_trust"] = shellStatus
	}
	var calls json.RawMessage
	if err := s.runtimeCommand(ctx, "tool_calls_list", map[string]any{"limit": 20}, &calls); err == nil {
		out["activity_summary"] = calls
	}
	var subs json.RawMessage
	if err := s.runtimeCommand(ctx, "message_subscriptions", map[string]any{"include_expired": false}, &subs); err == nil {
		out["subscriptions"] = subs
	}
	writeJSONConditional(w, r, http.StatusOK, out)
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	q := r.URL.Query()
	limit := 100
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	args := map[string]any{"limit": limit}
	if v := strings.TrimSpace(q.Get("query")); v != "" {
		args["query"] = v
	}
	if v := strings.TrimSpace(q.Get("tool")); v != "" {
		args["tool_name"] = v
	}
	if v := strings.TrimSpace(q.Get("status")); v != "" {
		args["status"] = v
	}
	if v := strings.TrimSpace(q.Get("principal_id")); v != "" {
		args["principal_id"] = v
	}
	if v := strings.TrimSpace(q.Get("host_id")); v != "" {
		args["host_id"] = v
	}
	if v := strings.TrimSpace(q.Get("client_name")); v != "" {
		args["client_name"] = v
	}
	if v, err := strconv.ParseInt(q.Get("before_id"), 10, 64); err == nil && v > 0 {
		args["before_id"] = v
	}
	if v, err := strconv.ParseInt(q.Get("if_changed_after_id"), 10, 64); err == nil && v > 0 {
		args["if_changed_after_id"] = v
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("skip_stats"))); v == "1" || v == "true" {
		args["skip_stats"] = true
	}
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "tool_calls_list", args, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleActivityDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		CallIDs     []string `json:"call_ids,omitempty"`
		BeforeID    int64    `json:"before_id,omitempty"`
		CallerClass string   `json:"caller_class,omitempty"`
		PrincipalID string   `json:"principal_id,omitempty"`
		HostID      string   `json:"host_id,omitempty"`
		ClientName  string   `json:"client_name,omitempty"`
		DeleteAll   bool     `json:"delete_all,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "tool_calls_delete", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleActivityDetail(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id required"})
		return
	}
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "tool_call_detail", map[string]any{"call_id": id}, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	q := r.URL.Query()
	args := map[string]any{"limit": 120}
	if ch := strings.TrimSpace(q.Get("channel")); ch != "" {
		args["channel"] = ch
	}
	if dir := strings.TrimSpace(q.Get("direction")); dir != "" {
		args["direction"] = dir
	}
	var inbox json.RawMessage
	if err := s.runtimeCommand(ctx, "message_list", args, &inbox); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	var subs json.RawMessage
	_ = s.runtimeCommand(ctx, "message_subscriptions", map[string]any{"include_expired": false}, &subs)
	writeJSON(w, http.StatusOK, map[string]any{
		"inbox":         inbox,
		"subscriptions": subs,
	})
}

func (s *Server) handleMessageSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Text    string `json:"text"`
		Channel string `json:"channel"`
		Target  string `json:"target"`
		TaskID  string `json:"task_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "message text is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "message_dispatch", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleMessageClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Channel string `json:"channel"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "message_channel_clear", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleMessageSubDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		SubscriptionID string `json:"subscription_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "message_subscription_delete", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	args := map[string]any{"include_archived": false}
	if hostID := strings.TrimSpace(r.URL.Query().Get("host_id")); hostID != "" {
		args["host_id"] = hostID
	}
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "project_list", args, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjectRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID   string `json:"host_id,omitempty"`
		Name     string `json:"name"`
		Path     string `json:"path"`
		Writable bool   `json:"writable"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Path) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "name and path are required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	args := map[string]any{
		"name": strings.TrimSpace(in.Name),
		"roots": []map[string]any{{
			"path":     strings.TrimSpace(in.Path),
			"writable": in.Writable,
		}},
	}
	if hostID := strings.TrimSpace(in.HostID); hostID != "" {
		args["host_id"] = hostID
	}
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "project_register", args, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjectRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID    string `json:"host_id,omitempty"`
		ProjectID string `json:"project_id"`
		Name      string `json:"name"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "project_update", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjectArchive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID    string `json:"host_id,omitempty"`
		ProjectID string `json:"project_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "project_archive", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjectSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	q := r.URL.Query()
	args := map[string]any{}
	if v := strings.TrimSpace(q.Get("host_id")); v != "" {
		args["host_id"] = v
	}
	if v := strings.TrimSpace(q.Get("project_id")); v != "" {
		args["project_id"] = v
	}
	if q.Get("include_archived") == "1" || strings.EqualFold(q.Get("include_archived"), "true") {
		args["include_archived"] = true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "session_list", args, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjectSessionOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID      string `json:"host_id,omitempty"`
		ProjectID   string `json:"project_id,omitempty"`
		Title       string `json:"title,omitempty"`
		CallerClass string `json:"caller_class,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.HostID = strings.TrimSpace(in.HostID)
	in.ProjectID = strings.TrimSpace(in.ProjectID)
	in.Title = strings.TrimSpace(in.Title)
	in.CallerClass = strings.TrimSpace(in.CallerClass)
	if in.CallerClass == "" {
		in.CallerClass = "remote_ai"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "session_open", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleProjectSessionArchive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID    string `json:"host_id,omitempty"`
		SessionID string `json:"session_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.HostID = strings.TrimSpace(in.HostID)
	in.SessionID = strings.TrimSpace(in.SessionID)
	if in.SessionID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "session_id is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "session_archive", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleFSBrowse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	q := r.URL.Query()
	args := map[string]any{}
	if hostID := strings.TrimSpace(q.Get("host_id")); hostID != "" {
		args["host_id"] = hostID
	}
	if p := strings.TrimSpace(q.Get("path")); p != "" {
		args["path"] = p
	}
	if q.Get("show_hidden") == "1" || strings.EqualFold(q.Get("show_hidden"), "true") {
		args["show_hidden"] = true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "fs_browse", args, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handlePermissions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	caller := strings.TrimSpace(r.URL.Query().Get("caller_class"))
	if caller == "" {
		caller = "remote_ai"
	}
	principalID := strings.TrimSpace(r.URL.Query().Get("principal_id"))
	var principals json.RawMessage
	_ = s.runtimeCommand(ctx, "principals_list", map[string]any{}, &principals)

	args := map[string]any{"caller_class": caller}
	if principalID != "" {
		args["principal_id"] = principalID
	}
	var filesStatus, shellStatus json.RawMessage
	var filesErr, shellErr string
	if err := s.runtimeCommand(ctx, "native_files_trust_status", args, &filesStatus); err != nil {
		filesErr = err.Error()
	}
	if err := s.runtimeCommand(ctx, "native_shell_trust_status", args, &shellStatus); err != nil {
		shellErr = err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"caller_class": caller,
		"principal_id": principalID,
		"principals":   principals,
		"files":        filesStatus,
		"files_error":  filesErr,
		"shell":        shellStatus,
		"shell_error":  shellErr,
	})
}

func (s *Server) handleFilesGrant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		CallerClass  string   `json:"caller_class"`
		PrincipalID  string   `json:"principal_id,omitempty"`
		Roots        []string `json:"roots"`
		Actions      []string `json:"actions"`
		ConfirmBroad bool     `json:"confirm_broad"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if in.CallerClass == "" {
		in.CallerClass = "remote_ai"
	}
	in.PrincipalID = strings.TrimSpace(in.PrincipalID)
	if len(in.Actions) == 0 {
		in.Actions = []string{"read", "list", "write", "edit"}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	err := s.runtimeCommand(ctx, "native_files_trust_grant", in, &detail)
	if err != nil && strings.Contains(err.Error(), "native_files_live_grant_exists") {
		// Replace the existing live grant for this exact caller+principal so
		// updating authorized roots from the Web Console works in one click.
		statusArgs := map[string]any{"caller_class": in.CallerClass}
		if in.PrincipalID != "" {
			statusArgs["principal_id"] = in.PrincipalID
		}
		var statusResp struct {
			Grants []struct {
				GrantID     string `json:"grant_id"`
				CallerClass string `json:"caller_class"`
				PrincipalID string `json:"principal_id"`
				RevokedAt   string `json:"revoked_at"`
			} `json:"grants"`
		}
		if stErr := s.runtimeCommand(ctx, "native_files_trust_status", statusArgs, &statusResp); stErr == nil {
			revokedAny := false
			for _, g := range statusResp.Grants {
				if g.GrantID == "" {
					continue
				}
				if g.RevokedAt != "" && g.RevokedAt != "0001-01-01T00:00:00Z" {
					continue
				}
				if g.CallerClass != "" && g.CallerClass != in.CallerClass {
					continue
				}
				if in.PrincipalID != "" {
					if g.PrincipalID != in.PrincipalID {
						continue
					}
				} else if g.PrincipalID == "remote:all" {
					continue
				}
				if revErr := s.runtimeCommand(ctx, "native_files_trust_revoke", map[string]any{"grant_id": g.GrantID}, nil); revErr == nil {
					revokedAny = true
				}
			}
			if revokedAny {
				err = s.runtimeCommand(ctx, "native_files_trust_grant", in, &detail)
			}
		}
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleFilesRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		GrantID string `json:"grant_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "native_files_trust_revoke", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleShellGrant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		CallerClass string `json:"caller_class"`
		PrincipalID string `json:"principal_id,omitempty"`
		ConfirmFull bool   `json:"confirm_full_user_shell"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if in.CallerClass == "" {
		in.CallerClass = "remote_ai"
	}
	in.PrincipalID = strings.TrimSpace(in.PrincipalID)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "native_shell_trust_grant", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleShellRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		GrantID string `json:"grant_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "native_shell_trust_revoke", in, &detail); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(detail)
}

func (s *Server) handleTunnel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var status json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodTunnelStatus, nil, &status); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (s *Server) handleTunnelConfigure(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		TunnelID   string `json:"tunnel_id"`
		APIKeyFile string `json:"api_key_file"`
		APIKeyText string `json:"api_key_text"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	keyFile := strings.TrimSpace(in.APIKeyFile)
	if keyFile == "" && strings.TrimSpace(in.APIKeyText) != "" {
		if s.opt.DataDir == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "data directory unavailable"})
			return
		}
		if err := os.MkdirAll(s.opt.DataDir, 0o700); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		keyFile = filepath.Join(s.opt.DataDir, "tunnel-api-key")
		if err := os.WriteFile(keyFile, []byte(strings.TrimSpace(in.APIKeyText)+"\n"), 0o600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var status json.RawMessage
	err := s.callIPC(ctx, hostipc.MethodTunnelConfigure, map[string]any{
		"tunnel_id":    strings.TrimSpace(in.TunnelID),
		"api_key_file": keyFile,
	}, &status)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (s *Server) handleHub(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var linkStatus, embeddedStatus, cloudflareStatus, principals json.RawMessage
	var linkErr, embeddedErr, cloudflareErr string
	if err := s.callIPC(ctx, hostipc.MethodHubStatus, nil, &linkStatus); err != nil {
		linkErr = err.Error()
	}
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedStatus, nil, &embeddedStatus); err != nil {
		embeddedErr = err.Error()
	}
	if err := s.callIPC(ctx, hostipc.MethodHubCloudflareStatus, nil, &cloudflareStatus); err != nil {
		cloudflareErr = err.Error()
	}
	_ = s.runtimeCommand(ctx, "principals_list", map[string]any{}, &principals)
	writeJSONConditional(w, r, http.StatusOK, map[string]any{
		"link":             linkStatus,
		"link_error":       linkErr,
		"embedded":         embeddedStatus,
		"embedded_error":   embeddedErr,
		"cloudflare":       cloudflareStatus,
		"cloudflare_error": cloudflareErr,
		"principals":       principals,
	})
}

func (s *Server) handleHubConfigure(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HubURL         string `json:"hub_url"`
		EnrollmentCode string `json:"enrollment_code,omitempty"`
		HostID         string `json:"host_id,omitempty"`
		HostName       string `json:"host_name,omitempty"`
		AllowComputer  *bool  `json:"allow_computer,omitempty"`
		TLSCAFile      string `json:"tls_ca_file,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.HubURL = strings.TrimSpace(in.HubURL)
	in.EnrollmentCode = strings.TrimSpace(in.EnrollmentCode)
	in.HostID = strings.TrimSpace(in.HostID)
	in.HostName = strings.TrimSpace(in.HostName)
	in.TLSCAFile = strings.TrimSpace(in.TLSCAFile)
	if in.HubURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "hub_url is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var status json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubConfigure, in, &status); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (s *Server) handleHubDisconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var status json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubDisconnect, map[string]any{}, &status); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (s *Server) handleHubReconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in map[string]any
	if r.Body != nil {
		if err := decodeBody(r, &in); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
	}
	if in == nil {
		in = map[string]any{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubReconnect, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func extractCloudflareToken(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	return strings.Trim(fields[len(fields)-1], "\"'")
}

func (s *Server) saveCloudflareTokenFile(rawToken string) (string, error) {
	tok := extractCloudflareToken(rawToken)
	if tok == "" {
		return "", errors.New("cloudflare token is empty")
	}
	if s.opt.DataDir == "" {
		return "", errors.New("data directory unavailable")
	}
	privDir := filepath.Join(s.opt.DataDir, "private")
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(privDir, "cf-tunnel-token")
	tmp, err := os.CreateTemp(privDir, ".cf-tunnel-token-*")
	if err != nil {
		return "", err
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	if _, err := tmp.WriteString(tok + "\n"); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(staged, dst); err != nil {
		return "", err
	}
	return dst, nil
}

func (s *Server) handleHubCloudflareConfigure(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Enabled       bool   `json:"enabled"`
		Mode          string `json:"mode,omitempty"`
		PublicURL     string `json:"public_url,omitempty"`
		TokenFile     string `json:"token_file,omitempty"`
		Token         string `json:"token,omitempty"`
		BinaryPath    string `json:"binary_path,omitempty"`
		Protocol      string `json:"protocol,omitempty"`
		EdgeIPVersion string `json:"edge_ip_version,omitempty"`
		ProxyURL      string `json:"proxy_url,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	tokenFile := strings.TrimSpace(in.TokenFile)
	if strings.TrimSpace(in.Token) != "" {
		saved, err := s.saveCloudflareTokenFile(in.Token)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		tokenFile = saved
	}
	payload := map[string]any{
		"enabled":         in.Enabled,
		"mode":            strings.TrimSpace(in.Mode),
		"public_url":      strings.TrimSpace(in.PublicURL),
		"token_file":      tokenFile,
		"binary_path":     strings.TrimSpace(in.BinaryPath),
		"protocol":        strings.TrimSpace(in.Protocol),
		"edge_ip_version": strings.TrimSpace(in.EdgeIPVersion),
		"proxy_url":       strings.TrimSpace(in.ProxyURL),
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var status json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubCloudflareConfigure, payload, &status); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (s *Server) handleHubCloudflareProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		PublicURL string `json:"public_url,omitempty"`
		ProxyURL  string `json:"proxy_url,omitempty"`
		Samples   int    `json:"samples,omitempty"`
	}
	if r.Body != nil {
		if err := decodeBody(r, &in); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
	}
	in.PublicURL = strings.TrimSpace(in.PublicURL)
	in.ProxyURL = strings.TrimSpace(in.ProxyURL)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubCloudflareProbe, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubOAuthClientCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Name         string   `json:"name,omitempty"`
		Note         string   `json:"note,omitempty"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	var cleanURIs []string
	for _, u := range in.RedirectURIs {
		if t := strings.TrimSpace(u); t != "" {
			cleanURIs = append(cleanURIs, t)
		}
	}
	in.RedirectURIs = cleanURIs
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubOAuthClientCreate, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubOAuthClientUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		ClientID string  `json:"client_id"`
		Name     *string `json:"name,omitempty"`
		Note     *string `json:"note,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	if in.ClientID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "client_id is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubOAuthClientUpdate, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubOAuthClientDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		ClientID string `json:"client_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	if in.ClientID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "client_id is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubOAuthClientDelete, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Kind           string `json:"kind"`
		Format         string `json:"format,omitempty"`
		MCPURL         string `json:"mcp_url,omitempty"`
		AppID          string `json:"app_id,omitempty"`
		PluginName     string `json:"plugin_name,omitempty"`
		Version        string `json:"version,omitempty"`
		DeveloperName  string `json:"developer_name,omitempty"`
		DeveloperEmail string `json:"developer_email,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	format := strings.ToLower(strings.TrimSpace(in.Format))
	var filename, contentType string
	switch kind {
	case "gemini_skills":
		filename = "codebridge-gemini-skills.zip"
		contentType = "application/zip"
	case "gemini_chrome_ext":
		filename = "codebridge-gemini-guardian.zip"
		contentType = "application/zip"
	case "chatgpt_unified":
		if format == "zip" {
			filename = "codebridge-chatgpt-unified.zip"
			contentType = "application/zip"
		} else {
			filename = "codebridge-chatgpt-unified.tar.gz"
			contentType = "application/gzip"
		}
	case "chatgpt_plugin":
		filename = "codebridge-chatgpt-plugin.zip"
		contentType = "application/zip"
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "kind must be gemini_skills, gemini_chrome_ext, chatgpt_unified, or chatgpt_plugin"})
		return
	}
	tmpDir, err := os.MkdirTemp("", "codebridge-export-*")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	outPath := filepath.Join(tmpDir, filename)

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var meta struct {
		Kind      string `json:"kind"`
		SHA256    string `json:"sha256"`
		FileCount int    `json:"file_count"`
		Version   string `json:"version"`
	}
	req := map[string]any{
		"kind":            kind,
		"output_path":     outPath,
		"mcp_url":         strings.TrimSpace(in.MCPURL),
		"app_id":          strings.TrimSpace(in.AppID),
		"plugin_name":     strings.TrimSpace(in.PluginName),
		"version":         strings.TrimSpace(in.Version),
		"developer_name":  strings.TrimSpace(in.DeveloperName),
		"developer_email": strings.TrimSpace(in.DeveloperEmail),
	}
	if err := s.callIPC(ctx, hostipc.MethodHubExportPackage, req, &meta); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-CodeBridge-Export-Filename", filename)
	if meta.SHA256 != "" {
		w.Header().Set("X-CodeBridge-Export-SHA256", meta.SHA256)
	}
	if meta.FileCount > 0 {
		w.Header().Set("X-CodeBridge-Export-FileCount", strconv.Itoa(meta.FileCount))
	}
	if meta.Version != "" {
		w.Header().Set("X-CodeBridge-Export-Version", meta.Version)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleHubEmbeddedConfigure(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Enabled            bool   `json:"enabled"`
		ListenAddr         string `json:"listen_addr,omitempty"`
		PublicURL          string `json:"public_url,omitempty"`
		AuthMode           string `json:"auth_mode,omitempty"`
		AcceptPeers        bool   `json:"accept_peers"`
		Stateless          bool   `json:"stateless"`
		BehindReverseProxy bool   `json:"behind_reverse_proxy"`
		InsecureLAN        bool   `json:"insecure_lan"`
		AllowComputer      bool   `json:"allow_computer"`
		SchemaProfile      string `json:"schema_profile,omitempty"`
		OAuthUsername      string `json:"oauth_username,omitempty"`
		OAuthPassword      string `json:"oauth_password,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.ListenAddr = strings.TrimSpace(in.ListenAddr)
	in.PublicURL = strings.TrimSpace(in.PublicURL)
	in.AuthMode = strings.TrimSpace(in.AuthMode)
	in.SchemaProfile = strings.TrimSpace(in.SchemaProfile)
	in.OAuthUsername = strings.TrimSpace(in.OAuthUsername)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var status json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedConfigure, in, &status); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(status)
}

func (s *Server) handleHubEmbeddedPeerEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		TTLSeconds int    `json:"ttl_seconds,omitempty"`
		AccountID  string `json:"account_id,omitempty"`
	}
	if r.Body != nil {
		if err := decodeBody(r, &in); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedPeerEnroll, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubEmbeddedPeerRevoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID string `json:"host_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.HostID = strings.TrimSpace(in.HostID)
	if in.HostID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "host_id is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedPeerRevoke, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubEmbeddedHostUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		HostID string `json:"host_id"`
		Name   string `json:"name"`
		Note   string `json:"note"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.HostID = strings.TrimSpace(in.HostID)
	if in.HostID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "host_id is required"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedHostUpdate, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleHubTokenRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		ScopeChannel  string   `json:"scope_channel,omitempty"`
		Label         string   `json:"label,omitempty"`
		AllowComputer *bool    `json:"allow_computer,omitempty"`
		AllowedHosts  []string `json:"allowed_hosts,omitempty"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.ScopeChannel = strings.TrimSpace(in.ScopeChannel)
	in.Label = strings.TrimSpace(in.Label)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.callIPC(ctx, hostipc.MethodHubTokenRotate, in, &res); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res)
}

func (s *Server) handleDaemonStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !s.caps.DaemonControl || s.opt.Actions == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "daemon control unavailable"})
		return
	}
	if err := s.opt.Actions.StartDaemon(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.resetIPC()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "daemon": s.opt.Actions.DaemonState()})
}

func (s *Server) handleDaemonStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !s.caps.DaemonControl || s.opt.Actions == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "daemon control unavailable"})
		return
	}
	s.resetIPC()
	if err := s.opt.Actions.StopDaemon(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "daemon": s.opt.Actions.DaemonState()})
}

func (s *Server) handleDaemonRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !s.caps.DaemonControl || s.opt.Actions == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "daemon control unavailable"})
		return
	}
	s.resetIPC()
	if err := s.opt.Actions.RestartDaemon(r.Context()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "daemon": s.opt.Actions.DaemonState()})
}

func (s *Server) handleAutostart(w http.ResponseWriter, r *http.Request) {
	if !s.caps.Autostart || s.opt.Actions == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "autostart unavailable"})
		return
	}
	if r.Method == http.MethodGet {
		enabled, err := s.opt.Actions.AutostartEnabled()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := s.opt.Actions.SetAutostart(in.Enabled); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": in.Enabled})
}

func (s *Server) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !s.caps.OpenFolder || s.opt.Actions == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "open folder unavailable"})
		return
	}
	var in struct {
		Target string `json:"target"`
	}
	_ = decodeBody(r, &in)
	target := s.opt.DataDir
	if in.Target == "logs" && s.opt.LogFile != "" {
		target = filepath.Dir(s.opt.LogFile)
	}
	if err := s.opt.Actions.OpenFolder(target); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": target})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	source := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
	if source != "cloudflare" {
		source = "daemon"
	}
	if s.opt.LogFile == "" {
		writeJSON(w, http.StatusOK, map[string]any{"source": source, "path": "", "text": ""})
		return
	}
	logPath := s.opt.LogFile
	if source == "cloudflare" {
		logPath = filepath.Join(filepath.Dir(s.opt.LogFile), "cloudflare-tunnel.log")
	}
	f, err := os.Open(logPath)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"source": source, "path": logPath, "text": "", "error": err.Error()})
		return
	}
	defer f.Close()
	const maxTail = 64 * 1024
	if st, err := f.Stat(); err == nil && st.Size() > maxTail {
		_, _ = f.Seek(st.Size()-maxTail, io.SeekStart)
	}
	data, _ := io.ReadAll(io.LimitReader(f, maxTail))
	writeJSON(w, http.StatusOK, map[string]any{
		"source": source,
		"path":   logPath,
		"text":   string(data),
	})
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.updater == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "updater unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, s.updater.Status())
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.updater == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "updater unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	snap, err := s.updater.Check(ctx)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, snap)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if s.updater == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "updater unavailable"})
		return
	}
	snap, err := s.updater.StartApply()
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "status": snap})
		return
	}
	writeJSON(w, http.StatusAccepted, snap)
}

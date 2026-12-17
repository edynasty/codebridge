// Package bridge hosts the authenticated loopback HTTP server and embedded
// desktop UI used by the Windows CodeBridge Desktop application. All daemon
// state flows through the same Host IPC v1 protocol used by CodeBridge.app on
// macOS; this package holds no privileged logic of its own.
package bridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
)

//go:embed ui/*
var uiAssets embed.FS

// DaemonState describes the local codebridged process supervised by the desktop shell.
type DaemonState struct {
	Running    bool   `json:"running"`
	Managed    bool   `json:"managed"`
	PID        int    `json:"pid,omitempty"`
	BinaryPath string `json:"binary_path,omitempty"`
	LastError  string `json:"last_error,omitempty"`
}

// HostActions abstracts OS-specific desktop operations so bridge stays
// unit-testable on any operating system.
type HostActions interface {
	DaemonState() DaemonState
	StartDaemon(ctx context.Context) error
	StopDaemon(ctx context.Context) error
	RestartDaemon(ctx context.Context) error
	AutostartEnabled() (bool, error)
	SetAutostart(enabled bool) error
	OpenFolder(path string) error
}

// IPCClient is the minimal Host IPC request interface used by the bridge.
type IPCClient interface {
	Call(ctx context.Context, method string, params any, out any) error
	Close() error
}

// Options configures the local desktop UI bridge.
type Options struct {
	Version    string
	DataDir    string
	RunDir     string
	HostSocket string
	MCPSocket  string
	LogFile    string
	Platform   string
	Actions    HostActions
	// DialIPC overrides the default Host IPC Unix-socket dialer (used in tests).
	DialIPC func(ctx context.Context) (IPCClient, error)
}

// Server serves the embedded desktop workspace UI and authenticated JSON API on
// a loopback ephemeral port (127.0.0.1:0).
type Server struct {
	opt   Options
	token string

	ln   net.Listener
	http *http.Server

	ipcMu  sync.Mutex
	client IPCClient

	closeOnce sync.Once
}

// New creates and starts the loopback desktop bridge server.
func New(opt Options) (*Server, error) {
	if opt.Version == "" {
		opt.Version = "dev"
	}
	if opt.Platform == "" {
		opt.Platform = "windows"
	}
	tokBytes := make([]byte, 32)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, fmt.Errorf("bridge: generate session token: %w", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("bridge: listen loopback: %w", err)
	}
	s := &Server{
		opt:   opt,
		token: hex.EncodeToString(tokBytes),
		ln:    ln,
	}
	if s.opt.DialIPC == nil {
		s.opt.DialIPC = s.dialHostIPC
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleRoot)
	mux.HandleFunc("/assets/", s.handleAssets)
	mux.HandleFunc("/api/overview", s.withAuth(s.handleOverview))
	mux.HandleFunc("/api/activity", s.withAuth(s.handleActivity))
	mux.HandleFunc("/api/activity/detail", s.withAuth(s.handleActivityDetail))
	mux.HandleFunc("/api/messages", s.withAuth(s.handleMessages))
	mux.HandleFunc("/api/messages/send", s.withAuth(s.handleMessageSend))
	mux.HandleFunc("/api/messages/clear", s.withAuth(s.handleMessageClear))
	mux.HandleFunc("/api/messages/subscription/delete", s.withAuth(s.handleMessageSubDelete))
	mux.HandleFunc("/api/projects", s.withAuth(s.handleProjects))
	mux.HandleFunc("/api/projects/register", s.withAuth(s.handleProjectRegister))
	mux.HandleFunc("/api/projects/rename", s.withAuth(s.handleProjectRename))
	mux.HandleFunc("/api/projects/archive", s.withAuth(s.handleProjectArchive))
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
	mux.HandleFunc("/api/hub/embedded/configure", s.withAuth(s.handleHubEmbeddedConfigure))
	mux.HandleFunc("/api/hub/token/rotate", s.withAuth(s.handleHubTokenRotate))
	mux.HandleFunc("/api/daemon/start", s.withAuth(s.handleDaemonStart))
	mux.HandleFunc("/api/daemon/stop", s.withAuth(s.handleDaemonStop))
	mux.HandleFunc("/api/daemon/restart", s.withAuth(s.handleDaemonRestart))
	mux.HandleFunc("/api/settings/autostart", s.withAuth(s.handleAutostart))
	mux.HandleFunc("/api/settings/open-folder", s.withAuth(s.handleOpenFolder))
	mux.HandleFunc("/api/logs", s.withAuth(s.handleLogs))

	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.http.Serve(ln)
	}()
	return s, nil
}

// URL returns the authenticated entry URL to load inside WebView2 or a browser.
func (s *Server) URL() string {
	return fmt.Sprintf("http://%s/?t=%s", s.ln.Addr().String(), s.token)
}

// BaseURL returns the loopback base URL without query token (useful in tests).
func (s *Server) BaseURL() string {
	return "http://" + s.ln.Addr().String()
}

// Token returns the session bearer token required in X-CodeBridge-Token.
func (s *Server) Token() string {
	return s.token
}

// Close shuts down the HTTP server and closes any cached Host IPC connection.
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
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
	if len(candidate) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(s.token)) == 1
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.validToken(r.Header.Get("X-CodeBridge-Token")) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !s.validToken(r.URL.Query().Get("t")) {
		http.Error(w, "CodeBridge Desktop: invalid session token", http.StatusForbidden)
		return
	}
	raw, err := uiAssets.ReadFile("ui/index.html")
	if err != nil {
		http.Error(w, "UI asset missing", http.StatusInternalServerError)
		return
	}
	html := strings.ReplaceAll(string(raw), "__CODEBRIDGE_TOKEN__", s.token)
	html = strings.ReplaceAll(html, "__CODEBRIDGE_VERSION__", s.opt.Version)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, html)
}

func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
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
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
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
		autostart, _ = s.opt.Actions.AutostartEnabled()
	}

	out := map[string]any{
		"version":     s.opt.Version,
		"platform":    s.opt.Platform,
		"data_dir":    s.opt.DataDir,
		"run_dir":     s.opt.RunDir,
		"host_socket": s.opt.HostSocket,
		"mcp_socket":  s.opt.MCPSocket,
		"log_file":    s.opt.LogFile,
		"daemon":      daemonState,
		"autostart":   autostart,
		"connected":   false,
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
	}
	var shellStatus json.RawMessage
	if err := s.runtimeCommand(ctx, "native_shell_trust_status", map[string]any{"caller_class": "remote_ai"}, &shellStatus); err == nil {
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
	writeJSON(w, http.StatusOK, out)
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
	if v, err := strconv.ParseInt(q.Get("before_id"), 10, 64); err == nil && v > 0 {
		args["before_id"] = v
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	if err := s.runtimeCommand(ctx, "project_list", map[string]any{"include_archived": false}, &detail); err != nil {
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var detail json.RawMessage
	err := s.runtimeCommand(ctx, "project_register", map[string]any{
		"name": strings.TrimSpace(in.Name),
		"roots": []map[string]any{{
			"path":     strings.TrimSpace(in.Path),
			"writable": in.Writable,
		}},
	}, &detail)
	if err != nil {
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
		ProjectID string `json:"project_id"`
		Name      string `json:"name"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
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
		ProjectID string `json:"project_id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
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
	if err := s.runtimeCommand(ctx, "native_files_trust_grant", in, &detail); err != nil {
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
	var linkStatus, embeddedStatus, principals json.RawMessage
	var linkErr, embeddedErr string
	if err := s.callIPC(ctx, hostipc.MethodHubStatus, nil, &linkStatus); err != nil {
		linkErr = err.Error()
	}
	if err := s.callIPC(ctx, hostipc.MethodHubEmbeddedStatus, nil, &embeddedStatus); err != nil {
		embeddedErr = err.Error()
	}
	_ = s.runtimeCommand(ctx, "principals_list", map[string]any{}, &principals)
	writeJSON(w, http.StatusOK, map[string]any{
		"link":           linkStatus,
		"link_error":     linkErr,
		"embedded":       embeddedStatus,
		"embedded_error": embeddedErr,
		"principals":     principals,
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
	}
	if err := decodeBody(r, &in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	in.ListenAddr = strings.TrimSpace(in.ListenAddr)
	in.PublicURL = strings.TrimSpace(in.PublicURL)
	in.AuthMode = strings.TrimSpace(in.AuthMode)
	in.SchemaProfile = strings.TrimSpace(in.SchemaProfile)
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
	if s.opt.Actions == nil {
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
	if s.opt.Actions == nil {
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
	if s.opt.Actions == nil {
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
	if s.opt.Actions == nil {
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
	if s.opt.Actions == nil {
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

func (s *Server) handleLogs(w http.ResponseWriter, _ *http.Request) {
	if s.opt.LogFile == "" {
		writeJSON(w, http.StatusOK, map[string]any{"path": "", "text": ""})
		return
	}
	f, err := os.Open(s.opt.LogFile)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"path": s.opt.LogFile, "text": "", "error": err.Error()})
		return
	}
	defer f.Close()
	const maxTail = 32 * 1024
	if st, err := f.Stat(); err == nil && st.Size() > maxTail {
		_, _ = f.Seek(st.Size()-maxTail, io.SeekStart)
	}
	data, _ := io.ReadAll(io.LimitReader(f, maxTail))
	writeJSON(w, http.StatusOK, map[string]any{
		"path": s.opt.LogFile,
		"text": string(data),
	})
}

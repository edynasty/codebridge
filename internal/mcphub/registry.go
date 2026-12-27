package mcphub

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultMaxInflightPerHost = 16
	defaultMaxInflightGlobal  = 64
	defaultPingInterval       = 45 * time.Second
	defaultDeadTimeout        = 100 * time.Second
	defaultRegisterTimeout    = 15 * time.Second
)

// RegistryConfig configures the reverse MCP link host registry.
type RegistryConfig struct {
	HubID              string // optional explicit canonical hub_id; persisted at HubIDPath if empty
	HubName            string
	HubIDPath          string
	AuthStore          *authstore.Store
	MaxInflightPerHost int
	MaxInflightGlobal  int
	MaxMessageBytes    int
	PingInterval       time.Duration
	DeadTimeout        time.Duration
	Logger             *slog.Logger
}

// HostRegistry manages authenticated reverse WebSocket connections from remote
// codebridged PCs over /hub/v1/connect.
type HostRegistry struct {
	cfg       RegistryConfig
	hubID     string
	globalSem chan struct{}

	mu        sync.RWMutex
	online    map[string]*hostSession // host_id -> live connection
	listeners map[int]func()
	nextSubID int
	closed    bool
}

type callReply struct {
	result *mcp.CallToolResult
	tools  []*mcp.Tool
	err    error
}

type hostSession struct {
	conn          *WSConn
	hostID        string
	name          string
	os            string
	arch          string
	daemonVersion string
	accountID     string
	connectedAt   time.Time

	sem chan struct{}

	mu       sync.Mutex
	lastSeen time.Time
	tools    []*mcp.Tool
	toolSet  map[string]bool
	pending  map[string]chan callReply
	closed   bool
	doneCh   chan struct{}
}

// NewHostRegistry initializes a HostRegistry with a canonical persisted hub_id.
func NewHostRegistry(cfg RegistryConfig) (*HostRegistry, error) {
	if cfg.AuthStore == nil {
		return nil, errors.New("host registry: auth store is required")
	}
	if cfg.MaxInflightPerHost <= 0 {
		cfg.MaxInflightPerHost = defaultMaxInflightPerHost
	}
	if cfg.MaxInflightGlobal <= 0 {
		cfg.MaxInflightGlobal = defaultMaxInflightGlobal
	}
	if cfg.MaxMessageBytes <= 0 {
		cfg.MaxMessageBytes = DefaultWSMaxMessageBytes
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = defaultPingInterval
	}
	if cfg.DeadTimeout <= 0 {
		cfg.DeadTimeout = defaultDeadTimeout
	}
	if strings.TrimSpace(cfg.HubName) == "" {
		cfg.HubName = "CodeBridge Hub"
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	hubID := strings.TrimSpace(cfg.HubID)
	if hubID == "" {
		var err error
		hubID, err = loadOrCreateHubID(cfg.HubIDPath)
		if err != nil {
			return nil, fmt.Errorf("load hub id: %w", err)
		}
	}

	return &HostRegistry{
		cfg:       cfg,
		hubID:     hubID,
		globalSem: make(chan struct{}, cfg.MaxInflightGlobal),
		online:    make(map[string]*hostSession),
		listeners: make(map[int]func()),
	}, nil
}

// HubID returns this hub's canonical identifier.
func (r *HostRegistry) HubID() string { return r.hubID }

// HubName returns this hub's display name.
func (r *HostRegistry) HubName() string { return r.cfg.HubName }

// AuthStore returns the underlying device auth store for admin/CLI enrollment ops.
func (r *HostRegistry) AuthStore() *authstore.Store { return r.cfg.AuthStore }

// OnCatalogChanged subscribes to host connect/disconnect/catalog_sync updates.
func (r *HostRegistry) OnCatalogChanged(fn func()) func() {
	r.mu.Lock()
	id := r.nextSubID
	r.nextSubID++
	r.listeners[id] = fn
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.listeners, id)
		r.mu.Unlock()
	}
}

func (r *HostRegistry) notifyCatalogChanged() {
	r.mu.RLock()
	fns := make([]func(), 0, len(r.listeners))
	for _, fn := range r.listeners {
		fns = append(fns, fn)
	}
	r.mu.RUnlock()
	for _, fn := range fns {
		fn()
	}
}

// Close disconnects all active host sessions cleanly.
func (r *HostRegistry) Close() error {
	r.mu.Lock()
	r.closed = true
	sessions := make([]*hostSession, 0, len(r.online))
	for _, s := range r.online {
		sessions = append(sessions, s)
	}
	r.online = make(map[string]*hostSession)
	r.mu.Unlock()

	for _, s := range sessions {
		s.close(ErrHostOffline)
	}
	return nil
}

// ConnectHandler handles GET /hub/v1/connect reverse WebSocket connections from
// managed codebridged PCs.
func (r *HostRegistry) ConnectHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		conn, err := UpgradeWebSocket(w, req, r.cfg.MaxMessageBytes)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		r.servePeerConn(conn)
	}
}

func (r *HostRegistry) servePeerConn(conn *WSConn) {
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(defaultRegisterTimeout))
	var first LinkMessage
	if err := conn.ReadJSON(&first); err != nil {
		return
	}
	if first.Type != MsgTypeRegister || first.Register == nil {
		_ = conn.WriteJSON(LinkMessage{Type: MsgTypeRegisterError, Error: "first frame must be register"})
		return
	}

	regReq := first.Register
	name := strings.TrimSpace(regReq.Name)
	hostID := strings.TrimSpace(regReq.HostID)
	if hostID == "" {
		hostID = NormalizeHostID(name)
	} else {
		hostID = NormalizeHostID(hostID)
	}
	if name == "" {
		name = hostID
	}

	var issuedCred string
	switch {
	case strings.TrimSpace(regReq.EnrollmentCode) != "":
		cred, err := r.cfg.AuthStore.EnrollDevice(strings.TrimSpace(regReq.EnrollmentCode), hostID, name)
		if err != nil {
			_ = conn.WriteJSON(LinkMessage{Type: MsgTypeRegisterError, Error: err.Error()})
			return
		}
		issuedCred = cred
	case strings.TrimSpace(regReq.DeviceCredential) != "":
		if !r.cfg.AuthStore.VerifyDevice(hostID, strings.TrimSpace(regReq.DeviceCredential)) {
			_ = conn.WriteJSON(LinkMessage{Type: MsgTypeRegisterError, Error: "invalid host credentials"})
			return
		}
		_ = r.cfg.AuthStore.UpdateDeviceName(hostID, name)
	default:
		_ = conn.WriteJSON(LinkMessage{Type: MsgTypeRegisterError, Error: "enrollment_code or device_credential is required"})
		return
	}

	// Authoritative account binding from persisted authstore (never client-claimed).
	accountID, ok := r.cfg.AuthStore.DeviceAccount(hostID)
	if !ok {
		_ = conn.WriteJSON(LinkMessage{Type: MsgTypeRegisterError, Error: "host account binding missing"})
		return
	}

	if err := conn.WriteJSON(LinkMessage{
		Type: MsgTypeRegisterOK,
		RegisterOK: &RegisterOKResponse{
			HubID:            r.hubID,
			HubName:          r.cfg.HubName,
			HostID:           hostID,
			AccountID:        accountID,
			DeviceCredential: issuedCred,
		},
	}); err != nil {
		return
	}

	now := time.Now().UTC()
	sess := &hostSession{
		conn:          conn,
		hostID:        hostID,
		name:          name,
		os:            strings.TrimSpace(regReq.OS),
		arch:          strings.TrimSpace(regReq.Arch),
		daemonVersion: strings.TrimSpace(regReq.DaemonVersion),
		accountID:     accountID,
		connectedAt:   now,
		lastSeen:      now,
		sem:           make(chan struct{}, r.cfg.MaxInflightPerHost),
		toolSet:       make(map[string]bool),
		pending:       make(map[string]chan callReply),
		doneCh:        make(chan struct{}),
	}

	// Supersede any previous live session for the same host_id.
	var prev *hostSession
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	prev = r.online[hostID]
	r.online[hostID] = sess
	r.mu.Unlock()

	if prev != nil {
		prev.close(errors.New("superseded by new host connection"))
	}

	r.cfg.Logger.Info("host connected",
		"host_id", hostID,
		"name", name,
		"os", sess.os,
		"account_id", accountID,
		"enrolled", issuedCred != "",
	)
	r.notifyCatalogChanged()

	// Dead-link watchdog + 20s keepalive ping.
	touch := func() {
		sess.mu.Lock()
		sess.lastSeen = time.Now().UTC()
		sess.mu.Unlock()
		_ = conn.SetReadDeadline(time.Now().Add(r.cfg.DeadTimeout))
	}
	touch()
	conn.SetOnPong(func([]byte) { touch() })

	go func() {
		ticker := time.NewTicker(r.cfg.PingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-sess.doneCh:
				return
			case <-ticker.C:
				if err := conn.WritePing([]byte("cb")); err != nil {
					sess.close(ErrHostOffline)
					return
				}
			}
		}
	}()

	// Reader loop.
	for {
		var msg LinkMessage
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		touch()
		switch msg.Type {
		case MsgTypeCatalogSync:
			sess.setTools(msg.Tools)
			r.notifyCatalogChanged()
		case MsgTypeCallToolResult:
			var reply callReply
			if msg.Error != "" {
				reply.err = errors.New(msg.Error)
			} else {
				reply.result = msg.Result
			}
			sess.deliver(msg.CallID, reply)
		case MsgTypeListToolsReply:
			var reply callReply
			if msg.Error != "" {
				reply.err = errors.New(msg.Error)
			} else {
				reply.tools = msg.Tools
			}
			sess.deliver(msg.CallID, reply)
		case MsgTypePong:
			// Already touched above.
		}
	}

	// Disconnect cleanup: remove ONLY if we are still the active session.
	sess.close(ErrHostOffline)
	r.mu.Lock()
	if r.online[hostID] == sess {
		delete(r.online, hostID)
	}
	r.mu.Unlock()
	r.cfg.Logger.Info("host disconnected", "host_id", hostID, "account_id", accountID)
	r.notifyCatalogChanged()
}

func (s *hostSession) setTools(tools []*mcp.Tool) {
	cleaned := make([]*mcp.Tool, 0, len(tools))
	set := make(map[string]bool, len(tools))
	for _, t := range tools {
		if t == nil || strings.TrimSpace(t.Name) == "" {
			continue
		}
		if compat.IsRemoteUIOnlyTool(t) {
			continue
		}
		cp := *t
		cleaned = append(cleaned, &cp)
		set[cp.Name] = true
	}
	s.mu.Lock()
	s.tools = cleaned
	s.toolSet = set
	s.mu.Unlock()
}

func (s *hostSession) snapshotTools() []*mcp.Tool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*mcp.Tool, len(s.tools))
	copy(out, s.tools)
	return out
}

func (s *hostSession) hasTool(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.toolSet[name]
}

func (s *hostSession) deliver(callID string, rep callReply) {
	s.mu.Lock()
	ch, ok := s.pending[callID]
	if ok {
		delete(s.pending, callID)
	}
	s.mu.Unlock()
	if ok {
		select {
		case ch <- rep:
		default:
		}
	}
}

func (s *hostSession) close(reason error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	pending := s.pending
	s.pending = make(map[string]chan callReply)
	close(s.doneCh)
	s.mu.Unlock()

	if reason == nil {
		reason = ErrHostOffline
	}
	for _, ch := range pending {
		select {
		case ch <- callReply{err: reason}:
		default:
		}
	}
	_ = s.conn.Close()
}

// ListHosts returns all registered hosts (online and offline) for accountID.
// When accountID is empty (admin inspection), all accounts are returned.
func (r *HostRegistry) ListHosts(accountID string) []HostInfo {
	devices := r.cfg.AuthStore.ListDevices()

	r.mu.RLock()
	out := make([]HostInfo, 0, len(devices))
	for _, dev := range devices {
		if accountID != "" && dev.AccountID != accountID {
			continue
		}
		reported := dev.Name
		info := HostInfo{
			HostID:    dev.ID,
			Name:      reported,
			AccountID: dev.AccountID,
			Note:      dev.Note,
			Online:    false,
			IsLocal:   false,
		}
		if sess, ok := r.online[dev.ID]; ok {
			sess.mu.Lock()
			info.Online = true
			if strings.TrimSpace(sess.name) != "" {
				reported = sess.name
			}
			info.Name = reported
			info.OS = sess.os
			info.Arch = sess.arch
			info.DaemonVersion = sess.daemonVersion
			connAt := sess.connectedAt
			last := sess.lastSeen
			info.ConnectedAt = &connAt
			info.LastSeen = &last
			info.ToolCount = len(sess.tools)
			info.Capabilities = SummarizeCapabilities(sess.tools)
			sess.mu.Unlock()
		}
		info.ReportedName = reported
		if custom := strings.TrimSpace(dev.CustomName); custom != "" {
			info.Name = custom
		}
		out = append(out, info)
	}
	r.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool { return out[i].HostID < out[j].HostID })
	return out
}

// HostTools returns the current cached tools of an online host belonging to accountID.
func (r *HostRegistry) HostTools(accountID, hostID string) ([]*mcp.Tool, error) {
	r.mu.RLock()
	sess, ok := r.online[hostID]
	r.mu.RUnlock()
	if !ok {
		if acct, exists := r.cfg.AuthStore.DeviceAccount(hostID); exists && (accountID == "" || acct == accountID) {
			return nil, ErrHostOffline
		}
		return nil, ErrHostNotFound
	}
	if accountID != "" && sess.accountID != accountID {
		return nil, ErrHostForbidden
	}
	return sess.snapshotTools(), nil
}

// HostSupportsTool checks whether an online host advertised toolName in its catalog.
func (r *HostRegistry) HostSupportsTool(accountID, hostID, toolName string) (bool, error) {
	r.mu.RLock()
	sess, ok := r.online[hostID]
	r.mu.RUnlock()
	if !ok {
		if acct, exists := r.cfg.AuthStore.DeviceAccount(hostID); exists && (accountID == "" || acct == accountID) {
			return false, ErrHostOffline
		}
		return false, ErrHostNotFound
	}
	if accountID != "" && sess.accountID != accountID {
		return false, ErrHostForbidden
	}
	return sess.hasTool(toolName), nil
}

// CallTool invokes toolName on hostID (enforcing account isolation, per-host &
// global concurrency caps, immediate failure on disconnect, and mcp_cancel on
// context cancellation).
func (r *HostRegistry) CallTool(ctx context.Context, accountID, hostID, toolName string, args map[string]any, timeout time.Duration) (*mcp.CallToolResult, error) {
	r.mu.RLock()
	sess, ok := r.online[hostID]
	r.mu.RUnlock()
	if !ok {
		if acct, exists := r.cfg.AuthStore.DeviceAccount(hostID); exists && (accountID == "" || acct == accountID) {
			return nil, ErrHostOffline
		}
		return nil, ErrHostNotFound
	}
	if accountID != "" && sess.accountID != accountID {
		return nil, ErrHostForbidden
	}

	// Acquire global and per-host concurrency slots (respecting ctx cancellation).
	select {
	case r.globalSem <- struct{}{}:
		defer func() { <-r.globalSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case sess.sem <- struct{}{}:
		defer func() { <-sess.sem }()
	case <-sess.doneCh:
		return nil, ErrHostOffline
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	callID, err := randomPrefixedSecret("call_", 9)
	if err != nil {
		return nil, err
	}
	replyCh := make(chan callReply, 1)

	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return nil, ErrHostOffline
	}
	sess.pending[callID] = replyCh
	sess.mu.Unlock()

	cleanupPending := func() {
		sess.mu.Lock()
		delete(sess.pending, callID)
		sess.mu.Unlock()
	}

	if timeout <= 0 {
		timeout = defaultLocalCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := sess.conn.WriteJSON(LinkMessage{
		Type:       MsgTypeCallTool,
		CallID:     callID,
		ToolName:   toolName,
		ClientName: CallerClientNameFromContext(ctx),
		Arguments:  args,
		TimeoutMS:  int(timeout.Milliseconds()),
	}); err != nil {
		cleanupPending()
		sess.close(ErrHostOffline)
		return nil, ErrHostOffline
	}

	select {
	case rep := <-replyCh:
		if rep.err != nil {
			return nil, rep.err
		}
		return compat.SanitizeResult(rep.result), nil
	case <-sess.doneCh:
		cleanupPending()
		return nil, ErrHostOffline
	case <-callCtx.Done():
		cleanupPending()
		_ = sess.conn.WriteJSON(LinkMessage{
			Type:   MsgTypeCancel,
			CallID: callID,
		})
		return nil, callCtx.Err()
	}
}

// UpdateHostMeta updates operator-assigned custom display name and remark for
// a registered peer host without overwriting the peer's reported hostname.
func (r *HostRegistry) UpdateHostMeta(hostID, customName, note string) (HostInfo, error) {
	hostID = strings.TrimSpace(hostID)
	if _, err := r.cfg.AuthStore.UpdateDeviceMeta(hostID, customName, note); err != nil {
		return HostInfo{}, err
	}
	r.notifyCatalogChanged()
	for _, h := range r.ListHosts("") {
		if h.HostID == hostID {
			return h, nil
		}
	}
	return HostInfo{}, ErrHostNotFound
}

// RevokeHost permanently revokes hostID in authstore and immediately disconnects
// any live WebSocket session.
func (r *HostRegistry) RevokeHost(hostID string) error {
	hostID = strings.TrimSpace(hostID)
	if err := r.cfg.AuthStore.RevokeDevice(hostID); err != nil {
		return err
	}
	r.disconnectHost(hostID, errors.New("host revoked"))
	r.notifyCatalogChanged()
	return nil
}

// RotateHost issues a new device credential in authstore and disconnects the
// current live session so the PC must re-authenticate with the rotated secret.
func (r *HostRegistry) RotateHost(hostID string) (string, error) {
	hostID = strings.TrimSpace(hostID)
	cred, err := r.cfg.AuthStore.RotateDevice(hostID)
	if err != nil {
		return "", err
	}
	r.disconnectHost(hostID, errors.New("host credential rotated"))
	return cred, nil
}

func (r *HostRegistry) disconnectHost(hostID string, reason error) {
	r.mu.Lock()
	sess := r.online[hostID]
	delete(r.online, hostID)
	r.mu.Unlock()
	if sess != nil {
		sess.close(reason)
	}
}

func loadOrCreateHubID(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if id := strings.TrimSpace(string(b)); id != "" {
				return id, nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := "hub_" + base64.RawURLEncoding.EncodeToString(b)
	if path == "" {
		return id, nil
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(id+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", err
	}
	return id, nil
}

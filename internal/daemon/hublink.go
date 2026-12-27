package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hubLinkConfigFile       = "hub-link.json"
	hubLinkCredFile         = "hub-link-cred.json"
	hubLinkBackoffInit      = 2 * time.Second
	hubLinkBackoffMax       = 60 * time.Second
	hubLinkStableResetAfter = 5 * time.Minute
	hubLinkPingInterval     = 30 * time.Second
	hubLinkDeadTimeout      = 75 * time.Second
)

// HubLinkConfig configures outbound connection from this PC's codebridged to
// a Split Hub (or another PC's Embedded-with-Peers Hub).
type HubLinkConfig struct {
	HubURL        string
	HostID        string
	HostName      string
	CredFile      string
	AllowComputer bool
	InsecureLAN   bool
}

// HubLinkConfigureRequest pairs or switches this PC to a target Hub.
// EnrollmentCode is consumed once during pairing and never persisted.
type HubLinkConfigureRequest struct {
	HubURL         string `json:"hub_url"`
	EnrollmentCode string `json:"enrollment_code,omitempty"`
	HostID         string `json:"host_id,omitempty"`
	HostName       string `json:"host_name,omitempty"`
	AllowComputer  bool   `json:"allow_computer,omitempty"`
	InsecureLAN    bool   `json:"insecure_lan,omitempty"`
}

// HubLinkState describes the live connection state of HubLinkSupervisor.
type HubLinkState string

const (
	HubLinkNotConfigured HubLinkState = "not_configured"
	HubLinkDisabled      HubLinkState = "disabled"
	HubLinkConnecting    HubLinkState = "connecting"
	HubLinkConnected     HubLinkState = "connected"
	HubLinkError         HubLinkState = "error"
)

// HubLinkStatus is the secret-free status returned by CLI and Host IPC (hub.status).
type HubLinkStatus struct {
	Configured     bool         `json:"configured"`
	Connected      bool         `json:"connected"`
	State          HubLinkState `json:"state"`
	HubURL         string       `json:"hub_url,omitempty"`
	HubID          string       `json:"hub_id,omitempty"`
	HubName        string       `json:"hub_name,omitempty"`
	HostID         string       `json:"host_id,omitempty"`
	HostName       string       `json:"host_name,omitempty"`
	AccountID      string       `json:"account_id,omitempty"`
	PrincipalID    string       `json:"principal_id,omitempty"`
	AllowComputer  bool         `json:"allow_computer"`
	InsecureLAN    bool         `json:"insecure_lan"`
	ConnectedSince *time.Time   `json:"connected_since,omitempty"`
	LastError      string       `json:"last_error,omitempty"`
	ReconnectCount int          `json:"reconnect_count"`
	Restarts       int          `json:"restarts"`
	Source         string       `json:"source"`
}

// persistedHubLink holds non-secret metadata only (symmetric with tunnel.json).
type persistedHubLink struct {
	HubURL        string `json:"hub_url"`
	HubID         string `json:"hub_id"`
	HubName       string `json:"hub_name,omitempty"`
	HostID        string `json:"host_id"`
	HostName      string `json:"host_name"`
	AccountID     string `json:"account_id,omitempty"`
	CredFile      string `json:"cred_file"`
	AllowComputer bool   `json:"allow_computer,omitempty"`
	InsecureLAN   bool   `json:"insecure_lan,omitempty"`
}

type persistedHubCred struct {
	HostID           string `json:"host_id"`
	HubID            string `json:"hub_id"`
	DeviceCredential string `json:"device_credential"`
}

type hubLinkRuntime struct {
	mu       sync.Mutex
	switchMu sync.Mutex

	cfg            persistedHubLink
	configured     bool
	source         string
	state          HubLinkState
	connectedSince *time.Time
	lastError      string
	reconnects     int

	cancel context.CancelFunc
	done   chan struct{}
}

func (d *Daemon) initHubLinkConfig() {
	rt := &hubLinkRuntime{state: HubLinkNotConfigured, source: "none"}
	d.hubLink = rt

	if link, ok, err := loadPersistedHubLink(d.cfg.DataDir); err != nil {
		d.log.Warn("hub link config ignored", "error", err.Error())
	} else if ok {
		rt.cfg = link
		rt.configured = true
		rt.source = "override"
		if link.HubID != "" {
			d.SetRemoteHubID(link.HubID)
		}
		return
	}

	if strings.TrimSpace(d.cfg.HubLink.HubURL) != "" {
		credFile := strings.TrimSpace(d.cfg.HubLink.CredFile)
		if credFile == "" {
			credFile = filepath.Join(d.cfg.DataDir, hubLinkCredFile)
		}
		hostName := strings.TrimSpace(d.cfg.HubLink.HostName)
		if hostName == "" {
			if hn, err := os.Hostname(); err == nil {
				hostName = strings.TrimSpace(hn)
			}
		}
		hostID := strings.TrimSpace(d.cfg.HubLink.HostID)
		if hostID == "" {
			hostID = mcphub.NormalizeHostID(hostName)
		}
		hubID := ""
		if cred, err := loadPersistedHubCred(credFile); err == nil && cred.HubID != "" {
			hubID = cred.HubID
		}
		rt.cfg = persistedHubLink{
			HubURL:        normalizeHubConnectURL(d.cfg.HubLink.HubURL),
			HubID:         hubID,
			HostID:        hostID,
			HostName:      hostName,
			CredFile:      credFile,
			AllowComputer: d.cfg.HubLink.AllowComputer,
			InsecureLAN:   d.cfg.HubLink.InsecureLAN,
		}
		rt.configured = true
		rt.source = "config"
		if hubID != "" {
			d.SetRemoteHubID(hubID)
		}
	}
}

func (d *Daemon) startHubLink(ctx context.Context) {
	if d.hubLink == nil {
		return
	}
	d.hubLink.switchMu.Lock()
	defer d.hubLink.switchMu.Unlock()

	d.hubLink.mu.Lock()
	configured := d.hubLink.configured
	cfg := d.hubLink.cfg
	d.hubLink.mu.Unlock()
	if !configured {
		return
	}
	d.launchHubLinkSupervisorLocked(ctx, cfg)
}

// ReconnectHubLink immediately closes any stale outbound WebSocket session,
// resets backoff counters, and dials the configured remote Hub again without
// clearing persisted hub-link.json or hub-link-cred.json.
func (d *Daemon) ReconnectHubLink(_ context.Context, reason string) (HubLinkStatus, bool, error) {
	if d.hubLink == nil {
		return HubLinkStatus{State: HubLinkNotConfigured, Source: "none"}, false, nil
	}
	d.hubLink.switchMu.Lock()
	defer d.hubLink.switchMu.Unlock()

	d.hubLink.mu.Lock()
	configured := d.hubLink.configured
	cfg := d.hubLink.cfg
	d.hubLink.mu.Unlock()
	if !configured {
		return d.HubLinkStatus(), false, nil
	}

	d.stopHubLinkLocked()
	d.hubLink.mu.Lock()
	d.hubLink.reconnects = 0
	d.hubLink.lastError = ""
	d.hubLink.mu.Unlock()

	d.tunnelMu.RLock()
	runCtx := d.runCtx
	d.tunnelMu.RUnlock()
	d.launchHubLinkSupervisorLocked(runCtx, cfg)
	d.log.Info("hub link reconnected",
		"reason", normalizeReconnectReason(reason),
		"hub_url", cfg.HubURL)
	return d.HubLinkStatus(), true, nil
}

func (d *Daemon) stopHubLink() {
	if d.hubLink == nil {
		return
	}
	d.hubLink.switchMu.Lock()
	defer d.hubLink.switchMu.Unlock()
	d.stopHubLinkLocked()
}

func (d *Daemon) stopHubLinkLocked() {
	d.hubLink.mu.Lock()
	cancel := d.hubLink.cancel
	done := d.hubLink.done
	d.hubLink.cancel = nil
	d.hubLink.done = nil
	d.hubLink.state = HubLinkDisabled
	d.hubLink.connectedSince = nil
	d.hubLink.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

func (d *Daemon) launchHubLinkSupervisorLocked(parent context.Context, cfg persistedHubLink) {
	if parent == nil {
		parent = context.Background()
	}
	supCtx, cancel := context.WithCancel(parent)
	done := make(chan struct{})

	d.hubLink.mu.Lock()
	d.hubLink.cfg = cfg
	d.hubLink.configured = true
	d.hubLink.state = HubLinkConnecting
	d.hubLink.lastError = ""
	d.hubLink.cancel = cancel
	d.hubLink.done = done
	d.hubLink.mu.Unlock()

	go func() {
		defer close(done)
		d.runHubLinkLoop(supCtx, cfg)
	}()
}

// HubLinkStatus returns the secret-free status snapshot of the Split Hub link.
func (d *Daemon) HubLinkStatus() HubLinkStatus {
	if d.hubLink == nil {
		return HubLinkStatus{State: HubLinkNotConfigured, Source: "none"}
	}
	d.hubLink.mu.Lock()
	defer d.hubLink.mu.Unlock()
	state := d.hubLink.state
	if !d.hubLink.configured && (state == "" || state == HubLinkDisabled) {
		state = HubLinkNotConfigured
	}
	source := d.hubLink.source
	if source == "" {
		if d.hubLink.configured {
			source = "override"
		} else {
			source = "none"
		}
	}
	st := HubLinkStatus{
		Configured:     d.hubLink.configured,
		Connected:      state == HubLinkConnected,
		State:          state,
		HubURL:         d.hubLink.cfg.HubURL,
		HubID:          d.hubLink.cfg.HubID,
		HubName:        d.hubLink.cfg.HubName,
		HostID:         d.hubLink.cfg.HostID,
		HostName:       d.hubLink.cfg.HostName,
		AccountID:      d.hubLink.cfg.AccountID,
		AllowComputer:  d.hubLink.cfg.AllowComputer,
		InsecureLAN:    d.hubLink.cfg.InsecureLAN,
		ConnectedSince: d.hubLink.connectedSince,
		LastError:      d.hubLink.lastError,
		ReconnectCount: d.hubLink.reconnects,
		Restarts:       d.hubLink.reconnects,
		Source:         source,
	}
	if st.HubID != "" {
		st.PrincipalID = "hub:" + st.HubID
	}
	return st
}

// ConfigureHubLink pairs this PC with a Hub using a one-time enrollment code
// (or updates settings on an already-paired Hub), persists hub-link.json and
// 0600 hub-link-cred.json, pins hub_id as the Split Hub principal, and starts
// live supervision immediately without restarting codebridged.
func (d *Daemon) ConfigureHubLink(ctx context.Context, req HubLinkConfigureRequest) (HubLinkStatus, error) {
	if d.hubLink == nil {
		return HubLinkStatus{}, errors.New("hub link not initialized")
	}
	rawURL := strings.TrimSpace(req.HubURL)
	if rawURL == "" {
		return d.HubLinkStatus(), errors.New("hub_url is required")
	}
	connectURL := normalizeHubConnectURL(rawURL)

	hostName := strings.TrimSpace(req.HostName)
	if hostName == "" {
		if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
			hostName = strings.TrimSpace(hn)
		} else {
			hostName = "codebridge-host"
		}
	}
	hostID := strings.TrimSpace(req.HostID)
	if hostID == "" {
		hostID = mcphub.NormalizeHostID(hostName)
	} else {
		hostID = mcphub.NormalizeHostID(hostID)
	}

	d.hubLink.switchMu.Lock()
	defer d.hubLink.switchMu.Unlock()

	code := strings.TrimSpace(req.EnrollmentCode)
	credPath := filepath.Join(d.cfg.DataDir, hubLinkCredFile)

	var nextCfg persistedHubLink
	if code != "" {
		okResp, err := performHubLinkEnrollment(ctx, connectURL, hostID, hostName, d.cfg.Version, code, req.InsecureLAN)
		if err != nil {
			return d.HubLinkStatus(), err
		}
		if err := savePersistedHubCred(credPath, persistedHubCred{
			HostID:           okResp.HostID,
			HubID:            okResp.HubID,
			DeviceCredential: okResp.DeviceCredential,
		}); err != nil {
			return d.HubLinkStatus(), fmt.Errorf("persist hub credential: %w", err)
		}
		nextCfg = persistedHubLink{
			HubURL:        connectURL,
			HubID:         okResp.HubID,
			HubName:       okResp.HubName,
			HostID:        okResp.HostID,
			HostName:      hostName,
			AccountID:     okResp.AccountID,
			CredFile:      credPath,
			AllowComputer: req.AllowComputer,
			InsecureLAN:   req.InsecureLAN,
		}
	} else {
		// Reconfigure existing paired hub (must already have valid cred file).
		cred, err := loadPersistedHubCred(credPath)
		if err != nil || strings.TrimSpace(cred.DeviceCredential) == "" {
			return d.HubLinkStatus(), errors.New("enrollment_code is required for initial hub pairing")
		}
		d.hubLink.mu.Lock()
		prev := d.hubLink.cfg
		d.hubLink.mu.Unlock()
		nextCfg = persistedHubLink{
			HubURL:        connectURL,
			HubID:         cred.HubID,
			HubName:       prev.HubName,
			HostID:        cred.HostID,
			HostName:      hostName,
			AccountID:     prev.AccountID,
			CredFile:      credPath,
			AllowComputer: req.AllowComputer,
			InsecureLAN:   req.InsecureLAN,
		}
	}

	if err := savePersistedHubLink(d.cfg.DataDir, nextCfg); err != nil {
		return d.HubLinkStatus(), fmt.Errorf("persist hub-link.json: %w", err)
	}

	d.stopHubLinkLocked()
	d.SetRemoteHubID(nextCfg.HubID)
	d.hubLink.mu.Lock()
	d.hubLink.source = "override"
	d.hubLink.mu.Unlock()

	d.tunnelMu.RLock()
	parent := d.runCtx
	d.tunnelMu.RUnlock()
	if parent == nil {
		parent = context.Background()
	}
	d.launchHubLinkSupervisorLocked(parent, nextCfg)
	return d.HubLinkStatus(), nil
}

// DisconnectHubLink stops the outbound Hub link, clears the Split Hub principal,
// and removes persisted hub-link.json and hub-link-cred.json files.
func (d *Daemon) DisconnectHubLink(_ context.Context) error {
	if d.hubLink == nil {
		return nil
	}
	d.hubLink.switchMu.Lock()
	defer d.hubLink.switchMu.Unlock()

	d.stopHubLinkLocked()
	d.SetRemoteHubID("")

	d.hubLink.mu.Lock()
	credFile := d.hubLink.cfg.CredFile
	d.hubLink.cfg = persistedHubLink{}
	d.hubLink.configured = false
	d.hubLink.source = "none"
	d.hubLink.state = HubLinkNotConfigured
	d.hubLink.lastError = ""
	d.hubLink.reconnects = 0
	d.hubLink.mu.Unlock()

	_ = os.Remove(filepath.Join(d.cfg.DataDir, hubLinkConfigFile))
	if credFile != "" {
		_ = os.Remove(credFile)
	} else {
		_ = os.Remove(filepath.Join(d.cfg.DataDir, hubLinkCredFile))
	}
	return nil
}

func performHubLinkEnrollment(ctx context.Context, connectURL, hostID, hostName, daemonVersion, code string, insecureLAN bool) (*mcphub.RegisterOKResponse, error) {
	enrollCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := mcphub.DialWebSocket(enrollCtx, connectURL, mcphub.WSDialOptions{
		AllowInsecureLAN: insecureLAN,
	})
	if err != nil {
		return nil, fmt.Errorf("connect hub %s: %w", connectURL, err)
	}
	defer conn.Close()

	if err := conn.WriteJSON(mcphub.LinkMessage{
		Type: mcphub.MsgTypeRegister,
		Register: &mcphub.RegisterRequest{
			HostID:         hostID,
			Name:           hostName,
			OS:             runtime.GOOS,
			Arch:           runtime.GOARCH,
			DaemonVersion:  daemonVersion,
			EnrollmentCode: code,
		},
	}); err != nil {
		return nil, fmt.Errorf("send hub enrollment: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var ack mcphub.LinkMessage
	if err := conn.ReadJSON(&ack); err != nil {
		return nil, fmt.Errorf("read hub enrollment response: %w", err)
	}
	if ack.Type != mcphub.MsgTypeRegisterOK || ack.RegisterOK == nil {
		errMsg := ack.Error
		if errMsg == "" {
			errMsg = "hub rejected enrollment"
		}
		return nil, errors.New(errMsg)
	}
	okResp := ack.RegisterOK
	if strings.TrimSpace(okResp.HubID) == "" || strings.TrimSpace(okResp.DeviceCredential) == "" {
		return nil, errors.New("hub enrollment response missing hub_id or device_credential")
	}
	return okResp, nil
}

// EnrollHubLinkOffline performs a one-time enrollment handshake for headless
// nodes (e.g., Linux ARM servers) and writes hub-link.json + 0600
// hub-link-cred.json into dataDir without requiring Host IPC. Never returns or
// logs the device_credential secret.
func EnrollHubLinkOffline(ctx context.Context, dataDir, daemonVersion string, req HubLinkConfigureRequest) (HubLinkStatus, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return HubLinkStatus{}, errors.New("data_dir is required")
	}
	rawURL := strings.TrimSpace(req.HubURL)
	if rawURL == "" {
		return HubLinkStatus{}, errors.New("hub_url is required")
	}
	code := strings.TrimSpace(req.EnrollmentCode)
	if code == "" {
		return HubLinkStatus{}, errors.New("enrollment_code is required")
	}
	connectURL := normalizeHubConnectURL(rawURL)

	hostName := strings.TrimSpace(req.HostName)
	if hostName == "" {
		if hn, err := os.Hostname(); err == nil && strings.TrimSpace(hn) != "" {
			hostName = strings.TrimSpace(hn)
		} else {
			hostName = "codebridge-host"
		}
	}
	hostID := strings.TrimSpace(req.HostID)
	if hostID == "" {
		hostID = mcphub.NormalizeHostID(hostName)
	} else {
		hostID = mcphub.NormalizeHostID(hostID)
	}

	okResp, err := performHubLinkEnrollment(ctx, connectURL, hostID, hostName, daemonVersion, code, req.InsecureLAN)
	if err != nil {
		return HubLinkStatus{}, err
	}

	credPath := filepath.Join(dataDir, hubLinkCredFile)
	if err := savePersistedHubCred(credPath, persistedHubCred{
		HostID:           okResp.HostID,
		HubID:            okResp.HubID,
		DeviceCredential: okResp.DeviceCredential,
	}); err != nil {
		return HubLinkStatus{}, fmt.Errorf("persist hub credential: %w", err)
	}
	cfg := persistedHubLink{
		HubURL:        connectURL,
		HubID:         okResp.HubID,
		HubName:       okResp.HubName,
		HostID:        okResp.HostID,
		HostName:      hostName,
		AccountID:     okResp.AccountID,
		CredFile:      credPath,
		AllowComputer: req.AllowComputer,
		InsecureLAN:   req.InsecureLAN,
	}
	if err := savePersistedHubLink(dataDir, cfg); err != nil {
		return HubLinkStatus{}, fmt.Errorf("persist hub-link.json: %w", err)
	}
	return statusFromPersistedHubLink(cfg), nil
}

// ReadHubLinkOfflineStatus reads persisted hub-link.json metadata from dataDir
// without exposing any credentials.
func ReadHubLinkOfflineStatus(dataDir string) (HubLinkStatus, error) {
	cfg, ok, err := loadPersistedHubLink(strings.TrimSpace(dataDir))
	if err != nil {
		return HubLinkStatus{}, err
	}
	if !ok {
		return HubLinkStatus{State: HubLinkNotConfigured, Source: "none"}, nil
	}
	return statusFromPersistedHubLink(cfg), nil
}

// DisconnectHubLinkOffline removes persisted hub-link.json and
// hub-link-cred.json from dataDir for headless nodes.
func DisconnectHubLinkOffline(dataDir string) error {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return errors.New("data_dir is required")
	}
	credPath := filepath.Join(dataDir, hubLinkCredFile)
	if cfg, ok, err := loadPersistedHubLink(dataDir); err == nil && ok && strings.TrimSpace(cfg.CredFile) != "" {
		credPath = cfg.CredFile
	}
	if err := os.Remove(filepath.Join(dataDir, hubLinkConfigFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(credPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func statusFromPersistedHubLink(cfg persistedHubLink) HubLinkStatus {
	st := HubLinkStatus{
		Configured:    true,
		Connected:     false,
		State:         HubLinkDisabled,
		HubURL:        cfg.HubURL,
		HubID:         cfg.HubID,
		HubName:       cfg.HubName,
		HostID:        cfg.HostID,
		HostName:      cfg.HostName,
		AccountID:     cfg.AccountID,
		AllowComputer: cfg.AllowComputer,
		InsecureLAN:   cfg.InsecureLAN,
		Source:        "override",
	}
	if st.HubID != "" {
		st.PrincipalID = "hub:" + st.HubID
	}
	return st
}

func (d *Daemon) runHubLinkLoop(ctx context.Context, cfg persistedHubLink) {
	backoff := hubLinkBackoffInit
	for {
		if ctx.Err() != nil {
			return
		}
		connectedAt := time.Now()
		err := d.runHubLinkSession(ctx, cfg)
		if ctx.Err() != nil {
			return
		}
		if time.Since(connectedAt) >= hubLinkStableResetAfter {
			backoff = hubLinkBackoffInit
		}
		d.hubLink.mu.Lock()
		d.hubLink.state = HubLinkError
		d.hubLink.connectedSince = nil
		d.hubLink.reconnects++
		if err != nil {
			d.hubLink.lastError = err.Error()
		}
		d.hubLink.mu.Unlock()

		d.log.Warn("hub link disconnected, reconnecting", "hub_url", cfg.HubURL, "backoff", backoff.String(), "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > hubLinkBackoffMax {
			backoff = hubLinkBackoffMax
		}
	}
}

func (d *Daemon) runHubLinkSession(ctx context.Context, cfg persistedHubLink) error {
	cred, err := loadPersistedHubCred(cfg.CredFile)
	if err != nil || strings.TrimSpace(cred.DeviceCredential) == "" {
		return fmt.Errorf("missing hub device credential: %w", err)
	}

	dialCtx, cancelDial := context.WithTimeout(ctx, 15*time.Second)
	conn, err := mcphub.DialWebSocket(dialCtx, cfg.HubURL, mcphub.WSDialOptions{
		AllowInsecureLAN: cfg.InsecureLAN,
	})
	cancelDial()
	if err != nil {
		return fmt.Errorf("dial hub: %w", err)
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	if err := conn.WriteJSON(mcphub.LinkMessage{
		Type: mcphub.MsgTypeRegister,
		Register: &mcphub.RegisterRequest{
			HostID:           cfg.HostID,
			Name:             cfg.HostName,
			OS:               runtime.GOOS,
			Arch:             runtime.GOARCH,
			DaemonVersion:    d.cfg.Version,
			DeviceCredential: cred.DeviceCredential,
		},
	}); err != nil {
		return fmt.Errorf("send register: %w", err)
	}

	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var ack mcphub.LinkMessage
	if err := conn.ReadJSON(&ack); err != nil {
		return fmt.Errorf("read register_ok: %w", err)
	}
	if ack.Type != mcphub.MsgTypeRegisterOK || ack.RegisterOK == nil {
		if ack.Error != "" {
			return errors.New(ack.Error)
		}
		return errors.New("hub rejected authentication")
	}

	// Security invariant: verify canonical pinned hub_id matches (fail closed if swapped).
	if cfg.HubID != "" && ack.RegisterOK.HubID != cfg.HubID {
		return fmt.Errorf("pinned hub_id mismatch: expected %q, got %q (re-pair explicitly to switch hubs)", cfg.HubID, ack.RegisterOK.HubID)
	}
	d.SetRemoteHubID(ack.RegisterOK.HubID)

	// Connect to local daemon mcp.sock with distinct SplitHubToken (Principal = hub:<hub_id>).
	localClient, closeHTTP, err := d.dialLocalSplitMCPSession(ctx)
	if err != nil {
		return fmt.Errorf("connect local mcp ingress: %w", err)
	}
	defer func() {
		_ = localClient.Close()
		closeHTTP()
	}()

	// Sync sanitized local tool catalog immediately.
	tools, err := listLocalSplitTools(ctx, localClient, cfg.AllowComputer)
	if err != nil {
		return fmt.Errorf("list local tools: %w", err)
	}
	if err := conn.WriteJSON(mcphub.LinkMessage{
		Type:  mcphub.MsgTypeCatalogSync,
		Tools: tools,
	}); err != nil {
		return fmt.Errorf("send catalog_sync: %w", err)
	}

	now := time.Now().UTC()
	d.hubLink.mu.Lock()
	d.hubLink.state = HubLinkConnected
	d.hubLink.connectedSince = &now
	d.hubLink.lastError = ""
	if ack.RegisterOK.HubName != "" {
		d.hubLink.cfg.HubName = ack.RegisterOK.HubName
	}
	if ack.RegisterOK.AccountID != "" {
		d.hubLink.cfg.AccountID = ack.RegisterOK.AccountID
	}
	d.hubLink.mu.Unlock()

	touch := func() { _ = conn.SetReadDeadline(time.Now().Add(hubLinkDeadTimeout)) }
	touch()
	conn.SetOnPong(func([]byte) { touch() })

	pingDone := make(chan struct{})
	defer close(pingDone)
	go func() {
		t := time.NewTicker(hubLinkPingInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pingDone:
				return
			case <-t.C:
				if err := conn.WritePing([]byte("pc")); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	var (
		inflightMu sync.Mutex
		inflight   = map[string]context.CancelFunc{}
	)
	defer func() {
		inflightMu.Lock()
		for _, cf := range inflight {
			cf()
		}
		inflightMu.Unlock()
	}()

	for {
		var msg mcphub.LinkMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return err
		}
		touch()

		switch msg.Type {
		case mcphub.MsgTypePing:
			_ = conn.WriteJSON(mcphub.LinkMessage{Type: mcphub.MsgTypePong})

		case mcphub.MsgTypeCancel:
			inflightMu.Lock()
			if cf, ok := inflight[msg.CallID]; ok {
				cf()
			}
			inflightMu.Unlock()

		case mcphub.MsgTypeListTools:
			callID := msg.CallID
			go func() {
				listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				ts, err := listLocalSplitTools(listCtx, localClient, cfg.AllowComputer)
				reply := mcphub.LinkMessage{Type: mcphub.MsgTypeListToolsReply, CallID: callID}
				if err != nil {
					reply.Error = err.Error()
				} else {
					reply.Tools = ts
				}
				_ = conn.WriteJSON(reply)
			}()

		case mcphub.MsgTypeCallTool:
			callMsg := msg
			go func() {
				if !compat.IsUniversalAllowedTool(&mcp.Tool{Name: callMsg.ToolName}, cfg.AllowComputer) {
					_ = conn.WriteJSON(mcphub.LinkMessage{
						Type:   mcphub.MsgTypeCallToolResult,
						CallID: callMsg.CallID,
						Error:  fmt.Sprintf("tool %q is not permitted on this hub link", callMsg.ToolName),
					})
					return
				}
				timeout := 2 * time.Minute
				if callMsg.TimeoutMS > 0 {
					timeout = time.Duration(callMsg.TimeoutMS) * time.Millisecond
				}
				callCtx, cf := context.WithTimeout(ctx, timeout)
				if callMsg.ClientName != "" {
					callCtx = mcphub.WithCallerClientName(callCtx, callMsg.ClientName)
				}
				inflightMu.Lock()
				inflight[callMsg.CallID] = cf
				inflightMu.Unlock()
				defer func() {
					cf()
					inflightMu.Lock()
					delete(inflight, callMsg.CallID)
					inflightMu.Unlock()
				}()

				res, err := localClient.CallTool(callCtx, &mcp.CallToolParams{
					Name:      callMsg.ToolName,
					Arguments: callMsg.Arguments,
				})
				reply := mcphub.LinkMessage{
					Type:   mcphub.MsgTypeCallToolResult,
					CallID: callMsg.CallID,
				}
				if err != nil {
					reply.Error = sanitizeBridgeErrorMessage(err.Error(), d.cfg.MCPSocket, d.SplitHubToken())
				} else {
					reply.Result = compat.SanitizeResult(res)
				}
				_ = conn.WriteJSON(reply)
			}()
		}
	}
}

func (d *Daemon) dialLocalSplitMCPSession(ctx context.Context) (*mcp.ClientSession, func(), error) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", d.cfg.MCPSocket)
		},
		DisableCompression: true,
		MaxIdleConns:       4,
	}
	httpClient := &http.Client{
		Transport: splitTokenTransport{
			base:  tr,
			token: d.SplitHubToken(),
		},
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "codebridged-hub-link", Version: d.cfg.Version}, nil)
	connCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sess, err := client.Connect(connCtx, &mcp.StreamableClientTransport{
		Endpoint:             "http://localhost/mcp",
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		tr.CloseIdleConnections()
		return nil, nil, err
	}
	return sess, tr.CloseIdleConnections, nil
}

type splitTokenTransport struct {
	base  http.RoundTripper
	token string
}

func (t splitTokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	cp := req.Clone(req.Context())
	cp.Header.Set("Authorization", "Bearer "+t.token)
	if clientName := mcphub.CallerClientNameFromContext(req.Context()); clientName != "" {
		cp.Header.Set(mcphub.HeaderClientName, clientName)
	}
	return t.base.RoundTrip(cp)
}

func listLocalSplitTools(ctx context.Context, sess *mcp.ClientSession, allowComputer bool) ([]*mcp.Tool, error) {
	var (
		all    []*mcp.Tool
		cursor string
	)
	for range 32 {
		res, err := sess.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, t := range res.Tools {
			if compat.IsUniversalAllowedTool(t, allowComputer) {
				all = append(all, compat.SanitizeTool(t, compat.ProfileUniversal))
			}
		}
		if res.NextCursor == "" {
			return all, nil
		}
		cursor = res.NextCursor
	}
	return nil, errors.New("local tools pagination exceeded cap")
}

func normalizeHubConnectURL(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/hub/v1/connect"
	}
	return u.String()
}

func loadPersistedHubLink(dataDir string) (persistedHubLink, bool, error) {
	if strings.TrimSpace(dataDir) == "" {
		return persistedHubLink{}, false, nil
	}
	b, err := os.ReadFile(filepath.Join(dataDir, hubLinkConfigFile))
	if errors.Is(err, os.ErrNotExist) {
		return persistedHubLink{}, false, nil
	}
	if err != nil {
		return persistedHubLink{}, false, err
	}
	var out persistedHubLink
	if err := json.Unmarshal(b, &out); err != nil {
		return persistedHubLink{}, false, err
	}
	if strings.TrimSpace(out.HubURL) == "" {
		return persistedHubLink{}, false, nil
	}
	return out, true, nil
}

func savePersistedHubLink(dataDir string, cfg persistedHubLink) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dataDir, hubLinkConfigFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadPersistedHubCred(path string) (persistedHubCred, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return persistedHubCred{}, err
	}
	var out persistedHubCred
	if err := json.Unmarshal(b, &out); err != nil {
		return persistedHubCred{}, err
	}
	return out, nil
}

func savePersistedHubCred(path string, cred persistedHubCred) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

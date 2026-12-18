package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Operator-switchable tunnel target.
//
// The LaunchAgent environment (CODEBRIDGE_TUNNEL_CONTROL_PLANE_TUNNEL_ID and
// CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE) is the bootstrap default. A
// durable per-user override written by an app-gesture (Host IPC method
// tunnel.configure) wins over it, so a switch survives every daemon restart.
//
// Why a daemon-owned file instead of rewriting the plist: DaemonInstaller
// regenerates ~/Library/LaunchAgents/com.codebridge.daemon.plist from scratch on
// every app-driven install/update, so any hand-added EnvironmentVariables entry
// would be dropped. The data directory is explicitly preserved across installs.
//
// Only two non-secret references live here: the tunnel identifier and the path
// of the 0600 key file. The key value is written by the app (or a human) and is
// never read, parsed or logged by the daemon; tunnel-client receives
// `--control-plane.api-key file:<path>` exactly as before.

const tunnelOverrideFilename = "tunnel.json"

// tunnelSources name where the effective tunnel target came from.
const (
	tunnelSourceNone     = "none"
	tunnelSourceLaunchd  = "launchd"
	tunnelSourceOverride = "override"
)

// tunnelOverride is the durable tunnel.json body.
type tunnelOverride struct {
	TunnelID   string `json:"tunnel_id"`
	APIKeyFile string `json:"api_key_file"`
	UpdatedMS  int64  `json:"updated_ms"`
}

func tunnelOverridePath(dataDir string) string {
	return filepath.Join(dataDir, tunnelOverrideFilename)
}

// loadTunnelOverride reads the durable override. A missing file is not an
// error; a malformed file is reported so the caller can log and fall back to
// the launchd environment instead of failing startup.
func loadTunnelOverride(dataDir string) (tunnelOverride, bool, error) {
	path := tunnelOverridePath(dataDir)
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return tunnelOverride{}, false, nil
	}
	if err != nil {
		return tunnelOverride{}, false, err
	}
	var ov tunnelOverride
	if err := json.Unmarshal(body, &ov); err != nil {
		return tunnelOverride{}, false, fmt.Errorf("parse %s: %w", path, err)
	}
	ov.TunnelID = strings.TrimSpace(ov.TunnelID)
	ov.APIKeyFile = strings.TrimSpace(ov.APIKeyFile)
	if err := validateTunnelID(ov.TunnelID); err != nil {
		return tunnelOverride{}, false, fmt.Errorf("%s: %w", path, err)
	}
	if err := validateTunnelAPIKeyFile(ov.APIKeyFile); err != nil {
		return tunnelOverride{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return ov, true, nil
}

// saveTunnelOverride writes the override atomically with 0600 permissions.
func saveTunnelOverride(dataDir string, ov tunnelOverride) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	ov.UpdatedMS = time.Now().UnixMilli()
	body, err := json.MarshalIndent(ov, "", "  ")
	if err != nil {
		return err
	}
	path := tunnelOverridePath(dataDir)
	tmp, err := os.CreateTemp(dataDir, ".tunnel-*.json")
	if err != nil {
		return err
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(staged, path)
}

// validateTunnelID refuses a value that cannot be a control-plane tunnel
// identifier. tunnel-client receives it as its own argv element, so this is a
// shape check, not a shell-escape check.
func validateTunnelID(id string) error {
	switch {
	case id == "":
		return errors.New("tunnel id must not be empty")
	case len(id) > 200:
		return errors.New("tunnel id is longer than 200 bytes")
	case strings.HasPrefix(id, "-"):
		return errors.New("tunnel id must not start with '-'")
	}
	for _, r := range id {
		if r <= ' ' || r == 0x7f {
			return fmt.Errorf("tunnel id contains whitespace or a control character (%q)", r)
		}
	}
	return nil
}

// validateTunnelAPIKeyFile enforces the key-file invariants the daemon already
// documents for the launchd path: an absolute regular file, owned by this user,
// mode 0600, non-empty and small. The value is never read.
func validateTunnelAPIKeyFile(path string) error {
	if path == "" {
		return errors.New("api key file must not be empty")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("api key file %q must be an absolute path", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("api key file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("api key file %q is not a regular file", path)
	}
	if errMsg := checkPrivateKeyModeAndOwner(info, false); errMsg != "" {
		return fmt.Errorf("api key file %q %s", path, errMsg)
	}
	if info.Size() == 0 {
		return fmt.Errorf("api key file %q is empty", path)
	}
	if info.Size() > 4096 {
		return fmt.Errorf("api key file %q is larger than 4096 bytes", path)
	}
	return nil
}

// tunnelStatusResult is the app-only read model for the tunnel section of the
// app UI (schema/hostipc/v1/tunnel.json). It carries the non-secret tunnel
// identifier and the key-file reference, never the key value.
type tunnelStatusResult struct {
	Configured bool   `json:"configured"`
	Supervised bool   `json:"supervised"`
	State      string `json:"state"`
	PID        int    `json:"pid,omitempty"`
	Restarts   int    `json:"restarts"`
	LastError  string `json:"last_error,omitempty"`
	TunnelID   string `json:"tunnel_id,omitempty"`
	APIKeyFile string `json:"api_key_file,omitempty"`
	Binary     string `json:"binary,omitempty"`
	// Source is "override" when the durable app-authored target is in effect,
	// "launchd" when the LaunchAgent environment is, "none" when neither sets a
	// tunnel identifier.
	Source string `json:"source"`
}

func (d *Daemon) tunnelStatus() tunnelStatusResult {
	h := d.tunnelHealth()
	id, keyFile, binary := d.tunnelTarget()
	return tunnelStatusResult{
		Configured: h.Configured,
		Supervised: h.Supervised,
		State:      h.State,
		PID:        h.PID,
		Restarts:   h.Restarts,
		LastError:  h.LastError,
		TunnelID:   id,
		APIKeyFile: keyFile,
		Binary:     binary,
		Source:     d.tunnelSourceName(),
	}
}

// tunnelTarget reports the effective non-secret tunnel target of the running
// supervisor.
func (d *Daemon) tunnelTarget() (tunnelID, apiKeyFile, binary string) {
	d.tunnelMu.RLock()
	sup := d.tunnel
	d.tunnelMu.RUnlock()
	if sup == nil {
		return "", "", ""
	}
	return sup.ControlPlaneTunnelID(), sup.APIKeyFilePath(), sup.Binary()
}

func (d *Daemon) tunnelSourceName() string {
	d.tunnelMu.RLock()
	defer d.tunnelMu.RUnlock()
	return d.tunnelSource
}

// switchTunnel replaces the tunnel-client child with one bound to a new
// control-plane tunnel. The daemon, the MCP ingress socket, the runtime store
// and the App connection are untouched: only the transport child restarts.
//
// Ordering: persist first (so a crash leaves the requested target in effect
// after launchd restarts the daemon), then swap the supervisor, then stop the
// old child and start the new one. Concurrent switches are serialized.
func (d *Daemon) switchTunnel(tunnelID, apiKeyFile string) (tunnelStatusResult, error) {
	tunnelID = strings.TrimSpace(tunnelID)
	apiKeyFile = strings.TrimSpace(apiKeyFile)
	if err := validateTunnelID(tunnelID); err != nil {
		return tunnelStatusResult{}, err
	}
	if err := validateTunnelAPIKeyFile(apiKeyFile); err != nil {
		return tunnelStatusResult{}, err
	}

	d.tunnelSwitchMu.Lock()
	defer d.tunnelSwitchMu.Unlock()

	if err := saveTunnelOverride(d.cfg.DataDir, tunnelOverride{TunnelID: tunnelID, APIKeyFile: apiKeyFile}); err != nil {
		return tunnelStatusResult{}, fmt.Errorf("persist tunnel override: %w", err)
	}

	cfg := d.cfg
	cfg.Tunnel.ControlPlaneTunnelID = tunnelID
	cfg.Tunnel.ControlPlaneAPIKeyFile = apiKeyFile

	d.tunnelMu.Lock()
	previous := d.tunnel
	next := NewTunnelSupervisor(cfg, d.token, d.log)
	d.tunnel = next
	d.tunnelSource = tunnelSourceOverride
	runCtx := d.runCtx
	d.tunnelMu.Unlock()

	if previous != nil {
		previous.Stop()
	}
	if runCtx != nil {
		next.Start(runCtx)
	}
	d.log.Info("tunnel target switched", "tunnel_id", tunnelID, "api_key_file", apiKeyFile,
		"source", tunnelSourceOverride)
	return d.tunnelStatus(), nil
}

// ReconnectTunnel cleanly restarts only the tunnel-client child process using
// its current effective configuration (without modifying tunnel.json or
// disturbing the daemon, MCP ingress socket, running tasks, or App IPC).
// Returns (status, true, nil) when a reconnect was triggered, or (status, false, nil)
// when the tunnel is disabled or unconfigured.
func (d *Daemon) ReconnectTunnel(reason string) (tunnelStatusResult, bool, error) {
	d.tunnelSwitchMu.Lock()
	defer d.tunnelSwitchMu.Unlock()

	d.tunnelMu.RLock()
	previous := d.tunnel
	runCtx := d.runCtx
	d.tunnelMu.RUnlock()

	if !d.cfg.Tunnel.Enabled || strings.TrimSpace(d.cfg.Tunnel.Binary) == "" {
		return d.tunnelStatus(), false, nil
	}

	cfg := d.cfg
	if previous != nil {
		if id := previous.ControlPlaneTunnelID(); id != "" {
			cfg.Tunnel.ControlPlaneTunnelID = id
		}
		if keyFile := previous.APIKeyFilePath(); keyFile != "" {
			cfg.Tunnel.ControlPlaneAPIKeyFile = keyFile
		}
	}

	next := NewTunnelSupervisor(cfg, d.token, d.log)
	d.tunnelMu.Lock()
	d.tunnel = next
	d.tunnelMu.Unlock()

	if previous != nil {
		previous.Stop()
	}
	if runCtx != nil {
		next.Start(runCtx)
	}
	d.log.Info("tunnel reconnected",
		"reason", normalizeReconnectReason(reason),
		"tunnel_id", cfg.Tunnel.ControlPlaneTunnelID)
	return d.tunnelStatus(), true, nil
}

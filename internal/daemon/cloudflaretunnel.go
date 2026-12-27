package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	cloudflareConfigFilename = "cloudflare-tunnel.json"
	cloudflareTokenFilename  = "cf-tunnel-token"

	CFModeQuick = "quick"
	CFModeNamed = "named"

	CFProtocolAuto  = "auto"
	CFProtocolHTTP2 = "http2"
	CFProtocolQUIC  = "quic"

	CFEdgeIPAuto = "auto"
	CFEdgeIPv4   = "4"
	CFEdgeIPv6   = "6"

	CFStateStopped       = "stopped"
	CFStateStarting      = "starting"
	CFStateRunning       = "running"
	CFStateWaitingForHub = "waiting_for_hub"
	CFStateBinaryMissing = "binary_missing"
	CFStateBackoff       = "backoff"
	CFStateFailed        = "failed"

	cfInitialBackoff           = 1 * time.Second
	cfMaxBackoff               = 30 * time.Second
	cfStableRunWindow          = 60 * time.Second
	cfNamedReadyDelay          = 1500 * time.Millisecond
	cfHealthCheckInterval      = 5 * time.Second
	cfStartupTimeout           = 30 * time.Second
	cfBackoffRecycleDelay      = 15 * time.Second
	cfPublicProbeWarmup        = 20 * time.Second
	cfPublicProbeInterval      = 45 * time.Second
	cfPublicProbeFailThreshold = 2
)

var (
	tryCloudflareURLPattern = regexp.MustCompile(`https://[a-z0-9][a-z0-9-]*\.trycloudflare\.com`)
	cfMetricsServerPattern  = regexp.MustCompile(`Starting metrics server on ((?:127\.0\.0\.1|localhost|\[::1\]):\d+)/metrics`)
	cfConnIndexPattern      = regexp.MustCompile(`\bconnIndex=(\d+)\b`)
	cfProtocolPattern       = regexp.MustCompile(`\b(?:protocol=|Initial protocol )(quic|http2)\b`)
	cfLocationPattern       = regexp.MustCompile(`\blocation=([a-z0-9]+)\b`)
)

type cfPublicProbeOutcome int

const (
	cfPublicProbeHealthy cfPublicProbeOutcome = iota
	cfPublicProbeInconclusive
	cfPublicProbeEdgeDown
)

// CloudflareTunnelConfig is the durable non-secret operator configuration
// stored at <data-dir>/cloudflare-tunnel.json (mode 0600).
//
// In "named" mode, TokenFile holds only the filesystem path to a 0600 file;
// the token plaintext never appears in this file, Host IPC payloads, or logs.
type CloudflareTunnelConfig struct {
	Enabled       bool   `json:"enabled"`
	Mode          string `json:"mode,omitempty"`            // "quick" | "named"
	PublicURL     string `json:"public_url,omitempty"`      // Permanent https:// URL in named mode
	TokenFile     string `json:"token_file,omitempty"`      // 0600 path to Cloudflare Tunnel token in named mode
	BinaryPath    string `json:"binary_path,omitempty"`     // Optional override for cloudflared binary
	Protocol      string `json:"protocol,omitempty"`        // "auto" | "http2" | "quic"
	EdgeIPVersion string `json:"edge_ip_version,omitempty"` // "auto" | "4" | "6"
	ProxyURL      string `json:"proxy_url,omitempty"`       // Optional http:// or socks5:// proxy (bridges cloudflared via HTTP/2 without TUN)
}

// CloudflareTunnelStatus is the secret-free status snapshot returned by
// Host IPC hub.cloudflare_status / hub.cloudflare_configure.
type CloudflareTunnelStatus struct {
	Enabled            bool     `json:"enabled"`
	Mode               string   `json:"mode"`
	State              string   `json:"state"`
	PID                int      `json:"pid,omitempty"`
	Restarts           int      `json:"restarts"`
	Binary             string   `json:"binary,omitempty"`
	BinaryFound        bool     `json:"binary_found"`
	TargetURL          string   `json:"target_url,omitempty"`
	PublicURL          string   `json:"public_url,omitempty"`
	DetectedURL        string   `json:"detected_url,omitempty"`
	EffectiveURL       string   `json:"effective_url,omitempty"`
	TokenFile          string   `json:"token_file,omitempty"`
	HasToken           bool     `json:"has_token"`
	ReadyConnections   int      `json:"ready_connections,omitempty"`
	Protocol           string   `json:"protocol,omitempty"`
	ConfiguredProtocol string   `json:"configured_protocol,omitempty"`
	EdgeIPVersion      string   `json:"edge_ip_version,omitempty"`
	ProxyURL           string   `json:"proxy_url,omitempty"`
	EdgeLocations      []string `json:"edge_locations,omitempty"`
	LastError          string   `json:"last_error,omitempty"`
	Source             string   `json:"source"`
}

type cloudflareTunnelRuntime struct {
	mu       sync.Mutex
	switchMu sync.Mutex

	cfg              CloudflareTunnelConfig
	source           string
	state            string
	restarts         int
	lastError        string
	targetURL        string
	detectedURL      string
	readyConnections int
	protocol         string
	edgeLocations    []string

	cmd       *exec.Cmd
	runCancel context.CancelFunc
	runDone   chan struct{}
	baseCtx   context.Context

	// Testability knobs (default to production constants when zero).
	stableRunWindow     time.Duration
	namedReadyDelay     time.Duration
	initialBackoff      time.Duration
	maxBackoff          time.Duration
	healthCheckInterval time.Duration
	startupTimeout      time.Duration
	backoffRecycleDelay time.Duration
	publicProbeWarmup   time.Duration
	publicProbeInterval time.Duration
	disablePublicProbe  bool
	publicHealthProbeFn func(ctx context.Context, publicURL, localTargetURL string) cfPublicProbeOutcome
	latencyProbeClient  *http.Client
}

func cloudflareConfigPath(dataDir string) string {
	return filepath.Join(dataDir, cloudflareConfigFilename)
}

func defaultCloudflareTokenPath(dataDir string) string {
	return filepath.Join(dataDir, "private", cloudflareTokenFilename)
}

func loadCloudflareTunnelConfig(dataDir string) (CloudflareTunnelConfig, bool, error) {
	if strings.TrimSpace(dataDir) == "" {
		return CloudflareTunnelConfig{Mode: CFModeQuick}, false, nil
	}
	b, err := os.ReadFile(cloudflareConfigPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return CloudflareTunnelConfig{Mode: CFModeQuick}, false, nil
	}
	if err != nil {
		return CloudflareTunnelConfig{Mode: CFModeQuick}, false, err
	}
	var cfg CloudflareTunnelConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return CloudflareTunnelConfig{Mode: CFModeQuick}, false, err
	}
	cfg.Mode = normalizeCFMode(cfg.Mode)
	cfg.PublicURL = normalizeCFPublicURL(cfg.PublicURL)
	cfg.TokenFile = strings.TrimSpace(cfg.TokenFile)
	cfg.BinaryPath = strings.TrimSpace(cfg.BinaryPath)
	cfg.Protocol = normalizeCFProtocol(cfg.Protocol)
	cfg.EdgeIPVersion = normalizeCFEdgeIPVersion(cfg.EdgeIPVersion)
	cfg.ProxyURL = normalizeCFProxyURL(cfg.ProxyURL)
	return cfg, true, nil
}

func saveCloudflareTunnelConfig(dataDir string, cfg CloudflareTunnelConfig) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := cloudflareConfigPath(dataDir)
	tmp, err := os.CreateTemp(dataDir, ".cloudflare-tunnel-*.json")
	if err != nil {
		return err
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	if _, err := tmp.Write(b); err != nil {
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

func normalizeCFMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CFModeNamed:
		return CFModeNamed
	default:
		return CFModeQuick
	}
}

func normalizeCFProtocol(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CFProtocolHTTP2:
		return CFProtocolHTTP2
	case CFProtocolQUIC:
		return CFProtocolQUIC
	default:
		return CFProtocolAuto
	}
}

func normalizeCFEdgeIPVersion(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case CFEdgeIPv4, "ipv4":
		return CFEdgeIPv4
	case CFEdgeIPv6, "ipv6":
		return CFEdgeIPv6
	default:
		return CFEdgeIPAuto
	}
}

func normalizeCFPublicURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func validateCFPublicURL(raw string) error {
	raw = normalizeCFPublicURL(raw)
	if raw == "" {
		return nil
	}
	if len(raw) > 512 || strings.ContainsAny(raw, "\x00\r\n\t ") {
		return errors.New("public_url must not contain whitespace or control characters")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || strings.TrimSpace(u.Host) == "" || u.User != nil {
		return errors.New("public_url must be a valid https:// URL without credentials")
	}
	return nil
}

func validateCFBinaryOverride(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("binary_path %q must be an absolute path", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("binary_path: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("binary_path %q is not a regular file", path)
	}
	if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		return fmt.Errorf("binary_path %q is not executable", path)
	}
	return nil
}

func cloudflaredInstallHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "brew install cloudflared"
	case "windows":
		return "winget install Cloudflare.cloudflared"
	default:
		return "https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/"
	}
}

// resolveCloudflaredBinary discovers cloudflared across explicit override,
// CodeBridge vendor directory, standard macOS/Linux/Windows package manager
// paths (critical because LaunchAgents/services often have minimal PATH), and PATH.
func resolveCloudflaredBinary(overridePath, dataDir string) (string, bool) {
	if p := strings.TrimSpace(overridePath); p != "" {
		if validateCFBinaryOverride(p) == nil {
			return p, true
		}
		return p, false
	}

	candidates := make([]string, 0, 10)
	if strings.TrimSpace(dataDir) != "" {
		name := "cloudflared"
		if runtime.GOOS == "windows" {
			name = "cloudflared.exe"
		}
		candidates = append(candidates,
			filepath.Join(dataDir, "vendor", "cloudflared", name),
			filepath.Join(dataDir, "bin", name),
		)
	}
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
			if strings.TrimSpace(base) != "" {
				candidates = append(candidates, filepath.Join(base, "cloudflared", "cloudflared.exe"))
			}
		}
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			candidates = append(candidates, filepath.Join(localApp, "Microsoft", "WinGet", "Links", "cloudflared.exe"))
		}
		candidates = append(candidates,
			`C:\Program Files (x86)\cloudflared\cloudflared.exe`,
			`C:\Program Files\cloudflared\cloudflared.exe`,
		)
	} else {
		candidates = append(candidates,
			"/opt/homebrew/bin/cloudflared",
			"/usr/local/bin/cloudflared",
			"/opt/local/bin/cloudflared",
			"/usr/bin/cloudflared",
		)
	}
	for _, cand := range candidates {
		if info, err := os.Stat(cand); err == nil && info.Mode().IsRegular() {
			if runtime.GOOS == "windows" || info.Mode()&0o111 != 0 {
				return cand, true
			}
		}
	}
	if found, err := exec.LookPath("cloudflared"); err == nil && found != "" {
		return found, true
	}
	return "", false
}

func loopbackTargetURL(effectiveAddr string) string {
	addr := strings.TrimSpace(effectiveAddr)
	if addr == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return ""
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func readCloudflareTokenFromFile(path string) (string, error) {
	if err := validateTunnelAPIKeyFile(path); err != nil {
		return "", fmt.Errorf("cloudflare token file: %w", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read cloudflare token file: %w", err)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", errors.New("cloudflare token file is empty")
	}
	if strings.ContainsAny(tok, "\x00\r\n") {
		return "", errors.New("cloudflare token must be a single line without control characters")
	}
	return tok, nil
}

func (d *Daemon) initCloudflareTunnelConfig() {
	cfg := CloudflareTunnelConfig{Mode: CFModeQuick}
	source := "none"
	if loaded, present, err := loadCloudflareTunnelConfig(d.cfg.DataDir); err != nil {
		d.log.Warn("cloudflare tunnel config ignored", "path", cloudflareConfigPath(d.cfg.DataDir), "error", err.Error())
	} else if present {
		cfg = loaded
		source = "override"
	}
	d.cfTunnel = &cloudflareTunnelRuntime{
		cfg:                 cfg,
		source:              source,
		state:               CFStateStopped,
		stableRunWindow:     cfStableRunWindow,
		namedReadyDelay:     cfNamedReadyDelay,
		initialBackoff:      cfInitialBackoff,
		maxBackoff:          cfMaxBackoff,
		healthCheckInterval: cfHealthCheckInterval,
		startupTimeout:      cfStartupTimeout,
		backoffRecycleDelay: cfBackoffRecycleDelay,
		publicProbeWarmup:   cfPublicProbeWarmup,
		publicProbeInterval: cfPublicProbeInterval,
	}
}

func (d *Daemon) startCloudflareTunnel(ctx context.Context) {
	if d.cfTunnel == nil {
		return
	}
	d.cfTunnel.switchMu.Lock()
	defer d.cfTunnel.switchMu.Unlock()

	d.cfTunnel.mu.Lock()
	d.cfTunnel.baseCtx = ctx
	d.cfTunnel.mu.Unlock()

	d.reconcileCloudflareTunnelLocked()
}

func (d *Daemon) stopCloudflareTunnel() {
	if d.cfTunnel == nil {
		return
	}
	d.cfTunnel.switchMu.Lock()
	defer d.cfTunnel.switchMu.Unlock()
	d.stopCloudflareTunnelChildLocked(CFStateStopped, "")
}

func (d *Daemon) syncCloudflareTunnelWithEmbeddedHub() {
	if d.cfTunnel == nil {
		return
	}
	d.cfTunnel.switchMu.Lock()
	defer d.cfTunnel.switchMu.Unlock()
	d.reconcileCloudflareTunnelLocked()
}

// CloudflareTunnelStatus returns the secret-free read model for the supervised
// Cloudflare Tunnel exposing the local Embedded HTTP MCP server.
func (d *Daemon) CloudflareTunnelStatus() CloudflareTunnelStatus {
	if d.cfTunnel == nil {
		bin, found := resolveCloudflaredBinary("", d.cfg.DataDir)
		return CloudflareTunnelStatus{
			Mode:        CFModeQuick,
			State:       CFStateStopped,
			Binary:      bin,
			BinaryFound: found,
			Source:      "none",
		}
	}
	d.cfTunnel.mu.Lock()
	defer d.cfTunnel.mu.Unlock()

	cfg := d.cfTunnel.cfg
	mode := normalizeCFMode(cfg.Mode)
	bin, found := resolveCloudflaredBinary(cfg.BinaryPath, d.cfg.DataDir)
	tokenFile := strings.TrimSpace(cfg.TokenFile)
	if tokenFile == "" && strings.TrimSpace(d.cfg.DataDir) != "" {
		cand := defaultCloudflareTokenPath(d.cfg.DataDir)
		if _, err := os.Stat(cand); err == nil {
			tokenFile = cand
		}
	}
	hasToken := tokenFile != "" && validateTunnelAPIKeyFile(tokenFile) == nil

	st := CloudflareTunnelStatus{
		Enabled:            cfg.Enabled,
		Mode:               mode,
		State:              d.cfTunnel.state,
		Restarts:           d.cfTunnel.restarts,
		Binary:             bin,
		BinaryFound:        found,
		TargetURL:          d.cfTunnel.targetURL,
		PublicURL:          cfg.PublicURL,
		DetectedURL:        d.cfTunnel.detectedURL,
		TokenFile:          tokenFile,
		HasToken:           hasToken,
		ReadyConnections:   d.cfTunnel.readyConnections,
		Protocol:           d.cfTunnel.protocol,
		ConfiguredProtocol: normalizeCFProtocol(cfg.Protocol),
		EdgeIPVersion:      normalizeCFEdgeIPVersion(cfg.EdgeIPVersion),
		ProxyURL:           cfg.ProxyURL,
		EdgeLocations:      append([]string(nil), d.cfTunnel.edgeLocations...),
		LastError:          d.cfTunnel.lastError,
		Source:             d.cfTunnel.source,
	}
	if d.cfTunnel.cmd != nil && d.cfTunnel.cmd.Process != nil {
		st.PID = d.cfTunnel.cmd.Process.Pid
	}
	if st.Enabled && st.State == CFStateRunning {
		if mode == CFModeQuick {
			st.EffectiveURL = st.DetectedURL
		} else {
			st.EffectiveURL = st.PublicURL
		}
	}
	return st
}

// activeCloudflarePublicURL returns the currently live https:// URL exposed by
// the supervised Cloudflare Tunnel (Quick trycloudflare.com or Named public_url),
// or "" when the tunnel is disabled or not yet running.
func (d *Daemon) activeCloudflarePublicURL() string {
	if d.cfTunnel == nil {
		return ""
	}
	d.cfTunnel.mu.Lock()
	defer d.cfTunnel.mu.Unlock()
	if !d.cfTunnel.cfg.Enabled {
		return ""
	}
	mode := normalizeCFMode(d.cfTunnel.cfg.Mode)
	var raw string
	switch mode {
	case CFModeQuick:
		if d.cfTunnel.state != CFStateRunning {
			return ""
		}
		raw = d.cfTunnel.detectedURL
	case CFModeNamed:
		if d.cfTunnel.state != CFStateRunning && d.cfTunnel.state != CFStateStarting {
			return ""
		}
		raw = d.cfTunnel.cfg.PublicURL
	}
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if strings.HasPrefix(raw, "https://") {
		return raw
	}
	return ""
}

// ConfigureCloudflareTunnel validates and persists non-secret Cloudflare Tunnel
// settings, then starts, restarts, or stops the supervised cloudflared child.
func (d *Daemon) ConfigureCloudflareTunnel(_ context.Context, req CloudflareTunnelConfig) (CloudflareTunnelStatus, error) {
	if d.cfTunnel == nil {
		return CloudflareTunnelStatus{}, errors.New("cloudflare tunnel runtime not initialized")
	}
	d.cfTunnel.switchMu.Lock()
	defer d.cfTunnel.switchMu.Unlock()

	rawMode := strings.ToLower(strings.TrimSpace(req.Mode))
	if rawMode != "" && rawMode != CFModeQuick && rawMode != CFModeNamed {
		return d.CloudflareTunnelStatus(), errors.New("mode must be quick or named")
	}
	mode := normalizeCFMode(rawMode)
	rawProto := strings.ToLower(strings.TrimSpace(req.Protocol))
	if rawProto != "" && rawProto != CFProtocolAuto && rawProto != CFProtocolHTTP2 && rawProto != CFProtocolQUIC {
		return d.CloudflareTunnelStatus(), errors.New("protocol must be auto, http2, or quic")
	}
	protocol := normalizeCFProtocol(rawProto)
	rawEdgeIP := strings.ToLower(strings.TrimSpace(req.EdgeIPVersion))
	if rawEdgeIP != "" && rawEdgeIP != CFEdgeIPAuto && rawEdgeIP != CFEdgeIPv4 && rawEdgeIP != CFEdgeIPv6 && rawEdgeIP != "ipv4" && rawEdgeIP != "ipv6" {
		return d.CloudflareTunnelStatus(), errors.New("edge_ip_version must be auto, 4, or 6")
	}
	edgeIPVersion := normalizeCFEdgeIPVersion(rawEdgeIP)
	proxyURL := normalizeCFProxyURL(req.ProxyURL)
	if err := validateCFProxyURL(proxyURL); err != nil {
		return d.CloudflareTunnelStatus(), err
	}
	pubURL := normalizeCFPublicURL(req.PublicURL)
	if err := validateCFPublicURL(pubURL); err != nil {
		return d.CloudflareTunnelStatus(), err
	}
	binOverride := strings.TrimSpace(req.BinaryPath)
	if binOverride != "" {
		if err := validateCFBinaryOverride(binOverride); err != nil {
			return d.CloudflareTunnelStatus(), err
		}
	}

	d.cfTunnel.mu.Lock()
	prevCfg := d.cfTunnel.cfg
	d.cfTunnel.mu.Unlock()

	tokenFile := strings.TrimSpace(req.TokenFile)
	if tokenFile == "" && mode == CFModeNamed {
		if strings.TrimSpace(prevCfg.TokenFile) != "" {
			tokenFile = strings.TrimSpace(prevCfg.TokenFile)
		} else if strings.TrimSpace(d.cfg.DataDir) != "" {
			tokenFile = defaultCloudflareTokenPath(d.cfg.DataDir)
		}
	}
	if req.Enabled {
		if _, found := resolveCloudflaredBinary(binOverride, d.cfg.DataDir); !found {
			return d.CloudflareTunnelStatus(), fmt.Errorf("cloudflared binary not found; install via: %s", cloudflaredInstallHint())
		}
		if mode == CFModeNamed {
			if _, err := readCloudflareTokenFromFile(tokenFile); err != nil {
				return d.CloudflareTunnelStatus(), err
			}
		}
	}

	next := CloudflareTunnelConfig{
		Enabled:       req.Enabled,
		Mode:          mode,
		PublicURL:     pubURL,
		TokenFile:     tokenFile,
		BinaryPath:    binOverride,
		Protocol:      protocol,
		EdgeIPVersion: edgeIPVersion,
		ProxyURL:      proxyURL,
	}
	if err := saveCloudflareTunnelConfig(d.cfg.DataDir, next); err != nil {
		return d.CloudflareTunnelStatus(), fmt.Errorf("persist cloudflare tunnel config: %w", err)
	}

	d.stopCloudflareTunnelChildLocked(CFStateStopped, "")

	d.cfTunnel.mu.Lock()
	d.cfTunnel.cfg = next
	d.cfTunnel.source = "override"
	d.cfTunnel.restarts = 0
	d.cfTunnel.lastError = ""
	d.cfTunnel.detectedURL = ""
	d.cfTunnel.readyConnections = 0
	d.cfTunnel.protocol = ""
	d.cfTunnel.edgeLocations = nil
	d.cfTunnel.mu.Unlock()

	d.reconcileCloudflareTunnelLocked()
	return d.CloudflareTunnelStatus(), nil
}

// reconcileCloudflareTunnelLocked ensures the supervised child matches the
// current configuration and Embedded HTTP MCP listener state. Caller must hold
// d.cfTunnel.switchMu.
func (d *Daemon) reconcileCloudflareTunnelLocked() {
	d.cfTunnel.mu.Lock()
	cfg := d.cfTunnel.cfg
	baseCtx := d.cfTunnel.baseCtx
	prevTarget := d.cfTunnel.targetURL
	runningLoop := d.cfTunnel.runCancel != nil
	d.cfTunnel.mu.Unlock()

	if !cfg.Enabled {
		d.stopCloudflareTunnelChildLocked(CFStateStopped, "")
		return
	}

	bin, found := resolveCloudflaredBinary(cfg.BinaryPath, d.cfg.DataDir)
	if !found {
		d.stopCloudflareTunnelChildLocked(CFStateBinaryMissing, fmt.Sprintf("cloudflared binary not found (install via: %s)", cloudflaredInstallHint()))
		return
	}

	emb := d.EmbeddedHubStatus()
	target := loopbackTargetURL(emb.EffectiveAddr)
	if !emb.Running || target == "" {
		d.stopCloudflareTunnelChildLocked(CFStateWaitingForHub, "waiting for Embedded HTTP MCP Server to start")
		return
	}

	if normalizeCFMode(cfg.Mode) == CFModeNamed {
		if _, err := readCloudflareTokenFromFile(cfg.TokenFile); err != nil {
			d.stopCloudflareTunnelChildLocked(CFStateFailed, err.Error())
			return
		}
	}

	if runningLoop && prevTarget == target {
		return
	}

	d.stopCloudflareTunnelChildLocked(CFStateStarting, "")

	if baseCtx == nil {
		baseCtx = context.Background()
	}
	runCtx, cancel := context.WithCancel(baseCtx)
	done := make(chan struct{})

	d.cfTunnel.mu.Lock()
	d.cfTunnel.targetURL = target
	d.cfTunnel.detectedURL = ""
	d.cfTunnel.readyConnections = 0
	d.cfTunnel.protocol = ""
	d.cfTunnel.edgeLocations = nil
	d.cfTunnel.state = CFStateStarting
	d.cfTunnel.lastError = ""
	d.cfTunnel.runCancel = cancel
	d.cfTunnel.runDone = done
	d.cfTunnel.mu.Unlock()

	go d.cloudflareLoop(runCtx, done, bin, cfg, target)
}

func (d *Daemon) stopCloudflareTunnelChildLocked(finalState, lastErr string) {
	d.cfTunnel.mu.Lock()
	cancel := d.cfTunnel.runCancel
	done := d.cfTunnel.runDone
	cmd := d.cfTunnel.cmd
	d.cfTunnel.runCancel = nil
	d.cfTunnel.runDone = nil
	d.cfTunnel.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		terminateProcessGroupGracefully(cmd.Process)
	}
	if done != nil {
		grace := d.cfg.ShutdownGrace
		if grace <= 0 || grace > 2*time.Second {
			grace = 2 * time.Second
		}
		select {
		case <-done:
		case <-time.After(grace):
			d.cfTunnel.mu.Lock()
			stillCmd := d.cfTunnel.cmd
			d.cfTunnel.mu.Unlock()
			if stillCmd != nil && stillCmd.Process != nil {
				killProcessGroup(stillCmd.Process)
			}
			select {
			case <-done:
			case <-time.After(1 * time.Second):
			}
		}
	}

	d.cfTunnel.mu.Lock()
	d.cfTunnel.cmd = nil
	d.cfTunnel.state = finalState
	d.cfTunnel.detectedURL = ""
	d.cfTunnel.readyConnections = 0
	d.cfTunnel.protocol = ""
	d.cfTunnel.edgeLocations = nil
	d.cfTunnel.lastError = lastErr
	if finalState == CFStateStopped || finalState == CFStateWaitingForHub {
		d.cfTunnel.targetURL = ""
	}
	d.cfTunnel.mu.Unlock()
}

func (d *Daemon) cloudflareLogPath() string {
	if logFile := strings.TrimSpace(d.cfg.LogFile); logFile != "" {
		return filepath.Join(filepath.Dir(logFile), "cloudflare-tunnel.log")
	}
	return ""
}

type cfChildRunState struct {
	mu                  sync.Mutex
	started             time.Time
	sawCloudflaredLogs  bool
	sawDisconnect       bool
	sawQUICFailure      bool
	everReady           bool
	becameRunningAt     time.Time
	unhealthySince      time.Time
	metricsAddr         string
	protocol            string
	registeredConns     map[int]bool
	connLocations       map[int]string
	probedReadyConns    int
	hasProbedReady      bool
	publicProbeFailures int
	lastPublicProbeAt   time.Time
	recycleReason       string
}

func (d *Daemon) cloudflareLoop(ctx context.Context, done chan struct{}, binary string, cfg CloudflareTunnelConfig, targetURL string) {
	defer close(done)

	var logWriter io.Writer
	if logPath := d.cloudflareLogPath(); logPath != "" {
		rw, err := NewRotatingLogWriter(logPath, DefaultRotatingLogMaxBytes)
		if err != nil {
			d.log.Warn("cloudflare tunnel log unavailable", "path", logPath, "error", err.Error())
		} else {
			logWriter = rw
			defer func() { _ = rw.Close() }()
		}
	}

	mode := normalizeCFMode(cfg.Mode)
	d.cfTunnel.mu.Lock()
	initialBackoff := d.cfTunnel.initialBackoff
	if initialBackoff <= 0 {
		initialBackoff = cfInitialBackoff
	}
	maxBackoff := d.cfTunnel.maxBackoff
	if maxBackoff <= 0 {
		maxBackoff = cfMaxBackoff
	}
	stableWindow := d.cfTunnel.stableRunWindow
	if stableWindow <= 0 {
		stableWindow = cfStableRunWindow
	}
	namedDelay := d.cfTunnel.namedReadyDelay
	if namedDelay <= 0 {
		namedDelay = cfNamedReadyDelay
	}
	healthCheckInterval := d.cfTunnel.healthCheckInterval
	if healthCheckInterval <= 0 {
		healthCheckInterval = cfHealthCheckInterval
	}
	startupTimeout := d.cfTunnel.startupTimeout
	if startupTimeout <= 0 {
		startupTimeout = cfStartupTimeout
	}
	backoffRecycleDelay := d.cfTunnel.backoffRecycleDelay
	if backoffRecycleDelay <= 0 {
		backoffRecycleDelay = cfBackoffRecycleDelay
	}
	publicProbeWarmup := d.cfTunnel.publicProbeWarmup
	if publicProbeWarmup <= 0 {
		publicProbeWarmup = cfPublicProbeWarmup
	}
	publicProbeInterval := d.cfTunnel.publicProbeInterval
	if publicProbeInterval <= 0 {
		publicProbeInterval = cfPublicProbeInterval
	}
	disablePublicProbe := d.cfTunnel.disablePublicProbe
	publicProbeFn := d.cfTunnel.publicHealthProbeFn
	d.cfTunnel.mu.Unlock()

	if publicProbeFn == nil && !disablePublicProbe {
		proxyForProbe := normalizeCFProxyURL(cfg.ProxyURL)
		publicProbeFn = func(probeCtx context.Context, publicURL, localTargetURL string) cfPublicProbeOutcome {
			return defaultCloudflarePublicHealthProbeWithProxy(probeCtx, publicURL, localTargetURL, proxyForProbe)
		}
	}

	configuredProto := normalizeCFProtocol(cfg.Protocol)
	configuredEdgeIP := normalizeCFEdgeIPVersion(cfg.EdgeIPVersion)
	configuredProxy := normalizeCFProxyURL(cfg.ProxyURL)

	backoff := initialBackoff
	consecutiveFailures := 0
	useHTTP2Fallback := false

	for {
		if ctx.Err() != nil {
			return
		}

		var (
			args           []string
			env            = filterEnvKeys(os.Environ(), "TUNNEL_TRANSPORT_PROTOCOL", "TUNNEL_EDGE_IP_VERSION", "TUNNEL_NO_PRECHECKS", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy")
			bridge         *cfEdgeProxyBridge
			effectiveProto string
		)

		baseArgs := []string{"tunnel", "--no-autoupdate"}
		if configuredProxy != "" {
			var bridgeErr error
			bridge, bridgeErr = startCFEdgeProxyBridge(ctx, configuredProxy, nil)
			if bridgeErr != nil {
				d.cfTunnel.mu.Lock()
				d.cfTunnel.restarts++
				d.cfTunnel.state = CFStateBackoff
				d.cfTunnel.readyConnections = 0
				d.cfTunnel.protocol = ""
				d.cfTunnel.edgeLocations = nil
				d.cfTunnel.lastError = bridgeErr.Error()
				d.cfTunnel.mu.Unlock()
				d.log.Warn("cloudflare proxy bridge start failed", "proxy", redactCFProxyURL(configuredProxy), "error", bridgeErr.Error())
				if !sleepCtx(ctx, backoff) {
					return
				}
				backoff = growBackoff(backoff, maxBackoff)
				continue
			}
			redactedProxy := redactCFProxyURL(configuredProxy)
			bridge.onDialError = func(dialErr error) {
				d.cfTunnel.mu.Lock()
				if d.cfTunnel.readyConnections == 0 && d.cfTunnel.state != CFStateStopped {
					d.cfTunnel.lastError = fmt.Sprintf("upstream proxy %s unreachable: %s", redactedProxy, dialErr.Error())
				}
				d.cfTunnel.mu.Unlock()
			}
			effectiveProto = CFProtocolHTTP2
			// Skip cloudflared's startup UDP/QUIC prechecks in proxy mode: the local
			// TCP bridge strictly tunnels HTTP/2, so UDP prechecks always fail and
			// otherwise add ~6-9s startup delay and warning spam. Passing via env
			// keeps backward compatibility with older cloudflared releases.
			env = append(env,
				"TUNNEL_TRANSPORT_PROTOCOL=http2",
				"TUNNEL_NO_PRECHECKS=true",
				"HTTP_PROXY="+configuredProxy,
				"HTTPS_PROXY="+configuredProxy,
				"ALL_PROXY="+configuredProxy,
				"NO_PROXY=127.0.0.1,localhost,::1",
				"http_proxy="+configuredProxy,
				"https_proxy="+configuredProxy,
				"all_proxy="+configuredProxy,
				"no_proxy=127.0.0.1,localhost,::1",
			)
			baseArgs = append(baseArgs, "--protocol", CFProtocolHTTP2)
			for _, edgeAddr := range bridge.EdgeAddrs() {
				baseArgs = append(baseArgs, "--edge", edgeAddr)
			}
		} else {
			switch {
			case configuredProto == CFProtocolHTTP2:
				effectiveProto = CFProtocolHTTP2
				env = append(env, "TUNNEL_TRANSPORT_PROTOCOL=http2")
				baseArgs = append(baseArgs, "--protocol", CFProtocolHTTP2)
			case configuredProto == CFProtocolQUIC:
				effectiveProto = CFProtocolQUIC
				env = append(env, "TUNNEL_TRANSPORT_PROTOCOL=quic")
				baseArgs = append(baseArgs, "--protocol", CFProtocolQUIC)
			case useHTTP2Fallback:
				effectiveProto = CFProtocolHTTP2
				env = append(env, "TUNNEL_TRANSPORT_PROTOCOL=http2")
				baseArgs = append(baseArgs, "--protocol", CFProtocolHTTP2)
			}
			if configuredEdgeIP == CFEdgeIPv4 || configuredEdgeIP == CFEdgeIPv6 {
				env = append(env, "TUNNEL_EDGE_IP_VERSION="+configuredEdgeIP)
				baseArgs = append(baseArgs, "--edge-ip-version", configuredEdgeIP)
			}
		}

		if mode == CFModeNamed {
			token, err := readCloudflareTokenFromFile(cfg.TokenFile)
			if err != nil {
				if bridge != nil {
					_ = bridge.Close()
				}
				d.cfTunnel.mu.Lock()
				d.cfTunnel.state = CFStateFailed
				d.cfTunnel.readyConnections = 0
				d.cfTunnel.protocol = ""
				d.cfTunnel.edgeLocations = nil
				d.cfTunnel.lastError = err.Error()
				d.cfTunnel.mu.Unlock()
				d.log.Error("cloudflare named tunnel token invalid", "error", err.Error())
				return
			}
			// Inject token strictly via child environment so argv/ps never expose it.
			env = append(env, "TUNNEL_TOKEN="+token)
			args = append(baseArgs, "run")
		} else {
			args = append(baseArgs, "--url", targetURL)
		}

		pr, pw, pipeErr := os.Pipe()
		if pipeErr != nil {
			if bridge != nil {
				_ = bridge.Close()
			}
			d.cfTunnel.mu.Lock()
			d.cfTunnel.state = CFStateBackoff
			d.cfTunnel.readyConnections = 0
			d.cfTunnel.lastError = pipeErr.Error()
			d.cfTunnel.mu.Unlock()
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = growBackoff(backoff, maxBackoff)
			continue
		}

		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = env
		cmd.Stdout = pw
		cmd.Stderr = pw
		configureIsolatedProcess(cmd)
		cmd.Cancel = func() error {
			terminateProcessGroupGracefully(cmd.Process)
			return nil
		}
		cmd.WaitDelay = 1500 * time.Millisecond

		transportLabel := effectiveProto
		if transportLabel == "" {
			transportLabel = CFProtocolAuto
		}
		d.log.Info("cloudflare tunnel starting",
			"mode", mode,
			"binary", binary,
			"target_url", targetURL,
			"transport", transportLabel,
			"edge_ip_version", configuredEdgeIP,
			"proxy", redactCFProxyURL(configuredProxy))
		if err := cmd.Start(); err != nil {
			_ = pw.Close()
			_ = pr.Close()
			if bridge != nil {
				_ = bridge.Close()
			}
			d.cfTunnel.mu.Lock()
			d.cfTunnel.restarts++
			d.cfTunnel.state = CFStateBackoff
			d.cfTunnel.readyConnections = 0
			d.cfTunnel.protocol = ""
			d.cfTunnel.edgeLocations = nil
			d.cfTunnel.lastError = err.Error()
			d.cfTunnel.mu.Unlock()
			d.log.Warn("cloudflare tunnel start failed", "mode", mode, "error", err.Error())
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = growBackoff(backoff, maxBackoff)
			continue
		}
		// Close parent's write end immediately so pr receives EOF as soon as the child exits.
		_ = pw.Close()

		started := time.Now()
		runState := &cfChildRunState{
			started:         started,
			registeredConns: make(map[int]bool, 4),
			connLocations:   make(map[int]string, 4),
		}
		if effectiveProto != "" {
			runState.protocol = effectiveProto
		}

		d.cfTunnel.mu.Lock()
		d.cfTunnel.cmd = cmd
		d.cfTunnel.state = CFStateStarting
		d.cfTunnel.detectedURL = ""
		d.cfTunnel.readyConnections = 0
		d.cfTunnel.protocol = runState.protocol
		d.cfTunnel.edgeLocations = nil
		d.cfTunnel.lastError = ""
		d.cfTunnel.mu.Unlock()

		runCtx, runCancel := context.WithCancel(ctx)
		var auxWG sync.WaitGroup
		var recycleOnce sync.Once

		triggerRecycle := func(myCmd *exec.Cmd, reason string, clearDetectedURL bool) {
			recycleOnce.Do(func() {
				runState.mu.Lock()
				runState.recycleReason = reason
				runState.mu.Unlock()

				d.cfTunnel.mu.Lock()
				if d.cfTunnel.cmd == myCmd {
					d.cfTunnel.state = CFStateBackoff
					d.cfTunnel.readyConnections = 0
					if clearDetectedURL {
						d.cfTunnel.detectedURL = ""
					}
					d.cfTunnel.lastError = reason
				}
				d.cfTunnel.mu.Unlock()

				d.log.Warn("cloudflare tunnel recycling child for automatic reconnect",
					"mode", mode,
					"reason", reason,
					"target_url", targetURL)

				auxWG.Add(1)
				go func(proc *os.Process) {
					defer auxWG.Done()
					if proc == nil {
						return
					}
					terminateProcessGroupGracefully(proc)
					if !sleepCtx(runCtx, 2500*time.Millisecond) {
						return
					}
					killProcessGroup(proc)
				}(myCmd.Process)
			})
		}

		if mode == CFModeNamed {
			// Fallback promotion ONLY for minimal/silent binaries that do not emit
			// real cloudflared startup logs; real cloudflared waits for an actual
			// "Registered tunnel connection" or /ready readyConnections > 0 so we
			// never falsely report Live while offline.
			auxWG.Add(1)
			go func(myCmd *exec.Cmd) {
				defer auxWG.Done()
				if !sleepCtx(runCtx, namedDelay) {
					return
				}
				runState.mu.Lock()
				hasRealLogs := runState.sawCloudflaredLogs || runState.sawDisconnect || runState.metricsAddr != ""
				runState.mu.Unlock()
				if hasRealLogs {
					return
				}
				promoted := false
				d.cfTunnel.mu.Lock()
				if d.cfTunnel.cmd == myCmd && d.cfTunnel.state == CFStateStarting {
					d.cfTunnel.state = CFStateRunning
					promoted = true
				}
				d.cfTunnel.mu.Unlock()
				if promoted {
					now := time.Now()
					runState.mu.Lock()
					runState.everReady = true
					if runState.becameRunningAt.IsZero() {
						runState.becameRunningAt = now
					}
					runState.unhealthySince = time.Time{}
					runState.mu.Unlock()
				}
			}(cmd)
		}

		// Active watchdog: polls cloudflared's local /ready endpoint, detects
		// stuck startup or prolonged disconnect, and optionally catches silent
		// Cloudflare edge 530/502 zombie tunnels while local hub is healthy.
		auxWG.Add(1)
		go func(myCmd *exec.Cmd) {
			defer auxWG.Done()
			ticker := time.NewTicker(healthCheckInterval)
			defer ticker.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
					now := time.Now()

					runState.mu.Lock()
					metricsAddr := runState.metricsAddr
					everReady := runState.everReady
					runState.mu.Unlock()

					if metricsAddr != "" {
						readyConns, ok, reachable := probeCloudflareReadyEndpoint(runCtx, metricsAddr)
						if reachable {
							if ok && readyConns > 0 {
								runState.mu.Lock()
								runState.hasProbedReady = true
								runState.probedReadyConns = readyConns
								runState.everReady = true
								if runState.becameRunningAt.IsZero() {
									runState.becameRunningAt = now
								}
								runState.unhealthySince = time.Time{}
								runState.mu.Unlock()

								d.cfTunnel.mu.Lock()
								if d.cfTunnel.cmd == myCmd {
									d.cfTunnel.state = CFStateRunning
									d.cfTunnel.readyConnections = readyConns
									d.cfTunnel.lastError = ""
								}
								d.cfTunnel.mu.Unlock()
							} else {
								runState.mu.Lock()
								runState.hasProbedReady = true
								runState.probedReadyConns = 0
								clear(runState.registeredConns)
								clear(runState.connLocations)
								wasEverReady := runState.everReady
								if wasEverReady && runState.unhealthySince.IsZero() {
									runState.unhealthySince = now
								}
								runState.mu.Unlock()

								if wasEverReady {
									d.cfTunnel.mu.Lock()
									if d.cfTunnel.cmd == myCmd && (d.cfTunnel.state == CFStateRunning || d.cfTunnel.state == CFStateBackoff) {
										d.cfTunnel.state = CFStateBackoff
										d.cfTunnel.readyConnections = 0
										d.cfTunnel.edgeLocations = nil
										if d.cfTunnel.lastError == "" {
											d.cfTunnel.lastError = "cloudflare tunnel lost all edge connections; auto-reconnecting"
										}
									}
									d.cfTunnel.mu.Unlock()
								}
							}
						}
					}

					runState.mu.Lock()
					everReady = runState.everReady
					becameRunningAt := runState.becameRunningAt
					unhealthySince := runState.unhealthySince
					lastPublicProbeAt := runState.lastPublicProbeAt
					runState.mu.Unlock()

					d.cfTunnel.mu.Lock()
					isCurrent := d.cfTunnel.cmd == myCmd
					cfState := d.cfTunnel.state
					effectiveURL := ""
					if cfState == CFStateRunning {
						if mode == CFModeQuick {
							effectiveURL = d.cfTunnel.detectedURL
						} else {
							effectiveURL = cfg.PublicURL
						}
					}
					d.cfTunnel.mu.Unlock()
					if !isCurrent {
						return
					}

					// 1. Stuck startup without ever registering an edge connection.
					if !everReady && startupTimeout > 0 && now.Sub(started) >= startupTimeout {
						triggerRecycle(myCmd, "cloudflare tunnel failed to connect within startup window; auto-reconnecting", mode == CFModeQuick)
						return
					}

					// 2. Prolonged disconnect / zero ready connections in backoff.
					if cfState == CFStateBackoff && !unhealthySince.IsZero() && backoffRecycleDelay > 0 && now.Sub(unhealthySince) >= backoffRecycleDelay {
						triggerRecycle(myCmd, "cloudflare tunnel remained disconnected; restarting cloudflared to reconnect", mode == CFModeQuick)
						return
					}

					// 3. Optional end-to-end Cloudflare edge zombie check (530 / 502 with Cloudflare header
					// while local origin /healthz is 200). Local client timeouts are ignored so proxy/GFW
					// never trigger false-positive restarts.
					if publicProbeFn != nil &&
						cfState == CFStateRunning &&
						everReady &&
						strings.HasPrefix(effectiveURL, "https://") &&
						!becameRunningAt.IsZero() &&
						now.Sub(becameRunningAt) >= publicProbeWarmup &&
						(lastPublicProbeAt.IsZero() || now.Sub(lastPublicProbeAt) >= publicProbeInterval) {
						runState.mu.Lock()
						runState.lastPublicProbeAt = now
						runState.mu.Unlock()

						outcome := publicProbeFn(runCtx, effectiveURL, targetURL)
						switch outcome {
						case cfPublicProbeHealthy:
							runState.mu.Lock()
							runState.publicProbeFailures = 0
							runState.mu.Unlock()
						case cfPublicProbeEdgeDown:
							runState.mu.Lock()
							runState.publicProbeFailures++
							fails := runState.publicProbeFailures
							runState.mu.Unlock()
							d.log.Warn("cloudflare public health probe detected edge error while local origin is healthy",
								"url", effectiveURL,
								"consecutive_failures", fails)
							if fails >= cfPublicProbeFailThreshold {
								triggerRecycle(myCmd, "cloudflare edge returned tunnel error while local hub is healthy; auto-reconnecting", mode == CFModeQuick)
								return
							}
						}
					}
				}
			}
		}(cmd)

		scanDone := make(chan struct{})
		var lastOutputLine string
		var lineMu sync.Mutex
		go func(myCmd *exec.Cmd) {
			defer close(scanDone)
			defer func() { _ = pr.Close() }()
			scanner := bufio.NewScanner(pr)
			scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
			for scanner.Scan() {
				line := scanner.Text()
				if logWriter != nil {
					_, _ = io.WriteString(logWriter, line+"\n")
				}
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					lineMu.Lock()
					lastOutputLine = trimmed
					lineMu.Unlock()
				}

				if isRealCloudflaredLogLine(line) {
					runState.mu.Lock()
					runState.sawCloudflaredLogs = true
					runState.mu.Unlock()
				}
				if m := cfMetricsServerPattern.FindStringSubmatch(line); len(m) == 2 {
					runState.mu.Lock()
					runState.sawCloudflaredLogs = true
					runState.metricsAddr = m[1]
					runState.mu.Unlock()
				}
				if m := cfProtocolPattern.FindStringSubmatch(line); len(m) == 2 {
					proto := m[1]
					runState.mu.Lock()
					runState.protocol = proto
					runState.mu.Unlock()
					d.cfTunnel.mu.Lock()
					if d.cfTunnel.cmd == myCmd {
						d.cfTunnel.protocol = proto
					}
					d.cfTunnel.mu.Unlock()
				}
				if isCloudflareQUICFailureLine(line) {
					runState.mu.Lock()
					runState.sawQUICFailure = true
					runState.mu.Unlock()
				}

				if mode == CFModeQuick {
					if m := tryCloudflareURLPattern.FindString(line); m != "" {
						now := time.Now()
						runState.mu.Lock()
						runState.everReady = true
						if runState.becameRunningAt.IsZero() {
							runState.becameRunningAt = now
						}
						runState.unhealthySince = time.Time{}
						runState.mu.Unlock()

						d.cfTunnel.mu.Lock()
						if d.cfTunnel.cmd == myCmd {
							changed := d.cfTunnel.detectedURL != m
							d.cfTunnel.detectedURL = m
							d.cfTunnel.state = CFStateRunning
							d.cfTunnel.lastError = ""
							d.cfTunnel.mu.Unlock()
							if changed {
								d.log.Info("cloudflare quick tunnel ready", "url", m, "target_url", targetURL)
							}
						} else {
							d.cfTunnel.mu.Unlock()
						}
						continue
					}
				}
				if strings.Contains(line, "Registered tunnel connection") {
					now := time.Now()
					idx, hasIdx := parseCloudflareConnIndex(line)
					loc := parseCloudflareLocation(line)
					runState.mu.Lock()
					if hasIdx {
						runState.registeredConns[idx] = true
						if loc != "" {
							runState.connLocations[idx] = loc
						}
					} else if loc != "" {
						runState.connLocations[-1] = loc
					}
					readyCount := len(runState.registeredConns)
					if runState.probedReadyConns > readyCount {
						readyCount = runState.probedReadyConns
					}
					if readyCount == 0 {
						readyCount = 1
					}
					locations := sortedUniqueLocations(runState.connLocations)
					runState.everReady = true
					if runState.becameRunningAt.IsZero() {
						runState.becameRunningAt = now
					}
					runState.unhealthySince = time.Time{}
					runState.publicProbeFailures = 0
					proto := runState.protocol
					runState.mu.Unlock()

					d.cfTunnel.mu.Lock()
					if d.cfTunnel.cmd == myCmd {
						d.cfTunnel.state = CFStateRunning
						d.cfTunnel.readyConnections = readyCount
						if proto != "" {
							d.cfTunnel.protocol = proto
						}
						if len(locations) > 0 {
							d.cfTunnel.edgeLocations = locations
						}
						d.cfTunnel.lastError = ""
					}
					d.cfTunnel.mu.Unlock()
					continue
				}
				if mode == CFModeQuick && isCloudflareQuickTunnelExpiredLine(line) {
					triggerRecycle(myCmd, "quick tunnel expired after network change; requesting a fresh tunnel", true)
					continue
				}
				if disconnectMsg, disconnected := classifyCloudflareDisconnectLine(line); disconnected {
					now := time.Now()
					isGlobalFatal := strings.Contains(strings.ToLower(line), "no more connections active")
					idx, hasIdx := parseCloudflareConnIndex(line)

					partialChurn := false
					remainingConns := 0
					runState.mu.Lock()
					runState.sawDisconnect = true
					if hasIdx && !isGlobalFatal && len(runState.registeredConns) > 0 {
						delete(runState.registeredConns, idx)
						delete(runState.connLocations, idx)
						if len(runState.registeredConns) > 0 {
							partialChurn = true
							remainingConns = len(runState.registeredConns)
						}
					}
					if !partialChurn {
						clear(runState.registeredConns)
						clear(runState.connLocations)
						runState.probedReadyConns = 0
						if runState.unhealthySince.IsZero() {
							runState.unhealthySince = now
						}
					}
					remainingLocations := sortedUniqueLocations(runState.connLocations)
					runState.mu.Unlock()

					if partialChurn {
						d.cfTunnel.mu.Lock()
						if d.cfTunnel.cmd == myCmd && d.cfTunnel.state == CFStateRunning {
							d.cfTunnel.readyConnections = remainingConns
							d.cfTunnel.edgeLocations = remainingLocations
						}
						d.cfTunnel.mu.Unlock()
						continue
					}

					d.cfTunnel.mu.Lock()
					if d.cfTunnel.cmd == myCmd && (d.cfTunnel.state == CFStateRunning || d.cfTunnel.state == CFStateStarting || d.cfTunnel.state == CFStateBackoff) {
						d.cfTunnel.state = CFStateBackoff
						d.cfTunnel.readyConnections = 0
						d.cfTunnel.edgeLocations = nil
						d.cfTunnel.lastError = disconnectMsg
					}
					d.cfTunnel.mu.Unlock()
				}
			}
		}(cmd)

		waitErr := cmd.Wait()
		runCancel()
		if cmd.Process != nil {
			killProcessGroup(cmd.Process)
		}
		if bridge != nil {
			_ = bridge.Close()
		}
		<-scanDone
		auxWG.Wait()

		endTime := time.Now()
		runState.mu.Lock()
		everReady := runState.everReady
		becameRunningAt := runState.becameRunningAt
		unhealthySince := runState.unhealthySince
		sawQUICFailure := runState.sawQUICFailure
		recycleReason := runState.recycleReason
		runState.mu.Unlock()

		var healthyFor time.Duration
		if everReady && !becameRunningAt.IsZero() {
			healthyEnd := endTime
			if !unhealthySince.IsZero() && unhealthySince.After(becameRunningAt) {
				healthyEnd = unhealthySince
			}
			healthyFor = healthyEnd.Sub(becameRunningAt)
		}

		d.cfTunnel.mu.Lock()
		if d.cfTunnel.cmd == cmd {
			d.cfTunnel.cmd = nil
		}
		d.cfTunnel.readyConnections = 0
		if healthyFor >= stableWindow {
			d.cfTunnel.restarts = 0
			backoff = initialBackoff
			consecutiveFailures = 0
			useHTTP2Fallback = false
		} else if everReady && consecutiveFailures == 0 {
			// First disconnect after a healthy connection recovers quickly.
			backoff = initialBackoff
			consecutiveFailures = 1
		} else {
			consecutiveFailures++
			if configuredProto == CFProtocolAuto && configuredProxy == "" {
				if sawQUICFailure && !useHTTP2Fallback {
					useHTTP2Fallback = true
					d.log.Info("cloudflare tunnel enabling HTTP/2 transport fallback after QUIC failure",
						"mode", mode,
						"consecutive_failures", consecutiveFailures)
				} else if useHTTP2Fallback && consecutiveFailures%2 == 0 {
					useHTTP2Fallback = false
					d.log.Info("cloudflare tunnel resetting transport protocol to auto for next retry",
						"mode", mode,
						"consecutive_failures", consecutiveFailures)
				}
			}
		}
		d.cfTunnel.mu.Unlock()

		if ctx.Err() != nil {
			return
		}

		lineMu.Lock()
		hint := lastOutputLine
		lineMu.Unlock()
		errMsg := recycleReason
		if errMsg == "" {
			errMsg = "cloudflared exited unexpectedly"
			if waitErr != nil {
				errMsg = waitErr.Error()
			}
			if hint != "" && !strings.Contains(strings.ToLower(hint), "token") {
				if len(hint) > 220 {
					hint = hint[:220]
				}
				errMsg = errMsg + ": " + hint
			}
		}

		d.cfTunnel.mu.Lock()
		d.cfTunnel.restarts++
		restarts := d.cfTunnel.restarts
		d.cfTunnel.state = CFStateBackoff
		d.cfTunnel.detectedURL = ""
		d.cfTunnel.readyConnections = 0
		d.cfTunnel.protocol = ""
		d.cfTunnel.edgeLocations = nil
		d.cfTunnel.lastError = errMsg
		d.cfTunnel.mu.Unlock()
		d.log.Warn("cloudflare tunnel exited; auto-reconnecting",
			"mode", mode,
			"restarts", restarts,
			"retry_in", backoff.String(),
			"error", errMsg)

		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = growBackoff(backoff, maxBackoff)
	}
}

// ReconnectCloudflareTunnel restarts only the supervised cloudflared child so
// stale QUIC/HTTP2 sockets or expired quick tunnels are replaced immediately
// (e.g. after switching Wi-Fi or waking from sleep).
func (d *Daemon) ReconnectCloudflareTunnel(_ context.Context, reason string) (CloudflareTunnelStatus, bool, error) {
	if d.cfTunnel == nil {
		return CloudflareTunnelStatus{Mode: CFModeQuick, State: CFStateStopped, Source: "none"}, false, nil
	}
	d.cfTunnel.switchMu.Lock()
	defer d.cfTunnel.switchMu.Unlock()

	d.cfTunnel.mu.Lock()
	enabled := d.cfTunnel.cfg.Enabled
	mode := normalizeCFMode(d.cfTunnel.cfg.Mode)
	d.cfTunnel.mu.Unlock()
	if !enabled {
		return d.CloudflareTunnelStatus(), false, nil
	}

	d.stopCloudflareTunnelChildLocked(CFStateStarting, "")
	d.cfTunnel.mu.Lock()
	d.cfTunnel.restarts = 0
	d.cfTunnel.lastError = ""
	d.cfTunnel.detectedURL = ""
	d.cfTunnel.readyConnections = 0
	d.cfTunnel.protocol = ""
	d.cfTunnel.edgeLocations = nil
	d.cfTunnel.mu.Unlock()
	d.reconcileCloudflareTunnelLocked()
	d.log.Info("cloudflare tunnel reconnected",
		"reason", normalizeReconnectReason(reason),
		"mode", mode)
	return d.CloudflareTunnelStatus(), true, nil
}

func filterEnvKeys(env []string, keys ...string) []string {
	drop := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		drop[k] = struct{}{}
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, shouldDrop := drop[name]; shouldDrop {
				continue
			}
		}
		out = append(out, entry)
	}
	return out
}

func parseCloudflareLocation(line string) string {
	m := cfLocationPattern.FindStringSubmatch(line)
	if len(m) != 2 {
		return ""
	}
	return strings.ToUpper(m[1])
}

func sortedUniqueLocations(m map[int]string) []string {
	if len(m) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(m))
	out := make([]string, 0, len(m))
	for _, loc := range m {
		if loc == "" {
			continue
		}
		if _, exists := seen[loc]; exists {
			continue
		}
		seen[loc] = struct{}{}
		out = append(out, loc)
	}
	sort.Strings(out)
	return out
}

func parseCloudflareConnIndex(line string) (int, bool) {
	m := cfConnIndexPattern.FindStringSubmatch(line)
	if len(m) != 2 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return n, true
}

func isRealCloudflaredLogLine(line string) bool {
	return strings.Contains(line, "Starting tunnel") ||
		strings.Contains(line, "Starting metrics server on ") ||
		strings.Contains(line, "Generated Connector ID:") ||
		strings.Contains(line, "Initial protocol ")
}

func isCloudflareQUICFailureLine(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "failed to dial a quic connection") ||
		strings.Contains(lower, "failed to serve quic connection") ||
		strings.Contains(lower, "failed to create new quic connection") ||
		strings.Contains(lower, "failed to dial to edge with quic") ||
		strings.Contains(lower, "quic connection failed")
}

func isCloudflareQuickTunnelExpiredLine(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "unauthorized: tunnel not found") ||
		(strings.Contains(lower, "register tunnel error") && strings.Contains(lower, "tunnel not found"))
}

func classifyCloudflareDisconnectLine(line string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(line))
	if lower == "" {
		return "", false
	}
	// Ignore harmless UDP prechecks and single proxied HTTP request cancellations.
	if strings.Contains(lower, "precheck") ||
		strings.Contains(lower, "udp connectivity") ||
		strings.Contains(lower, "canceled by remote") ||
		strings.Contains(lower, "incoming request ended abruptly") ||
		strings.Contains(lower, "request failed") {
		return "", false
	}
	switch {
	case strings.Contains(lower, "register tunnel error"):
		return "cloudflare edge rejected tunnel registration; reconnecting", true
	case strings.Contains(lower, "unregistered tunnel connection"):
		return "cloudflare tunnel connection unregistered; reconnecting", true
	case strings.Contains(lower, "failed to serve quic connection"):
		return "cloudflare QUIC connection dropped; reconnecting", true
	case strings.Contains(lower, "failed to dial a quic connection") ||
		strings.Contains(lower, "failed to create new quic connection") ||
		strings.Contains(lower, "failed to dial to edge") ||
		strings.Contains(lower, "failed to dial"):
		return "cloudflare edge dial failed; reconnecting", true
	case strings.Contains(lower, "connection terminated") || strings.Contains(lower, "no more connections active"):
		return "cloudflare tunnel connection terminated; reconnecting", true
	case strings.Contains(lower, "unable to establish connection") || strings.Contains(lower, "serve tunnel error"):
		return "cloudflare tunnel unable to reach edge; reconnecting", true
	case strings.Contains(lower, "failed to fetch tunnel configuration") || strings.Contains(lower, "failed to get tunnel"):
		return "cloudflare tunnel configuration fetch failed; reconnecting", true
	case strings.Contains(lower, "retrying connection in up to"):
		return "cloudflare tunnel reconnecting to edge", true
	case (strings.Contains(lower, "quic") || strings.Contains(lower, "edge")) &&
		(strings.Contains(lower, "handshake timeout") || strings.Contains(lower, "no recent network activity")):
		return "cloudflare edge connection timed out; reconnecting", true
	case strings.Contains(lower, "argotunnel.com") &&
		(strings.Contains(lower, "no such host") || strings.Contains(lower, "i/o timeout") || strings.Contains(lower, "server misbehaving")):
		return "cloudflare DNS resolution failed; reconnecting", true
	default:
		return "", false
	}
}

type cfReadyResponse struct {
	Status           int `json:"status"`
	ReadyConnections int `json:"readyConnections"`
}

// probeCloudflareReadyEndpoint queries cloudflared's local loopback /ready
// endpoint without using any HTTP proxy. Returns (readyConnections, ok, reachable).
func probeCloudflareReadyEndpoint(ctx context.Context, metricsAddr string) (int, bool, bool) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(metricsAddr))
	if err != nil {
		return 0, false, false
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return 0, false, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://"+metricsAddr+"/ready", nil)
	if err != nil {
		return 0, false, false
	}
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, false, false
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var parsed cfReadyResponse
	_ = json.Unmarshal(body, &parsed)
	if resp.StatusCode == http.StatusOK && parsed.ReadyConnections > 0 {
		return parsed.ReadyConnections, true, true
	}
	return parsed.ReadyConnections, false, true
}

// defaultCloudflarePublicHealthProbe verifies whether Cloudflare Edge is actively
// reporting a tunnel origin error (HTTP 530, or 502/503 with Cloudflare headers)
// while the local loopback hub origin responds HTTP 200. Local transport timeouts
// or DNS failures return cfPublicProbeInconclusive so proxy/firewall setups never
// trigger false-positive restarts.
func defaultCloudflarePublicHealthProbe(ctx context.Context, publicURL, localTargetURL string) cfPublicProbeOutcome {
	return defaultCloudflarePublicHealthProbeWithProxy(ctx, publicURL, localTargetURL, "")
}

func defaultCloudflarePublicHealthProbeWithProxy(ctx context.Context, publicURL, localTargetURL, proxyURL string) cfPublicProbeOutcome {
	localURL := strings.TrimRight(strings.TrimSpace(localTargetURL), "/")
	pubURL := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if localURL == "" || !strings.HasPrefix(pubURL, "https://") {
		return cfPublicProbeInconclusive
	}

	localCtx, localCancel := context.WithTimeout(ctx, 3*time.Second)
	defer localCancel()
	localReq, err := http.NewRequestWithContext(localCtx, http.MethodGet, localURL+"/healthz", nil)
	if err != nil {
		return cfPublicProbeInconclusive
	}
	localClient := &http.Client{
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	}
	localResp, err := localClient.Do(localReq)
	if err != nil {
		return cfPublicProbeInconclusive
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(localResp.Body, 4096))
	_ = localResp.Body.Close()
	if localResp.StatusCode != http.StatusOK {
		return cfPublicProbeInconclusive
	}

	pubCtx, pubCancel := context.WithTimeout(ctx, 8*time.Second)
	defer pubCancel()
	pubReq, err := http.NewRequestWithContext(pubCtx, http.MethodGet, pubURL+"/healthz", nil)
	if err != nil {
		return cfPublicProbeInconclusive
	}
	pubReq.Header.Set("User-Agent", "CodeBridge-Tunnel-Watchdog/1.0")
	pubTransport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DisableKeepAlives: true,
	}
	if normProxy := normalizeCFProxyURL(proxyURL); normProxy != "" {
		if parsed, parseErr := url.Parse(normProxy); parseErr == nil {
			switch strings.ToLower(parsed.Scheme) {
			case "http":
				pubTransport.Proxy = http.ProxyURL(parsed)
			case "socks5", "socks5h":
				pubTransport.Proxy = nil
				pubTransport.DialContext = func(dialCtx context.Context, _, addr string) (net.Conn, error) {
					return dialViaCFProxy(dialCtx, parsed, addr)
				}
			}
		}
	}
	pubClient := &http.Client{
		Transport: pubTransport,
	}
	pubResp, err := pubClient.Do(pubReq)
	if err != nil {
		return cfPublicProbeInconclusive
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(pubResp.Body, 4096))
	_ = pubResp.Body.Close()

	return classifyCloudflarePublicProbeResponse(pubResp.StatusCode, pubResp.Header)
}

func classifyCloudflarePublicProbeResponse(statusCode int, headers http.Header) cfPublicProbeOutcome {
	if statusCode >= 200 && statusCode < 500 {
		return cfPublicProbeHealthy
	}
	if statusCode == 530 {
		return cfPublicProbeEdgeDown
	}
	if statusCode == http.StatusBadGateway || statusCode == http.StatusServiceUnavailable {
		if headers.Get("Cf-Ray") != "" || strings.Contains(strings.ToLower(headers.Get("Server")), "cloudflare") {
			return cfPublicProbeEdgeDown
		}
	}
	return cfPublicProbeInconclusive
}

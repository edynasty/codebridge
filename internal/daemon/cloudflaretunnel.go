package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	cloudflareConfigFilename = "cloudflare-tunnel.json"
	cloudflareTokenFilename  = "cf-tunnel-token"

	CFModeQuick = "quick"
	CFModeNamed = "named"

	CFStateStopped       = "stopped"
	CFStateStarting      = "starting"
	CFStateRunning       = "running"
	CFStateWaitingForHub = "waiting_for_hub"
	CFStateBinaryMissing = "binary_missing"
	CFStateBackoff       = "backoff"
	CFStateFailed        = "failed"

	cfInitialBackoff  = 1 * time.Second
	cfMaxBackoff      = 30 * time.Second
	cfStableRunWindow = 60 * time.Second
	cfNamedReadyDelay = 1500 * time.Millisecond
)

var tryCloudflareURLPattern = regexp.MustCompile(`https://[a-z0-9][a-z0-9-]*\.trycloudflare\.com`)

// CloudflareTunnelConfig is the durable non-secret operator configuration
// stored at <data-dir>/cloudflare-tunnel.json (mode 0600).
//
// In "named" mode, TokenFile holds only the filesystem path to a 0600 file;
// the token plaintext never appears in this file, Host IPC payloads, or logs.
type CloudflareTunnelConfig struct {
	Enabled    bool   `json:"enabled"`
	Mode       string `json:"mode,omitempty"`        // "quick" | "named"
	PublicURL  string `json:"public_url,omitempty"`  // Permanent https:// URL in named mode
	TokenFile  string `json:"token_file,omitempty"`  // 0600 path to Cloudflare Tunnel token in named mode
	BinaryPath string `json:"binary_path,omitempty"` // Optional override for cloudflared binary
}

// CloudflareTunnelStatus is the secret-free status snapshot returned by
// Host IPC hub.cloudflare_status / hub.cloudflare_configure.
type CloudflareTunnelStatus struct {
	Enabled      bool   `json:"enabled"`
	Mode         string `json:"mode"`
	State        string `json:"state"`
	PID          int    `json:"pid,omitempty"`
	Restarts     int    `json:"restarts"`
	Binary       string `json:"binary,omitempty"`
	BinaryFound  bool   `json:"binary_found"`
	TargetURL    string `json:"target_url,omitempty"`
	PublicURL    string `json:"public_url,omitempty"`
	DetectedURL  string `json:"detected_url,omitempty"`
	EffectiveURL string `json:"effective_url,omitempty"`
	TokenFile    string `json:"token_file,omitempty"`
	HasToken     bool   `json:"has_token"`
	LastError    string `json:"last_error,omitempty"`
	Source       string `json:"source"`
}

type cloudflareTunnelRuntime struct {
	mu       sync.Mutex
	switchMu sync.Mutex

	cfg         CloudflareTunnelConfig
	source      string
	state       string
	restarts    int
	lastError   string
	targetURL   string
	detectedURL string

	cmd       *exec.Cmd
	runCancel context.CancelFunc
	runDone   chan struct{}
	baseCtx   context.Context

	// Testability knobs (default to production constants when zero).
	stableRunWindow time.Duration
	namedReadyDelay time.Duration
	initialBackoff  time.Duration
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

// resolveCloudflaredBinary discovers cloudflared across explicit override,
// CodeBridge vendor directory, standard macOS/Linux package manager paths
// (critical because LaunchAgents have minimal PATH without Homebrew), and PATH.
func resolveCloudflaredBinary(overridePath, dataDir string) (string, bool) {
	if p := strings.TrimSpace(overridePath); p != "" {
		if validateCFBinaryOverride(p) == nil {
			return p, true
		}
		return p, false
	}

	candidates := make([]string, 0, 8)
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
	if runtime.GOOS != "windows" {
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
		cfg:             cfg,
		source:          source,
		state:           CFStateStopped,
		stableRunWindow: cfStableRunWindow,
		namedReadyDelay: cfNamedReadyDelay,
		initialBackoff:  cfInitialBackoff,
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
		Enabled:     cfg.Enabled,
		Mode:        mode,
		State:       d.cfTunnel.state,
		Restarts:    d.cfTunnel.restarts,
		Binary:      bin,
		BinaryFound: found,
		TargetURL:   d.cfTunnel.targetURL,
		PublicURL:   cfg.PublicURL,
		DetectedURL: d.cfTunnel.detectedURL,
		TokenFile:   tokenFile,
		HasToken:    hasToken,
		LastError:   d.cfTunnel.lastError,
		Source:      d.cfTunnel.source,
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
			return d.CloudflareTunnelStatus(), errors.New("cloudflared binary not found; install with: brew install cloudflared")
		}
		if mode == CFModeNamed {
			if _, err := readCloudflareTokenFromFile(tokenFile); err != nil {
				return d.CloudflareTunnelStatus(), err
			}
		}
	}

	next := CloudflareTunnelConfig{
		Enabled:    req.Enabled,
		Mode:       mode,
		PublicURL:  pubURL,
		TokenFile:  tokenFile,
		BinaryPath: binOverride,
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
		d.stopCloudflareTunnelChildLocked(CFStateBinaryMissing, "cloudflared binary not found (install via: brew install cloudflared)")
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
	backoff := d.cfTunnel.initialBackoff
	if backoff <= 0 {
		backoff = cfInitialBackoff
	}
	stableWindow := d.cfTunnel.stableRunWindow
	if stableWindow <= 0 {
		stableWindow = cfStableRunWindow
	}
	namedDelay := d.cfTunnel.namedReadyDelay
	if namedDelay <= 0 {
		namedDelay = cfNamedReadyDelay
	}
	d.cfTunnel.mu.Unlock()

	for {
		if ctx.Err() != nil {
			return
		}

		var (
			args []string
			env  = os.Environ()
		)
		if mode == CFModeNamed {
			token, err := readCloudflareTokenFromFile(cfg.TokenFile)
			if err != nil {
				d.cfTunnel.mu.Lock()
				d.cfTunnel.state = CFStateFailed
				d.cfTunnel.lastError = err.Error()
				d.cfTunnel.mu.Unlock()
				d.log.Error("cloudflare named tunnel token invalid", "error", err.Error())
				return
			}
			// Inject token strictly via child environment so argv/ps never expose it.
			env = append(env, "TUNNEL_TOKEN="+token)
			args = []string{"tunnel", "--no-autoupdate", "run"}
		} else {
			args = []string{"tunnel", "--no-autoupdate", "--url", targetURL}
		}

		pr, pw, pipeErr := os.Pipe()
		if pipeErr != nil {
			d.cfTunnel.mu.Lock()
			d.cfTunnel.state = CFStateBackoff
			d.cfTunnel.lastError = pipeErr.Error()
			d.cfTunnel.mu.Unlock()
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = growBackoff(backoff, cfMaxBackoff)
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

		d.log.Info("cloudflare tunnel starting", "mode", mode, "binary", binary, "target_url", targetURL)
		if err := cmd.Start(); err != nil {
			_ = pw.Close()
			_ = pr.Close()
			d.cfTunnel.mu.Lock()
			d.cfTunnel.restarts++
			d.cfTunnel.state = CFStateBackoff
			d.cfTunnel.lastError = err.Error()
			d.cfTunnel.mu.Unlock()
			d.log.Warn("cloudflare tunnel start failed", "mode", mode, "error", err.Error())
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = growBackoff(backoff, cfMaxBackoff)
			continue
		}
		// Close parent's write end immediately so pr receives EOF as soon as the child exits.
		_ = pw.Close()

		d.cfTunnel.mu.Lock()
		d.cfTunnel.cmd = cmd
		d.cfTunnel.state = CFStateStarting
		d.cfTunnel.detectedURL = ""
		d.cfTunnel.lastError = ""
		d.cfTunnel.mu.Unlock()

		runCtx, runCancel := context.WithCancel(ctx)
		if mode == CFModeNamed {
			// Promote named tunnel to running once it stays alive past the initial connect window
			// (or earlier if cloudflared logs "Registered tunnel connection").
			go func(myCmd *exec.Cmd) {
				if !sleepCtx(runCtx, namedDelay) {
					return
				}
				d.cfTunnel.mu.Lock()
				if d.cfTunnel.cmd == myCmd && d.cfTunnel.state == CFStateStarting {
					d.cfTunnel.state = CFStateRunning
				}
				d.cfTunnel.mu.Unlock()
			}(cmd)
		}

		scanDone := make(chan struct{})
		var lastOutputLine string
		var lineMu sync.Mutex
		var recycleOnce sync.Once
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
				if mode == CFModeQuick {
					if m := tryCloudflareURLPattern.FindString(line); m != "" {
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
					d.cfTunnel.mu.Lock()
					if d.cfTunnel.cmd == myCmd {
						d.cfTunnel.state = CFStateRunning
						d.cfTunnel.lastError = ""
					}
					d.cfTunnel.mu.Unlock()
					continue
				}
				if mode == CFModeQuick && isCloudflareQuickTunnelExpiredLine(line) {
					d.cfTunnel.mu.Lock()
					if d.cfTunnel.cmd == myCmd {
						d.cfTunnel.state = CFStateBackoff
						d.cfTunnel.detectedURL = ""
						d.cfTunnel.lastError = "quick tunnel expired after network change; requesting a fresh tunnel"
					}
					d.cfTunnel.mu.Unlock()
					recycleOnce.Do(func() {
						d.log.Warn("cloudflare quick tunnel expired; recycling child for fresh tunnel", "target_url", targetURL)
						if myCmd.Process != nil {
							terminateProcessGroupGracefully(myCmd.Process)
						}
					})
					continue
				}
				if disconnectMsg, disconnected := classifyCloudflareDisconnectLine(line); disconnected {
					d.cfTunnel.mu.Lock()
					if d.cfTunnel.cmd == myCmd && (d.cfTunnel.state == CFStateRunning || d.cfTunnel.state == CFStateStarting || d.cfTunnel.state == CFStateBackoff) {
						d.cfTunnel.state = CFStateBackoff
						d.cfTunnel.lastError = disconnectMsg
					}
					d.cfTunnel.mu.Unlock()
				}
			}
		}(cmd)

		started := time.Now()
		waitErr := cmd.Wait()
		runCancel()
		if cmd.Process != nil {
			killProcessGroup(cmd.Process)
		}
		<-scanDone
		ranFor := time.Since(started)

		d.cfTunnel.mu.Lock()
		if d.cfTunnel.cmd == cmd {
			d.cfTunnel.cmd = nil
		}
		if ranFor >= stableWindow {
			d.cfTunnel.restarts = 0
			backoff = cfInitialBackoff
		}
		d.cfTunnel.mu.Unlock()

		if ctx.Err() != nil {
			return
		}

		lineMu.Lock()
		hint := lastOutputLine
		lineMu.Unlock()
		errMsg := "cloudflared exited unexpectedly"
		if waitErr != nil {
			errMsg = waitErr.Error()
		}
		if hint != "" && !strings.Contains(strings.ToLower(hint), "token") {
			if len(hint) > 220 {
				hint = hint[:220]
			}
			errMsg = errMsg + ": " + hint
		}

		d.cfTunnel.mu.Lock()
		d.cfTunnel.restarts++
		restarts := d.cfTunnel.restarts
		d.cfTunnel.state = CFStateBackoff
		d.cfTunnel.detectedURL = ""
		d.cfTunnel.lastError = errMsg
		d.cfTunnel.mu.Unlock()
		d.log.Warn("cloudflare tunnel exited; restarting", "mode", mode, "restarts", restarts, "error", errMsg)

		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = growBackoff(backoff, cfMaxBackoff)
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
	d.cfTunnel.mu.Unlock()
	d.reconcileCloudflareTunnelLocked()
	d.log.Info("cloudflare tunnel reconnected",
		"reason", normalizeReconnectReason(reason),
		"mode", mode)
	return d.CloudflareTunnelStatus(), true, nil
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
	case strings.Contains(lower, "failed to dial a quic connection") || strings.Contains(lower, "failed to dial"):
		return "cloudflare edge dial failed; reconnecting", true
	case strings.Contains(lower, "connection terminated") || strings.Contains(lower, "no more connections active"):
		return "cloudflare tunnel connection terminated; reconnecting", true
	case strings.Contains(lower, "retrying connection in up to"):
		return "cloudflare tunnel reconnecting to edge", true
	default:
		return "", false
	}
}

package daemon

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Tunnel states reported by host.health and the MCP health tool.
const (
	TunnelDisabled      = "disabled"
	TunnelNotConfigured = "not_configured"
	TunnelRunning       = "running"
	TunnelRestarting    = "restarting"
	TunnelFailed        = "failed"
	TunnelStopped       = "stopped"
)

// tunnelStableRunWindow is how long a tunnel-client child must stay up before
// its run counts as stable and the consecutive-restart counter is reset. A
// tunnel that runs for days with occasional restarts therefore never exhausts
// MaxRestarts, while a tight crash loop still does.
const tunnelStableRunWindow = 5 * time.Minute

// TunnelHealth is the read model for tunnel supervision.
type TunnelHealth struct {
	Configured   bool   `json:"configured"`
	Supervised   bool   `json:"supervised"`
	State        string `json:"state"`
	PID          int    `json:"pid,omitempty"`
	Restarts     int    `json:"restarts"`
	MaxRestarts  int    `json:"max_restarts,omitempty"`
	LastError    string `json:"last_error,omitempty"`
	Binary       string `json:"binary,omitempty"`
	ServerURL    string `json:"server_url,omitempty"`
	HealthSocket string `json:"health_socket,omitempty"`
	TokenEnv     string `json:"token_env,omitempty"`
	TokenFile    string `json:"token_file,omitempty"`
	// ControlPlaneConfigured is true when a control-plane tunnel id is set;
	// APIKeyFileConfigured is true when a key-file path reference is set.
	// Neither field ever carries a secret value.
	ControlPlaneConfigured bool `json:"control_plane_configured"`
	APIKeyFileConfigured   bool `json:"api_key_file_configured"`
}

// TunnelSupervisor owns the tunnel-client child process. The per-launch bearer
// secret is passed to the child through its environment only: it is never an
// argument and never appears in a log line.
type TunnelSupervisor struct {
	cfg   Config
	token string
	log   *slog.Logger

	mu       sync.Mutex
	cmd      *exec.Cmd
	state    string
	restarts int
	lastErr  string
	cancel   context.CancelFunc
	stopped  chan struct{}
	stopOnce sync.Once
	// stableRunWindow overrides tunnelStableRunWindow; tests set it small.
	stableRunWindow time.Duration
	// logMaxBytes overrides DefaultRotatingLogMaxBytes for tunnel.log; tests set it small.
	logMaxBytes int64
}

// NewTunnelSupervisor builds a supervisor for cfg.
func NewTunnelSupervisor(cfg Config, token string, log *slog.Logger) *TunnelSupervisor {
	return &TunnelSupervisor{cfg: cfg, token: token, log: log, state: TunnelDisabled,
		stopped: make(chan struct{}), stableRunWindow: tunnelStableRunWindow}
}

// ServerURL is the value passed to tunnel-client's --mcp.server-url: the
// daemon's Streamable HTTP MCP endpoint reached over a Unix socket. No TCP
// endpoint exists.
func (t *TunnelSupervisor) ServerURL() string {
	return "url=http://localhost/mcp,unix-socket=" + t.cfg.MCPSocket
}

// BuildArgs renders the tunnel-client argument vector. The flags live on the
// "run" subcommand upstream, so that is always argv[1].
func (t *TunnelSupervisor) BuildArgs() []string {
	args := make([]string, 0, 15)
	if sub := strings.TrimSpace(t.cfg.Tunnel.Subcommand); sub != "" {
		args = append(args, sub)
	}
	args = append(args,
		"--mcp.server-url", t.ServerURL(),
		"--health.unix-socket", t.cfg.Tunnel.HealthSocket,
	)
	if t.cfg.Tunnel.TokenEnv != "" {
		header := "Authorization: env:" + t.cfg.Tunnel.TokenEnv
		args = append(args,
			"--mcp.extra-headers", header,
			"--mcp.discovery-extra-headers", header,
		)
	}
	// The control-plane tunnel id is non-secret; the API key is passed as a
	// file reference only (file:<path>). The key value is never read by the
	// daemon and never appears in an argument or a log line.
	if id := strings.TrimSpace(t.cfg.Tunnel.ControlPlaneTunnelID); id != "" {
		args = append(args, "--control-plane.tunnel-id", id)
	}
	if file := strings.TrimSpace(t.cfg.Tunnel.ControlPlaneAPIKeyFile); file != "" {
		args = append(args, "--control-plane.api-key", "file:"+file)
	}
	args = append(args, t.cfg.Tunnel.ExtraArgs...)
	return args
}

// BuildEnv returns the child environment: the daemon's own plus the per-launch
// bearer secret. The value is "Bearer <secret>" because tunnel-client
// substitutes env references verbatim into the header value.
func (t *TunnelSupervisor) BuildEnv() []string {
	env := os.Environ()
	if t.cfg.Tunnel.TokenEnv != "" && t.token != "" {
		env = append(env, t.cfg.Tunnel.TokenEnv+"=Bearer "+t.token)
	}
	return env
}

// Start launches the supervision loop. It never blocks.
func (t *TunnelSupervisor) Start(ctx context.Context) {
	t.mu.Lock()
	switch {
	case !t.cfg.Tunnel.Enabled:
		t.state = TunnelDisabled
		t.mu.Unlock()
		t.log.Info("tunnel supervisor disabled")
		return
	case t.cfg.Tunnel.Binary == "":
		t.state = TunnelNotConfigured
		t.lastErr = "tunnel binary not configured"
		t.mu.Unlock()
		t.log.Warn("tunnel supervisor not configured: no -tunnel-binary; MCP ingress still serves the socket",
			"mcp_socket", t.cfg.MCPSocket)
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	t.cancel = cancel
	t.state = TunnelRestarting
	t.mu.Unlock()
	go t.loop(runCtx)
}

func (t *TunnelSupervisor) tunnelLogPath() string {
	if logFile := strings.TrimSpace(t.cfg.LogFile); logFile != "" {
		return filepath.Join(filepath.Dir(logFile), "tunnel.log")
	}
	return ""
}

func (t *TunnelSupervisor) loop(ctx context.Context) {
	defer close(t.stopped)
	var childOutput io.Writer = os.Stderr
	if logPath := t.tunnelLogPath(); logPath != "" {
		rw, err := NewRotatingLogWriter(logPath, t.logMaxBytes)
		if err != nil {
			t.log.Warn("tunnel log file unavailable; falling back to stderr", "path", logPath, "error", err.Error())
		} else {
			childOutput = rw
			defer func() { _ = rw.Close() }()
		}
	}
	backoff := t.cfg.Tunnel.RestartBackoff
	if backoff <= 0 {
		backoff = 2 * time.Second
	}
	maxBackoff := t.cfg.Tunnel.RestartBackoffMax
	if maxBackoff <= 0 {
		maxBackoff = 60 * time.Second
	}
	for {
		if ctx.Err() != nil {
			t.setState(TunnelStopped, 0, "supervisor stopped")
			return
		}
		args := t.BuildArgs()
		cmd := exec.CommandContext(ctx, t.cfg.Tunnel.Binary, args...)
		cmd.Env = t.BuildEnv()
		cmd.Stdout = childOutput
		cmd.Stderr = childOutput
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		// The bearer secret is passed through the environment; arguments and
		// log lines never contain it.
		t.log.Info("tunnel starting", "binary", t.cfg.Tunnel.Binary,
			"subcommand", t.cfg.Tunnel.Subcommand, "server_url", t.ServerURL(),
			"health_socket", t.cfg.Tunnel.HealthSocket, "token_env", t.cfg.Tunnel.TokenEnv)
		if err := cmd.Start(); err != nil {
			t.mu.Lock()
			t.restarts++
			t.lastErr = err.Error()
			restarts := t.restarts
			t.mu.Unlock()
			t.log.Error("tunnel start failed", "error", err.Error(), "restarts", restarts)
			if t.cfg.Tunnel.MaxRestarts > 0 && restarts >= t.cfg.Tunnel.MaxRestarts {
				t.setState(TunnelFailed, 0, err.Error())
				return
			}
			t.setState(TunnelRestarting, 0, err.Error())
			if !sleepCtx(ctx, backoff) {
				t.setState(TunnelStopped, 0, "supervisor stopped")
				return
			}
			backoff = growBackoff(backoff, maxBackoff)
			continue
		}
		t.mu.Lock()
		t.cmd = cmd
		t.state = TunnelRunning
		pid := cmd.Process.Pid
		t.lastErr = ""
		t.mu.Unlock()
		t.log.Info("tunnel running", "pid", pid)
		started := time.Now()

		err := cmd.Wait()
		ranFor := time.Since(started)
		t.mu.Lock()
		t.cmd = nil
		// A child that stayed up for the stable-run window resets the
		// consecutive-restart counter: a tunnel that crashes once a day must
		// not exhaust MaxRestarts over days, while a tight crash loop still
		// accumulates restarts and goes failed.
		if t.stableRunWindow > 0 && ranFor >= t.stableRunWindow {
			t.restarts = 0
		}
		t.mu.Unlock()
		if ctx.Err() != nil {
			t.setState(TunnelStopped, 0, "supervisor stopped")
			return
		}
		t.mu.Lock()
		t.restarts++
		restarts := t.restarts
		if err != nil {
			t.lastErr = err.Error()
		} else {
			t.lastErr = "tunnel exited with status 0"
		}
		lastErr := t.lastErr
		t.mu.Unlock()
		t.log.Warn("tunnel exited", "restarts", restarts, "error", lastErr)
		if t.cfg.Tunnel.MaxRestarts > 0 && restarts >= t.cfg.Tunnel.MaxRestarts {
			t.setState(TunnelFailed, 0, lastErr)
			return
		}
		t.setState(TunnelRestarting, 0, lastErr)
		if !sleepCtx(ctx, backoff) {
			t.setState(TunnelStopped, 0, "supervisor stopped")
			return
		}
		backoff = growBackoff(backoff, maxBackoff)
	}
}

// Stop terminates the child (SIGTERM, then SIGKILL after the shutdown grace).
func (t *TunnelSupervisor) Stop() {
	t.stopOnce.Do(func() {
		t.mu.Lock()
		cancel := t.cancel
		cmd := t.cmd
		enabled := t.cfg.Tunnel.Enabled && t.cfg.Tunnel.Binary != ""
		t.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			deadline := time.Now().Add(t.cfg.ShutdownGrace)
			for time.Now().Before(deadline) {
				t.mu.Lock()
				done := t.cmd == nil
				t.mu.Unlock()
				if done {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.mu.Lock()
			stillRunning := t.cmd != nil
			t.mu.Unlock()
			if stillRunning {
				_ = cmd.Process.Kill()
			}
		}
		if !enabled {
			return
		}
		select {
		case <-t.stopped:
		case <-time.After(t.cfg.ShutdownGrace):
		}
	})
}

func (t *TunnelSupervisor) setState(state string, pid int, lastErr string) {
	t.mu.Lock()
	t.state = state
	if lastErr != "" {
		t.lastErr = lastErr
	}
	if pid > 0 && t.cmd != nil {
		t.cmd.Process.Pid = pid
	}
	t.mu.Unlock()
}

// Health reports the current supervision state.
func (t *TunnelSupervisor) Health() TunnelHealth {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := TunnelHealth{
		Configured:             t.cfg.Tunnel.Enabled && t.cfg.Tunnel.Binary != "",
		Supervised:             t.cancel != nil,
		State:                  t.state,
		Restarts:               t.restarts,
		MaxRestarts:            t.cfg.Tunnel.MaxRestarts,
		LastError:              t.lastErr,
		Binary:                 t.cfg.Tunnel.Binary,
		ServerURL:              t.ServerURL(),
		HealthSocket:           t.cfg.Tunnel.HealthSocket,
		TokenEnv:               t.cfg.Tunnel.TokenEnv,
		TokenFile:              t.cfg.Tunnel.TokenFile,
		ControlPlaneConfigured: strings.TrimSpace(t.cfg.Tunnel.ControlPlaneTunnelID) != "",
		APIKeyFileConfigured:   strings.TrimSpace(t.cfg.Tunnel.ControlPlaneAPIKeyFile) != "",
	}
	if t.cmd != nil && t.cmd.Process != nil {
		h.PID = t.cmd.Process.Pid
	}
	return h
}

// Token returns the per-launch bearer secret. Callers must never log it.
func (t *TunnelSupervisor) Token() string { return t.token }

// ControlPlaneTunnelID returns the non-secret control-plane tunnel identifier
// this supervisor was built with. It is safe to display; the API key is not
// reachable through this type at all (only the file reference is).
func (t *TunnelSupervisor) ControlPlaneTunnelID() string {
	return strings.TrimSpace(t.cfg.Tunnel.ControlPlaneTunnelID)
}

// APIKeyFilePath returns the path reference passed to tunnel-client as
// --control-plane.api-key file:<path>. Never the key value.
func (t *TunnelSupervisor) APIKeyFilePath() string {
	return strings.TrimSpace(t.cfg.Tunnel.ControlPlaneAPIKeyFile)
}

// Binary reports the configured tunnel-client executable (empty when the
// prerequisite is absent).
func (t *TunnelSupervisor) Binary() string { return t.cfg.Tunnel.Binary }

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func growBackoff(current, max time.Duration) time.Duration {
	next := current * 2
	if next > max {
		return max
	}
	return next
}

package daemon

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

// writeFakeTunnel writes an executable shell script standing in for
// tunnel-client. The supervisor ignores argument semantics, so the script only
// has to sleep or exit.
func writeFakeTunnel(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX /bin/sh fake tunnel script fixture is Unix-only")
	}
	path := filepath.Join(t.TempDir(), "fake-tunnel.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write fake tunnel: %v", err)
	}
	return path
}

// TestTunnelArgsControlPlanePresenceOnly verifies the control-plane argument
// shape: the non-secret tunnel id and a file: reference for the API key. The
// key value itself is never passed (only its path).
func TestTunnelArgsControlPlanePresenceOnly(t *testing.T) {
	cfg := testConfig(t)
	cfg.Tunnel.ControlPlaneTunnelID = "tun_abc123"
	cfg.Tunnel.ControlPlaneAPIKeyFile = "/tmp/cb/run/control-plane.key"
	sup := NewTunnelSupervisor(cfg, "", testLogger())

	joined := strings.Join(sup.BuildArgs(), " ")
	if !strings.Contains(joined, "--control-plane.tunnel-id tun_abc123") {
		t.Fatalf("args %q missing the control-plane tunnel id", joined)
	}
	if !strings.Contains(joined, "--control-plane.api-key file:/tmp/cb/run/control-plane.key") {
		t.Fatalf("args %q missing the control-plane api-key file reference", joined)
	}

	h := sup.Health()
	if !h.ControlPlaneConfigured || !h.APIKeyFileConfigured {
		t.Fatalf("health = %+v, want both control-plane presence flags set", h)
	}

	// Unset: neither flag is rendered.
	plain := NewTunnelSupervisor(testConfig(t), "", testLogger())
	if got := strings.Join(plain.BuildArgs(), " "); strings.Contains(got, "control-plane") {
		t.Fatalf("args %q must omit the control plane when unconfigured", got)
	}
	if h := plain.Health(); h.ControlPlaneConfigured || h.APIKeyFileConfigured {
		t.Fatalf("health = %+v, want control-plane presence flags clear", h)
	}
}

// TestControlPlaneKeyFileValidation covers the doctor-time rule: a configured
// key file must exist as a readable 0600 regular file, and its content is never
// echoed in the status.
func TestControlPlaneKeyFileValidation(t *testing.T) {
	dir := t.TempDir()
	cfg := testConfig(t)

	good := filepath.Join(dir, "good.key")
	if err := os.WriteFile(good, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("write good key: %v", err)
	}
	cfg.Tunnel.ControlPlaneAPIKeyFile = good
	st := cfg.ControlPlaneKeyFile()
	if !st.Configured || !st.Exists || !st.OK || (runtime.GOOS != "windows" && st.Mode != "0600") || st.Error != "" {
		t.Fatalf("0600 key status = %+v", st)
	}
	if strings.Contains(fmt.Sprintf("%+v", st), "dummy") {
		t.Fatal("the key file content leaked into the status")
	}

	if runtime.GOOS != "windows" {
		loose := filepath.Join(dir, "loose.key")
		if err := os.WriteFile(loose, []byte("dummy"), 0o644); err != nil {
			t.Fatalf("write loose key: %v", err)
		}
		cfg.Tunnel.ControlPlaneAPIKeyFile = loose
		if st := cfg.ControlPlaneKeyFile(); st.OK || st.Error == "" || st.Mode != "0644" {
			t.Fatalf("0644 key status = %+v, want a mode violation", st)
		}
	}

	cfg.Tunnel.ControlPlaneAPIKeyFile = filepath.Join(dir, "missing.key")
	if st := cfg.ControlPlaneKeyFile(); st.Exists || st.OK || st.Error == "" {
		t.Fatalf("missing key status = %+v, want an error", st)
	}

	cfg.Tunnel.ControlPlaneAPIKeyFile = ""
	if st := cfg.ControlPlaneKeyFile(); st.Configured || st.OK {
		t.Fatalf("unset key status = %+v, want unconfigured", st)
	}
}

// TestControlPlaneConfigFlagsAndEnv verifies the control-plane configuration
// surface: the flags and environment overrides follow the existing tunnel
// pattern (flags parsed after ApplyEnv win, as in configWithEnv).
func TestControlPlaneConfigFlagsAndEnv(t *testing.T) {
	cfg := DefaultConfig()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg.RegisterFlags(fs)
	if err := fs.Parse([]string{
		"-tunnel-control-plane-tunnel-id", "tun_flag",
		"-tunnel-control-plane-api-key-file", "/tmp/cb/flag.key",
	}); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	if cfg.Tunnel.ControlPlaneTunnelID != "tun_flag" || cfg.Tunnel.ControlPlaneAPIKeyFile != "/tmp/cb/flag.key" {
		t.Fatalf("flag config = %+v", cfg.Tunnel)
	}

	t.Setenv(EnvTunnelControlPlaneTunnelID, "tun_env")
	t.Setenv(EnvTunnelControlPlaneAPIKeyFile, "/tmp/cb/env.key")
	envCfg := DefaultConfig()
	envCfg.ApplyEnv()
	if envCfg.Tunnel.ControlPlaneTunnelID != "tun_env" || envCfg.Tunnel.ControlPlaneAPIKeyFile != "/tmp/cb/env.key" {
		t.Fatalf("env config = %+v", envCfg.Tunnel)
	}
}

// TestTunnelStableRunResetsRestartCounter verifies that a child which stays up
// for the stable-run window resets the consecutive-restart counter, so a tunnel
// that restarts occasionally over days never exhausts MaxRestarts.
func TestTunnelStableRunResetsRestartCounter(t *testing.T) {
	script := writeFakeTunnel(t, "sleep 0.06\nexit 1\n")
	cfg := testConfig(t)
	cfg.ShutdownGrace = 2 * time.Second
	cfg.Tunnel = TunnelConfig{
		Enabled:           true,
		Binary:            script,
		RestartBackoff:    5 * time.Millisecond,
		RestartBackoffMax: 5 * time.Millisecond,
		MaxRestarts:       3,
	}
	sup := NewTunnelSupervisor(cfg, "", testLogger())
	sup.stableRunWindow = 20 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); sup.Stop() })
	sup.Start(ctx)

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		h := sup.Health()
		if h.State == TunnelFailed {
			t.Fatalf("stable runs must not exhaust MaxRestarts: %+v", h)
		}
		if h.Restarts > 1 {
			t.Fatalf("stable runs must reset the counter: %+v", h)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestTunnelTightCrashLoopGoesFailed verifies that a tight crash loop (a child
// that never reaches the stable-run window) still accumulates restarts and
// stops supervision at MaxRestarts.
func TestTunnelTightCrashLoopGoesFailed(t *testing.T) {
	script := writeFakeTunnel(t, "exit 1\n")
	cfg := testConfig(t)
	cfg.ShutdownGrace = 2 * time.Second
	cfg.Tunnel = TunnelConfig{
		Enabled:           true,
		Binary:            script,
		RestartBackoff:    5 * time.Millisecond,
		RestartBackoffMax: 5 * time.Millisecond,
		MaxRestarts:       3,
	}
	sup := NewTunnelSupervisor(cfg, "", testLogger())

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); sup.Stop() })
	sup.Start(ctx)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if h := sup.Health(); h.State == TunnelFailed {
			if h.Restarts < 3 {
				t.Fatalf("failed with %d restarts, want >= 3", h.Restarts)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("tight crash loop never reached failed: %+v", sup.Health())
}

func TestTunnelSupervisorWritesAndRotatesTunnelLog(t *testing.T) {
	script := writeFakeTunnel(t, "for i in 1 2 3 4 5 6; do echo \"tunnel-line-$i-0123456789abcdef0123456789abcdef\" >&2; done\nexit 1\n")
	logDir := t.TempDir()
	cfg := testConfig(t)
	cfg.LogFile = filepath.Join(logDir, "daemon.log")
	cfg.ShutdownGrace = 2 * time.Second
	cfg.Tunnel = TunnelConfig{
		Enabled:           true,
		Binary:            script,
		RestartBackoff:    5 * time.Millisecond,
		RestartBackoffMax: 5 * time.Millisecond,
		MaxRestarts:       2,
	}
	sup := NewTunnelSupervisor(cfg, "", testLogger())
	sup.logMaxBytes = 120

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); sup.Stop() })
	sup.Start(ctx)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if sup.Health().State == TunnelFailed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	sup.Stop()

	activePath := filepath.Join(logDir, "tunnel.log")
	rotatedPath := activePath + ".1"
	activeData, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatalf("read tunnel.log: %v", err)
	}
	rotatedData, err := os.ReadFile(rotatedPath)
	if err != nil {
		t.Fatalf("read tunnel.log.1: %v", err)
	}
	combined := string(rotatedData) + string(activeData)
	if !strings.Contains(combined, "tunnel-line-6") {
		t.Fatalf("expected child stderr lines in rotated tunnel.log, got %q", combined)
	}
}

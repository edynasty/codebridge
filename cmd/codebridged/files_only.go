package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/edynasty/codebridge/internal/daemon"
)

// Files-only intentionally does not inherit CODEBRIDGE_* environment settings.
// Existing daemon paths and tunnel credentials must never leak into this service.
func runFilesOnly(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.NativeFilesOnly = true
	cfg.Tunnel.Enabled = false
	if runtime.GOOS == "windows" {
		cfg.DataDir = filepath.Join(filepath.Dir(cfg.DataDir), "CodeBridgeNativeFiles")
	} else {
		home, herr := os.UserHomeDir()
		if herr != nil {
			fmt.Fprintln(os.Stderr, herr)
			return 2
		}
		cfg.DataDir = filepath.Join(home, "Library", "Application Support", "CodeBridgeNativeFiles")
	}
	var err error
	cfg.RunDir = filepath.Join(cfg.DataDir, "run")
	cfg.LogFile = filepath.Join(cfg.DataDir, "logs", "native-files.log")
	cfg.RuntimeDB = filepath.Join(cfg.DataDir, "runtime.db")
	cfg.MCPSocket = filepath.Join(cfg.RunDir, "mcp.sock")
	cfg.HostSocket = filepath.Join(cfg.RunDir, "unused-hostipc.sock")
	cfg.Tunnel.TokenFile = filepath.Join(cfg.RunDir, "tunnel-token")
	cfg.Tunnel.HealthSocket = filepath.Join(cfg.RunDir, "tunnel-health.sock")
	fs := flag.NewFlagSet("files-only", flag.ContinueOnError)
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "independent service data directory")
	fs.StringVar(&cfg.RunDir, "run-dir", cfg.RunDir, "independent service run directory")
	fs.StringVar(&cfg.LogFile, "log-file", cfg.LogFile, "log file (empty uses stderr)")
	fs.StringVar(&cfg.RuntimeDB, "runtime-db", cfg.RuntimeDB, "independent audit database")
	fs.StringVar(&cfg.MCPSocket, "mcp-socket", cfg.MCPSocket, "independent MCP Unix socket")
	fs.BoolVar(&cfg.Tunnel.Enabled, "enable-tunnel", false, "enable separately authorized tunnel identity")
	fs.StringVar(&cfg.Tunnel.Binary, "tunnel-binary", "", "absolute tunnel-client executable")
	fs.StringVar(&cfg.Tunnel.ControlPlaneTunnelID, "tunnel-control-plane-tunnel-id", "", "new independent tunnel ID")
	fs.StringVar(&cfg.Tunnel.ControlPlaneAPIKeyFile, "tunnel-control-plane-api-key-file", "", "new independent 0600 credential file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "files-only: unexpected positional arguments")
		return 2
	}
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if !explicit["run-dir"] {
		cfg.RunDir = filepath.Join(cfg.DataDir, "run")
	}
	if !explicit["log-file"] {
		cfg.LogFile = filepath.Join(cfg.DataDir, "logs", "native-files.log")
	}
	cfg.DerivePaths(explicit)
	cfg.HostSocket = filepath.Join(cfg.RunDir, "unused-hostipc.sock")
	cfg.Version = version
	if err = validateFilesOnlyPaths(cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err = cfg.Validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if cfg.Tunnel.Enabled && (cfg.Tunnel.Binary == "" || cfg.Tunnel.ControlPlaneTunnelID == "" || !cfg.ControlPlaneKeyFile().OK) {
		fmt.Fprintln(os.Stderr, "files-only: enabled tunnel requires executable, new tunnel ID and valid independent credential file")
		return 2
	}
	if err = os.MkdirAll(cfg.DataDir, 0700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	lock, err := os.OpenFile(filepath.Join(cfg.DataDir, "service.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer lock.Close()
	if err = tryLockFile(lock); err != nil {
		fmt.Fprintln(os.Stderr, "files-only: service already running:", err)
		return 1
	}
	defer unlockFile(lock)
	logger, cleanup, err := newLogger(cfg.LogFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer cleanup()
	store, err := daemon.OpenRuntimeStore(cfg.RuntimeDB)
	if err != nil {
		logger.Error("native audit unavailable", "error", err)
		return 1
	}
	defer store.Close()
	cfg.Store = store
	d, err := daemon.New(cfg, logger)
	if err != nil {
		logger.Error("native files startup failed", "error", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err = d.Run(ctx); err != nil {
		logger.Error("native files stopped with error", "error", err)
		return 1
	}
	return 0
}

// Resolve existing ancestors too, so a symlink cannot select the legacy store.
func resolvedServicePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("files-only paths must be absolute")
	}
	path = filepath.Clean(path)
	suffix := []string{}
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		suffix = append(suffix, filepath.Base(path))
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		path = parent
	}
}
func insideService(base, path string) bool {
	return path == base || strings.HasPrefix(path, base+string(os.PathSeparator))
}
func validateFilesOnlyPaths(cfg daemon.Config) error {
	base, err := resolvedServicePath(cfg.DataDir)
	if err != nil {
		return err
	}
	legacy, err := resolvedServicePath(daemon.DefaultConfig().DataDir)
	if err != nil {
		return err
	}
	if insideService(legacy, base) || insideService(base, legacy) {
		return errors.New("files-only: legacy data directory is forbidden")
	}
	for _, path := range []string{cfg.RunDir, cfg.RuntimeDB, cfg.MCPSocket, cfg.HostSocket, cfg.Tunnel.TokenFile, cfg.Tunnel.HealthSocket, cfg.LogFile} {
		if path == "" {
			continue
		}
		resolved, err := resolvedServicePath(path)
		if err != nil {
			return err
		}
		if !insideService(base, resolved) || resolved == base {
			return errors.New("files-only: runtime paths must be beneath independent data directory")
		}
	}
	if cfg.Tunnel.ControlPlaneAPIKeyFile != "" {
		path, err := resolvedServicePath(cfg.Tunnel.ControlPlaneAPIKeyFile)
		if err != nil {
			return err
		}
		if !insideService(base, path) {
			return errors.New("files-only: tunnel credential must be inside independent data directory")
		}
	}
	return nil
}

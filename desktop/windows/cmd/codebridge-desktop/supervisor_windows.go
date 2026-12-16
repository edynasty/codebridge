//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/desktop/windows/bridge"
	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/hostipc"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const autostartRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const autostartRegValue = "CodeBridge"

type winHostActions struct {
	cfg daemon.Config

	mu      sync.Mutex
	cmd     *exec.Cmd
	managed bool
	pid     int
	binPath string
	lastErr string
}

func newWinHostActions(cfg daemon.Config) *winHostActions {
	return &winHostActions{
		cfg:     cfg,
		binPath: resolveCodebridgedBinary(),
	}
}

func resolveCodebridgedBinary() string {
	if self, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(self), "codebridged.exe")
		if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath("codebridged.exe"); err == nil {
		return p
	}
	return "codebridged.exe"
}

func (a *winHostActions) probeRunning(ctx context.Context) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	c, err := hostipc.Dial(probeCtx, hostipc.ClientOptions{
		SocketPath:   a.cfg.HostSocket,
		Role:         hostipc.RoleDiagnostics,
		AppVersion:   version,
		Capabilities: []hostipc.Capability{hostipc.CapHost},
		Timeout:      500 * time.Millisecond,
	})
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (a *winHostActions) DaemonState() bridge.DaemonState {
	a.mu.Lock()
	defer a.mu.Unlock()
	running := a.cmd != nil && a.cmd.Process != nil
	if !running {
		ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
		running = a.probeRunning(ctx)
		cancel()
	}
	return bridge.DaemonState{
		Running:    running,
		Managed:    a.managed,
		PID:        a.pid,
		BinaryPath: a.binPath,
		LastError:  a.lastErr,
	}
}

func (a *winHostActions) StartDaemon(ctx context.Context) error {
	a.mu.Lock()
	if a.cmd != nil && a.cmd.Process != nil {
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()

	if a.probeRunning(ctx) {
		a.mu.Lock()
		a.managed = false
		a.lastErr = ""
		a.mu.Unlock()
		return nil
	}

	bin := resolveCodebridgedBinary()
	selfExe, _ := os.Executable()
	cmd := exec.Command(bin, "run")
	env := os.Environ()
	if selfExe != "" {
		env = append(env, "CODEBRIDGE_WIN_APP_PATH="+selfExe)
	}
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		a.mu.Lock()
		a.binPath = bin
		a.lastErr = err.Error()
		a.mu.Unlock()
		return fmt.Errorf("start codebridged.exe: %w", err)
	}

	a.mu.Lock()
	a.cmd = cmd
	a.managed = true
	a.pid = cmd.Process.Pid
	a.binPath = bin
	a.lastErr = ""
	a.mu.Unlock()

	go func(c *exec.Cmd) {
		err := c.Wait()
		a.mu.Lock()
		if a.cmd == c {
			a.cmd = nil
			a.pid = 0
			if err != nil {
				a.lastErr = err.Error()
			}
		}
		a.mu.Unlock()
	}(cmd)

	// Wait briefly for the Host IPC socket to become reachable.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a.probeRunning(ctx) {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(120 * time.Millisecond):
		}
	}
	return nil
}

func (a *winHostActions) StopDaemon(_ context.Context) error {
	a.mu.Lock()
	cmd := a.cmd
	a.cmd = nil
	a.pid = 0
	a.managed = false
	a.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	return nil
}

func (a *winHostActions) RestartDaemon(ctx context.Context) error {
	_ = a.StopDaemon(ctx)
	time.Sleep(250 * time.Millisecond)
	return a.StartDaemon(ctx)
}

func (a *winHostActions) AutostartEnabled() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, autostartRegPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer k.Close()
	val, _, err := k.GetStringValue(autostartRegValue)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return strings.TrimSpace(val) != "", nil
}

func (a *winHostActions) SetAutostart(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autostartRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		if err := k.DeleteValue(autostartRegValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	selfExe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(autostartRegValue, fmt.Sprintf("%q", selfExe))
}

func (a *winHostActions) OpenFolder(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("folder path is empty")
	}
	_ = os.MkdirAll(path, 0o700)
	return exec.Command("explorer.exe", path).Start()
}

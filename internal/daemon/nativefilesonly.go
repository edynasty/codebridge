package daemon

import (
	"context"
	"fmt"
	"os"
)

// runNativeFiles deliberately never opens Host IPC or recovers other domains.
func (d *Daemon) runNativeFiles(ctx context.Context) error {
	for _, path := range []string{d.cfg.DataDir, d.cfg.RunDir} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return err
		}
		if err := os.Chmod(path, 0700); err != nil {
			return err
		}
	}
	if err := writeTokenFile(d.cfg.Tunnel.TokenFile, d.token); err != nil {
		return err
	}
	defer os.Remove(d.cfg.Tunnel.TokenFile)
	if err := d.startMCPIngress(); err != nil {
		return err
	}
	defer d.shutdown(context.Background())
	if err := d.startNativeFileControl(); err != nil {
		return err
	}
	d.tunnelMu.Lock()
	d.runCtx = ctx
	current := d.tunnel
	d.tunnelMu.Unlock()
	current.Start(ctx)
	d.log.Info("native files ready", "pid", os.Getpid(), "mcp_socket", d.cfg.MCPSocket, "runtime_db", d.cfg.RuntimeDB)
	select {
	case <-ctx.Done():
		return nil
	case err := <-d.errCh:
		return fmt.Errorf("native files: %w", err)
	}
}

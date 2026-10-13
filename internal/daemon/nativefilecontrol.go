package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
)

// NativeFileAccessRequest is a local-operator request, never an MCP input.
type NativeFileAccessRequest struct {
	Action            string      `json:"action"`
	CallerClass       CallerClass `json:"caller_class,omitempty"`
	ConfirmFullAccess bool        `json:"confirm_full_access,omitempty"`
}
type NativeFileAccessStatus struct {
	DaemonPID       int                  `json:"daemon_pid"`
	DaemonStartedAt string               `json:"daemon_started_at"`
	Generation      uint64               `json:"grant_generation"`
	Grants          map[CallerClass]bool `json:"grants"`
	Closed          bool                 `json:"closed"`
	Wired           bool                 `json:"wired"`
}
type nativeFileAccessResponse struct {
	Status NativeFileAccessStatus `json:"status"`
	Error  string                 `json:"error,omitempty"`
}

func (d *Daemon) nativeFileStatusLocked() NativeFileAccessStatus {
	g := d.nativeFiles
	grants := make(map[CallerClass]bool, len(g.grants))
	for class, allowed := range g.grants {
		grants[class] = allowed
	}
	return NativeFileAccessStatus{DaemonPID: os.Getpid(), DaemonStartedAt: d.started.UTC().Format(time.RFC3339Nano), Generation: g.generation, Grants: grants, Closed: g.closed, Wired: g.audit != nil}
}
func (d *Daemon) changeNativeFileAccess(ctx context.Context, in NativeFileAccessRequest) nativeFileAccessResponse {
	g := d.nativeFiles
	g.mu.Lock()
	defer g.mu.Unlock()
	response := func(reason string) nativeFileAccessResponse {
		return nativeFileAccessResponse{Status: d.nativeFileStatusLocked(), Error: reason}
	}
	if in.Action == "status" {
		return response("")
	}
	if in.Action != "grant" && in.Action != "revoke" {
		return response("invalid_action")
	}
	if !nativeFileClass(in.CallerClass) {
		return response("invalid_caller_class")
	}
	if in.Action == "grant" && !in.ConfirmFullAccess {
		return response("full_access_confirmation_required")
	}
	if g.closed {
		return response("daemon_closed")
	}
	if err := g.record(ctx, in.Action, "request", "", in.CallerClass, "", false); err != nil {
		// Revocation must remain effective even if the journal has failed.
		if in.Action == "revoke" {
			g.grants[in.CallerClass] = false
			g.generation++
		}
		return response("audit_unavailable")
	}
	g.generation++
	g.grants[in.CallerClass] = in.Action == "grant"
	if err := g.record(context.WithoutCancel(ctx), in.Action, "completed", "", in.CallerClass, "", false); err != nil {
		g.grants[in.CallerClass] = false
		return response("audit_unavailable_access_denied")
	}
	return response("")
}

func readNativeFileControlLine(conn net.Conn) ([]byte, error) {
	reader := bufio.NewReaderSize(conn, 64*1024)
	line, err := reader.ReadSlice('\n')
	if err != nil || len(line) > 64*1024 {
		return nil, errors.New("invalid_control_request")
	}
	return line, nil
}
func (d *Daemon) startNativeFileControl() error {
	path := filepath.Join(d.cfg.RunDir, "files-control.sock")
	// Never unlink a live listener or replace a non-socket filesystem object.
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return errors.New("native files control path is not a socket")
		}
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			_ = conn.Close()
			return errors.New("native files control already running")
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	if err = os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	d.filesControlLn = ln
	go func() {
		for {
			conn, err := ln.AcceptUnix()
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					d.reportErr(fmt.Errorf("native files control listener: %w", err))
				}
				return
			}
			go d.serveNativeFileControl(conn)
		}
	}()
	return nil
}
func (d *Daemon) serveNativeFileControl(conn *net.UnixConn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	cred, err := hostipc.PeerCredentials(conn)
	if err != nil || cred.UID != uint32(os.Getuid()) {
		return
	}
	line, err := readNativeFileControlLine(conn)
	if err != nil {
		return
	}
	var in NativeFileAccessRequest
	if err = json.Unmarshal(line, &in); err != nil {
		_ = json.NewEncoder(conn).Encode(nativeFileAccessResponse{Error: "invalid_control_request"})
		return
	}
	out := d.changeNativeFileAccess(context.Background(), in)
	_ = json.NewEncoder(conn).Encode(out)
}
func (d *Daemon) stopNativeFileControl() {
	if d.nativeFiles != nil {
		d.nativeFiles.close()
	}
	if d.filesControlLn != nil {
		_ = d.filesControlLn.Close()
	}
}

// NativeFileAccess talks only to the dedicated same-UID Unix control socket.
// Same-UID processes are trusted operators; this is not OS sandbox isolation.
func NativeFileAccess(ctx context.Context, socketPath string, input NativeFileAccessRequest) (NativeFileAccessStatus, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return NativeFileAccessStatus{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline := time.Now().Add(10 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	_ = conn.SetDeadline(deadline)
	if err = json.NewEncoder(conn).Encode(input); err != nil {
		return NativeFileAccessStatus{}, err
	}
	line, err := readNativeFileControlLine(conn)
	if err != nil {
		return NativeFileAccessStatus{}, err
	}
	var out nativeFileAccessResponse
	if err = json.Unmarshal(line, &out); err != nil {
		return NativeFileAccessStatus{}, err
	}
	if out.Error != "" {
		return out.Status, errors.New(out.Error)
	}
	return out.Status, nil
}

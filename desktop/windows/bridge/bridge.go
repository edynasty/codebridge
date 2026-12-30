// Package bridge hosts the authenticated loopback HTTP server and embedded
// desktop UI used by the Windows CodeBridge Desktop application. It is a thin
// desktop-token wrapper over the shared internal/webui package so Windows and
// headless Linux share a single Web Management Console implementation.
package bridge

import (
	"context"

	"github.com/edynasty/codebridge/internal/webui"
)

// DaemonState describes the local codebridged process supervised by the desktop shell.
type DaemonState = webui.DaemonState

// HostActions abstracts OS-specific desktop operations so bridge stays
// unit-testable on any operating system.
type HostActions = webui.HostActions

// IPCClient is the minimal Host IPC request interface used by the bridge.
type IPCClient = webui.IPCClient

// Options configures the local desktop UI bridge.
type Options struct {
	Version    string
	DataDir    string
	RunDir     string
	HostSocket string
	MCPSocket  string
	LogFile    string
	Platform   string
	Actions    HostActions
	// OnRequestRestart is called after an in-place update finishes staging so
	// the Windows desktop shell can stop codebridged.exe and exit cleanly.
	OnRequestRestart func()
	// DialIPC overrides the default Host IPC Unix-socket dialer (used in tests).
	DialIPC func(ctx context.Context) (IPCClient, error)
}

// Server serves the embedded desktop workspace UI and authenticated JSON API on
// a loopback ephemeral port (127.0.0.1:0).
type Server = webui.Server

// New creates and starts the loopback desktop bridge server in desktop-token mode.
func New(opt Options) (*Server, error) {
	if opt.Platform == "" {
		opt.Platform = "windows"
	}
	return webui.New(webui.Options{
		Version:    opt.Version,
		DataDir:    opt.DataDir,
		RunDir:     opt.RunDir,
		HostSocket: opt.HostSocket,
		MCPSocket:  opt.MCPSocket,
		LogFile:    opt.LogFile,
		Platform:   opt.Platform,
		ListenAddr: "127.0.0.1:0",
		AuthMode:   webui.AuthModeDesktopToken,
		Capabilities: &webui.Capabilities{
			DaemonControl: true,
			Autostart:     true,
			OpenFolder:    true,
			SessionAuth:   false,
		},
		Actions:          opt.Actions,
		OnRequestRestart: opt.OnRequestRestart,
		DialIPC:          opt.DialIPC,
	})
}

//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/edynasty/codebridge/desktop/windows/bridge"
	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/jchv/go-webview2"
)

// version is overridden at link time: -X main.version=...
var version = daemon.Version

func main() {
	runtime.LockOSThread()

	releaseInstance, alreadyRunning := acquireSingleInstance("CodeBridge")
	if alreadyRunning {
		return
	}
	defer releaseInstance()

	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	_ = os.MkdirAll(cfg.DataDir, 0o700)
	_ = os.MkdirAll(cfg.RunDir, 0o700)

	actions := newWinHostActions(cfg)
	startCtx, cancelStart := context.WithTimeout(context.Background(), 5*time.Second)
	_ = actions.StartDaemon(startCtx)
	cancelStart()

	var webviewRef atomic.Pointer[webview2.WebView]
	onRequestRestart := func() {
		stopCtx, cancelStop := context.WithTimeout(context.Background(), 3*time.Second)
		_ = actions.StopDaemon(stopCtx)
		cancelStop()
		if ptr := webviewRef.Load(); ptr != nil && *ptr != nil {
			(*ptr).Dispatch(func() {
				(*ptr).Terminate()
			})
			time.AfterFunc(2*time.Second, func() { os.Exit(0) })
			return
		}
		os.Exit(0)
	}

	srv, err := bridge.New(bridge.Options{
		Version:          version,
		DataDir:          cfg.DataDir,
		RunDir:           cfg.RunDir,
		HostSocket:       cfg.HostSocket,
		MCPSocket:        cfg.MCPSocket,
		LogFile:          cfg.LogFile,
		Platform:         "windows",
		Actions:          actions,
		OnRequestRestart: onRequestRestart,
	})
	if err != nil {
		showInfoMessageBox("CodeBridge", fmt.Sprintf("Failed to start local desktop bridge:\n%v", err))
		return
	}
	defer srv.Close()

	webviewDataDir := filepath.Join(cfg.DataDir, "webview2")
	_ = os.MkdirAll(webviewDataDir, 0o700)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     os.Getenv("CODEBRIDGE_DESKTOP_DEBUG") == "1",
		DataPath:  webviewDataDir,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "CodeBridge",
			Width:  1220,
			Height: 800,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		// Graceful fallback if Microsoft Edge WebView2 Runtime is missing on an older system.
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", srv.URL()).Start()
		showInfoMessageBox(
			"CodeBridge",
			"Microsoft Edge WebView2 Runtime was not detected.\n\n"+
				"CodeBridge has been opened in your default web browser instead.\n"+
				"Keep this dialog open while using CodeBridge, or click OK to exit.",
		)
		stopCtx, cancelStop := context.WithTimeout(context.Background(), 3*time.Second)
		_ = actions.StopDaemon(stopCtx)
		cancelStop()
		return
	}

	webviewRef.Store(&w)
	enableDarkTitleBar(w.Window())
	w.SetSize(920, 620, webview2.HintMin)
	w.Navigate(srv.URL())
	w.Run()
	w.Destroy()

	stopCtx, cancelStop := context.WithTimeout(context.Background(), 3*time.Second)
	_ = actions.StopDaemon(stopCtx)
	cancelStop()
}

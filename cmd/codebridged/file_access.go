package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
)

// runFileAccess is a local operator action, not an MCP tool or a remote
// approval. The control socket authenticates the current OS peer identity.
func runFileAccess(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "codebridged files: expected status, grant or revoke")
		return 2
	}
	action := args[0]
	if action != "status" && action != "grant" && action != "revoke" {
		fmt.Fprintln(os.Stderr, "codebridged files: expected status, grant or revoke")
		return 2
	}
	cfg := daemon.DefaultConfig()
	fs := flag.NewFlagSet("codebridged files "+action, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("control-socket", filepath.Join(cfg.RunDir, "files-control.sock"), "local running daemon's native-file control socket")
	caller := fs.String("caller", string(daemon.CallerRemoteAI), "authorized ingress caller: remote_ai|local_mcp")
	confirm := fs.Bool("confirm-full-access", false, "explicitly allow this caller to read/write files accessible to the daemon OS identity, including sensitive files; not macOS Full Disk Access")
	timeout := fs.Duration("timeout", 30*time.Second, "local control request timeout")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || (*caller != string(daemon.CallerRemoteAI) && *caller != string(daemon.CallerLocalMCP)) || *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "codebridged files: invalid caller, timeout or trailing arguments")
		return 2
	}
	if action == "grant" && !*confirm {
		fmt.Fprintln(os.Stderr, "codebridged files: grant requires -confirm-full-access; no authority changed")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	out, err := daemon.NativeFileAccess(ctx, *socket, daemon.NativeFileAccessRequest{
		Action: action, CallerClass: daemon.CallerClass(*caller), ConfirmFullAccess: *confirm,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged files: %v\n", err)
		return 1
	}
	return printJSON(out)
}

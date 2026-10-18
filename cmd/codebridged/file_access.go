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

// runFileAccess is a local emergency status/revocation action, not an MCP tool.
// Durable grants require a signature-verified owner action in CodeBridge.app.
func runFileAccess(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "codebridged files: expected status or revoke")
		return 2
	}
	action := args[0]
	if action != "status" && action != "revoke" {
		fmt.Fprintln(os.Stderr, "codebridged files: expected status or revoke; grant is available only in signed CodeBridge.app")
		return 2
	}
	cfg := daemon.DefaultConfig()
	fs := flag.NewFlagSet("codebridged files "+action, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socket := fs.String("control-socket", filepath.Join(cfg.RunDir, "files-control.sock"), "local running daemon's native-file control socket")
	caller := fs.String("caller", string(daemon.CallerRemoteAI), "authorized ingress caller: remote_ai|local_mcp")
	grantID := fs.String("grant-id", "", "exact durable grant to revoke (empty revokes every live grant for caller)")
	timeout := fs.Duration("timeout", 30*time.Second, "local control request timeout")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || (*caller != string(daemon.CallerRemoteAI) && *caller != string(daemon.CallerLocalMCP)) || *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "codebridged files: invalid caller, timeout or trailing arguments")
		return 2
	}
	if action == "revoke" && *grantID == "" && *caller == "" {
		fmt.Fprintln(os.Stderr, "codebridged files: revoke requires -grant-id or -caller")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	out, err := daemon.NativeFileAccess(ctx, *socket, daemon.NativeFileAccessRequest{
		Action: action, CallerClass: daemon.CallerClass(*caller), GrantID: *grantID,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged files: %v\n", err)
		return 1
	}
	return printJSON(out)
}

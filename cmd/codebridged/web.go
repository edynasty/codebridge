package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/webui"
)

func runWeb(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "codebridged web: expected status|set-password|reset-password")
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "status":
		return runWebStatus(rest)
	case "set-password":
		return runWebSetPassword(rest)
	case "reset-password":
		return runWebResetPassword(rest)
	default:
		fmt.Fprintf(os.Stderr, "codebridged web: unknown subcommand %q (expected status|set-password|reset-password)\n", sub)
		return 2
	}
}

func runWebStatus(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("web status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, err := webui.ReadAdminStatus(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged web status: %v\n", err)
		return 1
	}
	fmt.Printf("configured: %v\n", st.Configured)
	if st.Source != "" {
		fmt.Printf("source: %s\n", st.Source)
	}
	fmt.Printf("credential_file: %s\n", st.CredentialFile)
	if st.UpdatedAt != "" {
		fmt.Printf("updated_at: %s\n", st.UpdatedAt)
	}
	if st.InitialFilePresent {
		fmt.Printf("initial_password_file: %s\n", st.InitialFilePath)
	}
	return 0
}

func runWebSetPassword(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("web set-password", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	fromStdin := fs.Bool("password-stdin", false, "read the new password from stdin (single line)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var password string
	if *fromStdin {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 512))
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged web set-password: read stdin: %v\n", err)
			return 1
		}
		line := string(raw)
		if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
			line = line[:idx]
		}
		password = line
	} else {
		p1, err := readPasswordNoEcho("New Web Console password (min 8 chars): ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged web set-password: %v\n", err)
			return 1
		}
		p2, err := readPasswordNoEcho("Confirm password: ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged web set-password: %v\n", err)
			return 1
		}
		if p1 != p2 {
			fmt.Fprintln(os.Stderr, "codebridged web set-password: passwords do not match")
			return 1
		}
		password = p1
	}
	if err := webui.SetAdminPassword(*dataDir, password); err != nil {
		fmt.Fprintf(os.Stderr, "codebridged web set-password: %v\n", err)
		return 1
	}
	fmt.Println("Web Console password updated (takes effect immediately; initial password file removed if present).")
	return 0
}

func runWebResetPassword(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("web reset-password", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	initPath, err := webui.ResetAdminPassword(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged web reset-password: %v\n", err)
		return 1
	}
	fmt.Printf("Web Console password reset. New password written to %s (mode 0600).\n", initPath)
	return 0
}

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
)

func runHubLink(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "codebridged hub-link: expected enroll|status|disconnect")
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "enroll":
		return runHubLinkEnroll(rest)
	case "status":
		return runHubLinkStatus(rest)
	case "disconnect":
		return runHubLinkDisconnect(rest)
	default:
		fmt.Fprintf(os.Stderr, "codebridged hub-link: unknown subcommand %q (expected enroll|status|disconnect)\n", sub)
		return 2
	}
}

func runHubLinkEnroll(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("hub-link enroll", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory where hub-link.json and 0600 hub-link-cred.json are stored")
	hubURL := fs.String("hub-url", strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_URL")), "remote CodeBridge Hub URL (https://... or wss://.../hub/v1/connect)")
	code := fs.String("code", "", "one-time enrollment code (enr_...)")
	codeFile := fs.String("code-file", "", "optional file containing the one-time enrollment code")
	hostID := fs.String("host-id", strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_HOST_ID")), "stable host_id advertised to the Hub (defaults to normalized hostname)")
	hostName := fs.String("host-name", strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_HOST_NAME")), "display name advertised to the Hub (defaults to hostname)")
	allowComputer := fs.Bool("allow-computer", false, "expose computer_* tools over the Hub link (still gated by local grants)")
	insecureLAN := fs.Bool("insecure-lan", false, "allow plaintext ws:// on a trusted LAN")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	enrollCode := strings.TrimSpace(*code)
	if enrollCode == "" && strings.TrimSpace(*codeFile) != "" {
		b, err := os.ReadFile(strings.TrimSpace(*codeFile))
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged hub-link enroll: read -code-file: %v\n", err)
			return 2
		}
		enrollCode = strings.TrimSpace(string(b))
	}
	if enrollCode == "" {
		enrollCode = strings.TrimSpace(os.Getenv("CODEBRIDGE_HUB_ENROLL_CODE"))
	}
	if strings.TrimSpace(*hubURL) == "" {
		fmt.Fprintln(os.Stderr, "codebridged hub-link enroll: -hub-url is required")
		return 2
	}
	if enrollCode == "" {
		fmt.Fprintln(os.Stderr, "codebridged hub-link enroll: enrollment code required via -code, -code-file, or CODEBRIDGE_HUB_ENROLL_CODE")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := daemon.EnrollHubLinkOffline(ctx, *dataDir, version, daemon.HubLinkConfigureRequest{
		HubURL:         strings.TrimSpace(*hubURL),
		EnrollmentCode: enrollCode,
		HostID:         strings.TrimSpace(*hostID),
		HostName:       strings.TrimSpace(*hostName),
		AllowComputer:  *allowComputer,
		InsecureLAN:    *insecureLAN,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged hub-link enroll: %v\n", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "Enrolled with Hub %s (host_id=%s). Credentials saved to %s.\nRestart codebridged (e.g. `sudo systemctl restart codebridged`) to bring the Hub link online.\n", st.HubID, st.HostID, *dataDir)
	return printJSON(st)
}

func runHubLinkStatus(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("hub-link status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, err := daemon.ReadHubLinkOfflineStatus(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged hub-link status: %v\n", err)
		return 1
	}
	return printJSON(st)
}

func runHubLinkDisconnect(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("hub-link disconnect", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := daemon.DisconnectHubLinkOffline(*dataDir); err != nil {
		fmt.Fprintf(os.Stderr, "codebridged hub-link disconnect: %v\n", err)
		return 1
	}
	return printJSON(map[string]any{"disconnected": true})
}

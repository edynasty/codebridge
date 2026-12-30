package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/daemon"
	"github.com/edynasty/codebridge/internal/updater"
)

func runUpdate(args []string) int {
	sub := "check"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(strings.TrimSpace(args[0]))
		args = args[1:]
	}

	fs := flag.NewFlagSet("codebridged update", flag.ContinueOnError)
	var (
		applyFlag bool
		forceFlag bool
		jsonOut   bool
		repoURL   string
		dataDir   string
		restart   bool
	)
	fs.BoolVar(&applyFlag, "apply", sub == "apply", "download, verify SHA-256, and apply the latest GitHub Release")
	fs.BoolVar(&forceFlag, "force", false, "reinstall even if current version matches or is ahead of the latest release")
	fs.BoolVar(&jsonOut, "json", false, "print machine-readable JSON output")
	fs.StringVar(&repoURL, "repo", "", "override GitHub repository URL (default https://github.com/edynasty/codebridge)")
	fs.StringVar(&dataDir, "data-dir", "", "override CodeBridge data directory for update staging")
	fs.BoolVar(&restart, "restart-service", true, "restart systemd codebridged.service automatically on Linux after root apply")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: codebridged update [check|apply] [flags]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if sub != "check" && sub != "apply" {
		fmt.Fprintf(os.Stderr, "codebridged update: unknown subcommand %q (expected check or apply)\n", sub)
		return 2
	}
	if sub == "apply" {
		applyFlag = true
	}

	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	if strings.TrimSpace(dataDir) == "" {
		dataDir = cfg.DataDir
	}

	mgr := updater.NewManager(updater.ManagerOptions{
		CurrentVersion: version,
		DataDir:        dataDir,
		RepoURL:        repoURL,
		// CLI handles service restart explicitly after printing results.
		OnBeforeRestart: func() {},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if !applyFlag {
		snap, err := mgr.Check(ctx)
		if jsonOut {
			_ = printJSON(snap)
			if err != nil {
				return 1
			}
			return 0
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "update check failed: %v\n", err)
			return 1
		}
		printUpdateSummary(snap)
		return 0
	}

	snap, err := mgr.ApplySync(ctx, forceFlag)
	if jsonOut {
		_ = printJSON(snap)
		if err != nil {
			return 1
		}
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "update apply failed: %v\n", err)
		return 1
	}

	printUpdateSummary(snap)
	if snap.State == updater.StateManualRequired && snap.ManualCommand != "" {
		fmt.Fprintf(os.Stderr, "\nRun as root to complete upgrade:\n  %s\n", snap.ManualCommand)
		return 0
	}
	if snap.State == updater.StateRestarting && restart && runtime.GOOS == "linux" && os.Geteuid() == 0 {
		if _, lookErr := exec.LookPath("systemctl"); lookErr == nil {
			if exec.Command("systemctl", "is-active", "--quiet", "codebridged.service").Run() == nil {
				fmt.Println("Restarting codebridged.service...")
				if rErr := exec.Command("systemctl", "restart", "codebridged.service").Run(); rErr != nil {
					fmt.Fprintf(os.Stderr, "warning: systemctl restart codebridged.service failed: %v\n", rErr)
				}
			}
		}
	}
	return 0
}

func printUpdateSummary(snap updater.StatusSnapshot) {
	fmt.Printf("Current version : %s\n", snap.CurrentVersion)
	if snap.Result != nil {
		fmt.Printf("Latest release  : %s (%s)\n", snap.Result.LatestTag, snap.Result.ReleaseURL)
		fmt.Printf("Source          : %s (no GitHub API)\n", snap.Result.Source)
		if snap.Result.Asset != nil {
			fmt.Printf("Matched asset   : %s\n", snap.Result.Asset.Name)
			if snap.Result.Asset.SHA256 != "" {
				fmt.Printf("SHA-256         : %s\n", snap.Result.Asset.SHA256)
			}
		}
	}
	fmt.Printf("Status          : %s\n", snap.State)
	if snap.Message != "" {
		fmt.Printf("Message         : %s\n", snap.Message)
	}
}

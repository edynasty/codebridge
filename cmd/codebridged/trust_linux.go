//go:build linux

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/edynasty/codebridge/internal/daemon"
)

func runTrust(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "codebridged trust: expected status|grant-files|grant-shell|revoke")
		return 2
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "status":
		return runTrustStatus(rest)
	case "grant-files":
		return runTrustGrantFiles(rest)
	case "grant-shell":
		return runTrustGrantShell(rest)
	case "revoke":
		return runTrustRevoke(rest)
	default:
		fmt.Fprintf(os.Stderr, "codebridged trust: unknown subcommand %q (expected status|grant-files|grant-shell|revoke)\n", sub)
		return 2
	}
}

func openTrustStores(dataDir, runtimeDB string) (daemon.Store, daemon.NativeFileTrustStore, daemon.NativeShellTrustStore, error) {
	if strings.TrimSpace(runtimeDB) == "" {
		runtimeDB = filepath.Join(dataDir, "runtime.db")
	}
	if err := os.MkdirAll(filepath.Dir(runtimeDB), 0o700); err != nil {
		return nil, nil, nil, err
	}
	store, err := daemon.OpenRuntimeStore(runtimeDB)
	if err != nil {
		return nil, nil, nil, err
	}
	fileTrust, okF := store.(daemon.NativeFileTrustStore)
	shellTrust, okS := store.(daemon.NativeShellTrustStore)
	if !okF || !okS {
		_ = store.Close()
		return nil, nil, nil, errors.New("runtime store does not implement native trust stores")
	}
	return store, fileTrust, shellTrust, nil
}

func resolveHeadlessTrustPrincipal(dataDir, callerRaw, explicitPrincipal string) (daemon.CallerClass, string, string, error) {
	caller := daemon.CallerClass(strings.TrimSpace(callerRaw))
	if caller == "" {
		caller = daemon.CallerRemoteAI
	}
	explicit := strings.TrimSpace(explicitPrincipal)
	switch caller {
	case daemon.CallerLocalMCP:
		localID := fmt.Sprintf("uid:%d:local_mcp", os.Getuid())
		if explicit != "" && explicit != localID {
			return "", "", "", fmt.Errorf("invalid -principal %q for local_mcp (expected %q)", explicit, localID)
		}
		return caller, localID, fmt.Sprintf("Local MCP clients for user %d", os.Getuid()), nil
	case daemon.CallerRemoteAI:
		if explicit != "" {
			if explicit == daemon.PrincipalAllRemote {
				return caller, daemon.PrincipalAllRemote, daemon.PrincipalAllRemoteLabel, nil
			}
			if strings.HasPrefix(explicit, "hub:") && len(explicit) > 4 {
				hubID := strings.TrimPrefix(explicit, "hub:")
				return caller, explicit, fmt.Sprintf("Universal MCP Hub (%s)", hubID), nil
			}
			return "", "", "", fmt.Errorf("invalid -principal %q (expected hub:<id> or %s)", explicit, daemon.PrincipalAllRemote)
		}
		st, err := daemon.ReadHubLinkOfflineStatus(dataDir)
		if err != nil {
			return "", "", "", err
		}
		if st.Configured && strings.TrimSpace(st.PrincipalID) != "" {
			return caller, st.PrincipalID, fmt.Sprintf("Universal MCP Hub (%s)", st.HubID), nil
		}
		if b, rErr := os.ReadFile(filepath.Join(dataDir, "embedded-hub-id")); rErr == nil {
			if id := strings.TrimSpace(string(b)); id != "" {
				return caller, "hub:embedded:" + id, fmt.Sprintf("Embedded Universal MCP Hub (%s)", id), nil
			}
		}
		return caller, daemon.PrincipalAllRemote, daemon.PrincipalAllRemoteLabel, nil
	default:
		return "", "", "", fmt.Errorf("invalid -caller %q (expected remote_ai or local_mcp)", callerRaw)
	}
}

func runTrustStatus(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("trust status", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	runtimeDB := fs.String("runtime-db", "", "optional runtime.db path override")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	store, fileTrust, shellTrust, err := openTrustStores(*dataDir, *runtimeDB)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust status: %v\n", err)
		return 1
	}
	defer store.Close()

	linkSt, _ := daemon.ReadHubLinkOfflineStatus(*dataDir)
	fileGrants, err := fileTrust.ListNativeFileGrants()
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust status: list file grants: %v\n", err)
		return 1
	}
	shellGrants, err := shellTrust.ListNativeShellGrants()
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust status: list shell grants: %v\n", err)
		return 1
	}
	return printJSON(map[string]any{
		"paired_hub_id":       linkSt.HubID,
		"paired_principal_id": linkSt.PrincipalID,
		"file_grants":         fileGrants,
		"shell_grants":        shellGrants,
	})
}

func runTrustGrantFiles(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("trust grant-files", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	runtimeDB := fs.String("runtime-db", "", "optional runtime.db path override")
	rootsRaw := fs.String("roots", "", "comma-separated absolute directory roots to grant")
	actionsRaw := fs.String("actions", "read,list,write,edit", "comma-separated actions: read,list,write,edit")
	principal := fs.String("principal", "", "optional principal_id (defaults to paired hub:<hub_id> for remote_ai)")
	callerRaw := fs.String("caller", string(daemon.CallerRemoteAI), "caller class: remote_ai|local_mcp")
	confirmBroad := fs.Bool("confirm-broad", false, "explicitly confirm granting filesystem root /")
	replace := fs.Bool("replace", false, "revoke any existing live file grant for the same caller+principal first")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	caller, principalID, label, err := resolveHeadlessTrustPrincipal(*dataDir, *callerRaw, *principal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-files: %v\n", err)
		return 2
	}
	roots, err := daemon.CanonicalNativeFileRoots(splitList(*rootsRaw))
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-files: %v\n", err)
		return 2
	}
	actions, err := daemon.CanonicalNativeFileActions(splitList(*actionsRaw))
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-files: %v\n", err)
		return 2
	}
	broad := len(roots) == 1 && (roots[0] == string(filepath.Separator) || roots[0] == "/" || roots[0] == filepath.Dir(roots[0]))
	if broad && !*confirmBroad {
		fmt.Fprintln(os.Stderr, "codebridged trust grant-files: broad root / requires -confirm-broad")
		return 2
	}

	store, fileTrust, _, err := openTrustStores(*dataDir, *runtimeDB)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-files: %v\n", err)
		return 1
	}
	defer store.Close()

	existing, err := fileTrust.LiveNativeFileGrant(caller, principalID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-files: %v\n", err)
		return 1
	}
	if existing != nil {
		if !*replace {
			fmt.Fprintf(os.Stderr, "codebridged trust grant-files: live grant %s already exists for %s (pass -replace to replace)\n", existing.ID, principalID)
			return 1
		}
		if _, err := fileTrust.RevokeNativeFileGrant(existing.ID, "headless_cli_replace"); err != nil {
			fmt.Fprintf(os.Stderr, "codebridged trust grant-files: revoke existing grant: %v\n", err)
			return 1
		}
	}

	grant, err := fileTrust.CreateNativeFileGrant(daemon.NativeFileGrant{
		CallerClass:    caller,
		PrincipalID:    principalID,
		PrincipalLabel: label,
		Roots:          roots,
		Actions:        actions,
		Broad:          broad,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-files: %v\n", err)
		return 1
	}
	return printJSON(grant)
}

func runTrustGrantShell(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("trust grant-shell", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	runtimeDB := fs.String("runtime-db", "", "optional runtime.db path override")
	principal := fs.String("principal", "", "optional principal_id (defaults to paired hub:<hub_id> for remote_ai)")
	callerRaw := fs.String("caller", string(daemon.CallerRemoteAI), "caller class: remote_ai|local_mcp")
	confirmFull := fs.Bool("confirm-full-user-shell", false, "explicitly confirm granting full user shell access")
	replace := fs.Bool("replace", false, "revoke any existing live shell grant for the same caller+principal first")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !*confirmFull {
		fmt.Fprintln(os.Stderr, "codebridged trust grant-shell: requires -confirm-full-user-shell")
		return 2
	}

	caller, principalID, label, err := resolveHeadlessTrustPrincipal(*dataDir, *callerRaw, *principal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-shell: %v\n", err)
		return 2
	}

	store, _, shellTrust, err := openTrustStores(*dataDir, *runtimeDB)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-shell: %v\n", err)
		return 1
	}
	defer store.Close()

	existing, err := shellTrust.LiveNativeShellGrant(caller, principalID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-shell: %v\n", err)
		return 1
	}
	if existing != nil {
		if !*replace {
			fmt.Fprintf(os.Stderr, "codebridged trust grant-shell: live grant %s already exists for %s (pass -replace to replace)\n", existing.ID, principalID)
			return 1
		}
		if _, err := shellTrust.RevokeNativeShellGrant(existing.ID, "headless_cli_replace"); err != nil {
			fmt.Fprintf(os.Stderr, "codebridged trust grant-shell: revoke existing grant: %v\n", err)
			return 1
		}
	}

	grant, err := shellTrust.CreateNativeShellGrant(daemon.NativeShellGrant{
		CallerClass:    caller,
		PrincipalID:    principalID,
		PrincipalLabel: label,
		Scope:          "macos_user_identity",
		AllowNetwork:   true,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust grant-shell: %v\n", err)
		return 1
	}
	return printJSON(grant)
}

func runTrustRevoke(args []string) int {
	cfg := daemon.DefaultConfig()
	cfg.ApplyEnv()
	fs := flag.NewFlagSet("trust revoke", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", cfg.DataDir, "daemon data directory")
	runtimeDB := fs.String("runtime-db", "", "optional runtime.db path override")
	wantFiles := fs.Bool("files", false, "revoke matching file grants")
	wantShell := fs.Bool("shell", false, "revoke matching shell grants")
	grantID := fs.String("grant-id", "", "exact grant ID to revoke (nfg_... or nsg_...)")
	principal := fs.String("principal", "", "filter revocations by principal_id")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !*wantFiles && !*wantShell && strings.TrimSpace(*grantID) == "" {
		fmt.Fprintln(os.Stderr, "codebridged trust revoke: specify -files, -shell, and/or -grant-id")
		return 2
	}

	store, fileTrust, shellTrust, err := openTrustStores(*dataDir, *runtimeDB)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codebridged trust revoke: %v\n", err)
		return 1
	}
	defer store.Close()

	var revokedFiles []daemon.NativeFileGrant
	var revokedShell []daemon.NativeShellGrant
	gid := strings.TrimSpace(*grantID)
	pid := strings.TrimSpace(*principal)

	if *wantFiles || strings.HasPrefix(gid, "nfg_") {
		list, err := fileTrust.ListNativeFileGrants()
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged trust revoke: %v\n", err)
			return 1
		}
		for _, g := range list {
			if !g.RevokedAt.IsZero() {
				continue
			}
			if gid != "" && g.ID != gid {
				continue
			}
			if pid != "" && g.PrincipalID != pid {
				continue
			}
			rev, err := fileTrust.RevokeNativeFileGrant(g.ID, "headless_cli")
			if err != nil {
				fmt.Fprintf(os.Stderr, "codebridged trust revoke: %v\n", err)
				return 1
			}
			revokedFiles = append(revokedFiles, rev)
		}
	}
	if *wantShell || strings.HasPrefix(gid, "nsg_") {
		list, err := shellTrust.ListNativeShellGrants()
		if err != nil {
			fmt.Fprintf(os.Stderr, "codebridged trust revoke: %v\n", err)
			return 1
		}
		for _, g := range list {
			if !g.RevokedAt.IsZero() {
				continue
			}
			if gid != "" && g.ID != gid {
				continue
			}
			if pid != "" && g.PrincipalID != pid {
				continue
			}
			rev, err := shellTrust.RevokeNativeShellGrant(g.ID, "headless_cli")
			if err != nil {
				fmt.Fprintf(os.Stderr, "codebridged trust revoke: %v\n", err)
				return 1
			}
			revokedShell = append(revokedShell, rev)
		}
	}

	return printJSON(map[string]any{
		"revoked_file_grants":  revokedFiles,
		"revoked_shell_grants": revokedShell,
	})
}

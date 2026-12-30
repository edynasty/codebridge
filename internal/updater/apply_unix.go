//go:build !windows

package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func detectInstallKind(_ string, goos string) InstallKind {
	if goos == "darwin" {
		return InstallKindDarwinDaemon
	}
	return InstallKindLinuxDaemon
}

func (m *Manager) applyPlatform(ctx context.Context, res CheckResult, downloadedFile, stageDir string) (ApplyOutcome, error) {
	if !strings.HasSuffix(strings.ToLower(downloadedFile), ".tar.gz") {
		return ApplyOutcome{}, fmt.Errorf("unsupported unix release archive: %s", filepath.Base(downloadedFile))
	}

	extractedDir := filepath.Join(stageDir, "extracted")
	if err := os.RemoveAll(extractedDir); err != nil {
		return ApplyOutcome{}, fmt.Errorf("clean extract dir: %w", err)
	}
	if err := os.MkdirAll(extractedDir, 0o700); err != nil {
		return ApplyOutcome{}, fmt.Errorf("create extract dir: %w", err)
	}

	wanted := map[string]bool{
		"codebridged":           true,
		"install-linux-node.sh": true,
	}
	extracted, err := extractTarGzSelected(downloadedFile, extractedDir, wanted)
	if err != nil {
		return ApplyOutcome{}, fmt.Errorf("extract release archive: %w", err)
	}
	stagedBin, ok := extracted["codebridged"]
	if !ok {
		return ApplyOutcome{}, errors.New("release archive did not contain codebridged binary")
	}
	if err := os.Chmod(stagedBin, 0o755); err != nil {
		return ApplyOutcome{}, fmt.Errorf("chmod staged binary: %w", err)
	}
	if scriptPath, hasScript := extracted["install-linux-node.sh"]; hasScript {
		_ = os.Chmod(scriptPath, 0o755)
	}

	// Verify the extracted binary actually executes on this host before touching
	// the live executable.
	if !m.opt.SkipBinaryVerify {
		verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, vErr := exec.CommandContext(verifyCtx, stagedBin, "version").CombinedOutput()
		cancel()
		if vErr != nil {
			return ApplyOutcome{}, fmt.Errorf("verify downloaded codebridged binary: %w (%s)", vErr, strings.TrimSpace(string(out)))
		}
	}

	targetExe, err := m.resolveTargetExecutable()
	if err != nil {
		return ApplyOutcome{}, err
	}

	if err := atomicReplaceExecutable(stagedBin, targetExe); err != nil {
		if isPermissionError(err) {
			manualCmd := buildUnixManualUpgradeCommand(targetExe, stagedBin, extracted["install-linux-node.sh"])
			return ApplyOutcome{
				ManualRequired: true,
				ManualCommand:  manualCmd,
				StagedBinary:   stagedBin,
				Message: fmt.Sprintf(
					"Verified %s downloaded, but %s requires root privileges to replace. Run the upgrade command below.",
					res.LatestTag, targetExe,
				),
			}, nil
		}
		return ApplyOutcome{}, err
	}

	return ApplyOutcome{
		RestartScheduled: true,
		StagedBinary:     stagedBin,
		Message: fmt.Sprintf(
			"Updated codebridged to %s (%s). Restarting service…",
			res.LatestTag, targetExe,
		),
	}, nil
}

func buildUnixManualUpgradeCommand(targetExe, stagedBin, stagedScript string) string {
	if stagedScript != "" {
		return fmt.Sprintf("sudo %s --binary %s --upgrade-only", shellQuote(stagedScript), shellQuote(stagedBin))
	}
	return fmt.Sprintf("sudo install -m 0755 %s %s && sudo systemctl restart codebridged.service", shellQuote(stagedBin), shellQuote(targetExe))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isPermissionError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EROFS)
}

// atomicReplaceExecutable copies stagedBin to a temp file in targetExe's
// directory, swaps it atomically over targetExe, and rolls back on failure.
func atomicReplaceExecutable(stagedBin, targetExe string) error {
	dir := filepath.Dir(targetExe)
	tmpFile, err := os.CreateTemp(dir, ".codebridged-update-*")
	if err != nil {
		return fmt.Errorf("create staging file in %s: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	src, err := os.Open(stagedBin)
	if err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("open staged binary: %w", err)
	}
	if _, err := io.Copy(tmpFile, src); err != nil {
		_ = src.Close()
		_ = tmpFile.Close()
		return fmt.Errorf("copy staged binary: %w", err)
	}
	_ = src.Close()
	if err := tmpFile.Chmod(0o755); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod staging file: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync staging file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close staging file: %w", err)
	}

	backupPath := filepath.Join(dir, fmt.Sprintf(".codebridged-prev-%d", os.Getpid()))
	_ = os.Remove(backupPath)
	hadBackup := false
	if _, statErr := os.Stat(targetExe); statErr == nil {
		if err := os.Link(targetExe, backupPath); err == nil {
			hadBackup = true
			defer func() {
				if hadBackup {
					_ = os.Remove(backupPath)
				}
			}()
		}
	}

	if err := os.Rename(tmpPath, targetExe); err != nil {
		if hadBackup {
			_ = os.Rename(backupPath, targetExe)
			hadBackup = false
		}
		return fmt.Errorf("replace %s: %w", targetExe, err)
	}
	cleanupTmp = false
	return nil
}

// DefaultSelfRestart sends SIGTERM to the current process so systemd/launchd
// cleanly restarts the newly installed binary.
func DefaultSelfRestart() {
	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
}

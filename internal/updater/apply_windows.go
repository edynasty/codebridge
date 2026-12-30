//go:build windows

package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func detectInstallKind(exePath string, _ string) InstallKind {
	if exePath == "" {
		return InstallKindWindowsPortable
	}
	base := strings.ToLower(filepath.Base(exePath))
	dir := filepath.Dir(exePath)
	if base == "codebridged.exe" {
		return InstallKindWindowsDaemon
	}
	if _, err := os.Stat(filepath.Join(dir, "unins000.exe")); err == nil {
		return InstallKindWindowsSetup
	}
	return InstallKindWindowsPortable
}

func (m *Manager) applyPlatform(_ context.Context, res CheckResult, downloadedFile, stageDir string) (ApplyOutcome, error) {
	targetExe, err := m.resolveTargetExecutable()
	if err != nil {
		return ApplyOutcome{}, err
	}
	installDir := filepath.Dir(targetExe)
	appExe := filepath.Join(installDir, "CodeBridge.exe")
	if _, err := os.Stat(appExe); err != nil {
		appExe = targetExe
	}

	lower := strings.ToLower(downloadedFile)
	switch {
	case strings.HasSuffix(lower, ".exe"):
		scriptPath := filepath.Join(stageDir, "apply-setup-update.cmd")
		script := strings.Join([]string{
			"@echo off",
			"setlocal",
			"set COUNT=0",
			":waitloop",
			`tasklist /FI "PID eq %CB_UPD_PID%" 2>NUL | find /I "%CB_UPD_PID%" >NUL`,
			"if not errorlevel 1 (",
			"  set /A COUNT+=1",
			"  if %COUNT% LSS 40 (",
			"    timeout /t 1 /nobreak >NUL",
			"    goto waitloop",
			"  )",
			")",
			`"%CB_UPD_INSTALLER%" /SILENT /SP- /CLOSEAPPLICATIONS /NORESTART /DIR="%CB_UPD_DIR%"`,
			`if exist "%CB_UPD_APP%" start "" "%CB_UPD_APP%"`,
			"endlocal",
			"",
		}, "\r\n")
		if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
			return ApplyOutcome{}, fmt.Errorf("write windows setup helper: %w", err)
		}
		if err := launchDetachedWindowsScript(scriptPath, []string{
			"CB_UPD_PID=" + strconv.Itoa(os.Getpid()),
			"CB_UPD_INSTALLER=" + downloadedFile,
			"CB_UPD_DIR=" + installDir,
			"CB_UPD_APP=" + appExe,
		}); err != nil {
			return ApplyOutcome{}, err
		}
		return ApplyOutcome{
			RestartScheduled: true,
			StagedBinary:     downloadedFile,
			Message:          fmt.Sprintf("Verified %s installer started. CodeBridge will restart automatically.", res.LatestTag),
		}, nil

	case strings.HasSuffix(lower, ".zip"):
		extractedDir := filepath.Join(stageDir, "extracted")
		if err := os.RemoveAll(extractedDir); err != nil {
			return ApplyOutcome{}, fmt.Errorf("clean extract dir: %w", err)
		}
		if err := os.MkdirAll(extractedDir, 0o700); err != nil {
			return ApplyOutcome{}, fmt.Errorf("create extract dir: %w", err)
		}
		wanted := map[string]bool{
			"codebridge.exe":  true,
			"codebridged.exe": true,
		}
		extracted, err := extractZipSelected(downloadedFile, extractedDir, wanted)
		if err != nil {
			return ApplyOutcome{}, fmt.Errorf("extract windows portable archive: %w", err)
		}
		if len(extracted) == 0 {
			return ApplyOutcome{}, errors.New("windows archive did not contain CodeBridge.exe or codebridged.exe")
		}

		scriptPath := filepath.Join(stageDir, "apply-portable-update.cmd")
		script := strings.Join([]string{
			"@echo off",
			"setlocal",
			"set COUNT=0",
			":waitloop",
			`tasklist /FI "PID eq %CB_UPD_PID%" 2>NUL | find /I "%CB_UPD_PID%" >NUL`,
			"if not errorlevel 1 (",
			"  set /A COUNT+=1",
			"  if %COUNT% LSS 40 (",
			"    timeout /t 1 /nobreak >NUL",
			"    goto waitloop",
			"  )",
			")",
			`taskkill /F /IM codebridged.exe >NUL 2>&1`,
			"timeout /t 1 /nobreak >NUL",
			`if exist "%CB_UPD_SRC%\codebridged.exe" copy /Y "%CB_UPD_SRC%\codebridged.exe" "%CB_UPD_DST%\codebridged.exe" >NUL`,
			`if exist "%CB_UPD_SRC%\CodeBridge.exe" copy /Y "%CB_UPD_SRC%\CodeBridge.exe" "%CB_UPD_DST%\CodeBridge.exe" >NUL`,
			`if exist "%CB_UPD_APP%" start "" "%CB_UPD_APP%"`,
			"endlocal",
			"",
		}, "\r\n")
		if err := os.WriteFile(scriptPath, []byte(script), 0o600); err != nil {
			return ApplyOutcome{}, fmt.Errorf("write windows portable updater: %w", err)
		}
		if err := launchDetachedWindowsScript(scriptPath, []string{
			"CB_UPD_PID=" + strconv.Itoa(os.Getpid()),
			"CB_UPD_SRC=" + extractedDir,
			"CB_UPD_DST=" + installDir,
			"CB_UPD_APP=" + appExe,
		}); err != nil {
			return ApplyOutcome{}, err
		}
		return ApplyOutcome{
			RestartScheduled: true,
			StagedBinary:     extractedDir,
			Message:          fmt.Sprintf("Verified %s portable update staged. CodeBridge will restart automatically.", res.LatestTag),
		}, nil

	default:
		return ApplyOutcome{}, fmt.Errorf("unsupported windows release asset: %s", filepath.Base(downloadedFile))
	}
}

func launchDetachedWindowsScript(scriptPath string, extraEnv []string) error {
	comspec := os.Getenv("COMSPEC")
	if strings.TrimSpace(comspec) == "" {
		comspec = "cmd.exe"
	}
	cmd := exec.Command(comspec, "/C", scriptPath)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
		HideWindow:    true,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch windows updater helper: %w", err)
	}
	return nil
}

// DefaultSelfRestart exits cleanly so the detached Windows updater helper can
// replace files and relaunch CodeBridge.
func DefaultSelfRestart() {
	os.Exit(0)
}

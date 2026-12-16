//go:build windows

package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func findWindowsGitBash() string {
	candidates := []string{}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates,
			filepath.Join(pf, "Git", "bin", "bash.exe"),
			filepath.Join(pf, "Git", "usr", "bin", "bash.exe"),
		)
	}
	if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
		candidates = append(candidates,
			filepath.Join(pf86, "Git", "bin", "bash.exe"),
			filepath.Join(pf86, "Git", "usr", "bin", "bash.exe"),
		)
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates, filepath.Join(local, "Programs", "Git", "bin", "bash.exe"))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("bash.exe"); err == nil {
		lower := strings.ToLower(filepath.Clean(p))
		// Avoid WSL's System32\bash.exe launcher which starts a Linux VM.
		if !strings.Contains(lower, `\windows\system32\bash.exe`) && !strings.Contains(lower, `\windowsapps\`) {
			return p
		}
	}
	return ""
}

func nativeBashExecutable() string {
	pref := strings.ToLower(strings.TrimSpace(os.Getenv("CODEBRIDGE_WINDOWS_SHELL")))
	switch pref {
	case "pwsh":
		if p, err := exec.LookPath("pwsh.exe"); err == nil {
			return p
		}
	case "powershell":
		if p, err := exec.LookPath("powershell.exe"); err == nil {
			return p
		}
	case "cmd":
		if p, err := exec.LookPath("cmd.exe"); err == nil {
			return p
		}
	case "bash":
		if b := findWindowsGitBash(); b != "" {
			return b
		}
	}
	if b := findWindowsGitBash(); b != "" {
		return b
	}
	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		return p
	}
	if p, err := exec.LookPath("powershell.exe"); err == nil {
		return p
	}
	if p, err := exec.LookPath("cmd.exe"); err == nil {
		return p
	}
	return "cmd.exe"
}

func nativeShellEnvironment(shell, home, temp string, sandboxed, allowNetwork bool) []string {
	envMap := map[string]string{}
	// Preserve essential Windows system environment variables (SystemRoot,
	// ComSpec, PATHEXT, PATH, ProgramFiles, APPDATA, LOCALAPPDATA, USERPROFILE, etc.).
	for _, kv := range os.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		upper := strings.ToUpper(k)
		if !allowNetwork && (upper == "HTTP_PROXY" || upper == "HTTPS_PROXY" || upper == "ALL_PROXY" || upper == "NO_PROXY") {
			continue
		}
		envMap[k] = v
	}
	envMap["TERM"] = "dumb"
	envMap["PAGER"] = "cat"
	envMap["GIT_PAGER"] = "cat"
	envMap["CI"] = "1"
	envMap["SHELL"] = shell
	if sandboxed {
		if home != "" {
			envMap["HOME"] = home
			envMap["USERPROFILE"] = home
		}
		if temp != "" {
			envMap["TEMP"] = temp
			envMap["TMP"] = temp
			envMap["TMPDIR"] = temp
		}
	}
	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out
}

func createKillOnCloseJob(pid int) uintptr {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	defer windows.CloseHandle(proc)
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return uintptr(job)
}

func terminateNativeProcessGroup(h *runningNativeBash) error {
	if h.jobHandle != 0 {
		_ = windows.TerminateJobObject(windows.Handle(h.jobHandle), 1)
		_ = windows.CloseHandle(windows.Handle(h.jobHandle))
		h.jobHandle = 0
	} else if h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
	}
	select {
	case err := <-h.done:
		return err
	case <-time.After(2 * time.Second):
		if h.cmd.Process != nil {
			_ = h.cmd.Process.Kill()
		}
		return <-h.done
	}
}

func cleanupNativeProcessGroup(h *runningNativeBash) {
	if h.jobHandle != 0 {
		_ = windows.TerminateJobObject(windows.Handle(h.jobHandle), 1)
		_ = windows.CloseHandle(windows.Handle(h.jobHandle))
		h.jobHandle = 0
	}
}

func startNativeBash(command, cwd string, timeout time.Duration, grant *NativeShellGrant) (*runningNativeBash, *nativeBashOutput) {
	fail := func(reason string) (*runningNativeBash, *nativeBashOutput) {
		out := nativeBashOutput{ExitCode: -1, Cwd: cwd, Error: reason}
		return nil, &out
	}
	shell := nativeBashExecutable()
	home, _ := os.UserHomeDir()
	temp := os.TempDir()
	sandboxed := grant != nil && grant.Scope == "project"
	var scratch string
	if sandboxed {
		if !nativeShellPathAllowed(cwd, grant.Roots) {
			return fail("native_shell_scope_denied")
		}
		var err error
		scratch, err = os.MkdirTemp("", "codebridge-shell-")
		if err != nil {
			return fail("sandbox_setup_failed")
		}
		home, temp = filepath.Join(scratch, "home"), filepath.Join(scratch, "tmp")
		if os.MkdirAll(home, 0o700) != nil || os.MkdirAll(temp, 0o700) != nil {
			_ = os.RemoveAll(scratch)
			return fail("sandbox_setup_failed")
		}
	}

	var cmd *exec.Cmd
	base := strings.ToLower(filepath.Base(shell))
	switch base {
	case "bash.exe", "bash":
		cmd = exec.Command(shell, "--noprofile", "--norc")
		cmd.Stdin = strings.NewReader(command + "\n")
	case "pwsh.exe", "powershell.exe":
		cmd = exec.Command(shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "-")
		cmd.Stdin = strings.NewReader(command + "\n")
	default:
		cmd = exec.Command(shell, "/Q", "/C", command)
	}
	cmd.Dir = cwd
	allowNetwork := !sandboxed || (grant != nil && grant.AllowNetwork)
	cmd.Env = nativeShellEnvironment(shell, home, temp, sandboxed, allowNetwork)
	capture := &tailBuffer{}
	cmd.Stdout, cmd.Stderr = capture, capture
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
	cmd.WaitDelay = 2 * time.Second
	started := time.Now()
	if err := cmd.Start(); err != nil {
		if scratch != "" {
			_ = os.RemoveAll(scratch)
		}
		return fail("shell_start_failed")
	}
	job := createKillOnCloseJob(cmd.Process.Pid)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return &runningNativeBash{
		cmd:       cmd,
		capture:   capture,
		cwd:       cwd,
		scratch:   scratch,
		started:   started,
		timeout:   timeout,
		done:      done,
		jobHandle: job,
	}, nil
}

func extractNativeExitCode(state *os.ProcessState) int {
	if state == nil {
		return -1
	}
	return state.ExitCode()
}

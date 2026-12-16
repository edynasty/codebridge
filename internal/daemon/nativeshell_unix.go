//go:build !windows

package daemon

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func nativeShellEnvironment(shell, home, temp string, sandboxed, allowNetwork bool) []string {
	pathEnv := "/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	if !sandboxed {
		pathEnv = buildLegacyNativeShellPATH(home)
	}
	values := map[string]string{
		"HOME": home, "USER": os.Getenv("USER"), "LOGNAME": os.Getenv("LOGNAME"),
		"SHELL": shell, "PATH": pathEnv,
		"TERM": "dumb", "PAGER": "cat", "GIT_PAGER": "cat", "CI": "1", "TMPDIR": temp,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
	}
	for _, key := range []string{"LANG", "LC_ALL", "LC_CTYPE"} {
		if value := os.Getenv(key); value != "" {
			values[key] = value
		}
	}
	if !sandboxed || allowNetwork {
		for _, key := range []string{
			"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
			"http_proxy", "https_proxy", "all_proxy", "no_proxy",
		} {
			if value := os.Getenv(key); value != "" {
				values[key] = value
			}
		}
	}
	out := make([]string, 0, len(values))
	for key, value := range values {
		if value != "" {
			out = append(out, key+"="+value)
		}
	}
	return out
}

func buildLegacyNativeShellPATH(home string) string {
	var entries []string
	seen := make(map[string]bool)
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			return
		}
		seen[dir] = true
		entries = append(entries, dir)
	}
	addIfDir := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			return
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			seen[dir] = true
			entries = append(entries, dir)
		}
	}

	// Core Homebrew & system directories first for predictable lookup latency.
	for _, dir := range []string{
		"/opt/homebrew/bin",
		"/opt/homebrew/sbin",
		"/usr/local/bin",
		"/usr/local/go/bin",
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	} {
		add(dir)
	}

	// Common user & language toolchain directories (without paying login shell startup).
	if strings.TrimSpace(home) != "" {
		for _, dir := range []string{
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, "Library", "pnpm"),
		} {
			addIfDir(dir)
		}
	}
	for _, dir := range []string{
		"/opt/miniconda3/bin",
		"/Library/Frameworks/Python.framework/Versions/Current/bin",
		"/Library/Frameworks/Python.framework/Versions/3.13/bin",
		"/Library/Frameworks/Python.framework/Versions/3.12/bin",
		"/Library/Frameworks/Python.framework/Versions/3.11/bin",
	} {
		addIfDir(dir)
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		add(dir)
	}
	return strings.Join(entries, string(os.PathListSeparator))
}

func nativeBashExecutable() string {
	if info, err := os.Stat("/bin/bash"); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return "/bin/bash"
	}
	return "/bin/sh"
}

func terminateNativeProcessGroup(h *runningNativeBash) error {
	if h.cmd.Process == nil {
		return <-h.done
	}
	_ = syscall.Kill(-h.cmd.Process.Pid, syscall.SIGTERM)
	select {
	case err := <-h.done:
		return err
	case <-time.After(750 * time.Millisecond):
		_ = syscall.Kill(-h.cmd.Process.Pid, syscall.SIGKILL)
		return <-h.done
	}
}

func cleanupNativeProcessGroup(h *runningNativeBash) {
	if h.cmd.Process == nil {
		return
	}
	group := h.cmd.Process.Pid
	if group <= 0 || errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
		return
	}
	_ = syscall.Kill(-group, syscall.SIGTERM)
	deadline := time.Now().Add(750 * time.Millisecond)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(-group, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = syscall.Kill(-group, syscall.SIGKILL)
}

func startNativeBash(command, cwd string, timeout time.Duration, grant *NativeShellGrant) (*runningNativeBash, *nativeBashOutput) {
	fail := func(reason string) (*runningNativeBash, *nativeBashOutput) {
		out := nativeBashOutput{ExitCode: -1, Cwd: cwd, Error: reason}
		return nil, &out
	}
	shell := nativeBashExecutable()
	home, temp := os.Getenv("HOME"), os.Getenv("TMPDIR")
	sandboxed := grant != nil && grant.Scope == "project"
	var scratch string
	var cmd *exec.Cmd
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
		// A fixed non-interactive bash avoids user startup files and zsh's
		// sysctl-write requirement while preserving the bash tool contract.
		shell = "/bin/bash"
		profile := nativeShellSandboxProfile(grant.Roots, scratch, grant.AllowNetwork)
		cmd = exec.Command("/usr/bin/sandbox-exec", "-p", profile, shell, "--noprofile", "--norc")
	} else if filepath.Base(shell) == "bash" {
		// Non-interactive, non-login bash avoids login rc/compinit startup cost
		// (~340ms+ under zsh -l) and POSIX/bash syntax surprises under zsh.
		cmd = exec.Command(shell, "--noprofile", "--norc")
	} else {
		cmd = exec.Command(shell)
	}
	cmd.Dir = cwd
	allowNetwork := !sandboxed || (grant != nil && grant.AllowNetwork)
	cmd.Env = nativeShellEnvironment(shell, home, temp, sandboxed, allowNetwork)
	cmd.Stdin = strings.NewReader(command + "\n")
	capture := &tailBuffer{}
	cmd.Stdout, cmd.Stderr = capture, capture
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	started := time.Now()
	if err := cmd.Start(); err != nil {
		if scratch != "" {
			_ = os.RemoveAll(scratch)
		}
		return fail("shell_start_failed")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	return &runningNativeBash{
		cmd:     cmd,
		capture: capture,
		cwd:     cwd,
		scratch: scratch,
		started: started,
		timeout: timeout,
		done:    done,
	}, nil
}

func extractNativeExitCode(state *os.ProcessState) int {
	if state == nil {
		return -1
	}
	code := state.ExitCode()
	if code < 0 {
		if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
	}
	return code
}

package daemon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProbeResult reports one fixed harness or same-process native probe run.
type ProbeResult struct {
	Probe    string   `json:"probe"`
	Argv     []string `json:"argv"`
	ExitCode int      `json:"exit_code"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
	TimedOut bool     `json:"timed_out"`
	Err      string   `json:"error,omitempty"`
}

// probeBinaryProbes are the probes executed by the standalone probe binary.
var probeBinaryProbes = map[string]bool{
	"permissions":   true,
	"signing":       true,
	"native-host":   true,
	"harness":       true,
	"lock-state":    true,
	"input-monitor": true,
	"list":          true,
	"all":           true,
}

// KnownProbes lists the accepted probe names.
func KnownProbes() []string {
	out := make([]string, 0, len(probeBinaryProbes)+2)
	for name := range probeBinaryProbes {
		out = append(out, name)
	}
	out = append(out, "daemon-permissions", "daemon-files-folders")
	return out
}

// ProbeEnabled reports whether the debug-gated probe method is available.
func (d *Daemon) ProbeEnabled() bool {
	return d.cfg.Phase0Debug && strings.TrimSpace(d.cfg.Phase0ProbePath) != ""
}

// ProbeBinary resolves the probe binary for a probe name: the harness binary for
// "harness" when configured, otherwise the standalone probe binary.
func (d *Daemon) ProbeBinary(probe string) string {
	if probe == "harness" && strings.TrimSpace(d.cfg.Phase0HarnessPath) != "" {
		return d.cfg.Phase0HarnessPath
	}
	return d.cfg.Phase0ProbePath
}

// RunPhase0Probe runs fixed native diagnostics in the daemon or spawns the
// exact configured harness with fixed argv. Callers cannot supply executable
// paths or extra argv; native calls never spawn a permission-test child.
func (d *Daemon) RunPhase0Probe(ctx context.Context, probe string, timeoutMS int) (ProbeResult, error) {
	// DAEMON_COMPUTER_TCC_MUST_BE_NONE: fail closed at this execution boundary. A daemon
	// holding any Computer privilege must not run diagnostics that could exercise it.
	if d.guardAllowForTests != true && d.GuardUnsafe() {
		return ProbeResult{}, fmt.Errorf(
			"host_permission_conflict: daemon holds a Computer TCC privilege; remove Screen Recording / Accessibility / Input Monitoring grants for the daemon and restart",
		)
	}
	native := probe == "daemon-permissions" || probe == "daemon-files-folders"
	if !probeBinaryProbes[probe] && !native {
		return ProbeResult{}, fmt.Errorf("unknown probe %q", probe)
	}
	if !d.ProbeEnabled() {
		return ProbeResult{}, fmt.Errorf("probe method is disabled (set CODEBRIDGE_PHASE0_DEBUG=1 and CODEBRIDGE_PHASE0_PROBE)")
	}
	if native {
		if err := ctx.Err(); err != nil {
			return ProbeResult{}, err
		}
		return runDaemonPermissionProbe(probe)
	}
	binary := d.ProbeBinary(probe)
	if !filepath.IsAbs(binary) {
		return ProbeResult{}, fmt.Errorf("probe binary %q must be an absolute path", binary)
	}
	fi, err := os.Stat(binary)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("probe binary %q: %w", binary, err)
	}
	if fi.IsDir() || fi.Mode()&0o111 == 0 {
		return ProbeResult{}, fmt.Errorf("probe binary %q is not an executable file", binary)
	}
	timeout := d.cfg.ProbeTimeout
	if timeoutMS > 0 {
		timeout = time.Duration(timeoutMS) * time.Millisecond
	}
	argv := []string{binary, probe, "--json"}
	res := runFixed(ctx, probe, argv, timeout)
	return ProbeResult{
		Probe:    probe,
		Argv:     res.Argv,
		ExitCode: res.ExitCode,
		Stdout:   res.Stdout,
		Stderr:   res.Stderr,
		TimedOut: res.TimedOut,
		Err:      res.Err,
	}, nil
}

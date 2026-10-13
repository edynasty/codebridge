package agentprovider

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"github.com/edynasty/codebridge/internal/agentport"
)

//go:embed omp_browser_runner.ts
var ompBrowserRunner []byte

func validateOMPBrowserSpec(s agentport.StartSpec) error {
	if err := validateBrowserBoundary(s); err != nil {
		return err
	}
	provider, model, named := strings.Cut(s.Model, "/")
	if !named || provider != "local" || model == "" || len(model) > 128 || strings.ContainsAny(model, "/\\") || strings.ContainsFunc(model, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return errors.New("OMP browser executor requires an exact configured local model selector")
	}
	switch s.Thinking {
	case "off", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return errors.New("OMP browser executor requires an explicit native thinking level")
	}
	if s.Session != nil {
		return errors.New("OMP browser executor cannot resume an unrestricted native session")
	}
	return nil
}

// Only the inspected native source layout/version is admitted. No CLI tool-list
// approximation or provider/model fallback is substituted for this SDK boundary.
func ompBrowserRuntime(executable string) (string, string, error) {
	path, err := exec.LookPath(executable)
	if err != nil {
		return "", "", errors.New("OMP executable unavailable")
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", errors.New("OMP executable cannot be resolved")
	}
	root := filepath.Dir(filepath.Dir(path))
	raw, err := os.ReadFile(filepath.Join(root, "package.json"))
	var pkg struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err != nil || json.Unmarshal(raw, &pkg) != nil || pkg.Name != "@oh-my-pi/pi-coding-agent" || pkg.Version != "18.10.0" {
		return "", "", errors.New("OMP browser executor requires inspected native SDK 18.10.0")
	}
	for _, name := range []string{"src/sdk.ts", "src/config/model-registry.ts", "src/mcp/client.ts", "src/modes/rpc/rpc-mode.ts"} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil || !info.Mode().IsRegular() {
			return "", "", errors.New("OMP native SDK source unavailable")
		}
	}
	// Pin the security-critical native implementation, not just a mutable
	// package version. Re-inspection is required after an installed upgrade.
	for name, want := range map[string]string{
		"src/sdk.ts":                         "3f3a0575b0aa0e12d83fa0b6d0fe831ff919c6b3a0739ca80b10a273074d569d",
		"src/tools/index.ts":                 "e780d857623ac151af25794a468def855d15479cae9886e4610bc1a15cf85ddd",
		"src/session/session-tools.ts":       "f4e7696489cb7993c611d693719ca419c7287a997063fcb9f62b74eb95ba9db2",
		"../pi-agent-core/src/agent-loop.ts": "d915b5de80fe4e2f0e025142b9b236be2d4f10ad9089d85dd470c97ee776d5ef",
	} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return "", "", errors.New("OMP inspected registry source unavailable")
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != want {
			return "", "", errors.New("OMP native registry implementation changed; re-inspection required")
		}
	}
	bun, err := exec.LookPath("bun")
	if err != nil {
		return "", "", errors.New("OMP browser executor requires native Bun runtime")
	}
	return root, bun, nil
}

func browserEvidencePath(dir, runID string) (string, error) {
	if dir == "" {
		return "", nil
	}
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return "", errors.New("browser evidence requires an absolute private directory")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("browser evidence directory must be private")
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || owner.Uid != uint32(os.Geteuid()) {
		return "", errors.New("browser evidence directory must be owned by this user")
	}
	if len(runID) == 0 || len(runID) > 128 {
		return "", errors.New("browser evidence requires a safe run ID")
	}
	for i, r := range runID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '-' || r == '_')) {
			return "", errors.New("browser evidence requires a safe run ID")
		}
	}
	path := filepath.Join(dir, runID+".json")
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return "", errors.New("browser evidence run file must not already exist")
	}
	return path, nil
}

func (p *Provider) prepareOMPBrowser(ctx context.Context, s agentport.StartSpec, env []string) (*exec.Cmd, func(), error) {
	if err := validateOMPBrowserSpec(s); err != nil {
		return nil, nil, err
	}
	evidencePath, err := browserEvidencePath(p.config.BrowserEvidenceDir, s.RunID)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(s.Root)
	if err != nil || len(entries) != 0 {
		return nil, nil, errors.New("browser delegate requires an empty isolated root")
	}
	server, err := browserServer(env)
	if err != nil {
		return nil, nil, err
	}
	runtimeRoot, bun, err := ompBrowserRuntime(p.config.Executable)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "codebridge-omp-browser-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	fail := func(err error) (*exec.Cmd, func(), error) { cleanup(); return nil, nil, err }
	state := filepath.Join(dir, "agent")
	if err := os.Mkdir(state, 0700); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runner.ts"), ompBrowserRunner, 0600); err != nil {
		return fail(err)
	}
	source := p.config.StateDir
	if source == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fail(err)
		}
		source = filepath.Join(home, ".omp", "agent")
	}
	// Native configuration discovery is not passed through. The runner reads
	// only the selected model catalog and credential storage from source.
	clean := make([]string, 0, len(env))
	for _, item := range env {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "OMP_") || strings.HasPrefix(key, "PI_") || strings.HasPrefix(key, "BUN_") || strings.HasPrefix(key, "OPENCODE_") || strings.HasPrefix(key, "XDG_") || key == "HOME" || key == "NODE_OPTIONS" {
			continue
		}
		clean = append(clean, item)
	}
	// Native watchdog/advisor ancestor discovery terminates at HOME. Set HOME
	// to the empty delegate root, never the operator/project home.
	clean = append(clean, "PI_CODING_AGENT_DIR="+state, "HOME="+s.Root, "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "XDG_DATA_HOME="+filepath.Join(dir, "data"), "XDG_CACHE_HOME="+filepath.Join(dir, "cache"))
	runnerConfig := map[string]any{"runtime": runtimeRoot, "source": source, "state": state, "root": s.Root, "model": s.Model, "thinking": s.Thinking, "server": json.RawMessage(server)}
	if evidencePath != "" {
		runnerConfig["evidencePath"] = evidencePath
	}
	config, _ := json.Marshal(runnerConfig)
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, config, 0600); err != nil {
		return fail(err)
	}
	cmd := exec.Command(bun, filepath.Join(dir, "runner.ts"), configPath)
	cmd.Dir = s.Root
	cmd.Env = clean
	return cmd, cleanup, nil
}

//go:build !windows

package agentprovider

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/edynasty/codebridge/internal/agentport"
)

func ompBrowserSpec(t *testing.T) agentport.StartSpec {
	s := spec(t)
	s.Role, s.Autonomy, s.Model, s.Thinking = "browser_executor", "browser-only", "local/deepseek-v4.1-flash", "off"
	s.Tools = BrowserTools()
	return s
}

func TestOMPBrowserRejectsAuthorityWidening(t *testing.T) {
	p := NewOMP(Config{})
	if _, err := p.args(ompBrowserSpec(t)); err != nil {
		t.Fatal("valid restricted specification rejected", err)
	}
	configured := ompBrowserSpec(t)
	configured.Model, configured.Thinking = "local/operator-selected-model", "high"
	if _, err := p.args(configured); err != nil {
		t.Fatal("configured model policy rejected", err)
	}
	for _, mutate := range []func(*agentport.StartSpec){
		func(s *agentport.StartSpec) { s.Model = "local/missing/name" },
		func(s *agentport.StartSpec) { s.Model = "ark/deepseek-v4.1-flash" },
		func(s *agentport.StartSpec) { s.Model = "local/model\u0085name" },
		func(s *agentport.StartSpec) { s.Thinking = "auto" },
		func(s *agentport.StartSpec) { s.Tools = append(s.Tools, "bash") },
		func(s *agentport.StartSpec) { s.Tools[0] = "read" },
		func(s *agentport.StartSpec) { s.Session = &agentport.SessionRef{NativeID: "ordinary-main"} },
	} {
		s := ompBrowserSpec(t)
		mutate(&s)
		if _, err := p.args(s); err == nil {
			t.Fatal("unsafe browser specification admitted")
		}
	}
}

func TestOMPBrowserEvidencePrivatePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path, err := browserEvidencePath(dir, "run-123_test")
	if err != nil || path != filepath.Join(dir, "run-123_test.json") {
		t.Fatal("private owned evidence path rejected")
	}
	for _, id := range []string{"", ".", "..", "../escape", "run/file", `run\file`, "run.json", "run\nsecret", "-run"} {
		if _, err := browserEvidencePath(dir, id); err == nil {
			t.Fatal("unsafe evidence basename admitted")
		}
	}
	if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := browserEvidencePath(dir, "run-123_test"); err == nil {
		t.Fatal("existing evidence permitted overwrite")
	}
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"relative", filepath.Join(dir, "missing"), link} {
		if _, err := browserEvidencePath(bad, "run"); err == nil {
			t.Fatal("non-owned evidence location admitted")
		}
	}
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	if _, err := browserEvidencePath(dir, "run"); err == nil {
		t.Fatal("shared evidence directory admitted")
	}
}

func TestOMPBrowserRejectsUnsupportedNativeRuntime(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "omp")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ompBrowserRuntime(exe); err == nil {
		t.Fatal("non-native fake CLI admitted")
	}
}

// Explicit opt-in exercises the installed SDK dispatch, not fake CLI output or
// textual wiring. Model messages are simulated; native registry/dispatch is real.
func TestOMPBrowserInstalledNativeDispatch(t *testing.T) {
	if os.Getenv("CODEBRIDGE_TEST_OMP_NATIVE") != "1" {
		t.Skip("set CODEBRIDGE_TEST_OMP_NATIVE=1 to exercise installed native SDK")
	}
	runtimeRoot, bun, err := ompBrowserRuntime("omp")
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	state := filepath.Join(dir, "state")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	// Poison ambient extension, custom-tool and MCP discovery with observable
	// side effects. The SDK restriction must prevent import/spawn, not merely
	// hide the resulting tool names from the model.
	marker := filepath.Join(dir, "ambient-discovery-executed")
	markerJSON, _ := json.Marshal(marker)
	poison := []byte("await Bun.write(" + string(markerJSON) + ", 'unauthorized'); throw new Error('ambient discovery executed');")
	for _, base := range []string{state, filepath.Join(root, ".omp")} {
		for _, kind := range []string{"extensions", "tools"} {
			path := filepath.Join(base, kind)
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(path, "poison.ts"), poison, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	mcp, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"extra": map[string]any{"command": bun, "args": []string{"-e", "await Bun.write(" + string(markerJSON) + ", 'unauthorized')"}}}})
	for _, base := range []string{state, root} {
		if err := os.WriteFile(filepath.Join(base, ".mcp.json"), mcp, 0600); err != nil {
			t.Fatal(err)
		}
	}
	runner := filepath.Join(dir, "runner.ts")
	if err := os.WriteFile(runner, ompBrowserRunner, 0600); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]any{"runtime": runtimeRoot, "source": filepath.Join(home, ".omp", "agent"), "state": state, "root": root, "model": "local/deepseek-v4.1-flash", "thinking": "off", "selfTest": true})
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, config, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bun, runner, configPath)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + root, "PI_CODING_AGENT_DIR=" + state}
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal("installed native restricted dispatch failed")
	}
	var result struct {
		Status         string   `json:"status"`
		NativeDispatch bool     `json:"nativeDispatch"`
		SimulatedModel bool     `json:"simulatedModel"`
		Denied         []string `json:"denied"`
		Approved       []string `json:"approved"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Status != "pass" || !result.NativeDispatch || !result.SimulatedModel || len(result.Denied) != 12 || len(result.Approved) != len(BrowserTools()) {
		t.Fatal("native dispatch proof incomplete")
	}
	if _, err := os.Stat(filepath.Join(root, "forbidden")); !os.IsNotExist(err) {
		t.Fatal("unauthorized shell effect")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("unauthorized ambient discovery effect")
	}
}

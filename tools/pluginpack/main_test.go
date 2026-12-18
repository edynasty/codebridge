package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packageDir is the checked-in package the tests build from, relative to this
// test's working directory.
const packageDir = "../../deploy/agent-plugin"

func testOptions() options {
	return options{PackageDir: packageDir, Version: "0.1.0"}
}

func TestBuildFilesWithChatGPTApp(t *testing.T) {
	opts := testOptions()
	opts.MCPURL = "https://codebridge.example.com/mcp"
	opts.AppID = "plugin_asdk_app_abc123"
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files[".app.json"]; !ok {
		t.Fatal("expected .app.json")
	}

	var app struct {
		Apps map[string]struct {
			ID string `json:"id"`
		} `json:"apps"`
	}
	if err := json.Unmarshal(files[".app.json"], &app); err != nil {
		t.Fatal(err)
	}
	shipped, err := os.ReadFile(filepath.Join(packageDir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shippedManifest map[string]any
	if err := json.Unmarshal(shipped, &shippedManifest); err != nil {
		t.Fatal(err)
	}
	pluginName, _ := shippedManifest["name"].(string)
	if got := app.Apps[pluginName].ID; got != "asdk_app_abc123" {
		t.Fatalf("app id for %q = %q, want asdk_app_abc123", pluginName, got)
	}

	var plugin map[string]any
	if err := json.Unmarshal(files["plugin.json"], &plugin); err != nil {
		t.Fatal(err)
	}
	ext := plugin["extensions"].(map[string]any)["com.openai"].(map[string]any)
	if got := ext["apps"]; got != "./.app.json" {
		t.Fatalf("portable apps path = %#v", got)
	}

	var compat map[string]any
	if err := json.Unmarshal(files[".codex-plugin/plugin.json"], &compat); err != nil {
		t.Fatal(err)
	}
	if got := compat["apps"]; got != "./.app.json" {
		t.Fatalf("compat apps path = %#v", got)
	}
	if got := compat["mcpServers"]; got != "./.mcp.json" {
		t.Fatalf("compat mcpServers path = %#v", got)
	}
}

func TestBuildFilesWithoutAppOmitsChatGPTMapping(t *testing.T) {
	opts := testOptions()
	opts.MCPURL = "https://codebridge.example.com/mcp"
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files[".app.json"]; ok {
		t.Fatal("did not expect .app.json")
	}
	var plugin map[string]any
	if err := json.Unmarshal(files["plugin.json"], &plugin); err != nil {
		t.Fatal(err)
	}
	ext := plugin["extensions"].(map[string]any)["com.openai"].(map[string]any)
	if _, ok := ext["apps"]; ok {
		t.Fatal("portable manifest must not declare missing .app.json")
	}
	var compat map[string]any
	if err := json.Unmarshal(files[".codex-plugin/plugin.json"], &compat); err != nil {
		t.Fatal(err)
	}
	if _, ok := compat["apps"]; ok {
		t.Fatal("codex manifest must not declare missing .app.json")
	}
}

// The generated package must carry the checked-in package's metadata rather
// than a second copy of it: the shipped interface text and every non-manifest
// file (skills, assets, scripts) come from deploy/agent-plugin.
func TestBuildFilesCarriesCheckedInPackage(t *testing.T) {
	opts := testOptions()
	opts.MCPURL = "https://codebridge.example.com/mcp"
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatal(err)
	}

	shipped, err := os.ReadFile(filepath.Join(packageDir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(shipped, &want); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(files["plugin.json"], &got); err != nil {
		t.Fatal(err)
	}
	wantExt := want["extensions"].(map[string]any)["com.openai"].(map[string]any)["interface"].(map[string]any)
	gotExt := got["extensions"].(map[string]any)["com.openai"].(map[string]any)["interface"].(map[string]any)
	for _, key := range []string{"displayName", "longDescription", "capabilities"} {
		if gotExt[key] == nil {
			t.Fatalf("generated interface lost %s", key)
		}
		if wantJSON, gotJSON := mustJSON(t, wantExt[key]), mustJSON(t, gotExt[key]); wantJSON != gotJSON {
			t.Fatalf("interface %s = %s, want %s", key, gotJSON, wantJSON)
		}
	}
	if got["version"] != "0.1.0" {
		t.Fatalf("version = %#v", got["version"])
	}

	for _, name := range []string{"README.md", "assets/logo.png", "skills/codebridge-ops/SKILL.md", "skills/codebridge-write/SKILL.md", "skills/codebridge-subagent/SKILL.md", "scripts/verify-plugin.sh"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("package missing %s", name)
		}
	}
}

func TestBuildFilesDefaultsToCheckedInVersion(t *testing.T) {
	opts := testOptions()
	opts.MCPURL = "https://codebridge.example.com/mcp"
	opts.Version = ""
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatal(err)
	}
	shipped, err := os.ReadFile(filepath.Join(packageDir, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(shipped, &want); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(files["plugin.json"], &got); err != nil {
		t.Fatal(err)
	}
	if got["version"] != want["version"] {
		t.Fatalf("version = %#v, want the checked-in %#v", got["version"], want["version"])
	}
	var compat map[string]any
	if err := json.Unmarshal(files[".codex-plugin/plugin.json"], &compat); err != nil {
		t.Fatal(err)
	}
	if compat["version"] != want["version"] {
		t.Fatalf("codex version = %#v, want %#v", compat["version"], want["version"])
	}
}

func TestMCPManifestsKeepTheirSpecTransports(t *testing.T) {
	opts := testOptions()
	opts.MCPURL = "https://codebridge.example.com/mcp"
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatal(err)
	}
	var portable map[string]any
	if err := json.Unmarshal(files["mcp.json"], &portable); err != nil {
		t.Fatal(err)
	}
	server := portable["mcpServers"].(map[string]any)["codebridge"].(map[string]any)
	if server["type"] != "streamable-http" {
		t.Fatalf("portable type = %#v", server["type"])
	}
	if server["url"] != "https://codebridge.example.com/mcp" {
		t.Fatalf("portable url = %#v", server["url"])
	}

	var legacy map[string]any
	if err := json.Unmarshal(files[".mcp.json"], &legacy); err != nil {
		t.Fatal(err)
	}
	legacyServer := legacy["mcpServers"].(map[string]any)["codebridge"].(map[string]any)
	if legacyServer["type"] != "http" {
		t.Fatalf("legacy type = %#v", legacyServer["type"])
	}
	if legacyServer["url"] != "https://codebridge.example.com/mcp" {
		t.Fatalf("legacy url = %#v", legacyServer["url"])
	}
}

func TestRejectsUnsafeOrWrongMCPURL(t *testing.T) {
	for _, raw := range []string{
		"",
		"http://codebridge.example.com/mcp",
		"https://user:pass@codebridge.example.com/mcp",
		"https://codebridge.example.com/agent",
		"https://codebridge.example.com/mcp?token=secret",
	} {
		t.Run(strings.ReplaceAll(raw, "/", "_"), func(t *testing.T) {
			if _, err := validateMCPURL(raw); err == nil {
				t.Fatalf("validateMCPURL(%q) succeeded", raw)
			}
		})
	}
}

func TestWriteZipContainsExpectedFiles(t *testing.T) {
	opts := testOptions()
	opts.MCPURL = "https://codebridge.example.com/mcp"
	opts.AppID = "plugin_asdk_app_zip123"
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "codebridge-plugin.zip")
	if err := writeFiles(path, files); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	seen := map[string]bool{}
	for _, f := range zr.File {
		seen[f.Name] = true
	}
	for name := range files {
		if !seen[name] {
			t.Fatalf("zip missing %s", name)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Fatalf("zip not written: info=%v err=%v", info, err)
	}
}

func TestPluginIdentityRejectsMismatchedManifestNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".codex-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"name":"existing-plugin"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".codex-plugin", "plugin.json"), []byte(`{"name":"different-plugin"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := pluginIdentity(dir); err == nil {
		t.Fatal("mismatched plugin manifest names were accepted")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUnifiedTarGzMatchesExpectedLayoutAndPassesVerifyScript(t *testing.T) {
	opts := options{
		Mode:       modeUnified,
		PackageDir: "../../deploy/agent-plugin-v2",
		Version:    "1.0.23",
	}
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatalf("buildFiles unified: %v", err)
	}
	if _, ok := files["mcp.json"]; ok {
		t.Fatal("unified package must omit mcp.json")
	}
	if _, ok := files[".mcp.json"]; ok {
		t.Fatal("unified package must omit .mcp.json")
	}
	for _, want := range []string{
		".app.json",
		"plugin.json",
		".codex-plugin/plugin.json",
		"README.md",
		"assets/logo.png",
		"scripts/verify-plugin.sh",
		"skills/codebridge-code/SKILL.md",
		"skills/codebridge-messaging/SKILL.md",
		"skills/codebridge-setup/SKILL.md",
	} {
		if _, ok := files[want]; !ok {
			t.Fatalf("unified package missing %s", want)
		}
	}

	// Write deterministic .tar.gz and verify all entries can be extracted.
	tmp := t.TempDir()
	tgzPath := filepath.Join(tmp, "codebridge-unified-1.0.23.tar.gz")
	if err := writeFiles(tgzPath, files); err != nil {
		t.Fatalf("writeFiles tar.gz: %v", err)
	}
	f, err := os.Open(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	seen := map[string]bool{}
	extractDir := filepath.Join(tmp, "extracted")
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[hdr.Name] = true
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(extractDir, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, os.FileMode(hdr.Mode)); err != nil {
			t.Fatal(err)
		}
	}
	for name := range files {
		if !seen[name] {
			t.Fatalf("tar.gz missing %s", name)
		}
	}

	// Run the generated scripts/verify-plugin.sh inside the extracted archive.
	cmd := exec.Command("bash", filepath.Join(extractDir, "scripts", "verify-plugin.sh"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated verify-plugin.sh failed: %v\n%s", err, string(out))
	}
}

func TestGeminiSkillsZipContainsCleanSkillsWithoutOpenAIMetadata(t *testing.T) {
	opts := options{
		Mode:       modeGeminiSkills,
		PackageDir: "../../deploy/agent-plugin-v2",
		Version:    "1.0.23",
	}
	files, err := buildFiles(opts)
	if err != nil {
		t.Fatalf("buildFiles gemini-skills: %v", err)
	}
	for _, want := range []string{
		"SKILL.md",
		"README.md",
		"references/codebridge-setup.md",
		"references/codebridge-code.md",
		"references/codebridge-messaging.md",
		"references/codebridge-projects.md",
		"references/codebridge-desktop.md",
		"references/codebridge-browser.md",
		"references/codebridge-agent.md",
	} {
		if _, ok := files[want]; !ok {
			t.Fatalf("gemini skills missing %s", want)
		}
	}
	rootSkill := string(files["SKILL.md"])
	if !strings.HasPrefix(rootSkill, "---\nname: codebridge\ndescription: ") {
		t.Fatalf("root SKILL.md must start with kebab-case YAML frontmatter, got:\n%s", rootSkill[:min(len(rootSkill), 160)])
	}
	for name, content := range files {
		if strings.Contains(name, "openai.yaml") || strings.Contains(name, ".codex-plugin") || name == ".app.json" || name == "mcp.json" {
			t.Fatalf("gemini skills zip must not contain OpenAI-only file %s", name)
		}
		if !strings.HasSuffix(name, ".md") {
			t.Fatalf("gemini skills must only contain Gemini-allowed .md files, found %s", name)
		}
		if strings.HasPrefix(name, "references/") && strings.HasPrefix(string(content), "---\n") {
			t.Fatalf("reference file %s must strip sub-skill YAML frontmatter", name)
		}
	}

	zipPath := filepath.Join(t.TempDir(), "codebridge-gemini-skills-1.0.23.zip")
	if err := writeFiles(zipPath, files); err != nil {
		t.Fatalf("writeFiles gemini zip: %v", err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != len(files) {
		t.Fatalf("zip entries = %d, want %d", len(zr.File), len(files))
	}
	if zr.File[0].Name != "SKILL.md" {
		t.Fatalf("first zip entry = %q, want SKILL.md", zr.File[0].Name)
	}
}

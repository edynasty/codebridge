// Command pluginpack assembles installable CodeBridge plugin and skill packages:
//   - mode=plugin (default): portable/Codex/ChatGPT plugin from deploy/agent-plugin(-v2)
//   - mode=unified: ChatGPT/Codex codebridge-unified .tar.gz / .zip (app-binding only, no mcp.json)
//   - mode=gemini-skills: standalone Gemini-compatible skills.zip (clean codebridge-*/SKILL.md + README)
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	defaultPackageDir      = "deploy/agent-plugin"
	defaultV2PackageDir    = "deploy/agent-plugin-v2"
	defaultUnifiedName     = "codebridge-unified"
	defaultUnifiedAppID    = "asdk_app_6aebba6fa8c88191bcaec58a39ff7bcf"
	defaultUnifiedVersion  = "1.0.23"
	defaultDeveloperName   = "tang xingpeng"
	defaultDeveloperEmail  = "54txp1997@gmail.com"
	modePlugin             = "plugin"
	modeUnified            = "unified"
	modeGeminiSkills       = "gemini-skills"
)

// manifests are the files pluginpack regenerates; every other file in the
// package directory is copied verbatim.
var manifests = map[string]bool{
	"plugin.json":               true,
	"mcp.json":                  true,
	".mcp.json":                 true,
	".app.json":                 true,
	".codex-plugin/plugin.json": true,
}

var appIDPattern = regexp.MustCompile(`^(asdk_app_|connector_|templated_apps_)[A-Za-z0-9][A-Za-z0-9_-]*$`)

type options struct {
	Mode           string
	MCPURL         string
	AppID          string
	PluginName     string
	DeveloperName  string
	DeveloperEmail string
	Out            string
	Version        string
	PackageDir     string
}

func main() {
	var opts options
	flag.StringVar(&opts.Mode, "mode", modePlugin, "packaging mode: plugin | unified | gemini-skills")
	flag.StringVar(&opts.MCPURL, "mcp-url", "", "public CodeBridge MCP endpoint, for example https://codebridge.example.com/mcp (required for mode=plugin)")
	flag.StringVar(&opts.AppID, "app-id", "", "optional ChatGPT registered MCP technical ID (plugin_asdk_app_... or asdk_app_...)")
	flag.StringVar(&opts.PluginName, "plugin-name", "", "override plugin identity name (defaults to codebridge-unified in mode=unified)")
	flag.StringVar(&opts.DeveloperName, "developer-name", defaultDeveloperName, "developer name for mode=unified manifests")
	flag.StringVar(&opts.DeveloperEmail, "developer-email", defaultDeveloperEmail, "developer email for mode=unified manifests")
	flag.StringVar(&opts.Out, "out", "dist/codebridge-plugin", "output directory, .zip, or .tar.gz file")
	flag.StringVar(&opts.Version, "version", "", "plugin/skills package version; defaults to checked-in version (or 1.0.23 for unified/gemini-skills)")
	flag.StringVar(&opts.PackageDir, "package-dir", "", "checked-in plugin package directory to build from")
	flag.Parse()

	files, err := buildFiles(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pluginpack:", err)
		os.Exit(2)
	}
	if err := writeFiles(opts.Out, files); err != nil {
		fmt.Fprintln(os.Stderr, "pluginpack:", err)
		os.Exit(1)
	}
	mode := normalizeMode(opts.Mode)
	switch mode {
	case modeUnified:
		fmt.Printf("generated %s (codebridge-unified ChatGPT/Codex archive)\n", opts.Out)
	case modeGeminiSkills:
		fmt.Printf("generated %s (Gemini skills archive)\n", opts.Out)
	default:
		if strings.TrimSpace(opts.AppID) == "" {
			fmt.Printf("generated %s (portable/Codex MCP package; ChatGPT registered-app mapping not included)\n", opts.Out)
			return
		}
		fmt.Printf("generated %s (ChatGPT + Codex package)\n", opts.Out)
	}
}

func normalizeMode(raw string) string {
	m := strings.ToLower(strings.TrimSpace(raw))
	if m == "" {
		return modePlugin
	}
	return m
}

// buildFiles returns the package as a path -> content map keyed by the path
// inside the package root.
func buildFiles(opts options) (map[string][]byte, error) {
	switch normalizeMode(opts.Mode) {
	case modePlugin:
		return buildStandardPluginFiles(opts)
	case modeUnified:
		return buildUnifiedPluginFiles(opts)
	case modeGeminiSkills:
		return buildGeminiSkillsFiles(opts)
	default:
		return nil, fmt.Errorf("unsupported --mode %q (expected plugin, unified, or gemini-skills)", opts.Mode)
	}
}

func buildStandardPluginFiles(opts options) (map[string][]byte, error) {
	mcpURL, err := validateMCPURL(opts.MCPURL)
	if err != nil {
		return nil, err
	}
	version := strings.TrimSpace(opts.Version)
	appID, err := normalizeAppID(opts.AppID)
	if err != nil {
		return nil, err
	}
	dir := strings.TrimSpace(opts.PackageDir)
	if dir == "" {
		dir = defaultPackageDir
	}
	if version == "" {
		// Default to the version the checked-in package already carries, so a
		// rebuild never silently downgrades a released package.
		doc, err := readManifest(dir, "plugin.json")
		if err != nil {
			return nil, err
		}
		version, _ = doc["version"].(string)
		version = strings.TrimSpace(version)
		if version == "" {
			return nil, errors.New("version is required")
		}
	}

	pluginName, err := pluginIdentity(dir)
	if err != nil {
		return nil, err
	}

	files := map[string][]byte{}
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			return nil
		}
		if entry.Name() == ".DS_Store" || manifests[rel] {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = data
		return nil
	})
	if err != nil {
		return nil, err
	}

	// plugin.json and .codex-plugin/plugin.json carry the version; the app
	// binding is added only when the caller supplied a registered app id, so a
	// portable package never references a missing .app.json.
	for _, name := range []string{"plugin.json", ".codex-plugin/plugin.json"} {
		doc, err := readManifest(dir, name)
		if err != nil {
			return nil, err
		}
		doc["version"] = version
		if appID == "" {
			delete(doc, "apps")
			if ext, ok := doc["extensions"].(map[string]any); ok {
				if openai, ok := ext["com.openai"].(map[string]any); ok {
					delete(openai, "apps")
				}
			}
		} else {
			if name == "plugin.json" {
				openai, err := nestedObject(doc, "extensions", "com.openai")
				if err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				openai["apps"] = "./.app.json"
			} else {
				doc["apps"] = "./.app.json"
			}
		}
		if files[name], err = marshalJSON(doc); err != nil {
			return nil, fmt.Errorf("marshal %s: %w", name, err)
		}
	}

	// Both MCP manifests keep the transport their spec requires; only the
	// endpoint is deployment-specific.
	for _, name := range []string{"mcp.json", ".mcp.json"} {
		doc, err := readManifest(dir, name)
		if err != nil {
			return nil, err
		}
		server, err := nestedObject(doc, "mcpServers", "codebridge")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		server["url"] = mcpURL
		if files[name], err = marshalJSON(doc); err != nil {
			return nil, fmt.Errorf("marshal %s: %w", name, err)
		}
	}

	if appID != "" {
		doc, err := readManifest(dir, ".app.json")
		if err != nil {
			return nil, err
		}
		binding, err := nestedObject(doc, "apps", pluginName)
		if err != nil {
			return nil, err
		}
		binding["id"] = appID
		b, err := marshalJSON(doc)
		if err != nil {
			return nil, fmt.Errorf("marshal .app.json: %w", err)
		}
		files[".app.json"] = b
	}
	return files, nil
}

// buildUnifiedPluginFiles builds the codebridge-unified archive matching the
// ChatGPT/Codex unified workspace package layout (app-binding via .app.json,
// no mcp.json/.mcp.json, full V2 skills + high-res logo + verify-plugin.sh).
func buildUnifiedPluginFiles(opts options) (map[string][]byte, error) {
	dir := strings.TrimSpace(opts.PackageDir)
	if dir == "" {
		dir = defaultV2PackageDir
	}
	pluginName := strings.TrimSpace(opts.PluginName)
	if pluginName == "" {
		pluginName = defaultUnifiedName
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = defaultUnifiedVersion
	}
	rawAppID := strings.TrimSpace(opts.AppID)
	if rawAppID == "" {
		rawAppID = defaultUnifiedAppID
	}
	appID, err := normalizeAppID(rawAppID)
	if err != nil {
		return nil, err
	}
	devName := strings.TrimSpace(opts.DeveloperName)
	if devName == "" {
		devName = defaultDeveloperName
	}
	devEmail := strings.TrimSpace(opts.DeveloperEmail)
	if devEmail == "" {
		devEmail = defaultDeveloperEmail
	}

	files := map[string][]byte{}
	skillNames := map[string]bool{}
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			return nil
		}
		if entry.Name() == ".DS_Store" || manifests[rel] || rel == "README.md" || rel == "scripts/verify-plugin.sh" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[rel] = data
		if strings.HasPrefix(rel, "skills/") {
			parts := strings.Split(rel, "/")
			if len(parts) >= 3 && parts[2] == "SKILL.md" {
				skillNames[parts[1]] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(skillNames) == 0 {
		return nil, fmt.Errorf("no skills/*/SKILL.md found in %s", dir)
	}
	sortedSkills := make([]string, 0, len(skillNames))
	for name := range skillNames {
		sortedSkills = append(sortedSkills, name)
	}
	sort.Strings(sortedSkills)

	iface := map[string]any{
		"brandColor": "#4d58c4",
		"capabilities": []string{
			"Read",
			"Write",
			"Execute",
		},
		"category": "Productivity",
		"defaultPrompt": []string{
			"List my CodeBridge projects and check daemon health",
			"Safely inspect or update files in an owner-approved project",
			"Notify my Mac or inspect recent CodeBridge messages",
		},
		"developerName":    devName,
		"displayName":      "CodeBridge",
		"logo":             "./assets/logo.png",
		"longDescription":  "Connect to your local CodeBridge daemon through the existing secure MCP App. Inspect and edit owner-approved native files, run permission-gated shell commands, exchange bidirectional messages and task hooks, automate a managed browser, and use Mac desktop sessions.",
		"privacyPolicyURL": "https://cb.edynasty.asia/.well-known/codebridge-legal.txt",
		"shortDescription": "Your machines, from ChatGPT",
		"termsOfServiceURL": "https://cb.edynasty.asia/.well-known/codebridge-legal.txt",
		"websiteURL":       "https://cb.edynasty.asia",
	}
	author := map[string]any{
		"name":  devName,
		"email": devEmail,
	}
	description := "Operate the local CodeBridge V2 daemon through its existing secure MCP App: native project files, shell commands, bidirectional messaging/hooks, managed browser, Computer sessions and project management."
	keywords := []string{"code", "files", "bash", "subagent", "messaging", "remote", "mcp"}

	portableManifest := map[string]any{
		"$schema":     "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json",
		"name":        pluginName,
		"version":     version,
		"description": description,
		"author":      author,
		"license":     "MIT",
		"keywords":    keywords,
		"extensions": map[string]any{
			"com.openai": map[string]any{
				"apps":            "./.app.json",
				"interface":       iface,
				"onboardingSkill": "./skills/codebridge-setup/SKILL.md",
			},
		},
	}
	codexManifest := map[string]any{
		"name":        pluginName,
		"version":     version,
		"description": description,
		"author":      author,
		"homepage":    "https://cb.edynasty.asia",
		"license":     "MIT",
		"keywords":    keywords,
		"skills":      "./skills/",
		"apps":        "./.app.json",
		"interface":   iface,
		"extensions": map[string]any{
			"com.openai": map[string]any{
				"onboardingSkill": "./skills/codebridge-setup/SKILL.md",
			},
		},
	}
	appManifest := map[string]any{
		"apps": map[string]any{
			pluginName: map[string]any{
				"id": appID,
			},
		},
	}

	var merr error
	if files["plugin.json"], merr = marshalJSON(portableManifest); merr != nil {
		return nil, merr
	}
	if files[".codex-plugin/plugin.json"], merr = marshalJSON(codexManifest); merr != nil {
		return nil, merr
	}
	if files[".app.json"], merr = marshalJSON(appManifest); merr != nil {
		return nil, merr
	}
	files["README.md"] = []byte(buildUnifiedReadme(pluginName, version, appID, sortedSkills))
	files["scripts/verify-plugin.sh"] = []byte(buildUnifiedVerifyScript(pluginName, version, appID, sortedSkills))
	return files, nil
}

// buildGeminiSkillsFiles assembles a clean standalone skills.zip for Google
// Gemini (Gemini Web Custom Skills upload & Gemini CLI ~/.gemini/skills/).
// OpenAI-specific metadata (.app.json, .codex-plugin, agents/openai.yaml) is excluded.
func buildGeminiSkillsFiles(opts options) (map[string][]byte, error) {
	dir := strings.TrimSpace(opts.PackageDir)
	if dir == "" {
		dir = defaultV2PackageDir
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = defaultUnifiedVersion
	}

	skillsDir := filepath.Join(dir, "skills")
	entries, err := os.ReadDir(skillsDir)
	if err != nil {
		return nil, fmt.Errorf("read skills dir %s: %w", skillsDir, err)
	}

	files := map[string][]byte{}
	var skillNames []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		skillPath := filepath.Join(skillsDir, entry.Name(), "SKILL.md")
		data, err := os.ReadFile(skillPath)
		if err != nil {
			continue
		}
		files[entry.Name()+"/SKILL.md"] = data
		skillNames = append(skillNames, entry.Name())
	}
	if len(skillNames) == 0 {
		return nil, fmt.Errorf("no skills/*/SKILL.md found in %s", dir)
	}
	sort.Strings(skillNames)

	if logo, err := os.ReadFile(filepath.Join(dir, "assets", "logo.png")); err == nil && len(logo) > 0 {
		files["assets/logo.png"] = logo
	}
	files["README.md"] = []byte(buildGeminiSkillsReadme(version, skillNames))
	return files, nil
}

func buildUnifiedReadme(pluginName, version, appID string, skills []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# CodeBridge Unified (%s)\n\n", version)
	fmt.Fprintf(&b, "Packaged workspace plugin `%s` bound to ChatGPT MCP App `%s`.\n\n", pluginName, appID)
	b.WriteString("## Included Skills\n\n")
	for _, s := range skills {
		fmt.Fprintf(&b, "- `%s`\n", s)
	}
	b.WriteString(`
## Key Capabilities

- Native batched code inspection, outline, edits, and checks (` + "`batch_search`" + `, ` + "`read_batch`" + `, ` + "`apply_edits`" + `, ` + "`run_checks`" + `).
- Managed background shell jobs (` + "`bash`" + ` + ` + "`shell_wait`" + `).
- Bidirectional messaging & task-completion hooks (` + "`host.message`" + `, ` + "`message_post`" + `, ` + "`message_get`" + `, ` + "`POST /hooks/task-complete`" + `, static outbound HTTP webhooks).
- Managed browser and permission-gated Mac desktop sessions.
- Owner-authorized shared remote principal (` + "`remote:all`" + `) or strict per-endpoint authorization in CodeBridge.app.

## Verification

Run ` + "`bash scripts/verify-plugin.sh`" + ` inside the extracted archive to verify manifest integrity, App binding, version consistency, and all Skills.
`)
	return b.String()
}

func buildUnifiedVerifyScript(pluginName, version, appID string, skills []string) string {
	expected := strings.Join(skills, " ")
	return fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
PASS=0
FAIL=0
ok() { PASS=$((PASS+1)); printf 'PASS: %%s\n' "$1"; }
bad() { FAIL=$((FAIL+1)); printf 'FAIL: %%s\n' "$1"; }

for f in plugin.json .codex-plugin/plugin.json .app.json; do
  if python3 -c "import json; json.load(open('$f'))" 2>/dev/null; then ok "$f valid JSON"; else bad "$f missing or invalid"; fi
done

python3 - <<'PY' && ok "existing plugin and App identities preserved" || bad "plugin or App identity mismatch"
import json
p = json.load(open('plugin.json'))
c = json.load(open('.codex-plugin/plugin.json'))
a = json.load(open('.app.json'))
assert p['name'] == %q
assert c['name'] == p['name']
assert a['apps'][p['name']]['id'] == %q
assert p['extensions']['com.openai']['apps'] == './.app.json'
assert c['apps'] == './.app.json'
PY

python3 - <<'PY' && ok "App presentation and MCP binding are not replaced" || bad "unexpected manifest configuration change"
import json, os
p = json.load(open('plugin.json'))
c = json.load(open('.codex-plugin/plugin.json'))
assert p['extensions']['com.openai']['interface']['displayName'] == 'CodeBridge'
assert c['interface']['displayName'] == 'CodeBridge'
assert 'mcpServers' not in p
assert 'mcpServers' not in c
assert not os.path.exists('mcp.json')
assert not os.path.exists('.mcp.json')
PY

python3 - <<'PY' && ok "onboarding Skill is wired; local executor is not required" || bad "onboarding or executor metadata invalid"
import json, os
for f in ('plugin.json', '.codex-plugin/plugin.json'):
    d = json.load(open(f))
    ext = d.get('extensions', {}).get('com.openai', {})
    assert ext.get('onboardingSkill') == './skills/codebridge-setup/SKILL.md'
    assert ext.get('requires_local_executor', d.get('requires_local_executor')) is not True
assert os.path.isfile('skills/codebridge-setup/SKILL.md')
PY

EXPECTED=%q
ACTUAL="$(find skills -mindepth 1 -maxdepth 1 -type d -exec basename {} \; | sort | tr '\n' ' ' | sed 's/ $//')"
if [ "$ACTUAL" = "$EXPECTED" ]; then ok "exact V2 Skills present"; else bad "unexpected Skill set: $ACTUAL"; fi

for name in $EXPECTED; do
  skill="skills/$name/SKILL.md"
  meta="skills/$name/agents/openai.yaml"
  if [ -f "$skill" ] && [ -f "$meta" ] && head -1 "$skill" | grep -q '^---$' && grep -q "^name: $name$" "$skill" && grep -q '^interface:' "$meta"; then
    ok "Skill and interface metadata: $name"
  else
    bad "Skill or interface metadata invalid: $name"
  fi
done

python3 - <<'PY' && ok "manifest versions consistent (%s)" || bad "manifest version mismatch"
import json
v = [json.load(open(f))['version'] for f in ('plugin.json', '.codex-plugin/plugin.json')]
assert v == [%q, %q], v
PY

printf '\n== %%s passed, %%s failed ==\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
`, pluginName, appID, expected, version, version, version)
}

func buildGeminiSkillsReadme(version string, skills []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# CodeBridge Skills for Gemini (%s)\n\n", version)
	b.WriteString("Standalone Agent Skills package for **Google Gemini** (Gemini Web Custom Skills / Gemini CLI / Antigravity / Muse), stripped of OpenAI-specific plugin manifests.\n\n")
	b.WriteString("## Included Skills\n\n")
	for _, s := range skills {
		fmt.Fprintf(&b, "- `%s/SKILL.md`\n", s)
	}
	b.WriteString(`
## Quick Setup with Gemini Web

1. **Connect CodeBridge MCP Server**
   - Open **CodeBridge.app → 连接与隧道 → 内置 HTTP MCP**.
   - Enable Built-in HTTP MCP, expose it via **Cloudflare Tunnel** (quick or named domain), and enable **内置 OAuth 2.1 授权服务器**.
   - In Gemini Web (**自定义 → 关联应用 → + 自定义**), paste ` + "`https://<your-domain>/mcp`" + ` (or copy the generated Static OAuth Client ID + Secret if Gemini asks for them) and complete OAuth sign-in.

2. **Grant Local Permissions (One Click)**
   - Open **CodeBridge.app → 权限与安全** and click **「一键授权全部远程端点（文件 / + Shell + 桌面）」** (` + "`remote:all`" + `), or grant your Embedded HTTP MCP principal individually.
   - This prevents ` + "`permission_denied: native_files_grant_required`" + ` when Gemini calls ` + "`project_list`" + `, file tools, or ` + "`bash`" + `.

3. **Install These Skills**
   - **Gemini Web**: Go to **自定义 → Skill** and upload this ` + "`codebridge-gemini-skills-*.zip`" + ` (or import individual ` + "`codebridge-*/SKILL.md`" + ` folders).
   - **Gemini CLI / Local Agents**: Unzip directly into ` + "`~/.gemini/skills/`" + ` (or ` + "`~/.agents/skills/`" + `):
     ` + "```bash\n     unzip -o codebridge-gemini-skills-*.zip 'codebridge-*/*' -d ~/.gemini/skills/\n     ```" + `

4. **Task Completion Hooks & Static Webhooks**
   - Scripts or local agents can notify both macOS and any external Dot/bot in one call:
     ` + "```bash\n     curl -X POST \"https://<your-domain>/hooks/task-complete\" \\\n       -H \"Authorization: Bearer <token>\" \\\n       -H \"Content-Type: application/json\" \\\n       -d '{\"text\":\"Build passed\",\"task_id\":\"ci-42\",\"status\":\"completed\"}'\n     ```" + `
   - Manage outbound static HTTP webhook URLs in **CodeBridge.app → 消息通道 → 订阅与 Webhook**.
`)
	return b.String()
}

func pluginIdentity(dir string) (string, error) {
	portable, err := readManifest(dir, "plugin.json")
	if err != nil {
		return "", err
	}
	compat, err := readManifest(dir, ".codex-plugin/plugin.json")
	if err != nil {
		return "", err
	}
	portableName, _ := portable["name"].(string)
	compatName, _ := compat["name"].(string)
	portableName = strings.TrimSpace(portableName)
	compatName = strings.TrimSpace(compatName)
	if portableName == "" {
		return "", errors.New("plugin.json name is required")
	}
	if compatName == "" {
		return "", errors.New(".codex-plugin/plugin.json name is required")
	}
	if portableName != compatName {
		return "", fmt.Errorf("plugin manifest names must match: plugin.json=%q .codex-plugin/plugin.json=%q", portableName, compatName)
	}
	return portableName, nil
}

func readManifest(dir, name string) (map[string]any, error) {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return doc, nil
}

func nestedObject(doc map[string]any, keys ...string) (map[string]any, error) {
	current := doc
	for i, key := range keys {
		value, ok := current[key]
		if !ok {
			nested := map[string]any{}
			current[key] = nested
			current = nested
			continue
		}
		next, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be an object", strings.Join(keys[:i+1], "."))
		}
		current = next
	}
	return current, nil
}

func validateMCPURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("--mcp-url is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("--mcp-url must be an absolute HTTPS URL without credentials, query, or fragment")
	}
	if u.Scheme != "https" {
		return "", errors.New("--mcp-url must use https")
	}
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/mcp") {
		return "", errors.New("--mcp-url must point to the CodeBridge /mcp endpoint")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func normalizeAppID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", nil
	}
	if strings.HasPrefix(id, "plugin_asdk_app_") {
		id = strings.TrimPrefix(id, "plugin_")
	}
	if !appIDPattern.MatchString(id) {
		return "", errors.New("--app-id must have a plugin_asdk_app_, asdk_app_, connector_, or templated_apps_ prefix")
	}
	return id, nil
}

func marshalJSON(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func writeFiles(out string, files map[string][]byte) error {
	out = strings.TrimSpace(out)
	if out == "" {
		return errors.New("--out is required")
	}
	lower := strings.ToLower(out)
	if strings.HasSuffix(lower, ".zip") {
		return writeZip(out, files)
	}
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		return writeTarGz(out, files)
	}
	for name, data := range files {
		path := filepath.Join(out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		perm := fs.FileMode(0o644)
		if strings.HasSuffix(name, ".sh") {
			perm = 0o755
		}
		if err := os.WriteFile(path, data, perm); err != nil {
			return err
		}
	}
	return nil
}

func sortedArchiveNames(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return zipOrder(names[i]) < zipOrder(names[j])
	})
	return names
}

func writeZip(path string, files map[string][]byte) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	names := sortedArchiveNames(files)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		hdr := &zip.FileHeader{
			Name:     name,
			Method:   zip.Deflate,
			Modified: time.Unix(0, 0).UTC(),
		}
		if strings.HasSuffix(name, ".sh") {
			hdr.SetMode(0o755)
		} else {
			hdr.SetMode(0o644)
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if _, err := io.Copy(w, bytes.NewReader(files[name])); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func writeTarGz(path string, files map[string][]byte) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	names := sortedArchiveNames(files)
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return err
	}
	gw.ModTime = time.Unix(0, 0).UTC()
	tw := tar.NewWriter(gw)
	for _, name := range names {
		data := files[name]
		mode := int64(0o644)
		if strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		hdr := &tar.Header{
			Name:     name,
			Mode:     mode,
			Size:     int64(len(data)),
			ModTime:  time.Unix(0, 0).UTC(),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
		if _, err := tw.Write(data); err != nil {
			_ = tw.Close()
			_ = gw.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		_ = gw.Close()
		return err
	}
	if err := gw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// zipOrder keeps the manifest files first so the archive lists the same way the
// package directory does.
func zipOrder(name string) string {
	if manifests[name] {
		return "0" + name
	}
	return "1" + name
}

// Package pluginpkg assembles installable CodeBridge plugin and skill packages
// from either a filesystem directory or the embedded V2 source package:
//   - ModePlugin: portable/Codex/ChatGPT plugin from deploy/agent-plugin(-v2)
//   - ModeUnified: ChatGPT/Codex codebridge-unified .tar.gz / .zip (app-binding only, no mcp.json)
//   - ModeGeminiSkills: standalone Gemini/Muse-compatible skills.zip (clean codebridge-*/SKILL.md + README)
package pluginpkg

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	pluginv2 "github.com/edynasty/codebridge/deploy/agent-plugin-v2"
	geminiguardian "github.com/edynasty/codebridge/extensions/gemini-auto-allow"
)

const (
	DefaultPackageDir       = "deploy/agent-plugin"
	DefaultV2PackageDir     = "deploy/agent-plugin-v2"
	DefaultUnifiedName      = "codebridge-unified"
	DefaultUnifiedAppID     = "asdk_app_6aebba6fa8c88191bcaec58a39ff7bcf"
	DefaultUnifiedVersion   = "1.0.24"
	DefaultChromeExtVersion = "0.1.3"
	DefaultDeveloperName    = "tang xingpeng"
	DefaultDeveloperEmail   = "54txp1997@gmail.com"
	DefaultWebsiteURL       = "https://cb.edynasty.asia"

	ModePlugin          = "plugin"
	ModeUnified         = "unified"
	ModeGeminiSkills    = "gemini-skills"
	ModeGeminiChromeExt = "gemini-chrome-ext"
)

// manifests are the files pluginpkg regenerates; every other file in the
// package directory is copied verbatim.
var manifests = map[string]bool{
	"plugin.json":               true,
	"mcp.json":                  true,
	".mcp.json":                 true,
	".app.json":                 true,
	".codex-plugin/plugin.json": true,
}

var appIDPattern = regexp.MustCompile(`^(asdk_app_|connector_|templated_apps_)[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Options configures package generation.
type Options struct {
	Mode           string
	MCPURL         string
	AppID          string
	PluginName     string
	DeveloperName  string
	DeveloperEmail string
	WebsiteURL     string
	Version        string
	// PackageDir selects a source directory on disk. When empty and SourceFS
	// is nil, ModeUnified and ModeGeminiSkills fall back to the embedded V2 FS;
	// ModePlugin uses DefaultPackageDir when it exists or falls back to SourceFS.
	PackageDir string
	// SourceFS overrides filesystem reads when non-nil.
	SourceFS fs.FS
}

// NormalizeMode returns a lowercased packaging mode, defaulting to ModePlugin.
func NormalizeMode(raw string) string {
	m := strings.ToLower(strings.TrimSpace(raw))
	if m == "" {
		return ModePlugin
	}
	return m
}

// EmbeddedV2FS returns the embedded deploy/agent-plugin-v2 source tree.
func EmbeddedV2FS() fs.FS {
	return pluginv2.FS
}

// EmbeddedChromeExtFS returns the embedded extensions/gemini-auto-allow runtime tree.
func EmbeddedChromeExtFS() fs.FS {
	return geminiguardian.FS
}

// EmbeddedChromeExtVersion returns the version declared in the embedded Chrome
// extension manifest.json, falling back to DefaultChromeExtVersion.
func EmbeddedChromeExtVersion() string {
	doc, err := readManifest(geminiguardian.FS, "manifest.json")
	if err == nil {
		if v, ok := doc["version"].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return DefaultChromeExtVersion
}

// BuildFiles returns the generated package as a path -> content map keyed by
// slash-separated paths inside the archive root.
func BuildFiles(opts Options) (map[string][]byte, error) {
	switch NormalizeMode(opts.Mode) {
	case ModePlugin:
		return buildStandardPluginFiles(opts)
	case ModeUnified:
		return buildUnifiedPluginFiles(opts)
	case ModeGeminiSkills:
		return buildGeminiSkillsFiles(opts)
	case ModeGeminiChromeExt:
		return buildGeminiChromeExtFiles(opts)
	default:
		return nil, fmt.Errorf("unsupported mode %q (expected plugin, unified, gemini-skills, or gemini-chrome-ext)", opts.Mode)
	}
}

func resolveSourceFS(opts Options, defaultDir string, fallbackEmbedded bool) (fs.FS, string) {
	if opts.SourceFS != nil {
		return opts.SourceFS, "<embedded>"
	}
	dir := strings.TrimSpace(opts.PackageDir)
	if dir != "" {
		return os.DirFS(dir), dir
	}
	if fallbackEmbedded {
		return pluginv2.FS, "embedded:" + DefaultV2PackageDir
	}
	if defaultDir != "" {
		return os.DirFS(defaultDir), defaultDir
	}
	return pluginv2.FS, "embedded:" + DefaultV2PackageDir
}

func isIgnoredSourceFile(rel string) bool {
	base := path.Base(rel)
	if base == ".DS_Store" || strings.HasSuffix(rel, ".go") {
		return true
	}
	return false
}

func buildStandardPluginFiles(opts Options) (map[string][]byte, error) {
	mcpURL, err := ValidateMCPURL(opts.MCPURL)
	if err != nil {
		return nil, err
	}
	version := strings.TrimSpace(opts.Version)
	appID, err := NormalizeAppID(opts.AppID)
	if err != nil {
		return nil, err
	}
	srcFS, _ := resolveSourceFS(opts, DefaultPackageDir, false)
	if version == "" {
		// Default to the version the checked-in package already carries, so a
		// rebuild never silently downgrades a released package.
		doc, err := readManifest(srcFS, "plugin.json")
		if err != nil {
			return nil, err
		}
		version, _ = doc["version"].(string)
		version = strings.TrimSpace(version)
		if version == "" {
			return nil, errors.New("version is required")
		}
	}

	pluginName := strings.TrimSpace(opts.PluginName)
	if pluginName == "" {
		pluginName, err = PluginIdentityFS(srcFS)
		if err != nil {
			return nil, err
		}
	}

	files := map[string][]byte{}
	err = fs.WalkDir(srcFS, ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || p == "." {
			return nil
		}
		rel := path.Clean(p)
		if isIgnoredSourceFile(rel) || manifests[rel] {
			return nil
		}
		data, err := fs.ReadFile(srcFS, rel)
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
		doc, err := readManifest(srcFS, name)
		if err != nil {
			return nil, err
		}
		doc["name"] = pluginName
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
		doc, err := readManifest(srcFS, name)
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
		doc, err := readManifest(srcFS, ".app.json")
		if err != nil {
			return nil, err
		}
		// If the caller overrode pluginName, re-key the apps map to match it while
		// preserving any optional policy fields (e.g. required: false).
		appsObj, err := nestedObject(doc, "apps")
		if err != nil {
			return nil, err
		}
		binding, ok := appsObj[pluginName].(map[string]any)
		if !ok {
			if origName, origErr := PluginIdentityFS(srcFS); origErr == nil {
				if origBinding, ok := appsObj[origName].(map[string]any); ok {
					delete(appsObj, origName)
					binding = origBinding
				}
			}
			if binding == nil {
				binding = map[string]any{}
			}
			appsObj[pluginName] = binding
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
func buildUnifiedPluginFiles(opts Options) (map[string][]byte, error) {
	srcFS, srcLabel := resolveSourceFS(opts, DefaultV2PackageDir, true)
	pluginName := strings.TrimSpace(opts.PluginName)
	if pluginName == "" {
		pluginName = DefaultUnifiedName
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = DefaultUnifiedVersion
	}
	rawAppID := strings.TrimSpace(opts.AppID)
	if rawAppID == "" {
		rawAppID = DefaultUnifiedAppID
	}
	appID, err := NormalizeAppID(rawAppID)
	if err != nil {
		return nil, err
	}
	devName := strings.TrimSpace(opts.DeveloperName)
	if devName == "" {
		devName = DefaultDeveloperName
	}
	devEmail := strings.TrimSpace(opts.DeveloperEmail)
	if devEmail == "" {
		devEmail = DefaultDeveloperEmail
	}
	websiteURL := normalizeWebsiteURL(opts.WebsiteURL, opts.MCPURL)

	files := map[string][]byte{}
	skillNames := map[string]bool{}
	err = fs.WalkDir(srcFS, ".", func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || p == "." {
			return nil
		}
		rel := path.Clean(p)
		if isIgnoredSourceFile(rel) || manifests[rel] || rel == "README.md" || rel == "scripts/verify-plugin.sh" {
			return nil
		}
		data, err := fs.ReadFile(srcFS, rel)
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
		return nil, fmt.Errorf("no skills/*/SKILL.md found in %s", srcLabel)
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
		"developerName":     devName,
		"displayName":       "CodeBridge",
		"logo":              "./assets/logo.png",
		"longDescription":   "Connect to your local CodeBridge daemon through the existing secure MCP App. Inspect and edit owner-approved native files, run permission-gated shell commands, exchange bidirectional messages and task hooks, automate a managed browser, and use Mac desktop sessions.",
		"privacyPolicyURL":  websiteURL + "/.well-known/codebridge-legal.txt",
		"shortDescription":  "Your machines, from ChatGPT",
		"termsOfServiceURL": websiteURL + "/.well-known/codebridge-legal.txt",
		"websiteURL":        websiteURL,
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
		"homepage":    websiteURL,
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

// buildGeminiSkillsFiles assembles a Gemini Web / Gemini CLI / Muse / Antigravity
// compliant Agent Skill package:
//   - Top-level SKILL.md (kebab-case `name: codebridge`) required at level 1 by
//     Gemini Web Custom Skills ("上传技能") and standard Agent Skill loaders.
//   - Supporting domain guides in references/codebridge-*.md (pure Markdown with
//     sub-skill YAML frontmatter stripped so only the root SKILL.md declares a skill).
//   - README.md setup guide with optional active HTTPS MCP endpoint.
//   - Strictly .md files only (no .png, .json, .yaml, or OpenAI-specific manifests)
//     to satisfy Gemini Web's allowed file extensions (PDF, CSV, PY, TXT, MD).
func buildGeminiSkillsFiles(opts Options) (map[string][]byte, error) {
	srcFS, srcLabel := resolveSourceFS(opts, DefaultV2PackageDir, true)
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = DefaultUnifiedVersion
	}

	entries, err := fs.ReadDir(srcFS, "skills")
	if err != nil {
		return nil, fmt.Errorf("read skills dir in %s: %w", srcLabel, err)
	}

	files := map[string][]byte{}
	var skillNames []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		skillPath := path.Join("skills", entry.Name(), "SKILL.md")
		data, err := fs.ReadFile(srcFS, skillPath)
		if err != nil {
			continue
		}
		files["references/"+entry.Name()+".md"] = stripYAMLFrontmatter(data)
		skillNames = append(skillNames, entry.Name())
	}
	if len(skillNames) == 0 {
		return nil, fmt.Errorf("no skills/*/SKILL.md found in %s", srcLabel)
	}
	sort.Strings(skillNames)

	files["SKILL.md"] = []byte(buildGeminiRootSkillMD(skillNames))
	files["README.md"] = []byte(buildGeminiSkillsReadme(version, skillNames, opts.MCPURL))
	return files, nil
}

// buildGeminiChromeExtFiles assembles the clean runtime files of the CodeBridge
// Gemini Guardian MV3 Chrome extension (excluding tests and Go embed helpers).
func buildGeminiChromeExtFiles(opts Options) (map[string][]byte, error) {
	srcFS := opts.SourceFS
	srcLabel := "embedded:extensions/gemini-auto-allow"
	if srcFS == nil {
		if dir := strings.TrimSpace(opts.PackageDir); dir != "" {
			srcFS = os.DirFS(dir)
			srcLabel = dir
		} else {
			srcFS = geminiguardian.FS
		}
	}

	files := map[string][]byte{}
	err := fs.WalkDir(srcFS, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		rel = path.Clean(rel)
		if d.IsDir() {
			if rel == "tests" || strings.HasPrefix(rel, "tests/") || strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		base := path.Base(rel)
		if isIgnoredSourceFile(rel) || strings.HasPrefix(base, "._") || strings.HasPrefix(rel, "tests/") {
			return nil
		}
		raw, err := fs.ReadFile(srcFS, rel)
		if err != nil {
			return err
		}
		files[rel] = raw
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk chrome extension in %s: %w", srcLabel, err)
	}
	if _, ok := files["manifest.json"]; !ok {
		return nil, fmt.Errorf("chrome extension in %s is missing manifest.json", srcLabel)
	}
	return files, nil
}

// stripYAMLFrontmatter removes a leading YAML frontmatter block (`---\n...\n---`)
// so sub-skill guides placed under references/ are clean Markdown documents.
func stripYAMLFrontmatter(raw []byte) []byte {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return raw
	}
	rest := text[4:]
	idx := strings.Index(rest, "\n---\n")
	if idx < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return []byte{}
		}
		return raw
	}
	body := strings.TrimLeft(rest[idx+5:], "\n")
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return []byte(body)
}

func buildGeminiRootSkillMD(skills []string) string {
	var b strings.Builder
	b.WriteString(`---
name: codebridge
description: Operate your connected Mac through CodeBridge MCP for setup checks, project management, native batched code inspection and editing, managed shell jobs, host messaging hooks, browser automation, and desktop sessions.
---

# CodeBridge MCP Operator Guide

Use this skill whenever the user asks you to connect to, inspect, edit, test, message, browse, or observe their Mac through a connected CodeBridge MCP server.

## Reference Guides

Read the matching reference file under ` + "`references/`" + ` for full workflow rules before executing specialized operations:

`)
	descriptions := map[string]string{
		"codebridge-setup":     "Connectivity diagnostics (`health`, `ping`), project visibility, and resolving Files/Shell/Desktop grants (`remote:all`).",
		"codebridge-projects":  "Discovering, registering, renaming, and removing CodeBridge projects and owned `ses_...` sessions.",
		"codebridge-code":      "Native batched code search (`batch_search`), outlines (`quick_outline`), reads (`read_batch`), edits (`apply_edits`), checks (`run_checks`), and managed background `bash` + `shell_wait` jobs.",
		"codebridge-messaging": "Bidirectional host messaging (`message_post`, `message_get`), task-completion hooks (`POST /hooks/task-complete`), and static HTTP webhooks.",
		"codebridge-browser":   "Managed CodeBridge browser navigation, observation, actions, and auth-required handoff (`browser_*`).",
		"codebridge-desktop":   "Mac display observation, live preview, and authorized Computer input controls (`computer_*`, `preview_view`).",
		"codebridge-agent":     "Policy notice explaining that local coding-agent delegation (`agent_*`, `omp`, `opencode`, `codex`) is disabled by default.",
	}
	for _, s := range skills {
		desc := descriptions[s]
		if desc == "" {
			desc = "CodeBridge workflow reference."
		}
		fmt.Fprintf(&b, "- `references/%s.md`: %s\n", s, desc)
	}
	b.WriteString(`
## Core Operating Rules

1. **Verify before claiming**: Start connectivity checks with ` + "`health`" + ` and ` + "`project_list`" + `. Never claim success from tool discovery alone.
2. **Permission denials**: Files, Shell, Browser, and Desktop grants are independent. If a tool returns ` + "`native_files_grant_required`" + ` or ` + "`native_shell_grant_required`" + `, guide the user to **CodeBridge.app → Permissions & Security (权限与安全)** and click **Authorize All Remote Endpoints (` + "`remote:all`" + `)** (or grant the specific Embedded HTTP MCP principal). Never bypass denials or expose secrets.
3. **Use ` + "`project_id`" + ` and prefer native batched tools over shell**:
   - Call ` + "`project_list`" + ` to discover projects and obtain ` + "`project_id`" + `, then pass ` + "`project_id`" + ` to file, shell, and session tools (` + "`batch_search`" + `, ` + "`quick_outline`" + `, ` + "`read_batch`" + `, ` + "`apply_edits`" + `, ` + "`run_checks`" + `, ` + "`read`" + `, ` + "`write`" + `, ` + "`edit`" + `, ` + "`ls`" + `, ` + "`find`" + `, ` + "`grep`" + `, ` + "`bash`" + `, ` + "`session_list`" + `, ` + "`session_open`" + `). Paths may be project-relative or absolute within the project. On multi-machine hubs, ` + "`project_id`" + ` (and returned ` + "`session_id`" + ` / ` + "`job_id`" + `) routes automatically to the right machine with no ` + "`host`" + ` parameter.
   - Multi-query search, read-only Git, or 2+ directory listings → ` + "`batch_search`" + `
   - Large file structure → ` + "`quick_outline`" + `, then targeted ` + "`read_batch`" + `
   - Multi-file or multi-hunk edits → ` + "`apply_edits`" + `
   - Independent short checks (<45s total) → ` + "`run_checks`" + `
   - Slow commands (>30s) → ` + "`bash`" + ` (` + "`async: true`" + ` when known slow) + ` + "`shell_wait`" + `; never emulate backgrounding with ` + "`nohup`" + `, ` + "`&`" + `, or sleep loops.
4. **Host messaging**: Use ` + "`message_post`" + ` (with ` + "`summary`" + `, ` + "`sender`" + `, ` + "`status`" + `, and a stable ` + "`idempotency_key`" + `) to notify the Mac or report completed work, and ` + "`message_get`" + ` to read history or full truncated payloads. Never put secrets in messages and never loop inbound replies.
5. **Local coding agents disabled by default**: Do NOT call ` + "`agent_*`" + ` tools or outsource your own coding work to ` + "`omp`" + `, ` + "`opencode`" + `, or ` + "`codex`" + `. Perform code reading, editing, and verification directly with CodeBridge native tools (unless the user explicitly asks to build/test an agent binary or container as the subject under test).
`)
	return b.String()
}

func normalizeWebsiteURL(rawWebsite, rawMCPURL string) string {
	candidate := strings.TrimSpace(rawWebsite)
	if candidate == "" && strings.TrimSpace(rawMCPURL) != "" {
		if u, err := url.Parse(strings.TrimSpace(rawMCPURL)); err == nil && u.Scheme == "https" && u.Host != "" {
			candidate = "https://" + u.Host
		}
	}
	if candidate == "" {
		return DefaultWebsiteURL
	}
	if u, err := url.Parse(candidate); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
		return strings.TrimRight("https://"+u.Host+u.Path, "/")
	}
	return DefaultWebsiteURL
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

func buildGeminiSkillsReadme(version string, skills []string, mcpURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# CodeBridge Skill for Gemini & Muse (%s)\n\n", version)
	b.WriteString("Gemini Web Custom Skills / Gemini CLI / Muse / Antigravity compatible Agent Skill package (`SKILL.md` at top level + pure Markdown references, no OpenAI-only manifests or unsupported binary assets).\n\n")
	b.WriteString("## Included Files\n\n")
	b.WriteString("- `SKILL.md` — Top-level `codebridge` skill manifest (kebab-case) with core rules & routing table\n")
	for _, s := range skills {
		fmt.Fprintf(&b, "- `references/%s.md`\n", s)
	}
	endpoint := "https://<your-domain>/mcp"
	hookBase := "https://<your-domain>"
	if clean := strings.TrimSpace(mcpURL); strings.HasPrefix(clean, "https://") {
		endpoint = clean
		if strings.HasSuffix(clean, "/mcp") {
			hookBase = strings.TrimSuffix(clean, "/mcp")
		}
	}
	b.WriteString(`
## Quick Setup with Gemini Web

1. **Connect CodeBridge MCP Server**
   - Open **CodeBridge.app → 连接与隧道 → 内置 HTTP MCP**.
   - Enable Built-in HTTP MCP, expose it via **Cloudflare Tunnel** (quick or named domain), and enable **内置 OAuth 2.1 授权服务器**.
   - In Gemini Web (**自定义 → 关联应用 → + 自定义**), paste ` + "`" + endpoint + "`" + ` (or copy the generated Static OAuth Client ID + Secret if Gemini asks for them) and complete OAuth sign-in.

2. **Grant Local Permissions (One Click)**
   - Open **CodeBridge.app → 权限与安全** and click **「一键授权全部远程端点（文件 / + Shell + 桌面）」** (` + "`remote:all`" + `), or grant your Embedded HTTP MCP principal individually.
   - This prevents ` + "`permission_denied: native_files_grant_required`" + ` when Gemini calls ` + "`project_list`" + `, file tools, or ` + "`bash`" + `.

3. **Install This Skill**
   - **Gemini Web**: Go to **自定义 → Skill → 创建 → 上传技能**, then drag or select the exported ` + "`codebridge`" + ` folder (or unzip ` + "`codebridge-gemini-skills-*.zip`" + ` first and select the unzipped folder). ` + "`SKILL.md`" + ` is already in the first-level directory and every file is ` + "`.md`" + `.
   - **Gemini CLI / Muse / Antigravity**: Copy the folder to ` + "`~/.gemini/skills/codebridge/`" + ` (or ` + "`~/.agents/skills/codebridge/`" + `), or unzip directly:
     ` + "```bash\n     unzip -o codebridge-gemini-skills-*.zip -d ~/.gemini/skills/codebridge/\n     ```" + `

4. **Task Completion Hooks & Static Webhooks**
   - Scripts or local agents can notify both macOS and any external Dot/bot in one call:
     ` + "```bash\n     curl -X POST \"" + hookBase + `/hooks/task-complete" \` + "\n" + `       -H "Authorization: Bearer <token>" \` + "\n" + `       -H "Content-Type: application/json" \` + "\n" + `       -d '{"text":"Build passed","task_id":"ci-42","status":"completed"}'` + "\n     ```" + `
   - Manage outbound static HTTP webhook URLs in **CodeBridge.app → 消息通道 → 订阅与 Webhook**.
`)
	return b.String()
}

// PluginIdentity reads and verifies the matching plugin name across plugin.json
// and .codex-plugin/plugin.json in a filesystem directory.
func PluginIdentity(dir string) (string, error) {
	return PluginIdentityFS(os.DirFS(dir))
}

// PluginIdentityFS reads and verifies the matching plugin name across
// plugin.json and .codex-plugin/plugin.json in an fs.FS.
func PluginIdentityFS(srcFS fs.FS) (string, error) {
	portable, err := readManifest(srcFS, "plugin.json")
	if err != nil {
		return "", err
	}
	compat, err := readManifest(srcFS, ".codex-plugin/plugin.json")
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

func readManifest(srcFS fs.FS, name string) (map[string]any, error) {
	raw, err := fs.ReadFile(srcFS, path.Clean(name))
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

// ValidateMCPURL enforces an absolute HTTPS URL pointing at CodeBridge's /mcp endpoint.
func ValidateMCPURL(raw string) (string, error) {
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

// NormalizeAppID validates and normalizes a ChatGPT registered app/connector ID.
func NormalizeAppID(raw string) (string, error) {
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

// WriteFiles writes files as a .zip archive, .tar.gz/.tgz archive, or directory.
func WriteFiles(out string, files map[string][]byte) error {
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
		target := filepath.Join(out, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := fs.FileMode(0o644)
		if strings.HasSuffix(name, ".sh") {
			perm = 0o755
		}
		if err := os.WriteFile(target, data, perm); err != nil {
			return err
		}
	}
	return nil
}

// SortedArchiveNames returns file paths in deterministic manifest-first order.
func SortedArchiveNames(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		return zipOrder(names[i]) < zipOrder(names[j])
	})
	return names
}

func writeZip(outPath string, files map[string][]byte) error {
	if dir := filepath.Dir(outPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	names := SortedArchiveNames(files)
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
	return atomicWriteFile(outPath, buf.Bytes(), 0o644)
}

func writeTarGz(outPath string, files map[string][]byte) error {
	if dir := filepath.Dir(outPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	names := SortedArchiveNames(files)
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
	return atomicWriteFile(outPath, buf.Bytes(), 0o644)
}

func atomicWriteFile(outPath string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(outPath)
	tmp, err := os.CreateTemp(dir, ".codebridge-pkg-*")
	if err != nil {
		return err
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(staged, outPath)
}

// zipOrder keeps the manifest files first so the archive lists the same way the
// package directory does.
func zipOrder(name string) string {
	if name == "SKILL.md" || manifests[name] {
		return "0" + name
	}
	return "1" + name
}

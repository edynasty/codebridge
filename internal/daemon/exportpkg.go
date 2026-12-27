package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/edynasty/codebridge/internal/pluginpkg"
)

const (
	ExportKindGeminiSkills       = "gemini_skills"
	ExportKindGeminiSkillsDir    = "gemini_skills_dir"
	ExportKindGeminiChromeExt    = "gemini_chrome_ext"
	ExportKindGeminiChromeExtDir = "gemini_chrome_ext_dir"
	ExportKindChatGPTUnified     = "chatgpt_unified"
	ExportKindChatGPTFullPlugin  = "chatgpt_plugin"
)

// ExportPackageRequest describes one client package export requested by the
// signed local desktop app over Host IPC (hub.export_package).
type ExportPackageRequest struct {
	// Kind selects what to generate:
	//   - "gemini_skills": standalone Gemini/Muse skill .zip (root SKILL.md + references/*.md)
	//   - "gemini_skills_dir": ready-to-upload folder (root SKILL.md + references/*.md) for Gemini Web
	//   - "gemini_chrome_ext": CodeBridge Gemini Guardian Chrome MV3 extension .zip
	//   - "gemini_chrome_ext_dir": unpacked Chrome extension folder ready for chrome://extensions Load Unpacked
	//   - "chatgpt_unified": ChatGPT / Codex unified .tar.gz or .zip (app binding, no mcp.json)
	//   - "chatgpt_plugin": ChatGPT / Codex full V2 .zip (includes mcp.json + .mcp.json + optional .app.json)
	Kind string `json:"kind"`
	// OutputPath is the absolute destination file path chosen by the user
	// (.zip or .tar.gz / .tgz).
	OutputPath string `json:"output_path"`
	// MCPURL is optional for gemini_skills / chatgpt_unified (auto-filled from
	// active Cloudflare Tunnel or Embedded Hub public URL when available) and
	// used for chatgpt_plugin (required if no live public HTTPS URL is active).
	MCPURL string `json:"mcp_url,omitempty"`
	// AppID is optional ChatGPT App/Connector ID (asdk_app_..., plugin_asdk_app_...,
	// connector_..., or templated_apps_...).
	AppID string `json:"app_id,omitempty"`
	// PluginName optionally overrides the plugin identity name (defaults to
	// codebridge-unified in chatgpt_unified mode or the V2 manifest name in
	// chatgpt_plugin mode).
	PluginName string `json:"plugin_name,omitempty"`
	// Version optionally overrides the package version.
	Version string `json:"version,omitempty"`
	// DeveloperName / DeveloperEmail optionally customize unified manifests.
	DeveloperName  string `json:"developer_name,omitempty"`
	DeveloperEmail string `json:"developer_email,omitempty"`
}

// ExportPackageResult returns non-secret metadata about the exported archive.
type ExportPackageResult struct {
	Kind       string   `json:"kind"`
	OutputPath string   `json:"output_path"`
	SizeBytes  int64    `json:"size_bytes"`
	SHA256     string   `json:"sha256"`
	FileCount  int      `json:"file_count"`
	Skills     []string `json:"skills,omitempty"`
	Version    string   `json:"version,omitempty"`
	AppID      string   `json:"app_id,omitempty"`
	MCPURL     string   `json:"mcp_url,omitempty"`
}

// ExportClientPackage builds and writes a Gemini/Muse skills ZIP or ChatGPT/Codex
// plugin archive directly from the daemon's embedded V2 source package.
func (d *Daemon) ExportClientPackage(_ context.Context, req ExportPackageRequest) (ExportPackageResult, error) {
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		return ExportPackageResult{}, errors.New("kind is required (gemini_skills, gemini_skills_dir, gemini_chrome_ext, gemini_chrome_ext_dir, chatgpt_unified, or chatgpt_plugin)")
	}
	outPath := strings.TrimSpace(req.OutputPath)
	if outPath == "" {
		return ExportPackageResult{}, errors.New("output_path is required")
	}
	if !filepath.IsAbs(outPath) {
		return ExportPackageResult{}, errors.New("output_path must be an absolute path")
	}
	outPath = filepath.Clean(outPath)
	lowerOut := strings.ToLower(outPath)
	isDirExport := kind == ExportKindGeminiSkillsDir || kind == ExportKindGeminiChromeExtDir
	if isDirExport {
		if outPath == string(filepath.Separator) {
			return ExportPackageResult{}, errors.New("output_path cannot be the filesystem root")
		}
		if home, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == outPath {
			return ExportPackageResult{}, errors.New("output_path cannot be the home directory itself; use a subfolder such as codebridge")
		}
		if strings.HasSuffix(lowerOut, ".zip") || strings.HasSuffix(lowerOut, ".tar.gz") || strings.HasSuffix(lowerOut, ".tgz") {
			return ExportPackageResult{}, fmt.Errorf("%s output_path must be a folder path, not an archive filename", kind)
		}
		if info, err := os.Stat(outPath); err == nil && !info.IsDir() {
			return ExportPackageResult{}, errors.New("output_path already exists as a file")
		}
	} else if !strings.HasSuffix(lowerOut, ".zip") && !strings.HasSuffix(lowerOut, ".tar.gz") && !strings.HasSuffix(lowerOut, ".tgz") {
		return ExportPackageResult{}, errors.New("output_path must end with .zip, .tar.gz, or .tgz")
	}

	// Resolve effective public HTTPS MCP URL from explicit input or live daemon state.
	resolvedMCPURL := normalizeExportMCPURL(req.MCPURL)
	if resolvedMCPURL == "" {
		if pub := d.effectiveEmbeddedPublicURL(); strings.HasPrefix(pub, "https://") {
			resolvedMCPURL = strings.TrimRight(pub, "/") + "/mcp"
		}
	}
	websiteURL := ""
	if strings.HasPrefix(resolvedMCPURL, "https://") {
		websiteURL = strings.TrimSuffix(resolvedMCPURL, "/mcp")
	}

	opts := pluginpkg.Options{
		SourceFS:       pluginpkg.EmbeddedV2FS(),
		MCPURL:         resolvedMCPURL,
		AppID:          strings.TrimSpace(req.AppID),
		PluginName:     strings.TrimSpace(req.PluginName),
		DeveloperName:  strings.TrimSpace(req.DeveloperName),
		DeveloperEmail: strings.TrimSpace(req.DeveloperEmail),
		WebsiteURL:     websiteURL,
		Version:        strings.TrimSpace(req.Version),
	}

	var effectiveAppID string
	var effectiveVersion string
	reportMCPURL := resolvedMCPURL
	switch kind {
	case ExportKindGeminiSkills, ExportKindGeminiSkillsDir:
		opts.Mode = pluginpkg.ModeGeminiSkills
		if opts.Version == "" {
			opts.Version = pluginpkg.DefaultUnifiedVersion
		}
		effectiveVersion = opts.Version
	case ExportKindGeminiChromeExt, ExportKindGeminiChromeExtDir:
		opts.Mode = pluginpkg.ModeGeminiChromeExt
		opts.SourceFS = pluginpkg.EmbeddedChromeExtFS()
		effectiveVersion = pluginpkg.EmbeddedChromeExtVersion()
		reportMCPURL = ""
	case ExportKindChatGPTUnified:
		opts.Mode = pluginpkg.ModeUnified
		if opts.Version == "" {
			opts.Version = pluginpkg.DefaultUnifiedVersion
		}
		effectiveVersion = opts.Version
		rawApp := opts.AppID
		if rawApp == "" {
			rawApp = pluginpkg.DefaultUnifiedAppID
		}
		normApp, err := pluginpkg.NormalizeAppID(rawApp)
		if err != nil {
			return ExportPackageResult{}, err
		}
		effectiveAppID = normApp
	case ExportKindChatGPTFullPlugin:
		opts.Mode = pluginpkg.ModePlugin
		if resolvedMCPURL == "" {
			return ExportPackageResult{}, errors.New("mcp_url is required for chatgpt_plugin (start Cloudflare Tunnel or fill in an https://.../mcp URL)")
		}
		if opts.AppID != "" {
			normApp, err := pluginpkg.NormalizeAppID(opts.AppID)
			if err != nil {
				return ExportPackageResult{}, err
			}
			effectiveAppID = normApp
		}
		effectiveVersion = opts.Version
	default:
		return ExportPackageResult{}, fmt.Errorf("unsupported export kind %q (expected gemini_skills, gemini_skills_dir, gemini_chrome_ext, gemini_chrome_ext_dir, chatgpt_unified, or chatgpt_plugin)", req.Kind)
	}

	files, err := pluginpkg.BuildFiles(opts)
	if err != nil {
		return ExportPackageResult{}, err
	}
	if err := pluginpkg.WriteFiles(outPath, files); err != nil {
		return ExportPackageResult{}, fmt.Errorf("write export archive: %w", err)
	}

	var sizeBytes int64
	var shaHex string
	if isDirExport {
		h := sha256.New()
		for _, name := range pluginpkg.SortedArchiveNames(files) {
			data := files[name]
			sizeBytes += int64(len(data))
			_, _ = h.Write([]byte(name))
			_, _ = h.Write([]byte{0})
			_, _ = h.Write(data)
		}
		shaHex = hex.EncodeToString(h.Sum(nil))
	} else {
		raw, err := os.ReadFile(outPath)
		if err != nil {
			return ExportPackageResult{}, fmt.Errorf("stat exported archive: %w", err)
		}
		sum := sha256.Sum256(raw)
		sizeBytes = int64(len(raw))
		shaHex = hex.EncodeToString(sum[:])
	}

	skillsSet := map[string]struct{}{}
	for name := range files {
		if strings.HasPrefix(name, "skills/") && strings.HasSuffix(name, "/SKILL.md") {
			parts := strings.Split(name, "/")
			if len(parts) == 3 {
				skillsSet[parts[1]] = struct{}{}
			}
		} else if strings.HasSuffix(name, "/SKILL.md") {
			parts := strings.Split(name, "/")
			if len(parts) == 2 {
				skillsSet[parts[0]] = struct{}{}
			}
		} else if strings.HasPrefix(name, "references/") && strings.HasSuffix(name, ".md") {
			refName := strings.TrimSuffix(strings.TrimPrefix(name, "references/"), ".md")
			if refName != "" && !strings.Contains(refName, "/") {
				skillsSet[refName] = struct{}{}
			}
		}
	}
	if len(skillsSet) == 0 {
		if _, ok := files["SKILL.md"]; ok {
			skillsSet["codebridge"] = struct{}{}
		}
	}
	skills := make([]string, 0, len(skillsSet))
	for s := range skillsSet {
		skills = append(skills, s)
	}
	sort.Strings(skills)

	if effectiveVersion == "" {
		effectiveVersion = pluginpkg.DefaultUnifiedVersion
	}

	d.log.Info("client package exported",
		"kind", kind,
		"output_path", outPath,
		"size_bytes", sizeBytes,
		"file_count", len(files),
		"skills", len(skills))

	return ExportPackageResult{
		Kind:       kind,
		OutputPath: outPath,
		SizeBytes:  sizeBytes,
		SHA256:     shaHex,
		FileCount:  len(files),
		Skills:     skills,
		Version:    effectiveVersion,
		AppID:      effectiveAppID,
		MCPURL:     reportMCPURL,
	}, nil
}

func normalizeExportMCPURL(raw string) string {
	cleaned := normalizeEmbeddedPublicURL(raw)
	if cleaned == "" {
		return ""
	}
	if strings.HasSuffix(cleaned, "/mcp") {
		return cleaned
	}
	return strings.TrimRight(cleaned, "/") + "/mcp"
}

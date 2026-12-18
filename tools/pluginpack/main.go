// Command pluginpack assembles installable CodeBridge plugin and skill packages:
//   - mode=plugin (default): portable/Codex/ChatGPT plugin from deploy/agent-plugin(-v2)
//   - mode=unified: ChatGPT/Codex codebridge-unified .tar.gz / .zip (app-binding only, no mcp.json)
//   - mode=gemini-skills: standalone Gemini-compatible skills.zip (clean codebridge-*/SKILL.md + README)
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/edynasty/codebridge/internal/pluginpkg"
)

const (
	modePlugin       = pluginpkg.ModePlugin
	modeUnified      = pluginpkg.ModeUnified
	modeGeminiSkills = pluginpkg.ModeGeminiSkills
)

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
	flag.StringVar(&opts.DeveloperName, "developer-name", pluginpkg.DefaultDeveloperName, "developer name for mode=unified manifests")
	flag.StringVar(&opts.DeveloperEmail, "developer-email", pluginpkg.DefaultDeveloperEmail, "developer email for mode=unified manifests")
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
	switch pluginpkg.NormalizeMode(opts.Mode) {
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

func buildFiles(opts options) (map[string][]byte, error) {
	return pluginpkg.BuildFiles(pluginpkg.Options{
		Mode:           opts.Mode,
		MCPURL:         opts.MCPURL,
		AppID:          opts.AppID,
		PluginName:     opts.PluginName,
		DeveloperName:  opts.DeveloperName,
		DeveloperEmail: opts.DeveloperEmail,
		Version:        opts.Version,
		PackageDir:     opts.PackageDir,
	})
}

func writeFiles(out string, files map[string][]byte) error {
	return pluginpkg.WriteFiles(out, files)
}

func validateMCPURL(raw string) (string, error) {
	return pluginpkg.ValidateMCPURL(raw)
}

func pluginIdentity(dir string) (string, error) {
	return pluginpkg.PluginIdentity(dir)
}

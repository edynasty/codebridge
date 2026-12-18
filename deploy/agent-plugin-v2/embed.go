package pluginv2

import "embed"

// FS embeds the checked-in CodeBridge V2 plugin source directory
// (deploy/agent-plugin-v2) so codebridged and desktop apps can assemble
// ChatGPT/Codex plugins and Gemini/Muse skills archives offline at runtime.
//
//go:embed all:skills assets/logo.png plugin.json mcp.json .mcp.json .app.json .codex-plugin/plugin.json README.md scripts/verify-plugin.sh
var FS embed.FS

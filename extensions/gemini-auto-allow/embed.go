package geminiguardian

import "embed"

// FS embeds the clean runtime files of the CodeBridge Gemini Guardian Chrome
// extension (excluding tests and Go source files) so codebridged, the macOS
// desktop app, and the Hub Web UI can deploy or export the extension offline.
//
//go:embed manifest.json README.md background content icons popup shared
var FS embed.FS

// Command codebridge-hub is the standalone Split-mode Universal MCP Hub server
// and administration CLI. It compiles with CGO_ENABLED=0 for Linux, macOS, and
// Windows and shares the same internal/mcphub core as `codebridged hub`.
package main

import (
	"os"

	"github.com/edynasty/codebridge/internal/mcphub"
)

// version is overridden at link time: -X main.version=...
var version = "dev"

func main() {
	os.Exit(mcphub.RunCLI(os.Args[1:], version))
}

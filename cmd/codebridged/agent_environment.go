package main

import (
	"os"
	"strings"
)

// Harnesses do not receive the daemon ingress bearer secret. Provider API keys
// stay in their owning provider's configuration/environment.
func agentEnvironment(tokenEnv string) []string {
	out := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if key == tokenEnv || key == "CODEBRIDGE_TUNNEL_TOKEN" || key == "CODEBRIDGE_TUNNEL_TOKEN_FILE" || key == "CODEBRIDGE_TUNNEL_CONTROL_PLANE_API_KEY_FILE" {
			continue
		}
		out = append(out, entry)
	}
	return out
}

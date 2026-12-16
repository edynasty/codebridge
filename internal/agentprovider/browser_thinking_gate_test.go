//go:build !windows

package agentprovider

import (
	"encoding/json"
	"testing"
)

// A native effective configuration can preserve agent.variant=none while
// omitting title-call options or overriding the task variant back to enabled.
// Neither may cross the launch authorization boundary.
func TestBrowserDelegateRefusesEffectiveThinkingWidening(t *testing.T) {
	s := browserSpec(t)
	server, err := browserServer(s.Environment)
	if err != nil {
		t.Fatal(err)
	}
	permission := browserPermission()
	for _, scenario := range []string{"title-thinking-missing", "title-thinking-enabled", "task-variant-enabled"} {
		t.Run(scenario, func(t *testing.T) {
			options := map[string]any{"thinking": map[string]any{"type": "disabled"}}
			none := map[string]any{"thinking": map[string]any{"type": "disabled"}}
			switch scenario {
			case "title-thinking-missing":
				delete(options, "thinking")
			case "title-thinking-enabled":
				options["thinking"] = map[string]any{"type": "enabled"}
			case "task-variant-enabled":
				none["thinking"] = map[string]any{"type": "enabled"}
			}
			raw, err := json.Marshal(map[string]any{
				"lsp": false, "formatter": false,
				"permission":    permission,
				"mcp":           map[string]json.RawMessage{"codebridge": server},
				"default_agent": "browser_executor",
				"agent": map[string]any{"browser_executor": map[string]any{
					"mode": "primary", "permission": permission, "model": s.Model, "variant": "none",
				}},
				"provider": map[string]any{"ark-coding-plan": map[string]any{
					"models": map[string]any{"deepseek-v4.1-flash": map[string]any{
						"options": options, "variants": map[string]any{"none": none},
					}},
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := validateEffectiveBrowserConfig(raw, permission, server, s.Model); err == nil {
				t.Fatal("native configuration with enabled or unspecified thinking was admitted")
			}
		})
	}
}

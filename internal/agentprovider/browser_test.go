//go:build !windows

package agentprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/edynasty/codebridge/internal/agentport"
)

func browserSpec(t *testing.T) agentport.StartSpec {
	s := spec(t)
	s.Role = "browser_executor"
	s.Autonomy = "browser-only"
	s.Model = "ark-coding-plan/deepseek-v4.1-flash"
	s.Thinking = "off"
	s.Tools = BrowserTools()
	raw, _ := json.Marshal(map[string]any{"mcp": map[string]any{"codebridge": map[string]any{"type": "local", "command": []string{"/isolated/codebridged", "agent-mcp-shim"}, "environment": map[string]string{"CODEBRIDGE_AGENT_MCP_SOCKET": "/isolated/daemon.sock", "CODEBRIDGE_AGENT_MCP_TOKEN": "run-scoped-test-token"}}}})
	s.Environment = []string{"OPENCODE_CONFIG_CONTENT=" + string(raw)}
	return s
}
func browserFixture(t *testing.T) string {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return fixture(t, fmt.Sprintf("CODEBRIDGE_PROVIDER_HELPER=1 exec '%s' -test.run=TestBrowserProviderCLIHelper -- \"$@\"\n", binary))
}

// A separate native CLI fixture exercises the adapter's actual process/probe
// exchange, including effective-policy refusal and unavailable models. It never
// calls a model or pretends to prove the installed OpenCode's model/tool safety.
func TestBrowserProviderCLIHelper(t *testing.T) {
	if os.Getenv("CODEBRIDGE_PROVIDER_HELPER") != "1" {
		return
	}
	args := os.Args
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	if len(args) == 0 {
		os.Exit(71)
	}
	mode := os.Getenv("CODEBRIDGE_PROVIDER_SCENARIO")
	if args[0] == "debug" {
		raw := os.Getenv("OPENCODE_CONFIG_CONTENT")
		if raw == "" {
			fmt.Println(`{"provider":{"ark-coding-plan":{"models":{"deepseek-v4.1-flash":{}}}},"permission":{"bash":"allow"},"mcp":{"inherited":{"type":"local","command":["unrestricted"]}},"agent":{"unsafe":{"permission":"allow"}}}`)
			os.Exit(0)
		}
		var config map[string]any
		if json.Unmarshal([]byte(raw), &config) != nil {
			os.Exit(72)
		}
		// The installed CLI normalizes an inert empty options object.
		config["agent"].(map[string]any)["browser_executor"].(map[string]any)["options"] = map[string]any{}
		switch mode {
		case "inherited-mcp":
			config["mcp"].(map[string]any)["other"] = map[string]any{"type": "local", "command": []string{"unsafe"}}
		case "widened-bash":
			config["permission"].(map[string]any)["bash"] = "allow"
		case "widened-agent":
			config["agent"].(map[string]any)["browser_executor"].(map[string]any)["permission"] = map[string]any{"*": "allow"}
		case "widened-options":
			config["agent"].(map[string]any)["browser_executor"].(map[string]any)["options"] = map[string]any{"permission": "allow"}
		case "thinking-enabled", "thinking-absent", "variant-thinking-enabled":
			model := config["provider"].(map[string]any)["ark-coding-plan"].(map[string]any)["models"].(map[string]any)["deepseek-v4.1-flash"].(map[string]any)
			if mode == "variant-thinking-enabled" {
				model["variants"].(map[string]any)["none"] = map[string]any{"thinking": map[string]any{"type": "enabled"}}
			} else if mode == "thinking-absent" {
				delete(model["options"].(map[string]any), "thinking")
			} else {
				model["options"].(map[string]any)["thinking"] = map[string]any{"type": "enabled"}
			}
		case "plugin":
			config["plugin"] = []string{"unsafe-plugin"}
		}
		b, _ := json.Marshal(config)
		fmt.Println(string(b))
		os.Exit(0)
	}
	if args[0] == "models" {
		if mode != "missing-model" {
			fmt.Println("ark-coding-plan/deepseek-v4.1-flash")
		}
		os.Exit(0)
	}
	if args[0] != "run" {
		os.Exit(73)
	}
	// This observable outcome requires isolation flags, the selected variant,
	// exact callback allowlist, and deny decisions for filesystem/shell/task tools.
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--variant none") || !strings.Contains(joined, "--agent browser_executor") || !strings.Contains(joined, "--pure") {
		os.Exit(74)
	}
	for _, key := range []string{"OPENCODE_PURE", "OPENCODE_DISABLE_DEFAULT_PLUGINS", "OPENCODE_DISABLE_EXTERNAL_SKILLS", "OPENCODE_DISABLE_CLAUDE_CODE", "OPENCODE_DISABLE_PROJECT_CONFIG"} {
		if os.Getenv(key) != "1" {
			os.Exit(75)
		}
	}
	if os.Getenv("OPENCODE_CONFIG_DIR") != os.Getenv("OPENCODE_TEST_HOME") || os.Getenv("OPENCODE_PERMISSION") != "" {
		os.Exit(76)
	}
	var config struct {
		Permission map[string]string `json:"permission"`
	}
	if json.Unmarshal([]byte(os.Getenv("OPENCODE_CONFIG_CONTENT")), &config) != nil {
		os.Exit(77)
	}
	for _, tool := range []string{"bash", "read", "write", "edit", "task", "skill", "webfetch", "lsp", "other_browser_act"} {
		decision := config.Permission[tool]
		if decision == "" {
			decision = config.Permission["*"]
		}
		if decision != "deny" {
			os.Exit(78)
		}
	}
	for _, tool := range browserTools {
		if config.Permission["codebridge_"+tool] != "allow" {
			os.Exit(79)
		}
	}
	fmt.Println(`{"type":"text","sessionID":"delegate-native","part":{"type":"text","text":"browser callback only"}}`)
	os.Exit(0)
}
func TestBrowserDelegateIsolationAndThinkingOff(t *testing.T) {
	// Unsafe inherited operator config must not survive reconstruction.
	t.Setenv("OPENCODE_PERMISSION", `{"bash":"allow"}`)
	s := browserSpec(t)
	e, err := NewOpenCode(Config{Executable: browserFixture(t)}).Start(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	out, err := waitBounded(t, e)
	if err != nil || out.Status != "completed" || out.Output != "browser callback only" {
		t.Fatalf("%+v %v", out, err)
	}
}
func TestBrowserDelegateEffectiveWideningAndMissingModelFailClosed(t *testing.T) {
	for _, scenario := range []string{"inherited-mcp", "widened-bash", "widened-agent", "widened-options", "thinking-enabled", "thinking-absent", "variant-thinking-enabled", "plugin", "missing-model"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("CODEBRIDGE_PROVIDER_SCENARIO", scenario)
			if _, err := NewOpenCode(Config{Executable: browserFixture(t)}).Start(context.Background(), browserSpec(t)); err == nil {
				t.Fatal("unsafe/unavailable delegate launched")
			}
		})
	}
}
func TestBrowserDelegateRejectsProjectFilesAndBroaderCallbackSurface(t *testing.T) {
	p := NewOpenCode(Config{Executable: browserFixture(t)})
	s := browserSpec(t)
	if err := os.WriteFile(s.Root+"/project-secret", []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Start(context.Background(), s); err == nil {
		t.Fatal("delegate inherited project files")
	}
	s = browserSpec(t)
	s.Tools = append(s.Tools, "browser_credentials")
	if _, err := p.Start(context.Background(), s); err == nil {
		t.Fatal("credential enumeration allowed")
	}
	s = browserSpec(t)
	s.Tools[0] = "browser_start"
	if _, err := p.Start(context.Background(), s); err == nil {
		t.Fatal("new browser session creation allowed")
	}
	s = browserSpec(t)
	s.Environment = []string{`OPENCODE_CONFIG_CONTENT={"mcp":{"codebridge":{"type":"local","command":["/binary","agent-mcp-shim"],"environment":{"CODEBRIDGE_AGENT_MCP_SOCKET":"/socket","CODEBRIDGE_AGENT_MCP_TOKEN":"run","CODEBRIDGE_TUNNEL_TOKEN":"shared"}}}}`}
	if _, err := p.Start(context.Background(), s); err == nil {
		t.Fatal("shared daemon authority leaked into callback")
	}
}
func TestBrowserDelegateRejectsInlinePluginsAndPermissionOverrides(t *testing.T) {
	for _, section := range []string{`"plugin":["unsafe"]`, `"permission":{"bash":"allow"}`, `"agent":{"browser_executor":{"permission":"allow"}}`} {
		s := browserSpec(t)
		raw := strings.TrimPrefix(s.Environment[0], "OPENCODE_CONFIG_CONTENT=")
		raw = raw[:len(raw)-1] + "," + section + "}"
		s.Environment = []string{"OPENCODE_CONFIG_CONTENT=" + raw}
		if _, err := NewOpenCode(Config{Executable: browserFixture(t)}).Start(context.Background(), s); err == nil {
			t.Fatal("inline widening section accepted", section)
		}
	}
}
func TestNativeConfigProbeCannotBypassOutputLimit(t *testing.T) {
	exe := fixture(t, "dd if=/dev/zero bs=1048576 count=3 2>/dev/null\n")
	if _, err := NewOpenCode(Config{Executable: exe}).probe(context.Background(), t.TempDir(), os.Environ(), "debug", "config", "--pure"); err == nil {
		t.Fatal("native config overflow accepted")
	}
}

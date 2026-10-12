package agentprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/edynasty/codebridge/internal/agentport"
)

var browserTools = []string{"browser_observe", "browser_act", "browser_navigate", "browser_status", "browser_stop", "browser_auth_required"}

// BrowserTools returns the exact callback surface; it grants no authority itself.
func BrowserTools() []string { return append([]string(nil), browserTools...) }
func validateBrowserSpec(s agentport.StartSpec) error {
	modelProvider, model, named := strings.Cut(s.Model, "/")
	if !named || (modelProvider != "ark-coding-plan" && modelProvider != "ark") || model == "" || len(model) > 128 || strings.ContainsAny(model, "/\\ \t\r\n\x00") || s.Thinking != "off" {
		return errors.New("browser_executor requires configured Ark model and thinking off")
	}
	return validateBrowserBoundary(s)
}

func validateBrowserBoundary(s agentport.StartSpec) error {
	if s.Role != "browser_executor" || s.Autonomy != "browser-only" {
		return errors.New("browser-only requires browser_executor role")
	}
	if s.Thinking != "off" {
		return errors.New("browser_executor requires thinking off")
	}
	if len(s.Tools) != len(browserTools) {
		return errors.New("exact browser tool allowlist required")
	}
	seen := map[string]bool{}
	for _, tool := range s.Tools {
		if seen[tool] {
			return errors.New("duplicate browser tool")
		}
		seen[tool] = true
	}
	for _, tool := range browserTools {
		if !seen[tool] {
			return errors.New("exact browser tool allowlist required")
		}
	}
	return nil
}

type localBrowserMCP struct {
	Type        string            `json:"type"`
	Command     []string          `json:"command"`
	Environment map[string]string `json:"environment"`
	Enabled     *bool             `json:"enabled,omitempty"`
}

func browserServer(env []string) (json.RawMessage, error) {
	var inline string
	for _, item := range env {
		if k, v, ok := strings.Cut(item, "="); ok && k == "OPENCODE_CONFIG_CONTENT" {
			inline = v
		}
	}
	var config struct {
		MCP map[string]json.RawMessage `json:"mcp"`
	}
	envelope := json.NewDecoder(strings.NewReader(inline))
	envelope.DisallowUnknownFields()
	if err := envelope.Decode(&config); err != nil || len(config.MCP) != 1 {
		return nil, errors.New("browser delegate requires only one inline MCP server")
	}
	var trailing any
	if envelope.Decode(&trailing) != io.EOF {
		return nil, errors.New("unexpected trailing browser configuration")
	}
	raw, ok := config.MCP["codebridge"]
	if !ok {
		return nil, errors.New("browser callback server must be codebridge")
	}
	var server localBrowserMCP
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&server); err != nil {
		return nil, errors.New("unsupported browser MCP configuration")
	}
	if server.Type != "local" || len(server.Command) != 2 || !filepath.IsAbs(server.Command[0]) || server.Command[1] != "agent-mcp-shim" || server.Enabled != nil && !*server.Enabled {
		return nil, errors.New("browser callback requires fixed local agent-mcp-shim command")
	}
	if len(server.Environment) != 2 || server.Environment["CODEBRIDGE_AGENT_MCP_SOCKET"] == "" || server.Environment["CODEBRIDGE_AGENT_MCP_TOKEN"] == "" || !filepath.IsAbs(server.Environment["CODEBRIDGE_AGENT_MCP_SOCKET"]) {
		return nil, errors.New("browser callback requires exact run-scoped socket/token environment")
	}
	enabled := true
	server.Enabled = &enabled
	return json.Marshal(server)
}
func browserPermission() map[string]string {
	out := map[string]string{"*": "deny", "external_directory": "deny"}
	for _, tool := range browserTools {
		out["codebridge_"+tool] = "allow"
	}
	return out
}
func managedBrowserConfigAbsent() error {
	paths := []string{"/etc/opencode/opencode.json", "/etc/opencode/opencode.jsonc"}
	if runtime.GOOS == "darwin" {
		paths = []string{"/Library/Application Support/opencode/opencode.json", "/Library/Application Support/opencode/opencode.jsonc", "/Library/Managed Preferences/ai.opencode.managed.plist"}
		u, err := user.Current()
		if err != nil {
			return errors.New("cannot inspect managed OpenCode policy")
		}
		paths = append(paths, filepath.Join("/Library/Managed Preferences", u.Username, "ai.opencode.managed.plist"))
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return errors.New("managed OpenCode configuration prevents browser isolation")
		} else if !errors.Is(err, os.ErrNotExist) {
			return errors.New("cannot inspect managed OpenCode configuration")
		}
	}
	return nil
}

// CLI probes capture bounded local bytes, never surface native config/secrets.
// Use a private regular file: the installed Bun CLI truncates a large console
// write at the pipe capacity when it exits, producing invalid partial JSON.
func (p *Provider) probe(ctx context.Context, root string, env []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := os.CreateTemp("", "codebridge-probe-")
	if err != nil {
		return nil, errors.New("private OpenCode introspection capture unavailable")
	}
	defer func() { _ = output.Close(); _ = os.Remove(output.Name()) }()
	cmd := exec.CommandContext(ctx, p.config.Executable, args...)
	cmd.Dir = root
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	cmd.Stdout = output
	cmd.Stderr = &discardBounded{}
	if err := cmd.Run(); err != nil {
		return nil, errors.New("bounded OpenCode introspection failed")
	}
	if _, err := output.Seek(0, io.SeekStart); err != nil {
		return nil, errors.New("OpenCode introspection capture unreadable")
	}
	raw, err := io.ReadAll(io.LimitReader(output, 2*maxRecord+1))
	if err != nil {
		return nil, errors.New("OpenCode introspection capture unreadable")
	}
	if len(raw) > 2*maxRecord {
		return nil, errors.New("OpenCode introspection exceeded size limit")
	}
	return raw, nil
}

func cleanBrowserEnvironment(env []string) []string {
	out := make([]string, 0, len(env))
	for _, v := range env {
		k, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(k, "OPENCODE_") {
			continue
		}
		out = append(out, v)
	}
	return out
}

// OpenCode 1.18.32 does not generate an Ark "none" variant from reasoning:true.
// Model options also cover native small/title calls, which skip variants.
func browserThinkingProvider(raw json.RawMessage, model string) (json.RawMessage, error) {
	var provider map[string]any
	if json.Unmarshal(raw, &provider) != nil || provider == nil {
		return nil, errors.New("invalid configured Ark provider")
	}
	models, ok := provider["models"].(map[string]any)
	if !ok {
		return nil, errors.New("selected Ark model has no configured definition")
	}
	definition, ok := models[model].(map[string]any)
	if !ok {
		return nil, errors.New("selected Ark model has no configured definition")
	}
	options, _ := definition["options"].(map[string]any)
	if options == nil {
		options = map[string]any{}
	}
	options["thinking"] = map[string]any{"type": "disabled"}
	definition["options"] = options
	variants, _ := definition["variants"].(map[string]any)
	if variants == nil {
		variants = map[string]any{}
	}
	none, _ := variants["none"].(map[string]any)
	if none == nil {
		none = map[string]any{}
	}
	none["thinking"] = map[string]any{"type": "disabled"}
	variants["none"] = none
	definition["variants"] = variants
	return json.Marshal(provider)
}
func (p *Provider) prepareBrowser(ctx context.Context, s agentport.StartSpec, env []string) ([]string, func(), error) {
	if err := validateBrowserSpec(s); err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(s.Root)
	if err != nil || len(entries) != 0 {
		return nil, nil, errors.New("browser delegate requires an empty isolated root")
	}
	if err = managedBrowserConfigAbsent(); err != nil {
		return nil, nil, err
	}
	server, err := browserServer(env)
	if err != nil {
		return nil, nil, err
	}
	// Read provider definitions with external/default plugins disabled, before
	// isolating discovery. Retain only the selected provider, not its permissions,
	// MCP servers, agents, instructions, tools or plugins.
	base := cleanBrowserEnvironment(env)
	base = append(base, "OPENCODE_PURE=1", "OPENCODE_DISABLE_DEFAULT_PLUGINS=1", "OPENCODE_DISABLE_EXTERNAL_SKILLS=1", "OPENCODE_DISABLE_CLAUDE_CODE=1", "OPENCODE_DISABLE_AUTOUPDATE=1")
	native, err := p.probe(ctx, s.Root, base, "debug", "config", "--pure")
	if err != nil {
		return nil, nil, err
	}
	var source struct {
		Provider map[string]json.RawMessage `json:"provider"`
	}
	modelProvider, modelName, _ := strings.Cut(s.Model, "/")
	if json.Unmarshal(native, &source) != nil || len(source.Provider[modelProvider]) == 0 {
		return nil, nil, errors.New("approved OpenCode model provider is not configured")
	}
	source.Provider[modelProvider], err = browserThinkingProvider(source.Provider[modelProvider], modelName)
	if err != nil {
		return nil, nil, err
	}
	isolated, err := os.MkdirTemp("", "codebridge-browser-config-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(isolated) }
	permission := browserPermission()
	config := map[string]any{"$schema": "https://opencode.ai/config.json", "provider": map[string]json.RawMessage{modelProvider: source.Provider[modelProvider]}, "enabled_providers": []string{modelProvider}, "mcp": map[string]json.RawMessage{"codebridge": server}, "permission": permission, "agent": map[string]any{"browser_executor": map[string]any{"mode": "primary", "permission": permission, "model": s.Model, "variant": "none"}}, "default_agent": "browser_executor", "plugin": []string{}, "instructions": []string{}, "skills": map[string]any{"paths": []string{}, "urls": []string{}}, "lsp": false, "formatter": false, "autoupdate": false, "share": "disabled"}
	raw, err := json.Marshal(config)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	// OPENCODE_TEST_HOME redirects the native ~/.opencode scan without changing
	// HOME or native auth's XDG_DATA_HOME. The native source explicitly supports it.
	env = append(base, "XDG_CONFIG_HOME="+isolated, "OPENCODE_CONFIG_DIR="+isolated, "OPENCODE_TEST_HOME="+isolated, "OPENCODE_DISABLE_PROJECT_CONFIG=1", "OPENCODE_CONFIG_CONTENT="+string(raw))
	effective, err := p.probe(ctx, s.Root, env, "debug", "config", "--pure")
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = validateEffectiveBrowserConfig(effective, permission, server, s.Model); err != nil {
		cleanup()
		return nil, nil, err
	}
	models, err := p.probe(ctx, s.Root, env, "models", modelProvider, "--pure")
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	available := false
	for _, line := range strings.Split(string(models), "\n") {
		if strings.TrimSpace(line) == s.Model {
			available = true
		}
	}
	if !available {
		cleanup()
		return nil, nil, errors.New("approved browser_executor model is unavailable")
	}
	return env, cleanup, nil
}
func validateEffectiveBrowserConfig(raw []byte, permission map[string]string, server json.RawMessage, model string) error {
	var c struct {
		Permission map[string]string `json:"permission"`
		Provider   map[string]struct {
			Models map[string]struct {
				Options  map[string]json.RawMessage            `json:"options"`
				Variants map[string]map[string]json.RawMessage `json:"variants"`
			} `json:"models"`
		} `json:"provider"`
		MCP   map[string]json.RawMessage `json:"mcp"`
		Agent map[string]struct {
			Permission map[string]string `json:"permission"`
			Mode       string            `json:"mode"`
			Model      string            `json:"model"`
			Variant    string            `json:"variant"`
		} `json:"agent"`
		Plugin       []json.RawMessage `json:"plugin"`
		Instructions []string          `json:"instructions"`
		Tools        map[string]bool   `json:"tools"`
		DefaultAgent string            `json:"default_agent"`
		Skills       struct {
			Paths []string `json:"paths"`
			URLs  []string `json:"urls"`
		} `json:"skills"`
	}
	var unsafe struct {
		LSP       json.RawMessage            `json:"lsp"`
		Formatter json.RawMessage            `json:"formatter"`
		Command   map[string]json.RawMessage `json:"command"`
		Mode      map[string]json.RawMessage `json:"mode"`
	}
	if json.Unmarshal(raw, &unsafe) != nil || string(unsafe.LSP) != "false" || string(unsafe.Formatter) != "false" || len(unsafe.Command) > 0 || len(unsafe.Mode) > 0 {
		return errors.New("effective OpenCode config enables unrelated execution")
	}
	if json.Unmarshal(raw, &c) != nil || !reflect.DeepEqual(c.Permission, permission) || len(c.MCP) != 1 || len(c.Agent) != 1 || c.DefaultAgent != "browser_executor" || len(c.Plugin) > 0 || len(c.Instructions) > 0 || len(c.Tools) > 0 || len(c.Skills.Paths) > 0 || len(c.Skills.URLs) > 0 {
		return errors.New("effective OpenCode config widens browser isolation")
	}
	modelProvider, modelName, _ := strings.Cut(model, "/")
	definition := c.Provider[modelProvider].Models[modelName]
	var thinking, variantThinking map[string]string
	if json.Unmarshal(definition.Options["thinking"], &thinking) != nil || json.Unmarshal(definition.Variants["none"]["thinking"], &variantThinking) != nil || !reflect.DeepEqual(thinking, map[string]string{"type": "disabled"}) || !reflect.DeepEqual(variantThinking, thinking) {
		return errors.New("effective OpenCode model does not disable Ark thinking")
	}
	agent, ok := c.Agent["browser_executor"]
	if !ok || !reflect.DeepEqual(agent.Permission, permission) || agent.Mode != "primary" || agent.Model != model || agent.Variant != "none" {
		return errors.New("effective OpenCode agent widens browser isolation")
	}
	var agents map[string]json.RawMessage
	var envelope struct {
		Agent map[string]json.RawMessage `json:"agent"`
	}
	_ = json.Unmarshal(raw, &envelope)
	agents = envelope.Agent
	var extras map[string]json.RawMessage
	_ = json.Unmarshal(agents["browser_executor"], &extras)
	for key := range extras {
		switch key {
		case "mode", "permission", "model", "variant":
		case "options":
			var options map[string]json.RawMessage
			if json.Unmarshal(extras[key], &options) != nil || options == nil || len(options) != 0 {
				return errors.New("effective browser agent includes unapproved options")
			}
		default:
			return errors.New("effective browser agent includes unapproved override: " + key)
		}
	}
	var expected, actual any
	if json.Unmarshal(server, &expected) != nil || json.Unmarshal(c.MCP["codebridge"], &actual) != nil || !reflect.DeepEqual(expected, actual) {
		return errors.New("effective OpenCode MCP differs from run callback")
	}
	return nil
}

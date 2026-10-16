// Package agentprovider adapts local CLI harnesses to the V2 agent boundary.
// History and live projections reuse the V1 agentops session adapters only;
// no V1 permission state, scheduler or lifecycle persistence is used.
package agentprovider

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/agentops"
	"github.com/edynasty/codebridge/internal/agentport"
)

// Config is trusted composition-root configuration, not a model-facing API.
// StateDir means OMP agent directory, Codex home, or OpenCode XDG data home.
type Config struct {
	Executable        string
	StateDir          string
	Environment       []string
	DeniedEnvironment []string
	// BrowserEvidenceDir opts an operator acceptance run into private native counts.
	// It must already exist, be absolute, owned by this user, and inaccessible to others.
	BrowserEvidenceDir string
}
type Provider struct {
	id      string
	config  Config
	history agentops.HarnessSessionAdapter
}

func NewOMP(c Config) *Provider {
	return newProvider("omp", c, agentops.NewOMPSessionAdapter(c.StateDir))
}
func NewCodex(c Config) *Provider {
	return newProvider("codex", c, agentops.NewCodexSessionAdapter(c.StateDir))
}
func NewOpenCode(c Config) *Provider {
	return newProvider("opencode", c, agentops.NewOpenCodeSessionAdapter(c.StateDir))
}
func newProvider(id string, c Config, h agentops.HarnessSessionAdapter) *Provider {
	if c.Executable == "" {
		c.Executable = id
	}
	c.Environment = append([]string(nil), c.Environment...)
	c.DeniedEnvironment = append([]string(nil), c.DeniedEnvironment...)
	return &Provider{id: id, config: c, history: h}
}
func (p *Provider) Describe() agentport.Description {
	modes := []agentport.AutonomyMode{{Name: "host-full", Ceiling: "host-full", Description: "Native CLI auto-approval; full host access, no sandbox boundary"}}
	if p.id == "codex" {
		modes = []agentport.AutonomyMode{{Name: "read-only", Ceiling: "read-only", Description: "Codex exec sandbox_mode=read-only; approval_policy=never"}, {Name: "workspace-write", Ceiling: "workspace-write", Description: "Codex exec sandbox_mode=workspace-write; approval_policy=never"}, {Name: "host-full", Ceiling: "host-full", Description: "Codex exec sandbox_mode=danger-full-access; approval_policy=never"}}
	}
	if p.id == "opencode" || p.id == "omp" {
		modes = append(modes, agentport.AutonomyMode{Name: "browser-only", Ceiling: "browser-only", Description: "Verified native exact callback registry in isolated config/root; provider-side restriction, NOT an OS sandbox"})
	}
	return agentport.Description{ID: p.id, ContractVersion: "v1", Capabilities: agentport.Capabilities{Resume: true, History: true, LiveEvents: true, Cancel: true}, Autonomy: modes}
}
func (p *Provider) Health(ctx context.Context) agentport.Health {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.config.Executable, "--version")
	cmd.Env = sanitizedEnvironment(append(os.Environ(), p.config.Environment...), p.config.DeniedEnvironment)
	cmd.WaitDelay = time.Second
	cmd.Stdout = &discardBounded{}
	cmd.Stderr = &discardBounded{}
	if err := cmd.Run(); err != nil {
		return agentport.Health{Status: "unavailable", Reason: "CLI version check failed"}
	}
	return agentport.Health{Status: "healthy"}
}

type discardBounded struct{}

func (*discardBounded) Write(b []byte) (int, error) { return len(b), nil }
func (p *Provider) args(s agentport.StartSpec) ([]string, error) {
	if strings.TrimSpace(s.Task) == "" {
		return nil, errors.New("task required")
	}
	if !filepath.IsAbs(s.Root) {
		return nil, errors.New("absolute project root required")
	}
	browser := (p.id == "opencode" || p.id == "omp") && s.Autonomy == "browser-only"
	if browser {
		validate := validateBrowserSpec
		if p.id == "omp" {
			validate = validateOMPBrowserSpec
		}
		if err := validate(s); err != nil {
			return nil, err
		}
	} else {
		if s.Role != "" {
			return nil, errors.New("native roles/profiles are not supported: may override autonomy")
		}
		if len(s.Tools) > 0 {
			return nil, errors.New("tool allowlist enforcement not supported by this provider")
		}
	}
	if s.Thinking != "" {
		switch s.Thinking {
		case "off", "minimal", "low", "medium", "high", "xhigh", "max":
		default:
			return nil, errors.New("unsupported thinking level")
		}
	}
	if s.Session != nil && (s.Session.NativeID == "" || strings.HasPrefix(s.Session.NativeID, "-")) {
		return nil, errors.New("native session ID required")
	}
	var a []string
	switch p.id {
	case "omp":
		if s.Autonomy != "host-full" && !browser {
			return nil, errors.New("OMP supports host-full or restricted browser-only")
		}
		a = []string{"--mode", "rpc", "--no-ui", "--cwd", s.Root, "--auto-approve", "--allow-home", "--no-title"}
		if s.Session != nil {
			target := s.Session.NativeID
			if s.Session.Locator != "" {
				target = s.Session.Locator
			}
			a = append(a, "--resume", target)
		}
		if s.Thinking != "" {
			a = append(a, "--thinking", s.Thinking)
		}
	case "opencode":
		if s.Autonomy != "host-full" && !browser {
			return nil, errors.New("OpenCode supports host-full or restricted browser-only")
		}
		// External plugins can retain a completed headless CLI indefinitely.
		// V2 owns the Run lifecycle; native provider/MCP/session config remains.
		a = []string{"run", "--pure", "--format", "json", "--auto", "--dir", s.Root}
		if browser {
			a = append(a, "--agent", "browser_executor")
		}
		if s.Session != nil {
			a = append(a, "--session", s.Session.NativeID)
		}
		if s.Thinking == "off" {
			a = append(a, "--variant", "none")
		} else if s.Thinking != "" {
			a = append(a, "--variant", s.Thinking)
		}
	case "codex":
		sandbox := map[string]string{"read-only": "read-only", "workspace-write": "workspace-write", "host-full": "danger-full-access"}[s.Autonomy]
		if sandbox == "" {
			return nil, errors.New("unsupported Codex autonomy")
		}
		// Exec and resume have different flag scopes; both support explicit -c.
		a = []string{"exec"}
		if s.Session != nil {
			a = append(a, "resume", s.Session.NativeID)
		} else {
			a = append(a, "--sandbox", sandbox)
		}
		a = append(a, "-c", "sandbox_mode=\""+sandbox+"\"", "-c", "approval_policy=\"never\"")
		if s.Thinking != "" {
			if s.Thinking == "off" {
				return nil, errors.New("codex off reasoning is not supported")
			}
			a = append(a, "-c", "model_reasoning_effort=\""+s.Thinking+"\"")
		}
		a = append(a, "--json", "--skip-git-repo-check")
	}
	if s.Model != "" {
		a = append(a, "--model", s.Model)
	}
	if p.id != "omp" {
		a = append(a, "--", s.Task)
	}
	return a, nil
}
func (p *Provider) Start(ctx context.Context, s agentport.StartSpec) (agentport.Execution, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a, err := p.args(s)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(p.config.Executable, a...)
	cmd.Dir = s.Root
	cmd.Env = append(os.Environ(), p.config.Environment...)
	cmd.Env = append(cmd.Env, s.Environment...)
	if p.config.StateDir != "" {
		key := map[string]string{"omp": "PI_CODING_AGENT_DIR", "codex": "CODEX_HOME", "opencode": "XDG_DATA_HOME"}[p.id]
		cmd.Env = append(cmd.Env, key+"="+p.config.StateDir)
	}
	cmd.Env = sanitizedEnvironment(cmd.Env, p.config.DeniedEnvironment)
	var cleanup func()
	if p.id == "opencode" && s.Autonomy == "browser-only" {
		cmd.Env, cleanup, err = p.prepareBrowser(ctx, s, cmd.Env)
		if err != nil {
			return nil, err
		}
	}
	if p.id == "omp" && s.Autonomy == "browser-only" {
		cmd, cleanup, err = p.prepareOMPBrowser(ctx, s, cmd.Env)
		if err != nil {
			return nil, err
		}
	}
	result, err := launch(ctx, p, cmd, s, cleanup)
	if err != nil && cleanup != nil {
		cleanup()
	}
	return result, err
}
func (p *Provider) ListSessions(ctx context.Context, root string, limit int) ([]agentport.SessionRef, error) {
	refs, err := p.history.List(ctx, agentops.SessionListRequest{Root: root, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]agentport.SessionRef, 0, len(refs))
	for _, r := range refs {
		out = append(out, agentport.SessionRef{NativeID: r.ID, Locator: r.Locator})
	}
	return out, nil
}
func projection(e agentops.SessionEntry) (agentport.Event, bool) {
	switch e.Kind {
	case "message", "tool_call", "tool_result", "activity", "file_change", "command", "error", "runtime":
	default:
		return agentport.Event{}, false
	}
	v := agentport.Event{Kind: e.Kind, TurnRef: e.ToolCall, Text: e.Text, ToolName: e.ToolName, Role: e.Role, Status: e.Status, ToolCallID: e.ToolCall}
	if !e.At.IsZero() {
		v.At = &e.At
	}
	return v, true
}
func (p *Provider) ReadSession(ctx context.Context, ref agentport.SessionRef, cursor int64, limit int) (agentport.SessionPage, error) {
	page, err := p.history.Read(ctx, agentops.HarnessSessionRef{Harness: p.id, ID: ref.NativeID, Locator: ref.Locator}, agentops.SessionReadRequest{After: cursor, Limit: limit})
	if err != nil {
		return agentport.SessionPage{}, err
	}
	return projectSessionPage(p.id, ref, page), nil
}

func projectSessionPage(provider string, ref agentport.SessionRef, page agentops.SessionPage) agentport.SessionPage {
	out := agentport.SessionPage{Provider: provider, Session: ref, NextCursor: page.NextCursor, EOF: page.EOF}
	var sourceSeq int64
	var sourceIndex int
	for _, e := range page.Entries {
		if e.SourceSeq != sourceSeq {
			sourceSeq, sourceIndex = e.SourceSeq, 0
		}
		if v, ok := projection(e); ok {
			if e.SourceSeq > 0 {
				v.Source = &agentport.SourcePosition{Sequence: e.SourceSeq, Index: sourceIndex}
			}
			out.Entries = append(out.Entries, v)
		}
		sourceIndex++
	}
	return out
}

var _ agentport.Provider = (*Provider)(nil)
var _ agentport.History = (*Provider)(nil)

// Apply exclusions after every override so a caller cannot restore daemon authority.
func sanitizedEnvironment(env, denied []string) []string {
	blocked := map[string]bool{"CODEBRIDGE_TUNNEL_TOKEN": true}
	for _, key := range denied {
		blocked[key] = true
	}
	out := make([]string, 0, len(env))
	for _, v := range env {
		key, _, _ := strings.Cut(v, "=")
		if !blocked[key] {
			out = append(out, v)
		}
	}
	return out
}

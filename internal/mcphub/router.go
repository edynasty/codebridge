package mcphub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const hostListToolName = "host_list"

// RemoteCallAuditEvent reports the outcome of one tool call forwarded to a
// remote peer PC through MultiHostRouter.
type RemoteCallAuditEvent struct {
	StartedAt  time.Time
	DurationMS int64
	Identity   AuthIdentity
	ClientName string
	HostID     string
	ToolName   string
	Arguments  map[string]any
	Result     *mcp.CallToolResult
	Err        error
}

// RouterConfig configures a MultiHostRouter spanning an optional local
// embedded host and/or a remote HostRegistry.
type RouterConfig struct {
	Local                *LocalProvider
	Registry             *HostRegistry
	DefaultHostID        string
	SchemaProfile        compat.SchemaProfile
	CallTimeout          time.Duration
	OnRemoteCallComplete func(context.Context, RemoteCallAuditEvent)
}

// MultiHostRouter implements ToolProvider across multiple managed PCs (Split
// mode or Embedded-with-Peers mode), exposing host_list, union tool schemas
// with optional `host` injection, deterministic fail-closed routing, and
// single-host /hosts/{host_id}/mcp isolation.
type MultiHostRouter struct {
	cfg RouterConfig
}

// NewMultiHostRouter creates a MultiHostRouter.
func NewMultiHostRouter(cfg RouterConfig) *MultiHostRouter {
	if cfg.SchemaProfile == "" {
		cfg.SchemaProfile = compat.ProfileUniversal
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = defaultLocalCallTimeout
	}
	cfg.DefaultHostID = strings.TrimSpace(cfg.DefaultHostID)
	return &MultiHostRouter{cfg: cfg}
}

// IsMultiHost reports true when remote peer PCs are managed by this router.
func (r *MultiHostRouter) IsMultiHost() bool {
	return r.cfg.Registry != nil
}

// OnCatalogChanged subscribes to remote peer catalog updates.
func (r *MultiHostRouter) OnCatalogChanged(fn func()) func() {
	if r.cfg.Registry == nil {
		return func() {}
	}
	return r.cfg.Registry.OnCatalogChanged(fn)
}

// Close closes the underlying local provider if present (Registry lifecycle is
// owned by the hub runner/daemon).
func (r *MultiHostRouter) Close() error {
	if r.cfg.Local != nil {
		return r.cfg.Local.Close()
	}
	return nil
}

// ListHosts returns all hosts visible to id (strictly enforcing tenant
// isolation, AllowedHosts, and local_mcp local-only confinement).
func (r *MultiHostRouter) ListHosts(ctx context.Context, id AuthIdentity) ([]HostInfo, error) {
	var out []HostInfo
	seen := map[string]bool{}

	if r.cfg.Local != nil {
		localHosts, err := r.cfg.Local.ListHosts(ctx, id)
		if err == nil {
			for _, h := range localHosts {
				h.IsDefault = r.isDefaultHost(h.HostID, len(localHosts) == 1 && r.cfg.Registry == nil)
				out = append(out, h)
				seen[h.HostID] = true
			}
		}
	}

	// Architecture invariant: local_mcp tokens NEVER see or route to remote peer PCs.
	if r.cfg.Registry != nil && id.ScopeChannel != ScopeChannelLocalMCP {
		for _, h := range r.cfg.Registry.ListHosts(id.AccountID) {
			if seen[h.HostID] || !id.AllowsHost(h.HostID) {
				continue
			}
			h.IsDefault = r.isDefaultHost(h.HostID, false)
			out = append(out, h)
		}
	}

	// If no explicit default was set and exactly 1 host is online, mark it default.
	if r.cfg.DefaultHostID == "" {
		onlineIdx := -1
		onlineCount := 0
		for i, h := range out {
			if h.Online {
				onlineCount++
				onlineIdx = i
			}
		}
		if onlineCount == 1 {
			out[onlineIdx].IsDefault = true
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsLocal != out[j].IsLocal {
			return out[i].IsLocal
		}
		return out[i].HostID < out[j].HostID
	})
	return out, nil
}

func (r *MultiHostRouter) isDefaultHost(hostID string, fallback bool) bool {
	if r.cfg.DefaultHostID != "" {
		return strings.EqualFold(r.cfg.DefaultHostID, hostID)
	}
	return fallback
}

// ListTools returns either:
//   - fixedHostID != "": only that host's sanitized tools (no host_list, no host arg injection)
//   - fixedHostID == "": built-in host_list (when multi-host & non-local_mcp) plus
//     the union of tools across all online visible hosts with optional `host` injected.
func (r *MultiHostRouter) ListTools(ctx context.Context, id AuthIdentity, fixedHostID string) ([]*mcp.Tool, error) {
	fixedHostID = strings.TrimSpace(fixedHostID)
	if fixedHostID != "" {
		if !id.AllowsHost(fixedHostID) {
			return nil, ErrHostForbidden
		}
		if r.isLocalHost(fixedHostID) && r.cfg.Local != nil {
			return r.cfg.Local.ListTools(ctx, id, fixedHostID)
		}
		if id.ScopeChannel == ScopeChannelLocalMCP {
			return nil, ErrHostForbidden
		}
		if r.cfg.Registry == nil {
			return nil, ErrHostNotFound
		}
		raw, err := r.cfg.Registry.HostTools(id.AccountID, fixedHostID)
		if err != nil {
			return nil, err
		}
		return r.filterAndSanitize(raw, id.AllowComputer, false), nil
	}

	// Multi-host (or local_mcp restricted to local) union catalog.
	union := map[string]*mcp.Tool{}
	var order []string
	addTools := func(tools []*mcp.Tool) {
		for _, t := range tools {
			if t == nil || strings.TrimSpace(t.Name) == "" {
				continue
			}
			if _, exists := union[t.Name]; !exists {
				union[t.Name] = t
				order = append(order, t.Name)
			}
		}
	}

	injectHost := r.cfg.Registry != nil && id.ScopeChannel != ScopeChannelLocalMCP
	if r.cfg.Local != nil {
		if localTools, err := r.cfg.Local.ListTools(ctx, id, ""); err == nil {
			for _, t := range localTools {
				if injectHost {
					t = injectHostParameter(t)
				}
				addTools([]*mcp.Tool{t})
			}
		}
	}

	if r.cfg.Registry != nil && id.ScopeChannel != ScopeChannelLocalMCP {
		hosts := r.cfg.Registry.ListHosts(id.AccountID)
		for _, h := range hosts {
			if !h.Online || !id.AllowsHost(h.HostID) {
				continue
			}
			raw, err := r.cfg.Registry.HostTools(id.AccountID, h.HostID)
			if err != nil {
				continue
			}
			addTools(r.filterAndSanitize(raw, id.AllowComputer, true))
		}
	}

	sort.Strings(order)
	out := make([]*mcp.Tool, 0, len(order)+1)
	if injectHost {
		out = append(out, hostListToolDefinition())
	}
	for _, name := range order {
		out = append(out, union[name])
	}
	return out, nil
}

// CallTool resolves the target PC deterministically (fail-closed on ambiguity,
// missing/offline host, or cross-tenant / unsupported tool) and forwards the
// call with the injected `host` parameter stripped.
func (r *MultiHostRouter) CallTool(ctx context.Context, id AuthIdentity, fixedHostID, toolName string, args map[string]any) (*mcp.CallToolResult, error) {
	fixedHostID = strings.TrimSpace(fixedHostID)
	toolName = strings.TrimSpace(toolName)

	if toolName == hostListToolName {
		if fixedHostID != "" {
			return nil, errors.New("host_list is not available on a host-scoped endpoint")
		}
		if id.ScopeChannel == ScopeChannelLocalMCP && r.cfg.Registry != nil && r.cfg.Local == nil {
			return nil, ErrHostForbidden
		}
		return r.handleHostList(ctx, id)
	}

	if !compat.IsUniversalAllowedTool(&mcp.Tool{Name: toolName}, id.AllowComputer) {
		return nil, fmt.Errorf("tool %q is not permitted on this universal MCP channel", toolName)
	}

	requestedHost := ""
	if args != nil {
		if raw, ok := args["host"]; ok && raw != nil {
			s, ok := raw.(string)
			if !ok {
				return nil, errors.New("host argument must be a string")
			}
			requestedHost = strings.TrimSpace(s)
		}
	}

	started := time.Now()
	emitAudit := func(hostID string, callArgs map[string]any, res *mcp.CallToolResult, callErr error) {
		if r.cfg.OnRemoteCallComplete == nil {
			return
		}
		durMS := time.Since(started).Milliseconds()
		if durMS < 0 {
			durMS = 0
		}
		r.cfg.OnRemoteCallComplete(ctx, RemoteCallAuditEvent{
			StartedAt:  started.UTC(),
			DurationMS: durMS,
			Identity:   id,
			ClientName: CallerClientNameFromContext(ctx),
			HostID:     hostID,
			ToolName:   toolName,
			Arguments:  callArgs,
			Result:     res,
			Err:        callErr,
		})
	}

	target, err := r.resolveTargetHost(ctx, id, fixedHostID, requestedHost)
	if err != nil {
		auditHost := requestedHost
		if auditHost == "" {
			auditHost = fixedHostID
		}
		emitAudit(auditHost, stripHostArg(args), nil, err)
		return nil, err
	}

	// Strip injected `host` argument before forwarding so target codebridged
	// receives exact original tool arguments.
	cleanArgs := stripHostArg(args)

	if target.IsLocal && r.cfg.Local != nil {
		// Verify local host supports the requested tool before forwarding.
		if localTools, err := r.cfg.Local.ListTools(ctx, id, target.HostID); err == nil {
			supported := false
			for _, t := range localTools {
				if t.Name == toolName {
					supported = true
					break
				}
			}
			if !supported {
				unsupportedErr := fmt.Errorf("tool %q is not supported on host %q (%s)", toolName, target.HostID, target.OS)
				emitAudit(target.HostID, cleanArgs, nil, unsupportedErr)
				return nil, unsupportedErr
			}
		}
		return r.cfg.Local.CallTool(ctx, id, target.HostID, toolName, cleanArgs)
	}

	if id.ScopeChannel == ScopeChannelLocalMCP {
		emitAudit(target.HostID, cleanArgs, nil, ErrHostForbidden)
		return nil, ErrHostForbidden
	}
	if r.cfg.Registry == nil {
		emitAudit(target.HostID, cleanArgs, nil, ErrHostNotFound)
		return nil, ErrHostNotFound
	}

	// Pre-forward capability check: fail fast if target PC does not advertise toolName.
	supported, err := r.cfg.Registry.HostSupportsTool(id.AccountID, target.HostID, toolName)
	if err != nil {
		emitAudit(target.HostID, cleanArgs, nil, err)
		return nil, err
	}
	if !supported {
		unsupportedErr := fmt.Errorf("tool %q is not supported on host %q (%s)", toolName, target.HostID, target.OS)
		emitAudit(target.HostID, cleanArgs, nil, unsupportedErr)
		return nil, unsupportedErr
	}

	res, err := r.cfg.Registry.CallTool(ctx, id.AccountID, target.HostID, toolName, cleanArgs, r.cfg.CallTimeout)
	emitAudit(target.HostID, cleanArgs, res, err)
	return res, err
}

func (r *MultiHostRouter) handleHostList(ctx context.Context, id AuthIdentity) (*mcp.CallToolResult, error) {
	hosts, err := r.ListHosts(ctx, id)
	if err != nil {
		return nil, err
	}
	onlineCount := 0
	defaultHostID := ""
	for _, h := range hosts {
		if h.Online {
			onlineCount++
		}
		if h.IsDefault {
			defaultHostID = h.HostID
		}
	}
	payload := map[string]any{
		"hosts":           hosts,
		"online_count":    onlineCount,
		"default_host_id": defaultHostID,
	}
	return compat.SanitizeResult(&mcp.CallToolResult{
		StructuredContent: payload,
	}), nil
}

func (r *MultiHostRouter) resolveTargetHost(ctx context.Context, id AuthIdentity, fixedHostID, requestedHost string) (HostInfo, error) {
	visible, err := r.ListHosts(ctx, id)
	if err != nil {
		return HostInfo{}, err
	}

	// 1. Host-scoped endpoint (/hosts/{host_id}/mcp) locks target strictly.
	if fixedHostID != "" {
		if !id.AllowsHost(fixedHostID) {
			return HostInfo{}, ErrHostForbidden
		}
		if requestedHost != "" && !strings.EqualFold(requestedHost, fixedHostID) {
			return HostInfo{}, fmt.Errorf("%w: endpoint is locked to host %q, cannot target %q", ErrHostForbidden, fixedHostID, requestedHost)
		}
		for _, h := range visible {
			if strings.EqualFold(h.HostID, fixedHostID) {
				if !h.Online {
					return HostInfo{}, fmt.Errorf("%w: host %q is currently offline", ErrHostOffline, h.HostID)
				}
				return h, nil
			}
		}
		return HostInfo{}, fmt.Errorf("%w: host %q", ErrHostNotFound, fixedHostID)
	}

	// Build online summary for helpful fail-closed diagnostics.
	var online []HostInfo
	for _, h := range visible {
		if h.Online {
			online = append(online, h)
		}
	}

	// 2. Explicit `host` argument provided.
	if requestedHost != "" {
		// Exact host_id match first.
		for _, h := range visible {
			if strings.EqualFold(h.HostID, requestedHost) {
				if !h.Online {
					return HostInfo{}, fmt.Errorf("%w: host %q is offline (online: %s)", ErrHostOffline, h.HostID, formatOnlineHosts(online))
				}
				return h, nil
			}
		}
		// Unique case-insensitive display name match.
		var nameMatches []HostInfo
		for _, h := range visible {
			if strings.EqualFold(h.Name, requestedHost) {
				nameMatches = append(nameMatches, h)
			}
		}
		if len(nameMatches) == 1 {
			h := nameMatches[0]
			if !h.Online {
				return HostInfo{}, fmt.Errorf("%w: host %q (%s) is offline (online: %s)", ErrHostOffline, h.HostID, h.Name, formatOnlineHosts(online))
			}
			return h, nil
		}
		if len(nameMatches) > 1 {
			return HostInfo{}, fmt.Errorf("%w: host name %q matches multiple hosts; specify host_id from host_list (%s)", ErrHostAmbiguous, requestedHost, formatOnlineHosts(online))
		}
		return HostInfo{}, fmt.Errorf("%w: unknown host %q (online: %s)", ErrHostNotFound, requestedHost, formatOnlineHosts(online))
	}

	// 3. `host` argument omitted: deterministic auto-route only when unambiguous.
	if len(online) == 0 {
		return HostInfo{}, fmt.Errorf("%w: no_online_hosts (call host_list to inspect registered computers)", ErrHostOffline)
	}
	if len(online) == 1 {
		return online[0], nil
	}
	if r.cfg.DefaultHostID != "" {
		for _, h := range online {
			if strings.EqualFold(h.HostID, r.cfg.DefaultHostID) {
				return h, nil
			}
		}
	}
	return HostInfo{}, fmt.Errorf("%w: %d computers are online (%s); pass host=<host_id> or use /hosts/<host_id>/mcp", ErrHostAmbiguous, len(online), formatOnlineHosts(online))
}

func (r *MultiHostRouter) isLocalHost(hostID string) bool {
	return r.cfg.Local != nil && strings.EqualFold(r.cfg.Local.HostID(), hostID)
}

func (r *MultiHostRouter) filterAndSanitize(raw []*mcp.Tool, allowComputer, injectHost bool) []*mcp.Tool {
	out := make([]*mcp.Tool, 0, len(raw))
	for _, t := range raw {
		if !compat.IsUniversalAllowedTool(t, allowComputer) {
			continue
		}
		clean := compat.SanitizeTool(t, r.cfg.SchemaProfile)
		if injectHost {
			clean = injectHostParameter(clean)
		}
		out = append(out, clean)
	}
	return out
}

func hostListToolDefinition() *mcp.Tool {
	return &mcp.Tool{
		Name:        hostListToolName,
		Description: "List registered computers connected to this CodeBridge Hub, including host_id, name, OS, online status, and capabilities. Call this before targeting a specific machine via the optional host argument.",
		InputSchema: map[string]any{
			"type":       "object",
			"properties": map[string]any{},
		},
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: new(false),
			IdempotentHint:  true,
			OpenWorldHint:   new(false),
		},
	}
}

func injectHostParameter(t *mcp.Tool) *mcp.Tool {
	if t == nil {
		return nil
	}
	cp := *t
	schema := cloneSchemaMap(t.InputSchema)
	if schema == nil {
		schema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok || props == nil {
		props = map[string]any{}
	} else {
		props = maps.Clone(props)
	}
	if _, exists := props["host"]; !exists {
		props["host"] = map[string]any{
			"type":        "string",
			"description": "Optional target computer host_id or unique name from host_list. Required when multiple computers are online.",
		}
	}
	schema["properties"] = props
	cp.InputSchema = schema
	return &cp
}

func cloneSchemaMap(raw any) map[string]any {
	if raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

func stripHostArg(args map[string]any) map[string]any {
	if len(args) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if k == "host" {
			continue
		}
		out[k] = v
	}
	return out
}

func formatOnlineHosts(hosts []HostInfo) string {
	if len(hosts) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(hosts))
	for _, h := range hosts {
		parts = append(parts, fmt.Sprintf("%s (%s/%s)", h.HostID, h.Name, h.OS))
	}
	return strings.Join(parts, ", ")
}

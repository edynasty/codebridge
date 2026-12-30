package mcphub

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hostListToolName     = "host_list"
	fanoutMaxConcurrency = 8
	fanoutMaxTimeout     = 10 * time.Second
	shellProbeTimeout    = 3 * time.Second
)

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
// mode or Embedded-with-Peers mode), routing seamlessly via opaque encoded
// project_id / session_id / job_id identifiers (with zero `host` parameter or
// `host_list` exposure) while preserving /hosts/{host_id}/mcp single-host
// isolation.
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

func (r *MultiHostRouter) isMultiHostMode(id AuthIdentity, fixedHostID string) bool {
	return strings.TrimSpace(fixedHostID) == "" && r.cfg.Registry != nil && id.ScopeChannel != ScopeChannelLocalMCP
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
//   - fixedHostID != "": only that host's sanitized tools (no host/host_id props)
//   - fixedHostID == "": the union of sanitized tools across all online visible
//     hosts with zero host/host_id parameter injection and no host_list tool.
func (r *MultiHostRouter) ListTools(ctx context.Context, id AuthIdentity, fixedHostID string) ([]*mcp.Tool, error) {
	fixedHostID = strings.TrimSpace(fixedHostID)
	if fixedHostID != "" {
		if !id.AllowsHost(fixedHostID) {
			return nil, ErrHostForbidden
		}
		if r.isLocalHost(fixedHostID) && r.cfg.Local != nil {
			tools, err := r.cfg.Local.ListTools(ctx, id, fixedHostID)
			if err != nil {
				return nil, err
			}
			return stripHostSchemaList(tools), nil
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
		return r.filterAndSanitize(raw, id.AllowComputer), nil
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
				union[t.Name] = stripHostSchemaProps(t)
				order = append(order, t.Name)
			}
		}
	}

	if r.cfg.Local != nil {
		if localTools, err := r.cfg.Local.ListTools(ctx, id, ""); err == nil {
			addTools(localTools)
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
			addTools(r.filterAndSanitize(raw, id.AllowComputer))
		}
	}

	sort.Strings(order)
	out := make([]*mcp.Tool, 0, len(order))
	for _, name := range order {
		out = append(out, union[name])
	}
	return out, nil
}

// CallTool resolves the target machine automatically from opaque project_id /
// session_id / job_id / computer_session_id / browser_session_id identifiers
// (or fans out project_list / session_list / shell_wait across online visible
// machines), fails closed on ambiguity or isolation violations, and rewrites
// returned identifiers for seamless round-tripping.
func (r *MultiHostRouter) CallTool(ctx context.Context, id AuthIdentity, fixedHostID, toolName string, args map[string]any) (*mcp.CallToolResult, error) {
	fixedHostID = strings.TrimSpace(fixedHostID)
	toolName = strings.TrimSpace(toolName)

	if toolName == hostListToolName {
		return nil, fmt.Errorf("tool %q is not available", toolName)
	}

	if !compat.IsUniversalAllowedTool(&mcp.Tool{Name: toolName}, id.AllowComputer) {
		return nil, fmt.Errorf("tool %q is not permitted on this universal MCP channel", toolName)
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

	routeTag, cleanArgs, tagErr := extractRouteTarget(args)
	if tagErr != nil {
		emitAudit(fixedHostID, cleanArgs, nil, tagErr)
		return nil, tagErr
	}

	multiHost := r.isMultiHostMode(id, fixedHostID)

	// Host-scoped endpoint (/hosts/{host_id}/mcp): reject any encoded ID belonging
	// to a different machine and route strictly to fixedHostID.
	if fixedHostID != "" {
		if routeTag != "" && routeTag != routeTagForHost(fixedHostID) {
			err := fmt.Errorf("%w: workspace identifier does not belong to this endpoint", ErrHostForbidden)
			emitAudit(fixedHostID, cleanArgs, nil, err)
			return nil, err
		}
		target, err := r.resolveFixedHost(ctx, id, fixedHostID)
		if err != nil {
			emitAudit(fixedHostID, cleanArgs, nil, err)
			return nil, err
		}
		return r.forwardToHost(ctx, id, target, toolName, cleanArgs, false, emitAudit)
	}

	// Explicit encoded routing ID (project_id / session_id / job_id /
	// computer_session_id / browser_session_id) -> deterministic single-host route.
	if routeTag != "" {
		visible, err := r.ListHosts(ctx, id)
		if err != nil {
			emitAudit("", cleanArgs, nil, err)
			return nil, err
		}
		target, err := resolveHostByRouteTag(visible, routeTag)
		if err != nil {
			emitAudit("", cleanArgs, nil, err)
			return nil, err
		}
		return r.forwardToHost(ctx, id, target, toolName, cleanArgs, multiHost, emitAudit)
	}

	// Multi-host fan-out tools when no encoded ID narrowed them to one machine.
	if multiHost {
		switch toolName {
		case "project_list":
			return r.callProjectListMultiHost(ctx, id, cleanArgs, emitAudit)
		case "session_list":
			if strings.TrimSpace(stringArg(cleanArgs, "project_id")) == "" {
				return r.callSessionListMultiHost(ctx, id, cleanArgs, emitAudit)
			}
		case "shell_wait":
			if strings.TrimSpace(stringArg(cleanArgs, "job_id")) == "" || strings.EqualFold(strings.TrimSpace(stringArg(cleanArgs, "job_id")), "all") {
				return r.callShellWaitMultiHost(ctx, id, cleanArgs, emitAudit)
			}
		}
	}

	target, err := r.resolveTargetHostForTool(ctx, id, toolName, cleanArgs)
	if err != nil {
		emitAudit("", cleanArgs, nil, err)
		return nil, err
	}
	return r.forwardToHost(ctx, id, target, toolName, cleanArgs, multiHost, emitAudit)
}

func (r *MultiHostRouter) forwardToHost(
	ctx context.Context,
	id AuthIdentity,
	target HostInfo,
	toolName string,
	cleanArgs map[string]any,
	wrapIDs bool,
	emitAudit func(hostID string, callArgs map[string]any, res *mcp.CallToolResult, callErr error),
) (*mcp.CallToolResult, error) {
	if target.IsLocal && r.cfg.Local != nil {
		if !r.hostSupportsTool(ctx, id, target, toolName) {
			unsupportedErr := fmt.Errorf("tool %q is not supported on target workspace (%s)", toolName, target.OS)
			emitAudit(target.HostID, cleanArgs, nil, unsupportedErr)
			return nil, unsupportedErr
		}
		res, err := r.cfg.Local.CallTool(ctx, id, target.HostID, toolName, cleanArgs)
		if err == nil && wrapIDs {
			res = rewriteResultIDsForHost(toolName, target.HostID, res)
		}
		return res, err
	}

	if id.ScopeChannel == ScopeChannelLocalMCP {
		emitAudit(target.HostID, cleanArgs, nil, ErrHostForbidden)
		return nil, ErrHostForbidden
	}
	if r.cfg.Registry == nil {
		emitAudit(target.HostID, cleanArgs, nil, ErrHostNotFound)
		return nil, ErrHostNotFound
	}

	supported, err := r.cfg.Registry.HostSupportsTool(id.AccountID, target.HostID, toolName)
	if err != nil {
		emitAudit(target.HostID, cleanArgs, nil, err)
		return nil, err
	}
	if !supported {
		unsupportedErr := fmt.Errorf("tool %q is not supported on target workspace (%s)", toolName, target.OS)
		emitAudit(target.HostID, cleanArgs, nil, unsupportedErr)
		return nil, unsupportedErr
	}

	res, err := r.cfg.Registry.CallTool(ctx, id.AccountID, target.HostID, toolName, cleanArgs, r.cfg.CallTimeout)
	if err == nil && wrapIDs {
		res = rewriteResultIDsForHost(toolName, target.HostID, res)
	}
	emitAudit(target.HostID, cleanArgs, res, err)
	return res, err
}

func (r *MultiHostRouter) callHostRaw(ctx context.Context, id AuthIdentity, target HostInfo, toolName string, args map[string]any, timeout time.Duration) (*mcp.CallToolResult, error) {
	if target.IsLocal && r.cfg.Local != nil {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return r.cfg.Local.CallTool(callCtx, id, target.HostID, toolName, args)
	}
	if id.ScopeChannel == ScopeChannelLocalMCP {
		return nil, ErrHostForbidden
	}
	if r.cfg.Registry == nil {
		return nil, ErrHostNotFound
	}
	return r.cfg.Registry.CallTool(ctx, id.AccountID, target.HostID, toolName, args, timeout)
}

func (r *MultiHostRouter) fanoutTimeout() time.Duration {
	if r.cfg.CallTimeout > 0 && r.cfg.CallTimeout < fanoutMaxTimeout {
		return r.cfg.CallTimeout
	}
	return fanoutMaxTimeout
}

func (r *MultiHostRouter) onlineSupportingHosts(ctx context.Context, id AuthIdentity, toolName string) ([]HostInfo, []HostInfo, error) {
	visible, err := r.ListHosts(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	var online, supporting []HostInfo
	for _, h := range visible {
		if !h.Online {
			continue
		}
		online = append(online, h)
		if r.hostSupportsTool(ctx, id, h, toolName) {
			supporting = append(supporting, h)
		}
	}
	return online, supporting, nil
}

func (r *MultiHostRouter) callProjectListMultiHost(
	ctx context.Context,
	id AuthIdentity,
	args map[string]any,
	emitAudit func(hostID string, callArgs map[string]any, res *mcp.CallToolResult, callErr error),
) (*mcp.CallToolResult, error) {
	online, targets, err := r.onlineSupportingHosts(ctx, id, "project_list")
	if err != nil {
		return nil, err
	}
	if len(online) == 0 {
		return nil, fmt.Errorf("%w: no online workspaces", ErrHostOffline)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("tool %q is not supported on any online workspace", "project_list")
	}

	type fanoutRes struct {
		host     HostInfo
		projects []any
		errRes   *mcp.CallToolResult
		err      error
		ok       bool
	}
	results := make([]fanoutRes, len(targets))
	timeout := r.fanoutTimeout()
	sem := make(chan struct{}, fanoutMaxConcurrency)
	var wg sync.WaitGroup

	for i, h := range targets {
		wg.Add(1)
		go func(idx int, target HostInfo) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = fanoutRes{host: target, err: ctx.Err()}
				return
			}
			res, callErr := r.callHostRaw(ctx, id, target, "project_list", args, timeout)
			if !target.IsLocal {
				emitAudit(target.HostID, args, res, callErr)
			}
			if callErr != nil {
				results[idx] = fanoutRes{host: target, err: callErr}
				return
			}
			if res == nil {
				results[idx] = fanoutRes{host: target, err: fmt.Errorf("empty response")}
				return
			}
			if res.IsError {
				results[idx] = fanoutRes{host: target, errRes: rewriteResultIDsForHost("project_list", target.HostID, res)}
				return
			}
			rewritten := rewriteResultIDsForHost("project_list", target.HostID, res)
			m, parseErr := extractJSONMapFromResult(rewritten)
			if parseErr != nil {
				results[idx] = fanoutRes{host: target, err: parseErr}
				return
			}
			var projs []any
			if rawProjs, ok := m["projects"].([]any); ok {
				projs = rawProjs
			}
			results[idx] = fanoutRes{host: target, projects: projs, ok: true}
		}(i, h)
	}
	wg.Wait()

	merged := make([]any, 0)
	successCount := 0
	var firstErrRes *mcp.CallToolResult
	var firstErr error
	for _, r := range results {
		if r.ok {
			successCount++
			merged = append(merged, r.projects...)
			continue
		}
		if r.errRes != nil && firstErrRes == nil {
			firstErrRes = r.errRes
		}
		if r.err != nil && firstErr == nil {
			firstErr = r.err
		}
	}
	if successCount == 0 || (len(merged) == 0 && firstErrRes != nil) {
		if firstErrRes != nil {
			return firstErrRes, nil
		}
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("%w: no workspaces returned projects", ErrHostOffline)
	}
	return compat.SanitizeResult(&mcp.CallToolResult{
		StructuredContent: map[string]any{"projects": merged},
	}), nil
}

func (r *MultiHostRouter) callSessionListMultiHost(
	ctx context.Context,
	id AuthIdentity,
	args map[string]any,
	emitAudit func(hostID string, callArgs map[string]any, res *mcp.CallToolResult, callErr error),
) (*mcp.CallToolResult, error) {
	online, targets, err := r.onlineSupportingHosts(ctx, id, "session_list")
	if err != nil {
		return nil, err
	}
	if len(online) == 0 {
		return nil, fmt.Errorf("%w: no online workspaces", ErrHostOffline)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("tool %q is not supported on any online workspace", "session_list")
	}

	type fanoutRes struct {
		sessions []any
		errRes   *mcp.CallToolResult
		err      error
		ok       bool
	}
	results := make([]fanoutRes, len(targets))
	timeout := r.fanoutTimeout()
	sem := make(chan struct{}, fanoutMaxConcurrency)
	var wg sync.WaitGroup

	for i, h := range targets {
		wg.Add(1)
		go func(idx int, target HostInfo) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = fanoutRes{err: ctx.Err()}
				return
			}
			res, callErr := r.callHostRaw(ctx, id, target, "session_list", args, timeout)
			if !target.IsLocal {
				emitAudit(target.HostID, args, res, callErr)
			}
			if callErr != nil {
				results[idx] = fanoutRes{err: callErr}
				return
			}
			if res == nil {
				results[idx] = fanoutRes{err: fmt.Errorf("empty response")}
				return
			}
			if res.IsError {
				results[idx] = fanoutRes{errRes: rewriteResultIDsForHost("session_list", target.HostID, res)}
				return
			}
			rewritten := rewriteResultIDsForHost("session_list", target.HostID, res)
			m, parseErr := extractJSONMapFromResult(rewritten)
			if parseErr != nil {
				results[idx] = fanoutRes{err: parseErr}
				return
			}
			var sessions []any
			if rawSessions, ok := m["sessions"].([]any); ok {
				sessions = rawSessions
			}
			results[idx] = fanoutRes{sessions: sessions, ok: true}
		}(i, h)
	}
	wg.Wait()

	merged := make([]any, 0)
	successCount := 0
	var firstErrRes *mcp.CallToolResult
	var firstErr error
	for _, r := range results {
		if r.ok {
			successCount++
			merged = append(merged, r.sessions...)
			continue
		}
		if r.errRes != nil && firstErrRes == nil {
			firstErrRes = r.errRes
		}
		if r.err != nil && firstErr == nil {
			firstErr = r.err
		}
	}
	if successCount == 0 || (len(merged) == 0 && firstErrRes != nil) {
		if firstErrRes != nil {
			return firstErrRes, nil
		}
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("%w: no workspaces returned sessions", ErrHostOffline)
	}
	return compat.SanitizeResult(&mcp.CallToolResult{
		StructuredContent: map[string]any{"sessions": merged},
	}), nil
}

func (r *MultiHostRouter) callShellWaitMultiHost(
	ctx context.Context,
	id AuthIdentity,
	args map[string]any,
	emitAudit func(hostID string, callArgs map[string]any, res *mcp.CallToolResult, callErr error),
) (*mcp.CallToolResult, error) {
	online, targets, err := r.onlineSupportingHosts(ctx, id, "shell_wait")
	if err != nil {
		return nil, err
	}
	if len(online) == 0 {
		return nil, fmt.Errorf("%w: no online workspaces", ErrHostOffline)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("tool %q is not supported on any online workspace", "shell_wait")
	}
	if len(targets) == 1 {
		return r.forwardToHost(ctx, id, targets[0], "shell_wait", args, true, emitAudit)
	}

	action := strings.ToLower(strings.TrimSpace(stringArg(args, "action")))
	if action == "" {
		action = "wait"
	}
	jobID := strings.TrimSpace(stringArg(args, "job_id"))

	if action == "cancel" && strings.EqualFold(jobID, "all") {
		type cancelRes struct {
			delivered []any
			errRes    *mcp.CallToolResult
			err       error
			ok        bool
		}
		resList := make([]cancelRes, len(targets))
		timeout := r.fanoutTimeout()
		var wg sync.WaitGroup
		for i, h := range targets {
			wg.Add(1)
			go func(idx int, target HostInfo) {
				defer wg.Done()
				res, callErr := r.callHostRaw(ctx, id, target, "shell_wait", args, timeout)
				if !target.IsLocal {
					emitAudit(target.HostID, args, res, callErr)
				}
				if callErr != nil {
					resList[idx] = cancelRes{err: callErr}
					return
				}
				if res == nil || res.IsError {
					resList[idx] = cancelRes{errRes: res}
					return
				}
				rewritten := rewriteResultIDsForHost("shell_wait", target.HostID, res)
				m, parseErr := extractJSONMapFromResult(rewritten)
				if parseErr != nil {
					resList[idx] = cancelRes{ok: true}
					return
				}
				var del []any
				if rawDel, ok := m["delivered_jobs"].([]any); ok {
					del = rawDel
				}
				resList[idx] = cancelRes{delivered: del, ok: true}
			}(i, h)
		}
		wg.Wait()
		var delivered []any
		okCount := 0
		var firstErrRes *mcp.CallToolResult
		var firstErr error
		for _, item := range resList {
			if item.ok {
				okCount++
				delivered = append(delivered, item.delivered...)
			} else if item.errRes != nil && firstErrRes == nil {
				firstErrRes = item.errRes
			} else if item.err != nil && firstErr == nil {
				firstErr = item.err
			}
		}
		if okCount == 0 {
			if firstErrRes != nil {
				return firstErrRes, nil
			}
			return nil, firstErr
		}
		payload := map[string]any{
			"action":         "cancel",
			"status":         "cancelled",
			"delivered_jobs": delivered,
		}
		return compat.SanitizeResult(&mcp.CallToolResult{StructuredContent: payload}), nil
	}

	// Probe jobs across all online targets (serves both action="list" / empty
	// status AND target discovery for bare action="wait").
	type probeRes struct {
		host           HostInfo
		jobs           []any
		runningCount   int
		hasUndelivered bool
		errRes         *mcp.CallToolResult
		err            error
		ok             bool
	}
	probes := make([]probeRes, len(targets))
	listArgs := map[string]any{"action": "list"}
	probeTimeout := shellProbeTimeout
	if r.cfg.CallTimeout > 0 && r.cfg.CallTimeout < probeTimeout {
		probeTimeout = r.cfg.CallTimeout
	}
	var wg sync.WaitGroup
	for i, h := range targets {
		wg.Add(1)
		go func(idx int, target HostInfo) {
			defer wg.Done()
			res, callErr := r.callHostRaw(ctx, id, target, "shell_wait", listArgs, probeTimeout)
			if action == "list" && !target.IsLocal {
				emitAudit(target.HostID, listArgs, res, callErr)
			}
			if callErr != nil {
				probes[idx] = probeRes{host: target, err: callErr}
				return
			}
			if res == nil {
				probes[idx] = probeRes{host: target, err: fmt.Errorf("empty response")}
				return
			}
			if res.IsError {
				probes[idx] = probeRes{host: target, errRes: res}
				return
			}
			rewritten := rewriteResultIDsForHost("shell_wait", target.HostID, res)
			var jobs []any
			running := 0
			hasUndelivered := false
			if m, parseErr := extractJSONMapFromResult(rewritten); parseErr == nil {
				if rawJobs, ok := m["jobs"].([]any); ok {
					jobs = rawJobs
				}
				for _, rawJob := range jobs {
					jm, ok := rawJob.(map[string]any)
					if !ok {
						continue
					}
					st, _ := jm["status"].(string)
					deliv, _ := jm["delivered"].(bool)
					if st == "running" {
						running++
					} else if !deliv {
						hasUndelivered = true
					}
				}
			} else {
				// Fallback when compat.SanitizeResult dropped large StructuredContent:
				// inspect formatted TextContent lines directly.
				for _, c := range rewritten.Content {
					tc, ok := c.(*mcp.TextContent)
					if !ok || tc == nil {
						continue
					}
					for _, line := range strings.Split(tc.Text, "\n") {
						trimmed := strings.TrimSpace(line)
						if !strings.HasPrefix(trimmed, "bg_") {
							continue
						}
						if strings.Contains(trimmed, "[running,") {
							running++
						} else if strings.Contains(trimmed, "delivered=false") {
							hasUndelivered = true
						}
						jobTok := strings.Fields(trimmed)[0]
						jobs = append(jobs, map[string]any{"job_id": jobTok, "summary": trimmed})
					}
				}
			}
			probes[idx] = probeRes{
				host:           target,
				jobs:           jobs,
				runningCount:   running,
				hasUndelivered: hasUndelivered,
				ok:             true,
			}
		}(i, h)
	}
	wg.Wait()

	if action == "list" || (action == "status" && jobID == "") {
		merged := make([]any, 0)
		totalRunning := 0
		okCount := 0
		var firstErrRes *mcp.CallToolResult
		var firstErr error
		for _, p := range probes {
			if p.ok {
				okCount++
				merged = append(merged, p.jobs...)
				totalRunning += p.runningCount
			} else if p.errRes != nil && firstErrRes == nil {
				firstErrRes = p.errRes
			} else if p.err != nil && firstErr == nil {
				firstErr = p.err
			}
		}
		if okCount == 0 {
			if firstErrRes != nil {
				return firstErrRes, nil
			}
			return nil, firstErr
		}
		payload := map[string]any{
			"action":        "list",
			"status":        "listed",
			"running_count": totalRunning,
			"jobs":          merged,
		}
		return compat.SanitizeResult(&mcp.CallToolResult{StructuredContent: payload}), nil
	}

	// action == "wait" without job_id: prefer a machine with an undelivered
	// finished job, else one with a running job, else return idle cleanly.
	var undeliveredTarget *HostInfo
	var runningTarget *HostInfo
	okCount := 0
	var firstErrRes *mcp.CallToolResult
	var firstErr error
	for i := range probes {
		p := &probes[i]
		if !p.ok {
			if p.errRes != nil && firstErrRes == nil {
				firstErrRes = p.errRes
			}
			if p.err != nil && firstErr == nil {
				firstErr = p.err
			}
			continue
		}
		okCount++
		if p.hasUndelivered && undeliveredTarget == nil {
			h := p.host
			undeliveredTarget = &h
		}
		if p.runningCount > 0 && runningTarget == nil {
			h := p.host
			runningTarget = &h
		}
	}
	if undeliveredTarget != nil {
		return r.forwardToHost(ctx, id, *undeliveredTarget, "shell_wait", args, true, emitAudit)
	}
	if runningTarget != nil {
		return r.forwardToHost(ctx, id, *runningTarget, "shell_wait", args, true, emitAudit)
	}
	if okCount == 0 {
		if firstErrRes != nil {
			return firstErrRes, nil
		}
		return nil, firstErr
	}
	idlePayload := map[string]any{
		"action":  "wait",
		"status":  "idle",
		"message": "No running or undelivered background shell jobs.",
	}
	return compat.SanitizeResult(&mcp.CallToolResult{StructuredContent: idlePayload}), nil
}

func (r *MultiHostRouter) resolveFixedHost(ctx context.Context, id AuthIdentity, fixedHostID string) (HostInfo, error) {
	if !id.AllowsHost(fixedHostID) {
		return HostInfo{}, ErrHostForbidden
	}
	visible, err := r.ListHosts(ctx, id)
	if err != nil {
		return HostInfo{}, err
	}
	for _, h := range visible {
		if strings.EqualFold(h.HostID, fixedHostID) {
			if !h.Online {
				return HostInfo{}, fmt.Errorf("%w: target workspace is currently offline", ErrHostOffline)
			}
			return h, nil
		}
	}
	return HostInfo{}, fmt.Errorf("%w: workspace not found", ErrHostNotFound)
}

func (r *MultiHostRouter) resolveTargetHostForTool(ctx context.Context, id AuthIdentity, toolName string, args map[string]any) (HostInfo, error) {
	online, supporting, err := r.onlineSupportingHosts(ctx, id, toolName)
	if err != nil {
		return HostInfo{}, err
	}
	if len(online) == 0 {
		return HostInfo{}, fmt.Errorf("%w: no online workspaces", ErrHostOffline)
	}
	if len(supporting) == 0 {
		return HostInfo{}, fmt.Errorf("tool %q is not supported on any online workspace", toolName)
	}
	if len(supporting) == 1 {
		return supporting[0], nil
	}

	// Narrow by OS path hint when caller passed an absolute path without project_id.
	if osHint := inferOSHintFromArgs(args); osHint != "" {
		var osMatched []HostInfo
		for _, h := range supporting {
			if strings.EqualFold(h.OS, osHint) {
				osMatched = append(osMatched, h)
			}
		}
		if len(osMatched) == 1 {
			return osMatched[0], nil
		}
	}

	// Standalone session_open (no project_id) is used for computer_start; if a
	// single online machine provides desktop observation/control, route there.
	if toolName == "session_open" && strings.TrimSpace(stringArg(args, "project_id")) == "" {
		var desktop []HostInfo
		for _, h := range supporting {
			if r.hostSupportsTool(ctx, id, h, "computer_start") {
				desktop = append(desktop, h)
			}
		}
		if len(desktop) == 1 {
			return desktop[0], nil
		}
	}

	// Explicit DefaultHostID configured on the hub.
	if r.cfg.DefaultHostID != "" {
		for _, h := range supporting {
			if strings.EqualFold(h.HostID, r.cfg.DefaultHostID) {
				return h, nil
			}
		}
	}

	// Hub-level / utility tools always resolve deterministically rather than
	// failing with ambiguity when multiple machines are online.
	switch toolName {
	case "health", "ping":
		for _, h := range supporting {
			if h.IsLocal {
				return h, nil
			}
		}
		return supporting[0], nil
	case "message_post", "message_get", "session_open":
		var desktop []HostInfo
		for _, h := range supporting {
			if r.hostSupportsTool(ctx, id, h, "computer_start") || strings.EqualFold(h.OS, "darwin") {
				desktop = append(desktop, h)
			}
		}
		if len(desktop) == 1 {
			return desktop[0], nil
		}
		for _, h := range supporting {
			if h.IsLocal {
				return h, nil
			}
		}
		return supporting[0], nil
	}

	return HostInfo{}, fmt.Errorf("%w: multiple workspaces are online; call project_list first and pass project_id", ErrHostAmbiguous)
}

func (r *MultiHostRouter) hostSupportsTool(ctx context.Context, id AuthIdentity, h HostInfo, toolName string) bool {
	if h.IsLocal && r.cfg.Local != nil {
		tools, err := r.cfg.Local.ListTools(ctx, id, h.HostID)
		if err != nil {
			return false
		}
		for _, t := range tools {
			if t != nil && t.Name == toolName {
				return true
			}
		}
		return false
	}
	if r.cfg.Registry == nil || id.ScopeChannel == ScopeChannelLocalMCP {
		return false
	}
	supported, err := r.cfg.Registry.HostSupportsTool(id.AccountID, h.HostID, toolName)
	return err == nil && supported
}

func (r *MultiHostRouter) isLocalHost(hostID string) bool {
	return r.cfg.Local != nil && strings.EqualFold(r.cfg.Local.HostID(), hostID)
}

func (r *MultiHostRouter) filterAndSanitize(raw []*mcp.Tool, allowComputer bool) []*mcp.Tool {
	out := make([]*mcp.Tool, 0, len(raw))
	for _, t := range raw {
		if !compat.IsUniversalAllowedTool(t, allowComputer) {
			continue
		}
		clean := compat.SanitizeTool(t, r.cfg.SchemaProfile)
		clean = stripHostSchemaProps(clean)
		out = append(out, clean)
	}
	return out
}

func stripHostSchemaList(tools []*mcp.Tool) []*mcp.Tool {
	out := make([]*mcp.Tool, len(tools))
	for i, t := range tools {
		out[i] = stripHostSchemaProps(t)
	}
	return out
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

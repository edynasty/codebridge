package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	remoteProjectCallTimeout = 15 * time.Second
	remoteProjectListTimeout = 5 * time.Second
	remoteProjectListMaxConc = 6
)

func (d *Daemon) resolveProjectTargetHost(rawHostID string) (string, string) {
	trimmed := strings.TrimSpace(rawHostID)
	if trimmed == "*" {
		return "*", "all"
	}
	if trimmed == "" || strings.EqualFold(trimmed, d.localHostID()) {
		return d.localHostID(), "local"
	}
	return trimmed, "remote"
}

func stampLocalProject(p projectOutput, localHostID string) projectOutput {
	if p.HostID == "" {
		p.HostID = localHostID
	}
	return p
}

func stampLocalProjects(list []projectOutput, localHostID string) []projectOutput {
	out := make([]projectOutput, len(list))
	for i, p := range list {
		out[i] = stampLocalProject(p, localHostID)
	}
	return out
}

func stampLocalSession(s projectSessionOutput, localHostID string) projectSessionOutput {
	if s.HostID == "" {
		s.HostID = localHostID
	}
	return s
}

func stampLocalSessions(list []projectSessionOutput, localHostID string) []projectSessionOutput {
	out := make([]projectSessionOutput, len(list))
	for i, s := range list {
		out[i] = stampLocalSession(s, localHostID)
	}
	return out
}

func (d *Daemon) embeddedPeerRegistry() (*mcphub.HostRegistry, bool) {
	if d.embeddedHub == nil {
		return nil, false
	}
	d.embeddedHub.mu.Lock()
	defer d.embeddedHub.mu.Unlock()
	if !d.embeddedHub.effective.AcceptPeers || d.embeddedHub.peerReg == nil {
		return nil, false
	}
	return d.embeddedHub.peerReg, true
}

func (d *Daemon) callRemoteProjectTool(ctx context.Context, hostID, toolName string, args map[string]any, timeout time.Duration) (projectManagementOutput, *hostipc.Error) {
	peerReg, ok := d.embeddedPeerRegistry()
	if !ok {
		return projectManagementOutput{}, hostipc.NewError(hostipc.CodeUnsupported, "embedded_hub_peers_disabled", "Embedded Hub peer mode is not enabled")
	}
	if args == nil {
		args = map[string]any{}
	}
	res, err := peerReg.CallTool(ctx, "", hostID, toolName, args, timeout)
	if err != nil {
		switch {
		case errors.Is(err, mcphub.ErrHostOffline):
			return projectManagementOutput{}, hostipc.NewError(hostipc.CodeInvalidParams, "host_offline", fmt.Sprintf("Host %s is currently offline", hostID))
		case errors.Is(err, mcphub.ErrHostNotFound):
			return projectManagementOutput{}, hostipc.NewError(hostipc.CodeInvalidParams, "host_not_found", fmt.Sprintf("Host %s is not paired with this Hub", hostID))
		case errors.Is(err, mcphub.ErrHostForbidden):
			return projectManagementOutput{}, hostipc.NewError(hostipc.CodeRoleForbidden, "host_forbidden", fmt.Sprintf("Access to host %s is forbidden", hostID))
		default:
			return projectManagementOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_host_call_failed", err.Error())
		}
	}
	if res == nil {
		return projectManagementOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", "remote host returned an empty response")
	}

	var out projectManagementOutput
	decoded := false
	if res.StructuredContent != nil {
		if raw, merr := json.Marshal(res.StructuredContent); merr == nil {
			if uerr := json.Unmarshal(raw, &out); uerr == nil {
				decoded = true
			}
		}
	}
	var fallbackText string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok && strings.TrimSpace(tc.Text) != "" {
			fallbackText = strings.TrimSpace(tc.Text)
			break
		}
	}
	if !decoded && fallbackText != "" {
		if uerr := json.Unmarshal([]byte(fallbackText), &out); uerr == nil {
			decoded = true
		}
	}

	if out.Error != nil {
		return projectManagementOutput{}, remoteProjectErrorToHostIPC(out.Error.Category, out.Error.Reason, hostID)
	}
	if res.IsError {
		if cat, reason, ok := strings.Cut(fallbackText, ":"); ok {
			return projectManagementOutput{}, remoteProjectErrorToHostIPC(strings.TrimSpace(cat), strings.TrimSpace(reason), hostID)
		}
		if fallbackText == "" {
			fallbackText = fmt.Sprintf("remote tool %s failed on %s", toolName, hostID)
		}
		return projectManagementOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", fallbackText)
	}

	stampRemoteProjectOutput(&out, hostID)
	return out, nil
}

func remoteProjectErrorToHostIPC(category, reason, hostID string) *hostipc.Error {
	cat := strings.TrimSpace(category)
	msg := strings.TrimSpace(reason)
	if msg == "" {
		msg = fmt.Sprintf("remote host %s returned %s", hostID, cat)
	}
	switch cat {
	case "native_files_grant_required", "native_files_scope_denied",
		"project_has_active_work", "session_has_active_work",
		"project_or_session_not_found", "invalid_request",
		"project_registry_unavailable", "desktop_or_native_files_grant_required":
		return hostipc.NewError(hostipc.CodeInvalidParams, cat, msg)
	default:
		if cat == "" {
			cat = "remote_project_error"
		}
		return hostipc.NewError(hostipc.CodeInternal, cat, msg)
	}
}

func stampRemoteProjectOutput(out *projectManagementOutput, hostID string) {
	if out.Project != nil {
		out.Project.HostID = hostID
	}
	for i := range out.Projects {
		out.Projects[i].HostID = hostID
	}
	if out.Session != nil {
		out.Session.HostID = hostID
	}
	for i := range out.Sessions {
		out.Sessions[i].HostID = hostID
	}
}

func (d *Daemon) listAllHostProjects(ctx context.Context, store runtimeSetupStore, includeArchived bool) ([]projectOutput, error) {
	localProjects, err := store.ListRuntimeProjects(includeArchived)
	if err != nil {
		return nil, err
	}
	merged := stampLocalProjects(localProjects, d.localHostID())

	peerReg, ok := d.embeddedPeerRegistry()
	if !ok {
		return merged, nil
	}
	hosts := peerReg.ListHosts("")
	var peerIDs []string
	for _, h := range hosts {
		if h.Online && !h.IsLocal && strings.TrimSpace(h.HostID) != "" && !strings.EqualFold(h.HostID, d.localHostID()) {
			peerIDs = append(peerIDs, h.HostID)
		}
	}
	sort.Strings(peerIDs)
	if len(peerIDs) == 0 {
		return merged, nil
	}

	results := make([][]projectOutput, len(peerIDs))
	sem := make(chan struct{}, remoteProjectListMaxConc)
	var wg sync.WaitGroup
	for i, peerID := range peerIDs {
		wg.Add(1)
		go func(idx int, hid string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			pctx, cancel := context.WithTimeout(ctx, remoteProjectListTimeout)
			defer cancel()
			out, herr := d.callRemoteProjectTool(pctx, hid, "project_list", map[string]any{
				"include_archived": includeArchived,
			}, remoteProjectListTimeout)
			if herr != nil {
				log.Printf("daemon: remote project_list skipped for host %s: %v", hid, herr)
				return
			}
			results[idx] = out.Projects
		}(i, peerID)
	}
	wg.Wait()

	for _, slice := range results {
		merged = append(merged, slice...)
	}
	return merged, nil
}

func (d *Daemon) remoteListProjects(ctx context.Context, hostID string, includeArchived bool) ([]projectOutput, *hostipc.Error) {
	out, herr := d.callRemoteProjectTool(ctx, hostID, "project_list", map[string]any{
		"include_archived": includeArchived,
	}, remoteProjectCallTimeout)
	if herr != nil {
		return nil, herr
	}
	if out.Projects == nil {
		return []projectOutput{}, nil
	}
	return out.Projects, nil
}

func (d *Daemon) remoteRegisterProject(ctx context.Context, hostID string, args projectRegisterInput) (map[string]any, *hostipc.Error) {
	if len(args.Roots) == 0 {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_request", "at least one project root path is required")
	}
	if len(args.Roots) > 1 {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_request", "remote project registration supports one root folder at a time")
	}
	root := strings.TrimSpace(args.Roots[0].Path)
	if root == "" {
		return nil, hostipc.NewError(hostipc.CodeInvalidParams, "invalid_request", "project root path is required")
	}
	toolArgs := map[string]any{
		"root":     root,
		"writable": args.Roots[0].Writable,
	}
	if name := strings.TrimSpace(args.Name); name != "" {
		toolArgs["name"] = name
	}
	out, herr := d.callRemoteProjectTool(ctx, hostID, "project_add", toolArgs, remoteProjectCallTimeout)
	if herr != nil {
		return nil, herr
	}
	if out.Project == nil {
		return nil, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", "remote host did not return the registered project")
	}
	return map[string]any{
		"project_id": out.Project.ProjectID,
		"name":       out.Project.Name,
		"roots":      len(out.Project.Roots),
		"host_id":    hostID,
	}, nil
}

func (d *Daemon) remoteGetProject(ctx context.Context, hostID, projectID string) (projectOutput, *hostipc.Error) {
	out, herr := d.callRemoteProjectTool(ctx, hostID, "project_get", map[string]any{
		"project_id": strings.TrimSpace(projectID),
	}, remoteProjectCallTimeout)
	if herr != nil {
		return projectOutput{}, herr
	}
	if out.Project == nil {
		return projectOutput{}, hostipc.NewError(hostipc.CodeInvalidParams, "project_or_session_not_found", "remote project was not returned")
	}
	return *out.Project, nil
}

func (d *Daemon) remoteRenameProject(ctx context.Context, hostID, projectID, name string) (projectOutput, *hostipc.Error) {
	out, herr := d.callRemoteProjectTool(ctx, hostID, "project_rename", map[string]any{
		"project_id": strings.TrimSpace(projectID),
		"name":       strings.TrimSpace(name),
	}, remoteProjectCallTimeout)
	if herr != nil {
		return projectOutput{}, herr
	}
	if out.Project == nil {
		return projectOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", "remote host did not return the updated project")
	}
	return *out.Project, nil
}

func (d *Daemon) remoteArchiveProject(ctx context.Context, hostID, projectID string) (projectOutput, *hostipc.Error) {
	out, herr := d.callRemoteProjectTool(ctx, hostID, "project_remove", map[string]any{
		"project_id": strings.TrimSpace(projectID),
	}, remoteProjectCallTimeout)
	if herr != nil {
		return projectOutput{}, herr
	}
	if out.Project == nil {
		return projectOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", "remote host did not return the archived project")
	}
	return *out.Project, nil
}

func (d *Daemon) remoteListSessions(ctx context.Context, hostID, projectID string, includeArchived bool) ([]projectSessionOutput, *hostipc.Error) {
	args := map[string]any{
		"include_archived": includeArchived,
	}
	if pid := strings.TrimSpace(projectID); pid != "" {
		args["project_id"] = pid
	}
	out, herr := d.callRemoteProjectTool(ctx, hostID, "session_list", args, remoteProjectCallTimeout)
	if herr != nil {
		return nil, herr
	}
	if out.Sessions == nil {
		return []projectSessionOutput{}, nil
	}
	return out.Sessions, nil
}

func (d *Daemon) remoteOpenSession(ctx context.Context, hostID, projectID, title string) (map[string]any, *hostipc.Error) {
	args := map[string]any{}
	if pid := strings.TrimSpace(projectID); pid != "" {
		args["project_id"] = pid
	}
	if t := strings.TrimSpace(title); t != "" {
		args["title"] = t
	}
	out, herr := d.callRemoteProjectTool(ctx, hostID, "session_open", args, remoteProjectCallTimeout)
	if herr != nil {
		return nil, herr
	}
	if out.Session == nil {
		return nil, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", "remote host did not return the opened session")
	}
	return map[string]any{
		"session_id":   out.Session.SessionID,
		"project_id":   out.Session.ProjectID,
		"caller_class": out.Session.CallerClass,
		"host_id":      hostID,
	}, nil
}

func (d *Daemon) remoteArchiveSession(ctx context.Context, hostID, sessionID string) (projectSessionOutput, *hostipc.Error) {
	out, herr := d.callRemoteProjectTool(ctx, hostID, "session_archive", map[string]any{
		"session_id": strings.TrimSpace(sessionID),
	}, remoteProjectCallTimeout)
	if herr != nil {
		return projectSessionOutput{}, herr
	}
	if out.Session == nil {
		return projectSessionOutput{}, hostipc.NewError(hostipc.CodeInternal, "remote_project_error", "remote host did not return the archived session")
	}
	return *out.Session, nil
}

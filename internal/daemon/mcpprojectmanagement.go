package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type projectListInput struct {
	HostID          string `json:"host_id,omitempty"`
	IncludeArchived bool   `json:"include_archived,omitempty"`
	IncludePaths    *bool  `json:"include_paths,omitempty"`
}
type mcpProjectListInput struct {
	IncludeArchived bool  `json:"include_archived,omitempty"`
	IncludePaths    *bool `json:"include_paths,omitempty" jsonschema:"Include absolute filesystem root paths (default true). Pass false to omit root paths."`
}
type projectGetInput struct {
	HostID    string `json:"host_id,omitempty"`
	ProjectID string `json:"project_id"`
}
type mcpProjectGetInput struct {
	ProjectID string `json:"project_id"`
}
type projectAddInput struct {
	Name     string `json:"name,omitempty"`
	Root     string `json:"root"`
	Writable *bool  `json:"writable,omitempty"`
}
type sessionListInput struct {
	HostID          string `json:"host_id,omitempty"`
	ProjectID       string `json:"project_id,omitempty"`
	IncludeArchived bool   `json:"include_archived,omitempty"`
}
type mcpSessionListInput struct {
	ProjectID       string `json:"project_id,omitempty"`
	IncludeArchived bool   `json:"include_archived,omitempty"`
}
type sessionOpenManagementInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"Optional active Project ID from project_list. Omit to open a standalone session (usable with computer_start) when Desktop Access or Native Files is granted."`
	Title     string `json:"title,omitempty" jsonschema:"Optional title for the session."`
}
type projectManageInput struct {
	HostID    string `json:"host_id,omitempty"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name,omitempty"`
}
type mcpProjectManageInput struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name,omitempty"`
}
type sessionManageInput struct {
	HostID    string `json:"host_id,omitempty"`
	SessionID string `json:"session_id"`
}
type mcpSessionManageInput struct {
	SessionID string `json:"session_id"`
}
type mcpFSBrowseInput struct {
	Path       string `json:"path,omitempty"`
	ShowHidden bool   `json:"show_hidden,omitempty"`
}
type projectRootOutput struct {
	Path      string `json:"path"`
	Writable  bool   `json:"writable"`
	Available bool   `json:"available"`
}
type projectOutput struct {
	HostID    string              `json:"host_id,omitempty"`
	ProjectID string              `json:"project_id"`
	Name      string              `json:"name"`
	Status    string              `json:"status"`
	Roots     []projectRootOutput `json:"roots,omitempty"`
	UpdatedAt time.Time           `json:"updated_at"`
}
type projectSessionOutput struct {
	HostID      string    `json:"host_id,omitempty"`
	SessionID   string    `json:"session_id"`
	ProjectID   string    `json:"project_id"`
	Title       string    `json:"title"`
	CallerClass string    `json:"caller_class"`
	Status      string    `json:"status"`
	UpdatedAt   time.Time `json:"updated_at"`
}
type projectManagementOutput struct {
	Projects []projectOutput        `json:"projects,omitempty"`
	Project  *projectOutput         `json:"project,omitempty"`
	Sessions []projectSessionOutput `json:"sessions,omitempty"`
	Session  *projectSessionOutput  `json:"session,omitempty"`
	Error    *nativeFileError       `json:"error,omitempty"`
}

func projectManagementFailure(category, reason string) (*mcp.CallToolResult, projectManagementOutput, error) {
	out := projectManagementOutput{Error: &nativeFileError{Category: category, Reason: reason}}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: category + ": " + reason}}}, out, nil
}

func projectProjection(project runtime.Project) projectOutput {
	out := projectOutput{ProjectID: project.ID, Name: project.Name, Status: string(project.Status), UpdatedAt: project.UpdatedAt}
	for _, root := range project.Roots {
		info, err := os.Stat(root.Path)
		out.Roots = append(out.Roots, projectRootOutput{Path: root.Path, Writable: root.Writable, Available: err == nil && info.IsDir()})
	}
	return out
}

func sessionProjection(session runtime.Session) projectSessionOutput {
	return projectSessionOutput{SessionID: session.ID, ProjectID: session.ProjectID, Title: session.Title,
		CallerClass: string(session.CallerClass), Status: string(session.Status), UpdatedAt: session.UpdatedAt}
}

func (d *Daemon) projectRegistry() (*runtimeStoreAdapter, error) {
	store, ok := d.cfg.Store.(*runtimeStoreAdapter)
	if !ok || store == nil || store.store == nil {
		return nil, errors.New("project_registry_unavailable")
	}
	return store, nil
}

// withProjectRegistryAuthority binds registry path disclosure and mutation to
// the same authenticated principal and durable Native Files scope as Pi tools.
// It holds the grant gate through fn, so revoke cannot race a registry action.
func (d *Daemon) withProjectRegistryAuthority(class CallerClass, roots []runtime.ProjectRoot, fn func(*runtimeStoreAdapter) error) error {
	return d.withProjectRegistryAuthorityCtx(context.Background(), class, roots, fn)
}

func (d *Daemon) withProjectRegistryAuthorityCtx(ctx context.Context, class CallerClass, roots []runtime.ProjectRoot, fn func(*runtimeStoreAdapter) error) error {
	if d.nativeFiles == nil || d.nativeFiles.trust == nil {
		return errors.New("native_files_grant_required")
	}
	d.nativeFiles.mu.Lock()
	defer d.nativeFiles.mu.Unlock()
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		return errors.New("trusted_principal_required")
	}
	grant, err := d.nativeFiles.effectiveLiveGrant(class, principalID)
	if err != nil {
		return errors.New("trust_store_unavailable")
	}
	if grant == nil {
		return errors.New("native_files_grant_required")
	}
	for _, root := range roots {
		if !nativeFileGrantPermits(grant, "read", root.Path) || !nativeFileGrantPermits(grant, "list", root.Path) ||
			(root.Writable && (!nativeFileGrantPermits(grant, "write", root.Path) || !nativeFileGrantPermits(grant, "edit", root.Path))) {
			return errors.New("native_files_scope_denied")
		}
	}
	store, err := d.projectRegistry()
	if err != nil {
		return err
	}
	return fn(store)
}

func managementReason(err error) (string, string) {
	if err == nil {
		return "", ""
	}
	text := err.Error()
	switch {
	case errors.Is(err, runtime.ErrNotFound):
		return "not_found", "project_or_session_not_found"
	case errors.Is(err, runtime.ErrRunConflict):
		return "conflict", "active_work_or_archived_context"
	case strings.Contains(text, "grant_required"), strings.Contains(text, "scope_denied"), strings.Contains(text, "trusted_principal"):
		return "permission_denied", text
	case strings.Contains(text, "invalid"), strings.Contains(text, "required"), strings.Contains(text, "absolute"):
		return "invalid_input", "invalid_project_or_session_request"
	default:
		return "unavailable", "project_registry_operation_failed"
	}
}

func (d *Daemon) listManagedProjects(class CallerClass, includeArchived bool) ([]projectOutput, error) {
	return d.listManagedProjectsCtx(context.Background(), class, includeArchived)
}

func (d *Daemon) listManagedProjectsCtx(ctx context.Context, class CallerClass, includeArchived bool) ([]projectOutput, error) {
	var out []projectOutput
	err := d.withProjectRegistryAuthorityCtx(ctx, class, nil, func(store *runtimeStoreAdapter) error {
		projects, err := store.store.ListProjects(includeArchived)
		if err != nil {
			return err
		}
		principalID, _, _ := d.resolvePrincipal(ctx, class)
		for _, project := range projects {
			permitted := true
			grant, grantErr := d.nativeFiles.effectiveLiveGrant(class, principalID)
			if grantErr != nil || grant == nil {
				return errors.New("trust_store_unavailable")
			}
			for _, root := range project.Roots {
				if !nativeFileGrantPermits(grant, "read", root.Path) || !nativeFileGrantPermits(grant, "list", root.Path) {
					permitted = false
					break
				}
			}
			if permitted {
				out = append(out, projectProjection(project))
			}
		}
		return nil
	})
	return out, err
}

func (d *Daemon) getManagedProject(class CallerClass, id string) (projectOutput, error) {
	return d.getManagedProjectCtx(context.Background(), class, id)
}

func (d *Daemon) getManagedProjectCtx(ctx context.Context, class CallerClass, id string) (projectOutput, error) {
	var out projectOutput
	store, err := d.projectRegistry()
	if err != nil {
		return out, err
	}
	project, err := store.store.GetProject(id)
	if err != nil {
		return out, err
	}
	err = d.withProjectRegistryAuthorityCtx(ctx, class, project.Roots, func(*runtimeStoreAdapter) error {
		out = projectProjection(*project)
		return nil
	})
	return out, err
}

func (d *Daemon) addManagedProject(ctx context.Context, class CallerClass, in projectAddInput) (projectOutput, error) {
	root := strings.TrimSpace(in.Root)
	if !filepath.IsAbs(root) || len(root) > 4096 {
		return projectOutput{}, errors.New("absolute project root required")
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return projectOutput{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = filepath.Base(real)
	}
	writable := true
	if in.Writable != nil {
		writable = *in.Writable
	}
	rootSpec := runtime.ProjectRoot{Path: real, Writable: writable}
	var out projectOutput
	err = d.withProjectRegistryAuthorityCtx(ctx, class, []runtime.ProjectRoot{rootSpec}, func(store *runtimeStoreAdapter) error {
		result, err := store.RegisterRuntimeProject(ctx, projectRegisterInput{Name: name, Roots: []projectRootInput{{Path: real, Writable: writable}}})
		if err != nil {
			return err
		}
		id, _ := result["project_id"].(string)
		project, err := store.store.GetProject(id)
		if err != nil {
			return err
		}
		out = projectProjection(*project)
		return nil
	})
	return out, err
}

func (d *Daemon) renameManagedProject(ctx context.Context, class CallerClass, in projectManageInput) (projectOutput, error) {
	project, err := d.getManagedProjectCtx(ctx, class, in.ProjectID)
	if err != nil {
		return projectOutput{}, err
	}
	var out projectOutput
	err = d.withProjectRegistryAuthorityCtx(ctx, class, projectRootsFromOutput(project), func(store *runtimeStoreAdapter) error {
		out, err = store.RenameRuntimeProject(ctx, in.ProjectID, strings.TrimSpace(in.Name))
		return err
	})
	return out, err
}

func (d *Daemon) removeManagedProject(ctx context.Context, class CallerClass, in projectManageInput) (projectOutput, error) {
	project, err := d.getManagedProjectCtx(ctx, class, in.ProjectID)
	if err != nil {
		return projectOutput{}, err
	}
	var out projectOutput
	err = d.withProjectRegistryAuthorityCtx(ctx, class, projectRootsFromOutput(project), func(store *runtimeStoreAdapter) error {
		out, err = store.ArchiveRuntimeProject(ctx, in.ProjectID)
		return err
	})
	return out, err
}

func projectRootsFromOutput(project projectOutput) []runtime.ProjectRoot {
	roots := make([]runtime.ProjectRoot, 0, len(project.Roots))
	for _, root := range project.Roots {
		roots = append(roots, runtime.ProjectRoot{Path: root.Path, Writable: root.Writable})
	}
	return roots
}

func (d *Daemon) archiveManagedSession(ctx context.Context, class CallerClass, in sessionManageInput) (projectSessionOutput, error) {
	store, err := d.projectRegistry()
	if err != nil {
		return projectSessionOutput{}, err
	}
	session, err := store.store.GetSession(in.SessionID)
	if err != nil {
		return projectSessionOutput{}, err
	}
	principalID, _, principalErr := d.resolvePrincipal(ctx, class)
	if principalErr != nil || session.CallerClass != runtime.CallerClass(class) || session.PrincipalID == "" || session.PrincipalID != principalID {
		return projectSessionOutput{}, runtime.ErrNotFound
	}
	if session.ProjectID != "" {
		if _, err = d.getManagedProjectCtx(ctx, class, session.ProjectID); err != nil {
			return projectSessionOutput{}, err
		}
	} else if !d.hasLiveNativeComputerGrantCtx(ctx, class) {
		if err = d.withProjectRegistryAuthorityCtx(ctx, class, nil, func(*runtimeStoreAdapter) error { return nil }); err != nil {
			return projectSessionOutput{}, errors.New("desktop_or_native_files_grant_required")
		}
	}
	archived, err := store.store.ArchiveSession(ctx, in.SessionID, runtime.CallerClass(class))
	return sessionProjection(archived), err
}

func (d *Daemon) listManagedSessions(class CallerClass, in sessionListInput) ([]projectSessionOutput, error) {
	return d.listManagedSessionsCtx(context.Background(), class, in)
}

func (d *Daemon) listManagedSessionsCtx(ctx context.Context, class CallerClass, in sessionListInput) ([]projectSessionOutput, error) {
	store, err := d.projectRegistry()
	if err != nil {
		return nil, err
	}
	hasFiles := false
	if in.ProjectID != "" {
		if _, err := d.getManagedProjectCtx(ctx, class, in.ProjectID); err != nil {
			return nil, err
		}
		hasFiles = true
	} else {
		filesErr := d.withProjectRegistryAuthorityCtx(ctx, class, nil, func(*runtimeStoreAdapter) error { return nil })
		hasFiles = filesErr == nil
		hasComputer := d.hasLiveNativeComputerGrantCtx(ctx, class)
		if !hasFiles && !hasComputer {
			return nil, filesErr
		}
	}
	sessions, err := store.store.ListSessions(in.ProjectID, runtime.CallerClass(class), in.IncludeArchived)
	if err != nil {
		return nil, err
	}
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		return nil, err
	}
	out := make([]projectSessionOutput, 0, len(sessions))
	for _, session := range sessions {
		if session.PrincipalID == principalID && (hasFiles || session.ProjectID == "") {
			out = append(out, sessionProjection(session))
		}
	}
	return out, nil
}

func (d *Daemon) openManagedSession(ctx context.Context, class CallerClass, in sessionOpenManagementInput) (projectSessionOutput, error) {
	projectID := strings.TrimSpace(in.ProjectID)
	store, err := d.projectRegistry()
	if err != nil {
		return projectSessionOutput{}, err
	}
	if projectID == "" {
		if !d.hasLiveNativeComputerGrantCtx(ctx, class) {
			if err := d.withProjectRegistryAuthorityCtx(ctx, class, nil, func(*runtimeStoreAdapter) error { return nil }); err != nil {
				return projectSessionOutput{}, errors.New("desktop_or_native_files_grant_required")
			}
		}
		principalID, _, err := d.resolvePrincipal(ctx, class)
		if err != nil {
			return projectSessionOutput{}, errors.New("trusted_principal_required")
		}
		session, err := store.OpenStandaloneSession(ctx, string(class), principalID, strings.TrimSpace(in.Title))
		if err != nil {
			return projectSessionOutput{}, err
		}
		return sessionProjection(*session), nil
	}
	if _, err := d.getManagedProjectCtx(ctx, class, projectID); err != nil {
		return projectSessionOutput{}, err
	}
	principalID, _, err := d.resolvePrincipal(ctx, class)
	if err != nil {
		return projectSessionOutput{}, err
	}
	result, err := store.OpenRuntimeSession(ctx, sessionOpenInput{ProjectID: projectID, Title: in.Title, CallerClass: string(class), PrincipalID: principalID})
	if err != nil {
		return projectSessionOutput{}, err
	}
	id, _ := result["session_id"].(string)
	session, err := store.store.GetSession(id)
	if err != nil {
		return projectSessionOutput{}, err
	}
	return sessionProjection(*session), nil
}

// registerProjectManagementTools is the compact public Project/Session surface.
// Project selection is explicit in each project_id/session_id rather than a
// global mutable selection; agent_start continues an existing listed Session.
func (d *Daemon) registerProjectManagementTools(server *mcp.Server, class CallerClass) {
	if _, err := d.projectRegistry(); err != nil {
		return
	}
	mcp.AddTool(server, &mcp.Tool{Name: "project_list", Description: "List registered Projects visible within this authenticated principal's Native Files scope. Pass the returned project_id to file, shell, and session tools (batch_search, quick_outline, read_batch, apply_edits, run_checks, read, write, edit, ls, find, grep, bash, session_list, session_open).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpProjectListInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		projects, err := d.listManagedProjectsCtx(ctx, class, in.IncludeArchived)
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		if in.IncludePaths != nil && !*in.IncludePaths {
			for i := range projects {
				projects[i].Roots = nil
			}
		}
		return nil, projectManagementOutput{Projects: projects}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "project_get", Description: "Read one registered Project root and availability state. Internal IDs are for tool correlation, not user display.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpProjectGetInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		project, err := d.getManagedProjectCtx(ctx, class, in.ProjectID)
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Project: &project}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "project_add", Description: "Register one existing native folder as a Project. Requires matching durable Native Files scope and grants no Agent, Computer, Browser, shell, or additional file authority.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in projectAddInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		project, err := d.addManagedProject(ctx, class, in)
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Project: &project}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "project_rename", Description: "Rename a registered Project without changing its roots or authority.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpProjectManageInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		project, err := d.renameManagedProject(ctx, class, projectManageInput{ProjectID: in.ProjectID, Name: in.Name})
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Project: &project}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "project_remove", Description: "Remove an idle Project registration without deleting files. Child Sessions are archived; active work is refused.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpProjectManageInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		project, err := d.removeManagedProject(ctx, class, projectManageInput{ProjectID: in.ProjectID, Name: in.Name})
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Project: &project}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "session_list", Description: "List this caller's Sessions, optionally within one Project. Select an open session_id for computer_start, browser_start, or agent_start; if none exist, call session_open (or omit session_id on computer_start). Other caller classes and principals are never returned.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSessionListInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		sessions, err := d.listManagedSessionsCtx(ctx, class, sessionListInput{ProjectID: in.ProjectID, IncludeArchived: in.IncludeArchived})
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Sessions: sessions}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "session_open", Description: "Create an owned durable Session. Pass an active project_id from project_list for a project-bound session, or omit project_id to create a standalone session usable with computer_start under Desktop Access. This creates context only and grants no execution authority.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in sessionOpenManagementInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		session, err := d.openManagedSession(ctx, class, in)
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Session: &session}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "session_archive", Description: "Archive an idle owned Session without deleting its history. Active work and foreign ownership are refused.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpSessionManageInput) (*mcp.CallToolResult, projectManagementOutput, error) {
		session, err := d.archiveManagedSession(ctx, class, sessionManageInput{SessionID: in.SessionID})
		if err != nil {
			category, reason := managementReason(err)
			return projectManagementFailure(category, reason)
		}
		return nil, projectManagementOutput{Session: &session}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "fs_browse", Description: "List subdirectories inside this principal's authorized Native Files scope for interactive folder selection.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in mcpFSBrowseInput) (*mcp.CallToolResult, fsBrowseOutput, error) {
		out, err := d.mcpBrowseDirectories(ctx, class, fsBrowseInput{Path: in.Path, ShowHidden: in.ShowHidden})
		if err != nil {
			category, reason := managementReason(err)
			if errors.Is(err, os.ErrNotExist) || err.Error() == "path_not_found" {
				category, reason = "not_found", "path_not_found"
			}
			fail := fsBrowseOutput{Error: &nativeFileError{Category: category, Reason: reason}, Entries: []fsBrowseEntry{}}
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: category + ": " + reason}}}, fail, nil
		}
		return nil, out, nil
	})
}

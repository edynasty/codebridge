package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func decodeProjectManagement(t *testing.T, result *mcp.CallToolResult) projectManagementOutput {
	t.Helper()
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var out projectManagementOutput
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode project result %s: %v", data, err)
	}
	return out
}

func TestProjectManagementMCPUsesNativeAuthorityAndCallerOwnership(t *testing.T) {
	root := t.TempDir()
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.ControlPlaneTunnelID = "project-owner"
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitForPath(t, d.Config().MCPSocket)
	remote := connectTestMCP(t, context.Background(), d.Config().MCPSocket, d.Token())
	local := connectTestMCP(t, context.Background(), d.Config().MCPSocket, "")

	denied := callNativeTool(t, context.Background(), remote, "project_list", map[string]any{})
	if !denied.IsError || !strings.Contains(nativeToolText(t, denied), "native_files_grant_required") {
		t.Fatalf("ungranted list: %s", nativeToolText(t, denied))
	}
	if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{CallerClass: CallerRemoteAI, Roots: []string{root}, Actions: []string{"read", "list", "write", "edit"}}); err != nil {
		t.Fatal(err)
	}
	added := callNativeTool(t, context.Background(), remote, "project_add", map[string]any{"root": root, "name": "Managed Project"})
	if added.IsError {
		t.Fatal(nativeToolText(t, added))
	}
	project := decodeProjectManagement(t, added).Project
	if project == nil || project.Name != "Managed Project" || len(project.Roots) != 1 || project.Roots[0].Path == "" || !project.Roots[0].Writable {
		t.Fatalf("project: %+v", project)
	}
	listed := callNativeTool(t, context.Background(), remote, "project_list", map[string]any{})
	if listed.IsError || len(decodeProjectManagement(t, listed).Projects) != 1 || len(decodeProjectManagement(t, listed).Projects[0].Roots) != 1 {
		t.Fatalf("project list: %s", nativeToolText(t, listed))
	}
	listedNoPaths := callNativeTool(t, context.Background(), remote, "project_list", map[string]any{"include_paths": false})
	if listedNoPaths.IsError {
		t.Fatalf("project list include_paths=false: %s", nativeToolText(t, listedNoPaths))
	}
	noPathsOut := decodeProjectManagement(t, listedNoPaths)
	if len(noPathsOut.Projects) != 1 || noPathsOut.Projects[0].ProjectID != project.ProjectID || noPathsOut.Projects[0].Name != "Managed Project" || len(noPathsOut.Projects[0].Roots) != 0 {
		t.Fatalf("project list include_paths=false unexpected: %+v", noPathsOut.Projects)
	}
	if rawNoPaths, err := json.Marshal(listedNoPaths.StructuredContent); err != nil || strings.Contains(string(rawNoPaths), project.Roots[0].Path) {
		t.Fatalf("project list include_paths=false leaked host path: %s (err=%v)", string(rawNoPaths), err)
	}
	opened := callNativeTool(t, context.Background(), remote, "session_open", map[string]any{"project_id": project.ProjectID, "title": "ChatGPT work"})
	if opened.IsError {
		t.Fatal(nativeToolText(t, opened))
	}
	session := decodeProjectManagement(t, opened).Session
	if session == nil || session.CallerClass != "remote_ai" || session.ProjectID != project.ProjectID {
		t.Fatalf("session: %+v", session)
	}
	sessions := callNativeTool(t, context.Background(), remote, "session_list", map[string]any{"project_id": project.ProjectID})
	if sessions.IsError || len(decodeProjectManagement(t, sessions).Sessions) != 1 {
		t.Fatalf("session list: %s", nativeToolText(t, sessions))
	}
	localSessions := callNativeTool(t, context.Background(), local, "session_list", map[string]any{"project_id": project.ProjectID})
	if !localSessions.IsError {
		t.Fatalf("local caller reused remote file authority: %s", nativeToolText(t, localSessions))
	}
	if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{CallerClass: CallerLocalMCP, Roots: []string{root}, Actions: []string{"read", "list", "write", "edit"}}); err != nil {
		t.Fatal(err)
	}
	foreignArchive := callNativeTool(t, context.Background(), local, "session_archive", map[string]any{"session_id": session.SessionID})
	if !foreignArchive.IsError || !strings.Contains(nativeToolText(t, foreignArchive), "project_or_session_not_found") {
		t.Fatalf("foreign caller archived session: %s", nativeToolText(t, foreignArchive))
	}
	renamed := callNativeTool(t, context.Background(), remote, "project_rename", map[string]any{"project_id": project.ProjectID, "name": "Renamed Project"})
	if renamed.IsError || decodeProjectManagement(t, renamed).Project.Name != "Renamed Project" {
		t.Fatalf("project rename: %s", nativeToolText(t, renamed))
	}
	archivedSession := callNativeTool(t, context.Background(), remote, "session_archive", map[string]any{"session_id": session.SessionID})
	if archivedSession.IsError || decodeProjectManagement(t, archivedSession).Session.Status != "archived" {
		t.Fatalf("session archive: %s", nativeToolText(t, archivedSession))
	}
	removed := callNativeTool(t, context.Background(), remote, "project_remove", map[string]any{"project_id": project.ProjectID})
	if removed.IsError || decodeProjectManagement(t, removed).Project.Status != "archived" {
		t.Fatalf("project remove: %s", nativeToolText(t, removed))
	}
	archived := callNativeTool(t, context.Background(), remote, "project_list", map[string]any{"include_archived": true})
	if archived.IsError || len(decodeProjectManagement(t, archived).Projects) != 1 || decodeProjectManagement(t, archived).Projects[0].Status != "archived" {
		t.Fatalf("archived project list: %s", nativeToolText(t, archived))
	}

	_ = remote.Close()
	_ = local.Close()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop")
	}
}

func TestProjectManagementToolCatalogHidesRedundantProjectIO(t *testing.T) {
	store, err := OpenRuntimeStore(filepath.Join(t.TempDir(), "runtime.db"))
	if err != nil {
		t.Fatal(err)
	}
	d := testDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Secrets = newMemorySecretStore()
		cfg.Tunnel.ControlPlaneTunnelID = "catalog-owner"
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	waitForPath(t, d.Config().MCPSocket)
	names := listMCPTools(t, context.Background(), d.Config().MCPSocket, d.Token())
	for _, name := range []string{"project_list", "project_get", "project_add", "project_rename", "project_remove", "session_list", "session_open", "session_archive", "read", "search", "edit", "bash", "shell_wait"} {
		if !names[name] {
			t.Errorf("missing %s", name)
		}
	}
	for _, name := range []string{"project_read", "project_write", "apply_patch", "rollback_patch", "project_checkpoint", "write", "grep", "find", "ls", "read_batch", "quick_outline", "batch_search", "apply_edits", "run_checks"} {
		if names[name] {
			t.Errorf("redundant public tool %s", name)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

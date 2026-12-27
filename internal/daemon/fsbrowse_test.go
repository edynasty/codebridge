package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFSBrowseLocalMCPAndRemoteForwarding(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_fsbrowse"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })

	base := t.TempDir()
	allowed := filepath.Join(base, "allowed")
	alpha := filepath.Join(allowed, "alpha")
	hidden := filepath.Join(allowed, ".git")
	outside := filepath.Join(base, "outside")
	fileOnly := filepath.Join(allowed, "README.md")
	for _, dir := range []string{alpha, hidden, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(fileOnly, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if realAllowed, err := filepath.EvalSymlinks(allowed); err == nil {
		allowed = realAllowed
	}

	// Local owner browse filters hidden dirs and files unless show_hidden=true.
	localOut, err := d.localBrowseDirectories(context.Background(), fsBrowseInput{Path: allowed})
	if err != nil {
		t.Fatalf("localBrowseDirectories: %v", err)
	}
	if len(localOut.Entries) != 1 || localOut.Entries[0].Name != "alpha" {
		t.Fatalf("expected only [alpha], got %+v", localOut.Entries)
	}
	localHidden, err := d.localBrowseDirectories(context.Background(), fsBrowseInput{Path: allowed, ShowHidden: true})
	if err != nil {
		t.Fatalf("localBrowseDirectories show_hidden: %v", err)
	}
	if len(localHidden.Entries) != 2 {
		t.Fatalf("expected [.git alpha], got %+v", localHidden.Entries)
	}

	// Remote MCP browse requires live grant and stays strictly inside grant root.
	if _, err := d.mcpBrowseDirectories(context.Background(), CallerLocalMCP, fsBrowseInput{Path: allowed}); err == nil || err.Error() != "native_files_grant_required" {
		t.Fatalf("expected native_files_grant_required before grant, got %v", err)
	}
	if _, err := d.createNativeFileTrust(nativeFileTrustGrantInput{
		CallerClass: CallerLocalMCP,
		Roots:       []string{allowed},
		Actions:     []string{"read", "list"},
	}); err != nil {
		t.Fatal(err)
	}
	mcpOK, err := d.mcpBrowseDirectories(context.Background(), CallerLocalMCP, fsBrowseInput{})
	if err != nil {
		t.Fatalf("mcpBrowseDirectories default root: %v", err)
	}
	if mcpOK.Path != allowed || mcpOK.Parent != "" || len(mcpOK.Entries) != 1 || mcpOK.Entries[0].Name != "alpha" {
		t.Fatalf("unexpected mcpBrowseDirectories result: %+v", mcpOK)
	}
	if _, err := d.mcpBrowseDirectories(context.Background(), CallerLocalMCP, fsBrowseInput{Path: outside}); err == nil || err.Error() != "native_files_scope_denied" {
		t.Fatalf("expected native_files_scope_denied outside grant, got %v", err)
	}

	// Remote Hub forwarding via executeRuntimeCommand("fs_browse").
	hubDir := t.TempDir()
	as, err := authstore.Open(filepath.Join(hubDir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := mcphub.NewHostRegistry(mcphub.RegistryConfig{
		HubName:   "Browse Hub",
		HubIDPath: filepath.Join(hubDir, "hub-id"),
		AuthStore: as,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/hub/v1/connect"
	code, _, err := as.CreateEnrollment(5*time.Minute, authstore.DefaultAccount)
	if err != nil {
		t.Fatal(err)
	}
	conn := startMockProjectPeer(t, wsURL, mcphub.RegisterRequest{
		HostID:         "arm-free-1",
		Name:           "ARM",
		OS:             "linux",
		Arch:           "arm64",
		EnrollmentCode: code,
	}, func(tool string, args map[string]any) *mcp.CallToolResult {
		if tool == "fs_browse" {
			return &mcp.CallToolResult{StructuredContent: fsBrowseOutput{
				Path:    "/data/projects",
				Roots:   []fsBrowseRoot{{Label: "projects", Path: "/data/projects", Kind: "grant"}},
				Entries: []fsBrowseEntry{{Name: "codebridge", Path: "/data/projects/codebridge"}},
			}}
		}
		return &mcp.CallToolResult{IsError: true}
	})
	defer conn.Close()
	d.embeddedHub = &embeddedHubRuntime{
		effective: EmbeddedHubConfig{AcceptPeers: true},
		hostID:    "mac-local",
		peerReg:   reg,
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(reg.ListHosts("")) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	det, reason := runCmd(t, d, "fs_browse", map[string]any{"host_id": "arm-free-1", "path": "/data/projects"})
	if reason != "" {
		t.Fatalf("remote fs_browse failed: %s", reason)
	}
	out := det.(fsBrowseOutput)
	if out.HostID != "arm-free-1" || len(out.Entries) != 1 || out.Entries[0].Name != "codebridge" {
		t.Fatalf("unexpected remote fs_browse output: %+v", out)
	}
	if _, r := runCmd(t, d, "fs_browse", map[string]any{"host_id": "*"}); r != "host_id_required" {
		t.Fatalf("expected host_id_required for wildcard fs_browse, got %q", r)
	}
}

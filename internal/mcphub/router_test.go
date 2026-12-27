package mcphub

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMultiHostRouterRoutingIsolationAndFailClosedAmbiguity(t *testing.T) {
	dir := t.TempDir()
	as, err := authstore.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := NewHostRegistry(RegistryConfig{
		HubName:   "Multi-PC Hub",
		HubIDPath: filepath.Join(dir, "hub-id"),
		AuthStore: as,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
	ts := httptest.NewServer(mux)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/hub/v1/connect"

	// Enroll macOS PC + Windows PC under account "default", and a 3rd PC under "other-tenant".
	codeMac, _, _ := as.CreateEnrollment(10*time.Minute, "default")
	codeWin, _, _ := as.CreateEnrollment(10*time.Minute, "default")
	codeOther, _, _ := as.CreateEnrollment(10*time.Minute, "other-tenant")

	macTools := []*mcp.Tool{
		{Name: "read", Description: "Read file", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}},
		{Name: "computer_observe", Description: "Observe screen", InputSchema: map[string]any{"type": "object"}},
	}
	winTools := []*mcp.Tool{
		{Name: "read", Description: "Read file", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}},
	}

	var gotMacArgs map[string]any
	cMac, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "macbook", Name: "Work MacBook", OS: "darwin", Arch: "arm64", DaemonVersion: "2.0", EnrollmentCode: codeMac,
	}, macTools, func(_ context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		gotMacArgs = args
		return &mcp.CallToolResult{StructuredContent: map[string]any{"host": "macbook", "tool": tool}}, nil
	})
	defer cMac.Close()

	cWin, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "win-pc", Name: "Home Windows", OS: "windows", Arch: "amd64", DaemonVersion: "2.0", EnrollmentCode: codeWin,
	}, winTools, func(_ context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{StructuredContent: map[string]any{"host": "win-pc", "tool": tool}}, nil
	})
	defer cWin.Close()

	cOther, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "secret-pc", Name: "Other Tenant", OS: "darwin", Arch: "arm64", DaemonVersion: "2.0", EnrollmentCode: codeOther,
	}, winTools, func(_ context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{StructuredContent: map[string]any{"host": "secret-pc"}}, nil
	})
	defer cOther.Close()

	waitUntil(t, 2*time.Second, func() bool {
		return len(reg.ListHosts("default")) == 2 && len(reg.ListHosts("other-tenant")) == 1
	})

	router := NewMultiHostRouter(RouterConfig{
		Registry:      reg,
		SchemaProfile: compat.ProfileUniversal,
	})
	id := AuthIdentity{
		Kind:          "bearer",
		AccountID:     "default",
		ScopeChannel:  ScopeChannelRemoteAI,
		AllowComputer: true,
	}

	// 1. ListTools includes host_list + union of tools with optional "host" property injected.
	tools, err := router.ListTools(context.Background(), id, "")
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	var readTool *mcp.Tool
	var hostListTool *mcp.Tool
	for _, tool := range tools {
		names = append(names, tool.Name)
		switch tool.Name {
		case "read":
			readTool = tool
		case "host_list":
			hostListTool = tool
		}
	}
	if !slices.Contains(names, "host_list") || !slices.Contains(names, "read") || !slices.Contains(names, "computer_observe") {
		t.Fatalf("unexpected union tools: %v", names)
	}
	if hostListTool == nil || hostListTool.Annotations == nil ||
		!hostListTool.Annotations.ReadOnlyHint ||
		!hostListTool.Annotations.IdempotentHint ||
		hostListTool.Annotations.DestructiveHint == nil || *hostListTool.Annotations.DestructiveHint ||
		hostListTool.Annotations.OpenWorldHint == nil || *hostListTool.Annotations.OpenWorldHint {
		t.Fatalf("host_list annotations = %+v, want explicit closed-world read-only annotations", hostListTool)
	}
	schemaBytes, _ := json.Marshal(readTool.InputSchema)
	if !strings.Contains(string(schemaBytes), `"host"`) {
		t.Fatalf("forwarded tool schema missing injected host property: %s", string(schemaBytes))
	}

	// 2. host_list returns only account "default" hosts (never "other-tenant").
	hlRes, err := router.CallTool(context.Background(), id, "", "host_list", nil)
	if err != nil || hlRes.IsError {
		t.Fatalf("host_list failed: err=%v res=%+v", err, hlRes)
	}
	hlRaw, _ := json.Marshal(hlRes.StructuredContent)
	if !strings.Contains(string(hlRaw), "macbook") || !strings.Contains(string(hlRaw), "win-pc") || strings.Contains(string(hlRaw), "secret-pc") {
		t.Fatalf("host_list tenant isolation failed: %s", string(hlRaw))
	}

	// 3. With 2 hosts online and no default, omitting "host" FAILS CLOSED.
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"path": "a.txt"}); !errors.Is(err, ErrHostAmbiguous) {
		t.Fatalf("omitting host with 2 online PCs = %v, want ErrHostAmbiguous", err)
	}

	// 4. Passing host="macbook" routes to macbook and strips "host" before forwarding.
	resMac, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"host": "macbook", "path": "a.txt"})
	if err != nil || resMac.IsError {
		t.Fatalf("routed call to macbook failed: err=%v res=%+v", err, resMac)
	}
	if _, leaked := gotMacArgs["host"]; leaked {
		t.Fatalf("router failed to strip injected host arg before forwarding: %+v", gotMacArgs)
	}
	if gotMacArgs["path"] != "a.txt" {
		t.Fatalf("forwarded path = %v, want a.txt", gotMacArgs["path"])
	}

	// 5. Passing host="Home Windows" matches unique case-insensitive name.
	resWin, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"host": "home windows", "path": "b.txt"})
	if err != nil || resWin.IsError {
		t.Fatalf("routed call by host name failed: err=%v res=%+v", err, resWin)
	}
	rawWin, _ := json.Marshal(resWin.StructuredContent)
	if !strings.Contains(string(rawWin), `"win-pc"`) {
		t.Fatalf("expected win-pc result, got %s", string(rawWin))
	}

	// 6. Calling computer_observe on Windows PC (which doesn't advertise it) fails fast without forwarding.
	if resUnsupported, err := router.CallTool(context.Background(), id, "", "computer_observe", map[string]any{"host": "win-pc"}); err == nil && !resUnsupported.IsError {
		t.Fatalf("expected unsupported error for computer_observe on win-pc, got %+v", resUnsupported)
	}

	// 7. Cross-tenant host targeting fails closed.
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"host": "secret-pc"}); err == nil {
		t.Fatal("cross-tenant host routing must fail closed")
	}

	// 8. Fixed host endpoint (/hosts/win-pc/mcp) rejects conflicting host param and hides host_list.
	winOnlyTools, err := router.ListTools(context.Background(), id, "win-pc")
	if err != nil {
		t.Fatalf("fixed host ListTools: %v", err)
	}
	for _, tool := range winOnlyTools {
		if tool.Name == "host_list" || tool.Name == "computer_observe" {
			t.Fatalf("fixed host win-pc leaked unexpected tool %q", tool.Name)
		}
	}
	if _, err := router.CallTool(context.Background(), id, "win-pc", "read", map[string]any{"host": "macbook"}); err == nil {
		t.Fatal("fixed host endpoint must reject conflicting host arg")
	}

	// 9. When only 1 host remains online (disconnect win-pc), omitting "host" auto-routes to macbook!
	_ = cWin.Close()
	waitUntil(t, 2*time.Second, func() bool {
		online := 0
		for _, h := range reg.ListHosts("default") {
			if h.Online {
				online++
			}
		}
		return online == 1
	})
	autoRes, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"path": "auto.txt"})
	if err != nil || autoRes.IsError {
		t.Fatalf("single-online auto-route failed: err=%v res=%+v", err, autoRes)
	}
	rawAuto, _ := json.Marshal(autoRes.StructuredContent)
	if !strings.Contains(string(rawAuto), `"macbook"`) {
		t.Fatalf("expected auto-route to macbook, got %s", string(rawAuto))
	}

	// 10. local_mcp token must NEVER see or route to remote peer PCs!
	localID := AuthIdentity{Kind: "bearer", AccountID: "default", ScopeChannel: ScopeChannelLocalMCP}
	if hosts, _ := router.ListHosts(context.Background(), localID); len(hosts) != 0 {
		t.Fatalf("local_mcp identity must never see remote peer PCs, got %+v", hosts)
	}
	if _, err := router.CallTool(context.Background(), localID, "", "read", map[string]any{"host": "macbook"}); err == nil {
		t.Fatal("local_mcp identity must be forbidden from calling remote peer PCs")
	}
}

func TestMultiHostRouterAuditsRoutingFailure(t *testing.T) {
	dir := t.TempDir()
	as, err := authstore.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := NewHostRegistry(RegistryConfig{
		HubName:   "Audit Hub",
		HubIDPath: filepath.Join(dir, "hub-id"),
		AuthStore: as,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	var audited []RemoteCallAuditEvent
	router := NewMultiHostRouter(RouterConfig{
		Registry:      reg,
		SchemaProfile: compat.ProfileUniversal,
		OnRemoteCallComplete: func(_ context.Context, ev RemoteCallAuditEvent) {
			audited = append(audited, ev)
		},
	})
	id := AuthIdentity{
		Kind:         "bearer",
		AccountID:    "default",
		ScopeChannel: ScopeChannelRemoteAI,
	}
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"host": "missing-host", "path": "a.txt"}); err == nil {
		t.Fatal("expected unknown host error")
	}
	if len(audited) != 1 {
		t.Fatalf("audited events = %d, want 1", len(audited))
	}
	if audited[0].HostID != "missing-host" || audited[0].ToolName != "read" || audited[0].Err == nil {
		t.Fatalf("unexpected audit event: %+v", audited[0])
	}
	if _, leaked := audited[0].Arguments["host"]; leaked {
		t.Fatalf("audit event arguments leaked injected host arg: %+v", audited[0].Arguments)
	}
}

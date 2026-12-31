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
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMultiHostRouterProjectIDRoutingNoHostExposureAndIsolation(t *testing.T) {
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

	// Intentionally include a legacy host_id property on peer project_list schema
	// to verify MultiHostRouter strips host/host_id even from older peer daemons.
	sharedTools := []*mcp.Tool{
		{Name: "health", Description: "Health check", InputSchema: map[string]any{"type": "object"}},
		{Name: "project_list", Description: "List projects", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"host_id":          map[string]any{"type": "string"},
				"include_archived": map[string]any{"type": "boolean"},
			},
		}},
		{Name: "session_open", Description: "Open session", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"project_id": map[string]any{"type": "string"},
			},
		}},
		{Name: "session_list", Description: "List sessions", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"project_id": map[string]any{"type": "string"},
			},
		}},
		{Name: "read", Description: "Read file", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"project_id": map[string]any{"type": "string"},
				"path":       map[string]any{"type": "string"},
			},
		}},
		{Name: "bash", Description: "Run bash", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"project_id": map[string]any{"type": "string"},
				"command":    map[string]any{"type": "string"},
				"async":      map[string]any{"type": "boolean"},
			},
		}},
		{Name: "shell_wait", Description: "Wait shell job", InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action": map[string]any{"type": "string"},
				"job_id": map[string]any{"type": "string"},
			},
		}},
	}
	macTools := append(append([]*mcp.Tool(nil), sharedTools...), &mcp.Tool{
		Name: "computer_observe", Description: "Observe screen",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{"computer_session_id": map[string]any{"type": "string"}}},
	})
	winTools := append([]*mcp.Tool(nil), sharedTools...)

	var mu sync.Mutex
	var gotMacArgs map[string]any
	var gotWinArgs map[string]any
	macHasBgJob := false

	cMac, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "macbook", Name: "Work MacBook", OS: "darwin", Arch: "arm64", DaemonVersion: "2.0", EnrollmentCode: codeMac,
	}, macTools, func(_ context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		mu.Lock()
		gotMacArgs = args
		hasJob := macHasBgJob
		mu.Unlock()
		switch tool {
		case "project_list":
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"projects": []map[string]any{{
					"host_id":    "macbook",
					"project_id": "prj_mac_1",
					"name":       "MacRepo",
					"status":     "active",
					"roots":      []map[string]any{{"path": "/Users/dev/MacRepo", "writable": true, "available": true}},
				}},
			}}, nil
		case "session_open":
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"session": map[string]any{"session_id": "ses_mac_1", "project_id": args["project_id"], "status": "open"},
			}}, nil
		case "session_list":
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"sessions": []map[string]any{{"session_id": "ses_mac_1", "project_id": "prj_mac_1", "status": "open"}},
			}}, nil
		case "bash":
			mu.Lock()
			macHasBgJob = true
			mu.Unlock()
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"backgrounded": true, "status": "running", "job_id": "bg_1",
			}}, nil
		case "shell_wait":
			action, _ := args["action"].(string)
			if action == "list" {
				jobs := []map[string]any{}
				running := 0
				if hasJob {
					jobs = append(jobs, map[string]any{"job_id": "bg_1", "status": "running", "delivered": false})
					running = 1
				}
				return &mcp.CallToolResult{StructuredContent: map[string]any{
					"action": "list", "status": "listed", "running_count": running, "jobs": jobs,
				}}, nil
			}
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: "bg_1 [completed, exit=0, 0.10s] echo ok\nmac-done"}},
				StructuredContent: map[string]any{
					"action": "wait", "status": "delivered",
					"delivered_jobs": []map[string]any{{"job_id": "bg_1", "status": "completed", "exit_code": 0, "output": "mac-done"}},
				},
			}, nil
		default:
			return &mcp.CallToolResult{StructuredContent: map[string]any{"machine": "macbook", "tool": tool, "project_id": args["project_id"], "path": args["path"]}}, nil
		}
	})
	defer cMac.Close()

	cWin, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "win-pc", Name: "Home Windows", OS: "windows", Arch: "amd64", DaemonVersion: "2.0", EnrollmentCode: codeWin,
	}, winTools, func(_ context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		mu.Lock()
		gotWinArgs = args
		mu.Unlock()
		switch tool {
		case "project_list":
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"projects": []map[string]any{{
					"project_id": "prj_win_1",
					"name":       "WinRepo",
					"status":     "active",
					"roots":      []map[string]any{{"path": `C:\dev\WinRepo`, "writable": true, "available": true}},
				}},
			}}, nil
		case "session_list":
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"sessions": []map[string]any{{"session_id": "ses_win_1", "project_id": "prj_win_1", "status": "open"}},
			}}, nil
		case "shell_wait":
			return &mcp.CallToolResult{StructuredContent: map[string]any{
				"action": "list", "status": "listed", "running_count": 0, "jobs": []map[string]any{},
			}}, nil
		default:
			return &mcp.CallToolResult{StructuredContent: map[string]any{"machine": "win-pc", "tool": tool, "project_id": args["project_id"], "path": args["path"]}}, nil
		}
	})
	defer cWin.Close()

	cOther, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "secret-pc", Name: "Other Tenant", OS: "darwin", Arch: "arm64", DaemonVersion: "2.0", EnrollmentCode: codeOther,
	}, winTools, func(_ context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{StructuredContent: map[string]any{
			"projects": []map[string]any{{"project_id": "prj_secret_1", "name": "SecretRepo", "status": "active"}},
		}}, nil
	})
	defer cOther.Close()

	waitUntil(t, 2*time.Second, func() bool {
		def := reg.ListHosts("default")
		other := reg.ListHosts("other-tenant")
		if len(def) != 2 || len(other) != 1 {
			return false
		}
		for _, h := range append(def, other...) {
			if !h.Online || h.ToolCount == 0 {
				return false
			}
		}
		return true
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

	// 1. ListTools NEVER exposes host_list and NEVER includes "host" or "host_id" in any tool schema.
	tools, err := router.ListTools(context.Background(), id, "")
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
		if tool.Name == "host_list" {
			t.Fatal("ListTools must not expose host_list")
		}
		schemaBytes, _ := json.Marshal(tool.InputSchema)
		var schemaObj map[string]any
		_ = json.Unmarshal(schemaBytes, &schemaObj)
		if props, ok := schemaObj["properties"].(map[string]any); ok {
			if _, has := props["host"]; has {
				t.Fatalf("tool %q leaked host property in schema: %s", tool.Name, string(schemaBytes))
			}
			if _, has := props["host_id"]; has {
				t.Fatalf("tool %q leaked host_id property in schema: %s", tool.Name, string(schemaBytes))
			}
		}
	}
	if !slices.Contains(names, "project_list") || !slices.Contains(names, "read") || !slices.Contains(names, "computer_observe") {
		t.Fatalf("unexpected union tools: %v", names)
	}
	if _, err := router.CallTool(context.Background(), id, "", "host_list", nil); err == nil {
		t.Fatal("host_list call must fail closed")
	}

	// 2. Multi-host project_list aggregates default-tenant projects with opaque encoded project_ids and zero host_id leakage.
	plRes, err := router.CallTool(context.Background(), id, "", "project_list", map[string]any{})
	if err != nil || plRes.IsError {
		t.Fatalf("project_list failed: err=%v res=%+v", err, plRes)
	}
	plRaw, _ := json.Marshal(plRes.StructuredContent)
	if strings.Contains(string(plRaw), "SecretRepo") || strings.Contains(string(plRaw), `"host_id"`) {
		t.Fatalf("project_list leaked cross-tenant data or host_id: %s", string(plRaw))
	}
	if strings.Contains(string(plRaw), "macbook") || strings.Contains(string(plRaw), "win-pc") {
		t.Fatalf("project_list leaked raw host_id strings: %s", string(plRaw))
	}
	var plOut struct {
		Projects []struct {
			ProjectID string `json:"project_id"`
			Name      string `json:"name"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(plRaw, &plOut); err != nil {
		t.Fatalf("unmarshal project_list: %v", err)
	}
	if len(plOut.Projects) != 2 {
		t.Fatalf("expected 2 merged projects, got %+v", plOut.Projects)
	}
	var macProjID, winProjID string
	for _, p := range plOut.Projects {
		switch p.Name {
		case "MacRepo":
			macProjID = p.ProjectID
		case "WinRepo":
			winProjID = p.ProjectID
		}
	}
	if !strings.HasPrefix(macProjID, "prj_") || !strings.HasPrefix(winProjID, "prj_") {
		t.Fatalf("expected prj_-prefixed encoded IDs, got mac=%q win=%q", macProjID, winProjID)
	}

	// 3. Passing encoded project_id routes deterministically and unwraps back to the local ID before forwarding.
	resMac, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"project_id": macProjID, "path": "a.txt"})
	if err != nil || resMac.IsError {
		t.Fatalf("read via mac project_id failed: err=%v res=%+v", err, resMac)
	}
	mu.Lock()
	macArgsCopy := gotMacArgs
	mu.Unlock()
	if macArgsCopy["project_id"] != "prj_mac_1" || macArgsCopy["path"] != "a.txt" {
		t.Fatalf("mac did not receive unwrapped local project_id: %+v", macArgsCopy)
	}

	resWin, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"project_id": winProjID, "path": "b.txt"})
	if err != nil || resWin.IsError {
		t.Fatalf("read via win project_id failed: err=%v res=%+v", err, resWin)
	}
	mu.Lock()
	winArgsCopy := gotWinArgs
	mu.Unlock()
	if winArgsCopy["project_id"] != "prj_win_1" || winArgsCopy["path"] != "b.txt" {
		t.Fatalf("win did not receive unwrapped local project_id: %+v", winArgsCopy)
	}

	// 4. session_open + session_list + bash + shell_wait round-trip opaque session_id / job_id cleanly.
	soRes, err := router.CallTool(context.Background(), id, "", "session_open", map[string]any{"project_id": macProjID})
	if err != nil || soRes.IsError {
		t.Fatalf("session_open failed: err=%v res=%+v", err, soRes)
	}
	soMap, _ := extractJSONMapFromResult(soRes)
	sessObj := soMap["session"].(map[string]any)
	macSessID := sessObj["session_id"].(string)
	if !strings.HasPrefix(macSessID, "ses_") || sessObj["project_id"] != macProjID {
		t.Fatalf("session_open did not wrap IDs: %+v", sessObj)
	}

	slRes, err := router.CallTool(context.Background(), id, "", "session_list", map[string]any{})
	if err != nil || slRes.IsError {
		t.Fatalf("session_list fanout failed: err=%v res=%+v", err, slRes)
	}
	slMap, _ := extractJSONMapFromResult(slRes)
	if len(slMap["sessions"].([]any)) != 2 {
		t.Fatalf("expected 2 merged sessions, got %+v", slMap)
	}

	bashRes, err := router.CallTool(context.Background(), id, "", "bash", map[string]any{"project_id": macProjID, "command": "echo ok", "async": true})
	if err != nil || bashRes.IsError {
		t.Fatalf("bash async failed: err=%v res=%+v", err, bashRes)
	}
	bashMap, _ := extractJSONMapFromResult(bashRes)
	wrappedJobID := bashMap["job_id"].(string)
	if !strings.HasPrefix(wrappedJobID, "bg_") || wrappedJobID == "bg_1" {
		t.Fatalf("expected wrapped job_id, got %q", wrappedJobID)
	}

	// Bare shell_wait({}) discovers the active job on macbook and wraps text + structured job_id.
	waitBare, err := router.CallTool(context.Background(), id, "", "shell_wait", map[string]any{})
	if err != nil || waitBare.IsError {
		t.Fatalf("bare shell_wait failed: err=%v res=%+v", err, waitBare)
	}
	if tc, ok := waitBare.Content[0].(*mcp.TextContent); !ok || !strings.Contains(tc.Text, wrappedJobID) {
		t.Fatalf("shell_wait text content missing wrapped job_id %q: %+v", wrappedJobID, waitBare.Content)
	}

	// Explicit shell_wait(job_id=wrappedJobID) routes directly and unwraps job_id -> "bg_1".
	waitByID, err := router.CallTool(context.Background(), id, "", "shell_wait", map[string]any{"job_id": wrappedJobID})
	if err != nil || waitByID.IsError {
		t.Fatalf("shell_wait by wrapped job_id failed: err=%v res=%+v", err, waitByID)
	}
	mu.Lock()
	lastMacWait := gotMacArgs
	mu.Unlock()
	if lastMacWait["job_id"] != "bg_1" {
		t.Fatalf("mac did not receive unwrapped job_id: %+v", lastMacWait)
	}

	// 5. Capability narrowing routes computer_observe to macbook automatically, while ambiguous relative read fails closed.
	obsRes, err := router.CallTool(context.Background(), id, "", "computer_observe", map[string]any{})
	if err != nil || obsRes.IsError {
		t.Fatalf("capability-narrowed computer_observe failed: err=%v res=%+v", err, obsRes)
	}
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"path": "a.txt"}); !errors.Is(err, ErrHostAmbiguous) {
		t.Fatalf("ambiguous read without project_id = %v, want ErrHostAmbiguous", err)
	}

	// OS path hint disambiguates absolute paths across distinct OS machines.
	osMacRes, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"path": "/Users/dev/MacRepo/a.txt"})
	if err != nil || osMacRes.IsError {
		t.Fatalf("OS path hint darwin failed: err=%v res=%+v", err, osMacRes)
	}
	osMacMap, _ := extractJSONMapFromResult(osMacRes)
	if osMacMap["machine"] != "macbook" {
		t.Fatalf("OS path hint routed to %v, want macbook", osMacMap["machine"])
	}
	osWinRes, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"path": `C:\dev\WinRepo\b.txt`})
	if err != nil || osWinRes.IsError {
		t.Fatalf("OS path hint windows failed: err=%v res=%+v", err, osWinRes)
	}
	osWinMap, _ := extractJSONMapFromResult(osWinRes)
	if osWinMap["machine"] != "win-pc" {
		t.Fatalf("OS path hint routed to %v, want win-pc", osWinMap["machine"])
	}
	// Batch "files" array OS path hint also disambiguates across distinct OS machines.
	osMacBatchRes, err := router.CallTool(context.Background(), id, "", "read", map[string]any{
		"files": []any{map[string]any{"path": "/Users/dev/MacRepo/a.txt"}},
	})
	if err != nil || osMacBatchRes.IsError {
		t.Fatalf("OS path hint darwin via files[] failed: err=%v res=%+v", err, osMacBatchRes)
	}
	if m, _ := extractJSONMapFromResult(osMacBatchRes); m["machine"] != "macbook" {
		t.Fatalf("OS path hint via files[] routed to %v, want macbook", m["machine"])
	}

	// health auto-resolves deterministically even with 2 online machines.
	if hRes, err := router.CallTool(context.Background(), id, "", "health", map[string]any{}); err != nil || hRes.IsError {
		t.Fatalf("health on multi-host should not fail with ambiguity: err=%v res=%+v", err, hRes)
	}

	// 6. Conflicting cross-workspace IDs and cross-tenant forged project_id fail closed.
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"project_id": winProjID, "session_id": macSessID, "path": "a.txt"}); !errors.Is(err, ErrHostForbidden) {
		t.Fatalf("conflicting IDs = %v, want ErrHostForbidden", err)
	}
	forgedSecretProjID := encodeRouteID("prj", "secret-pc", "prj_secret_1")
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"project_id": forgedSecretProjID, "path": "a.txt"}); !errors.Is(err, ErrHostNotFound) {
		t.Fatalf("cross-tenant forged project_id = %v, want ErrHostNotFound", err)
	}

	// 7. Unsupported tool targeted at win-pc via winProjID fails fast without forwarding.
	if _, err := router.CallTool(context.Background(), id, "", "computer_observe", map[string]any{"project_id": winProjID}); err == nil {
		t.Fatal("expected unsupported error for computer_observe targeted at win-pc")
	}

	// 8. Fixed-host endpoint (/hosts/win-pc/mcp) isolates tools and rejects macbook's project_id.
	winOnlyTools, err := router.ListTools(context.Background(), id, "win-pc")
	if err != nil {
		t.Fatalf("fixed host ListTools: %v", err)
	}
	for _, tool := range winOnlyTools {
		if tool.Name == "host_list" || tool.Name == "computer_observe" {
			t.Fatalf("fixed host win-pc leaked unexpected tool %q", tool.Name)
		}
	}
	if _, err := router.CallTool(context.Background(), id, "win-pc", "read", map[string]any{"project_id": macProjID, "path": "a.txt"}); !errors.Is(err, ErrHostForbidden) {
		t.Fatalf("fixed host endpoint must reject foreign project_id: %v", err)
	}

	// 9. When win-pc disconnects, targeting winProjID fails closed with ErrHostOffline, while bare read auto-routes to macbook.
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
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"project_id": winProjID, "path": "b.txt"}); !errors.Is(err, ErrHostOffline) {
		t.Fatalf("offline host project_id = %v, want ErrHostOffline", err)
	}
	autoRes, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"path": "auto.txt"})
	if err != nil || autoRes.IsError {
		t.Fatalf("single-online auto-route failed: err=%v res=%+v", err, autoRes)
	}
	autoMap, _ := extractJSONMapFromResult(autoRes)
	if autoMap["machine"] != "macbook" {
		t.Fatalf("expected auto-route to macbook, got %+v", autoMap)
	}

	// 10. local_mcp token NEVER sees or routes to remote peer PCs (even with an encoded project_id).
	localID := AuthIdentity{Kind: "bearer", AccountID: "default", ScopeChannel: ScopeChannelLocalMCP}
	if hosts, _ := router.ListHosts(context.Background(), localID); len(hosts) != 0 {
		t.Fatalf("local_mcp identity must never see remote peer PCs, got %+v", hosts)
	}
	if _, err := router.CallTool(context.Background(), localID, "", "read", map[string]any{"project_id": macProjID, "path": "a.txt"}); err == nil {
		t.Fatal("local_mcp identity must be forbidden from calling remote peer PCs")
	}
}

func TestMultiHostProjectListPartialGrantFailureStillSucceeds(t *testing.T) {
	dir := t.TempDir()
	as, err := authstore.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := NewHostRegistry(RegistryConfig{
		HubName:   "Partial Hub",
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

	tools := []*mcp.Tool{{Name: "project_list", Description: "List projects", InputSchema: map[string]any{"type": "object"}}}
	code1, _, _ := as.CreateEnrollment(10*time.Minute, "default")
	code2, _, _ := as.CreateEnrollment(10*time.Minute, "default")

	c1, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "headless-hub", Name: "Headless Linux", OS: "linux", Arch: "arm64", DaemonVersion: "2.0", EnrollmentCode: code1,
	}, tools, func(_ context.Context, _ string, _ map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: "permission_denied: native_files_grant_required"}},
		}, nil
	})
	defer c1.Close()

	c2, _, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID: "macbook-pro", Name: "MacBook Pro", OS: "darwin", Arch: "arm64", DaemonVersion: "2.0", EnrollmentCode: code2,
	}, tools, func(_ context.Context, _ string, _ map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{StructuredContent: map[string]any{
			"projects": []map[string]any{{"project_id": "prj_1", "name": "CodeBridge", "status": "active"}},
		}}, nil
	})
	defer c2.Close()

	waitUntil(t, 2*time.Second, func() bool {
		hs := reg.ListHosts("default")
		if len(hs) != 2 {
			return false
		}
		for _, h := range hs {
			if !h.Online || h.ToolCount == 0 {
				return false
			}
		}
		return true
	})

	router := NewMultiHostRouter(RouterConfig{Registry: reg, SchemaProfile: compat.ProfileUniversal})
	id := AuthIdentity{Kind: "bearer", AccountID: "default", ScopeChannel: ScopeChannelRemoteAI}

	res, err := router.CallTool(context.Background(), id, "", "project_list", map[string]any{})
	if err != nil || res.IsError {
		t.Fatalf("partial project_list should succeed with macbook projects: err=%v res=%+v", err, res)
	}
	m, err := extractJSONMapFromResult(res)
	if err != nil {
		t.Fatalf("extractJSONMapFromResult: %v", err)
	}
	projs := m["projects"].([]any)
	if len(projs) != 1 || projs[0].(map[string]any)["name"] != "CodeBridge" {
		t.Fatalf("unexpected merged projects: %+v", projs)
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
	missingProjID := encodeRouteID("prj", "missing-host", "prj_1")
	if _, err := router.CallTool(context.Background(), id, "", "read", map[string]any{"host": "ignored", "project_id": missingProjID, "path": "a.txt"}); err == nil {
		t.Fatal("expected unknown workspace error")
	}
	if len(audited) != 1 {
		t.Fatalf("audited events = %d, want 1", len(audited))
	}
	if audited[0].ToolName != "read" || audited[0].Err == nil {
		t.Fatalf("unexpected audit event: %+v", audited[0])
	}
	if _, leaked := audited[0].Arguments["host"]; leaked {
		t.Fatalf("audit event arguments leaked host arg: %+v", audited[0].Arguments)
	}
}

package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func startMockProjectPeer(t *testing.T, wsURL string, reg mcphub.RegisterRequest, onCall func(tool string, args map[string]any) *mcp.CallToolResult) *mcphub.WSConn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := mcphub.DialWebSocket(ctx, wsURL, mcphub.WSDialOptions{})
	if err != nil {
		t.Fatalf("DialWebSocket(%s): %v", reg.HostID, err)
	}
	if err := conn.WriteJSON(mcphub.LinkMessage{Type: mcphub.MsgTypeRegister, Register: &reg}); err != nil {
		_ = conn.Close()
		t.Fatalf("write register: %v", err)
	}
	var ack mcphub.LinkMessage
	if err := conn.ReadJSON(&ack); err != nil {
		_ = conn.Close()
		t.Fatalf("read register ack: %v", err)
	}
	if ack.Type != mcphub.MsgTypeRegisterOK {
		_ = conn.Close()
		t.Fatalf("register failed for %s: %+v", reg.HostID, ack)
	}
	tools := []*mcp.Tool{
		{Name: "project_list"},
		{Name: "project_get"},
		{Name: "project_add"},
		{Name: "project_rename"},
		{Name: "project_remove"},
		{Name: "session_list"},
		{Name: "session_open"},
		{Name: "session_archive"},
	}
	if err := conn.WriteJSON(mcphub.LinkMessage{Type: mcphub.MsgTypeCatalogSync, Tools: tools}); err != nil {
		_ = conn.Close()
		t.Fatalf("catalog_sync: %v", err)
	}
	go func() {
		defer conn.Close()
		for {
			var msg mcphub.LinkMessage
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			switch msg.Type {
			case mcphub.MsgTypePing:
				_ = conn.WriteJSON(mcphub.LinkMessage{Type: mcphub.MsgTypePong})
			case mcphub.MsgTypeCallTool:
				res := onCall(msg.ToolName, msg.Arguments)
				_ = conn.WriteJSON(mcphub.LinkMessage{
					Type:   mcphub.MsgTypeCallToolResult,
					CallID: msg.CallID,
					Result: res,
				})
			}
		}
	}()
	return conn
}

func runCmd(t *testing.T, d *Daemon, cmd string, args map[string]any) (any, string) {
	t.Helper()
	rawArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, herr := d.executeRuntimeCommand(context.Background(), runtimeCommandInput{
		Command: cmd,
		Args:    rawArgs,
	})
	if herr != nil {
		reason := ""
		if herr.Data != nil {
			reason = herr.Data.Reason
		}
		return nil, reason
	}
	return out.(runtimeCommandOutput).Detail, ""
}

func TestMultiHostProjectsRoutingAndResilience(t *testing.T) {
	hubDir := t.TempDir()
	as, err := authstore.Open(filepath.Join(hubDir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := mcphub.NewHostRegistry(mcphub.RegistryConfig{
		HubName:   "Multi-Host Test Hub",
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

	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_multi_host_proj"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.embeddedHub = &embeddedHubRuntime{
		effective: EmbeddedHubConfig{AcceptPeers: true},
		hostID:    "mac-local",
		peerReg:   reg,
	}

	localDir := t.TempDir()
	regDetail, reason := runCmd(t, d, "project_register", map[string]any{
		"name":  "Local App",
		"roots": []map[string]any{{"path": localDir, "writable": true}},
	})
	if reason != "" {
		t.Fatalf("local project_register failed: %s", reason)
	}
	regMap := regDetail.(map[string]any)
	if regMap["host_id"] != "mac-local" {
		t.Fatalf("expected host_id=mac-local, got %v", regMap["host_id"])
	}

	// Peer 1: arm-free-1 supporting full project/session CRUD.
	code1, _, err := as.CreateEnrollment(5*time.Minute, authstore.DefaultAccount)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var lastCalls []string
	now := time.Now().UTC().Format(time.RFC3339)
	armProj := projectOutput{
		ProjectID: "prj_arm_1",
		Name:      "ARM Service",
		Status:    "active",
		Roots:     []projectRootOutput{{Path: "/data/projects/arm-svc", Writable: true, Available: true}},
		UpdatedAt: time.Now().UTC(),
	}
	armSess := projectSessionOutput{
		SessionID:   "ses_arm_1",
		ProjectID:   "prj_arm_1",
		Title:       "Deploy",
		CallerClass: "remote_ai",
		Status:      "open",
		UpdatedAt:   time.Now().UTC(),
	}
	conn1 := startMockProjectPeer(t, wsURL, mcphub.RegisterRequest{
		HostID:         "arm-free-1",
		Name:           "ARM Server",
		OS:             "linux",
		Arch:           "arm64",
		EnrollmentCode: code1,
	}, func(tool string, args map[string]any) *mcp.CallToolResult {
		mu.Lock()
		lastCalls = append(lastCalls, tool)
		mu.Unlock()
		switch tool {
		case "project_list":
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Projects: []projectOutput{armProj}}}
		case "project_get":
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Project: &armProj}}
		case "project_add":
			armProj.Name, _ = args["name"].(string)
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Project: &armProj}}
		case "project_rename":
			armProj.Name, _ = args["name"].(string)
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Project: &armProj}}
		case "project_remove":
			arch := armProj
			arch.Status = "archived"
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Project: &arch}}
		case "session_list":
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Sessions: []projectSessionOutput{armSess}}}
		case "session_open":
			armSess.Title, _ = args["title"].(string)
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Session: &armSess}}
		case "session_archive":
			arch := armSess
			arch.Status = "archived"
			return &mcp.CallToolResult{StructuredContent: projectManagementOutput{Session: &arch}}
		default:
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "unknown: " + now}}}
		}
	})
	defer conn1.Close()

	// Peer 2: ungranted peer returning native_files_grant_required (should not break host_id="*").
	code2, _, err := as.CreateEnrollment(5*time.Minute, authstore.DefaultAccount)
	if err != nil {
		t.Fatal(err)
	}
	conn2 := startMockProjectPeer(t, wsURL, mcphub.RegisterRequest{
		HostID:         "win-ungranted",
		Name:           "Windows Box",
		OS:             "windows",
		Arch:           "amd64",
		EnrollmentCode: code2,
	}, func(tool string, _ map[string]any) *mcp.CallToolResult {
		return &mcp.CallToolResult{
			IsError: true,
			StructuredContent: projectManagementOutput{
				Error: &nativeFileError{Category: "native_files_grant_required", Reason: "grant Native Files first"},
			},
		}
	})
	defer conn2.Close()

	// Peer 3: registered then disconnected so offline error mapping is verified.
	code3, _, err := as.CreateEnrollment(5*time.Minute, authstore.DefaultAccount)
	if err != nil {
		t.Fatal(err)
	}
	conn3 := startMockProjectPeer(t, wsURL, mcphub.RegisterRequest{
		HostID:         "offline-pc",
		Name:           "Offline PC",
		OS:             "linux",
		Arch:           "amd64",
		EnrollmentCode: code3,
	}, func(_ string, _ map[string]any) *mcp.CallToolResult {
		return &mcp.CallToolResult{}
	})
	// Wait until all 3 peers are registered in online map before closing conn3.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(reg.ListHosts("")) == 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = conn3.Close()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		allOffline := false
		for _, h := range reg.ListHosts("") {
			if h.HostID == "offline-pc" && !h.Online {
				allOffline = true
			}
		}
		if allOffline {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 1. Local project_list ("")
	localDetail, reason := runCmd(t, d, "project_list", map[string]any{"include_archived": false})
	if reason != "" {
		t.Fatalf("local project_list failed: %s", reason)
	}
	localList := localDetail.([]projectOutput)
	if len(localList) != 1 || localList[0].HostID != "mac-local" {
		t.Fatalf("expected 1 local project stamped mac-local, got %+v", localList)
	}

	// 2. Aggregated project_list ("*") merges local + arm-free-1 and survives win-ungranted error
	allDetail, reason := runCmd(t, d, "project_list", map[string]any{"host_id": "*", "include_archived": false})
	if reason != "" {
		t.Fatalf("all project_list failed: %s", reason)
	}
	allList := allDetail.([]projectOutput)
	if len(allList) != 2 {
		t.Fatalf("expected 2 merged projects (local + arm-free-1), got %+v", allList)
	}
	if allList[0].HostID != "mac-local" || allList[1].HostID != "arm-free-1" {
		t.Fatalf("unexpected merged host order/stamps: %+v", allList)
	}

	// 3. Direct ungranted peer returns structured native_files_grant_required
	if _, reason = runCmd(t, d, "project_list", map[string]any{"host_id": "win-ungranted"}); reason != "native_files_grant_required" {
		t.Fatalf("expected native_files_grant_required, got %q", reason)
	}

	// 4. Offline peer returns host_offline
	if _, reason = runCmd(t, d, "project_list", map[string]any{"host_id": "offline-pc"}); reason != "host_offline" {
		t.Fatalf("expected host_offline, got %q", reason)
	}

	// 5. Mutations & sessions route cleanly to arm-free-1
	if det, r := runCmd(t, d, "project_register", map[string]any{
		"host_id": "arm-free-1",
		"name":    "ARM New",
		"roots":   []map[string]any{{"path": "/data/projects/arm-new", "writable": true}},
	}); r != "" || det.(map[string]any)["host_id"] != "arm-free-1" {
		t.Fatalf("remote project_register failed: detail=%v reason=%q", det, r)
	}
	if det, r := runCmd(t, d, "project_get", map[string]any{"host_id": "arm-free-1", "project_id": "prj_arm_1"}); r != "" || det.(projectOutput).HostID != "arm-free-1" {
		t.Fatalf("remote project_get failed: detail=%v reason=%q", det, r)
	}
	if det, r := runCmd(t, d, "project_update", map[string]any{"host_id": "arm-free-1", "project_id": "prj_arm_1", "name": "ARM Renamed"}); r != "" || det.(projectOutput).Name != "ARM Renamed" || det.(projectOutput).HostID != "arm-free-1" {
		t.Fatalf("remote project_update failed: detail=%v reason=%q", det, r)
	}
	if det, r := runCmd(t, d, "project_archive", map[string]any{"host_id": "arm-free-1", "project_id": "prj_arm_1"}); r != "" || det.(projectOutput).Status != "archived" || det.(projectOutput).HostID != "arm-free-1" {
		t.Fatalf("remote project_archive failed: detail=%v reason=%q", det, r)
	}
	if det, r := runCmd(t, d, "session_list", map[string]any{"host_id": "arm-free-1", "project_id": "prj_arm_1", "include_archived": true}); r != "" || len(det.([]projectSessionOutput)) != 1 || det.([]projectSessionOutput)[0].HostID != "arm-free-1" {
		t.Fatalf("remote session_list failed: detail=%v reason=%q", det, r)
	}
	if det, r := runCmd(t, d, "session_open", map[string]any{"host_id": "arm-free-1", "project_id": "prj_arm_1", "title": "Remote Run", "caller_class": "remote_ai"}); r != "" || det.(map[string]any)["host_id"] != "arm-free-1" {
		t.Fatalf("remote session_open failed: detail=%v reason=%q", det, r)
	}
	if det, r := runCmd(t, d, "session_archive", map[string]any{"host_id": "arm-free-1", "session_id": "ses_arm_1"}); r != "" || det.(projectSessionOutput).Status != "archived" || det.(projectSessionOutput).HostID != "arm-free-1" {
		t.Fatalf("remote session_archive failed: detail=%v reason=%q", det, r)
	}

	// 6. Reject wildcard "*" for mutating commands
	if _, r := runCmd(t, d, "project_register", map[string]any{"host_id": "*", "name": "Bad", "roots": []map[string]any{{"path": "/tmp", "writable": true}}}); r != "host_id_required" {
		t.Fatalf("expected host_id_required for wildcard project_register, got %q", r)
	}
}

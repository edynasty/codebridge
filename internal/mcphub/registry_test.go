package mcphub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mockPeer simulates a remote PC codebridged connecting to /hub/v1/connect.
func startMockPeer(t *testing.T, wsURL string, reg RegisterRequest, tools []*mcp.Tool, onCall func(ctx context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error)) (*WSConn, RegisterOKResponse, <-chan string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := DialWebSocket(ctx, wsURL, WSDialOptions{})
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	if err := conn.WriteJSON(LinkMessage{Type: MsgTypeRegister, Register: &reg}); err != nil {
		_ = conn.Close()
		t.Fatalf("write register: %v", err)
	}
	var ack LinkMessage
	if err := conn.ReadJSON(&ack); err != nil {
		_ = conn.Close()
		t.Fatalf("read register ack: %v", err)
	}
	if ack.Type != MsgTypeRegisterOK || ack.RegisterOK == nil {
		_ = conn.Close()
		t.Fatalf("register failed: %+v", ack)
	}
	if err := conn.WriteJSON(LinkMessage{Type: MsgTypeCatalogSync, Tools: tools}); err != nil {
		_ = conn.Close()
		t.Fatalf("write catalog_sync: %v", err)
	}

	canceledCh := make(chan string, 8)
	go func() {
		defer conn.Close()
		var (
			mu      sync.Mutex
			cancels = map[string]context.CancelFunc{}
		)
		for {
			var msg LinkMessage
			if err := conn.ReadJSON(&msg); err != nil {
				return
			}
			switch msg.Type {
			case MsgTypePing:
				_ = conn.WriteJSON(LinkMessage{Type: MsgTypePong})
			case MsgTypeCancel:
				mu.Lock()
				if cf, ok := cancels[msg.CallID]; ok {
					cf()
				}
				mu.Unlock()
				select {
				case canceledCh <- msg.CallID:
				default:
				}
			case MsgTypeCallTool:
				callMsg := msg
				go func() {
					callCtx, cf := context.WithCancel(context.Background())
					mu.Lock()
					cancels[callMsg.CallID] = cf
					mu.Unlock()
					defer func() {
						cf()
						mu.Lock()
						delete(cancels, callMsg.CallID)
						mu.Unlock()
					}()
					res, err := onCall(callCtx, callMsg.ToolName, callMsg.Arguments)
					reply := LinkMessage{Type: MsgTypeCallToolResult, CallID: callMsg.CallID}
					if err != nil {
						reply.Error = err.Error()
					} else {
						reply.Result = res
					}
					_ = conn.WriteJSON(reply)
				}()
			}
		}
	}()
	return conn, *ack.RegisterOK, canceledCh
}

func TestRegistryEnrollReconnectSupersedeCancelAndRevoke(t *testing.T) {
	dir := t.TempDir()
	as, err := authstore.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := NewHostRegistry(RegistryConfig{
		HubName:            "Test Hub",
		HubIDPath:          filepath.Join(dir, "hub-id"),
		AuthStore:          as,
		MaxInflightPerHost: 4,
		MaxInflightGlobal:  8,
	})
	if err != nil {
		t.Fatalf("NewHostRegistry: %v", err)
	}
	defer reg.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/hub/v1/connect", reg.ConnectHandler())
	ts := httptest.NewServer(mux)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/hub/v1/connect"

	// 1. Create one-time enrollment code for account "alice".
	code, _, err := as.CreateEnrollment(10*time.Minute, "alice")
	if err != nil {
		t.Fatal(err)
	}

	tools := []*mcp.Tool{
		{Name: "slow_tool", Description: "Waits for cancel", InputSchema: map[string]any{"type": "object"}},
		{Name: "echo", Description: "Echo", InputSchema: map[string]any{"type": "object"}},
	}

	// Connect peer 1 with enrollment code.
	conn1, ok1, canceledCh := startMockPeer(t, wsURL, RegisterRequest{
		HostID:         "mac-pro",
		Name:           "MacBook Pro",
		OS:             "darwin",
		Arch:           "arm64",
		DaemonVersion:  "2.0.0",
		EnrollmentCode: code,
	}, tools, func(ctx context.Context, tool string, args map[string]any) (*mcp.CallToolResult, error) {
		if tool == "slow_tool" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &mcp.CallToolResult{
			StructuredContent: map[string]any{"from": "conn1", "v": args["v"]},
		}, nil
	})
	defer conn1.Close()

	if ok1.HubID == "" || ok1.DeviceCredential == "" || ok1.AccountID != "alice" {
		t.Fatalf("unexpected register_ok: %+v", ok1)
	}
	// Wait briefly for catalog_sync to land.
	waitUntil(t, 2*time.Second, func() bool {
		hs := reg.ListHosts("alice")
		return len(hs) == 1 && hs[0].Online && hs[0].ToolCount == 2
	})

	// 2. Successful multiplexed call.
	res, err := reg.CallTool(context.Background(), "alice", "mac-pro", "echo", map[string]any{"v": "hi"}, 5*time.Second)
	if err != nil || res == nil {
		t.Fatalf("CallTool echo failed: %v", err)
	}

	// 3. Cancellation propagates mcp_cancel to peer immediately.
	cctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	if _, err := reg.CallTool(cctx, "alice", "mac-pro", "slow_tool", map[string]any{}, 5*time.Second); err == nil {
		t.Fatal("expected canceled error from slow_tool")
	}
	select {
	case <-canceledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected peer to receive mcp_cancel")
	}

	// 4. Reconnect with same host_id and issued device_credential supersedes old connection.
	conn2, ok2, _ := startMockPeer(t, wsURL, RegisterRequest{
		HostID:           "mac-pro",
		Name:             "MacBook Pro",
		OS:               "darwin",
		Arch:             "arm64",
		DaemonVersion:    "2.0.1",
		DeviceCredential: ok1.DeviceCredential,
	}, tools, func(_ context.Context, _ string, _ map[string]any) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{StructuredContent: map[string]any{"from": "conn2"}}, nil
	})
	defer conn2.Close()

	if ok2.HubID != ok1.HubID || ok2.DeviceCredential != "" {
		t.Fatalf("reconnect register_ok mismatch: %+v", ok2)
	}
	waitUntil(t, 2*time.Second, func() bool {
		hs := reg.ListHosts("alice")
		return len(hs) == 1 && hs[0].Online && hs[0].DaemonVersion == "2.0.1"
	})

	// 5. Revoking host immediately disconnects live session and rejects reconnect.
	if err := reg.RevokeHost("mac-pro"); err != nil {
		t.Fatalf("RevokeHost: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		return len(reg.ListHosts("alice")) == 0
	})
	if _, err := reg.CallTool(context.Background(), "alice", "mac-pro", "echo", nil, time.Second); err == nil {
		t.Fatal("expected revoked host call to fail")
	}
}

func waitUntil(t *testing.T, timeout time.Duration, pred func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("condition not satisfied before timeout")
}

package hostipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func lifecycleServer(t *testing.T, disconnected chan<- *Conn, connected chan<- *Conn) (*Server, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "cbipc-life")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "ipc.sock")
	s := NewServer(ServerOptions{
		Protocol:      Protocol{Major: 1, Minor: 1},
		VerifyAppPeer: func(int) error { return nil },
		OnDisconnect: func(c *Conn) {
			if disconnected != nil {
				disconnected <- c
			}
		},
	})
	s.Handle(MethodHealth, func(_ context.Context, c *Conn, _ json.RawMessage) (any, *Error) {
		if connected != nil {
			connected <- c
		}
		return map[string]bool{"ok": true}, nil
	})
	ln, err := ListenUnix(socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.Serve(ln) }()
	t.Cleanup(func() { _ = s.Close() })
	return s, socket
}

func TestUnacknowledgedComputerStateDisconnects(t *testing.T) {
	closed := make(chan *Conn, 1)
	_, socket := lifecycleServer(t, closed, nil)
	client, err := dialTest(t, socket, RoleApp)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Notify(MethodComputerState, map[string]any{"sequence": 1}); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-closed:
		select {
		case <-c.Done():
		default:
			t.Fatal("disconnect callback ran before connection revocation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("notification silently retained stale connection")
	}
	waitClosed(t, client)
}

func TestReverseRequestUnblocksOnAppLoss(t *testing.T) {
	connections := make(chan *Conn, 1)
	_, socket := lifecycleServer(t, nil, connections)
	client, err := dialTest(t, socket, RoleApp)
	if err != nil {
		t.Fatal(err)
	}
	callHealth(t, client)
	c := <-connections
	finished := make(chan *Error, 1)
	go func() { finished <- c.Request(context.Background(), MethodComputerDescribe, nil, nil) }()
	client.Close()
	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("lost App answered a reverse operation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request waited for daemon shutdown after App loss")
	}
}

func TestAppNotificationsNeverReachDiagnostics(t *testing.T) {
	s, socket := lifecycleServer(t, nil, nil)
	appEvents, diagnosticEvents := make(chan string, 1), make(chan string, 1)
	dial := func(role Role, events chan<- string) *Client {
		t.Helper()
		client, err := Dial(context.Background(), ClientOptions{
			SocketPath: socket, Role: role,
			Protocol:       Protocol{Major: 1, Minor: 1},
			OnNotification: func(method string, _ json.RawMessage) { events <- method },
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { client.Close() })
		return client
	}
	app, diagnostic := dial(RoleApp, appEvents), dial(RoleDiagnostics, diagnosticEvents)
	if err := s.Broadcast(MethodNotifyPost, map[string]string{"title": "private"}); err != nil {
		t.Fatal(err)
	}
	// Each socket preserves write order: the health reply follows any broadcast.
	callHealth(t, app)
	callHealth(t, diagnostic)
	select {
	case method := <-appEvents:
		if method != MethodNotifyPost {
			t.Fatalf("method = %s", method)
		}
	default:
		t.Fatal("App did not receive its notification")
	}
	select {
	case method := <-diagnosticEvents:
		t.Fatalf("diagnostics received App-only %s", method)
	default:
	}
}

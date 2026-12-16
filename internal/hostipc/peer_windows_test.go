//go:build windows

package hostipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsAFUnixPeerCredentialsAndAppVerification(t *testing.T) {
	dir, err := os.MkdirTemp("", "cbw")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "ipc.sock")
	ln, err := ListenUnix(sock)
	if err != nil {
		t.Fatalf("ListenUnix: %v", err)
	}
	defer ln.Close()

	srv := NewServer(ServerOptions{
		SocketPath: sock,
		Version:    "test-win",
		Capabilities: []Capability{
			CapHost,
		},
		VerifyAppPeer: func(pid int) error {
			return VerifyPeerCodeSignature(pid, "")
		},
	})
	srv.Handle(MethodHealth, func(_ context.Context, _ *Conn, _ json.RawMessage) (any, *Error) {
		return map[string]any{"status": "ok"}, nil
	})
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	defer func() {
		_ = srv.Close()
		<-done
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := Dial(ctx, ClientOptions{
		SocketPath:   sock,
		Role:         RoleApp,
		AppVersion:   "test-win-app",
		Capabilities: []Capability{CapHost},
		Timeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Dial RoleApp: %v", err)
	}
	defer client.Close()

	if !client.Hello().Accepted || !client.Hello().SignatureVerified {
		t.Fatalf("unexpected hello: %+v", client.Hello())
	}
	var out map[string]any
	if herr := client.Call(ctx, MethodHealth, nil, &out); herr != nil {
		t.Fatalf("MethodHealth: %v", herr)
	}
	if out["status"] != "ok" {
		t.Fatalf("health result = %+v, want status=ok", out)
	}
	if info, err := PeerSignatureInfo(os.Getpid()); err != nil || info == "" {
		t.Fatalf("PeerSignatureInfo(self) = %q, %v", info, err)
	}
}

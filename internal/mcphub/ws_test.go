package mcphub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebSocketRoundTripFragmentationPingPongAndSizeCap(t *testing.T) {
	pongCh := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := UpgradeWebSocket(w, r, 64*1024)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer conn.Close()
		for {
			op, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			// Echo back in 2 fragments to verify continuation frame reassembly.
			if len(data) > 4 {
				mid := len(data) / 2
				if err := conn.writeRawFrame(false, op, data[:mid]); err != nil {
					return
				}
				if err := conn.writeRawFrame(true, wsOpContinuation, data[mid:]); err != nil {
					return
				}
			} else {
				if err := conn.WriteMessage(op, data); err != nil {
					return
				}
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := DialWebSocket(ctx, wsURL, WSDialOptions{
		MaxMessageBytes: 64 * 1024,
		OnPong: func([]byte) {
			select {
			case pongCh <- struct{}{}:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	defer client.Close()

	// 1. JSON message round-trip with server fragmentation.
	want := map[string]any{"type": "hello", "payload": strings.Repeat("abc123", 100)}
	if err := client.WriteJSON(want); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var got map[string]any
	if err := client.ReadJSON(&got); err != nil {
		t.Fatalf("ReadJSON: %v", err)
	}
	if got["type"] != "hello" || got["payload"] != want["payload"] {
		t.Fatalf("round-trip mismatch: got=%+v", got)
	}

	// 2. Binary message > 125 bytes (16-bit extended length).
	bin := make([]byte, 8192)
	_, _ = rand.Read(bin)
	if err := client.WriteMessage(wsOpBinary, bin); err != nil {
		t.Fatalf("WriteMessage binary: %v", err)
	}
	op, gotBin, err := client.ReadMessage()
	if err != nil || op != wsOpBinary || !bytes.Equal(gotBin, bin) {
		t.Fatalf("binary round-trip failed: op=%d len=%d err=%v", op, len(gotBin), err)
	}

	// 3. Ping / Pong keepalive.
	if err := client.WritePing([]byte("hb")); err != nil {
		t.Fatalf("WritePing: %v", err)
	}
	// Trigger a small message so client read loop processes the pong frame cleanly.
	if err := client.WriteJSON(map[string]string{"ok": "1"}); err != nil {
		t.Fatal(err)
	}
	var ack map[string]string
	if err := client.ReadJSON(&ack); err != nil {
		t.Fatalf("ReadJSON after ping: %v", err)
	}
	select {
	case <-pongCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnPong callback to fire")
	}

	// 4. Oversized frame (> 64 KiB cap) must be rejected without crashing.
	oversized := bytes.Repeat([]byte("X"), 70*1024)
	if err := client.WriteMessage(wsOpText, oversized); err == nil {
		t.Fatal("WriteMessage should reject payload exceeding MaxMessageBytes")
	}
	_ = json.Valid([]byte("{}"))
}

func TestWebSocketDialRejectsNonLoopbackPlaintextByDefault(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := DialWebSocket(ctx, "ws://example.com/hub/v1/connect", WSDialOptions{}); err == nil {
		t.Fatal("DialWebSocket must reject non-loopback ws:// unless AllowInsecureLAN is true")
	}
}

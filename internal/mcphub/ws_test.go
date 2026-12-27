package mcphub

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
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

func TestWebSocketNegotiatedGzipJSONAndBombGuard(t *testing.T) {
	observed := make(chan struct {
		op   byte
		size int
	}, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := UpgradeWebSocket(w, r, 4*1024)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer conn.Close()
		if !conn.compressJSON {
			t.Error("expected server to negotiate gzip compression")
		}
		for {
			op, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			observed <- struct {
				op   byte
				size int
			}{op: op, size: len(data)}
			if err := conn.WriteMessage(op, data); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := DialWebSocket(ctx, wsURL, WSDialOptions{MaxMessageBytes: 4 * 1024})
	if err != nil {
		t.Fatalf("DialWebSocket: %v", err)
	}
	defer client.Close()
	if !client.compressJSON {
		t.Fatal("expected client to negotiate gzip compression")
	}

	// 1. Large JSON (> 2 KiB) travels as wsOpBinary and shrinks significantly.
	large := map[string]any{"type": "catalog_sync", "body": strings.Repeat("hello world ", 260)}
	rawLarge, _ := json.Marshal(large)
	if err := client.WriteJSON(large); err != nil {
		t.Fatalf("WriteJSON large: %v", err)
	}
	obs := <-observed
	if obs.op != wsOpBinary {
		t.Fatalf("expected compressed binary frame (op=%d), got op=%d", wsOpBinary, obs.op)
	}
	if obs.size >= len(rawLarge) {
		t.Fatalf("expected compressed size < raw size: compressed=%d raw=%d", obs.size, len(rawLarge))
	}
	var gotLarge map[string]any
	if err := client.ReadJSON(&gotLarge); err != nil {
		t.Fatalf("ReadJSON large: %v", err)
	}
	if gotLarge["body"] != large["body"] {
		t.Fatalf("large JSON mismatch")
	}

	// 2. Small JSON (< 512 B) stays plain text frame.
	small := map[string]any{"type": "ping", "n": float64(1)}
	if err := client.WriteJSON(small); err != nil {
		t.Fatalf("WriteJSON small: %v", err)
	}
	obsSmall := <-observed
	if obsSmall.op != wsOpText {
		t.Fatalf("expected plain text frame for small JSON, got op=%d", obsSmall.op)
	}
	var gotSmall map[string]any
	if err := client.ReadJSON(&gotSmall); err != nil {
		t.Fatalf("ReadJSON small: %v", err)
	}
	if gotSmall["type"] != "ping" {
		t.Fatalf("small JSON mismatch: %+v", gotSmall)
	}

	// 3. Gzip bomb exceeding maxMsgSize is rejected fail-closed.
	var bombBuf bytes.Buffer
	gw := gzip.NewWriter(&bombBuf)
	_, _ = gw.Write(bytes.Repeat([]byte("A"), 8*1024))
	_ = gw.Close()
	if err := client.WriteMessage(wsOpBinary, bombBuf.Bytes()); err != nil {
		t.Fatalf("WriteMessage bomb: %v", err)
	}
	<-observed
	var dummy map[string]any
	if err := client.ReadJSON(&dummy); err == nil {
		t.Fatal("expected ReadJSON to reject decompressed gzip payload exceeding maxMsgSize")
	}
}

func TestWebSocketCompressionBackwardCompatibleWithoutHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := UpgradeWebSocket(w, r, 64*1024)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer conn.Close()
		if conn.compressJSON {
			t.Error("did not expect compression without client header")
		}
		var msg map[string]any
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		_ = conn.WriteJSON(msg)
	}))
	defer srv.Close()

	// Raw HTTP upgrade without X-CodeBridge-WS-Compression header.
	u := strings.TrimPrefix(srv.URL, "http://")
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	req.Header.Set("Sec-WebSocket-Version", "13")
	rawConn, err := net.Dial("tcp", u)
	if err != nil {
		t.Fatal(err)
	}
	defer rawConn.Close()
	if err := req.Write(rawConn); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(rawConn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status=%d, want 101", resp.StatusCode)
	}
	if resp.Header.Get(wsCompressionHeader) != "" {
		t.Fatalf("unexpected compression header %q", resp.Header.Get(wsCompressionHeader))
	}
	legacy := &WSConn{conn: rawConn, br: br, isClient: true, maxMsgSize: 64 * 1024}
	payload := map[string]any{"body": strings.Repeat("legacy ", 200)}
	if err := legacy.WriteJSON(payload); err != nil {
		t.Fatal(err)
	}
	op, raw, err := legacy.ReadMessage()
	if err != nil || op != wsOpText {
		t.Fatalf("expected plain text reply, op=%d err=%v", op, err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded["body"] != payload["body"] {
		t.Fatalf("legacy decode failed: err=%v body match=%v", err, decoded["body"] == payload["body"])
	}
	_ = io.Discard
}

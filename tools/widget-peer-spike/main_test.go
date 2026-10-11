package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pion/webrtc/v4"
)

func TestCapabilityRejectsInvalidExpiredAndCrossSession(t *testing.T) {
	b := &broker{sessions: map[string]*session{}, ttl: time.Minute}
	defer b.closeAll()
	a, capA, _ := b.create("host-a")
	z, capZ, _ := b.create("host-b")
	good := input{ID: a.ID, Capability: capA, Nonce: "widget-nonce-aaaaaaaa"}
	for _, bad := range []input{{ID: a.ID, Capability: capZ, Nonce: good.Nonce}, {ID: z.ID, Capability: capA, Nonce: good.Nonce}, {ID: a.ID, Capability: "invalid", Nonce: good.Nonce}} {
		if s, err := b.authorize(bad, "host-a", true); err == nil {
			s.mu.Unlock()
			t.Fatal("invalid/cross-session capability accepted")
		}
	}
	if s, err := b.authorize(good, "host-b", true); err == nil {
		s.mu.Unlock()
		t.Fatal("cross-host binding accepted")
	}
	s, err := b.authorize(good, "host-a", true)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()
	other := good
	other.Nonce = "widget-nonce-bbbbbbbb"
	if s, err = b.authorize(other, "host-a", true); err == nil {
		s.mu.Unlock()
		t.Fatal("cross-widget nonce accepted")
	}
	s, err = b.authorize(good, "host-a", false)
	if err != nil {
		t.Fatal(err)
	}
	s.expires = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if s, err = b.authorize(good, "host-a", false); err == nil {
		s.mu.Unlock()
		t.Fatal("expired capability accepted")
	}
}

func TestIndependentPeerProcess(t *testing.T) {
	if os.Getenv("CB_ACCEPTANCE_CHILD") != "1" {
		return
	}
	os.Args = []string{os.Args[0], "-socket", os.Getenv("CB_ACCEPTANCE_SOCKET"), "-token-file", os.Getenv("CB_ACCEPTANCE_TOKEN_FILE")}
	main()
	os.Exit(0)
}

// Real UDP/ICE/DTLS/SCTP in two independent macOS processes, not an in-page peer echo.
// This is local feasibility evidence only; it never claims ChatGPT host acceptance.
func TestSentinelAcrossIndependentProcess(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "cb-peer-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket, tokenFile := filepath.Join(dir, "m.sock"), filepath.Join(dir, "token")
	token := secret()
	if err = os.WriteFile(tokenFile, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestIndependentPeerProcess$")
	cmd.Env = append(os.Environ(), "CB_ACCEPTANCE_CHILD=1", "CB_ACCEPTANCE_SOCKET="+socket, "CB_ACCEPTANCE_TOKEN_FILE="+tokenFile)
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Signal(os.Interrupt)
		if err := cmd.Wait(); err != nil {
			t.Errorf("peer not gracefully reaped: %v", err)
		}
		if _, err := os.Stat(socket); !os.IsNotExist(err) {
			t.Error("peer socket leaked")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	ready := time.NewTicker(10 * time.Millisecond)
	defer ready.Stop()
	for {
		if _, e := os.Stat(socket); e == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("peer startup timeout")
		case <-ready.C:
		}
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	client := mcp.NewClient(&mcp.Implementation{Name: "independent-process-sentinel", Version: "acceptance"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: "http://localhost/mcp", HTTPClient: &http.Client{Transport: authTransport{base: transport, token: token}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	call := func(name string, args any) *mcp.CallToolResult {
		t.Helper()
		r, e := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if e != nil || r.IsError {
			t.Fatalf("%s rejected", name)
		}
		return r
	}
	boot := call("phase2_peer_probe", map[string]any{})
	data := boot.StructuredContent.(map[string]any)
	id := data["probe_id"].(string)
	cap := boot.Meta["peer_capability"].(string)
	in := input{ID: id, Capability: cap, Nonce: "independent-widget-nonce"}
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	dc, err := pc.CreateDataChannel("independent-peer", nil)
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan struct{}, 1)
	dc.OnOpen(func() { _ = dc.SendText(widgetSentinel) })
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if msg.IsString && string(msg.Data) == macSentinel {
			if dc.SendText(ackSentinel) == nil {
				received <- struct{}{}
			}
		}
	})
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gathered:
	case <-ctx.Done():
		t.Fatal("offer gather timeout")
	}
	in.SDP = pc.LocalDescription().SDP
	answer := call("phase2_peer_exchange", in)
	sdp := answer.Meta["peer_answer"].(string)
	if strings.Contains(fmt.Sprint(answer.StructuredContent), "candidate:") {
		t.Fatal("SDP escaped hidden metadata")
	}
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sdp}); err != nil {
		t.Fatal("answer rejected")
	}
	select {
	case <-received:
	case <-ctx.Done():
		t.Fatal("bidirectional sentinel timeout")
	}
	in.SDP = ""
	var status map[string]any
	for {
		r := call("phase2_peer_status", in)
		status = r.StructuredContent.(map[string]any)
		if status["widget_ack_received"] == true {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("Mac acknowledgment timeout")
		}
	}
	if status["widget_sentinel_received"] != true || status["mac_sentinel_sent"] != true || status["channel_open"] != true || status["dtls_state"] != "connected" || status["connection_state"] != "connected" {
		t.Fatal("peer connection did not meet sentinel acceptance")
	}
	if int(status["peer_pid"].(float64)) == os.Getpid() {
		t.Fatal("peer was not an independent process")
	}
	if status["offer_candidates"].(float64) < 1 || status["answer_candidates"].(float64) < 1 || status["selected_pair"] == nil {
		t.Fatal("candidate exchange/pair absent")
	}
	t.Logf("parent_pid=%d mac_peer_pid=%d ICE=%s DTLS=%s connection=%s pair=%v bidirectional_sentinels=PASS", os.Getpid(), cmd.Process.Pid, status["ice_state"], status["dtls_state"], status["connection_state"], status["selected_pair"])
	replay := in
	replay.SDP = pc.LocalDescription().SDP
	r, e := session.CallTool(ctx, &mcp.CallToolParams{Name: "phase2_peer_exchange", Arguments: replay})
	if e != nil || !r.IsError {
		t.Fatal("offer replay was admitted")
	}
	call("phase2_peer_close", in)
	r, e = session.CallTool(ctx, &mcp.CallToolParams{Name: "phase2_peer_status", Arguments: in})
	if e != nil || !r.IsError {
		t.Fatal("closed capability usable")
	}
}

type authTransport struct {
	base  http.RoundTripper
	token string
}

func (a authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header = r.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+a.token)
	return a.base.RoundTrip(clone)
}

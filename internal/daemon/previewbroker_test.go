package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/pion/webrtc/v4"
)

func TestPreviewCandidateCounts(t *testing.T) {
	sdp := "v=0\r\n" +
		"a=candidate:one 1 UDP 1 203.0.113.1 5000 typ relay raddr 0.0.0.0 rport 0\r\n" +
		"a=candidate:two 1 TCP 1 203.0.113.1 5001 typ relay tcptype passive\r\n" +
		"a=candidate:three 1 udp 1 192.0.2.1 5002 typ host\r\n" +
		"a=candidate:malformed\r\n"
	total, relay, udp, tcp := previewCandidateCounts(sdp)
	if total != 3 || relay != 2 || udp != 2 || tcp != 1 {
		t.Fatalf("candidate counts = %d/%d/%d/%d", total, relay, udp, tcp)
	}
}

func TestPreviewNegotiatesOnlyEncodedH264Profile(t *testing.T) {
	offerMedia := &webrtc.MediaEngine{}
	if err := offerMedia.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000},
		PayloadType:        96,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	if err := offerMedia.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: previewH264FMTP},
		PayloadType:        117,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		t.Fatal(err)
	}
	offerPC, err := webrtc.NewAPI(webrtc.WithMediaEngine(offerMedia)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer offerPC.Close()
	if _, err = offerPC.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := offerPC.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = offerPC.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}

	answerPC, err := newPreviewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer answerPC.Close()
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: previewH264FMTP,
	}, "video", "codebridge")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = answerPC.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	if err = answerPC.SetRemoteDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := answerPC.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(answer.SDP, "a=rtpmap:117 H264/90000") || !strings.Contains(answer.SDP, previewH264FMTP) {
		t.Fatalf("answer did not negotiate the encoder profile: %s", answer.SDP)
	}
	if strings.Contains(answer.SDP, "VP8/90000") {
		t.Fatalf("answer advertised an unsupported encoded payload: %s", answer.SDP)
	}
}

// Phase 2 live preview broker tests. A real Host IPC client serves the App's
// preview methods the way the Swift engine does; the broker's trust gate,
// capability binding and lifecycle are exercised over the live socket.

// registerPreviewHandlers serves computer.preview_* on the engineApp client.
func (a *engineApp) registerPreviewHandlers(t *testing.T, control *atomic.Bool) {
	t.Helper()
	if a.previewStarted == nil {
		a.previewStarted = map[string]bool{}
	}
	a.client.Handle(hostipc.MethodComputerPreviewStart, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		var p hostipc.ComputerPreviewStartParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if _, ok := a.sessions[p.ComputerSessionID]; !ok {
			return nil, hostipc.NewError(-32602, "unknown_session", "no such engine session")
		}
		if a.previewStarted[p.ComputerSessionID] {
			return nil, hostipc.NewError(-32602, "invalid_params", "preview already started")
		}
		a.previewStarted[p.ComputerSessionID] = true
		a.calls.Add(1)
		return hostipc.ComputerPreviewStartResult{
			ComputerSessionID: p.ComputerSessionID, Width: 1280, Height: 800, FPS: 12,
			VideoCodec: "H264", Control: p.Control, DisplayID: "1",
		}, nil
	})
	a.client.Handle(hostipc.MethodComputerPreviewEvent, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		var p hostipc.ComputerPreviewEventParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		a.calls.Add(1)
		switch p.Op {
		case "takeover":
			return hostipc.ComputerPreviewEventResult{ComputerSessionID: p.ComputerSessionID, Accepted: true, Controller: "human", ControllerChannel: "remote", ControllerEpoch: 2}, nil
		case "pause":
			return hostipc.ComputerPreviewEventResult{ComputerSessionID: p.ComputerSessionID, Accepted: true, Controller: "none", ControllerChannel: "", ControllerEpoch: 1}, nil
		case "link_lost":
			return hostipc.ComputerPreviewEventResult{ComputerSessionID: p.ComputerSessionID, Accepted: true, Controller: "none", ControllerEpoch: 3}, nil
		default:
			return hostipc.ComputerPreviewEventResult{ComputerSessionID: p.ComputerSessionID, Accepted: false, Reason: "not_active"}, nil
		}
	})
	a.client.Handle(hostipc.MethodComputerPreviewStop, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		var p hostipc.ComputerPreviewStopParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		a.previewStarted[p.ComputerSessionID] = false
		a.calls.Add(1)
		return hostipc.ComputerPreviewStopResult{ComputerSessionID: p.ComputerSessionID, Stopped: true}, nil
	})
	_ = control
}

func TestPreviewStartFailsClosedWithoutGrant(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_pv_gate"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	app := newEngineApp(t, d)
	app.registerPreviewHandlers(t, &atomic.Bool{})

	if _, _, err := d.preview.startPreview(context.Background(), CallerLocalMCP, "cmp_none", false); err == nil || !strings.Contains(err.Error(), "session_not_owned") {
		// No durable session: ownership refuses first.
		t.Fatalf("unknown session must fail closed: %v", err)
	}
	// A computer session without persistent Desktop Access cannot start, and
	// no temporary approval is created as a fallback.
	if _, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_gate", "main", false, nil, "idem-pv-1"); cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "desktop_access_not_granted" {
		t.Fatalf("start without Desktop Access must fail closed: %+v", cerr)
	}
	if _, gerr := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: CallerLocalMCP, CanInput: false, Displays: []string{"main"},
		ConfirmAccess: true,
	}); gerr != nil {
		t.Fatalf("grant: %v", gerr)
	}
	result, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_gate", "main", false, nil, "idem-pv-1")
	if cerr != nil {
		t.Fatalf("start with observe-only grant: %v", cerr)
	}
	// Control preview over an observe-only grant must be scope-denied.
	_, capability, err := d.preview.startPreview(context.Background(), CallerLocalMCP, result.ComputerSessionID, true)
	if err == nil {
		t.Fatalf("control preview over an observe-only grant must be refused, got capability %q", capability)
	}
	if !strings.Contains(err.Error(), "native_computer_scope_denied") {
		t.Fatalf("unexpected refusal: %+v", err)
	}
	// Observe preview under the same grant starts and mints a capability.
	out, capability, err := d.preview.startPreview(context.Background(), CallerLocalMCP, result.ComputerSessionID, false)
	if err != nil {
		t.Fatalf("observe preview: %v", err)
	}
	if capability == "" || out.Control {
		t.Fatalf("bootstrap: %+v cap=%q", out, capability)
	}
}

func TestPreviewCapabilityBindingAndLifecycle(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_pv_live"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	app := newEngineApp(t, d)
	app.registerPreviewHandlers(t, &atomic.Bool{})

	if _, gerr := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: CallerLocalMCP, CanInput: true, Displays: []string{"main"},
		ConfirmAccess: true, ConfirmInput: true,
	}); gerr != nil {
		t.Fatalf("grant: %v", gerr)
	}
	if _, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_live", "main", true, nil, "idem-pv-2"); cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	result, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_live", "main", true, nil, "idem-pv-2")
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	cmp := result.ComputerSessionID

	out, capability, err := d.preview.startPreview(context.Background(), CallerLocalMCP, cmp, true)
	if err != nil {
		t.Fatalf("startPreview: %v", err)
	}
	if capability == "" || out.Stream.VideoCodec != "H264" || !out.Control || out.State == "" || out.ControllerEpoch != result.ControllerEpoch {
		t.Fatalf("bootstrap: %+v cap=%q", out, capability)
	}

	// A second preview on the same session fails without stopping the original
	// stream: an explicit engine refusal is not a transport-ambiguous start.
	callsBeforeDuplicate := app.calls.Load()
	if _, _, err := d.preview.startPreview(context.Background(), CallerLocalMCP, cmp, true); err == nil {
		t.Fatal("second preview_start on the same engine session must be refused by the engine")
	}
	if calls := app.calls.Load(); calls != callsBeforeDuplicate {
		t.Fatalf("explicit duplicate refusal must not issue preview_stop: calls %d -> %d", callsBeforeDuplicate, calls)
	}

	// Wrong capability is refused.
	if _, err := d.preview.authorize("not-the-capability", "nonce-a", true); err == nil {
		t.Fatal("wrong capability must be refused")
	}
	// First use binds the nonce.
	if _, err := d.preview.authorize(capability, "nonce-a", true); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	// A different nonce on the same capability is refused.
	if _, err := d.preview.authorize(capability, "nonce-b", true); err == nil {
		t.Fatal("nonce mismatch must be refused")
	}

	// stop closes the session; further authorization is refused.
	if _, err := d.preview.stop(previewAuthInput{Capability: capability, Nonce: "nonce-a"}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if _, err := d.preview.authorize(capability, "nonce-a", true); err == nil {
		t.Fatal("closed session must refuse authorization")
	}
}

func TestPreviewExpirySweepsStaleSessions(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_pv_exp"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	app := newEngineApp(t, d)
	app.registerPreviewHandlers(t, &atomic.Bool{})

	if _, gerr := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: CallerLocalMCP, CanInput: true, Displays: []string{"main"},
		ConfirmAccess: true, ConfirmInput: true,
	}); gerr != nil {
		t.Fatalf("grant: %v", gerr)
	}
	if _, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_exp", "main", true, nil, "idem-pv-3"); cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	result, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_exp", "main", true, nil, "idem-pv-3")
	if cerr != nil {
		t.Fatalf("start: %v", cerr)
	}
	_, capability, err := d.preview.startPreview(context.Background(), CallerLocalMCP, result.ComputerSessionID, false)
	if err != nil {
		t.Fatalf("startPreview: %v", err)
	}
	// Force expiry; authorization must then fail, sweep the broker entry and
	// close the session's lifecycle signal. The broker attempts App cleanup
	// whenever the engine connection is still current; connection loss itself
	// independently releases App-owned capture.
	var expiredSession *previewSession
	d.preview.mu.Lock()
	for _, s := range d.preview.sessions {
		expiredSession = s
		s.mu.Lock()
		s.expires = time.Now().Add(-time.Minute)
		s.mu.Unlock()
	}
	d.preview.mu.Unlock()
	if _, err := d.preview.authorize(capability, "n1", true); err == nil {
		t.Fatal("expired capability must be refused")
	}
	d.preview.mu.Lock()
	remaining := len(d.preview.sessions)
	d.preview.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expired session must be swept, %d remain", remaining)
	}
	if expiredSession == nil {
		t.Fatal("expected a live preview session before expiry")
	}
	select {
	case <-expiredSession.done:
	default:
		t.Fatal("expired session lifecycle was not closed")
	}
}

// The previous widget capability is revoked when a different device explicitly
// accepts a view-only handoff. New nonce binding still applies.
func TestPreviewViewOnlyHandoffAndNonceProtection(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_pv_handoff"))
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	app := newEngineApp(t, d)
	app.registerPreviewHandlers(t, &atomic.Bool{})
	if _, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: CallerLocalMCP, CanInput: false, Displays: []string{"main"}, ConfirmAccess: true,
	}); err != nil {
		t.Fatal(err)
	}
	session, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_pv_handoff", "main", false, nil, "pv-handoff-start")
	if cerr != nil {
		t.Fatal(cerr)
	}
	out, first, err := d.preview.startPreview(context.Background(), CallerLocalMCP, session.ComputerSessionID, false)
	if err != nil || first == "" || out.Control {
		t.Fatalf("first preview: out=%+v err=%v", out, err)
	}
	if _, _, err := d.preview.handoffPreview(context.Background(), CallerRemoteAI, first); err == nil || !strings.Contains(err.Error(), "preview_handoff_denied") {
		t.Fatalf("foreign identity must not transfer: %v", err)
	}
	if !app.previewStarted[session.ComputerSessionID] {
		t.Fatal("foreign caller modified original preview")
	}
	secondOut, second, err := d.preview.handoffPreview(context.Background(), CallerLocalMCP, first)
	if err != nil || second == first || second == "" || secondOut.Control || !app.previewStarted[session.ComputerSessionID] {
		t.Fatalf("handoff failed or widened authority: %+v err=%v", secondOut, err)
	}
	if _, _, err := d.preview.handoffPreview(context.Background(), CallerLocalMCP, first); err == nil {
		t.Fatal("revoked first capability could transfer again")
	}
	if _, err := d.preview.authorize(second, "widget-mobile-a", true); err != nil {
		t.Fatal(err)
	}
	if _, err := d.preview.authorize(second, "widget-mobile-b", true); err == nil || !strings.Contains(err.Error(), "preview_nonce_mismatch") {
		t.Fatalf("nonce replay was not refused: %v", err)
	}
	if _, err := d.preview.stop(previewAuthInput{Capability: second, Nonce: "widget-mobile-a"}); err != nil {
		t.Fatalf("view-only preview should stop independently of data channel: %v", err)
	}
	record, cerr := d.statusComputer(CallerLocalMCP, session.ComputerSessionID)
	if cerr != nil || record.State == "closed" {
		t.Fatalf("closing a preview must not close ComputerSession: %+v err=%v", record, cerr)
	}
}

package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// Live preview broker (architecture §12, roadmap Phase 2).
//
// The daemon owns the WebRTC TRANSPORT only (pion peer, signaling exchange
// through UI-only MCP tools); the App owns capture, VideoToolbox encoding and
// the arbiter. Encoded samples are pulled from the App through the existing
// Host IPC request+attachment path; remote-human control and input events
// arrive on the preview data channel and are forwarded into the App arbiter
// as computer.preview_event. The daemon never captures pixels, never injects
// input and never widens policy: preview admission requires a durable
// ComputerSession plus the same native Computer trust as observe/input, and
// the capability is delivered only in tool-result _meta.
//
// Invariants (roadmap exit):
//   - human and agent never inject concurrently: remote input is admitted
//     only while the arbiter holds controller = human(remote);
//   - losing the remote link sets controller = none, never agent;
//   - preview failure never changes ComputerSession model control.

const previewCapabilityPrefix = "pv_"
const previewCapabilityTTL = 10 * time.Minute
const previewSessionTTL = 30 * time.Minute
const previewMaxSessions = 4
const previewSDPBound = 64 << 10
const previewGatherTimeout = 15 * time.Second
const previewH264FMTP = "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=4d001f"
const previewFramePollMS = 200

func newPreviewPeerConnection(configuration webrtc.Configuration) (*webrtc.PeerConnection, error) {
	feedback := []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"}}
	mediaEngine := &webrtc.MediaEngine{}
	if err := mediaEngine.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: previewH264FMTP, RTCPFeedback: feedback,
		},
		PayloadType: 117,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}
	registry := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(mediaEngine, registry); err != nil {
		return nil, err
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(mediaEngine), webrtc.WithInterceptorRegistry(registry))
	return api.NewPeerConnection(configuration)
}

func rerrSafe(e *computerError) string {
	if e == nil {
		return ""
	}
	return e.Reason
}

type previewSession struct {
	id                string // capability id
	cmp               string
	caller            CallerClass
	control           bool
	capHash           [32]byte
	ice               previewICEConfig
	nonce             string
	widgetID          string
	expires           time.Time
	used              bool
	linked            bool
	mu                sync.Mutex
	done              chan struct{}
	pc                *webrtc.PeerConnection
	track             *webrtc.TrackLocalStaticSample
	channel           *webrtc.DataChannel
	pumpCancel        context.CancelFunc
	frames            int64
	bytes             int64
	fps               float64
	captureState      string
	lastCompleteAgeMS int64
	captureUpdatedAt  time.Time
	gatherMS          int64
	candidates        int64
	relayICE          int64
	udpICE            int64
	tcpICE            int64
	iceState          string
	connState         string
	stopped           bool
}

type previewBroker struct {
	d        *Daemon
	ice      previewICEConfig
	mu       sync.Mutex
	sessions map[string]*previewSession
}

func newPreviewBroker(d *Daemon, ice previewICEConfig) *previewBroker {
	return &previewBroker{d: d, ice: ice, sessions: map[string]*previewSession{}}
}

type previewBootstrapOutput struct {
	ComputerSessionID string `json:"computer_session_id"`
	View              bool   `json:"view"`
	Control           bool   `json:"control"`
	State             string `json:"state"`
	Controller        string `json:"controller"`
	ControllerEpoch   int64  `json:"controller_epoch"`
	Stream            struct {
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		FPS        int    `json:"fps"`
		VideoCodec string `json:"video_codec"`
		DisplayID  string `json:"display_id,omitempty"`
	} `json:"stream"`
	ExpiresAt string `json:"expires_at"`
	ice       previewICEConfig
}

func previewError(category, reason, detail string) *computerError {
	return computerErr(category, reason, detail)
}

// mintPreviewCapability hashes the raw secret; the raw value is returned to
// the widget only through tool-result _meta and never stored.
func mintPreviewCapability() (raw string, id string, hash [32]byte, err error) {
	var buf [32]byte
	if _, err = rand.Read(buf[:]); err != nil {
		return "", "", hash, err
	}
	raw = hex.EncodeToString(buf[:])
	id = previewCapabilityPrefix + hex.EncodeToString(buf[:8])
	hash = sha256.Sum256([]byte(raw))
	return raw, id, hash, nil
}

// startPreview is the preview_view entry: durable ownership + native trust +
// engine preview_start, then a bounded capability minted into _meta.
func (b *previewBroker) startPreview(ctx context.Context, class CallerClass, computerSessionID string, control bool) (previewBootstrapOutput, string, error) {
	if strings.TrimSpace(computerSessionID) == "" {
		return previewBootstrapOutput{}, "", previewError("invalid_state", "invalid_params", "computer_session_id is required")
	}
	record, cerr := b.d.statusComputer(class, computerSessionID)
	if cerr != nil {
		return previewBootstrapOutput{}, "", cerr
	}
	if record.State == "closed" || record.State == "failed" {
		return previewBootstrapOutput{}, "", previewError("invalid_state", "session_terminal", "session is "+record.State)
	}
	display := strings.TrimPrefix(record.Target, "display:")
	verb := verbComputerObserve
	if control {
		verb = verbComputerInput
	}
	_, release, authErr := b.d.computerAuthorization(class, verb, display)
	if authErr != nil {
		return previewBootstrapOutput{}, "", authErr
	}
	defer release()
	conn := b.d.engineConn()
	if conn == nil {
		return previewBootstrapOutput{}, "", previewError("unavailable", "engine_unavailable", "no engine connection")
	}
	if control && !record.CanInput {
		return previewBootstrapOutput{}, "", previewError("permission_denied", "native_computer_scope_denied", "the computer session is observe-only")
	}
	raw, id, hash, err := mintPreviewCapability()
	if err != nil {
		return previewBootstrapOutput{}, "", previewError("unavailable", "capability_mint_failed", err.Error())
	}
	now := time.Now()
	ice, err := b.ice.mint(now)
	if err != nil {
		return previewBootstrapOutput{}, "", previewError("unavailable", "ice_credential_mint_failed", "preview relay credential could not be minted")
	}
	session := &previewSession{
		id: id, cmp: computerSessionID, caller: class, control: control, ice: ice,
		capHash: hash, expires: now.Add(previewCapabilityTTL), done: make(chan struct{}),
	}
	// Reserve capacity before asking the App to start capture. Otherwise
	// concurrent preview_view calls can all start encoders and only discover
	// the capacity limit after the privileged resource already exists.
	b.mu.Lock()
	if len(b.sessions) >= previewMaxSessions {
		b.mu.Unlock()
		return previewBootstrapOutput{}, "", previewError("invalid_state", "preview_capacity", "too many live preview sessions")
	}
	b.sessions[id] = session
	b.mu.Unlock()

	var startResult hostipc.ComputerPreviewStartResult
	if rerr := b.d.engineRequest(ctx, conn, hostipc.MethodComputerPreviewStart, hostipc.ComputerPreviewStartParams{
		ComputerSessionID: computerSessionID,
		TargetID:          display,
		Control:           control,
	}, &startResult); rerr != nil {
		// Transport-level failures are ambiguous: the App may have started
		// capture before the response was lost, so send an idempotent stop.
		// Explicit invalid/scope refusals prove no new stream was created and
		// must not stop an already-running preview for the same ComputerSession.
		b.close(session.id, rerr.Category == "unavailable")
		return previewBootstrapOutput{}, "", rerr
	}
	go b.watchExpiry(session)
	out := previewBootstrapOutput{
		ComputerSessionID: computerSessionID,
		View:              true,
		Control:           control,
		ExpiresAt:         session.expires.UTC().Format(time.RFC3339),
		State:             record.State,
		Controller:        record.ControllerKind,
		ControllerEpoch:   record.ControllerEpoch,
		ice:               ice,
	}
	out.Stream.Width = startResult.Width
	out.Stream.Height = startResult.Height
	out.Stream.FPS = startResult.FPS
	out.Stream.VideoCodec = startResult.VideoCodec
	out.Stream.DisplayID = startResult.DisplayID
	return out, raw, nil
}

func (b *previewBroker) watchExpiry(session *previewSession) {
	for {
		session.mu.Lock()
		if session.stopped {
			session.mu.Unlock()
			return
		}
		wait := time.Until(session.expires)
		done := session.done
		session.mu.Unlock()
		if wait <= 0 {
			b.close(session.id, true)
			return
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
			// The signaling path may have extended the deadline from the
			// bootstrap capability TTL to the linked-session TTL.
			continue
		case <-done:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		}
	}
}

type previewSignalInput struct {
	Capability string `json:"capability"`
	SDP        string `json:"sdp"`
	Nonce      string `json:"nonce"`
}

func (b *previewBroker) authorize(raw string, nonce string, bind bool) (*previewSession, error) {
	if raw == "" || len(raw) > 256 || nonce == "" || len(nonce) > 256 {
		return nil, errors.New("preview_capability_invalid")
	}
	hash := sha256.Sum256([]byte(raw))
	b.mu.Lock()
	var session *previewSession
	for _, candidate := range b.sessions {
		if candidate.capHash == hash {
			session = candidate
			break
		}
	}
	b.mu.Unlock()
	if session == nil {
		return nil, errors.New("preview_capability_invalid")
	}
	session.mu.Lock()
	if time.Now().After(session.expires) {
		session.mu.Unlock()
		b.close(session.id, true)
		return nil, errors.New("preview_capability_expired")
	}
	defer session.mu.Unlock()
	if bind && session.nonce == "" {
		session.nonce = nonce
	} else if session.nonce != "" && session.nonce != nonce {
		return nil, errors.New("preview_nonce_mismatch")
	}
	if session.stopped {
		return nil, errors.New("preview_session_closed")
	}
	return session, nil
}

// signalPreview is the preview_signal exchange: one offer, complete ICE, the
// answer returns only in _meta.
func (b *previewBroker) signalPreview(ctx context.Context, in previewSignalInput, widgetID string) (string, string, error) {
	if len(in.SDP) == 0 || len(in.SDP) > previewSDPBound {
		return "", "", previewError("invalid_state", "offer_bounds", "SDP length rejected")
	}
	session, err := b.authorize(in.Capability, in.Nonce, true)
	if err != nil {
		return "", "", previewError("permission_denied", err.Error(), "preview capability was refused")
	}
	session.mu.Lock()
	if session.used {
		session.mu.Unlock()
		return "", "", previewError("invalid_state", "offer_replay", "one offer per capability")
	}
	session.used = true
	session.widgetID = widgetID
	session.mu.Unlock()

	pc, err := newPreviewPeerConnection(session.ice.native())
	if err != nil {
		b.close(session.id, true)
		return "", "", previewError("unavailable", "peer_init", "peer initialization failed")
	}
	videoTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{
			MimeType: webrtc.MimeTypeH264, ClockRate: 90000, SDPFmtpLine: previewH264FMTP,
			RTCPFeedback: []webrtc.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "ccm", Parameter: "fir"}},
		},
		"video", "codebridge",
	)
	if err != nil {
		_ = pc.Close()
		b.close(session.id, true)
		return "", "", previewError("unavailable", "track_init", "video track failed")
	}
	if _, rtpErr := pc.AddTrack(videoTrack); rtpErr != nil {
		_ = pc.Close()
		b.close(session.id, true)
		return "", "", previewError("unavailable", "track_add", "video track add failed")
	}
	session.mu.Lock()
	session.pc = pc
	session.track = videoTrack
	session.mu.Unlock()
	// The WIDGET creates the "control" channel (it is the offerer); we
	// receive it with OnDataChannel. Creating our own would negotiate a
	// second stream whose messages nobody reads.
	pc.OnDataChannel(func(channel *webrtc.DataChannel) {
		if channel.Label() != "control" {
			_ = channel.Close()
			return
		}
		session.mu.Lock()
		if session.channel == nil {
			session.channel = channel
		}
		session.mu.Unlock()
		b.routeControlChannel(session, channel)
	})

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		session.mu.Lock()
		session.iceState = state.String()
		session.mu.Unlock()
	})
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		session.mu.Lock()
		session.connState = state.String()
		start := state == webrtc.PeerConnectionStateConnected && session.pumpCancel == nil && !session.stopped
		release := state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateDisconnected || state == webrtc.PeerConnectionStateClosed
		session.mu.Unlock()
		if start {
			b.startFramePump(session)
		}
		if release {
			b.linkLost(session)
		}
	})
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: in.SDP}); err != nil {
		b.close(session.id, true)
		return "", "", previewError("invalid_state", "offer_rejected", "the engine refused the offer")
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		b.close(session.id, true)
		return "", "", previewError("unavailable", "answer_failed", "answer creation failed")
	}
	gatherStarted := time.Now()
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(answer); err != nil {
		b.close(session.id, true)
		return "", "", previewError("unavailable", "local_description", "local description failed")
	}
	select {
	case <-gathered:
	case <-ctx.Done():
		b.close(session.id, true)
		return "", "", previewError("unavailable", "gather_timeout", "ICE gathering timed out")
	case <-time.After(previewGatherTimeout):
		b.close(session.id, true)
		return "", "", previewError("unavailable", "gather_timeout", "ICE gathering timed out")
	}
	local := pc.LocalDescription()
	if local == nil || len(local.SDP) > previewSDPBound {
		b.close(session.id, true)
		return "", "", previewError("unavailable", "answer_bounds", "answer rejected")
	}
	total, relay, udp, tcp := previewCandidateCounts(local.SDP)
	gatherMS := time.Since(gatherStarted).Milliseconds()
	b.d.log.Info("preview ICE gathering completed",
		"computer_session_id", session.cmp, "duration_ms", gatherMS,
		"candidates", total, "relay_candidates", relay,
		"udp_candidates", udp, "tcp_candidates", tcp)
	session.mu.Lock()
	session.gatherMS = gatherMS
	session.candidates = total
	session.relayICE = relay
	session.udpICE = udp
	session.tcpICE = tcp
	session.mu.Unlock()
	session.mu.Lock()
	if session.stopped {
		session.mu.Unlock()
		b.close(session.id, true)
		return "", "", previewError("unavailable", "preview_session_closed", "preview closed during signaling")
	}
	session.linked = true
	session.expires = time.Now().Add(previewSessionTTL)
	session.mu.Unlock()
	b.d.log.Info("preview signal accepted", "computer_session_id", session.cmp, "control", session.control)
	return local.SDP, session.id, nil
}

// handoffPreview explicitly transfers an existing *view-only* preview to a
// different widget instance. The old capability is revoked, its peer and
// stream are stopped, and startPreview rechecks durable owner/delegation before
// minting a fresh one. This is a handoff, never a nonce-check bypass or a
// second simultaneous connection using the same bearer token.
func (b *previewBroker) handoffPreview(ctx context.Context, class CallerClass, raw string) (previewBootstrapOutput, string, error) {
	if raw == "" || len(raw) > 256 {
		return previewBootstrapOutput{}, "", previewError("permission_denied", "preview_capability_invalid", "missing or invalid preview capability")
	}
	hash := sha256.Sum256([]byte(raw))
	b.mu.Lock()
	var session *previewSession
	for _, candidate := range b.sessions {
		if candidate.capHash == hash {
			session = candidate
			break
		}
	}
	b.mu.Unlock()
	if session == nil {
		return previewBootstrapOutput{}, "", previewError("permission_denied", "preview_capability_invalid", "preview is unavailable or already transferred")
	}
	session.mu.Lock()
	allowed := !session.stopped && time.Now().Before(session.expires) && session.caller == class
	control := session.control
	cmp := session.cmp
	session.mu.Unlock()
	if !allowed {
		return previewBootstrapOutput{}, "", previewError("permission_denied", "preview_handoff_denied", "preview session is not available to this caller")
	}
	if control {
		return previewBootstrapOutput{}, "", previewError("permission_denied", "preview_handoff_control_forbidden", "a control-enabled preview must be explicitly reauthorized")
	}
	// Closing a preview never closes the owning ComputerSession or grants input.
	b.close(session.id, true)
	return b.startPreview(ctx, class, cmp, false)
}

// routeControlChannel maps data-channel messages onto engine arbiter events
// and returns the sanitized outcome to the widget.
func (b *previewBroker) routeControlChannel(session *previewSession, channel *webrtc.DataChannel) {
	channel.OnMessage(func(msg webrtc.DataChannelMessage) {
		if !msg.IsString {
			return
		}
		b.forwardControlEvent(session, string(msg.Data), channel)
	})
}

type previewControlMessage struct {
	Op     string                  `json:"op"`
	Action *hostipc.ComputerAction `json:"action,omitempty"`
}

func (b *previewBroker) forwardControlEvent(session *previewSession, raw string, channel *webrtc.DataChannel) {
	var in previewControlMessage
	if err := json.Unmarshal([]byte(raw), &in); err != nil || in.Op == "" {
		_ = channel.SendText(`{"accepted":false,"reason":"invalid_params"}`)
		return
	}
	conn := b.d.engineConn()
	if conn == nil {
		_ = channel.SendText(`{"accepted":false,"reason":"engine_unavailable"}`)
		return
	}
	switch in.Op {
	case "pause", "takeover", "resume_agent", "stop", "input", "link_lost":
	default:
		_ = channel.SendText(`{"accepted":false,"reason":"invalid_params"}`)
		return
	}
	if (in.Op == "takeover" || in.Op == "resume_agent" || in.Op == "input" || in.Op == "stop") && !session.control {
		_ = channel.SendText(`{"accepted":false,"reason":"preview_view_only"}`)
		return
	}
	if in.Op == "input" && in.Action != nil && !computerActionKindAllowed(in.Action.Kind) {
		_ = channel.SendText(`{"accepted":false,"reason":"unsupported_action_kind"}`)
		return
	}
	record, ownershipErr := b.d.statusComputer(session.caller, session.cmp)
	if ownershipErr != nil || record.State == "closed" || record.State == "failed" {
		_ = channel.SendText(`{"accepted":false,"reason":"session_not_owned_or_terminal"}`)
		return
	}
	verb := verbComputerObserve
	if session.control {
		verb = verbComputerInput
	}
	_, release, authErr := b.d.computerAuthorization(session.caller, verb, strings.TrimPrefix(record.Target, "display:"))
	if authErr != nil {
		_ = channel.SendText(fmt.Sprintf(`{"accepted":false,"reason":%q}`, authErr.Reason))
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), computerRequestTimeout)
	defer cancel()
	var result hostipc.ComputerPreviewEventResult
	if rerr := b.d.engineRequest(ctx, conn, hostipc.MethodComputerPreviewEvent, hostipc.ComputerPreviewEventParams{
		ComputerSessionID: session.cmp,
		Op:                in.Op,
		Action:            in.Action,
	}, &result); rerr != nil {
		_ = channel.SendText(fmt.Sprintf(`{"accepted":false,"reason":%q}`, rerr.Reason))
		return
	}
	payload := fmt.Sprintf(`{"accepted":%v,"reason":%q,"controller":%q,"controller_channel":%q,"controller_epoch":%d}`,
		result.Accepted, result.Reason, result.Controller, result.ControllerChannel, result.ControllerEpoch)
	_ = channel.SendText(payload)
	if in.Op == "stop" {
		b.close(session.id, true)
	}
}

// startFramePump pulls encoded samples from the App and feeds the track.
func (b *previewBroker) startFramePump(session *previewSession) {
	ctx, cancel := context.WithCancel(context.Background())
	session.mu.Lock()
	if session.pumpCancel != nil || session.stopped {
		session.mu.Unlock()
		cancel()
		return
	}
	session.pumpCancel = cancel
	session.mu.Unlock()
	go func() {
		defer cancel()
		started := time.Now()
		var lastTimestamp int64
		for {
			if ctx.Err() != nil {
				return
			}
			session.mu.Lock()
			pc, track := session.pc, session.track
			stopped := session.stopped
			session.mu.Unlock()
			if stopped || pc == nil || track == nil || pc.ConnectionState() == webrtc.PeerConnectionStateFailed {
				return
			}
			conn := b.d.engineConn()
			if conn == nil {
				return
			}
			rctx, rcancel := context.WithTimeout(ctx, computerRequestTimeout)
			var frame hostipc.ComputerPreviewFrameResult
			attachment, rerr := b.d.engineRequestWithAttachment(rctx, conn, hostipc.MethodComputerPreviewFrame, hostipc.ComputerPreviewFrameParams{
				ComputerSessionID: session.cmp,
				WaitMS:            previewFramePollMS,
			}, &frame)
			requestDone := rctx.Err()
			rcancel()
			if rerr != nil {
				if ctx.Err() == nil && requestDone == nil {
					b.d.log.Warn("preview frame pump: engine request failed", "computer_session_id", session.cmp, "reason", rerr.Reason)
					return
				}
				continue
			}
			session.mu.Lock()
			session.captureState = frame.CaptureState
			session.lastCompleteAgeMS = frame.LastCompleteAgeMS
			session.captureUpdatedAt = time.Now()
			session.mu.Unlock()
			if frame.AttachmentID == "" {
				continue
			}
			if attachment == nil || attachment.ID != frame.AttachmentID {
				b.d.log.Warn("preview frame pump: attachment missing", "computer_session_id", session.cmp)
				return
			}
			sample := attachment.Data
			duration := 33 * time.Millisecond
			if frame.TimestampUS > lastTimestamp {
				if d := time.Microsecond * time.Duration(frame.TimestampUS-lastTimestamp); d > 0 && d <= time.Second {
					duration = d
				}
			}
			lastTimestamp = frame.TimestampUS
			if err := track.WriteSample(media.Sample{Data: sample, Duration: duration}); err != nil {
				b.d.log.Warn("preview frame pump: write sample failed", "computer_session_id", session.cmp, "error", err.Error())
				return
			}
			session.mu.Lock()
			session.frames++
			session.bytes += int64(len(sample))
			elapsed := time.Since(started).Seconds()
			if elapsed > 0.5 {
				session.fps = float64(session.frames) / elapsed
			}
			session.mu.Unlock()
		}
	}()
}

// linkLost notifies the engine (controller = none, never agent) and closes.
func (b *previewBroker) linkLost(session *previewSession) {
	session.mu.Lock()
	if session.stopped {
		session.mu.Unlock()
		return
	}
	session.stopped = true
	close(session.done)
	cancel := session.pumpCancel
	session.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if conn := b.d.engineConn(); conn != nil {
		ctx, cancelCtx := context.WithTimeout(context.Background(), computerRequestTimeout)
		defer cancelCtx()
		var result hostipc.ComputerPreviewEventResult
		_ = b.d.engineRequest(ctx, conn, hostipc.MethodComputerPreviewEvent, hostipc.ComputerPreviewEventParams{
			ComputerSessionID: session.cmp,
			Op:                "link_lost",
		}, &result)
		_ = b.d.engineRequest(ctx, conn, hostipc.MethodComputerPreviewStop, hostipc.ComputerPreviewStopParams{
			ComputerSessionID: session.cmp,
		}, nil)
	}
	b.mu.Lock()
	delete(b.sessions, session.id)
	b.mu.Unlock()
	if session.pc != nil {
		_ = session.pc.Close()
	}
}

// close tears the session down and stops the App-side stream.
func (b *previewBroker) close(id string, notifyEngine bool) {
	b.mu.Lock()
	session, ok := b.sessions[id]
	if ok {
		delete(b.sessions, id)
	}
	b.mu.Unlock()
	if !ok {
		return
	}
	session.mu.Lock()
	if !session.stopped {
		session.stopped = true
		close(session.done)
	}
	cancel := session.pumpCancel
	pc := session.pc
	session.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if pc != nil {
		_ = pc.Close()
	}
	if notifyEngine {
		if conn := b.d.engineConn(); conn != nil {
			ctx, cancelCtx := context.WithTimeout(context.Background(), computerRequestTimeout)
			defer cancelCtx()
			_ = b.d.engineRequest(ctx, conn, hostipc.MethodComputerPreviewStop, hostipc.ComputerPreviewStopParams{
				ComputerSessionID: session.cmp,
			}, nil)
		}
	}
}

func previewCandidateCounts(sdp string) (total, relay, udp, tcp int64) {
	for _, raw := range strings.Split(sdp, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "a=candidate:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		total++
		switch strings.ToLower(fields[2]) {
		case "udp":
			udp++
		case "tcp":
			tcp++
		}
		for i := 3; i+1 < len(fields); i++ {
			if fields[i] == "typ" && fields[i+1] == "relay" {
				relay++
				break
			}
		}
	}
	return total, relay, udp, tcp
}

func (b *previewBroker) stop(in previewAuthInput) (string, error) {
	session, err := b.authorize(in.Capability, in.Nonce, false)
	if err != nil {
		return "", err
	}
	b.close(session.id, true)
	return session.cmp, nil
}

type previewAuthInput struct {
	Capability string `json:"capability"`
	Nonce      string `json:"nonce"`
}

type previewStatusOutput struct {
	ComputerSessionID string  `json:"computer_session_id"`
	Connection        string  `json:"connection,omitempty"`
	ICE               string  `json:"ice,omitempty"`
	FramesSent        int64   `json:"frames_sent"`
	BytesSent         int64   `json:"bytes_sent"`
	FPS               float64 `json:"fps"`
	CaptureState      string  `json:"capture_state,omitempty"`
	LastCompleteAgeMS int64   `json:"last_complete_age_ms,omitempty"`
	CaptureUpdatedAt  string  `json:"capture_updated_at,omitempty"`
	GatherMS          int64   `json:"gather_ms"`
	Candidates        int64   `json:"candidates"`
	RelayCandidates   int64   `json:"relay_candidates"`
	UDPCandidates     int64   `json:"udp_candidates"`
	TCPCandidates     int64   `json:"tcp_candidates"`
}

func (b *previewBroker) status(in previewAuthInput) (previewStatusOutput, error) {
	session, err := b.authorize(in.Capability, in.Nonce, false)
	if err != nil {
		return previewStatusOutput{}, err
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	updatedAt := ""
	if !session.captureUpdatedAt.IsZero() {
		updatedAt = session.captureUpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	return previewStatusOutput{
		ComputerSessionID: session.cmp,
		Connection:        session.connState,
		ICE:               session.iceState,
		FramesSent:        session.frames,
		BytesSent:         session.bytes,
		FPS:               session.fps,
		CaptureState:      session.captureState,
		LastCompleteAgeMS: session.lastCompleteAgeMS,
		CaptureUpdatedAt:  updatedAt,
		GatherMS:          session.gatherMS,
		Candidates:        session.candidates,
		RelayCandidates:   session.relayICE,
		UDPCandidates:     session.udpICE,
		TCPCandidates:     session.tcpICE,
	}, nil
}

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pion/webrtc/v4"
)

// This standalone acceptance executable has no runtime store, grants or Computer APIs.
//
//go:embed widget.html
var widget string

const uri = "ui://codebridge/independent-peer.html"
const widgetSentinel = "codebridge-widget-sentinel"
const macSentinel = "codebridge-mac-sentinel"
const ackSentinel = "codebridge-widget-ack"

type pairSummary struct {
	LocalType  string `json:"local_type"`
	RemoteType string `json:"remote_type"`
	Protocol   string `json:"protocol"`
}
type report struct {
	PID              int            `json:"peer_pid"`
	ICE              string         `json:"ice_state"`
	Connection       string         `json:"connection_state"`
	DTLS             string         `json:"dtls_state"`
	ChannelOpen      bool           `json:"channel_open"`
	WidgetReceived   bool           `json:"widget_sentinel_received"`
	MacSent          bool           `json:"mac_sentinel_sent"`
	AckReceived      bool           `json:"widget_ack_received"`
	OfferCandidates  int            `json:"offer_candidates"`
	AnswerCandidates int            `json:"answer_candidates"`
	Pair             *pairSummary   `json:"selected_pair,omitempty"`
	OfferTypes       map[string]int `json:"offer_candidate_types"`
	AnswerTypes      map[string]int `json:"answer_candidate_types"`
	GatherMS         int64          `json:"gather_ms"`
}
type session struct {
	mu       sync.Mutex
	hash     [32]byte
	expires  time.Time
	widgetID string
	nonce    string
	used     bool
	pc       *webrtc.PeerConnection
	report   report
	timer    *time.Timer
}
type broker struct {
	mu         sync.Mutex
	sessions   map[string]*session
	ttl        time.Duration
	ice        iceConfig
	renderOnly bool
}
type input struct {
	ID         string `json:"probe_id"`
	Capability string `json:"capability"`
	Nonce      string `json:"widget_nonce"`
	SDP        string `json:"sdp,omitempty"`
}
type empty struct{}
type bootstrap struct {
	ID      string `json:"probe_id"`
	Expires string `json:"expires_at"`
	PID     int    `json:"peer_pid"`
}

func secret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("entropy unavailable")
	}
	return hex.EncodeToString(b)
}
func widgetID(req *mcp.CallToolRequest) string {
	v, _ := req.Params.GetMeta()["openai/widgetSessionId"].(string)
	return v
}
func (b *broker) create(wid string) (bootstrap, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.sessions) >= 4 {
		return bootstrap{}, "", errors.New("probe capacity reached")
	}
	id, capability := secret(), secret()
	s := &session{hash: sha256.Sum256([]byte(capability)), expires: time.Now().Add(b.ttl), widgetID: wid, report: report{PID: os.Getpid(), ICE: "new", Connection: "new", DTLS: "new"}}
	b.sessions[id] = s
	s.timer = time.AfterFunc(b.ttl, func() { b.remove(id) })
	return bootstrap{ID: id, Expires: s.expires.UTC().Format(time.RFC3339), PID: os.Getpid()}, capability, nil
}

// Lock order is broker then session. Authorization keeps the session locked through admission.
func (b *broker) authorize(in input, wid string, bind bool) (*session, error) {
	b.mu.Lock()
	s := b.sessions[in.ID]
	if s != nil {
		s.mu.Lock()
	}
	b.mu.Unlock()
	if s == nil {
		return nil, errors.New("probe authorization rejected")
	}
	hash := sha256.Sum256([]byte(in.Capability))
	if subtle.ConstantTimeCompare(hash[:], s.hash[:]) != 1 || !time.Now().Before(s.expires) || len(in.Nonce) < 16 || len(in.Nonce) > 128 || (s.widgetID != "" && s.widgetID != wid) || (s.nonce != "" && s.nonce != in.Nonce) {
		s.mu.Unlock()
		return nil, errors.New("probe authorization rejected")
	}
	if bind && s.nonce == "" {
		s.nonce = in.Nonce
		// Bootstrap may precede host Widget metadata. Fence the first admitted
		// exchange when it supplies an ID; absent-host sessions keep nonce binding.
		if s.widgetID == "" {
			s.widgetID = wid
		}
	}
	if !bind && s.nonce == "" {
		s.mu.Unlock()
		return nil, errors.New("probe not bound")
	}
	return s, nil
}
func (b *broker) remove(id string) {
	b.mu.Lock()
	s := b.sessions[id]
	delete(b.sessions, id)
	b.mu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
	}
	pc := s.pc
	s.pc = nil
	s.mu.Unlock()
	if pc != nil {
		_ = pc.Close()
	}
}
func (b *broker) closeAll() {
	b.mu.Lock()
	ids := make([]string, 0, len(b.sessions))
	for id := range b.sessions {
		ids = append(ids, id)
	}
	b.mu.Unlock()
	for _, id := range ids {
		b.remove(id)
	}
}
func candidates(sdp string) int { return strings.Count(sdp, "a=candidate:") }
func (b *broker) exchange(ctx context.Context, in input, wid string) (string, error) {
	if len(in.SDP) == 0 || len(in.SDP) > 65536 {
		return "", errors.New("offer bounds rejected")
	}
	s, err := b.authorize(in, wid, true)
	if err != nil {
		return "", err
	}
	if s.used {
		s.mu.Unlock()
		return "", errors.New("offer replay rejected")
	}
	s.used = true
	pc, err := webrtc.NewPeerConnection(b.ice.native())
	if err != nil {
		s.mu.Unlock()
		b.remove(in.ID)
		return "", errors.New("peer initialization failed")
	}
	s.pc = pc
	s.report.OfferCandidates = candidates(in.SDP)
	s.report.OfferTypes = candidateTypes(in.SDP)
	s.mu.Unlock()
	fail := func() (string, error) { b.remove(in.ID); return "", errors.New("peer exchange failed") }
	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) { s.mu.Lock(); s.report.ICE = state.String(); s.mu.Unlock() })
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		s.mu.Lock()
		s.report.Connection = state.String()
		s.mu.Unlock()
	})
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "independent-peer" {
			_ = dc.Close()
			return
		}
		dc.OnOpen(func() { s.mu.Lock(); s.report.ChannelOpen = true; s.mu.Unlock() })
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			if !msg.IsString {
				return
			}
			switch string(msg.Data) {
			case widgetSentinel:
				s.mu.Lock()
				s.report.WidgetReceived = true
				s.mu.Unlock()
				if dc.SendText(macSentinel) == nil {
					s.mu.Lock()
					s.report.MacSent = true
					s.mu.Unlock()
				}
			case ackSentinel:
				s.mu.Lock()
				s.report.AckReceived = true
				s.mu.Unlock()
			}
		})
	})
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: in.SDP}); err != nil {
		return fail()
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return fail()
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	gatherStart := time.Now()
	if err = pc.SetLocalDescription(answer); err != nil {
		return fail()
	}
	select {
	case <-gathered:
	case <-ctx.Done():
		return fail()
	case <-time.After(15 * time.Second):
		return fail()
	}
	local := pc.LocalDescription()
	if local == nil || len(local.SDP) > 65536 {
		return fail()
	}
	s.mu.Lock()
	s.report.AnswerCandidates = candidates(local.SDP)
	s.report.AnswerTypes = candidateTypes(local.SDP)
	s.report.GatherMS = time.Since(gatherStart).Milliseconds()
	s.mu.Unlock()
	return local.SDP, nil
}
func (b *broker) status(in input, wid string) (report, error) {
	s, err := b.authorize(in, wid, false)
	if err != nil {
		return report{}, err
	}
	r := s.report
	pc := s.pc
	s.mu.Unlock()
	if pc != nil && pc.SCTP() != nil && pc.SCTP().Transport() != nil {
		dtls := pc.SCTP().Transport()
		r.DTLS = dtls.State().String()
		if ice := dtls.ICETransport(); ice != nil {
			if pair, e := ice.GetSelectedCandidatePair(); e == nil && pair != nil {
				r.Pair = &pairSummary{LocalType: pair.Local.Typ.String(), RemoteType: pair.Remote.Typ.String(), Protocol: pair.Local.Protocol.String()}
			}
		}
	}
	return r, nil
}
func (b *broker) register(server *mcp.Server) {
	server.AddResource(&mcp.Resource{URI: uri, Name: "Independent Mac peer acceptance", MIMEType: "text/html;profile=mcp-app"}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "text/html;profile=mcp-app", Text: widget, Meta: mcp.Meta{"ui": map[string]any{"csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}}}}}}, nil
	})
	if b.renderOnly {
		mcp.AddTool(server, &mcp.Tool{Name: "phase2_peer_probe", Description: "Render the existing Widget for read-only host security inspection. No capabilities, peer sessions or WebRTC operations.", Meta: mcp.Meta{"ui": map[string]any{"resourceUri": uri}, "openai/outputTemplate": uri}}, func(context.Context, *mcp.CallToolRequest, empty) (*mcp.CallToolResult, empty, error) {
			return nil, empty{}, nil
		})
		return
	}
	mcp.AddTool(server, &mcp.Tool{Name: "phase2_peer_probe", Description: "Open a short-lived sentinel-only independent Mac peer acceptance widget. No grants or ComputerSession.", Meta: mcp.Meta{"ui": map[string]any{"resourceUri": uri}, "openai/outputTemplate": uri}}, func(_ context.Context, req *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, bootstrap, error) {
		out, cap, err := b.create(widgetID(req))
		return &mcp.CallToolResult{Meta: mcp.Meta{"peer_capability": cap, "peer_ice": b.ice}}, out, err
	})
	appMeta := mcp.Meta{"ui": map[string]any{"visibility": []string{"app"}}, "openai/widgetAccessible": true}
	mcp.AddTool(server, &mcp.Tool{Name: "phase2_peer_exchange", Description: "UI-only bounded offer/answer, complete ICE in SDP. Hidden answer only; no media authority.", Meta: appMeta}, func(ctx context.Context, req *mcp.CallToolRequest, in input) (*mcp.CallToolResult, empty, error) {
		answer, err := b.exchange(ctx, in, widgetID(req))
		if err != nil {
			return nil, empty{}, err
		}
		return &mcp.CallToolResult{Meta: mcp.Meta{"peer_answer": answer}}, empty{}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "phase2_peer_status", Description: "UI-only sanitized peer states and candidate types. Never returns addresses or SDP.", Meta: appMeta}, func(_ context.Context, req *mcp.CallToolRequest, in input) (*mcp.CallToolResult, report, error) {
		out, err := b.status(in, widgetID(req))
		return nil, out, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "phase2_peer_close", Description: "UI-only acceptance teardown.", Meta: appMeta}, func(_ context.Context, req *mcp.CallToolRequest, in input) (*mcp.CallToolResult, empty, error) {
		s, err := b.authorize(in, widgetID(req), false)
		if err != nil {
			return nil, empty{}, err
		}
		s.mu.Unlock()
		b.remove(in.ID)
		return nil, empty{}, nil
	})
}
func main() {
	socket := flag.String("socket", "", "private acceptance MCP socket")
	token := flag.String("token-file", "", "existing protected ingress token file; never a media capability")
	iceFile := flag.String("ice-config-file", "", "operator-supplied private ICE configuration; never logged")
	renderOnly := flag.Bool("host-security-only", false, "render existing Widget without capabilities, sessions or signaling tools")
	flag.Parse()
	if *socket == "" || *token == "" || !filepath.IsAbs(*socket) || !filepath.IsAbs(*token) {
		fmt.Fprintln(os.Stderr, "absolute private socket and token file required")
		os.Exit(2)
	}
	ice, err := loadICEConfig(*iceFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "private ICE configuration rejected")
		os.Exit(2)
	}
	listener, err := net.Listen("unix", *socket)
	if err != nil {
		fmt.Fprintln(os.Stderr, "acceptance socket unavailable")
		os.Exit(1)
	}
	defer os.Remove(*socket)
	defer listener.Close()
	if err = os.Chmod(*socket, 0600); err != nil {
		panic("socket mode failed")
	}
	b := &broker{sessions: map[string]*session{}, ttl: 5 * time.Minute, ice: ice, renderOnly: *renderOnly}
	defer b.closeAll()
	server := mcp.NewServer(&mcp.Implementation{Name: "CodeBridge independent peer acceptance", Version: "acceptance-only"}, nil)
	b.register(server)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	httpServer := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, e := os.ReadFile(*token)
		info, se := os.Stat(*token)
		expected := "Bearer " + strings.TrimSpace(string(raw))
		supplied := r.Header.Get("Authorization")
		if e != nil || se != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || len(raw) < 32 || subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) != 1 {
			http.Error(w, "Unauthorized", 401)
			return
		}
		if r.Host != "localhost" {
			http.Error(w, "Host rejected", 400)
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 96*1024)
		handler.ServeHTTP(w, r)
	})}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()
	fmt.Printf("acceptance peer ready pid=%d transport=unix store=none\n", os.Getpid())
	if err = httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "acceptance server stopped unexpectedly")
	}
}

package hostipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Phase 1 LOCAL engine wire tests: the daemon issues daemon -> app computer
// operation requests over a live connection, the app answers, and an observe
// result's image arrives as the binary attachment frame that follows the
// response. Ordering is response first, then the attachment frame (README
// §2); the server-side read loop stores it and the requesting goroutine
// reads it after Request returns.

// computerOpsServer is a server whose daemon->app handlers emulate the App
// engine. It exposes the accepted conns so tests can issue reverse requests.
type computerOpsServer struct {
	sock   string
	srv    *Server
	engine *appEngine
	connCh chan *Conn
}

func startComputerOpsServer(t *testing.T) *computerOpsServer {
	t.Helper()
	dir, err := os.MkdirTemp("", "cbops")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "ipc.sock")
	out := &computerOpsServer{connCh: make(chan *Conn, 4), engine: &appEngine{}}
	srv := NewServer(ServerOptions{
		SocketPath:     sock,
		Version:        "0.1.0-phase0",
		Protocol:       Protocol{Major: 1, Minor: 1},
		Capabilities:   []Capability{CapHost, CapNativeHostSmoke, CapComputerState, CapComputer},
		VerifyAppPeer:  func(pid int) error { return nil },
		HelloTimeout:   5 * time.Second,
		OnConnAccepted: func(c *Conn) { out.connCh <- c },
	})
	out.srv = srv
	out.sock = sock
	srv.Handle(MethodHealth, func(_ context.Context, _ *Conn, _ json.RawMessage) (any, *Error) {
		return map[string]any{"ok": true}, nil
	})
	ln, err := ListenUnix(sock)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return out
}

// appEngine answers the computer operation methods the way the App does,
// registered on a Client (the app side of the connection).
type appEngine struct{}

func (e *appEngine) register(c *Client) {
	c.Handle(MethodComputerOpenSession, func(ctx context.Context, params json.RawMessage) (any, *Error) {
		var p ComputerOpenSessionParams
		if err := DecodeParams(params, &p); err != nil {
			return nil, err
		}
		return ComputerSessionStateResult{ComputerSessionID: p.ComputerSessionID, State: "starting", Controller: "none"}, nil
	})
	c.Handle(MethodComputerObserve, func(ctx context.Context, params json.RawMessage) (any, *Error) {
		var p ComputerObserveParams
		if err := DecodeParams(params, &p); err != nil {
			return nil, err
		}
		image := []byte("PNGDATA-fake-frame")
		result := ComputerObserveResult{
			FrameID: "frame-1", AttachmentID: "att-1", Image: &ComputerImage{MIME: "image/png", Width: 4, Height: 4, Bytes: len(image)},
		}
		// The response is written by the server after this handler
		// returns, so the attachment must be sent after that write. The
		// server exposes a post-response hook for exactly this: the App's
		// client demux writes the response first, then the attachment.
		c.SendAfterResponse(func() error {
			return c.SendAttachment(AttachmentMeta{AttachmentID: "att-1", MIME: "image/png", Bytes: len(image)}, image)
		})
		return result, nil
	})
	c.Handle(MethodComputerAct, func(ctx context.Context, params json.RawMessage) (any, *Error) {
		var p ComputerActParams
		if err := DecodeParams(params, &p); err != nil {
			return nil, err
		}
		return ComputerActResult{Results: []ComputerActionResult{{Index: 0, Kind: "move", Accepted: true, EventsPosted: 1}}}, nil
	})
	c.Handle(MethodComputerControl, func(ctx context.Context, params json.RawMessage) (any, *Error) {
		var p ComputerControlParams
		if err := DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if p.Op == "resume_agent" && p.Actor != "human" {
			return nil, NewError(CodeInvalidParams, ComputerReasonHumanHold, "resume_agent requires a human actor")
		}
		return ComputerSessionStateResult{ComputerSessionID: p.ComputerSessionID, State: "active", Controller: "agent", ControllerEpoch: 1}, nil
	})
	c.Handle(MethodComputerCloseSession, func(ctx context.Context, params json.RawMessage) (any, *Error) {
		var p ComputerCloseSessionParams
		if err := DecodeParams(params, &p); err != nil {
			return nil, err
		}
		return ComputerSessionStateResult{ComputerSessionID: p.ComputerSessionID, State: "closed", Controller: "none", HumanHold: true}, nil
	})
}

func (s *computerOpsServer) awaitConn(t *testing.T) *Conn {
	t.Helper()
	select {
	case c := <-s.connCh:
		return c
	case <-time.After(3 * time.Second):
		t.Fatal("no app connection arrived")
		return nil
	}
}

func TestPreviewStartEncodesViewOnlyControl(t *testing.T) {
	wire, err := json.Marshal(ComputerPreviewStartParams{
		ComputerSessionID: "cmp_view", TargetID: "1", Control: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	control, present := decoded["control"]
	if !present || control != false {
		t.Fatalf("view-only control field = %#v, present=%v", control, present)
	}
}

func TestComputerOperationsRoundTrip(t *testing.T) {
	s := startComputerOpsServer(t)
	c, err := Dial(context.Background(), ClientOptions{
		SocketPath: s.sock, Role: RoleApp, AppVersion: "test",
		Protocol:     Protocol{Major: 1, Minor: 1},
		Capabilities: []Capability{CapComputerState, CapComputer},
		Timeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.Close() }()
	if got := c.Hello().Capabilities; len(got) == 0 {
		t.Fatalf("no capabilities granted: %+v", c.Hello())
	}
	s.engine.register(c)
	conn := s.awaitConn(t)

	// open_session
	var open ComputerSessionStateResult
	if err := conn.Request(context.Background(), MethodComputerOpenSession, ComputerOpenSessionParams{
		ComputerSessionID: "cmp_test1", SessionID: "ses_test1", TargetID: "main",
		Grants: ComputerGrant{Verbs: []string{"computer.observe", "computer.input"}, AppSelectors: []string{"*"}},
	}, &open); err != nil {
		t.Fatalf("open_session: %v", err)
	}
	if open.ComputerSessionID != "cmp_test1" || open.State != "starting" || open.Controller != "none" {
		t.Fatalf("open_session result: %+v", open)
	}

	// observe with attachment
	var frame ComputerObserveResult
	if err := conn.Request(context.Background(), MethodComputerObserve, ComputerObserveParams{ComputerSessionID: "cmp_test1"}, &frame); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if frame.FrameID != "frame-1" || frame.AttachmentID != "att-1" {
		t.Fatalf("observe result: %+v", frame)
	}
	deadline := time.Now().Add(2 * time.Second)
	var att *Attachment
	for att == nil && time.Now().Before(deadline) {
		att = conn.LatestAttachment()
		if att == nil {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if att == nil {
		t.Fatal("attachment never arrived")
	}
	if att.ID != "att-1" || att.MIMEType != "image/png" || string(att.Data) != "PNGDATA-fake-frame" {
		t.Fatalf("attachment: %+v", att)
	}

	// act
	var act ComputerActResult
	if err := conn.Request(context.Background(), MethodComputerAct, ComputerActParams{
		ComputerSessionID: "cmp_test1", FrameID: "frame-1",
		Actions: []ComputerAction{{Kind: "move", X: new(10.0), Y: new(10.0)}},
	}, &act); err != nil {
		t.Fatalf("act: %v", err)
	}
	if len(act.Results) != 1 || !act.Results[0].Accepted || act.Results[0].EventsPosted != 1 {
		t.Fatalf("act result: %+v", act)
	}

	// control: model-path resume is refused with the stable human_hold reason
	var ctrl ComputerSessionStateResult
	rerr := conn.Request(context.Background(), MethodComputerControl, ComputerControlParams{
		ComputerSessionID: "cmp_test1", Op: "resume_agent", Actor: "agent",
	}, &ctrl)
	if rerr == nil {
		t.Fatal("resume_agent from the model path must be refused")
	}
	if ErrorReason(rerr) != ComputerReasonHumanHold {
		t.Fatalf("refusal reason: %q", ErrorReason(rerr))
	}

	// close
	var closed ComputerSessionStateResult
	if err := conn.Request(context.Background(), MethodComputerCloseSession, ComputerCloseSessionParams{ComputerSessionID: "cmp_test1"}, &closed); err != nil {
		t.Fatalf("close_session: %v", err)
	}
	if closed.State != "closed" || !closed.HumanHold {
		t.Fatalf("close result: %+v", closed)
	}
}

func TestUnsolicitedAttachmentStillRejected(t *testing.T) {
	s := startComputerOpsServer(t)
	c, err := Dial(context.Background(), ClientOptions{
		SocketPath: s.sock, Role: RoleApp, AppVersion: "test",
		Protocol:     Protocol{Major: 1, Minor: 1},
		Capabilities: []Capability{CapComputerState, CapComputer},
		Timeout:      5 * time.Second,
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.Close() }()
	s.engine.register(c)
	conn := s.awaitConn(t)
	// An attachment with no announced reference must be a protocol error.
	if err := conn.SendAttachment(AttachmentMeta{AttachmentID: "rogue", MIME: "image/png", Bytes: 3}, []byte{1, 2, 3}); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitClosed(t, c)
}

func TestComputerReasonStableStrings(t *testing.T) {
	reasons := []string{
		ComputerReasonEngineUnavailable, ComputerReasonUnknownSession,
		ComputerReasonStaleFrame, ComputerReasonControllerChanged,
		ComputerReasonGeometryChanged, ComputerReasonFrameExpired,
		ComputerReasonHumanHold, ComputerReasonNotActive,
		ComputerReasonProtectedSurface, ComputerReasonOutOfScope,
		ComputerReasonFocusChanged, ComputerReasonUnsupportedAction,
		ComputerReasonInputUnavailable, ComputerReasonPermissionDenied,
	}
	seen := map[string]bool{}
	for _, r := range reasons {
		if r == "" || strings.Contains(r, " ") {
			t.Fatalf("bad reason %q", r)
		}
		if seen[r] {
			t.Fatalf("duplicate reason %q", r)
		}
		seen[r] = true
	}
}

package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Phase 1 LOCAL Computer broker integration tests. A real Host IPC client
// acts as the App engine (registering daemon -> app handlers the way the
// Swift engine does), reports computer.state to bind the reporting path, and
// the broker drives it through open_session / observe / act / control /
// close_session over the same connection.

// engineApp connects to the daemon's Host IPC socket as the app role,
// negotiates computer_state + computer, registers engine handlers, and sends
// the reset report that binds the reporting connection.
type engineApp struct {
	client                 *hostipc.Client
	sessions               map[string]hostipc.ComputerSessionStateResult
	frames                 map[string]bool
	refuse                 map[string]string // method -> stable refusal reason
	calls                  atomic.Int64      // all daemon -> engine operations, including control
	previewStarted         map[string]bool   // engine-side preview sessions (M3 tests)
	image                  []byte
	imageMIME              string
	imageWidth             int
	imageHeight            int
	observeCount           int
	stateSequence          atomic.Int64
	reportObservation      bool
	disconnectAfterObserve bool
}

// brokerStorePath seeds a durable store with the parent Session the broker
// tests create ComputerSessions under.
func brokerStorePath(t *testing.T, sessionID string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runtime.db")
	seed, err := runtime.Open(path)
	if err != nil {
		t.Fatalf("runtime.Open: %v", err)
	}
	now := time.Now().UTC()
	err = seed.Update(func(tx *runtime.Tx) error {
		return tx.PutSession(runtime.Session{
			ID: sessionID, CallerClass: runtime.CallerLocalMCP, Status: runtime.SessionOpen,
			CreatedAt: now, UpdatedAt: now,
		})
	})
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}
	return path
}

func grantComputerAccess(t *testing.T, d *Daemon, class CallerClass, input bool) NativeComputerGrant {
	t.Helper()
	grant, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: class, CanInput: input, Displays: []string{"*"}, AppSelectors: []string{"*"},
		ConfirmAccess: true, ConfirmInput: input,
	})
	if err != nil {
		t.Fatalf("grant Computer access for %s: %v", class, err)
	}
	return grant
}

func newEngineApp(t *testing.T, d *Daemon) *engineApp {
	t.Helper()
	d.verifyAppPeerForTests = func(pid int) error { return nil }
	cfg := d.Config()
	client, err := hostipc.Dial(context.Background(), hostipc.ClientOptions{
		SocketPath: cfg.HostSocket,
		Role:       hostipc.RoleApp,
		AppVersion: "test-engine",
		Protocol:   hostipc.Protocol{Major: 1, Minor: 1},
		Capabilities: []hostipc.Capability{
			hostipc.CapComputerState, hostipc.CapComputer,
		},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("engine dial: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	app := &engineApp{
		client:         client,
		sessions:       map[string]hostipc.ComputerSessionStateResult{},
		frames:         map[string]bool{},
		refuse:         map[string]string{},
		previewStarted: map[string]bool{},
		image:          []byte("FAKEFRAMEBYTES"),
		imageMIME:      "image/png",
		imageWidth:     4,
		imageHeight:    4,
	}
	app.reportObservation = true
	app.stateSequence.Store(1)
	app.registerHandlers(t)
	app.sendReset(t)
	return app
}

func (a *engineApp) registerHandlers(t *testing.T) {
	a.client.Handle(hostipc.MethodComputerOpenSession, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		a.calls.Add(1)
		var p hostipc.ComputerOpenSessionParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		result := hostipc.ComputerSessionStateResult{
			ComputerSessionID: p.ComputerSessionID,
			State:             "starting",
			Controller:        "none",
			ControllerEpoch:   0,
			ArbiterInstance:   "test-arbiter",
		}
		a.sessions[p.ComputerSessionID] = result
		return result, nil
	})
	a.client.Handle(hostipc.MethodComputerObserve, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		a.calls.Add(1)
		var p hostipc.ComputerObserveParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if reason, ok := a.refuse["observe"]; ok {
			return nil, hostipc.NewError(-32603, reason, "refused by test")
		}
		a.observeCount++
		result := hostipc.ComputerObserveResult{
			FrameID:            fmt.Sprintf("frame-%s-%d", p.ComputerSessionID, a.observeCount),
			GeometryGeneration: 1,
			ControllerEpoch:    0,
			ArbiterInstance:    "11111111-2222-3333-4444-555555555555",
			AttachmentID:       "att-1",
			Image:              &hostipc.ComputerImage{MIME: a.imageMIME, Width: a.imageWidth, Height: a.imageHeight, Bytes: len(a.image)},
			Cursors:            []hostipc.ComputerCursor{{Kind: "system", X: 100, Y: 100}},
			DisplayID:          "main",
			LogicalWidth:       4,
			LogicalHeight:      4,
			ScaleFactor:        1,
			CapturedAt:         time.Now().UTC().Format(time.RFC3339Nano),
		}
		a.frames[result.FrameID] = true
		a.sessions[p.ComputerSessionID] = hostipc.ComputerSessionStateResult{
			ComputerSessionID: p.ComputerSessionID, State: "active", Controller: "none",
			ControllerEpoch: 0, ArbiterInstance: result.ArbiterInstance, GeometryGeneration: 1,
		}
		if a.reportObservation || a.disconnectAfterObserve {
			sequence := a.stateSequence.Add(1)
			a.client.SendAfterResponse(func() error {
				if err := a.client.SendAttachment(hostipc.AttachmentMeta{
					AttachmentID: "att-1", MIME: a.imageMIME, Bytes: len(a.image),
				}, a.image); err != nil {
					return err
				}
				if a.disconnectAfterObserve {
					return a.client.Close()
				}
				var out map[string]any
				if err := a.client.Call(context.Background(), hostipc.MethodComputerState, map[string]any{
					"arbiter_instance": "11111111-2222-3333-4444-555555555555",
					"sequence":         sequence, "reason": "controller_changed", "environment": "available",
					"permissions": map[string]string{
						"screen_recording": "granted", "accessibility": "granted", "input_monitoring": "granted",
					},
					"sessions": []any{map[string]any{
						"computer_session_id": p.ComputerSessionID, "state": "active", "controller": "none",
						"controller_epoch": 0, "geometry_generation": 1, "human_hold": false,
					}},
				}, &out); err != nil {
					return err
				}
				return nil
			})
		} else {
			a.client.SendAfterResponse(func() error {
				return a.client.SendAttachment(hostipc.AttachmentMeta{
					AttachmentID: "att-1", MIME: a.imageMIME, Bytes: len(a.image),
				}, a.image)
			})
		}
		return result, nil
	})
	a.client.Handle(hostipc.MethodComputerAct, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		a.calls.Add(1)
		var p hostipc.ComputerActParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if reason, ok := a.refuse["act"]; ok {
			return nil, hostipc.NewError(-32603, reason, "refused by test")
		}
		if !a.frames[p.FrameID] {
			return nil, hostipc.NewError(-32602, hostipc.ComputerReasonStaleFrame, "unknown frame")
		}
		results := make([]hostipc.ComputerActionResult, 0, len(p.Actions))
		for i, action := range p.Actions {
			results = append(results, hostipc.ComputerActionResult{
				Index: i, Kind: action.Kind, Accepted: true, EventsPosted: 1,
				Epoch: 1, Generation: 1,
			})
		}
		return hostipc.ComputerActResult{Results: results}, nil
	})
	a.client.Handle(hostipc.MethodComputerControl, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		a.calls.Add(1)
		var p hostipc.ComputerControlParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		if p.Op == "resume_agent" && p.Actor != "human" {
			return nil, hostipc.NewError(-32602, hostipc.ComputerReasonHumanHold, "resume_agent requires a human actor")
		}
		if reason, ok := a.refuse["control"]; ok {
			return nil, hostipc.NewError(-32603, reason, "refused by test")
		}
		result := hostipc.ComputerSessionStateResult{
			ComputerSessionID: p.ComputerSessionID,
			State:             "active",
			Controller:        "agent",
			ControllerEpoch:   1,
			ArbiterInstance:   "test-arbiter",
		}
		a.sessions[p.ComputerSessionID] = result
		return result, nil
	})
	a.client.Handle(hostipc.MethodComputerCloseSession, func(ctx context.Context, params json.RawMessage) (any, *hostipc.Error) {
		a.calls.Add(1)
		var p hostipc.ComputerCloseSessionParams
		if err := hostipc.DecodeParams(params, &p); err != nil {
			return nil, err
		}
		delete(a.sessions, p.ComputerSessionID)
		return hostipc.ComputerSessionStateResult{
			ComputerSessionID: p.ComputerSessionID, State: "closed", Controller: "none", HumanHold: true,
		}, nil
	})
}

func (a *engineApp) sendReset(t *testing.T) {
	t.Helper()
	params := map[string]any{
		"arbiter_instance": "11111111-2222-3333-4444-555555555555",
		"sequence":         1,
		"reason":           "reset",
		"environment":      "available",
		"permissions": map[string]string{
			"screen_recording": "granted", "accessibility": "granted", "input_monitoring": "granted",
		},
		"sessions": []any{},
	}
	var out map[string]any
	if err := a.client.Call(context.Background(), hostipc.MethodComputerState, params, &out); err != nil {
		t.Fatalf("reset report: %v", err)
	}
}

func TestComputerBrokerLocalE2EFlow(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_e2e"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	// The test process runs in a TCC-inheriting developer-shell context (the
	// recorded limitation); the guard seam exists exactly for this.
	d.guardAllowForTests = true

	if cerr := d.computerReady("ses_e2e", verbComputerObserve); cerr == nil {
		t.Fatal("ready before the engine connects")
	} else if cerr.Reason != "engine_unavailable" {
		t.Fatalf("expected engine_unavailable, got %+v", cerr)
	}

	app := newEngineApp(t, d)
	grantComputerAccess(t, d, CallerLocalMCP, true)

	if cerr := d.computerReady("ses_e2e", verbComputerObserve); cerr != nil {
		t.Fatalf("not ready after engine connect: %+v", cerr)
	}

	// start
	result, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_e2e", "main", true, nil, "idem-1")
	if cerr != nil {
		t.Fatalf("start: %+v", cerr)
	}
	cmpID := result.ComputerSessionID
	if !strings.HasPrefix(cmpID, "cmp_") || result.State != "starting" || result.Controller != "none" {
		t.Fatalf("start result: %+v", result)
	}

	// observe: frame + attachment
	frame, image, cerr := d.observeComputer(context.Background(), CallerLocalMCP, cmpID)
	if cerr != nil {
		t.Fatalf("observe: %+v", cerr)
	}
	if frame.FrameID == "" || frame.GeometryGeneration != 1 {
		t.Fatalf("frame: %+v", frame)
	}
	if string(image) != "FAKEFRAMEBYTES" {
		t.Fatalf("image: %q", string(image))
	}

	// act: move accepted
	act, _, cerr := d.actComputer(context.Background(), CallerLocalMCP, cmpID, frame.FrameID, []hostipc.ComputerAction{
		{Kind: "move", X: new(50.0), Y: new(50.0)},
	}, false)
	if cerr != nil {
		t.Fatalf("act: %+v", cerr)
	}
	if len(act.Results) != 1 || !act.Results[0].Accepted {
		t.Fatalf("act result: %+v", act.Results)
	}

	// Engine lifecycle refusals are invalid session state, not host unavailability.
	app.refuse["act"] = hostipc.ComputerReasonNotActive
	_, _, cerr = d.actComputer(context.Background(), CallerLocalMCP, cmpID, frame.FrameID, []hostipc.ComputerAction{
		{Kind: "wait", DurationMS: new(int64(1))},
	}, false)
	if cerr == nil || cerr.Category != "invalid_state" || cerr.Reason != hostipc.ComputerReasonNotActive {
		t.Fatalf("not_active classification: %+v", cerr)
	}
	delete(app.refuse, "act")

	// Full validated input kinds are exposed; an unknown kind is still refused
	// before the engine.
	_, _, cerr = d.actComputer(context.Background(), CallerLocalMCP, cmpID, frame.FrameID, []hostipc.ComputerAction{
		{Kind: "type", Text: "hi"},
	}, false)
	if cerr != nil {
		t.Fatalf("type must be exposed: %+v", cerr)
	}
	_, _, cerr = d.actComputer(context.Background(), CallerLocalMCP, cmpID, frame.FrameID, []hostipc.ComputerAction{{Kind: "teleport"}}, false)
	if cerr == nil || cerr.Category != "unsupported" || cerr.Reason != "unsupported_action_kind" || !strings.Contains(cerr.Detail, "supported kinds:") || !strings.Contains(cerr.Detail, "keypress") {
		t.Fatalf("unknown kind must be refused with supported kinds hint: %+v", cerr)
	}

	// stop: durable terminal
	record, cerr := d.stopComputer(context.Background(), CallerLocalMCP, cmpID)
	if cerr != nil {
		t.Fatalf("stop: %+v", cerr)
	}
	if record.State != "closed" {
		t.Fatalf("record after stop: %+v", record)
	}

	// a terminal session refuses further observe
	_, _, cerr = d.observeComputer(context.Background(), CallerLocalMCP, cmpID)
	if cerr == nil || cerr.Reason != "session_terminal" {
		t.Fatalf("observe after close must be refused: %+v", cerr)
	}
}

// A refused controller acquisition must surface its real reason. It used to be
// swallowed, the engine act then failed with a misleading not_active, and the
// caller could not tell a local-input hold from a lifecycle error.
func TestComputerActSurfacesControllerAcquisitionRefusal(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_acquire"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	app := newEngineApp(t, d)
	grantComputerAccess(t, d, CallerLocalMCP, true)

	started, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_acquire", "main", true, nil, "idem-acquire")
	if cerr != nil {
		t.Fatalf("start: %+v", cerr)
	}
	frame, _, cerr := d.observeComputer(context.Background(), CallerLocalMCP, started.ComputerSessionID)
	if cerr != nil {
		t.Fatalf("observe: %+v", cerr)
	}
	click := []hostipc.ComputerAction{{Kind: "move", X: new(10.0), Y: new(10.0)}}

	for _, reason := range []string{hostipc.ComputerReasonHumanHold, hostipc.ComputerReasonStaleFrame, hostipc.ComputerReasonControllerChanged} {
		app.refuse["control"] = reason
		callsBefore := app.calls.Load()
		_, _, cerr = d.actComputer(context.Background(), CallerLocalMCP, started.ComputerSessionID, frame.FrameID, click, false)
		if cerr == nil || cerr.Reason != reason {
			t.Fatalf("acquire refusal %q must be returned unchanged, got %+v", reason, cerr)
		}
		if got := app.calls.Load() - callsBefore; got != 1 {
			t.Fatalf("a refused acquisition must not reach the engine act; extra engine calls = %d", got-1)
		}
	}
	delete(app.refuse, "control")
	if _, _, cerr = d.actComputer(context.Background(), CallerLocalMCP, started.ComputerSessionID, frame.FrameID, click, false); cerr != nil {
		t.Fatalf("act after the hold cleared: %+v", cerr)
	}
}

func TestComputerObserveMCPReturnsModelVisibleImageContent(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_image"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	newEngineApp(t, d)
	grantComputerAccess(t, d, CallerLocalMCP, false)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := connectTestMCP(t, ctx, d.Config().MCPSocket, "")
	listed, err := client.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	for _, tool := range listed.Tools {
		if (tool.Name == "computer_observe" || tool.Name == "computer_action") && tool.OutputSchema != nil {
			t.Fatalf("multimodal tool %s advertised structured output schema: %#v", tool.Name, tool.OutputSchema)
		}
	}
	invalid, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "computer_observe", Arguments: map[string]any{}})
	if err != nil || !invalid.IsError {
		t.Fatalf("multimodal typed input validation missing: %v %+v", err, invalid)
	}
	started, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "computer_start", Arguments: map[string]any{
		"session_id": "ses_image", "target_display_id": "main", "input": false, "idempotency_key": "idem-image",
	}})
	if err != nil || started.IsError {
		t.Fatalf("computer_start: %v %+v", err, started)
	}
	var session computerSessionOutput
	if raw, marshalErr := json.Marshal(started.StructuredContent); marshalErr != nil {
		t.Fatal(marshalErr)
	} else if unmarshalErr := json.Unmarshal(raw, &session); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}

	observed, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "computer_observe", Arguments: map[string]any{
		"computer_session_id": session.ComputerSessionID,
	}})
	if err != nil || observed.IsError {
		t.Fatalf("computer_observe: %v %+v", err, observed)
	}
	if observed.StructuredContent != nil {
		t.Fatalf("structured content = %#v, want nil so it cannot hide image content", observed.StructuredContent)
	}
	if len(observed.Content) != 2 {
		t.Fatalf("content items = %d, want metadata text plus image", len(observed.Content))
	}
	metadata, ok := observed.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("metadata content type = %T, want *mcp.TextContent", observed.Content[0])
	}
	image, ok := observed.Content[1].(*mcp.ImageContent)
	if !ok {
		t.Fatalf("image content type = %T, want *mcp.ImageContent", observed.Content[1])
	}
	if image.MIMEType != "image/png" || string(image.Data) != "FAKEFRAMEBYTES" {
		t.Fatalf("image = mime %q data %q, want raw image bytes", image.MIMEType, image.Data)
	}
	var first computerObserveOutput
	if err := json.Unmarshal([]byte(metadata.Text), &first); err != nil {
		t.Fatalf("decode metadata text: %v", err)
	}
	secondResult, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "computer_observe", Arguments: map[string]any{
		"computer_session_id": session.ComputerSessionID,
	}})
	if err != nil || secondResult.IsError {
		t.Fatalf("second computer_observe: %v %+v", err, secondResult)
	}
	if secondResult.StructuredContent != nil || len(secondResult.Content) != 2 {
		t.Fatalf("second content = structured %#v, items %d", secondResult.StructuredContent, len(secondResult.Content))
	}
	secondMetadata, ok := secondResult.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("second metadata content type = %T, want *mcp.TextContent", secondResult.Content[0])
	}
	var second computerObserveOutput
	if err := json.Unmarshal([]byte(secondMetadata.Text), &second); err != nil {
		t.Fatalf("decode second metadata text: %v", err)
	}
	if first.Frame == nil || second.Frame == nil || first.Frame.FrameID == second.Frame.FrameID {
		t.Fatalf("continuous observations reused frame identity: first=%+v second=%+v", first.Frame, second.Frame)
	}
	status, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "computer_status", Arguments: map[string]any{
		"computer_session_id": session.ComputerSessionID,
	}})
	if err != nil || status.IsError {
		t.Fatalf("computer_status after observe: %v %+v", err, status)
	}
	var active computerStatusOutput
	if raw, marshalErr := json.Marshal(status.StructuredContent); marshalErr != nil {
		t.Fatal(marshalErr)
	} else if unmarshalErr := json.Unmarshal(raw, &active); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}
	if active.State != "active" {
		t.Fatalf("successful observation returned before active state ACK: %+v", active)
	}

	stopped, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "computer_stop", Arguments: map[string]any{
		"computer_session_id": session.ComputerSessionID, "idempotency_key": "idem-image-stop",
	}})
	if err != nil || stopped.IsError {
		t.Fatalf("computer_stop: %v %+v", err, stopped)
	}
}

func TestComputerObserveRejectsImageOutsideBounds(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_image_bounds"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	app := newEngineApp(t, d)
	grantComputerAccess(t, d, CallerLocalMCP, false)
	app.imageWidth = computerMaxImageDimension + 1

	started, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_image_bounds", "main", false, nil, "idem-image-bounds")
	if cerr != nil {
		t.Fatalf("computer start: %+v", cerr)
	}
	if _, _, cerr = d.observeComputer(context.Background(), CallerLocalMCP, started.ComputerSessionID); cerr == nil || cerr.Reason != "invalid_image" {
		t.Fatalf("oversized image accepted: %+v", cerr)
	}
	if _, cerr = d.stopComputer(context.Background(), CallerLocalMCP, started.ComputerSessionID); cerr != nil {
		t.Fatalf("computer stop: %+v", cerr)
	}
}

func TestComputerObserveStateSyncCancellationAndDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name       string
		disconnect bool
		wantReason string
	}{
		{name: "cancelled", wantReason: "state_sync_cancelled"},
		{name: "engine_disconnect", disconnect: true, wantReason: "state_sync_lost"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := "ses_sync_" + tc.name
			store, err := OpenRuntimeStore(brokerStorePath(t, parent))
			if err != nil {
				t.Fatalf("OpenRuntimeStore: %v", err)
			}
			d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
			d.guardAllowForTests = true
			app := newEngineApp(t, d)
			app.reportObservation = false
			app.disconnectAfterObserve = tc.disconnect
			grantComputerAccess(t, d, CallerLocalMCP, false)
			started, cerr := d.startComputerSession(context.Background(), "local_mcp", parent, "main", false, nil, "idem-sync-"+tc.name)
			if cerr != nil {
				t.Fatalf("computer start: %+v", cerr)
			}
			wait := 150 * time.Millisecond
			if tc.disconnect {
				wait = 5 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			if _, image, cerr := d.observeComputer(ctx, CallerLocalMCP, started.ComputerSessionID); cerr == nil || cerr.Reason != tc.wantReason || image != nil {
				t.Fatalf("observe state synchronization = image %d error %+v, want %s", len(image), cerr, tc.wantReason)
			}
		})
	}
}

func TestObservedActiveFrameRejectsChangedAuthority(t *testing.T) {
	for _, change := range []string{"suspended", "closed", "epoch", "geometry", "disconnect", "unchanged", "existing_hold"} {
		t.Run(change, func(t *testing.T) {
			store, err := OpenRuntimeStore(brokerStorePath(t, "ses_fence"))
			if err != nil {
				t.Fatal(err)
			}
			d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
			d.guardAllowForTests = true
			app := newEngineApp(t, d)
			grantComputerAccess(t, d, CallerLocalMCP, false)
			started, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_fence", "main", false, nil, "idem-fence")
			if cerr != nil {
				t.Fatal(cerr)
			}
			frame, _, cerr := d.observeComputer(context.Background(), CallerLocalMCP, started.ComputerSessionID)
			if cerr != nil {
				t.Fatal(cerr)
			}
			prior, cerr := d.statusComputer(CallerLocalMCP, started.ComputerSessionID)
			if cerr != nil {
				t.Fatal(cerr)
			}
			conn := d.engineConn()
			if change == "disconnect" {
				_ = app.client.Close()
				select {
				case <-conn.Done():
				case <-time.After(time.Second):
					t.Fatal("connection did not close")
				}
			} else if change != "unchanged" {
				err := store.(*runtimeStoreAdapter).store.Update(func(tx *runtime.Tx) error {
					current, err := tx.GetComputerSession(prior.ID)
					if err != nil {
						return err
					}
					switch change {
					case "suspended":
						current.State = runtime.ComputerSuspended
						current.HumanHold = true
					case "existing_hold":
						current.State = runtime.ComputerSuspended
						current.HumanHold = true
						prior.State = "suspended"
						prior.HumanHold = true
					case "closed":
						current.State = runtime.ComputerClosed
					case "epoch":
						current.ControllerEpoch++
					case "geometry":
						current.GeometryGeneration++
					}
					return tx.PutComputerSession(*current)
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			cerr = d.waitForObservedSessionState(ctx, CallerLocalMCP, prior.ID, prior, frame, conn)
			if change == "unchanged" || change == "existing_hold" {
				if cerr != nil {
					t.Fatalf("valid fresh frame refused: %+v", cerr)
				}
			} else if cerr == nil {
				t.Fatal("image admitted after capture authority changed")
			}
		})
	}
}

func TestComputerBrokerRequiresDurableDesktopAccessWithoutCreatingApproval(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_gate"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	newEngineApp(t, d)
	_, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_gate", "main", true, nil, "idem-2")
	if cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "desktop_access_not_granted" {
		t.Fatalf("missing Desktop Access must fail closed without approval: %+v", cerr)
	}
	if pending := d.PendingApprovals(); pending != 0 {
		t.Fatalf("Computer access created %d transient approvals", pending)
	}
}

func TestComputerBrokerNoEngineFailsClosed(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_e2e"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	// The test process runs in a TCC-inheriting developer-shell context (the
	// recorded limitation); the guard seam exists exactly for this.
	d.guardAllowForTests = true
	// No engine connection at all.
	_, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_noe", "main", true, nil, "idem-3")
	if cerr == nil || cerr.Category != "unavailable" || cerr.Reason != "engine_unavailable" {
		t.Fatalf("no-engine must fail closed: %+v", cerr)
	}
	if sessions, err := computerBrokerStore(d.Config().Store).ListNonTerminalComputerSessions(); err != nil {
		t.Fatal(err)
	} else if len(sessions) != 0 {
		t.Fatalf("failed start left nonterminal sessions: %+v", sessions)
	}
}

func TestComputerToolsRegisteredOnlyWithStore(t *testing.T) {
	// Without a store the tools must not appear on the real MCP surface.
	d := startDaemon(t, func(cfg *Config) { cfg.Store = nil })
	cfg := d.Config()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tools := listMCPTools(t, ctx, cfg.MCPSocket, "")
	for _, name := range []string{"computer_start", "computer_observe", "computer_action", "computer_status", "computer_stop"} {
		if tools[name] {
			t.Fatalf("tool %s must not be listed without a store", name)
		}
	}
	_ = d
}

func TestNativeComputerTrustStatusIsPrincipalScoped(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_trust"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	newEngineApp(t, d)

	grant, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: CallerLocalMCP, CanInput: false, Displays: []string{"main"},
		ConfirmAccess: true,
	})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	status, err := d.nativeComputerTrustStatus(CallerLocalMCP)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if len(status.Grants) != 1 || status.Grants[0].ID != grant.ID {
		t.Fatalf("status must show exactly this principal's live grant: %+v", status.Grants)
	}
	wantPrincipal := fmt.Sprintf("uid:%d:local_mcp", os.Getuid())
	if status.PrincipalID != wantPrincipal || status.Grants[0].PrincipalID != wantPrincipal {
		t.Fatalf("principal mismatch: %q vs %q", status.PrincipalID, wantPrincipal)
	}

	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if strings.Contains(string(raw), "0001-01-01") || strings.Contains(string(raw), `"revoked_at"`) {
		t.Fatalf("live native computer grant must omit zero revoked_at on wire, got: %s", string(raw))
	}

	revoked, err := d.revokeNativeComputerTrust(context.Background(), grant.ID)
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	revokedRaw, err := json.Marshal(revoked)
	if err != nil {
		t.Fatalf("marshal revoked: %v", err)
	}
	if !strings.Contains(string(revokedRaw), `"revoked_at"`) || strings.Contains(string(revokedRaw), "0001-01-01") {
		t.Fatalf("revoked native computer grant must serialize non-zero revoked_at, got: %s", string(revokedRaw))
	}
}

func TestNativeComputerTrustScopeDenialIsNotApprovalRequired(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_scope"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) { cfg.Store = store })
	d.guardAllowForTests = true
	newEngineApp(t, d)

	if _, err := d.createNativeComputerTrust(nativeComputerTrustGrantInput{
		CallerClass: CallerLocalMCP, CanInput: false, Displays: []string{"main"},
		ConfirmAccess: true,
	}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	// The grant is observe-only on display "main": an input session on any
	// display must be a hard scope denial, never a fallback approval prompt.
	_, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_scope", "main", true, nil, "idem-scope")
	if cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "native_computer_scope_denied" {
		t.Fatalf("input over an observe-only grant must be scope-denied: %+v", cerr)
	}
	// Observe on a display outside the grant scope is equally denied.
	_, cerr = d.startComputerSession(context.Background(), "local_mcp", "ses_scope", "other", false, nil, "idem-scope-2")
	if cerr == nil || cerr.Category != "permission_denied" || cerr.Reason != "native_computer_scope_denied" {
		t.Fatalf("observe outside the granted display must be scope-denied: %+v", cerr)
	}
	// The granted shape passes the gate and reaches the engine.
	result, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_scope", "main", false, nil, "idem-scope-3")
	if cerr != nil {
		t.Fatalf("granted observe session must start: %+v", cerr)
	}
	if result.State != "starting" {
		t.Fatalf("unexpected state: %+v", result)
	}
}

func TestDesktopAccessPersistsAcrossRemoteSessionsUntilRevoked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	seed, err := runtime.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := seed.Update(func(tx *runtime.Tx) error {
		for _, id := range []string{"ses_remote_one", "ses_remote_two"} {
			if err := tx.PutSession(runtime.Session{
				ID: id, CallerClass: runtime.CallerRemoteAI, PrincipalID: "tunnel:desktop-owner",
				Status: runtime.SessionOpen, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal(err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.Tunnel.ControlPlaneTunnelID = "desktop-owner"
	})
	d.guardAllowForTests = true
	newEngineApp(t, d)
	grant := grantComputerAccess(t, d, CallerRemoteAI, true)

	first, cerr := d.startComputerSession(context.Background(), string(CallerRemoteAI), "ses_remote_one", "main", true, nil, "remote-one")
	if cerr != nil {
		t.Fatalf("first remote Session needed another decision: %+v", cerr)
	}
	second, cerr := d.startComputerSession(context.Background(), string(CallerRemoteAI), "ses_remote_two", "main", true, nil, "remote-two")
	if cerr != nil {
		t.Fatalf("second remote Session did not reuse Desktop Access: %+v", cerr)
	}
	if d.PendingApprovals() != 0 {
		t.Fatalf("persistent Desktop Access created transient approvals: %d", d.PendingApprovals())
	}

	if _, err := d.revokeNativeComputerTrust(context.Background(), grant.ID); err != nil {
		t.Fatalf("revoke Desktop Access: %v", err)
	}
	for _, id := range []string{first.ComputerSessionID, second.ComputerSessionID} {
		record, cerr := d.statusComputer(CallerRemoteAI, id)
		if cerr != nil || record.State != "closed" {
			t.Fatalf("revocation did not close %s: %+v, %+v", id, record, cerr)
		}
	}
	if _, cerr := d.startComputerSession(context.Background(), string(CallerRemoteAI), "ses_remote_one", "main", true, nil, "remote-after-revoke"); cerr == nil || cerr.Reason != "desktop_access_not_granted" {
		t.Fatalf("revoked Desktop Access still admitted Computer: %+v", cerr)
	}
}

// listMCPTools performs a real tools/list over the daemon's MCP ingress.
func listMCPTools(t *testing.T, ctx context.Context, socket, token string) map[string]bool {
	t.Helper()
	names, err := ListMCPTools(ctx, socket, token)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	have := map[string]bool{}
	for _, name := range names {
		have[name] = true
	}
	return have
}

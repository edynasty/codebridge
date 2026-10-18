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
	client   *hostipc.Client
	sessions map[string]hostipc.ComputerSessionStateResult
	frames   map[string]bool
	refuse   map[string]string // method -> stable refusal reason
	calls    atomic.Int64      // all daemon -> engine operations, including control

	previewStarted map[string]bool // engine-side preview sessions (M3 tests)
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
		client:   client,
		sessions: map[string]hostipc.ComputerSessionStateResult{},
		frames:   map[string]bool{},
		refuse:   map[string]string{},
	}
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
		image := []byte("FAKEFRAMEBYTES")
		result := hostipc.ComputerObserveResult{
			FrameID:            fmt.Sprintf("frame-%s", p.ComputerSessionID),
			GeometryGeneration: 1,
			ControllerEpoch:    0,
			ArbiterInstance:    "test-arbiter",
			AttachmentID:       "att-1",
			Image:              &hostipc.ComputerImage{MIME: "image/png", Width: 4, Height: 4, Bytes: len(image)},
			Cursors:            []hostipc.ComputerCursor{{Kind: "system", X: 100, Y: 100}},
			DisplayID:          "main",
			LogicalWidth:       4,
			LogicalHeight:      4,
			ScaleFactor:        1,
			CapturedAt:         time.Now().UTC().Format(time.RFC3339Nano),
		}
		a.frames[result.FrameID] = true
		a.client.SendAfterResponse(func() error {
			return a.client.SendAttachment(hostipc.AttachmentMeta{
				AttachmentID: "att-1", MIME: "image/png", Bytes: len(image),
			}, image)
		})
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
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.ComputerPolicy = ComputerPolicyAllow
	})
	// The test process runs in a TCC-inheriting developer-shell context (the
	// recorded limitation); the guard seam exists exactly for this.
	d.guardAllowForTests = true

	if cerr := d.computerReady("ses_e2e", verbComputerObserve); cerr == nil {
		t.Fatal("ready before the engine connects")
	} else if cerr.Reason != "engine_unavailable" {
		t.Fatalf("expected engine_unavailable, got %+v", cerr)
	}

	app := newEngineApp(t, d)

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
	if cerr == nil || cerr.Category != "unsupported" || cerr.Reason != "unsupported_action_kind" {
		t.Fatalf("unknown kind must be refused: %+v", cerr)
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

func TestComputerBrokerPolicyGateFailsClosed(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_gate"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		// ComputerPolicy stays at the default: ask. The engine may or may
		// not be connected; the policy gate must refuse first either way.
	})
	d.guardAllowForTests = true
	newEngineApp(t, d) // engine connected; the policy gate must still refuse
	_, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_gate", "main", true, nil, "idem-2")
	if cerr == nil || cerr.Category != "approval_required" {
		t.Fatalf("default policy must fail closed: %+v", cerr)
	}
}

func TestComputerBrokerNoEngineFailsClosed(t *testing.T) {
	store, err := OpenRuntimeStore(brokerStorePath(t, "ses_e2e"))
	if err != nil {
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := startDaemon(t, func(cfg *Config) {
		cfg.Store = store
		cfg.ComputerPolicy = ComputerPolicyAllow
	})
	// The test process runs in a TCC-inheriting developer-shell context (the
	// recorded limitation); the guard seam exists exactly for this.
	d.guardAllowForTests = true
	// No engine connection at all.
	_, cerr := d.startComputerSession(context.Background(), "local_mcp", "ses_noe", "main", true, nil, "idem-3")
	if cerr == nil || cerr.Category != "unavailable" || cerr.Reason != "engine_unavailable" {
		t.Fatalf("no-engine must fail closed: %+v", cerr)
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

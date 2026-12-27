package daemon

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP Computer tools (Phase 1 LOCAL). Registration reflects reality: the
// tools are registered only when the durable broker store is wired, so a
// daemon without a store lists none rather than advertising dead entries.
// The tool result carries either the success shape or an {error:{category,
// reason}} object and IsError=true, so the model sees the refusal and can
// self-correct. Verb exposure is observe + pointer move + wait only.

type computerStartInput struct {
	SessionID      string   `json:"session_id,omitempty" jsonschema:"Optional open parent session_id (ses_...) owned by this caller from session_list or session_open. Omit to automatically reuse or create a standalone desktop session for this caller."`
	TargetDisplay  string   `json:"target_display_id,omitempty" jsonschema:"Display ID from computer_displays, or 'main' for the primary display (defaults to 'main')."`
	Input          bool     `json:"input,omitempty" jsonschema:"Set true to request mouse/keyboard input control, or false (default) for read-only screen observation."`
	AppSelectors   []string `json:"app_selectors,omitempty" jsonschema:"Optional macOS bundle IDs narrowing app scope within the granted Desktop Access policy."`
	IdempotencyKey string   `json:"idempotency_key,omitempty" jsonschema:"Optional idempotency key for this start request; generated automatically if omitted."`
}

type computerControllerOutput struct {
	Kind    string `json:"kind"`
	Holder  string `json:"holder"`
	Channel string `json:"channel"`
	Epoch   int64  `json:"epoch"`
}

type computerSessionOutput struct {
	ComputerSessionID        string                   `json:"computer_session_id"`
	SessionID                string                   `json:"session_id,omitempty"`
	State                    string                   `json:"state"`
	Controller               computerControllerOutput `json:"controller"`
	FreshObservationRequired bool                     `json:"fresh_observation_required"`
	HumanHold                bool                     `json:"human_hold,omitempty"`
	ArbiterInstance          string                   `json:"arbiter_instance,omitempty"`
	Error                    *computerErrorOutput     `json:"error,omitempty"`
	// Approval is set only on an approval_required refusal; it names the
	// pending approval and never carries the token.
	Approval *approvalHintOutput `json:"approval,omitempty"`
}

type computerErrorOutput struct {
	Category string `json:"category"`
	Reason   string `json:"reason"`
	Detail   string `json:"detail,omitempty"`
}

type computerObserveInput struct {
	ComputerSessionID string `json:"computer_session_id"`
}

type computerFrameOutput struct {
	FrameID            string   `json:"frame_id"`
	DisplayID          string   `json:"display_id"`
	ImageWidth         int      `json:"image_width"`
	ImageHeight        int      `json:"image_height"`
	LogicalWidth       int      `json:"logical_width"`
	LogicalHeight      int      `json:"logical_height"`
	ScaleFactor        float64  `json:"scale_factor"`
	OriginX            float64  `json:"origin_x"`
	OriginY            float64  `json:"origin_y"`
	CapturedAt         string   `json:"captured_at"`
	ArbiterInstance    string   `json:"arbiter_instance"`
	ControllerEpoch    int64    `json:"controller_epoch"`
	GeometryGeneration int64    `json:"geometry_generation"`
	ExcludedWindows    []string `json:"excluded_windows"`
}

type computerCursorOutput struct {
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

type computerObserveOutput struct {
	ComputerSessionID string                 `json:"computer_session_id"`
	Frame             *computerFrameOutput   `json:"frame,omitempty"`
	Cursors           []computerCursorOutput `json:"cursors,omitempty"`
	Error             *computerErrorOutput   `json:"error,omitempty"`
}

type computerActionInput struct {
	ComputerSessionID string               `json:"computer_session_id"`
	FrameID           string               `json:"frame_id"`
	ObserveAfter      bool                 `json:"observe_after,omitempty"`
	Actions           []computerActionWire `json:"actions"`
}

type computerActionWire struct {
	Kind       string   `json:"kind"`
	X          *float64 `json:"x,omitempty"`
	Y          *float64 `json:"y,omitempty"`
	Button     string   `json:"button,omitempty"`
	FromX      *float64 `json:"from_x,omitempty"`
	FromY      *float64 `json:"from_y,omitempty"`
	ToX        *float64 `json:"to_x,omitempty"`
	ToY        *float64 `json:"to_y,omitempty"`
	DeltaX     *int64   `json:"dx,omitempty"`
	DeltaY     *int64   `json:"dy,omitempty"`
	Text       string   `json:"text,omitempty"`
	Keys       []string `json:"keys,omitempty"`
	DurationMS *int64   `json:"duration_ms,omitempty"`
}

type computerActionResultOutput struct {
	Index        int    `json:"index"`
	Kind         string `json:"kind"`
	Accepted     bool   `json:"accepted"`
	Reason       string `json:"reason,omitempty"`
	Detail       string `json:"detail,omitempty"`
	EventsPosted int    `json:"events_posted,omitempty"`
}

type computerActionOutput struct {
	ComputerSessionID string                       `json:"computer_session_id"`
	FrameID           string                       `json:"frame_id,omitempty"`
	Results           []computerActionResultOutput `json:"results"`
	Frame             *computerFrameOutput         `json:"frame,omitempty"`
	Error             *computerErrorOutput         `json:"error,omitempty"`
}

type computerStatusInput struct {
	ComputerSessionID string `json:"computer_session_id"`
}

type computerStatusOutput struct {
	ComputerSessionID        string                   `json:"computer_session_id"`
	State                    string                   `json:"state"`
	Controller               computerControllerOutput `json:"controller"`
	FreshObservationRequired bool                     `json:"fresh_observation_required"`
	HumanHold                bool                     `json:"human_hold,omitempty"`
	SuspensionReason         string                   `json:"suspension_reason,omitempty"`
	Recovery                 string                   `json:"recovery,omitempty"`
	Error                    *computerErrorOutput     `json:"error,omitempty"`
}

type computerStopInput struct {
	ComputerSessionID string `json:"computer_session_id"`
	IdempotencyKey    string `json:"idempotency_key"`
}

type computerStopOutput struct {
	ComputerSessionID        string                   `json:"computer_session_id"`
	State                    string                   `json:"state"`
	Controller               computerControllerOutput `json:"controller"`
	FreshObservationRequired bool                     `json:"fresh_observation_required"`
	Error                    *computerErrorOutput     `json:"error,omitempty"`
}

// registerComputerTools installs the Phase 1 LOCAL Computer MCP tools.
func (d *Daemon) registerComputerTools(s *mcp.Server, class CallerClass) {
	if computerBrokerStore(d.cfg.Store) == nil {
		return
	}
	d.registerComputerDisplays(s)
	d.registerComputerStart(s, class)
	d.registerComputerObserve(s, class)
	d.registerComputerAction(s, class)
	d.registerComputerStatus(s, class)
	d.registerComputerStop(s, class)
	d.registerPreviewTools(s, class)
}

// toolErrorResult renders a broker refusal as a model-visible error result:
// the typed output is produced by the generic wrapper with the error struct
// embedded, and IsError is set so the model can self-correct.
func toolErrorResult[Out any](err *computerError) (*mcp.CallToolResult, Out, error) {
	var zero Out
	wire := fmt.Sprintf("computer %s: %s", err.Category, err.Reason)
	if err.Detail != "" {
		wire += " (" + err.Detail + ")"
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: wire}},
		IsError: true,
	}, zero, errors.New(wire)
}

// addMultimodalTool uses the SDK's typed input path with Out=any. That keeps
// schema validation while intentionally omitting outputSchema and
// StructuredContent: metadata and image must remain sibling content blocks.
// OpenAI model adapters otherwise prefer StructuredContent and hide the image.
func addMultimodalTool[In, Out any](s *mcp.Server, tool *mcp.Tool, handler mcp.ToolHandlerFor[In, Out]) {
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		result, out, err := handler(ctx, req, in)
		if err != nil {
			return result, nil, err
		}
		if result == nil {
			result = &mcp.CallToolResult{}
		}
		metadata, err := json.Marshal(out)
		if err != nil {
			return nil, nil, fmt.Errorf("marshaling multimodal tool output: %w", err)
		}
		result.StructuredContent = nil
		result.Content = append([]mcp.Content{&mcp.TextContent{Text: string(metadata)}}, result.Content...)
		return result, nil, nil
	})
}

func sessionOutput(r hostipc.ComputerSessionStateResult, freshRequired bool) computerSessionOutput {
	return computerSessionOutput{
		ComputerSessionID:        r.ComputerSessionID,
		State:                    r.State,
		Controller:               computerControllerOutput{Kind: r.Controller, Holder: "engine", Channel: controllerChannel(r.Controller), Epoch: r.ControllerEpoch},
		FreshObservationRequired: freshRequired,
		HumanHold:                r.HumanHold,
		ArbiterInstance:          r.ArbiterInstance,
	}
}

func controllerChannel(kind string) string {
	if kind == "human" {
		return "local"
	}
	return "none"
}

func frameOutput(f *hostipc.ComputerObserveResult) *computerFrameOutput {
	if f == nil {
		return nil
	}
	w, h := 0, 0
	if f.Image != nil {
		w, h = f.Image.Width, f.Image.Height
	}
	return &computerFrameOutput{
		FrameID:            f.FrameID,
		DisplayID:          f.DisplayID,
		ImageWidth:         w,
		ImageHeight:        h,
		LogicalWidth:       int(f.LogicalWidth),
		LogicalHeight:      int(f.LogicalHeight),
		ScaleFactor:        f.ScaleFactor,
		OriginX:            f.OriginX,
		OriginY:            f.OriginY,
		CapturedAt:         f.CapturedAt,
		ArbiterInstance:    f.ArbiterInstance,
		ControllerEpoch:    f.ControllerEpoch,
		GeometryGeneration: f.GeometryGeneration,
		ExcludedWindows:    f.ExcludedWindows,
	}
}

type computerDisplaysInput struct{}
type computerDisplayOutput struct {
	DisplayID   string  `json:"display_id"`
	Label       string  `json:"label"`
	Main        bool    `json:"main"`
	Width       float64 `json:"width"`
	Height      float64 `json:"height"`
	ScaleFactor float64 `json:"scale_factor"`
	OriginX     float64 `json:"origin_x"`
	OriginY     float64 `json:"origin_y"`
}
type computerDisplaysOutput struct {
	Displays           []computerDisplayOutput `json:"displays"`
	GeometryGeneration int64                   `json:"geometry_generation"`
}

func (d *Daemon) registerComputerDisplays(s *mcp.Server) {
	tool := &mcp.Tool{Name: "computer_displays", Description: "List active Mac displays and their current logical geometry. This does not capture pixels or inject input.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)}}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, _ computerDisplaysInput) (*mcp.CallToolResult, computerDisplaysOutput, error) {
		if cerr := d.computerPreflight(); cerr != nil {
			return toolErrorResult[computerDisplaysOutput](cerr)
		}
		var targets hostipc.ComputerTargetsResult
		if cerr := d.engineRequest(ctx, d.engineConn(), hostipc.MethodComputerTargets, struct{}{}, &targets); cerr != nil {
			return toolErrorResult[computerDisplaysOutput](cerr)
		}
		out := computerDisplaysOutput{GeometryGeneration: targets.GeometryGeneration, Displays: make([]computerDisplayOutput, 0, len(targets.Targets))}
		for _, target := range targets.Targets {
			out.Displays = append(out.Displays, computerDisplayOutput{DisplayID: target.TargetID, Label: target.Label, Main: target.IsMain, Width: target.Geometry.Width, Height: target.Geometry.Height, ScaleFactor: target.Geometry.Scale, OriginX: target.Geometry.OriginX, OriginY: target.Geometry.OriginY})
		}
		return nil, out, nil
	})
}
func (d *Daemon) registerComputerStart(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "computer_start",
		Description: "Open a ComputerSession on the real display through the signed CodeBridge.app. " +
			"session_id is optional: omit it to automatically reuse or create a standalone desktop session for this caller, or pass an owned open ses_... from session_list or session_open. target_display_id defaults to 'main'. " +
			"One persistent Desktop Access grant is bound to the authenticated endpoint and reused until revoked; " +
			"macOS privacy permissions, display and app scope, human takeover, and per-event safety checks remain independent. " +
			"The session starts with controller none and requires a fresh observation before input.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in computerStartInput) (*mcp.CallToolResult, computerSessionOutput, error) {
		display := strings.TrimSpace(in.TargetDisplay)
		if display == "" {
			display = "main"
		}
		idemKey := strings.TrimSpace(in.IdempotencyKey)
		if idemKey == "" {
			idemKey = newComputerStartIdempotencyKey()
		}
		result, parentSessionID, cerr := d.startComputerSessionWithParent(ctx, string(class), strings.TrimSpace(in.SessionID), display, in.Input, in.AppSelectors, idemKey)
		if cerr != nil {
			return toolErrorResult[computerSessionOutput](cerr)
		}
		out := sessionOutput(result, true)
		out.SessionID = parentSessionID
		return nil, out, nil
	})
}

func (d *Daemon) registerComputerObserve(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "computer_observe",
		Description: "Capture one fresh frame of the display bound to the ComputerSession. " +
			"Returns the image plus frame metadata (frame_id, geometry, epoch) that computer_action must cite.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	addMultimodalTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in computerObserveInput) (*mcp.CallToolResult, computerObserveOutput, error) {
		frame, image, cerr := d.observeComputer(ctx, class, strings.TrimSpace(in.ComputerSessionID))
		if cerr != nil {
			return toolErrorResult[computerObserveOutput](cerr)
		}
		out := computerObserveOutput{
			ComputerSessionID: in.ComputerSessionID,
			Frame:             frameOutput(&frame),
		}
		for _, c := range frame.Cursors {
			out.Cursors = append(out.Cursors, computerCursorOutput{Kind: c.Kind, X: c.X, Y: c.Y})
		}
		var result *mcp.CallToolResult
		if len(image) > 0 && frame.Image != nil {
			result = &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.ImageContent{Data: image, MIMEType: frame.Image.MIME},
			}}
		}
		return result, out, nil
	})
}

func (d *Daemon) registerComputerAction(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name: "computer_action",
		Description: "Execute an ordered mouse, keyboard, text, scroll, drag, wait or click batch against the cited fresh frame through CodeBridge.app. " +
			"Every event is revalidated for frame age, controller epoch, geometry, focus, app scope, protected surfaces, TCC and human takeover before injection.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	addMultimodalTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in computerActionInput) (*mcp.CallToolResult, computerActionOutput, error) {
		if len(in.Actions) == 0 {
			return toolErrorResult[computerActionOutput](computerErr("invalid_state", "invalid_params", "at least one action is required"))
		}
		actions := make([]hostipc.ComputerAction, 0, len(in.Actions))
		for _, a := range in.Actions {
			actions = append(actions, hostipc.ComputerAction{
				Kind: a.Kind, X: a.X, Y: a.Y, Button: a.Button,
				FromX: a.FromX, FromY: a.FromY, ToX: a.ToX, ToY: a.ToY,
				DeltaX: a.DeltaX, DeltaY: a.DeltaY, Text: a.Text, Keys: a.Keys,
				DurationMS: a.DurationMS,
			})
		}
		result, image, cerr := d.actComputer(ctx, class, strings.TrimSpace(in.ComputerSessionID), strings.TrimSpace(in.FrameID), actions, in.ObserveAfter)
		if cerr != nil {
			return toolErrorResult[computerActionOutput](cerr)
		}
		out := computerActionOutput{
			ComputerSessionID: in.ComputerSessionID,
			FrameID:           in.FrameID,
			Results:           make([]computerActionResultOutput, 0, len(result.Results)),
			Frame:             frameOutput(result.Frame),
		}
		for _, r := range result.Results {
			out.Results = append(out.Results, computerActionResultOutput{
				Index: r.Index, Kind: r.Kind, Accepted: r.Accepted,
				Reason: r.Reason, Detail: r.Detail, EventsPosted: r.EventsPosted,
			})
		}
		var res *mcp.CallToolResult
		if len(image) > 0 && result.Frame != nil && result.Frame.Image != nil {
			res = &mcp.CallToolResult{Content: []mcp.Content{
				&mcp.ImageContent{Data: image, MIMEType: result.Frame.Image.MIME},
			}}
		}
		return res, out, nil
	})
}

func (d *Daemon) registerComputerStatus(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name:        "computer_status",
		Description: "Read the durable ComputerSession projection: state, controller, epoch, human hold.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in computerStatusInput) (*mcp.CallToolResult, computerStatusOutput, error) {
		record, cerr := d.statusComputerCtx(ctx, class, strings.TrimSpace(in.ComputerSessionID))
		if cerr != nil {
			return toolErrorResult[computerStatusOutput](cerr)
		}
		d.computerState.mu.Lock()
		reason := d.computerState.suspensions[record.ID]
		d.computerState.mu.Unlock()
		recovery := "observe_fresh_frame"
		if record.State == "closed" || record.State == "failed" {
			recovery = "open_new_session"
		} else if record.HumanHold {
			recovery = "remote_widget_takeover_or_resume"
			if reason == "localInputPreemption" || reason == "emergencyStop" {
				recovery = "local_human_resume_required"
			}
			if reason == "" {
				recovery = "open_new_session_after_app_reconnect"
			}
		}
		return nil, computerStatusOutput{
			ComputerSessionID:        record.ID,
			State:                    record.State,
			Controller:               computerControllerOutput{Kind: record.ControllerKind, Holder: record.ControllerHolder, Channel: record.ControllerChannel, Epoch: record.ControllerEpoch},
			FreshObservationRequired: record.State != "active" || record.ControllerKind != "agent",
			HumanHold:                record.HumanHold,
			SuspensionReason:         reason,
			Recovery:                 recovery,
		}, nil
	})
}

func (d *Daemon) registerComputerStop(s *mcp.Server, class CallerClass) {
	tool := &mcp.Tool{
		Name:        "computer_stop",
		Description: "Close the ComputerSession: the App releases any held input and the durable session goes terminal (controller none).",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in computerStopInput) (*mcp.CallToolResult, computerStopOutput, error) {
		record, cerr := d.stopComputer(ctx, class, strings.TrimSpace(in.ComputerSessionID))
		if cerr != nil {
			return toolErrorResult[computerStopOutput](cerr)
		}
		out := computerStopOutput{
			ComputerSessionID:        record.ID,
			State:                    record.State,
			Controller:               computerControllerOutput{Kind: record.ControllerKind, Holder: record.ControllerHolder, Channel: record.ControllerChannel, Epoch: record.ControllerEpoch},
			FreshObservationRequired: true,
		}
		return nil, out, nil
	})
}

// previewWidgetURI is the cache key for the live-desktop widget descriptor.
const previewWidgetURI = "ui://codebridge/live-desktop-v1.html"

//go:embed previewwidget.html
var previewWidgetHTML string

type previewHandoffInput struct {
	Capability string `json:"capability"`
}

type previewViewInput struct {
	ComputerSessionID string `json:"computer_session_id"`
	Control           bool   `json:"control,omitempty"`
}

func (d *Daemon) registerPreviewTools(s *mcp.Server, class CallerClass) {
	if computerBrokerStore(d.cfg.Store) == nil || d.preview == nil {
		return
	}
	// Widget resource: CSP domains stay empty; the bridge is the only channel.
	s.AddResource(&mcp.Resource{
		URI:      previewWidgetURI,
		Name:     "CodeBridge live desktop",
		MIMEType: "text/html;profile=mcp-app",
	}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      previewWidgetURI,
			MIMEType: "text/html;profile=mcp-app",
			Text:     previewWidgetHTML,
			Meta: mcp.Meta{"ui": map[string]any{
				"csp":           map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}},
				"prefersBorder": true,
			},
				"openai/ui":                map[string]any{"availableDisplayModes": []string{"inline", "fullscreen"}},
				"openai/widgetDescription": "Live Mac desktop preview. Remote control requires separate authorization.",
			},
		}}}, nil
	})
	viewMeta := mcp.Meta{}
	if class == CallerRemoteAI {
		viewMeta = mcp.Meta{
			"ui":                    map[string]any{"visibility": []string{"model", "app"}, "resourceUri": previewWidgetURI},
			"openai/outputTemplate": previewWidgetURI,
		}
	}
	mcp.AddTool(s, &mcp.Tool{
		Name: "preview_view",
		Description: "Open the live desktop preview widget for a ComputerSession: real-time H.264 video of the " +
			"session display plus, with control, remote Pause / Take over / Resume agent / Stop. Requires the same durable " +
			"desktop delegation as observe; the capability is delivered only in result _meta.",
		Meta:        viewMeta,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in previewViewInput) (*mcp.CallToolResult, previewBootstrapOutput, error) {
		widgetID, _ := req.Params.GetMeta()["openai/widgetSessionId"].(string)
		_ = widgetID
		out, capability, err := d.preview.startPreview(ctx, class, strings.TrimSpace(in.ComputerSessionID), in.Control)
		var cerr *computerError
		if errors.As(err, &cerr) {
			return toolErrorResult[previewBootstrapOutput](cerr)
		}
		if err != nil {
			return toolErrorResult[previewBootstrapOutput](computerErr("unavailable", "preview_start_failed", err.Error()))
		}
		result := &mcp.CallToolResult{Meta: mcp.Meta{
			"preview_capability": capability,
			"preview_control":    in.Control,
			"width":              out.Stream.Width,
			"height":             out.Stream.Height,
			"fps":                out.Stream.FPS,
			"video_codec":        out.Stream.VideoCodec,
			"preview_ice":        out.ice.widget(),
		}}
		return result, out, nil
	})
	appOnly := mcp.Meta{
		"ui":                      map[string]any{"visibility": []string{"app"}},
		"openai/widgetAccessible": true,
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "preview_handoff",
		Description: "UI-only: explicitly transfer an existing view-only preview to this widget. Revokes the old peer, mints a new capability, and rechecks owner/delegation; never transfers input authority.",
		Meta:        appOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in previewHandoffInput) (*mcp.CallToolResult, previewBootstrapOutput, error) {
		out, capability, err := d.preview.handoffPreview(ctx, class, in.Capability)
		var cerr *computerError
		if errors.As(err, &cerr) {
			return toolErrorResult[previewBootstrapOutput](cerr)
		}
		if err != nil {
			return toolErrorResult[previewBootstrapOutput](computerErr("unavailable", "preview_handoff_failed", err.Error()))
		}
		return &mcp.CallToolResult{Meta: mcp.Meta{
			"preview_capability": capability, "preview_control": false,
			"width": out.Stream.Width, "height": out.Stream.Height,
			"fps": out.Stream.FPS, "video_codec": out.Stream.VideoCodec,
			"preview_ice": out.ice.widget(),
		}}, out, nil
	})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "preview_signal",
		Description: "UI-only: exchange the widget WebRTC offer for the Mac answer (complete ICE in SDP). The answer returns only in result _meta.",
		Meta:        appOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in previewSignalInput) (*mcp.CallToolResult, struct{}, error) {
		widgetID, _ := req.Params.GetMeta()["openai/widgetSessionId"].(string)
		answer, _, err := d.preview.signalPreview(ctx, in, widgetID)
		if err != nil {
			return nil, struct{}{}, fmt.Errorf("preview signal: %s", err.Error())
		}
		return &mcp.CallToolResult{Meta: mcp.Meta{"preview_answer": answer}}, struct{}{}, nil
	})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "preview_status",
		Description: "UI-only: sanitized live preview state (connection, ICE, frames, fps). Never returns SDP, addresses or capability secrets.",
		Meta:        appOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in previewAuthInput) (*mcp.CallToolResult, previewStatusOutput, error) {
		out, err := d.preview.status(in)
		if err != nil {
			return nil, previewStatusOutput{}, fmt.Errorf("preview status: %s", err.Error())
		}
		return nil, out, nil
	})
	mcp.AddTool(s, &mcp.Tool{
		Name:        "preview_stop",
		Description: "UI-only: close the live preview session and stop the Mac-side stream.",
		Meta:        appOnly,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in previewAuthInput) (*mcp.CallToolResult, previewStatusOutput, error) {
		if _, err := d.preview.stop(in); err != nil {
			return nil, previewStatusOutput{}, fmt.Errorf("preview stop: %s", err.Error())
		}
		return nil, previewStatusOutput{}, nil
	})
}

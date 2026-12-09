package hostipc

// Computer operation service (daemon -> app), Host IPC v1.1. The frozen
// schemas live in schema/hostipc/v1/computer.json; this file is the Go
// binding the daemon uses to issue requests. The App implements them.
//
// Phase 1 local engine: open_session / observe / act / control /
// close_session are live. describe and targets stay unimplemented and the
// daemon never issues them; the broker derives what it needs from
// open_session/observe results.

type ComputerDisplayGeometry struct {
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Scale   float64 `json:"scale"`
	OriginX float64 `json:"origin_x"`
	OriginY float64 `json:"origin_y"`
}

type ComputerDisplayTarget struct {
	TargetID string                  `json:"target_id"`
	Kind     string                  `json:"kind"`
	Label    string                  `json:"label"`
	IsMain   bool                    `json:"is_main"`
	Geometry ComputerDisplayGeometry `json:"geometry"`
}

type ComputerTargetsResult struct {
	Targets            []ComputerDisplayTarget `json:"targets"`
	GeometryGeneration int64                   `json:"geometry_generation"`
}

// ComputerGrant wire object.
type ComputerGrant struct {
	Verbs        []string `json:"verbs"`
	AppSelectors []string `json:"app_selectors"`
}

// ComputerLease wire object.
type ComputerLease struct {
	Holder    string `json:"holder"`
	ExpiresAt string `json:"expires_at"`
}

// ComputerOpenSessionParams is the computer.open_session request.
type ComputerOpenSessionParams struct {
	ComputerSessionID string         `json:"computer_session_id"`
	SessionID         string         `json:"session_id,omitempty"`
	RunID             string         `json:"run_id,omitempty"`
	TargetID          string         `json:"target_id,omitempty"`
	Grants            ComputerGrant  `json:"grants"`
	Lease             *ComputerLease `json:"lease,omitempty"`
}

// ComputerSessionStateResult is the common session-shape result.
type ComputerSessionStateResult struct {
	ComputerSessionID  string `json:"computer_session_id"`
	State              string `json:"state"`
	Controller         string `json:"controller"`
	ControllerEpoch    int64  `json:"controller_epoch,omitempty"`
	ArbiterInstance    string `json:"arbiter_instance,omitempty"`
	GeometryGeneration int64  `json:"geometry_generation,omitempty"`
	HumanHold          bool   `json:"human_hold,omitempty"`
	Reason             string `json:"reason,omitempty"`
}

// ComputerObserveParams is the computer.observe request.
type ComputerObserveParams struct {
	ComputerSessionID string `json:"computer_session_id"`
}

// ComputerCursor is one observed cursor in an observe result.
type ComputerCursor struct {
	Kind    string  `json:"kind"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Display int64   `json:"display,omitempty"`
}

// ComputerImage describes the attachment image that follows the result.
type ComputerImage struct {
	MIME   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bytes  int    `json:"bytes"`
}

// ComputerObserveResult is the computer.observe result. AttachmentID binds
// the binary attachment frame that immediately follows this response.
type ComputerObserveResult struct {
	FrameID            string           `json:"frame_id"`
	GeometryGeneration int64            `json:"geometry_generation"`
	ControllerEpoch    int64            `json:"controller_epoch"`
	ArbiterInstance    string           `json:"arbiter_instance"`
	AttachmentID       string           `json:"attachment_id"`
	Image              *ComputerImage   `json:"image,omitempty"`
	Cursors            []ComputerCursor `json:"cursors,omitempty"`
	DisplayID          string           `json:"display_id,omitempty"`
	LogicalWidth       float64          `json:"logical_width,omitempty"`
	LogicalHeight      float64          `json:"logical_height,omitempty"`
	ScaleFactor        float64          `json:"scale_factor,omitempty"`
	OriginX            float64          `json:"origin_x,omitempty"`
	OriginY            float64          `json:"origin_y,omitempty"`
	CapturedAt         string           `json:"captured_at,omitempty"`
	ExcludedWindows    []string         `json:"excluded_windows,omitempty"`
	Reason             string           `json:"reason,omitempty"`
}

// ComputerAction is one action in a computer.act batch. Coordinates are in
// the image space of the cited frame.
type ComputerAction struct {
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

// ComputerActionResult is the per-action outcome of a computer.act batch.
// Accepted is false when the action was refused before any event was posted.
type ComputerActionResult struct {
	Index        int    `json:"index"`
	Kind         string `json:"kind"`
	Accepted     bool   `json:"accepted"`
	Reason       string `json:"reason,omitempty"`
	Detail       string `json:"detail,omitempty"`
	Epoch        int64  `json:"controller_epoch,omitempty"`
	Generation   int64  `json:"geometry_generation,omitempty"`
	EventsPosted int    `json:"events_posted,omitempty"`
}

// ComputerActParams is the computer.act request.
type ComputerActParams struct {
	ComputerSessionID string           `json:"computer_session_id"`
	FrameID           string           `json:"frame_id"`
	Actions           []ComputerAction `json:"actions"`
	ObserveAfter      bool             `json:"observe_after,omitempty"`
}

// ComputerActResult is the computer.act result.
type ComputerActResult struct {
	Results []ComputerActionResult `json:"results"`
	Frame   *ComputerObserveResult `json:"frame,omitempty"`
}

// ComputerControlParams is the computer.control request. Actor must be
// "agent" for acquire_agent (model path) and "human" for resume_agent; the
// App enforces that resume_agent never accepts a non-human actor.
type ComputerControlParams struct {
	ComputerSessionID string `json:"computer_session_id"`
	Op                string `json:"op"`
	Actor             string `json:"actor,omitempty"`
	FrameID           string `json:"frame_id,omitempty"`
}

// ComputerCloseSessionParams is the computer.close_session request.
type ComputerCloseSessionParams struct {
	ComputerSessionID string `json:"computer_session_id"`
}

// ComputerPreviewStartParams is the computer.preview_start request: begin
// continuous authenticated capture + H.264 encoding for one ComputerSession.
type ComputerPreviewStartParams struct {
	ComputerSessionID string `json:"computer_session_id"`
	TargetID          string `json:"target_id"`
	Control           bool   `json:"control"`
}

// ComputerPreviewStartResult reports the negotiated stream shape.
type ComputerPreviewStartResult struct {
	ComputerSessionID string `json:"computer_session_id"`
	Width             int    `json:"width"`
	Height            int    `json:"height"`
	FPS               int    `json:"fps"`
	VideoCodec        string `json:"video_codec"`
	Control           bool   `json:"control"`
	DisplayID         string `json:"display_id,omitempty"`
}

// ComputerPreviewFrameParams long-polls the next encoded sample. WaitMS
// bounds how long the App may hold the request open; 0 returns immediately.
type ComputerPreviewFrameParams struct {
	ComputerSessionID string `json:"computer_session_id"`
	WaitMS            int    `json:"wait_ms,omitempty"`
}

// ComputerPreviewFrameResult describes one H.264 Annex-B sample; the payload
// travels as the request response's binary attachment.
type ComputerPreviewFrameResult struct {
	ComputerSessionID string `json:"computer_session_id"`
	Sample            int64  `json:"sample,omitempty"`
	KeyFrame          bool   `json:"key_frame,omitempty"`
	TimestampUS       int64  `json:"timestamp_us,omitempty"`
	AttachmentID      string `json:"attachment_id,omitempty"`
	CaptureState      string `json:"capture_state,omitempty"`
	LastCompleteAgeMS int64  `json:"last_complete_age_ms,omitempty"`
}

// ComputerPreviewEventParams forwards one remote-human control decision or
// input event from the preview data channel into the engine arbiter. Op is
// pause | takeover | resume_agent | stop | link_lost | input.
type ComputerPreviewEventParams struct {
	ComputerSessionID string          `json:"computer_session_id"`
	Op                string          `json:"op"`
	Action            *ComputerAction `json:"action,omitempty"`
}

// ComputerPreviewEventResult reports the arbiter outcome for the event.
type ComputerPreviewEventResult struct {
	ComputerSessionID string `json:"computer_session_id"`
	Accepted          bool   `json:"accepted"`
	Reason            string `json:"reason,omitempty"`
	Controller        string `json:"controller,omitempty"`
	ControllerChannel string `json:"controller_channel,omitempty"`
	ControllerEpoch   int64  `json:"controller_epoch,omitempty"`
}

// ComputerPreviewStopParams stops the capture/encode pipeline.
type ComputerPreviewStopParams struct {
	ComputerSessionID string `json:"computer_session_id"`
}

// ComputerPreviewStopResult reports the stopped stream.
type ComputerPreviewStopResult struct {
	ComputerSessionID string `json:"computer_session_id"`
	Stopped           bool   `json:"stopped"`
}

// Computer operation error reasons carried in error.data.reason. These are
// the stable strings the daemon maps onto MCP error categories.
const (
	ComputerReasonUnspecified        = ""
	ComputerReasonEngineUnavailable  = "engine_unavailable"
	ComputerReasonNotNegotiated      = "computer_not_negotiated"
	ComputerReasonUnknownSession     = "unknown_session"
	ComputerReasonStaleFrame         = "stale_frame"
	ComputerReasonControllerChanged  = "controller_changed"
	ComputerReasonGeometryChanged    = "geometry_changed"
	ComputerReasonFrameExpired       = "frame_expired"
	ComputerReasonHumanHold          = "human_hold"
	ComputerReasonNotActive          = "not_active"
	ComputerReasonProtectedSurface   = "protected_surface"
	ComputerReasonOutOfScope         = "out_of_scope"
	ComputerReasonFocusChanged       = "focus_changed"
	ComputerReasonUnsupportedAction  = "unsupported_action_kind"
	ComputerReasonInvalidParams      = "invalid_params"
	ComputerReasonInputUnavailable   = "input_unavailable"
	ComputerReasonPermissionDenied   = "permission_denied"
	ComputerReasonDisplayUnavailable = "display_unavailable"
	ComputerReasonEnvironmentUnsafe  = "environment_unsafe"
	ComputerReasonTerminalSession    = "session_terminal"
	ComputerReasonHeldInputReleased  = "held_input_released"
)

// ErrorReason extracts data.reason from an *Error.
func ErrorReason(e *Error) string {
	if e == nil || e.Data == nil {
		return ComputerReasonUnspecified
	}
	return e.Data.Reason
}

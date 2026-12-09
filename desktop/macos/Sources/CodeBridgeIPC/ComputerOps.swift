import Foundation

/// Host IPC computer operation wire types (daemon -> app), hand-written
/// against schema/hostipc/v1/computer.json. The engine serves these over the
/// reporting connection once the daemon negotiates the `computer` capability.

/// Method names (frozen table).
public enum HostIPCComputerMethod {
    public static let describe = "computer.describe"
    public static let targets = "computer.targets"
    public static let openSession = "computer.open_session"
    public static let observe = "computer.observe"
    public static let act = "computer.act"
    public static let control = "computer.control"
    public static let closeSession = "computer.close_session"
    public static let previewStart = "computer.preview_start"
    public static let previewFrame = "computer.preview_frame"
    public static let previewEvent = "computer.preview_event"
    public static let previewStop = "computer.preview_stop"
}

// MARK: - Phase 2 live preview wire types

public struct ComputerPreviewStartParams: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var target_id: String
    public var control: Bool
    public init(computer_session_id: String, target_id: String, control: Bool) {
        self.computer_session_id = computer_session_id
        self.target_id = target_id
        self.control = control
    }
}

public struct ComputerPreviewStartResult: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var width: Int
    public var height: Int
    public var fps: Int
    public var video_codec: String
    public var control: Bool
    public var display_id: String?
    public init(computer_session_id: String, width: Int, height: Int, fps: Int, video_codec: String, control: Bool, display_id: String? = nil) {
        self.computer_session_id = computer_session_id
        self.width = width
        self.height = height
        self.fps = fps
        self.video_codec = video_codec
        self.control = control
        self.display_id = display_id
    }
}

public struct ComputerPreviewFrameParams: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var wait_ms: Int
    public init(computer_session_id: String, wait_ms: Int = 0) {
        self.computer_session_id = computer_session_id
        self.wait_ms = wait_ms
    }
}

public struct ComputerPreviewFrameResult: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var sample: Int64?
    public var key_frame: Bool?
    public var timestamp_us: Int64?
    public var attachment_id: String?
    public var capture_state: String?
    public var last_complete_age_ms: Int?
    public init(
        computer_session_id: String,
        sample: Int64? = nil,
        key_frame: Bool? = nil,
        timestamp_us: Int64? = nil,
        attachment_id: String? = nil,
        capture_state: String? = nil,
        last_complete_age_ms: Int? = nil
    ) {
        self.computer_session_id = computer_session_id
        self.sample = sample
        self.key_frame = key_frame
        self.timestamp_us = timestamp_us
        self.attachment_id = attachment_id
        self.capture_state = capture_state
        self.last_complete_age_ms = last_complete_age_ms
    }
}

public struct ComputerPreviewEventParams: Codable, Sendable {
    public var computer_session_id: String
    public var op: String
    public var action: ComputerActionWire?
    public init(computer_session_id: String, op: String, action: ComputerActionWire? = nil) {
        self.computer_session_id = computer_session_id
        self.op = op
        self.action = action
    }
}

public struct ComputerPreviewEventResult: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var accepted: Bool
    public var reason: String?
    public var controller: String?
    public var controller_channel: String?
    public var controller_epoch: Int64?
    public init(computer_session_id: String, accepted: Bool, reason: String? = nil, controller: String? = nil, controller_channel: String? = nil, controller_epoch: Int64? = nil) {
        self.computer_session_id = computer_session_id
        self.accepted = accepted
        self.reason = reason
        self.controller = controller
        self.controller_channel = controller_channel
        self.controller_epoch = controller_epoch
    }
}

public struct ComputerPreviewStopParams: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public init(computer_session_id: String) {
        self.computer_session_id = computer_session_id
    }
}

public struct ComputerPreviewStopResult: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var stopped: Bool
    public init(computer_session_id: String, stopped: Bool) {
        self.computer_session_id = computer_session_id
        self.stopped = stopped
    }
}

/// Capability name for the computer operation service.
public enum HostIPCCapabilityName {
    public static let computer = "computer"
}

/// Stable refusal reasons (mirrored in internal/hostipc/computerops.go).
public enum ComputerRefusal: String {
    case engineUnavailable = "engine_unavailable"
    case unknownSession = "unknown_session"
    case staleFrame = "stale_frame"
    case controllerChanged = "controller_changed"
    case geometryChanged = "geometry_changed"
    case frameExpired = "frame_expired"
    case humanHold = "human_hold"
    case notActive = "not_active"
    case protectedSurface = "protected_surface"
    case outOfScope = "out_of_scope"
    case focusChanged = "focus_changed"
    case unsupportedAction = "unsupported_action_kind"
    case invalidParams = "invalid_params"
    case inputUnavailable = "input_unavailable"
    case permissionDenied = "permission_denied"
    case displayUnavailable = "display_unavailable"
    case environmentUnsafe = "environment_unsafe"
    case sessionTerminal = "session_terminal"
}

public struct ComputerDisplayGeometry: Codable, Sendable {
    public var width: Double
    public var height: Double
    public var scale: Double
    public var origin_x: Double
    public var origin_y: Double
    public init(width: Double, height: Double, scale: Double, origin_x: Double, origin_y: Double) {
        self.width = width; self.height = height; self.scale = scale; self.origin_x = origin_x; self.origin_y = origin_y
    }
}

public struct ComputerDisplayTarget: Codable, Sendable {
    public var target_id: String
    public var kind: String
    public var label: String
    public var is_main: Bool
    public var geometry: ComputerDisplayGeometry
    public init(target_id: String, kind: String, label: String, is_main: Bool, geometry: ComputerDisplayGeometry) {
        self.target_id = target_id; self.kind = kind; self.label = label; self.is_main = is_main; self.geometry = geometry
    }
}

public struct ComputerTargetsResult: Codable, Sendable {
    public var targets: [ComputerDisplayTarget]
    public var geometry_generation: Int64
    public init(targets: [ComputerDisplayTarget], geometry_generation: Int64) {
        self.targets = targets; self.geometry_generation = geometry_generation
    }
}

/// computer.open_session params.
public struct ComputerOpenSessionParams: Codable, Sendable {
    public var computer_session_id: String
    public var session_id: String?
    public var run_id: String?
    public var target_id: String?
    public var grants: ComputerGrantWire?
    public var lease: ComputerLeaseWire?

    public init(
        computer_session_id: String,
        session_id: String? = nil,
        run_id: String? = nil,
        target_id: String? = nil,
        grants: ComputerGrantWire? = nil,
        lease: ComputerLeaseWire? = nil
    ) {
        self.computer_session_id = computer_session_id
        self.session_id = session_id
        self.run_id = run_id
        self.target_id = target_id
        self.grants = grants
        self.lease = lease
    }
}

public struct ComputerGrantWire: Codable, Sendable {
    public var verbs: [String]?
    public var app_selectors: [String]?

    public init(verbs: [String]? = nil, app_selectors: [String]? = nil) {
        self.verbs = verbs
        self.app_selectors = app_selectors
    }
}

public struct ComputerLeaseWire: Codable, Sendable {
    public var holder: String?
    public var expires_at: String?

    public init(holder: String? = nil, expires_at: String? = nil) {
        self.holder = holder
        self.expires_at = expires_at
    }
}

/// Shared session-state result shape.
public struct ComputerSessionStateResult: Codable, Sendable {
    public var computer_session_id: String
    public var state: String
    public var controller: String
    public var controller_epoch: Int64?
    public var arbiter_instance: String?
    public var geometry_generation: Int64?
    public var human_hold: Bool?
    public var reason: String?

    public init(
        computer_session_id: String,
        state: String,
        controller: String,
        controller_epoch: Int64? = nil,
        arbiter_instance: String? = nil,
        geometry_generation: Int64? = nil,
        human_hold: Bool? = nil,
        reason: String? = nil
    ) {
        self.computer_session_id = computer_session_id
        self.state = state
        self.controller = controller
        self.controller_epoch = controller_epoch
        self.arbiter_instance = arbiter_instance
        self.geometry_generation = geometry_generation
        self.human_hold = human_hold
        self.reason = reason
    }
}

/// computer.observe params.
public struct ComputerObserveParams: Codable, Sendable {
    public var computer_session_id: String

    public init(computer_session_id: String) {
        self.computer_session_id = computer_session_id
    }
}

/// computer.observe result.
public struct ComputerObserveResult: Codable, Sendable {
    public var frame_id: String
    public var geometry_generation: Int64
    public var controller_epoch: Int64
    public var arbiter_instance: String?
    public var attachment_id: String?
    public var image: ComputerImageWire?
    public var cursors: [ComputerCursorWire]?
    public var display_id: String?
    public var logical_width: Double?
    public var logical_height: Double?
    public var scale_factor: Double?
    public var origin_x: Double?
    public var origin_y: Double?
    public var captured_at: String?
    public var excluded_windows: [String]?
    public var reason: String?

    public init(
        frame_id: String,
        geometry_generation: Int64,
        controller_epoch: Int64,
        arbiter_instance: String? = nil,
        attachment_id: String? = nil,
        image: ComputerImageWire? = nil,
        cursors: [ComputerCursorWire]? = nil,
        display_id: String? = nil,
        logical_width: Double? = nil,
        logical_height: Double? = nil,
        scale_factor: Double? = nil,
        origin_x: Double? = nil,
        origin_y: Double? = nil,
        captured_at: String? = nil,
        excluded_windows: [String]? = nil,
        reason: String? = nil
    ) {
        self.frame_id = frame_id
        self.geometry_generation = geometry_generation
        self.controller_epoch = controller_epoch
        self.arbiter_instance = arbiter_instance
        self.attachment_id = attachment_id
        self.image = image
        self.cursors = cursors
        self.display_id = display_id
        self.logical_width = logical_width
        self.logical_height = logical_height
        self.scale_factor = scale_factor
        self.origin_x = origin_x
        self.origin_y = origin_y
        self.captured_at = captured_at
        self.excluded_windows = excluded_windows
        self.reason = reason
    }
}

public struct ComputerImageWire: Codable, Sendable {
    public var mime: String?
    public var width: Int?
    public var height: Int?
    public var bytes: Int?

    public init(mime: String? = nil, width: Int? = nil, height: Int? = nil, bytes: Int? = nil) {
        self.mime = mime
        self.width = width
        self.height = height
        self.bytes = bytes
    }
}

public struct ComputerCursorWire: Codable, Sendable {
    public var kind: String
    public var x: Double
    public var y: Double
    public var display: Int64?

    public init(kind: String, x: Double, y: Double, display: Int64? = nil) {
        self.kind = kind
        self.x = x
        self.y = y
        self.display = display
    }
}

/// computer.act wire action (image-space coordinates; mirrors the Go struct).
public struct ComputerActionWire: Codable, Sendable {
    public var kind: String
    public var x: Double?
    public var y: Double?
    public var button: String?
    public var from_x: Double?
    public var from_y: Double?
    public var to_x: Double?
    public var to_y: Double?
    public var dx: Int64?
    public var dy: Int64?
    public var text: String?
    public var keys: [String]?
    public var duration_ms: Int64?

    public init(
        kind: String,
        x: Double? = nil,
        y: Double? = nil,
        button: String? = nil,
        from_x: Double? = nil,
        from_y: Double? = nil,
        to_x: Double? = nil,
        to_y: Double? = nil,
        dx: Int64? = nil,
        dy: Int64? = nil,
        text: String? = nil,
        keys: [String]? = nil,
        duration_ms: Int64? = nil
    ) {
        self.kind = kind
        self.x = x
        self.y = y
        self.button = button
        self.from_x = from_x
        self.from_y = from_y
        self.to_x = to_x
        self.to_y = to_y
        self.dx = dx
        self.dy = dy
        self.text = text
        self.keys = keys
        self.duration_ms = duration_ms
    }
}

/// computer.act params.
public struct ComputerActParams: Codable, Sendable {
    public var computer_session_id: String
    public var frame_id: String
    public var actions: [ComputerActionWire]
    public var observe_after: Bool?

    public init(computer_session_id: String, frame_id: String, actions: [ComputerActionWire], observe_after: Bool? = nil) {
        self.computer_session_id = computer_session_id
        self.frame_id = frame_id
        self.actions = actions
        self.observe_after = observe_after
    }
}

/// Per-action outcome.
public struct ComputerActionResultWire: Codable, Sendable {
    public var index: Int
    public var kind: String
    public var accepted: Bool
    public var reason: String?
    public var detail: String?
    public var controller_epoch: Int64?
    public var geometry_generation: Int64?
    public var events_posted: Int?

    public init(
        index: Int,
        kind: String,
        accepted: Bool,
        reason: String? = nil,
        detail: String? = nil,
        controller_epoch: Int64? = nil,
        geometry_generation: Int64? = nil,
        events_posted: Int? = nil
    ) {
        self.index = index
        self.kind = kind
        self.accepted = accepted
        self.reason = reason
        self.detail = detail
        self.controller_epoch = controller_epoch
        self.geometry_generation = geometry_generation
        self.events_posted = events_posted
    }
}

/// computer.act result.
public struct ComputerActResult: Codable, Sendable {
    public var results: [ComputerActionResultWire]
    public var frame: ComputerObserveResult?

    public init(results: [ComputerActionResultWire], frame: ComputerObserveResult? = nil) {
        self.results = results
        self.frame = frame
    }
}

/// computer.control params.
public struct ComputerControlParams: Codable, Sendable {
    public var computer_session_id: String
    public var op: String
    public var actor: String?
    public var frame_id: String?

    public init(computer_session_id: String, op: String, actor: String? = nil, frame_id: String? = nil) {
        self.computer_session_id = computer_session_id
        self.op = op
        self.actor = actor
        self.frame_id = frame_id
    }
}

/// computer.close_session params.
public struct ComputerCloseSessionParams: Codable, Sendable {
    public var computer_session_id: String

    public init(computer_session_id: String) {
        self.computer_session_id = computer_session_id
    }
}

/// An error the engine can answer with: a JSON-RPC error code + a stable
/// reason carried in data.reason.
public struct ComputerEngineError: Error, Sendable {
    public let code: Int
    public let reason: String
    public let detail: String

    public init(code: Int = -32603, reason: ComputerRefusal, detail: String = "") {
        self.code = code
        self.reason = reason.rawValue
        self.detail = detail
    }

    public static func invalidParams(_ detail: String) -> ComputerEngineError {
        ComputerEngineError(code: -32602, reason: .invalidParams, detail: detail)
    }
}

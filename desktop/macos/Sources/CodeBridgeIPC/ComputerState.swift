import Foundation

/// Typed wire binding for the `computer.state` App→daemon reporting method (protocol minor 1,
/// capability `computer_state`).
///
/// Reporting is state only: these params never command input, grant control or carry pixels,
/// frame IDs, actor identity, grants or approval tokens. The App applies transitions locally
/// first and then sends on a serialized background queue; the daemon acknowledges after its
/// transaction. See `docs/v2/architecture.md` §5 and the architectural closure contract.
public enum ComputerStateBounds {
    /// `sequence`, `controller_epoch` and `geometry_generation` must fit a JSON-safe integer.
    public static let maxSafeInteger = 9_007_199_254_740_991
    /// Complete session snapshots per report.
    public static let maxSessions = 128
}

/// Why this state report was produced.
public enum ComputerStateReason: String, Codable, Equatable, Sendable {
    case reset
    case localInputPreemption = "local_input_preemption"
    case suspension
    case controllerChanged = "controller_changed"
    case geometryChanged = "geometry_changed"
    case permissionChanged = "permission_changed"
    case screenLock = "screen_lock"
    case screenSaver = "screen_saver"
    case displayOffAwake = "display_off_awake"
    case systemSleep = "system_sleep"
    case fastUserSwitch = "fast_user_switch"
    case emergencyStop = "emergency_stop"
    case sessionClosed = "session_closed"
    case unknown
}

/// The host environment the App observes (passively; no permission is ever requested here).
public enum ComputerStateEnvironment: String, Codable, Equatable, Sendable {
    case unknown
    case available
    case screenLocked = "screen_locked"
    case screenSaver = "screen_saver"
    case displayOffAwake = "display_off_awake"
    case systemSleep = "system_sleep"
    case offConsole = "off_console"

    /// A physically sleeping display may still be observable when ScreenCaptureKit proves a
    /// fresh non-blank frame. Lock, saver, sleep and off-console states remain fail-closed.
    public var permitsObservation: Bool { self == .available || self == .displayOffAwake }

    /// Synthetic input remains restricted to an unlocked, on-console desktop. In particular,
    /// input is never used to wake a physically sleeping display.
    public var permitsInputControl: Bool { self == .available }
}

public enum ComputerPermissionStatus: String, Codable, Equatable, Sendable {
    case granted
    case denied
    case unknown
}

/// Passive permission preflight results. `unknown` means "not proven", never "granted".
public struct ComputerStatePermissions: Codable, Equatable, Sendable {
    public var screen_recording: ComputerPermissionStatus
    public var accessibility: ComputerPermissionStatus
    public var input_monitoring: ComputerPermissionStatus

    public init(
        screenRecording: ComputerPermissionStatus,
        accessibility: ComputerPermissionStatus,
        inputMonitoring: ComputerPermissionStatus
    ) {
        self.screen_recording = screenRecording
        self.accessibility = accessibility
        self.input_monitoring = inputMonitoring
    }

    /// Fail-closed default used before/without a successful preflight.
    public static let unknown = ComputerStatePermissions(
        screenRecording: .unknown,
        accessibility: .unknown,
        inputMonitoring: .unknown
    )

    /// Observation needs only Screen Recording. Accessibility and Input Monitoring
    /// remain input-only privileges and must not be required for controller none.
    public var permitsObservation: Bool { screen_recording == .granted }

    public var permitsInput: Bool {
        screen_recording == .granted && accessibility == .granted && input_monitoring == .granted
    }

    public var allGranted: Bool { permitsInput }
}

public enum ComputerStateSessionState: String, Codable, Equatable, Sendable {
    case starting
    case active
    case suspended
    case closed
    case failed
}

public enum ComputerStateController: String, Codable, Equatable, Sendable {
    case none
    case agent
    case human
}

/// One complete Computer session snapshot. The App may only report sessions the daemon created;
/// it never invents a `computer_session_id`.
public struct ComputerStateSessionSnapshot: Codable, Equatable, Sendable {
    public var computer_session_id: String
    public var state: ComputerStateSessionState
    public var controller: ComputerStateController
    public var controller_epoch: Int
    public var geometry_generation: Int
    public var human_hold: Bool
    public var suspension_reason: String?

    public init(
        computerSessionID: String,
        state: ComputerStateSessionState,
        controller: ComputerStateController,
        controllerEpoch: Int,
        geometryGeneration: Int,
        humanHold: Bool,
        suspensionReason: String? = nil
    ) {
        self.computer_session_id = computerSessionID
        self.state = state
        self.controller = controller
        self.controller_epoch = controllerEpoch
        self.geometry_generation = geometryGeneration
        self.human_hold = humanHold
        self.suspension_reason = suspensionReason
    }
}

/// `computer.state` request params (snake_case on the wire).
public struct ComputerStateParams: Codable, Equatable, Sendable {
    public var arbiter_instance: String
    public var sequence: Int
    public var reason: ComputerStateReason
    public var environment: ComputerStateEnvironment
    public var permissions: ComputerStatePermissions
    public var sessions: [ComputerStateSessionSnapshot]

    public init(
        arbiterInstance: String,
        sequence: Int,
        reason: ComputerStateReason,
        environment: ComputerStateEnvironment,
        permissions: ComputerStatePermissions,
        sessions: [ComputerStateSessionSnapshot]
    ) {
        self.arbiter_instance = arbiterInstance
        self.sequence = sequence
        self.reason = reason
        self.environment = environment
        self.permissions = permissions
        self.sessions = sessions
    }

    public enum Validation: Equatable, Sendable {
        case valid
        case invalid(String)
    }

    /// Local fail-closed validation before the params are ever sent. The daemon enforces the same
    /// bounds; the App must not rely on that and must never emit an out-of-range report.
    public func validation() -> Validation {
        if UUID(uuidString: arbiter_instance) == nil {
            return .invalid("arbiter_instance must be a UUID")
        }
        guard sequence >= 1, sequence <= ComputerStateBounds.maxSafeInteger else {
            return .invalid("sequence \(sequence) is outside 1...\(ComputerStateBounds.maxSafeInteger)")
        }
        if sequence == 1 && reason != .reset { return .invalid("first report requires reset") }
        guard sessions.count <= ComputerStateBounds.maxSessions else {
            return .invalid("sessions \(sessions.count) exceeds \(ComputerStateBounds.maxSessions)")
        }
        var ids = Set<String>()
        var holders = 0
        for session in sessions {
            let id = session.computer_session_id
            if !id.hasPrefix("cmp_") || id.utf8.count <= 4 || id.utf8.count > 256 {
                return .invalid("computer_session_id must be a bounded daemon-created cmp_ id")
            }
            if !ids.insert(id).inserted { return .invalid("duplicate computer_session_id") }
            if reason == .reset && (session.state == .active || session.controller != .none) {
                return .invalid("reset must not carry active controller state")
            }
            if session.controller != .none {
                if session.state != .active || (session.controller == .agent && session.human_hold) {
                    return .invalid("controller and session state are inconsistent")
                }
                holders += 1
                if holders > 1 { return .invalid("one input holder per host is required") }
            }
            guard session.controller_epoch >= 0, session.controller_epoch <= ComputerStateBounds.maxSafeInteger else {
                return .invalid("controller_epoch \(session.controller_epoch) is out of range")
            }
            guard session.geometry_generation >= 0, session.geometry_generation <= ComputerStateBounds.maxSafeInteger else {
                return .invalid("geometry_generation \(session.geometry_generation) is out of range")
            }
            let observing = session.state == .active
            let controlling = session.controller != .none
            if observing && (!environment.permitsObservation || !permissions.permitsObservation) {
                return .invalid("active observation requires a capturable environment and Screen Recording granted")
            }
            if controlling && (!environment.permitsInputControl || !permissions.permitsInput) {
                return .invalid("input control requires an available environment and all input permissions granted")
            }
        }
        return .valid
    }

    /// First report of a connection: `reset`, sequence 1, no fabricated sessions.
    public static func reset(
        arbiterInstance: String,
        environment: ComputerStateEnvironment,
        permissions: ComputerStatePermissions,
        sessions: [ComputerStateSessionSnapshot] = []
    ) -> ComputerStateParams {
        ComputerStateParams(
            arbiterInstance: arbiterInstance,
            sequence: 1,
            reason: .reset,
            environment: environment,
            permissions: permissions,
            sessions: sessions
        )
    }
}

/// `computer.state` result: the daemon's acknowledgement.
public struct ComputerStateResult: Codable, Equatable, Sendable {
    public var arbiter_instance: String
    public var sequence: Int
    public var journal_pos: Int

    public init(arbiterInstance: String, sequence: Int, journalPos: Int) {
        self.arbiter_instance = arbiterInstance
        self.sequence = sequence
        self.journal_pos = journalPos
    }

    /// The ACK must echo this report's identity; anything else is a protocol violation.
    public func acknowledges(_ params: ComputerStateParams) -> Bool {
        journal_pos > 0 && arbiter_instance == params.arbiter_instance && sequence == params.sequence
    }
}

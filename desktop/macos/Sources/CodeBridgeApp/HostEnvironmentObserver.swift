import AppKit
import ApplicationServices
import CodeBridgeComputer
import CodeBridgeIPC
import CoreGraphics
import Foundation

/// Passive host lifecycle + permission observer for Computer state reporting.
///
/// It never requests a permission, installs an event tap, injects input or reads keystrokes: it
/// only consumes host-wide `NSWorkspace` lifecycle notifications (sleep/wake, session
/// resign/become active, display sleep/wake), plus the public `CGSessionCopyCurrentDictionary`
/// session state and the public permission **preflight** APIs (`CGPreflightScreenCaptureAccess`,
/// `AXIsProcessTrusted`, `CGPreflightListenEventAccess`) — none of which prompt. The observed
/// environment is a live projection of events, not a cached guess; the prompting variants
/// (`CGRequest*Access`, `AXIsProcessTrustedWithOptions`) are used only by the explicit acceptance
/// path, never here.
///
/// Permission readings are observations, not authority. macOS posts no public notification when a
/// grant changes, so this observer only re-reads permissions on lifecycle events and at
/// (re)connect; a future capture/input engine MUST re-check the relevant permission at the actual
/// capture/input boundary and fail closed (README §10). No privileged AX UI poll is used.
final class HostEnvironmentObserver {
    struct Observation {
        var environment: ComputerStateEnvironment
        var permissions: ComputerStatePermissions
        var reason: ComputerStateReason
    }

    /// The process-wide passive observer. The Phase 1 engine and the
    /// reporter share one host observation source (no parallel truths).
    static let shared = HostEnvironmentObserver(
        queue: DispatchQueue(label: "com.codebridge.app.host-observer", qos: .utility),
        deliver: { _ in }
    )

    private var suspensionSink: ((SuspensionReason) -> Void)?
    private var environmentListener: ((Observation) -> Void)?
    private let stateLock = NSLock()

    /// The engine installs this sink to receive lock/sleep/display/off-console
    /// transitions as suspension reasons (fail closed).
    func setSuspensionSink(_ sink: ((SuspensionReason) -> Void)?) {
        stateLock.lock()
        suspensionSink = sink
        stateLock.unlock()
    }

    /// The reporter installs this listener for environment/permission changes.
    func setEnvironmentListener(_ listener: ((Observation) -> Void)?) {
        stateLock.lock()
        environmentListener = listener
        stateLock.unlock()
    }

    /// Current environment projection (thread-safe read for the engine).
    func currentEnvironment() -> ComputerStateEnvironment {
        queue.sync { conditions.environment }
    }

    private struct Conditions {
        var systemSleep = false
        var offConsole = false
        var displayOffAwake = false
        /// The passive session dictionary could not be read and no session transition has been
        /// observed yet: report `unknown` rather than assuming the console session is available.
        var sessionUnknown = false

        /// Most restrictive condition wins: a sleeping host is never reported as merely off-console.
        var environment: ComputerStateEnvironment {
            if systemSleep { return .systemSleep }
            if offConsole { return .offConsole }
            if displayOffAwake { return .displayOffAwake }
            if sessionUnknown { return .unknown }
            return .available
        }
    }

    private let queue: DispatchQueue
    private let center: NotificationCenter
    private let deliver: (Observation) -> Void
    private var tokens: [(NotificationCenter, NSObjectProtocol)] = []
    private var conditions = Conditions()
    private var started = false

    init(
        queue: DispatchQueue,
        center: NotificationCenter = NSWorkspace.shared.notificationCenter,
        deliver: @escaping (Observation) -> Void
    ) {
        self.queue = queue
        self.center = center
        self.deliver = deliver
    }

    /// Registers the host-wide observers and emits the initial observation. Must run on `queue`.
    func start() {
        guard !started else { return }
        started = true
        // Public session keys prove off-console, not an unlocked desktop. Do not
        // interpret undocumented CGS dictionary keys or missing keys as safe.
        if let offConsole = Self.offConsole() {
            conditions.offConsole = offConsole
        }
        conditions.sessionUnknown = !conditions.offConsole
        register()
        publish(reason: .reset)
    }

    func stop() {
        guard started else { return }
        started = false
        for (notificationCenter, token) in tokens { notificationCenter.removeObserver(token) }
        tokens.removeAll()
    }

    /// Fresh snapshot for a (re)connect: current lifecycle projection + a new permission preflight.
    func currentObservation() -> Observation {
        Observation(environment: conditions.environment, permissions: Self.preflightPermissions(), reason: .reset)
    }

    // MARK: - Registration

    private func register() {
        observe(NSWorkspace.willSleepNotification, reason: .systemSleep) { $0.systemSleep = true }
        observe(NSWorkspace.didWakeNotification, reason: .unknown) { $0.systemSleep = false }
        observe(NSWorkspace.screensDidSleepNotification, reason: .displayOffAwake) { $0.displayOffAwake = true }
        observe(NSWorkspace.screensDidWakeNotification, reason: .unknown) { $0.displayOffAwake = false }
        // Public session resignation does not distinguish lock from user switch.
        // Report lost GUI authority conservatively, never invent a FUS verdict.
        observe(NSWorkspace.sessionDidResignActiveNotification, reason: .suspension) {
            $0.offConsole = true
            $0.sessionUnknown = false
        }
        observe(NSWorkspace.sessionDidBecomeActiveNotification, reason: .unknown) {
            $0.offConsole = false
            $0.sessionUnknown = false
        }
        observe(NSApplication.didChangeScreenParametersNotification, reason: .geometryChanged,
                center: .default) { _ in }
        observe(NSApplication.didBecomeActiveNotification, reason: .permissionChanged,
                center: .default) { _ in }
    }

    private func observe(
        _ name: Notification.Name,
        reason: ComputerStateReason,
        center notificationCenter: NotificationCenter? = nil,
        apply: @escaping (inout Conditions) -> Void
    ) {
        let notificationCenter = notificationCenter ?? center
        let token = notificationCenter.addObserver(forName: name, object: nil, queue: nil) { [weak self] _ in
            guard let self else { return }
            self.queue.async { [weak self] in
                guard let self, self.started else { return }
                apply(&self.conditions)
                self.publish(reason: reason)
            }
        }
        tokens.append((notificationCenter, token))
    }

    private func publish(reason: ComputerStateReason) {
        let observation = Observation(environment: conditions.environment, permissions: Self.preflightPermissions(), reason: reason)
        stateLock.lock()
        let listener = environmentListener
        let sink = suspensionSink
        stateLock.unlock()
        // The engine learns the suspension-class reason (fail closed).
        if let suspensionReason = Self.suspensionReason(for: reason, environment: observation.environment) {
            sink?(suspensionReason)
        }
        listener?(observation)
        deliver(observation)
    }

    /// The environment determines the reason when the environment itself is the cause.
    private static func reason(
        _ requested: ComputerStateReason,
        for environment: ComputerStateEnvironment
    ) -> ComputerStateReason {
        switch environment {
        case .screenLocked: return .screenLock
        case .offConsole: return requested == .reset ? .reset : .suspension
        case .displayOffAwake: return .displayOffAwake
        case .systemSleep: return .systemSleep
        case .screenSaver: return .screenSaver
        case .available, .unknown: return requested
        }
    }

    /// Maps an observation reason + environment onto the engine suspension
    /// reason (fail closed). nil = not a suspension-class transition.
    private static func suspensionReason(
        for requested: ComputerStateReason,
        environment: ComputerStateEnvironment
    ) -> SuspensionReason? {
        switch environment {
        case .systemSleep: return .sleep
        case .offConsole: return .fastUserSwitch
        case .screenLocked: return .screenLock
        case .screenSaver: return .screenSaver
        case .displayOffAwake: return .displayChange
        case .available, .unknown:
            return requested == .geometryChanged ? .displayChange : nil
        }
    }

    // MARK: - Passive preflight

    private static func preflightPermissions() -> ComputerStatePermissions {
        ComputerStatePermissions(
            screenRecording: CGPreflightScreenCaptureAccess() ? .granted : .denied,
            accessibility: AXIsProcessTrusted() ? .granted : .denied,
            inputMonitoring: CGPreflightListenEventAccess() ? .granted : .denied
        )
    }

    /// Only documented public keys are consumed. An unreadable dictionary or
    /// absent key cannot establish GUI availability. Lock/saver distinction is
    /// not available through this passive public observer; initial on-console
    /// state stays unknown until a public session-active notification.
    private static func offConsole() -> Bool? {
        guard let session = CGSessionCopyCurrentDictionary(),
              let onConsole = (session as NSDictionary)[kCGSessionOnConsoleKey as String] as? Bool
        else { return nil }
        return !onConsole
    }
}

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
/// resign/become active, display sleep/wake), the public distributed lock / screen-saver
/// notifications (`com.apple.screenIsLocked`, `com.apple.screenIsUnlocked`,
/// `com.apple.screensaver.didstart`, `com.apple.screensaver.didstop`), the public
/// `CGSessionCopyCurrentDictionary` session state and the public permission **preflight** APIs
/// (`CGPreflightScreenCaptureAccess`, `AXIsProcessTrusted`, `CGPreflightListenEventAccess`) —
/// none of which prompt. The observed environment is a live projection of events, not a cached
/// guess; the prompting variants (`CGRequest*Access`, `AXIsProcessTrustedWithOptions`) are used
/// only by the explicit acceptance path, never here.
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

    private let queue: DispatchQueue
    private let center: NotificationCenter
    private let deliver: (Observation) -> Void
    private var tokens: [(NotificationCenter, NSObjectProtocol)] = []
    private var conditions = HostEnvironmentConditions()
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
        let session = Self.sessionDictionary()
        if let offConsole = HostEnvironmentSession.isOffConsole(session) {
            conditions.offConsole = offConsole
        }
        conditions.sessionUnknown = !conditions.offConsole
        // A dictionary that already proves a lock at (re)connect must not be reported as merely
        // unknown: the lock latch is set here and only its notification clears it.
        conditions = HostEnvironmentReconciler.reconcile(conditions: conditions, sessionDict: session)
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
        observe(NSWorkspace.willSleepNotification) {
            $0.systemSleep = true
            return .systemSleep
        }
        observe(NSWorkspace.didWakeNotification) {
            $0.systemSleep = false
            return .unknown
        }
        observe(NSWorkspace.screensDidSleepNotification) {
            $0.displayOffAwake = true
            return .displayOffAwake
        }
        observe(NSWorkspace.screensDidWakeNotification) {
            $0.displayOffAwake = false
            // Waking invalidates every frame captured while the physical display was off.
            return .displayOffAwake
        }
        // Public session resignation does not distinguish lock from user switch; the resolver keeps
        // the conservative off-console verdict and reports the lock latch when it is set.
        observe(NSWorkspace.sessionDidResignActiveNotification) { conditions in
            let decision = HostEnvironmentReconciler.resignActive(
                conditions: conditions,
                sessionDict: Self.sessionDictionary()
            )
            conditions = decision.conditions
            return decision.reason
        }
        observe(NSWorkspace.sessionDidBecomeActiveNotification) {
            $0.offConsole = false
            $0.sessionUnknown = false
            return .unknown
        }
        // Public, non-prompting distributed notifications — the same signals the Phase 0
        // LockStateProbe consumed. They are the only authority that clears a lock/saver latch.
        let distributed = DistributedNotificationCenter.default()
        observe(Notification.Name("com.apple.screenIsLocked"), center: distributed) {
            $0.screenLocked = true
            return .screenLock
        }
        observe(Notification.Name("com.apple.screenIsUnlocked"), center: distributed) {
            $0.screenLocked = false
            return .screenLock
        }
        observe(Notification.Name("com.apple.screensaver.didstart"), center: distributed) {
            $0.screenSaver = true
            return .screenSaver
        }
        observe(Notification.Name("com.apple.screensaver.didstop"), center: distributed) {
            $0.screenSaver = false
            return .screenSaver
        }
        observe(NSApplication.didChangeScreenParametersNotification, center: .default) { _ in
            .geometryChanged
        }
        observe(NSApplication.didBecomeActiveNotification, center: .default) { _ in
            .permissionChanged
        }
    }

    /// Registers one notification as a condition transition. `resolve` mutates the latches and
    /// returns the reason the resulting observation reports.
    private func observe(
        _ name: Notification.Name,
        center notificationCenter: NotificationCenter? = nil,
        resolve: @escaping (inout HostEnvironmentConditions) -> ComputerStateReason
    ) {
        let notificationCenter = notificationCenter ?? center
        let token = notificationCenter.addObserver(forName: name, object: nil, queue: nil) { [weak self] _ in
            guard let self else { return }
            self.queue.async { [weak self] in
                guard let self, self.started else { return }
                let reason = resolve(&self.conditions)
                self.publish(reason: reason)
            }
        }
        tokens.append((notificationCenter, token))
    }

    private func publish(reason requested: ComputerStateReason) {
        // Reconcile on every publish: a dictionary read can prove a lock that no distributed
        // notification announced. Fail toward locked — a dictionary read never clears a latch.
        let wasLocked = conditions.screenLocked
        conditions = HostEnvironmentReconciler.reconcile(
            conditions: conditions,
            sessionDict: Self.sessionDictionary()
        )
        let reason: ComputerStateReason = conditions.screenLocked && !wasLocked ? .screenLock : requested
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
            return requested == .geometryChanged || requested == .displayOffAwake ? .displayChange : nil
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

    /// The public session dictionary, or nil when this process has no GUI session to read.
    private static func sessionDictionary() -> [String: Any]? {
        CGSessionCopyCurrentDictionary() as? [String: Any]
    }
}

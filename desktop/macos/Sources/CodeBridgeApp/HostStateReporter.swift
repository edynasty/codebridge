import CodeBridgeIPC
import Dispatch
import Foundation

/// Production Computer state reporter + engine request server (Phase 1).
///
/// The signed App tells the daemon what it observes about host safety state
/// and serves the daemon's computer.* operation requests over ONE
/// authenticated persistent connection (HostIPCSession, full-duplex).
///
/// Contract (architectural closure 2026-10-04 + Phase 1 LOCAL):
///
/// - role `app`, negotiated capability `computer_state` (and `computer`
///   when the daemon offers the operation service); minor >= 1. Any
///   handshake, capability or report failure means no Computer capability:
///   the engine drops agent control locally and reporting restarts fail
///   closed.
/// - A new `arbiter_instance` per connection; the first report of every
///   connection is `reset` (sequence 1), then contiguous acknowledged
///   sequence numbers.
/// - The passive observer applies host conditions before publishing each
///   transition. Engine transitions (controller changes, preemption,
///   suspension, close) are reported with the complete session snapshot
///   set: the App never invents a session id the daemon did not create.
/// - The idle socket is watched by the session reader; the daemon is never
///   polled for authority.
///
/// Threading: the reporter owns its serial queue; the session's reader
/// thread dispatches daemon -> app engine requests into the engine. Both
/// directions share the one connection.
/// Thread-safe result box for the reporter's synchronous send bridge.
final class LockedResultBox {
    private let lock = NSLock()
    private(set) var error: Error?
    private var done = false

    func succeed() {
        lock.lock()
        done = true
        lock.unlock()
    }

    func fail(_ err: Error) {
        lock.lock()
        if !done {
            error = err
            done = true
        }
        lock.unlock()
    }
}

final class HostStateReporter {
    private let queue = DispatchQueue(label: "com.codebridge.app.host-state", qos: .utility)
    private let socketPath: String
    private let reconnectDelay: TimeInterval = 5
    private let engine: ComputerEngine

    // Reporter-queue state.
    private var session: HostIPCSession?
    private var arbiterInstance = ""
    private var sequence = 0
    private var lastSent: ComputerStateParams?
    private var observer: HostEnvironmentObserver?
    private var detail = "not started"
    private var running = false

    private let lock = NSLock()
    private var stopRequested = false
    // Engine transitions that still need a report.
    private var engineDirty = false
    // Human-visible approval hook (menu refresh only; never authority).
    private var approvalNotificationListener: (() -> Void)?

    init(socketPath: String = HostIPCPaths.socketPath, engine: ComputerEngine) {
        self.socketPath = socketPath
        self.engine = engine
        engine.setReportListener { [weak self] in
            self?.markEngineDirty()
        }
    }

    /// Starts reporting. Idempotent.
    func start() {
        queue.async { [self] in
            guard !running else { return }
            running = true
            setStopRequested(false)
            let observer = HostEnvironmentObserver.shared
            self.observer = observer
            observer.setEnvironmentListener { [weak self] observation in
                self?.queue.async { self?.handleObservation(observation) }
            }
            runLoop()
        }
    }

    /// Requests a graceful stop. Process exit also closes the socket, firing
    /// daemon recovery.
    func stop() {
        setStopRequested(true)
        queue.async { [self] in
            observer?.setEnvironmentListener(nil)
            observer = nil
            session?.shutdown()
            session = nil
            running = false
            log("stopped")
        }
    }

    // MARK: - Approval notifications

    /// Registers a hook invoked when the daemon posts a `notify.post` kind=approval
    /// notification. The hook runs on the session's reader thread; the app only marks
    /// its read-only approval view stale — no authority is ever derived from a
    /// notification (the daemon's store stays the single authority).
    func setApprovalNotificationListener(_ listener: (() -> Void)?) {
        lock.lock()
        approvalNotificationListener = listener
        lock.unlock()
    }

    private func handleNotification(_ notification: JSONRPCNotification) {
        guard let post = NotifyPostParams.decode(notification),
              post.kind == HostIPCNotificationKind.approval
        else { return }
        lock.lock()
        let listener = approvalNotificationListener
        lock.unlock()
        listener?()
    }

    // MARK: - Connection lifecycle

    private func runLoop() {
        while !isStopRequested {
            guard let established = connectAndHandshake() else {
                log("Computer reporting unavailable: \(detail)")
                waitBeforeRetry()
                continue
            }
            log("connected to \(socketPath); arbiter \(arbiterInstance); capabilities \(established.grantedCapabilities)")

            // First report of every connection: reset with the currently
            // observed snapshot. The engine reports only sessions the daemon
            // created (ids from computer.open_session); a fresh connection
            // restarts the engine's arbiter identity.
            let observation = HostEnvironmentObserver.shared.currentObservation()
            guard sendReset(observation) else {
                disconnect(detail: "reset report failed: \(detail)")
                waitBeforeRetry()
                continue
            }

            // Serve engine requests when the daemon negotiated the computer
            // operation capability.
            if established.grantedCapabilities.contains(HostIPCCapabilityName.computer) {
                registerEngineHandlers(on: session!)
            } else {
                log("daemon did not grant the computer operation capability; engine requests are not served")
            }

            idle: while !isStopRequested {
                // The session reader delivers responses and disconnects on its
                // own thread; this loop only observes liveness and paces engine
                // transitions (it must not block the reporter queue with
                // long sleeps that starve queue.async work).
                if let session, !session.isConnected {
                    disconnect(detail: "peer closed the connection")
                    break idle
                }
                if isEngineDirty {
                    if !sendEngineSnapshot(reason: .controllerChanged) {
                        disconnect(detail: "engine state report failed: \(detail)")
                        break idle
                    }
                }
                Thread.sleep(forTimeInterval: 0.1)
            }
            if !isStopRequested {
                waitBeforeRetry()
            }
        }
    }

    private func connectAndHandshake() -> HostIPCSession.Established? {
        var configuration = HostIPCSession.Configuration(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: [HostIPCCapability.computerState, HostIPCCapabilityName.computer, HostIPCCapability.credentials]
        )
        // Daemon -> app notifications (notify.post): refresh the app's read-only
        // approval view. A notification is never an authority source.
        configuration.onNotification = { [weak self] notification in
            self?.handleNotification(notification)
        }
        let session = HostIPCSession(configuration: configuration)
        arbiterInstance = UUID().uuidString
        sequence = 0
        lastSent = nil
        do {
            let established = try session.connect(arbiterInstance: arbiterInstance)
            self.session = session
            // Disconnect observation is liveness polling in the idle loop: the
            // session reader thread cannot hand work to this serial queue while
            // runLoop occupies it.
            return established
        } catch {
            session.shutdown()
            detail = "connect failed: \(error)"
            return nil
        }
    }

    private func disconnect(detail: String) {
        self.detail = detail
        session?.shutdown()
        session = nil
        log(detail)
        // The engine drops all local authority on IPC loss; a new connection
        // re-binds with a fresh arbiter instance.
        engine.handleConnectionLoss()
    }

    private func waitBeforeRetry() {
        let deadline = Date().addingTimeInterval(reconnectDelay)
        while !isStopRequested, Date() < deadline {
            Thread.sleep(forTimeInterval: 0.25)
        }
    }

    // MARK: - Observations and engine transitions

    private func handleObservation(_ observation: HostEnvironmentObserver.Observation) {
        guard session != nil else { return }
        let environmentChanged = lastSent?.environment != observation.environment
        let permissionsChanged = lastSent?.permissions != observation.permissions
        let geometryChanged = observation.reason == .geometryChanged
        guard environmentChanged || permissionsChanged || geometryChanged else { return }
        let reason: ComputerStateReason = permissionsChanged && !environmentChanged && !geometryChanged
            ? .permissionChanged : observation.reason
        if !send(reason: reason, environment: observation.environment, permissions: observation.permissions) {
            disconnect(detail: "state report failed: \(detail)")
        }
    }

    private func markEngineDirty() {
        lock.lock()
        engineDirty = true
        lock.unlock()
    }

    private var isEngineDirty: Bool {
        lock.lock()
        defer { lock.unlock() }
        return engineDirty
    }

    private func clearEngineDirty() {
        lock.lock()
        engineDirty = false
        lock.unlock()
    }

    private func sendEngineSnapshot(reason: ComputerStateReason) -> Bool {
        clearEngineDirty()
        let observation = HostEnvironmentObserver.shared.currentObservation()
        return send(reason: reason, environment: observation.environment, permissions: observation.permissions)
    }

    private func sendReset(_ observation: HostEnvironmentObserver.Observation) -> Bool {
        send(
            reason: .reset,
            environment: observation.environment,
            permissions: observation.permissions,
            force: true
        )
    }

    private func send(
        reason: ComputerStateReason,
        environment: ComputerStateEnvironment,
        permissions: ComputerStatePermissions,
        force: Bool = false
    ) -> Bool {
        guard let session else {
            detail = "not connected"
            return false
        }
        let params = ComputerStateParams(
            arbiterInstance: arbiterInstance,
            sequence: sequence + 1,
            reason: reason,
            environment: environment,
            permissions: permissions,
            sessions: engine.sessionSnapshots()
        )
        if case .invalid(let invalidReason) = params.validation() {
            detail = "refusing to send invalid params: \(invalidReason)"
            return false
        }
        // Synchronous bridge: the reporter queue owns ordering; the session
        // demuxes the ACK onto its pending map. A timeout IS a failure: an
        // ACK that never arrived must never be treated as committed.
        let semaphore = DispatchSemaphore(value: 0)
        let sendBox = LockedResultBox()
        Task { [session] in
            do {
                _ = try await session.computerState(params)
                sendBox.succeed()
                semaphore.signal()
            } catch {
                sendBox.fail(error)
                semaphore.signal()
            }
        }
        if semaphore.wait(timeout: .now() + 10) == .timedOut {
            detail = "computer.state timed out waiting for the ACK"
            return false
        }
        if let sendError = sendBox.error {
            detail = "computer.state failed: \(sendError)"
            return false
        }
        sequence = params.sequence
        lastSent = params
        detail = "acknowledged sequence \(sequence)"
        log("\(params.reason.rawValue) -> \(params.environment.rawValue) ack seq \(sequence)")
        return true
    }

    // MARK: - Engine request serving

    private func registerEngineHandlers(on session: HostIPCSession) {
        session.serve(HostIPCComputerMethod.openSession) { [engine] params in
            guard let params else { throw ComputerEngineError.invalidParams("missing params") }
            let decoded = try JSONDecoder().decode(ComputerOpenSessionParams.self, from: try JSONEncoder().encode(params))
            let result = try engine.handleOpenSession(decoded)
            return (try JSONValue.from(result), nil)
        }
        session.serve(HostIPCComputerMethod.observe) { [engine] params in
            guard let params else { throw ComputerEngineError.invalidParams("missing params") }
            let decoded = try JSONDecoder().decode(ComputerObserveParams.self, from: try JSONEncoder().encode(params))
            let outcome = try engine.handleObserve(decoded)
            let value = try JSONValue.from(outcome.result)
            let attachment = AttachmentMeta(
                attachmentID: outcome.result.attachment_id ?? "att",
                mime: "image/png",
                bytes: outcome.png.count
            )
            return (value, (attachment, outcome.png))
        }
        session.serve(HostIPCComputerMethod.act) { [engine] params in
            guard let params else { throw ComputerEngineError.invalidParams("missing params") }
            let decoded = try JSONDecoder().decode(ComputerActParams.self, from: try JSONEncoder().encode(params))
            let result = try engine.handleAct(decoded)
            return (try JSONValue.from(result), nil)
        }
        session.serve(HostIPCComputerMethod.control) { [engine] params in
            guard let params else { throw ComputerEngineError.invalidParams("missing params") }
            let decoded = try JSONDecoder().decode(ComputerControlParams.self, from: try JSONEncoder().encode(params))
            let result = try engine.handleControl(decoded)
            return (try JSONValue.from(result), nil)
        }
        session.serve(HostIPCComputerMethod.closeSession) { [engine] params in
            guard let params else { throw ComputerEngineError.invalidParams("missing params") }
            let decoded = try JSONDecoder().decode(ComputerCloseSessionParams.self, from: try JSONEncoder().encode(params))
            let result = try engine.handleCloseSession(decoded)
            return (try JSONValue.from(result), nil)
        }
    }

    // MARK: - Stop flag

    private func setStopRequested(_ value: Bool) {
        lock.lock()
        stopRequested = value
        lock.unlock()
    }

    private var isStopRequested: Bool {
        lock.lock()
        defer { lock.unlock() }
        return stopRequested
    }

    // MARK: - Diagnostics

    private var lastLoggedDetail: String?

    private func log(_ message: String) {
        guard message != lastLoggedDetail else { return }
        lastLoggedDetail = message
        FileHandle.standardError.write(Data("CodeBridge host-state: \(message)\n".utf8))
    }
}

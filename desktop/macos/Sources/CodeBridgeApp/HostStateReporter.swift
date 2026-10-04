import CodeBridgeIPC
import Dispatch
import Foundation

/// Passive production Computer state reporter.
///
/// The signed App tells the daemon what it observes about host safety state over an authenticated,
/// persistent `computer.state` connection. Contract (architectural closure, 2026-10-04):
///
/// - role `app`, negotiated capability `computer_state`, protocol minor >= 1. If the handshake,
///   capability or any report fails, the app has **no Computer capability**: it revokes local
///   state and reports nothing (fail closed).
/// - A new `arbiter_instance` per connection; the first report of every connection is `reset`
///   (sequence 1), then contiguous acknowledged sequence numbers on one serial queue.
/// - The passive observer applies host conditions before publishing each transition.
///   This checkpoint has no native Computer sessions or injection authority.
/// - The idle socket is watched with a public-API read for EOF. The daemon is never polled for
///   authority and no lease/health request is used as a liveness signal.
/// - `sessions` stays empty: no Computer session capability exists in this checkpoint, so the App
///   must not fabricate an active session, controller or operation support.
///
/// Threading: one reporter queue owns IPC; a separate observer queue applies host events.
/// A bounded FIFO preserves detected safety transitions. Overflow disconnects and reconciles
/// through a new conservative reset rather than silently coalescing away lock/wake events.
final class HostStateReporter {
    /// Observed environment + permission preflight. Produced on the observer queue.
    typealias Observation = HostEnvironmentObserver.Observation

    private let queue = DispatchQueue(label: "com.codebridge.app.host-state", qos: .utility)
    private let observerQueue = DispatchQueue(label: "com.codebridge.app.host-observer", qos: .utility)
    private let lock = NSLock()
    private let socketPath: String
    private let idleReadTimeout: TimeInterval = 0.5
    private let reconnectDelay: TimeInterval = 5

    // Reporter-queue state.
    private var client: HostIPCClient?
    private var observer: HostEnvironmentObserver?
    private var arbiterInstance = ""
    private var sequence = 0
    private var lastSent: ComputerStateParams?
    private var lastLoggedDetail: String?
    private var detail = "not started"
    private var running = false

    // Cross-queue state (lock-protected).
    private var pending: [Observation] = []
    private var pendingIndex = 0
    private var pendingOverflow = false
    private let pendingLimit = 128
    private var stopRequested = false

    init(socketPath: String = HostIPCPaths.socketPath) {
        self.socketPath = socketPath
    }

    /// Starts reporting. Idempotent; must be called from the main thread.
    func start() {
        queue.async { [self] in
            guard !self.running else { return }
            self.running = true
            self.setStopRequested(false)
            let observer = HostEnvironmentObserver(queue: self.observerQueue) { [weak self] observation in
                self?.record(observation)
            }
            self.observer = observer
            self.observerQueue.sync { observer.start() }
            self.runLoop()
        }
    }

    /// Requests a graceful stop without blocking the main thread. This reporter has no
    /// injection authority. Process exit also closes the socket, firing daemon recovery.
    func stop() {
        setStopRequested(true)
        queue.async {
            if let observer = self.observer {
                self.observerQueue.sync { observer.stop() }
            }
            self.observer = nil
            self.discardPendingObservations()
            self.client?.close()
            self.client = nil
            self.running = false
            self.log("stopped")
        }
    }

    // MARK: - Connection lifecycle

    private func runLoop() {
        while !isStopRequested {
            guard let connection = connectAndHandshake() else {
                discardPendingObservations()
                log("Computer reporting unavailable: \(detail)")
                waitBeforeRetry()
                continue
            }
            client = connection
            arbiterInstance = UUID().uuidString
            sequence = 0
            lastSent = nil
            log("connected to \(socketPath); arbiter \(arbiterInstance)")

            // First report of every connection: reset with the currently observed snapshot.
            discardPendingObservations()
            let observation = currentObservation()
            guard sendReset(observation) else {
                disconnect(detail: "reset report failed: \(detail)")
                waitBeforeRetry()
                continue
            }

            idle: while !isStopRequested {
                if takeOverflow() {
                    disconnect(detail: "host observation queue overflow; resetting fail closed")
                    break idle
                }
                if let observation = takePendingObservation() {
                    if let next = params(for: observation) {
                        if !send(next) {
                            disconnect(detail: "state report failed: \(detail)")
                            break idle
                        }
                    }
                    continue
                }
                do {
                    switch try connection.receiveInbound(timeout: idleReadTimeout) {
                    case .peerClosed:
                        disconnect(detail: "peer closed the connection")
                        break idle
                    case .idle:
                        continue
                    case .frame:
                        // Daemon→app traffic is not an authority source for this reporter; it is
                        // ignored rather than treated as a liveness or grant signal.
                        continue
                    }
                } catch {
                    disconnect(detail: "receive failed: \(error)")
                    break idle
                }
            }
            // A dropped or rejected connection reconnects with a fresh arbiter instance and reset,
            // after a bounded backoff so a rejecting daemon is never hammered.
            if !isStopRequested {
                waitBeforeRetry()
            }
        }
    }

    private func connectAndHandshake() -> HostIPCClient? {
        let configuration = HostIPCClient.Configuration(
            socketPath: socketPath,
            role: HostIPCRole.app,
            capabilities: [HostIPCCapability.computerState]
        )
        let client = HostIPCClient(configuration: configuration)
        do {
            let hello = try client.connect()
            guard let negotiated = client.negotiatedProtocol, negotiated.minor >= 1 else {
                client.close()
                detail = "daemon negotiated \(client.negotiatedProtocol.map { "\($0)" } ?? "unknown"); "
                    + "computer.state requires minor >= 1"
                return nil
            }
            guard (hello.capabilities ?? []).contains(HostIPCCapability.computerState) else {
                client.close()
                detail = "daemon did not grant \(HostIPCCapability.computerState)"
                return nil
            }
            return client
        } catch {
            client.close()
            detail = "connect failed: \(error)"
            return nil
        }
    }

    private func disconnect(detail: String) {
        self.detail = detail
        client?.close()
        client = nil
        log(detail)
        // Reconciliation never carries an old instance or queued observation forward.
        // The daemon revokes durable authority on this close before accepting a reset.
        discardPendingObservations()
    }

    private func waitBeforeRetry() {
        // Reconnect backoff, not authority polling: the daemon is only asked to accept a fresh
        // connection, and every reconnect starts with a new arbiter instance and a reset.
        let deadline = Date().addingTimeInterval(reconnectDelay)
        while !isStopRequested, Date() < deadline {
            Thread.sleep(forTimeInterval: 0.25)
        }
    }

    // MARK: - Observations

    /// Called after conditions have been applied on the observer queue.
    private func record(_ observation: Observation) {
        lock.lock()
        defer { lock.unlock() }
        guard !pendingOverflow else { return }
        if pending.count >= pendingLimit {
            pendingOverflow = true
            return
        }
        pending.append(observation)
    }

    private func takePendingObservation() -> Observation? {
        lock.lock()
        defer { lock.unlock() }
        guard pendingIndex < pending.count else { return nil }
        let value = pending[pendingIndex]
        pendingIndex += 1
        if pendingIndex == pending.count {
            pending.removeAll(keepingCapacity: true)
            pendingIndex = 0
        }
        return value
    }

    private func takeOverflow() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return pendingOverflow
    }

    private func currentObservation() -> Observation {
        guard let observer else {
            return Observation(environment: .unknown, permissions: .unknown, reason: .reset)
        }
        return observerQueue.sync { observer.currentObservation() }
    }

    private func discardPendingObservations() {
        lock.lock()
        pending.removeAll(keepingCapacity: true)
        pendingIndex = 0
        pendingOverflow = false
        lock.unlock()
    }

    private func params(for observation: Observation) -> ComputerStateParams? {
        let environmentChanged = lastSent?.environment != observation.environment
        let permissionsChanged = lastSent?.permissions != observation.permissions
        let geometryChanged = observation.reason == .geometryChanged
        guard environmentChanged || permissionsChanged || geometryChanged else { return nil }
        let reason: ComputerStateReason = permissionsChanged && !environmentChanged && !geometryChanged
            ? .permissionChanged : observation.reason
        return makeParams(
            reason: reason,
            environment: observation.environment,
            permissions: observation.permissions
        )
    }

    private func makeParams(
        reason: ComputerStateReason,
        environment: ComputerStateEnvironment,
        permissions: ComputerStatePermissions
    ) -> ComputerStateParams {
        ComputerStateParams(
            arbiterInstance: arbiterInstance,
            sequence: sequence + 1,
            reason: reason,
            environment: environment,
            permissions: permissions,
            // No Computer session capability exists in this checkpoint: never fabricate a session.
            sessions: []
        )
    }

    private func sendReset(_ observation: Observation) -> Bool {
        send(
            ComputerStateParams.reset(
                arbiterInstance: arbiterInstance,
                environment: observation.environment,
                permissions: observation.permissions
            )
        )
    }

    private func send(_ params: ComputerStateParams) -> Bool {
        guard let client else {
            detail = "not connected"
            return false
        }
        if case .invalid(let reason) = params.validation() {
            detail = "refusing to send invalid params: \(reason)"
            return false
        }
        do {
            let result = try client.computerState(params)
            sequence = params.sequence
            lastSent = params
            detail = "acknowledged sequence \(sequence) at journal \(result.journal_pos)"
            log("\(params.reason.rawValue) -> \(params.environment.rawValue) ack seq \(sequence)")
            return true
        } catch {
            detail = "computer.state failed: \(error)"
            return false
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

    private func log(_ message: String) {
        guard message != lastLoggedDetail else { return }
        lastLoggedDetail = message
        FileHandle.standardError.write(Data("CodeBridge host-state: \(message)\n".utf8))
    }

}

import AppKit
import Carbon.HIToolbox
import CodeBridgeComputer
import CodeBridgeIPC
import CoreGraphics
import Foundation
import ScreenCaptureKit

/// The production LOCAL Computer engine inside CodeBridge.app.
///
/// Authority (architecture §5.4, §11): this class owns the volatile controller
/// ("who may inject input right now"), frame stamping, per-event validation
/// and the single serialized injector. The daemon owns the durable
/// ComputerSession projection; this engine reconciles it through the
/// acknowledged computer.state report path (HostStateReporter asks
/// `sessionSnapshots` after every local transition).
///
/// Safety structure:
///  * one engine session per computer_session_id, each backed by a
///    ComputerSuspensionModel (the promoted Phase 0 primitive);
///  * the engine-wide arbiter identity (`arbiterInstance`) is fresh per
///    engine lifetime and never reused;
///  * every local transition (controller change, preemption, suspension,
///    geometry change, permission change) advances the affected session's
///    epoch and triggers a state report;
///  * physical/non-self input preempts through the TapMonitor: agent control
///    is dropped for every session, queued actions discarded, human hold set.
///    Resume is human-only (`resumeAgentControl(actor: .human)`).
///
/// Threading: the engine runs on one serial queue. Host IPC handlers are
/// invoked on the session's reader dispatch; they hop onto the engine queue.
final class ComputerEngine {
    enum ControlActor {
        case agent
        case human
    }

    struct EngineSession {
        let id: String
        let model: ComputerSuspensionModel
        var targetDisplayID: CGDirectDisplayID
        var canInput: Bool
        var appSelectors: [String]
        var leaseExpiresAt: Date
    }

    static let maxFrameAge: TimeInterval = 30

    private(set) var arbiterInstance = UUID().uuidString
    let geometry = ScreenGeometry()
    let injector = CGEventInjector()
    private var tapMonitor: TapMonitor?
    private var marker = SelfInputMarker()

    /// Reports pending for the HostStateReporter (transitions the daemon has
    /// not been told about yet).
    private(set) var lastTransitionReason: ComputerStateReason = .reset

    /// (reporter, reason) pairs the reporter drains on its serial queue.
    private var pendingReports: [(reason: ComputerStateReason, environmentChanged: Bool)] = []
    private var reportListener: (() -> Void)?
    private var environmentProvider: () -> ComputerStateEnvironment

    /// Engine state.
    private var sessions: [String: EngineSession] = [:]
    private var environment: ComputerStateEnvironment {
        environmentProvider()
    }

    private let queue = DispatchQueue(label: "com.codebridge.app.computer-engine")

    init(environmentProvider: @escaping () -> ComputerStateEnvironment) {
        self.environmentProvider = environmentProvider
        injector.setMarker(marker.value)
        // Display reconfiguration invalidates every recorded frame: sessions
        // are suspended (controller none) and the engines' per-event checks
        // can never see a frame authored against the old topology.
        geometry.setOnChange { [weak self] in
            self?.applyEnvironmentTransition(.displayChange)
        }
    }

    /// Installs the preemption tap only for an input-capable session. Observation
    /// never calls this path and therefore needs no Input Monitoring privilege.
    @discardableResult
    private func ensureInputMonitorStarted() -> Bool {
        if inputMonitorUsable { return true }
        let monitor = TapMonitor(
            queue: DispatchQueue(label: "com.codebridge.app.tap"),
            markerProvider: { [weak self] in
                self?.injector.currentMarker ?? 0
            },
            onPreempt: { [weak self] _ in
                self?.preemptAll(reason: .localInputPreemption)
            },
            onDisabled: { [weak self] in
                // A disabled tap cannot prove exclusivity: fail closed.
                self?.suspendAll(reason: .permissionRevoked)
            }
        )
        guard monitor.start() else { return false }
        tapMonitor = monitor
        return true
    }

    func stopMonitor() {
        tapMonitor?.stop()
        tapMonitor = nil
    }

    var inputMonitorUsable: Bool {
        guard let monitor = tapMonitor else { return false }
        return monitor.state == .verifiedRunning || monitor.state == .installedUnverified
    }

    // MARK: - State reporting bridge

    func setReportListener(_ listener: (() -> Void)?) {
        queue.async { [self] in
            reportListener = listener
            if listener != nil, !pendingReports.isEmpty {
                listener?()
            }
        }
    }

    private func noteTransition(_ reason: ComputerStateReason, environmentChanged: Bool = false) {
        pendingReports.append((reason, environmentChanged))
        let listener = reportListener
        // Listener runs on its own queue (the reporter); it drains snapshots.
        listener?()
    }

    /// Complete session snapshots for a computer.state report.
    func sessionSnapshots() -> [ComputerStateSessionSnapshot] {
        queue.sync { [self] () -> [ComputerStateSessionSnapshot] in
            sessions.values
                .sorted { $0.id < $1.id }
                .map { session in
                    ComputerStateSessionSnapshot(
                        computerSessionID: session.id,
                        state: ComputerStateSessionState(rawValue: session.model.state.rawValue) ?? .suspended,
                        controller: ComputerStateController(rawValue: session.model.controller.rawValue) ?? .none,
                        controllerEpoch: session.model.controllerEpoch,
                        geometryGeneration: session.model.geometryGeneration,
                        humanHold: session.model.humanHold
                    )
                }
        }
    }

    // MARK: - Engine transitions (local authority)

    private func preemptAll(reason: SuspensionReason) {
        queue.async { [self] in
            guard !sessions.isEmpty else { return }
            for session in sessions.values {
                _ = session.model.suspend(reason: reason)
            }
            injector.releaseHeldInput()
            noteTransition(reason.reportReason)
        }
    }

    private func suspendAll(reason: SuspensionReason) {
        queue.async { [self] in
            for session in sessions.values {
                _ = session.model.suspend(reason: reason)
            }
            injector.releaseHeldInput()
            noteTransition(reason.reportReason)
        }
    }

    /// Environment transitions reported by HostEnvironmentObserver.
    func applyEnvironmentTransition(_ reason: SuspensionReason) {
        switch reason {
        case .screenLock, .screenSaver, .sleep, .fastUserSwitch, .displayChange:
            suspendAll(reason: reason)
            geometry.bump(reason: reason.rawValue)
        default:
            break
        }
    }

    // MARK: - Host IPC computer.* handlers

    enum EngineFailure: Error {
        case refused(ComputerRefusal, String)
    }

    func handleOpenSession(_ params: ComputerOpenSessionParams) throws -> ComputerSessionStateResult {
        let id = params.computer_session_id
        guard id.hasPrefix("cmp_"), id.count <= 256 else {
            throw ComputerEngineError.invalidParams("computer_session_id must be a cmp_ id")
        }
        return try queue.sync { [self] in
            if sessions[id] != nil {
                throw ComputerEngineError(code: -32602, reason: .invalidParams, detail: "session already open")
            }
            // Resolve the target display against the live topology.
            let targetID = params.target_id ?? "main"
            let (display, _): (SCDisplay, SCShareableContent)
            do {
                (display, _) = try ScreenCapture.resolveDisplay(targetID: targetID)
            } catch ScreenCapture.CaptureError.denied {
                throw ComputerEngineError(code: -32603, reason: .permissionDenied, detail: "Screen Recording permission denied; observe-only mode does not require Accessibility or Input Monitoring")
            } catch {
                throw ComputerEngineError(code: -32603, reason: .displayUnavailable, detail: "\(error)")
            }
            var leaseExpiry = Date().addingTimeInterval(60)
            if let lease = params.lease, let expires = lease.expires_at, let date = ISO8601DateFormatter().date(from: expires) {
                leaseExpiry = date
            }
            let canInput = params.grants?.verbs?.contains("computer.input") ?? false
            if canInput && !ensureInputMonitorStarted() {
                throw ComputerEngineError(code: -32603, reason: .inputUnavailable, detail: "Input Monitoring permission denied; observe-only mode remains available with input=false")
            }
            let selectors = params.grants?.app_selectors ?? ["*"]
            let model = ComputerSuspensionModel(arbiterInstance: arbiterInstance, maxFrameAge: Self.maxFrameAge)
            sessions[id] = EngineSession(
                id: id,
                model: model,
                targetDisplayID: display.displayID,
                canInput: canInput,
                appSelectors: selectors,
                leaseExpiresAt: leaseExpiry
            )
            noteTransition(.controllerChanged)
            return ComputerSessionStateResult(
                computer_session_id: id,
                state: model.state.rawValue,
                controller: model.controller.rawValue,
                controller_epoch: Int64(model.controllerEpoch),
                arbiter_instance: arbiterInstance,
                geometry_generation: Int64(model.geometryGeneration)
            )
        }
    }

    struct ObserveOutcome {
        let result: ComputerObserveResult
        let png: Data
    }

    func handleObserve(_ params: ComputerObserveParams) throws -> (result: ComputerObserveResult, png: Data) {
        let id = params.computer_session_id
        let work = { [self] () throws -> ObserveOutcome in
            guard let session = sessions[id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            guard session.model.state == .active || session.model.state == .starting else {
                throw ComputerEngineError(code: -32603, reason: .notActive, detail: "session is \(session.model.state.rawValue)")
            }
            guard let displayGeometry = geometry.geometry(for: session.targetDisplayID) else {
                throw ComputerEngineError(code: -32603, reason: .displayUnavailable, detail: "target display unavailable")
            }
            // Capture a fresh frame (SCK; Screen Recording preflight fails closed).
            let (display, _) = try ScreenCapture.resolveDisplay(targetID: String(session.targetDisplayID))
            let captured: ScreenCapture.CapturedFrame
            do {
                captured = try ScreenCapture.captureStill(display: display, excludingWindows: [])
            } catch ScreenCapture.CaptureError.denied {
                throw ComputerEngineError(code: -32603, reason: .permissionDenied, detail: "Screen Recording permission denied; observe-only mode does not require Accessibility or Input Monitoring")
            } catch {
                throw ComputerEngineError(code: -32603, reason: .engineUnavailable, detail: "\(error)")
            }
            // Stamp the frame against the CURRENT generation and epoch.
            let frameID = "frm_" + UUID().uuidString
            let stamp = FrameStamp(
                frameID: frameID,
                arbiterInstance: arbiterInstance,
                controllerEpoch: session.model.controllerEpoch,
                geometryGeneration: session.model.geometryGeneration,
                capturedAt: Date().timeIntervalSince1970
            )
            // Observing activates the session (starting -> active): an
            // observation transition, never an authority reset (SuspensionModel
            // activate). Without it, acquireAgentControl is refused not_active.
            _ = session.model.activate(frame: stamp)
            // The engine keeps image-space geometry of the frame: SCK captures
            // the full display, so image space == display logical space when
            // scale is applied; the validator maps per event.
            let cursor = ScreenGeometry.cursorGlobalPosition()
            let result = ComputerObserveResult(
                frame_id: frameID,
                geometry_generation: Int64(session.model.geometryGeneration),
                controller_epoch: Int64(session.model.controllerEpoch),
                arbiter_instance: arbiterInstance,
                attachment_id: "att_" + frameID,
                image: ComputerImageWire(mime: "image/png", width: captured.width, height: captured.height, bytes: captured.pngData.count),
                cursors: [ComputerCursorWire(kind: "system", x: cursor.x, y: cursor.y)],
                display_id: String(session.targetDisplayID),
                logical_width: displayGeometry.logicalWidth,
                logical_height: displayGeometry.logicalHeight,
                scale_factor: displayGeometry.scaleFactor,
                origin_x: displayGeometry.originX,
                origin_y: displayGeometry.originY,
                captured_at: ISO8601DateFormatter().string(from: Date()),
                excluded_windows: ["CodeBridge"]
            )
            return ObserveOutcome(result: result, png: captured.pngData)
        }
        let outcome = try queue.sync(execute: work)
        return (result: outcome.result, png: outcome.png)
    }

    func handleAct(_ params: ComputerActParams) throws -> ComputerActResult {
        let id = params.computer_session_id
        return try queue.sync { [self] in
            guard let session = sessions[id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            guard session.model.state != .closed, session.model.state != .failed else {
                throw ComputerEngineError(code: -32603, reason: .sessionTerminal, detail: "session is \(session.model.state.rawValue)")
            }
            // Batch-level admission: the model must hold agent control with
            // a valid cited frame. Acquisition happened via control(acquire).
            guard session.model.controller == .agent, !session.model.humanHold else {
                throw ComputerEngineError(
                    code: -32603,
                    reason: session.model.humanHold ? .humanHold : .notActive,
                    detail: "controller is \(session.model.controller.rawValue)"
                )
            }
            guard session.canInput else {
                throw ComputerEngineError(code: -32603, reason: .permissionDenied, detail: "session holds no computer.input grant")
            }
            guard Date() < session.leaseExpiresAt else {
                _ = session.model.suspend(reason: .unknown)
                injector.releaseHeldInput()
                noteTransition(.controllerChanged)
                throw ComputerEngineError(code: -32603, reason: .notActive, detail: "lease expired")
            }
            guard let frame = citedFrame(params.frame_id, session: session) else {
                throw ComputerEngineError(code: -32602, reason: .staleFrame, detail: "unknown frame")
            }

            var results: [ComputerActionResultWire] = []
            var aborted = false
            for (index, actionWire) in params.actions.enumerated() {
                if aborted {
                    results.append(ComputerActionResultWire(index: index, kind: actionWire.kind, accepted: false, reason: "batch_aborted"))
                    continue
                }
                guard let action = Self.decode(actionWire) else {
                    results.append(ComputerActionResultWire(index: index, kind: actionWire.kind, accepted: false, reason: ComputerRefusal.invalidParams.rawValue, detail: "malformed action"))
                    aborted = true
                    continue
                }
                // ---- per-event revalidation: re-read live conditions ----
                let now = Date().timeIntervalSince1970
                let environmentAvailable = self.environment == .available
                let inputAvailable = inputMonitorUsable && !IsSecureEventInputEnabled()
                var conditions = PreEventConditions(
                    arbiterInstance: arbiterInstance,
                    controllerEpoch: session.model.controllerEpoch,
                    geometryGeneration: session.model.geometryGeneration,
                    secureInputEnabled: IsSecureEventInputEnabled(),
                    inputAvailable: inputAvailable,
                    environmentAvailable: environmentAvailable
                )
                if action.isPointerAction {
                    // Live geometry for the mapping.
                    guard let liveGeometry = geometry.geometry(for: session.targetDisplayID) else {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: ComputerRefusal.displayUnavailable.rawValue))
                        aborted = true
                        continue
                    }
                    var liveFrame = frame
                    liveFrame.displayLogicalWidth = liveGeometry.logicalWidth
                    liveFrame.displayLogicalHeight = liveGeometry.logicalHeight
                    liveFrame.displayOriginX = liveGeometry.originX
                    liveFrame.displayOriginY = liveGeometry.originY
                    if let rejection = ActionValidator.validateBatchPrerequisites(
                        frame: liveFrame, conditions: conditions, now: now, maxFrameAge: Self.maxFrameAge
                    ) {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: rejection.reason.rawValue, detail: rejection.detail))
                        aborted = true
                        continue
                    }
                    // Live hit-test at the mapped point happens INSIDE
                    // validatePointerEvent (the mapped point is only known
                    // there); the stale conditions value is only a fallback.
                    let (global, rejection) = ActionValidator.validatePointerEvent(
                        action: action, frame: liveFrame, conditions: conditions,
                        selectors: session.appSelectors,
                        appUnderPointerProvider: { ScopeProbe.appUnderPointer(globalPoint: $0) }
                    )
                    if let rejection {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: rejection.reason.rawValue, detail: rejection.detail))
                        aborted = true
                        continue
                    }
                    if let rejection = ActionValidator.validateBatchPrerequisites(
                        frame: liveFrame, conditions: conditions, now: now, maxFrameAge: Self.maxFrameAge
                    ) {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: rejection.reason.rawValue, detail: rejection.detail))
                        aborted = true
                        continue
                    }
                    Self.inject(action: action, at: global, injector: injector)
                    results.append(ComputerActionResultWire(
                        index: index, kind: action.kindName, accepted: true,
                        controller_epoch: Int64(session.model.controllerEpoch),
                        geometry_generation: Int64(session.model.geometryGeneration),
                        events_posted: 1
                    ))
                } else if action.isKeyboardAction {
                    conditions.frontmostApp = ScopeProbe.frontmostApp()
                    conditions.focusedApp = ScopeProbe.focusedApp()
                    if let rejection = ActionValidator.validateBatchPrerequisites(
                        frame: frame, conditions: conditions, now: now, maxFrameAge: Self.maxFrameAge
                    ) {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: rejection.reason.rawValue, detail: rejection.detail))
                        aborted = true
                        continue
                    }
                    if let rejection = ActionValidator.validateKeyboardEvent(conditions: conditions, selectors: session.appSelectors) {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: rejection.reason.rawValue, detail: rejection.detail))
                        aborted = true
                        continue
                    }
                    Self.inject(action: action, at: nil, injector: injector)
                    results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: true, events_posted: 1))
                } else {
                    // wait: no input, no scope needed.
                    if let rejection = ActionValidator.validateBatchPrerequisites(
                        frame: frame, conditions: conditions, now: now, maxFrameAge: Self.maxFrameAge
                    ) {
                        results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: false, reason: rejection.reason.rawValue, detail: rejection.detail))
                        aborted = true
                        continue
                    }
                    if case .wait(let ms) = action {
                        Thread.sleep(forTimeInterval: min(Double(ms), 10.0) / 1000.0)
                    }
                    results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: true, events_posted: 0))
                }
            }
            if aborted {
                injector.releaseHeldInput()
            }
            noteTransition(.controllerChanged, environmentChanged: false)
            return ComputerActResult(results: results, frame: nil)
        }
    }

    func handleControl(_ params: ComputerControlParams) throws -> ComputerSessionStateResult {
        let id = params.computer_session_id
        return try queue.sync { [self] in
            guard let session = sessions[id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            switch params.op {
            case "acquire_agent":
                // Model path: requires active session, no human hold, valid
                // cited frame. The engine fails closed without a monitor.
                guard inputMonitorUsable else {
                    throw ComputerEngineError(code: -32603, reason: .inputUnavailable, detail: "input monitor not running")
                }
                guard let frameID = params.frame_id, let frame = citedFrame(frameID, session: session) else {
                    throw ComputerEngineError(code: -32602, reason: .staleFrame, detail: "acquire requires a fresh cited frame")
                }
                let outcome = session.model.acquireAgentControl(
                    frameID: frame.frameID,
                    now: Date().timeIntervalSince1970
                )
                switch outcome {
                case .granted(let epoch):
                    noteTransition(.controllerChanged)
                    return ComputerSessionStateResult(
                        computer_session_id: id,
                        state: session.model.state.rawValue,
                        controller: session.model.controller.rawValue,
                        controller_epoch: Int64(epoch),
                        arbiter_instance: arbiterInstance,
                        geometry_generation: Int64(session.model.geometryGeneration),
                        human_hold: session.model.humanHold
                    )
                case .rejected(let reason):
                    throw ComputerEngineError(
                        code: -32603,
                        reason: reason == "human_hold" ? .humanHold : .notActive,
                        detail: reason
                    )
                }
            case "resume_agent":
                // Human-only: the model path can never leave human hold. The
                // actor must be a local human action (menu / local UI).
                guard params.actor == "human" else {
                    throw ComputerEngineError(code: -32602, reason: .humanHold, detail: "resume_agent requires a human actor")
                }
                return try resumeAfterFreshObservation(session: session)
            case "pause", "takeover":
                let reason: SuspensionReason = params.op == "takeover" ? .emergencyStop : .unknown
                let transition = session.model.suspend(reason: reason)
                injector.releaseHeldInput()
                noteTransition(reason.reportReason)
                return ComputerSessionStateResult(
                    computer_session_id: id,
                    state: transition.state.rawValue,
                    controller: transition.controller.rawValue,
                    controller_epoch: Int64(transition.controllerEpoch),
                    arbiter_instance: arbiterInstance,
                    geometry_generation: Int64(transition.geometryGeneration),
                    human_hold: transition.requiresHumanResume
                )
            case "release":
                let transition = session.model.suspend(reason: .ipcLoss)
                injector.releaseHeldInput()
                noteTransition(.controllerChanged)
                return ComputerSessionStateResult(
                    computer_session_id: id,
                    state: transition.state.rawValue,
                    controller: transition.controller.rawValue,
                    controller_epoch: Int64(transition.controllerEpoch),
                    arbiter_instance: arbiterInstance,
                    geometry_generation: Int64(transition.geometryGeneration),
                    human_hold: transition.requiresHumanResume
                )
            default:
                throw ComputerEngineError.invalidParams("unknown control op \(params.op)")
            }
        }
    }

    /// Explicit human resume from the local UI (menu item). Never callable
    /// from the model path.
    @discardableResult
    func humanResume(computerSessionID: String) throws -> ComputerSessionStateResult {
        try queue.sync { [self] in
            guard let session = sessions[computerSessionID] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            return try resumeAfterFreshObservation(session: session)
        }
    }

    private func resumeAfterFreshObservation(session: EngineSession) throws -> ComputerSessionStateResult {
        // A fresh observation is required: capture one frame now.
        let (display, _) = try ScreenCapture.resolveDisplay(targetID: String(session.targetDisplayID))
        let captured: ScreenCapture.CapturedFrame
        do {
            captured = try ScreenCapture.captureStill(display: display, excludingWindows: [])
        } catch {
            throw ComputerEngineError(code: -32603, reason: .permissionDenied, detail: "capture for resume failed: \(error)")
        }
        let stamp = FrameStamp(
            frameID: "frm_" + UUID().uuidString,
            arbiterInstance: arbiterInstance,
            controllerEpoch: session.model.controllerEpoch,
            geometryGeneration: session.model.geometryGeneration,
            capturedAt: Date().timeIntervalSince1970
        )
        _ = captured
        let outcome = session.model.resumeAfterFreshObservation(
            frame: stamp,
            humanActor: true,
            now: Date().timeIntervalSince1970
        )
        switch outcome {
        case .granted(let epoch):
            noteTransition(.controllerChanged)
            return ComputerSessionStateResult(
                computer_session_id: session.id,
                state: session.model.state.rawValue,
                controller: session.model.controller.rawValue,
                controller_epoch: Int64(epoch),
                arbiter_instance: arbiterInstance,
                geometry_generation: Int64(session.model.geometryGeneration),
                human_hold: session.model.humanHold
            )
        case .rejected(let reason):
            throw ComputerEngineError(
                code: -32603,
                reason: reason == "human_hold" ? .humanHold : .notActive,
                detail: reason
            )
        }
    }

    func handleCloseSession(_ params: ComputerCloseSessionParams) throws -> ComputerSessionStateResult {
        let id = params.computer_session_id
        return try queue.sync { [self] in
            guard let session = sessions[id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            session.model.close()
            injector.releaseHeldInput()
            sessions.removeValue(forKey: id)
            if !sessions.values.contains(where: { $0.canInput }) { stopMonitor() }
            noteTransition(.sessionClosed)
            return ComputerSessionStateResult(
                computer_session_id: id,
                state: session.model.state.rawValue,
                controller: session.model.controller.rawValue,
                controller_epoch: Int64(session.model.controllerEpoch),
                arbiter_instance: arbiterInstance,
                geometry_generation: Int64(session.model.geometryGeneration),
                human_hold: session.model.humanHold
            )
        }
    }

    /// Drops every session on IPC loss (the reporting connection died):
    /// controller none, queued input discarded, held input released. A new
    /// connection restarts with a fresh arbiter instance.
    func handleConnectionLoss() {
        queue.async { [self] in
            for session in sessions.values {
                _ = session.model.suspend(reason: .ipcLoss)
            }
            sessions.removeAll()
            injector.releaseHeldInput()
            stopMonitor()
        }
    }

    /// Emergency stop (menu bar): human-originated, sets human hold.
    func emergencyStop() {
        suspendAll(reason: .emergencyStop)
    }

    // MARK: - Helpers

    private func citedFrame(_ frameID: String, session: EngineSession) -> CitedFrame? {
        guard let stamp = session.model.recordedStamp(frameID: frameID) else { return nil }
        guard let displayGeometry = geometry.geometry(for: session.targetDisplayID) else { return nil }
        return CitedFrame(
            frameID: stamp.frameID,
            arbiterInstance: stamp.arbiterInstance,
            controllerEpoch: stamp.controllerEpoch,
            geometryGeneration: stamp.geometryGeneration,
            capturedAt: stamp.capturedAt,
            imageWidth: Double(displayGeometry.logicalWidth),
            imageHeight: Double(displayGeometry.logicalHeight),
            displayLogicalWidth: displayGeometry.logicalWidth,
            displayLogicalHeight: displayGeometry.logicalHeight,
            displayOriginX: displayGeometry.originX,
            displayOriginY: displayGeometry.originY
        )
    }

    private static func decode(_ wire: ComputerActionWire) -> EngineAction? {
        switch wire.kind {
        case "move":
            guard let x = wire.x, let y = wire.y else { return nil }
            return .move(x: x, y: y)
        case "click":
            guard let x = wire.x, let y = wire.y else { return nil }
            return .click(x: x, y: y, button: decodeButton(wire.button))
        case "double_click":
            guard let x = wire.x, let y = wire.y else { return nil }
            return .doubleClick(x: x, y: y, button: decodeButton(wire.button))
        case "drag":
            guard let fromX = wire.from_x, let fromY = wire.from_y, let toX = wire.to_x, let toY = wire.to_y else { return nil }
            return .drag(fromX: fromX, fromY: fromY, toX: toX, toY: toY, button: decodeButton(wire.button))
        case "scroll":
            guard let x = wire.x, let y = wire.y else { return nil }
            return .scroll(x: x, y: y, deltaX: Int(wire.dx ?? 0), deltaY: Int(wire.dy ?? 0))
        case "type":
            guard let text = wire.text, !text.isEmpty else { return nil }
            return .typeText(text)
        case "keypress":
            guard let keys = wire.keys, !keys.isEmpty else { return nil }
            return .keypress(keys: keys)
        case "wait":
            return .wait(durationMS: Int(wire.duration_ms ?? 100))
        default:
            return nil
        }
    }

    private static func decodeButton(_ raw: String?) -> EngineMouseButton {
        switch raw {
        case "right": return .right
        case "middle": return .middle
        default: return .left
        }
    }

    /// Translates a validated action into injector calls. Runs inside the
    /// engine queue (the injector serializes on its own queue anyway).
    private static func inject(action: EngineAction, at global: CGPoint?, injector: CGEventInjector) {
        switch action {
        case .move(let x, let y):
            _ = x; _ = y
            if let global {
                injector.postMouseEvent(type: .mouseMoved, button: .left, globalPoint: global)
            }
        case .click(let x, let y, let button):
            _ = x; _ = y
            if let global {
                let cgButton = cgButton(of: button)
                let down: CGEventType = cgButton == .right ? .rightMouseDown : (cgButton == .center ? .otherMouseDown : .leftMouseDown)
                let up: CGEventType = cgButton == .right ? .rightMouseUp : (cgButton == .center ? .otherMouseUp : .leftMouseUp)
                injector.postMouseEvent(type: down, button: cgButton, globalPoint: global)
                Thread.sleep(forTimeInterval: 0.02)
                injector.postMouseEvent(type: up, button: cgButton, globalPoint: global)
            }
        case .doubleClick(let x, let y, let button):
            _ = x; _ = y
            if let global {
                let cgButton = cgButton(of: button)
                for _ in 0..<2 {
                    injector.postMouseEvent(type: .leftMouseDown, button: cgButton, globalPoint: global)
                    Thread.sleep(forTimeInterval: 0.02)
                    injector.postMouseEvent(type: .leftMouseUp, button: cgButton, globalPoint: global)
                    Thread.sleep(forTimeInterval: 0.02)
                }
            }
        case .drag(let fromX, let fromY, let toX, let toY, let button):
            guard let global else { return }
            _ = fromX; _ = fromY; _ = toX; _ = toY
            let cgButton = cgButton(of: button)
            let down: CGEventType = cgButton == .right ? .rightMouseDown : (cgButton == .center ? .otherMouseDown : .leftMouseDown)
            let drag: CGEventType = cgButton == .right ? .rightMouseDragged : (cgButton == .center ? .otherMouseDragged : .leftMouseDragged)
            let up: CGEventType = cgButton == .right ? .rightMouseUp : (cgButton == .center ? .otherMouseUp : .leftMouseUp)
            injector.postMouseEvent(type: down, button: cgButton, globalPoint: global)
            Thread.sleep(forTimeInterval: 0.05)
            injector.postMouseEvent(type: drag, button: cgButton, globalPoint: CGPoint(x: (global.x + (toX - fromX)), y: (global.y + (toY - fromY))))
            Thread.sleep(forTimeInterval: 0.05)
            injector.postMouseEvent(type: up, button: cgButton, globalPoint: CGPoint(x: (global.x + (toX - fromX)), y: (global.y + (toY - fromY))))
        case .scroll(let x, let y, let deltaX, let deltaY):
            _ = x; _ = y
            injector.postMouseEvent(
                type: .scrollWheel, button: .left,
                globalPoint: ScreenGeometry.cursorGlobalPosition(),
                scrollDelta: (Int32(deltaX), Int32(deltaY))
            )
        case .typeText(let text):
            for scalar in text.unicodeScalars {
                guard let keyCode = keyCodeForCharacter(scalar) else { continue }
                let needsShift = Character(scalar).isUppercase || "!@#$%^&*()?+|{}:\"<>~".contains(Character(scalar))
                injector.postKeyEvent(keyCode: keyCode, keyDown: true, flags: needsShift ? .maskShift : [])
                injector.postKeyEvent(keyCode: keyCode, keyDown: false, flags: needsShift ? .maskShift : [])
            }
        case .keypress(let keys):
            var flags: CGEventFlags = []
            var normalKeys: [String] = []
            for name in keys {
                guard let keyCode = CGEventInjector.keyCode(for: name) else { continue }
                if CGEventInjector.isModifierKey(keyCode) {
                    injector.postKeyEvent(keyCode: keyCode, keyDown: true, flags: [])
                } else {
                    normalKeys.append(name)
                }
            }
            for name in normalKeys {
                guard let keyCode = CGEventInjector.keyCode(for: name) else { continue }
                injector.postKeyEvent(keyCode: keyCode, keyDown: true, flags: flags)
                injector.postKeyEvent(keyCode: keyCode, keyDown: false, flags: flags)
            }
            for name in keys.reversed() {
                guard let keyCode = CGEventInjector.keyCode(for: name), CGEventInjector.isModifierKey(keyCode) else { continue }
                injector.postKeyEvent(keyCode: keyCode, keyDown: false, flags: [])
            }
            _ = flags
        case .wait:
            break
        }
    }

    private static func cgButton(of button: EngineMouseButton) -> CGMouseButton {
        switch button {
        case .left: return .left
        case .right: return .right
        case .middle: return .center
        }
    }

    private static func keyCodeForCharacter(_ scalar: Unicode.Scalar) -> CGKeyCode? {
        let lowered = Character(scalar).lowercased().unicodeScalars.first ?? scalar
        if lowered.value >= 0x61 && lowered.value <= 0x7A {
            return CGKeyCode(lowered.value - 0x61)
        }
        if scalar.value >= 0x30 && scalar.value <= 0x39 {
            return CGKeyCode(scalar.value - 0x30 + 29)
        }
        switch scalar {
        case " ": return 49
        case ".": return 47
        case ",": return 43
        case "-": return 27
        case "/": return 44
        case ";": return 41
        case "'": return 39
        case "[": return 33
        case "]": return 30
        case "\\": return 42
        case "=": return 24
        case "`": return 50
        case "\n": return 36
        case "\t": return 48
        default: return nil
        }
    }
}

/// Bridge: SuspensionReason -> computer.state report reason.
extension SuspensionReason {
    var reportReason: ComputerStateReason {
        switch self {
        case .screenLock: return .screenLock
        case .screenSaver: return .screenSaver
        case .sleep: return .systemSleep
        case .fastUserSwitch: return .fastUserSwitch
        case .displayChange: return .geometryChanged
        case .ipcLoss: return .suspension
        case .emergencyStop: return .emergencyStop
        case .localInputPreemption: return .localInputPreemption
        case .permissionRevoked: return .permissionChanged
        case .unknown: return .unknown
        }
    }
}

/// Local human preemption is surfaced to the menu bar for the status display.
extension ComputerEngine {
    var sessionIDs: [String] {
        queue.sync { sessions.keys.sorted() }
    }

    func snapshot(for id: String) -> ComputerStateSessionSnapshot? {
        queue.sync { [self] in
            guard let session = sessions[id] else { return nil }
            return ComputerStateSessionSnapshot(
                computerSessionID: session.id,
                state: ComputerStateSessionState(rawValue: session.model.state.rawValue) ?? .suspended,
                controller: ComputerStateController(rawValue: session.model.controller.rawValue) ?? .none,
                controllerEpoch: session.model.controllerEpoch,
                geometryGeneration: session.model.geometryGeneration,
                humanHold: session.model.humanHold
            )
        }
    }
}

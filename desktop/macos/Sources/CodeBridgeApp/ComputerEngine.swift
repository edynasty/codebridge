import AppKit
import Carbon.HIToolbox
import CodeBridgeComputer
import CodeBridgeIPC
import CoreGraphics
import Foundation
import OSLog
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
///    authenticated reporting connection and never reused;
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
    private static let diagnostics = Logger(subsystem: "com.codebridge.app", category: "computer-input")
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
        var preview: PreviewStreamer?
        var previewControl = false
    }

    static let maxFrameAge: TimeInterval = 30

    private(set) var arbiterInstance = UUID().uuidString
    let geometry = ScreenGeometry()
    let injector = CGEventInjector()
    private var tapMonitor: TapMonitor?
    private var marker = SelfInputMarker()
    /// Recency of non-self input (hardware, Parsec/VNC, other-process synthetic). Owned by `queue`.
    private var inputGate = LocalInputQuietGate()

    private var reportListener: ((ComputerStateReason) -> Void)?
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
        // A real display callback has already advanced geometry. It only asks
        // the engine to suspend sessions; routing it back through
        // applyEnvironmentTransition would bump geometry again and recursively
        // invoke this callback until the process exhausts its stack.
        geometry.setOnChange { [weak self] in
            self?.suspendAll(reason: .displayChange)
        }
    }

    /// Installs the preemption tap only for an input-capable session. Observation
    /// never calls this path and therefore needs no Input Monitoring privilege.
    @discardableResult
    private func ensureInputMonitorStarted() -> Bool {
        if inputMonitorUsable { return true }
        let monitor = TapMonitor(
            markerProvider: { [weak self] in
                self?.injector.currentMarker ?? 0
            },
            onPreempt: { [weak self] reason in
                Self.diagnostics.warning("Computer control preempted by non-self input: \(reason, privacy: .public)")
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

    func setReportListener(_ listener: ((ComputerStateReason) -> Void)?) {
        queue.async { [self] in
            reportListener = listener
        }
    }

    private func noteTransition(_ reason: ComputerStateReason) {
        reportListener?(reason)
    }

    func reportingArbiterInstance() -> String {
        queue.sync { arbiterInstance }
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
                        humanHold: session.model.humanHold,
                        suspensionReason: session.model.suspensionReason?.rawValue
                    )
                }
        }
    }

    // MARK: - Engine transitions (local authority)

    private func preemptAll(reason: SuspensionReason) {
        queue.async { [self] in
            // Record the input first: the quiet window gates every later acquire/resume,
            // including for sessions that held no controller when this event arrived.
            inputGate.noteNonSelfInput(at: Date().timeIntervalSince1970)
            var changed = false
            // Only a session that actually holds a controller is preempted. A session with
            // controller == none has no authority to lose; suspending it would put a human hold
            // on a session before the agent ever acquired control.
            for session in sessions.values where session.model.isPreemptableByLocalInput {
                _ = session.model.suspend(reason: reason)
                changed = true
            }
            guard changed else { return }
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
            // Environment observations invalidate old frames but must not
            // masquerade as a second physical display-reconfiguration event.
            geometry.bump(reason: reason.rawValue, notifyChange: false)
        default:
            break
        }
    }


    func handleTargets() -> ComputerTargetsResult {
        queue.sync { [self] in
            ComputerTargetsResult(targets: geometry.displays().map { display in
                ComputerDisplayTarget(
                    target_id: String(display.displayID), kind: "display",
                    label: display.isMain ? "Main Display" : "Display \(display.displayID)", is_main: display.isMain,
                    geometry: ComputerDisplayGeometry(
                        width: display.logicalWidth, height: display.logicalHeight, scale: display.scaleFactor,
                        origin_x: display.originX, origin_y: display.originY
                    )
                )
            }, geometry_generation: geometry.currentGeneration)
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
        let image: Data
    }

    func handleObserve(_ params: ComputerObserveParams) throws -> (result: ComputerObserveResult, image: Data) {
        let id = params.computer_session_id
        let work = { [self] () throws -> ObserveOutcome in
            guard let session = sessions[id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            guard session.model.state == .active || session.model.state == .starting || session.model.state == .suspended else {
                throw ComputerEngineError(code: -32603, reason: .notActive, detail: "session is \(session.model.state.rawValue)")
            }
            guard environment.permitsObservation else {
                throw ComputerEngineError(code: -32603, reason: .notActive, detail: "environment \(environment.rawValue) does not expose desktop pixels")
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
            guard environment.permitsObservation else {
                throw ComputerEngineError(code: -32603, reason: .notActive, detail: "desktop became unavailable during capture")
            }
            session.model.prepareObservation()
            // Stamp the frame against the CURRENT generation and epoch.
            let frameID = "frm_" + UUID().uuidString
            let stamp = FrameStamp(
                frameID: frameID,
                arbiterInstance: arbiterInstance,
                controllerEpoch: session.model.controllerEpoch,
                geometryGeneration: session.model.geometryGeneration,
                capturedAt: Date().timeIntervalSince1970,
                imageWidth: Double(captured.width),
                imageHeight: Double(captured.height)
            )
            // A fresh, status-validated frame activates a new session and may
            // recover a non-human suspension (display off/on, reconnect). A
            // human hold remains suspended: observing never grants control.
            let priorState = session.model.state
            switch priorState {
            case .starting, .active:
                guard session.model.activate(frame: stamp) == .valid else {
                    throw ComputerEngineError(code: -32603, reason: .staleFrame, detail: "captured frame could not activate the session")
                }
            case .suspended where session.model.isLocalInputPreemptionHold
                && inputGate.isQuiet(now: stamp.capturedAt) && environment.permitsInputControl:
                // Non-self input is evidence, not a standing policy. The stream has been quiet for
                // the whole window and this capture is the fresh observation, so the local-input
                // hold is released. Emergency stop, remote pause and link loss never take this path.
                guard case .granted = session.model.resumeAfterQuietLocalInput(frame: stamp, now: stamp.capturedAt) else {
                    throw ComputerEngineError(code: -32603, reason: .staleFrame, detail: "fresh capture could not release the local-input hold")
                }
            case .suspended where session.model.humanHold:
                guard session.model.recordFrame(stamp) == .valid else {
                    throw ComputerEngineError(code: -32603, reason: .staleFrame, detail: "captured frame could not be recorded while human control is paused")
                }
            case .suspended:
                guard case .granted = session.model.resumeAfterFreshObservation(
                    frame: stamp,
                    humanActor: false,
                    now: stamp.capturedAt
                ) else {
                    throw ComputerEngineError(code: -32603, reason: .staleFrame, detail: "fresh capture could not resume observation")
                }
            case .closed, .failed:
                throw ComputerEngineError(code: -32603, reason: .sessionTerminal, detail: "session is \(priorState.rawValue)")
            }
            if priorState != session.model.state {
                noteTransition(.controllerChanged)
            }
            // Keep the exact model-facing image dimensions in the frame stamp;
            // actions cite this frame and map its (possibly downscaled) image
            // coordinates back to the current display's logical coordinates.
            let cursor = ScreenGeometry.cursorGlobalPosition()
            let result = ComputerObserveResult(
                frame_id: frameID,
                geometry_generation: Int64(session.model.geometryGeneration),
                controller_epoch: Int64(session.model.controllerEpoch),
                arbiter_instance: arbiterInstance,
                attachment_id: "att_" + frameID,
                image: ComputerImageWire(mime: captured.mimeType, width: captured.width, height: captured.height, bytes: captured.data.count),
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
            return ObserveOutcome(result: result, image: captured.data)
        }
        let outcome = try queue.sync(execute: work)
        return (result: outcome.result, image: outcome.image)
    }

    func handleAct(_ params: ComputerActParams) throws -> (result: ComputerActResult, png: Data?) {
        let id = params.computer_session_id
        let actionResult = try queue.sync { [self] in
            guard var session = sessions[id] else {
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
            // A current, reauthorized owner may renew the bounded lease without
            // creating a new Session or requesting another local approval.
            guard session.model.validate(frameID: params.frame_id, now: Date().timeIntervalSince1970) == .valid else {
                throw ComputerEngineError(code: -32603, reason: .staleFrame, detail: "a fresh observation is required")
            }
            session.leaseExpiresAt = Date().addingTimeInterval(60)
            sessions[id] = session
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
                    let posted = Self.inject(action: action, at: global, injector: injector)
                    results.append(ComputerActionResultWire(
                        index: index, kind: action.kindName, accepted: posted > 0,
                        controller_epoch: Int64(session.model.controllerEpoch),
                        geometry_generation: Int64(session.model.geometryGeneration),
                        events_posted: posted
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
                    let posted = Self.inject(action: action, at: nil, injector: injector)
                    results.append(ComputerActionResultWire(index: index, kind: action.kindName, accepted: posted > 0, events_posted: posted))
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
            noteTransition(.controllerChanged)
            return ComputerActResult(results: results, frame: nil)
        }
        guard params.observe_after == true else { return (actionResult, nil) }
        let observed = try handleObserve(ComputerObserveParams(computer_session_id: id))
        return (ComputerActResult(results: actionResult.results, frame: observed.result), observed.image)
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
                // Non-self input is a time-bounded fact, not a sticky veto: acquisition is refused
                // only while such input is actually arriving. A *session* that is still held by an
                // old preemption does not poison other sessions (its hold is released by a quiet,
                // fresh observation of that session, see handleObserve).
                let acquireNow = Date().timeIntervalSince1970
                guard inputGate.isQuiet(now: acquireNow) else {
                    throw ComputerEngineError(code: -32603, reason: .humanHold, detail: "local input is active (quiet window \(inputGate.quietWindow)s not elapsed)")
                }
                // A remote human controller is never displaced by the model path.
                guard !sessions.values.contains(where: { $0.id != id && $0.model.controller == .human }) else {
                    throw ComputerEngineError(code: -32603, reason: .notActive, detail: "a human controller owns input on another session")
                }
                guard let frameID = params.frame_id, let frame = citedFrame(frameID, session: session) else {
                    throw ComputerEngineError(code: -32602, reason: .staleFrame, detail: "acquire requires a fresh cited frame")
                }
                let outcome = session.model.acquireAgentControl(
                    frameID: frame.frameID,
                    now: acquireNow
                )
                switch outcome {
                case .granted(let epoch):
                    // Input is single-owner. An earlier agent session that was never stopped must
                    // not block this one; it loses the controller (epoch advances, frames
                    // invalidated) only once this session has actually been granted control.
                    for other in sessions.values where other.id != id && other.model.controller == .agent {
                        _ = other.model.suspend(reason: .remotePause)
                        injector.releaseHeldInput()
                    }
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
                case .rejected("controller_held") where session.model.controller == .agent
                    && session.model.validate(frameID: frame.frameID, now: acquireNow) == .valid:
                    // Idempotent: this session already owns input and the cited frame is valid for
                    // its current epoch. Re-granting would only invalidate the holder's frames.
                    return ComputerSessionStateResult(
                        computer_session_id: id,
                        state: session.model.state.rawValue,
                        controller: session.model.controller.rawValue,
                        controller_epoch: Int64(session.model.controllerEpoch),
                        arbiter_instance: arbiterInstance,
                        geometry_generation: Int64(session.model.geometryGeneration),
                        human_hold: session.model.humanHold
                    )
                case .rejected(let reason):
                    // Preserve the true rejection: collapsing every refusal into not_active hid the
                    // real cause (stale frame, epoch change, hold) behind a misleading state error.
                    throw ComputerEngineError(
                        code: -32603,
                        reason: Self.refusal(forModelRejection: reason),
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
        guard environment.permitsInputControl else {
            throw ComputerEngineError(code: -32603, reason: .notActive, detail: "an unlocked on-console desktop is required to resume input")
        }
        // A fresh observation is required: capture one frame now.
        let (display, _) = try ScreenCapture.resolveDisplay(targetID: String(session.targetDisplayID))
        let captured: ScreenCapture.CapturedFrame
        do {
            captured = try ScreenCapture.captureStill(display: display, excludingWindows: [])
        } catch {
            throw ComputerEngineError(code: -32603, reason: .permissionDenied, detail: "capture for resume failed: \(error)")
        }
        guard environment.permitsInputControl else {
            throw ComputerEngineError(code: -32603, reason: .notActive, detail: "desktop became unavailable during resume")
        }
        let stamp = FrameStamp(
            frameID: "frm_" + UUID().uuidString,
            arbiterInstance: arbiterInstance,
            controllerEpoch: session.model.controllerEpoch,
            geometryGeneration: session.model.geometryGeneration,
            capturedAt: Date().timeIntervalSince1970,
            imageWidth: Double(captured.width),
            imageHeight: Double(captured.height)
        )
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
            session.preview?.stop()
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

    // MARK: - Phase 2 live preview

    /// computer.preview_start: begin continuous capture + H.264 encoding.
    func handlePreviewStart(_ params: ComputerPreviewStartParams) throws -> ComputerPreviewStartResult {
        try queue.sync { [self] in
            guard sessions[params.computer_session_id] != nil else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            var session = sessions[params.computer_session_id]!
            guard session.preview == nil else {
                throw ComputerEngineError(code: -32602, reason: .invalidParams, detail: "preview already started")
            }
            guard environment.permitsObservation else {
                throw ComputerEngineError(code: -32603, reason: .notActive, detail: "environment \(environment.rawValue) does not expose desktop pixels")
            }
            let (display, _) = try ScreenCapture.resolveDisplay(targetID: params.target_id)
            // The daemon negotiates H.264 Main Level 3.1. Preserve aspect
            // ratio while keeping the encoded frame within that level's
            // 3,600-macroblock limit.
            let logical = geometry.geometry(for: display.displayID)
            let logicalWidth = logical?.logicalWidth ?? Double(display.width)
            let logicalHeight = logical?.logicalHeight ?? Double(display.height)
            let dimensions = PreviewStreamer.level31Shape(logicalWidth: logicalWidth, logicalHeight: logicalHeight)
            let width = dimensions.width
            let height = dimensions.height
            let shape = PreviewStreamer.StreamShape(width: width, height: height, fps: 12, displayID: String(display.displayID))
            let streamer = PreviewStreamer(display: display, shape: shape)
            guard streamer.start() else {
                throw ComputerEngineError(code: -32603, reason: .permissionDenied, detail: "capture or encoder start failed")
            }
            session.preview = streamer
            session.previewControl = params.control
            sessions[params.computer_session_id] = session
            return ComputerPreviewStartResult(
                computer_session_id: params.computer_session_id,
                width: width, height: height, fps: shape.fps,
                video_codec: "H264", control: params.control,
                display_id: shape.displayID
            )
        }
    }

    /// computer.preview_frame: long-poll the next Annex-B sample.
    func handlePreviewFrame(_ params: ComputerPreviewFrameParams) throws -> (result: ComputerPreviewFrameResult, data: Data?) {
        let streamer: PreviewStreamer = try queue.sync { [self] in
            guard let session = sessions[params.computer_session_id], let streamer = session.preview else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no preview stream for this session")
            }
            return streamer
        }
        guard let sample = streamer.nextSample(waitMS: params.wait_ms) else {
            let health = streamer.captureHealth()
            return (ComputerPreviewFrameResult(
                computer_session_id: params.computer_session_id,
                capture_state: health.state.rawValue,
                last_complete_age_ms: health.lastCompleteAgeMS
            ), nil)
        }
        let health = streamer.captureHealth()
        return (
            ComputerPreviewFrameResult(
                computer_session_id: params.computer_session_id,
                sample: sample.sequence,
                key_frame: sample.keyFrame,
                timestamp_us: sample.timestampUS,
                attachment_id: "pvf_\(sample.sequence)",
                capture_state: health.state.rawValue,
                last_complete_age_ms: health.lastCompleteAgeMS
            ),
            sample.data
        )
    }

    /// computer.preview_event: remote-human control and input events.
    func handlePreviewEvent(_ params: ComputerPreviewEventParams) throws -> ComputerPreviewEventResult {
        try queue.sync { [self] in
            let id = params.computer_session_id
            guard var session = sessions[id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            guard session.previewControl else {
                return ComputerPreviewEventResult(
                    computer_session_id: id, accepted: false,
                    reason: "preview_view_only",
                    controller: session.model.controller.rawValue,
                    controller_channel: "remote",
                    controller_epoch: Int64(session.model.controllerEpoch)
                )
            }
            switch params.op {
            case "pause":
                let transition = session.model.suspend(reason: .remotePause)
                injector.releaseHeldInput()
                noteTransition(transition.reason.reportReason)
                return ComputerPreviewEventResult(
                    computer_session_id: id, accepted: true,
                    controller: session.model.controller.rawValue,
                    controller_channel: "remote",
                    controller_epoch: Int64(session.model.controllerEpoch)
                )
            case "takeover":
                guard session.model.permitsRemoteResume, environment.permitsInputControl else {
                    return ComputerPreviewEventResult(computer_session_id: id, accepted: false, reason: "not_active",
                        controller: session.model.controller.rawValue, controller_channel: "remote",
                        controller_epoch: Int64(session.model.controllerEpoch))
                }
                guard session.preview?.hasFreshCompleteFrame(maxAge: Self.maxFrameAge) == true else {
                    return ComputerPreviewEventResult(computer_session_id: id, accepted: false, reason: "stale_frame",
                        controller: session.model.controller.rawValue, controller_channel: "remote",
                        controller_epoch: Int64(session.model.controllerEpoch))
                }
                guard !sessions.values.contains(where: { !$0.model.permitsRemoteResume }) else {
                    return ComputerPreviewEventResult(computer_session_id: id, accepted: false, reason: "local_human_resume_required",
                        controller: session.model.controller.rawValue, controller_channel: "remote",
                        controller_epoch: Int64(session.model.controllerEpoch))
                }
                for other in sessions.values where other.id != id && other.model.controller != .none {
                    _ = other.model.suspend(reason: .remotePause)
                }
                let transition = session.model.takeoverByRemoteHuman()
                injector.releaseHeldInput()
                noteTransition(.controllerChanged)
                return ComputerPreviewEventResult(
                    computer_session_id: id, accepted: true,
                    controller: session.model.controller.rawValue,
                    controller_channel: "remote",
                    controller_epoch: Int64(transition.controllerEpoch)
                )
            case "resume_agent":
                guard session.model.permitsRemoteResume else {
                    return ComputerPreviewEventResult(computer_session_id: id, accepted: false, reason: "local_human_resume_required",
                        controller: session.model.controller.rawValue, controller_channel: "remote",
                        controller_epoch: Int64(session.model.controllerEpoch))
                }
                // A remote control grant is a human actor (§11.4); the model
                // path can never reach this. Resuming while the remote human
                // actively holds control first suspends that control (fresh
                // observation still applies) so the agent path re-acquires.
                if session.model.state == .active {
                    let transition = session.model.suspend(reason: .remotePause)
                    injector.releaseHeldInput()
                    noteTransition(transition.reason.reportReason)
                }
                let result = try resumeAfterFreshObservation(session: session)
                noteTransition(.controllerChanged)
                return ComputerPreviewEventResult(
                    computer_session_id: id, accepted: true,
                    controller: result.controller,
                    controller_channel: "remote",
                    controller_epoch: result.controller_epoch
                )
            case "stop":
                let transition = session.model.suspend(reason: .emergencyStop)
                injector.releaseHeldInput()
                noteTransition(transition.reason.reportReason)
                session.preview?.stop()
                session.preview = nil
                sessions[id] = session
                return ComputerPreviewEventResult(
                    computer_session_id: id, accepted: true,
                    controller: session.model.controller.rawValue,
                    controller_channel: "remote",
                    controller_epoch: Int64(session.model.controllerEpoch)
                )
            case "link_lost":
                // Losing the remote human link sets controller none; never
                // agent. The agent stays suspended until a human resumes it.
                if session.model.controller == .human {
                    let transition = session.model.suspend(reason: .remoteLinkLoss)
                    injector.releaseHeldInput()
                    noteTransition(transition.reason.reportReason)
                }
                session.preview?.stop()
                session.preview = nil
                sessions[id] = session
                return ComputerPreviewEventResult(
                    computer_session_id: id, accepted: true,
                    controller: session.model.controller.rawValue,
                    controller_epoch: Int64(session.model.controllerEpoch)
                )
            case "input":
                return try handleRemoteInput(session: session, actionWire: params.action)
            default:
                return ComputerPreviewEventResult(computer_session_id: id, accepted: false, reason: "invalid_params",
                    controller: session.model.controller.rawValue, controller_channel: "remote",
                    controller_epoch: Int64(session.model.controllerEpoch))
            }
        }
    }

    /// Remote human input: admitted only while controller = human(remote).
    /// Every event is revalidated live exactly like the agent path.
    private func handleRemoteInput(session: EngineSession, actionWire: ComputerActionWire?) throws -> ComputerPreviewEventResult {
        let id = session.id
        let refused = { (reason: String) in
            ComputerPreviewEventResult(computer_session_id: id, accepted: false, reason: reason,
                controller: session.model.controller.rawValue, controller_channel: "remote",
                controller_epoch: Int64(session.model.controllerEpoch))
        }
        guard let actionWire, let action = Self.decode(actionWire) else {
            return refused("invalid_params")
        }
        guard session.model.state == .active, session.model.controller == .human, !session.model.humanHold else {
            return refused(session.model.controller == .human ? "human_hold" : "not_active")
        }
        guard environment == .available else { return refused("environment_unsafe") }
        guard inputMonitorUsable, !IsSecureEventInputEnabled() else { return refused("input_unavailable") }
        guard let displayGeometry = geometry.geometry(for: session.targetDisplayID) else {
            return refused("display_unavailable")
        }
        // The preview stream defines the coordinate space the widget maps
        // input through; validate against live geometry via a synthetic
        // fresh frame built from the streamer's image space.
        guard let streamer = session.preview else { return refused("preview_stopped") }
        guard session.canInput, streamer.hasFreshCompleteFrame(maxAge: Self.maxFrameAge) else { return refused("stale_frame") }
        let frame = CitedFrame(
            frameID: "remote-\(streamer.imageWidth)x\(streamer.imageHeight)",
            arbiterInstance: arbiterInstance,
            controllerEpoch: session.model.controllerEpoch,
            geometryGeneration: session.model.geometryGeneration,
            capturedAt: Date().timeIntervalSince1970,
            imageWidth: Double(streamer.imageWidth),
            imageHeight: Double(streamer.imageHeight),
            displayLogicalWidth: displayGeometry.logicalWidth,
            displayLogicalHeight: displayGeometry.logicalHeight,
            displayOriginX: displayGeometry.originX,
            displayOriginY: displayGeometry.originY
        )
        let now = Date().timeIntervalSince1970
        var conditions = PreEventConditions(
            arbiterInstance: arbiterInstance,
            controllerEpoch: session.model.controllerEpoch,
            geometryGeneration: session.model.geometryGeneration,
            secureInputEnabled: IsSecureEventInputEnabled(),
            inputAvailable: true,
            environmentAvailable: true
        )
        if let rejection = ActionValidator.validateBatchPrerequisites(frame: frame, conditions: conditions, now: now, maxFrameAge: Self.maxFrameAge) {
            return refused(rejection.reason.rawValue)
        }
        var global: CGPoint?
        if action.isPointerAction {
            let (point, rejection) = ActionValidator.validatePointerEvent(
                action: action, frame: frame, conditions: conditions,
                selectors: session.appSelectors,
                appUnderPointerProvider: { ScopeProbe.appUnderPointer(globalPoint: $0) }
            )
            if let rejection {
                return refused(rejection.reason.rawValue)
            }
            global = point
        } else if action.isKeyboardAction {
            conditions.frontmostApp = ScopeProbe.frontmostApp()
            conditions.focusedApp = ScopeProbe.focusedApp()
            if let rejection = ActionValidator.validateKeyboardEvent(conditions: conditions, selectors: session.appSelectors) {
                return refused(rejection.reason.rawValue)
            }
        }
        let posted = Self.inject(action: action, at: global, injector: injector)
        return ComputerPreviewEventResult(
            computer_session_id: id, accepted: posted > 0,
            reason: posted > 0 ? nil : "input_unavailable",
            controller: session.model.controller.rawValue,
            controller_channel: "remote",
            controller_epoch: Int64(session.model.controllerEpoch)
        )
    }

    /// computer.preview_stop: stop the capture/encode pipeline.
    func handlePreviewStop(_ params: ComputerPreviewStopParams) throws -> ComputerPreviewStopResult {
        try queue.sync { [self] in
            guard var session = sessions[params.computer_session_id] else {
                throw ComputerEngineError(code: -32602, reason: .unknownSession, detail: "no such engine session")
            }
            session.preview?.stop()
            session.preview = nil
            sessions[params.computer_session_id] = session
            return ComputerPreviewStopResult(computer_session_id: params.computer_session_id, stopped: true)
        }
    }

    /// Drops every session on IPC loss (the reporting connection died):
    /// controller none, queued input discarded, held input released. A new
    /// connection restarts with a fresh arbiter instance.
    func handleConnectionLoss() {
        queue.async { [self] in
            for session in sessions.values {
                _ = session.model.suspend(reason: .ipcLoss)
                session.preview?.stop()
            }
            sessions.removeAll()
            injector.releaseHeldInput()
            stopMonitor()
            arbiterInstance = UUID().uuidString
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
        return stamp.citedFrame(
            displayLogicalWidth: displayGeometry.logicalWidth,
            displayLogicalHeight: displayGeometry.logicalHeight,
            displayOriginX: displayGeometry.originX,
            displayOriginY: displayGeometry.originY
        )
    }

    /// Maps a model-level rejection string onto the wire refusal without losing its meaning.
    static func refusal(forModelRejection reason: String) -> ComputerRefusal {
        switch reason {
        case "human_hold": return .humanHold
        case "stale_frame", "invalid_frame": return .staleFrame
        case "frame_expired": return .frameExpired
        case "controller_changed", "controller_held": return .controllerChanged
        case "geometry_changed": return .geometryChanged
        default: return .notActive
        }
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
    /// Returns the number of hardware events actually posted so results never
    /// claim phantom input.
    @discardableResult
    private static func inject(action: EngineAction, at global: CGPoint?, injector: CGEventInjector) -> Int {
        switch action {
        case .move:
            guard let global else { return 0 }
            return injector.postMouseEvent(type: .mouseMoved, button: .left, globalPoint: global) ? 1 : 0
        case .click(_, _, let button):
            guard let global else { return 0 }
            let (cgButton, down, up) = mouseEventTypes(for: cgButton(of: button))
            var posted = 0
            posted += injector.postMouseEvent(type: down, button: cgButton, globalPoint: global) ? 1 : 0
            Thread.sleep(forTimeInterval: 0.02)
            posted += injector.postMouseEvent(type: up, button: cgButton, globalPoint: global) ? 1 : 0
            return posted
        case .doubleClick(_, _, let button):
            guard let global else { return 0 }
            let (cgButton, down, up) = mouseEventTypes(for: cgButton(of: button))
            var posted = 0
            for clickState in 1...2 {
                posted += injector.postMouseEvent(type: down, button: cgButton, globalPoint: global, clickCount: Int64(clickState)) ? 1 : 0
                Thread.sleep(forTimeInterval: 0.02)
                posted += injector.postMouseEvent(type: up, button: cgButton, globalPoint: global, clickCount: Int64(clickState)) ? 1 : 0
                Thread.sleep(forTimeInterval: 0.02)
            }
            return posted
        case .drag(let fromX, let fromY, let toX, let toY, let button):
            guard let global else { return 0 }
            let cgButton = cgButton(of: button)
            let (_, down, up) = mouseEventTypes(for: cgButton)
            let drag: CGEventType = cgButton == .right ? .rightMouseDragged : (cgButton == .center ? .otherMouseDragged : .leftMouseDragged)
            let end = CGPoint(x: global.x + (toX - fromX), y: global.y + (toY - fromY))
            var posted = 0
            posted += injector.postMouseEvent(type: down, button: cgButton, globalPoint: global) ? 1 : 0
            Thread.sleep(forTimeInterval: 0.05)
            posted += injector.postMouseEvent(type: drag, button: cgButton, globalPoint: end) ? 1 : 0
            Thread.sleep(forTimeInterval: 0.05)
            posted += injector.postMouseEvent(type: up, button: cgButton, globalPoint: end) ? 1 : 0
            return posted
        case .scroll(_, _, let deltaX, let deltaY):
            return injector.postMouseEvent(
                type: .scrollWheel, button: .left,
                globalPoint: ScreenGeometry.cursorGlobalPosition(),
                scrollDelta: (Int32(deltaX), Int32(deltaY))
            ) ? 1 : 0
        case .typeText(let text):
            return injector.postUnicodeText(text)
        case .keypress(let keys):
            var flags: CGEventFlags = []
            var modifierKeyCodes: [CGKeyCode] = []
            var normalKeyCodes: [CGKeyCode] = []
            for name in keys {
                guard let keyCode = CGEventInjector.keyCode(for: name) else { continue }
                if CGEventInjector.isModifierKey(keyCode), let flag = CGEventInjector.modifierFlag(for: name) {
                    flags.insert(flag)
                    modifierKeyCodes.append(keyCode)
                } else {
                    normalKeyCodes.append(keyCode)
                }
            }
            var posted = 0
            for keyCode in modifierKeyCodes {
                posted += injector.postKeyEvent(keyCode: keyCode, keyDown: true, flags: flags) ? 1 : 0
            }
            for keyCode in normalKeyCodes {
                posted += injector.postKeyEvent(keyCode: keyCode, keyDown: true, flags: flags) ? 1 : 0
                posted += injector.postKeyEvent(keyCode: keyCode, keyDown: false, flags: flags) ? 1 : 0
            }
            for keyCode in modifierKeyCodes.reversed() {
                posted += injector.postKeyEvent(keyCode: keyCode, keyDown: false, flags: []) ? 1 : 0
            }
            return posted
        case .wait:
            return 0
        }
    }

    private static func mouseEventTypes(for cgButton: CGMouseButton) -> (CGMouseButton, CGEventType, CGEventType) {
        let down: CGEventType
        let up: CGEventType
        switch cgButton {
        case .right: down = .rightMouseDown; up = .rightMouseUp
        case .center: down = .otherMouseDown; up = .otherMouseUp
        default: down = .leftMouseDown; up = .leftMouseUp
        }
        return (cgButton, down, up)
    }

    private static func cgButton(of button: EngineMouseButton) -> CGMouseButton {
        switch button {
        case .left: return .left
        case .right: return .right
        case .middle: return .center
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
        case .remotePause: return .controllerChanged
        case .remoteLinkLoss: return .controllerChanged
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

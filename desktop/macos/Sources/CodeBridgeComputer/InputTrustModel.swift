import Foundation

/// Two-class input trust model (DECISION: TWO_CLASS_INPUT_TRUST_MODEL, Phase 0C 2026-10-03;
/// promoted into the production `CodeBridgeComputer` module 2026-10-04).
///
/// This is a pure classifier: it decides how an already-observed sample must be treated. The
/// listen-only event tap that produces samples (and all injection) stays acceptance-only in the
/// `codebridge-probe` target; this module never observes or posts events.
///
/// macOS public APIs can prove *who posted* an event (`kCGEventSourceUnixProcessID`, plus the
/// per-session self marker written to `kCGEventSourceUserData` on every engine-injected event).
/// They cannot reliably distinguish "real hardware" from "third-party synthetic that spoofed a
/// hardware-like source". Therefore the trust model is exactly two classes:
///
/// - `selfSynthetic`  — posted by this engine process AND carrying the current self marker.
/// - `nonSelfInput`   — everything else (hardware, third-party synthetic, unmarked events from
///                      this PID, unknown origin). ALL of it preempts/fails closed.
///
/// A marker mismatch on an event sourced from our own PID is still `nonSelfInput`: an agent
/// payload must not be able to strip the marker and have the event treated as human input.
public enum InputTrustClass: String, Codable, Equatable, Sendable {
    case selfSynthetic
    case nonSelfInput
}

/// The per-control-session self marker. Generated fresh per session; not a secret; never
/// model-specifiable; used only for origin classification.
public struct SelfInputMarker: Equatable, Sendable {
    public let value: Int64

    public init() {
        // Non-secret random marker; kCGEventSourceUserData is a public 64-bit event field.
        self.value = Int64(bitPattern: UInt64.random(in: 1...UInt64.max))
    }

    public init(value: Int64) {
        self.value = value
    }
}

public struct InputTrustSample: Equatable, Sendable {
    /// `kCGEventSourceUnixProcessID`: 0 for hardware, otherwise the posting process.
    public var sourceProcessID: Int32
    /// `kCGEventSourceUserData` carried by the event (0 when absent).
    public var sourceUserData: Int64
    public var secureInputEnabled: Bool

    public init(sourceProcessID: Int32, sourceUserData: Int64, secureInputEnabled: Bool) {
        self.sourceProcessID = sourceProcessID
        self.sourceUserData = sourceUserData
        self.secureInputEnabled = secureInputEnabled
    }
}

public enum InputTrustDecision: Equatable, Sendable {
    case trustedSelfSynthetic
    case preemptNonSelf(reason: String)
}

public enum InputTrustClassifier {
    /// TWO_CLASS_INPUT_TRUST_MODEL: provably-ours-and-marked is self; everything else is non-self
    /// and preempts. Unknown never resolves to safe.
    public static func classify(
        sample: InputTrustSample,
        engineProcessID: Int32,
        marker: SelfInputMarker
    ) -> InputTrustClass {
        if sample.sourceProcessID == engineProcessID && sample.sourceUserData == marker.value {
            return .selfSynthetic
        }
        return .nonSelfInput
    }

    public static func decision(_ trust: InputTrustClass) -> InputTrustDecision {
        switch trust {
        case .selfSynthetic:
            return .trustedSelfSynthetic
        case .nonSelfInput:
            return .preemptNonSelf(reason: "non_self_input")
        }
    }

    public static func decision(
        sample: InputTrustSample,
        engineProcessID: Int32,
        marker: SelfInputMarker
    ) -> InputTrustDecision {
        decision(classify(sample: sample, engineProcessID: engineProcessID, marker: marker))
    }
}

/// Pure proof surface for the input-trust gate, used by the module's tests and by the Phase 0C
/// acceptance evidence. Not exposed to any MCP caller; it never observes or posts an event.
public enum InputTrustGate {
    /// Simulates the full physical-preemption sequence against the suspension model:
    /// agent control on a fresh frame, two queued no-op fixtures, a non-self event observed →
    /// controller=none, both fixtures discarded, epoch advanced, human hold set, model resume
    /// denied, human resume granted with a fresh frame and a new epoch.
    public struct PreemptionProof {
        public let physicalEventObserved: Bool
        public let controllerAfterPreemption: ComputerControllerKind
        public let epochInvalidated: Bool
        public let fixturesDiscarded: Int
        public let humanHoldSet: Bool
        public let modelResumeDenied: Bool
        public let humanResumeEpoch: Int
        public let oldEpoch: Int
    }

    public static func physicalPreemptionProof(model: ComputerSuspensionModel) -> PreemptionProof {
        let now: TimeInterval = Date().timeIntervalSince1970
        let frame0 = FrameStamp(
            frameID: "pf-f0", arbiterInstance: model.arbiterInstance,
            controllerEpoch: model.controllerEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: now
        )
        _ = model.activate(frame: frame0)
        _ = model.acquireAgentControl(frameID: frame0.frameID, now: now)
        let oldEpoch = model.controllerEpoch
        let planFrame = FrameStamp(
            frameID: "pf-f1", arbiterInstance: model.arbiterInstance,
            controllerEpoch: oldEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: now
        )
        _ = model.recordFrame(planFrame)
        _ = model.enqueue(QueuedInputAction(actionID: "P0", frameID: "pf-f1", kind: "test_noop"), now: now)
        _ = model.enqueue(QueuedInputAction(actionID: "P1", frameID: "pf-f1", kind: "test_noop"), now: now)

        // Non-self event observed by the monitor (hardware: pid 0, no marker).
        let physical = InputTrustSample(sourceProcessID: 0, sourceUserData: 0, secureInputEnabled: false)
        let trust = InputTrustClassifier.classify(sample: physical, engineProcessID: getpid(), marker: SelfInputMarker())
        guard case .preemptNonSelf = InputTrustClassifier.decision(trust) else {
            return PreemptionProof(
                physicalEventObserved: false, controllerAfterPreemption: model.controller,
                epochInvalidated: false, fixturesDiscarded: 0, humanHoldSet: false,
                modelResumeDenied: false, humanResumeEpoch: model.controllerEpoch, oldEpoch: oldEpoch
            )
        }
        let transition = model.suspend(reason: .localInputPreemption)
        let discarded = transition.discardedActions

        // Model-path resume must be denied while on human hold.
        let freshForModel = FrameStamp(
            frameID: "pf-f2", arbiterInstance: model.arbiterInstance,
            controllerEpoch: model.controllerEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: now + 1
        )
        var modelDenied = false
        if case .rejected = model.resumeAfterFreshObservation(frame: freshForModel, humanActor: false, now: now + 1) {
            modelDenied = true
        }

        // Human resume with a fresh frame yields a new epoch.
        let freshForHuman = FrameStamp(
            frameID: "pf-f3", arbiterInstance: model.arbiterInstance,
            controllerEpoch: model.controllerEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: now + 2
        )
        _ = model.recordFrame(freshForHuman)
        var humanEpoch = model.controllerEpoch
        if case .granted(let epoch) = model.resumeAfterFreshObservation(frame: freshForHuman, humanActor: true, now: now + 2) {
            humanEpoch = epoch
        }

        return PreemptionProof(
            physicalEventObserved: true,
            controllerAfterPreemption: transition.controller,
            epochInvalidated: transition.controllerEpoch != oldEpoch,
            fixturesDiscarded: discarded,
            humanHoldSet: transition.requiresHumanResume,
            modelResumeDenied: modelDenied,
            humanResumeEpoch: humanEpoch,
            oldEpoch: oldEpoch
        )
    }

    /// Marker validation matrix used by the acceptance evidence.
    public struct MarkerCase {
        public let name: String
        public let sample: InputTrustSample
        public let expectSelf: Bool
    }

    public static func markerMatrix(engineProcessID: Int32, marker: SelfInputMarker) -> [(String, InputTrustClass)] {
        let cases: [MarkerCase] = [
            .init(name: "own_marked", sample: .init(sourceProcessID: engineProcessID, sourceUserData: marker.value, secureInputEnabled: false), expectSelf: true),
            .init(name: "hardware_unmarked", sample: .init(sourceProcessID: 0, sourceUserData: 0, secureInputEnabled: false), expectSelf: false),
            .init(name: "other_process_unmarked", sample: .init(sourceProcessID: 999, sourceUserData: 0, secureInputEnabled: false), expectSelf: false),
            .init(name: "own_pid_marker_stripped", sample: .init(sourceProcessID: engineProcessID, sourceUserData: 0, secureInputEnabled: false), expectSelf: false),
            .init(name: "own_pid_foreign_marker", sample: .init(sourceProcessID: engineProcessID, sourceUserData: marker.value &+ 1, secureInputEnabled: false), expectSelf: false),
            .init(name: "unknown_negative_pid", sample: .init(sourceProcessID: -1, sourceUserData: 0, secureInputEnabled: false), expectSelf: false),
        ]
        return cases.map { c in
            (c.name, InputTrustClassifier.classify(sample: c.sample, engineProcessID: engineProcessID, marker: marker))
        }
    }
}

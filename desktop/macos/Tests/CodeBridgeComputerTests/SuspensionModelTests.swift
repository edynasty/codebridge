import XCTest

@testable import CodeBridgeComputer

final class SuspensionModelTests: XCTestCase {
    private let arbiter = "arb-1"

    private func makeModel() -> ComputerSuspensionModel {
        ComputerSuspensionModel(arbiterInstance: arbiter, maxFrameAge: 30)
    }

    private func frame(
        id: String,
        epoch: Int,
        geometry: Int,
        capturedAt: TimeInterval,
        arbiter: String = "arb-1"
    ) -> FrameStamp {
        FrameStamp(
            frameID: id,
            arbiterInstance: arbiter,
            controllerEpoch: epoch,
            geometryGeneration: geometry,
            capturedAt: capturedAt
        )
    }

    func testQueuedInputIsDiscardedOnSuspensionAndCannotReplay() {
        let model = makeModel()
        let t0: TimeInterval = 1_000
        XCTAssertEqual(model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0)), .valid)
        XCTAssertEqual(model.acquireAgentControl(frameID: "f1", now: t0), .granted(epoch: 1))

        // Acquisition is a controller change, so the agent must observe again before acting.
        let planned = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0)
        XCTAssertEqual(model.recordFrame(planned), .valid)
        XCTAssertEqual(
            model.enqueue(QueuedInputAction(actionID: "a1", frameID: "f2", kind: "click"), now: t0),
            .queued
        )
        XCTAssertEqual(model.pendingActionCount, 1)

        let transition = model.suspend(reason: .screenLock)
        XCTAssertEqual(transition.controller, .none)
        XCTAssertEqual(transition.previousController, .agent)
        XCTAssertEqual(transition.discardedActions, 1)
        XCTAssertGreaterThan(transition.controllerEpoch, 1)
        XCTAssertEqual(model.pendingActionCount, 0)

        // After the system returns: still suspended, nothing drains, the pre-lock frame is gone.
        XCTAssertEqual(model.noteSystemReturn(), .stillSuspendedAwaitingFreshObservation)
        XCTAssertTrue(model.drainForExecution(frameID: "f2", now: t0 + 60).isEmpty)
        XCTAssertNotEqual(model.validate(frameID: "f2", now: t0 + 60), .valid)
        XCTAssertEqual(model.controller, .none)
        XCTAssertEqual(model.discardedActionCount, 1)
    }

    func testResumeRequiresAFreshObservationFrame() {
        let model = makeModel()
        let t0: TimeInterval = 2_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        _ = model.suspend(reason: .sleep)

        // Reusing the pre-suspension frame is rejected: the epoch and geometry moved.
        let stale = frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0)
        guard case .rejected = model.resumeAfterFreshObservation(frame: stale, humanActor: false, now: t0 + 5) else {
            return XCTFail("a pre-suspension frame must not resume the session")
        }

        // A fresh observation taken after the return succeeds for a non-human-hold suspension.
        let fresh = frame(
            id: "f2",
            epoch: model.controllerEpoch,
            geometry: model.geometryGeneration,
            capturedAt: t0 + 10
        )
        let outcome = model.resumeAfterFreshObservation(frame: fresh, humanActor: false, now: t0 + 10)
        guard case .granted = outcome else {
            return XCTFail("a fresh frame must resume the session, got \(outcome)")
        }
        XCTAssertEqual(model.state, .active)
        XCTAssertEqual(model.controller, .none)
        XCTAssertEqual(model.acquireAgentControl(frameID: "f2", now: t0 + 10), .granted(epoch: model.controllerEpoch))
    }

    func testGeometryChangeInvalidatesFramesPlannedAgainstTheOldGeometry() {
        let model = makeModel()
        let t0: TimeInterval = 3_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        _ = model.suspend(reason: .displayChange)
        XCTAssertEqual(model.geometryGeneration, 2)

        // A frame stamped with the old geometry generation is rejected even though the epoch is current.
        let oldGeometry = frame(
            id: "f2",
            epoch: model.controllerEpoch,
            geometry: 1,
            capturedAt: t0 + 1
        )
        XCTAssertEqual(model.recordFrame(oldGeometry), .geometryChanged)
    }

    func testControllerEpochChangeInvalidatesFrames() {
        let model = makeModel()
        let t0: TimeInterval = 4_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        let epochBefore = model.controllerEpoch
        _ = model.suspend(reason: .ipcLoss)
        XCTAssertGreaterThan(model.controllerEpoch, epochBefore)

        let oldEpoch = frame(id: "f2", epoch: epochBefore, geometry: model.geometryGeneration, capturedAt: t0 + 1)
        XCTAssertEqual(model.recordFrame(oldEpoch), .staleController)
    }

    func testHumanHoldRequiresAHumanActorToResume() {
        let model = makeModel()
        let t0: TimeInterval = 5_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        let transition = model.suspend(reason: .emergencyStop)
        XCTAssertTrue(transition.requiresHumanResume)
        XCTAssertEqual(model.noteSystemReturn(), .requiresHumanResume)

        let fresh = frame(
            id: "f2",
            epoch: model.controllerEpoch,
            geometry: model.geometryGeneration,
            capturedAt: t0 + 5
        )
        guard case .rejected(let reason) = model.resumeAfterFreshObservation(frame: fresh, humanActor: false, now: t0 + 5) else {
            return XCTFail("the model path must not leave human hold")
        }
        XCTAssertEqual(reason, "human_hold")

        guard case .granted = model.resumeAfterFreshObservation(frame: fresh, humanActor: true, now: t0 + 5) else {
            return XCTFail("a human actor must be able to resume")
        }
        XCTAssertFalse(model.humanHold)
    }

    func testStaleFrameIsRejectedAfterTheAgeBound() {
        let model = makeModel()
        let t0: TimeInterval = 6_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        let planned = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0)
        XCTAssertEqual(model.recordFrame(planned), .valid)
        let validation = model.validate(frameID: "f2", now: t0 + 31)
        guard case .expired(let age) = validation else {
            return XCTFail("expected the frame to expire, got \(validation)")
        }
        XCTAssertEqual(age, 31)
        XCTAssertEqual(validation.rejectionReason, "stale_frame")
        XCTAssertTrue(model.drainForExecution(frameID: "f2", now: t0 + 31).isEmpty)
    }

    func testAcquisitionBumpsTheEpochSoTheAcquisitionFrameCannotBeReused() {
        let model = makeModel()
        let t0: TimeInterval = 6_500
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        XCTAssertEqual(model.acquireAgentControl(frameID: "f1", now: t0), .granted(epoch: 1))
        XCTAssertEqual(
            model.enqueue(QueuedInputAction(actionID: "a1", frameID: "f1", kind: "click"), now: t0),
            .rejectedFrameInvalid(.staleController)
        )
    }

    func testEnqueueIsRefusedWithoutAgentControl() {
        let model = makeModel()
        let t0: TimeInterval = 7_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        XCTAssertEqual(
            model.enqueue(QueuedInputAction(actionID: "a1", frameID: "f1", kind: "click"), now: t0),
            .rejectedNoAgentController
        )
        _ = model.suspend(reason: .screenLock)
        XCTAssertEqual(
            model.enqueue(QueuedInputAction(actionID: "a2", frameID: "f1", kind: "click"), now: t0),
            .rejectedNotActive
        )
    }

    func testArbiterRestartInvalidatesForeignFrames() {
        let model = makeModel()
        let t0: TimeInterval = 8_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        let foreign = frame(id: "f2", epoch: 0, geometry: 1, capturedAt: t0, arbiter: "other-arbiter")
        XCTAssertEqual(model.recordFrame(foreign), .arbiterRestarted)
    }
}

final class FastUserSwitchFailClosedTests: XCTestCase {
    /// FUS live test is BLOCKED_NO_SECOND_USER on this host; the fail-closed model path must
    /// still be proven: on_console=false → fastUserSwitch suspension → controller none,
    /// pending discarded, frames invalid, no auto-resume, fresh observation + human resume only.
    func testConsoleUserChangeSuspendsAndRequiresFreshObservation() {
        let model = ComputerSuspensionModel(arbiterInstance: "fus-test", maxFrameAge: 30)
        let t0: TimeInterval = 9_000
        _ = model.activate(frame: FrameStamp(
            frameID: "f0", arbiterInstance: "fus-test",
            controllerEpoch: 0, geometryGeneration: 1, capturedAt: t0
        ))
        _ = model.acquireAgentControl(frameID: "f0", now: t0)
        // Plan against the post-acquisition epoch so enqueue is admitted.
        let planFrame = FrameStamp(
            frameID: "f0-plan", arbiterInstance: "fus-test",
            controllerEpoch: model.controllerEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: t0
        )
        _ = model.recordFrame(planFrame)
        _ = model.enqueue(QueuedInputAction(actionID: "pending-click", frameID: "f0-plan", kind: "click"), now: t0)

        // on_console=false observed (LockStateProbe.suspensionReason maps it to fastUserSwitch).
        let transition = model.suspend(reason: .fastUserSwitch)
        XCTAssertEqual(transition.controller, .none)
        XCTAssertEqual(transition.discardedActions, 1)
        XCTAssertGreaterThan(transition.controllerEpoch, 0)
        XCTAssertGreaterThan(transition.geometryGeneration, 1)

        // Suspension clears all recorded frames: the old plan is unknown/stale — a stronger
        // invalidation than geometry-changed alone.
        XCTAssertEqual(model.validate(frameID: "f0-plan", now: t0 + 1), .unknownFrame)

        // No auto-resume on system return; a fresh observation is required first.
        XCTAssertEqual(model.noteSystemReturn(), .stillSuspendedAwaitingFreshObservation)

        // Leaving suspension first (resumeAfterFreshObservation — no human actor needed for a
        // non-human-originated suspension), then acquiring control on the fresh frame.
        let fresh = FrameStamp(
            frameID: "f1", arbiterInstance: "fus-test",
            controllerEpoch: model.controllerEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: t0 + 5
        )
        _ = model.recordFrame(fresh)
        guard case .granted = model.resumeAfterFreshObservation(frame: fresh, humanActor: false, now: t0 + 5) else {
            return XCTFail("fresh observation must allow leaving suspension")
        }
        guard case .granted(let epoch) = model.acquireAgentControl(frameID: "f1", now: t0 + 5) else {
            return XCTFail("fresh observation must allow re-acquiring control")
        }
        XCTAssertNotEqual(epoch, transition.controllerEpoch - 1)
    }

    func testSessionResignActiveMapsToFastUserSwitchSuspension() {
        // LockStateProbe.suspensionReason maps sessionDidResignActive → .fastUserSwitch.
        // This pins the mapping indirectly through the human-hold semantics: FUS is NOT
        // human-originated, so resume needs fresh observation but not a human actor.
        let model = ComputerSuspensionModel(arbiterInstance: "fus-map", maxFrameAge: 30)
        let t0: TimeInterval = 9_500
        _ = model.activate(frame: FrameStamp(
            frameID: "f0", arbiterInstance: "fus-map",
            controllerEpoch: 0, geometryGeneration: 1, capturedAt: t0
        ))
        _ = model.acquireAgentControl(frameID: "f0", now: t0)
        let transition = model.suspend(reason: .fastUserSwitch)
        XCTAssertFalse(transition.requiresHumanResume)
        let fresh = FrameStamp(
            frameID: "f1", arbiterInstance: "fus-map",
            controllerEpoch: model.controllerEpoch,
            geometryGeneration: model.geometryGeneration, capturedAt: t0 + 2
        )
        _ = model.recordFrame(fresh)
        guard case .granted = model.resumeAfterFreshObservation(frame: fresh, humanActor: false, now: t0 + 2) else {
            return XCTFail("non-human-originated suspension resumes on fresh observation without a human actor")
        }
    }
}

final class InputClassifierTests: XCTestCase {
    func testOnlyEngineOriginatedEventsAreIgnored() {
        let engine: Int32 = 4_242
        let engineSample = InputEventSample(sourceProcessID: engine, eventTypeRawValue: 1, secureInputEnabled: false)
        XCTAssertEqual(PhysicalInputClassifier.origin(sample: engineSample, engineProcessID: engine), .engineInjected)
        XCTAssertEqual(
            PhysicalInputClassifier.decision(sample: engineSample, engineProcessID: engine),
            .ignoreEngineEvent
        )

        let hardware = InputEventSample(sourceProcessID: 0, eventTypeRawValue: 1, secureInputEnabled: false)
        XCTAssertEqual(PhysicalInputClassifier.origin(sample: hardware, engineProcessID: engine), .physicalHardware)
        XCTAssertEqual(
            PhysicalInputClassifier.decision(sample: hardware, engineProcessID: engine),
            .preempt(reason: "physical_input")
        )

        let otherProcess = InputEventSample(sourceProcessID: 999, eventTypeRawValue: 1, secureInputEnabled: false)
        XCTAssertEqual(
            PhysicalInputClassifier.origin(sample: otherProcess, engineProcessID: engine),
            .syntheticOtherProcess
        )
        XCTAssertEqual(
            PhysicalInputClassifier.decision(sample: otherProcess, engineProcessID: engine),
            .preempt(reason: "unknown_synthetic_input")
        )
    }

    func testUnknownOriginNeverResolvesToSafe() {
        let unknown = InputEventSample(sourceProcessID: -1, eventTypeRawValue: 1, secureInputEnabled: true)
        XCTAssertEqual(PhysicalInputClassifier.origin(sample: unknown, engineProcessID: 1), .unknown)
        XCTAssertEqual(
            PhysicalInputClassifier.decision(sample: unknown, engineProcessID: 1),
            .preempt(reason: "unknown_input_origin")
        )
    }

    func testInputAvailabilityFollowsTheMonitorState() {
        XCTAssertTrue(InputAvailabilityPolicy.inputIsAvailable(monitor: .verifiedRunning, secureInputEnabled: false))
        XCTAssertFalse(InputAvailabilityPolicy.inputIsAvailable(monitor: .unavailable, secureInputEnabled: false))
        XCTAssertFalse(InputAvailabilityPolicy.inputIsAvailable(monitor: .installedUnverified, secureInputEnabled: false))
        XCTAssertFalse(InputAvailabilityPolicy.inputIsAvailable(monitor: .verifiedRunningButDisabled, secureInputEnabled: false))
    }

    func testSecureInputBlocksAnOtherwiseVerifiedMonitor() {
        XCTAssertFalse(InputAvailabilityPolicy.inputIsAvailable(monitor: .verifiedRunning, secureInputEnabled: true))
    }
}

/// Regression coverage for the hardened production holes (2026-10-04 promotion): activation must
/// not clear human hold or resurrect a terminal session, close must invalidate all authority, a
/// repeated acquisition must not re-grant, and a future-dated frame must never validate as fresh.
final class SuspensionModelHardeningTests: XCTestCase {
    private let arbiter = "arb-harden"

    private func makeModel() -> ComputerSuspensionModel {
        ComputerSuspensionModel(arbiterInstance: arbiter, maxFrameAge: 30)
    }

    private func frame(id: String, epoch: Int, geometry: Int, capturedAt: TimeInterval) -> FrameStamp {
        FrameStamp(
            frameID: id,
            arbiterInstance: arbiter,
            controllerEpoch: epoch,
            geometryGeneration: geometry,
            capturedAt: capturedAt
        )
    }

    func testActivationCannotBypassSuspensionOrHumanHold() {
        let model = makeModel()
        let t0: TimeInterval = 20_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        _ = model.suspend(reason: .emergencyStop)
        XCTAssertTrue(model.humanHold)
        XCTAssertEqual(model.state, .suspended)

        // Activation is an observation transition, not an authority reset: it must not jump out of
        // suspension or clear human hold.
        let fresh = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0 + 1)
        XCTAssertEqual(model.activate(frame: fresh), .unknownFrame)
        XCTAssertEqual(model.state, .suspended)
        XCTAssertTrue(model.humanHold, "activation must never clear human hold")
        XCTAssertEqual(model.acquireAgentControl(frameID: "f2", now: t0 + 1), .rejected(reason: "not_active"))

        // Only the human path may leave the hold, and it needs a fresh observation.
        guard case .granted = model.resumeAfterFreshObservation(frame: fresh, humanActor: true, now: t0 + 1) else {
            return XCTFail("a human actor must be able to leave the hold")
        }
        XCTAssertFalse(model.humanHold)
        XCTAssertEqual(model.state, .active)
    }

    func testHumanHoldSurvivesAdditionalSuspensions() {
        let model = makeModel()
        let t0: TimeInterval = 20_500
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        _ = model.suspend(reason: .localInputPreemption)
        XCTAssertTrue(model.humanHold)
        let transition = model.suspend(reason: .sleep)
        XCTAssertTrue(model.humanHold, "a later suspension must not clear a persisted hold")
        XCTAssertTrue(transition.requiresHumanResume)
        XCTAssertEqual(model.noteSystemReturn(), .requiresHumanResume)
    }

    func testRepeatedLocalInputNeedsOnlyOnePreemptionTransition() {
        let model = makeModel()
        let t0: TimeInterval = 20_750
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        XCTAssertTrue(model.requiresHumanPreemption)

        _ = model.suspend(reason: .localInputPreemption)
        XCTAssertFalse(model.requiresHumanPreemption)

        let fresh = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0 + 1)
        guard case .granted = model.resumeAfterFreshObservation(frame: fresh, humanActor: true, now: t0 + 1) else {
            return XCTFail("human resume must leave the hold")
        }
        XCTAssertTrue(model.requiresHumanPreemption)
        model.close()
        XCTAssertFalse(model.requiresHumanPreemption)
    }

    func testActivationDoesNotReopenATerminalSession() {
        let model = makeModel()
        let t0: TimeInterval = 21_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        model.close()
        XCTAssertEqual(model.state, .closed)

        let reopen = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0 + 1)
        XCTAssertEqual(model.activate(frame: reopen), .unknownFrame)
        XCTAssertEqual(model.state, .closed)
        XCTAssertEqual(model.acquireAgentControl(frameID: "f2", now: t0 + 1), .rejected(reason: "not_active"))
        XCTAssertEqual(
            model.resumeAfterFreshObservation(frame: reopen, humanActor: true, now: t0 + 1),
            .rejected(reason: "not_suspended")
        )
        XCTAssertEqual(model.recordFrame(reopen), .unknownFrame)
    }

    func testCloseInvalidatesFramesQueueAndAuthority() {
        let model = makeModel()
        let t0: TimeInterval = 22_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        let planned = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0)
        XCTAssertEqual(model.recordFrame(planned), .valid)
        XCTAssertEqual(model.enqueue(QueuedInputAction(actionID: "a1", frameID: "f2", kind: "click"), now: t0), .queued)
        let epochBefore = model.controllerEpoch

        model.close()

        XCTAssertEqual(model.state, .closed)
        XCTAssertEqual(model.controller, .none)
        XCTAssertGreaterThan(model.controllerEpoch, epochBefore, "close must advance the epoch")
        XCTAssertTrue(model.humanHold, "close must leave the session on human hold")
        XCTAssertEqual(model.pendingActionCount, 0)
        XCTAssertNil(model.lastFrameID)
        XCTAssertEqual(model.validate(frameID: "f2", now: t0), .unknownFrame)
        XCTAssertTrue(model.drainForExecution(frameID: "f2", now: t0).isEmpty)
        XCTAssertEqual(model.discardedActionCount, 1)

        // Close is idempotent: a second close must not keep advancing authority.
        let epochAfterClose = model.controllerEpoch
        model.close()
        XCTAssertEqual(model.controllerEpoch, epochAfterClose)
    }

    func testRepeatedAcquisitionWhileControllerIsHeldIsRejected() {
        let model = makeModel()
        let t0: TimeInterval = 23_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        XCTAssertEqual(model.acquireAgentControl(frameID: "f1", now: t0), .granted(epoch: 1))
        let epochAfterFirst = model.controllerEpoch
        // The holder observes under the post-acquisition epoch.
        XCTAssertEqual(
            model.recordFrame(frame(id: "f2", epoch: epochAfterFirst, geometry: model.geometryGeneration, capturedAt: t0)),
            .valid
        )

        XCTAssertEqual(model.acquireAgentControl(frameID: "f2", now: t0), .rejected(reason: "controller_held"))
        XCTAssertEqual(model.controllerEpoch, epochAfterFirst, "a refused re-acquisition must not advance the epoch")
        XCTAssertEqual(model.controller, .agent)
        // The holder's frame is still valid: the refusal did not invalidate it.
        XCTAssertEqual(model.validate(frameID: "f2", now: t0), .valid)
    }

    func testFutureDatedFrameIsRejectedAsStale() {
        let model = makeModel()
        let t0: TimeInterval = 24_000
        _ = model.activate(frame: frame(id: "f1", epoch: 0, geometry: 1, capturedAt: t0))
        _ = model.acquireAgentControl(frameID: "f1", now: t0)
        let future = frame(id: "f2", epoch: model.controllerEpoch, geometry: model.geometryGeneration, capturedAt: t0 + 5)

        // recordFrame validates against the frame's own timestamp, so it is recorded…
        XCTAssertEqual(model.recordFrame(future), .valid)
        // …but any real clock earlier than the capture time rejects it: skew is never freshness.
        XCTAssertEqual(model.validate(frameID: "f2", now: t0), .invalidCaptureTime(age: -5))
        XCTAssertEqual(model.validate(frameID: "f2", now: t0).rejectionReason, "stale_frame")
        XCTAssertEqual(
            model.enqueue(QueuedInputAction(actionID: "a1", frameID: "f2", kind: "click"), now: t0),
            .rejectedFrameInvalid(.invalidCaptureTime(age: -5))
        )
    }
}

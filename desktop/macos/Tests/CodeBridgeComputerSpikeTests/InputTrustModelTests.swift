import XCTest

@testable import CodeBridgeComputerSpike

final class InputTrustModelTests: XCTestCase {
    private let engine: Int32 = 4_242

    func testOwnMarkedEventIsSelfSynthetic() {
        let marker = SelfInputMarker()
        let sample = InputTrustSample(sourceProcessID: engine, sourceUserData: marker.value, secureInputEnabled: false)
        XCTAssertEqual(InputTrustClassifier.classify(sample: sample, engineProcessID: engine, marker: marker), .selfSynthetic)
        XCTAssertEqual(InputTrustClassifier.decision(sample: sample, engineProcessID: engine, marker: marker), .trustedSelfSynthetic)
    }

    func testHardwareIsNonSelfAndPreempts() {
        let marker = SelfInputMarker()
        let sample = InputTrustSample(sourceProcessID: 0, sourceUserData: 0, secureInputEnabled: false)
        XCTAssertEqual(InputTrustClassifier.classify(sample: sample, engineProcessID: engine, marker: marker), .nonSelfInput)
        XCTAssertEqual(InputTrustClassifier.decision(sample: sample, engineProcessID: engine, marker: marker), .preemptNonSelf(reason: "non_self_input"))
    }

    func testOtherProcessSyntheticIsNonSelf() {
        let marker = SelfInputMarker()
        let sample = InputTrustSample(sourceProcessID: 999, sourceUserData: 0, secureInputEnabled: false)
        XCTAssertEqual(InputTrustClassifier.classify(sample: sample, engineProcessID: engine, marker: marker), .nonSelfInput)
    }

    func testOwnPidWithStrippedMarkerIsNonSelf() {
        // An agent payload must not be able to strip the marker and pass as human input.
        let marker = SelfInputMarker()
        let stripped = InputTrustSample(sourceProcessID: engine, sourceUserData: 0, secureInputEnabled: false)
        XCTAssertEqual(InputTrustClassifier.classify(sample: stripped, engineProcessID: engine, marker: marker), .nonSelfInput)
    }

    func testOwnPidWithForeignMarkerIsNonSelf() {
        let marker = SelfInputMarker()
        let foreign = InputTrustSample(sourceProcessID: engine, sourceUserData: marker.value &+ 1, secureInputEnabled: false)
        XCTAssertEqual(InputTrustClassifier.classify(sample: foreign, engineProcessID: engine, marker: marker), .nonSelfInput)
    }

    func testUnknownOriginNeverResolvesToSafe() {
        let marker = SelfInputMarker()
        let unknown = InputTrustSample(sourceProcessID: -1, sourceUserData: marker.value, secureInputEnabled: false)
        XCTAssertEqual(InputTrustClassifier.classify(sample: unknown, engineProcessID: engine, marker: marker), .nonSelfInput)
    }

    func testMarkerIsPerSessionAndNotModelSpecifiable() {
        let a = SelfInputMarker()
        let b = SelfInputMarker()
        // Fresh markers are random per session; collisions are not relied upon for safety
        // (a stale marker from a previous session is still classified non-self for a new one).
        let stale = InputTrustSample(sourceProcessID: engine, sourceUserData: a.value, secureInputEnabled: false)
        if a.value != b.value {
            XCTAssertEqual(InputTrustClassifier.classify(sample: stale, engineProcessID: engine, marker: b), .nonSelfInput)
        }
    }

    func testPhysicalPreemptionProofFailsClosed() {
        let model = ComputerSuspensionModel(arbiterInstance: "trust-test", maxFrameAge: 30)
        let proof = InputTrustGate.physicalPreemptionProof(model: model)
        XCTAssertTrue(proof.physicalEventObserved)
        XCTAssertEqual(proof.controllerAfterPreemption, .none)
        XCTAssertTrue(proof.epochInvalidated)
        XCTAssertEqual(proof.fixturesDiscarded, 2)
        XCTAssertTrue(proof.humanHoldSet)
        XCTAssertTrue(proof.modelResumeDenied)
        XCTAssertNotEqual(proof.humanResumeEpoch, proof.oldEpoch)
    }

    func testMarkerMatrixCoversAllFailClosedCases() {
        let marker = SelfInputMarker()
        let matrix = InputTrustGate.markerMatrix(engineProcessID: engine, marker: marker)
        XCTAssertEqual(matrix.count, 6)
        for (name, trust) in matrix {
            if name == "own_marked" {
                XCTAssertEqual(trust, .selfSynthetic, "own marked event must be trusted self")
            } else {
                XCTAssertEqual(trust, .nonSelfInput, "\(name) must fail closed to non-self")
            }
        }
    }
}

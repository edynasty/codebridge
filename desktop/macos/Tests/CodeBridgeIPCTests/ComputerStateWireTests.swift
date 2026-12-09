import XCTest

@testable import CodeBridgeIPC

/// Typed wire coverage for the `computer.state` App→daemon reporting method (protocol minor 1,
/// capability `computer_state`). These pin serialization (exact snake_case fields and enum wire
/// strings), required fields, bounds and ACK identity — the daemon owns the authoritative schema,
/// so a drift here is a compatibility break the app must fail closed on.
final class ComputerStateWireTests: XCTestCase {
    private func params(
        sequence: Int = 1,
        reason: ComputerStateReason = .reset,
        environment: ComputerStateEnvironment = .available,
        permissions: ComputerStatePermissions = .init(
            screenRecording: .granted,
            accessibility: .granted,
            inputMonitoring: .granted
        ),
        sessions: [ComputerStateSessionSnapshot] = []
    ) -> ComputerStateParams {
        ComputerStateParams(
            arbiterInstance: "11111111-2222-3333-4444-555555555555",
            sequence: sequence,
            reason: reason,
            environment: environment,
            permissions: permissions,
            sessions: sessions
        )
    }

    func testResetReportEncodesContractSnakeCaseFields() throws {
        let encoded = try JSONValue.from(params())
        XCTAssertEqual(encoded["arbiter_instance"]?.stringValue, "11111111-2222-3333-4444-555555555555")
        XCTAssertEqual(encoded["sequence"]?.intValue, 1)
        XCTAssertEqual(encoded["reason"]?.stringValue, "reset")
        XCTAssertEqual(encoded["environment"]?.stringValue, "available")
        XCTAssertEqual(encoded["sessions"]?.arrayValue?.count, 0)
        let permissions = try XCTUnwrap(encoded["permissions"]?.objectValue)
        XCTAssertEqual(Set(permissions.keys), ["screen_recording", "accessibility", "input_monitoring"])
        XCTAssertEqual(permissions["screen_recording"]?.stringValue, "granted")
        // No pixels, frame IDs, actor, grants or approval tokens ever ride on a state report.
        XCTAssertEqual(Set((encoded.objectValue ?? [:]).keys), [
            "arbiter_instance", "sequence", "reason", "environment", "permissions", "sessions",
        ])
    }

    func testNonDefaultEnumsSerializeToTheirContractWireStrings() throws {
        let encoded = try JSONValue.from(
            params(reason: .displayOffAwake, environment: .offConsole)
        )
        XCTAssertEqual(encoded["reason"]?.stringValue, "display_off_awake")
        XCTAssertEqual(encoded["environment"]?.stringValue, "off_console")

        let session = ComputerStateSessionSnapshot(
            computerSessionID: "cmp_7", state: .suspended, controller: .human,
            controllerEpoch: 4, geometryGeneration: 3, humanHold: true
        )
        let withSession = try JSONValue.from(
            params(reason: .localInputPreemption, environment: .screenLocked, sessions: [session])
        )
        XCTAssertEqual(withSession["reason"]?.stringValue, "local_input_preemption")
        XCTAssertEqual(withSession["environment"]?.stringValue, "screen_locked")
        let encodedSession = try XCTUnwrap(withSession["sessions"]?.arrayValue?.first)
        XCTAssertEqual(encodedSession["computer_session_id"]?.stringValue, "cmp_7")
        XCTAssertEqual(encodedSession["state"]?.stringValue, "suspended")
        XCTAssertEqual(encodedSession["controller"]?.stringValue, "human")
        XCTAssertEqual(encodedSession["controller_epoch"]?.intValue, 4)
        XCTAssertEqual(encodedSession["geometry_generation"]?.intValue, 3)
        XCTAssertEqual(encodedSession["human_hold"]?.boolValue, true)
    }

    func testUnknownFieldsAreIgnoredAndResultEchoesIdentity() throws {
        let arbiter = "9f1d4d5e-6a7b-4c8d-9e0f-1a2b3c4d5e6f"
        let payload = Data(#"""
        {
          "arbiter_instance": "\#(arbiter)",
          "sequence": 7,
          "reason": "system_sleep",
          "environment": "system_sleep",
          "permissions": {"screen_recording": "denied", "accessibility": "unknown", "input_monitoring": "denied"},
          "sessions": [],
          "future_field": {"nested": [1, 2, 3]}
        }
        """#.utf8)
        let decoded = try JSONValue.decode(from: payload).decoded(as: ComputerStateParams.self)
        XCTAssertEqual(decoded.arbiter_instance, arbiter)
        XCTAssertEqual(decoded.sequence, 7)
        XCTAssertEqual(decoded.reason, .systemSleep)
        XCTAssertEqual(decoded.environment, .systemSleep)
        XCTAssertEqual(decoded.permissions.accessibility, .unknown)
        XCTAssertEqual(decoded.validation(), .valid)

        let result = try JSONValue.decode(
            from: Data(#"{"arbiter_instance":"\#(arbiter)","sequence":7,"journal_pos":42,"extra":true}"#.utf8)
        ).decoded(as: ComputerStateResult.self)
        XCTAssertEqual(result.journal_pos, 42)
        XCTAssertTrue(result.acknowledges(decoded))
        // A mismatched echo must not be accepted as this report's ACK.
        XCTAssertFalse(result.acknowledges(params(sequence: 8)))
    }

    func testValidationRejectsOutOfBoundsReports() {
        if case .invalid = params(sequence: 0).validation() {} else {
            XCTFail("sequence 0 must be refused (the first report is 1)")
        }
        if case .invalid = params(sequence: ComputerStateBounds.maxSafeInteger + 1).validation() {} else {
            XCTFail("a sequence beyond 2^53-1 must be refused locally")
        }
        let emptyArbiter = ComputerStateParams(
            arbiterInstance: "",
            sequence: 1,
            reason: .reset,
            environment: .available,
            permissions: .unknown,
            sessions: []
        )
        if case .invalid = emptyArbiter.validation() {} else {
            XCTFail("an empty arbiter_instance must be refused")
        }
        let nonUUID = ComputerStateParams(
            arbiterInstance: "arb-1",
            sequence: 1,
            reason: .reset,
            environment: .available,
            permissions: .unknown,
            sessions: []
        )
        if case .invalid = nonUUID.validation() {} else {
            XCTFail("arbiter_instance must be a UUID on the wire")
        }
    }

    func testValidationRejectsFabricatedAndUnsafeSessions() {
        let fabricated = ComputerStateSessionSnapshot(
            computerSessionID: "session-1", state: .suspended, controller: .none,
            controllerEpoch: 0, geometryGeneration: 0, humanHold: true
        )
        if case .invalid = params(sessions: [fabricated]).validation() {} else {
            XCTFail("a session id the daemon did not create must be refused")
        }

        let active = ComputerStateSessionSnapshot(
            computerSessionID: "cmp_1", state: .active, controller: .agent,
            controllerEpoch: 3, geometryGeneration: 2, humanHold: false
        )
        if case .invalid = params(sequence: 2, reason: .controllerChanged, environment: .systemSleep, sessions: [active]).validation() {} else {
            XCTFail("an active/agent session outside an available environment must be refused")
        }
        let observeOnlyPermissions = ComputerStatePermissions(
            screenRecording: .granted, accessibility: .denied, inputMonitoring: .denied
        )
        let observeOnly = ComputerStateSessionSnapshot(
            computerSessionID: "cmp_observe", state: .active, controller: .none,
            controllerEpoch: 0, geometryGeneration: 2, humanHold: false
        )
        XCTAssertEqual(params(sequence: 2, reason: .controllerChanged,
            permissions: observeOnlyPermissions, sessions: [observeOnly]).validation(), .valid)
        if case .invalid = params(sequence: 2, reason: .controllerChanged,
            permissions: observeOnlyPermissions, sessions: [active]
        ).validation() {} else {
            XCTFail("agent control without input-only permissions must be refused")
        }
        XCTAssertEqual(params(sequence: 2, reason: .controllerChanged, sessions: [active]).validation(), .valid)
        XCTAssertEqual(params(
            sequence: 2,
            reason: .displayOffAwake,
            environment: .displayOffAwake,
            permissions: observeOnlyPermissions,
            sessions: [observeOnly]
        ).validation(), .valid, "display-off observation is valid only with no controller")
        if case .invalid = params(
            sequence: 2,
            reason: .displayOffAwake,
            environment: .displayOffAwake,
            sessions: [active]
        ).validation() {} else {
            XCTFail("display-off input control must remain refused")
        }

        let overflow = ComputerStateSessionSnapshot(
            computerSessionID: "cmp_2", state: .suspended, controller: .none,
            controllerEpoch: ComputerStateBounds.maxSafeInteger + 1, geometryGeneration: 0, humanHold: true
        )
        if case .invalid = params(sessions: [overflow]).validation() {} else {
            XCTFail("an out-of-range controller_epoch must be refused")
        }
    }

    func testValidationBoundsSessionCount() {
        let session = ComputerStateSessionSnapshot(
            computerSessionID: "cmp_1", state: .suspended, controller: .none,
            controllerEpoch: 1, geometryGeneration: 1, humanHold: true
        )
        let withinBounds = (0..<ComputerStateBounds.maxSessions).map { index in
            ComputerStateSessionSnapshot(
                computerSessionID: "cmp_\(index)", state: session.state, controller: session.controller,
                controllerEpoch: session.controller_epoch, geometryGeneration: session.geometry_generation,
                humanHold: session.human_hold
            )
        }
        XCTAssertEqual(params(sessions: withinBounds).validation(), .valid)
        let overBounds = withinBounds + [ComputerStateSessionSnapshot(
            computerSessionID: "cmp_extra", state: .suspended, controller: .none,
            controllerEpoch: 1, geometryGeneration: 1, humanHold: true
        )]
        if case .invalid = params(sessions: overBounds).validation() {} else {
            XCTFail("more than \(ComputerStateBounds.maxSessions) sessions must be refused")
        }
    }

    func testAckRejectsWrongSequenceInstanceAndUncommittedPosition() {
        let request = params()
        XCTAssertFalse(ComputerStateResult(arbiterInstance: request.arbiter_instance, sequence: 2, journalPos: 42).acknowledges(request))
        XCTAssertFalse(ComputerStateResult(arbiterInstance: "22222222-2222-4222-8222-222222222222", sequence: 1, journalPos: 42).acknowledges(request))
        XCTAssertFalse(ComputerStateResult(arbiterInstance: request.arbiter_instance, sequence: 1, journalPos: 0).acknowledges(request))
        XCTAssertTrue(ComputerStateResult(arbiterInstance: request.arbiter_instance, sequence: 1, journalPos: 42).acknowledges(request))
    }

}

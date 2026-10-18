import XCTest
@testable import CodeBridgeIPC

final class ApprovalManagementTests: XCTestCase {
    private let instant = Date(timeIntervalSince1970: 1_791_072_000)
    private func status() throws -> ApprovalManagementStatus {
        try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"approval_api_version":1,"server_time":"2026-10-15T00:00:00Z","once_ttl_seconds":300,"pending":[{"approval_id":"approval-full-id","verb":"browser.start","selector":"profile:full-selector","session_id":"session-full-id","summary":"untrusted\ntext","expires_at":"2026-10-15T00:10:00.123Z","request_channel":"local_ui","session_caller_class":"remote_ai","allowed_scopes":["once"]}],"grants":[{"grant_id":"grant-full-id","approval_id":"approval-full-id","verb":"browser.start","selector":"profile:full-selector","session_id":"session-full-id","scope":"once","request_channel":"local_ui","decision_channel":"local_ui","session_caller_class":"remote_ai","expires_at":"2026-10-15T00:05:00Z","state":"live"}]}"#.utf8))
    }

    func testModeRejectsEveryConflictingManagementOrProbeFlag() throws {
        XCTAssertEqual(try AppLaunchMode.parse(["app"]), .normal)
        XCTAssertEqual(try AppLaunchMode.parse(["app", "--approvals-only", "-psn_0_123"]), .approvalsOnly)
        for flag in ["--runtime-health", "--runtime-command", "--phase0-probe", "--phase0b-probe", "--phase0b-request-permission", "--phase0b-self-synthetic", "--output", "--unknown"] {
            XCTAssertThrowsError(try AppLaunchMode.parse(["app", "--approvals-only", flag]))
        }
        XCTAssertEqual(try AppLaunchMode.parse(["app", "--runtime-health"]), .normal)
    }

    func testRuntimeOnlyIsExplicitAndRejectsAllOtherModesAndOperations() throws {
        XCTAssertEqual(try AppLaunchMode.parse(["app", "--runtime-only"]), .runtimeOnly)
        XCTAssertEqual(try AppLaunchMode.parse(["app", "-psn_0_123", "--runtime-only"]), .runtimeOnly)
        for flag in ["--approvals-only", "--runtime-health", "--runtime-command", "--phase0-probe", "--phase0b-probe", "--phase0b-request-permission", "--phase0b-self-synthetic", "--output", "--unknown", "permissions"] {
            XCTAssertThrowsError(try AppLaunchMode.parse(["app", "--runtime-only", flag]))
            XCTAssertThrowsError(try AppLaunchMode.parse(["app", flag, "--runtime-only"]))
        }
        XCTAssertThrowsError(try AppLaunchMode.parse(["app", "--approvals-only", "--runtime-only"]))
        XCTAssertTrue(AppLaunchMode.normal.hasComputerHost)
        XCTAssertTrue(AppLaunchMode.normal.hasRuntimeViews)
        XCTAssertFalse(AppLaunchMode.approvalsOnly.hasComputerHost)
        XCTAssertFalse(AppLaunchMode.approvalsOnly.hasRuntimeViews)
        XCTAssertFalse(AppLaunchMode.runtimeOnly.hasComputerHost)
        XCTAssertTrue(AppLaunchMode.runtimeOnly.hasRuntimeViews)
        XCTAssertEqual(try AppLaunchMode.parse(["app", "--desktop-host"]), .desktopHost)
        XCTAssertTrue(AppLaunchMode.desktopHost.hasComputerHost)
        XCTAssertTrue(AppLaunchMode.desktopHost.hasRuntimeViews)
        for flag in ["--runtime-only", "--approvals-only", "--runtime-command", "--phase0b-request-permission", "--unknown"] {
            XCTAssertThrowsError(try AppLaunchMode.parse(["app", "--desktop-host", flag]))
        }
    }

    func testRejectsIncompatibleAndMalformedStatus() throws {
        var value = try status()
        try value.validate()
        value.approval_api_version = 2
        XCTAssertThrowsError(try value.validate())
        value.approval_api_version = 1
        value.once_ttl_seconds = 0
        XCTAssertThrowsError(try value.validate())
        XCTAssertThrowsError(try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"pending":[],"grants":[]}"#.utf8)))
        value.once_ttl_seconds = 300
        value.grants[0].state = "unknown"
        XCTAssertThrowsError(try value.validate())
    }

    func testDecisionBoundaryAndLocalOnlyRemoteSessionContext() throws {
        var approval = try status().pending[0]
        let deadline = try XCTUnwrap(ApprovalDisplay.date(approval.expires_at))
        XCTAssertTrue(approval.canDecide(at: deadline.addingTimeInterval(-0.001), allow: true))
        XCTAssertFalse(approval.canDecide(at: deadline, allow: true))
        XCTAssertFalse(approval.canDecide(at: deadline, allow: false))
        let text = approval.context(now: deadline)
        for field in [approval.approval_id, approval.session_id, approval.selector, approval.verb, "local_ui", "remote_ai"] { XCTAssertTrue(text.contains(field), field) }
        XCTAssertTrue(text.contains("untrusted\\u{000A}text"))
        approval.request_channel = "unknown"
        XCTAssertFalse(approval.canDecide(at: deadline.addingTimeInterval(-1), allow: true))
        approval.request_channel = "remote_human"
        approval.allowed_scopes = ["session"]
        XCTAssertFalse(approval.canDecide(at: deadline.addingTimeInterval(-1), allow: true))
        XCTAssertTrue(approval.canDecide(at: deadline.addingTimeInterval(-1), allow: false))
    }

    func testGrantRevocationBoundaryAndEndedStates() throws {
        var grant = try status().grants[0]
        let deadline = try XCTUnwrap(ApprovalDisplay.date(grant.expires_at))
        XCTAssertTrue(grant.canRevoke(at: deadline.addingTimeInterval(-1)))
        XCTAssertFalse(grant.canRevoke(at: deadline))
        for state in ["consumed", "revoked", "expired", "invalidated"] {
            grant.state = state
            XCTAssertFalse(grant.canRevoke(at: deadline.addingTimeInterval(-1)))
        }
    }

    func testReusableGrantRevocationAndUnboundedDurableDeadline() throws {
        var grant = try status().grants[0]
        let beforeDeadline = try XCTUnwrap(ApprovalDisplay.date(grant.expires_at)).addingTimeInterval(-1)
        grant.scope = "session"
        XCTAssertTrue(grant.canRevoke(at: beforeDeadline))
        grant.scope = "project"
        grant.expires_at = ""
        XCTAssertTrue(grant.canRevoke(at: instant))
        grant.scope = "always"
        XCTAssertTrue(grant.canRevoke(at: instant))

        var value = try status()
        value.grants[0] = grant
        try value.validate()
    }

    func testTerminalLegacyGrantWithoutDeadlineDoesNotBlockStatus() throws {
        var value = try status()
        value.grants[0].expires_at = ""
        value.grants[0].state = "invalidated"
        value.grants[0].end_reason = "legacy_unbounded"
        try value.validate()
        XCTAssertFalse(value.grants[0].canRevoke(at: instant))
        value.grants[0].state = "live"
        XCTAssertThrowsError(try value.validate())
        value.grants[0].state = "invalidated"
        value.grants[0].expires_at = "not-a-date"
        XCTAssertThrowsError(try value.validate())
    }

    func testLoadingFailureAndStaleNeverBecomeEmptySuccess() throws {
        var view = ApprovalViewState()
        let value = try status()
        XCTAssertFalse(view.isFresh(at: instant))
        view.beginRefresh()
        XCTAssertTrue(view.loading)
        view.receive(.success(value), at: instant)
        XCTAssertTrue(view.isFresh(at: instant))
        XCTAssertFalse(view.isFresh(at: instant.addingTimeInterval(30)))
        view.beginRefresh()
        XCTAssertFalse(view.isFresh(at: instant))
        view.receive(.failure(ApprovalManagementError.invalid("offline")), at: instant)
        XCTAssertEqual(view.status, value)
        XCTAssertEqual(view.error, "offline")
        XCTAssertTrue(view.stale)
        XCTAssertFalse(view.isFresh(at: instant))
    }

    func testPerIDGuardAndTimeoutRequeryKeepIndependentActions() throws {
        var view = ApprovalViewState()
        view.receive(.success(try status()), at: instant)
        XCTAssertTrue(view.beginAction("a"))
        XCTAssertFalse(view.beginAction("a"))
        XCTAssertTrue(view.beginAction("b"))
        view.endAction("a")
        XCTAssertFalse(view.isFresh(at: instant))
        XCTAssertTrue(view.inFlight.contains("b"))
        view.beginRefresh()
        view.receive(.success(try status()), at: instant)
        XCTAssertTrue(view.isFresh(at: instant))
        XCTAssertTrue(view.inFlight.contains("b"))
    }

    func testServerClockAndInvisibleText() throws {
        let value = try status()
        let base = try XCTUnwrap(ApprovalDisplay.date(value.server_time))
        XCTAssertEqual(value.serverNow(observedAt: instant, now: instant.addingTimeInterval(12)), base.addingTimeInterval(12))
        XCTAssertEqual(ApprovalDisplay.literal("a\u{202E}b\t"), "a\\u{202E}b\\u{0009}")
        for separator in ["\u{2028}", "\u{2029}", "\n", "\r"] {
            let rendered = ApprovalDisplay.literal("ses_remote" + separator + "Request route: local_ui")
            XCTAssertFalse(rendered.unicodeScalars.contains(where: { CharacterSet.newlines.contains($0) }))
        }
    }
}

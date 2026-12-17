import XCTest
@testable import CodeBridgeIPC

final class NativeComputerTrustTests: XCTestCase {
    private func grantObject(_ overrides: [String: Any] = [:]) -> [String: Any] {
        var object: [String: Any] = [
            "grant_id": "ncg_0123456789abcdef",
            "caller_class": "local_mcp",
            "principal_id": "uid:501:local_mcp",
            "principal_label": "Local MCP clients for macOS user 501",
            "can_observe": true,
            "can_input": true,
            "displays": ["*"],
            "app_selectors": ["*"],
            "created_at": "2026-10-19T11:53:19Z",
            "revoked_at": "0001-01-01T00:00:00Z",
        ]
        overrides.forEach { object[$0.key] = $0.value }
        return object
    }

    private func decodeStatus(grants: [[String: Any]]) throws -> NativeComputerTrustStatus {
        let payload: [String: Any] = [
            "principal_id": "uid:501:local_mcp",
            "principal_label": "Local MCP clients for macOS user 501",
            "generation": 1,
            "grants": grants,
        ]
        let data = try JSONSerialization.data(withJSONObject: payload)
        return try JSONDecoder().decode(NativeComputerTrustStatus.self, from: data)
    }

    func testGoZeroTimeRevokedAtIsTreatedAsLiveGrant() throws {
        // Older daemons serialized zero Go time.Time as "0001-01-01T00:00:00Z".
        let status = try decodeStatus(grants: [grantObject()])
        try status.validate()
        let live = try XCTUnwrap(status.liveGrant, "Grant with Go zero-time revoked_at must be recognized as live")
        XCTAssertEqual(live.grant_id, "ncg_0123456789abcdef")
        XCTAssertTrue(live.can_input)
    }

    func testOmittedRevokedAtIsTreatedAsLiveGrant() throws {
        var obj = grantObject()
        obj.removeValue(forKey: "revoked_at")
        let status = try decodeStatus(grants: [obj])
        try status.validate()
        XCTAssertEqual(status.liveGrant?.grant_id, "ncg_0123456789abcdef")
    }

    func testRevokedGrantIsNotLiveWhileNewerLiveGrantWins() throws {
        let revoked = grantObject([
            "grant_id": "ncg_oldrevoked000001",
            "revoked_at": "2026-10-19T12:00:00Z",
            "revoke_reason": "signed_owner_app",
        ])
        let active = grantObject([
            "grant_id": "ncg_newlive000000002",
            "revoked_at": "0001-01-01T00:00:00Z",
        ])

        let revokedOnly = try decodeStatus(grants: [revoked])
        try revokedOnly.validate()
        XCTAssertNil(revokedOnly.liveGrant)

        let mixed = try decodeStatus(grants: [revoked, active])
        try mixed.validate()
        XCTAssertEqual(mixed.liveGrant?.grant_id, "ncg_newlive000000002")
    }

    func testMalformedRevokedAtFailsValidation() throws {
        let bad = grantObject(["revoked_at": "not-a-date"])
        let status = try decodeStatus(grants: [bad])
        XCTAssertThrowsError(try status.validate())
    }

    func testJSONRPCErrorSurfacesDaemonReasonOverGenericCodeName() {
        let withReason = JSONRPCError(
            code: HostIPCErrorCode.invalidParams,
            message: "native Computer owner trust request was refused",
            data: .object(["reason": .string("native_computer_live_grant_exists")])
        )
        XCTAssertEqual(withReason.reason, "native_computer_live_grant_exists")
        XCTAssertEqual(withReason.effectiveErrorName, "native_computer_live_grant_exists")

        let withoutReason = JSONRPCError(
            code: HostIPCErrorCode.invalidParams,
            message: "bad params"
        )
        XCTAssertNil(withoutReason.reason)
        XCTAssertEqual(withoutReason.effectiveErrorName, "invalid_params")
    }
}

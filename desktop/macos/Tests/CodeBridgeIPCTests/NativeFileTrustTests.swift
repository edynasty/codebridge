import XCTest
@testable import CodeBridgeIPC

final class NativeFileTrustTests: XCTestCase {
    private func grant(_ overrides: [String: Any] = [:]) throws -> NativeFileTrustGrant {
        var object: [String: Any] = [
            "grant_id": "nfg_0123456789abcdef",
            "caller_class": "remote_ai",
            "principal_id": "tunnel:owner-endpoint",
            "principal_label": "Authenticated CodeBridge tunnel owner-endpoint",
            "roots": ["/Users/owner/Project"],
            "actions": ["list", "read"],
            "broad": false,
            "created_at": "2026-10-18T00:00:00Z",
            "revoked_at": "0001-01-01T00:00:00Z",
        ]
        overrides.forEach { object[$0.key] = $0.value }
        return try JSONDecoder().decode(NativeFileTrustGrant.self, from: JSONSerialization.data(withJSONObject: object))
    }

    func testLiveAndRevokedWireRecordsValidate() throws {
        let live = try grant()
        try live.validate()
        XCTAssertTrue(live.live)

        let revoked = try grant([
            "revoked_at": "2026-10-18T01:00:00Z",
            "revoke_reason": "signed_owner_app",
        ])
        try revoked.validate()
        XCTAssertFalse(revoked.live)

        let status = NativeFileTrustStatus(
            principal_id: live.principal_id,
            principal_label: live.principal_label,
            grants: [live, revoked]
        )
        try status.validate()
    }

    func testMalformedTrustRecordsFailClosed() throws {
        var invalidAction = try grant()
        invalidAction.actions = ["shell"]
        XCTAssertThrowsError(try invalidAction.validate())

        var relativeRoot = try grant()
        relativeRoot.roots = ["relative/path"]
        XCTAssertThrowsError(try relativeRoot.validate())

        var malformedRevocation = try grant()
        malformedRevocation.revoked_at = "not-a-date"
        XCTAssertThrowsError(try malformedRevocation.validate())

        var anonymous = try grant()
        anonymous.principal_id = ""
        XCTAssertThrowsError(try anonymous.validate())
    }
}

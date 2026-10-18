import XCTest
@testable import CodeBridgeIPC

final class NativeShellTrustTests: XCTestCase {
    private func grant(_ overrides: [String: Any] = [:]) throws -> NativeShellTrustGrant {
        var object: [String: Any] = [
            "grant_id": "nsg_0123456789abcdef",
            "caller_class": "remote_ai",
            "principal_id": "tunnel:owner-endpoint",
            "principal_label": "Authenticated CodeBridge tunnel owner-endpoint",
            "scope": "macos_user_identity",
            "created_at": "2026-10-19T00:00:00Z",
            "revoked_at": "0001-01-01T00:00:00Z",
        ]
        overrides.forEach { object[$0.key] = $0.value }
        return try JSONDecoder().decode(NativeShellTrustGrant.self, from: JSONSerialization.data(withJSONObject: object))
    }

    func testLiveAndRevokedShellRecordsValidate() throws {
        let live = try grant()
        try live.validate()
        XCTAssertTrue(live.live)
        let revoked = try grant([
            "revoked_at": "2026-10-19T01:00:00Z",
            "revoke_reason": "signed_owner_app",
        ])
        try revoked.validate()
        XCTAssertFalse(revoked.live)
        let status = NativeShellTrustStatus(principal_id: live.principal_id,
                                            principal_label: live.principal_label,
                                            scope: "macos_user_identity", grants: [live, revoked])
        try status.validate()
    }

    func testMalformedShellTrustFailsClosed() throws {
        var wrongScope = try grant()
        wrongScope.scope = "cwd_only"
        XCTAssertThrowsError(try wrongScope.validate())
        var anonymous = try grant()
        anonymous.principal_id = ""
        XCTAssertThrowsError(try anonymous.validate())
        var malformedRevocation = try grant()
        malformedRevocation.revoked_at = "not-a-date"
        XCTAssertThrowsError(try malformedRevocation.validate())
    }
}

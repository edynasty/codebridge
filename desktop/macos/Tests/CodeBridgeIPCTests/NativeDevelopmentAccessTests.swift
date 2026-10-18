import XCTest
@testable import CodeBridgeIPC

final class NativeDevelopmentAccessTests: XCTestCase {
    func testEnabledStatusRequiresCompleteMatchingPair() throws {
        let files = NativeFileTrustGrant(grant_id: "nfg_1", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", roots: ["/"], actions: ["read", "list", "write", "edit"], broad: true, created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        let shell = NativeShellTrustGrant(grant_id: "nsg_1", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", scope: "macos_user_identity", created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        try NativeDevelopmentAccessStatus(state: .enabled, principal_id: "tunnel:owner", principal_label: "Owner", files: files, shell: shell).validate()
    }

    func testEnabledStatusRejectsPartialAuthority() {
        let files = NativeFileTrustGrant(grant_id: "nfg_1", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", roots: ["/"], actions: ["read", "list", "write", "edit"], broad: true, created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        XCTAssertThrowsError(try NativeDevelopmentAccessStatus(state: .enabled, principal_id: "tunnel:owner", principal_label: "Owner", files: files, shell: nil).validate())
    }

    func testDisabledStatusRejectsRetainedGrant() {
        let shell = NativeShellTrustGrant(grant_id: "nsg_1", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", scope: "macos_user_identity", created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        XCTAssertThrowsError(try NativeDevelopmentAccessStatus(state: .disabled, principal_id: "tunnel:owner", principal_label: "Owner", files: nil, shell: shell).validate())
    }
}

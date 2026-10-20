import XCTest
@testable import CodeBridgeIPC

final class TrustedExecutionTests: XCTestCase {
    private func policy(mode: TrustedExecutionMode, principal: String = "tunnel:owner") -> TrustedExecutionPolicy {
        TrustedExecutionPolicy(
            policy_id: "tep_test", caller_class: "remote_ai", principal_id: principal, principal_label: "Owner endpoint",
            mode: mode, project_ids: ["prj_one"], file_access: "workspace_write",
            shell_enabled: true, shell_network: false,
            agent_enabled: true, agent_providers: ["codex"], agent_models: [], agent_autonomy: "workspace-write",
            agent_max_timeout_seconds: 3600, agent_max_concurrent: 1,
            browser_enabled: true, browser_ephemeral: true, browser_sites: ["https://example.com:443"], browser_profile_ids: [],
            computer_observe: false, computer_input: false,
            expires_at: nil, revision: 1, created_at: "2026-10-20T00:00:00Z", updated_at: "2026-10-20T00:00:00Z",
            revoked_at: nil, revoke_reason: nil)
    }

    private func files(principal: String = "tunnel:owner") -> NativeFileTrustGrant {
        NativeFileTrustGrant(grant_id: "nfg_test", caller_class: "remote_ai", principal_id: principal,
                             principal_label: "Owner endpoint", roots: ["/Users/example/project"],
                             actions: ["edit", "list", "read", "write"], broad: false,
                             created_at: "2026-10-20T00:00:00Z", revoked_at: nil, revoke_reason: nil)
    }

    func testDisabledStatusCannotCarryAPolicy() {
        let disabled = TrustedExecutionStatus(state: "disabled", principal_id: "tunnel:owner", principal_label: "Owner",
                                              policy: nil, files: nil, shell: nil, computer: nil)
        XCTAssertNoThrow(try disabled.validate())
        let contradictory = TrustedExecutionStatus(state: "disabled", principal_id: "tunnel:owner", principal_label: "Owner",
                                                   policy: policy(mode: .trustedUnattended), files: nil, shell: nil, computer: nil)
        XCTAssertThrowsError(try contradictory.validate())
    }

    func testPolicyIdentityAndModeMustMatchReportedState() {
        let matching = TrustedExecutionStatus(state: "trusted_unattended", principal_id: "tunnel:owner", principal_label: "Owner",
                                              policy: policy(mode: .trustedUnattended), files: files(), shell: nil, computer: nil)
        XCTAssertNoThrow(try matching.validate())
        let crossPrincipal = TrustedExecutionStatus(state: "trusted_unattended", principal_id: "tunnel:other", principal_label: "Other",
                                                    policy: policy(mode: .trustedUnattended), files: nil, shell: nil, computer: nil)
        XCTAssertThrowsError(try crossPrincipal.validate())
        let modeMismatch = TrustedExecutionStatus(state: "restricted_unattended", principal_id: "tunnel:owner", principal_label: "Owner",
                                                  policy: policy(mode: .trustedUnattended), files: nil, shell: nil, computer: nil)
        XCTAssertThrowsError(try modeMismatch.validate())
    }

    func testFileGrantMustStayWithinReportedPrincipal() {
        let widened = TrustedExecutionStatus(state: "trusted_unattended", principal_id: "tunnel:owner", principal_label: "Owner",
                                             policy: policy(mode: .trustedUnattended), files: files(principal: "tunnel:other"),
                                             shell: nil, computer: nil)
        XCTAssertThrowsError(try widened.validate())
    }
}

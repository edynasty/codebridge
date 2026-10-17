import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

final class RuntimeBrowseGrantNativeTests: XCTestCase {
    private func page(state: String = "expired", session: String = "archived", runs: [String] = [], truncated: Bool = false,
                      unsupported: Int = 0, next: String = "") throws -> RuntimeBrowseGrantsPage {
        let object: [String: Any] = ["grants": [["target": ["grant_id": "grant_exact", "session_id": "ses_original",
            "project_id": "prj_original", "profile_id": "bpr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "site": "https://example.test:443",
            "scope": "session", "channel": "local_ui", "created_at": "2026-10-17T00:00:00Z", "expires_at": "2026-10-17T01:00:00Z"],
            "session_status": session, "state": state, "revoked_at": "0001-01-01T00:00:00Z",
            "affected_run_ids": runs, "affected_run_count": runs.count + (truncated ? 1 : 0), "affected_runs_truncated": truncated]],
            "next_after": next, "has_more": !next.isEmpty, "unsupported_count": unsupported]
        return try JSONDecoder().decode(RuntimeBrowseGrantsPage.self, from: JSONSerialization.data(withJSONObject: object))
    }
    private func response(cleanup: Bool) throws -> RuntimeDelegateRevokeResult {
        try JSONDecoder().decode(RuntimeDelegateRevokeResult.self, from: JSONSerialization.data(withJSONObject:
            ["grant_id": "grant_exact", "revoked": true, "affected_run_ids": [], "cleanup_complete": cleanup]))
    }
    @MainActor private func eventually(_ predicate: () -> Bool) async throws {
        for _ in 0..<300 { if predicate() { return }; try await Task.sleep(nanoseconds: 10_000_000) }
        XCTFail("Exact browse manager did not settle")
    }
    @MainActor func testUnpinnedExpiredArchivedGrantHasRealExplicitRetirementButton() async throws {
        _ = NSApplication.shared
        let snapshot = try page(), result = try response(cleanup: true), calls = BrowseNativeCalls()
        let controller = RuntimeBrowseGrantsController(fetch: { _ in calls.add("read"); return snapshot },
            revoke: { value in calls.add("revoke:" + value.target.grant_id); return result }, confirm: { value in
                XCTAssertTrue(value.confirmation.contains("No Run pin is required"))
                XCTAssertTrue(value.confirmation.contains("Authority lifecycle: expired"))
                XCTAssertTrue(value.confirmation.contains("Session lifecycle: archived"))
                XCTAssertTrue(value.confirmation.contains("Original Project: prj_original"))
                return true
            })
        defer { controller.close() }
        controller.present(); try await eventually { !controller.busy }
        XCTAssertTrue(controller.revokeButton.isEnabled)
        XCTAssertEqual(calls.values, ["read"])
        controller.revokeButton.performClick(nil); try await eventually { !controller.busy }
        XCTAssertEqual(calls.values, ["read", "read", "revoke:grant_exact"])
        XCTAssertTrue(controller.stale)
        XCTAssertFalse(controller.revokeButton.isEnabled)
        XCTAssertTrue(controller.status.stringValue.contains("durably revoked"))
    }
    @MainActor func testFreshFanoutExpansionNeverSubmitsAndUnknownCleanupNeverClaimsSuccess() async throws {
        _ = NSApplication.shared
        let original = try page(), changed = try page(runs: ["run_new"]), calls = BrowseNativeCalls()
        let controller = RuntimeBrowseGrantsController(fetch: { _ in calls.add("read"); return calls.values.count == 1 ? original : changed },
            revoke: { _ in calls.add("UNEXPECTED"); return try self.response(cleanup: true) }, confirm: { _ in true })
        defer { controller.close() }
        controller.present(); try await eventually { !controller.busy }
        controller.revokeButton.performClick(nil); try await eventually { !controller.busy }
        XCTAssertEqual(calls.values, ["read", "read"])
        XCTAssertTrue(controller.status.stringValue.contains("UNKNOWN"))
        let uncertain = RuntimeBrowseGrantsController(fetch: { _ in original }, revoke: { _ in try self.response(cleanup: false) }, confirm: { _ in true })
        defer { uncertain.close() }
        uncertain.present(); try await eventually { !uncertain.busy }
        uncertain.revokeButton.performClick(nil); try await eventually { !uncertain.busy }
        XCTAssertTrue(uncertain.status.stringValue.contains("cleanup UNKNOWN"))
        XCTAssertFalse(uncertain.revokeButton.isEnabled)
    }
    @MainActor func testTruncatedFanoutDisablesControlAndUnsupportedInventoryIsNotEmptyReady() async throws {
        _ = NSApplication.shared
        let snapshot = try page(truncated: true, unsupported: 1)
        let controller = RuntimeBrowseGrantsController(fetch: { _ in snapshot })
        defer { controller.close() }
        controller.present(); try await eventually { !controller.busy }
        XCTAssertFalse(controller.revokeButton.isEnabled)
        XCTAssertTrue(controller.status.stringValue.contains("1 unsupported"))
        XCTAssertTrue(controller.status.stringValue.contains("STOP activation"))
        XCTAssertTrue(controller.details.string.contains("TRUNCATED"))
    }
    @MainActor func testDeclineAndDisconnectionNeverDispatchRetirement() async throws {
        _ = NSApplication.shared
        let snapshot = try page(), calls = BrowseNativeCalls()
        let controller = RuntimeBrowseGrantsController(fetch: { _ in snapshot }, revoke: { _ in calls.add("UNEXPECTED"); return try self.response(cleanup: true) }, confirm: { _ in false })
        defer { controller.close() }
        controller.present(); try await eventually { !controller.busy }
        controller.revokeButton.performClick(nil)
        XCTAssertTrue(calls.values.isEmpty)
        let disconnected = RuntimeBrowseGrantsController(fetch: { _ in throw RuntimeReadError.failed("isolated disconnect") })
        defer { disconnected.close() }
        disconnected.present(); try await eventually { !disconnected.busy }
        XCTAssertTrue(disconnected.stale)
        XCTAssertFalse(disconnected.revokeButton.isEnabled)
        XCTAssertTrue(disconnected.status.stringValue.contains("Unknown"))
    }
}

private final class BrowseNativeCalls: @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String] = []
    var values: [String] { lock.lock(); defer { lock.unlock() }; return storage }
    func add(_ value: String) { lock.lock(); defer { lock.unlock() }; storage.append(value) }
}

import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

final class RuntimeDelegateNativeTests: XCTestCase {
    private func page(runID: String = "run-original", change: (inout [String: Any]) -> Void = { _ in }) throws -> RuntimeInspectPage {
        var authority: [String: Any] = ["version": 2, "state": "live", "reason": "",
            "binding_revision": "binding-original", "browser_session_id": "browser-original", "profile_id": "profile-original",
            "site": "https://example.com:443", "deadline": "2026-10-16T00:02:00Z", "remaining_seconds": 120,
            "grant": ["id": "grant-original", "verb": "browser.browse", "selector": "browser:v2:site\nUNTRUSTED",
                "scope": "project", "session_id": "provenance-session", "project_id": "project-original", "expires_at": "2026-10-16T01:00:00Z"],
            "affected_run_ids": ["run-original", "queued-other-session"], "affected_run_count": 2,
            "affected_runs_truncated": false, "can_revoke": true]
        change(&authority)
        return try decode(["runtime_view_version": 1, "server_time": "2026-10-16T00:00:00Z",
            "run": ["run_id": runID, "session_id": "session-original", "project_id": "project-original", "role": "browser_executor",
                "provider": "omp", "model": "fixture/exact", "thinking": "low", "autonomy": "browser-only", "status": "running",
                "created_at": "2026-10-16T00:00:00Z", "deadline": "2026-10-16T00:02:00Z", "last_seq": 0,
                "task": "bounded", "output": "", "output_bytes": 0, "output_truncated": false],
            "delegated_authority": authority, "events": [], "raw": [], "artifacts": [], "computer_sessions": [],
            "artifacts_truncated": false, "computer_sessions_truncated": false, "next_seq": 0, "has_more": false])
    }
    private func decode<T: Decodable>(_ object: [String: Any]) throws -> T {
        try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
    }
    private func cancelResult(runID: String = "run-original") throws -> RuntimeCancelResult {
        try decode(["run_id": runID, "status": "running", "cancel_requested": true, "cleanup_complete": false])
    }
    private func revokeResult() throws -> RuntimeDelegateRevokeResult {
        try decode(["grant_id": "grant-original", "revoked": true, "affected_run_ids": ["run-original", "queued-other-session"], "cleanup_complete": false])
    }
    @MainActor
    private func eventually(_ predicate: () -> Bool, file: StaticString = #filePath, line: UInt = #line) async throws {
        for _ in 0..<300 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("Delegated Inspector did not reach expected state", file: file, line: line)
    }

    @MainActor
    func testCancelButtonUsesOriginalRunSerializesControlsAndNeverClaimsCleanup() async throws {
        _ = NSApplication.shared
        let original = try page(), other = try page(runID: "run-other"), response = try cancelResult()
        let calls = DelegateNativeCalls(), release = DispatchSemaphore(value: 0)
        let controller = RuntimeInspectorController(fetchInspect: { run, _ in run == "run-original" ? original : other },
            cancelRun: { run in calls.add("cancel:" + run); release.wait(); return response },
            revokeGrant: { _, _ in calls.add("unexpected-revoke"); return try self.revokeResult() }, confirmRevoke: { _ in true })
        defer { release.signal(); controller.close() }
        controller.selectRun("run-original")
        try await eventually { controller.state.detail != nil }
        XCTAssertTrue(calls.values.isEmpty)
        controller.cancelButton.performClick(nil)
        try await eventually { calls.values == ["cancel:run-original"] }
        XCTAssertFalse(controller.cancelButton.isEnabled)
        XCTAssertFalse(controller.revokeButton.isEnabled)
        controller.revokeButton.performClick(nil)
        controller.selectRun("run-other")
        try await eventually { controller.state.detail?.run.run_id == "run-other" }
        release.signal()
        try await eventually { controller.state.controlInFlight == nil }
        XCTAssertEqual(calls.values, ["cancel:run-original"])
        XCTAssertEqual(controller.state.selectedRunID, "run-other")
        XCTAssertFalse(controller.state.detailStale)
        XCTAssertTrue(controller.controlStatus.stringValue.contains("Run run-original"))
        XCTAssertTrue(controller.controlStatus.stringValue.contains("NOT confirmed complete"))
    }

    @MainActor
    func testRevokeButtonConfirmsFullOriginalScopeAndRereadsWithoutArbitraryTTL() async throws {
        _ = NSApplication.shared
        let initial = try page(), response = try revokeResult(), calls = DelegateNativeCalls(), reads = DelegateNativeCalls()
        var later = initial; later.server_time = "2026-10-16T00:01:01Z"; later.delegated_authority?.remaining_seconds = 59
        let afterReview = later
        let controller = RuntimeInspectorController(fetchInspect: { run, _ in
            reads.add(run); return reads.values.count >= 3 ? afterReview : initial
        }, revokeGrant: { run, grant in calls.add(run + ":" + grant); return response }, confirmRevoke: { ticket in
            let text = ticket.authority.confirmation(run: ticket.run)
            for expected in ["grant-original", "browser.browse", "Original scope: project", "project-original",
                             "provenance-session", "queued-other-session", "browser-original", "profile-original", "No approval",
                             "site\\u{000A}UNTRUSTED", "subdomains", "cannot be undone"] {
                XCTAssertTrue(text.contains(expected), expected)
            }
            XCTAssertEqual(ticket.run.run_id, "run-original")
            return true
        })
        defer { controller.close() }
        controller.selectRun("run-original")
        try await eventually { controller.state.detail != nil }
        XCTAssertTrue(calls.values.isEmpty)
        controller.revokeButton.performClick(nil)
        try await eventually { controller.state.controlInFlight == nil && !calls.values.isEmpty }
        XCTAssertEqual(calls.values, ["run-original:grant-original"])
        XCTAssertEqual(reads.values, ["run-original", "run-original", "run-original"])
        XCTAssertTrue(controller.state.detailStale)
        XCTAssertFalse(controller.cancelButton.isEnabled)
        XCTAssertFalse(controller.revokeButton.isEnabled)
        XCTAssertTrue(controller.controlStatus.stringValue.contains("NOT confirmed complete"))
    }

    @MainActor
    func testDecliningRevokeAndChangedConfirmedFanoutNeverSubmit() async throws {
        _ = NSApplication.shared
        let initial = try page(), calls = DelegateNativeCalls(), reads = DelegateNativeCalls()
        let declined = RuntimeInspectorController(fetchInspect: { _, _ in initial }, revokeGrant: { _, _ in
            calls.add("unexpected-declined"); return try self.revokeResult()
        }, confirmRevoke: { _ in false })
        defer { declined.close() }
        declined.selectRun("run-original")
        try await eventually { declined.state.detail != nil }
        declined.revokeButton.performClick(nil)
        try await eventually { declined.state.controlInFlight == nil && declined.state.controlMessage != nil }
        XCTAssertTrue(calls.values.isEmpty)
        XCTAssertTrue(declined.controlStatus.stringValue.contains("not submitted"))
        let expanded = try page { $0["affected_run_ids"] = ["run-original", "queued-other-session", "newly-admitted"]; $0["affected_run_count"] = 3 }
        let changed = RuntimeInspectorController(fetchInspect: { _, _ in
            reads.add("read"); return reads.values.count >= 3 ? expanded : initial
        }, revokeGrant: { _, _ in calls.add("unexpected-changed"); return try self.revokeResult() }, confirmRevoke: { _ in true })
        defer { changed.close() }
        changed.selectRun("run-original")
        try await eventually { changed.state.detail != nil }
        changed.revokeButton.performClick(nil)
        try await eventually { changed.state.controlInFlight == nil && changed.state.controlMessage != nil }
        XCTAssertTrue(calls.values.isEmpty)
        XCTAssertTrue(changed.controlStatus.stringValue.contains("fanout changed"))
        XCTAssertTrue(changed.state.detailStale)
    }

    @MainActor
    func testSelectionChangedDuringFreshReadDoesNotDispatchOrRetarget() async throws {
        _ = NSApplication.shared
        let original = try page(), other = try page(runID: "run-other"), response = try cancelResult()
        let reads = DelegateNativeCalls(), actions = DelegateNativeCalls(), release = DispatchSemaphore(value: 0)
        let worker = DispatchQueue(label: "delegate.selection.fixture", attributes: .concurrent)
        let controller = RuntimeInspectorController(fetchInspect: { run, _ in
            reads.add(run)
            if run == "run-original" && reads.values.count == 2 { release.wait() }
            return run == "run-original" ? original : other
        }, cancelRun: { run in actions.add(run); return response }, worker: worker)
        defer { release.signal(); controller.close() }
        controller.selectRun("run-original")
        try await eventually { controller.state.detail != nil }
        controller.cancelButton.performClick(nil)
        try await eventually { reads.values.count == 2 }
        controller.selectRun("run-other")
        try await eventually { controller.state.detail?.run.run_id == "run-other" }
        release.signal()
        try await eventually { controller.state.controlInFlight == nil }
        XCTAssertTrue(actions.values.isEmpty)
        XCTAssertEqual(controller.state.detail?.run.run_id, "run-other")
        XCTAssertTrue(controller.controlStatus.stringValue.contains("Selection changed"))
    }

    @MainActor
    func testIsolatedMissingActionsAndPolicyNeverContactProductionAndErrorsStayUnknown() async throws {
        _ = NSApplication.shared
        let initial = try page()
        let controller = RuntimeInspectorController(fetchInspect: { _, _ in initial })
        defer { controller.close() }
        controller.selectRun("run-original")
        try await eventually { controller.state.detail != nil }
        controller.cancelButton.performClick(nil)
        try await eventually { controller.state.controlInFlight == nil && controller.state.detailStale }
        XCTAssertTrue(controller.controlStatus.stringValue.contains("No cancel action injected"))
        XCTAssertTrue(controller.controlStatus.stringValue.contains("outcome unknown"))
        controller.modelPolicyButton.performClick(nil)
        try await eventually { controller.modelPolicyError != nil }
        XCTAssertTrue(controller.tabTexts["Delegated Authority"]?.string.contains("No model policy reader injected") == true)
        controller.refreshRunsButton.performClick(nil)
        try await eventually { controller.state.listError != nil }
        XCTAssertTrue(controller.listStatus.stringValue.contains("No Runs reader injected"))
    }

    @MainActor
    func testUnknownTruncatedOrdinaryAndDeniedProjectionKeepActualButtonsClosed() async throws {
        _ = NSApplication.shared
        let unknown = try page { $0["state"] = "unknown" }, truncated = try page { $0["affected_runs_truncated"] = true; $0["affected_run_count"] = 1000 }
        var ordinary = try page(); ordinary.run.role = nil; ordinary.delegated_authority = nil
        for snapshot in [unknown, truncated, ordinary] {
            let controller = RuntimeInspectorController(fetchInspect: { _, _ in snapshot })
            controller.selectRun("run-original")
            try await eventually { controller.state.detail != nil }
            XCTAssertFalse(controller.cancelButton.isEnabled)
            XCTAssertFalse(controller.revokeButton.isEnabled)
            controller.close()
        }
        let denied = try page { $0["can_revoke"] = false }
        let controller = RuntimeInspectorController(fetchInspect: { _, _ in denied }, cancelRun: { _ in
            throw RuntimeReadError.failed("unauthorized signed operator")
        })
        defer { controller.close() }
        controller.selectRun("run-original")
        try await eventually { controller.state.detail != nil }
        XCTAssertFalse(controller.revokeButton.isEnabled)
        controller.cancelButton.performClick(nil)
        try await eventually { controller.state.controlInFlight == nil && controller.state.detailStale }
        XCTAssertTrue(controller.controlStatus.stringValue.contains("unauthorized"))
        XCTAssertFalse(controller.cancelButton.isEnabled)
    }

    @MainActor
    func testModelPolicyButtonShowsMetadataWithoutClaimingRuntimeQualification() async throws {
        _ = NSApplication.shared
        let policy: RuntimeModelPolicyStatus = try decode(["role": "browser_executor", "enabled": true,
            "provider": "omp", "model": "fixture/exact", "thinking": "low", "max_task_bytes": 4096,
            "max_wall_seconds": 120, "binding_revision": "binding-original", "qualification": "unknown"])
        let calls = DelegateNativeCalls()
        let controller = RuntimeInspectorController(fetchModelPolicy: { calls.add("metadata"); return policy })
        defer { controller.close() }
        XCTAssertTrue(calls.values.isEmpty)
        controller.modelPolicyButton.performClick(nil)
        try await eventually { controller.modelPolicy != nil }
        let text = controller.tabTexts["Delegated Authority"]?.string ?? ""
        XCTAssertTrue(text.contains("Enabled: true"))
        XCTAssertTrue(text.contains("Runtime qualification (server metadata only): unknown"))
        XCTAssertTrue(text.contains("not Browser/provider qualification or a grant"))
        XCTAssertFalse(controller.cancelButton.isEnabled)
        XCTAssertFalse(controller.revokeButton.isEnabled)
        XCTAssertEqual(calls.values, ["metadata"])
    }

    @MainActor
    func testWrongTargetAcknowledgementsAreErrorsNotSuccessfulControls() async throws {
        _ = NSApplication.shared
        let initial = try page(), wrongCancel = try cancelResult(runID: "another-run")
        let cancel = RuntimeInspectorController(fetchInspect: { _, _ in initial }, cancelRun: { _ in wrongCancel })
        defer { cancel.close() }
        cancel.selectRun("run-original")
        try await eventually { cancel.state.detail != nil }
        cancel.cancelButton.performClick(nil)
        try await eventually { cancel.state.controlInFlight == nil && cancel.state.detailStale }
        XCTAssertTrue(cancel.controlStatus.stringValue.contains("wrong target"))
        let wrongGrant: RuntimeDelegateRevokeResult = try decode(["grant_id": "another-grant", "revoked": true,
            "affected_run_ids": ["run-original"], "cleanup_complete": true])
        let revoke = RuntimeInspectorController(fetchInspect: { _, _ in initial }, revokeGrant: { _, _ in wrongGrant }, confirmRevoke: { _ in true })
        defer { revoke.close() }
        revoke.selectRun("run-original")
        try await eventually { revoke.state.detail != nil }
        revoke.revokeButton.performClick(nil)
        try await eventually { revoke.state.controlInFlight == nil && revoke.state.detailStale }
        XCTAssertTrue(revoke.controlStatus.stringValue.contains("wrong grant"))
        XCTAssertFalse(revoke.revokeButton.isEnabled)
    }

    @MainActor
    func testFailedLiveRecheckAndUninjectedRevokeDoNotUseProductionOrAutoConfirm() async throws {
        _ = NSApplication.shared
        let initial = try page(), reads = DelegateNativeCalls(), actions = DelegateNativeCalls()
        let failed = RuntimeInspectorController(fetchInspect: { _, _ in
            reads.add("inspect")
            guard reads.values.count == 1 else { throw RuntimeReadError.failed("isolated daemon disconnected") }
            return initial
        }, revokeGrant: { _, _ in actions.add("unexpected-revoke"); return try self.revokeResult() }, confirmRevoke: { _ in
            actions.add("unexpected-confirm"); return true
        })
        defer { failed.close() }
        failed.selectRun("run-original")
        try await eventually { failed.state.detail != nil }
        failed.revokeButton.performClick(nil)
        try await eventually { failed.state.controlInFlight == nil && failed.state.detailStale }
        XCTAssertTrue(actions.values.isEmpty)
        XCTAssertTrue(failed.controlStatus.stringValue.contains("disconnected"))
        XCTAssertFalse(failed.revokeButton.isEnabled)

        let uninjected = RuntimeInspectorController(fetchInspect: { _, _ in initial }, confirmRevoke: { _ in true })
        defer { uninjected.close() }
        uninjected.selectRun("run-original")
        try await eventually { uninjected.state.detail != nil }
        uninjected.revokeButton.performClick(nil)
        try await eventually { uninjected.state.controlInFlight == nil && uninjected.state.detailStale }
        XCTAssertTrue(uninjected.controlStatus.stringValue.contains("No revoke action injected"))
        XCTAssertTrue(uninjected.controlStatus.stringValue.contains("outcome unknown"))
    }
}

private final class DelegateNativeCalls: @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String] = []
    var values: [String] { lock.lock(); defer { lock.unlock() }; return storage }
    func add(_ value: String) { lock.lock(); defer { lock.unlock() }; storage.append(value) }
}

import Foundation
import XCTest
@testable import CodeBridgeIPC

final class RuntimeDelegationTests: XCTestCase {
    private func authority() -> [String: Any] {
        ["version": 2, "state": "live", "reason": "", "binding_revision": "revision-original",
         "browser_session_id": "browser-original", "profile_id": "profile-original", "site": "https://example.com:443",
         "deadline": "2026-10-16T00:02:00Z", "remaining_seconds": 120,
         "grant": ["id": "grant-original", "verb": "browser.browse", "selector": "browser:v2:exact-site",
                   "scope": "project", "session_id": "grant-provenance-session", "project_id": "project",
                   "expires_at": "2026-10-16T01:00:00Z"],
         "affected_run_ids": ["run-original", "queued-other-session"], "affected_run_count": 2,
         "affected_runs_truncated": false, "can_revoke": true]
    }

    private func page(_ change: (inout [String: Any]) -> Void = { _ in }) throws -> RuntimeInspectPage {
        var delegation = authority(); change(&delegation)
        let run: [String: Any] = ["run_id": "run-original", "session_id": "session", "project_id": "project",
            "provider": "omp", "model": "fixture/exact", "thinking": "low", "role": "browser_executor",
            "autonomy": "browser-only", "status": "running", "created_at": "2026-10-16T00:00:00Z", "last_seq": 0,
            "deadline": "2026-10-16T00:02:00Z", "task": "bounded goal", "output": "", "output_bytes": 0, "output_truncated": false]
        return try decode(["runtime_view_version": 1, "server_time": "2026-10-16T00:00:00Z", "run": run,
            "delegated_authority": delegation, "events": [], "raw": [], "artifacts": [], "computer_sessions": [],
            "artifacts_truncated": false, "computer_sessions_truncated": false, "next_seq": 0, "has_more": false])
    }

    private func decode<T: Decodable>(_ object: [String: Any]) throws -> T {
        try JSONDecoder().decode(T.self, from: JSONSerialization.data(withJSONObject: object))
    }

    private func loaded(_ page: RuntimeInspectPage) throws -> RuntimeInspectorState {
        var state = RuntimeInspectorState()
        state.select(page.run.run_id)
        let ticket = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(page), ticket: ticket)
        return state
    }

    func testOrdinaryAndUnknownAdditiveMetadataRemainReadableWithoutControls() throws {
        var ordinary = try page(); ordinary.run.role = nil; ordinary.delegated_authority = nil
        XCTAssertNil(try loaded(ordinary).controlTarget(.cancel))
        let changes: [(inout [String: Any]) -> Void] = [
            { $0["version"] = 9 }, { $0["state"] = "future_state" },
            { $0["version"] = 0; $0["state"] = "unknown"; $0["deadline"] = "0001-01-01T00:00:00Z"; $0.removeValue(forKey: "grant") }
        ]
        for change in changes {
            let snapshot = try page(change)
            try snapshot.validate(runID: "run-original", after: 0)
            let state = try loaded(snapshot)
            XCTAssertNotNil(state.detail)
            XCTAssertNil(state.controlTarget(.cancel))
            XCTAssertNil(state.controlTarget(.revoke))
        }
        let additive = try page { $0["future_additive_field"] = "ignored" }
        XCTAssertNotNil(try loaded(additive).controlTarget(.revoke))
    }

    func testAuthorityRejectsRangesOversizeAmbiguousFanoutAndMalformedWire() throws {
        let invalid: [(inout [String: Any]) -> Void] = [
            { $0["remaining_seconds"] = -1 }, { $0["remaining_seconds"] = 121 },
            { $0["affected_run_count"] = -1 }, { $0["affected_run_count"] = 3 },
            { $0["affected_runs_truncated"] = true },
            { $0["affected_run_ids"] = ["duplicate", "duplicate"] },
            { $0["affected_run_ids"] = (0..<101).map { "run-\($0)" }; $0["affected_run_count"] = 101 },
            { $0["reason"] = String(repeating: "x", count: 1025) },
            { $0["binding_revision"] = String(repeating: "x", count: 257) },
            { $0["deadline"] = "not a date" },
            { var grant = $0["grant"] as! [String: Any]; grant["selector"] = String(repeating: "x", count: 2049); $0["grant"] = grant }
        ]
        for change in invalid {
            let value = try page(change)
            XCTAssertThrowsError(try value.validate(runID: "run-original", after: 0))
            let state = try loaded(value)
            XCTAssertTrue(state.detailStale)
            XCTAssertNil(state.controlTarget(.revoke))
        }
        XCTAssertThrowsError(try page { $0["remaining_seconds"] = "120" })
        XCTAssertThrowsError(try page { $0.removeValue(forKey: "affected_runs_truncated") })
        var oversizedRole = try page(); oversizedRole.run.role = String(repeating: "r", count: 129)
        XCTAssertThrowsError(try oversizedRole.validate(runID: "run-original", after: 0))
    }

    func testTruncatedUnauthorizedOrOnceGrantCannotEnableRevoke() throws {
        let changes: [(inout [String: Any]) -> Void] = [
            { $0["can_revoke"] = false },
            { $0["affected_runs_truncated"] = true; $0["affected_run_count"] = 1000 },
            { var grant = $0["grant"] as! [String: Any]; grant["scope"] = "once"; $0["grant"] = grant },
            { var grant = $0["grant"] as! [String: Any]; grant["verb"] = "secret.read"; $0["grant"] = grant },
            { var grant = $0["grant"] as! [String: Any]; grant["project_id"] = "another-project"; $0["grant"] = grant }
        ]
        for change in changes {
            XCTAssertNil(try loaded(page(change)).controlTarget(.revoke))
        }
    }

    func testOriginalTargetsSurviveFreshReadBeyondThirtyAndSixtySeconds() throws {
        let initial = try page()
        var state = try loaded(initial)
        let ticket = try XCTUnwrap(state.controlTarget(.revoke))
        XCTAssertTrue(state.beginControl(ticket))
        var later = initial
        later.server_time = "2026-10-16T00:01:01Z"
        later.delegated_authority?.remaining_seconds = 59
        let refreshed = try state.prepareControl(ticket, page: later)
        XCTAssertEqual(refreshed.run.run_id, "run-original")
        XCTAssertEqual(refreshed.authority.grant?.id, "grant-original")
        XCTAssertTrue(refreshed.authority.confirmation(run: refreshed.run).contains("grant-provenance-session"))
        XCTAssertTrue(refreshed.authority.confirmation(run: refreshed.run).contains("queued-other-session"))
        state.finishControl(ticket, result: .success("revoked; cleanup NOT confirmed complete"))
        XCTAssertTrue(state.detailStale)
        XCTAssertNil(state.controlTarget(.cancel))
    }

    func testConcurrentControlsSelectionGenerationAndFailedRefreshStayClosed() throws {
        var state = try loaded(page())
        let ticket = try XCTUnwrap(state.controlTarget(.cancel))
        XCTAssertTrue(state.beginControl(ticket))
        XCTAssertFalse(state.beginControl(ticket))
        XCTAssertNil(state.controlTarget(.revoke))
        state.select("run-original")
        let reload = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try page()), ticket: reload)
        XCTAssertThrowsError(try state.prepareControl(ticket, page: page()))
        state.finishControl(ticket, result: .failure(RuntimeReadError.failed("unauthorized")))
        XCTAssertTrue(state.detailStale)
        XCTAssertTrue(state.controlMessage?.contains("outcome unknown") == true)
        let failed = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.failure(RuntimeReadError.failed("disconnected")), ticket: failed)
        XCTAssertNil(state.controlTarget(.cancel))
    }

    func testControlCompletionFencesReselectedTargetReadUntilExplicitPostControlRefresh() throws {
        let outcomes: [Result<String, Error>] = [.success("acknowledged"), .failure(RuntimeReadError.failed("connection lost after dispatch"))]
        for action in [RuntimeDelegateAction.cancel, .revoke] {
            for outcome in outcomes {
                let before = try page()
                var state = try loaded(before)
                let control = try XCTUnwrap(state.controlTarget(action))
                XCTAssertTrue(state.beginControl(control))
                state.select("another-run")
                state.select("run-original")
                let pending = try XCTUnwrap(state.beginDetail())
                state.finishControl(control, result: outcome)
                XCTAssertFalse(state.detailLoading)
                XCTAssertTrue(state.detailStale)
                XCTAssertTrue(state.detailRequiresRefresh)
                state.receiveDetail(.success(before), ticket: pending)
                XCTAssertNil(state.detail)
                XCTAssertTrue(state.detailStale)
                XCTAssertTrue(state.detailRequiresRefresh)
                XCTAssertNil(state.controlTarget(.cancel))
                XCTAssertNil(state.controlTarget(.revoke))
                let after = try XCTUnwrap(state.beginDetail())
                state.receiveDetail(.success(before), ticket: after)
                XCTAssertFalse(state.detailStale)
                XCTAssertNotNil(state.controlTarget(action))
            }
        }
    }

    func testRevokeInvalidatesSelectedFanoutOrSharedGrantOnAcknowledgedAndUnknownOutcomes() throws {
        let outcomes: [Result<String, Error>] = [.success("revoked"), .failure(RuntimeReadError.failed("cleanup unknown"))]
        for outcome in outcomes {
            for selectedID in ["queued-other-session", "new-run-sharing-original-grant"] {
                var before = try page()
                before.run.run_id = selectedID
                if selectedID == "queued-other-session" { before.delegated_authority?.grant?.id = "changed-grant-still-in-confirmed-fanout" }
                var state = try loaded(page())
                let control = try XCTUnwrap(state.controlTarget(.revoke))
                XCTAssertTrue(state.beginControl(control))
                state.select(selectedID)
                let read = try XCTUnwrap(state.beginDetail())
                state.receiveDetail(.success(before), ticket: read)
                XCTAssertFalse(state.detailStale)
                let pending = try XCTUnwrap(state.beginDetail(append: false))
                state.finishControl(control, result: outcome)
                XCTAssertEqual(state.detail?.run.run_id, selectedID)
                XCTAssertTrue(state.detailStale)
                XCTAssertTrue(state.detailRequiresRefresh)
                XCTAssertFalse(state.detailLoading)
                state.receiveDetail(.success(before), ticket: pending)
                XCTAssertTrue(state.detailStale)
                XCTAssertTrue(state.detailRequiresRefresh)
                XCTAssertNil(state.controlTarget(.cancel))
                XCTAssertNil(state.controlTarget(.revoke))
                let refreshed = try XCTUnwrap(state.beginDetail())
                before.delegated_authority?.state = "inactive"
                before.delegated_authority?.can_revoke = false
                before.run.status = "cancelled"
                state.receiveDetail(.success(before), ticket: refreshed)
                XCTAssertFalse(state.detailStale)
                XCTAssertNil(state.controlTarget(.cancel))
                XCTAssertNil(state.controlTarget(.revoke))
            }
        }
    }

    func testRevokeFencesPendingUnknownGrantReadButCancelPreservesUnrelatedSelection() throws {
        for action in [RuntimeDelegateAction.cancel, .revoke] {
            var unrelated = try page()
            unrelated.run.run_id = "unrelated-run"
            unrelated.delegated_authority?.grant?.id = "unrelated-grant"
            var state = try loaded(page())
            let control = try XCTUnwrap(state.controlTarget(action))
            XCTAssertTrue(state.beginControl(control))
            state.select("unrelated-run")
            let pending = try XCTUnwrap(state.beginDetail())
            state.finishControl(control, result: .success("acknowledged"))
            state.receiveDetail(.success(unrelated), ticket: pending)
            if action == .revoke {
                XCTAssertNil(state.detail)
                XCTAssertTrue(state.detailStale)
                XCTAssertFalse(state.detailLoading)
            } else {
                XCTAssertEqual(state.detail?.run.run_id, "unrelated-run")
                XCTAssertFalse(state.detailStale)
                XCTAssertNotNil(state.controlTarget(.cancel))
            }
        }
    }

    func testRevokeMarksLoadedAffectedSnapshotsStaleWithoutDisturbingKnownUnrelatedRun() throws {
        let outcomes: [Result<String, Error>] = [.success("revoked"), .failure(RuntimeReadError.failed("dispatch outcome unknown"))]
        for outcome in outcomes {
            for selectedID in ["queued-other-session", "new-run-sharing-original-grant", "unrelated-run"] {
                var selected = try page()
                selected.run.run_id = selectedID
                if selectedID != "new-run-sharing-original-grant" {
                    selected.delegated_authority?.grant?.id = "different-grant"
                }
                var state = try loaded(page())
                let control = try XCTUnwrap(state.controlTarget(.revoke))
                XCTAssertTrue(state.beginControl(control))
                state.select(selectedID)
                let read = try XCTUnwrap(state.beginDetail())
                state.receiveDetail(.success(selected), ticket: read)
                XCTAssertFalse(state.detailLoading)
                XCTAssertFalse(state.detailStale)
                state.finishControl(control, result: outcome)
                XCTAssertEqual(state.detail?.run.run_id, selectedID)
                if selectedID == "unrelated-run" {
                    XCTAssertFalse(state.detailStale)
                    XCTAssertFalse(state.detailRequiresRefresh)
                    XCTAssertNotNil(state.controlTarget(.cancel))
                } else {
                    XCTAssertTrue(state.detailStale)
                    XCTAssertTrue(state.detailRequiresRefresh)
                    XCTAssertNil(state.controlTarget(.cancel))
                    XCTAssertNil(state.controlTarget(.revoke))
                }
            }
        }
    }

    func testBindingSubstitutionAndRealGrantExpiryFailFreshRecheck() throws {
        let changes: [(inout [String: Any]) -> Void] = [
            { $0["binding_revision"] = "replacement" },
            { var grant = $0["grant"] as! [String: Any]; grant["id"] = "equivalent-new-grant"; $0["grant"] = grant }
        ]
        for change in changes {
            var state = try loaded(page())
            let ticket = try XCTUnwrap(state.controlTarget(.revoke)); XCTAssertTrue(state.beginControl(ticket))
            XCTAssertThrowsError(try state.prepareControl(ticket, page: page(change)))
        }
        var state = try loaded(page())
        let ticket = try XCTUnwrap(state.controlTarget(.revoke)); XCTAssertTrue(state.beginControl(ticket))
        var expired = try page(); expired.server_time = "2026-10-16T01:00:00Z"
        XCTAssertThrowsError(try state.prepareControl(ticket, page: expired))
    }

    func testControlResponseTargetsStatusesAndCleanupCannotFakeSuccess() throws {
        let uncertain: RuntimeCancelResult = try decode(["run_id": "run-original", "status": "running", "cancel_requested": true, "cleanup_complete": false])
        try uncertain.validate(runID: "run-original")
        XCTAssertThrowsError(try uncertain.validate(runID: "another-run"))
        var wrong = uncertain; wrong.status = "future_state"
        XCTAssertThrowsError(try wrong.validate(runID: "run-original"))
        wrong = uncertain; wrong.cleanup_complete = true
        XCTAssertThrowsError(try wrong.validate(runID: "run-original"))
        let revoke: RuntimeDelegateRevokeResult = try decode(["grant_id": "grant-original", "revoked": true,
            "affected_run_ids": ["run-original"], "cleanup_complete": false])
        try revoke.validate(grantID: "grant-original")
        XCTAssertThrowsError(try revoke.validate(grantID: "substitute"))
        var denied = revoke; denied.revoked = false
        XCTAssertThrowsError(try denied.validate(grantID: "grant-original"))
    }

    func testModelPolicyIsBoundedConfigurationNotRuntimeQualification() throws {
        var policy: RuntimeModelPolicyStatus = try decode(["role": "browser_executor", "enabled": true, "provider": "omp",
            "model": "fixture/exact", "thinking": "low", "max_task_bytes": 4096, "max_wall_seconds": 120,
            "binding_revision": "revision", "qualification": "unknown"])
        try policy.validate()
        XCTAssertEqual(policy.qualification, "unknown")
        var disabled = policy; disabled.enabled = false; disabled.provider = ""; disabled.model = ""; disabled.thinking = ""
        try disabled.validate()
        disabled.enabled = true
        XCTAssertThrowsError(try disabled.validate())
        policy.max_wall_seconds = 121
        XCTAssertThrowsError(try policy.validate())
        policy.max_wall_seconds = 120; policy.max_task_bytes = 4097
        XCTAssertThrowsError(try policy.validate())
        policy.max_task_bytes = 4096; policy.role = "generic_executor"
        XCTAssertThrowsError(try policy.validate())
    }
}

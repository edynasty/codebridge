import Foundation
import XCTest
@testable import CodeBridgeIPC

final class RuntimeInspectionTests: XCTestCase {
    private func run(_ id: String) -> [String: Any] {
        ["run_id": id, "session_id": "session", "project_id": "", "provider": "provider", "model": "model",
         "autonomy": "supervised", "status": "completed", "created_at": "2026-10-16T00:00:00Z", "last_seq": 3,
         "task": "persisted request", "output": "persisted final", "output_bytes": 15, "output_truncated": false]
    }
    private func list(_ ids: [String], more: Bool = false, version: Int = 1) throws -> RuntimeRunsPage {
        try JSONDecoder().decode(RuntimeRunsPage.self, from: JSONSerialization.data(withJSONObject: [
            "runtime_view_version": version, "server_time": "2026-10-16T00:00:00Z", "runs": ids.map(run),
            "has_more": more, "next_cursor": more ? (ids.last ?? "") : ""
        ]))
    }
    private func inspect(_ id: String, sequences: [Int] = [1], more: Bool = false,
                         next: Int? = nil, computerRun: String? = nil) throws -> RuntimeInspectPage {
        try JSONDecoder().decode(RuntimeInspectPage.self, from: JSONSerialization.data(withJSONObject: [
            "runtime_view_version": 1, "server_time": "2026-10-16T00:00:00Z", "run": run(id),
            "events": sequences.map { sequence -> [String: Any] in
                ["seq": sequence, "kind": "status", "at": "2026-10-16T00:00:00Z", "channel": "local", "payload": "safe scalar"]
            },
            "raw": sequences.map { sequence -> [String: Any] in
                ["seq": sequence, "available": false, "text": "", "truncated": false]
            },
            "artifacts": [], "computer_sessions": computerRun.map { owner -> [[String: Any]] in
                [["computer_session_id": "computer", "run_id": owner, "state": "closed", "controller_kind": "none", "human_hold": true]]
            } ?? [],
            "artifacts_truncated": false, "computer_sessions_truncated": false,
            "next_seq": next ?? sequences.last ?? 0, "has_more": more
        ]))
    }

    func testLateSelectionAndRepeatedSelectionCannotReplaceCurrentRun() throws {
        var state = RuntimeInspectorState()
        state.select("A")
        let old = try XCTUnwrap(state.beginDetail())
        state.select("B")
        let current = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A")), ticket: old)
        XCTAssertTrue(state.detailLoading)
        XCTAssertNil(state.detail)
        state.receiveDetail(.success(try inspect("B")), ticket: current)
        XCTAssertEqual(state.detail?.run.run_id, "B")
        state.select("A")
        let again = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A")), ticket: old)
        XCTAssertNil(state.detail)
        state.receiveDetail(.success(try inspect("A")), ticket: again)
        XCTAssertEqual(state.detail?.run.run_id, "A")
    }

    func testListDuplicateLoadsFailureAndRetryPreserveKeyset() throws {
        var state = RuntimeInspectorState()
        let first = try XCTUnwrap(state.beginList())
        XCTAssertNil(state.beginList())
        state.receiveList(.success(try list(["A", "B"], more: true)), ticket: first)
        let more = try XCTUnwrap(state.beginList(append: true))
        XCTAssertEqual(more.cursor, "B")
        XCTAssertNil(state.beginList(append: true))
        state.receiveList(.failure(RuntimeReadError.failed("disconnected")), ticket: more)
        XCTAssertEqual(state.runs.map(\.run_id), ["A", "B"])
        XCTAssertEqual(state.nextCursor, "B")
        XCTAssertTrue(state.listStale)
        let retry = try XCTUnwrap(state.beginList(append: true))
        XCTAssertEqual(retry.cursor, more.cursor)
        state.receiveList(.success(try list(["B", "C"])), ticket: retry)
        XCTAssertEqual(state.runs.map(\.run_id), ["A", "B", "C"])
        XCTAssertNil(state.nextCursor)
        XCTAssertNil(state.listError)
    }

    func testDetailPaginationFailureRetriesWithoutDroppingOrDuplicatingEvents() throws {
        var state = RuntimeInspectorState()
        state.select("A")
        let first = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A", more: true)), ticket: first)
        let more = try XCTUnwrap(state.beginDetail(append: true))
        XCTAssertEqual(more.after, 1)
        XCTAssertNil(state.beginDetail(append: true))
        state.receiveDetail(.failure(RuntimeReadError.failed("unavailable")), ticket: more)
        XCTAssertEqual(state.detail?.events.map(\.seq), [1])
        XCTAssertTrue(state.detailStale)
        let retry = try XCTUnwrap(state.beginDetail(append: true))
        XCTAssertEqual(retry.after, 1)
        state.receiveDetail(.success(try inspect("A", sequences: [2, 3])), ticket: retry)
        XCTAssertEqual(state.detail?.events.map(\.seq), [1, 2, 3])
        XCTAssertEqual(state.detail?.raw.map(\.seq), [1, 2, 3])
        XCTAssertFalse(state.detailStale)
        XCTAssertNil(state.beginDetail(append: true))
    }

    func testFilterResetInvalidatesOldListAndDetailRequests() throws {
        var state = RuntimeInspectorState()
        let old = try XCTUnwrap(state.beginList())
        state.select("A")
        let detail = try XCTUnwrap(state.beginDetail())
        state.resetList()
        let new = try XCTUnwrap(state.beginList())
        state.receiveList(.success(try list(["A"])), ticket: old)
        state.receiveDetail(.success(try inspect("A")), ticket: detail)
        XCTAssertTrue(state.listLoading)
        XCTAssertNil(state.selectedRunID)
        XCTAssertNil(state.detail)
        state.receiveList(.success(try list([])), ticket: new)
        XCTAssertTrue(state.listLoaded)
        XCTAssertTrue(state.runs.isEmpty)
        XCTAssertFalse(state.listStale)
    }

    func testIncompatibleAndOwnershipFailuresAreNotEmptySuccess() throws {
        var state = RuntimeInspectorState()
        let load = try XCTUnwrap(state.beginList())
        state.receiveList(.success(try list([], version: 2)), ticket: load)
        XCTAssertFalse(state.listLoaded)
        XCTAssertNotNil(state.listError)
        XCTAssertThrowsError(try inspect("A", computerRun: "B").validate(runID: "A", after: 0))
        XCTAssertThrowsError(try inspect("B").validate(runID: "A", after: 0))
        XCTAssertThrowsError(try inspect("A", more: true, next: 0).validate(runID: "A", after: 0))
        XCTAssertThrowsError(try inspect("A", sequences: [1, 1]).validate(runID: "A", after: 0))
        XCTAssertThrowsError(try inspect("A", sequences: [2, 1]).validate(runID: "A", after: 0))
    }

    func testFailedRefreshRetainsExplicitlyStaleSnapshot() throws {
        var state = RuntimeInspectorState()
        state.select("A")
        let initial = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A")), ticket: initial)
        let refresh = try XCTUnwrap(state.beginDetail())
        XCTAssertTrue(state.detailStale)
        state.receiveDetail(.failure(RuntimeReadError.failed("disconnected")), ticket: refresh)
        XCTAssertEqual(state.detail?.run.run_id, "A")
        XCTAssertTrue(state.detailStale)
        XCTAssertEqual(state.detailError, "disconnected")
    }

    func testFailedReplacementBlocksAppendUntilSuccessfulReplacement() throws {
        var state = RuntimeInspectorState()
        let listInitial = try XCTUnwrap(state.beginList())
        state.receiveList(.success(try list(["A"], more: true)), ticket: listInitial)
        let listRefresh = try XCTUnwrap(state.beginList())
        state.receiveList(.failure(RuntimeReadError.failed("replacement failed")), ticket: listRefresh)
        XCTAssertEqual(state.nextCursor, "A")
        XCTAssertTrue(state.listStale)
        XCTAssertTrue(state.listRequiresRefresh)
        XCTAssertNil(state.beginList(append: true))
        let listRetry = try XCTUnwrap(state.beginList())
        XCTAssertNil(listRetry.cursor)
        state.receiveList(.success(try list(["B"], more: true)), ticket: listRetry)
        XCTAssertEqual(state.runs.map(\.run_id), ["B"])
        XCTAssertFalse(state.listStale)
        XCTAssertTrue(state.canAppendList)

        state.select("A")
        let initial = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A", more: true)), ticket: initial)
        let refresh = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.failure(RuntimeReadError.failed("replacement failed")), ticket: refresh)
        XCTAssertTrue(state.detailStale)
        XCTAssertTrue(state.detailRequiresRefresh)
        XCTAssertEqual(state.detail?.next_seq, 1)
        XCTAssertNil(state.beginDetail(append: true))
        let retry = try XCTUnwrap(state.beginDetail())
        XCTAssertEqual(retry.after, 0)
        state.receiveDetail(.success(try inspect("A", more: true)), ticket: retry)
        XCTAssertFalse(state.detailStale)
        XCTAssertTrue(state.canAppendDetail)
    }

    func testRowBudgetNeverDropsExistingRowsOrAdvancesUnretainedCursor() throws {
        var state = RuntimeInspectorState()
        let initial = try XCTUnwrap(state.beginList())
        state.receiveList(.success(try list((0..<499).map { "run-\($0)" }, more: true)), ticket: initial)
        let next = try XCTUnwrap(state.beginList(append: true))
        state.receiveList(.success(try list(["run-499", "run-500"], more: true)), ticket: next)
        XCTAssertEqual(state.runs.count, 499)
        XCTAssertEqual(state.nextCursor, "run-498")
        XCTAssertTrue(state.listLimitReached)
        XCTAssertTrue(state.listError?.contains("page was not retained; cursor unchanged") == true)
        XCTAssertNil(state.beginList(append: true))
        let refresh = try XCTUnwrap(state.beginList())
        state.receiveList(.success(try list(["filtered"], more: true)), ticket: refresh)
        XCTAssertFalse(state.listLimitReached)
        XCTAssertTrue(state.canAppendList)

        state.select("A")
        let first = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A", sequences: Array(1...500), more: true)), ticket: first)
        XCTAssertEqual(state.detail?.events.count, 500)
        XCTAssertEqual(state.detail?.next_seq, 500)
        XCTAssertTrue(state.detailLimitReached)
        XCTAssertNil(state.beginDetail(append: true))
    }

    func testTextBudgetsRejectWholePageAndRetainRetryPosition() throws {
        var state = RuntimeInspectorState()
        let initial = try XCTUnwrap(state.beginList())
        state.receiveList(.success(try list(["A"], more: true)), ticket: initial)
        let next = try XCTUnwrap(state.beginList(append: true))
        var largeList = try list(["B"], more: true)
        largeList.runs[0].model = String(repeating: "x", count: RuntimeInspectorState.maximumTextBytes)
        state.receiveList(.success(largeList), ticket: next)
        XCTAssertEqual(state.runs.map(\.run_id), ["A"])
        XCTAssertEqual(state.nextCursor, "A")
        XCTAssertTrue(state.listLimitReached)

        state.select("A")
        let first = try XCTUnwrap(state.beginDetail())
        state.receiveDetail(.success(try inspect("A", more: true)), ticket: first)
        let more = try XCTUnwrap(state.beginDetail(append: true))
        var largeDetail = try inspect("A", sequences: [2], more: true)
        largeDetail.raw[0].text = String(repeating: "x", count: RuntimeInspectorState.maximumTextBytes)
        state.receiveDetail(.success(largeDetail), ticket: more)
        XCTAssertEqual(state.detail?.events.map(\.seq), [1])
        XCTAssertEqual(state.detail?.raw.map(\.seq), [1])
        XCTAssertEqual(state.detail?.next_seq, 1)
        XCTAssertTrue(state.detailLimitReached)
        XCTAssertTrue(state.detailError?.contains("page was not retained; cursor unchanged") == true)
        XCTAssertNil(state.beginDetail(append: true))
    }
}

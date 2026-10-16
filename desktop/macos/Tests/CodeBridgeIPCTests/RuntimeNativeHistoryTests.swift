import Foundation
import XCTest
@testable import CodeBridgeIPC

final class RuntimeNativeHistoryTests: XCTestCase {
    private func boundRun(_ id: String = "run") throws -> RuntimeRun {
        try JSONDecoder().decode(RuntimeRun.self, from: Data("""
        {"run_id":"\(id)","session_id":"session","project_id":"project","provider":"fixture","provider_session_id":"native-binding","model":"fixture","autonomy":"supervised","status":"completed","created_at":"2026-10-16T00:00:00Z","last_seq":0}
        """.utf8))
    }
    private func page(start: Int = 0, count: Int = 1, cursor: String = "next", text: String = "message") throws -> RuntimeHistoryPage {
        let rows: [[String: Any]] = (start..<(start + count)).map {
            ["sequence": $0, "index": 0, "kind": "message", "role": "assistant", "at": "", "tool_name": "", "tool_call_id": "", "status": "", "text": text, "truncated": false]
        }
        return try JSONDecoder().decode(RuntimeHistoryPage.self, from: JSONSerialization.data(withJSONObject: [
            "runtime_view_version": 1, "run_id": "run", "session_id": "session", "project_id": "project",
            "provider_session_id": "native-binding", "provider": "fixture", "server_time": "2026-10-16T00:00:00Z",
            "status": "available", "reason": "", "scope": "provider_session", "coverage": "partial",
            "source_eof": cursor.isEmpty, "next_cursor": cursor, "entries": rows, "truncated": false
        ]))
    }
    func testRequiredDecodeAndPageValidationRejectMalformedClaims() throws {
        let valid = try page()
        try valid.validate(runID: "run")
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: JSONEncoder().encode(valid)) as? [String: Any])
        object.removeValue(forKey: "coverage")
        XCTAssertThrowsError(try JSONDecoder().decode(RuntimeHistoryPage.self, from: JSONSerialization.data(withJSONObject: object)))
        var bad = valid
        bad.runtime_view_version = 2
        XCTAssertThrowsError(try bad.validate(runID: "run"))
        bad = valid; bad.entries += valid.entries
        XCTAssertThrowsError(try bad.validate(runID: "run"))
        bad = valid; bad.entries[0].index = -1
        XCTAssertThrowsError(try bad.validate(runID: "run"))
        bad = valid; bad.entries[0].text = String(repeating: "x", count: 8193)
        XCTAssertThrowsError(try bad.validate(runID: "run"))
        bad = valid; bad.source_eof = true
        XCTAssertThrowsError(try bad.validate(runID: "run"))
        XCTAssertThrowsError(try valid.validate(runID: "other"))
        XCTAssertThrowsError(try valid.validate(runID: "run", cursor: "next"))
        bad = valid; bad.status = "unavailable"; bad.entries = []; bad.next_cursor = ""; bad.reason = "missing_binding"
        try bad.validate(runID: "run")
        bad.source_eof = true
        XCTAssertThrowsError(try bad.validate(runID: "run"))
    }
    func testExactBindingStaleGenerationsAndFailedRefreshBlockAppend() throws {
        let run = try boundRun()
        var state = RuntimeHistoryState(); state.select("run")
        let first = try XCTUnwrap(state.begin(run: run))
        state.select("other")
        state.receive(.success(try page()), ticket: first)
        XCTAssertNil(state.page)
        state.select("run")
        let current = try XCTUnwrap(state.begin(run: run))
        state.receive(.success(try page()), ticket: first)
        XCTAssertTrue(state.loading)
        state.receive(.success(try page()), ticket: current)
        XCTAssertTrue(state.canAppend)
        let refresh = try XCTUnwrap(state.begin(run: run))
        state.receive(.failure(RuntimeReadError.failed("source changed")), ticket: refresh)
        XCTAssertTrue(state.stale); XCTAssertTrue(state.requiresRefresh)
        XCTAssertEqual(state.page?.next_cursor, "next")
        XCTAssertNil(state.begin(run: run, append: true))
        var mismatch = try page(); mismatch.project_id = "foreign"
        let retry = try XCTUnwrap(state.begin(run: run))
        state.receive(.success(mismatch), ticket: retry)
        XCTAssertTrue(state.stale); XCTAssertEqual(state.page?.project_id, "project")
    }
    func testRetentionLimitDoesNotAcknowledgeDroppedPageAndOverlapRefuses() throws {
        let run = try boundRun()
        var state = RuntimeHistoryState(); state.select("run")
        for start in [0, 200] {
            let ticket = try XCTUnwrap(state.begin(run: run, append: start != 0))
            state.receive(.success(try page(start: start, count: 200, cursor: "cursor-\(start)")), ticket: ticket)
        }
        let oldCursor = state.page?.next_cursor
        let over = try XCTUnwrap(state.begin(run: run, append: true))
        state.receive(.success(try page(start: 400, count: 101, cursor: "dropped")), ticket: over)
        XCTAssertEqual(state.page?.entries.count, 400)
        XCTAssertEqual(state.page?.next_cursor, oldCursor)
        XCTAssertTrue(state.limitReached); XCTAssertFalse(state.canAppend)
        let refresh = try XCTUnwrap(state.begin(run: run))
        state.receive(.success(try page()), ticket: refresh)
        let overlap = try XCTUnwrap(state.begin(run: run, append: true))
        state.receive(.success(try page(cursor: "new")), ticket: overlap)
        XCTAssertEqual(state.page?.entries.count, 1)
        XCTAssertTrue(state.requiresRefresh)
    }
    func testByteBudgetRejectsWholePageAndUnavailableRemainsDistinct() throws {
        let run = try boundRun()
        var state = RuntimeHistoryState(); state.select("run")
        // Stay below the per-page 480 KiB limit while crossing the retained 2 MiB limit.
        for n in 0..<5 {
            let ticket = try XCTUnwrap(state.begin(run: run, append: n != 0))
            state.receive(.success(try page(start: n * 50, count: 50, cursor: "c\(n)", text: String(repeating: "x", count: 8000))), ticket: ticket)
        }
        XCTAssertEqual(state.page?.entries.count, 250)
        let overflow = try XCTUnwrap(state.begin(run: run, append: true))
        state.receive(.success(try page(start: 250, count: 50, cursor: "overflow", text: String(repeating: "x", count: 8000))), ticket: overflow)
        XCTAssertEqual(state.page?.entries.count, 250)
        XCTAssertEqual(state.page?.next_cursor, "c4")
        XCTAssertTrue(state.limitReached)
        var unavailable = try page(count: 0)
        unavailable.status = "unavailable"; unavailable.reason = "unsafe_binding"; unavailable.next_cursor = ""
        unavailable.session_id = ""; unavailable.project_id = ""; unavailable.provider = ""; unavailable.provider_session_id = ""
        let refresh = try XCTUnwrap(state.begin(run: run))
        state.receive(.success(unavailable), ticket: refresh)
        XCTAssertEqual(state.page?.status, "unavailable")
        XCTAssertFalse(state.page?.source_eof ?? true)
        XCTAssertFalse(state.canAppend)
    }
    func testSlashHeavyPagesUseWireCompatiblePageAndRetentionBounds() throws {
        let run = try boundRun()
        var state = RuntimeHistoryState(); state.select(run.run_id)
        for n in 0..<5 {
            let fixture = try page(start: n * 50, count: 50, cursor: "slash-\(n)", text: String(repeating: "/", count: 8000))
            try fixture.validate(runID: run.run_id)
            let ticket = try XCTUnwrap(state.begin(run: run, append: n != 0))
            state.receive(.success(fixture), ticket: ticket)
            XCTAssertNil(state.error)
        }
        XCTAssertEqual(state.page?.entries.count, 250)
        XCTAssertEqual(state.page?.next_cursor, "slash-4")
        let ticket = try XCTUnwrap(state.begin(run: run, append: true))
        state.receive(.success(try page(start: 250, count: 50, cursor: "over-budget", text: String(repeating: "/", count: 8000))), ticket: ticket)
        XCTAssertEqual(state.page?.entries.count, 250)
        XCTAssertEqual(state.page?.next_cursor, "slash-4")
        XCTAssertTrue(state.limitReached)
    }

    func testObsoleteTicketPredicateRejectsSameRunAfterBindingReplacement() throws {
        let oldRun = try boundRun()
        var newRun = oldRun; newRun.provider_session_id = "replacement"
        var state = RuntimeHistoryState(); state.select(oldRun.run_id)
        let oldTicket = try XCTUnwrap(state.begin(run: oldRun))
        state.select(newRun.run_id)
        let newTicket = try XCTUnwrap(state.begin(run: newRun))
        XCTAssertFalse(state.isCurrent(oldTicket))
        XCTAssertTrue(state.isCurrent(newTicket))
        var replacement = try page(); replacement.provider_session_id = "replacement"
        state.receive(.success(replacement), ticket: newTicket)
        state.receive(.success(try page()), ticket: oldTicket)
        XCTAssertEqual(state.page?.provider_session_id, "replacement")
        XCTAssertNil(state.error)
    }
}

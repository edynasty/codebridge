import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

final class RuntimeInspectorNativeTests: XCTestCase {
    private func runs() throws -> RuntimeRunsPage {
        try JSONDecoder().decode(RuntimeRunsPage.self, from: Data(#"{"runtime_view_version":1,"server_time":"2026-10-16T00:00:00Z","runs":[{"run_id":"run-fixture","session_id":"session","project_id":"","provider":"fixture","model":"fixture","autonomy":"supervised","status":"completed","created_at":"2026-10-16T00:00:00Z","last_seq":2}],"has_more":false,"next_cursor":""}"#.utf8))
    }
    private func detail(after: Int) throws -> RuntimeInspectPage {
        let run: [String: Any] = ["run_id": "run-fixture", "session_id": "session", "project_id": "", "provider": "fixture",
            "model": "fixture", "autonomy": "supervised", "status": "completed", "created_at": "2026-10-16T00:00:00Z",
            "last_seq": 2, "task": "request\u{202e}\n<script>not markup</script>", "output": "persisted final",
            "output_bytes": 15, "output_truncated": true, "task_truncated": true,
            "started_at": "0001-01-01T00:00:00Z", "finished_at": "0001-01-01T00:00:00Z",
            "deadline": "0001-01-01T00:00:00Z"]
        let object: [String: Any] = ["runtime_view_version": 1, "server_time": "2026-10-16T00:00:00Z", "run": run,
            "events": [["seq": after + 1, "kind": "completed", "at": "2026-10-16T00:00:00Z", "channel": "fixture",
                        "payload": "https://invalid.example/never-open", "payload_truncated": true]],
            "raw": [["seq": after + 1, "available": after == 0, "text": after == 0 ? "raw\u{1b}data" : "", "truncated": after == 0]],
            "artifacts": [["artifact_id": "artifact-one", "kind": "output", "mime_type": "", "size_bytes": 12, "digest": "digest"]],
            "computer_sessions": [["computer_session_id": "computer-one", "run_id": "run-fixture", "state": "closed",
                                   "controller_kind": "none", "human_hold": true]],
            "artifacts_truncated": true, "computer_sessions_truncated": true, "next_seq": after + 1, "has_more": after == 0]
        return try JSONDecoder().decode(RuntimeInspectPage.self, from: JSONSerialization.data(withJSONObject: object))
    }

    @MainActor
    private func eventually(_ predicate: () -> Bool, file: StaticString = #filePath, line: UInt = #line) async throws {
        for _ in 0..<200 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("Native inspector did not reach expected state", file: file, line: line)
    }

    @MainActor
    func testRealWindowButtonsTabsAndPlainTextWithInjectedReads() async throws {
        _ = NSApplication.shared
        let page = try runs(), first = try detail(after: 0), second = try detail(after: 1)
        let controller = RuntimeInspectorController(fetchRuns: { _, _ in page }, fetchInspect: { _, after in after == 0 ? first : second })
        defer { controller.close() }
        XCTAssertNotNil(controller.window?.contentView)
        XCTAssertEqual(controller.tabs.tabViewItems.map(\.label), ["Conversation", "Activity", "Artifacts", "Computer", "Raw"])
        XCTAssertFalse(controller.moreRunsButton.isEnabled)
        XCTAssertFalse(controller.refreshDetailButton.isEnabled)
        controller.refreshRunsButton.performClick(nil)
        try await eventually { controller.state.listLoaded }
        XCTAssertEqual(controller.table.numberOfRows, 1)
        controller.table.selectRowIndexes(IndexSet(integer: 0), byExtendingSelection: false)
        try await eventually { controller.state.detail != nil }
        XCTAssertEqual(controller.state.selectedRunID, "run-fixture")
        XCTAssertTrue(controller.moreEventsButton.isEnabled)
        for text in controller.tabTexts.values {
            XCTAssertTrue(text.isSelectable)
            XCTAssertFalse(text.isEditable)
            XCTAssertFalse(text.isRichText)
            XCTAssertFalse(text.isAutomaticLinkDetectionEnabled)
        }
        let conversation = try XCTUnwrap(controller.tabTexts["Conversation"])
        XCTAssertTrue(conversation.string.contains("NOT a full intermediate/native conversation transcript"))
        XCTAssertTrue(conversation.string.contains("request\\u{202E}\\u{000A}<script>not markup</script>"))
        XCTAssertTrue(conversation.string.contains("Request truncated"))
        XCTAssertTrue(conversation.string.contains("displayed output truncated: true"))
        XCTAssertTrue(conversation.string.contains("Started: Not recorded"))
        XCTAssertTrue(conversation.string.contains("Finished: Not recorded"))
        XCTAssertTrue(conversation.string.contains("Deadline: Not recorded"))
        XCTAssertFalse(conversation.string.contains("0001-01-01"))
        XCTAssertTrue(controller.content(for: "Artifacts").contains("MIME type: Not recorded"))
        XCTAssertTrue(controller.content(for: "Artifacts").contains("metadata truncated"))
        XCTAssertTrue(controller.content(for: "Computer").contains("Human hold: true"))
        XCTAssertTrue(controller.content(for: "Computer").contains("metadata truncated"))
        XCTAssertTrue(controller.content(for: "Activity").contains("Payload truncated"))
        XCTAssertTrue(controller.content(for: "Raw").contains("raw\\u{001B}data"))
        XCTAssertTrue(controller.content(for: "Raw").contains("Retained sanitized provider metadata"))
        XCTAssertTrue(controller.content(for: "Raw").contains("message bodies/history are not retained here"))
        controller.tabs.selectTabViewItem(withIdentifier: "Raw")
        XCTAssertEqual(controller.tabs.selectedTabViewItem?.label, "Raw")
        controller.moreEventsButton.performClick(nil)
        try await eventually { controller.state.detail?.next_seq == 2 }
        XCTAssertEqual(controller.state.detail?.events.map(\.seq), [1, 2])
        XCTAssertFalse(controller.moreEventsButton.isEnabled)
        XCTAssertTrue(controller.content(for: "Raw").contains("Unavailable — record not retained"))
        XCTAssertTrue(controller.detailStatus.stringValue.contains("End of this snapshot"))
        let activity = try XCTUnwrap(controller.tabTexts["Activity"])
        let range = (activity.string as NSString).range(of: "https://invalid.example/never-open")
        XCTAssertNotEqual(range.location, NSNotFound)
        XCTAssertNil(activity.textStorage?.attribute(.link, at: range.location, effectiveRange: nil))
    }

    @MainActor
    func testDisconnectedIsNeverReportedAsSuccessfulEmpty() async throws {
        _ = NSApplication.shared
        let controller = RuntimeInspectorController(fetchRuns: { _, _ in throw RuntimeReadError.failed("isolated disconnected") },
                                                     fetchInspect: { _, _ in throw RuntimeReadError.failed("must not fetch") })
        defer { controller.close() }
        controller.refreshRuns()
        XCTAssertTrue(controller.listStatus.stringValue.contains("Loading Runs"))
        XCTAssertFalse(controller.refreshRunsButton.isEnabled)
        try await eventually { controller.state.listError != nil }
        XCTAssertTrue(controller.listStatus.stringValue.contains("isolated disconnected"))
        XCTAssertFalse(controller.listStatus.stringValue.contains("No Runs in this successful snapshot"))
        XCTAssertTrue(controller.refreshRunsButton.isEnabled)
        XCTAssertFalse(controller.moreRunsButton.isEnabled)
    }

    @MainActor
    func testOnlyNormalMenuContainsInspectorAndApprovalsRemain() throws {
        _ = NSApplication.shared
        let normal = MenuBarController(approvalsOnly: false)
        let restricted = MenuBarController(approvalsOnly: true)
        defer { normal.shutdown(); restricted.shutdown() }
        let normalMenu = try XCTUnwrap(normal.statusItem.menu)
        let restrictedMenu = try XCTUnwrap(restricted.statusItem.menu)
        XCTAssertTrue(normalMenu.items.contains { $0.title.contains("inspector") && $0.title.contains("read-only") && !$0.isHidden })
        XCTAssertFalse(restrictedMenu.items.contains { $0.title.contains("inspector") })
        XCTAssertTrue(normalMenu.items.contains { $0.title == "Approvals" })
        XCTAssertTrue(restrictedMenu.items.contains { $0.title == "Approvals" && !$0.isHidden })
    }
}

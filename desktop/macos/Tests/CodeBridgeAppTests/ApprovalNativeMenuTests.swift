import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

final class ApprovalNativeMenuTests: XCTestCase {
    @MainActor
    func testRealMenuSeparatesLoadingFailureAndEmpty() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(approvalsOnly: true)
        defer { controller.shutdown() }
        let menu = try XCTUnwrap(controller.statusItem.menu?.items.first(where: { $0.title == "Approvals" })?.submenu)
        controller.approvalView.beginRefresh()
        controller.rebuildApprovalsMenu()
        XCTAssertTrue(menu.items.contains(where: { $0.title.contains("Loading") }))
        controller.approvalView.receive(.failure(ApprovalManagementError.invalid("isolated daemon unavailable")))
        controller.rebuildApprovalsMenu()
        XCTAssertTrue(menu.items.contains(where: { $0.title.contains("isolated daemon unavailable") }))
        XCTAssertFalse(menu.items.contains(where: { $0.title.contains("No pending") }))
        let status = try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"approval_api_version":1,"server_time":"2026-10-15T00:00:00Z","once_ttl_seconds":300,"pending":[],"grants":[]}"#.utf8))
        controller.approvalView.receive(.success(status))
        controller.rebuildApprovalsMenu()
        XCTAssertTrue(menu.items.contains(where: { $0.title.contains("No pending") }))
        XCTAssertFalse(menu.items.contains(where: { $0.title.contains("unavailable") }))
    }

    @MainActor
    func testNativeMenuDisablesOnlyMatchingInFlightID() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(approvalsOnly: true)
        defer { controller.shutdown() }
        let status = try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"approval_api_version":1,"server_time":"2026-10-15T00:00:00Z","once_ttl_seconds":300,"pending":[{"approval_id":"first","verb":"browser.start","selector":"fixture","session_id":"session-full","summary":"request only","expires_at":"2026-10-15T00:10:00Z","request_channel":"local_ui","session_caller_class":"remote_ai","allowed_scopes":["once"]},{"approval_id":"second","verb":"browser.start","selector":"fixture","session_id":"session-full","summary":"request only","expires_at":"2026-10-15T00:10:00Z","request_channel":"local_ui","session_caller_class":"remote_ai","allowed_scopes":["once"]}],"grants":[]}"#.utf8))
        controller.approvalView.receive(.success(status))
        XCTAssertTrue(controller.approvalView.beginAction("first"))
        controller.rebuildApprovalsMenu()
        let menu = try XCTUnwrap(controller.statusItem.menu?.items.first(where: { $0.title == "Approvals" })?.submenu)
        let first = try XCTUnwrap(menu.items.first(where: { ($0.representedObject as? String) == "first" }))
        let second = try XCTUnwrap(menu.items.first(where: { ($0.representedObject as? String) == "second" }))
        XCTAssertFalse(first.isEnabled)
        XCTAssertTrue(second.isEnabled)
        XCTAssertFalse(controller.approvalView.beginAction("first"))
    }
    @MainActor
    func testConfirmationHasSelectableFullContextAndCancelDefault() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(approvalsOnly: true)
        defer { controller.shutdown() }
        let context = "Session: full-session-id\nSelector: " + String(repeating: "full-resource/", count: 300)
        let panel = controller.contextAlert(title: "Review approval", context: context, actions: ["Allow Once", "Deny"])
        XCTAssertEqual(panel.buttons.map(\.title), ["Cancel", "Allow Once", "Deny"])
        XCTAssertEqual(panel.buttons[0].keyEquivalent, "\r")
        XCTAssertTrue(panel.buttons.dropFirst().allSatisfy { $0.keyEquivalent.isEmpty })
        let scroll = try XCTUnwrap(panel.accessoryView as? NSScrollView)
        let text = try XCTUnwrap(scroll.documentView as? NSTextView)
        XCTAssertEqual(text.string, context)
        XCTAssertTrue(text.isSelectable)
        XCTAssertFalse(text.isEditable)
        XCTAssertTrue(scroll.hasVerticalScroller)
    }

    @MainActor
    func testNativeCancelControlClosesConfirmationWithoutDecision() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(approvalsOnly: true)
        defer { controller.shutdown() }
        let panel = controller.contextAlert(title: "Isolated native Cancel exercise", context: "No request or capability is executed.", actions: ["Allow Once", "Deny"])
        DispatchQueue.main.async { panel.buttons[0].performClick(nil) }
        XCTAssertEqual(panel.runModal(), .alertFirstButtonReturn)
    }
}

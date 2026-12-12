import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

final class ApprovalNativeMenuTests: XCTestCase {
    private func item(_ identifier: String, in menu: NSMenu?) -> NSMenuItem? {
        guard let menu else { return nil }
        for item in menu.items {
            if item.identifier?.rawValue == identifier { return item }
            if let nested = self.item(identifier, in: item.submenu) { return nested }
        }
        return nil
    }
    private func allItems(in menu: NSMenu) -> [NSMenuItem] {
        menu.items.flatMap { [$0] + ($0.submenu.map { allItems(in: $0) } ?? []) }
    }

    @MainActor
    func testRealMenuSeparatesLoadingFailureAndEmpty() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .approvalsOnly)
        defer { controller.shutdown() }
		let menu = try XCTUnwrap(controller.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "approval.menu" })?.submenu)
        controller.approvalView.beginRefresh()
        controller.rebuildApprovalsMenu()
        XCTAssertTrue(menu.items.contains(where: { $0.title == L10n.text("approval.loading", fallback: "Checking approvals…") }))
        controller.approvalView.receive(.failure(ApprovalManagementError.invalid("isolated daemon unavailable")))
        controller.rebuildApprovalsMenu()
        XCTAssertTrue(menu.items.contains(where: { $0.title == L10n.text("approval.error", fallback: "Approval status unavailable") }))
        XCTAssertFalse(menu.items.contains(where: { $0.title.contains("isolated daemon unavailable") }))
        let status = try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"approval_api_version":1,"server_time":"2026-10-15T00:00:00Z","once_ttl_seconds":300,"pending":[],"grants":[]}"#.utf8))
        controller.approvalView.receive(.success(status))
        controller.rebuildApprovalsMenu()
        let item = try XCTUnwrap(controller.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "approval.menu" }))
        XCTAssertEqual(item.title, L10n.text("menu.approvals.none", fallback: "No Pending Approvals"))
        XCTAssertNil(item.submenu)
    }

    @MainActor
    func testNativeMenuDisablesOnlyMatchingInFlightID() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .approvalsOnly)
        defer { controller.shutdown() }
        let status = try JSONDecoder().decode(ApprovalManagementStatus.self, from: Data(#"{"approval_api_version":1,"server_time":"2026-10-15T00:00:00Z","once_ttl_seconds":300,"pending":[{"approval_id":"first","verb":"browser.start","selector":"fixture","session_id":"session-full","summary":"request only","expires_at":"2026-10-15T00:10:00Z","request_channel":"local_ui","session_caller_class":"remote_ai","allowed_scopes":["once"]},{"approval_id":"second","verb":"browser.start","selector":"fixture","session_id":"session-full","summary":"request only","expires_at":"2026-10-15T00:10:00Z","request_channel":"local_ui","session_caller_class":"remote_ai","allowed_scopes":["once"]}],"grants":[]}"#.utf8))
        controller.approvalView.receive(.success(status))
        XCTAssertTrue(controller.approvalView.beginAction("first"))
        controller.rebuildApprovalsMenu()
		let menu = try XCTUnwrap(controller.statusItem.menu?.items.first(where: { $0.identifier?.rawValue == "approval.menu" })?.submenu)
        let first = try XCTUnwrap(menu.items.first(where: { ($0.representedObject as? String) == "first" }))
        let second = try XCTUnwrap(menu.items.first(where: { ($0.representedObject as? String) == "second" }))
        XCTAssertFalse(first.isEnabled)
        XCTAssertTrue(second.isEnabled)
        XCTAssertFalse(controller.approvalView.beginAction("first"))
    }
    @MainActor
    func testConfirmationHasSelectableFullContextAndCancelDefault() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .approvalsOnly)
        defer { controller.shutdown() }
        let context = "Session: full-session-id\nSelector: " + String(repeating: "full-resource/", count: 300)
        let panel = controller.contextAlert(title: "Review approval", context: context, actions: ["Allow Once", "Deny"])
        XCTAssertEqual(panel.buttons.map(\.title), [L10n.text("approval.cancel", fallback: "Cancel"), "Allow Once", "Deny"])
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
        let controller = MenuBarController(mode: .approvalsOnly)
        defer { controller.shutdown() }
        let panel = controller.contextAlert(title: "Isolated native Cancel exercise", context: "No request or capability is executed.", actions: ["Allow Once", "Deny"])
        DispatchQueue.main.async { panel.buttons[0].performClick(nil) }
        XCTAssertEqual(panel.runModal(), .alertFirstButtonReturn)
    }

    func testHumanReviewOutlivesListCacheButNotRequestDeadline() throws {
        let now = Date(timeIntervalSince1970: 1_792_022_400)
        let opened = ContinuousClock.now
        let clock = ApprovalReviewClock(serverTime: now, instant: opened)
        let approval = try JSONDecoder().decode(ManagedApproval.self, from: Data(#"{"approval_id":"review","verb":"browser.browse","selector":"exact-profile","session_id":"full-session","summary":"request only","expires_at":"2026-10-15T00:10:00Z","request_channel":"remote_human","session_caller_class":"remote_ai","allowed_scopes":["once"]}"#.utf8))
        for seconds in [30, 60, 120, 599] {
            XCTAssertTrue(approval.canDecide(at: clock.now(instant: opened.advanced(by: .seconds(seconds))), allow: true))
        }
        XCTAssertFalse(approval.canDecide(at: clock.now(instant: opened.advanced(by: .seconds(600))), allow: true))
        XCTAssertFalse(approval.canDecide(at: clock.now(instant: opened.advanced(by: .seconds(600))), allow: false))
        XCTAssertFalse(approval.canDecide(at: clock.now(instant: opened.advanced(by: .seconds(900))), allow: true))
    }

    func testOnceReviewStillExpiresAtItsOwnAdmissionDeadline() throws {
        let now = Date(timeIntervalSince1970: 1_792_022_400)
        let opened = ContinuousClock.now
        let clock = ApprovalReviewClock(serverTime: now, instant: opened)
        let grant = try JSONDecoder().decode(ManagedApprovalGrant.self, from: Data(#"{"grant_id":"grant-review","approval_id":"review","verb":"browser.browse","selector":"exact-profile","session_id":"full-session","scope":"once","request_channel":"remote_human","decision_channel":"local_ui","session_caller_class":"remote_ai","expires_at":"2026-10-15T00:05:00Z","state":"live"}"#.utf8))
        for seconds in [30, 60, 120, 299] {
            XCTAssertTrue(grant.canRevoke(at: clock.now(instant: opened.advanced(by: .seconds(seconds)))))
        }
        XCTAssertFalse(grant.canRevoke(at: clock.now(instant: opened.advanced(by: .seconds(300)))))
        XCTAssertFalse(grant.canRevoke(at: clock.now(instant: opened.advanced(by: .seconds(900)))))
    }

    @MainActor
    func testReusableGrantConfirmationOffersExactRevoke() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .runtimeOnly)
        defer { controller.shutdown() }
        let grant = try JSONDecoder().decode(ManagedApprovalGrant.self, from: Data(#"{"grant_id":"grant-session","approval_id":"approval-session","verb":"computer.observe","selector":"","session_id":"session-full","scope":"session","request_channel":"local_ui","decision_channel":"local_ui","session_caller_class":"remote_ai","expires_at":"2030-01-01T01:00:00Z","state":"live"}"#.utf8))
        XCTAssertTrue(grant.canRevoke(at: Date(timeIntervalSince1970: 1_792_022_400)))
        XCTAssertTrue(grant.context(now: Date(timeIntervalSince1970: 1_792_022_400)).contains("future admissions"))
    }

    @MainActor
    func testOpenConfirmationDisablesBothDecisionsAtActualDeadline() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .approvalsOnly)
        defer { controller.shutdown() }
        let panel = controller.contextAlert(title: "Isolated deadline exercise", context: "No capability execution", actions: ["Allow Once", "Deny"])
        var serverNow = Date(timeIntervalSince1970: 1_792_022_400)
        DispatchQueue.main.async { serverNow = serverNow.addingTimeInterval(600) }
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) {
            XCTAssertTrue(panel.buttons[0].isEnabled)
            XCTAssertFalse(panel.buttons[1].isEnabled)
            XCTAssertFalse(panel.buttons[2].isEnabled)
            panel.buttons[0].performClick(nil)
        }
        XCTAssertEqual(controller.runApprovalConfirmation(panel, expiresAt: "2026-10-15T00:10:00Z", serverNow: { serverNow }), .alertFirstButtonReturn)
    }

    @MainActor
    func testDeadlineUpdatesNeverEnableUnsupportedAllowScope() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .approvalsOnly)
        defer { controller.shutdown() }
        let panel = controller.contextAlert(title: "Isolated scope exercise", context: "Unsupported Once scope", actions: ["Allow Once", "Deny"])
        panel.buttons[1].isEnabled = false
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) {
            XCTAssertFalse(panel.buttons[1].isEnabled)
            XCTAssertTrue(panel.buttons[2].isEnabled)
            panel.buttons[0].performClick(nil)
        }
        XCTAssertEqual(controller.runApprovalConfirmation(panel, expiresAt: "2026-10-15T00:10:00Z", serverNow: { Date(timeIntervalSince1970: 1_792_022_400) }), .alertFirstButtonReturn)
    }
    @MainActor
    func testNativeFilesTrustIsVisibleOnlyWithRuntimeViews() throws {
        _ = NSApplication.shared
        let normal = MenuBarController(mode: .normal)
        let runtime = MenuBarController(mode: .runtimeOnly)
        let approvals = MenuBarController(mode: .approvalsOnly)
        defer {
            normal.shutdown()
            runtime.shutdown()
            approvals.shutdown()
        }
        let identifier = "nativeFiles.trust"
        XCTAssertNotNil(item(identifier, in: normal.statusItem.menu))
        XCTAssertNotNil(item(identifier, in: runtime.statusItem.menu))
        XCTAssertNil(item(identifier, in: approvals.statusItem.menu))
    }

    @MainActor
    func testRemoteBashUsesStandaloneShellAccessWithoutTrustedExecutionMenu() throws {
        _ = NSApplication.shared
        let normal = MenuBarController(mode: .normal)
        let runtime = MenuBarController(mode: .runtimeOnly)
        let approvals = MenuBarController(mode: .approvalsOnly)
        defer {
            normal.shutdown()
            runtime.shutdown()
            approvals.shutdown()
        }
        for controller in [normal, runtime] {
            let menu = try XCTUnwrap(controller.statusItem.menu)
            let shell = try XCTUnwrap(item("nativeShell.trust", in: menu))
            XCTAssertTrue(menu.items.contains(shell))
            XCTAssertEqual(allItems(in: menu).filter { $0.identifier?.rawValue == "nativeShell.trust" }.count, 1)
            XCTAssertNotNil(shell.action)
            XCTAssertTrue(shell.target === controller)
            XCTAssertNil(item("trustedExecution.open", in: menu))
            XCTAssertNotNil(item("nativeFiles.trust", in: menu))
        }
        XCTAssertNil(item("nativeShell.trust", in: approvals.statusItem.menu))
        XCTAssertNil(item("trustedExecution.open", in: approvals.statusItem.menu))
        XCTAssertNotNil(item("desktopAccess.open", in: normal.statusItem.menu))
        XCTAssertNil(item("desktopAccess.open", in: runtime.statusItem.menu))
        XCTAssertNil(item("desktopAccess.open", in: approvals.statusItem.menu))
        XCTAssertNil(item("nativeFiles.trust", in: approvals.statusItem.menu))
    }

    @MainActor
    func testConnectionTracksHostHealthWithoutShellOrPolicyConfiguration() throws {
        _ = NSApplication.shared
        var attempts = 0
        let controller = MenuBarController(mode: .approvalsOnly, checkConnection: {
            attempts += 1
            if attempts == 2 { throw CocoaError(.fileReadUnknown) }
        })
        defer { controller.shutdown() }
        let connection = try XCTUnwrap(item("connection.status", in: controller.statusItem.menu))
        XCTAssertEqual(connection.title, L10n.text("menu.connection.connecting", fallback: "Connecting…"))
        for expected in ["menu.connection.connected", "menu.connection.disconnected", "menu.connection.connected"] {
            controller.refreshConnection()
            let updated = XCTNSPredicateExpectation(predicate: NSPredicate { _, _ in
                connection.title == L10n.text(expected, fallback: "unavailable")
            }, object: nil)
            wait(for: [updated], timeout: 3)
            XCTAssertTrue(controller.statusItem.button?.toolTip?.contains(connection.title) == true)
        }
    }

    @MainActor
    func testNativeFilesTrustHistoryShowsExactRevocationAndScope() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .runtimeOnly)
        defer { controller.shutdown() }
        let grant = try JSONDecoder().decode(NativeFileTrustGrant.self, from: Data(#"{"grant_id":"nfg_history","caller_class":"remote_ai","principal_id":"tunnel:owner","principal_label":"Authenticated CodeBridge tunnel owner","roots":["/Users/owner/Project"],"actions":["list","read"],"broad":false,"created_at":"2026-10-18T00:00:00Z","revoked_at":"2026-10-18T01:00:00Z","revoke_reason":"signed_owner_app"}"#.utf8))
        let history = controller.nativeFileTrustHistory([grant])
        for expected in ["nfg_history", "REVOKED 2026-10-18T01:00:00Z", "signed_owner_app", "Authenticated CodeBridge tunnel owner", "list, read", "/Users/owner/Project"] {
            XCTAssertTrue(history.contains(expected), expected)
        }
    }

    @MainActor
    func testNativeShellTrustIsVisibleOnlyWithRuntimeViews() throws {
        _ = NSApplication.shared
        let normal = MenuBarController(mode: .normal)
        let runtime = MenuBarController(mode: .runtimeOnly)
        let approvals = MenuBarController(mode: .approvalsOnly)
        defer { normal.shutdown(); runtime.shutdown(); approvals.shutdown() }
        let identifier = "nativeShell.trust"
        XCTAssertNotNil(item(identifier, in: normal.statusItem.menu))
        XCTAssertNotNil(item(identifier, in: runtime.statusItem.menu))
        XCTAssertNil(item(identifier, in: approvals.statusItem.menu))
    }

    @MainActor
    func testNativeShellTrustHistoryShowsBroadScopeAndRevocation() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .runtimeOnly)
        defer { controller.shutdown() }
        let grant = try JSONDecoder().decode(NativeShellTrustGrant.self, from: Data(#"{"grant_id":"nsg_history","caller_class":"remote_ai","principal_id":"tunnel:owner","principal_label":"Authenticated CodeBridge tunnel owner","scope":"macos_user_identity","created_at":"2026-10-19T00:00:00Z","revoked_at":"2026-10-19T01:00:00Z","revoke_reason":"signed_owner_app"}"#.utf8))
        let history = controller.nativeShellTrustHistory([grant])
        for expected in ["nsg_history", "REVOKED 2026-10-19T01:00:00Z", "signed_owner_app", "full command execution", "cwd is not a sandbox"] {
            XCTAssertTrue(history.contains(expected), expected)
        }
    }

    @MainActor
    func testTokenStatsMenuCardIsVisibleOnlyWithRuntimeViewsAndRefreshes() throws {
        _ = NSApplication.shared
        let fetched = expectation(description: "tool stats fetched")
        let sampleStats = RuntimeToolCallStats(
            total_count: 12,
            ok_count: 11,
            error_count: 1,
            avg_duration_ms: 95,
            distinct_tools: ["read_batch", "bash"],
            total_args_tokens: 400,
            total_result_tokens: 9600,
            total_tokens: 10000,
            avg_tokens_per_call: 833,
            peak_call_tokens: 3200,
            last_call_tokens: 640
        )
        let normal = MenuBarController(mode: .normal, fetchToolStats: {
            fetched.fulfill()
            return sampleStats
        })
        let runtime = MenuBarController(mode: .runtimeOnly, fetchToolStats: { sampleStats })
        let approvals = MenuBarController(mode: .approvalsOnly, fetchToolStats: {
            XCTFail("approvalsOnly mode must never fetch runtime token stats")
            return sampleStats
        })
        defer { normal.shutdown(); runtime.shutdown(); approvals.shutdown() }

        let normalCard = try XCTUnwrap(item("runtime.tokenStats", in: normal.statusItem.menu))
        XCTAssertNotNil(normalCard.view)
        let runtimeCard = try XCTUnwrap(item("runtime.tokenStats", in: runtime.statusItem.menu))
        XCTAssertNotNil(runtimeCard.view)
        XCTAssertNil(item("runtime.tokenStats", in: approvals.statusItem.menu))

        approvals.refreshTokenStats(force: true)
        normal.refreshTokenStats(force: true)
        wait(for: [fetched], timeout: 3)
    }

}

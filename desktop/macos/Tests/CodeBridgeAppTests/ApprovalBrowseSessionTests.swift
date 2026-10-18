import AppKit
import XCTest
import CodeBridgeIPC
@testable import CodeBridgeApp

final class ApprovalBrowseSessionTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_792_022_400)

    private func approval(_ changes: [String: Any] = [:], selectorChanges: [String: Any] = [:]) throws -> ManagedApproval {
        var selector: [String: Any] = ["v": 1, "profile_id": "bpr_" + String(repeating: "a", count: 32), "site": "https://example.test:443"]
        selector.merge(selectorChanges) { _, new in new }
        var fields: [String: Any] = ["approval_id": "apr_isolated", "verb": "browser.browse", "selector": String(decoding: try JSONSerialization.data(withJSONObject: selector), as: UTF8.self), "session_id": "ses_isolated", "project_id": "prj_isolated", "summary": "Synthetic browse request only", "expires_at": "2026-10-15T00:10:00Z", "request_channel": "remote_human", "session_caller_class": "remote_ai", "allowed_scopes": ["once", "session"]]
        fields.merge(changes) { _, new in new }
        return try JSONDecoder().decode(ManagedApproval.self, from: JSONSerialization.data(withJSONObject: fields))
    }

    func testExactBrowseAllowsOnlyAuthoritativeSessionScope() throws {
        let value = try approval()
        XCTAssertTrue(value.canDecide(at: now, allow: true, scope: .session))
        XCTAssertTrue(value.canDecide(at: now, allow: true, scope: .once))
        XCTAssertFalse(value.canDecide(at: now, allow: true, scope: .project))
        XCTAssertFalse(value.canDecide(at: now, allow: true, scope: .always))
        let deadline = try XCTUnwrap(ApprovalDisplay.date(value.expires_at))
        XCTAssertFalse(value.canDecide(at: deadline, allow: true, scope: .session))
        XCTAssertTrue(value.canDecide(at: deadline.addingTimeInterval(-0.001), allow: true, scope: .session))
    }

	func testSessionChoiceCannotWidenChannelOrSelector() throws {
		for verb in ["secret.read", "cloud.upload"] {
			let value = try approval(["verb": verb, "allowed_scopes": ["once", "session"]])
			XCTAssertTrue(value.canDecide(at: now, allow: true, scope: .session), verb)
			XCTAssertFalse(value.canDecide(at: now, allow: true, scope: .always), verb)
		}
		// The Core default tier grants once/session for every gated verb; the
		// native session choice must not hide a legal one.
		for verb in ["agent.start", "filesystem.read", "filesystem.write", "computer.observe"] {
			let value = try approval(["verb": verb, "selector": "resource", "allowed_scopes": ["once", "session"]])
			XCTAssertTrue(value.canDecide(at: now, allow: true, scope: .session), verb)
			XCTAssertFalse(value.canDecide(at: now, allow: true, scope: .project), verb)
			XCTAssertFalse(value.canDecide(at: now, allow: true, scope: .always), verb)
		}
		let fieldCases: [[String: Any]] = [["allowed_scopes": ["once"]], ["request_channel": "unknown"], ["session_id": ""], ["selector": "*"]]
		for changes in fieldCases {
			XCTAssertFalse(try approval(changes).canDecide(at: now, allow: true, scope: .session))
		}
		let selectorCases: [[String: Any]] = [["profile_id": "*"], ["site": "https://*.test:443"], ["site": "https://example.test:443/path"], ["site": "https://user@example.test:443"], ["site": "https://example.test"], ["site": "https://example.test:443?x=1"], ["v": true], ["extra": "field"]]
		for changes in selectorCases {
			XCTAssertFalse(try approval(selectorChanges: changes).canDecide(at: now, allow: true, scope: .session))
		}
		XCTAssertTrue(try approval(["allowed_scopes": ["once"]]).canDecide(at: now, allow: false))
	}

	@MainActor
	func testNativeSessionChoiceIsExplicitAndDoesNotReplaceOnceOrDeny() throws {
		_ = NSApplication.shared
		let controller = MenuBarController(mode: .runtimeOnly)
		defer { controller.shutdown() }
		let panel = controller.approvalConfirmation(try approval(), now: now)
		XCTAssertEqual(panel.buttons.map(\.title), [L10n.text("approval.cancel", fallback: "Cancel"), L10n.text("approval.allow_once", fallback: "Allow Once"), L10n.text("approval.allow_session", fallback: "Allow for Session"), L10n.text("approval.deny", fallback: "Deny")])
		XCTAssertTrue(panel.buttons[0].isEnabled)
		XCTAssertEqual(panel.buttons[0].keyEquivalent, "\r")
		XCTAssertTrue(panel.buttons.dropFirst().allSatisfy { $0.keyEquivalent.isEmpty && $0.isEnabled })
		let unsupported = controller.approvalConfirmation(try approval(["verb": "secret.read", "allowed_scopes": ["once"]]), now: now)
		XCTAssertEqual(unsupported.buttons.map(\.title), [L10n.text("approval.cancel", fallback: "Cancel"), L10n.text("approval.allow_once", fallback: "Allow Once"), L10n.text("approval.deny", fallback: "Deny")])
		let expired = controller.approvalConfirmation(try approval(), now: now.addingTimeInterval(600))
		XCTAssertEqual(expired.buttons.map(\.title), [L10n.text("approval.cancel", fallback: "Cancel")])
	}

    @MainActor
	func testApprovalsOnlyCannotIssueAuthorityWithoutItsRetirementSurface() throws {
		_ = NSApplication.shared
		let controller = MenuBarController(mode: .approvalsOnly)
		defer { controller.shutdown() }
		let value = try approval(["allowed_scopes": ["once", "session", "always"]])
		let panel = controller.approvalConfirmation(value, now: now)
		XCTAssertEqual(panel.buttons.map(\.title), [L10n.text("approval.cancel", fallback: "Cancel"), L10n.text("approval.allow_once", fallback: "Allow Once"), L10n.text("approval.deny", fallback: "Deny")])
		XCTAssertNil(controller.approvalDecision(value, response: .init(rawValue: 1003), now: now, currentPending: [value]))
	}

    @MainActor
    func testNativeSelectionCreatesOnlyTheReviewedScopedDecision() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .runtimeOnly)
        defer { controller.shutdown() }
        let value = try approval()
		let panel = controller.approvalConfirmation(value, now: now)
		DispatchQueue.main.async { panel.buttons[2].performClick(nil) }
		let response = panel.runModal()
		XCTAssertEqual(controller.approvalDecision(value, response: response, now: now, currentPending: [value]),
					   ApprovalDecisionParams(approvalID: value.approval_id, decision: .allow, scope: .session))
		XCTAssertEqual(controller.approvalDecision(value, response: .alertSecondButtonReturn, now: now, currentPending: [value])?.scope, .once)
		XCTAssertEqual(controller.approvalDecision(value, response: .init(rawValue: 1003), now: now, currentPending: [value])?.decision, .deny)
		XCTAssertNil(controller.approvalDecision(value, response: .alertFirstButtonReturn, now: now, currentPending: [value]))
        XCTAssertNil(controller.approvalDecision(value, response: response, now: now, currentPending: []))
        var changed = value; changed.selector = "different-authority"
        XCTAssertNil(controller.approvalDecision(value, response: response, now: now, currentPending: [changed]))
        XCTAssertNil(controller.approvalDecision(value, response: response, now: now.addingTimeInterval(600), currentPending: [value]))
    }

    @MainActor
    func testOpenReviewExpiresAllAffirmativeScopesWithoutSendingAnything() throws {
        _ = NSApplication.shared
        let controller = MenuBarController(mode: .runtimeOnly)
        defer { controller.shutdown() }
        let value = try approval()
        let panel = controller.approvalConfirmation(value, now: now)
        let expired = now.addingTimeInterval(600)
        DispatchQueue.main.async {
            XCTAssertTrue(panel.buttons[0].isEnabled)
            XCTAssertTrue(panel.buttons.dropFirst().allSatisfy { !$0.isEnabled })
            panel.buttons[0].performClick(nil)
        }
        let response = controller.runApprovalConfirmation(panel, expiresAt: value.expires_at, serverNow: { expired })
        XCTAssertNil(controller.approvalDecision(value, response: response, now: expired, currentPending: [value]))
    }
}

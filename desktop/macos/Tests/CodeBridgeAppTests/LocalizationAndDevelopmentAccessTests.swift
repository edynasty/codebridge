import AppKit
import XCTest
@testable import CodeBridgeApp
@testable import CodeBridgeIPC

final class LocalizationAndDevelopmentAccessTests: XCTestCase {
    func testEnglishAndSimplifiedChineseCoreStrings() {
        XCTAssertEqual(L10n.text("menu.access.enabled", fallback: "fallback", language: "en"), "Full Development Access: On")
        XCTAssertEqual(L10n.text("menu.access.enabled", fallback: "fallback", language: "zh-Hans"), "完整开发权限：已开启")
        XCTAssertEqual(L10n.text("menu.approvals.none", fallback: "fallback", language: "zh-Hans"), "没有待处理审批")
        XCTAssertEqual(L10n.text("history.window.title", fallback: "fallback", language: "zh-Hans"), "运行记录")
        XCTAssertEqual(L10n.text("notification.approval.title", fallback: "fallback", language: "zh-Hans"), "有审批需要处理")
    }

    func testProductionLanguagePreferenceMatchesRegionSpecificSimplifiedChinese() {
        XCTAssertEqual(
            L10n.localizationIdentifier(preferredLanguages: ["zh-Hans-CN", "ko"], available: ["zh-Hans", "en"]),
            "zh-Hans"
        )
        XCTAssertEqual(L10n.text("menu.access.partial", fallback: "fallback", language: "zh-Hans-CN"), "开发权限需要处理…")
        XCTAssertEqual(
            L10n.localizationIdentifier(preferredLanguages: ["en-US"], available: ["zh-Hans", "en"]),
            "en"
        )
    }

    func testLocaleAwareDateHidesRawUTCFromPrimaryPresentation() {
        let raw = "2026-10-18T06:30:00Z"
        let english = L10n.date(raw, language: "en_US")
        let chinese = L10n.date(raw, language: "zh_CN")
        XCTAssertFalse(english.contains(raw))
        XCTAssertFalse(chinese.contains(raw))
        XCTAssertFalse(english.isEmpty)
        XCTAssertFalse(chinese.isEmpty)
    }

    func testDevelopmentAccessPresentationSeparatesPrimaryAndRawDetails() {
        let files = NativeFileTrustGrant(grant_id: "nfg_private", caller_class: "remote_ai", principal_id: "tunnel:owner-private", principal_label: "Authenticated endpoint", roots: ["/"], actions: ["edit", "list", "read", "write"], broad: true, created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        let shell = NativeShellTrustGrant(grant_id: "nsg_private", caller_class: "remote_ai", principal_id: "tunnel:owner-private", principal_label: "Authenticated endpoint", scope: "macos_user_identity", created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        let status = NativeDevelopmentAccessStatus(state: .enabled, principal_id: "tunnel:owner-private", principal_label: "Authenticated endpoint", files: files, shell: shell)
        let presentation = DevelopmentAccessPresentation.make(status: status)
        XCTAssertEqual(presentation.kind, .enabled)
        XCTAssertFalse(presentation.title.contains("nfg_"))
        XCTAssertFalse(presentation.title.contains("tunnel:"))
        XCTAssertTrue(presentation.rawDetails.contains("nfg_private"))
        XCTAssertTrue(presentation.rawDetails.contains("tunnel:owner-private"))
    }

    func testPartialAndFailureStatesAreNotShownAsEmpty() {
        let partial = NativeDevelopmentAccessStatus(state: .partial, principal_id: "tunnel:owner", principal_label: "Owner", files: nil,
            shell: NativeShellTrustGrant(grant_id: "nsg_1", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", scope: "macos_user_identity", created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil))
        XCTAssertEqual(DevelopmentAccessPresentation.make(status: partial).kind, .partial)
        let failed = DevelopmentAccessPresentation.make(status: nil, error: "connection refused")
        XCTAssertEqual(failed.kind, .failed)
        XCTAssertTrue(failed.rawDetails.contains("connection refused"))
    }

    @MainActor
    func testUnifiedWindowRequiresAcknowledgementThenUsesOneGrantAndOneRevokeAction() async throws {
        _ = NSApplication.shared
        let disabled = NativeDevelopmentAccessStatus(state: .disabled, principal_id: "tunnel:owner", principal_label: "Owner", files: nil, shell: nil)
        let files = NativeFileTrustGrant(grant_id: "nfg_enabled", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", roots: ["/"], actions: ["read", "list", "write", "edit"], broad: true, created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        let shell = NativeShellTrustGrant(grant_id: "nsg_enabled", caller_class: "remote_ai", principal_id: "tunnel:owner", principal_label: "Owner", scope: "macos_user_identity", created_at: "2026-10-18T00:00:00Z", revoked_at: nil, revoke_reason: nil)
        let enabled = NativeDevelopmentAccessStatus(state: .enabled, principal_id: "tunnel:owner", principal_label: "Owner", files: files, shell: shell)
        let calls = DevelopmentAccessCalls()
        let controller = DevelopmentAccessWindowController(fetch: { disabled }, grant: { confirm in
            calls.add("grant:\(confirm)"); return enabled
        }, revoke: {
            calls.add("revoke"); return disabled
        }, confirmRevoke: { true })
        defer { controller.close() }

        controller.present()
        try await eventually { controller.presentation.kind == .disabled }
        XCTAssertFalse(controller.spinner.isDisplayedWhenStopped)
        XCTAssertFalse(controller.primary.isEnabled)
        XCTAssertEqual(controller.primary.title, L10n.text("access.enable", fallback: "Enable Full Development Access"))
        controller.acknowledgement.performClick(nil)
        XCTAssertTrue(controller.primary.isEnabled)
        controller.primary.performClick(nil)
        try await eventually { controller.presentation.kind == .enabled }
        XCTAssertFalse(controller.spinner.isDisplayedWhenStopped)
        XCTAssertEqual(controller.primary.title, L10n.text("access.revoke", fallback: "Revoke Full Development Access"))
        XCTAssertEqual(calls.values, ["grant:true"])
        XCTAssertEqual(controller.current?.files?.principal_id, controller.current?.shell?.principal_id)
        controller.primary.performClick(nil)
        try await eventually { controller.presentation.kind == .disabled && calls.values.count == 2 }
        XCTAssertEqual(calls.values, ["grant:true", "revoke"])
    }

    @MainActor
    private func eventually(_ predicate: () -> Bool) async throws {
        for _ in 0..<300 {
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        XCTFail("development access UI did not settle")
    }
 }

private final class DevelopmentAccessCalls: @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String] = []
    var values: [String] { lock.lock(); defer { lock.unlock() }; return storage }
    func add(_ value: String) { lock.lock(); storage.append(value); lock.unlock() }
}

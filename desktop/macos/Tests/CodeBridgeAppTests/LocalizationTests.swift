import AppKit
import XCTest
@testable import CodeBridgeApp
@testable import CodeBridgeIPC

final class LocalizationTests: XCTestCase {
    func testEnglishAndSimplifiedChineseCoreStrings() {
        XCTAssertEqual(L10n.text("menu.trusted.on", fallback: "fallback", language: "en"), "Trusted Execution: On")
        XCTAssertEqual(L10n.text("menu.trusted.on", fallback: "fallback", language: "zh-Hans"), "可信执行：已开启")
        XCTAssertEqual(L10n.text("menu.approvals.none", fallback: "fallback", language: "zh-Hans"), "没有待处理审批")
        XCTAssertEqual(L10n.text("history.window.title", fallback: "fallback", language: "zh-Hans"), "运行记录")
        XCTAssertEqual(L10n.text("notification.approval.title", fallback: "fallback", language: "zh-Hans"), "有审批需要处理")
    }

    func testProductionLanguagePreferenceMatchesRegionSpecificSimplifiedChinese() {
        XCTAssertEqual(
            L10n.localizationIdentifier(preferredLanguages: ["zh-Hans-CN", "ko"], available: ["zh-Hans", "en"]),
            "zh-Hans"
        )
        XCTAssertEqual(L10n.text("trusted.revoke", fallback: "fallback", language: "zh-Hans-CN"), "紧急撤销")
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
}

import AppKit
import XCTest
@testable import CodeBridgeApp
@testable import CodeBridgeIPC

final class LocalizationTests: XCTestCase {

    func testProductionLanguagePreferenceMatchesRegionSpecificSimplifiedChinese() {
        XCTAssertEqual(
            L10n.localizationIdentifier(preferredLanguages: ["zh-Hans-CN", "ko"], available: ["zh-Hans", "en"]),
            "zh-Hans"
        )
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

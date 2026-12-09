import IOKit.pwr_mgt
import XCTest
@testable import CodeBridgeApp

final class UnattendedPowerManagerTests: XCTestCase {
    private func defaults() -> UserDefaults {
        UserDefaults()
    }

    func testBoundedWindowCreatesAndReleasesOneAssertion() {
        var createdTimeout: TimeInterval?
        var released: [IOPMAssertionID] = []
        let manager = UnattendedPowerManager(
            defaults: defaults(),
            powerSource: { .init(onACPower: true, batteryPercent: 80) },
            createAssertion: { timeout in createdTimeout = timeout; return .success(42) },
            releaseAssertion: { released.append($0) }
        )
        defer { manager.stop() }

        manager.configure(hours: 1, allowOnBattery: false)

        let active = manager.status()
        XCTAssertEqual(active.state, .active)
        XCTAssertEqual(active.requestedHours, 1)
        XCTAssertNotNil(active.expiresAt)
        XCTAssertGreaterThan(createdTimeout ?? 0, 3_500)
        XCTAssertLessThanOrEqual(createdTimeout ?? 0, 3_600)

        manager.disable()
        XCTAssertEqual(manager.status().state, .disabled)
        XCTAssertEqual(released, [42])
    }

    func testBatteryPolicyDoesNotCreateAssertionWithoutOptIn() {
        var createCount = 0
        let manager = UnattendedPowerManager(
            defaults: defaults(),
            powerSource: { .init(onACPower: false, batteryPercent: 82) },
            createAssertion: { _ in createCount += 1; return .success(43) },
            releaseAssertion: { _ in }
        )
        defer { manager.stop() }

        manager.configure(hours: 4, allowOnBattery: false)

        XCTAssertEqual(manager.status().state, .blockedOnBattery)
        XCTAssertEqual(createCount, 0)
    }

    func testLowBatteryOverridesBatteryOptIn() {
        var createCount = 0
        let manager = UnattendedPowerManager(
            defaults: defaults(),
            powerSource: { .init(onACPower: false, batteryPercent: 12) },
            createAssertion: { _ in createCount += 1; return .success(44) },
            releaseAssertion: { _ in }
        )
        defer { manager.stop() }

        manager.configure(hours: 8, allowOnBattery: true)

        XCTAssertEqual(manager.status().state, .blockedLowBattery)
        XCTAssertEqual(manager.status().batteryPercent, 12)
        XCTAssertEqual(createCount, 0)
    }
}

import XCTest
@testable import CodeBridgeApp

final class ComputerEngineEnvironmentTests: XCTestCase {
    func testEnvironmentDisplayChangeInvalidatesGeometryOnceWithoutReentry() {
        let engine = ComputerEngine(environmentProvider: { .available })
        let initialGeneration = engine.geometry.currentGeneration

        engine.applyEnvironmentTransition(.displayChange)

        XCTAssertEqual(engine.geometry.currentGeneration, initialGeneration + 1)
    }

    func testPhysicalGeometryChangeNotifiesOnce() {
        let geometry = ScreenGeometry()
        var notificationCount = 0
        geometry.setOnChange {
            notificationCount += 1
        }
        let initialGeneration = geometry.currentGeneration

        geometry.bump(reason: "test display reconfiguration")

        XCTAssertEqual(geometry.currentGeneration, initialGeneration + 1)
        XCTAssertEqual(notificationCount, 1)
    }
}

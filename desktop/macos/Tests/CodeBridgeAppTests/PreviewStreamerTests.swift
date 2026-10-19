import XCTest
@testable import CodeBridgeApp

final class PreviewStreamerTests: XCTestCase {
    func testLevel31ShapePreservesAspectWithinMacroblockLimit() {
        let shape = PreviewStreamer.level31Shape(logicalWidth: 1_800, logicalHeight: 1_169)

        XCTAssertEqual(shape.width, 960)
        XCTAssertEqual(shape.height, 622)
        XCTAssertLessThanOrEqual(((shape.width + 15) / 16) * ((shape.height + 15) / 16), 3_600)
        XCTAssertEqual(shape.width % 2, 0)
        XCTAssertEqual(shape.height % 2, 0)
    }

    func testLevel31ShapeKeepsCompliantAndSmallDisplays() {
        let hd = PreviewStreamer.level31Shape(logicalWidth: 1_280, logicalHeight: 720)
        XCTAssertEqual(hd.width, 960)
        XCTAssertEqual(hd.height, 540)
        let small = PreviewStreamer.level31Shape(logicalWidth: 800, logicalHeight: 600)
        XCTAssertEqual(small.width, 800)
        XCTAssertEqual(small.height, 600)
    }
}

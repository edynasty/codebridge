import XCTest
@testable import CodeBridgeApp

final class PreviewStreamerTests: XCTestCase {
    func testLevel31ShapePreservesAspectWithinMacroblockLimit() {
        let shape = PreviewStreamer.level31Shape(logicalWidth: 1_800, logicalHeight: 1_169)

        XCTAssertEqual(shape.width, 1_184)
        XCTAssertEqual(shape.height, 768)
        XCTAssertLessThanOrEqual(((shape.width + 15) / 16) * ((shape.height + 15) / 16), 3_600)
        XCTAssertEqual(shape.width % 2, 0)
        XCTAssertEqual(shape.height % 2, 0)
    }

    func testLevel31ShapeKeepsCompliantAndSmallDisplays() {
        let hd = PreviewStreamer.level31Shape(logicalWidth: 1_280, logicalHeight: 720)
        XCTAssertEqual(hd.width, 1_280)
        XCTAssertEqual(hd.height, 720)
        let small = PreviewStreamer.level31Shape(logicalWidth: 800, logicalHeight: 600)
        XCTAssertEqual(small.width, 800)
        XCTAssertEqual(small.height, 600)
    }

    func testCaptureHealthDistinguishesStartupNoFramesAndBlank() {
        let now = Date()
        XCTAssertEqual(PreviewStreamer.effectiveCaptureState(
            startedAt: now.addingTimeInterval(-1), lastCallbackAt: nil,
            reportedState: .starting, stopped: false, now: now
        ), .starting)
        XCTAssertEqual(PreviewStreamer.effectiveCaptureState(
            startedAt: now.addingTimeInterval(-4), lastCallbackAt: nil,
            reportedState: .starting, stopped: false, now: now
        ), .noFrames)
        XCTAssertEqual(PreviewStreamer.effectiveCaptureState(
            startedAt: now.addingTimeInterval(-10), lastCallbackAt: now,
            reportedState: .blank, stopped: false, now: now
        ), .blank)
        XCTAssertEqual(PreviewStreamer.effectiveCaptureState(
            startedAt: now.addingTimeInterval(-10), lastCallbackAt: now.addingTimeInterval(-4),
            reportedState: .idle, stopped: false, now: now
        ), .noFrames)
        XCTAssertEqual(PreviewStreamer.effectiveCaptureState(
            startedAt: now, lastCallbackAt: now,
            reportedState: .available, stopped: true, now: now
        ), .stopped)
    }
}

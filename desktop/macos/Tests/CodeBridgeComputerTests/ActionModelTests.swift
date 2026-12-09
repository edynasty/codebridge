import XCTest

@testable import CodeBridgeComputer

/// Phase 1 LOCAL engine: per-event validation model tests.
/// These are the pure invariant tests behind the injector's per-event
/// revalidation (RR10): stale frames, epoch/geometry changes, protected
/// surfaces, scope, focus and fail-closed unknowns.
final class ActionModelTests: XCTestCase {
    private func frame(
        epoch: Int = 1,
        generation: Int = 1,
        capturedAt: TimeInterval = Date().timeIntervalSince1970 - 1,
        origin: (Double, Double) = (0, 0),
        logical: (Double, Double) = (1000, 800)
    ) -> CitedFrame {
        CitedFrame(
            frameID: "f1",
            arbiterInstance: "arb-1",
            controllerEpoch: epoch,
            geometryGeneration: generation,
            capturedAt: capturedAt,
            imageWidth: 500,
            imageHeight: 400,
            displayLogicalWidth: logical.0,
            displayLogicalHeight: logical.1,
            displayOriginX: origin.0,
            displayOriginY: origin.1
        )
    }

    private func conditions(
        epoch: Int = 1,
        generation: Int = 1,
        app: String? = "com.example.app",
        frontmost: String? = "com.example.app",
        focused: String? = "com.example.app",
        inputAvailable: Bool = true,
        environmentAvailable: Bool = true
    ) -> PreEventConditions {
        PreEventConditions(
            arbiterInstance: "arb-1",
            controllerEpoch: epoch,
            geometryGeneration: generation,
            appUnderPointer: app,
            frontmostApp: frontmost,
            focusedApp: focused,
            secureInputEnabled: false,
            inputAvailable: inputAvailable,
            environmentAvailable: environmentAvailable
        )
    }

    private var now: TimeInterval { Date().timeIntervalSince1970 }

    func testValidMovePassesAndMapsToGlobal() {
        let f = frame()
        let c = conditions()
        XCTAssertNil(ActionValidator.validateBatchPrerequisites(frame: f, conditions: c, now: now, maxFrameAge: 30))
        let (point, rejection) = ActionValidator.validatePointerEvent(
            action: .move(x: 250, y: 200), frame: f, conditions: c, selectors: ["*"]
        )
        XCTAssertNil(rejection)
        // image (250,200) of 500x400 -> logical (500,400) with origin (0,0)
        XCTAssertEqual(point.x, 500, accuracy: 0.001)
        XCTAssertEqual(point.y, 400, accuracy: 0.001)
    }

    func testFrameStampBindsDownscaledImageCoordinatesToDisplay() {
        let stamp = FrameStamp(
            frameID: "f-downscaled",
            arbiterInstance: "arb-1",
            controllerEpoch: 1,
            geometryGeneration: 1,
            capturedAt: now,
            imageWidth: 1_600,
            imageHeight: 900
        )
        let cited = stamp.citedFrame(
            displayLogicalWidth: 3_200,
            displayLogicalHeight: 1_800,
            displayOriginX: 100,
            displayOriginY: 50
        )
        guard let point = cited?.globalPoint(imageX: 800, imageY: 450, live: conditions()) else {
            return XCTFail("frame dimensions did not produce a cited coordinate space")
        }
        XCTAssertEqual(point.x, 1_700, accuracy: 0.001)
        XCTAssertEqual(point.y, 950, accuracy: 0.001)
    }

    func testStaleEpochRefused() {
        let rejection = ActionValidator.validateBatchPrerequisites(
            frame: frame(epoch: 1), conditions: conditions(epoch: 2), now: now, maxFrameAge: 30
        )
        XCTAssertEqual(rejection?.reason, .controllerChanged)
    }

    func testGeometryChangeRefused() {
        let rejection = ActionValidator.validateBatchPrerequisites(
            frame: frame(generation: 1), conditions: conditions(generation: 2), now: now, maxFrameAge: 30
        )
        XCTAssertEqual(rejection?.reason, .geometryChanged)
    }

    func testExpiredFrameRefused() {
        let old = Date().timeIntervalSince1970 - 60
        let rejection = ActionValidator.validateBatchPrerequisites(
            frame: frame(capturedAt: old), conditions: conditions(), now: now, maxFrameAge: 30
        )
        XCTAssertEqual(rejection?.reason, .frameExpired)
    }

    func testFutureDatedFrameRefused() {
        let future = Date().timeIntervalSince1970 + 5
        let rejection = ActionValidator.validateBatchPrerequisites(
            frame: frame(capturedAt: future), conditions: conditions(), now: now, maxFrameAge: 30
        )
        XCTAssertEqual(rejection?.reason, .staleFrame)
    }

    func testArbiterRestartRefused() {
        var f = frame()
        f = CitedFrame(
            frameID: f.frameID, arbiterInstance: "arb-other", controllerEpoch: f.controllerEpoch,
            geometryGeneration: f.geometryGeneration, capturedAt: f.capturedAt,
            imageWidth: f.imageWidth, imageHeight: f.imageHeight,
            displayLogicalWidth: f.displayLogicalWidth, displayLogicalHeight: f.displayLogicalHeight,
            displayOriginX: f.displayOriginX, displayOriginY: f.displayOriginY
        )
        let rejection = ActionValidator.validateBatchPrerequisites(frame: f, conditions: conditions(), now: now, maxFrameAge: 30)
        XCTAssertEqual(rejection?.reason, .staleFrame)
    }

    func testProtectedSurfaceRefused() {
        for bundle in ["com.codebridge.app", "com.apple.SecurityAgent", "com.apple.systempreferences", "com.apple.keychainaccess"] {
            let (_, rejection) = ActionValidator.validatePointerEvent(
                action: .move(x: 1, y: 1), frame: frame(), conditions: conditions(app: bundle), selectors: ["*"]
            )
            XCTAssertEqual(rejection?.reason, .protectedSurface, "bundle \(bundle) must be protected")
        }
    }

    func testUnknownPointerTargetFailsClosed() {
        let (_, rejection) = ActionValidator.validatePointerEvent(
            action: .move(x: 1, y: 1), frame: frame(), conditions: conditions(app: nil), selectors: ["*"]
        )
        XCTAssertEqual(rejection?.reason, .outOfScope)
    }

    func testScopeSelectorEnforced() {
        // Exact match passes.
        XCTAssertNil(ActionValidator.validateKeyboardEvent(conditions: conditions(focused: "com.example.app"), selectors: ["com.example.app"]))
        // Mismatch refused.
        XCTAssertEqual(
            ActionValidator.validateKeyboardEvent(conditions: conditions(focused: "com.other.app"), selectors: ["com.example.app"])?.reason,
            .outOfScope
        )
        // Wildcard prefix passes.
        XCTAssertNil(ActionValidator.validateKeyboardEvent(conditions: conditions(focused: "com.example.other"), selectors: ["com.example.*"]))
        // Empty bundle fails closed.
        XCTAssertEqual(
            ActionValidator.validateKeyboardEvent(conditions: conditions(focused: ""), selectors: ["*"])?.reason,
            .focusChanged
        )
        // Focus unknown fails closed.
        XCTAssertEqual(
            ActionValidator.validateKeyboardEvent(conditions: conditions(frontmost: nil, focused: nil), selectors: ["*"])?.reason,
            .focusChanged
        )
    }

    func testEnvironmentAndInputAvailabilityFailClosed() {
        XCTAssertEqual(
            ActionValidator.validateBatchPrerequisites(frame: frame(), conditions: conditions(environmentAvailable: false), now: now, maxFrameAge: 30)?.reason,
            .environmentUnsafe
        )
        XCTAssertEqual(
            ActionValidator.validateBatchPrerequisites(frame: frame(), conditions: conditions(inputAvailable: false), now: now, maxFrameAge: 30)?.reason,
            .inputUnavailable
        )
    }

    func testKeyboardProtectedSurfaceRefused() {
        XCTAssertEqual(
            ActionValidator.validateKeyboardEvent(conditions: conditions(focused: "com.apple.loginwindow"), selectors: ["*"])?.reason,
            .protectedSurface
        )
    }

    func testDragMapsFromPoint() {
        let (_, rejection) = ActionValidator.validatePointerEvent(
            action: .drag(fromX: 100, fromY: 100, toX: 200, toY: 200, button: .left),
            frame: frame(), conditions: conditions(), selectors: ["*"]
        )
        XCTAssertNil(rejection)
    }

    // MARK: - Off-display bounds (RR10)

    /// A live move citing a valid frame with image coordinates far beyond the
    /// frame dimensions maps outside every display. The OS hit-test still
    /// resolves a plausible app there and a wildcard selector matches it, so
    /// the mapped-point bounds check is what must refuse it.
    func testOffDisplayMoveRefusedEvenWithWildcardScopeAndPlausibleApp() {
        let (point, rejection) = ActionValidator.validatePointerEvent(
            action: .move(x: 99999, y: 99999),
            frame: frame(),
            conditions: conditions(app: nil),
            selectors: ["*"],
            appUnderPointerProvider: { _ in "com.example.app" }
        )
        XCTAssertEqual(rejection?.reason, .outOfScope)
        XCTAssertEqual(rejection?.detail, "mapped point lies outside the target display")
        // The rejection still reports the (off-display) mapped point.
        XCTAssertEqual(point.x, 199_998, accuracy: 0.001)
        XCTAssertEqual(point.y, 199_998, accuracy: 0.001)
    }

    func testOffDisplayClickAndScrollRefused() {
        for action in [
            EngineAction.click(x: 5000, y: 10, button: .left),
            .doubleClick(x: 10, y: 5000, button: .left),
            .scroll(x: 99999, y: 99999, deltaX: 0, deltaY: -3),
        ] {
            let (_, rejection) = ActionValidator.validatePointerEvent(
                action: action, frame: frame(), conditions: conditions(app: nil), selectors: ["*"],
                appUnderPointerProvider: { _ in "com.example.app" }
            )
            XCTAssertEqual(rejection?.reason, .outOfScope, "\(action.kindName) off-display must be refused")
        }
    }

    func testDragOffDisplayRefusedForStartAndEnd() {
        // Off-display start point.
        let (_, startRejection) = ActionValidator.validatePointerEvent(
            action: .drag(fromX: 99999, fromY: 99999, toX: 10, toY: 10, button: .left),
            frame: frame(), conditions: conditions(app: nil), selectors: ["*"],
            appUnderPointerProvider: { _ in "com.example.app" }
        )
        XCTAssertEqual(startRejection?.reason, .outOfScope)
        XCTAssertEqual(startRejection?.detail, "mapped point lies outside the target display")
        // In-bounds start, off-display drop.
        let (_, endRejection) = ActionValidator.validatePointerEvent(
            action: .drag(fromX: 100, fromY: 100, toX: 99999, toY: 200, button: .left),
            frame: frame(), conditions: conditions(app: nil), selectors: ["*"],
            appUnderPointerProvider: { _ in "com.example.app" }
        )
        XCTAssertEqual(endRejection?.reason, .outOfScope)
        XCTAssertEqual(endRejection?.detail, "drag end point lies outside the target display")
    }

    /// The display rectangle is half-open `[origin, origin + size)`: the image
    /// coordinate equal to the image width/height maps to `origin + size` (the
    /// next display's first pixel or off every display) and is refused; the
    /// last pixel strictly inside is accepted.
    func testDisplayEdgePixelIsExclusive() {
        // imageWidth == 500, imageHeight == 400, logical 1000x800 at (0,0).
        let (_, edgeX) = ActionValidator.validatePointerEvent(
            action: .move(x: 500, y: 200), frame: frame(), conditions: conditions(), selectors: ["*"]
        )
        XCTAssertEqual(edgeX?.reason, .outOfScope, "imageX == imageWidth maps to origin+width and is out")
        let (_, edgeY) = ActionValidator.validatePointerEvent(
            action: .move(x: 250, y: 400), frame: frame(), conditions: conditions(), selectors: ["*"]
        )
        XCTAssertEqual(edgeY?.reason, .outOfScope, "imageY == imageHeight maps to origin+height and is out")
        let (point, inside) = ActionValidator.validatePointerEvent(
            action: .move(x: 499.5, y: 399.5), frame: frame(), conditions: conditions(), selectors: ["*"]
        )
        XCTAssertNil(inside)
        XCTAssertEqual(point.x, 999, accuracy: 0.001)
        XCTAssertEqual(point.y, 799, accuracy: 0.001)
    }

    /// Bounds are the cited frame's live origin, so an origin-carrying display
    /// refuses points that map below/left of it.
    func testBoundsRespectDisplayOrigin() {
        let f = frame(origin: (100, 50))
        let (point, ok) = ActionValidator.validatePointerEvent(
            action: .move(x: 0, y: 0), frame: f, conditions: conditions(), selectors: ["*"]
        )
        XCTAssertNil(ok)
        XCTAssertEqual(point.x, 100, accuracy: 0.001)
        XCTAssertEqual(point.y, 50, accuracy: 0.001)
        let (_, below) = ActionValidator.validatePointerEvent(
            action: .move(x: -1, y: 200), frame: f, conditions: conditions(), selectors: ["*"]
        )
        XCTAssertEqual(below?.reason, .outOfScope)
    }

    func testInBoundsPointStillAcceptedWithLiveHitTest() {
        let (point, rejection) = ActionValidator.validatePointerEvent(
            action: .move(x: 250, y: 200), frame: frame(), conditions: conditions(app: nil),
            selectors: ["*"], appUnderPointerProvider: { _ in "com.example.app" }
        )
        XCTAssertNil(rejection)
        XCTAssertEqual(point.x, 500, accuracy: 0.001)
        XCTAssertEqual(point.y, 400, accuracy: 0.001)
    }

    func testCodeBridgePrefixAlwaysProtected() {
        XCTAssertTrue(ProtectedSurfaces.isProtected(bundleID: "com.codebridge.anything"))
        XCTAssertTrue(ProtectedSurfaces.isProtected(bundleID: nil))
        XCTAssertFalse(ProtectedSurfaces.isProtected(bundleID: "com.example.app"))
    }
}

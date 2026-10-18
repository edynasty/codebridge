import XCTest
@testable import CodeBridgeApp

/// Live regression for the M2 defect where TapMonitor attached its mach-port
/// source to a dispatch queue thread that never ran its run loop: the tap
/// never delivered, so non-self input never preempted. The test installs a
/// real listen-only tap and posts one unmarked event from this process; the
/// monitor must observe and classify it as non-self and preempt.
///
/// Requires Input Monitoring (the test process's context has it in the
/// development environment; without it the test records a skip-equivalent
/// failure it can still distinguish from a delivery failure).
final class TapMonitorDeliveryTests: XCTestCase {
    func testTapDeliversAndPreemptsOnUnmarkedInput() {
        guard CGPreflightListenEventAccess() else {
            // Fail closed but distinguishably: the environment cannot run the
            // tap at all, which is itself the engine's `inputUnavailable`
            // behavior, not a delivery regression.
            return XCTFail("Input Monitoring not available to the test process")
        }
        let preempted = DispatchSemaphore(value: 0)
        var reason: String?
        let monitor = TapMonitor(
            markerProvider: { 0x4342_4D41_524B }, // engine marker; unmarked events are foreign
            onPreempt: { cause in
                reason = cause
                preempted.signal()
            },
            onDisabled: {}
        )
        XCTAssertTrue(monitor.start(), "tap creation and preflight must succeed")
        defer { monitor.stop() }

        // One unmarked event from a foreign process is the strongest test,
        // but an unmarked same-process event also classifies as non-self
        // (self requires the engine marker); posting from the test process
        // exercises the same delivery path.
        let source = CGEventSource(stateID: .combinedSessionState)
        let point = CGEvent(source: nil)?.location ?? CGPoint(x: 10, y: 10)
        let event = CGEvent(
            mouseEventSource: source, mouseType: .mouseMoved,
            mouseCursorPosition: point, mouseButton: .left
        )
        // No marker: sourceUserData stays 0 -> unknown origin -> non-self.
        event?.post(tap: .cghidEventTap)

        XCTAssertEqual(
            preempted.wait(timeout: DispatchTime.now() + .seconds(5)), .success,
            "the tap must deliver the unmarked event and preempt (run loop not running would time out)"
        )
        XCTAssertEqual(monitor.state, .verifiedRunning, "delivery proof must flip the state")
        XCTAssertNotNil(reason)
    }
}

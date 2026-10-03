import CodeBridgeComputerSpike
import CoreGraphics
import Foundation

/// Acceptance-only self-synthetic injector (debug/acceptance path, never remote-callable).
///
/// Sends harmless marker-carrying mouseMoved events at the current cursor position with a
/// ±1px round trip. Never clicks, drags, scrolls, or posts key events.
enum SelfSyntheticInjector {
    struct Result: Codable {
        let posted: Int
        let markerEchoed: Bool
        let error: String?
    }

    static func injectRoundTrips(count: Int) -> Result {
        let marker = SelfInputMarker()
        let source = CGEventSource(stateID: .combinedSessionState)
        guard let source else {
            return Result(posted: 0, markerEchoed: false, error: "CGEventSource unavailable")
        }
        guard let location = CGEvent(source: nil)?.location else {
            return Result(posted: 0, markerEchoed: false, error: "no current cursor location")
        }
        var posted = 0
        var markerEchoed = false
        for i in 0..<max(1, count) {
            let dx: CGFloat = i % 2 == 0 ? 1 : -1
            guard let event = CGEvent(
                mouseEventSource: source,
                mouseType: .mouseMoved,
                mouseCursorPosition: CGPoint(x: location.x + dx, y: location.y),
                mouseButton: .left
            ) else { continue }
            event.setIntegerValueField(.eventSourceUserData, value: marker.value)
            if !markerEchoed {
                markerEchoed = event.getIntegerValueField(.eventSourceUserData) == marker.value
            }
            event.post(tap: .cghidEventTap)
            posted += 1
        }
        return Result(posted: posted, markerEchoed: markerEchoed, error: nil)
    }
}

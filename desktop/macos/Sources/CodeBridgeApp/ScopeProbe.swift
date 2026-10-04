import AppKit
import ApplicationServices
import CoreGraphics
import Foundation

/// Live scope probing immediately before every injected event (per-event
/// revalidation, architecture §11.5 check 5; RR10).
///
/// All APIs are public: NSWorkspace frontmost, AXUIElementCopyElementAtPosition
/// hit-test, AXFocusedApplication. Every unknown result fails closed (nil)
/// and the ActionValidator turns that into a refusal.
enum ScopeProbe {
    /// Bundle id of the application under the global point, or nil when it
    /// cannot be determined (fail closed).
    static func appUnderPointer(globalPoint: CGPoint) -> String? {
        let systemWide = AXUIElementCreateSystemWide()
        var element: AXUIElement?
        let status = AXUIElementCopyElementAtPosition(systemWide, Float(globalPoint.x), Float(globalPoint.y), &element)
        guard status == .success, let axElement = element else { return nil }
        var pid: pid_t = 0
        guard AXUIElementGetPid(axElement, &pid) == .success, pid > 0 else { return nil }
        return bundleID(of: pid)
    }

    /// Bundle id of the frontmost application, or nil.
    static func frontmostApp() -> String? {
        guard let app = NSWorkspace.shared.frontmostApplication else { return nil }
        return app.bundleIdentifier
    }

    /// Bundle id of the AX-focused application, or nil when AX cannot
    /// establish it (fail closed).
    static func focusedApp() -> String? {
        let systemWide = AXUIElementCreateSystemWide()
        var value: CFTypeRef?
        let status = AXUIElementCopyAttributeValue(systemWide, "AXFocusedApplication" as CFString, &value)
        guard status == .success, let value else { return nil }
        guard CFGetTypeID(value) == AXUIElementGetTypeID() else { return nil }
        let app = unsafeBitCast(value, to: AXUIElement.self)
        var pid: pid_t = 0
        guard AXUIElementGetPid(app, &pid) == .success, pid > 0 else { return nil }
        return bundleID(of: pid)
    }

    private static func bundleID(of pid: pid_t) -> String? {
        guard let runningApp = NSRunningApplication(processIdentifier: pid) else { return nil }
        return runningApp.bundleIdentifier
    }
}

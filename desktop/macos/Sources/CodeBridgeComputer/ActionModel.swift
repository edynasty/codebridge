import CoreGraphics
import Foundation

/// Phase 1 LOCAL Computer engine: per-event action validation model.
///
/// Pure, testable decision logic for the serialized injector. This module never
/// posts input, captures pixels, installs a tap or reads the OS; the engine in
/// CodeBridgeApp feeds it live observations immediately before every posted
/// event (architecture §11.5 checks 1-5, repeated per event, single
/// serialized injector).
///
/// Coordinate model: actions arrive in the image space of the cited frame.
/// `FrameGeometry` maps image points -> display logical points -> global
/// CoreGraphics points; the mapping is recomputed from the live display
/// configuration at validation time, never cached across events.

/// Live conditions observed immediately before one injected event.
public struct PreEventConditions: Equatable, Sendable {
    public var arbiterInstance: String
    public var controllerEpoch: Int
    public var geometryGeneration: Int
    /// Global point the event would land on (already mapped from image space
    /// against the CURRENT display geometry).
    public var globalPoint: CGPoint?
    /// Bundle id of the application under the pointer (hit-tested at the
    /// global point). nil = unknown -> fail closed.
    public var appUnderPointer: String?
    /// Bundle id of the frontmost application. nil = unknown -> fail closed
    /// for keyboard actions.
    public var frontmostApp: String?
    /// Bundle id of the AX-focused application, when determinable.
    public var focusedApp: String?
    public var secureInputEnabled: Bool
    public var inputAvailable: Bool
    public var environmentAvailable: Bool

    public init(
        arbiterInstance: String,
        controllerEpoch: Int,
        geometryGeneration: Int,
        globalPoint: CGPoint? = nil,
        appUnderPointer: String? = nil,
        frontmostApp: String? = nil,
        focusedApp: String? = nil,
        secureInputEnabled: Bool = false,
        inputAvailable: Bool = false,
        environmentAvailable: Bool = false
    ) {
        self.arbiterInstance = arbiterInstance
        self.controllerEpoch = controllerEpoch
        self.geometryGeneration = geometryGeneration
        self.globalPoint = globalPoint
        self.appUnderPointer = appUnderPointer
        self.frontmostApp = frontmostApp
        self.focusedApp = focusedApp
        self.secureInputEnabled = secureInputEnabled
        self.inputAvailable = inputAvailable
        self.environmentAvailable = environmentAvailable
    }
}

/// The frame an action batch cites, in image space.
public struct CitedFrame: Equatable, Sendable {
    public var frameID: String
    public var arbiterInstance: String
    public var controllerEpoch: Int
    public var geometryGeneration: Int
    public var capturedAt: TimeInterval
    public var imageWidth: Double
    public var imageHeight: Double
    public var displayLogicalWidth: Double
    public var displayLogicalHeight: Double
    public var displayOriginX: Double
    public var displayOriginY: Double

    public init(
        frameID: String,
        arbiterInstance: String,
        controllerEpoch: Int,
        geometryGeneration: Int,
        capturedAt: TimeInterval,
        imageWidth: Double,
        imageHeight: Double,
        displayLogicalWidth: Double,
        displayLogicalHeight: Double,
        displayOriginX: Double,
        displayOriginY: Double
    ) {
        self.frameID = frameID
        self.arbiterInstance = arbiterInstance
        self.controllerEpoch = controllerEpoch
        self.geometryGeneration = geometryGeneration
        self.capturedAt = capturedAt
        self.imageWidth = imageWidth
        self.imageHeight = imageHeight
        self.displayLogicalWidth = displayLogicalWidth
        self.displayLogicalHeight = displayLogicalHeight
        self.displayOriginX = displayOriginX
        self.displayOriginY = displayOriginY
    }

    /// Maps an image-space point of this frame to global coordinates against
    /// the CURRENT geometry carried by the live conditions.
    public func globalPoint(imageX: Double, imageY: Double, live: PreEventConditions) -> CGPoint? {
        // The live geometry (logical size + origin) is re-read per event; the
        // cited frame only contributes the image -> logical scale.
        guard imageWidth > 0, imageHeight > 0, displayLogicalWidth > 0, displayLogicalHeight > 0 else {
            return nil
        }
        let logicalX = displayOriginX + (imageX / imageWidth) * displayLogicalWidth
        let logicalY = displayOriginY + (imageY / imageHeight) * displayLogicalHeight
        return CGPoint(x: logicalX, y: logicalY)
    }
}

public extension FrameStamp {
    /// Binds the exact model-facing image dimensions recorded for this frame
    /// to the display geometry used for input validation.
    func citedFrame(
        displayLogicalWidth: Double,
        displayLogicalHeight: Double,
        displayOriginX: Double,
        displayOriginY: Double
    ) -> CitedFrame? {
        guard imageWidth > 0, imageHeight > 0,
              displayLogicalWidth > 0, displayLogicalHeight > 0 else { return nil }
        return CitedFrame(
            frameID: frameID,
            arbiterInstance: arbiterInstance,
            controllerEpoch: controllerEpoch,
            geometryGeneration: geometryGeneration,
            capturedAt: capturedAt,
            imageWidth: imageWidth,
            imageHeight: imageHeight,
            displayLogicalWidth: displayLogicalWidth,
            displayLogicalHeight: displayLogicalHeight,
            displayOriginX: displayOriginX,
            displayOriginY: displayOriginY
        )
    }
}

/// One normalized engine action (image-space coordinates).
public enum EngineAction: Equatable, Sendable {
    case move(x: Double, y: Double)
    case click(x: Double, y: Double, button: EngineMouseButton)
    case doubleClick(x: Double, y: Double, button: EngineMouseButton)
    case drag(fromX: Double, fromY: Double, toX: Double, toY: Double, button: EngineMouseButton)
    case scroll(x: Double, y: Double, deltaX: Int, deltaY: Int)
    case typeText(String)
    case keypress(keys: [String])
    case wait(durationMS: Int)

    public var kindName: String {
        switch self {
        case .move: return "move"
        case .click: return "click"
        case .doubleClick: return "double_click"
        case .drag: return "drag"
        case .scroll: return "scroll"
        case .typeText: return "type"
        case .keypress: return "keypress"
        case .wait: return "wait"
        }
    }

    /// Whether this action changes pointer position (needs hit-test scope).
    public var isPointerAction: Bool {
        switch self {
        case .move, .click, .doubleClick, .drag, .scroll: return true
        default: return false
        }
    }

    /// Whether this action sends keys (needs focus scope).
    public var isKeyboardAction: Bool {
        switch self {
        case .typeText, .keypress: return true
        default: return false
        }
    }
}

public enum EngineMouseButton: String, Equatable, Sendable {
    case left
    case right
    case middle
}

/// Stable refusal reasons (mirrored on the daemon side as Host IPC error
/// data.reason; see internal/hostipc/computerops.go).
public enum ActionRefusal: String, Equatable, Sendable {
    case staleFrame = "stale_frame"
    case frameExpired = "frame_expired"
    case controllerChanged = "controller_changed"
    case geometryChanged = "geometry_changed"
    case notActive = "not_active"
    case humanHold = "human_hold"
    case outOfScope = "out_of_scope"
    case protectedSurface = "protected_surface"
    case focusChanged = "focus_changed"
    case inputUnavailable = "input_unavailable"
    case environmentUnsafe = "environment_unsafe"
    case invalidParams = "invalid_params"
    case displayUnavailable = "display_unavailable"
}

/// Why one action was refused.
public struct ActionRejection: Equatable, Sendable {
    public let reason: ActionRefusal
    public let detail: String

    public init(_ reason: ActionRefusal, _ detail: String = "") {
        self.reason = reason
        self.detail = detail
    }
}

/// Protected-surface policy: the narrowest reliable rule from public APIs.
/// Input is denied to CodeBridge's own surfaces and to known OS security
/// surfaces by bundle id. An unknown bundle id is NOT itself a refusal for
/// pointer scope when the app selector is "*" — the selector decides scope;
/// this list decides protection. Both must pass.
public enum ProtectedSurfaces {
    /// Bundle ids where model input is never allowed. Narrow, public-API
    /// justified: TCC authorization surfaces, authentication agents, keychain
    /// and CodeBridge itself (an agent must never approve its own permission
    /// by clicking).
    public static let deniedBundleIDs: Set<String> = [
        "com.codebridge.app",
        "com.codebridge.daemon",
        "com.apple.systempreferences",
        "com.apple.preferences.security",
        "com.apple.SecurityAgent",
        "com.apple.security-agent",
        "com.apple.lockoutagent",
        "com.apple.keychainaccess",
        "com.apple.loginwindow",
        "com.apple.ScreenSaverEngine",
        "com.apple.ScreenLock",
        "com.apple.DragUI",
    ]

    public static func isProtected(bundleID: String?) -> Bool {
        guard let bundleID, !bundleID.isEmpty else { return true }
        return deniedBundleIDs.contains(bundleID) || bundleID.hasPrefix("com.codebridge.")
    }
}

/// App-scope policy: does the target app match the granted selectors?
/// An empty selector list or ["*"] allows every non-protected app.
public enum AppScope {
    public static func matches(bundleID: String?, selectors: [String]) -> Bool {
        guard let bundleID, !bundleID.isEmpty else { return false }
        if selectors.isEmpty || selectors.contains("*") { return true }
        for selector in selectors where !selector.isEmpty {
            if selector == bundleID { return true }
            if selector.hasSuffix("*"), bundleID.hasPrefix(selector.dropLast()) { return true }
        }
        return false
    }
}

/// The per-event validator. All checks run immediately before every posted
/// event; a change mid-batch aborts the remainder.
public enum ActionValidator {
    /// Baseline batch checks (1-4): session/controller/epoch/geometry/age.
    public static func validateBatchPrerequisites(
        frame: CitedFrame,
        conditions: PreEventConditions,
        now: TimeInterval,
        maxFrameAge: TimeInterval
    ) -> ActionRejection? {
        guard conditions.environmentAvailable else {
            return ActionRejection(.environmentUnsafe, "host environment does not permit input")
        }
        guard conditions.inputAvailable else {
            return ActionRejection(.inputUnavailable, "input path unavailable (monitor, permission or secure input)")
        }
        guard !conditions.secureInputEnabled else {
            return ActionRejection(.inputUnavailable, "secure input is active")
        }
        guard frame.arbiterInstance == conditions.arbiterInstance else {
            return ActionRejection(.staleFrame, "frame is from a different arbiter instance")
        }
        guard frame.controllerEpoch == conditions.controllerEpoch else {
            return ActionRejection(.controllerChanged, "controller epoch advanced since the frame")
        }
        guard frame.geometryGeneration == conditions.geometryGeneration else {
            return ActionRejection(.geometryChanged, "display geometry changed since the frame")
        }
        let age = now - frame.capturedAt
        guard age >= 0 else {
            return ActionRejection(.staleFrame, "frame capture time is in the future")
        }
        guard age <= maxFrameAge else {
            return ActionRejection(.frameExpired, "frame age \(Int(age))s exceeds bound \(Int(maxFrameAge))s")
        }
        return nil
    }

    /// Is the mapped global point inside the target display's live geometry?
    ///
    /// The display rectangle is half-open: `[originX, originX + logicalWidth)`
    /// and `[originY, originY + logicalHeight)`. The extreme edge pixel is
    /// therefore OUT: an image coordinate equal to the frame's image size maps
    /// to `origin + size`, which is the next display's first pixel or off every
    /// display, never a pixel of the cited display itself.
    ///
    /// This is the authoritative off-display gate: `CitedFrame.globalPoint`
    /// only scales image -> logical, it does not clamp, so image coordinates
    /// beyond the frame dimensions (or any stale/foreign geometry) can map
    /// outside every display.
    static func isWithinDisplayBounds(_ global: CGPoint, frame: CitedFrame) -> Bool {
        let maxX = frame.displayOriginX + frame.displayLogicalWidth
        let maxY = frame.displayOriginY + frame.displayLogicalHeight
        return global.x >= frame.displayOriginX && global.x < maxX
            && global.y >= frame.displayOriginY && global.y < maxY
    }

    /// Per-pointer-event checks (5): live hit-test against the CURRENT
    /// global point, protected surfaces and scope.
    public static func validatePointerEvent(
        action: EngineAction,
        frame: CitedFrame,
        conditions: PreEventConditions,
        selectors: [String],
        appUnderPointerProvider: (CGPoint) -> String? = { _ in nil }
    ) -> (globalPoint: CGPoint, rejection: ActionRejection?) {
        // Recompute the mapping from the live geometry in the conditions.
        let point: CGPoint?
        switch action {
        case .move(let x, let y), .click(let x, let y, _), .doubleClick(let x, let y, _), .scroll(let x, let y, _, _):
            point = frame.globalPoint(imageX: x, imageY: y, live: conditions)
        case .drag(let fromX, let fromY, _, _, _):
            point = frame.globalPoint(imageX: fromX, imageY: fromY, live: conditions)
        default:
            point = nil
        }
        guard let global = point else {
            return (CGPoint.zero, ActionRejection(.invalidParams, "pointer action without resolvable coordinates"))
        }
        // Off-display gate: the mapping is not clamped, so image coordinates
        // beyond the frame dimensions map outside the target display. The OS
        // hit-test still resolves *some* app at such a point and a wildcard
        // selector matches it, which is exactly how an off-display move was
        // accepted and moved the real cursor outside every display.
        guard isWithinDisplayBounds(global, frame: frame) else {
            return (global, ActionRejection(.outOfScope, "mapped point lies outside the target display"))
        }
        // A drag injects a second point (the drop). The engine derives it from
        // the same image -> global mapping, so the end point must clear the
        // same bounds check (same defect class as the start point).
        if case .drag(_, _, let toX, let toY, _) = action {
            guard let end = frame.globalPoint(imageX: toX, imageY: toY, live: conditions),
                  isWithinDisplayBounds(end, frame: frame) else {
                return (global, ActionRejection(.outOfScope, "drag end point lies outside the target display"))
            }
        }
        // The live hit-test runs here (not from a stale conditions snapshot):
        // the mapped point is known only now. The provider probes the OS; when
        // it resolves nothing the action fails closed (unknown scope).
        let appUnder = conditions.appUnderPointer ?? appUnderPointerProvider(global) ?? ""
        guard !appUnder.isEmpty else {
            return (global, ActionRejection(.outOfScope, "no application under the pointer (unknown fails closed)"))
        }
        guard !ProtectedSurfaces.isProtected(bundleID: appUnder) else {
            return (global, ActionRejection(.protectedSurface, "pointer target \(appUnder) is a protected surface"))
        }
        guard AppScope.matches(bundleID: appUnder, selectors: selectors) else {
            return (global, ActionRejection(.outOfScope, "app \(appUnder) is outside the granted scope"))
        }
        return (global, nil)
    }

    /// Per-key-event checks (5): live focus must still be the authorized
    /// target and inside scope, never a protected surface.
    public static func validateKeyboardEvent(
        conditions: PreEventConditions,
        selectors: [String]
    ) -> ActionRejection? {
        // The focused application is the authority for keys; frontmost is the
        // public fallback when AX focus cannot be read. Both unknown fails
        // closed.
        let focus = conditions.focusedApp ?? conditions.frontmostApp
        guard let focus, !focus.isEmpty else {
            return ActionRejection(.focusChanged, "keyboard focus cannot be established (unknown fails closed)")
        }
        guard !ProtectedSurfaces.isProtected(bundleID: focus) else {
            return ActionRejection(.protectedSurface, "focused app \(focus) is a protected surface")
        }
        guard AppScope.matches(bundleID: focus, selectors: selectors) else {
            return ActionRejection(.outOfScope, "focused app \(focus) is outside the granted scope")
        }
        return nil
    }
}

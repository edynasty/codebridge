import AppKit
import CoreGraphics
import Foundation

/// Production display geometry observation.
///
/// One coherent source of display topology: enumeration, logical bounds and
/// scale for each display, plus a monotonically advancing
/// `geometryGeneration` driven by the public reconfiguration callback
/// (CGDisplayRegisterReconfigurationCallback) and by sleep/lock transitions
/// (the environment observer bumps it on systemSleep/screenLock so stale
/// frames cannot survive a wake, architecture §11.9).
final class ScreenGeometry {
    struct DisplayInfo {
        let displayID: CGDirectDisplayID
        let isMain: Bool
        let logicalWidth: Double
        let logicalHeight: Double
        let originX: Double
        let originY: Double
        let scaleFactor: Double
    }

    private(set) var generation: Int64 = 1
    private let lock = NSLock()
    private var callbackRegistered = false
    private var onChange: (() -> Void)?

    /// Installs the reconfiguration sink. The engine suspends sessions and
    /// invalidates frames when the display topology changes (a frame planned
    /// against the old arrangement can never authorize input afterwards).
    func setOnChange(_ handler: (() -> Void)?) {
        lock.lock()
        onChange = handler
        lock.unlock()
    }

    init() {
        registerCallback()
    }

    deinit {
        if callbackRegistered {
            // The callback is unregistered with the token; since the token
            // equals self's pointer it stays valid through deinit.
            let opaque = UnsafeMutableRawPointer(Unmanaged.passUnretained(self).toOpaque())
            CGDisplayRemoveReconfigurationCallback({ display, flags, userInfo in
                _ = display; _ = flags
                if let userInfo {
                    let geometry = Unmanaged<ScreenGeometry>.fromOpaque(userInfo).takeUnretainedValue()
                    geometry.bump()
                }
            }, opaque)
        }
    }

    /// Enumerates the current display topology (global logical coordinates).
    func displays() -> [DisplayInfo] {
        var ids = [CGDirectDisplayID](repeating: 0, count: 16)
        var count: UInt32 = 0
        guard CGGetActiveDisplayList(16, &ids, &count) == .success else { return [] }
        var out: [DisplayInfo] = []
        for id in ids.prefix(Int(count)) {
            let bounds = CGDisplayBounds(id)
            let scale = scaleFactor(of: id)
            out.append(DisplayInfo(
                displayID: id,
                isMain: CGDisplayIsMain(id) != 0,
                logicalWidth: Double(bounds.width),
                logicalHeight: Double(bounds.height),
                originX: Double(bounds.minX),
                originY: Double(bounds.minY),
                scaleFactor: scale
            ))
        }
        return out
    }

    /// Geometry for one display id, or the main display.
    func geometry(for displayID: CGDirectDisplayID) -> DisplayInfo? {
        displays().first { $0.displayID == displayID } ?? displays().first { $0.isMain }
    }

    /// Current cursor position in global coordinates (public API: the
    /// synthesized current-event source location).
    static func cursorGlobalPosition() -> CGPoint {
        if let source = CGEventSource(stateID: .combinedSessionState) {
            let position = CGEvent(source: nil)?.location ?? .zero
            _ = source
            return position
        }
        return .zero
    }

    /// Advances the geometry generation. Physical display callbacks notify the
    /// engine after advancing. Environment transitions already originate in
    /// the engine, so they suppress that notification to avoid re-entry.
    func bump(reason: String = "", notifyChange: Bool = true) {
        lock.lock()
        generation += 1
        let handler = notifyChange ? onChange : nil
        lock.unlock()
        FileHandle.standardError.write(Data("CodeBridge engine: geometry generation advanced\(reason.isEmpty ? "" : " (\(reason))")\n".utf8))
        handler?()
    }

    var currentGeneration: Int64 {
        lock.lock()
        defer { lock.unlock() }
        return generation
    }

    private func registerCallback() {
        let opaque = UnsafeMutableRawPointer(Unmanaged.passUnretained(self).toOpaque())
        let status = CGDisplayRegisterReconfigurationCallback({ _, _, userInfo in
            guard let userInfo else { return }
            let geometry = Unmanaged<ScreenGeometry>.fromOpaque(userInfo).takeUnretainedValue()
            geometry.bump(reason: "display reconfiguration")
        }, opaque)
        callbackRegistered = status == .success
    }

    private func scaleFactor(of displayID: CGDirectDisplayID) -> Double {
        let mode = CGDisplayCopyDisplayMode(displayID)
        guard let mode else { return 1 }
        let pixelWidth = Double(mode.pixelWidth)
        let logicalWidth = Double(mode.width)
        guard logicalWidth > 0 else { return 1 }
        return pixelWidth / logicalWidth
    }
}

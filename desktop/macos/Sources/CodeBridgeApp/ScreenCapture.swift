import AppKit
import CoreGraphics
import Foundation
import ScreenCaptureKit

/// Production still-frame capture via ScreenCaptureKit.
///
/// Reuses the mechanism proven by the Phase 0 probe (real SCK capture) as a
/// production module: SCShareableContent -> SCContentFilter ->
/// SCScreenshotManager.captureImage. No pixels are persisted; the frame
/// stays in memory only. CodeBridge's own windows are excluded from capture
/// (architecture §11.7) by filtering on this process's window ids.
enum ScreenCapture {
    struct CapturedFrame {
        let image: CGImage
        let pngData: Data
        let width: Int
        let height: Int
    }

    enum CaptureError: Error, CustomStringConvertible {
        case denied
        case noDisplay
        case failed(String)
        case timeout

        var description: String {
            switch self {
            case .denied: return "screen recording permission denied or not determinable"
            case .noDisplay: return "no display available"
            case .failed(let message): return "capture failed: \(message)"
            case .timeout: return "capture timed out"
            }
        }
    }

    /// Captures one still frame of `display`. `preflightGranted` short-circuits
    /// with `.denied` before any SCK call when the passive preflight says the
    /// grant is absent (fail closed, never prompt).
    static func captureStill(
        display: SCDisplay,
        excludingWindows windowIDs: [CGWindowID],
        timeout: TimeInterval = 10
    ) throws -> CapturedFrame {
        guard CGPreflightScreenCaptureAccess() else {
            throw CaptureError.denied
        }
        let contentResult = runAsync(timeout: timeout + 5) {
            try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        }
        guard case .success(let content) = contentResult else {
            throw CaptureError.denied
        }
        let ownWindows = content.windows.filter { window in
            windowIDMatchesOwnProcess(window)
        }.map(\.windowID)
        let excluded = Set(ownWindows).union(windowIDs)
        let windowsToExclude = content.windows.filter { excluded.contains($0.windowID) }
        let filter = SCContentFilter(display: display, excludingWindows: windowsToExclude)
        let configuration = SCStreamConfiguration()
        configuration.width = display.width
        configuration.height = display.height
        configuration.showsCursor = false
        guard #available(macOS 14.0, *) else {
            throw CaptureError.failed("SCScreenshotManager requires macOS 14")
        }
        let captureResult = runAsync(timeout: timeout) {
            try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: configuration)
        }
        switch captureResult {
        case .success(let image):
            guard let png = toPNG(image) else {
                throw CaptureError.failed("frame encoding failed")
            }
            return CapturedFrame(image: image, pngData: png, width: image.width, height: image.height)
        case .failure(let error):
            throw CaptureError.failed("\(error)")
        case .timedOut:
            throw CaptureError.timeout
        }
    }

    /// Resolves one display for a target id ("main" or a numeric id).
    static func resolveDisplay(targetID: String, timeout: TimeInterval = 10) throws -> (display: SCDisplay, content: SCShareableContent) {
        guard CGPreflightScreenCaptureAccess() else {
            throw CaptureError.denied
        }
        let result = runAsync(timeout: timeout) {
            try await SCShareableContent.excludingDesktopWindows(false, onScreenWindowsOnly: true)
        }
        guard case .success(let content) = result, !content.displays.isEmpty else {
            throw CaptureError.noDisplay
        }
        if targetID == "main" || targetID.isEmpty {
            // "Main" comes from CoreGraphics, not SCDisplay (no isMain on
            // this SDK); fall back to the first display.
            let main = content.displays.first { CGDisplayIsMain($0.displayID) != 0 } ?? content.displays.first
            guard let main else {
                throw CaptureError.noDisplay
            }
            return (main, content)
        }
        if let id = UInt32(targetID), let match = content.displays.first(where: { $0.displayID == id }) {
            return (match, content)
        }
        throw CaptureError.noDisplay
    }

    private static func windowIDMatchesOwnProcess(_ window: SCWindow) -> Bool {
        window.owningApplication?.processID == ProcessInfo.processInfo.processIdentifier
    }

    private static func toPNG(_ image: CGImage) -> Data? {
        let rep = NSBitmapImageRep(cgImage: image)
        return rep.representation(using: .png, properties: [:])
    }

    /// Bounded async bridge (the probe-proven pattern: Task.detached +
    /// semaphore, so a blocking caller never pins a cooperative-pool thread).
    private enum AsyncOutcome<T> {
        case success(T)
        case failure(Error)
        case timedOut
    }

    private static func runAsync<T: Sendable>(timeout: TimeInterval, _ work: @escaping @Sendable () async throws -> T) -> AsyncOutcome<T> {
        let box = LockedBox<AsyncOutcome<T>>()
        let semaphore = DispatchSemaphore(value: 0)
        Task.detached {
            do {
                box.store(.success(try await work()))
            } catch {
                box.store(.failure(error))
            }
            semaphore.signal()
        }
        if semaphore.wait(timeout: .now() + timeout) == .timedOut {
            return .timedOut
        }
        return box.loadIfSet() ?? .timedOut
    }
}

/// Minimal lock box for the async bridge.
final class LockedBox<T> {
    private var value: T?
    private let lock = NSLock()

    init() {}

    func store(_ newValue: T) {
        lock.lock()
        value = newValue
        lock.unlock()
    }

    func loadIfSet() -> T? {
        lock.lock()
        defer { lock.unlock() }
        return value
    }
}

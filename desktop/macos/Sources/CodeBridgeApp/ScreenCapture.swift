import AppKit
import CoreGraphics
import CoreImage
import CoreMedia
import CoreVideo
import Foundation
import ScreenCaptureKit

/// Production still-frame capture via ScreenCaptureKit.
///
/// A one-shot `SCStream` is used instead of the screenshot convenience API so
/// every result carries `SCFrameStatus`. Only a new complete/started IOSurface
/// is accepted; blank, suspended, stopped and timeout results never become a
/// model-visible frame. Pixels remain memory-only and CodeBridge windows are
/// excluded by the content filter.
enum ScreenCapture {
    static let maxImageDimension = 2_048
    static let maxImageBytes = 4 * 1_024 * 1_024

    struct CapturedFrame {
        let data: Data
        let mimeType: String
        let width: Int
        let height: Int
    }

    enum CaptureError: Error, CustomStringConvertible {
        case denied
        case noDisplay
        case blank
        case unavailable(String)
        case failed(String)
        case timeout

        var description: String {
            switch self {
            case .denied: return "screen recording permission denied or not determinable"
            case .noDisplay: return "no display available"
            case .blank: return "ScreenCaptureKit reported a blank display frame"
            case .unavailable(let state): return "ScreenCaptureKit capture unavailable: \(state)"
            case .failed(let message): return "capture failed: \(message)"
            case .timeout: return "capture timed out before a fresh complete frame"
            }
        }
    }

    /// Captures one status-validated still frame of `display`. The passive
    /// preflight fails closed and never prompts. Idle callbacks are ignored
    /// until a fresh frame arrives or the bounded timeout expires.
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
        let ownWindows = content.windows.filter(windowIDMatchesOwnProcess).map(\.windowID)
        let excluded = Set(ownWindows).union(windowIDs)
        let windowsToExclude = content.windows.filter { excluded.contains($0.windowID) }
        let filter = SCContentFilter(display: display, excludingWindows: windowsToExclude)
        let configuration = SCStreamConfiguration()
        let bounded = boundedDimensions(width: display.width, height: display.height)
        configuration.width = bounded.width
        configuration.height = bounded.height
        configuration.queueDepth = 1
        configuration.showsCursor = false

        let receiver = OneShotCaptureOutput()
        let callbackQueue = DispatchQueue(label: "com.codebridge.app.still-capture")
        let stream = SCStream(filter: filter, configuration: configuration, delegate: nil)
        do {
            try stream.addStreamOutput(receiver, type: .screen, sampleHandlerQueue: callbackQueue)
        } catch {
            throw CaptureError.failed("output registration failed: \(error)")
        }

        let started = DispatchSemaphore(value: 0)
        let startError = LockedBox<Error>()
        stream.startCapture { error in
            if let error { startError.store(error) }
            started.signal()
        }
        guard started.wait(timeout: .now() + min(timeout, 5)) == .success else {
            stop(stream: stream, output: receiver)
            throw CaptureError.timeout
        }
        if let error = startError.loadIfSet() {
            stop(stream: stream, output: receiver)
            throw CaptureError.failed("stream start failed: \(error)")
        }

        let outcome = receiver.wait(timeout: timeout)
        stop(stream: stream, output: receiver)
        switch outcome {
        case .frame(let image):
            guard let encoded = encodeImage(image) else {
                throw CaptureError.failed("frame encoding failed or exceeded the \(maxImageBytes)-byte limit")
            }
            return CapturedFrame(data: encoded.data, mimeType: encoded.mimeType, width: image.width, height: image.height)
        case .blank:
            throw CaptureError.blank
        case .unavailable(let state):
            throw CaptureError.unavailable(state)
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

    private static func boundedDimensions(width: Int, height: Int) -> (width: Int, height: Int) {
        guard width > 0, height > 0 else { return (1, 1) }
        let longest = max(width, height)
        guard longest > maxImageDimension else { return (width, height) }
        let ratio = Double(maxImageDimension) / Double(longest)
        return (max(1, Int(Double(width) * ratio)), max(1, Int(Double(height) * ratio)))
    }

    /// Encodes a desktop observation frame for remote tunnel transmission.
    /// Prefers high-quality JPEG (0.82 -> 0.68 -> 0.50) which shrinks Retina UI
    /// frames from ~1.5 MB PNG to ~150-280 KB (~6x faster over remote tunnels)
    /// while preserving crisp legibility; falls back to PNG only if JPEG fails.
    static func encodeImage(_ image: CGImage) -> (data: Data, mimeType: String)? {
        let rep = NSBitmapImageRep(cgImage: image)
        for quality in [0.82, 0.68, 0.50] {
            if let jpeg = rep.representation(
                using: .jpeg,
                properties: [.compressionFactor: quality]
            ), jpeg.count <= maxImageBytes {
                return (jpeg, "image/jpeg")
            }
        }
        if let png = rep.representation(using: .png, properties: [:]), png.count <= maxImageBytes {
            return (png, "image/png")
        }
        return nil
    }

    private static func stop(stream: SCStream, output: SCStreamOutput) {
        let stopped = DispatchSemaphore(value: 0)
        stream.stopCapture { _ in stopped.signal() }
        _ = stopped.wait(timeout: .now() + 2)
        try? stream.removeStreamOutput(output, type: .screen)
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
        let task = Task.detached {
            defer { semaphore.signal() }
            do {
                let value = try await work()
                guard !Task.isCancelled else { return }
                box.store(.success(value))
            } catch {
                guard !Task.isCancelled else { return }
                box.store(.failure(error))
            }
        }
        if semaphore.wait(timeout: .now() + timeout) == .timedOut {
            task.cancel()
            return .timedOut
        }
        return box.loadIfSet() ?? .timedOut
    }
}

private final class OneShotCaptureOutput: NSObject, SCStreamOutput {
    enum Outcome {
        case frame(CGImage)
        case blank
        case unavailable(String)
        case timedOut
    }

    private let queue = DispatchQueue(label: "com.codebridge.app.still-capture-state")
    private let semaphore = DispatchSemaphore(value: 0)
    private let context = CIContext(options: [.cacheIntermediates: false])
    private var outcome: Outcome?

    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen,
              let attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
              let rawStatus = attachments.first?[.status] as? Int,
              let status = SCFrameStatus(rawValue: rawStatus) else {
            finish(.unavailable("missing_frame_status"))
            return
        }
        switch status {
        case .idle:
            return
        case .blank:
            finish(.blank)
        case .suspended:
            finish(.unavailable("suspended"))
        case .stopped:
            finish(.unavailable("stopped"))
        case .complete, .started:
            guard let pixelBuffer = CMSampleBufferGetImageBuffer(sampleBuffer) else {
                finish(.unavailable("frame_without_pixel_buffer"))
                return
            }
            let width = CVPixelBufferGetWidth(pixelBuffer)
            let height = CVPixelBufferGetHeight(pixelBuffer)
            let image = CIImage(cvPixelBuffer: pixelBuffer)
            guard let cgImage = context.createCGImage(image, from: CGRect(x: 0, y: 0, width: width, height: height)) else {
                finish(.unavailable("pixel_conversion_failed"))
                return
            }
            finish(.frame(cgImage))
        @unknown default:
            finish(.unavailable("unknown_frame_status_\(rawStatus)"))
        }
    }

    func wait(timeout: TimeInterval) -> Outcome {
        guard semaphore.wait(timeout: .now() + timeout) == .success else { return .timedOut }
        return queue.sync { outcome ?? .timedOut }
    }

    private func finish(_ result: Outcome) {
        let shouldSignal = queue.sync { () -> Bool in
            guard outcome == nil else { return false }
            outcome = result
            return true
        }
        if shouldSignal { semaphore.signal() }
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

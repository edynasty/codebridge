import CoreGraphics
import CoreMedia
import CoreVideo
import Foundation
import ScreenCaptureKit
import VideoToolbox
import OSLog

/// Phase 2 live preview pipeline: continuous ScreenCaptureKit capture of one
/// display, encoded to H.264 by VideoToolbox, staged as Annex-B samples for
/// the daemon's long-poll `computer.preview_frame`.
///
/// Ownership: this class only captures and encodes pixels. It never injects
/// input, never persists frames and never talks to the network; the WebRTC
/// transport lives in the daemon. Frames are memory-only.
final class PreviewStreamer {
    private static let diagnostics = Logger(subsystem: "com.codebridge.app", category: "preview")
    struct EncodedSample {
        let sequence: Int64
        let data: Data
        let keyFrame: Bool
        let timestampUS: Int64
    }

    struct StreamShape {
        let width: Int
        let height: Int
        let fps: Int
        let displayID: String
    }

    enum CaptureState: String, Equatable {
        case starting
        case available
        case idle
        case blank
        case suspended
        case stopped
        case noFrames = "no_frames"
        case invalid
    }

    struct CaptureHealth: Equatable {
        let state: CaptureState
        let lastCompleteAgeMS: Int?
    }

    private let display: SCDisplay
    private let streamQueue = DispatchQueue(label: "com.codebridge.app.preview-capture")
    // ScreenCaptureKit does not retain the output object; without a strong
    // reference it deallocates immediately and no frames are delivered.
    private var streamOutput: PreviewStreamOutput?
    private var stream: SCStream?
    private var compression: VTCompressionSession?
    private var formatDescription: CMFormatDescription?
    private let frameSemaphore = DispatchSemaphore(value: 0)
    private var staged: [EncodedSample] = []
    private var sequence: Int64 = 0
    private var lastTimestamp: Double = 0
    private let lock = NSLock()
    private(set) var shape: StreamShape
    private var stopped = false
    private let startedAt = Date()
    private var lastCaptureCallbackAt: Date?
    private var lastCompleteFrameAt: Date?
    private var reportedCaptureState: CaptureState = .starting
    private var reportedDiagnostics: Set<String> = []

    /// Captured width/height in image space (the coordinate space the widget
    /// reports remote input in).
    var imageWidth: Int { shape.width }
    var imageHeight: Int { shape.height }

    init(display: SCDisplay, shape: StreamShape) {
        self.display = display
        self.shape = shape
    }

    static func effectiveCaptureState(
        startedAt: Date,
        lastCallbackAt: Date?,
        reportedState: CaptureState,
        stopped: Bool,
        now: Date = Date()
    ) -> CaptureState {
        if stopped { return .stopped }
        guard let lastCallbackAt else {
            return now.timeIntervalSince(startedAt) > 3 ? .noFrames : .starting
        }
        return now.timeIntervalSince(lastCallbackAt) > 3 ? .noFrames : reportedState
    }

    func captureHealth(now: Date = Date()) -> CaptureHealth {
        lock.lock()
        defer { lock.unlock() }
        let state = Self.effectiveCaptureState(
            startedAt: startedAt,
            lastCallbackAt: lastCaptureCallbackAt,
            reportedState: reportedCaptureState,
            stopped: stopped,
            now: now
        )
        let age = lastCompleteFrameAt.map { max(0, Int(now.timeIntervalSince($0) * 1_000)) }
        return CaptureHealth(state: state, lastCompleteAgeMS: age)
    }

    func hasFreshCompleteFrame(maxAge: TimeInterval, now: Date = Date()) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard !stopped,
              reportedCaptureState != .blank,
              reportedCaptureState != .suspended,
              let complete = lastCompleteFrameAt else { return false }
        return now.timeIntervalSince(complete) >= 0 && now.timeIntervalSince(complete) <= maxAge
    }

    fileprivate func recordCapture(status: SCFrameStatus?, at date: Date = Date()) {
        lock.lock()
        defer { lock.unlock() }
        lastCaptureCallbackAt = date
        switch status {
        case .complete, .started:
            reportedCaptureState = .available
            lastCompleteFrameAt = date
        case .idle:
            reportedCaptureState = .idle
        case .blank:
            reportedCaptureState = .blank
        case .suspended:
            reportedCaptureState = .suspended
        case .stopped:
            reportedCaptureState = .stopped
        case nil:
            reportedCaptureState = .invalid
        @unknown default:
            reportedCaptureState = .invalid
        }
    }

    /// H.264 Main Level 3.1 permits at most 3,600 macroblocks per frame.
    /// Keep the capture aspect ratio while ensuring the encoded SPS matches
    /// the WebRTC profile-level-id advertised by the daemon.
    static func level31Shape(logicalWidth: Double, logicalHeight: Double) -> (width: Int, height: Int) {
        let sourceWidth = max(1.0, logicalWidth)
        let sourceHeight = max(1.0, logicalHeight)
        var width = max(2, Int((min(sourceWidth, 1280.0)) / 2) * 2)
        var height = max(2, Int((sourceHeight * (Double(width) / sourceWidth)) / 2) * 2)
        while ((width + 15) / 16) * ((height + 15) / 16) > 3_600, width > 2 {
            width -= 2
            height = max(2, Int((sourceHeight * (Double(width) / sourceWidth)) / 2) * 2)
        }
        return (width, height)
    }

    /// The VideoToolbox C callback; carries the streamer via refcon.
    private let encodedCallback: VTCompressionOutputCallback = { refcon, _, status, _, sampleBuffer in
        guard let refcon else { return }
        let streamer = Unmanaged<PreviewStreamer>.fromOpaque(refcon).takeUnretainedValue()
        guard status == noErr else {
            streamer.reportOnce("encode-callback-status", "VideoToolbox H.264 callback failed with status \(status)")
            return
        }
        guard let sampleBuffer else {
            streamer.reportOnce("encode-callback-sample", "VideoToolbox H.264 callback returned no sample")
            return
        }
        streamer.handleEncoded(sampleBuffer)
        streamer.reportOnce("encode-callback-first", "VideoToolbox H.264 produced the first encoded sample", level: .info)
    }

    /// Starts capture + encoding. Returns false when either subsystem cannot
    /// start (permission or hardware); the preview fails closed.
    func start() -> Bool {
        let filter = SCContentFilter(display: display, excludingWindows: [])
        let configuration = SCStreamConfiguration()
        configuration.queueDepth = 3
        configuration.showsCursor = true
        configuration.pixelFormat = kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
        configuration.width = shape.width
        configuration.height = shape.height
        configuration.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(shape.fps))
        let stream = SCStream(filter: filter, configuration: configuration, delegate: nil)
        let output = PreviewStreamOutput(streamer: self)
        do {
            try stream.addStreamOutput(output, type: .screen, sampleHandlerQueue: streamQueue)
        } catch {
            Self.diagnostics.error("ScreenCaptureKit output registration failed: \(error.localizedDescription, privacy: .public)")
            return false
        }
        streamOutput = output
        var session: VTCompressionSession?
        let refcon = Unmanaged.passUnretained(self).toOpaque()
        let status = VTCompressionSessionCreate(
            allocator: nil,
            width: Int32(shape.width),
            height: Int32(shape.height),
            codecType: kCMVideoCodecType_H264,
            encoderSpecification: nil,
            imageBufferAttributes: nil,
            compressedDataAllocator: nil,
            outputCallback: encodedCallback,
            refcon: refcon,
            compressionSessionOut: &session
        )
        guard status == noErr, let session else {
            Self.diagnostics.error("VideoToolbox H.264 session creation failed with status \(status, privacy: .public)")
            return false
        }
        let propertiesStatus = VTSessionSetProperties(session, propertyDictionary: [
            kVTCompressionPropertyKey_RealTime: true,
            kVTCompressionPropertyKey_ProfileLevel: kVTProfileLevel_H264_Main_3_1,
            kVTCompressionPropertyKey_AverageBitRate: 500_000,
            kVTCompressionPropertyKey_MaxKeyFrameInterval: 24,
            kVTCompressionPropertyKey_AllowFrameReordering: false,
        ] as CFDictionary)
        if propertiesStatus != noErr {
            Self.diagnostics.error("VideoToolbox H.264 properties failed with status \(propertiesStatus, privacy: .public)")
        }
        compression = session
        var captureError: Error?
        let sem = DispatchSemaphore(value: 0)
        stream.startCapture { error in
            captureError = error
            sem.signal()
        }
        sem.wait()
        if let captureError {
            Self.diagnostics.error("ScreenCaptureKit start failed: \(captureError.localizedDescription, privacy: .public)")
            if let compression { VTCompressionSessionInvalidate(compression) }
            compression = nil
            return false
        }
        self.stream = stream
        Self.diagnostics.info("preview capture started at \(self.shape.width, privacy: .public)x\(self.shape.height, privacy: .public)@\(self.shape.fps, privacy: .public)")
        return true
    }

    /// Long-poll support: waits up to `waitMS` for the next staged sample.
    func nextSample(waitMS: Int) -> EncodedSample? {
        let timeout: DispatchTime = waitMS > 0 ? .now() + .milliseconds(min(waitMS, 1000)) : .now()
        if frameSemaphore.wait(timeout: timeout) == .timedOut {
            reportOnce("sample-poll-timeout", "Preview consumer polled before an encoded sample was available", level: .info)
            return nil
        }
        lock.lock()
        let sample = staged.isEmpty ? nil : staged.removeFirst()
        lock.unlock()
        if sample != nil {
            reportOnce("sample-consumed-first", "Preview consumer received the first encoded sample", level: .info)
        }
        return sample
    }

    func stop() {
        lock.lock()
        if stopped { lock.unlock(); return }
        stopped = true
        lock.unlock()
        stream?.stopCapture { _ in }
        // Encode callbacks run on streamQueue. Serialize invalidation with that
        // queue so a queued capture callback cannot use an invalidated session.
        streamQueue.sync {
            if let compression { VTCompressionSessionInvalidate(compression) }
            compression = nil
        }
        stream = nil
        streamOutput = nil
        // Wake any pending long-poll so the daemon loop observes the stop.
        frameSemaphore.signal()
    }

    /// Encode one captured frame (runs on the capture queue).
    fileprivate func encodeFrame(_ pixelBuffer: CVPixelBuffer, timestamp: Double) {
        lock.lock()
        let isStopped = stopped
        lock.unlock()
        guard !isStopped, timestamp > lastTimestamp else { return }
        lastTimestamp = timestamp
        guard let compression else { return }
        let pts = CMTime(seconds: timestamp, preferredTimescale: 600)
        let status = VTCompressionSessionEncodeFrame(
            compression,
            imageBuffer: pixelBuffer,
            presentationTimeStamp: pts,
            duration: .invalid,
            frameProperties: nil,
            sourceFrameRefcon: nil,
            infoFlagsOut: nil
        )
        if status != noErr {
            reportOnce("encode-submit-status", "VideoToolbox H.264 frame submission failed with status \(status)")
        }
    }

    /// Encoded output staging (runs on the VideoToolbox callback thread).
    private func handleEncoded(_ buffer: CMSampleBuffer) {
        guard let format = CMSampleBufferGetFormatDescription(buffer) else { return }
        let firstFrame = formatDescription == nil
        formatDescription = format
        let isKey = firstFrame || isKeyframe(buffer)
        guard let data = Self.annexB(from: buffer, includeParameterSets: isKey, format: format) else { return }
        lock.lock()
        defer { lock.unlock() }
        guard !stopped else { return }
        sequence += 1
        staged.append(EncodedSample(
            sequence: sequence,
            data: data,
            keyFrame: isKey,
            timestampUS: Int64(CMSampleBufferGetPresentationTimeStamp(buffer).seconds * 1_000_000)
        ))
        // Bound the staging queue: a slow consumer must not accumulate
        // unbounded memory; old frames are dropped (the widget will catch up
        // on the next keyframe).
        if staged.count > 30 {
            staged.removeFirst(staged.count - 30)
        }
        frameSemaphore.signal()
    }
    fileprivate func reportOnce(_ key: String, _ message: String, level: OSLogType = .error) {
        lock.lock()
        let inserted = reportedDiagnostics.insert(key).inserted
        lock.unlock()
        guard inserted else { return }
        if level == .info {
            Self.diagnostics.info("\(message, privacy: .public)")
        } else {
            Self.diagnostics.error("\(message, privacy: .public)")
        }
    }

    private func isKeyframe(_ buffer: CMSampleBuffer) -> Bool {
        let attachments = CMSampleBufferGetSampleAttachmentsArray(buffer, createIfNecessary: false) as? [[CFString: Any]]
        let notSync = attachments?.first?[kCMSampleAttachmentKey_NotSync] as? Bool ?? false
        return !notSync
    }

    /// Converts one AVCC H.264 sample to Annex-B; SPS/PPS are prepended on
    /// keyframes from the format description.
    static func annexB(from buffer: CMSampleBuffer, includeParameterSets: Bool, format: CMFormatDescription) -> Data? {
        var out = Data()
        if includeParameterSets, let sets = parameterSets(from: format) {
            out.append(sets)
        }
        guard let block = CMSampleBufferGetDataBuffer(buffer) else { return out.isEmpty ? nil : out }
        let length = CMBlockBufferGetDataLength(block)
        var data = Data(count: length)
        let result = data.withUnsafeMutableBytes { pointer -> OSStatus in
            guard let base = pointer.baseAddress else { return -1 }
            return CMBlockBufferCopyDataBytes(block, atOffset: 0, dataLength: length, destination: base)
        }
        guard result == noErr else { return nil }
        // AVCC: 4-byte big-endian NALU length prefixes -> 00 00 00 01.
        var offset = 0
        let startCode = Data([0x00, 0x00, 0x00, 0x01])
        while offset + 4 <= data.count {
            let base = data.startIndex + offset
            let naluLength = (Int(data[base]) << 24) | (Int(data[base + 1]) << 16) | (Int(data[base + 2]) << 8) | Int(data[base + 3])
            let start = offset + 4
            let end = start + naluLength
            guard naluLength > 0, end <= data.count else { break }
            out.append(startCode)
            out.append(data[data.startIndex + start ..< data.startIndex + end])
            offset = end
        }
        return out.isEmpty ? nil : out
    }

    static func parameterSets(from format: CMFormatDescription) -> Data? {
        var out = Data()
        let startCode = Data([0x00, 0x00, 0x00, 0x01])
        var total = 0
        CMVideoFormatDescriptionGetH264ParameterSetAtIndex(format, parameterSetIndex: 0, parameterSetPointerOut: nil, parameterSetSizeOut: nil, parameterSetCountOut: &total, nalUnitHeaderLengthOut: nil)
        let count = total
        for index in 0..<count {
            var pointer: UnsafePointer<UInt8>?
            var size = 0
            CMVideoFormatDescriptionGetH264ParameterSetAtIndex(format, parameterSetIndex: index, parameterSetPointerOut: &pointer, parameterSetSizeOut: &size, parameterSetCountOut: nil, nalUnitHeaderLengthOut: nil)
            guard let pointer, size > 0 else { continue }
            out.append(startCode)
            out.append(Data(bytes: pointer, count: size))
        }
        return out.isEmpty ? nil : out
    }
}

/// SCStream output adapter.
private final class PreviewStreamOutput: NSObject, SCStreamOutput {
    private weak var streamer: PreviewStreamer?
    init(streamer: PreviewStreamer) { self.streamer = streamer }

    func stream(_ stream: SCStream, didOutputSampleBuffer sampleBuffer: CMSampleBuffer, of type: SCStreamOutputType) {
        guard type == .screen else { return }
        guard let attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
              let rawStatus = attachments.first?[.status] as? Int,
              let status = SCFrameStatus(rawValue: rawStatus) else {
            streamer?.recordCapture(status: nil)
            streamer?.reportOnce("capture-status", "ScreenCaptureKit delivered a preview callback without frame status")
            return
        }
        streamer?.recordCapture(status: status)
        guard status == .complete || status == .started else {
            if status == .blank {
                streamer?.reportOnce("capture-blank", "ScreenCaptureKit reported a blank preview frame")
            } else if status == .suspended || status == .stopped {
                streamer?.reportOnce("capture-unavailable", "ScreenCaptureKit preview became \(status == .suspended ? "suspended" : "stopped")")
            }
            return
        }
        guard let pixelBuffer = CMSampleBufferGetImageBuffer(sampleBuffer) else {
            streamer?.reportOnce("capture-pixel-buffer", "ScreenCaptureKit delivered a complete frame without a pixel buffer")
            return
        }
        let timestamp = CMSampleBufferGetPresentationTimeStamp(sampleBuffer).seconds
        guard timestamp.isFinite, timestamp > 0 else {
            streamer?.reportOnce("capture-timestamp", "ScreenCaptureKit delivered a frame with an invalid timestamp")
            return
        }
        streamer?.reportOnce("capture-first", "ScreenCaptureKit delivered the first complete preview frame", level: .info)
        streamer?.encodeFrame(pixelBuffer, timestamp: timestamp)
    }
}

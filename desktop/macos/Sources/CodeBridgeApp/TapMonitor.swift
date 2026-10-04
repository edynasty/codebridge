import AppKit
import Carbon.HIToolbox
import CodeBridgeComputer
import CoreGraphics
import Foundation

/// Production listen-only input tap: the local human preemption monitor.
///
/// Promoted from the acceptance probe mechanism (Phase 0 proved the
/// classification and preemption behavior live). The tap is listen-only; it
/// never modifies, stores or posts events. Every inbound event is classified
/// with the frozen TWO_CLASS_INPUT_TRUST_MODEL:
///
///  * selfSynthetic (this engine's PID + current per-session marker) is the
///    engine's own injected event: ignored;
///  * nonSelfInput (hardware, third-party synthetic, stripped marker,
///    unknown) preempts immediately: the engine drops agent control for
///    every session, discards queued actions, advances the epoch and sets
///    human hold. Human-only resume.
///
/// If the tap cannot be installed or is disabled by the system, `state`
/// reports it and the engine's input path fails closed.
final class TapMonitor {
    enum MonitorState {
        case unavailable
        case installedUnverified
        case verifiedRunning
        case verifiedRunningButDisabled
    }

    private let queue: DispatchQueue
    private let engineProcessID: Int32
    private let onPreempt: (_ reason: String) -> Void
    private let onDisabled: () -> Void
    private var tap: CFMachPort?
    private var runLoopSource: CFRunLoopSource?
    private(set) var state: MonitorState = .unavailable
    private var markerProvider: () -> Int64

    init(
        queue: DispatchQueue,
        markerProvider: @escaping () -> Int64,
        onPreempt: @escaping (_ reason: String) -> Void,
        onDisabled: @escaping () -> Void
    ) {
        self.queue = queue
        self.engineProcessID = ProcessInfo.processInfo.processIdentifier
        self.markerProvider = markerProvider
        self.onPreempt = onPreempt
        self.onDisabled = onDisabled
    }

    /// Installs the listen-only tap on `queue`'s run loop. Returns whether a
    /// usable monitor is running.
    func start() -> Bool {
        let mask = eventMask()
        let opaque = UnsafeMutableRawPointer(Unmanaged.passUnretained(self).toOpaque())
        guard let tap = CGEvent.tapCreate(
            tap: .cgSessionEventTap,
            place: .headInsertEventTap,
            options: .listenOnly,
            eventsOfInterest: mask,
            callback: { _, type, event, userInfo in
                guard let userInfo else { return Unmanaged.passUnretained(event) }
                let monitor = Unmanaged<TapMonitor>.fromOpaque(userInfo).takeUnretainedValue()
                monitor.handle(type: type, event: event)
                return Unmanaged.passUnretained(event)
            },
            userInfo: opaque
        ) else {
            state = .unavailable
            return false
        }
        self.tap = tap
        queue.async { [self] in
            let source = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0)
            self.runLoopSource = source
            CFRunLoopAddSource(CFRunLoopGetCurrent(), source, .commonModes)
            CGEvent.tapEnable(tap: tap, enable: true)
        }
        // Preflight says the grant exists; delivery is proven lazily by the
        // first classified event. Conservative: installed but not yet
        // verified, and the engine treats input as unavailable until the
        // monitor is verified OR the preflight path is granted and tap is
        // live; verification flag flips on first observed event.
        state = CGPreflightListenEventAccess() ? .installedUnverified : .unavailable
        return state != .unavailable
    }

    func stop() {
        queue.async { [self] in
            if let tap {
                CGEvent.tapEnable(tap: tap, enable: false)
            }
            if let source = runLoopSource {
                CFRunLoopRemoveSource(CFRunLoopGetCurrent(), source, .commonModes)
            }
            if let tap {
                CFMachPortInvalidate(tap)
            }
            self.tap = nil
            self.runLoopSource = nil
        }
        state = .unavailable
    }

    private func handle(type: CGEventType, event: CGEvent) {
        if type == .tapDisabledByTimeout || type == .tapDisabledByUserInput {
            state = .verifiedRunningButDisabled
            onDisabled()
            return
        }
        // Delivery proof: any event observed means the tap delivers.
        if state == .installedUnverified {
            state = .verifiedRunning
        }
        let sourceProcessID = Int32(truncatingIfNeeded: event.getIntegerValueField(.eventSourceUnixProcessID))
        let sourceUserData = event.getIntegerValueField(.eventSourceUserData)
        let sample = InputTrustSample(
            sourceProcessID: sourceProcessID,
            sourceUserData: sourceUserData,
            secureInputEnabled: IsSecureEventInputEnabled()
        )
        let trust = InputTrustClassifier.classify(
            sample: sample,
            engineProcessID: engineProcessID,
            marker: SelfInputMarker(value: markerProvider())
        )
        switch InputTrustClassifier.decision(trust) {
        case .trustedSelfSynthetic:
            break
        case .preemptNonSelf(let reason):
            onPreempt(reason)
        }
    }

    private func eventMask() -> CGEventMask {
        let types: [CGEventType] = [
            .leftMouseDown, .leftMouseUp, .rightMouseDown, .rightMouseUp,
            .otherMouseDown, .otherMouseUp,
            .mouseMoved, .leftMouseDragged, .rightMouseDragged, .otherMouseDragged,
            .scrollWheel, .keyDown, .keyUp, .flagsChanged,
        ]
        var mask: CGEventMask = 0
        for type in types {
            mask |= CGEventMask(1) << CGEventMask(type.rawValue)
        }
        return mask
    }
}

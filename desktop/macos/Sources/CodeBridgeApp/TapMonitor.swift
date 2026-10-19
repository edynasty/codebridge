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

    private let engineProcessID: Int32
    private let onPreempt: (_ reason: String) -> Void
    private let onDisabled: () -> Void
    private var tap: CFMachPort?
    private var runLoopSource: CFRunLoopSource?
    private var tapRunLoop: CFRunLoop?
    private var tapThread: Thread?
    private(set) var state: MonitorState = .unavailable
    private let markerProvider: () -> Int64

    init(
        markerProvider: @escaping () -> Int64,
        onPreempt: @escaping (_ reason: String) -> Void,
        onDisabled: @escaping () -> Void
    ) {
        self.engineProcessID = ProcessInfo.processInfo.processIdentifier
        self.markerProvider = markerProvider
        self.onPreempt = onPreempt
        self.onDisabled = onDisabled
    }

    /// Installs the listen-only tap and services it on a dedicated thread.
    ///
    /// A dispatch queue's thread never runs its run loop, so a tap source
    /// attached via `queue.async` never delivers — the defect found by the M2
    /// live run (external input moved the cursor but never preempted). The
    /// dedicated thread below adds the source and enters `CFRunLoopRun()` for
    /// the monitor's lifetime; `stop()` disables the tap and stops that loop.
    /// Returns whether a usable monitor is running.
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
        guard CGPreflightListenEventAccess() else {
            state = .unavailable
            return false
        }
        self.tap = tap
        state = .installedUnverified
        // Preflight says the grant exists; delivery is proven lazily by the
        // first classified event. Conservative: installed but not yet
        // verified; verification flips on the first observed event.

        // The thread holds a strong reference on purpose: it keeps the
        // monitor (and the unretained callback context) alive until stop()
        // ends the run loop.
        let monitor = self
        let thread = Thread {
            guard let source = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0) else { return }
            let runLoop = CFRunLoopGetCurrent()
            monitor.tapRunLoop = runLoop
            monitor.runLoopSource = source
            CFRunLoopAddSource(runLoop, source, .commonModes)
            CGEvent.tapEnable(tap: tap, enable: true)
            CFRunLoopRun()
        }
        thread.name = "com.codebridge.app.tap-monitor"
        thread.start()
        tapThread = thread
        return true
    }

    func stop() {
        if let tap {
            CGEvent.tapEnable(tap: tap, enable: false)
        }
        if let runLoop = tapRunLoop {
            CFRunLoopStop(runLoop)
        }
        if let tap {
            CFMachPortInvalidate(tap)
        }
        tap = nil
        runLoopSource = nil
        tapRunLoop = nil
        tapThread = nil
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
            let markerMatches = sourceUserData == markerProvider()
            onPreempt("\(reason); event_type=\(type.rawValue); source_pid=\(sourceProcessID); marker_matches=\(markerMatches)")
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

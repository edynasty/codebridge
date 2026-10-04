import CodeBridgeIPC
import CoreGraphics
import Foundation

/// Passive host-environment latches and their fail-closed projection onto the wire
/// `ComputerStateEnvironment`.
///
/// Promoted from the App observer's private state (2026-10-04) so the precedence table and the
/// session-dictionary reconciliation are unit-testable pure logic. Nothing here reads the OS,
/// installs an observer or prompts: the App's `HostEnvironmentObserver` owns the notification
/// plumbing and hands every observed transition to this type.
///
/// Contract: `docs/v2/architecture.md` §5.5 — sleep / screen lock / screen saver / fast user switch
/// suspend the Computer session and the App reports state only.
public struct HostEnvironmentConditions: Equatable, Sendable {
    /// `NSWorkspace.willSleepNotification` … `didWakeNotification`.
    public var systemSleep: Bool
    /// `com.apple.screenIsLocked` / `com.apple.screenIsUnlocked`, reconciled with the public
    /// session dictionary key `CGSSessionScreenIsLocked`.
    public var screenLocked: Bool
    /// `com.apple.screensaver.didstart` / `com.apple.screensaver.didstop`.
    public var screenSaver: Bool
    /// `NSWorkspace.sessionDidResignActiveNotification`: this GUI session lost the console.
    public var offConsole: Bool
    /// `NSWorkspace.screensDidSleepNotification` while the host itself stays awake.
    public var displayOffAwake: Bool
    /// The session dictionary could not be read and no session transition has been observed yet:
    /// report `unknown` rather than assuming the console session is available.
    public var sessionUnknown: Bool

    public init(
        systemSleep: Bool = false,
        screenLocked: Bool = false,
        screenSaver: Bool = false,
        offConsole: Bool = false,
        displayOffAwake: Bool = false,
        sessionUnknown: Bool = false
    ) {
        self.systemSleep = systemSleep
        self.screenLocked = screenLocked
        self.screenSaver = screenSaver
        self.offConsole = offConsole
        self.displayOffAwake = displayOffAwake
        self.sessionUnknown = sessionUnknown
    }

    /// Most restrictive condition wins (fail closed).
    ///
    /// Precedence: `systemSleep` > `screenLocked` > `screenSaver` > `offConsole` >
    /// `displayOffAwake` > `sessionUnknown` / `available`. A locked screen outranks a running
    /// screen saver, and a saver without a lock reports `screenSaver`; a sleeping host is never
    /// reported as merely off-console.
    public var environment: ComputerStateEnvironment {
        if systemSleep { return .systemSleep }
        if screenLocked { return .screenLocked }
        if screenSaver { return .screenSaver }
        if offConsole { return .offConsole }
        if displayOffAwake { return .displayOffAwake }
        if sessionUnknown { return .unknown }
        return .available
    }
}

/// The public `CGSessionCopyCurrentDictionary()` keys this observer reads.
///
/// Only documented or Phase 0 probe-verified public keys are consumed; an unreadable dictionary or
/// an absent key proves nothing and never counts as safe.
public enum HostEnvironmentSession {
    /// Key proving the current GUI session's screen is locked.
    ///
    /// macOS ships no SDK constant for this key (`CGSession.h` declares only the user / console /
    /// login keys), so the literal is the Phase 0 probe-verified dictionary key
    /// (`Sources/codebridge-probe/LockStateProbe.swift`, lock-state snapshot). Reading it is
    /// passive.
    public static let screenIsLockedKey = "CGSSessionScreenIsLocked"

    /// Whether the public dictionary says the screen is locked; `nil` = key absent or unreadable.
    public static func screenIsLocked(_ sessionDictionary: [String: Any]?) -> Bool? {
        sessionDictionary?[screenIsLockedKey] as? Bool
    }

    /// Whether the public dictionary says this GUI session is off console; `nil` = key absent or
    /// unreadable. Off console is the only public evidence that separates a user switch from a
    /// lock, and it never proves the desktop available.
    public static func isOffConsole(_ sessionDictionary: [String: Any]?) -> Bool? {
        guard let onConsole = sessionDictionary?[kCGSessionOnConsoleKey as String] as? Bool else {
            return nil
        }
        return !onConsole
    }
}

/// Fail-closed reconciliation of the observed latches against the public session dictionary.
///
/// The distributed lock / screen-saver notifications are the only authority that *clears* a latch:
/// a dictionary read may prove a lock, but it must never prove an unlocked desktop — a stale or
/// partially populated dictionary would otherwise hand control back to an agent while the screen
/// is still locked. Clearing therefore stays with `com.apple.screenIsUnlocked` and
/// `com.apple.screensaver.didstop`.
public enum HostEnvironmentReconciler {
    /// Reconciles the observed latches with a fresh public session dictionary read.
    ///
    /// The result is a value: the caller adopts it (`conditions = reconciled`) and the input is
    /// never mutated in place.
    public static func reconcile(
        conditions: HostEnvironmentConditions,
        sessionDict: [String: Any]?
    ) -> HostEnvironmentConditions {
        var reconciled = conditions
        if HostEnvironmentSession.screenIsLocked(sessionDict) == true {
            reconciled.screenLocked = true
        }
        return reconciled
    }

    /// Decision for `NSWorkspace.sessionDidResignActiveNotification`.
    ///
    /// The public notification cannot distinguish a screen lock from a fast user switch, so this
    /// stays conservative: it always marks the session off console and never invents a switch
    /// verdict. A lock latch (or a dictionary that now says locked) reports `.screenLock`; the only
    /// public evidence of a real switch is the session dictionary still showing this GUI session
    /// off console (`kCGSessionOnConsoleKey` false), which reports `.fastUserSwitch`; anything
    /// indistinguishable keeps the fail-closed `.suspension` / off-console verdict.
    ///
    /// The fast-user-switch live test remains environment-blocked (single-user host), so this
    /// conservative branch is the shipped behaviour rather than a measured one.
    public static func resignActive(
        conditions: HostEnvironmentConditions,
        sessionDict: [String: Any]?
    ) -> (conditions: HostEnvironmentConditions, reason: ComputerStateReason) {
        var next = conditions
        next.offConsole = true
        next.sessionUnknown = false
        next = reconcile(conditions: next, sessionDict: sessionDict)
        if next.screenLocked { return (next, .screenLock) }
        if HostEnvironmentSession.isOffConsole(sessionDict) == true { return (next, .fastUserSwitch) }
        return (next, .suspension)
    }
}

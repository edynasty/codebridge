import Carbon.HIToolbox
import CoreGraphics
import Foundation

/// The single serialized production injector.
///
/// All engine input posts through `post` on one serial queue. Per-event
/// validation happens in the engine BEFORE each post (ActionValidator); this
/// module only translates validated actions into marker-carrying CGEvents
/// and tracks held buttons/keys so any abort or preemption can release
/// them (held-input cleanup, architecture §11.5).
///
/// Marker: every event carries the current per-session self marker on
/// kCGEventSourceUserData; the tap classifies these as selfSynthetic. The
/// marker is per engine session, never model-specifiable.
///
/// Limits, stated not hidden: if this process is SIGKILLed mid-sequence the
/// OS will not synthesize the releases and a held button/key can remain
/// held until real input arrives. This is inherent to CGEvent; the engine
/// releases everything on every abort path it can observe.
final class CGEventInjector {
    private let queue = DispatchQueue(label: "com.codebridge.app.injector")
    private var heldButtons: Set<CGMouseButton> = []
    private var heldKeys: Set<CGKeyCode> = []
    private var currentFlags: CGEventFlags = []
    private var marker: Int64 = 0

    /// Installs the session marker (per engine session).
    func setMarker(_ value: Int64) {
        queue.sync {
            self.marker = value
        }
    }

    var currentMarker: Int64 {
        queue.sync {
            self.marker
        }
    }

    /// Posts one mouse event at a global point. Button tracking keeps
    /// held-input state consistent for cleanup. Returns false if CoreGraphics
    /// could not construct the event, so callers never report phantom input.
    @discardableResult
    func postMouseEvent(
        type: CGEventType,
        button: CGMouseButton,
        globalPoint: CGPoint,
        scrollDelta: (x: Int32, y: Int32)? = nil,
        clickCount: Int64 = 1
    ) -> Bool {
        queue.sync { [self] () -> Bool in
            guard let source = CGEventSource(stateID: .combinedSessionState) else { return false }
            let event: CGEvent?
            if let scrollDelta, type == .scrollWheel {
                event = CGEvent(
                    scrollWheelEvent2Source: source,
                    units: .pixel,
                    wheelCount: 2,
                    wheel1: scrollDelta.y,
                    wheel2: scrollDelta.x,
                    wheel3: 0
                )
                event?.location = globalPoint
            } else {
                event = CGEvent(
                    mouseEventSource: source,
                    mouseType: type,
                    mouseCursorPosition: globalPoint,
                    mouseButton: button
                )
            }
            guard let event else { return false }
            if clickCount > 1 {
                event.setIntegerValueField(.mouseEventClickState, value: clickCount)
            }
            event.setIntegerValueField(.eventSourceUserData, value: marker)
            switch type {
            case .leftMouseDown, .rightMouseDown, .otherMouseDown:
                heldButtons.insert(button)
            case .leftMouseUp, .rightMouseUp, .otherMouseUp:
                heldButtons.remove(button)
            default:
                break
            }
            event.post(tap: .cghidEventTap)
            return true
        }
    }

    /// Posts a key event with the marker; tracks held keys and modifier
    /// flags for cleanup. Returns false if CoreGraphics could not construct it.
    @discardableResult
    func postKeyEvent(keyCode: CGKeyCode, keyDown: Bool, flags: CGEventFlags = []) -> Bool {
        queue.sync { [self] () -> Bool in
            guard let source = CGEventSource(stateID: .combinedSessionState),
                  let event = CGEvent(keyboardEventSource: source, virtualKey: keyCode, keyDown: keyDown) else { return false }
            if Self.isModifierKey(keyCode) {
                event.type = .flagsChanged
            }
            event.flags = flags
            event.setIntegerValueField(.eventSourceUserData, value: marker)
            if keyDown {
                heldKeys.insert(keyCode)
            } else {
                heldKeys.remove(keyCode)
            }
            currentFlags = flags
            event.post(tap: .cghidEventTap)
            return true
        }
    }

    /// Types arbitrary Unicode without pretending ANSI keycodes are Unicode.
    /// CoreGraphics text events are bounded into small UTF-16 chunks and never
    /// split a grapheme cluster.
    func postUnicodeText(_ text: String) -> Int {
        let chunks = Self.unicodeChunks(of: text)
        return queue.sync { [self] in
            guard let source = CGEventSource(stateID: .combinedSessionState) else { return 0 }
            var posted = 0
            for var units in chunks {
                for keyDown in [true, false] {
                    guard let event = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: keyDown) else { continue }
                    units.withUnsafeMutableBufferPointer { buffer in
                        if let base = buffer.baseAddress {
                            event.keyboardSetUnicodeString(stringLength: buffer.count, unicodeString: base)
                        }
                    }
                    event.setIntegerValueField(.eventSourceUserData, value: marker)
                    event.post(tap: .cghidEventTap)
                    posted += 1
                }
            }
            return posted
        }
    }

    /// Splits text into UTF-16 chunks of at most 20 units that never split a
    /// grapheme cluster (emoji, ZWJ sequences and combined accents stay whole).
    static func unicodeChunks(of text: String) -> [[UInt16]] {
        text.reduce(into: [[UInt16]]()) { result, character in
            let units = Array(String(character).utf16)
            if result.last == nil || result[result.count - 1].count + units.count > 20 {
                result.append(units)
            } else {
                result[result.count - 1].append(contentsOf: units)
            }
        }
    }

    /// Releases every held button and key (held-input cleanup). Runs on abort,
    /// preemption, session close and IPC loss. A release event carries the
    /// marker so the tap does not preempt the engine during its own cleanup.
    func releaseHeldInput() {
        queue.sync {
            let location = ScreenGeometry.cursorGlobalPosition()
            for button in heldButtons {
                guard let source = CGEventSource(stateID: .combinedSessionState) else { continue }
                let upType: CGEventType
                switch button {
                case .left: upType = .leftMouseUp
                case .right: upType = .rightMouseUp
                default: upType = .otherMouseUp
                }
                guard let event = CGEvent(
                    mouseEventSource: source,
                    mouseType: upType,
                    mouseCursorPosition: location,
                    mouseButton: button
                ) else { continue }
                event.setIntegerValueField(.eventSourceUserData, value: marker)
                event.post(tap: .cghidEventTap)
            }
            heldButtons.removeAll()
            for keyCode in heldKeys {
                guard let source = CGEventSource(stateID: .combinedSessionState) else { continue }
                let isModifier = Self.isModifierKey(keyCode)
                guard let event = CGEvent(keyboardEventSource: source, virtualKey: keyCode, keyDown: false) else { continue }
                if isModifier {
                    event.type = .flagsChanged
                    event.flags = []
                }
                event.setIntegerValueField(.eventSourceUserData, value: marker)
                event.post(tap: .cghidEventTap)
            }
            heldKeys.removeAll()
            if !currentFlags.intersection(CGEventFlags.maskNonCoalesced).isEmpty || currentFlags.rawValue != 0 {
                // Clear modifier flags with an empty flagsChanged event.
                if let source = CGEventSource(stateID: .combinedSessionState),
                   let event = CGEvent(keyboardEventSource: source, virtualKey: CGKeyCode(55), keyDown: false) {
                    event.type = .flagsChanged
                    event.flags = []
                    event.setIntegerValueField(.eventSourceUserData, value: marker)
                    event.post(tap: .cghidEventTap)
                }
                currentFlags = []
            }
        }
    }

    var hasHeldInput: Bool {
        queue.sync {
            !heldButtons.isEmpty || !heldKeys.isEmpty
        }
    }

    static func isModifierKey(_ keyCode: CGKeyCode) -> Bool {
        switch keyCode {
        case 54, 55, 56, 57, 58, 59, 60, 61, 62, 63:
            return true
        default:
            return false
        }
    }

    private static let keyCodes: [String: CGKeyCode] = [
        "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7,
        "c": 8, "v": 9, "b": 11, "q": 12, "w": 13, "e": 14, "r": 15,
        "y": 16, "t": 17, "1": 18, "2": 19, "3": 20, "4": 21, "6": 22,
        "5": 23, "=": 24, "9": 25, "7": 26, "-": 27, "8": 28, "0": 29,
        "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35, "return": 36,
        "enter": 36, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42,
        ",": 43, "/": 44, "n": 45, "m": 46, ".": 47, "tab": 48, "space": 49,
        "`": 50, "delete": 51, "backspace": 51, "escape": 53, "esc": 53,
        "command": 55, "cmd": 55, "meta": 55, "rightcommand": 54, "rightcmd": 54,
        "shift": 56, "capslock": 57, "option": 58, "alt": 58, "control": 59,
        "ctrl": 59, "rightshift": 60, "rightoption": 61, "rightalt": 61,
        "rightcontrol": 62, "rightctrl": 62, "fn": 63, "function": 63,
        "f17": 64, "volumeup": 72, "volumedown": 73, "mute": 74, "f18": 79,
        "f19": 80, "f20": 90, "f5": 96, "f6": 97, "f7": 98, "f3": 99,
        "f8": 100, "f9": 101, "f11": 103, "f13": 105, "f16": 106,
        "f14": 107, "f10": 109, "f12": 111, "f15": 113, "help": 114,
        "home": 115, "pageup": 116, "forwarddelete": 117, "end": 119,
        "f2": 120, "pagedown": 121, "f1": 122, "leftarrow": 123, "left": 123,
        "rightarrow": 124, "right": 124, "downarrow": 125, "down": 125,
        "uparrow": 126, "up": 126
    ]

    /// Maps a Pi-style key name to the physical ANSI virtual key used by
    /// macOS. Letter keycodes are intentionally not alphabetical.
    static func keyCode(for name: String) -> CGKeyCode? {
        keyCodes[name.lowercased()]
    }

    static func modifierFlag(for name: String) -> CGEventFlags? {
        switch name.lowercased() {
        case "command", "cmd", "meta", "rightcommand", "rightcmd": return .maskCommand
        case "shift", "rightshift": return .maskShift
        case "capslock": return .maskAlphaShift
        case "option", "alt", "rightoption", "rightalt": return .maskAlternate
        case "control", "ctrl", "rightcontrol", "rightctrl": return .maskControl
        case "fn", "function": return .maskSecondaryFn
        default: return nil
        }
    }
}

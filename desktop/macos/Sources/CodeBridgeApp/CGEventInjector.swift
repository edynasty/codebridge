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
    /// held-input state consistent for cleanup.
    func postMouseEvent(
        type: CGEventType,
        button: CGMouseButton,
        globalPoint: CGPoint,
        scrollDelta: (x: Int32, y: Int32)? = nil
    ) {
        queue.sync { [self] () -> Void in
            guard let source = CGEventSource(stateID: .combinedSessionState) else { return }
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
            } else {
                event = CGEvent(
                    mouseEventSource: source,
                    mouseType: type,
                    mouseCursorPosition: globalPoint,
                    mouseButton: button
                )
            }
            guard let event else { return }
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
        }
    }

    /// Posts a key event with the marker; tracks held keys and modifier
    /// flags for cleanup.
    func postKeyEvent(keyCode: CGKeyCode, keyDown: Bool, flags: CGEventFlags = []) {
        queue.sync { [self] () -> Void in
            guard let source = CGEventSource(stateID: .combinedSessionState) else { return }
            let type: CGEventType
            let isModifier = Self.isModifierKey(keyCode)
            if isModifier {
                type = .flagsChanged
            } else {
                type = keyDown ? .keyDown : .keyUp
            }
            guard let event = CGEvent(keyboardEventSource: source, virtualKey: keyCode, keyDown: keyDown) else { return }
            if isModifier {
                event.type = .flagsChanged
                event.flags = flags
            } else {
                event.flags = flags
            }
            event.setIntegerValueField(.eventSourceUserData, value: marker)
            if keyDown {
                heldKeys.insert(keyCode)
            } else {
                heldKeys.remove(keyCode)
            }
            currentFlags = flags
            event.post(tap: .cghidEventTap)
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

    static let modifierKeyCodes: [CGKeyCode] = [55, 54, 56, 58, 59, 62]

    /// Maps a key name (letters, digits, named keys like "enter", "tab",
    /// "shift") to a virtual key code. Unknown names are rejected by the
    /// engine before they reach the injector.
    static func keyCode(for name: String) -> CGKeyCode? {
        let lowered = name.lowercased()
        if lowered.count == 1, let scalar = lowered.unicodeScalars.first, scalar.isASCII {
            let value = Int(scalar.value)
            if (0x41...0x5A).contains(value) || (0x61...0x7A).contains(value) {
                // a = 0 ... z = 25
                return CGKeyCode(Int(scalar.value) - (scalar.value >= 0x61 ? 0x61 : 0x41))
            }
            if (0x30...0x39).contains(value) {
                return CGKeyCode(Int(scalar.value) - 0x30 + 29)
            }
        }
        switch lowered {
        case "return", "enter": return 36
        case "tab": return 48
        case "space": return 49
        case "delete", "backspace": return 51
        case "escape", "esc": return 53
        case "command", "cmd", "meta": return 55
        case "shift": return 56
        case "capslock": return 57
        case "option", "alt": return 58
        case "control", "ctrl": return 59
        case "rightshift": return 60
        case "rightoption", "rightalt": return 61
        case "rightcontrol", "rightctrl": return 62
        case "fn", "function": return 63
        case "leftarrow", "left": return 123
        case "rightarrow", "right": return 124
        case "downarrow", "down": return 125
        case "uparrow", "up": return 126
        case "home": return 115
        case "end": return 119
        case "pageup": return 116
        case "pagedown": return 121
        default: return nil
        }
    }
}

import CoreGraphics
import XCTest
@testable import CodeBridgeApp

/// CGEventInjector pure mapping tests. Nothing here posts real input; only
/// the keymap, modifier flags and Unicode chunking are exercised.
final class CGEventInjectorMappingTests: XCTestCase {
    func testLetterKeyCodesFollowTheMacANSILayoutNotAlphabeticalOrder() {
        // macOS virtual keycodes are physical, not alphabetical: the old
        // a=0..z=25 mapping typed wrong letters for everything after 'e'.
        let expected: [String: CGKeyCode] = [
            "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7,
            "c": 8, "v": 9, "b": 11, "q": 12, "w": 13, "e": 14, "r": 15,
            "y": 16, "t": 17, "o": 31, "u": 32, "i": 34, "p": 35,
            "l": 37, "j": 38, "k": 40, "n": 45, "m": 46,
        ]
        for (name, code) in expected {
            XCTAssertEqual(CGEventInjector.keyCode(for: name), code, "key \(name)")
            XCTAssertEqual(CGEventInjector.keyCode(for: name.uppercased()), code, "key names are case-insensitive")
        }
    }

    func testNamedKeysAndDigitsMap() {
        let expected: [String: CGKeyCode] = [
            "return": 36, "enter": 36, "tab": 48, "space": 49, "escape": 53,
            "esc": 53, "delete": 51, "backspace": 51, "command": 55, "cmd": 55,
            "meta": 55, "shift": 56, "option": 58, "alt": 58, "control": 59,
            "ctrl": 59, "leftarrow": 123, "rightarrow": 124, "downarrow": 125,
            "uparrow": 126, "home": 115, "end": 119, "pageup": 116, "pagedown": 121,
            "0": 29, "1": 18, "9": 25,
        ]
        for (name, code) in expected {
            XCTAssertEqual(CGEventInjector.keyCode(for: name), code, "key \(name)")
        }
        XCTAssertNil(CGEventInjector.keyCode(for: "notakey"))
    }

    func testModifierFlagsMapFromKeyNames() {
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "command"), .maskCommand)
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "cmd"), .maskCommand)
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "rightcmd"), .maskCommand)
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "shift"), .maskShift)
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "option"), .maskAlternate)
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "control"), .maskControl)
        XCTAssertEqual(CGEventInjector.modifierFlag(for: "fn"), .maskSecondaryFn)
        XCTAssertNil(CGEventInjector.modifierFlag(for: "a"))
    }

    func testUnicodeChunksNeverSplitAGraphemeCluster() {
        // A family emoji is one grapheme cluster of 11 UTF-16 units: it must
        // survive as one unit sequence even when it starts near the boundary.
        let family = "👨‍👩‍👧‍👦" // 4 scalars + 3 ZWJ = 11 UTF-16 units
        XCTAssertEqual(family.utf16.count, 11)
        let chunks = CGEventInjector.unicodeChunks(of: String(repeating: "a", count: 15) + family)
        XCTAssertEqual(chunks.count, 2)
        XCTAssertEqual(chunks[0].count, 15)
        XCTAssertEqual(chunks[1].count, 11, "the emoji must not be split across chunks")
    }

    func testUnicodeChunksBoundChunkSize() {
        let chunks = CGEventInjector.unicodeChunks(of: String(repeating: "a", count: 45))
        XCTAssertEqual(chunks.count, 3)
        XCTAssertTrue(chunks.allSatisfy { $0.count <= 20 })
        XCTAssertEqual(chunks.flatMap { $0 }.count, 45)
        // Single grapheme longer than the bound still stays whole.
        let longEmoji = String(repeating: "👨‍👩‍👧‍👦", count: 2)
        let whole = CGEventInjector.unicodeChunks(of: longEmoji)
        XCTAssertEqual(whole, [[UInt16]](repeating: Array("👨‍👩‍👧‍👦".utf16), count: 2))
    }
}

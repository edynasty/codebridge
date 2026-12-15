import AppKit
import SwiftUI

/// AppKit NSTextView subclass that preserves active macOS IME composition
/// (marked text such as Pinyin/Kana candidates) across SwiftUI updates and
/// draws its own placeholder without triggering SwiftUI layout passes.
final class IMESafeNSTextView: NSTextView {
    var placeholderString: String = ""
    var placeholderColor: NSColor = NSColor.secondaryLabelColor.withAlphaComponent(0.72)
    var onSubmitShortcut: (() -> Void)?
    var onFocusChange: ((Bool) -> Void)?

    override func draw(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
        guard string.isEmpty, !hasMarkedText(), !placeholderString.isEmpty else { return }

        let insetOrigin = textContainerOrigin
        let linePadding = textContainer?.lineFragmentPadding ?? 5
        let originX = insetOrigin.x + linePadding
        let originY = insetOrigin.y
        let availableWidth = max(0, bounds.width - originX - insetOrigin.x - linePadding)
        let availableHeight = max(0, bounds.height - originY - insetOrigin.y)
        guard availableWidth > 4, availableHeight > 4 else { return }

        let attrs: [NSAttributedString.Key: Any] = [
            .font: font ?? NSFont.systemFont(ofSize: 12.5),
            .foregroundColor: placeholderColor,
        ]
        let rect = NSRect(x: originX, y: originY, width: availableWidth, height: availableHeight)
        NSAttributedString(string: placeholderString, attributes: attrs).draw(in: rect)
    }

    override func setMarkedText(_ string: Any, selectedRange: NSRange, replacementRange: NSRange) {
        super.setMarkedText(string, selectedRange: selectedRange, replacementRange: replacementRange)
        needsDisplay = true
    }

    override func unmarkText() {
        super.unmarkText()
        needsDisplay = true
    }

    override func didChangeText() {
        super.didChangeText()
        needsDisplay = true
    }

    override func becomeFirstResponder() -> Bool {
        let accepted = super.becomeFirstResponder()
        if accepted {
            onFocusChange?(true)
        }
        return accepted
    }

    override func resignFirstResponder() -> Bool {
        let resigned = super.resignFirstResponder()
        if resigned {
            onFocusChange?(false)
        }
        return resigned
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if event.type == .keyDown,
           window?.firstResponder === self {
            let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
            if flags == .command && (event.keyCode == 36 || event.keyCode == 76) {
                if !hasMarkedText() {
                    onSubmitShortcut?()
                }
                return true
            }
        }
        return super.performKeyEquivalent(with: event)
    }
}

/// SwiftUI bridge over `IMESafeNSTextView` so parent view re-renders and
/// background polling never clear or commit an active IME marked-text session.
struct IMESafeTextEditor: NSViewRepresentable {
    @Binding var text: String
    @Binding var isFocused: Bool
    var placeholder: String
    var fontSize: CGFloat = 12.5
    var focusRequestToken: Int = 0
    var onSubmit: () -> Void

    static func syncTextIfSafe(textView: NSTextView, expected: String) {
        // Critical: never overwrite string or selection while macOS IME holds marked text.
        guard !textView.hasMarkedText() else { return }
        guard textView.string != expected else { return }

        let selected = textView.selectedRange()
        textView.string = expected
        let nsLen = (expected as NSString).length
        let loc = min(selected.location, nsLen)
        let len = min(selected.length, max(0, nsLen - loc))
        textView.setSelectedRange(NSRange(location: loc, length: len))
        textView.needsDisplay = true
    }

    static func makeConfiguredTextView(fontSize: CGFloat = 12.5) -> IMESafeNSTextView {
        let storage = NSTextStorage()
        let layoutManager = NSLayoutManager()
        storage.addLayoutManager(layoutManager)

        let container = NSTextContainer(size: NSSize(width: 240, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        layoutManager.addTextContainer(container)

        let textView = IMESafeNSTextView(frame: NSRect(x: 0, y: 0, width: 240, height: 54), textContainer: container)
        textView.minSize = NSSize(width: 0, height: 48)
        textView.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        textView.isVerticallyResizable = true
        textView.isHorizontallyResizable = false
        textView.autoresizingMask = [.width]

        textView.isEditable = true
        textView.isSelectable = true
        textView.isRichText = false
        textView.importsGraphics = false
        textView.allowsUndo = true
        textView.drawsBackground = false
        textView.usesFindBar = false
        textView.isAutomaticQuoteSubstitutionEnabled = false
        textView.isAutomaticDashSubstitutionEnabled = false
        textView.textContainerInset = NSSize(width: 5, height: 6)
        textView.font = NSFont.systemFont(ofSize: fontSize)
        textView.textColor = .labelColor
        textView.insertionPointColor = .labelColor
        return textView
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(parent: self)
    }

    func makeNSView(context: Context) -> NSScrollView {
        let scrollView = NSScrollView()
        scrollView.hasVerticalScroller = true
        scrollView.hasHorizontalScroller = false
        scrollView.autohidesScrollers = true
        scrollView.drawsBackground = false
        scrollView.borderType = .noBorder

        let textView = Self.makeConfiguredTextView(fontSize: fontSize)
        textView.delegate = context.coordinator
        textView.placeholderString = placeholder
        textView.string = text
        textView.onSubmitShortcut = { [weak coordinator = context.coordinator] in
            coordinator?.parent.onSubmit()
        }
        textView.onFocusChange = { [weak coordinator = context.coordinator] focused in
            DispatchQueue.main.async {
                guard let coordinator else { return }
                if coordinator.parent.isFocused != focused {
                    coordinator.parent.isFocused = focused
                }
            }
        }

        scrollView.documentView = textView
        return scrollView
    }

    func updateNSView(_ scrollView: NSScrollView, context: Context) {
        context.coordinator.parent = self
        guard let textView = scrollView.documentView as? IMESafeNSTextView else { return }

        if textView.placeholderString != placeholder {
            textView.placeholderString = placeholder
            textView.needsDisplay = true
        }

        if context.coordinator.lastFocusToken != focusRequestToken {
            context.coordinator.lastFocusToken = focusRequestToken
            if focusRequestToken > 0 {
                DispatchQueue.main.async {
                    textView.window?.makeFirstResponder(textView)
                }
            }
        }

        guard !context.coordinator.isUpdatingFromTextView else { return }
        Self.syncTextIfSafe(textView: textView, expected: text)
    }

    final class Coordinator: NSObject, NSTextViewDelegate {
        var parent: IMESafeTextEditor
        var isUpdatingFromTextView = false
        var lastFocusToken: Int = 0

        init(parent: IMESafeTextEditor) {
            self.parent = parent
        }

        func textDidChange(_ notification: Notification) {
            guard let textView = notification.object as? NSTextView else { return }
            // Wait until IME commits marked text before syncing to SwiftUI state so
            // intermediate pinyin/candidate keystrokes never cause a SwiftUI re-render.
            guard !textView.hasMarkedText() else { return }
            let current = textView.string
            if parent.text != current {
                isUpdatingFromTextView = true
                parent.text = current
                isUpdatingFromTextView = false
            }
        }

        func textDidEndEditing(_ notification: Notification) {
            guard let textView = notification.object as? NSTextView else { return }
            guard !textView.hasMarkedText() else { return }
            let current = textView.string
            if parent.text != current {
                isUpdatingFromTextView = true
                parent.text = current
                isUpdatingFromTextView = false
            }
        }
    }
}

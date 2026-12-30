import AppKit
import SwiftUI

/// Modern SwiftUI-backed activity & run records window presenting LLM MCP
/// tool-call audit details alongside historical Agent runs.
final class RecordsWindowController: NSWindowController, NSWindowDelegate {
    let viewModel: RecordsViewModel
    private var browseGrantsController: RuntimeBrowseGrantsController?
    private var classicInspectorController: RuntimeInspectorController?

    init(viewModel: RecordsViewModel = RecordsViewModel()) {
        self.viewModel = viewModel
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1220, height: 780),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered,
            defer: false
        )
        window.title = L10n.text("records.window.title", fallback: "CodeBridge Records")
        window.titlebarAppearsTransparent = false
        window.toolbarStyle = .unified
        window.minSize = NSSize(width: 960, height: 620)
        window.isReleasedWhenClosed = false
        window.setAccessibilityIdentifier("records.window")
        super.init(window: window)
        window.delegate = self

        viewModel.openBrowseGrantsHandler = { [weak self] in
            self?.presentBrowseGrants()
        }
        viewModel.openClassicInspectorHandler = { [weak self] in
            self?.presentClassicInspector()
        }

        let host = NSHostingController(rootView: RecordsRootView(viewModel: viewModel))
        window.contentViewController = host
        window.center()
    }

    required init?(coder: NSCoder) {
        fatalError("RecordsWindowController requires programmatic initialization")
    }

    func present(expandTelemetry: Bool = false, selectDotMessages: Bool = false) {
        MenuBarController.installEditingMenuIfNeeded()
        if let window, window.contentViewController == nil {
            window.contentViewController = NSHostingController(rootView: RecordsRootView(viewModel: viewModel))
        }
        if selectDotMessages {
            viewModel.selectSidebar(.dotMessages)
        } else if expandTelemetry {
            viewModel.showTelemetryPanel = true
            viewModel.sidebarSelection = .allCalls
            viewModel.activeTab = .toolCalls
        }
        showWindow(nil)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
        viewModel.setAutoRefresh(true)
        if !selectDotMessages {
            viewModel.refreshActiveTab(onlyIfChanged: !viewModel.calls.isEmpty)
        }
    }

    func windowWillClose(_ notification: Notification) {
        viewModel.stopAutoRefresh()
        viewModel.dotViewModel.setPaneVisible(false)
        viewModel.trimMemoryForClosedWindow()
        DispatchQueue.main.async { [weak self] in
            if self?.window?.isVisible == false {
                self?.window?.contentViewController = nil
            }
        }
    }

    private func presentBrowseGrants() {
        if browseGrantsController == nil {
            browseGrantsController = RuntimeBrowseGrantsController()
        }
        browseGrantsController?.present()
    }

    private func presentClassicInspector() {
        if classicInspectorController == nil {
            classicInspectorController = RuntimeInspectorController()
        }
        classicInspectorController?.present()
    }
}

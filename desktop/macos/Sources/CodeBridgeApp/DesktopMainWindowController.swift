import AppKit
import CodeBridgeIPC
import SwiftUI

/// Formal macOS desktop main window with deterministic bidirectional double-click
/// zoom across both detail and sidebar top-bar areas (including windows restored
/// from already-maximized autosaved frames).
private final class DesktopMainWindow: NSWindow {
    private var preZoomUserFrame: NSRect?
    private var zoomedDuringCurrentDoubleClick = false

    private func isEffectivelyMaximized(_ candidate: NSRect) -> Bool {
        guard let visible = (screen ?? NSScreen.main)?.visibleFrame else { return false }
        return abs(candidate.width - visible.width) <= 4
            && abs(candidate.height - visible.height) <= 4
    }

    override func zoom(_ sender: Any?) {
        guard !styleMask.contains(.fullScreen) else { return }
        zoomedDuringCurrentDoubleClick = true
        let currentlyMax = isZoomed || isEffectivelyMaximized(frame)
        if !currentlyMax {
            preZoomUserFrame = frame
            if let visible = (screen ?? NSScreen.main)?.visibleFrame {
                setFrame(visible, display: true, animate: true)
            } else {
                super.zoom(sender)
            }
        } else {
            if let saved = preZoomUserFrame, !isEffectivelyMaximized(saved) {
                setFrame(saved, display: true, animate: true)
                preZoomUserFrame = nil
            } else if let visible = (screen ?? NSScreen.main)?.visibleFrame {
                let w = min(1240, visible.width - 80)
                let h = min(800, visible.height - 80)
                let restored = NSRect(
                    x: round(visible.midX - w / 2),
                    y: round(visible.midY - h / 2),
                    width: w,
                    height: h
                )
                setFrame(restored, display: true, animate: true)
            } else {
                super.zoom(sender)
            }
        }
    }

    private func containsInteractiveDescendant(_ view: NSView) -> Bool {
        for sub in view.subviews {
            if sub is NSControl || sub is NSTextView {
                return true
            }
            let name = String(describing: type(of: sub))
            if name.contains("Hosting") || name.contains("Button") || name.contains("PopUp") || name.contains("Menu") {
                return true
            }
            if containsInteractiveDescendant(sub) {
                return true
            }
        }
        return false
    }

    private func isInteractiveToolbarHit(_ view: NSView) -> Bool {
        var cursor: NSView? = view
        let boundary = contentView?.superview
        while let v = cursor, v !== boundary {
            if v is NSButton || v is NSSegmentedControl || v is NSSlider || v is NSSearchField || v is NSTextView {
                return true
            }
            if let tf = v as? NSTextField, tf.isEditable || tf.isSelectable {
                return true
            }
            let name = String(describing: type(of: v))
            if name.contains("ToolbarItemHosting") || name.contains("PopUp") || name.contains("Button") || name.contains("Menu") {
                return true
            }
            if name.contains("ToolbarItem") && containsInteractiveDescendant(v) {
                return true
            }
            cursor = v.superview
        }
        return false
    }

    override func sendEvent(_ event: NSEvent) {
        if event.type == .leftMouseDown, event.clickCount <= 2 {
            zoomedDuringCurrentDoubleClick = false
        }
        if event.type == .leftMouseUp,
           event.clickCount == 2,
           !zoomedDuringCurrentDoubleClick,
           !styleMask.contains(.fullScreen),
           event.modifierFlags.intersection([.command, .control, .shift]).isEmpty {
            let titlebarHeight = max(frame.height - contentLayoutRect.height, 28)
            if event.locationInWindow.y >= frame.height - titlebarHeight,
               let themeFrame = contentView?.superview,
               let hit = themeFrame.hitTest(event.locationInWindow),
               !isInteractiveToolbarHit(hit) {
                let pref = UserDefaults.standard.string(forKey: "AppleActionOnDoubleClick")
                if pref == "None" {
                    super.sendEvent(event)
                    return
                } else if pref == "Minimize" {
                    performMiniaturize(nil)
                    return
                } else {
                    zoom(nil)
                    return
                }
            }
        }
        super.sendEvent(event)
    }
}

/// Formal macOS desktop main window hosting the unified Apple HIG `NavigationSplitView` workspace.
/// Closing the window hides it while keeping CodeBridge alive in the menu bar / Dock.
final class DesktopMainWindowController: NSWindowController, NSWindowDelegate {
    let viewModel: DesktopWorkspaceViewModel
    private var settingsController: DesktopSettingsWindowController?
    private var browseGrantsController: RuntimeBrowseGrantsController?
    private var classicInspectorController: RuntimeInspectorController?

    @MainActor
    init(viewModel: DesktopWorkspaceViewModel) {
        self.viewModel = viewModel
        let window = DesktopMainWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1240, height: 800),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered,
            defer: false
        )
        window.title = "CodeBridge"
        window.titlebarAppearsTransparent = false
        window.toolbarStyle = .unified
        window.collectionBehavior.insert(.fullScreenPrimary)
        window.minSize = NSSize(width: 860, height: 600)
        window.isReleasedWhenClosed = false
        window.setFrameAutosaveName("CodeBridgeDesktopMainWindow")
        window.setAccessibilityIdentifier("codebridge.desktop.mainWindow")
        super.init(window: window)
        window.delegate = self

        viewModel.recordsViewModel.openBrowseGrantsHandler = { [weak self] in
            self?.presentBrowseGrants()
        }
        viewModel.recordsViewModel.openClassicInspectorHandler = { [weak self] in
            self?.presentClassicInspector()
        }
        viewModel.onOpenBrowseGrants = { [weak self] in
            self?.presentBrowseGrants()
        }
        viewModel.onOpenSettings = { [weak self] in
            self?.presentSettings()
        }

        let host = NSHostingController(rootView: DesktopWorkspaceView(viewModel: viewModel))
        window.contentViewController = host
        if !window.setFrameUsingName("CodeBridgeDesktopMainWindow") {
            window.center()
        }
    }

    required init?(coder: NSCoder) {
        fatalError("DesktopMainWindowController requires programmatic initialization")
    }

    @MainActor
    func present(section: DesktopSection? = nil, expandTelemetry: Bool = false) {
        MenuBarController.installEditingMenuIfNeeded()
        if let section {
            viewModel.selectSection(section)
        }
        if expandTelemetry {
            viewModel.selectSection(.activity)
            viewModel.recordsViewModel.showTelemetryPanel = true
            viewModel.recordsViewModel.sidebarSelection = .allCalls
            viewModel.recordsViewModel.activeTab = .toolCalls
        }
        showWindow(nil)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
        viewModel.windowDidAppear()
    }

    @MainActor
    func presentSettings() {
        if settingsController == nil {
            settingsController = DesktopSettingsWindowController(viewModel: viewModel)
        }
        settingsController?.present()
    }

    @MainActor
    func openCommandPalette() {
        viewModel.toggleCommandPalette()
    }

    @MainActor
    func focusSearch() {
        viewModel.triggerFind()
    }

    @MainActor
    func refreshActiveSection() {
        viewModel.refreshActiveSection()
    }

    @MainActor
    func toggleSidebar() {
        viewModel.requestSidebarToggle()
    }

    func windowWillClose(_ notification: Notification) {
        Task { @MainActor [weak self] in
            self?.viewModel.windowDidClose()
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

// MARK: - Native macOS Settings Window (⌘,)

private enum SettingsTab: String, CaseIterable, Identifiable {
    case general
    case notifications
    case about

    var id: String { rawValue }

    var title: String {
        switch self {
        case .general: return L10n.text("desktop.settings.general", fallback: "General")
        case .notifications: return L10n.text("desktop.settings.notifications", fallback: "Notifications")
        case .about: return L10n.text("desktop.settings.tab.about", fallback: "About")
        }
    }

    var icon: String {
        switch self {
        case .general: return "gearshape"
        case .notifications: return "bell.badge"
        case .about: return "info.circle"
        }
    }
}

final class DesktopSettingsWindowController: NSWindowController {
    private let viewModel: DesktopWorkspaceViewModel

    @MainActor
    init(viewModel: DesktopWorkspaceViewModel) {
        self.viewModel = viewModel
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 560, height: 470),
            styleMask: [.titled, .closable, .resizable],
            backing: .buffered,
            defer: false
        )
        window.title = L10n.text("desktop.settings.title", fallback: "Settings")
        window.minSize = NSSize(width: 520, height: 420)
        window.isReleasedWhenClosed = false
        window.setAccessibilityIdentifier("codebridge.desktop.settingsWindow")
        super.init(window: window)
        let host = NSHostingController(rootView: DesktopSettingsView(viewModel: viewModel, onClose: { [weak self] in
            self?.window?.performClose(nil)
        }))
        window.contentViewController = host
        window.center()
    }

    required init?(coder: NSCoder) {
        fatalError("DesktopSettingsWindowController requires programmatic initialization")
    }

    @MainActor
    func present() {
        MenuBarController.installEditingMenuIfNeeded()
        viewModel.refreshNotificationStatus()
        showWindow(nil)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }
}

private struct DesktopSettingsView: View {
    @ObservedObject var viewModel: DesktopWorkspaceViewModel
    @ObservedObject var preferences: DesktopPreferences
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var selectedTab: SettingsTab = .general
    let onClose: () -> Void

    @MainActor
    init(viewModel: DesktopWorkspaceViewModel, onClose: @escaping () -> Void) {
        self.viewModel = viewModel
        self.preferences = viewModel.preferences
        self.onClose = onClose
    }

    private var appVersion: String {
        let short = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.1.0"
        let build = Bundle.main.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "-"
        return "\(short) (\(build))"
    }

    private static let cachedSigningSummary: String = {
        if let id = PeerIdentity.signingIdentity(pid: getpid()) {
            return id.description
        }
        return L10n.text("desktop.settings.unsigned", fallback: "Unsigned development build")
    }()

    private var signingSummary: String {
        Self.cachedSigningSummary
    }

    var body: some View {
        VStack(spacing: 0) {
            CBSegmentedTabBar(
                items: SettingsTab.allCases.map {
                    CBTabItem(id: $0, title: $0.title, icon: $0.icon)
                },
                selection: $selectedTab
            )
            .padding(.horizontal, CBSpacing.xxl)
            .padding(.top, CBSpacing.xl)
            .padding(.bottom, CBSpacing.md)

            Divider().opacity(0.6)

            Form {
                switch selectedTab {
                case .general:
                    generalSection
                case .notifications:
                    notificationsSection
                case .about:
                    aboutSection
                }
            }
            .formStyle(.grouped)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(minWidth: 520, idealWidth: 560, minHeight: 420, idealHeight: 470)
        .background {
            Button("") { onClose() }
                .keyboardShortcut(.cancelAction)
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
        }
        .onAppear {
            viewModel.refreshNotificationStatus()
        }
    }

    private var generalSection: some View {
        Section(L10n.text("desktop.settings.general", fallback: "General")) {
            Picker(
                L10n.text("desktop.settings.appearance", fallback: "Appearance"),
                selection: $preferences.appearanceMode
            ) {
                Text(L10n.text("desktop.settings.appearance.system", fallback: "System"))
                    .tag(DesktopAppearanceMode.system)
                Text(L10n.text("desktop.settings.appearance.light", fallback: "Light"))
                    .tag(DesktopAppearanceMode.light)
                Text(L10n.text("desktop.settings.appearance.dark", fallback: "Dark"))
                    .tag(DesktopAppearanceMode.dark)
            }
            .pickerStyle(.segmented)

            Toggle(
                L10n.text("desktop.settings.show_dock", fallback: "Show CodeBridge in Dock and App Switcher"),
                isOn: $preferences.showDockIcon
            )
            Toggle(
                L10n.text("desktop.settings.open_on_launch", fallback: "Open main window on launch"),
                isOn: $preferences.openMainWindowOnLaunch
            )
            Toggle(
                L10n.text("desktop.settings.show_onboarding", fallback: "Show setup checklist in Overview"),
                isOn: Binding(
                    get: { !preferences.onboardingDismissed },
                    set: { preferences.onboardingDismissed = !$0 }
                )
            )
        }
    }

    private var notificationsSection: some View {
        Section(L10n.text("desktop.settings.notifications", fallback: "Notifications")) {
            LabeledContent(L10n.text("desktop.settings.notifications.system_status", fallback: "macOS System Permission")) {
                HStack(spacing: CBSpacing.md) {
                    CBStatusBadge(
                        text: viewModel.notificationStatusText,
                        tint: viewModel.notificationAuthState == .authorized
                            ? CBColor.positive
                            : (viewModel.notificationAuthState == .denied ? CBColor.danger : CBColor.warning),
                        compact: true
                    )
                    if viewModel.notificationAuthState == .denied {
                        Button(L10n.text("desktop.tcc.open_settings", fallback: "System Settings")) {
                            viewModel.openSystemNotificationSettings()
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    } else if viewModel.notificationAuthState != .authorized {
                        Button(L10n.text("desktop.settings.notifications.enable_btn", fallback: "Enable Notifications")) {
                            viewModel.requestNotificationPermission()
                        }
                        .cbPrimaryButton()
                        .controlSize(.small)
                    }
                }
            }

            Toggle(
                L10n.text("desktop.settings.notifications.completions", fallback: "Notify when tasks or runs complete"),
                isOn: $preferences.notifyTaskCompletions
            )
            Toggle(
                L10n.text("desktop.settings.notifications.messages", fallback: "Notify on incoming messages and hooks"),
                isOn: $preferences.notifyMessages
            )
            Toggle(
                L10n.text("desktop.settings.notifications.sound", fallback: "Play notification sound"),
                isOn: $preferences.notifySound
            )

            HStack(spacing: CBSpacing.md) {
                Button(L10n.text("desktop.settings.notifications.test_btn", fallback: "Send Test Notification")) {
                    viewModel.sendTestNotification()
                }
                .cbSecondaryButton()
                .controlSize(.small)

                Button(L10n.text("desktop.tcc.open_settings", fallback: "System Settings")) {
                    viewModel.openSystemNotificationSettings()
                }
                .cbSecondaryButton()
                .controlSize(.small)

                Spacer()
            }

            if let fb = viewModel.notificationFeedback, !fb.isEmpty {
                Text(fb)
                    .font(.system(size: 12))
                    .foregroundStyle(viewModel.notificationFeedbackIsError ? CBColor.danger : CBColor.positive)
                    .fixedSize(horizontal: false, vertical: true)
                    .task(id: "\(viewModel.notificationFeedbackIsError)|\(fb)") {
                        guard !viewModel.notificationFeedbackIsError else { return }
                        try? await Task.sleep(nanoseconds: 4_000_000_000)
                        guard !Task.isCancelled else { return }
                        CBMotion.perform(reduceMotion: reduceMotion, CBMotion.emphasis) {
                            if viewModel.notificationFeedback == fb && !viewModel.notificationFeedbackIsError {
                                viewModel.notificationFeedback = nil
                            }
                        }
                    }
            }
        }
    }

    private var aboutSection: some View {
        Section(L10n.text("desktop.settings.about", fallback: "About & Diagnostics")) {
            LabeledContent(L10n.text("desktop.settings.version", fallback: "Version")) {
                Text(appVersion)
                    .font(.system(size: 12, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
            }
            LabeledContent(L10n.text("desktop.settings.signing", fallback: "Code Signature")) {
                Text(signingSummary)
                    .font(.system(size: 11.5, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
                    .multilineTextAlignment(.trailing)
                    .textSelection(.enabled)
            }
            LabeledContent(L10n.text("desktop.settings.data_dir", fallback: "Data Directory")) {
                Button(L10n.text("desktop.projects.reveal", fallback: "Reveal")) {
                    viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory)
                }
                .cbSecondaryButton()
                .controlSize(.small)
            }
            LabeledContent(L10n.text("desktop.connections.open_logs", fallback: "Open Logs Folder")) {
                Button(L10n.text("desktop.projects.reveal", fallback: "Reveal")) {
                    viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory + "/logs")
                }
                .cbSecondaryButton()
                .controlSize(.small)
            }
        }
    }
}

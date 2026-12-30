import AppKit
import CodeBridgeIPC
import Darwin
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
        viewModel.onOpenUpdateSettings = { [weak self] in
            self?.presentSettings(tab: .about, autoCheckUpdates: true)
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
    private func ensureContentViewInstalled() {
        guard let window, window.contentViewController == nil else { return }
        window.contentViewController = NSHostingController(rootView: DesktopWorkspaceView(viewModel: viewModel))
    }

    @MainActor
    func present(section: DesktopSection? = nil, expandTelemetry: Bool = false) {
        MenuBarController.installEditingMenuIfNeeded()
        ensureContentViewInstalled()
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
    func presentSettings(tab: SettingsTab? = nil, autoCheckUpdates: Bool = false) {
        if let tab {
            viewModel.requestedSettingsTab = tab
        }
        if settingsController == nil {
            settingsController = DesktopSettingsWindowController(viewModel: viewModel)
        }
        settingsController?.present()
        if autoCheckUpdates {
            viewModel.checkForUpdates()
        }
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
            guard let self else { return }
            self.viewModel.windowDidClose()
            // Tear down the SwiftUI AttributeGraph & CoreAnimation backing stores
            // while closed to the menu bar; `present(...)` re-installs cleanly.
            if self.window?.isVisible == false {
                self.window?.contentViewController = nil
                DispatchQueue.main.async {
                    _ = malloc_zone_pressure_relief(nil, 0)
                }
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

// MARK: - Native macOS Settings Window (⌘,)

enum SettingsTab: String, CaseIterable, Identifiable {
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
            contentRect: NSRect(x: 0, y: 0, width: 580, height: 520),
            styleMask: [.titled, .closable, .resizable],
            backing: .buffered,
            defer: false
        )
        window.title = L10n.text("desktop.settings.title", fallback: "Settings")
        window.minSize = NSSize(width: 520, height: 460)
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
        if HostIPCPaths.isUnsignedDevBundle() {
            return L10n.text("desktop.settings.unsigned_local_ipc", fallback: "Unsigned mode (same-user local IPC)")
        }
        if let id = PeerIdentity.signingIdentity(pid: getpid()), !id.isAdHoc, !(id.teamIdentifier ?? "").isEmpty {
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
        .frame(minWidth: 520, idealWidth: 580, minHeight: 460, idealHeight: 520)
        .background {
            Button("") { onClose() }
                .keyboardShortcut(.cancelAction)
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
        }
        .onAppear {
            viewModel.refreshNotificationStatus()
            if let requested = viewModel.requestedSettingsTab {
                selectedTab = requested
                viewModel.requestedSettingsTab = nil
            }
        }
        .onChange(of: viewModel.requestedSettingsTab) { next in
            if let next {
                selectedTab = next
                viewModel.requestedSettingsTab = nil
            }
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
        Group {
            softwareUpdateSection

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

    private var softwareUpdateSection: some View {
        Section(L10n.text("desktop.update.section", fallback: "Software Update")) {
            VStack(alignment: .leading, spacing: CBSpacing.md) {
                HStack(alignment: .center, spacing: CBSpacing.md) {
                    Text(L10n.text("desktop.update.direct_note", fallback: "Checks and updates directly from GitHub Releases with SHA-256 verification (no GitHub API)."))
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(minWidth: 0, maxWidth: .infinity, alignment: .leading)

                    updateStatusBadge
                }

                updateStatusDetailView

                if case .downloading(_, let downloaded, let total) = viewModel.updatePhase {
                    if total > 0 {
                        ProgressView(value: Double(downloaded), total: Double(total))
                            .progressViewStyle(.linear)
                    } else {
                        ProgressView()
                            .progressViewStyle(.linear)
                    }
                } else if case .checking = viewModel.updatePhase {
                    ProgressView()
                        .progressViewStyle(.linear)
                } else if case .verifying = viewModel.updatePhase {
                    ProgressView()
                        .progressViewStyle(.linear)
                } else if case .resigning = viewModel.updatePhase {
                    ProgressView()
                        .progressViewStyle(.linear)
                } else if case .installing = viewModel.updatePhase {
                    ProgressView()
                        .progressViewStyle(.linear)
                }

                if let res = viewModel.updatePhase.latestResult,
                   res.updateAvailable,
                   res.installMode == .signedMismatchDownloadOnly {
                    VStack(alignment: .leading, spacing: 6) {
                        Text(L10n.text("desktop.update.signed_rebuild_label", fallback: "Signed local upgrade command:"))
                            .font(.system(size: 11.5, weight: .medium))
                            .foregroundStyle(.secondary)
                        CBCopyableChip(value: "git pull && make deploy-macos")
                    }
                }

                if let notes = viewModel.updatePhase.latestResult?.releaseNotes, !notes.isEmpty {
                    Text(notes)
                        .font(.system(size: 11.5))
                        .foregroundStyle(.secondary)
                        .lineLimit(4)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(8)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(
                            RoundedRectangle(cornerRadius: 8, style: .continuous)
                                .fill(Color.primary.opacity(0.04))
                        )
                }

                CBWrapLayout(spacing: CBSpacing.md, lineSpacing: CBSpacing.sm) {
                    Button {
                        viewModel.checkForUpdates()
                    } label: {
                        Label(
                            L10n.text("desktop.update.check_btn", fallback: "Check for Updates"),
                            systemImage: "arrow.triangle.2.circlepath"
                        )
                    }
                    .cbSecondaryButton()
                    .controlSize(.small)
                    .disabled(viewModel.updatePhase.isBusy)

                    if let res = viewModel.updatePhase.latestResult,
                       res.updateAvailable,
                       res.asset != nil,
                       !viewModel.updatePhase.isBusy {
                        Button {
                            viewModel.startUpdateInstallOrDownload()
                        } label: {
                            Label(
                                res.installMode.supportsDirectUpdate
                                    ? L10n.format("desktop.update.update_to_fmt", fallback: "Update to %@", res.latestTag)
                                    : L10n.format("desktop.update.download_to_fmt", fallback: "Download %@", res.latestTag),
                                systemImage: "arrow.down.circle.fill"
                            )
                        }
                        .cbPrimaryButton()
                        .controlSize(.small)
                    }

                    if case .downloading = viewModel.updatePhase {
                        Button(L10n.text("common.cancel", fallback: "Cancel")) {
                            viewModel.cancelUpdateOperation()
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    }

                    if case .downloadedToFinder(_, let fileURL) = viewModel.updatePhase {
                        Button {
                            viewModel.revealDownloadedUpdate(fileURL)
                        } label: {
                            Label(
                                L10n.text("desktop.update.show_in_finder", fallback: "Show in Finder"),
                                systemImage: "folder"
                            )
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    }

                    if viewModel.updatePhase.latestResult != nil {
                        Button {
                            viewModel.openLatestReleasePage()
                        } label: {
                            Label(
                                L10n.text("desktop.update.release_notes", fallback: "Release Notes"),
                                systemImage: "arrow.up.right.square"
                            )
                        }
                        .cbSecondaryButton()
                        .controlSize(.small)
                    }
                }
            }
            .padding(.vertical, 2)
        }
    }

    @ViewBuilder
    private var updateStatusBadge: some View {
        switch viewModel.updatePhase {
        case .idle:
            CBStatusBadge(text: "v\(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0.1.0")", tint: CBColor.neutral, compact: true)
        case .checking:
            CBStatusBadge(text: L10n.text("desktop.update.checking", fallback: "Checking…"), tint: CBColor.info, compact: true)
        case .upToDate:
            CBStatusBadge(text: L10n.text("desktop.update.up_to_date", fallback: "Up to Date"), tint: CBColor.positive, compact: true)
        case .available(let res):
            CBStatusBadge(
                text: L10n.format("desktop.update.available_badge_fmt", fallback: "Update %@", res.latestTag),
                tint: CBColor.positive,
                compact: true
            )
        case .downloading(_, let downloaded, let total):
            let pct = total > 0 ? Int((Double(downloaded) / Double(total)) * 100.0) : 0
            CBStatusBadge(text: total > 0 ? "\(min(99, pct))%" : ByteCountFormatter.string(fromByteCount: downloaded, countStyle: .file), tint: CBColor.warning, compact: true)
        case .verifying:
            CBStatusBadge(text: "SHA-256", tint: CBColor.warning, compact: true)
        case .resigning:
            CBStatusBadge(text: L10n.text("desktop.update.resigning_badge", fallback: "Signing"), tint: CBColor.info, compact: true)
        case .installing, .restarting:
            CBStatusBadge(text: L10n.text("desktop.update.update_now", fallback: "Updating"), tint: CBColor.info, compact: true)
        case .downloadedToFinder(let res, _):
            CBStatusBadge(text: res.latestTag, tint: CBColor.positive, compact: true)
        case .failed:
            CBStatusBadge(text: L10n.text("common.partial", fallback: "Error"), tint: CBColor.danger, compact: true)
        }
    }

    @ViewBuilder
    private var updateStatusDetailView: some View {
        switch viewModel.updatePhase {
        case .idle:
            Text(L10n.text("desktop.update.idle_hint", fallback: "Click Check for Updates to query the latest GitHub Release directly."))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        case .checking:
            Text(L10n.text("desktop.update.checking", fallback: "Checking GitHub Releases…"))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
        case .upToDate(let res):
            Text(
                res.aheadOfLatest
                    ? L10n.format("desktop.update.ahead_detail_fmt", fallback: "Running %@ (ahead of latest published release %@).", res.currentVersion, res.latestTag)
                    : L10n.format("desktop.update.up_to_date_detail_fmt", fallback: "CodeBridge %@ is the latest published release.", res.latestTag)
            )
            .font(.system(size: 12))
            .foregroundStyle(CBColor.positive)
            .fixedSize(horizontal: false, vertical: true)
        case .available(let res):
            let detail: String = {
                switch res.installMode {
                case .directAppSwap:
                    return L10n.format(
                        "desktop.update.available_direct_fmt",
                        fallback: "Ready to download %@ directly from GitHub Releases, verify SHA-256, and update automatically.",
                        res.asset?.name ?? res.latestTag
                    )
                case .directResignAndSwap:
                    return L10n.format(
                        "desktop.update.available_resign_fmt",
                        fallback: "Ready to download %@ directly from GitHub Releases, verify SHA-256, re-sign locally with your Apple certificate (Team %@), and update automatically while preserving TCC & signed IPC.",
                        res.asset?.name ?? res.latestTag,
                        res.resignIdentity?.teamID ?? "-"
                    )
                case .signedMismatchDownloadOnly:
                    return L10n.format(
                        "desktop.update.available_signed_mismatch_fmt",
                        fallback: "Release %@ only publishes an unsigned-dev macOS package, while this Mac runs a signed CodeBridge.app. To preserve macOS TCC and signed Host IPC, download the verified DMG below or rebuild locally with your Apple certificate.",
                        res.latestTag
                    )
                case .downloadToDownloadsOnly:
                    return L10n.format(
                        "desktop.update.available_download_only_fmt",
                        fallback: "Ready to download %@ directly from GitHub Releases with SHA-256 verification into Downloads.",
                        res.asset?.name ?? res.latestTag
                    )
                case .noMatchingAsset:
                    return L10n.format(
                        "desktop.update.no_asset_fmt",
                        fallback: "Release %@ does not include a matching macOS package for this architecture.",
                        res.latestTag
                    )
                }
            }()
            Text(detail)
                .font(.system(size: 12))
                .foregroundStyle(res.installMode.supportsDirectUpdate ? CBColor.positive : .secondary)
                .fixedSize(horizontal: false, vertical: true)
        case .downloading(let res, let downloaded, let total):
            let progressText: String = {
                let dl = ByteCountFormatter.string(fromByteCount: downloaded, countStyle: .file)
                if total > 0 {
                    let tot = ByteCountFormatter.string(fromByteCount: total, countStyle: .file)
                    return "\(dl) / \(tot)"
                }
                return dl
            }()
            Text(L10n.format("desktop.update.downloading_fmt", fallback: "Downloading %@ (%@)…", res.asset?.name ?? res.latestTag, progressText))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
                .monospacedDigit()
        case .verifying(let res):
            Text(L10n.format("desktop.update.verifying_fmt", fallback: "Verifying SHA-256 checksum of %@…", res.asset?.name ?? res.latestTag))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
        case .resigning(let res):
            Text(L10n.format("desktop.update.resigning_fmt", fallback: "Re-signing %@ with local Apple certificate (Team %@)…", res.latestTag, res.resignIdentity?.teamID ?? "-"))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
        case .installing(let res):
            Text(L10n.format("desktop.update.installing_fmt", fallback: "Installing %@…", res.latestTag))
                .font(.system(size: 12))
                .foregroundStyle(.secondary)
        case .restarting(let res):
            Text(L10n.format("desktop.update.restarting_fmt", fallback: "Update %@ installed. Relaunching CodeBridge…", res.latestTag))
                .font(.system(size: 12))
                .foregroundStyle(CBColor.positive)
        case .downloadedToFinder(_, let fileURL):
            Text(L10n.format("desktop.update.downloaded_fmt", fallback: "Verified package saved to %@.", fileURL.path))
                .font(.system(size: 12))
                .foregroundStyle(CBColor.positive)
                .fixedSize(horizontal: false, vertical: true)
        case .failed(let message, _):
            Text(message)
                .font(.system(size: 12))
                .foregroundStyle(CBColor.danger)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

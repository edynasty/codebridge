import AppKit
import CodeBridgeIPC
import SwiftUI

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
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1240, height: 800),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered,
            defer: false
        )
        window.title = "CodeBridge"
        window.titlebarAppearsTransparent = true
        window.toolbarStyle = .unified
        window.minSize = NSSize(width: 980, height: 640)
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

final class DesktopSettingsWindowController: NSWindowController {
    private let viewModel: DesktopWorkspaceViewModel

    @MainActor
    init(viewModel: DesktopWorkspaceViewModel) {
        self.viewModel = viewModel
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 560, height: 610),
            styleMask: [.titled, .closable],
            backing: .buffered,
            defer: false
        )
        window.title = L10n.text("desktop.settings.title", fallback: "Settings")
        window.isReleasedWhenClosed = false
        window.setAccessibilityIdentifier("codebridge.desktop.settingsWindow")
        super.init(window: window)
        let host = NSHostingController(rootView: DesktopSettingsView(viewModel: viewModel))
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

    @MainActor
    init(viewModel: DesktopWorkspaceViewModel) {
        self.viewModel = viewModel
        self.preferences = viewModel.preferences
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
        Form {
            Section(L10n.text("desktop.settings.general", fallback: "General")) {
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

            Section(L10n.text("desktop.settings.notifications", fallback: "Notifications")) {
                LabeledContent(L10n.text("desktop.settings.notifications.system_status", fallback: "macOS System Permission")) {
                    HStack(spacing: 8) {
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
                            .controlSize(.small)
                        } else if viewModel.notificationAuthState != .authorized {
                            Button(L10n.text("desktop.settings.notifications.enable_btn", fallback: "Enable Notifications")) {
                                viewModel.requestNotificationPermission()
                            }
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

                HStack(spacing: 8) {
                    Button(L10n.text("desktop.settings.notifications.test_btn", fallback: "Send Test Notification")) {
                        viewModel.sendTestNotification()
                    }
                    .controlSize(.small)

                    Button(L10n.text("desktop.tcc.open_settings", fallback: "System Settings")) {
                        viewModel.openSystemNotificationSettings()
                    }
                    .controlSize(.small)

                    Spacer()
                }

                if let fb = viewModel.notificationFeedback, !fb.isEmpty {
                    Text(fb)
                        .font(.system(size: 11.5))
                        .foregroundStyle(viewModel.notificationFeedbackIsError ? CBColor.danger : CBColor.positive)
                        .fixedSize(horizontal: false, vertical: true)
                        .task(id: "\(viewModel.notificationFeedbackIsError)|\(fb)") {
                            guard !viewModel.notificationFeedbackIsError else { return }
                            try? await Task.sleep(nanoseconds: 4_000_000_000)
                            guard !Task.isCancelled else { return }
                            withAnimation(.easeOut(duration: 0.2)) {
                                if viewModel.notificationFeedback == fb && !viewModel.notificationFeedbackIsError {
                                    viewModel.notificationFeedback = nil
                                }
                            }
                        }
                }
            }

            Section(L10n.text("desktop.settings.about", fallback: "About & Diagnostics")) {
                LabeledContent(L10n.text("desktop.settings.version", fallback: "Version")) {
                    Text(appVersion)
                        .font(.system(size: 12, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                }
                LabeledContent(L10n.text("desktop.settings.signing", fallback: "Code Signature")) {
                    Text(signingSummary)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .multilineTextAlignment(.trailing)
                        .textSelection(.enabled)
                }
                LabeledContent(L10n.text("desktop.settings.data_dir", fallback: "Data Directory")) {
                    Button(L10n.text("desktop.projects.reveal", fallback: "Reveal")) {
                        viewModel.revealInFinder(HostIPCPaths.applicationSupportDirectory)
                    }
                    .controlSize(.small)
                }
            }
        }
        .formStyle(.grouped)
        .frame(width: 560, height: 610)
        .onAppear {
            viewModel.refreshNotificationStatus()
        }
    }
}

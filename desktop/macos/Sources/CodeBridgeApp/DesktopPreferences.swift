import AppKit
import CodeBridgeIPC
import Combine
import Foundation

/// Top-level sections in the unified native macOS CodeBridge desktop window.
enum DesktopSection: String, CaseIterable, Identifiable, Hashable {
    case overview
    case activity
    case messages
    case projects
    case permissions
    case connections

    var id: String { rawValue }

    var title: String {
        switch self {
        case .overview:
            return L10n.text("desktop.nav.overview", fallback: "Overview")
        case .activity:
            return L10n.text("desktop.nav.activity", fallback: "Activity")
        case .messages:
            return L10n.text("desktop.nav.messages", fallback: "Messages")
        case .projects:
            return L10n.text("desktop.nav.projects", fallback: "Projects")
        case .permissions:
            return L10n.text("desktop.nav.permissions", fallback: "Permissions")
        case .connections:
            return L10n.text("desktop.nav.connections", fallback: "Connections")
        }
    }

    var symbolName: String {
        switch self {
        case .overview: return "gauge.with.dots.needle.67percent"
        case .activity: return "waveform.path.ecg"
        case .messages: return "bubble.left.and.bubble.right"
        case .projects: return "folder"
        case .permissions: return "lock.shield"
        case .connections: return "network"
        }
    }

    var shortcutKey: String {
        switch self {
        case .overview: return "1"
        case .activity: return "2"
        case .messages: return "3"
        case .projects: return "4"
        case .permissions: return "5"
        case .connections: return "6"
        }
    }

    var accessibilityID: String {
        "desktop.nav.\(rawValue)"
    }

    static var workspaceSections: [DesktopSection] {
        [.overview, .activity, .messages, .projects]
    }

    static var systemSections: [DesktopSection] {
        [.permissions, .connections]
    }
}

/// Persistent desktop presentation preferences for CodeBridge.app.
final class DesktopPreferences: ObservableObject {
    static let shared = DesktopPreferences()

    private enum Keys {
        static let showDockIcon = "CodeBridge.Desktop.ShowDockIcon"
        static let openMainWindowOnLaunch = "CodeBridge.Desktop.OpenMainWindowOnLaunch"
        static let onboardingDismissed = "CodeBridge.Desktop.OnboardingDismissed"
        static let mcpAllowComputer = "CodeBridge.Desktop.MCPAllowComputer"
    }

    private let defaults: UserDefaults

    @Published var showDockIcon: Bool {
        didSet {
            defaults.set(showDockIcon, forKey: Keys.showDockIcon)
            Self.applyActivationPolicy(showDockIcon: showDockIcon)
        }
    }

    @Published var openMainWindowOnLaunch: Bool {
        didSet {
            defaults.set(openMainWindowOnLaunch, forKey: Keys.openMainWindowOnLaunch)
        }
    }

    @Published var onboardingDismissed: Bool {
        didSet {
            defaults.set(onboardingDismissed, forKey: Keys.onboardingDismissed)
        }
    }

    @Published var mcpAllowComputer: Bool {
        didSet {
            defaults.set(mcpAllowComputer, forKey: Keys.mcpAllowComputer)
        }
    }

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        defaults.register(defaults: [
            Keys.showDockIcon: true,
            Keys.openMainWindowOnLaunch: true,
            Keys.onboardingDismissed: false,
            Keys.mcpAllowComputer: false,
        ])
        self.showDockIcon = defaults.bool(forKey: Keys.showDockIcon)
        self.openMainWindowOnLaunch = defaults.bool(forKey: Keys.openMainWindowOnLaunch)
        self.onboardingDismissed = defaults.bool(forKey: Keys.onboardingDismissed)
        self.mcpAllowComputer = defaults.bool(forKey: Keys.mcpAllowComputer)
    }

    /// Applies `.regular` (Dock icon + Cmd+Tab + full menu bar) or `.accessory` (menu bar only).
    /// Restricted modes (`.runtimeOnly` / `.approvalsOnly`) and headless CLI flags must stay `.accessory`.
    static func desiredActivationPolicy(
        mode: AppLaunchMode,
        arguments: [String] = CommandLine.arguments,
        showDockIcon: Bool = DesktopPreferences.shared.showDockIcon
    ) -> NSApplication.ActivationPolicy {
        guard mode.hasComputerHost else { return .accessory }
        let headlessFlags = [
            "--snapshot-tunnel-window",
            "--phase0b-self-synthetic",
            "--phase0b-request-permission",
            "--phase0b-probe",
            "--phase0-probe",
        ]
        if arguments.contains(where: { headlessFlags.contains($0) }) {
            return .accessory
        }
        return showDockIcon ? .regular : .accessory
    }

    static func applyActivationPolicy(showDockIcon: Bool) {
        guard let app = NSApp else { return }
        let target: NSApplication.ActivationPolicy = showDockIcon ? .regular : .accessory
        if app.activationPolicy() != target {
            _ = app.setActivationPolicy(target)
            if target == .regular {
                app.activate(ignoringOtherApps: true)
            }
        }
    }
}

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
    case hub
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
        case .hub:
            return L10n.text("desktop.nav.hub", fallback: "Hub")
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
        case .hub: return "point.3.connected.trianglepath.dotted"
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
        case .hub: return "5"
        case .permissions: return "6"
        case .connections: return "7"
        }
    }

    var accessibilityID: String {
        "desktop.nav.\(rawValue)"
    }

    static var workspaceSections: [DesktopSection] {
        [.overview, .activity, .messages, .projects]
    }

    static var systemSections: [DesktopSection] {
        [.hub, .permissions, .connections]
    }
}

/// User-selectable macOS appearance mode for CodeBridge.
enum DesktopAppearanceMode: String, CaseIterable, Identifiable {
    case system
    case light
    case dark

    var id: String { rawValue }
}

/// Persistent desktop presentation preferences for CodeBridge.app.
final class DesktopPreferences: ObservableObject {
    static let shared = DesktopPreferences()

    private enum Keys {
        static let showDockIcon = "CodeBridge.Desktop.ShowDockIcon"
        static let openMainWindowOnLaunch = "CodeBridge.Desktop.OpenMainWindowOnLaunch"
        static let onboardingDismissed = "CodeBridge.Desktop.OnboardingDismissed"
        static let appearanceMode = "CodeBridge.Desktop.AppearanceMode"
        static let mcpAllowComputer = "CodeBridge.Desktop.MCPAllowComputer"
        static let notifyTaskCompletions = "CodeBridge.Desktop.NotifyTaskCompletions"
        static let notifyMessages = "CodeBridge.Desktop.NotifyMessages"
        static let notifySound = "CodeBridge.Desktop.NotifySound"
        static let notificationPromptDismissed = "CodeBridge.Desktop.NotificationPromptDismissed"
        static let cfBIC1010TipDismissed = "CodeBridge.Desktop.CFBIC1010TipDismissed"
        static let embeddedTokenScope = "CodeBridge.Desktop.EmbeddedTokenScope"
        static let connectedAppNotes = "CodeBridge.Desktop.ConnectedAppNotes"
    }

    private let defaults: UserDefaults

    @Published var showDockIcon: Bool {
        didSet {
            defaults.set(showDockIcon, forKey: Keys.showDockIcon)
            Self.applyActivationPolicy(showDockIcon: showDockIcon)
        }
    }

    @Published var appearanceMode: DesktopAppearanceMode {
        didSet {
            defaults.set(appearanceMode.rawValue, forKey: Keys.appearanceMode)
            Self.applyAppearance(appearanceMode)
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

    @Published var notifyTaskCompletions: Bool {
        didSet {
            defaults.set(notifyTaskCompletions, forKey: Keys.notifyTaskCompletions)
        }
    }

    @Published var notifyMessages: Bool {
        didSet {
            defaults.set(notifyMessages, forKey: Keys.notifyMessages)
        }
    }

    @Published var notifySound: Bool {
        didSet {
            defaults.set(notifySound, forKey: Keys.notifySound)
        }
    }

    @Published var notificationPromptDismissed: Bool {
        didSet {
            defaults.set(notificationPromptDismissed, forKey: Keys.notificationPromptDismissed)
        }
    }

    @Published var cfBIC1010TipDismissed: Bool {
        didSet {
            defaults.set(cfBIC1010TipDismissed, forKey: Keys.cfBIC1010TipDismissed)
        }
    }

    /// Explicitly chosen Embedded HTTP MCP Bearer token scope ("local_mcp" or "remote_ai"),
    /// or nil when the user has not chosen one yet so the UI can auto-default to "remote_ai"
    /// when Cloudflare Tunnel or remote tokens are active.
    @Published var embeddedTokenScope: String? {
        didSet {
            if let scope = embeddedTokenScope, scope == "local_mcp" || scope == "remote_ai" {
                defaults.set(scope, forKey: Keys.embeddedTokenScope)
            } else {
                defaults.removeObject(forKey: Keys.embeddedTokenScope)
            }
        }
    }

    /// Optional local account remarks for non-OAuth connected apps (such as
    /// OpenAI Tunnel or Bearer HTTP clients), keyed by `UnifiedConnectedApp.id`.
    @Published var connectedAppNotes: [String: String] {
        didSet {
            if connectedAppNotes.isEmpty {
                defaults.removeObject(forKey: Keys.connectedAppNotes)
            } else {
                defaults.set(connectedAppNotes, forKey: Keys.connectedAppNotes)
            }
        }
    }

    func setConnectedAppNote(_ raw: String, for appID: String) {
        let cleaned = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        var next = connectedAppNotes
        if cleaned.isEmpty {
            next.removeValue(forKey: appID)
        } else {
            next[appID] = String(cleaned.prefix(80))
        }
        if next != connectedAppNotes {
            connectedAppNotes = next
        }
    }

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        defaults.register(defaults: [
            Keys.showDockIcon: true,
            Keys.openMainWindowOnLaunch: true,
            Keys.onboardingDismissed: false,
            Keys.appearanceMode: DesktopAppearanceMode.system.rawValue,
            Keys.mcpAllowComputer: false,
            Keys.notifyTaskCompletions: true,
            Keys.notifyMessages: true,
            Keys.notifySound: true,
            Keys.notificationPromptDismissed: false,
            Keys.cfBIC1010TipDismissed: false,
        ])
        self.showDockIcon = defaults.bool(forKey: Keys.showDockIcon)
        self.appearanceMode = DesktopAppearanceMode(rawValue: defaults.string(forKey: Keys.appearanceMode) ?? "") ?? .system
        self.openMainWindowOnLaunch = defaults.bool(forKey: Keys.openMainWindowOnLaunch)
        self.onboardingDismissed = defaults.bool(forKey: Keys.onboardingDismissed)
        self.mcpAllowComputer = defaults.bool(forKey: Keys.mcpAllowComputer)
        self.notifyTaskCompletions = defaults.bool(forKey: Keys.notifyTaskCompletions)
        self.notifyMessages = defaults.bool(forKey: Keys.notifyMessages)
        self.notifySound = defaults.bool(forKey: Keys.notifySound)
        self.notificationPromptDismissed = defaults.bool(forKey: Keys.notificationPromptDismissed)
        self.cfBIC1010TipDismissed = defaults.bool(forKey: Keys.cfBIC1010TipDismissed)
        let storedScope = defaults.string(forKey: Keys.embeddedTokenScope)
        if storedScope == "local_mcp" || storedScope == "remote_ai" {
            self.embeddedTokenScope = storedScope
        } else {
            self.embeddedTokenScope = nil
        }
        self.connectedAppNotes = (defaults.dictionary(forKey: Keys.connectedAppNotes) as? [String: String]) ?? [:]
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

    static func applyAppearance(_ mode: DesktopAppearanceMode) {
        guard let app = NSApp else { return }
        switch mode {
        case .system:
            app.appearance = nil
        case .light:
            app.appearance = NSAppearance(named: .aqua)
        case .dark:
            app.appearance = NSAppearance(named: .darkAqua)
        }
    }
}

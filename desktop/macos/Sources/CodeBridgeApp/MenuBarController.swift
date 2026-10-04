import AppKit
import CodeBridgeIPC

/// Menu-bar UI for the Phase 0 host adapter.
///
/// Deliberately contains **no** Computer Use implementation: no capture, no `CGEvent` injection, no
/// approval flow or injector. It installs the external LaunchAgent, exercises Host IPC
/// and runs acceptance-only permission probes.
final class MenuBarController: NSObject, NSMenuDelegate {
    private let statusItem: NSStatusItem
    private let installer = DaemonInstaller.shared
    private let worker = DispatchQueue(label: "com.codebridge.app.worker", qos: .userInitiated)
    private weak var engine: ComputerEngine?

    /// The engine is optional so diagnostics builds without a Computer engine
    /// still get the menu (emergency stop simply reports no session).
    convenience init(engine: ComputerEngine? = nil) {
        self.init()
        self.engine = engine
    }

    override init() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        super.init()
        statusItem.button?.title = "CB"
        statusItem.menu = buildMenu()
    }

    /// Human-originated emergency stop: agent input is dropped immediately,
    /// held input released and every session goes to human hold. Resume is a
    /// separate explicit human action (never automatic).
    @objc private func emergencyStop() {
        engine?.emergencyStop()
        alert(
            title: "CodeBridge Computer stopped",
            message: "Agent input has been dropped and held buttons/keys released. Every session is on human hold; resuming agent control requires an explicit human action."
        )
    }

    @objc private func showEngineStatus() {
        guard let engine else {
            alert(title: "No Computer engine", message: "This build has no engine wired.")
            return
        }
        let ids = engine.sessionIDs
        guard !ids.isEmpty else {
            alert(title: "No Computer sessions", message: "No engine sessions are open.")
            return
        }
        let lines = ids.compactMap { id -> String? in
            guard let snapshot = engine.snapshot(for: id) else { return nil }
            return "\(id): state=\(snapshot.state.rawValue) controller=\(snapshot.controller.rawValue) "
                + "epoch=\(snapshot.controller_epoch) human_hold=\(snapshot.human_hold)"
        }
        alert(title: "Computer sessions", message: lines.joined(separator: "\n"))
    }

    /// Execution-model Client visibility (§5.8): pulls the daemon's read-only
    /// runtime.health — daemon health, what runs on which channel, desktop
    /// ownership, host reporting and the TCC guard. Observer only.
    @objc private func showRuntimeStatus() {
        runAsync(title: "Runtime status (runs · channels · desktop)") {
            DaemonClient.runtimeStatus(socketPath: HostIPCPaths.socketPath)
        }
    }

    private func alert(title: String, message: String) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = message
        alert.runModal()
    }

    func shutdown() {
        NSStatusBar.system.removeStatusItem(statusItem)
    }

    func install() {
        NSApp.setActivationPolicy(.accessory)
        refreshStatusItem()
    }

    // MARK: - Menu

    private func buildMenu() -> NSMenu {
        let menu = NSMenu()
        menu.delegate = self

        let emergency = NSMenuItem(title: "Computer: EMERGENCY STOP (drop agent input)", action: #selector(emergencyStop), keyEquivalent: "\u{1b}")
        emergency.keyEquivalentModifierMask = [.command, .shift]
        menu.addItem(emergency)
        menu.addItem(withTitle: "Computer: sessions + status", action: #selector(showEngineStatus), keyEquivalent: "")
        menu.addItem(withTitle: "Runtime: status (runs · channels · desktop)", action: #selector(showRuntimeStatus), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Host IPC: handshake as app", action: #selector(handshakeAsApp), keyEquivalent: "")
        menu.addItem(withTitle: "Host IPC: handshake as diagnostics", action: #selector(handshakeAsDiagnostics), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Daemon: install external (production)", action: #selector(installExternalDaemon), keyEquivalent: "")
        menu.addItem(withTitle: "Daemon: uninstall external", action: #selector(uninstallExternalDaemon), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Probe: permissions (CodeBridge.app child)", action: #selector(probeAsAppChild), keyEquivalent: "")
        menu.addItem(withTitle: "Probe: permissions (codebridged child)", action: #selector(probeViaDaemon), keyEquivalent: "")
        menu.addItem(withTitle: "Probe: input monitor (CodeBridge.app child)", action: #selector(probeInputMonitor), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Show my signing identity", action: #selector(showSigningIdentity), keyEquivalent: "")
        menu.addItem(withTitle: "Show bundle paths", action: #selector(showBundlePaths), keyEquivalent: "")
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Quit CodeBridge", action: #selector(quit), keyEquivalent: "q")

        for item in menu.items where item.action != nil {
            item.target = self
        }
        return menu
    }

    func menuWillOpen(_ menu: NSMenu) {
        refreshStatusItem()
    }

    private func refreshStatusItem() {
        let sign = PeerIdentity.signingIdentity(pid: getpid())?.teamIdentifier
        statusItem.button?.title = sign == nil ? "CB (unsigned)" : "CB"
        var lines: [String] = ["CodeBridge.app pid \(getpid())"]
        if let identity = PeerIdentity.signingIdentity(pid: getpid()) {
            lines.append(identity.description)
        } else {
            lines.append("unsigned: no code-signing identity (TCC evidence blocked)")
        }
        lines.append("external daemon installed: \(installer.isInstalled)")
        lines.append("daemon: \(installer.daemonURL.path)")
        statusItem.button?.toolTip = lines.joined(separator: "\n")
    }

    // MARK: - Actions

    @objc private func handshakeAsApp() {
        runAsync(title: "Host IPC handshake (role app)") {
            DaemonClient.handshake(role: HostIPCRole.app)
        }
    }

    @objc private func handshakeAsDiagnostics() {
        runAsync(title: "Host IPC handshake (role diagnostics)") {
            DaemonClient.handshake(role: HostIPCRole.diagnostics)
        }
    }


    @objc private func installExternalDaemon() {
        runAsync(title: "Install external daemon") {
            do {
                let installed = try self.installer.install()
                let snapshot = try DaemonLaunchctl.inspect(label: HostIPCPaths.daemonLaunchAgentLabel)
                return DaemonClient.Outcome(ok: true, body: [
                    "installed at: \(installed.url.path)",
                    "team: \(installed.teamIdentifier ?? "unknown")",
                    "cdhash: \(installed.cdhash ?? "unknown")",
                    "launchctl job: pid \(snapshot.pid.map { String($0) } ?? "none"), state \(snapshot.state ?? "unknown")",
                    "program: \(snapshot.program ?? "unknown")",
                ].joined(separator: "\n"))
            } catch {
                return DaemonClient.Outcome(ok: false, body: "install failed: \(error)")
            }
        }
    }

    @objc private func uninstallExternalDaemon() {
        runAsync(title: "Uninstall external daemon") {
            do {
                try self.installer.uninstall()
                return DaemonClient.Outcome(ok: true, body: "uninstalled (runtime data preserved)")
            } catch {
                return DaemonClient.Outcome(ok: false, body: "uninstall failed: \(error)")
            }
        }
    }

    @objc private func probeAsAppChild() {
        runAsync(title: "Probe permissions (CodeBridge.app child)") {
            ProbeChildRunner.run(probe: "permissions")
        }
    }

    @objc private func probeViaDaemon() {
        runAsync(title: "Probe permissions (codebridged child)") {
            DaemonClient.daemonAttributedProbe("permissions")
        }
    }

    @objc private func probeInputMonitor() {
        runAsync(title: "Probe input monitor (CodeBridge.app child)") {
            ProbeChildRunner.run(probe: "input-monitor")
        }
    }

    @objc private func showSigningIdentity() {
        var lines: [String] = []
        if let identity = PeerIdentity.signingIdentity(pid: getpid()) {
            lines.append(identity.description)
            lines.append("executable: \(ProcessIdentityReader.executablePath(pid: getpid()) ?? "unknown")")
        } else {
            lines.append("no code-signing identity available for this process")
        }
        let launch = ProcessIdentityReader.current()
        lines.append("launch: \(launch)")
        present(title: "Signing identity", body: lines.joined(separator: "\n"))
    }

    @objc private func showBundlePaths() {
        let body = [
            "bundle: \(Bundle.main.bundlePath)",
            "executable: \(ProcessIdentityReader.executablePath(pid: getpid()) ?? "unknown")",
            "external plist: \(installer.plistURL.path)",
            "external daemon: \(installer.daemonURL.path)",
            "install payload: \(installer.payloadURL.path)",
            "probe: \(ProbeChildRunner.bundledProbePath() ?? "not bundled")",
            "host IPC socket: \(HostIPCPaths.socketPath)",
            "socket exists: \(FileManager.default.fileExists(atPath: HostIPCPaths.socketPath))",
        ].joined(separator: "\n")
        present(title: "Bundle paths", body: body)
    }

    @objc private func quit() {
        NSApp.terminate(nil)
    }

    // MARK: - Helpers

    private func runAsync(
        title: String,
        operation: @escaping () -> DaemonClient.Outcome
    ) {
        worker.async { [weak self] in
            let outcome = operation()
            DispatchQueue.main.async {
                self?.present(title: title, body: outcome.body)
            }
        }
    }

    private func present(title: String, body: String) {
        let alert = NSAlert()
        alert.messageText = title
        alert.informativeText = ""
        alert.alertStyle = .informational
        alert.addButton(withTitle: "OK")

        let textView = NSTextView(frame: NSRect(x: 0, y: 0, width: 640, height: 380))
        textView.string = body
        textView.isEditable = false
        textView.isSelectable = true
        textView.font = NSFont.monospacedSystemFont(ofSize: 11, weight: .regular)

        let scrollView = NSScrollView(frame: NSRect(x: 0, y: 0, width: 640, height: 380))
        scrollView.documentView = textView
        scrollView.hasVerticalScroller = true
        scrollView.borderType = .bezelBorder
        alert.accessoryView = scrollView

        alert.runModal()
    }
}

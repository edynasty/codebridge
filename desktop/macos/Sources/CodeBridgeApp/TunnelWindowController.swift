import AppKit
import CodeBridgeIPC

/// 隧道（Secure MCP Tunnel）连接更换界面。
///
/// 之前只能通过手改 LaunchAgent plist 的环境变量来更换隧道，而 App 自身安装流程会整份重写
/// 该 plist。这个窗口提供唯一的人工入口：读取 daemon 的实时监管状态，并通过 `tunnel.configure`
/// 更换控制面隧道——只有 tunnel-client 子进程被替换，daemon、正在运行的任务和本窗口的连接都
/// 不受影响。ChatGPT 侧看到的是短暂重连，而不是会话重置。
///
/// 密钥处理：这里输入的 API key 由 App 写入 0600 文件（`HostIPCPaths.tunnelAPIKeyPath`），
/// 只把路径交给 daemon。密钥值不经过 Host IPC、不写日志、也不会回显。
final class TunnelWindowController: NSWindowController, NSWindowDelegate {
    private let worker = DispatchQueue(label: "com.codebridge.app.tunnel", qos: .userInitiated)
    private var lastStatus: TunnelStatusResult?
    private var busy = false
    private var tunnelIDEdited = false

    private let statusLabel = NSTextField(wrappingLabelWithString: "")
    private let tunnelIDField = NSTextField()
    private let apiKeyField = NSSecureTextField()
    private let keyFileLabel = NSTextField(labelWithString: "")
    private let messageLabel = NSTextField(wrappingLabelWithString: "")

    /// Fixed layout geometry: the window width is constant, so the wrap width of every
    /// multi-line label is known up front (`preferredMaxLayoutWidth` is what gives those labels a
    /// multi-line intrinsic height at all).
    private static let contentWidth: CGFloat = 580
    private static let contentMargin: CGFloat = 20
    private let statusInset: CGFloat = 11
    private lazy var applyButton = NSButton(title: "", target: self, action: #selector(apply))

    private enum TunnelError: Error, CustomStringConvertible {
        case missingTunnelID
        case missingAPIKey
        case keyWriteFailed(String)

        var description: String {
            switch self {
            case .missingTunnelID:
                return L10n.text("tunnel.error.id_required", fallback: "Enter the tunnel identifier.")
            case .missingAPIKey:
                return L10n.text("tunnel.error.key_required", fallback: "Paste the runtime API key: no usable key file is configured yet.")
            case .keyWriteFailed(let detail):
                return L10n.format("tunnel.error.key_write", fallback: "Could not write the key file: %@", detail)
            }
        }
    }

    init() {
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 580, height: 430),
                              styleMask: [.titled, .closable], backing: .buffered, defer: false)
        window.title = L10n.text("tunnel.window.title", fallback: "Tunnel")
        window.isReleasedWhenClosed = false
        super.init(window: window)
        window.delegate = self
        build()
    }

    required init?(coder: NSCoder) { nil }

    func present() {
        Self.installEditingMenuIfNeeded()
        showWindow(nil); window?.center(); window?.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        refresh()
    }

    /// 菜单栏型 App 默认没有主菜单，因此 `Edit → 粘贴` 这个 key equivalent 不存在，⌘V 根本到不了
    /// 输入框（实测复现）。这里装一个最小主菜单：动作交给 responder chain，输入框的 field editor
    /// 自己实现 cut/copy/paste/selectAll/undo/redo。
    private static func installEditingMenuIfNeeded() {
        guard NSApp.mainMenu == nil else { return }
        let mainMenu = NSMenu()

        let appItem = NSMenuItem()
        let appMenu = NSMenu()
        appMenu.addItem(withTitle: L10n.text("menu.quit", fallback: "Quit CodeBridge"),
                        action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        appItem.submenu = appMenu
        mainMenu.addItem(appItem)

        let editItem = NSMenuItem()
        let edit = NSMenu(title: L10n.text("menu.edit", fallback: "Edit"))
        edit.addItem(withTitle: L10n.text("menu.edit.undo", fallback: "Undo"),
                     action: Selector(("undo:")), keyEquivalent: "z")
        let redo = edit.addItem(withTitle: L10n.text("menu.edit.redo", fallback: "Redo"),
                                action: Selector(("redo:")), keyEquivalent: "z")
        redo.keyEquivalentModifierMask = [.command, .shift]
        edit.addItem(NSMenuItem.separator())
        edit.addItem(withTitle: L10n.text("menu.edit.cut", fallback: "Cut"),
                     action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        edit.addItem(withTitle: L10n.text("menu.edit.copy", fallback: "Copy"),
                     action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: L10n.text("menu.edit.paste", fallback: "Paste"),
                     action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        edit.addItem(withTitle: L10n.text("menu.edit.select_all", fallback: "Select All"),
                     action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        editItem.submenu = edit
        mainMenu.addItem(editItem)

        NSApp.mainMenu = mainMenu
    }

    private func build() {
        guard let content = window?.contentView else { return }
        let title = NSTextField(labelWithString: L10n.text("tunnel.heading", fallback: "Secure MCP Tunnel"))
        title.font = .systemFont(ofSize: 20, weight: .semibold)
        let subtitle = NSTextField(wrappingLabelWithString: L10n.text(
            "tunnel.subtitle",
            fallback: "ChatGPT reaches this Mac through one control-plane tunnel. Switching it reconnects only the tunnel."))
        subtitle.textColor = .secondaryLabelColor
        subtitle.preferredMaxLayoutWidth = Self.contentWidth - 2 * Self.contentMargin

        statusLabel.font = .monospacedSystemFont(ofSize: 11, weight: .regular)
        statusLabel.preferredMaxLayoutWidth = Self.contentWidth - 2 * Self.contentMargin - 2 * statusInset
        statusLabel.textColor = .labelColor
        statusLabel.isSelectable = true
        statusLabel.stringValue = L10n.text("common.loading", fallback: "Loading…")
        // A plain bordered container, not NSBox: an NSBox does not derive its height from
        // `contentView` in Auto Layout, which collapsed the status block and pushed the Tunnel ID
        // row on top of it.
        let statusBox = NSView()
        statusBox.wantsLayer = true
        statusBox.layer?.cornerRadius = 6
        statusBox.layer?.borderWidth = 1
        statusBox.layer?.borderColor = NSColor.separatorColor.cgColor
        statusLabel.translatesAutoresizingMaskIntoConstraints = false
        statusBox.addSubview(statusLabel)
        NSLayoutConstraint.activate([
            statusLabel.leadingAnchor.constraint(equalTo: statusBox.leadingAnchor, constant: statusInset),
            statusLabel.trailingAnchor.constraint(equalTo: statusBox.trailingAnchor, constant: -statusInset),
            statusLabel.topAnchor.constraint(equalTo: statusBox.topAnchor, constant: 8),
            statusLabel.bottomAnchor.constraint(equalTo: statusBox.bottomAnchor, constant: -8),
        ])

        tunnelIDField.placeholderString = L10n.text("tunnel.field.id.placeholder", fallback: "tunnel_…")
        tunnelIDField.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
        tunnelIDField.delegate = self
        apiKeyField.placeholderString = L10n.text("tunnel.field.key.placeholder", fallback: "Paste to replace the stored key")
        apiKeyField.font = .monospacedSystemFont(ofSize: 12, weight: .regular)
        keyFileLabel.font = .systemFont(ofSize: 11)
        keyFileLabel.textColor = .secondaryLabelColor
        keyFileLabel.lineBreakMode = .byTruncatingMiddle
        keyFileLabel.maximumNumberOfLines = 1

        let note = NSTextField(wrappingLabelWithString: L10n.text(
            "tunnel.note",
            fallback: "The key is written to a 0600 file and sent to the daemon as a path only. Runs, desktop sessions and the daemon keep running."))
        note.font = .systemFont(ofSize: 11)
        note.textColor = .secondaryLabelColor
        note.preferredMaxLayoutWidth = Self.contentWidth - 2 * Self.contentMargin

        messageLabel.font = .systemFont(ofSize: 11)
        messageLabel.textColor = .secondaryLabelColor
        messageLabel.preferredMaxLayoutWidth = Self.contentWidth - 2 * Self.contentMargin

        let closeButton = NSButton(title: L10n.text("common.close", fallback: "Close"), target: self, action: #selector(closeWindow))
        closeButton.keyEquivalent = "\u{1b}"
        applyButton.title = L10n.text("tunnel.apply", fallback: "Apply")
        applyButton.bezelStyle = .rounded
        applyButton.keyEquivalent = "\r"
        let buttons = NSStackView(views: [closeButton, applyButton])
        buttons.orientation = .horizontal
        buttons.spacing = 8

        let idRow = fieldRow(L10n.text("tunnel.field.id", fallback: "Tunnel ID"), tunnelIDField)
        let keyRow = fieldRow(L10n.text("tunnel.field.key", fallback: "Runtime key"), apiKeyField)

        let blocks: [(view: NSView, top: CGFloat)] = [
            (title, 20), (subtitle, 4), (statusBox, 14), (idRow, 16), (keyRow, 10),
            (keyFileLabel, 8), (note, 10), (messageLabel, 10),
        ]
        var constraints: [NSLayoutConstraint] = []
        var previous: NSView?
        for view in [title, subtitle, statusBox, idRow, keyRow, keyFileLabel, note, messageLabel, buttons] as [NSView] {
            view.translatesAutoresizingMaskIntoConstraints = false
            content.addSubview(view)
        }
        for block in blocks {
            constraints.append(block.view.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 20))
            constraints.append(block.view.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -20))
            if let previous {
                constraints.append(block.view.topAnchor.constraint(equalTo: previous.bottomAnchor, constant: block.top))
            } else {
                constraints.append(block.view.topAnchor.constraint(equalTo: content.topAnchor, constant: block.top))
            }
            previous = block.view
        }
        constraints.append(contentsOf: [
            buttons.topAnchor.constraint(equalTo: messageLabel.bottomAnchor, constant: 16),
            buttons.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -20),
            buttons.bottomAnchor.constraint(equalTo: content.bottomAnchor, constant: -16),
        ])
        NSLayoutConstraint.activate(constraints)
        fitWindowToContent()
    }

    /// Fixed width, height follows the form. Called again after every status render because the
    /// supervision block changes height with its content.
    private func fitWindowToContent() {
        guard let window, let content = window.contentView else { return }
        content.layoutSubtreeIfNeeded()
        let fitting = content.fittingSize
        window.setContentSize(NSSize(width: Self.contentWidth, height: max(fitting.height, 300)))
    }

    /// 左侧右对齐标签 + 右侧输入控件的表单行。
    private func fieldRow(_ caption: String, _ control: NSView) -> NSView {
        let label = NSTextField(labelWithString: caption)
        label.alignment = .right
        label.font = .systemFont(ofSize: 12)
        label.textColor = .secondaryLabelColor
        label.widthAnchor.constraint(equalToConstant: 96).isActive = true
        control.setContentHuggingPriority(.defaultLow, for: .horizontal)
        let row = NSStackView(views: [label, control])
        row.orientation = .horizontal
        row.spacing = 10
        row.distribution = .fill
        return row
    }

    // MARK: - 状态

    private func refresh() {
        worker.async { [weak self] in
            let outcome = DaemonClient.tunnelStatus()
            DispatchQueue.main.async { self?.render(outcome) }
        }
    }

    private func render(_ outcome: DaemonClient.TunnelOutcome) {
        guard let status = outcome.status else {
            statusLabel.stringValue = L10n.format(
                "tunnel.status.unavailable", fallback: "Daemon unreachable: %@", outcome.error ?? "-")
            fitWindowToContent()
            return
        }
        lastStatus = status
        statusLabel.stringValue = statusText(status)
        if !tunnelIDEdited {
            tunnelIDField.stringValue = status.tunnel_id ?? ""
        }
        let keyFile = status.api_key_file?.isEmpty == false ? status.api_key_file! : HostIPCPaths.tunnelAPIKeyPath
        keyFileLabel.stringValue = L10n.format("tunnel.keyfile", fallback: "Key file: %@", abbreviateHome(keyFile))
        fitWindowToContent()
    }

    private func statusText(_ status: TunnelStatusResult) -> String {
        var lines: [String] = []
        let state = L10n.text("tunnel.state.\(status.state)", fallback: status.state)
        let pid = status.pid.map(String.init) ?? "-"
        lines.append(L10n.format("tunnel.status.summary", fallback: "State: %@ · child pid %@ · restarts %d",
                                 state, pid, status.restarts))
        let tunnelID = status.tunnel_id?.isEmpty == false
            ? status.tunnel_id!
            : L10n.text("common.unconfigured", fallback: "Not configured")
        let source = L10n.text("tunnel.source.\(status.source)", fallback: status.source)
        lines.append(L10n.format("tunnel.status.target", fallback: "Tunnel: %@ (target from %@)", tunnelID, source))
        if let error = status.last_error, !error.isEmpty {
            lines.append(L10n.format("tunnel.status.error", fallback: "Last error: %@", error))
        }
        return lines.joined(separator: "\n")
    }

    override func windowDidLoad() {
        super.windowDidLoad()
        window?.contentView?.layer?.borderColor = NSColor.separatorColor.cgColor
    }

    private func abbreviateHome(_ path: String) -> String {
        let home = HostIPCPaths.homeDirectory
        return path.hasPrefix(home) ? "~" + path.dropFirst(home.count) : path
    }

    /// 把窗口自身的视图树渲染成不透明 PNG。供 `--snapshot-tunnel-window` 启动模式做界面验收：
    /// 不需要屏幕录制授权，任何 shell 里都能跑。
    @discardableResult
    func renderSnapshot(to path: String) -> Bool {
        guard let window, let view = window.contentView else { return false }
        window.layoutIfNeeded()
        guard let rendered = view.bitmapImageRepForCachingDisplay(in: view.bounds) else { return false }
        view.cacheDisplay(in: view.bounds, to: rendered)
        guard let image = rendered.cgImage,
              let composed = NSBitmapImageRep(
                bitmapDataPlanes: nil,
                pixelsWide: rendered.pixelsWide,
                pixelsHigh: rendered.pixelsHigh,
                bitsPerSample: 8,
                samplesPerPixel: 4,
                hasAlpha: true,
                isPlanar: false,
                colorSpaceName: .deviceRGB,
                bytesPerRow: 0,
                bitsPerPixel: 0
              ),
              let context = NSGraphicsContext(bitmapImageRep: composed) else { return false }
        composed.size = view.bounds.size
        let frame = CGRect(x: 0, y: 0, width: rendered.pixelsWide, height: rendered.pixelsHigh)
        let background = window.backgroundColor.usingColorSpace(.deviceRGB) ?? .black
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = context
        // contentView 是透明的，窗口跟随系统外观：先铺窗口背景，再叠加渲染结果。
        context.cgContext.setFillColor(CGColor(
            red: background.redComponent,
            green: background.greenComponent,
            blue: background.blueComponent,
            alpha: 1))
        context.cgContext.fill(frame)
        context.cgContext.draw(image, in: frame)
        NSGraphicsContext.restoreGraphicsState()
        guard let data = composed.representation(using: .png, properties: [:]) else { return false }
        return (try? data.write(to: URL(fileURLWithPath: path))) != nil
    }

    // MARK: - 应用

    @objc private func closeWindow() {
        window?.performClose(nil)
    }

    @objc private func apply() {
        guard !busy else { return }
        let tunnelID = tunnelIDField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let pastedKey = apiKeyField.stringValue.trimmingCharacters(in: .whitespacesAndNewlines)
        let existingKeyFile = lastStatus?.api_key_file ?? ""
        setBusy(true)
        setMessage("", isError: false)
        worker.async { [weak self] in
            do {
                guard !tunnelID.isEmpty else { throw TunnelError.missingTunnelID }
                let keyFile: String
                if !pastedKey.isEmpty {
                    keyFile = try Self.writeAPIKey(pastedKey)
                } else if !existingKeyFile.isEmpty, FileManager.default.fileExists(atPath: existingKeyFile) {
                    keyFile = existingKeyFile
                } else {
                    throw TunnelError.missingAPIKey
                }
                let outcome = DaemonClient.tunnelConfigure(tunnelID: tunnelID, apiKeyFile: keyFile)
                DispatchQueue.main.async { self?.finish(outcome, appliedTunnelID: tunnelID) }
            } catch {
                let text = (error as? TunnelError)?.description ?? String(describing: error)
                DispatchQueue.main.async {
                    self?.setBusy(false)
                    self?.setMessage(text, isError: true)
                }
            }
        }
    }

    private func finish(_ outcome: DaemonClient.TunnelOutcome, appliedTunnelID: String) {
        setBusy(false)
        guard let status = outcome.status else {
            setMessage(outcome.error ?? L10n.text("tunnel.error.switch_failed", fallback: "Switch failed."), isError: true)
            refresh()
            return
        }
        apiKeyField.stringValue = ""
        tunnelIDEdited = false
        lastStatus = status
        statusLabel.stringValue = statusText(status)
        if let keyFile = status.api_key_file, !keyFile.isEmpty {
            keyFileLabel.stringValue = L10n.format("tunnel.keyfile", fallback: "Key file: %@", abbreviateHome(keyFile))
        }
        setMessage(L10n.format("tunnel.success", fallback: "Tunnel switched to %@; the tunnel is reconnecting.", appliedTunnelID),
                   isError: false)
        fitWindowToContent()
        // 子进程此刻正在启动：稍后再读一次，让状态落到“运行中”。
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { [weak self] in
            self?.refresh()
        }
    }

    private func setBusy(_ value: Bool) {
        busy = value
        applyButton.isEnabled = !value
        applyButton.title = value
            ? L10n.text("common.loading", fallback: "Loading…")
            : L10n.text("tunnel.apply", fallback: "Apply")
    }

    private func setMessage(_ text: String, isError: Bool) {
        messageLabel.stringValue = text
        messageLabel.textColor = isError ? .systemRed : .secondaryLabelColor
    }

    /// 把密钥写入固定的 0600 文件。值只留在本进程与该文件中：不经过 Host IPC，也不进日志。
    private static func writeAPIKey(_ key: String) throws -> String {
        let fileManager = FileManager.default
        let directory = URL(fileURLWithPath: HostIPCPaths.privateDirectory, isDirectory: true)
        do {
            try fileManager.createDirectory(at: directory, withIntermediateDirectories: true,
                                            attributes: [.posixPermissions: 0o700])
            try fileManager.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path)
        } catch {
            throw TunnelError.keyWriteFailed(error.localizedDescription)
        }
        let target = URL(fileURLWithPath: HostIPCPaths.tunnelAPIKeyPath)
        let staged = directory.appendingPathComponent(".tunnel-api-key.\(UUID().uuidString)")
        guard fileManager.createFile(atPath: staged.path, contents: Data((key + "\n").utf8),
                                     attributes: [.posixPermissions: 0o600]) else {
            throw TunnelError.keyWriteFailed(staged.path)
        }
        do {
            if fileManager.fileExists(atPath: target.path) {
                try fileManager.removeItem(at: target)
            }
            try fileManager.moveItem(at: staged, to: target)
            try fileManager.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        } catch {
            try? fileManager.removeItem(at: staged)
            throw TunnelError.keyWriteFailed(error.localizedDescription)
        }
        return target.path
    }
}

extension TunnelWindowController: NSTextFieldDelegate {
    func controlTextDidChange(_ notification: Notification) {
        if notification.object as? NSTextField === tunnelIDField {
            tunnelIDEdited = true
        }
    }
}

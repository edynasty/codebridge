import AppKit
import CodeBridgeIPC
import Foundation

/// Developer-facing, read-only native UI demo used for bilingual visual
/// acceptance. It never opens Host IPC and cannot grant or revoke authority.
enum DevelopmentAccessDemo {
    static func requested(_ arguments: [String]) -> Bool {
        arguments.contains("--development-access-demo")
    }

    static func run(arguments: [String]) -> Int32 {
        L10n.languageOverride = value(after: "--demo-language", in: arguments)
        let state = value(after: "--demo-state", in: arguments) ?? "disabled"
        let screenshotPath = value(after: "--demo-screenshot", in: arguments)
        let application = NSApplication.shared
        let delegate = DevelopmentAccessDemoDelegate(state: state, screenshotPath: screenshotPath)
        application.delegate = delegate
        _ = application.setActivationPolicy(.regular)
        withExtendedLifetime(delegate) { application.run() }
        return 0
    }

    private static func value(after flag: String, in arguments: [String]) -> String? {
        guard let index = arguments.firstIndex(of: flag), arguments.indices.contains(index + 1) else { return nil }
        return arguments[index + 1]
    }
}

private final class DevelopmentAccessDemoDelegate: NSObject, NSApplicationDelegate {
    private let state: String
    private let screenshotPath: String?
    private var controller: DevelopmentAccessWindowController?

    init(state: String, screenshotPath: String?) { self.state = state; self.screenshotPath = screenshotPath }
    func applicationDidFinishLaunching(_ notification: Notification) {
        let fetch: DevelopmentAccessWindowController.Fetch = { [state] in
            if state == "error" {
                throw NSError(domain: "CodeBridgeUIDemo", code: 1,
                              userInfo: [NSLocalizedDescriptionKey: "demo connection unavailable"])
            }
            return try Self.status(state: state)
        }
        let fallback = try! Self.status(state: "disabled")
        let controller = DevelopmentAccessWindowController(fetch: fetch, grant: { _ in fallback }, revoke: { fallback })
        self.controller = controller
        controller.present()
        let screenshotPath = self.screenshotPath
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) { [weak controller] in
            guard let controller else { return }
            controller.window?.displayIfNeeded()
            if let screenshotPath, let view = controller.window?.contentView {
                let url = URL(fileURLWithPath: screenshotPath)
                if url.pathExtension.lowercased() == "pdf" {
                    try? view.dataWithPDF(inside: view.bounds).write(to: url, options: .atomic)
                } else if let bitmap = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
                    view.cacheDisplay(in: view.bounds, to: bitmap)
                    if let data = bitmap.representation(using: .png, properties: [:]) {
                        try? data.write(to: url, options: .atomic)
                    }
                }
            }
            if let number = controller.window?.windowNumber {
                FileHandle.standardOutput.write(Data("CODEBRIDGE_UI_DEMO_READY window=\(number) screenshot=\(screenshotPath ?? "-")\n".utf8))
            }
        }
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    private static func status(state: String) throws -> NativeDevelopmentAccessStatus {
        let principal = "demo-endpoint"
        var object: [String: Any] = [
            "state": state == "partial" ? "partial" : state == "enabled" ? "enabled" : "disabled",
            "principal_id": principal,
            "principal_label": "ChatGPT · Demo Endpoint",
        ]
        if state == "partial" || state == "enabled" {
            object["files"] = [
                "grant_id": "nfg_demo", "caller_class": "remote_ai", "principal_id": principal,
                "principal_label": "ChatGPT · Demo Endpoint", "roots": ["/"],
                "actions": ["read", "list", "write", "edit"], "broad": true,
                "created_at": "2026-10-18T00:00:00Z",
            ]
        }
        if state == "enabled" {
            object["shell"] = [
                "grant_id": "nsg_demo", "caller_class": "remote_ai", "principal_id": principal,
                "principal_label": "ChatGPT · Demo Endpoint", "scope": "macos_user_identity",
                "created_at": "2026-10-18T00:00:00Z",
            ]
        }
        let data = try JSONSerialization.data(withJSONObject: object)
        let status = try JSONDecoder().decode(NativeDevelopmentAccessStatus.self, from: data)
        try status.validate()
        return status
    }
}

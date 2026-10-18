import AppKit
import CodeBridgeIPC
import Foundation

/// Read-only project UI fixture for bilingual visual acceptance. It never opens
/// Host IPC and cannot register, rename, archive, or create persisted records.
enum ProjectManagementDemo {
    static func requested(_ arguments: [String]) -> Bool {
        arguments.contains("--project-management-demo")
    }

    static func run(arguments: [String]) -> Int32 {
        L10n.languageOverride = value(after: "--demo-language", in: arguments)
        let application = NSApplication.shared
        let delegate = ProjectManagementDemoDelegate(screenshotPath: value(after: "--demo-screenshot", in: arguments))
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

private final class ProjectManagementDemoDelegate: NSObject, NSApplicationDelegate {
    private let screenshotPath: String?
    private var controller: ProjectManagementWindowController?

    init(screenshotPath: String?) { self.screenshotPath = screenshotPath }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let records = Self.fixture()
        let controller = ProjectManagementWindowController(
            fetchProjects: { records.projects }, addProject: { _, _ in records.projects[0] },
            renameProject: { _, _ in records.projects[0] }, archiveProject: { _ in records.projects[0] },
            fetchSessions: { _ in records.sessions }, openSession: { _, _ in records.sessions[0] },
            archiveSession: { _ in records.sessions[0] })
        self.controller = controller
        controller.present()
        let screenshotPath = self.screenshotPath
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) { [weak controller] in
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
                FileHandle.standardOutput.write(Data("CODEBRIDGE_PROJECT_UI_DEMO_READY window=\(number) screenshot=\(screenshotPath ?? "-")\n".utf8))
            }
        }
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    private static func fixture() -> (projects: [ProjectRecord], sessions: [ProjectSessionRecord]) {
        let object: [String: Any] = [
            "projects": [
                ["project_id": "prj_codebridge", "name": "CodeBridge", "status": "active",
                 "roots": [["path": "/Users/demo/Projects/codebridge", "writable": true, "available": true]],
                 "updated_at": "2026-10-18T10:00:00Z"],
                ["project_id": "prj_notes", "name": "Product Notes", "status": "active",
                 "roots": [["path": "/Users/demo/Documents/Product Notes", "writable": true, "available": true]],
                 "updated_at": "2026-10-18T09:00:00Z"],
            ],
            "sessions": [
                ["session_id": "ses_current", "project_id": "prj_codebridge", "title": "Project management", "caller_class": "remote_ai", "status": "open", "updated_at": "2026-10-18T10:00:00Z"],
                ["session_id": "ses_local", "project_id": "prj_codebridge", "title": "Release review", "caller_class": "local_ui", "status": "open", "updated_at": "2026-10-18T09:30:00Z"],
            ],
        ]
        let data = try! JSONSerialization.data(withJSONObject: object)
        struct Fixture: Decodable { var projects: [ProjectRecord]; var sessions: [ProjectSessionRecord] }
        let fixture = try! JSONDecoder().decode(Fixture.self, from: data)
        return (fixture.projects, fixture.sessions)
    }
}

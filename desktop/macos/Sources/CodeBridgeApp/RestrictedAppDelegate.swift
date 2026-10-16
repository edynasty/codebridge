import AppKit
import CodeBridgeIPC

/// Restricted delegates have no normal host construction, lifetime or teardown.
final class RestrictedAppDelegate: NSObject, NSApplicationDelegate {
    private let mode: AppLaunchMode
    private let makeCompletionMonitor: () -> CompletionMonitor
    private let installMenu: (MenuBarController) -> Void
    private var completionMonitor: CompletionMonitor?

    init(mode: AppLaunchMode,
         makeCompletionMonitor: @escaping () -> CompletionMonitor = { CompletionMonitor() },
         installMenu: @escaping (MenuBarController) -> Void = { $0.install() }) {
        precondition(!mode.hasComputerHost)
        self.mode = mode
        self.makeCompletionMonitor = makeCompletionMonitor
        self.installMenu = installMenu
        super.init()
    }
    private var menu: MenuBarController?
    func applicationDidFinishLaunching(_ notification: Notification) {
        let controller = MenuBarController(mode: mode)
        installMenu(controller)
        menu = controller
        if mode.hasRuntimeViews {
            let monitor = makeCompletionMonitor()
            controller.attachCompletionMonitor(monitor)
            completionMonitor = monitor
            monitor.start()
        }
    }
    func applicationWillTerminate(_ notification: Notification) {
        completionMonitor?.stop()
        menu?.shutdown()
    }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        let alert = NSAlert()
        alert.messageText = "CodeBridge is running in \(mode.displayName) mode"
        alert.informativeText = "No Computer host is active in this process. Reopening does not change startup mode. Quit explicitly, then launch with --runtime-only, --approvals-only or no mode flag. No mode switch was performed."
        alert.runModal()
        return false
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

import AppKit

/// A separate delegate deliberately has no normal host lifetime or teardown.
final class ApprovalsAppDelegate: NSObject, NSApplicationDelegate {
    private var menu: MenuBarController?
    func applicationDidFinishLaunching(_ notification: Notification) {
        let controller = MenuBarController(approvalsOnly: true)
        controller.install()
        menu = controller
    }
    func applicationWillTerminate(_ notification: Notification) {
        menu?.shutdown()
    }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        let alert = NSAlert()
        alert.messageText = "CodeBridge is running in Approvals Only mode"
        alert.informativeText = "No Computer host is active in this process. Reopening does not change startup mode. Quit explicitly before changing modes."
        alert.runModal()
        return false
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

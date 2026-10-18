import AppKit
import CodeBridgeIPC

/// Restricted delegates have no normal host construction, lifetime or teardown.
final class RestrictedAppDelegate: NSObject, NSApplicationDelegate {
    private let mode: AppLaunchMode
	private let makeCompletionMonitor: () -> CompletionMonitor
	private let makeApprovalMonitor: () -> ApprovalMonitor
	private let installMenu: (MenuBarController) -> Void
	private var completionMonitor: CompletionMonitor?
	private var approvalMonitor: ApprovalMonitor?
	init(mode: AppLaunchMode,
		 makeCompletionMonitor: @escaping () -> CompletionMonitor = { CompletionMonitor() },
		 makeApprovalMonitor: @escaping () -> ApprovalMonitor = { ApprovalMonitor() },
		 installMenu: @escaping (MenuBarController) -> Void = { $0.install() }) {
		precondition(!mode.hasComputerHost)
		self.mode = mode
		self.makeCompletionMonitor = makeCompletionMonitor
		self.makeApprovalMonitor = makeApprovalMonitor
		self.installMenu = installMenu
		super.init()
	}
    private var menu: MenuBarController?
    func applicationDidFinishLaunching(_ notification: Notification) {
        let controller = MenuBarController(mode: mode)
		let approval = makeApprovalMonitor()
		controller.attachApprovalMonitor(approval)
        installMenu(controller)
        menu = controller
		approvalMonitor = approval
		approval.start()
        if mode.hasRuntimeViews {
            let monitor = makeCompletionMonitor()
            controller.attachCompletionMonitor(monitor)
            completionMonitor = monitor
            monitor.start()
        }
    }
    func applicationWillTerminate(_ notification: Notification) {
        completionMonitor?.stop()
		approvalMonitor?.stop()
        menu?.shutdown()
    }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        let alert = NSAlert()
        alert.messageText = L10n.format("mode.restricted.title", fallback: "CodeBridge is running in %@ mode", mode.displayName)
        alert.informativeText = L10n.text("mode.restricted.reopen", fallback: "Desktop control is not active in this process. Reopening does not change startup mode. Quit CodeBridge before choosing another mode.")
        alert.runModal()
        return false
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
}

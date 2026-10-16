import AppKit
import CodeBridgeIPC

final class AppDelegate: NSObject, NSApplicationDelegate {
    private var menuBarController: MenuBarController?
    private let engine: ComputerEngine
    private let hostStateReporter: HostStateReporter
    private let completionMonitor = CompletionMonitor()

    override init() {
        // One engine per App process: the volatile controller authority.
        // The environment provider reads the shared passive observer's
        // current environment (available/locked/...); the engine suspends
        // sessions on unsafe transitions.
        let observer = HostEnvironmentObserver.shared
        engine = ComputerEngine(environmentProvider: {
            observer.currentEnvironment()
        })
        hostStateReporter = HostStateReporter(engine: engine)
        super.init()
        observer.setSuspensionSink { [engine] reason in
            engine.applyEnvironmentTransition(reason)
        }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        let controller = MenuBarController(engine: engine)
        controller.install()
        menuBarController = controller
        controller.attachCompletionMonitor(completionMonitor)
        completionMonitor.start()

        // A daemon approval post only marks the read-only menu view stale; it
        // never opens UI and never grants anything. The human decides on the
        // next menu open.
        hostStateReporter.setApprovalNotificationListener { [weak controller] in
            DispatchQueue.main.async {
                controller?.markApprovalsUnseen()
            }
        }

        // Phase 1 LOCAL engine: the listen-only preemption tap and the
        // daemon -> app computer.* handlers live on the same authenticated
        // reporting connection. No permission is ever requested; the engine
        // fails closed when the daemon does not negotiate the computer
        // capability or the grants are absent.
        engine.startMonitor()
        hostStateReporter.start()

        if CommandLine.arguments.contains("--phase0b-self-synthetic") {
            DispatchQueue.main.asyncAfter(deadline: .now() + 1.0) {
                Self.runSelfSyntheticInjection()
            }
        }
        if CommandLine.arguments.contains("--phase0b-request-permission") {
            DispatchQueue.main.async {
                do {
                    try Phase0BAcceptance.requestComputerPermission(arguments: CommandLine.arguments)
                } catch {
                    FileHandle.standardError.write(Data("CodeBridge permission request: \(error)\n".utf8))
                    NSApplication.shared.terminate(nil)
                }
            }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        completionMonitor.stop()
        // Close reporting first; EOF suspends the daemon's durable projection.
        // The engine releases held input and drops every session.
        hostStateReporter.stop()
        engine.handleConnectionLoss()
        engine.stopMonitor()
        menuBarController?.shutdown()
    }

    /// Real AX acceptance must run in a live App with an active NSApplication run loop: AX
    /// messaging replies are delivered through the main run loop, and the previous immediate-exit
    /// probe process could never receive them. This path keeps the App alive long enough to
    /// complete all reads, then terminates.
    private static func runAXBaselineDiagnostic() {
        let arguments = CommandLine.arguments
        let report = AXBaselineDiagnostic.run(observationSeconds: 2)
        if let index = arguments.firstIndex(of: "--output"), index + 1 < arguments.count {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            if let data = try? encoder.encode(report) {
                try? data.write(to: URL(fileURLWithPath: arguments[index + 1]), options: .atomic)
                FileHandle.standardOutput.write(data)
                FileHandle.standardOutput.write(Data("\n".utf8))
            } else {
                FileHandle.standardError.write(Data("CodeBridge AX diagnostic: report encoding failed\n".utf8))
            }
        } else {
            FileHandle.standardError.write(Data("CodeBridge AX diagnostic: --output missing\n".utf8))
        }
        NSApplication.shared.terminate(nil)
    }

    /// Acceptance-only: injects marker-carrying mouseMoved round trips at the current cursor,
    /// then reports classification evidence. Never remote-callable; debug flag only.
    private static func runSelfSyntheticInjection() {
        let arguments = CommandLine.arguments
        let result = SelfSyntheticInjector.injectRoundTrips(count: 4)
        if let index = arguments.firstIndex(of: "--output"), index + 1 < arguments.count {
            let encoder = JSONEncoder()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            if let data = try? encoder.encode(result) {
                try? data.write(to: URL(fileURLWithPath: arguments[index + 1]), options: .atomic)
                FileHandle.standardOutput.write(data)
                FileHandle.standardOutput.write(Data("\n".utf8))
            }
        }
        NSApplication.shared.terminate(nil)
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        let alert = NSAlert()
        alert.messageText = "CodeBridge is running in Normal host mode"
        alert.informativeText = "Reopening does not change startup mode. To use Runtime Only or Approvals Only, explicitly quit this App, then launch it with --runtime-only or --approvals-only. No mode switch was performed."
        alert.runModal()
        return false
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool {
        false
    }
}

import AppKit
import Foundation
import CodeBridgeNativeProbe
import CodeBridgeIPC

/// CodeBridge.app — signed menu-bar host adapter.
///
/// Normal startup enables Computer; `--approvals-only` and `--runtime-only` never construct it.
/// The opt-in `--phase0b-probe` path runs the shared probe in this process.
///
/// Scriptable Phase 0 path — `CodeBridge --phase0-probe <probe>` runs the bundled
/// `codebridge-probe` **as a child of this app process** and exits. Used for the TCC attribution
/// spike, launched through LaunchServices so the app (not a shell) is the responsible process:
///
///   open -a CodeBridge.app --args --phase0-probe permissions
///
/// The raw probe JSON is written under `~/Library/Logs/CodeBridge/`.
let arguments = CommandLine.arguments
if DevelopmentAccessDemo.requested(arguments) {
    exit(DevelopmentAccessDemo.run(arguments: arguments))
}
if ProjectManagementDemo.requested(arguments) {
    exit(ProjectManagementDemo.run(arguments: arguments))
}
let launchMode: AppLaunchMode
do {
    launchMode = try AppLaunchMode.parse(arguments)
} catch {
    FileHandle.standardError.write(Data(("CodeBridge: \(error)\n").utf8))
    exit(2)
}
if !launchMode.hasComputerHost {
    // Do not construct the normal delegate or silently switch another running App.
    if let identity = Bundle.main.bundleIdentifier,
       NSRunningApplication.runningApplications(withBundleIdentifier: identity).contains(where: { $0.processIdentifier != getpid() }) {
        FileHandle.standardError.write(Data("CodeBridge: an instance is already running; mode unchanged. Quit it explicitly before launching \(launchMode.displayName).\n".utf8))
        exit(2)
    }
    let application = NSApplication.shared
    let delegate = RestrictedAppDelegate(mode: launchMode)
    application.delegate = delegate
    _ = application.setActivationPolicy(.accessory)
    withExtendedLifetime(delegate) { application.run() }
    exit(0)
}
if SignedRuntimeCLI.requested(arguments) {
    do {
        exit(try SignedRuntimeCLI.run(arguments: arguments))
    } catch {
        FileHandle.standardError.write(Data(("CodeBridge runtime: \(error)\n").utf8))
        exit(3)
    }
}
if arguments.contains("--phase0b-probe") {
    do {
        exit(try Phase0BAcceptance.run(arguments: arguments))
    } catch let error as ProbeCLIError {
        FileHandle.standardError.write(Data(("CodeBridge: \(error.description)\n").utf8))
        exit(error.exitCode)
    } catch {
        FileHandle.standardError.write(Data(("CodeBridge: \(error)\n").utf8))
        exit(3)
    }
}
if let flagIndex = arguments.firstIndex(of: "--phase0-probe"), flagIndex + 1 < arguments.count {
    let probe = arguments[flagIndex + 1]
    let outcome = ProbeChildRunner.run(probe: probe)
    FileHandle.standardOutput.write(Data((outcome.body + "\n").utf8))
    exit(outcome.ok ? 0 : 1)
}

if let identity = Bundle.main.bundleIdentifier,
   NSRunningApplication.runningApplications(withBundleIdentifier: identity).contains(where: { $0.processIdentifier != getpid() }) {
    FileHandle.standardError.write(Data("CodeBridge: an instance is already running; mode unchanged. Quit it explicitly before changing host mode.\n".utf8))
    exit(2)
}
let application = NSApplication.shared
let delegate = AppDelegate()
application.delegate = delegate
_ = application.setActivationPolicy(.accessory)
application.run()

import Darwin
import CodeBridgeIPC
import Foundation
import Security

/// Production F2 topology (2026-10-03 architecture amendment): the daemon is a separately signed
/// per-user LaunchAgent installed physically OUTSIDE CodeBridge.app. This controller implements
/// the install/update/uninstall transaction and launchd lifecycle for that external daemon.
///
/// Layout:
///   ~/Library/Application Support/CodeBridge/bin/codebridged   (stable production path)
///   ~/Library/LaunchAgents/com.codebridge.daemon.plist         (user LaunchAgent)
///
/// The app bundle carries `Contents/Resources/DaemonPayload/codebridged` purely as a source
/// artifact for installation; launchd only ever executes the installed external copy.
///
/// Security invariants:
/// - payload and installed binary are verified via SecStaticCode/SecCodeCheckValidity
///   (identifier com.codebridge.daemon, expected Team, non-ad-hoc, Apple-anchored DR);
/// - install is staged and atomically swapped; failure rolls back;
/// - launchctl is invoked with a strict argv (no shell), timeout and structured errors.
enum DaemonInstallerError: Error, CustomStringConvertible {
    case payloadMissing(String)
    case signatureVerificationFailed(String)
    case stagingFailed(String)
    case plistWriteFailed(String)
    case launchctlFailed(command: String, exitCode: Int32, stderr: String)
    case daemonNotRunning
    case rollback(String)
    case externalLocationPolicyFailed(String)

    var description: String {
        switch self {
        case .payloadMissing(let p): return "daemon payload missing: \(p)"
        case .signatureVerificationFailed(let d): return "signature verification failed: \(d)"
        case .stagingFailed(let d): return "staging failed: \(d)"
        case .plistWriteFailed(let d): return "LaunchAgent plist write failed: \(d)"
        case .launchctlFailed(let c, let e, let s): return "launchctl \(c) failed (exit \(e)): \(s)"
        case .daemonNotRunning: return "daemon is not running after bootstrap"
        case .rollback(let d): return "install rolled back: \(d)"
        case .externalLocationPolicyFailed(let d): return "external-location policy failed: \(d)"
        }
    }
}

final class DaemonInstaller {
    struct InstalledDaemon {
        let url: URL
        let cdhash: String?
        let teamIdentifier: String?
    }

    /// The daemon's signing identifier; matches the sealed Info.plist expectation.
    static let daemonSigningIdentifier = "com.codebridge.daemon"

    let supportDirectory: URL
    let binDirectory: URL
    let daemonURL: URL
    let stagingDirectory: URL
    let plistURL: URL
    let label: String

    init(supportDirectory: URL = FileManager.default
            .urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("CodeBridge", isDirectory: true),
         launchAgentsDirectory: URL? = nil,
         label: String = HostIPCPaths.daemonLaunchAgentLabel) {
        self.supportDirectory = supportDirectory
        self.binDirectory = supportDirectory.appendingPathComponent("bin", isDirectory: true)
        self.daemonURL = binDirectory.appendingPathComponent(HostIPCPaths.daemonExecutableName)
        self.stagingDirectory = supportDirectory.appendingPathComponent(".install-staging", isDirectory: true)
        let home = FileManager.default.homeDirectoryForCurrentUser
        self.plistURL = (launchAgentsDirectory ?? home
            .appendingPathComponent("Library/LaunchAgents", isDirectory: true))
            .appendingPathComponent(label + ".plist")
        self.label = label
    }

    /// Shared production installer (stable user-level paths).
    static let shared = DaemonInstaller()

    // MARK: - Paths

    var payloadURL: URL {
        Bundle.main.bundleURL.appendingPathComponent("Contents/Resources/DaemonPayload/\(HostIPCPaths.daemonExecutableName)")
    }

    var isInstalled: Bool {
        FileManager.default.fileExists(atPath: daemonURL.path)
    }

    /// The production daemon must live outside the app bundle (F2 topology invariant).
    func verifyExternalLocation(_ url: URL) throws {
        guard DaemonLocationPolicy.isExternal(url) else {
            throw DaemonInstallerError.externalLocationPolicyFailed(
                "daemon realpath \(url.resolvingSymlinksInPath().path) is inside an app bundle"
            )
        }
    }

    // MARK: - Signature verification (Security framework, not codesign CLI parsing)

    /// Verifies a static code at `url` against the daemon requirement: identifier, expected team
    /// (from the app's own Info.plist, not hard-coded), Apple-anchored DR, non-ad-hoc.
    func verifySignature(at url: URL) throws -> InstalledDaemon {
        var staticCode: SecStaticCode?
        let status = SecStaticCodeCreateWithPath(url as CFURL, [], &staticCode)
        guard status == errSecSuccess, let code = staticCode else {
            throw DaemonInstallerError.signatureVerificationFailed(
                "SecStaticCodeCreateWithPath osStatus \(status) for \(url.path)"
            )
        }

        let expectedTeam = (Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String) ?? ""
        guard !expectedTeam.isEmpty else {
            throw DaemonInstallerError.signatureVerificationFailed("missing sealed App Team ID")
        }
        guard let requirement = PeerRequirement.make(
            identifier: DaemonInstaller.daemonSigningIdentifier, teamIdentifier: expectedTeam
        ) else {
            throw DaemonInstallerError.signatureVerificationFailed("cannot build peer requirement")
        }
        let check = SecStaticCodeCheckValidity(code, [], requirement)
        guard check == errSecSuccess else {
            throw DaemonInstallerError.signatureVerificationFailed(
                "SecCodeCheckValidity osStatus \(check) for \(url.path)"
            )
        }

        var info: CFDictionary?
        guard SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &info) == errSecSuccess,
              let signing = info as? [String: Any] else {
            throw DaemonInstallerError.signatureVerificationFailed("SecCodeCopySigningInformation failed")
        }
        guard (signing[kSecCodeInfoIdentifier as String] as? String) == DaemonInstaller.daemonSigningIdentifier else {
            throw DaemonInstallerError.signatureVerificationFailed("identifier mismatch")
        }
        let team = signing[kSecCodeInfoTeamIdentifier as String] as? String
        guard let team, !team.isEmpty else {
            throw DaemonInstallerError.signatureVerificationFailed("missing team identifier (ad-hoc?)")
        }
        let cdhash = (signing[kSecCodeInfoUnique as String] as? Data)?
            .map { String(format: "%02x", $0) }.joined()
        return InstalledDaemon(url: url, cdhash: cdhash, teamIdentifier: team)
    }

    // MARK: - Install transaction

    /// Installs (or updates) the external daemon and bootstraps the LaunchAgent.
    /// Any failure rolls back to the previous binary or leaves the daemon uninstalled.
    func install() throws -> InstalledDaemon {
        let fm = FileManager.default
        guard fm.fileExists(atPath: payloadURL.path) else {
            throw DaemonInstallerError.payloadMissing(payloadURL.path)
        }
        _ = try verifySignature(at: payloadURL)
        try verifyExternalLocation(daemonURL)
        try fm.createDirectory(at: binDirectory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o755])
        try verifyExternalLocation(daemonURL)

        // A fresh private stage destroys old symlinks. The staged bytes, not merely
        // their source, are signature-verified before atomic same-filesystem rename.
        if fm.fileExists(atPath: stagingDirectory.path) { try fm.removeItem(at: stagingDirectory) }
        try fm.createDirectory(at: stagingDirectory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        defer { try? fm.removeItem(at: stagingDirectory) }
        let stagingBinary = stagingDirectory.appendingPathComponent(HostIPCPaths.daemonExecutableName)
        try fm.copyItem(at: payloadURL, to: stagingBinary)
        try fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: stagingBinary.path)
        _ = try verifySignature(at: stagingBinary)

        let previousBinary = stagingDirectory.appendingPathComponent("codebridged.previous")
        let hadPrevious = fm.fileExists(atPath: daemonURL.path)
        if hadPrevious { try fm.copyItem(at: daemonURL, to: previousBinary) }
        let previousPlist = fm.fileExists(atPath: plistURL.path) ? try Data(contentsOf: plistURL) : nil
        let wasLoaded = (try? DaemonLaunchctl.inspect(label: label)) != nil
        var swapped = false
        do {
            try atomicRename(stagingBinary, to: daemonURL)
            swapped = true
            try writeLaunchAgentPlist()
            if wasLoaded { try launchctl(["bootout", "gui/\(getuid())/\(label)"]) }
            try launchctl(["bootstrap", "gui/\(getuid())", plistURL.path])
            try launchctl(["kickstart", "-k", "gui/\(getuid())/\(label)"])
            // A launchd PID alone is not readiness: an immediately exiting signed
            // payload can briefly have a PID and still leave a dead installed job.
            let deadline = ProcessInfo.processInfo.systemUptime + 15
            let team = Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String
            var healthy = false
            while ProcessInfo.processInfo.systemUptime < deadline {
                let remaining = deadline - ProcessInfo.processInfo.systemUptime
                let client = HostIPCClient(configuration: .init(
                    socketPath: supportDirectory.appendingPathComponent("run/hostipc.sock").path,
                    role: HostIPCRole.diagnostics,
                    capabilities: ["host"],
                    expectedDaemon: ExpectedPeerSignature(
                        signingIdentifier: Self.daemonSigningIdentifier, teamIdentifier: team
                    ),
                    allowUnverifiedPeer: false,
                    timeout: min(1, remaining / 3)
                ))
                do {
                    let before = try DaemonLaunchctl.inspect(label: label)
                    try client.connect()
                    let health = try client.health()
                    let after = try DaemonLaunchctl.inspect(label: label)
                    if let pid = before.pid, pid > 0, after.pid == pid,
                       health["pid"]?.intValue == Int(pid),
                       health["status"]?.stringValue == "ok",
                       health["computer_tcc"]?["safe"]?.boolValue == true {
                        healthy = true
                    }
                } catch {
                    // Startup may not have opened its listener yet. Retry only
                    // within this transaction's bounded readiness window.
                }
                client.close()
                if healthy { break }
                let delay = min(0.1, deadline - ProcessInfo.processInfo.systemUptime)
                if delay > 0 { Thread.sleep(forTimeInterval: delay) }
            }
            guard healthy else { throw DaemonInstallerError.daemonNotRunning }
            return try verifySignature(at: daemonURL)
        } catch {
            guard swapped else { throw error }
            // Restore the binary AND launch configuration, not a previous binary
            // under the new release's arguments. Store migrations remain forward-only.
            do {
                if (try? DaemonLaunchctl.inspect(label: label)) != nil {
                    try launchctl(["bootout", "gui/\(getuid())/\(label)"])
                }
                if hadPrevious {
                    try atomicRename(previousBinary, to: daemonURL)
                } else if fm.fileExists(atPath: daemonURL.path) {
                    try fm.removeItem(at: daemonURL)
                }
                if let previousPlist {
                    try previousPlist.write(to: plistURL, options: .atomic)
                } else if fm.fileExists(atPath: plistURL.path) {
                    try fm.removeItem(at: plistURL)
                }
                if wasLoaded {
                    try launchctl(["bootstrap", "gui/\(getuid())", plistURL.path])
                }
            } catch let rollbackError {
                throw DaemonInstallerError.rollback("\(error); recovery failed: \(rollbackError)")
            }
            throw error
        }
    }

    private func atomicRename(_ source: URL, to destination: URL) throws {
        guard Darwin.rename(source.path, destination.path) == 0 else {
            throw DaemonInstallerError.stagingFailed("rename failed: \(String(cString: strerror(errno)))")
        }
    }

    /// Uninstalls the external daemon: bootout, remove plist and binary, keep runtime data.
    func uninstall() throws {
        let fm = FileManager.default
        _ = try? launchctl(["bootout", "gui/\(getuid())/\(label)"])
        if fm.fileExists(atPath: plistURL.path) { try fm.removeItem(at: plistURL) }
        if fm.fileExists(atPath: daemonURL.path) { try fm.removeItem(at: daemonURL) }
        _ = try? fm.removeItem(at: stagingDirectory)
    }

    // MARK: - LaunchAgent plist

    func writeLaunchAgentPlist() throws {
        let fm = FileManager.default
        let agentsDirectory = plistURL.deletingLastPathComponent()
        try fm.createDirectory(at: agentsDirectory, withIntermediateDirectories: true)

        let programArguments = [daemonURL.path, "run",
                                "-data-dir", supportDirectory.path,
                                "-run-dir", supportDirectory.appendingPathComponent("run").path,
                                "-log", supportDirectory.appendingPathComponent("logs/daemon.log").path]
        let team = (Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String) ?? ""
        guard !team.isEmpty else {
            throw DaemonInstallerError.signatureVerificationFailed("missing sealed App Team ID")
        }
        var environment = ["CODEBRIDGE_APP_TEAM_ID": team, "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app"]
        if Bundle.main.object(forInfoDictionaryKey: "CodeBridgePhase0Debug") as? Bool == true {
            environment["CODEBRIDGE_PHASE0_DEBUG"] = "1"
            environment["CODEBRIDGE_PHASE0_PROBE"] = Bundle.main.bundlePath + "/Contents/MacOS/codebridge-probe"
        }
        let plist: [String: Any] = [
            "Label": label,
            "ProgramArguments": programArguments,
            "EnvironmentVariables": environment,
            "RunAtLoad": true,
            "KeepAlive": ["SuccessfulExit": false],
            "ThrottleInterval": 5,
            "StandardOutPath": supportDirectory.appendingPathComponent("logs/daemon.stdout.log").path,
            "StandardErrorPath": supportDirectory.appendingPathComponent("logs/daemon.stderr.log").path,
        ]
        let data = try PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0)
        let stagingPlist = stagingDirectory.appendingPathComponent(label + ".plist")
        try data.write(to: stagingPlist)
        guard (try? stagedPlistIsValid(stagingPlist)) == true else {
            throw DaemonInstallerError.plistWriteFailed("generated plist failed plutil -lint")
        }
        try atomicRename(stagingPlist, to: plistURL)
        try fm.createDirectory(
            at: supportDirectory.appendingPathComponent("logs", isDirectory: true),
            withIntermediateDirectories: true
        )
    }

    private func stagedPlistIsValid(_ url: URL) throws -> Bool {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/plutil")
        process.arguments = ["-lint", url.path]
        try process.run()
        process.waitUntilExit()
        return process.terminationStatus == 0
    }

    // MARK: - launchctl encapsulation

    /// Runs launchctl with a strict argv (never a shell string), with a timeout, and maps
    /// failures to structured errors.
    @discardableResult
    func launchctl(_ arguments: [String], timeout: TimeInterval = 15) throws -> String {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/launchctl")
        process.arguments = arguments
        let out = Pipe()
        let err = Pipe()
        process.standardOutput = out
        process.standardError = err
        try process.run()

        let queue = DispatchQueue(label: "cb.launchctl")
        var timedOut = false
        queue.asyncAfter(deadline: .now() + timeout) { [weak process] in
            if process?.isRunning == true { timedOut = true; process?.terminate() }
        }
        process.waitUntilExit()
        let stderrData = err.fileHandleForReading.readDataToEndOfFile()
        let stderrText = String(data: stderrData, encoding: .utf8) ?? ""
        guard !timedOut, process.terminationStatus == 0 else {
            throw DaemonInstallerError.launchctlFailed(
                command: arguments.joined(separator: " "),
                exitCode: process.terminationStatus,
                stderr: timedOut ? "timed out after \(timeout)s" : stderrText
            )
        }
        return String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
    }
}

/// Read-only launchd inspection for the external daemon job.
enum DaemonLaunchctl {
    struct JobSnapshot {
        let pid: Int32?
        let state: String?
        let program: String?
    }

    static func inspect(label: String) throws -> JobSnapshot {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/bin/launchctl")
        process.arguments = ["print", "gui/\(getuid())/\(label)"]
        let out = Pipe()
        process.standardOutput = out
        process.standardError = Pipe()
        try process.run()
        process.waitUntilExit()
        guard process.terminationStatus == 0 else {
            throw DaemonInstallerError.launchctlFailed(
                command: "print", exitCode: process.terminationStatus,
                stderr: "job not found"
            )
        }
        let text = String(data: out.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? ""
        var pid: Int32?
        var state: String?
        var program: String?
        for line in text.split(separator: "\n") {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("pid ="), let value = Int32(trimmed.split(separator: "=")[1].trimmingCharacters(in: .whitespaces)) {
                pid = value
            }
            if trimmed.hasPrefix("state =") {
                state = trimmed.split(separator: "=", maxSplits: 1)[1]
                    .trimmingCharacters(in: .whitespaces)
            }
            if trimmed.hasPrefix("program =") {
                program = trimmed.split(separator: "=", maxSplits: 1)[1]
                    .trimmingCharacters(in: .whitespaces)
            }
        }
        return JobSnapshot(pid: pid, state: state, program: program)
    }
}

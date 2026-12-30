import CryptoKit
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

    enum DaemonSyncDecision: Equatable {
        case upToDate(cdhash: String)
        case needsUpdate(payloadCDHash: String, installedCDHash: String?)
        case skip(reason: String)
    }

    /// The daemon's signing identifier; matches the sealed Info.plist expectation.
    static let daemonSigningIdentifier = "com.codebridge.daemon"

    private let installLock = NSLock()
    let supportDirectory: URL
    let binDirectory: URL
    let daemonURL: URL
    let stagingDirectory: URL
    let plistURL: URL
    let label: String
    /// True ONLY when running inside an explicitly marked `unsigned-dev` app bundle.
    /// Signed builds always stay `false` and enforce full Apple-anchored SecStaticCode checks.
    let allowUnsignedDevMode: Bool
#if P27_SYSTEM_QUALIFICATION
    struct QualificationLaunch {
        let payload: URL
        let arguments: [String]
        let environment: [String: String]
    }
    var qualificationLaunch: QualificationLaunch?
#endif

    init(supportDirectory: URL = FileManager.default
            .urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("CodeBridge", isDirectory: true),
         launchAgentsDirectory: URL? = nil,
         label: String = HostIPCPaths.daemonLaunchAgentLabel,
         allowUnsignedDevMode: Bool = HostIPCPaths.isUnsignedDevBundle()) {
        self.supportDirectory = supportDirectory
        self.binDirectory = supportDirectory.appendingPathComponent("bin", isDirectory: true)
        self.daemonURL = binDirectory.appendingPathComponent(HostIPCPaths.daemonExecutableName)
        self.stagingDirectory = supportDirectory.appendingPathComponent(".install-staging", isDirectory: true)
        let home = FileManager.default.homeDirectoryForCurrentUser
        self.plistURL = (launchAgentsDirectory ?? home
            .appendingPathComponent("Library/LaunchAgents", isDirectory: true))
            .appendingPathComponent(label + ".plist")
        self.label = label
        self.allowUnsignedDevMode = allowUnsignedDevMode
    }

    /// Shared production installer (stable user-level paths).
    static let shared = DaemonInstaller()

    // MARK: - Paths

    var payloadURL: URL {
#if P27_SYSTEM_QUALIFICATION
        if let qualificationLaunch { return qualificationLaunch.payload }
#endif
        return Bundle.main.bundleURL.appendingPathComponent("Contents/Resources/DaemonPayload/\(HostIPCPaths.daemonExecutableName)")
    }

    var isInstalled: Bool {
        FileManager.default.fileExists(atPath: daemonURL.path)
    }

    /// Pure policy helper deciding whether an already-installed external daemon
    /// should be automatically reconciled to the App bundle's signed payload.
    /// Never installs on a fresh machine where no external daemon/plist exists,
    /// and never runs when the bundle payload fails signature verification.
    static func evaluateInstalledSync(
        daemonBinaryInstalled: Bool,
        plistInstalled: Bool,
        payloadCDHash: String?,
        installedCDHash: String?
    ) -> DaemonSyncDecision {
        guard daemonBinaryInstalled, plistInstalled else {
            return .skip(reason: "not_installed")
        }
        guard let payloadCDHash, !payloadCDHash.isEmpty else {
            return .skip(reason: "payload_unverified")
        }
        if installedCDHash == payloadCDHash {
            return .upToDate(cdhash: payloadCDHash)
        }
        return .needsUpdate(payloadCDHash: payloadCDHash, installedCDHash: installedCDHash)
    }

    func syncDecision() -> DaemonSyncDecision {
        let fm = FileManager.default
        let binaryInstalled = fm.fileExists(atPath: daemonURL.path)
        let plistInstalled = fm.fileExists(atPath: plistURL.path)
        guard binaryInstalled, plistInstalled else {
            return .skip(reason: "not_installed")
        }
        guard fm.fileExists(atPath: payloadURL.path),
              let payloadInfo = try? verifyBinaryForCurrentBuild(at: payloadURL) else {
            return .skip(reason: "payload_unverified")
        }
        let installedInfo = try? verifyBinaryForCurrentBuild(at: daemonURL)
        let decision = Self.evaluateInstalledSync(
            daemonBinaryInstalled: binaryInstalled,
            plistInstalled: plistInstalled,
            payloadCDHash: payloadInfo.cdhash,
            installedCDHash: installedInfo?.cdhash
        )
        if case .upToDate(let hash) = decision, !launchAgentAuthMatchesCurrentBuild() {
            return .needsUpdate(payloadCDHash: hash, installedCDHash: installedInfo?.cdhash)
        }
        return decision
    }

    private func launchAgentAuthMatchesCurrentBuild() -> Bool {
        let existingEnv = readExistingLaunchAgent().environment
        let plistTeam = (existingEnv["CODEBRIDGE_APP_TEAM_ID"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let plistUnsigned = existingEnv["CODEBRIDGE_ALLOW_UNSIGNED_APP"] == "1"
        if allowUnsignedDevMode {
            return plistTeam.isEmpty && plistUnsigned
        }
        let expectedTeam = ((Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String) ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return !expectedTeam.isEmpty && plistTeam == expectedTeam && !plistUnsigned
    }

    /// Automatically upgrades an already-installed external daemon when the App
    /// bundle carries a verified newer/different signed payload CDHash.
    /// Returns the newly installed daemon if an upgrade ran, or nil if no-op.
    @discardableResult
    func reconcileInstalledDaemonIfNeeded() throws -> InstalledDaemon? {
        installLock.lock()
        defer { installLock.unlock() }
        guard case .needsUpdate = syncDecision() else {
            return nil
        }
        return try installUnlocked()
    }

    /// The production daemon must live outside the app bundle (F2 topology invariant).
    func verifyExternalLocation(_ url: URL) throws {
        guard DaemonLocationPolicy.isExternal(url) else {
            throw DaemonInstallerError.externalLocationPolicyFailed(
                "daemon realpath \(url.resolvingSymlinksInPath().path) is inside an app bundle"
            )
        }
    }

    /// Dispatches binary verification based on the running bundle's build kind:
    /// - Signed builds strictly require Apple-anchored `SecStaticCodeCheckValidity` + Team ID.
    /// - Explicitly marked `unsigned-dev` builds verify Mach-O integrity and compute SHA-256.
    func verifyBinaryForCurrentBuild(at url: URL) throws -> InstalledDaemon {
        if allowUnsignedDevMode {
            return try verifyUnsignedPayload(at: url)
        }
        return try verifySignature(at: url)
    }

    /// Validates an `unsigned-dev` daemon binary (regular executable Mach-O) and returns
    /// its SHA-256 digest so auto-reconcile detects upgrades across 1-click app updates.
    func verifyUnsignedPayload(at url: URL) throws -> InstalledDaemon {
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: url.path, isDirectory: &isDir), !isDir.boolValue else {
            throw DaemonInstallerError.payloadMissing(url.path)
        }
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        guard let magicData = try handle.read(upToCount: 4), magicData.count == 4 else {
            throw DaemonInstallerError.signatureVerificationFailed("daemon binary at \(url.path) is empty or truncated")
        }
        let magic = magicData.withUnsafeBytes { $0.load(as: UInt32.self) }
        let validMachO: Set<UInt32> = [0xfeedface, 0xcefaedfe, 0xfeedfacf, 0xcffaedfe, 0xcafebabe, 0xbebafeca]
        guard validMachO.contains(magic) else {
            throw DaemonInstallerError.signatureVerificationFailed("daemon binary at \(url.path) is not a valid Mach-O executable")
        }
        var hasher = SHA256()
        hasher.update(data: magicData)
        while let chunk = try handle.read(upToCount: 256 * 1024), !chunk.isEmpty {
            hasher.update(data: chunk)
        }
        let digest = hasher.finalize().map { String(format: "%02x", $0) }.joined()
        return InstalledDaemon(url: url, cdhash: "sha256:\(digest)", teamIdentifier: nil)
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
        installLock.lock()
        defer { installLock.unlock() }
        return try installUnlocked()
    }

    private func installUnlocked() throws -> InstalledDaemon {
        let fm = FileManager.default
        guard fm.fileExists(atPath: payloadURL.path) else {
            throw DaemonInstallerError.payloadMissing(payloadURL.path)
        }
        _ = try verifyBinaryForCurrentBuild(at: payloadURL)
        try verifyExternalLocation(daemonURL)
        try fm.createDirectory(at: binDirectory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o755])
        try verifyExternalLocation(daemonURL)

        // A fresh private stage destroys old symlinks. The staged bytes, not merely
        // their source, are verified before atomic same-filesystem rename.
        if fm.fileExists(atPath: stagingDirectory.path) { try fm.removeItem(at: stagingDirectory) }
        try fm.createDirectory(at: stagingDirectory, withIntermediateDirectories: true,
                               attributes: [.posixPermissions: 0o700])
        defer { try? fm.removeItem(at: stagingDirectory) }
        let stagingBinary = stagingDirectory.appendingPathComponent(HostIPCPaths.daemonExecutableName)
        try fm.copyItem(at: payloadURL, to: stagingBinary)
        try fm.setAttributes([.posixPermissions: 0o755], ofItemAtPath: stagingBinary.path)
        _ = try verifyBinaryForCurrentBuild(at: stagingBinary)

        let previousBinary = stagingDirectory.appendingPathComponent("codebridged.previous")
        let hadPrevious = fm.fileExists(atPath: daemonURL.path)
        if hadPrevious { try fm.copyItem(at: daemonURL, to: previousBinary) }
        let previousPlist = fm.fileExists(atPath: plistURL.path) ? try Data(contentsOf: plistURL) : nil
        let existingJob = try? DaemonLaunchctl.inspect(label: label)
        let wasLoaded = existingJob != nil || ((try? DaemonLaunchctl.containsJob(label: label)) == true)
        var swapped = false
        do {
            try atomicRename(stagingBinary, to: daemonURL)
            swapped = true
            try writeLaunchAgentPlist()
            if wasLoaded {
                try bootoutAndWait(fallbackPID: existingJob?.pid)
            }
            try bootstrapWithRetry()
            try launchctl(["kickstart", "-k", "gui/\(getuid())/\(label)"])
            // A launchd PID alone is not readiness: an immediately exiting
            // payload can briefly have a PID and still leave a dead installed job.
            let deadline = ProcessInfo.processInfo.systemUptime + 15
            let team = Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String
            var healthy = false
            while ProcessInfo.processInfo.systemUptime < deadline {
                let remaining = deadline - ProcessInfo.processInfo.systemUptime
                let clientConfig: HostIPCClient.Configuration
                if allowUnsignedDevMode {
                    clientConfig = HostIPCClient.Configuration(
                        socketPath: supportDirectory.appendingPathComponent("run/hostipc.sock").path,
                        role: HostIPCRole.app,
                        capabilities: ["host"],
                        expectedDaemon: nil,
                        allowUnverifiedPeer: false,
                        allowUnsignedDevBundle: true,
                        timeout: min(1, remaining / 3)
                    )
                } else {
                    clientConfig = HostIPCClient.Configuration(
                        socketPath: supportDirectory.appendingPathComponent("run/hostipc.sock").path,
                        role: HostIPCRole.diagnostics,
                        capabilities: ["host"],
                        expectedDaemon: ExpectedPeerSignature(
                            signingIdentifier: Self.daemonSigningIdentifier, teamIdentifier: team
                        ),
                        allowUnverifiedPeer: false,
                        allowUnsignedDevBundle: false,
                        timeout: min(1, remaining / 3)
                    )
                }
                let client = HostIPCClient(configuration: clientConfig)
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
            let verified = try verifyBinaryForCurrentBuild(at: daemonURL)
            // Sweep legacy ad-hoc rollback binary if present after verified upgrade.
            let legacyPrevious = binDirectory.appendingPathComponent("codebridged.previous")
            if fm.fileExists(atPath: legacyPrevious.path) {
                try? fm.removeItem(at: legacyPrevious)
            }
            return verified
        } catch {
            guard swapped else { throw error }
            // Restore the binary AND launch configuration, not a previous binary
            // under the new release's arguments. Store migrations remain forward-only.
            do {
                let currentJob = try? DaemonLaunchctl.inspect(label: label)
                let stillLoaded = currentJob != nil || ((try? DaemonLaunchctl.containsJob(label: label)) == true)
                if stillLoaded {
                    try bootoutAndWait(fallbackPID: currentJob?.pid ?? existingJob?.pid)
                } else if wasLoaded {
                    _ = DaemonLaunchctl.waitForBootoutTeardown(label: label, previousPID: existingJob?.pid)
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
                    try bootstrapWithRetry()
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
        installLock.lock()
        defer { installLock.unlock() }
        let fm = FileManager.default
        _ = try? bootoutAndWait()
        if fm.fileExists(atPath: plistURL.path) { try fm.removeItem(at: plistURL) }
        if fm.fileExists(atPath: daemonURL.path) { try fm.removeItem(at: daemonURL) }
        let legacyPrevious = binDirectory.appendingPathComponent("codebridged.previous")
        if fm.fileExists(atPath: legacyPrevious.path) { try? fm.removeItem(at: legacyPrevious) }
        _ = try? fm.removeItem(at: stagingDirectory)
    }

    private func bootoutAndWait(fallbackPID: Int32? = nil, timeout: TimeInterval = 5.0) throws {
        let livePID = (try? DaemonLaunchctl.inspect(label: label))?.pid ?? fallbackPID
        let target = "gui/\(getuid())/\(label)"
        do {
            try launchctl(["bootout", target])
        } catch {
            guard DaemonLaunchctl.isNotLoadedBootoutError(error) else {
                throw error
            }
        }
        _ = DaemonLaunchctl.waitForBootoutTeardown(
            label: label,
            previousPID: livePID,
            timeout: timeout
        )
    }

    private func bootstrapWithRetry(timeout: TimeInterval = 6.0) throws {
        try DaemonLaunchctl.bootstrapWithRetry(
            domain: "gui/\(getuid())",
            label: label,
            plistPath: plistURL.path,
            timeout: timeout
        ) { arguments in
            _ = try self.launchctl(arguments)
        }
    }

    // MARK: - LaunchAgent plist

    func writeLaunchAgentPlist() throws {
        let fm = FileManager.default
        let agentsDirectory = plistURL.deletingLastPathComponent()
        try fm.createDirectory(at: agentsDirectory, withIntermediateDirectories: true)

        var programArguments = [daemonURL.path, "run",
                                "-data-dir", supportDirectory.path,
                                "-run-dir", supportDirectory.appendingPathComponent("run").path,
                                "-log", supportDirectory.appendingPathComponent("logs/daemon.log").path]
        var environment: [String: String]
        if allowUnsignedDevMode {
            environment = [
                "CODEBRIDGE_ALLOW_UNSIGNED_APP": "1",
                "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app",
            ]
        } else {
            let team = (Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String) ?? ""
            guard !team.isEmpty else {
                throw DaemonInstallerError.signatureVerificationFailed("missing sealed App Team ID")
            }
            environment = ["CODEBRIDGE_APP_TEAM_ID": team, "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app"]
        }
        if Bundle.main.object(forInfoDictionaryKey: "CodeBridgePhase0Debug") as? Bool == true {
            environment["CODEBRIDGE_PHASE0_DEBUG"] = "1"
            environment["CODEBRIDGE_PHASE0_PROBE"] = Bundle.main.bundlePath + "/Contents/MacOS/codebridge-probe"
        }
#if P27_SYSTEM_QUALIFICATION
        if let qualificationLaunch {
            // LaunchAgent EnvironmentVariables augments launchd's environment;
            // only env -i actually prevents inherited secrets/configuration.
            let assignments = qualificationLaunch.environment.keys.sorted().map {
                "\($0)=\(qualificationLaunch.environment[$0]!)"
            }
            programArguments = ["/usr/bin/env", "-i"] + assignments + [daemonURL.path] + qualificationLaunch.arguments
            environment = [:]
        }
#endif
        // Preserve operator configuration the installer does not own: an update
        // must not drop hand-added tunnel settings, proxy arguments or provider
        // binaries (see LaunchAgentMerge).
        let existing = readExistingLaunchAgent()
        programArguments = LaunchAgentMerge.arguments(generated: programArguments, existing: existing.arguments)
        environment = LaunchAgentMerge.environment(generated: environment, existing: existing.environment)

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

    /// Reads the installed LaunchAgent, if any. A missing or unreadable plist
    /// yields empty merge inputs, so a first install writes the generated values.
    private func readExistingLaunchAgent() -> (arguments: [String], environment: [String: String]) {
        guard let data = try? Data(contentsOf: plistURL),
              let plist = try? PropertyListSerialization.propertyList(from: data, options: [], format: nil),
              let dictionary = plist as? [String: Any] else {
            return ([], [:])
        }
        let arguments = dictionary["ProgramArguments"] as? [String] ?? []
        let environment = dictionary["EnvironmentVariables"] as? [String: String] ?? [:]
        return (arguments, environment)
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
        process.environment = ["PATH": "/usr/bin:/bin"]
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
        let parentPID: Int32?
        init(pid: Int32?, state: String?, program: String?, parentPID: Int32? = nil) {
            self.pid = pid; self.state = state; self.program = program; self.parentPID = parentPID
        }
    }

    private static func refused() -> DaemonInstallerError {
        .launchctlFailed(command: "metadata inspection", exitCode: -1, stderr: "job metadata unavailable")
    }

    /// Parses only the three-column, environment-free `launchctl list` table.
    /// Never use `print` or `list <label>`: those expose job configuration.
    static func parseListIfPresent(_ text: String, label: String) throws -> JobSnapshot? {
        guard !label.isEmpty, label.utf8.allSatisfy({
            (48...57).contains($0) || (65...90).contains($0) || (97...122).contains($0) || [45, 46, 95].contains($0)
        }) else { throw refused() }
        let lines = text.split(separator: "\n", omittingEmptySubsequences: true)
        guard let header = lines.first,
              header.split(whereSeparator: { $0.isWhitespace }).map(String.init) == ["PID", "Status", "Label"] else { throw refused() }
        var found: JobSnapshot?
        for line in lines.dropFirst() {
            let columns = line.split(whereSeparator: { $0.isWhitespace })
            guard columns.count == 3, Int32(columns[1]) != nil else { throw refused() }
            let pid: Int32?
            if columns[0] == "-" { pid = nil }
            else {
                guard let parsed = Int32(columns[0]), parsed > 1 else { throw refused() }
                pid = parsed
            }
            if columns[2] == label {
                guard found == nil else { throw refused() }
                found = JobSnapshot(pid: pid, state: pid == nil ? "not running" : "running", program: nil)
            }
        }
        return found
    }

    static func parseList(_ text: String, label: String) throws -> JobSnapshot {
        guard let job = try parseListIfPresent(text, label: label) else { throw refused() }
        return job
    }

    static func parseProcessMetadata(_ text: String, pid: Int32) throws -> JobSnapshot {
        let line = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let fields = line.split(maxSplits: 1, whereSeparator: { $0.isWhitespace })
        guard fields.count == 2, let parent = Int32(fields[0]), parent > 0 else { throw refused() }
        let program = fields[1].trimmingCharacters(in: .whitespaces)
        guard program.hasPrefix("/"), !program.unicodeScalars.contains(where: { CharacterSet.controlCharacters.contains($0) }) else { throw refused() }
        return JobSnapshot(pid: pid, state: "running", program: program, parentPID: parent)
    }

    static func matchesInstalledLaunchdProcess(_ job: JobSnapshot, installedPath: String) -> Bool {
        (job.pid ?? 0) > 1 && job.parentPID == 1 && job.program == installedPath
    }

    static func removalConfirmed(jobPresent: Bool, processProbe: Int32, processErrno: Int32) -> Bool {
        !jobPresent && processProbe == -1 && processErrno == ESRCH
    }

    /// Returns true when `launchctl bootstrap` failed with a transient macOS launchd
    /// teardown/settling error (e.g., exit 5 `Input/output error` right after `bootout`,
    /// or exit 37 `Operation already in progress`).
    static func isTransientBootstrapTeardownError(_ error: Error) -> Bool {
        guard case let DaemonInstallerError.launchctlFailed(command, exitCode, stderr) = error else {
            return false
        }
        guard command.hasPrefix("bootstrap ") || command == "bootstrap" else {
            return false
        }
        if exitCode == 5 || exitCode == 37 {
            return true
        }
        let lowered = stderr.lowercased()
        return lowered.contains("input/output error") || lowered.contains("operation already in progress")
    }

    /// Returns true when `launchctl bootout` failed only because the service was already
    /// unloaded (exit 3 `No such process` or exit 113 `Could not find specified service`).
    static func isNotLoadedBootoutError(_ error: Error) -> Bool {
        guard case let DaemonInstallerError.launchctlFailed(command, exitCode, stderr) = error else {
            return false
        }
        guard command.hasPrefix("bootout ") || command == "bootout" else {
            return false
        }
        if exitCode == 3 || exitCode == 113 {
            return true
        }
        let lowered = stderr.lowercased()
        return lowered.contains("no such process") || lowered.contains("could not find specified service")
    }

    /// Polls until launchd has removed `label` from `launchctl list` and, when a
    /// previous PID was observed, `kill(pid, 0)` confirms `ESRCH`.
    @discardableResult
    static func waitForBootoutTeardown(
        label: String,
        previousPID: Int32?,
        timeout: TimeInterval = 5.0,
        pollInterval: TimeInterval = 0.05,
        now: () -> TimeInterval = { ProcessInfo.processInfo.systemUptime },
        sleep: (TimeInterval) -> Void = { Thread.sleep(forTimeInterval: $0) },
        isJobPresent: (String) throws -> Bool = { try containsJob(label: $0) },
        probePID: (Int32) -> (Int32, Int32) = { pid in
            errno = 0
            let rc = Darwin.kill(pid, 0)
            return (rc, rc == 0 ? 0 : errno)
        }
    ) -> Bool {
        let deadline = now() + max(0, timeout)
        while true {
            let present = (try? isJobPresent(label)) ?? true
            let confirmed: Bool
            if let pid = previousPID, pid > 1 {
                let (probe, probeErrno) = probePID(pid)
                confirmed = removalConfirmed(jobPresent: present, processProbe: probe, processErrno: probeErrno)
            } else {
                confirmed = !present
            }
            if confirmed {
                return true
            }
            let remaining = deadline - now()
            if remaining <= 0 {
                return false
            }
            sleep(min(max(pollInterval, 0.01), remaining))
        }
    }

    /// Runs `launchctl bootstrap <domain> <plistPath>` with bounded retries on
    /// transient launchd teardown errors (exit 5 EIO / exit 37 EALREADY).
    static func bootstrapWithRetry(
        domain: String,
        label: String,
        plistPath: String,
        timeout: TimeInterval = 6.0,
        retryDelays: [TimeInterval] = [0.15, 0.25, 0.4, 0.5, 0.5],
        now: () -> TimeInterval = { ProcessInfo.processInfo.systemUptime },
        sleep: (TimeInterval) -> Void = { Thread.sleep(forTimeInterval: $0) },
        isJobPresent: (String) throws -> Bool = { try containsJob(label: $0) },
        run: ([String]) throws -> Void
    ) throws {
        let serviceTarget = "\(domain)/\(label)"
        let deadline = now() + max(0, timeout)
        var attempt = 0
        var enabledAttempted = false
        var bootoutAttempted = false

        while true {
            do {
                try run(["bootstrap", domain, plistPath])
                return
            } catch {
                guard isTransientBootstrapTeardownError(error) else {
                    throw error
                }
                let remaining = deadline - now()
                guard remaining > 0 else {
                    throw error
                }
                if !enabledAttempted {
                    enabledAttempted = true
                    _ = try? run(["enable", serviceTarget])
                }
                if !bootoutAttempted, (try? isJobPresent(label)) == true {
                    bootoutAttempted = true
                    _ = try? run(["bootout", serviceTarget])
                }
                let delayIndex = min(attempt, max(0, retryDelays.count - 1))
                let plannedDelay = max(0.01, retryDelays.isEmpty ? 0.25 : retryDelays[delayIndex])
                let sleepDuration = min(plannedDelay, max(0, deadline - now()))
                if sleepDuration > 0 {
                    sleep(sleepDuration)
                } else {
                    throw error
                }
                attempt += 1
            }
        }
    }

    static func containsJob(label: String) throws -> Bool {
        try parseListIfPresent(metadata("/bin/launchctl", ["list"]), label: label) != nil
    }

    private static func metadata(_ executable: String, _ arguments: [String]) throws -> String {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: executable)
        process.arguments = arguments
        process.environment = ["PATH": "/usr/bin:/bin"]
        let output = Pipe()
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        try process.run()
        let data = output.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        guard process.terminationStatus == 0, let text = String(data: data, encoding: .utf8) else { throw refused() }
        return text
    }

    static func inspect(label: String) throws -> JobSnapshot {
        let before = try parseList(metadata("/bin/launchctl", ["list"]), label: label)
        guard let pid = before.pid else { return before }
        // Only PPID and executable path; never argv or environment.
        let process = try parseProcessMetadata(metadata("/bin/ps", ["-p", String(pid), "-o", "ppid=", "-o", "comm="]), pid: pid)
        let after = try parseList(metadata("/bin/launchctl", ["list"]), label: label)
        guard after.pid == pid else { throw refused() }
        return JobSnapshot(pid: pid, state: after.state, program: process.program, parentPID: process.parentPID)
    }
}

/// LaunchAgent merge policy.
///
/// The installer owns a fixed set of launch flags and environment keys. Anything
/// else in the existing plist is operator configuration the installer must not
/// silently drop on an update: hand-added tunnel settings
/// (`CODEBRIDGE_TUNNEL_*`), proxy arguments (`-tunnel-extra-arg=…`), provider
/// binaries (`-agent-codex-binary …`) and similar.
///
/// Generated values always win for the flags/keys the installer owns, so a stale
/// socket path or runtime database from an older layout is replaced rather than
/// duplicated.
enum LaunchAgentMerge {
    static let ownedArgumentFlags: Set<String> = [
        "-data-dir", "-run-dir", "-log", "-runtime-db",
        "-mcp-socket", "-host-socket", "-tunnel-health-socket", "-tunnel-token-file", "-tunnel",
    ]
    static let ownedEnvironmentKeys: Set<String> = [
        "CODEBRIDGE_APP_TEAM_ID", "CODEBRIDGE_APP_BUNDLE_ID",
        "CODEBRIDGE_ALLOW_UNSIGNED_APP",
        "CODEBRIDGE_PHASE0_DEBUG", "CODEBRIDGE_PHASE0_PROBE",
    ]

    /// Returns the generated arguments followed by every existing argument the
    /// installer does not own, in their original order.
    static func arguments(generated: [String], existing: [String]) -> [String] {
        guard let runIndex = existing.firstIndex(of: "run") else { return generated }
        var kept: [String] = []
        var index = runIndex + 1
        while index < existing.count {
            let token = existing[index]
            if token.hasPrefix("-") {
                if !token.contains("="), index + 1 < existing.count, !existing[index + 1].hasPrefix("-") {
                    if !ownedArgumentFlags.contains(token) {
                        kept.append(token)
                        kept.append(existing[index + 1])
                    }
                    index += 2
                    continue
                }
                let name = String(token.split(separator: "=", maxSplits: 1).first ?? "")
                if !ownedArgumentFlags.contains(name) { kept.append(token) }
                index += 1
                continue
            }
            kept.append(token)
            index += 1
        }
        return generated + kept
    }

    static func environment(generated: [String: String], existing: [String: String]) -> [String: String] {
        var merged = generated
        for (key, value) in existing where !ownedEnvironmentKeys.contains(key) {
            merged[key] = value
        }
        return merged
    }
}

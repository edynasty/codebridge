import CodeBridgeIPC
import Darwin
import Foundation
import Security

// Standalone signed acceptance app; absent from Package.swift and normal builds.
@main
struct P27SystemQualificationDriver {
    struct Refused: Error {}
    enum Phase: String {
        case arguments, developerID, ownedSetup, installA, installB
        case aCreate, aMatchV1, aMatchV2, aMatchV3, aUpdateV2, aUpdateV3, aDelete, aAbsent, aOrphan, aNamespace, aCleanup
        case bCreate, bMatch, bDelete, bNamespace, bCleanup
        case helperControl, helperReject, helperCleanup, restartA, restartAfterDelete, teardown, removeOwnedRoot, oracle
        case oracleInput, oracleConnect, oraclePeer, oracleHealth, oracleCall, oracleResult, oracleWrite, oracleWritten
        case callTimeout, callTransport, callMalformed, callFrame, callRefused, callInvalidParams, callRoleForbidden, callUnauthorized, callUnsupported, callInternal, callUnexpected
    }
    enum Receipt: String, CaseIterable { case begin, received, refused, childSucceeded, decoded }
    static var phase: Phase = .arguments
    static func emit(_ receipt: Receipt) {
        // Both fields are closed enums. Never print input, material or errors.
        FileHandle.standardError.write(Data("p27-system: phase=\(phase.rawValue) receipt=\(receipt.rawValue)\n".utf8))
    }
    static func enter(_ value: Phase) { phase = value; emit(.begin) }
    static func actionPhase(slot: Int, action: String, revision: Int) throws -> Phase {
        switch (slot, action) {
        case (0, "create"): return .aCreate
        case (0, "match"): return revision == 1 ? .aMatchV1 : (revision == 2 ? .aMatchV2 : .aMatchV3)
        case (0, "update"): return revision == 1 ? .aUpdateV2 : .aUpdateV3
        case (0, "delete"): return .aDelete
        case (0, "absent"): return .aAbsent
        case (0, "orphan"): return .aOrphan
        case (0, "namespace"): return .aNamespace
        case (0, "cleanup"): return .aCleanup
        case (1, "create"): return .bCreate
        case (1, "match"): return .bMatch
        case (1, "delete"): return .bDelete
        case (1, "namespace"): return .bNamespace
        case (1, "cleanup"): return .bCleanup
        default: throw Refused()
        }
    }
    static func forwardOracleDiagnostics(_ data: Data) throws {
        try require(data.count < 4096)
        guard let text = String(data: data, encoding: .utf8) else { throw Refused() }
        let phases: [Phase] = [.oracle, .oracleInput, .oracleConnect, .oraclePeer, .oracleHealth, .oracleCall, .oracleResult, .oracleWrite, .oracleWritten, .callTimeout, .callTransport, .callMalformed, .callFrame, .callRefused, .callInvalidParams, .callRoleForbidden, .callUnauthorized, .callUnsupported, .callInternal, .callUnexpected]
        for line in text.split(separator: "\n") {
            if line == "p27-system: STOP qualification refused; no secret diagnostics" { continue }
            var matched = false
            for child in phases {
                for receipt in Receipt.allCases where line == "p27-system: phase=\(child.rawValue) receipt=\(receipt.rawValue)" {
                    // Reconstruct from enums, never forward captured bytes/errors.
                    FileHandle.standardError.write(Data("p27-system: child_phase=\(child.rawValue) receipt=\(receipt.rawValue)\n".utf8))
                    matched = true
                }
            }
            try require(matched)
        }
    }
    static func require(_ value: Bool) throws { if !value { throw Refused() } }
    static func randomHex() throws -> String {
        var bytes = [UInt8](repeating: 0, count: 24)
        try require(SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess)
        return bytes.map { String(format: "%02x", $0) }.joined()
    }
    static func process(_ executable: String, _ arguments: [String], input: Data? = nil, oracleDiagnostics: Bool = false) throws -> (Int32, Data) {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: executable)
        p.arguments = arguments
        p.environment = ["PATH": "/usr/bin:/bin"]
        let output = Pipe(), pipe = Pipe()
        p.standardOutput = output
        let diagnostics = Pipe()
        if oracleDiagnostics { p.standardError = diagnostics }
        else { p.standardError = FileHandle.nullDevice }
        p.standardInput = pipe
        try p.run()
        let timeout = DispatchWorkItem { if p.isRunning { p.terminate() } }
        DispatchQueue.global().asyncAfter(deadline: .now() + 30, execute: timeout)
        defer { timeout.cancel() }
        if let input { pipe.fileHandleForWriting.write(input) }
        try pipe.fileHandleForWriting.close()
        let data = output.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        if oracleDiagnostics { try forwardOracleDiagnostics(diagnostics.fileHandleForReading.readDataToEndOfFile()) }
        return (p.terminationStatus, data)
    }
    static func developerID(_ path: String, identifier: String, team: String) throws {
        let verified = try process("/usr/bin/codesign", ["--verify", "--strict", path])
        try require(verified.0 == 0)
        // codesign metadata is emitted on stderr. Capture privately, never echo.
        let p = Process(), out = Pipe()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/codesign")
        p.arguments = ["-dv", "--verbose=4", path]
        p.environment = ["PATH": "/usr/bin:/bin"]
        p.standardOutput = FileHandle.nullDevice; p.standardError = out
        try p.run()
        let data = out.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        let text = String(data: data, encoding: .utf8) ?? ""
        try require(p.terminationStatus == 0 && text.contains("Authority=Developer ID Application:") && text.contains("TeamIdentifier=\(team)\n") && text.contains("Identifier=\(identifier)\n"))
    }
    static func designatedRequirement(_ path: String) throws -> String {
        let p = Process(), pipe = Pipe()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/codesign")
        p.arguments = ["-d", "-r-", path]
        p.environment = ["PATH": "/usr/bin:/bin"]
        p.standardOutput = pipe; p.standardError = pipe
        try p.run()
        let bytes = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        let lines = (String(data: bytes, encoding: .utf8) ?? "").split(separator: "\n")
        guard p.terminationStatus == 0, let dr = lines.first(where: { $0.hasPrefix("designated => ") }) else { throw Refused() }
        return String(dr)
    }
    static func main() {
        do { try run() }
        catch {
            emit(.refused)
            // No error interpolation: transport/backend errors may contain secrets.
            FileHandle.standardError.write(Data("p27-system: STOP qualification refused; no secret diagnostics\n".utf8))
            exit(78)
        }
    }
    static func run() throws {
        let args = Array(CommandLine.arguments.dropFirst())
        let team = Bundle.main.object(forInfoDictionaryKey: "CodeBridgeExpectedTeamIdentifier") as? String ?? ""
        try require(team.count == 10)
        if args == ["--oracle"] { enter(.oracle); try oracle(team: team); return }
        try require(args.count == 2 && ["--preflight", "--run"].contains(args[0]) && ["memory", "keychain"].contains(args[1]))
        let backend = args[1]
        let payload = Bundle.main.bundleURL.appendingPathComponent("Contents/Resources/DaemonPayload/codebridged")
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Resources/p27-identity-helper")
        if backend == "keychain" || args[0] == "--preflight" {
            enter(.developerID)
            do {
                try developerID(Bundle.main.bundlePath, identifier: "com.codebridge.app", team: team)
                try developerID(payload.path, identifier: "com.codebridge.daemon", team: team)
                try developerID(helper.path, identifier: "com.codebridge.p27.identity-helper", team: team)
                try require(try designatedRequirement(payload.path) != designatedRequirement(helper.path))
            } catch {
                FileHandle.standardError.write(Data("p27-system: STOP DeveloperID missing/invalid; keychain=false data_created=false\n".utf8))
                throw Refused()
            }
        }
        if args[0] == "--preflight" {
            print("p27-system: preflight=PASS keychain=false")
            return
        }
        enter(.ownedSetup)
        var template = Array("/private/tmp/cbp27-system.XXXXXXXX".utf8CString)
        guard let rootPointer = mkdtemp(&template) else { throw Refused() }
        let root = URL(fileURLWithPath: String(cString: rootPointer), isDirectory: true)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: root.path)
        let runID = try randomHex()
        let a = root.appendingPathComponent("a"), b = root.appendingPathComponent("b")
        let dataDirectories = [a, b]
        var installers: [DaemonInstaller] = []
        var cleaned = false
        // Failure retains the owned namespace ledger, DB and installed binary for
        // exact cleanup; never silently declares success or deletes its evidence.
        defer {
            if !cleaned {
                for installer in installers { _ = try? installer.launchctl(["bootout", "gui/\(getuid())/\(installer.label)"]) }
                print("p27-system: cleanup_pending owned_root=\(root.path)")
            }
        }
        for (index, data) in dataDirectories.enumerated() {
            try FileManager.default.createDirectory(at: data, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            let marker: [String: Any] = ["schema": "codebridge.p27.external.v1", "run_id": runID, "backend": backend, "team": team, "system_approved": backend == "keychain"]
            let markerURL = data.appendingPathComponent("owner.json")
            try JSONSerialization.data(withJSONObject: marker).write(to: markerURL)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: markerURL.path)
            let installer = DaemonInstaller(supportDirectory: data,
                launchAgentsDirectory: root.appendingPathComponent("LaunchAgents"),
                label: "com.codebridge.p27.\(runID).\(index)")
            installer.qualificationLaunch = .init(payload: payload,
                arguments: ["run", "-data-dir", data.path, "-run-dir", data.appendingPathComponent("run").path, "-log", data.appendingPathComponent("logs/daemon.log").path, "-tunnel=false", "-app-team-id", team, "-app-bundle-id", "com.codebridge.app"],
                environment: ["PATH": "/usr/bin:/bin", "CODEBRIDGE_APP_TEAM_ID": team, "CODEBRIDGE_APP_BUNDLE_ID": "com.codebridge.app"])
            installers.append(installer)
            enter(index == 0 ? .installA : .installB)
            _ = try installer.install()
        }
        func qualify(_ slot: Int, _ action: String, id: String = "", revision: Int = 0, username: String = "", password: String = "", foreign: String = "") throws -> JSONValue {
            enter(try actionPhase(slot: slot, action: action, revision: revision))
            let job = try DaemonLaunchctl.inspect(label: installers[slot].label)
            try require(DaemonLaunchctl.matchesInstalledLaunchdProcess(job, installedPath: installers[slot].daemonURL.path))
            let object: [String: Any] = ["socket": dataDirectories[slot].appendingPathComponent("run/hostipc.sock").path,
                "pid": Int(job.pid ?? 0),
                "input": ["action": action, "run_id": runID, "credential_id": id, "revision": revision, "username": username, "password": password, "foreign_ref": foreign]]
            let result = try process(Bundle.main.executablePath!, ["--oracle"], input: JSONSerialization.data(withJSONObject: object), oracleDiagnostics: true)
            try require(result.0 == 0 && result.1.count < 4096)
            emit(.childSucceeded)
            let value = try JSONValue.decode(from: result.1)
            emit(.decoded)
            try require(value["run_id"]?.stringValue == runID && value["backend"]?.stringValue == backend)
            emit(.received)
            return value
        }
        let username = try randomHex(), password = try randomHex()
        let created = try qualify(0, "create", username: username, password: password)
        guard let id = created["credential_id"]?.stringValue, let installID = created["install_id"]?.stringValue else { throw Refused() }
        try require(created["revision"]?.intValue == 1)
        try require(try qualify(0, "match", id: id, revision: 1, username: username, password: password)["matched"]?.boolValue == true)
        if backend == "keychain" {
            // Control proves this exact helper identity can create/read its own
            // isolated item before a denial can be accepted as ACL evidence.
            let base = ["identity-probe", "--owned-data", a.path, "--credential-id", id, "--action"]
            enter(.helperControl)
            try require(try process(helper.path, base + ["control"]).0 == 0)
            enter(.helperReject)
            let denial = try process(helper.path, base + ["reject"])
            // Exit3 (not found) is inconclusive, never an ACL rejection PASS.
            try require(denial.0 == 2)
            enter(.helperCleanup)
            try require(try process(helper.path, base + ["cleanup"]).0 == 0)
        }
        let foreign = try qualify(1, "namespace", foreign: id)
        try require(foreign["absent"]?.boolValue == true && foreign["install_id"]?.stringValue != installID)
        let bUsername = try randomHex(), bPassword = try randomHex()
        let bCreated = try qualify(1, "create", username: bUsername, password: bPassword)
        guard let bID = bCreated["credential_id"]?.stringValue else { throw Refused() }
        try require(try qualify(0, "namespace", foreign: bID)["absent"]?.boolValue == true)
        let username2 = try randomHex(), password2 = try randomHex()
        try require(try qualify(0, "update", id: id, revision: 1, username: username2, password: password2)["revision"]?.intValue == 2)
        try require(try qualify(0, "match", id: id, revision: 2, username: username2, password: password2)["matched"]?.boolValue == true)
        if backend == "memory" {
            // Exercise real restart, but explicitly do NOT pretend volatile material
            // survives. Delete the ready item first; only orphan absence is asserted.
            try require(try qualify(0, "delete", id: id, revision: 2)["absent"]?.boolValue == true)
        }
        let orphan = try qualify(0, "orphan", username: try randomHex(), password: try randomHex())
        let oldPID = try DaemonLaunchctl.inspect(label: installers[0].label).pid
        enter(.restartA)
        _ = try installers[0].install() // SAME installer update/rollback/bootstrap transaction.
        let newPID = try DaemonLaunchctl.inspect(label: installers[0].label).pid
        try require(oldPID != nil && newPID != nil && oldPID != newPID)
        let orphanAbsent = try qualify(0, "absent", id: orphan["credential_id"]?.stringValue ?? "")
        try require(orphanAbsent["absent"]?.boolValue == true && orphanAbsent["install_id"]?.stringValue == installID)
        if backend == "keychain" {
            try require(try qualify(0, "match", id: id, revision: 2, username: username2, password: password2)["matched"]?.boolValue == true)
            let username3 = try randomHex(), password3 = try randomHex()
            try require(try qualify(0, "update", id: id, revision: 2, username: username3, password: password3)["revision"]?.intValue == 3)
            try require(try qualify(0, "match", id: id, revision: 3, username: username3, password: password3)["matched"]?.boolValue == true)
            try require(try qualify(0, "delete", id: id, revision: 3)["absent"]?.boolValue == true)
            enter(.restartAfterDelete)
            _ = try installers[0].install()
            try require(try qualify(0, "absent", id: id, revision: 3)["absent"]?.boolValue == true)
        }
        try require(try qualify(1, "match", id: bID, revision: 1, username: bUsername, password: bPassword)["matched"]?.boolValue == true)
        try require(try qualify(1, "delete", id: bID, revision: 1)["absent"]?.boolValue == true)
        for slot in 0...1 { try require(try qualify(slot, "cleanup")["empty"]?.boolValue == true) }
        // CLOSED ledgers alone do not prove process teardown. Verify every job
        // and old PID has disappeared BEFORE deleting any retained evidence.
        for installer in installers {
            enter(.teardown)
            let job = try DaemonLaunchctl.inspect(label: installer.label)
            try require(DaemonLaunchctl.matchesInstalledLaunchdProcess(job, installedPath: installer.daemonURL.path))
            guard let pid = job.pid else { throw Refused() }
            try installer.launchctl(["bootout", "gui/\(getuid())/\(installer.label)"])
            let deadline = ProcessInfo.processInfo.systemUptime + 15
            var removed = false
            repeat {
                let present = try DaemonLaunchctl.containsJob(label: installer.label)
                errno = 0
                let probe = Darwin.kill(pid, 0)
                let failure = errno
                removed = DaemonLaunchctl.removalConfirmed(jobPresent: present, processProbe: probe, processErrno: failure)
                if !removed { Thread.sleep(forTimeInterval: 0.05) }
            } while !removed && ProcessInfo.processInfo.systemUptime < deadline
            try require(removed)
        }
        enter(.removeOwnedRoot)
        try FileManager.default.removeItem(at: root)
        cleaned = true
        print("p27-system: PASS backend=\(backend) process_restart=true persistence_proof=\(backend == "keychain") cleanup=closed")
    }
    static func callFailure(_ error: Error) -> Phase {
        guard let error = error as? HostIPCError else { return .callUnexpected }
        switch error {
        case .timedOut: return .callTimeout
        case .transport, .notConnected: return .callTransport
        case .malformedResponse: return .callMalformed
        case .unexpectedBinaryFrame: return .callFrame
        case .rpc(let code, _, let message):
            if message == "qualification refused" { return .callRefused }
            switch code {
            case HostIPCErrorCode.invalidParams: return .callInvalidParams
            case HostIPCErrorCode.roleForbidden: return .callRoleForbidden
            case HostIPCErrorCode.unauthorizedPeer: return .callUnauthorized
            case HostIPCErrorCode.methodNotFound: return .callUnsupported
            case HostIPCErrorCode.internalError: return .callInternal
            default: return .callUnexpected
            }
        default: return .callUnexpected
        }
    }

    static func oracle(team: String) throws {
        enter(.oracleInput)
        try require(isatty(STDIN_FILENO) == 0)
        var bytes = FileHandle.standardInput.readDataToEndOfFile()
        defer { bytes.resetBytes(in: 0..<bytes.count) }
        try require(bytes.count < 4096)
        let value = try JSONValue.decode(from: bytes)
        guard let socket = value["socket"]?.stringValue, let pid = value["pid"]?.intValue, let input = value["input"] else { throw Refused() }
        try require(socket.hasPrefix("/private/tmp/cbp27-system.") && socket.hasSuffix("/run/hostipc.sock") && pid > 1)
        let data = URL(fileURLWithPath: socket).deletingLastPathComponent().deletingLastPathComponent()
        let root = data.deletingLastPathComponent()
        try require(["a", "b"].contains(data.lastPathComponent) && root.deletingLastPathComponent().path == "/private/tmp")
        for directory in [root, data, data.appendingPathComponent("run")] {
            var info = stat()
            try require(lstat(directory.path, &info) == 0 && info.st_mode & S_IFMT == S_IFDIR && info.st_uid == getuid() && info.st_mode & 0o777 == 0o700)
        }
        guard let physical = realpath(data.path, nil) else { throw Refused() }
        defer { free(physical) }
        try require(String(cString: physical) == data.path)
        let markerURL = data.appendingPathComponent("owner.json")
        var markerInfo = stat()
        try require(lstat(markerURL.path, &markerInfo) == 0 && markerInfo.st_mode & S_IFMT == S_IFREG && markerInfo.st_uid == getuid() && markerInfo.st_mode & 0o777 == 0o600 && markerInfo.st_size < 4096)
        let marker = try JSONValue.decode(from: Data(contentsOf: markerURL))
        try require(marker["schema"]?.stringValue == "codebridge.p27.external.v1" && marker["run_id"]?.stringValue == input["run_id"]?.stringValue && marker["team"]?.stringValue == team)
        if marker["backend"]?.stringValue == "keychain" {
            try require(marker["system_approved"]?.boolValue == true)
            try developerID(Bundle.main.bundlePath, identifier: "com.codebridge.app", team: team)
        } else { try require(marker["backend"]?.stringValue == "memory") }
        let client = HostIPCClient(configuration: .init(socketPath: socket, role: HostIPCRole.app,
            appVersion: "p27-system-only", bundleIdentifier: "com.codebridge.app",
            capabilities: ["local_ui", HostIPCCapability.credentials],
            expectedDaemon: .init(signingIdentifier: "com.codebridge.daemon", teamIdentifier: team),
            allowUnverifiedPeer: false, timeout: 5))
        defer { client.close() }
        enter(.oracleConnect)
        try client.connect()
        enter(.oraclePeer)
        try require(client.peerCredentials?.pid == Int32(pid))
        enter(.oracleHealth)
        let health = try client.health()
        try require(health["pid"]?.intValue == pid && health["daemon_version"]?.stringValue == "p27-external-qualification-only")
        enter(.oracleCall)
        let result: JSONValue
        do { result = try client.p27Qualify(input) }
        catch {
            enter(Self.callFailure(error))
            throw Refused()
        }
        enter(.oracleResult)
        try require(result["pid"]?.intValue == pid)
        enter(.oracleWrite)
        FileHandle.standardOutput.write(try JSONEncoder().encode(result))
        enter(.oracleWritten)
    }
}

// Standalone signed acceptance driver. Compile alongside the product
// RuntimeInspectorController.swift and CodeBridgeIPC; never with the product main.
// Requires an explicitly supplied isolated signed daemon socket. No Computer host.
import AppKit
import CodeBridgeIPC
import Darwin

@main
struct SignedRuntimeDelegateFixture {
    struct FixtureError: Error, CustomStringConvertible {
        let description: String
    }

    @MainActor
    static func main() async {
        trace("main-start")
        atexit { FileHandle.standardError.write(Data("signed-fixture: process-exit\n".utf8)) }
        do { try await run(); trace("main-complete"); exit(0) }
        catch {
            FileHandle.standardError.write(Data("\(error)\n".utf8))
            exit(1)
        }
    }

    @MainActor
    private static func run() async throws {
        let args = CommandLine.arguments
        func required(_ name: String) throws -> String {
            guard let index = args.firstIndex(of: name), args.indices.contains(index + 1), !args[index + 1].isEmpty else {
                throw FixtureError(description: "Required: --socket <isolated signed IPC> --run-id <id> --action inspect|cancel|revoke --output <json>; revoke additionally requires --confirm-grant <original id>.")
            }
            return args[index + 1]
        }
        let socket = try required("--socket"), runID = try required("--run-id"), action = try required("--action"), output = try required("--output")
        guard socket.hasPrefix("/"), ["inspect", "cancel", "revoke"].contains(action) else { throw FixtureError(description: "Explicit absolute isolated socket and known action required.") }
        let confirmedGrant = action == "revoke" ? try required("--confirm-grant") : nil
        _ = NSApplication.shared
        let recorder = SignedDelegateFixtureRecorder()
        let reader = RuntimeReadClient(socketPath: socket), controls = RuntimeDelegateClient(socketPath: socket)
        let controller = RuntimeInspectorController(
            fetchRuns: { try reader.runs(sessionID: $0, before: $1) },
            fetchInspect: { run, after in
                let page = try reader.inspect(runID: run, after: after)
                try recorder.record("run_inspect", value: page)
                return page
            }, fetchHistory: { try reader.history(runID: $0, cursor: $1) },
            fetchModelPolicy: {
                let policy = try controls.modelPolicyStatus()
                try recorder.record("model_policy_status", value: policy)
                return policy
            }, cancelRun: { run in
                let response = try controls.cancel(runID: run)
                try recorder.record("run_cancel", value: response)
                return response
            }, revokeGrant: { run, grant in
                let response = try controls.revoke(runID: run, grantID: grant)
                try recorder.record("browser_delegate_revoke", value: response)
                return response
            }, confirmRevoke: { ticket in
                let confirmation = ticket.authority.confirmation(run: ticket.run)
                recorder.recordConfirmation(confirmation)
                // This fixture flag is the explicit isolated test decision, not a product
                // approval path. The product's non-injected confirmation remains a modal.
                return ticket.run.run_id == runID && ticket.authority.grant?.id == confirmedGrant
            })
        defer { controller.close() }
        controller.present()
        controller.modelPolicyButton.performClick(nil)
        controller.selectRun(runID)
        try await until { !controller.state.detailLoading && !controller.modelPolicyLoading }
        trace("reads-complete")
        guard controller.state.detail?.run.run_id == runID, !controller.state.detailStale,
              controller.modelPolicyError == nil else {
            throw FixtureError(description: "Signed fixture read unavailable: \(controller.detailStatus.stringValue); \(controller.modelPolicyError ?? "")")
        }
        if action != "inspect" {
            let button = action == "cancel" ? controller.cancelButton : controller.revokeButton
            guard button.isEnabled else { throw FixtureError(description: "Actual control button is disabled for this snapshot: \(controller.tabTexts["Delegated Authority"]?.string ?? "")") }
            button.performClick(nil)
            trace("control-clicked")
            try await until { controller.state.controlInFlight == nil }
            trace("control-wait-complete")
        }
        let expectedCommand = action == "cancel" ? "run_cancel" : "browser_delegate_revoke"
        let succeeded = action == "inspect" || recorder.commands.contains(expectedCommand)
        let evidence: [String: Any] = ["signed_ipc": true, "socket": socket, "run_id": runID, "action": action,
            "grant_id": confirmedGrant ?? "",
            "control_dispatched_and_acknowledged": action == "inspect" ? false : succeeded,
            "control_status": controller.controlStatus.stringValue, "detail_stale_after_control": controller.state.detailStale,
            "authority_text": controller.tabTexts["Delegated Authority"]?.string ?? "", "records": recorder.records,
            "confirmation": recorder.confirmation ?? "", "computer_host_constructed": false]
        try JSONSerialization.data(withJSONObject: evidence, options: [.prettyPrinted, .sortedKeys]).write(to: URL(fileURLWithPath: output), options: .atomic)
        trace("report-written")
        guard succeeded else { throw FixtureError(description: "No acknowledged control; see \(output)") }
    }

    private static func trace(_ phase: StaticString) {
        FileHandle.standardError.write(Data("signed-fixture: \(phase)\n".utf8))
    }

    @MainActor
    private static func until(_ condition: () -> Bool) async throws {
        for _ in 0..<12_000 {
            if condition() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw FixtureError(description: "Signed UI fixture timed out; cleanup remains unknown.")
    }
}

private final class SignedDelegateFixtureRecorder: @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [[String: Any]] = []
    private var confirmationStorage: String?
    var records: [[String: Any]] { lock.lock(); defer { lock.unlock() }; return storage }
    var commands: [String] { records.compactMap { $0["command"] as? String } }
    var confirmation: String? { lock.lock(); defer { lock.unlock() }; return confirmationStorage }
    func record<T: Encodable>(_ command: String, value: T) throws {
        let object = try JSONSerialization.jsonObject(with: JSONEncoder().encode(value))
        lock.lock(); defer { lock.unlock() }
        storage.append(["command": command, "detail": object])
    }
    func recordConfirmation(_ text: String) {
        lock.lock(); defer { lock.unlock() }; confirmationStorage = text
    }
}

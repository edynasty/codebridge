import CodeBridgeIPC
import Foundation

/// Scriptable signed-App access to the frozen app-only Runtime methods.
///
/// This is a real Host IPC client, not an acceptance stub. Both peers verify their live code
/// signatures, and the daemon remains authoritative for the command and its durable effects.
enum SignedRuntimeCLI {
    enum CLIError: Error, CustomStringConvertible {
        case usage(String)

        var description: String {
            switch self {
            case .usage(let message): return message
            }
        }
    }

    static func requested(_ arguments: [String]) -> Bool {
        arguments.contains("--runtime-health") || arguments.contains("--runtime-command")
    }

    static func run(arguments: [String]) throws -> Int32 {
        let health = arguments.contains("--runtime-health")
        let command = value(after: "--runtime-command", in: arguments)
        let rawArgs = value(after: "--runtime-args-json", in: arguments)
        guard health != (command != nil) else {
            throw CLIError.usage("choose exactly one of --runtime-health or --runtime-command <name>")
        }
        if health, rawArgs != nil {
            throw CLIError.usage("--runtime-args-json requires --runtime-command")
        }

        let configuration = HostIPCClient.Configuration(
            role: HostIPCRole.app,
            capabilities: ["host", "runtime"]
        )
        let client = HostIPCClient(configuration: configuration)
        defer { client.close() }
        _ = try client.connect()

        let result: JSONValue
        if health {
            result = try client.runtimeHealth()
        } else {
            let args: JSONValue
            if let rawArgs {
                guard let data = rawArgs.data(using: .utf8) else {
                    throw CLIError.usage("--runtime-args-json is not UTF-8")
                }
                args = try JSONValue.decode(from: data)
                guard args.objectValue != nil else {
                    throw CLIError.usage("--runtime-args-json must be a JSON object")
                }
            } else {
                args = .object([:])
            }
            result = try client.runtimeCommand(command!, args: args)
        }
        FileHandle.standardOutput.write(try result.encoded(pretty: true))
        FileHandle.standardOutput.write(Data("\n".utf8))
        return 0
    }

    private static func value(after flag: String, in arguments: [String]) -> String? {
        guard let index = arguments.firstIndex(of: flag), index + 1 < arguments.count else {
            return nil
        }
        return arguments[index + 1]
    }
}

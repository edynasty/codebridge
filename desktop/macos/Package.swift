// swift-tools-version:5.9
//
// CodeBridge.app (native host adapter) — Phase 0 skeleton.
//
// Targets:
//   CodeBridgeIPC            language-neutral Host IPC client (framing + JSON-RPC 2.0 + handshake)
//   CodeBridgeComputer       production pure safety primitives (suspension / input trust models)
//   CodeBridgeComputerSpike  acceptance-only Phase 0 probe report schema
//   CodeBridgeApp            menu-bar app: daemon lifecycle + Host IPC + Computer state reporter
//   codebridge-probe         standalone permission/lock/input harness, runnable from the app,
//                            from the daemon as its child, or from a shell
//
// Contract: docs/v2/provider-contracts.md §6–§7, docs/v2/architecture.md §5, §13.5.

import PackageDescription

let package = Package(
    name: "CodeBridgeMac",
    defaultLocalization: "en",
    platforms: [
        .macOS(.v13)
    ],
    products: [
        .library(name: "CodeBridgeIPC", targets: ["CodeBridgeIPC"]),
        .library(name: "CodeBridgeComputer", targets: ["CodeBridgeComputer"]),
        .library(name: "CodeBridgeComputerSpike", targets: ["CodeBridgeComputerSpike"]),
        .executable(name: "codebridge-probe", targets: ["codebridge-probe"]),
        .executable(name: "CodeBridge", targets: ["CodeBridgeApp"]),
    ],
    targets: [
        .target(
            name: "CodeBridgeIPC",
            path: "Sources/CodeBridgeIPC"
        ),
        .target(
            name: "CodeBridgeComputer",
            dependencies: ["CodeBridgeIPC"],
            path: "Sources/CodeBridgeComputer"
        ),
        .target(
            name: "CodeBridgeComputerSpike",
            dependencies: ["CodeBridgeIPC", "CodeBridgeComputer"],
            path: "Sources/CodeBridgeComputerSpike"
        ),
        .target(
            name: "CodeBridgeNativeProbe",
            dependencies: ["CodeBridgeIPC", "CodeBridgeComputer", "CodeBridgeComputerSpike"],
            path: "Sources/codebridge-probe",
            exclude: ["main.swift"]
        ),
        .executableTarget(
            name: "codebridge-probe",
            dependencies: ["CodeBridgeNativeProbe"],
            path: "Sources/codebridge-probe",
            exclude: [
                "AccessibilityProbe.swift", "AsyncBridge.swift", "FilesFoldersProbe.swift",
                "HostEnvironment.swift", "HostIPCHandshakeProbe.swift", "HostToolsProbe.swift",
                "InputMonitorProbe.swift", "LockStateProbe.swift", "ProbeCLI.swift",
                "ProbeOptions.swift", "ProbeRunner.swift", "ScreenCaptureProbe.swift",
            ],
            sources: ["main.swift"]
        ),
        .executableTarget(
            name: "CodeBridgeApp",
            dependencies: ["CodeBridgeIPC", "CodeBridgeComputer", "CodeBridgeComputerSpike", "CodeBridgeNativeProbe"],
            path: "Sources/CodeBridgeApp",
            resources: [.process("Resources")]
        ),
        .testTarget(
            name: "CodeBridgeIPCTests",
            dependencies: ["CodeBridgeIPC"],
            path: "Tests/CodeBridgeIPCTests"
        ),
        .testTarget(
            name: "CodeBridgeAppTests",
            dependencies: ["CodeBridgeApp", "CodeBridgeIPC"],
            path: "Tests/CodeBridgeAppTests"
        ),
        .testTarget(
            name: "CodeBridgeComputerTests",
            dependencies: ["CodeBridgeComputer", "CodeBridgeIPC"],
            path: "Tests/CodeBridgeComputerTests"
        ),
    ]
)

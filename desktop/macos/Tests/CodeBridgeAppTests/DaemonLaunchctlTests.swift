import Darwin
import XCTest
@testable import CodeBridgeApp

final class DaemonLaunchctlTests: XCTestCase {
    private let label = "com.codebridge.p27.fixture"

    func testExactLabelAndRunningMetadata() throws {
        let table = "PID\tStatus\tLabel\n41\t0\tcom.codebridge.p27.fixture.extra\n812\t0\tcom.codebridge.p27.fixture\n"
        let job = try DaemonLaunchctl.parseList(table, label: label)
        XCTAssertEqual(job.pid, 812)
        XCTAssertEqual(job.state, "running")
        XCTAssertNil(job.program) // Only ps comm= may supply the executable path.
    }

    func testStoppedJobIsPresentWithoutInventedPIDOrProgram() throws {
        let job = try DaemonLaunchctl.parseList("PID Status Label\n- -15 \(label)\n", label: label)
        XCTAssertNil(job.pid)
        XCTAssertNil(job.program)
        XCTAssertEqual(job.state, "not running")
    }

    func testMissingDuplicateAndMalformedRowsFailClosed() {
        let refused = [
            "PID Status Label\n20 0 \(label).extra\n",
            "PID Status Label\n20 0 \(label)\n21 0 \(label)\n",
            "PID Status Label\n0 0 \(label)\n",
            "PID Status Label\n-2 0 \(label)\n",
            "PID Status Label\n2147483648 0 \(label)\n",
            "PID Status Label\n20 unknown \(label)\n",
            "PID Status Label\n20 0 \(label) extra\n",
            "{\nPID = 20;\nLabel = \(label);\n}\n",
            "\(label) = {\n environment = { sensitive = hidden }\n}\n",
            "PID Status Label\n20 0 \(label)\nmalformed\n"
        ]
        for table in refused {
            XCTAssertThrowsError(try DaemonLaunchctl.parseList(table, label: label))
        }
    }

    func testInvalidRequestedLabelFailsClosed() {
        XCTAssertThrowsError(try DaemonLaunchctl.parseList("PID Status Label\n", label: ""))
        XCTAssertThrowsError(try DaemonLaunchctl.parseList("PID Status Label\n", label: "job\nother"))
        XCTAssertThrowsError(try DaemonLaunchctl.parseList("PID Status Label\n", label: "job/name"))
    }

    func testExecutablePathAndLaunchdParentAreBothRequired() throws {
        let path = "/private/tmp/cbp27-system.fixture/a/bin/codebridged"
        let job = try DaemonLaunchctl.parseProcessMetadata("  1 \(path)\n", pid: 812)
        XCTAssertTrue(DaemonLaunchctl.matchesInstalledLaunchdProcess(job, installedPath: path))
        XCTAssertFalse(DaemonLaunchctl.matchesInstalledLaunchdProcess(job, installedPath: path + ".other"))
        let wrongParent = try DaemonLaunchctl.parseProcessMetadata(" 42 \(path)\n", pid: 812)
        XCTAssertFalse(DaemonLaunchctl.matchesInstalledLaunchdProcess(wrongParent, installedPath: path))
        XCTAssertThrowsError(try DaemonLaunchctl.parseProcessMetadata("1 codebridged\n", pid: 812))
        XCTAssertThrowsError(try DaemonLaunchctl.parseProcessMetadata("1 /binary\n1 /other\n", pid: 812))
        XCTAssertThrowsError(try DaemonLaunchctl.parseProcessMetadata("unknown /binary\n", pid: 812))
    }

    func testRemovalRequiresAbsentJobAndESRCHNotJustAnyProbeFailure() throws {
        XCTAssertNil(try DaemonLaunchctl.parseListIfPresent("PID Status Label\n", label: label))
        XCTAssertThrowsError(try DaemonLaunchctl.parseListIfPresent("invalid", label: label))
        XCTAssertTrue(DaemonLaunchctl.removalConfirmed(jobPresent: false, processProbe: -1, processErrno: ESRCH))
        XCTAssertFalse(DaemonLaunchctl.removalConfirmed(jobPresent: true, processProbe: -1, processErrno: ESRCH))
        XCTAssertFalse(DaemonLaunchctl.removalConfirmed(jobPresent: false, processProbe: 0, processErrno: 0))
        XCTAssertFalse(DaemonLaunchctl.removalConfirmed(jobPresent: false, processProbe: -1, processErrno: EPERM))
    }

    func testTransientBootstrapTeardownErrorClassification() {
        let eio = DaemonInstallerError.launchctlFailed(
            command: "bootstrap gui/501 /Users/test/Library/LaunchAgents/\(label).plist",
            exitCode: 5,
            stderr: "Bootstrap failed: 5: Input/output error\n"
        )
        let inProgress = DaemonInstallerError.launchctlFailed(
            command: "bootstrap gui/501 /Users/test/Library/LaunchAgents/\(label).plist",
            exitCode: 37,
            stderr: "Bootstrap failed: 37: Operation already in progress\n"
        )
        let nonTransient = DaemonInstallerError.launchctlFailed(
            command: "bootstrap gui/501 /Users/test/Library/LaunchAgents/\(label).plist",
            exitCode: 1,
            stderr: "Invalid property list\n"
        )
        let bootoutEIO = DaemonInstallerError.launchctlFailed(
            command: "bootout gui/501/\(label)",
            exitCode: 5,
            stderr: "Boot-out failed: 5: Input/output error\n"
        )

        XCTAssertTrue(DaemonLaunchctl.isTransientBootstrapTeardownError(eio))
        XCTAssertTrue(DaemonLaunchctl.isTransientBootstrapTeardownError(inProgress))
        XCTAssertFalse(DaemonLaunchctl.isTransientBootstrapTeardownError(nonTransient))
        XCTAssertFalse(DaemonLaunchctl.isTransientBootstrapTeardownError(bootoutEIO))
        XCTAssertFalse(DaemonLaunchctl.isTransientBootstrapTeardownError(DaemonInstallerError.daemonNotRunning))
    }

    func testNotLoadedBootoutErrorClassification() {
        let noSuchProcess = DaemonInstallerError.launchctlFailed(
            command: "bootout gui/501/\(label)",
            exitCode: 3,
            stderr: "Boot-out failed: 3: No such process\n"
        )
        let notFound = DaemonInstallerError.launchctlFailed(
            command: "bootout gui/501/\(label)",
            exitCode: 113,
            stderr: "Boot-out failed: 113: Could not find specified service\n"
        )
        let permDenied = DaemonInstallerError.launchctlFailed(
            command: "bootout gui/501/\(label)",
            exitCode: 1,
            stderr: "Operation not permitted\n"
        )
        let bootstrapExit3 = DaemonInstallerError.launchctlFailed(
            command: "bootstrap gui/501 /tmp/test.plist",
            exitCode: 3,
            stderr: "No such process\n"
        )

        XCTAssertTrue(DaemonLaunchctl.isNotLoadedBootoutError(noSuchProcess))
        XCTAssertTrue(DaemonLaunchctl.isNotLoadedBootoutError(notFound))
        XCTAssertFalse(DaemonLaunchctl.isNotLoadedBootoutError(permDenied))
        XCTAssertFalse(DaemonLaunchctl.isNotLoadedBootoutError(bootstrapExit3))
    }

    func testWaitForBootoutTeardownPollsUntilJobAbsentAndESRCH() {
        var clock: TimeInterval = 100
        var sleeps: [TimeInterval] = []
        var poll = 0

        let states: [(Bool, Int32, Int32)] = [
            (true, 0, 0),          // still registered & alive
            (false, 0, 0),         // unlisted, process still draining
            (false, -1, ESRCH),    // fully exited and unloaded
        ]

        let confirmed = DaemonLaunchctl.waitForBootoutTeardown(
            label: label,
            previousPID: 95940,
            timeout: 5.0,
            pollInterval: 0.05,
            now: { clock },
            sleep: { interval in
                sleeps.append(interval)
                clock += interval
            },
            isJobPresent: { _ in
                states[min(poll, states.count - 1)].0
            },
            probePID: { _ in
                defer { poll += 1 }
                let state = states[min(poll, states.count - 1)]
                return (state.1, state.2)
            }
        )

        XCTAssertTrue(confirmed)
        XCTAssertEqual(sleeps.count, 2)
        XCTAssertEqual(poll, 3)

        // When previousPID is nil, removal only depends on job absence and never probes a PID.
        var nilPidPolls = 0
        let nilPidConfirmed = DaemonLaunchctl.waitForBootoutTeardown(
            label: label,
            previousPID: nil,
            timeout: 1.0,
            pollInterval: 0.05,
            now: { clock },
            sleep: { clock += $0 },
            isJobPresent: { _ in
                defer { nilPidPolls += 1 }
                return nilPidPolls == 0
            },
            probePID: { _ in
                XCTFail("probePID must not be called when previousPID is nil")
                return (-1, ESRCH)
            }
        )
        XCTAssertTrue(nilPidConfirmed)
        XCTAssertEqual(nilPidPolls, 2)

        // Timeout returns false when teardown never finishes.
        var timeoutClock: TimeInterval = 0
        let timedOut = DaemonLaunchctl.waitForBootoutTeardown(
            label: label,
            previousPID: 95940,
            timeout: 0.12,
            pollInterval: 0.05,
            now: { timeoutClock },
            sleep: { timeoutClock += $0 },
            isJobPresent: { _ in true },
            probePID: { _ in (0, 0) }
        )
        XCTAssertFalse(timedOut)
        XCTAssertGreaterThanOrEqual(timeoutClock, 0.12)
    }

    func testBootstrapWithRetryRecoversFromTransientEIO() throws {
        var clock: TimeInterval = 0
        var sleeps: [TimeInterval] = []
        var commands: [[String]] = []
        var bootstrapAttempts = 0

        try DaemonLaunchctl.bootstrapWithRetry(
            domain: "gui/501",
            label: label,
            plistPath: "/Users/test/Library/LaunchAgents/\(label).plist",
            timeout: 6.0,
            retryDelays: [0.15, 0.25, 0.4],
            now: { clock },
            sleep: { interval in
                sleeps.append(interval)
                clock += interval
            },
            isJobPresent: { _ in false },
            run: { args in
                commands.append(args)
                if args.first == "bootstrap" {
                    bootstrapAttempts += 1
                    if bootstrapAttempts <= 2 {
                        throw DaemonInstallerError.launchctlFailed(
                            command: args.joined(separator: " "),
                            exitCode: 5,
                            stderr: "Bootstrap failed: 5: Input/output error\n"
                        )
                    }
                }
            }
        )

        XCTAssertEqual(bootstrapAttempts, 3)
        XCTAssertEqual(sleeps, [0.15, 0.25])
        XCTAssertEqual(commands, [
            ["bootstrap", "gui/501", "/Users/test/Library/LaunchAgents/\(label).plist"],
            ["enable", "gui/501/\(label)"],
            ["bootstrap", "gui/501", "/Users/test/Library/LaunchAgents/\(label).plist"],
            ["bootstrap", "gui/501", "/Users/test/Library/LaunchAgents/\(label).plist"],
        ])
    }

    func testBootstrapWithRetryBootsOutLingeringJobOnce() throws {
        var clock: TimeInterval = 0
        var commands: [[String]] = []
        var bootstrapAttempts = 0

        try DaemonLaunchctl.bootstrapWithRetry(
            domain: "gui/501",
            label: label,
            plistPath: "/tmp/\(label).plist",
            timeout: 3.0,
            retryDelays: [0.1, 0.2],
            now: { clock },
            sleep: { clock += $0 },
            isJobPresent: { _ in true },
            run: { args in
                commands.append(args)
                if args.first == "bootstrap" {
                    bootstrapAttempts += 1
                    if bootstrapAttempts <= 2 {
                        throw DaemonInstallerError.launchctlFailed(
                            command: args.joined(separator: " "),
                            exitCode: 5,
                            stderr: "Bootstrap failed: 5: Input/output error\n"
                        )
                    }
                }
            }
        )

        XCTAssertEqual(commands, [
            ["bootstrap", "gui/501", "/tmp/\(label).plist"],
            ["enable", "gui/501/\(label)"],
            ["bootout", "gui/501/\(label)"],
            ["bootstrap", "gui/501", "/tmp/\(label).plist"],
            ["bootstrap", "gui/501", "/tmp/\(label).plist"],
        ])
    }

    func testBootstrapWithRetryFailsImmediatelyOnNonTransientErrorAndStopsAtDeadline() {
        var sleeps: [TimeInterval] = []
        var commands: [[String]] = []

        XCTAssertThrowsError(try DaemonLaunchctl.bootstrapWithRetry(
            domain: "gui/501",
            label: label,
            plistPath: "/tmp/\(label).plist",
            timeout: 5.0,
            now: { 0 },
            sleep: { sleeps.append($0) },
            isJobPresent: { _ in false },
            run: { args in
                commands.append(args)
                throw DaemonInstallerError.launchctlFailed(
                    command: args.joined(separator: " "),
                    exitCode: 1,
                    stderr: "Invalid property list\n"
                )
            }
        ))
        XCTAssertTrue(sleeps.isEmpty)
        XCTAssertEqual(commands.count, 1)

        var clock: TimeInterval = 0
        var eioAttempts = 0
        XCTAssertThrowsError(try DaemonLaunchctl.bootstrapWithRetry(
            domain: "gui/501",
            label: label,
            plistPath: "/tmp/\(label).plist",
            timeout: 0.3,
            retryDelays: [0.15, 0.25],
            now: { clock },
            sleep: { clock += $0 },
            isJobPresent: { _ in false },
            run: { args in
                if args.first == "bootstrap" {
                    eioAttempts += 1
                    throw DaemonInstallerError.launchctlFailed(
                        command: args.joined(separator: " "),
                        exitCode: 5,
                        stderr: "Bootstrap failed: 5: Input/output error\n"
                    )
                }
            }
        )) { error in
            XCTAssertTrue(DaemonLaunchctl.isTransientBootstrapTeardownError(error))
        }
        XCTAssertEqual(eioAttempts, 3)
        XCTAssertEqual(clock, 0.3, accuracy: 0.0001)
    }

    func testEvaluateInstalledSyncPolicyDecisions() {
        // Fresh machine without installed binary or plist must skip (never auto-install).
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: false,
                plistInstalled: false,
                payloadCDHash: "aaa",
                installedCDHash: nil
            ),
            .skip(reason: "not_installed")
        )
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: true,
                plistInstalled: false,
                payloadCDHash: "aaa",
                installedCDHash: "bbb"
            ),
            .skip(reason: "not_installed")
        )
        // Unsigned or missing bundle payload must skip.
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: true,
                plistInstalled: true,
                payloadCDHash: nil,
                installedCDHash: "bbb"
            ),
            .skip(reason: "payload_unverified")
        )
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: true,
                plistInstalled: true,
                payloadCDHash: "",
                installedCDHash: "bbb"
            ),
            .skip(reason: "payload_unverified")
        )
        // Matching CDHash is a no-op.
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: true,
                plistInstalled: true,
                payloadCDHash: "abc123",
                installedCDHash: "abc123"
            ),
            .upToDate(cdhash: "abc123")
        )
        // Drifted or unverifiable installed daemon triggers update.
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: true,
                plistInstalled: true,
                payloadCDHash: "new999",
                installedCDHash: "old111"
            ),
            .needsUpdate(payloadCDHash: "new999", installedCDHash: "old111")
        )
        XCTAssertEqual(
            DaemonInstaller.evaluateInstalledSync(
                daemonBinaryInstalled: true,
                plistInstalled: true,
                payloadCDHash: "new999",
                installedCDHash: nil
            ),
            .needsUpdate(payloadCDHash: "new999", installedCDHash: nil)
        )
    }

    func testUnsignedPayloadValidationAcceptsMachOAndRejectsNonMachO() throws {
        let installer = DaemonInstaller(allowUnsignedDevMode: true)
        let machO = try installer.verifyUnsignedPayload(at: URL(fileURLWithPath: "/usr/bin/true"))
        XCTAssertNil(machO.teamIdentifier)
        XCTAssertTrue(machO.cdhash?.hasPrefix("sha256:") == true)
        XCTAssertEqual(machO.cdhash?.count, "sha256:".count + 64)

        let tmp = FileManager.default.temporaryDirectory.appendingPathComponent("cb-not-macho-\(UUID().uuidString)")
        try Data("not a mach-o binary".utf8).write(to: tmp)
        defer { try? FileManager.default.removeItem(at: tmp) }
        XCTAssertThrowsError(try installer.verifyUnsignedPayload(at: tmp))
    }
}

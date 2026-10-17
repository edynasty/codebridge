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
}

import CodeBridgeIPC
import CoreGraphics
import XCTest

@testable import CodeBridgeComputer

/// Pure-logic tests for the host-environment precedence table and the fail-closed session
/// dictionary reconciliation. No notification is posted and no GUI session is required.
final class HostEnvironmentModelTests: XCTestCase {
    // MARK: - Environment precedence

    func testNoLatchReportsAvailable() {
        XCTAssertEqual(HostEnvironmentConditions().environment, .available)
    }

    func testScreenLockLatchAloneReportsScreenLocked() {
        let conditions = HostEnvironmentConditions(screenLocked: true)
        XCTAssertEqual(conditions.environment, .screenLocked)
    }

    func testScreenSaverLatchAloneReportsScreenSaver() {
        let conditions = HostEnvironmentConditions(screenSaver: true)
        XCTAssertEqual(conditions.environment, .screenSaver)
    }

    func testScreenLockOutranksRunningScreenSaver() {
        let conditions = HostEnvironmentConditions(screenLocked: true, screenSaver: true)
        XCTAssertEqual(conditions.environment, .screenLocked)
    }

    func testSleepOutranksEveryOtherLatch() {
        let conditions = HostEnvironmentConditions(
            systemSleep: true,
            screenLocked: true,
            screenSaver: true,
            offConsole: true,
            displayOffAwake: true,
            sessionUnknown: true
        )
        XCTAssertEqual(conditions.environment, .systemSleep)
    }

    func testPrecedenceOrderIsSleepLockSaverOffConsoleDisplayOffAwakeUnknownAvailable() {
        var conditions = HostEnvironmentConditions(
            screenLocked: true,
            screenSaver: true,
            offConsole: true,
            displayOffAwake: true,
            sessionUnknown: true
        )
        XCTAssertEqual(conditions.environment, .screenLocked)

        conditions.screenLocked = false
        XCTAssertEqual(conditions.environment, .screenSaver)

        conditions.screenSaver = false
        XCTAssertEqual(conditions.environment, .offConsole)

        conditions.offConsole = false
        XCTAssertEqual(conditions.environment, .displayOffAwake)

        conditions.displayOffAwake = false
        XCTAssertEqual(conditions.environment, .unknown)

        conditions.sessionUnknown = false
        XCTAssertEqual(conditions.environment, .available)

        conditions.systemSleep = true
        conditions.screenLocked = true
        XCTAssertEqual(conditions.environment, .systemSleep)
    }

    func testDisplayOffAllowsObservationButOnlyAvailableAllowsInput() {
        XCTAssertTrue(ComputerStateEnvironment.available.permitsObservation)
        XCTAssertTrue(ComputerStateEnvironment.displayOffAwake.permitsObservation)
        XCTAssertTrue(ComputerStateEnvironment.available.permitsInputControl)
        XCTAssertFalse(ComputerStateEnvironment.displayOffAwake.permitsInputControl)
        for environment: ComputerStateEnvironment in [.unknown, .screenLocked, .screenSaver, .offConsole, .systemSleep] {
            XCTAssertFalse(environment.permitsObservation, "\(environment) must not expose desktop pixels")
            XCTAssertFalse(environment.permitsInputControl, "\(environment) must not permit input")
        }
    }

    // MARK: - Session dictionary reconciliation

    func testDictionaryLockSetsTheLatchWhenItWasFalse() {
        let conditions = HostEnvironmentConditions()
        let reconciled = HostEnvironmentReconciler.reconcile(
            conditions: conditions,
            sessionDict: [HostEnvironmentSession.screenIsLockedKey: true]
        )
        XCTAssertTrue(reconciled.screenLocked)
        XCTAssertEqual(reconciled.environment, .screenLocked)
        // The reconciliation is a value: the input stays untouched until the caller adopts it.
        XCTAssertFalse(conditions.screenLocked)
        XCTAssertEqual(conditions.environment, .available)
    }

    func testDictionaryNeverClearsALockLatch() {
        let conditions = HostEnvironmentConditions(screenLocked: true)
        let reconciled = HostEnvironmentReconciler.reconcile(
            conditions: conditions,
            sessionDict: [HostEnvironmentSession.screenIsLockedKey: false]
        )
        XCTAssertTrue(reconciled.screenLocked)
        XCTAssertEqual(reconciled.environment, .screenLocked)
    }

    func testUnreadableOrIncompleteDictionaryLeavesLatchesUntouched() {
        let conditions = HostEnvironmentConditions(screenSaver: true, sessionUnknown: true)
        XCTAssertEqual(HostEnvironmentReconciler.reconcile(conditions: conditions, sessionDict: nil), conditions)
        XCTAssertEqual(HostEnvironmentReconciler.reconcile(conditions: conditions, sessionDict: [:]), conditions)
        // A non-boolean value is not proof of a lock; the key is only read as a Bool.
        XCTAssertEqual(
            HostEnvironmentReconciler.reconcile(
                conditions: conditions,
                sessionDict: [HostEnvironmentSession.screenIsLockedKey: "yes"]
            ),
            conditions
        )
        XCTAssertEqual(conditions.environment, .screenSaver)
    }

    func testDictionaryLockOutranksTheUnknownSession() {
        let conditions = HostEnvironmentConditions(sessionUnknown: true)
        let reconciled = HostEnvironmentReconciler.reconcile(
            conditions: conditions,
            sessionDict: [HostEnvironmentSession.screenIsLockedKey: true]
        )
        XCTAssertEqual(reconciled.environment, .screenLocked)
    }

    func testUnlockClearsTheLockLatchButARunningSaverPersists() {
        // `com.apple.screenIsUnlocked` clears only the lock latch; the saver latch belongs to
        // `com.apple.screensaver.didstop` and therefore survives the unlock.
        var conditions = HostEnvironmentConditions(screenLocked: true, screenSaver: true)
        XCTAssertEqual(conditions.environment, .screenLocked)
        conditions.screenLocked = false
        XCTAssertEqual(conditions.environment, .screenSaver)

        // The dictionary can never perform that clearing, even when it says "unlocked".
        let stale = HostEnvironmentReconciler.reconcile(
            conditions: HostEnvironmentConditions(screenLocked: true, screenSaver: true),
            sessionDict: [HostEnvironmentSession.screenIsLockedKey: false]
        )
        XCTAssertEqual(stale.environment, .screenLocked)
    }

    // MARK: - Session resignation (lock vs fast user switch)

    func testResignActiveWithoutDictionaryEvidenceKeepsSuspension() {
        let decision = HostEnvironmentReconciler.resignActive(
            conditions: HostEnvironmentConditions(),
            sessionDict: nil
        )
        XCTAssertTrue(decision.conditions.offConsole)
        XCTAssertFalse(decision.conditions.sessionUnknown)
        XCTAssertEqual(decision.reason, .suspension)
        XCTAssertEqual(decision.conditions.environment, .offConsole)
    }

    func testResignActiveReportsFastUserSwitchOnlyWithOffConsoleDictionaryEvidence() {
        let decision = HostEnvironmentReconciler.resignActive(
            conditions: HostEnvironmentConditions(),
            sessionDict: [kCGSessionOnConsoleKey as String: false]
        )
        XCTAssertEqual(decision.reason, .fastUserSwitch)
        XCTAssertEqual(decision.conditions.environment, .offConsole)
    }

    func testResignActiveKeepsSuspensionWhenTheDictionaryStillShowsThisSessionOnConsole() {
        let decision = HostEnvironmentReconciler.resignActive(
            conditions: HostEnvironmentConditions(),
            sessionDict: [kCGSessionOnConsoleKey as String: true]
        )
        XCTAssertEqual(decision.reason, .suspension)
        XCTAssertEqual(decision.conditions.environment, .offConsole)
    }

    func testResignActiveReportsScreenLockWhenTheLockLatchIsSet() {
        let decision = HostEnvironmentReconciler.resignActive(
            conditions: HostEnvironmentConditions(screenLocked: true),
            sessionDict: [kCGSessionOnConsoleKey as String: false]
        )
        XCTAssertEqual(decision.reason, .screenLock)
        XCTAssertEqual(decision.conditions.environment, .screenLocked)
    }

    func testResignActiveAdoptsALockTheDictionaryProves() {
        let decision = HostEnvironmentReconciler.resignActive(
            conditions: HostEnvironmentConditions(),
            sessionDict: [
                HostEnvironmentSession.screenIsLockedKey: true,
                kCGSessionOnConsoleKey as String: false,
            ]
        )
        XCTAssertTrue(decision.conditions.screenLocked)
        XCTAssertEqual(decision.reason, .screenLock)
        XCTAssertEqual(decision.conditions.environment, .screenLocked)
    }
}

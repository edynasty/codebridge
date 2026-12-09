import Foundation
import IOKit.ps
import IOKit.pwr_mgt

/// A bounded, user-armed idle-system-sleep assertion for unattended access.
///
/// This deliberately does not prevent display sleep, system-requested sleep,
/// lid-close sleep or low-battery sleep. The assertion has an IOKit timeout,
/// is released on process exit/disable, and is never renewed beyond the
/// persisted user-selected deadline.
struct UnattendedPowerStatus: Equatable {
    enum State: String {
        case disabled
        case active
        case blockedOnBattery = "blocked_on_battery"
        case blockedLowBattery = "blocked_low_battery"
        case expired
        case failed
    }

    var state: State
    var expiresAt: Date?
    var requestedHours: Int
    var allowOnBattery: Bool
    var batteryPercent: Int?
    var detail: String
}

final class UnattendedPowerManager {
    static let shared = UnattendedPowerManager()
    static let minimumBatteryPercent = 30
    static let allowedDurations = [0, 1, 4, 8, 24]

    struct PowerSource: Equatable {
        var onACPower: Bool
        var batteryPercent: Int?
    }

    struct AssertionError: Error, CustomStringConvertible {
        let code: IOReturn
        var description: String { "IOKit assertion failed: \(code)" }
    }

    private enum Keys {
        static let expiresAt = "unattendedPower.expiresAt"
        static let requestedHours = "unattendedPower.requestedHours"
        static let allowOnBattery = "unattendedPower.allowOnBattery"
    }

    private let defaults: UserDefaults
    private let queue = DispatchQueue(label: "com.codebridge.app.unattended-power")
    private let powerSource: () -> PowerSource
    private let createAssertion: (TimeInterval) -> Result<IOPMAssertionID, Error>
    private let releaseAssertionID: (IOPMAssertionID) -> Void
    private var assertionID = IOPMAssertionID(kIOPMNullAssertionID)
    private var timer: DispatchSourceTimer?
    private var current = UnattendedPowerStatus(
        state: .disabled,
        expiresAt: nil,
        requestedHours: 0,
        allowOnBattery: false,
        batteryPercent: nil,
        detail: "Disabled"
    )

    init(
        defaults: UserDefaults = .standard,
        powerSource: @escaping () -> PowerSource = UnattendedPowerManager.readPowerSource,
        createAssertion: @escaping (TimeInterval) -> Result<IOPMAssertionID, Error> = UnattendedPowerManager.createAssertion,
        releaseAssertion: @escaping (IOPMAssertionID) -> Void = { IOPMAssertionRelease($0) }
    ) {
        self.defaults = defaults
        self.powerSource = powerSource
        self.createAssertion = createAssertion
        self.releaseAssertionID = releaseAssertion
    }

    func start() {
        queue.async { [self] in
            scheduleTimerIfNeeded()
            reconcile()
        }
    }

    func configure(hours: Int, allowOnBattery: Bool) {
        queue.sync { [self] in
            guard Self.allowedDurations.contains(hours), hours > 0 else {
                disableLocked(state: .disabled, detail: "Disabled")
                return
            }
            let expiry = Date().addingTimeInterval(TimeInterval(hours * 3_600))
            defaults.set(expiry.timeIntervalSince1970, forKey: Keys.expiresAt)
            defaults.set(hours, forKey: Keys.requestedHours)
            defaults.set(allowOnBattery, forKey: Keys.allowOnBattery)
            scheduleTimerIfNeeded()
            reconcile()
        }
    }

    func disable() {
        queue.sync { disableLocked(state: .disabled, detail: "Disabled") }
    }

    func status() -> UnattendedPowerStatus {
        queue.sync { current }
    }

    func stop() {
        queue.sync {
            timer?.cancel()
            timer = nil
            releaseAssertion()
        }
    }

    private func scheduleTimerIfNeeded() {
        guard timer == nil else { return }
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + 1, repeating: .seconds(60), leeway: .seconds(5))
        timer.setEventHandler { [weak self] in self?.reconcile() }
        timer.resume()
        self.timer = timer
    }

    private func reconcile() {
        let expiryValue = defaults.double(forKey: Keys.expiresAt)
        let requestedHours = defaults.integer(forKey: Keys.requestedHours)
        let allowOnBattery = defaults.bool(forKey: Keys.allowOnBattery)
        guard expiryValue > 0, requestedHours > 0 else {
            releaseAssertion()
            current = UnattendedPowerStatus(
                state: .disabled, expiresAt: nil, requestedHours: 0,
                allowOnBattery: false, batteryPercent: nil, detail: "Disabled"
            )
            return
        }
        let expiry = Date(timeIntervalSince1970: expiryValue)
        let remaining = expiry.timeIntervalSinceNow
        guard remaining > 0 else {
            disableLocked(state: .expired, detail: "Availability window expired")
            return
        }

        let source = powerSource()
        if !source.onACPower && !allowOnBattery {
            releaseAssertion()
            current = UnattendedPowerStatus(
                state: .blockedOnBattery, expiresAt: expiry, requestedHours: requestedHours,
                allowOnBattery: false, batteryPercent: source.batteryPercent,
                detail: "Armed but inactive on battery power"
            )
            return
        }
        if !source.onACPower, let percent = source.batteryPercent, percent < Self.minimumBatteryPercent {
            releaseAssertion()
            current = UnattendedPowerStatus(
                state: .blockedLowBattery, expiresAt: expiry, requestedHours: requestedHours,
                allowOnBattery: allowOnBattery, batteryPercent: percent,
                detail: "Released below \(Self.minimumBatteryPercent)% battery"
            )
            return
        }

        if assertionID == kIOPMNullAssertionID {
            switch createAssertion(remaining) {
            case .success(let newID):
                assertionID = newID
            case .failure(let error):
                current = UnattendedPowerStatus(
                    state: .failed, expiresAt: expiry, requestedHours: requestedHours,
                    allowOnBattery: allowOnBattery, batteryPercent: source.batteryPercent,
                    detail: String(describing: error)
                )
                return
            }
        }
        current = UnattendedPowerStatus(
            state: .active, expiresAt: expiry, requestedHours: requestedHours,
            allowOnBattery: allowOnBattery, batteryPercent: source.batteryPercent,
            detail: source.onACPower ? "Active on external power" : "Active on battery"
        )
    }

    private func disableLocked(state: UnattendedPowerStatus.State, detail: String) {
        releaseAssertion()
        defaults.removeObject(forKey: Keys.expiresAt)
        defaults.removeObject(forKey: Keys.requestedHours)
        defaults.removeObject(forKey: Keys.allowOnBattery)
        current = UnattendedPowerStatus(
            state: state, expiresAt: nil, requestedHours: 0,
            allowOnBattery: false, batteryPercent: nil, detail: detail
        )
    }

    private func releaseAssertion() {
        guard assertionID != kIOPMNullAssertionID else { return }
        releaseAssertionID(assertionID)
        assertionID = IOPMAssertionID(kIOPMNullAssertionID)
    }

    private static func createAssertion(timeout: TimeInterval) -> Result<IOPMAssertionID, Error> {
        var newID = IOPMAssertionID(kIOPMNullAssertionID)
        let result = IOPMAssertionCreateWithDescription(
            kIOPMAssertPreventUserIdleSystemSleep as CFString,
            "CodeBridge unattended availability" as CFString,
            "Keep the Mac awake during the bounded user-authorized remote availability window" as CFString,
            nil,
            nil,
            timeout,
            kIOPMAssertionTimeoutActionRelease as CFString,
            &newID
        )
        return result == kIOReturnSuccess ? .success(newID) : .failure(AssertionError(code: result))
    }

    private static func readPowerSource() -> PowerSource {
        guard let info = IOPSCopyPowerSourcesInfo()?.takeRetainedValue(),
              let sources = IOPSCopyPowerSourcesList(info)?.takeRetainedValue() as? [CFTypeRef] else {
            return PowerSource(onACPower: true, batteryPercent: nil)
        }
        for source in sources {
            guard let description = IOPSGetPowerSourceDescription(info, source)?.takeUnretainedValue() as? [String: Any],
                  (description[kIOPSTypeKey] as? String) == kIOPSInternalBatteryType else { continue }
            let state = description[kIOPSPowerSourceStateKey] as? String
            let current = description[kIOPSCurrentCapacityKey] as? Int
            let maximum = description[kIOPSMaxCapacityKey] as? Int
            let percent = current.flatMap { value in maximum.flatMap { $0 > 0 ? Int((Double(value) / Double($0) * 100).rounded()) : nil } }
            return PowerSource(onACPower: state == kIOPSACPowerValue, batteryPercent: percent)
        }
        // Desktop Macs and systems without a readable internal battery are
        // treated as externally powered; this never broadens input authority.
        return PowerSource(onACPower: true, batteryPercent: nil)
    }
}

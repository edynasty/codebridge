import Foundation
import CoreFoundation

/// Startup selection is resolved before any host component is constructed.
public enum AppLaunchMode: Equatable, Sendable {
    case normal
    case desktopHost
    case approvalsOnly
    case runtimeOnly

    public var hasComputerHost: Bool { self == .normal || self == .desktopHost }
    public var hasRuntimeViews: Bool { self != .approvalsOnly }
    public var displayName: String {
        switch self {
        case .normal: return "Normal"
        case .desktopHost: return "Desktop Host"
        case .approvalsOnly: return "Approvals"
        case .runtimeOnly: return "Background"
        }
    }
    public var statusTitle: String { "CB" }

    public static func parse(_ arguments: [String]) throws -> AppLaunchMode {
        let restrictedFlag: String
        let mode: AppLaunchMode
        if arguments.contains("--approvals-only") {
            restrictedFlag = "--approvals-only"; mode = .approvalsOnly
        } else if arguments.contains("--runtime-only") {
            restrictedFlag = "--runtime-only"; mode = .runtimeOnly
        } else if arguments.contains("--desktop-host") {
            restrictedFlag = "--desktop-host"; mode = .desktopHost
        } else {
            return .normal
        }
        // Restrict each mode to its single flag (LaunchServices may add -psn_*).
        guard arguments.dropFirst().allSatisfy({ $0 == restrictedFlag || $0.hasPrefix("-psn_") }) else {
            throw ApprovalManagementError.invalid("\(restrictedFlag) cannot be combined with runtime, probe, permission or other flags")
        }
        return mode
    }
}

public enum ApprovalManagementError: Error, CustomStringConvertible {
    case invalid(String)
    public var description: String {
        switch self { case .invalid(let message): return message }
    }
}

public enum ApprovalDisplay {
    private static let formatterLock = NSLock()
    private static let isoFractional: ISO8601DateFormatter = {
        let parser = ISO8601DateFormatter()
        parser.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return parser
    }()
    private static let isoStandard: ISO8601DateFormatter = {
        let parser = ISO8601DateFormatter()
        parser.formatOptions = [.withInternetDateTime]
        return parser
    }()
    private static let localDeadlineFormatter: DateFormatter = {
        let local = DateFormatter()
        local.dateStyle = .medium
        local.timeStyle = .long
        local.timeZone = .autoupdatingCurrent
        return local
    }()
    private static var parsedDateCache: [String: Date] = [:]

    /// Remote text remains data, including newlines and invisible controls.
    public static func literal(_ text: String) -> String {
        text.unicodeScalars.map { scalar in
            if CharacterSet.controlCharacters.contains(scalar) || CharacterSet.newlines.contains(scalar) || scalar.properties.generalCategory == .format {
                return String(format: "\\u{%04X}", scalar.value)
            }
            return String(scalar)
        }.joined()
    }

    public static func date(_ text: String) -> Date? {
        guard !text.isEmpty else { return nil }
        formatterLock.lock()
        defer { formatterLock.unlock() }
        if let cached = parsedDateCache[text] {
            return cached
        }
        let parsed = isoFractional.date(from: text) ?? isoStandard.date(from: text)
        if let parsed {
            if parsedDateCache.count >= 1024 {
                parsedDateCache.removeAll(keepingCapacity: true)
            }
            parsedDateCache[text] = parsed
        }
        return parsed
    }

    public static func deadline(_ text: String, now: Date) -> String {
        guard let date = date(text) else { return "Invalid deadline: \(literal(text))" }
        formatterLock.lock()
        let formatted = localDeadlineFormatter.string(from: date)
        formatterLock.unlock()
        return "\(literal(text)) (UTC)\nLocal: \(formatted) · \(max(0, Int(date.timeIntervalSince(now)))) seconds remaining"
    }
}

public struct ManagedApproval: Codable, Equatable, Sendable {
    public var approval_id: String
    public var verb: String
    public var selector: String
    public var session_id: String
    public var summary: String
    public var expires_at: String
    public var request_channel: String
    public var session_caller_class: String
    public var allowed_scopes: [String]
    public var project_id: String?
    public var run_id: String?

	private var hasExactBrowserSelector: Bool {
		guard verb == "browser.browse", let data = selector.data(using: .utf8),
			  let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
			  Set(object.keys) == Set(["v", "profile_id", "site"]),
			  let version = object["v"] as? NSNumber, CFGetTypeID(version) != CFBooleanGetTypeID(), version == 1,
			  let profile = object["profile_id"] as? String, profile.hasPrefix("bpr_"), profile.utf8.count == 36,
			  profile.dropFirst(4).utf8.allSatisfy({ (48...57).contains($0) || (97...102).contains($0) }),
			  let site = object["site"] as? String, !site.contains("*"),
			  let url = URLComponents(string: site), let host = url.host, !host.isEmpty,
			  let scheme = url.scheme, ["http", "https"].contains(scheme), let port = url.port,
			  (1...65535).contains(port), host == host.lowercased(),
			  site == "\(scheme)://\(host):\(port)", url.user == nil, url.password == nil,
			  url.path.isEmpty, url.query == nil, url.fragment == nil else { return false }
		return true
	}

	public func canDecide(at now: Date, allow: Bool, scope: ApprovalScope = .once) -> Bool {
		guard !approval_id.isEmpty, !session_id.isEmpty, !verb.isEmpty,
			  ["local_ui", "remote_human"].contains(request_channel),
			  !session_caller_class.isEmpty,
			  let deadline = ApprovalDisplay.date(expires_at), now < deadline else { return false }
		guard allow else { return true }
		guard allowed_scopes.contains(scope.rawValue) else { return false }
		switch scope {
		case .once: return true
		case .session: return verb == "browser.browse" ? hasExactBrowserSelector : true
		case .project: return hasExactBrowserSelector && project_id?.isEmpty == false
		case .always: return hasExactBrowserSelector
		}
	}

	public func actionableScopes(at now: Date, hasRetirementSurface: Bool) -> [ApprovalScope] {
		ApprovalScope.allCases.filter { scope in
			(scope == .once || hasRetirementSurface) && canDecide(at: now, allow: true, scope: scope)
		}
	}

	public func context(now: Date) -> String {
		var lines = ["Approval: \(approval_id)", "Request route: \(request_channel)",
					 "Session owner class (not a verified person): \(session_caller_class)",
					 "Decision channel: local_ui", "Session: \(session_id)",
					 "Verb: \(verb)", "Selector: \(selector)", "Request description (untrusted): \(summary)"]
		if let project_id { lines.append("Project: \(project_id)") }
		if let run_id { lines.append("Run: \(run_id)") }
		var result = lines.map(ApprovalDisplay.literal).joined(separator: "\n")
			+ "\nPending deadline: " + ApprovalDisplay.deadline(expires_at, now: now)
			+ "\nAllowed scopes: " + allowed_scopes.map(ApprovalDisplay.literal).joined(separator: ", ")
			+ "\nOnce permits one admission attempt within 5 minutes of approval. It does not automatically execute anything. Failed startup does not refund admission."
		if canDecide(at: now, allow: true, scope: .session) {
			result += "\nSession permits repeated use of this exact requested capability only while this Session remains open, for at most the server's one-hour grant lifetime."
		}
		if canDecide(at: now, allow: true, scope: .project) {
			result += "\nProject permits this caller class to reuse the exact profile/site capability in this Project. Revoke the exact grant from Runtime Inspector."
		}
		if canDecide(at: now, allow: true, scope: .always) {
			result += "\nAlways permits this caller class to reuse only this exact profile and canonical site. It is not global web access and becomes inert when the profile is deleted. Revoke the exact grant from Runtime Inspector."
		}
		return result
	}
}

public struct ManagedApprovalGrant: Codable, Equatable, Sendable {
    public var grant_id: String
    public var approval_id: String
    public var verb: String
    public var selector: String
    public var session_id: String
    public var scope: String
    public var request_channel: String
    public var decision_channel: String
    public var session_caller_class: String
    public var expires_at: String
    public var state: String
    public var ended_at: String?
    public var end_reason: String?

    public func canRevoke(at now: Date) -> Bool {
        guard state == "live", !grant_id.isEmpty, !approval_id.isEmpty else { return false }
        switch scope {
        case "once", "session":
            return ApprovalDisplay.date(expires_at).map { now < $0 } == true
        case "project", "always":
            return expires_at.isEmpty
        default:
            return false
        }
    }

    public func context(now: Date) -> String {
        ["Grant: \(grant_id)", "Approval: \(approval_id)", "State: \(state)",
         "Request route: \(request_channel)", "Decision channel: \(decision_channel)",
         "Session owner class (not a verified person): \(session_caller_class)",
         "Session: \(session_id)", "Verb: \(verb)", "Selector: \(selector)", "Scope: \(scope)",
         "Ended: \(ended_at ?? "—")", "End reason: \(end_reason ?? "—")"]
            .map(ApprovalDisplay.literal).joined(separator: "\n")
            + "\nGrant admission deadline: " + (expires_at.isEmpty && ["project", "always"].contains(scope)
                ? "None (durable until exact revocation)"
                : expires_at.isEmpty && state != "live"
                    ? "Not recorded (historical terminal grant; no authority remains)"
                    : ApprovalDisplay.deadline(expires_at, now: now))
            + "\nRevoking prevents future admissions under this exact grant. It cannot undo an already consumed Once admission or stop work that already started."
    }
}

public struct ApprovalManagementStatus: Codable, Equatable, Sendable {
    public var approval_api_version: Int
    public var server_time: String
    public var once_ttl_seconds: Int
    public var pending: [ManagedApproval]
    public var grants: [ManagedApprovalGrant]

    public func validate() throws {
        guard approval_api_version == 1, once_ttl_seconds == 300,
              ApprovalDisplay.date(server_time) != nil else {
            throw ApprovalManagementError.invalid("Incompatible daemon approval API: requires version 1 and 300-second Once TTL")
        }
        guard pending.allSatisfy({ ApprovalDisplay.date($0.expires_at) != nil }),
              grants.allSatisfy({ grant in
                  let knownScope = ["once", "session", "project", "always"].contains(grant.scope)
                  let knownState = ["live", "consumed", "revoked", "expired", "invalidated"].contains(grant.state)
                  let boundedDeadline = ["once", "session"].contains(grant.scope)
                      && (ApprovalDisplay.date(grant.expires_at) != nil
                          || (grant.state != "live" && grant.expires_at.isEmpty))
                  let durableDeadline = ["project", "always"].contains(grant.scope) && grant.expires_at.isEmpty
                  return knownScope && knownState && (boundedDeadline || durableDeadline)
              }) else {
            throw ApprovalManagementError.invalid("Malformed approval status/deadline; actions disabled")
        }
    }

    public func serverNow(observedAt: Date, now: Date = Date()) -> Date {
        (ApprovalDisplay.date(server_time) ?? now).addingTimeInterval(max(0, now.timeIntervalSince(observedAt)))
    }
}

/// Shared value state: failures retain cache for inspection but never authorize an action.
public struct ApprovalViewState {
    public private(set) var status: ApprovalManagementStatus?
    public private(set) var observedAt: Date?
    public private(set) var loading = false
    public private(set) var error: String?
    public private(set) var stale = true
    public private(set) var inFlight: Set<String> = []
    public init() {}
    public mutating func beginRefresh() { loading = true; stale = true }
    public mutating func receive(_ result: Result<ApprovalManagementStatus, Error>, at now: Date = Date()) {
        loading = false
        switch result {
        case .success(let value):
            do { try value.validate(); status = value; observedAt = now; stale = false; error = nil }
            catch { self.error = String(describing: error); stale = true }
        case .failure(let failure): error = String(describing: failure); stale = true
        }
    }
    public mutating func invalidate() { stale = true }
    public mutating func beginAction(_ id: String) -> Bool { inFlight.insert(id).inserted }
    public mutating func endAction(_ id: String) { inFlight.remove(id); stale = true }
    public func isFresh(at now: Date = Date()) -> Bool {
        !loading && !stale && observedAt.map { now.timeIntervalSince($0) < 30 } == true
    }
}

import CodeBridgeIPC
import Foundation

/// User-facing localization boundary. Wire values, IDs, error codes, and raw
/// UTC timestamps stay unchanged and are shown only by diagnostic/detail views.
enum L10n {
    static let table = "Localizable"
    /// Set only by the read-only visual acceptance demo before AppKit starts.
    /// Production uses the process locale and never mutates this value.
    static var languageOverride: String?

    static func text(_ key: String, fallback: String, language: String? = nil) -> String {
        let selected = language ?? languageOverride
        let bundle = selected.map { localizedBundle(preferredLanguages: [$0]) } ?? productionBundle
        return NSLocalizedString(key, tableName: table, bundle: bundle, value: fallback, comment: "")
    }

    static func format(_ key: String, fallback: String, _ arguments: CVarArg..., language: String? = nil) -> String {
        let selected = language ?? languageOverride
        let template = text(key, fallback: fallback, language: selected)
        return String(format: template, locale: locale(language: selected), arguments: arguments)
    }

    private static let formatterLock = NSLock()
    private static var dateFormatters: [String: DateFormatter] = [:]
    private static var relativeFormatters: [String: RelativeDateTimeFormatter] = [:]

    static func date(_ raw: String, language: String? = nil) -> String {
        let selected = language ?? languageOverride
        guard let date = ApprovalDisplay.date(raw) else { return text("common.date.unavailable", fallback: "Date unavailable", language: selected) }
        return self.date(date, language: selected)
    }

    static func date(_ date: Date, language: String? = nil) -> String {
        let selected = language ?? languageOverride
        let loc = locale(language: selected)
        formatterLock.lock()
        defer { formatterLock.unlock() }
        let formatter: DateFormatter
        if let cached = dateFormatters[loc.identifier] {
            formatter = cached
        } else {
            let f = DateFormatter()
            f.locale = loc
            f.timeZone = .autoupdatingCurrent
            f.dateStyle = .medium
            f.timeStyle = .short
            dateFormatters[loc.identifier] = f
            formatter = f
        }
        return formatter.string(from: date)
    }

    static func relativeTime(from raw: String, relativeTo now: Date = Date(), language: String? = nil) -> String {
        guard let date = ApprovalDisplay.date(raw) else { return raw }
        return relativeTime(from: date, relativeTo: now, language: language)
    }

    static func relativeTime(from date: Date, relativeTo now: Date = Date(), language: String? = nil) -> String {
        let selected = language ?? languageOverride
        let loc = locale(language: selected)
        formatterLock.lock()
        defer { formatterLock.unlock() }
        let formatter: RelativeDateTimeFormatter
        if let cached = relativeFormatters[loc.identifier] {
            formatter = cached
        } else {
            let f = RelativeDateTimeFormatter()
            f.locale = loc
            f.unitsStyle = .abbreviated
            relativeFormatters[loc.identifier] = f
            formatter = f
        }
        return formatter.localizedString(for: date, relativeTo: now)
    }

    static func locale(language: String? = nil) -> Locale {
        language.map(Locale.init(identifier:)) ?? .autoupdatingCurrent
    }

    private static let productionBundle = localizedBundle(preferredLanguages: Locale.preferredLanguages)

    static func localizationIdentifier(preferredLanguages: [String], available: [String]) -> String? {
        let indexed = Dictionary(uniqueKeysWithValues: available.map { ($0.lowercased(), $0) })
        for preferred in preferredLanguages {
            let normalized = preferred.replacingOccurrences(of: "_", with: "-")
            let locale = Locale(identifier: normalized)
            let language = locale.language.languageCode?.identifier
            let script = locale.language.script?.identifier
            let region = locale.region?.identifier.uppercased()
            var candidates = [normalized]
            if let language, let script { candidates.append("\(language)-\(script)") }
            if language == "zh", script == nil, region == "CN" || region == "SG" { candidates.append("zh-Hans") }
            if let language { candidates.append(language) }
            for candidate in candidates {
                if let match = indexed[candidate.lowercased()] { return match }
            }
        }
        return nil
    }

    private static func localizedBundle(preferredLanguages: [String]) -> Bundle {
        guard let identifier = localizationIdentifier(preferredLanguages: preferredLanguages, available: Bundle.module.localizations),
              let path = Bundle.module.path(forResource: identifier, ofType: "lproj"),
              let bundle = Bundle(path: path) else { return .module }
        return bundle
    }
}

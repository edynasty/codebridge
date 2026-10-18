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
        let bundle = localizedBundle(language: language ?? languageOverride)
        return NSLocalizedString(key, tableName: table, bundle: bundle, value: fallback, comment: "")
    }

    static func format(_ key: String, fallback: String, _ arguments: CVarArg..., language: String? = nil) -> String {
        let selected = language ?? languageOverride
        let template = text(key, fallback: fallback, language: selected)
        return String(format: template, locale: locale(language: selected), arguments: arguments)
    }

    static func date(_ raw: String, language: String? = nil) -> String {
        let selected = language ?? languageOverride
        guard let date = ApprovalDisplay.date(raw) else { return text("common.date.unavailable", fallback: "Date unavailable", language: selected) }
        let formatter = DateFormatter()
        formatter.locale = locale(language: selected)
        formatter.timeZone = .autoupdatingCurrent
        formatter.dateStyle = .medium
        formatter.timeStyle = .short
        return formatter.string(from: date)
    }

    static func date(_ date: Date, language: String? = nil) -> String {
        let selected = language ?? languageOverride
        let formatter = DateFormatter()
        formatter.locale = locale(language: selected)
        formatter.timeZone = .autoupdatingCurrent
        formatter.dateStyle = .medium
        formatter.timeStyle = .short
        return formatter.string(from: date)
    }

    static func locale(language: String? = nil) -> Locale {
        language.map(Locale.init(identifier:)) ?? .autoupdatingCurrent
    }

    private static func localizedBundle(language: String?) -> Bundle {
        guard let language,
              let path = Bundle.module.path(forResource: language, ofType: "lproj"),
              let bundle = Bundle(path: path) else { return .module }
        return bundle
    }
}

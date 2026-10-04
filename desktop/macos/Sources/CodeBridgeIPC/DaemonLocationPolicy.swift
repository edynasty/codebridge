import Foundation

/// Physical-location policy for the daemon peer (F2 topology, 2026-10-04 amendment).
///
/// Signature verification answers *who* the peer claims to be; this predicate answers *where the
/// running binary physically lives*. It is a **rejection-only** check layered on top of the
/// Apple-anchored requirement: a verified daemon that still lives inside an `.app` bundle is the
/// legacy bundled topology and must be refused, because TCC attribution and the external-install
/// contract both depend on the daemon being a standalone binary.
///
/// The path is normalized with `standardizedFileURL` **and** `resolvingSymlinksInPath`, so a
/// symlink or a differently-cased bundle path cannot smuggle a bundled binary past the check.
/// Any `.app` path component (case-insensitive, at any depth) rejects; an unknown/unusable path
/// rejects.
public enum DaemonLocationPolicy {
    /// True only when `url` resolves to a physically external binary path.
    public static func isExternal(_ url: URL) -> Bool {
        let resolved = url.standardizedFileURL.resolvingSymlinksInPath()
        let path = resolved.path
        guard !path.isEmpty, path.hasPrefix("/") else { return false }
        let components = path.split(separator: "/", omittingEmptySubsequences: true)
        guard !components.isEmpty else { return false }
        for component in components where component.lowercased().hasSuffix(".app") {
            return false
        }
        return true
    }
}

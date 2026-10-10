package daemon

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// Phase 1.6 Slice 1 — BrowserSite derivation (design §2).
//
// BrowserSite is CodeBridge's authorization grouping, not cookie scope, origin
// or a network sandbox. Its canonical key is (scheme, authority_host,
// effective_port), serialized as "scheme://host:port" (IPv6 bracketed). This
// module produces the canonical key from an absolute http(s) URL only.
//
// The full Policy selector/grant machinery belongs to Slice 2; Slice 1 needs
// the canonical site to (a) classify Document requests for the in-engine
// caller-output gate and (b) compare a navigation's caller-admitted destination
// against its post-navigation committed origin. Disagreement fails closed.

// browserSiteSchemeBoundary is the only schemes that acquire BrowserSite
// authority (design §2.1). about/data/file are handled elsewhere and never
// produce a BrowserSite.
func browserSiteSchemeBoundary() map[string]bool {
	return map[string]bool{"http": true, "https": true}
}

// canonicalBrowserSite returns the canonical BrowserSite key for raw, or an
// error if raw is not an absolute http(s) URL with a usable authority.
//
// Normalization (design §2.1–§2.5):
//   - parse with browser-compatible URL semantics; reject userinfo, malformed
//     authority, invalid ports and ambiguous numeric hosts;
//   - lowercase scheme; DNS host via IDNA ASCII canonical form, lowercase, one
//     trailing root dot removed; reject invalid/empty labels;
//   - canonical IP literals use net/netip exact address (no zone id);
//     single-label names, localhost and *.localhost use the exact canonical
//     host;
//   - otherwise eTLD+1 from the pinned Public Suffix List including PRIVATE
//     rules; an unregistrable public suffix is an exact-host group, never a
//     wildcard over that suffix;
//   - effective port is explicit port or 80/443 and is retained even when
//     default; http never equals https; port differences are distinct sites.
func canonicalBrowserSite(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("browser site: empty url")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("browser site: parse %q: %w", raw, err)
	}
	if !u.IsAbs() {
		return "", fmt.Errorf("browser site: %q is not an absolute URL", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if !browserSiteSchemeBoundary()[scheme] {
		return "", fmt.Errorf("browser site: scheme %q is not http/https", u.Scheme)
	}
	if u.User != nil {
		// Credentials in the URL are rejected (design §2.1); never classified.
		return "", fmt.Errorf("browser site: userinfo is not permitted in %q", raw)
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("browser site: empty host in %q", raw)
	}
	canonicalHost, err := canonicalBrowserHost(host)
	if err != nil {
		return "", err
	}
	port, err := effectiveBrowserPort(scheme, u.Port())
	if err != nil {
		return "", err
	}
	return serializeBrowserSite(scheme, canonicalHost, port), nil
}

// canonicalBrowserHost normalizes the authority host per design §2.2–§2.4
// and folds it to its BrowserSite group (eTLD+1 for registrable names).
func canonicalBrowserHost(host string) (string, error) {
	exact, err := canonicalExactHost(host)
	if err != nil {
		return "", err
	}
	// IP literals keep their exact canonical form (no PSL grouping).
	if _, perr := netip.ParseAddr(exact); perr == nil {
		return exact, nil
	}
	// Single-label names, localhost and *.localhost use the exact canonical
	// host (design §2.3): they have no registrable domain to broaden to.
	labels := strings.Split(exact, ".")
	if len(labels) == 1 || exact == "localhost" || strings.HasSuffix(exact, ".localhost") {
		return exact, nil
	}
	// eTLD+1 from the pinned PSL including PRIVATE rules (design §2.4). An
	// unregistrable public suffix (e.g. "com" alone, or a private registrable
	// suffix used directly) is an exact-host group, not a wildcard over that
	// suffix: PublicSuffix returns icann/public but RuleList.eTLDPlusOne
	// surfaces that as the registrable domain only when one exists.
	regDomain, err := publicsuffix.EffectiveTLDPlusOne(exact)
	if err != nil {
		// err is one of: ErrTLD, ErrICANNTLD, ErrDefaultNotFound, or a malformed
		// input. All map to "exact canonical host" per design §2.4 rather than a
		// wildcard: the input is itself treated as the group boundary.
		return exact, nil
	}
	return strings.ToLower(regDomain), nil
}

// canonicalExactHost normalizes the authority host to its EXACT canonical
// form without any eTLD/PSL grouping: strict IP-literal classification,
// IDNA ASCII lowercase, one trailing root dot removed, no empty labels.
// Credential origins (design §7) bind the FULL host through this path —
// never a BrowserSite group.
func canonicalExactHost(host string) (string, error) {
	// Numeric-looking hosts are ambiguous: classify them strictly as IP
	// literals and reject anything netip cannot parse canonically (design
	// §2.1: reject ambiguous numeric hosts — "127.1" is not a valid site key
	// even though some resolvers would treat it as 127.0.0.1).
	if isNumericHost(host) {
		parsed, err := netip.ParseAddr(strings.Trim(host, "[]"))
		if err != nil {
			return "", fmt.Errorf("browser site: ambiguous numeric host %q is not a canonical IP literal", host)
		}
		return parsed.String(), nil
	}
	// IP literal (v6 may be bracketed by the URL parser; v4 plain). The zone
	// id is dropped by the URL parser's Hostname(); netip.ParseAddr rejects
	// scoped v6, so only the canonical unzoned form is accepted (design §2.3).
	if parsed, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return parsed.String(), nil
	}
	// IDNA ASCII canonical form, lowercase, one trailing root dot removed.
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", fmt.Errorf("browser site: host %q is not valid IDNA: %w", host, err)
	}
	ascii = strings.ToLower(ascii)
	ascii = strings.TrimSuffix(ascii, ".")
	if ascii == "" {
		return "", fmt.Errorf("browser site: empty canonical host")
	}
	labels := strings.Split(ascii, ".")
	for _, label := range labels {
		if label == "" {
			return "", fmt.Errorf("browser site: empty label in %q", host)
		}
	}
	return ascii, nil
}

// isNumericHost reports whether host is composed only of digits, dots and
// colons (optionally bracketed): the shape of an IP literal. Such hosts are
// handled by netip only; anything else in that shape is ambiguous and
// rejected (design §2.1).
func isNumericHost(host string) bool {
	for _, ch := range host {
		switch {
		case ch >= '0' && ch <= '9', ch == '.', ch == ':', ch == '[', ch == ']':
		default:
			return false
		}
	}
	return host != ""
}

// effectiveBrowserPort resolves the explicit port or the scheme default.
func effectiveBrowserPort(scheme, port string) (string, error) {
	if port == "" {
		switch scheme {
		case "http":
			return "80", nil
		case "https":
			return "443", nil
		default:
			return "", fmt.Errorf("browser site: unknown default port for scheme %q", scheme)
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("browser site: invalid port %q", port)
	}
	return strconv.Itoa(n), nil
}

// admittedBrowserSite returns the canonical BrowserSite the caller is
// admitting for a navigation URL, or "" for internal about:blank. Non-http(s)
// absolute URLs that are valid under the F19 scheme allowlist (data:, about:)
// return an error: Slice 1 rejects caller data/blob/about navigation at the
// site surface (design §3.2), and the engine Fetch gate denies non-http(s)
// Document requests regardless. file: and external schemes are already
// rejected by validateBrowserURL.
func admittedBrowserSite(raw string) (string, error) {
	if raw == "about:blank" {
		return "", nil
	}
	return canonicalBrowserSite(raw)
}

// serializeBrowserSite renders "scheme://host:port" with IPv6 bracketed.
func serializeBrowserSite(scheme, host, port string) string {
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]:" + port
	}
	return scheme + "://" + host + ":" + port
}

// sameBrowserSite reports whether two raw URLs canonicalize to the same
// BrowserSite. Any error fails closed (returns false, err != nil).
func sameBrowserSite(a, b string) (bool, error) {
	sa, err := canonicalBrowserSite(a)
	if err != nil {
		return false, err
	}
	sb, err := canonicalBrowserSite(b)
	if err != nil {
		return false, err
	}
	return sa == sb, nil
}

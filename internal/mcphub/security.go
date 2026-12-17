package mcphub

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// IsLoopbackHost reports whether host (without port) is localhost or a loopback IP.
func IsLoopbackHost(host string) bool {
	host = strings.Trim(strings.TrimSpace(strings.ToLower(host)), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// IsLoopbackListenAddr reports whether a TCP listen address binds exclusively
// to a loopback interface.
func IsLoopbackListenAddr(listenAddr string) bool {
	listenAddr = strings.TrimSpace(listenAddr)
	if listenAddr == "" {
		return false
	}
	host, _, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return false
	}
	if host == "" {
		// ":8090" binds all interfaces (0.0.0.0 / ::), not loopback.
		return false
	}
	return IsLoopbackHost(host)
}

// ValidateListenPolicy enforces the fail-closed transport security invariant:
// non-loopback HTTP listeners are forbidden unless TLS is configured, the
// operator explicitly marks deployment behind a TLS-terminating reverse proxy
// with an https:// public URL, or explicitly opts into insecure LAN dev mode.
func ValidateListenPolicy(listenAddr, publicURL string, behindReverseProxy, insecureLAN, tlsConfigured bool) error {
	listenAddr = strings.TrimSpace(listenAddr)
	if listenAddr == "" {
		return errors.New("listen address must not be empty")
	}
	if _, _, err := net.SplitHostPort(listenAddr); err != nil {
		return fmt.Errorf("invalid listen address %q: %w", listenAddr, err)
	}
	if IsLoopbackListenAddr(listenAddr) {
		return nil
	}
	if tlsConfigured || insecureLAN {
		return nil
	}
	if behindReverseProxy {
		pub := strings.TrimSpace(publicURL)
		if strings.HasPrefix(strings.ToLower(pub), "https://") {
			return nil
		}
		return errors.New("non-loopback listen with -behind-reverse-proxy requires an https:// public URL")
	}
	return fmt.Errorf("refusing non-loopback HTTP listener %q without TLS, -behind-reverse-proxy (with https public URL), or explicit -insecure-lan opt-in", listenAddr)
}

// HostAndOriginGuard defends local and remote MCP HTTP endpoints against DNS
// rebinding (strict Host header allowlist) and browser CSRF (rejects unknown
// Origin headers while permitting non-browser clients that omit Origin).
func HostAndOriginGuard(allowedHosts, allowedOrigins []string) func(http.Handler) http.Handler {
	return HostAndOriginGuardWithDynamic(allowedHosts, allowedOrigins, nil)
}

// HostAndOriginGuardWithDynamic extends HostAndOriginGuard with a dynamic host
// resolver (e.g. a live Cloudflare Quick/Named Tunnel URL supervised by the
// daemon) so public tunnel hosts are accepted immediately without restarting
// the HTTP server, while untrusted Host headers still fail closed with 403.
func HostAndOriginGuardWithDynamic(allowedHosts, allowedOrigins []string, dynamicHosts func() []string) func(http.Handler) http.Handler {
	hostSet := map[string]bool{
		"localhost": true,
		"127.0.0.1": true,
		"::1":       true,
	}
	for _, h := range allowedHosts {
		h = normalizeHostname(h)
		if h != "" {
			hostSet[h] = true
		}
	}
	originSet := map[string]bool{}
	for _, o := range allowedOrigins {
		o = normalizeOrigin(o)
		if o != "" {
			originSet[o] = true
		}
	}
	isHostAllowed := func(host string) bool {
		if host == "" {
			return false
		}
		if hostSet[host] {
			return true
		}
		if dynamicHosts != nil {
			for _, raw := range dynamicHosts() {
				if h := normalizeHostname(raw); h != "" && h == host {
					return true
				}
			}
		}
		return false
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqHost := normalizeHostname(r.Host)
			if !isHostAllowed(reqHost) {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
			if rawOrigin := strings.TrimSpace(r.Header.Get("Origin")); rawOrigin != "" {
				if !originAllowed(rawOrigin, reqHost, isHostAllowed, originSet) {
					http.Error(w, "forbidden origin", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func originAllowed(rawOrigin, reqHost string, isHostAllowed func(string) bool, originSet map[string]bool) bool {
	u, err := url.Parse(rawOrigin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	norm := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	if originSet[norm] {
		return true
	}
	origHost := normalizeHostname(u.Hostname())
	// Loopback origins are permitted when talking to loopback Host.
	if IsLoopbackHost(reqHost) && IsLoopbackHost(origHost) {
		return true
	}
	// Same-host HTTPS origin matching an allowed public host.
	if strings.EqualFold(u.Scheme, "https") && origHost == reqHost && isHostAllowed(origHost) {
		return true
	}
	return false
}

func normalizeHostname(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil {
			raw = u.Hostname()
		}
	}
	if h, _, err := net.SplitHostPort(raw); err == nil {
		raw = h
	}
	return strings.Trim(strings.ToLower(strings.TrimSpace(raw)), "[]")
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

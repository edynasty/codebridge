package daemon

import "testing"

// TestCanonicalBrowserSiteA01 exercises the design §2 normalization matrix:
// IDNA/case/root dot, private PSL rules, IP/localhost, scheme/port difference.
// Deterministic selectors; no sibling private-tenant or port grant widening.
func TestCanonicalBrowserSiteA01(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		// Basic host and explicit/default port equivalence.
		{"https://example.com", "https://example.com:443"},
		{"https://example.com:443", "https://example.com:443"},
		{"http://example.com", "http://example.com:80"},
		{"http://example.com:80", "http://example.com:80"},
		{"http://example.com:8080", "http://example.com:8080"},
		// Scheme boundary: http never equals https.
		{"http://example.com:443", "http://example.com:443"},
		// Case and trailing root dot normalize away.
		{"HTTPS://Example.COM./", "https://example.com:443"},
		{"http://a.example.test/", "http://example.test:80"},
		// Different IP literals are distinct sites (no grouping).
		{"HTTP://A.EXAMPLE.TEST/", "http://example.test:80"},
		// Subdomains group under the registrable domain (eTLD+1).
		{"https://a.example.co.uk/", "https://example.co.uk:443"},
		{"https://b.example.co.uk/", "https://example.co.uk:443"},
		{"https://deep.nest.example.co.uk/", "https://example.co.uk:443"},
		// Private PSL rules: github.io tenants stay separate.
		{"https://alice.github.io/", "https://alice.github.io:443"},
		{"https://bob.github.io/", "https://bob.github.io:443"},
		{"https://repo.alice.github.io/", "https://alice.github.io:443"},
		// Unregistrable public suffix is an exact-host group, not a wildcard.
		{"https://com/", "https://com:443"},
		{"https://co.uk/", "https://co.uk:443"},
		// IP literals use netip canonical form (IPv6 bracketed, v4 exact).
		{"http://127.0.0.1:8000/", "http://127.0.0.1:8000"},
		{"https://[::1]/", "https://[::1]:443"},
		{"https://[0:0:0:0:0:0:0:1]:8443/", "https://[::1]:8443"},
		{"http://10.0.0.1/", "http://10.0.0.1:80"},
		// Different IP literals are distinct sites (no grouping).
		{"http://127.0.0.2/", "http://127.0.0.2:80"},
		// Single-label names, localhost and *.localhost use the exact host.
		{"http://intranet:8000/", "http://intranet:8000"},
		{"http://localhost:8000/", "http://localhost:8000"},
		{"http://app.localhost/", "http://app.localhost:80"},
		// IDNA ASCII canonical form.
		{"https://bücher.example/", "https://xn--bcher-kva.example:443"},
		{"https://BÜCHER.Example./", "https://xn--bcher-kva.example:443"},
	}
	for _, tc := range cases {
		got, err := canonicalBrowserSite(tc.raw)
		if err != nil {
			t.Fatalf("canonicalBrowserSite(%q): %v", tc.raw, err)
		}
		if got != tc.want {
			t.Errorf("canonicalBrowserSite(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

// TestCanonicalBrowserSiteRejects verifies malformed authority, userinfo,
// non-http(s) schemes and relative URLs fail closed instead of producing a
// site (design §2.1: never classify by substring or suffix matching).
func TestCanonicalBrowserSiteRejects(t *testing.T) {
	for _, raw := range []string{
		"",
		"example.com/path",
		"/relative",
		"ftp://example.com/",
		"file:///etc/passwd",
		"about:blank",
		"data:text/html,hi",
		"javascript:alert(1)",
		"https://user:pass@example.com/",
		"https://user@example.com/",
		"http://[::1",
		"https://example.com:notaport/",
		"https://example.com:0/",
		"https://example.com:99999/",
		// Ambiguous numeric host: not a canonical IP literal (design §2.1).
		"http://127.1:8000/",
	} {
		if got, err := canonicalBrowserSite(raw); err == nil {
			t.Errorf("canonicalBrowserSite(%q) = %q, want error", raw, got)
		}
	}
}

// TestSameBrowserSite covers the cross-check used by the output gate: scheme
// and port differences never alias, subdomains of one registrable domain do.
func TestSameBrowserSite(t *testing.T) {
	same := [][2]string{
		{"https://a.example.com/x", "https://b.example.com:443/y"},
		{"http://example.com:80", "http://deep.example.com:80/z"},
		{"https://example.com", "https://example.com:443"},
	}
	for _, pair := range same {
		ok, err := sameBrowserSite(pair[0], pair[1])
		if err != nil || !ok {
			t.Errorf("sameBrowserSite(%q, %q) = %t, %v; want true, nil", pair[0], pair[1], ok, err)
		}
	}
	diff := [][2]string{
		{"https://example.com", "http://example.com"},
		{"https://example.com:443", "https://example.com:8443"},
		{"https://alice.github.io", "https://bob.github.io"},
		{"https://example.com", "https://example.org"},
		{"http://127.0.0.1:8000", "http://127.0.0.1:8001"},
	}
	for _, pair := range diff {
		ok, err := sameBrowserSite(pair[0], pair[1])
		if err != nil || ok {
			t.Errorf("sameBrowserSite(%q, %q) = %t, %v; want false, nil", pair[0], pair[1], ok, err)
		}
	}
}

// TestAdmittedBrowserSite verifies the Slice 1 admission surface: internal
// about:blank admits no site, http(s) URLs admit their canonical site, and
// caller data: navigation is rejected (design §3.2).
func TestAdmittedBrowserSite(t *testing.T) {
	if s, err := admittedBrowserSite("about:blank"); err != nil || s != "" {
		t.Fatalf("about:blank: got %q, %v; want \"\", nil", s, err)
	}
	s, err := admittedBrowserSite("https://a.example.com:443/x?q=1")
	if err != nil || s != "https://example.com:443" {
		t.Fatalf("http(s): got %q, %v; want https://example.com:443", s, err)
	}
	if _, err := admittedBrowserSite("data:text/html,hi"); err == nil {
		t.Fatal("data: URL must be rejected by the admission surface")
	}
}

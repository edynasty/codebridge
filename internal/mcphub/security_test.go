package mcphub

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testPKCES256(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestValidateListenPolicy(t *testing.T) {
	// Loopback addresses are always allowed.
	for _, addr := range []string{"127.0.0.1:8090", "localhost:8090", "[::1]:8090"} {
		if err := ValidateListenPolicy(addr, "", false, false, false); err != nil {
			t.Fatalf("loopback %s should be allowed: %v", addr, err)
		}
	}
	// Non-loopback without TLS, reverse proxy, or insecureLAN opt-in fails closed.
	if err := ValidateListenPolicy("0.0.0.0:8090", "", false, false, false); err == nil {
		t.Fatal("0.0.0.0 without TLS/reverse-proxy/insecureLAN must fail closed")
	}
	if err := ValidateListenPolicy(":8090", "", false, false, false); err == nil {
		t.Fatal(":8090 without TLS/reverse-proxy/insecureLAN must fail closed")
	}
	// Allowed with explicit TLS, behindReverseProxy, or insecureLAN.
	if err := ValidateListenPolicy("0.0.0.0:8090", "https://hub.example.com", true, false, false); err != nil {
		t.Fatalf("behindReverseProxy with https public URL should be allowed: %v", err)
	}
	if err := ValidateListenPolicy("0.0.0.0:8090", "", false, true, false); err != nil {
		t.Fatalf("explicit insecureLAN should be allowed: %v", err)
	}
	if err := ValidateListenPolicy("0.0.0.0:8443", "", false, false, true); err != nil {
		t.Fatalf("TLS configured should be allowed: %v", err)
	}
}

func TestHostAndOriginGuardBlocksDNSRebindingAndCrossOriginCSRF(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	guarded := HostAndOriginGuard([]string{"hub.example.com"}, []string{"https://app.trusted.test"})(okHandler)

	cases := []struct {
		name     string
		host     string
		origin   string
		wantCode int
	}{
		{name: "loopback no origin", host: "127.0.0.1:8090", origin: "", wantCode: http.StatusOK},
		{name: "localhost with loopback origin", host: "localhost:8090", origin: "http://localhost:3000", wantCode: http.StatusOK},
		{name: "public host no origin", host: "hub.example.com", origin: "", wantCode: http.StatusOK},
		{name: "public host same origin", host: "hub.example.com", origin: "https://hub.example.com", wantCode: http.StatusOK},
		{name: "public host allowlisted origin", host: "hub.example.com", origin: "https://app.trusted.test", wantCode: http.StatusOK},
		{name: "DNS rebinding evil host", host: "evil.rebind.attacker:8090", origin: "", wantCode: http.StatusForbidden},
		{name: "CSRF unknown browser origin", host: "127.0.0.1:8090", origin: "https://evil.site", wantCode: http.StatusForbidden},
		{name: "malformed origin", host: "127.0.0.1:8090", origin: "://bad", wantCode: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/mcp", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			guarded.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantCode)
			}
		})
	}
}

func TestHostAndOriginGuardWithDynamicCloudflareHost(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	liveURL := ""
	guarded := HostAndOriginGuardWithDynamic(nil, nil, func() []string {
		if liveURL == "" {
			return nil
		}
		return []string{liveURL}
	})(okHandler)

	// Before tunnel starts, quick tunnel host is blocked.
	req := httptest.NewRequest(http.MethodPost, "http://alpha-beta.trycloudflare.com/mcp", nil)
	req.Host = "alpha-beta.trycloudflare.com"
	rec := httptest.NewRecorder()
	guarded.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("before tunnel start status = %d, want 403", rec.Code)
	}

	// Once Cloudflare Quick Tunnel publishes URL, host and same-origin HTTPS pass immediately.
	liveURL = "https://alpha-beta.trycloudflare.com"
	req2 := httptest.NewRequest(http.MethodPost, "http://alpha-beta.trycloudflare.com/mcp", nil)
	req2.Host = "alpha-beta.trycloudflare.com"
	req2.Header.Set("Origin", "https://alpha-beta.trycloudflare.com")
	rec2 := httptest.NewRecorder()
	guarded.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("with active tunnel host status = %d, want 200", rec2.Code)
	}

	// Untrusted host still rejected.
	reqEvil := httptest.NewRequest(http.MethodPost, "http://other.trycloudflare.com/mcp", nil)
	reqEvil.Host = "other.trycloudflare.com"
	recEvil := httptest.NewRecorder()
	guarded.ServeHTTP(recEvil, reqEvil)
	if recEvil.Code != http.StatusForbidden {
		t.Fatalf("other host status = %d, want 403", recEvil.Code)
	}

	// Stopping tunnel revokes host immediately.
	liveURL = ""
	rec3 := httptest.NewRecorder()
	guarded.ServeHTTP(rec3, req)
	if rec3.Code != http.StatusForbidden {
		t.Fatalf("after tunnel stop status = %d, want 403", rec3.Code)
	}
}

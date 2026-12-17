package mcphub

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edynasty/codebridge/internal/authstore"
	"github.com/edynasty/codebridge/internal/mcphub/compat"
)

func TestValidateAdminListenAddrLoopbackOnly(t *testing.T) {
	if err := ValidateAdminListenAddr("127.0.0.1:8091"); err != nil {
		t.Fatalf("expected loopback ipv4 allowed: %v", err)
	}
	if err := ValidateAdminListenAddr("[::1]:8091"); err != nil {
		t.Fatalf("expected loopback ipv6 allowed: %v", err)
	}
	if err := ValidateAdminListenAddr("localhost:8091"); err != nil {
		t.Fatalf("expected localhost allowed: %v", err)
	}
	for _, bad := range []string{"", "0.0.0.0:8091", ":8091", "192.168.1.10:8091"} {
		if err := ValidateAdminListenAddr(bad); err == nil {
			t.Fatalf("expected non-loopback admin listen addr %q rejected", bad)
		}
	}
}

func TestAdminAPIAuthAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	adminTok, err := LoadOrCreateAdminToken(filepath.Join(dir, "admin-token"))
	if err != nil {
		t.Fatalf("LoadOrCreateAdminToken: %v", err)
	}
	if !strings.HasPrefix(adminTok, "cba_") {
		t.Fatalf("unexpected admin token prefix: %q", adminTok)
	}
	// Reload returns same token.
	again, err := LoadOrCreateAdminToken(filepath.Join(dir, "admin-token"))
	if err != nil || again != adminTok {
		t.Fatalf("reload mismatch: got %q err=%v", again, err)
	}

	as, err := authstore.Open(filepath.Join(dir, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg, err := NewHostRegistry(RegistryConfig{
		HubName:   "Test Split Hub",
		HubIDPath: filepath.Join(dir, "hub-id"),
		AuthStore: as,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	tokens, err := OpenTokenStore(filepath.Join(dir, "tokens.json"), false)
	if err != nil {
		t.Fatal(err)
	}

	handler, err := NewAdminHandler(AdminConfig{
		AdminToken:    adminTok,
		HubID:         reg.HubID(),
		HubName:       reg.HubName(),
		Version:       "test-ver",
		AuthMode:      AuthModeBearer,
		PublicURL:     "https://hub.example.com",
		SchemaProfile: compat.ProfileUniversal,
		Registry:      reg,
		Tokens:        tokens,
	})
	if err != nil {
		t.Fatalf("NewAdminHandler: %v", err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()

	doReq := func(method, path, tok string, body any) *http.Response {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if tok != "" {
			req.Header.Set("X-Admin-Token", tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. Unauthorized without token or wrong token.
	resp := doReq(http.MethodGet, "/admin/v1/doctor", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", resp.StatusCode)
	}
	resp = doReq(http.MethodGet, "/admin/v1/doctor", "cba_wrong", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d, want 401", resp.StatusCode)
	}

	// 2. Create enrollment & enroll a device.
	resp = doReq(http.MethodPost, "/admin/v1/enrollments", adminTok, map[string]any{
		"account_id":  "default",
		"ttl_seconds": 300,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create enrollment status = %d", resp.StatusCode)
	}
	var enrResp struct {
		EnrollmentCode string `json:"enrollment_code"`
		HubID          string `json:"hub_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&enrResp)
	resp.Body.Close()
	if !strings.HasPrefix(enrResp.EnrollmentCode, "enr_") || enrResp.HubID != reg.HubID() {
		t.Fatalf("unexpected enrollment response: %+v", enrResp)
	}

	if _, err := as.EnrollDevice(enrResp.EnrollmentCode, "mac-01", "Mac One"); err != nil {
		t.Fatalf("EnrollDevice: %v", err)
	}

	// 3. List hosts, rotate host, revoke host.
	resp = doReq(http.MethodGet, "/admin/v1/hosts", adminTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list hosts status = %d", resp.StatusCode)
	}
	var hostsResp struct {
		Hosts []HostInfo `json:"hosts"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&hostsResp)
	resp.Body.Close()
	if len(hostsResp.Hosts) != 1 || hostsResp.Hosts[0].HostID != "mac-01" {
		t.Fatalf("unexpected hosts list: %+v", hostsResp.Hosts)
	}

	resp = doReq(http.MethodPost, "/admin/v1/hosts/mac-01/rotate", adminTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rotate host status = %d", resp.StatusCode)
	}
	var rotResp struct {
		DeviceCredential string `json:"device_credential"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&rotResp)
	resp.Body.Close()
	if !strings.HasPrefix(rotResp.DeviceCredential, "dev_") {
		t.Fatalf("expected rotated dev_ credential, got %+v", rotResp)
	}

	resp = doReq(http.MethodPost, "/admin/v1/hosts/mac-01/revoke", adminTok, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke host status = %d", resp.StatusCode)
	}

	// 4. Create token, list tokens, revoke token.
	resp = doReq(http.MethodPost, "/admin/v1/tokens", adminTok, map[string]any{
		"label":         "muse-client",
		"account_id":    "default",
		"scope_channel": "remote_ai",
		"allowed_hosts": []string{"mac-01"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create token status = %d", resp.StatusCode)
	}
	var tokResp struct {
		Token  string            `json:"token"`
		Record PublicTokenRecord `json:"record"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tokResp)
	resp.Body.Close()
	if !strings.HasPrefix(tokResp.Token, "cbk_") || tokResp.Record.TokenID == "" {
		t.Fatalf("unexpected token response: %+v", tokResp)
	}

	// local_mcp token must still be rejected in Split mode!
	resp = doReq(http.MethodPost, "/admin/v1/tokens", adminTok, map[string]any{
		"label":         "bad-local",
		"scope_channel": "local_mcp",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("local_mcp token create in split mode status = %d, want 400", resp.StatusCode)
	}

	resp = doReq(http.MethodGet, "/admin/v1/tokens", adminTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list tokens status = %d", resp.StatusCode)
	}
	var listTok struct {
		Tokens []PublicTokenRecord `json:"tokens"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listTok)
	resp.Body.Close()
	if len(listTok.Tokens) != 1 || listTok.Tokens[0].TokenID != tokResp.Record.TokenID {
		t.Fatalf("unexpected list tokens: %+v", listTok.Tokens)
	}

	resp = doReq(http.MethodPost, "/admin/v1/tokens/"+tokResp.Record.TokenID+"/revoke", adminTok, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke token status = %d", resp.StatusCode)
	}

	// 5. Doctor endpoint.
	resp = doReq(http.MethodGet, "/admin/v1/doctor", adminTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("doctor status = %d", resp.StatusCode)
	}
	var doc DoctorReport
	_ = json.NewDecoder(resp.Body).Decode(&doc)
	resp.Body.Close()
	if doc.Status != "ok" || doc.HubID != reg.HubID() || doc.ActiveTokens != 0 {
		t.Fatalf("unexpected doctor report: %+v", doc)
	}
}

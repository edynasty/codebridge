package authserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestUniversalScopesBrandingAndVerifyAccessToken(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("super-secret-pw"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s, err := New(Config{
		Issuer:    "https://hub.example.com/",
		Users:     map[string]string{"alice": string(hash)},
		KeyPath:   filepath.Join(dir, "nested", "as-key.pem"),
		StorePath: filepath.Join(dir, "nested", "as-store.json"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Metadata must normalize trailing slash and advertise universal + compat scopes.
	metaRec := httptest.NewRecorder()
	s.Metadata()(metaRec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("metadata status = %d", metaRec.Code)
	}
	var meta struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		ScopesSupported       []string `json:"scopes_supported"`
	}
	if err := json.Unmarshal(metaRec.Body.Bytes(), &meta); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if meta.Issuer != "https://hub.example.com" {
		t.Fatalf("issuer = %q, want trimmed https://hub.example.com", meta.Issuer)
	}
	if meta.AuthorizationEndpoint != "https://hub.example.com/authorize" {
		t.Fatalf("authorization_endpoint = %q", meta.AuthorizationEndpoint)
	}
	if !slices.Contains(meta.ScopesSupported, "codebridge.mcp") || !slices.Contains(meta.ScopesSupported, "codebridge.read") {
		t.Fatalf("scopes_supported = %v, want codebridge.mcp and codebridge.read", meta.ScopesSupported)
	}

	// Custom scopes override defaults.
	sCustom, err := New(Config{
		Issuer:          "https://hub.example.com",
		Users:           map[string]string{"alice": string(hash)},
		ScopesSupported: []string{"custom.scope"},
		KeyPath:         filepath.Join(dir, "c-key.pem"),
		StorePath:       filepath.Join(dir, "c-store.json"),
	})
	if err != nil {
		t.Fatalf("New custom: %v", err)
	}
	metaRec2 := httptest.NewRecorder()
	sCustom.Metadata()(metaRec2, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	var meta2 struct {
		ScopesSupported []string `json:"scopes_supported"`
	}
	_ = json.Unmarshal(metaRec2.Body.Bytes(), &meta2)
	if !slices.Equal(meta2.ScopesSupported, []string{"custom.scope"}) {
		t.Fatalf("custom scopes_supported = %v, want [custom.scope]", meta2.ScopesSupported)
	}

	// Register a DCR client with RFC 8252 loopback redirect (e.g. Muse / Gemini / Codex).
	regRec := httptest.NewRecorder()
	s.Register()(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{"redirect_uris":["http://127.0.0.1/callback"]}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", regRec.Code, regRec.Body.String())
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)

	// GET /authorize renders neutral CodeBridge login page without ChatGPT branding.
	authQ := url.Values{
		"client_id":             {reg.ClientID},
		"redirect_uri":          {"http://127.0.0.1:41234/callback"},
		"code_challenge":        {pkceS256("verifier-universal-12345")},
		"code_challenge_method": {"S256"},
		"resource":              {"https://hub.example.com/mcp"},
	}
	getRec := httptest.NewRecorder()
	s.Authorize()(getRec, httptest.NewRequest(http.MethodGet, "/authorize?"+authQ.Encode(), nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /authorize status = %d: %s", getRec.Code, getRec.Body.String())
	}
	bodyLower := strings.ToLower(getRec.Body.String())
	if !strings.Contains(bodyLower, "codebridge") || strings.Contains(bodyLower, "chatgpt") {
		t.Fatalf("login page should use neutral CodeBridge branding, got: %s", getRec.Body.String())
	}

	// POST /authorize issues code, then /token exchanges it, and VerifyAccessToken validates it.
	authQ.Set("username", "alice")
	authQ.Set("password", "super-secret-pw")
	postReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(authQ.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postRec := httptest.NewRecorder()
	s.Authorize()(postRec, postReq)
	if postRec.Code != http.StatusFound {
		t.Fatalf("POST /authorize status = %d", postRec.Code)
	}
	loc, err := url.Parse(postRec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("iss") != "https://hub.example.com" {
		t.Fatalf("unexpected redirect location: %s", loc.String())
	}

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {"verifier-universal-12345"},
		"client_id":     {reg.ClientID},
		"redirect_uri":  {"http://127.0.0.1:41234/callback"},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	s.Token()(tokRec, tokReq)
	if tokRec.Code != http.StatusOK {
		t.Fatalf("POST /token status = %d: %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokResp)
	if tokResp.AccessToken == "" {
		t.Fatalf("empty access_token: %s", tokRec.Body.String())
	}
	if tokResp.Scope != "codebridge.mcp" {
		t.Fatalf("default scope = %q, want codebridge.mcp", tokResp.Scope)
	}

	info, err := s.VerifyAccessToken(tokResp.AccessToken, "https://hub.example.com/mcp")
	if err != nil {
		t.Fatalf("VerifyAccessToken: %v", err)
	}
	if info.Subject != "alice" || !slices.Contains(info.Scopes, "codebridge.mcp") {
		t.Fatalf("unexpected verified info: %+v", info)
	}
	if _, err := s.VerifyAccessToken(tokResp.AccessToken, "https://other.example.com/mcp"); err == nil {
		t.Fatal("VerifyAccessToken must reject mismatched audience")
	}
}

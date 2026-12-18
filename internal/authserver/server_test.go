package authserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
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

func TestDynamicIssuerAndStaticConfidentialClients(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("pw-gemini-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	storePath := filepath.Join(dir, "as-store.json")
	keyPath := filepath.Join(dir, "as-key.pem")

	var liveIssuer atomic.Value
	liveIssuer.Store("")

	s, err := New(Config{
		IssuerFunc: func() string { return liveIssuer.Load().(string) },
		Users:      map[string]string{"admin": string(hash)},
		KeyPath:    keyPath,
		StorePath:  storePath,
	})
	if err != nil {
		t.Fatalf("New with dynamic issuer: %v", err)
	}

	// Before Cloudflare Quick Tunnel publishes a URL, metadata returns 503 with CORS headers.
	rec503 := httptest.NewRecorder()
	s.Metadata()(rec503, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("metadata before issuer ready = %d, want 503", rec503.Code)
	}
	if rec503.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected CORS wildcard header on metadata")
	}

	// Simulate Quick Tunnel coming online with a random trycloudflare.com URL.
	liveIssuer.Store("https://alpha-bravo.trycloudflare.com/")
	metaRec := httptest.NewRecorder()
	s.Metadata()(metaRec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("metadata after issuer ready = %d: %s", metaRec.Code, metaRec.Body.String())
	}
	var meta struct {
		Issuer      string   `json:"issuer"`
		AuthMethods []string `json:"token_endpoint_auth_methods_supported"`
	}
	if err := json.Unmarshal(metaRec.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Issuer != "https://alpha-bravo.trycloudflare.com" {
		t.Fatalf("issuer = %q", meta.Issuer)
	}
	if !slices.Contains(meta.AuthMethods, "client_secret_basic") || !slices.Contains(meta.AuthMethods, "client_secret_post") {
		t.Fatalf("expected confidential auth methods in metadata, got %v", meta.AuthMethods)
	}

	// Create a static confidential client (matching Gemini Web's Client ID + Client Secret + Redirect URI).
	clientRec, clientSecret, err := s.CreateStaticClient("Gemini Web", []string{"https://gemini.google.com/u/0/oauth/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClient: %v", err)
	}
	if !strings.HasPrefix(clientRec.ClientID, "cb-client-") || !strings.HasPrefix(clientSecret, "cbs_") {
		t.Fatalf("unexpected static client credentials: id=%q secret=%q", clientRec.ClientID, clientSecret)
	}
	// Verify plaintext client_secret is NEVER written to disk.
	rawStore, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if strings.Contains(string(rawStore), clientSecret) {
		t.Fatal("plaintext client_secret leaked into store file!")
	}
	if initial := s.ListClients(); len(initial) != 1 || initial[0].Authorized {
		t.Fatalf("client should not be marked authorized before token exchange: %+v", initial)
	}

	// Authorize without PKCE (confidential connector flow) and verify code issuance.
	authForm := url.Values{
		"response_type": {"code"},
		"client_id":     {clientRec.ClientID},
		"redirect_uri":  {"https://gemini.google.com/u/0/oauth/callback"},
		"state":         {"st-42"},
		"username":      {"admin"},
		"password":      {"pw-gemini-123"},
	}
	authReq := httptest.NewRequest(http.MethodPost, "/authorize", strings.NewReader(authForm.Encode()))
	authReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	s.Authorize()(authRec, authReq)
	if authRec.Code != http.StatusFound {
		t.Fatalf("POST /authorize status = %d: %s", authRec.Code, authRec.Body.String())
	}
	loc, _ := url.Parse(authRec.Header().Get("Location"))
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("iss") != "https://alpha-bravo.trycloudflare.com" || loc.Query().Get("state") != "st-42" {
		t.Fatalf("unexpected authorize redirect: %s", loc.String())
	}

	// Wrong client_secret must return 401 invalid_client and MUST NOT burn the code.
	badTokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {clientRec.ClientID},
		"client_secret": {"cbs_wrong_secret"},
		"redirect_uri":  {"https://gemini.google.com/u/0/oauth/callback"},
	}
	badTokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(badTokForm.Encode()))
	badTokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badTokRec := httptest.NewRecorder()
	s.Token()(badTokRec, badTokReq)
	if badTokRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong client_secret status = %d, want 401", badTokRec.Code)
	}

	// Valid client_secret via HTTP Basic Auth (client_secret_basic) succeeds using the unburned code!
	goodTokForm := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {"https://gemini.google.com/u/0/oauth/callback"},
	}
	goodTokReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(goodTokForm.Encode()))
	goodTokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	goodTokReq.SetBasicAuth(clientRec.ClientID, clientSecret)
	goodTokRec := httptest.NewRecorder()
	s.Token()(goodTokRec, goodTokReq)
	if goodTokRec.Code != http.StatusOK {
		t.Fatalf("BasicAuth /token status = %d: %s", goodTokRec.Code, goodTokRec.Body.String())
	}
	var tokResp struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(goodTokRec.Body.Bytes(), &tokResp)
	info, err := s.VerifyAccessToken(tokResp.AccessToken, "https://alpha-bravo.trycloudflare.com")
	if err != nil {
		t.Fatalf("VerifyAccessToken dynamic issuer: %v", err)
	}
	if info.Subject != "admin" || info.ClientID != clientRec.ClientID {
		t.Fatalf("unexpected token info: %+v", info)
	}

	// Reload from disk and verify static client + refresh token survive restart, then DeleteClient revokes both.
	sReloaded, err := New(Config{
		IssuerFunc: func() string { return liveIssuer.Load().(string) },
		Users:      map[string]string{"admin": string(hash)},
		KeyPath:    keyPath,
		StorePath:  storePath,
	})
	if err != nil {
		t.Fatalf("reload New: %v", err)
	}
	clients := sReloaded.ListClients()
	if len(clients) != 1 || clients[0].ClientID != clientRec.ClientID || clients[0].Kind != "static" || !clients[0].HasSecret || !clients[0].Authorized {
		t.Fatalf("unexpected reloaded clients (want authorized=true): %+v", clients)
	}
	if !sReloaded.DeleteClient(clientRec.ClientID) {
		t.Fatal("DeleteClient returned false")
	}
	refreshForm := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tokResp.RefreshToken},
		"client_id":     {clientRec.ClientID},
		"client_secret": {clientSecret},
	}
	refreshReq := httptest.NewRequest(http.MethodPost, "/token", strings.NewReader(refreshForm.Encode()))
	refreshReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	refreshRec := httptest.NewRecorder()
	sReloaded.Token()(refreshRec, refreshReq)
	if refreshRec.Code == http.StatusOK {
		t.Fatal("refresh token should have been revoked when static client was deleted")
	}
}

func TestDCRConfidentialClientFlow(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("pw-dcr"), bcrypt.MinCost)
	dir := t.TempDir()
	s, err := New(Config{
		Issuer:    "https://dcr.example.com",
		Users:     map[string]string{"admin": string(hash)},
		KeyPath:   filepath.Join(dir, "k.pem"),
		StorePath: filepath.Join(dir, "s.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	regRec := httptest.NewRecorder()
	s.Register()(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{
		"client_name": "Gemini DCR",
		"redirect_uris": ["https://gemini.google.com/callback"],
		"token_endpoint_auth_method": "client_secret_post"
	}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("DCR confidential status = %d: %s", regRec.Code, regRec.Body.String())
	}
	var reg struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		AuthMethod   string `json:"token_endpoint_auth_method"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)
	if reg.ClientID == "" || !strings.HasPrefix(reg.ClientSecret, "cbs_") || reg.AuthMethod != "client_secret_post" {
		t.Fatalf("unexpected confidential DCR response: %+v", reg)
	}
	if got := s.ClientDisplayName(reg.ClientID); got != "Gemini DCR" {
		t.Fatalf("ClientDisplayName(DCR) = %q, want Gemini DCR", got)
	}
	staticRec, _, err := s.CreateStaticClient("Gemini Web", []string{"https://gemini.google.com/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClient: %v", err)
	}
	if got := s.ClientDisplayName(staticRec.ClientID); got != "Gemini Web" {
		t.Fatalf("ClientDisplayName(static) = %q, want Gemini Web", got)
	}
	if got := s.ClientDisplayName("https://chatgpt.com/oauth/client.json"); got != "ChatGPT" {
		t.Fatalf("ClientDisplayName(builtin CIMD) = %q, want ChatGPT", got)
	}
	if got := s.ClientDisplayName("cb-nonexistent"); got != "" {
		t.Fatalf("ClientDisplayName(unknown) = %q, want empty", got)
	}
}

func TestClientAccountNotesAndMultipleAccounts(t *testing.T) {
	dir := t.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("test-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	cfg := Config{
		Issuer:    "https://cb.example.com",
		Users:     map[string]string{"admin": string(hash)},
		KeyPath:   filepath.Join(dir, "key.pem"),
		StorePath: filepath.Join(dir, "store.json"),
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	work, _, err := s.CreateStaticClientWithNote("Gemini Web", "Work Account", []string{"https://gemini.google.com/u/0/oauth/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClientWithNote work: %v", err)
	}
	personal, _, err := s.CreateStaticClientWithNote("Gemini Web", "Personal", []string{"https://gemini.google.com/u/1/oauth/callback"})
	if err != nil {
		t.Fatalf("CreateStaticClientWithNote personal: %v", err)
	}
	if work.ClientID == personal.ClientID {
		t.Fatalf("expected distinct client_ids for multiple accounts")
	}
	if got := s.ClientDisplayName(work.ClientID); got != "Gemini Web · Work Account" {
		t.Fatalf("ClientDisplayName(work) = %q", got)
	}
	if got := s.ClientDisplayName(personal.ClientID); got != "Gemini Web · Personal" {
		t.Fatalf("ClientDisplayName(personal) = %q", got)
	}

	// Register a DCR client (e.g. Muse) and attach an account note afterwards.
	regRec := httptest.NewRecorder()
	s.Register().ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/register", strings.NewReader(`{
		"client_name": "Muse",
		"redirect_uris": ["https://agent.meta.ai/api/hatch/oauth/callback"]
	}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("DCR register status = %d: %s", regRec.Code, regRec.Body.String())
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &reg)

	museNote := "主账号"
	updated, err := s.UpdateClient(reg.ClientID, nil, &museNote)
	if err != nil {
		t.Fatalf("UpdateClient DCR note: %v", err)
	}
	if updated.Note != "主账号" || s.ClientDisplayName(reg.ClientID) != "Muse · 主账号" {
		t.Fatalf("unexpected updated DCR client: %+v display=%q", updated, s.ClientDisplayName(reg.ClientID))
	}

	// Reload from persisted store and verify notes survive restart.
	s2, err := New(cfg)
	if err != nil {
		t.Fatalf("reload New: %v", err)
	}
	if got := s2.ClientDisplayName(reg.ClientID); got != "Muse · 主账号" {
		t.Fatalf("reloaded ClientDisplayName(DCR) = %q, want Muse · 主账号", got)
	}
	if got := s2.ClientDisplayName(work.ClientID); got != "Gemini Web · Work Account" {
		t.Fatalf("reloaded ClientDisplayName(work) = %q", got)
	}

	// Clearing a note restores the base display name.
	empty := ""
	cleared, err := s2.UpdateClient(reg.ClientID, nil, &empty)
	if err != nil {
		t.Fatalf("clear note: %v", err)
	}
	if cleared.Note != "" || s2.ClientDisplayName(reg.ClientID) != "Muse" {
		t.Fatalf("expected cleared note, got %+v display=%q", cleared, s2.ClientDisplayName(reg.ClientID))
	}
}

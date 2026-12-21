package authserver

import (
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// AccessTokenInfo holds verified claims from an access token minted by Server.
type AccessTokenInfo struct {
	Subject    string
	ClientID   string
	Issuer     string
	Audience   string
	Scopes     []string
	Expiration time.Time
}

// VerifyAccessToken validates an RS256 access token signed by this embedded
// authorization server without making a loopback HTTP request to /jwks.json.
// When expectedAudience is empty, s.cfg.Resource is required.
func (s *Server) VerifyAccessToken(tokenString, expectedAudience string) (*AccessTokenInfo, error) {
	if s == nil || s.keys == nil {
		return nil, errors.New("auth server key unavailable")
	}
	issuer := s.currentIssuer()
	if issuer == "" {
		return nil, errors.New("auth server issuer unavailable")
	}
	aud := strings.TrimRight(strings.TrimSpace(expectedAudience), "/")
	if aud == "" {
		aud = s.currentResource()
	}
	claims := jwt.MapClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithAudience(aud),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second),
		jwt.WithTimeFunc(s.now),
	)
	tok, err := parser.ParseWithClaims(strings.TrimSpace(tokenString), claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" || kid != s.kid {
			return nil, fmt.Errorf("unknown signing key %q", kid)
		}
		return s.keys.Public(), nil
	})
	if err != nil || tok == nil || !tok.Valid {
		return nil, fmt.Errorf("invalid access token: %w", err)
	}
	exp, err := claims.GetExpirationTime()
	if err != nil || exp == nil {
		return nil, errors.New("missing token expiration")
	}
	sub, err := claims.GetSubject()
	if err != nil || strings.TrimSpace(sub) == "" {
		return nil, errors.New("missing token subject")
	}
	clientID, _ := claims["client_id"].(string)
	clientID = strings.TrimSpace(clientID)
	if clientID != "" && !s.IsClientActive(clientID) {
		return nil, errors.New("oauth client has been revoked")
	}
	var scopes []string
	if rawScope, ok := claims["scope"].(string); ok {
		scopes = strings.Fields(rawScope)
	}
	return &AccessTokenInfo{
		Subject:    strings.TrimSpace(sub),
		ClientID:   clientID,
		Issuer:     issuer,
		Audience:   aud,
		Scopes:     scopes,
		Expiration: exp.Time,
	}, nil
}

// Token implements the token endpoint: authorization_code (+PKCE) and
// refresh_token grants. Access tokens are RS256 JWTs with aud = resource.
func (s *Server) Token() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			s.logTokenOutcome("", "", "", http.StatusMethodNotAllowed, "", "method_not_allowed")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseForm(); err != nil {
			s.logTokenOutcome("", "", "", http.StatusBadRequest, "invalid_request", "bad_form")
			tokenError(w, "invalid_request", "bad form")
			return
		}
		grantType := r.PostFormValue("grant_type")
		switch grantType {
		case "authorization_code":
			s.tokenCode(w, r)
		case "refresh_token":
			s.tokenRefresh(w, r)
		default:
			s.logTokenOutcome(grantType, "", "", http.StatusBadRequest, "unsupported_grant_type", "unsupported_grant_type")
			tokenError(w, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
		}
	}
}

func (s *Server) tokenCode(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PostFormValue("code"))
	verifier := strings.TrimSpace(r.PostFormValue("code_verifier"))
	redirectURI := strings.TrimSpace(r.PostFormValue("redirect_uri"))
	clientID, clientSecret, authMethod, credOK := extractClientCredentials(r)
	if !credOK || clientID == "" {
		logID := ""
		if credOK {
			logID = clientID
		}
		s.logTokenOutcome("authorization_code", logID, authMethod, http.StatusBadRequest, "invalid_request", "missing_or_conflicting_client_credentials")
		tokenError(w, "invalid_request", "missing or conflicting client credentials")
		return
	}
	if !s.verifyClientSecret(clientID, clientSecret) {
		s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusUnauthorized, "invalid_client", "client_authentication_failed")
		tokenClientError(w, "client authentication failed")
		return
	}

	s.mu.Lock()
	gr, ok := s.codes[code]
	if ok {
		delete(s.codes, code)
	}
	s.mu.Unlock()
	if !ok {
		s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "authorization_code_not_found")
		tokenError(w, "invalid_grant", "authorization code is invalid or expired")
		return
	}
	if gr.ExpiresAt.Before(s.now()) {
		s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "authorization_code_expired")
		tokenError(w, "invalid_grant", "authorization code is expired")
		return
	}
	if clientID != gr.ClientID || redirectURI != gr.RedirectURI {
		s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "client_or_redirect_mismatch")
		tokenError(w, "invalid_grant", "client_id or redirect_uri does not match the authorization request")
		return
	}
	if gr.CodeChallenge != "" {
		if verifier == "" || subtle.ConstantTimeCompare([]byte(pkceS256(verifier)), []byte(gr.CodeChallenge)) != 1 {
			s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "pkce_verification_failed")
			tokenError(w, "invalid_grant", "PKCE verification failed")
			return
		}
	} else if s.clientSecretHash(gr.ClientID) == "" {
		s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "pkce_verification_failed")
		tokenError(w, "invalid_grant", "PKCE verification failed")
		return
	}
	s.issueTokens(w, gr.ClientID, authMethod, gr.Subject, gr.Resource, gr.Scopes)
}

func (s *Server) tokenRefresh(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.PostFormValue("refresh_token"))
	clientID, clientSecret, authMethod, credOK := extractClientCredentials(r)
	if !credOK || clientID == "" {
		logID := ""
		if credOK {
			logID = clientID
		}
		s.logTokenOutcome("refresh_token", logID, authMethod, http.StatusBadRequest, "invalid_request", "missing_or_conflicting_client_credentials")
		tokenError(w, "invalid_request", "missing or conflicting client credentials")
		return
	}
	if !s.verifyClientSecret(clientID, clientSecret) {
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusUnauthorized, "invalid_client", "client_authentication_failed")
		tokenClientError(w, "client authentication failed")
		return
	}
	if raw == "" {
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusBadRequest, "invalid_request", "missing_refresh_token")
		tokenError(w, "invalid_request", "refresh_token is required")
		return
	}

	now := s.now()
	s.mu.Lock()
	gr, ok := s.refresh[raw]
	if !ok {
		s.mu.Unlock()
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "refresh_token_not_found")
		tokenError(w, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	if gr.ExpiresAt.Before(now) {
		delete(s.refresh, raw)
		s.mu.Unlock()
		s.persist()
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "refresh_token_expired")
		tokenError(w, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	if gr.ClientID != clientID {
		// Validate client ownership before any mutation so a mismatched request
		// never invalidates another client's valid refresh token.
		s.mu.Unlock()
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "client_id_mismatch")
		tokenError(w, "invalid_grant", "refresh token belongs to a different client")
		return
	}
	grant := refreshGrant{
		ClientID:  gr.ClientID,
		Resource:  gr.Resource,
		Scopes:    append([]string(nil), gr.Scopes...),
		Subject:   gr.Subject,
		ExpiresAt: gr.ExpiresAt,
	}
	s.mu.Unlock()

	access, err := s.signAccessToken(now, grant.ClientID, grant.Subject, grant.Resource, grant.Scopes)
	if err != nil {
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusBadRequest, "server_error", "signing_failed")
		tokenError(w, "server_error", "signing failed")
		return
	}

	// Re-check under lock so concurrent revocation (e.g. DeleteClient) is never
	// overwritten, then extend expiry in place without rotating the token value.
	s.mu.Lock()
	cur, stillOK := s.refresh[raw]
	if !stillOK || cur.ExpiresAt.Before(now) || cur.ClientID != clientID {
		s.mu.Unlock()
		s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusBadRequest, "invalid_grant", "refresh_token_revoked_during_refresh")
		tokenError(w, "invalid_grant", "refresh token is invalid or expired")
		return
	}
	if newExp := now.Add(refreshTokenTTL); newExp.After(cur.ExpiresAt) {
		cur.ExpiresAt = newExp
		s.refresh[raw] = cur
	}
	s.prune()
	s.mu.Unlock()
	s.persist()

	s.logTokenOutcome("refresh_token", clientID, authMethod, http.StatusOK, "", "")
	writeTokenResponse(w, access, raw, grant.Scopes)
}

// extractClientCredentials reads client_id and optional client_secret from
// either HTTP Basic authentication (RFC 6749 §2.3.1 client_secret_basic) or
// form parameters (client_secret_post). Conflicting values are rejected.
func extractClientCredentials(r *http.Request) (clientID, clientSecret, authMethod string, ok bool) {
	formID := strings.TrimSpace(r.PostFormValue("client_id"))
	formSecret := r.PostFormValue("client_secret")
	if basicID, basicSecret, hasBasic := r.BasicAuth(); hasBasic {
		if u, err := url.QueryUnescape(basicID); err == nil {
			basicID = u
		}
		if u, err := url.QueryUnescape(basicSecret); err == nil {
			basicSecret = u
		}
		basicID = strings.TrimSpace(basicID)
		if formID != "" && formID != basicID {
			return "", "", "client_secret_basic", false
		}
		if formSecret != "" && formSecret != basicSecret {
			return "", "", "client_secret_basic", false
		}
		return basicID, basicSecret, "client_secret_basic", true
	}
	method := "none"
	if formSecret != "" {
		method = "client_secret_post"
	}
	return formID, formSecret, method, true
}

func (s *Server) issueTokens(w http.ResponseWriter, clientID, authMethod, subject, resource string, scopes []string) {
	now := s.now()
	access, err := s.signAccessToken(now, clientID, subject, resource, scopes)
	if err != nil {
		s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusBadRequest, "server_error", "signing_failed")
		tokenError(w, "server_error", "signing failed")
		return
	}
	refresh := randomToken(32)
	s.mu.Lock()
	s.refresh[refresh] = refreshGrant{
		ClientID: clientID, Resource: resource, Scopes: append([]string(nil), scopes...),
		Subject: subject, ExpiresAt: now.Add(refreshTokenTTL),
	}
	s.prune()
	s.mu.Unlock()
	s.persist()

	s.logTokenOutcome("authorization_code", clientID, authMethod, http.StatusOK, "", "")
	writeTokenResponse(w, access, refresh, scopes)
}

func writeTokenResponse(w http.ResponseWriter, access, refresh string, scopes []string) {
	writeJSON(w, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTokenTTL.Seconds()),
		"refresh_token": refresh,
		"scope":         strings.Join(scopes, " "),
	})
}

// logTokenOutcome emits a redacted structured log record for /token requests.
// Secret values (code, code_verifier, client_secret, access_token, refresh_token)
// are never included.
func (s *Server) logTokenOutcome(grantType, clientID, authMethod string, status int, errCode, reason string) {
	safeGrant := sanitizeClientLabel(grantType, 64)
	safeClientID := sanitizeClientLabel(clientID, 128)
	attrs := []any{
		"grant_type", safeGrant,
		"client_id", safeClientID,
	}
	if safeClientID != "" {
		if name := s.ClientDisplayName(safeClientID); name != "" {
			attrs = append(attrs, "client_name", name)
		}
	}
	if authMethod != "" {
		attrs = append(attrs, "auth_method", authMethod)
	}
	attrs = append(attrs, "status", status)
	if errCode != "" {
		attrs = append(attrs, "error", errCode)
	}
	if reason != "" {
		attrs = append(attrs, "reason", reason)
	}
	switch {
	case status >= 500:
		s.logger().Error("oauth token request", attrs...)
	case status >= 400:
		s.logger().Warn("oauth token request", attrs...)
	default:
		attrs = append(attrs, "expires_in", int(accessTokenTTL.Seconds()))
		if safeGrant == "refresh_token" {
			attrs = append(attrs, "refresh_rotated", false)
		}
		s.logger().Info("oauth token request", attrs...)
	}
}

func (s *Server) signAccessToken(now time.Time, clientID, subject, resource string, scopes []string) (string, error) {
	issuer := s.currentIssuer()
	if issuer == "" {
		return "", errors.New("oauth issuer is unavailable")
	}
	if resource == "" {
		resource = s.currentResource()
	}
	claims := jwt.MapClaims{
		"iss": issuer,
		"sub": subject,
		"aud": resource,
		"iat": now.Unix(),
		"nbf": now.Unix(),
		"exp": now.Add(accessTokenTTL).Unix(),
		"jti": randomToken(16),
	}
	if len(scopes) > 0 {
		claims["scope"] = strings.Join(scopes, " ")
	}
	if clientID != "" {
		claims["client_id"] = clientID
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = s.kid
	return tok.SignedString(s.keys)
}

func tokenError(w http.ResponseWriter, code, desc string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": desc})
}

func tokenClientError(w http.ResponseWriter, desc string) {
	w.Header().Set("WWW-Authenticate", `Basic realm="CodeBridge"`)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client", "error_description": desc})
}

// ── JWKS ──────────────────────────────────────────────────────────────────

// JWKS serves the public signing key.
func (s *Server) JWKS() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		setDiscoveryCORS(w)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD, OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		pub, ok := s.keys.Public().(*rsa.PublicKey)
		if !ok {
			http.Error(w, "key unavailable", http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{
			"keys": []any{map[string]any{
				"kty": "RSA",
				"use": "sig",
				"alg": "RS256",
				"kid": s.kid,
				"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
			}},
		})
	}
}

// ── dynamic client registration (RFC 7591) ────────────────────────────────

// Register implements RFC 7591 Dynamic Client Registration for MCP OAuth 2.1
// clients (ChatGPT, Gemini, Claude, Muse, Codex, etc.), supporting both public
// PKCE clients ("none") and confidential clients ("client_secret_basic",
// "client_secret_post").
func (s *Server) Register() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 16*1024))
		if err != nil {
			tokenError(w, "invalid_client_metadata", "bad request")
			return
		}
		var in struct {
			RedirectURIs            []string `json:"redirect_uris"`
			ClientName              string   `json:"client_name"`
			TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
		}
		if err := json.Unmarshal(body, &in); err != nil {
			tokenError(w, "invalid_client_metadata", "invalid JSON")
			return
		}
		cleanURIs, err := validateRedirectURIs(in.RedirectURIs)
		if err != nil {
			tokenError(w, "invalid_redirect_uri", err.Error())
			return
		}
		authMethod := strings.ToLower(strings.TrimSpace(in.TokenEndpointAuthMethod))
		if authMethod == "" {
			authMethod = "none"
		}
		var clientSecret, secretHash string
		switch authMethod {
		case "none":
		case "client_secret_basic", "client_secret_post":
			clientSecret = "cbs_" + randomToken(24)
			secretHash = hashClientSecret(clientSecret)
		default:
			tokenError(w, "invalid_client_metadata", "unsupported token_endpoint_auth_method")
			return
		}
		clientName := strings.TrimSpace(in.ClientName)
		if len(clientName) > 80 {
			clientName = clientName[:80]
		}
		now := s.now().UTC()
		clientID := "cb-" + randomToken(12)
		s.mu.Lock()
		s.dcrClients[clientID] = dcrClient{
			ID:           clientID,
			Name:         clientName,
			SecretHash:   secretHash,
			AuthMethod:   authMethod,
			RedirectURIs: cleanURIs,
			CreatedAt:    now,
		}
		s.mu.Unlock()
		s.persist()
		resp := map[string]any{
			"client_id":                  clientID,
			"client_id_issued_at":        now.Unix(),
			"redirect_uris":              cleanURIs,
			"token_endpoint_auth_method": authMethod,
			"grant_types":                []string{"authorization_code", "refresh_token"},
			"response_types":             []string{"code"},
		}
		if clientName != "" {
			resp["client_name"] = clientName
		}
		if clientSecret != "" {
			resp["client_secret"] = clientSecret
			resp["client_secret_expires_at"] = 0
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(resp)
	}
}

// ── CIMD client validation ────────────────────────────────────────────────

// cimdDocument is the metadata ChatGPT publishes at its client_id URL.
type cimdDocument struct {
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// builtinCIMD carries the published Client ID Metadata Documents of the
// [OI] hosts this deployment serves. They are pinned so authorization
// works even where the network cannot reach chatgpt.com (mainland China);
// fetchCIMD still tries the live document first and falls back to these.
var builtinCIMD = map[string]cimdDocument{
	"https://chatgpt.com/oauth/client.json": {
		ClientID:   "https://chatgpt.com/oauth/client.json",
		ClientName: "ChatGPT",
		RedirectURIs: []string{
			"https://chatgpt.com/connector_platform_oauth_redirect",
			"https://chatgpt.com/aip/connector/callback",
			"https://chatgpt.com/backend-api/codex/connect",
		},
	},
	"https://chatgpt.com/oauth/codex/client.json": {
		ClientID:   "https://chatgpt.com/oauth/codex/client.json",
		ClientName: "Codex",
		RedirectURIs: []string{
			"http://127.0.0.1/callback",
			"http://localhost/callback",
			"http://127.0.0.1:57917/callback",
		},
	},
}

// fetchCIMD retrieves and sanity-checks a Client ID Metadata Document. The
// live document is preferred; when it is unreachable (blocked networks are
// common for personal deployments) the pinned builtin copy applies.
func (s *Server) fetchCIMD(clientID string) (*cimdDocument, error) {
	if !strings.HasPrefix(clientID, "https://") || !strings.Contains(strings.TrimPrefix(clientID, "https://"), "/") {
		return nil, fmt.Errorf("client_id is not an HTTPS metadata URL")
	}
	client := &http.Client{Timeout: cimdFetchTimeout}
	resp, err := client.Get(clientID)
	if err != nil {
		if doc, ok := builtinCIMD[clientID]; ok {
			return &doc, nil
		}
		return nil, fmt.Errorf("fetch client metadata: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if doc, ok := builtinCIMD[clientID]; ok {
			return &doc, nil
		}
		return nil, fmt.Errorf("client metadata returned %d", resp.StatusCode)
	}
	var doc cimdDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode client metadata: %w", err)
	}
	if doc.ClientID != clientID {
		return nil, fmt.Errorf("client metadata client_id mismatch")
	}
	return &doc, nil
}

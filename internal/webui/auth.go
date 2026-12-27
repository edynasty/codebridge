package webui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// AuthMode selects how the embedded Web Management Console authenticates callers.
type AuthMode string

const (
	// AuthModeDesktopToken keeps the legacy single-run ephemeral desktop WebView
	// token contract (?t=<token> + X-CodeBridge-Token header).
	AuthModeDesktopToken AuthMode = "desktop_token"
	// AuthModeSession uses a persisted admin password (bcrypt), opaque HttpOnly
	// session cookies, CSRF tokens, and Fetch Metadata/Origin checks.
	AuthModeSession AuthMode = "session"

	// AdminCredentialFile stores the bcrypt admin credential hash (mode 0600).
	AdminCredentialFile = "web-admin.json"
	// InitialPasswordFile holds a newly generated initial password until the
	// operator replaces it with a custom password (mode 0600).
	InitialPasswordFile = "web-admin-initial.txt"

	sessionCookiePlain  = "cb_session"
	sessionCookieSecure = "__Host-cb_session"

	adminBcryptCost  = 12
	minPasswordBytes = 8
	maxPasswordBytes = 128

	maxActiveSessions  = 32
	sessionIdleTTL     = 24 * time.Hour
	sessionAbsoluteTTL = 7 * 24 * time.Hour
	sessionMaxAgeSec   = 7 * 24 * 60 * 60

	loginMaxFailures = 10
	loginWindow      = 5 * time.Minute
)

// AdminCredential is persisted at <dataDir>/web-admin.json with mode 0600.
type AdminCredential struct {
	Version      int    `json:"version"`
	PasswordHash string `json:"password_hash"`
	Source       string `json:"source"` // "generated" | "custom"
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// AdminStatus reports non-secret metadata about the Web UI admin credential.
type AdminStatus struct {
	Configured         bool   `json:"configured"`
	Source             string `json:"source,omitempty"`
	CredentialFile     string `json:"credential_file"`
	InitialFilePresent bool   `json:"initial_file_present"`
	InitialFilePath    string `json:"initial_file_path,omitempty"`
	UpdatedAt          string `json:"updated_at,omitempty"`
}

func generateInitialPassword() (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("webui: generate initial password: %w", err)
	}
	return "cbweb_" + base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func writeFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func loadAdminCredential(dataDir string) (AdminCredential, error) {
	var cred AdminCredential
	if strings.TrimSpace(dataDir) == "" {
		return cred, errors.New("webui: data directory is required")
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, AdminCredentialFile))
	if err != nil {
		return cred, err
	}
	if err := json.Unmarshal(raw, &cred); err != nil {
		return cred, fmt.Errorf("webui: parse %s: %w", AdminCredentialFile, err)
	}
	if strings.TrimSpace(cred.PasswordHash) == "" {
		return cred, fmt.Errorf("webui: %s has empty password_hash", AdminCredentialFile)
	}
	return cred, nil
}

func persistAdminCredential(dataDir, password, source string) (AdminCredential, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	created := now
	if existing, err := loadAdminCredential(dataDir); err == nil && existing.CreatedAt != "" {
		created = existing.CreatedAt
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), adminBcryptCost)
	if err != nil {
		return AdminCredential{}, fmt.Errorf("webui: hash password: %w", err)
	}
	cred := AdminCredential{
		Version:      1,
		PasswordHash: string(hash),
		Source:       source,
		CreatedAt:    created,
		UpdatedAt:    now,
	}
	encoded, err := json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return AdminCredential{}, err
	}
	encoded = append(encoded, '\n')
	if err := writeFileAtomic0600(filepath.Join(dataDir, AdminCredentialFile), encoded); err != nil {
		return AdminCredential{}, fmt.Errorf("webui: write %s: %w", AdminCredentialFile, err)
	}
	return cred, nil
}

// EnsureAdminCredential loads an existing valid credential or generates a new
// random password written once to web-admin-initial.txt (mode 0600).
func EnsureAdminCredential(dataDir string) (cred AdminCredential, initialPath string, generated bool, err error) {
	if strings.TrimSpace(dataDir) == "" {
		return AdminCredential{}, "", false, errors.New("webui: data directory is required for session auth")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return AdminCredential{}, "", false, fmt.Errorf("webui: create data dir: %w", err)
	}
	credPath := filepath.Join(dataDir, AdminCredentialFile)
	if existing, loadErr := loadAdminCredential(dataDir); loadErr == nil {
		initPath := filepath.Join(dataDir, InitialPasswordFile)
		if _, statErr := os.Stat(initPath); statErr == nil {
			return existing, initPath, false, nil
		}
		return existing, "", false, nil
	} else if !errors.Is(loadErr, os.ErrNotExist) {
		return AdminCredential{}, "", false, fmt.Errorf("webui: load %s: %w", credPath, loadErr)
	}

	pw, err := generateInitialPassword()
	if err != nil {
		return AdminCredential{}, "", false, err
	}
	cred, err = persistAdminCredential(dataDir, pw, "generated")
	if err != nil {
		return AdminCredential{}, "", false, err
	}
	initialPath = filepath.Join(dataDir, InitialPasswordFile)
	if err := writeFileAtomic0600(initialPath, []byte(pw+"\n")); err != nil {
		return AdminCredential{}, "", false, fmt.Errorf("webui: write %s: %w", InitialPasswordFile, err)
	}
	return cred, initialPath, true, nil
}

// SetAdminPassword replaces the admin password with a caller-supplied value and
// deletes any leftover web-admin-initial.txt file.
func SetAdminPassword(dataDir, password string) error {
	pw := strings.TrimRight(password, "\r\n")
	if len(pw) < minPasswordBytes {
		return fmt.Errorf("password must be at least %d bytes", minPasswordBytes)
	}
	if len(pw) > maxPasswordBytes {
		return fmt.Errorf("password must be at most %d bytes", maxPasswordBytes)
	}
	if strings.ContainsRune(pw, '\x00') {
		return errors.New("password must not contain NUL bytes")
	}
	if _, err := persistAdminCredential(dataDir, pw, "custom"); err != nil {
		return err
	}
	initPath := filepath.Join(dataDir, InitialPasswordFile)
	if err := os.Remove(initPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("webui: remove %s: %w", InitialPasswordFile, err)
	}
	return nil
}

// ResetAdminPassword generates a fresh random password and writes it to
// web-admin-initial.txt (mode 0600).
func ResetAdminPassword(dataDir string) (string, error) {
	pw, err := generateInitialPassword()
	if err != nil {
		return "", err
	}
	if _, err := persistAdminCredential(dataDir, pw, "generated"); err != nil {
		return "", err
	}
	initialPath := filepath.Join(dataDir, InitialPasswordFile)
	if err := writeFileAtomic0600(initialPath, []byte(pw+"\n")); err != nil {
		return "", fmt.Errorf("webui: write %s: %w", InitialPasswordFile, err)
	}
	return initialPath, nil
}

// ReadAdminStatus returns non-secret status information about the Web UI credential.
func ReadAdminStatus(dataDir string) (AdminStatus, error) {
	credPath := filepath.Join(dataDir, AdminCredentialFile)
	initPath := filepath.Join(dataDir, InitialPasswordFile)
	st := AdminStatus{
		CredentialFile: credPath,
	}
	if _, err := os.Stat(initPath); err == nil {
		st.InitialFilePresent = true
		st.InitialFilePath = initPath
	}
	cred, err := loadAdminCredential(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil
		}
		return st, err
	}
	st.Configured = true
	st.Source = cred.Source
	st.UpdatedAt = cred.UpdatedAt
	return st, nil
}

// VerifyAdminPassword checks candidate against the live web-admin.json file so
// CLI password updates take effect immediately without restarting the daemon.
func VerifyAdminPassword(dataDir, candidate string) bool {
	if candidate == "" || len(candidate) > maxPasswordBytes {
		return false
	}
	cred, err := loadAdminCredential(dataDir)
	if err != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(cred.PasswordHash), []byte(candidate)) == nil
}

type webSession struct {
	csrfToken string
	createdAt time.Time
	lastSeen  time.Time
}

type sessionManager struct {
	mu       sync.Mutex
	sessions map[string]*webSession
	now      func() time.Time
}

func newSessionManager() *sessionManager {
	return &sessionManager{
		sessions: make(map[string]*webSession),
		now:      time.Now,
	}
}

func randomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (m *sessionManager) pruneLocked(now time.Time) {
	for id, s := range m.sessions {
		if now.Sub(s.lastSeen) > sessionIdleTTL || now.Sub(s.createdAt) > sessionAbsoluteTTL {
			delete(m.sessions, id)
		}
	}
}

func (m *sessionManager) create() (sid string, csrf string, err error) {
	sid, err = randomHex(32)
	if err != nil {
		return "", "", err
	}
	csrf, err = randomHex(32)
	if err != nil {
		return "", "", err
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)
	for len(m.sessions) >= maxActiveSessions {
		var oldestID string
		var oldestTime time.Time
		for id, s := range m.sessions {
			if oldestID == "" || s.lastSeen.Before(oldestTime) {
				oldestID = id
				oldestTime = s.lastSeen
			}
		}
		if oldestID == "" {
			break
		}
		delete(m.sessions, oldestID)
	}
	m.sessions[sid] = &webSession{
		csrfToken: csrf,
		createdAt: now,
		lastSeen:  now,
	}
	return sid, csrf, nil
}

func (m *sessionManager) get(sid string) (csrf string, ok bool) {
	if len(sid) != 64 {
		return "", false
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	s, exists := m.sessions[sid]
	if !exists {
		return "", false
	}
	if now.Sub(s.lastSeen) > sessionIdleTTL || now.Sub(s.createdAt) > sessionAbsoluteTTL {
		delete(m.sessions, sid)
		return "", false
	}
	s.lastSeen = now
	return s.csrfToken, true
}

func (m *sessionManager) delete(sid string) {
	if sid == "" {
		return
	}
	m.mu.Lock()
	delete(m.sessions, sid)
	m.mu.Unlock()
}

func (m *sessionManager) revokeAllExcept(keepSID string) {
	m.mu.Lock()
	for id := range m.sessions {
		if id != keepSID {
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
}

type loginAttemptState struct {
	failures    int
	windowStart time.Time
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*loginAttemptState
	now     func() time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{
		entries: make(map[string]*loginAttemptState),
		now:     time.Now,
	}
}

func clientIPFromRequest(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func (l *loginLimiter) allow(ip string) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	st, ok := l.entries[ip]
	if !ok {
		return true, 0
	}
	if now.Sub(st.windowStart) >= loginWindow {
		delete(l.entries, ip)
		return true, 0
	}
	if st.failures >= loginMaxFailures {
		retry := loginWindow - now.Sub(st.windowStart)
		if retry < time.Second {
			retry = time.Second
		}
		return false, retry
	}
	return true, 0
}

func (l *loginLimiter) recordFailure(ip string) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) > 512 {
		for k, v := range l.entries {
			if now.Sub(v.windowStart) >= loginWindow {
				delete(l.entries, k)
			}
		}
	}
	st, ok := l.entries[ip]
	if !ok || now.Sub(st.windowStart) >= loginWindow {
		l.entries[ip] = &loginAttemptState{failures: 1, windowStart: now}
		return
	}
	st.failures++
}

func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	delete(l.entries, ip)
	l.mu.Unlock()
}

func applySecurityHeaders(w http.ResponseWriter, nonce string, isHTML bool) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
	h.Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if isHTML {
		scriptSrc := "script-src 'self'"
		if nonce != "" {
			scriptSrc = fmt.Sprintf("script-src 'nonce-%s' 'self'", nonce)
		}
		h.Set("Content-Security-Policy", strings.Join([]string{
			"default-src 'self'",
			scriptSrc,
			"style-src 'self' 'unsafe-inline'",
			"img-src 'self' data:",
			"connect-src 'self'",
			"object-src 'none'",
			"base-uri 'none'",
			"frame-ancestors 'none'",
			"form-action 'self'",
		}, "; "))
	}
}

func checkFetchMetadataAndOrigin(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Add("Vary", "Sec-Fetch-Dest, Sec-Fetch-Mode, Sec-Fetch-Site")
	site := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	mode := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Mode")))
	dest := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Dest")))
	if site == "cross-site" {
		allowNav := r.Method == http.MethodGet && mode == "navigate" && dest != "object" && dest != "embed"
		if !allowNav {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-site request blocked"})
			return false
		}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "origin mismatch"})
				return false
			}
		}
	}
	return true
}

func isHTTPSRequest(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	if trustProxy && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return false
}

func sessionCookieName(isHTTPS bool) string {
	if isHTTPS {
		return sessionCookieSecure
	}
	return sessionCookiePlain
}

func readSessionCookie(r *http.Request) string {
	if c, err := r.Cookie(sessionCookieSecure); err == nil && c.Value != "" {
		return c.Value
	}
	if c, err := r.Cookie(sessionCookiePlain); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, trustProxy bool, sid string) {
	isHTTPS := isHTTPSRequest(r, trustProxy)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(isHTTPS),
		Value:    sid,
		Path:     "/",
		MaxAge:   sessionMaxAgeSec,
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookies(w http.ResponseWriter, r *http.Request, trustProxy bool) {
	isHTTPS := isHTTPSRequest(r, trustProxy)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookiePlain,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieSecure,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
	})
}

func validCSRF(expected, candidate string) bool {
	if expected == "" || len(candidate) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(candidate)) == 1
}

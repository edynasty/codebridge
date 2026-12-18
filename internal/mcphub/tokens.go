package mcphub

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/authstore"
)

const tokenStoreVersion = 1

// ScopeChannel identifies which daemon caller channel a Bearer token binds to.
type ScopeChannel string

const (
	// ScopeChannelLocalMCP is strictly limited to Embedded mode loopback access
	// against the local host (never allowed in Split mode or across remote peers).
	ScopeChannelLocalMCP ScopeChannel = "local_mcp"
	// ScopeChannelRemoteAI authenticates remote AI clients across Embedded or Split hubs.
	ScopeChannelRemoteAI ScopeChannel = "remote_ai"
)

// TokenRecord is persisted inside the 0600 JSON token store. Only the SHA-256
// digest of the bearer token is stored; plaintext secrets never touch disk.
type TokenRecord struct {
	TokenID       string       `json:"token_id"`
	Label         string       `json:"label"`
	AccountID     string       `json:"account_id"`
	ScopeChannel  ScopeChannel `json:"scope_channel"`
	AllowComputer bool         `json:"allow_computer,omitempty"`
	AllowedHosts  []string     `json:"allowed_hosts,omitempty"`
	TokenHash     string       `json:"token_hash"`
	CreatedAt     time.Time    `json:"created_at"`
	ExpiresAt     *time.Time   `json:"expires_at,omitempty"`
	RevokedAt     *time.Time   `json:"revoked_at,omitempty"`
}

// PublicTokenRecord omits the hash for status, list, and admin API responses.
type PublicTokenRecord struct {
	TokenID       string       `json:"token_id"`
	Label         string       `json:"label"`
	AccountID     string       `json:"account_id"`
	ScopeChannel  ScopeChannel `json:"scope_channel"`
	AllowComputer bool         `json:"allow_computer"`
	AllowedHosts  []string     `json:"allowed_hosts,omitempty"`
	CreatedAt     time.Time    `json:"created_at"`
	ExpiresAt     *time.Time   `json:"expires_at,omitempty"`
	RevokedAt     *time.Time   `json:"revoked_at,omitempty"`
}

// AllowsHost reports whether the token is permitted to access hostID.
func (r *TokenRecord) AllowsHost(hostID string) bool {
	if r == nil {
		return false
	}
	if len(r.AllowedHosts) == 0 {
		return true
	}
	hostID = strings.TrimSpace(hostID)
	for _, h := range r.AllowedHosts {
		if strings.TrimSpace(h) == hostID {
			return true
		}
	}
	return false
}

func (r TokenRecord) public() PublicTokenRecord {
	var hosts []string
	if len(r.AllowedHosts) > 0 {
		hosts = append([]string(nil), r.AllowedHosts...)
	}
	return PublicTokenRecord{
		TokenID:       r.TokenID,
		Label:         r.Label,
		AccountID:     r.AccountID,
		ScopeChannel:  r.ScopeChannel,
		AllowComputer: r.AllowComputer,
		AllowedHosts:  hosts,
		CreatedAt:     r.CreatedAt,
		ExpiresAt:     r.ExpiresAt,
		RevokedAt:     r.RevokedAt,
	}
}

// CreateTokenRequest configures a new revocable Bearer token.
type CreateTokenRequest struct {
	Label         string
	AccountID     string
	ScopeChannel  ScopeChannel
	AllowComputer bool
	AllowedHosts  []string
	ExpiresAt     *time.Time
}

type persistedTokenState struct {
	Version int                    `json:"version"`
	Tokens  map[string]TokenRecord `json:"tokens"`
}

// TokenStore manages revocable cbk_... Bearer tokens persisted as SHA-256 hashes.
type TokenStore struct {
	mu            sync.Mutex
	path          string
	allowLocalMCP bool
	now           func() time.Time
	state         persistedTokenState
}

// OpenTokenStore loads or initializes a 0600 JSON token store. allowLocalMCP
// must be false in Split mode and true only in Embedded mode.
func OpenTokenStore(path string, allowLocalMCP bool) (*TokenStore, error) {
	s := &TokenStore{
		path:          strings.TrimSpace(path),
		allowLocalMCP: allowLocalMCP,
		now:           func() time.Time { return time.Now().UTC() },
		state: persistedTokenState{
			Version: tokenStoreVersion,
			Tokens:  map[string]TokenRecord{},
		},
	}
	if s.path == "" {
		return s, nil
	}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read token store: %w", err)
	}
	if err := json.Unmarshal(b, &s.state); err != nil {
		return nil, fmt.Errorf("decode token store: %w", err)
	}
	if s.state.Version != tokenStoreVersion {
		return nil, fmt.Errorf("unsupported token store version %d", s.state.Version)
	}
	if s.state.Tokens == nil {
		s.state.Tokens = map[string]TokenRecord{}
	}
	return s, nil
}

// CreateToken mints a high-entropy cbk_... token and persists only its SHA-256 hash.
func (s *TokenStore) CreateToken(req CreateTokenRequest) (string, PublicTokenRecord, error) {
	ch := req.ScopeChannel
	if ch == "" {
		ch = ScopeChannelRemoteAI
	}
	switch ch {
	case ScopeChannelLocalMCP:
		if !s.allowLocalMCP {
			return "", PublicTokenRecord{}, errors.New("local_mcp tokens are only permitted in embedded mode")
		}
	case ScopeChannelRemoteAI:
	default:
		return "", PublicTokenRecord{}, fmt.Errorf("invalid scope_channel %q", ch)
	}
	accountID := strings.TrimSpace(req.AccountID)
	if accountID == "" {
		accountID = authstore.DefaultAccount
	}
	if len(accountID) > 128 {
		return "", PublicTokenRecord{}, errors.New("account_id exceeds 128 bytes")
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = string(ch)
	}
	if len(label) > 128 {
		return "", PublicTokenRecord{}, errors.New("label exceeds 128 bytes")
	}

	plain, err := randomPrefixedSecret("cbk_", 32)
	if err != nil {
		return "", PublicTokenRecord{}, err
	}
	tokenID, err := randomPrefixedSecret("tok_", 9)
	if err != nil {
		return "", PublicTokenRecord{}, err
	}
	var allowedHosts []string
	for _, h := range req.AllowedHosts {
		if h = strings.TrimSpace(h); h != "" {
			allowedHosts = append(allowedHosts, h)
		}
	}
	now := s.now()
	rec := TokenRecord{
		TokenID:       tokenID,
		Label:         label,
		AccountID:     accountID,
		ScopeChannel:  ch,
		AllowComputer: req.AllowComputer,
		AllowedHosts:  allowedHosts,
		TokenHash:     sha256Hex(plain),
		CreatedAt:     now,
		ExpiresAt:     req.ExpiresAt,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Tokens[tokenID] = rec
	if err := s.persistLocked(); err != nil {
		delete(s.state.Tokens, tokenID)
		return "", PublicTokenRecord{}, err
	}
	return plain, rec.public(), nil
}

// RotateLocalToken revokes all currently active local_mcp tokens and mints a
// single fresh local_mcp token for Embedded loopback access.
func (s *TokenStore) RotateLocalToken(label, accountID string, allowComputer bool) (string, PublicTokenRecord, error) {
	if !s.allowLocalMCP {
		return "", PublicTokenRecord{}, errors.New("local_mcp tokens are only permitted in embedded mode")
	}
	if strings.TrimSpace(accountID) == "" {
		accountID = authstore.DefaultAccount
	}
	if strings.TrimSpace(label) == "" {
		label = "embedded-local"
	}
	plain, err := randomPrefixedSecret("cbk_", 32)
	if err != nil {
		return "", PublicTokenRecord{}, err
	}
	tokenID, err := randomPrefixedSecret("tok_", 9)
	if err != nil {
		return "", PublicTokenRecord{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	// Snapshot previous state for rollback on persistence failure.
	prev := make(map[string]TokenRecord, len(s.state.Tokens))
	for k, v := range s.state.Tokens {
		prev[k] = v
	}
	for id, rec := range s.state.Tokens {
		if rec.ScopeChannel == ScopeChannelLocalMCP && rec.RevokedAt == nil {
			t := now
			rec.RevokedAt = &t
			s.state.Tokens[id] = rec
		}
	}
	rec := TokenRecord{
		TokenID:       tokenID,
		Label:         strings.TrimSpace(label),
		AccountID:     strings.TrimSpace(accountID),
		ScopeChannel:  ScopeChannelLocalMCP,
		AllowComputer: allowComputer,
		TokenHash:     sha256Hex(plain),
		CreatedAt:     now,
	}
	s.state.Tokens[tokenID] = rec
	if err := s.persistLocked(); err != nil {
		s.state.Tokens = prev
		return "", PublicTokenRecord{}, err
	}
	return plain, rec.public(), nil
}

// ActiveLocalToken returns the newest non-revoked, non-expired local_mcp token
// metadata (never plaintext), if one exists.
func (s *TokenStore) ActiveLocalToken() (PublicTokenRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var best PublicTokenRecord
	found := false
	for _, rec := range s.state.Tokens {
		if rec.ScopeChannel != ScopeChannelLocalMCP {
			continue
		}
		if rec.RevokedAt != nil {
			continue
		}
		if rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
			continue
		}
		if !found || rec.CreatedAt.After(best.CreatedAt) {
			best = rec.public()
			found = true
		}
	}
	return best, found
}

// VerifyToken validates a raw cbk_... secret using constant-time hash comparison.
func (s *TokenStore) VerifyToken(raw string) (*TokenRecord, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "cbk_") || len(raw) < 16 {
		return nil, false
	}
	gotHash := []byte(sha256Hex(raw))
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()
	var matched *TokenRecord
	for _, rec := range s.state.Tokens {
		if subtle.ConstantTimeCompare(gotHash, []byte(rec.TokenHash)) == 1 {
			cp := rec
			matched = &cp
		}
	}
	if matched == nil {
		return nil, false
	}
	if matched.RevokedAt != nil {
		return nil, false
	}
	if matched.ExpiresAt != nil && now.After(*matched.ExpiresAt) {
		return nil, false
	}
	if matched.ScopeChannel == ScopeChannelLocalMCP && !s.allowLocalMCP {
		return nil, false
	}
	return matched, true
}

// RevokeToken marks a token revoked and persists the change atomically.
func (s *TokenStore) RevokeToken(tokenID string) error {
	tokenID = strings.TrimSpace(tokenID)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.state.Tokens[tokenID]
	if !ok {
		return fmt.Errorf("token %q not found", tokenID)
	}
	if rec.RevokedAt != nil {
		return nil
	}
	old := rec
	now := s.now()
	rec.RevokedAt = &now
	s.state.Tokens[tokenID] = rec
	if err := s.persistLocked(); err != nil {
		s.state.Tokens[tokenID] = old
		return err
	}
	return nil
}

// ListTokens returns all token records (hashes omitted) sorted by creation time.
func (s *TokenStore) ListTokens() []PublicTokenRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PublicTokenRecord, 0, len(s.state.Tokens))
	for _, rec := range s.state.Tokens {
		out = append(out, rec.public())
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].TokenID < out[j].TokenID
	})
	return out
}

// ActiveRemoteTokenCount reports how many non-revoked, non-expired remote_ai
// tokens currently exist.
func (s *TokenStore) ActiveRemoteTokenCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	n := 0
	for _, rec := range s.state.Tokens {
		if rec.ScopeChannel != ScopeChannelRemoteAI {
			continue
		}
		if rec.RevokedAt != nil {
			continue
		}
		if rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
			continue
		}
		n++
	}
	return n
}

// ActiveCount reports how many non-revoked, non-expired tokens exist.
func (s *TokenStore) ActiveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	n := 0
	for _, rec := range s.state.Tokens {
		if rec.RevokedAt != nil {
			continue
		}
		if rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
			continue
		}
		n++
	}
	return n
}

func (s *TokenStore) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if dir := filepath.Dir(s.path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func randomPrefixedSecret(prefix string, rawBytes int) (string, error) {
	b := make([]byte, rawBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func sha256Hex(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

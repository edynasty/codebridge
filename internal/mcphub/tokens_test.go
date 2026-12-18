package mcphub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTokenStoreCreateVerifyRevokeAndNoPlaintextOnDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	store, err := OpenTokenStore(path, true)
	if err != nil {
		t.Fatalf("OpenTokenStore: %v", err)
	}

	plain, pub, err := store.CreateToken(CreateTokenRequest{
		Label:         "muse-remote",
		AccountID:     "alice",
		ScopeChannel:  ScopeChannelRemoteAI,
		AllowComputer: true,
		AllowedHosts:  []string{"macbook-pro"},
	})
	if err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	if !strings.HasPrefix(plain, "cbk_") {
		t.Fatalf("token %q missing cbk_ prefix", plain)
	}
	if pub.TokenID == "" || pub.AccountID != "alice" || pub.ScopeChannel != ScopeChannelRemoteAI || !pub.AllowComputer {
		t.Fatalf("unexpected public record: %+v", pub)
	}

	// Plaintext token must NEVER appear on disk; file must be 0600.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), plain) {
		t.Fatal("plaintext bearer token leaked onto disk")
	}

	// Reload from disk and verify.
	reloaded, err := OpenTokenStore(path, true)
	if err != nil {
		t.Fatalf("reload OpenTokenStore: %v", err)
	}
	rec, ok := reloaded.VerifyToken(plain)
	if !ok || rec.TokenID != pub.TokenID || rec.AccountID != "alice" {
		t.Fatalf("VerifyToken after reload = (%+v, %v)", rec, ok)
	}
	if !rec.AllowsHost("macbook-pro") || rec.AllowsHost("win-box") {
		t.Fatalf("AllowedHosts enforcement failed for %+v", rec)
	}
	if got := reloaded.ActiveRemoteTokenCount(); got != 1 {
		t.Fatalf("ActiveRemoteTokenCount before revoke = %d, want 1", got)
	}

	// Revocation immediately invalidates the token.
	if err := reloaded.RevokeToken(pub.TokenID); err != nil {
		t.Fatalf("RevokeToken: %v", err)
	}
	if _, ok := reloaded.VerifyToken(plain); ok {
		t.Fatal("revoked token must fail verification")
	}
	if got := reloaded.ActiveRemoteTokenCount(); got != 0 {
		t.Fatalf("ActiveRemoteTokenCount after revoke = %d, want 0", got)
	}

	// Expired tokens must fail verification.
	past := time.Now().Add(-time.Minute)
	expPlain, _, err := reloaded.CreateToken(CreateTokenRequest{
		Label:        "expired",
		AccountID:    "alice",
		ScopeChannel: ScopeChannelRemoteAI,
		ExpiresAt:    &past,
	})
	if err != nil {
		t.Fatalf("CreateToken expired: %v", err)
	}
	if _, ok := reloaded.VerifyToken(expPlain); ok {
		t.Fatal("expired token must fail verification")
	}
	if got := reloaded.ActiveRemoteTokenCount(); got != 0 {
		t.Fatalf("ActiveRemoteTokenCount with only expired remote token = %d, want 0", got)
	}
}

func TestTokenStoreLocalMCPForbiddenInSplitMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")

	// Embedded mode allows local_mcp tokens.
	emb, err := OpenTokenStore(path, true)
	if err != nil {
		t.Fatalf("OpenTokenStore embedded: %v", err)
	}
	localPlain, _, err := emb.CreateToken(CreateTokenRequest{
		Label:        "embedded-local",
		AccountID:    "default",
		ScopeChannel: ScopeChannelLocalMCP,
	})
	if err != nil {
		t.Fatalf("CreateToken local_mcp in embedded mode: %v", err)
	}
	if _, ok := emb.VerifyToken(localPlain); !ok {
		t.Fatal("embedded mode should verify local_mcp token")
	}
	if got := emb.ActiveRemoteTokenCount(); got != 0 {
		t.Fatalf("ActiveRemoteTokenCount with only local_mcp token = %d, want 0", got)
	}

	// Split mode refuses creating AND refuses verifying local_mcp tokens.
	split, err := OpenTokenStore(path, false)
	if err != nil {
		t.Fatalf("OpenTokenStore split: %v", err)
	}
	if _, _, err := split.CreateToken(CreateTokenRequest{
		Label:        "bad-local",
		AccountID:    "default",
		ScopeChannel: ScopeChannelLocalMCP,
	}); err == nil {
		t.Fatal("split mode must refuse creating local_mcp token")
	}
	if _, ok := split.VerifyToken(localPlain); ok {
		t.Fatal("split mode must refuse verifying persisted local_mcp token")
	}
}

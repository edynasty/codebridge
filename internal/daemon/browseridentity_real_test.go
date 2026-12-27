//go:build darwin

package daemon

import "testing"

// Uses an operator-supplied, independently signed qualified bundle. No launch,
// TCC grant, Keychain access, or signature-verification seam is involved.
func TestFixtureQualifiedBrowserSignature(t *testing.T) {
	binary := fixtureBinary(t)
	cfg := DefaultConfig()
	cfg.ApplyEnv()
	if cfg.BrowserTeamID == "" {
		cfg.BrowserTeamID = "HXAV5ALQQG"
	}
	q := (&Daemon{cfg: cfg}).qualifiedBrowserIdentity()
	if err := verifyBrowserCodeSigning(binary, q); err != nil {
		t.Fatal(err)
	}
	q.TeamID = "NOTTHEOWNER"
	if err := verifyBrowserCodeSigning(binary, q); err == nil {
		t.Fatal("a different signing team satisfied the qualified requirement")
	}
	q = (&Daemon{cfg: cfg}).qualifiedBrowserIdentity()
	q.Identifier = "com.codebridge.unrelated"
	if err := verifyBrowserCodeSigning(binary, q); err == nil {
		t.Fatal("a different bundle identifier satisfied the qualified requirement")
	}
}

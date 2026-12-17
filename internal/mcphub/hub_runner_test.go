package mcphub

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestStartSplitHubAndCLICommands(t *testing.T) {
	stateDir := t.TempDir()

	// Reject non-loopback without TLS/proxy/insecure-lan.
	if _, err := StartSplitHub(ServeConfig{
		ListenAddr: "0.0.0.0:8090",
		StateDir:   stateDir,
	}); err == nil {
		t.Fatal("expected StartSplitHub to refuse unprotected 0.0.0.0 listen")
	}
	// Reject non-loopback admin listener.
	if _, err := StartSplitHub(ServeConfig{
		ListenAddr:      "127.0.0.1:0",
		AdminListenAddr: "0.0.0.0:8091",
		StateDir:        stateDir,
	}); err == nil {
		t.Fatal("expected StartSplitHub to refuse non-loopback admin listener")
	}

	hub, err := StartSplitHub(ServeConfig{
		ListenAddr:      "127.0.0.1:0",
		AdminListenAddr: "127.0.0.1:0",
		StateDir:        stateDir,
		HubName:         "CLI Test Hub",
		Version:         "v-test",
	})
	if err != nil {
		t.Fatalf("StartSplitHub: %v", err)
	}
	defer hub.Close(context.Background())

	runCLI := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errBuf bytes.Buffer
		code := RunCLIWithIO(context.Background(), args, "v-test", &out, &errBuf)
		return code, out.String(), errBuf.String()
	}

	// CLI automatically discovers running hub via <state-dir>/admin-url and admin-token!
	code, out, errOut := runCLI("enroll", "create", "-state-dir", stateDir, "-account", "default")
	if code != 0 {
		t.Fatalf("enroll create failed (code=%d): %s", code, errOut)
	}
	var enr struct {
		EnrollmentCode string `json:"enrollment_code"`
		HubID          string `json:"hub_id"`
	}
	if err := json.Unmarshal([]byte(out), &enr); err != nil {
		t.Fatalf("decode enroll output: %v (%s)", err, out)
	}
	if !strings.HasPrefix(enr.EnrollmentCode, "enr_") || enr.HubID != hub.HubID {
		t.Fatalf("unexpected enroll output: %+v", enr)
	}

	code, out, errOut = runCLI("tokens", "create", "-state-dir", stateDir, "-label", "gemini")
	if code != 0 {
		t.Fatalf("tokens create failed (code=%d): %s", code, errOut)
	}
	var tok struct {
		Token  string            `json:"token"`
		Record PublicTokenRecord `json:"record"`
	}
	if err := json.Unmarshal([]byte(out), &tok); err != nil {
		t.Fatalf("decode token output: %v (%s)", err, out)
	}
	if !strings.HasPrefix(tok.Token, "cbk_") {
		t.Fatalf("unexpected token output: %+v", tok)
	}

	// Verify the running Hub's in-memory TokenStore IMMEDIATELY recognizes the CLI-created token!
	if rec, ok := hub.Tokens.VerifyToken(tok.Token); !ok || rec.TokenID != tok.Record.TokenID {
		t.Fatalf("running hub did not verify CLI-created token")
	}

	// Doctor shows live status="ok" and active_tokens=1.
	code, out, errOut = runCLI("doctor", "-state-dir", stateDir)
	if code != 0 {
		t.Fatalf("doctor failed (code=%d): %s", code, errOut)
	}
	var doc DoctorReport
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("decode doctor: %v", err)
	}
	if doc.Status != "ok" || doc.ActiveTokens != 1 || doc.HubID != hub.HubID {
		t.Fatalf("unexpected doctor: %+v", doc)
	}

	// Revoke token via CLI and confirm immediate in-memory revocation.
	code, _, errOut = runCLI("tokens", "revoke", "-state-dir", stateDir, "-id", tok.Record.TokenID)
	if code != 0 {
		t.Fatalf("tokens revoke failed (code=%d): %s", code, errOut)
	}
	if _, ok := hub.Tokens.VerifyToken(tok.Token); ok {
		t.Fatal("revoked token still verified in running hub")
	}
}

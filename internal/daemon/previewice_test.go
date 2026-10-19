package daemon

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func writePreviewICEFixture(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ice.json")
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPreviewICEConfigPrivateStrictAndRedactedFromContent(t *testing.T) {
	path := writePreviewICEFixture(t, `{"iceServers":[{"urls":["stun:stun.example:3478"]},{"urls":["turn:turn.example:3478?transport=tcp"],"username":"u","credential":"secret"}],"iceTransportPolicy":"relay"}`, 0o600)
	cfg, err := loadPreviewICEConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Policy != webrtc.ICETransportPolicyRelay || len(cfg.Servers) != 2 {
		t.Fatalf("config = %+v", cfg)
	}
	widget := cfg.widget()
	if widget["iceTransportPolicy"] != "relay" || len(widget["iceServers"].([]map[string]any)) != 2 {
		t.Fatalf("widget = %+v", widget)
	}
}
func TestPreviewICEConfigMintsPerViewerTURNRESTCredential(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	path := writePreviewICEFixture(t, `{"turnRest":[{"urls":["turn:turn.example:3478?transport=udp","turn:turn.example:3478?transport=tcp"],"sharedSecret":"`+secret+`","ttlSeconds":300,"usernamePrefix":"viewer"}],"iceTransportPolicy":"relay"}`, 0o600)
	cfg, err := loadPreviewICEConfig(path)
	if err != nil || len(cfg.TURNREST) != 1 || len(cfg.Servers) != 0 {
		t.Fatalf("config = %+v err=%v", cfg, err)
	}
	minted, err := cfg.mint(time.Unix(1_700_000_000, 0))
	if err != nil || len(minted.Servers) != 1 || len(minted.TURNREST) != 0 {
		t.Fatalf("minted = %+v err=%v", minted, err)
	}
	server := minted.Servers[0]
	if !strings.HasPrefix(server.Username, "1700000300:viewer-") {
		t.Fatalf("username = %q", server.Username)
	}
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(server.Username))
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if server.Credential != want || server.CredentialType != webrtc.ICECredentialTypePassword {
		t.Fatalf("credential mismatch: %+v", server)
	}
	widget, err := json.Marshal(minted.widget())
	if err != nil || strings.Contains(string(widget), secret) || !strings.Contains(string(widget), want) {
		t.Fatalf("widget credential boundary = %s err=%v", widget, err)
	}
}

func TestPreviewICEConfigRejectsUnsafeFilesAndShapes(t *testing.T) {
	for name, fixture := range map[string]struct {
		body string
		mode os.FileMode
	}{
		"world readable":      {`{"iceServers":[],"iceTransportPolicy":"all"}`, 0o644},
		"unknown field":       {`{"iceServers":[],"iceTransportPolicy":"all","extra":true}`, 0o600},
		"relay without turn":  {`{"iceServers":[{"urls":["stun:stun.example:3478"]}],"iceTransportPolicy":"relay"}`, 0o600},
		"turn without secret": {`{"iceServers":[{"urls":["turn:turn.example:3478"]}],"iceTransportPolicy":"all"}`, 0o600},
		"REST short secret":   {`{"turnRest":[{"urls":["turn:turn.example:3478"],"sharedSecret":"short"}],"iceTransportPolicy":"relay"}`, 0o600},
		"REST excessive TTL":  {`{"turnRest":[{"urls":["turn:turn.example:3478"],"sharedSecret":"0123456789abcdef","ttlSeconds":601}],"iceTransportPolicy":"relay"}`, 0o600},
	} {
		t.Run(name, func(t *testing.T) {
			path := writePreviewICEFixture(t, fixture.body, fixture.mode)
			if _, err := loadPreviewICEConfig(path); err == nil {
				t.Fatal("unsafe ICE config admitted")
			}
		})
	}
}

func TestPreviewICEConfigDefaultIsHostOnly(t *testing.T) {
	cfg, err := loadPreviewICEConfig("")
	if err != nil || cfg.Policy != webrtc.ICETransportPolicyAll || len(cfg.Servers) != 0 || len(cfg.TURNREST) != 0 {
		t.Fatalf("default = %+v err=%v", cfg, err)
	}
}

package daemon

import (
	"os"
	"path/filepath"
	"testing"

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

func TestPreviewICEConfigRejectsUnsafeFilesAndShapes(t *testing.T) {
	for name, fixture := range map[string]struct {
		body string
		mode os.FileMode
	}{
		"world readable":      {`{"iceServers":[],"iceTransportPolicy":"all"}`, 0o644},
		"unknown field":       {`{"iceServers":[],"iceTransportPolicy":"all","extra":true}`, 0o600},
		"relay without turn":  {`{"iceServers":[{"urls":["stun:stun.example:3478"]}],"iceTransportPolicy":"relay"}`, 0o600},
		"turn without secret": {`{"iceServers":[{"urls":["turn:turn.example:3478"]}],"iceTransportPolicy":"all"}`, 0o600},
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
	if err != nil || cfg.Policy != webrtc.ICETransportPolicyAll || len(cfg.Servers) != 0 {
		t.Fatalf("default = %+v err=%v", cfg, err)
	}
}

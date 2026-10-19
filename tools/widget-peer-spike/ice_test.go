package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/pion/webrtc/v4"
)

func TestPrivateICEConfigAndRelayPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ice.json")
	// Synthetic configuration values test routing and confidentiality, not TURN authentication.
	content := `{"iceServers":[{"urls":["turn:127.0.0.1:3478"],"username":"synthetic-user","credential":"synthetic-secret"}],"iceTransportPolicy":"relay"}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadICEConfig(path)
	if err != nil {
		t.Fatal("valid private configuration rejected")
	}
	native := cfg.native()
	if native.ICETransportPolicy != webrtc.ICETransportPolicyRelay || len(native.ICEServers) != 1 || native.ICEServers[0].Credential != "synthetic-secret" {
		t.Fatal("relay configuration not preserved")
	}
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = loadICEConfig(path); err == nil {
		t.Fatal("publicly readable credentials accepted")
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"iceServers":[],"iceTransportPolicy":"relay"}`,
		`{"iceServers":[{"urls":["turn:127.0.0.1:3478"]}],"iceTransportPolicy":"relay"}`,
		`{"iceServers":[{"urls":["https://localhost/"]}],"iceTransportPolicy":"all"}`,
		`{"iceServers":[],"iceTransportPolicy":"invalid"}`,
		content + `{}`,
	} {
		if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = loadICEConfig(path); err == nil {
			t.Fatal("unsafe/incomplete configuration accepted")
		}
	}
}

func TestPrivateICEConfigRejectsUnknownServerFields(t *testing.T) {
	for _, content := range []string{
		`{"iceServers":[{"urls":["stun:127.0.0.1:3478"],"unexpected":"synthetic-private-value"}]}`,
		`{"iceServers":[{"urls":["stun:127.0.0.1:3478"],"Username":"synthetic-private-value"}]}`,
		`{"iceServers":[{"urls":["turn:127.0.0.1:3478"],"username":"synthetic-user","credential":"synthetic-secret","credentialType":"password","credentialTypo":"synthetic-private-value"}],"iceTransportPolicy":"relay"}`,
	} {
		path := filepath.Join(t.TempDir(), "ice.json")
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal("synthetic configuration creation failed")
		}
		if _, err := loadICEConfig(path); err == nil {
			t.Fatal("unknown ICE server field accepted")
		} else if strings.Contains(err.Error(), "synthetic-") {
			t.Fatal("configuration rejection exposed private values")
		}
	}
}

func TestPrivateICEConfigSizeLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ice.json")
	content := `{"iceServers":[],"iceTransportPolicy":"all"}`
	content += strings.Repeat(" ", maxICEConfigBytes-len(content))
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal("synthetic configuration creation failed")
	}
	if _, err := loadICEConfig(path); err != nil {
		t.Fatal("configuration at size limit rejected")
	}
	if err := os.WriteFile(path, []byte(content+" "), 0600); err != nil {
		t.Fatal("synthetic configuration growth failed")
	}
	if _, err := loadICEConfig(path); err == nil {
		t.Fatal("oversized configuration accepted")
	}
}

func TestPrivateICEConfigRejectsChangesAfterInspection(t *testing.T) {
	for _, change := range []string{"replacement", "symlink", "permissions", "growth"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "ice.json")
			content := []byte(`{"iceServers":[],"iceTransportPolicy":"all"}`)
			if err := os.WriteFile(path, content, 0600); err != nil {
				t.Fatal("synthetic configuration creation failed")
			}
			inspected, err := os.Lstat(path)
			if err != nil {
				t.Fatal("synthetic configuration inspection failed")
			}
			switch change {
			case "replacement", "symlink":
				replacement := filepath.Join(dir, "replacement.json")
				if err := os.WriteFile(replacement, content, 0600); err != nil {
					t.Fatal("synthetic replacement creation failed")
				}
				if change == "symlink" {
					link := filepath.Join(dir, "replacement-link")
					if err := os.Symlink(replacement, link); err != nil {
						t.Fatal("synthetic symlink creation failed")
					}
					replacement = link
				}
				if err := os.Rename(replacement, path); err != nil {
					t.Fatal("synthetic configuration replacement failed")
				}
			case "permissions":
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal("synthetic permission change failed")
				}
			case "growth":
				content = append(content, []byte(strings.Repeat(" ", maxICEConfigBytes+1))...)
				if err := os.WriteFile(path, content, 0600); err != nil {
					t.Fatal("synthetic configuration growth failed")
				}
			}
			// Split at the real Lstat/open boundary to reproduce the race without
			// scheduler timing, hooks, or access to any non-test private file.
			if _, err := readPrivateICEConfig(path, inspected); err == nil {
				t.Fatal("configuration changed after inspection accepted")
			}
		})
	}
}

func TestCandidateTypeSummaryExcludesAddresses(t *testing.T) {
	// Host names, IPs and unknown extension fields must never become report keys/values.
	summary := candidateTypes("a=candidate:1 1 udp 123 192.0.2.1 1234 typ host\r\na=candidate:2 1 udp 123 198.51.100.1 4567 typ srflx raddr 192.0.2.1 rport 1234\r\na=candidate:3 1 udp 123 203.0.113.1 4567 typ relay\r\na=candidate:4 1 udp 123 private.invalid 999 typ unknown\r\n")
	if summary["host"] != 1 || summary["srflx"] != 1 || summary["relay"] != 1 || summary["prflx"] != 0 || len(summary) != 4 {
		t.Fatal("candidate type evidence incorrect")
	}
	data, _ := json.Marshal(summary)
	if string(data) != `{"host":1,"prflx":0,"relay":1,"srflx":1}` {
		t.Fatal("candidate metadata escaped type-only summary")
	}
}

func TestICECredentialsRemainPrivateAcrossMCP(t *testing.T) {
	b := &broker{sessions: map[string]*session{}, ttl: time.Minute, ice: iceConfig{
		Policy: "relay", Servers: []webrtc.ICEServer{{URLs: []string{"turn:relay.example.invalid:3478"}, Username: "synthetic-private-user", Credential: "synthetic-private-credential"}},
	}}
	defer b.closeAll()
	server := mcp.NewServer(&mcp.Implementation{Name: "private-ice-test", Version: "test"}, nil)
	b.register(server)
	host := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer host.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "private-ice-consumer", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: host.URL}, nil)
	if err != nil {
		t.Fatal("MCP connection failed")
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "phase2_peer_probe", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatal("bootstrap failed")
	}
	public, err := json.Marshal(struct {
		Content           any
		StructuredContent any
	}{result.Content, result.StructuredContent})
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"synthetic-private-user", "synthetic-private-credential", "relay.example.invalid", "peer_capability"} {
		if strings.Contains(string(public), forbidden) {
			t.Fatal("private ICE/capability leaked into model-visible output")
		}
	}
	hidden, err := json.Marshal(result.Meta["peer_ice"])
	if err != nil || !strings.Contains(string(hidden), "synthetic-private-credential") {
		t.Fatal("private Widget ICE configuration unavailable")
	}
}

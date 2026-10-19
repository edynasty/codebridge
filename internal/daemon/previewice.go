package daemon

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // TURN REST credentials are defined with HMAC-SHA1 by coturn.
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pion/webrtc/v4"
)

const previewICEConfigMaxBytes = 64 << 10

// previewICEConfig is operator configuration, never model input. Long-lived
// TURN REST secrets remain in this process; each preview gets a short-lived
// HMAC credential delivered only in preview_view result _meta.
type previewICEConfig struct {
	Servers  []webrtc.ICEServer
	TURNREST []previewTURNRESTServer
	Policy   webrtc.ICETransportPolicy
}

type previewTURNRESTServer struct {
	URLs           []string
	SharedSecret   string
	TTL            time.Duration
	UsernamePrefix string
}

type previewTURNRESTWire struct {
	URLs           []string `json:"urls"`
	SharedSecret   string   `json:"sharedSecret"`
	TTLSeconds     int      `json:"ttlSeconds,omitempty"`
	UsernamePrefix string   `json:"usernamePrefix,omitempty"`
}

func defaultPreviewICEConfig() previewICEConfig {
	return previewICEConfig{Servers: []webrtc.ICEServer{}, TURNREST: []previewTURNRESTServer{}, Policy: webrtc.ICETransportPolicyAll}
}

func readPrivatePreviewICEConfig(path string, expected os.FileInfo) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("private preview ICE configuration unavailable")
	}
	file := os.NewFile(uintptr(fd), "private preview ICE configuration")
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !os.SameFile(expected, info) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > previewICEConfigMaxBytes {
		return nil, errors.New("private preview ICE configuration rejected")
	}
	data, err := io.ReadAll(io.LimitReader(file, previewICEConfigMaxBytes+1))
	if err != nil || len(data) > previewICEConfigMaxBytes {
		return nil, errors.New("private preview ICE configuration rejected")
	}
	return data, nil
}

func loadPreviewICEConfig(path string) (previewICEConfig, error) {
	cfg := defaultPreviewICEConfig()
	if path == "" {
		return cfg, nil
	}
	if !filepath.IsAbs(path) {
		return previewICEConfig{}, errors.New("preview ICE configuration path must be absolute")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > previewICEConfigMaxBytes {
		return previewICEConfig{}, errors.New("private preview ICE configuration rejected")
	}
	data, err := readPrivatePreviewICEConfig(path, info)
	if err != nil {
		return previewICEConfig{}, err
	}
	wire := struct {
		Servers  []json.RawMessage     `json:"iceServers"`
		TURNREST []previewTURNRESTWire `json:"turnRest,omitempty"`
		Policy   string                `json:"iceTransportPolicy"`
	}{Servers: []json.RawMessage{}, TURNREST: []previewTURNRESTWire{}, Policy: "all"}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&wire); err != nil {
		return previewICEConfig{}, errors.New("preview ICE configuration invalid")
	}
	var extra any
	if err = decoder.Decode(&extra); err != io.EOF {
		return previewICEConfig{}, errors.New("preview ICE configuration invalid")
	}
	if len(wire.Servers)+len(wire.TURNREST) > 8 {
		return previewICEConfig{}, errors.New("preview ICE server limit exceeded")
	}
	cfg.Servers = make([]webrtc.ICEServer, len(wire.Servers))
	for i, raw := range wire.Servers {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return previewICEConfig{}, errors.New("preview ICE configuration invalid")
		}
		for key := range fields {
			switch key {
			case "urls", "username", "credential", "credentialType":
			default:
				return previewICEConfig{}, errors.New("preview ICE configuration invalid")
			}
		}
		if json.Unmarshal(raw, &cfg.Servers[i]) != nil {
			return previewICEConfig{}, errors.New("preview ICE configuration invalid")
		}
	}
	for _, entry := range wire.TURNREST {
		ttl := entry.TTLSeconds
		if ttl == 0 {
			ttl = 300
		}
		if len(entry.URLs) == 0 || len(entry.URLs) > 8 || len(entry.SharedSecret) < 16 || len(entry.SharedSecret) > 4096 || ttl < 60 || ttl > 600 || !validTURNUsernamePrefix(entry.UsernamePrefix) {
			return previewICEConfig{}, errors.New("preview TURN REST configuration invalid")
		}
		for _, rawURL := range entry.URLs {
			if len(rawURL) == 0 || len(rawURL) > 2048 || (!strings.HasPrefix(rawURL, "turn:") && !strings.HasPrefix(rawURL, "turns:")) {
				return previewICEConfig{}, errors.New("preview TURN REST URL invalid")
			}
		}
		cfg.TURNREST = append(cfg.TURNREST, previewTURNRESTServer{
			URLs: append([]string(nil), entry.URLs...), SharedSecret: entry.SharedSecret,
			TTL: time.Duration(ttl) * time.Second, UsernamePrefix: entry.UsernamePrefix,
		})
	}
	switch wire.Policy {
	case "all", "":
		cfg.Policy = webrtc.ICETransportPolicyAll
	case "relay":
		cfg.Policy = webrtc.ICETransportPolicyRelay
	default:
		return previewICEConfig{}, errors.New("preview ICE policy invalid")
	}
	turn := false
	for _, server := range cfg.Servers {
		if len(server.URLs) == 0 || len(server.URLs) > 8 || len(server.Username) > 512 {
			return previewICEConfig{}, errors.New("preview ICE server invalid")
		}
		credential, _ := server.Credential.(string)
		if len(credential) > 2048 {
			return previewICEConfig{}, errors.New("preview ICE credential invalid")
		}
		for _, rawURL := range server.URLs {
			if len(rawURL) == 0 || len(rawURL) > 2048 {
				return previewICEConfig{}, errors.New("preview ICE server URL invalid")
			}
			switch {
			case strings.HasPrefix(rawURL, "stun:"), strings.HasPrefix(rawURL, "stuns:"):
			case strings.HasPrefix(rawURL, "turn:"), strings.HasPrefix(rawURL, "turns:"):
				if server.Username == "" || credential == "" {
					return previewICEConfig{}, errors.New("preview TURN credential required")
				}
				turn = true
			default:
				return previewICEConfig{}, errors.New("preview ICE server scheme invalid")
			}
		}
	}
	if cfg.Policy == webrtc.ICETransportPolicyRelay && !turn && len(cfg.TURNREST) == 0 {
		return previewICEConfig{}, errors.New("relay policy requires TURN")
	}
	return cfg, nil
}
func validTURNUsernamePrefix(prefix string) bool {
	if len(prefix) > 32 {
		return false
	}
	for _, c := range prefix {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func (c previewICEConfig) mint(now time.Time) (previewICEConfig, error) {
	minted := previewICEConfig{
		Servers: append([]webrtc.ICEServer(nil), c.Servers...),
		Policy:  c.Policy,
	}
	for _, server := range c.TURNREST {
		var random [8]byte
		if _, err := rand.Read(random[:]); err != nil {
			return previewICEConfig{}, errors.New("preview TURN credential mint failed")
		}
		suffix := hex.EncodeToString(random[:])
		if server.UsernamePrefix != "" {
			suffix = server.UsernamePrefix + "-" + suffix
		}
		username := strconv.FormatInt(now.Add(server.TTL).Unix(), 10) + ":" + suffix
		mac := hmac.New(sha1.New, []byte(server.SharedSecret))
		_, _ = mac.Write([]byte(username))
		credential := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		minted.Servers = append(minted.Servers, webrtc.ICEServer{
			URLs: append([]string(nil), server.URLs...), Username: username,
			Credential: credential, CredentialType: webrtc.ICECredentialTypePassword,
		})
	}
	return minted, nil
}

func (c previewICEConfig) native() webrtc.Configuration {
	return webrtc.Configuration{ICEServers: c.Servers, ICETransportPolicy: c.Policy}
}

func (c previewICEConfig) widget() map[string]any {
	servers := make([]map[string]any, 0, len(c.Servers))
	for _, server := range c.Servers {
		entry := map[string]any{"urls": append([]string(nil), server.URLs...)}
		if server.Username != "" {
			entry["username"] = server.Username
		}
		if credential, ok := server.Credential.(string); ok && credential != "" {
			entry["credential"] = credential
			entry["credentialType"] = "password"
		}
		servers = append(servers, entry)
	}
	policy := "all"
	if c.Policy == webrtc.ICETransportPolicyRelay {
		policy = "relay"
	}
	return map[string]any{"iceServers": servers, "iceTransportPolicy": policy}
}

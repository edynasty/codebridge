package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/pion/webrtc/v4"
)

// Operator-supplied acceptance configuration; never accepted as a model tool argument.
// TURN credentials travel only in private file/process memory and bootstrap _meta.
type iceConfig struct {
	Servers []webrtc.ICEServer `json:"iceServers"`
	Policy  string             `json:"iceTransportPolicy"`
}

const maxICEConfigBytes = 65536

// Pin reads to the inspected private regular file, not a replacement path.
func readPrivateICEConfig(path string, expected os.FileInfo) ([]byte, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("private ICE configuration unavailable")
	}
	file := os.NewFile(uintptr(fd), "private ICE configuration")
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !os.SameFile(expected, info) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxICEConfigBytes {
		return nil, errors.New("private ICE configuration rejected")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxICEConfigBytes+1))
	if err != nil || len(data) > maxICEConfigBytes {
		return nil, errors.New("private ICE configuration rejected")
	}
	return data, nil
}

func loadICEConfig(path string) (iceConfig, error) {
	cfg := iceConfig{Policy: "all", Servers: []webrtc.ICEServer{}}
	if path == "" {
		return cfg, nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxICEConfigBytes {
		return iceConfig{}, errors.New("private ICE configuration rejected")
	}
	data, err := readPrivateICEConfig(path, info)
	if err != nil {
		return iceConfig{}, err
	}
	// Pion's ICEServer.UnmarshalJSON bypasses DisallowUnknownFields. Decode the
	// envelope and check server keys separately before invoking that decoder.
	wire := struct {
		Servers []json.RawMessage `json:"iceServers"`
		Policy  string            `json:"iceTransportPolicy"`
	}{Servers: []json.RawMessage{}, Policy: cfg.Policy}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&wire); err != nil {
		return iceConfig{}, errors.New("ICE configuration invalid")
	}
	var extra any
	if err = decoder.Decode(&extra); err != io.EOF {
		return iceConfig{}, errors.New("ICE configuration invalid")
	}
	cfg.Policy = wire.Policy
	cfg.Servers = make([]webrtc.ICEServer, len(wire.Servers))
	for i, raw := range wire.Servers {
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(raw, &fields); err != nil {
			return iceConfig{}, errors.New("ICE configuration invalid")
		}
		for key := range fields {
			switch key {
			case "urls", "username", "credential", "credentialType":
			default:
				return iceConfig{}, errors.New("ICE configuration invalid")
			}
		}
		if err = json.Unmarshal(raw, &cfg.Servers[i]); err != nil {
			return iceConfig{}, errors.New("ICE configuration invalid")
		}
	}
	if cfg.Policy != "all" && cfg.Policy != "relay" {
		return iceConfig{}, errors.New("ICE policy invalid")
	}
	turn := false
	for _, server := range cfg.Servers {
		if len(server.URLs) == 0 {
			return iceConfig{}, errors.New("ICE server URL required")
		}
		for _, url := range server.URLs {
			switch {
			case strings.HasPrefix(url, "stun:"), strings.HasPrefix(url, "stuns:"):
			case strings.HasPrefix(url, "turn:"), strings.HasPrefix(url, "turns:"):
				credential, ok := server.Credential.(string)
				if server.Username == "" || !ok || credential == "" {
					return iceConfig{}, errors.New("TURN credential required")
				}
				turn = true
			default:
				return iceConfig{}, errors.New("ICE server scheme invalid")
			}
		}
	}
	if cfg.Policy == "relay" && !turn {
		return iceConfig{}, errors.New("relay policy requires TURN")
	}
	return cfg, nil
}
func (c iceConfig) native() webrtc.Configuration {
	policy := webrtc.ICETransportPolicyAll
	if c.Policy == "relay" {
		policy = webrtc.ICETransportPolicyRelay
	}
	return webrtc.Configuration{ICEServers: c.Servers, ICETransportPolicy: policy}
}

// Source SDP stays private; only fixed candidate type counters leave this boundary.
func candidateTypes(sdp string) map[string]int {
	counts := map[string]int{"host": 0, "srflx": 0, "prflx": 0, "relay": 0}
	for _, line := range strings.Split(sdp, "\n") {
		if !strings.HasPrefix(line, "a=candidate:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 8 && fields[6] == "typ" {
			if _, ok := counts[fields[7]]; ok {
				counts[fields[7]]++
			}
		}
	}
	return counts
}

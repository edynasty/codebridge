package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/pion/webrtc/v4"
)

// Operator-supplied acceptance configuration; never accepted as a model tool argument.
// TURN credentials travel only in private file/process memory and bootstrap _meta.
type iceConfig struct {
	Servers []webrtc.ICEServer `json:"iceServers"`
	Policy  string             `json:"iceTransportPolicy"`
}

func loadICEConfig(path string) (iceConfig, error) {
	cfg := iceConfig{Policy: "all", Servers: []webrtc.ICEServer{}}
	if path == "" {
		return cfg, nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return iceConfig{}, errors.New("private ICE configuration rejected")
	}
	file, err := os.Open(path)
	if err != nil {
		return iceConfig{}, errors.New("private ICE configuration unavailable")
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 65537))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&cfg); err != nil {
		return iceConfig{}, errors.New("ICE configuration invalid")
	}
	var extra any
	if err = decoder.Decode(&extra); err != io.EOF {
		return iceConfig{}, errors.New("ICE configuration invalid")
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

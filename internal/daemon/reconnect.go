package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Channel target identifiers accepted by hub.reconnect / ReconnectChannels.
const (
	ReconnectTargetAll        = "all"
	ReconnectTargetTunnel     = "tunnel"
	ReconnectTargetCloudflare = "cloudflare"
	ReconnectTargetHubLink    = "hub_link"
)

// ChannelsReconnectRequest selects which active outbound channels to reconnect.
// Empty Targets defaults to ["all"].
type ChannelsReconnectRequest struct {
	Targets []string `json:"targets,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// ChannelsReconnectResult reports what was reconnected or skipped along with
// fresh status snapshots for all three remote channels.
type ChannelsReconnectResult struct {
	Reason      string                 `json:"reason"`
	Reconnected []string               `json:"reconnected"`
	Skipped     []string               `json:"skipped"`
	Errors      map[string]string      `json:"errors,omitempty"`
	Tunnel      tunnelStatusResult     `json:"tunnel"`
	Cloudflare  CloudflareTunnelStatus `json:"cloudflare"`
	HubLink     HubLinkStatus          `json:"hub_link"`
}

func normalizeReconnectReason(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "manual"
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func normalizeReconnectTargets(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return []string{ReconnectTargetTunnel, ReconnectTargetCloudflare, ReconnectTargetHubLink}, nil
	}
	seen := make(map[string]bool, 3)
	out := make([]string, 0, 3)
	for _, item := range raw {
		t := strings.ToLower(strings.TrimSpace(item))
		if t == "" {
			continue
		}
		switch t {
		case ReconnectTargetAll:
			return []string{ReconnectTargetTunnel, ReconnectTargetCloudflare, ReconnectTargetHubLink}, nil
		case ReconnectTargetTunnel, ReconnectTargetCloudflare, ReconnectTargetHubLink:
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		default:
			return nil, fmt.Errorf("unknown reconnect target %q (want all, tunnel, cloudflare, or hub_link)", item)
		}
	}
	if len(out) == 0 {
		return []string{ReconnectTargetTunnel, ReconnectTargetCloudflare, ReconnectTargetHubLink}, nil
	}
	return out, nil
}

// ReconnectChannels cleanly reconnects the requested active outbound channels
// (OpenAI Secure MCP Tunnel, Cloudflare Tunnel, Universal Remote MCP Hub link)
// without restarting codebridged or interrupting local MCP / running tasks.
func (d *Daemon) ReconnectChannels(ctx context.Context, req ChannelsReconnectRequest) (ChannelsReconnectResult, error) {
	targets, err := normalizeReconnectTargets(req.Targets)
	if err != nil {
		return ChannelsReconnectResult{}, err
	}
	reason := normalizeReconnectReason(req.Reason)

	// Coalesce duplicate automatic reconnect waves (e.g., macOS NWPathMonitor
	// and Go netwatch firing seconds apart for the same Wi-Fi switch). Explicit
	// manual operator requests always execute immediately.
	if isAutomaticReconnectReason(reason) {
		now := time.Now()
		d.reconnectMu.Lock()
		if !d.lastAutoReconnectAt.IsZero() && now.Sub(d.lastAutoReconnectAt) < autoReconnectCoalesce {
			d.reconnectMu.Unlock()
			slices.Sort(targets)
			d.log.Info("channels automatic reconnect coalesced", "reason", reason)
			return ChannelsReconnectResult{
				Reason:      reason,
				Reconnected: []string{},
				Skipped:     targets,
				Tunnel:      d.tunnelStatus(),
				Cloudflare:  d.CloudflareTunnelStatus(),
				HubLink:     d.HubLinkStatus(),
			}, nil
		}
		d.lastAutoReconnectAt = now
		d.reconnectMu.Unlock()
	}

	var (
		mu          sync.Mutex
		reconnected = make([]string, 0, len(targets))
		skipped     = make([]string, 0, len(targets))
		errs        = make(map[string]string)
		wg          sync.WaitGroup
	)

	record := func(name string, didReconnect bool, rerr error) {
		mu.Lock()
		defer mu.Unlock()
		if rerr != nil {
			errs[name] = rerr.Error()
			return
		}
		if didReconnect {
			reconnected = append(reconnected, name)
		} else {
			skipped = append(skipped, name)
		}
	}

	for _, target := range targets {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			switch name {
			case ReconnectTargetTunnel:
				_, ok, rerr := d.ReconnectTunnel(reason)
				record(name, ok, rerr)
			case ReconnectTargetCloudflare:
				_, ok, rerr := d.ReconnectCloudflareTunnel(ctx, reason)
				record(name, ok, rerr)
			case ReconnectTargetHubLink:
				_, ok, rerr := d.ReconnectHubLink(ctx, reason)
				record(name, ok, rerr)
			}
		}(target)
	}
	wg.Wait()

	slices.Sort(reconnected)
	slices.Sort(skipped)

	res := ChannelsReconnectResult{
		Reason:      reason,
		Reconnected: reconnected,
		Skipped:     skipped,
		Tunnel:      d.tunnelStatus(),
		Cloudflare:  d.CloudflareTunnelStatus(),
		HubLink:     d.HubLinkStatus(),
	}
	if len(errs) > 0 {
		res.Errors = errs
	}
	d.log.Info("channels reconnect completed",
		"reason", reason,
		"reconnected", strings.Join(reconnected, ","),
		"skipped", strings.Join(skipped, ","),
		"error_count", len(errs))
	return res, nil
}

func isAutomaticReconnectReason(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "network_change", "wake", "auto":
		return true
	default:
		return false
	}
}

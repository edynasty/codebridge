package daemon

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"
)

const (
	netWatchPollInterval  = 3 * time.Second
	netWatchDebounce      = 2 * time.Second
	netWatchCooldown      = 10 * time.Second
	netWatchWakeThreshold = 15 * time.Second
	autoReconnectCoalesce = 8 * time.Second
)

// activeNetworkFingerprint returns a deterministic, non-secret summary of
// currently active non-loopback interfaces and their non-link-local unicast
// addresses. An empty string means no routable network interface is up.
func activeNetworkFingerprint() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	entries := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil || len(addrs) == 0 {
			continue
		}
		ips := make([]string, 0, len(addrs))
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
				continue
			}
			ips = append(ips, ip.String())
		}
		if len(ips) == 0 {
			continue
		}
		slices.Sort(ips)
		entries = append(entries, iface.Name+"="+strings.Join(ips, ","))
	}
	if len(entries) == 0 {
		return ""
	}
	slices.Sort(entries)
	return strings.Join(entries, ";")
}

// networkChangeDetector is a pure, deterministic state machine that observes
// interface fingerprints and wall-clock jumps (sleep/wake) and decides when
// to trigger an automatic channel reconnect.
type networkChangeDetector struct {
	debounce      time.Duration
	cooldown      time.Duration
	wakeThreshold time.Duration

	initialized   bool
	settledFP     string
	offline       bool
	pendingFP     string
	pendingReason string
	pendingSince  time.Time
	lastTriggered time.Time
	lastWallTime  time.Time
}

func newNetworkChangeDetector(debounce, cooldown, wakeThreshold time.Duration) *networkChangeDetector {
	if debounce <= 0 {
		debounce = netWatchDebounce
	}
	if cooldown <= 0 {
		cooldown = netWatchCooldown
	}
	if wakeThreshold <= 0 {
		wakeThreshold = netWatchWakeThreshold
	}
	return &networkChangeDetector{
		debounce:      debounce,
		cooldown:      cooldown,
		wakeThreshold: wakeThreshold,
	}
}

// Observe advances the detector with the current network fingerprint and clock
// reading (use wallTime with monotonic stripped via time.Unix(0, now.UnixNano())
// so sleep jumps are visible). Returns (reason, true) when a reconnect should fire.
func (w *networkChangeDetector) Observe(fp string, wallNow time.Time) (string, bool) {
	if !w.initialized {
		w.initialized = true
		w.settledFP = fp
		w.offline = fp == ""
		w.lastWallTime = wallNow
		return "", false
	}

	wokeFromSleep := false
	if !w.lastWallTime.IsZero() && wallNow.Sub(w.lastWallTime) >= w.wakeThreshold {
		wokeFromSleep = true
	}
	w.lastWallTime = wallNow

	if fp == "" {
		w.offline = true
		w.settledFP = ""
		w.pendingFP = ""
		w.pendingReason = ""
		w.pendingSince = time.Time{}
		return "", false
	}

	// Detect new pending trigger when coming back online, switching network/IP,
	// or waking from system sleep.
	if w.offline {
		w.offline = false
		w.pendingFP = fp
		w.pendingReason = "network_change"
		w.pendingSince = wallNow
	} else if wokeFromSleep {
		w.pendingFP = fp
		w.pendingReason = "wake"
		w.pendingSince = wallNow
	} else if fp != w.settledFP {
		if fp != w.pendingFP {
			w.pendingFP = fp
			w.pendingReason = "network_change"
			w.pendingSince = wallNow
		}
	} else if w.pendingReason != "wake" {
		// Fingerprint reverted to settled baseline before debounce expired.
		w.pendingFP = ""
		w.pendingReason = ""
		w.pendingSince = time.Time{}
	}

	if w.pendingReason == "" {
		return "", false
	}
	if wallNow.Sub(w.pendingSince) < w.debounce {
		return "", false
	}
	if !w.lastTriggered.IsZero() && wallNow.Sub(w.lastTriggered) < w.cooldown {
		return "", false
	}

	reason := w.pendingReason
	w.settledFP = fp
	w.pendingFP = ""
	w.pendingReason = ""
	w.pendingSince = time.Time{}
	w.lastTriggered = wallNow
	return reason, true
}

func (d *Daemon) startNetworkWatcher(ctx context.Context) {
	if d.disableNetWatchForTests {
		return
	}
	detector := newNetworkChangeDetector(netWatchDebounce, netWatchCooldown, netWatchWakeThreshold)
	wallNow := func() time.Time {
		// Strip monotonic clock so system sleep duration is measured in wall time.
		return time.Unix(0, time.Now().UnixNano())
	}
	detector.Observe(activeNetworkFingerprint(), wallNow())

	go func() {
		ticker := time.NewTicker(netWatchPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				reason, shouldReconnect := detector.Observe(activeNetworkFingerprint(), wallNow())
				if !shouldReconnect {
					continue
				}
				if !d.hasAnyActiveRemoteChannel() {
					continue
				}
				d.log.Info("network change detected; reconnecting remote channels", "reason", reason)
				_, _ = d.ReconnectChannels(ctx, ChannelsReconnectRequest{
					Targets: []string{ReconnectTargetAll},
					Reason:  reason,
				})
			}
		}
	}()
}

func (d *Daemon) hasAnyActiveRemoteChannel() bool {
	if th := d.tunnelHealth(); th.Configured {
		return true
	}
	if cf := d.CloudflareTunnelStatus(); cf.Enabled {
		return true
	}
	if hub := d.HubLinkStatus(); hub.Configured {
		return true
	}
	return false
}

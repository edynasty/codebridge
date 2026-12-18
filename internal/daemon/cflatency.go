package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	cfLatencyDefaultSamples = 3
	cfLatencyMaxSamples     = 5
	cfLatencyLocalTimeout   = 3 * time.Second
	cfLatencyPublicTimeout  = 8 * time.Second
)

// CloudflareLatencyProbeRequest is the wire payload for hub.cloudflare_probe.
type CloudflareLatencyProbeRequest struct {
	PublicURL string `json:"public_url,omitempty"`
	ProxyURL  string `json:"proxy_url,omitempty"`
	Samples   int    `json:"samples,omitempty"`
}

// CloudflareLatencyProbeResult reports local origin and public Cloudflare Tunnel
// latency metrics so operators can compare Direct / HTTP2 / IPv4 / Proxy routes.
type CloudflareLatencyProbeResult struct {
	OK              bool     `json:"ok"`
	CheckedAt       string   `json:"checked_at"`
	LocalURL        string   `json:"local_url,omitempty"`
	LocalOK         bool     `json:"local_ok"`
	LocalStatus     int      `json:"local_status,omitempty"`
	LocalMS         int64    `json:"local_ms,omitempty"`
	LocalError      string   `json:"local_error,omitempty"`
	PublicURL       string   `json:"public_url,omitempty"`
	PublicOK        bool     `json:"public_ok"`
	PublicStatus    int      `json:"public_status,omitempty"`
	PublicColdMS    int64    `json:"public_cold_ms,omitempty"`
	PublicWarmMS    int64    `json:"public_warm_ms,omitempty"`
	PublicMinMS     int64    `json:"public_min_ms,omitempty"`
	PublicMaxMS     int64    `json:"public_max_ms,omitempty"`
	PublicSamplesMS []int64  `json:"public_samples_ms,omitempty"`
	PublicError     string   `json:"public_error,omitempty"`
	CFRay           string   `json:"cf_ray,omitempty"`
	CFPOP           string   `json:"cf_pop,omitempty"`
	TunnelProtocol  string   `json:"tunnel_protocol,omitempty"`
	EdgeLocations   []string `json:"edge_locations,omitempty"`
	UsedProxy       bool     `json:"used_proxy"`
	ProxyURL        string   `json:"proxy_url,omitempty"`
}

// ProbeCloudflareLatency measures loopback origin /healthz latency plus public
// HTTPS /healthz cold (TLS handshake) + warm keep-alive latency.
func (d *Daemon) ProbeCloudflareLatency(ctx context.Context, req CloudflareLatencyProbeRequest) (CloudflareLatencyProbeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	samples := req.Samples
	if samples <= 0 {
		samples = cfLatencyDefaultSamples
	}
	if samples > cfLatencyMaxSamples {
		samples = cfLatencyMaxSamples
	}

	cfStatus := d.CloudflareTunnelStatus()
	embStatus := d.EmbeddedHubStatus()

	publicURL := normalizeCFPublicURL(req.PublicURL)
	if publicURL == "" {
		publicURL = normalizeCFPublicURL(cfStatus.EffectiveURL)
	}
	if publicURL == "" {
		publicURL = normalizeCFPublicURL(cfStatus.PublicURL)
	}
	if publicURL == "" {
		publicURL = normalizeCFPublicURL(embStatus.PublicURL)
	}
	if publicURL != "" {
		if err := validateCFPublicURL(publicURL); err != nil {
			return CloudflareLatencyProbeResult{}, err
		}
	}

	proxyURL := normalizeCFProxyURL(req.ProxyURL)
	if proxyURL == "" {
		proxyURL = normalizeCFProxyURL(cfStatus.ProxyURL)
	}
	if proxyURL != "" {
		if err := validateCFProxyURL(proxyURL); err != nil {
			return CloudflareLatencyProbeResult{}, err
		}
	}

	localURL := strings.TrimRight(strings.TrimSpace(cfStatus.TargetURL), "/")
	if localURL == "" {
		localURL = strings.TrimRight(loopbackTargetURL(embStatus.EffectiveAddr), "/")
	}

	var customClient *http.Client
	if d.cfTunnel != nil {
		d.cfTunnel.mu.Lock()
		customClient = d.cfTunnel.latencyProbeClient
		d.cfTunnel.mu.Unlock()
	}

	res := CloudflareLatencyProbeResult{
		CheckedAt:      time.Now().UTC().Format(time.RFC3339),
		LocalURL:       localURL,
		PublicURL:      publicURL,
		TunnelProtocol: cfStatus.Protocol,
		EdgeLocations:  append([]string(nil), cfStatus.EdgeLocations...),
		UsedProxy:      proxyURL != "",
		ProxyURL:       redactCFProxyURL(proxyURL),
	}

	if localURL != "" {
		probeLocalHealthz(ctx, localURL, &res)
	} else {
		res.LocalError = "embedded HTTP MCP server is not running"
	}

	if publicURL == "" {
		res.PublicError = "no public https:// URL configured or active"
		return res, nil
	}

	var pubClient *http.Client
	if customClient != nil {
		pubClient = customClient
	} else {
		tr, err := newCFLatencyTransport(proxyURL)
		if err != nil {
			return CloudflareLatencyProbeResult{}, err
		}
		defer tr.CloseIdleConnections()
		pubClient = &http.Client{Transport: tr}
	}

	probePublicHealthz(ctx, pubClient, publicURL, samples, &res)
	res.OK = res.PublicOK
	return res, nil
}

func probeLocalHealthz(ctx context.Context, localURL string, res *CloudflareLatencyProbeResult) {
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}

	probeCtx, cancel := context.WithTimeout(ctx, cfLatencyLocalTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, localURL+"/healthz", nil)
	if err != nil {
		res.LocalError = err.Error()
		return
	}
	req.Header.Set("Cache-Control", "no-cache")

	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		res.LocalError = err.Error()
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	res.LocalStatus = resp.StatusCode
	res.LocalMS = durationMSCeil(elapsed)
	res.LocalOK = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !res.LocalOK {
		res.LocalError = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
}

func newCFLatencyTransport(proxyURL string) (*http.Transport, error) {
	tr := &http.Transport{
		Proxy:               nil,
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     15 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	if proxyURL == "" {
		return tr, nil
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http":
		tr.Proxy = http.ProxyURL(parsed)
	case "socks5", "socks5h":
		tr.Proxy = nil
		tr.DialContext = func(dialCtx context.Context, _, addr string) (net.Conn, error) {
			return dialViaCFProxy(dialCtx, parsed, addr)
		}
	default:
		return nil, errors.New("unsupported proxy scheme")
	}
	return tr, nil
}

func probePublicHealthz(ctx context.Context, client *http.Client, publicURL string, samples int, res *CloudflareLatencyProbeResult) {
	endpoint := strings.TrimRight(publicURL, "/") + "/healthz"
	var (
		okSamples []int64
		allMS     []int64
		lastErr   string
	)

	for i := range samples {
		if ctx.Err() != nil {
			lastErr = ctx.Err().Error()
			break
		}
		probeCtx, cancel := context.WithTimeout(ctx, cfLatencyPublicTimeout)
		req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, endpoint, nil)
		if err != nil {
			cancel()
			lastErr = err.Error()
			break
		}
		req.Header.Set("User-Agent", "CodeBridge-Latency-Probe/1.0")
		req.Header.Set("Cache-Control", "no-cache")

		start := time.Now()
		resp, err := client.Do(req)
		elapsed := time.Since(start)
		if err != nil {
			cancel()
			lastErr = err.Error()
			// If the very first attempt fails to dial/handshake, abort fast instead of waiting 3x timeout.
			if i == 0 {
				break
			}
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cancel()

		ms := durationMSCeil(elapsed)
		allMS = append(allMS, ms)
		res.PublicStatus = resp.StatusCode
		if ray := strings.TrimSpace(resp.Header.Get("Cf-Ray")); ray != "" {
			res.CFRay = ray
			if pop := parseCloudflareRayPOP(ray); pop != "" {
				res.CFPOP = pop
			}
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			okSamples = append(okSamples, ms)
		} else {
			lastErr = fmt.Sprintf("HTTP %d", resp.StatusCode)
			if i == 0 {
				break
			}
		}
	}

	res.PublicSamplesMS = allMS
	if len(okSamples) == 0 {
		res.PublicOK = false
		if lastErr == "" {
			lastErr = "public health probe failed"
		}
		res.PublicError = lastErr
		return
	}

	res.PublicOK = true
	res.PublicColdMS = okSamples[0]

	// Warm latency = median of samples after the first (cold TLS/TCP) sample.
	warmPool := okSamples
	if len(okSamples) > 1 {
		warmPool = okSamples[1:]
	}
	res.PublicWarmMS = medianInt64(warmPool)

	minMS, maxMS := okSamples[0], okSamples[0]
	for _, s := range okSamples[1:] {
		if s < minMS {
			minMS = s
		}
		if s > maxMS {
			maxMS = s
		}
	}
	res.PublicMinMS = minMS
	res.PublicMaxMS = maxMS
}

func parseCloudflareRayPOP(cfRay string) string {
	cfRay = strings.TrimSpace(cfRay)
	if cfRay == "" {
		return ""
	}
	idx := strings.LastIndex(cfRay, "-")
	if idx < 0 || idx+1 >= len(cfRay) {
		return ""
	}
	pop := strings.ToUpper(strings.TrimSpace(cfRay[idx+1:]))
	if len(pop) < 2 || len(pop) > 6 {
		return ""
	}
	for _, r := range pop {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return pop
}

func medianInt64(vals []int64) int64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int64(nil), vals...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	mid := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[mid]
	}
	return (cp[mid-1] + cp[mid]) / 2
}

func durationMSCeil(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	ms := d.Milliseconds()
	if ms == 0 {
		return 1
	}
	return ms
}

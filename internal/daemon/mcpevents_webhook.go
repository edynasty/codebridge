package daemon

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

const (
	// EnvWebhookProxy optionally overrides the outbound HTTP/HTTPS proxy used for
	// MCP Events webhook callbacks. Set to "direct" or "none" to bypass proxy
	// auto-detection from tunnel-client flags and standard proxy env vars.
	EnvWebhookProxy = "CODEBRIDGE_WEBHOOK_PROXY"

	maxMCPEventPayloadBytes  = 256 * 1024
	webhookSecretPrefix      = "whsec_"
	minWebhookSecretKeyBytes = 24
	maxWebhookSecretKeyBytes = 64
	webhookRequestTimeout    = 10 * time.Second
	webhookMaxResponseBytes  = 64 * 1024
)

var (
	defaultWebhookRetryBackoffs = []time.Duration{1 * time.Second, 3 * time.Second}

	nonPublicWebhookPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
	globalIPv6WebhookPrefix = netip.MustParsePrefix("2000::/3")
)

// callbackVerifyError represents a categorized callback endpoint verification
// failure mapped to MCP Events JSON-RPC error -32015 (CallbackEndpointError).
type callbackVerifyError struct {
	Reason     string
	Message    string
	StatusCode int
}

func (e *callbackVerifyError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "callback verification failed: " + e.Reason
}

// webhookDeliveryResult summarizes the outcome of delivering one signed event.
type webhookDeliveryResult struct {
	Accepted bool
	Status   int
	Gone     bool
	Attempts int
}

// publicWebhookAddress returns true only for globally routable public IPs,
// blocking loopback, RFC1918, link-local, CGNAT, documentation, and benchmark
// ranges (matching OpenAI MCP Events security guidance).
func publicWebhookAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range nonPublicWebhookPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return ip.Is4() || globalIPv6WebhookPrefix.Contains(ip)
}

type webhookLookupIPs func(context.Context, string, string) ([]netip.Addr, error)
type webhookDialIP func(context.Context, string, string) (net.Conn, error)

// validatedWebhookDial resolves the destination host at connect time, rejects
// any non-public address (preventing SSRF and DNS rebinding), and dials the
// exact validated IP while http.Transport preserves the original hostname for
// TLS SNI and certificate verification.
func validatedWebhookDial(lookup webhookLookupIPs, dial webhookDialIP) webhookDialIP {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("webhook hostname resolved to no addresses")
		}
		for _, ip := range ips {
			if !publicWebhookAddress(ip) {
				return nil, fmt.Errorf("webhook destination %s is not a public address", ip.String())
			}
		}
		var failures []error
		for _, ip := range ips {
			conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			failures = append(failures, err)
			if ctx.Err() != nil {
				break
			}
		}
		return nil, errors.Join(failures...)
	}
}

// resolveWebhookProxyURL finds an operator-configured outbound proxy for
// webhook delivery. Priority:
//  1. CODEBRIDGE_WEBHOOK_PROXY env var ("direct"/"none" forces direct mode)
//  2. --control-plane.http-proxy flag in tunnel-client extra args
//  3. Standard HTTPS_PROXY / HTTP_PROXY environment variables
func resolveWebhookProxyURL(extraArgs []string) *url.URL {
	if raw := strings.TrimSpace(os.Getenv(EnvWebhookProxy)); raw != "" {
		if strings.EqualFold(raw, "direct") || strings.EqualFold(raw, "none") {
			return nil
		}
		return parseProxyURL(raw)
	}
	for i := 0; i < len(extraArgs); i++ {
		arg := strings.TrimSpace(extraArgs[i])
		if val, ok := strings.CutPrefix(arg, "--control-plane.http-proxy="); ok {
			if u := parseProxyURL(val); u != nil {
				return u
			}
		}
		if arg == "--control-plane.http-proxy" && i+1 < len(extraArgs) {
			if u := parseProxyURL(extraArgs[i+1]); u != nil {
				return u
			}
		}
	}
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
			if u := parseProxyURL(raw); u != nil {
				return u
			}
		}
	}
	return nil
}

func parseProxyURL(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
		return u
	default:
		return nil
	}
}

func newWebhookHTTPClient(proxyURL *url.URL) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        16,
		IdleConnTimeout:     60 * time.Second,
	}
	if proxyURL != nil {
		tr.Proxy = http.ProxyURL(proxyURL)
		tr.DialContext = dialer.DialContext
	} else {
		tr.Proxy = nil
		tr.DialContext = validatedWebhookDial(net.DefaultResolver.LookupNetIP, dialer.DialContext)
	}
	return &http.Client{
		Timeout: webhookRequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: tr,
	}
}

// validateWebhookURL enforces the MCP Events callback URL security contract:
// absolute HTTPS, no embedded credentials, no fragment, and no local/private
// destinations (unless allowLoopback is set strictly inside unit tests).
func validateWebhookURL(raw string, allowLoopback bool) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t ") {
		return nil, errors.New("callback URL must be a non-empty HTTPS URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil || !u.IsAbs() || u.Scheme != "https" || u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("callback URL must be an absolute HTTPS URL")
	}
	if u.User != nil || u.Fragment != "" {
		return nil, errors.New("callback URL must not contain credentials or a fragment")
	}
	if allowLoopback {
		return u, nil
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, errors.New("callback URL must not target a local hostname")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicWebhookAddress(ip) {
			return nil, errors.New("callback URL must target a public address")
		}
	}
	return u, nil
}

// validateWebhookSecret verifies the Standard Webhooks secret format required
// by MCP Events: "whsec_" prefix followed by strict standard base64 decoding to
// 24–64 bytes.
func validateWebhookSecret(secret string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(secret, webhookSecretPrefix)
	if !ok || encoded == "" {
		return nil, errors.New("webhook signing secret must start with whsec_")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, errors.New("webhook signing secret must be valid standard base64")
	}
	if len(key) < minWebhookSecretKeyBytes || len(key) > maxWebhookSecretKeyBytes {
		return nil, fmt.Errorf("webhook signing secret must decode to %d-%d bytes (got %d)", minWebhookSecretKeyBytes, maxWebhookSecretKeyBytes, len(key))
	}
	return key, nil
}

func computeStandardWebhookSig(key []byte, msgID string, ts int64, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msgID))
	mac.Write([]byte("."))
	mac.Write([]byte(strconv.FormatInt(ts, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// signStandardWebhook produces the Standard Webhooks webhook-signature header
// value. When prevSecret is non-empty and differs from secret, both signatures
// are space-separated ("v1,<new> v1,<old>") to bridge secret rotation cleanly.
func signStandardWebhook(msgID string, ts int64, body []byte, secret, prevSecret string) (string, error) {
	key, err := validateWebhookSecret(secret)
	if err != nil {
		return "", err
	}
	sig := computeStandardWebhookSig(key, msgID, ts, body)
	if prevSecret != "" && prevSecret != secret {
		if prevKey, perr := validateWebhookSecret(prevSecret); perr == nil {
			sig += " " + computeStandardWebhookSig(prevKey, msgID, ts, body)
		}
	}
	return sig, nil
}

func randomHexToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// verifyWebhookCallback sends the MCP Events verification challenge and
// requires a 2xx JSON response echoing the exact challenge in constant time.
func verifyWebhookCallback(
	ctx context.Context,
	client *http.Client,
	subID, callbackURL, secret string,
	allowLoopback bool,
) error {
	target, err := validateWebhookURL(callbackURL, allowLoopback)
	if err != nil {
		return &callbackVerifyError{Reason: "invalid_url", Message: err.Error()}
	}
	if _, err := validateWebhookSecret(secret); err != nil {
		return &callbackVerifyError{Reason: "invalid_secret", Message: err.Error()}
	}
	challenge, err := randomHexToken(24)
	if err != nil {
		return &callbackVerifyError{Reason: "internal_error", Message: "failed to generate verification challenge"}
	}
	verID, err := randomHexToken(12)
	if err != nil {
		return &callbackVerifyError{Reason: "internal_error", Message: "failed to generate verification id"}
	}
	msgID := "msg_verification_" + verID
	body, err := json.Marshal(struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
	}{
		Type:      "verification",
		Challenge: challenge,
	})
	if err != nil {
		return &callbackVerifyError{Reason: "internal_error", Message: "failed to encode verification body"}
	}
	ts := time.Now().Unix()
	sig, err := signStandardWebhook(msgID, ts, body, secret, "")
	if err != nil {
		return &callbackVerifyError{Reason: "invalid_secret", Message: err.Error()}
	}

	reqCtx, cancel := context.WithTimeout(ctx, webhookRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return &callbackVerifyError{Reason: "invalid_url", Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("webhook-id", msgID)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("webhook-signature", sig)
	req.Header.Set("X-MCP-Subscription-Id", subID)

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
			return &callbackVerifyError{Reason: "timeout", Message: "callback verification timed out"}
		}
		return &callbackVerifyError{Reason: "unreachable", Message: fmt.Sprintf("callback endpoint unreachable: %v", err)}
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return &callbackVerifyError{
			Reason:     "redirect_blocked",
			Message:    fmt.Sprintf("callback endpoint returned redirect %d (redirects are not allowed)", resp.StatusCode),
			StatusCode: resp.StatusCode,
		}
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, webhookMaxResponseBytes))
	if err != nil {
		return &callbackVerifyError{Reason: "invalid_response", Message: "failed to read callback verification response", StatusCode: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &callbackVerifyError{
			Reason:     "http_status",
			Message:    fmt.Sprintf("callback verification returned HTTP %d", resp.StatusCode),
			StatusCode: resp.StatusCode,
		}
	}
	var echoed struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal(respBody, &echoed); err != nil {
		return &callbackVerifyError{
			Reason:     "invalid_response",
			Message:    "callback verification response must be JSON containing challenge",
			StatusCode: resp.StatusCode,
		}
	}
	if subtle.ConstantTimeCompare([]byte(echoed.Challenge), []byte(challenge)) != 1 {
		return &callbackVerifyError{
			Reason:     "challenge_failed",
			Message:    "callback verification challenge mismatch",
			StatusCode: resp.StatusCode,
		}
	}
	return nil
}

// deliverWebhookEvent sends one pre-serialized event JSON payload to a
// subscription callback with Standard Webhooks signatures and bounded retries
// for transient failures (network errors, 429, 5xx). It preserves eventID
// across retries while regenerating timestamp and signature each attempt.
func deliverWebhookEvent(
	ctx context.Context,
	client *http.Client,
	sub runtime.MCPEventSubscription,
	eventID string,
	body []byte,
	now time.Time,
	allowLoopback bool,
	backoffs []time.Duration,
) (webhookDeliveryResult, error) {
	if eventID == "" || sub.ID == "" {
		return webhookDeliveryResult{}, errors.New("eventID and subscription ID are required")
	}
	if len(body) > maxMCPEventPayloadBytes {
		return webhookDeliveryResult{}, fmt.Errorf("event payload exceeds %d bytes", maxMCPEventPayloadBytes)
	}
	target, err := validateWebhookURL(sub.CallbackURL, allowLoopback)
	if err != nil {
		return webhookDeliveryResult{}, err
	}
	if backoffs == nil {
		backoffs = defaultWebhookRetryBackoffs
	}
	prevSecret := ""
	if sub.PrevSigningSecret != "" && sub.PrevSecretUntilMS > now.UnixMilli() {
		prevSecret = sub.PrevSigningSecret
	}

	maxAttempts := len(backoffs) + 1
	var lastRes webhookDeliveryResult
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			wait := backoffs[attempt-2]
			if wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return lastRes, ctx.Err()
				case <-timer.C:
				}
			}
		}

		ts := time.Now().Unix()
		sig, err := signStandardWebhook(eventID, ts, body, sub.SigningSecret, prevSecret)
		if err != nil {
			return webhookDeliveryResult{Attempts: attempt}, err
		}

		reqCtx, cancel := context.WithTimeout(ctx, webhookRequestTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target.String(), bytes.NewReader(body))
		if err != nil {
			cancel()
			return webhookDeliveryResult{Attempts: attempt}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("webhook-id", eventID)
		req.Header.Set("webhook-timestamp", strconv.FormatInt(ts, 10))
		req.Header.Set("webhook-signature", sig)
		req.Header.Set("X-MCP-Subscription-Id", sub.ID)

		resp, doErr := client.Do(req)
		if doErr != nil {
			cancel()
			lastRes = webhookDeliveryResult{Attempts: attempt}
			lastErr = doErr
			if ctx.Err() != nil {
				return lastRes, ctx.Err()
			}
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		cancel()

		status := resp.StatusCode
		lastRes = webhookDeliveryResult{
			Accepted: status >= 200 && status < 300,
			Status:   status,
			Gone:     status == http.StatusGone,
			Attempts: attempt,
		}
		if lastRes.Accepted {
			return lastRes, nil
		}
		if status >= 300 && status < 400 {
			return lastRes, fmt.Errorf("webhook redirects are not allowed (HTTP %d)", status)
		}
		if status == http.StatusGone {
			return lastRes, errors.New("webhook subscription gone (HTTP 410)")
		}
		if status == http.StatusRequestEntityTooLarge {
			return lastRes, errors.New("webhook payload too large (HTTP 413)")
		}
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
			return lastRes, fmt.Errorf("webhook rejected with HTTP %d", status)
		}
		// 429 or 5xx: retryable
		lastErr = fmt.Errorf("webhook transient HTTP %d", status)
	}
	return lastRes, lastErr
}

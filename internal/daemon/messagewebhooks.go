package daemon

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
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
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/edynasty/codebridge/internal/runtime"
)

const (
	messageWebhooksFileName = "message-webhooks.json"
	maxStaticWebhooks       = 32
	staticWebhookTimeout    = 10 * time.Second
)

// MessageWebhook is an owner-configured static outbound HTTP webhook target
// (for Dot, Muse, Feishu/Slack/Discord relays, or custom local/cloud bridges).
// Persisted in 0600 JSON under <data-dir>/private/message-webhooks.json.
type MessageWebhook struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	URL             string `json:"url"`
	Secret          string `json:"secret,omitempty"`
	Channel         string `json:"channel,omitempty"`
	Target          string `json:"target,omitempty"`
	Enabled         bool   `json:"enabled"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
	LastStatus      int    `json:"last_status,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	LastDeliveredAt string `json:"last_delivered_at,omitempty"`
}

// MessageWebhookView is the secret-free projection exposed to CLI / Desktop UI.
type MessageWebhookView struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	URL             string `json:"url"`
	HasSecret       bool   `json:"has_secret"`
	Channel         string `json:"channel,omitempty"`
	Target          string `json:"target,omitempty"`
	Enabled         bool   `json:"enabled"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
	LastStatus      int    `json:"last_status,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	LastDeliveredAt string `json:"last_delivered_at,omitempty"`
}

// MessageWebhookUpsertInput creates or updates an owner-configured static webhook.
type MessageWebhookUpsertInput struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Secret      string `json:"secret,omitempty"`
	ClearSecret bool   `json:"clear_secret,omitempty"`
	Channel     string `json:"channel,omitempty"`
	Target      string `json:"target,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

// MessageWebhookTestResult summarizes a synthetic connectivity probe to a static webhook.
type MessageWebhookTestResult struct {
	WebhookID  string `json:"webhook_id"`
	Name       string `json:"name"`
	Accepted   bool   `json:"accepted"`
	Status     int    `json:"status,omitempty"`
	Attempts   int    `json:"attempts,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

func (w MessageWebhook) View() MessageWebhookView {
	return MessageWebhookView{
		ID:              w.ID,
		Name:            w.Name,
		URL:             w.URL,
		HasSecret:       strings.TrimSpace(w.Secret) != "",
		Channel:         w.Channel,
		Target:          w.Target,
		Enabled:         w.Enabled,
		CreatedAt:       w.CreatedAt,
		UpdatedAt:       w.UpdatedAt,
		LastStatus:      w.LastStatus,
		LastError:       w.LastError,
		LastDeliveredAt: w.LastDeliveredAt,
	}
}

func (w MessageWebhook) matchesMessage(msg runtime.DotMessage) bool {
	if !w.Enabled {
		return false
	}
	if w.Channel != "" && w.Channel != msg.Channel {
		return false
	}
	if w.Target != "" && w.Target != msg.TargetSubagent {
		return false
	}
	return true
}

type messageWebhookStore struct {
	mu      sync.Mutex
	dataDir string
	loaded  bool
	items   map[string]MessageWebhook
}

func newMessageWebhookStore(dataDir string) *messageWebhookStore {
	return &messageWebhookStore{
		dataDir: strings.TrimSpace(dataDir),
		items:   make(map[string]MessageWebhook),
	}
}

func (s *messageWebhookStore) filePath() string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "private", messageWebhooksFileName)
}

func (s *messageWebhookStore) ensureLoadedLocked() error {
	if s.loaded {
		return nil
	}
	s.loaded = true
	path := s.filePath()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var list []MessageWebhook
	if err := json.Unmarshal(raw, &list); err != nil {
		return err
	}
	for _, wh := range list {
		if strings.TrimSpace(wh.ID) != "" {
			s.items[wh.ID] = wh
		}
	}
	return nil
}

func (s *messageWebhookStore) saveLocked() error {
	path := s.filePath()
	if path == "" {
		return nil
	}
	privDir := filepath.Dir(path)
	if err := os.MkdirAll(privDir, 0o700); err != nil {
		return err
	}
	list := make([]MessageWebhook, 0, len(s.items))
	for _, wh := range s.items {
		list = append(list, wh)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(privDir, ".message-webhooks-*.json")
	if err != nil {
		return err
	}
	staged := tmp.Name()
	defer func() { _ = os.Remove(staged) }()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(staged, path)
}

func (s *messageWebhookStore) List() ([]MessageWebhookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil, err
	}
	out := make([]MessageWebhookView, 0, len(s.items))
	for _, wh := range s.items {
		out = append(out, wh.View())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *messageWebhookStore) MatchEnabled(msg runtime.DotMessage) ([]MessageWebhook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return nil, err
	}
	var out []MessageWebhook
	for _, wh := range s.items {
		if wh.matchesMessage(msg) {
			out = append(out, wh)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *messageWebhookStore) EnabledCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return 0
	}
	n := 0
	for _, wh := range s.items {
		if wh.Enabled {
			n++
		}
	}
	return n
}

func (s *messageWebhookStore) Get(id string) (MessageWebhook, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return MessageWebhook{}, false, err
	}
	wh, ok := s.items[strings.TrimSpace(id)]
	return wh, ok, nil
}

func (s *messageWebhookStore) Upsert(in MessageWebhookUpsertInput, now time.Time) (MessageWebhookView, error) {
	parsedURL, err := validateStaticWebhookURL(in.URL)
	if err != nil {
		return MessageWebhookView{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = parsedURL.Host
	}
	if len(name) > 80 || strings.ContainsAny(name, "\x00\r\n") {
		return MessageWebhookView{}, errors.New("webhook name must be 1-80 single-line characters")
	}
	channel := strings.TrimSpace(in.Channel)
	target := strings.TrimSpace(in.Target)
	if len(channel) > 128 || strings.ContainsAny(channel, "\x00\r\n") {
		return MessageWebhookView{}, errors.New("channel filter is invalid")
	}
	if len(target) > 128 || strings.ContainsAny(target, "\x00\r\n") {
		return MessageWebhookView{}, errors.New("target filter is invalid")
	}
	secret := strings.TrimSpace(in.Secret)
	if len(secret) > 512 || strings.ContainsAny(secret, "\x00\r\n") {
		return MessageWebhookView{}, errors.New("webhook secret is invalid")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return MessageWebhookView{}, err
	}

	nowStr := now.UTC().Format(time.RFC3339)
	id := strings.TrimSpace(in.ID)
	var rec MessageWebhook
	if id != "" {
		existing, ok := s.items[id]
		if !ok {
			return MessageWebhookView{}, errors.New("webhook not found")
		}
		rec = existing
		rec.Name = name
		rec.URL = parsedURL.String()
		rec.Channel = channel
		rec.Target = target
		if in.ClearSecret {
			rec.Secret = ""
		} else if secret != "" {
			rec.Secret = secret
		}
		if in.Enabled != nil {
			rec.Enabled = *in.Enabled
		}
		rec.UpdatedAt = nowStr
	} else {
		if len(s.items) >= maxStaticWebhooks {
			return MessageWebhookView{}, fmt.Errorf("maximum of %d static webhooks reached", maxStaticWebhooks)
		}
		tok, err := randomHexToken(8)
		if err != nil {
			return MessageWebhookView{}, err
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		rec = MessageWebhook{
			ID:        "whk_" + tok,
			Name:      name,
			URL:       parsedURL.String(),
			Secret:    secret,
			Channel:   channel,
			Target:    target,
			Enabled:   enabled,
			CreatedAt: nowStr,
			UpdatedAt: nowStr,
		}
	}
	s.items[rec.ID] = rec
	if err := s.saveLocked(); err != nil {
		return MessageWebhookView{}, err
	}
	return rec.View(), nil
}

func (s *messageWebhookStore) Delete(id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, errors.New("webhook id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return false, err
	}
	if _, ok := s.items[id]; !ok {
		return false, nil
	}
	delete(s.items, id)
	if err := s.saveLocked(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *messageWebhookStore) RecordDelivery(id string, status int, errMsg string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureLoadedLocked(); err != nil {
		return
	}
	rec, ok := s.items[id]
	if !ok {
		return
	}
	rec.LastStatus = status
	rec.LastError = strings.TrimSpace(errMsg)
	if len(rec.LastError) > 256 {
		rec.LastError = rec.LastError[:256]
	}
	if status >= 200 && status < 300 && rec.LastError == "" {
		rec.LastDeliveredAt = at.UTC().Format(time.RFC3339)
	}
	s.items[id] = rec
	_ = s.saveLocked()
}

// validateStaticWebhookURL allows owner-configured HTTPS webhook URLs as well as
// plaintext HTTP exclusively for loopback / private LAN hosts (e.g., local Dot
// bridges or Docker containers on the same network), while rejecting cloud
// link-local metadata endpoints and public cleartext HTTP.
func validateStaticWebhookURL(raw string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t ") {
		return nil, errors.New("webhook URL must be a non-empty http(s) URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil || !u.IsAbs() || u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("webhook URL must be a valid absolute URL")
	}
	if u.Fragment != "" {
		return nil, errors.New("webhook URL must not contain a fragment")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return nil, errors.New("webhook URL scheme must be https or http")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		ip = ip.Unmap()
		if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, errors.New("webhook URL must not target a link-local or unspecified address")
		}
		if scheme == "http" && !ip.IsLoopback() && !ip.IsPrivate() {
			return nil, errors.New("remote webhook URLs must use https:// (http:// is allowed only for localhost or LAN IPs)")
		}
		return u, nil
	}
	isLocalHost := host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local")
	if scheme == "http" && !isLocalHost {
		return nil, errors.New("remote webhook URLs must use https:// (http:// is allowed only for localhost or LAN IPs)")
	}
	return u, nil
}

func newStaticWebhookHTTPClient(proxyURL *url.URL) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        16,
		IdleConnTimeout:     60 * time.Second,
		DialContext:         dialer.DialContext,
	}
	if proxyURL != nil {
		tr.Proxy = func(req *http.Request) (*url.URL, error) {
			if req != nil && req.URL != nil {
				h := strings.ToLower(strings.TrimSuffix(req.URL.Hostname(), "."))
				if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
					return nil, nil
				}
				if ip, err := netip.ParseAddr(h); err == nil {
					ip = ip.Unmap()
					if ip.IsLoopback() || ip.IsPrivate() {
						return nil, nil
					}
				}
			}
			return proxyURL, nil
		}
	}
	return &http.Client{
		Timeout: staticWebhookTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: tr,
	}
}

func buildStaticWebhookBody(eventID string, now time.Time, msg runtime.DotMessage) ([]byte, error) {
	status := strings.TrimSpace(msg.Status)
	if status == "" {
		status = "dispatched"
	}
	ts := now.UTC().Format(time.RFC3339)
	data := map[string]any{
		"message_id": msg.MessageID,
		"channel":    msg.Channel,
		"task_id":    msg.TaskID,
		"sender":     msg.Sender,
		"status":     status,
		"text":       msg.Summary,
		"truncated":  false,
	}
	if msg.TargetSubagent != "" {
		data["target"] = msg.TargetSubagent
	}
	if len(msg.Payload) > 0 {
		data["metadata"] = msg.Payload
	}
	payload := map[string]any{
		"event":      hostMessageEventName,
		"eventId":    eventID,
		"name":       hostMessageEventName,
		"timestamp":  ts,
		"message_id": msg.MessageID,
		"seq":        msg.Seq,
		"channel":    msg.Channel,
		"task_id":    msg.TaskID,
		"sender":     msg.Sender,
		"status":     status,
		"summary":    msg.Summary,
		"text":       msg.Summary,
		"data":       data,
	}
	if msg.TargetSubagent != "" {
		payload["target"] = msg.TargetSubagent
	}
	if len(msg.Payload) > 0 {
		payload["metadata"] = msg.Payload
	}
	return json.Marshal(payload)
}

func deliverStaticWebhook(
	ctx context.Context,
	client *http.Client,
	wh MessageWebhook,
	eventID string,
	body []byte,
	now time.Time,
	backoffs []time.Duration,
) (webhookDeliveryResult, error) {
	if _, err := validateStaticWebhookURL(wh.URL); err != nil {
		return webhookDeliveryResult{}, err
	}
	if backoffs == nil {
		backoffs = []time.Duration{1 * time.Second, 2 * time.Second}
	}
	tsStr := strconv.FormatInt(now.Unix(), 10)
	maxAttempts := 1 + len(backoffs)
	var lastRes webhookDeliveryResult
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		lastRes.Attempts = attempt
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(body))
		if err != nil {
			return lastRes, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "CodeBridge-Webhook/2.0")
		req.Header.Set("X-CodeBridge-Event", hostMessageEventName)
		req.Header.Set("X-CodeBridge-Delivery", eventID)
		req.Header.Set("X-CodeBridge-Timestamp", tsStr)
		if wh.Secret != "" {
			mac := hmac.New(sha256.New, []byte(wh.Secret))
			mac.Write(body)
			sigHex := hex.EncodeToString(mac.Sum(nil))
			req.Header.Set("X-CodeBridge-Signature", "sha256="+sigHex)
			if key, err := validateWebhookSecret(wh.Secret); err == nil {
				req.Header.Set("webhook-id", eventID)
				req.Header.Set("webhook-timestamp", tsStr)
				req.Header.Set("webhook-signature", computeStandardWebhookSig(key, eventID, now.Unix(), body))
			}
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
		} else {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, webhookMaxResponseBytes))
			_ = resp.Body.Close()
			lastRes.Status = resp.StatusCode
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				lastRes.Accepted = true
				return lastRes, nil
			}
			lastErr = fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
			if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
				return lastRes, lastErr
			}
		}

		if attempt < maxAttempts {
			delay := backoffs[attempt-1]
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return lastRes, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return lastRes, lastErr
}

func (m *mcpEventsManager) listStaticWebhooks() ([]MessageWebhookView, error) {
	if m.webhooks == nil {
		return []MessageWebhookView{}, nil
	}
	return m.webhooks.List()
}

func (m *mcpEventsManager) upsertStaticWebhook(in MessageWebhookUpsertInput) (MessageWebhookView, error) {
	if m.webhooks == nil {
		return MessageWebhookView{}, errors.New("static webhooks store is not initialized")
	}
	return m.webhooks.Upsert(in, m.now())
}

func (m *mcpEventsManager) deleteStaticWebhook(id string) (bool, error) {
	if m.webhooks == nil {
		return false, errors.New("static webhooks store is not initialized")
	}
	return m.webhooks.Delete(id)
}

func (m *mcpEventsManager) testStaticWebhook(ctx context.Context, id string) (MessageWebhookTestResult, error) {
	if m.webhooks == nil {
		return MessageWebhookTestResult{}, errors.New("static webhooks store is not initialized")
	}
	wh, ok, err := m.webhooks.Get(id)
	if err != nil {
		return MessageWebhookTestResult{}, err
	}
	if !ok {
		return MessageWebhookTestResult{}, errors.New("webhook not found")
	}
	now := m.now()
	tok, err := randomHexToken(8)
	if err != nil {
		return MessageWebhookTestResult{}, err
	}
	eventID := "evt_test_" + tok
	channel := wh.Channel
	if channel == "" {
		channel = "test"
	}
	msg := runtime.DotMessage{
		MessageID:      "msg_test_" + tok,
		Direction:      "outbound",
		Channel:        channel,
		TaskID:         "task_test_" + tok,
		TargetSubagent: wh.Target,
		Sender:         "codebridge_test",
		Status:         "test",
		Summary:        "CodeBridge static webhook connectivity test",
		Payload:        map[string]any{"test": true, "webhook_id": wh.ID, "webhook_name": wh.Name},
		EventID:        eventID,
		CreatedAt:      now.UTC().Format(time.RFC3339),
	}
	body, err := buildStaticWebhookBody(eventID, now, msg)
	if err != nil {
		return MessageWebhookTestResult{}, err
	}
	started := time.Now()
	res, derr := deliverStaticWebhook(ctx, m.staticHTTPClient(), wh, eventID, body, now, []time.Duration{})
	durMS := time.Since(started).Milliseconds()
	errMsg := ""
	if derr != nil {
		errMsg = derr.Error()
	}
	m.webhooks.RecordDelivery(wh.ID, res.Status, errMsg, time.Now())
	return MessageWebhookTestResult{
		WebhookID:  wh.ID,
		Name:       wh.Name,
		Accepted:   res.Accepted,
		Status:     res.Status,
		Attempts:   res.Attempts,
		Error:      errMsg,
		DurationMS: durMS,
	}, nil
}

package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/edynasty/codebridge/internal/hostipc"
	"github.com/edynasty/codebridge/internal/runtime"
)

const (
	hostMessageEventName = "host.message"

	defaultMCPEventSubscriptionTTL = 24 * time.Hour
	minMCPEventSubscriptionTTL     = 5 * time.Minute
	maxMCPEventSubscriptionTTL     = 30 * 24 * time.Hour
	secretRotationWindow           = 10 * time.Minute
	verifiedCallbackCacheTTL       = 10 * time.Minute
	verifiedCallbackCacheCap       = 256
	maxWebhookDispatchConcurrency  = 4
	maxDotEventJSONTargetBytes     = 240 * 1024

	jsonRPCParseError            = -32700
	jsonRPCInvalidRequest        = -32600
	jsonRPCMethodNotFound        = -32601
	jsonRPCInvalidParams         = -32602
	jsonRPCInternalError         = -32603
	jsonRPCCallbackEndpointError = -32015
)

type mcpEventsManager struct {
	store     mcpEventsStore
	webhooks  *messageWebhookStore
	log       *slog.Logger
	principal func(context.Context, CallerClass) (string, string, error)
	redact    func(string) string
	notify    func(runtime.DotMessage)

	mu            sync.Mutex
	client        *http.Client
	staticClient  *http.Client
	verifiedCache map[string]time.Time

	waitersMu sync.Mutex
	waitCh    chan struct{}

	// Test-only overrides; production never sets these.
	allowLoopbackForTests bool
	retryBackoffForTests  []time.Duration
	nowForTests           func() time.Time
}

func newMCPEventsManager(
	store mcpEventsStore,
	log *slog.Logger,
	extraTunnelArgs []string,
	principal func(context.Context, CallerClass) (string, string, error),
	redact func(string) string,
) *mcpEventsManager {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if redact == nil {
		redact = func(s string) string { return s }
	}
	proxyURL := resolveWebhookProxyURL(extraTunnelArgs)
	if proxyURL != nil {
		log.Info("mcp events webhook proxy configured", "proxy_host", proxyURL.Host, "proxy_scheme", proxyURL.Scheme)
	}
	return &mcpEventsManager{
		store:         store,
		log:           log,
		principal:     principal,
		redact:        redact,
		client:        newWebhookHTTPClient(proxyURL),
		staticClient:  newStaticWebhookHTTPClient(proxyURL),
		verifiedCache: make(map[string]time.Time),
		waitCh:        make(chan struct{}),
	}
}

func (m *mcpEventsManager) now() time.Time {
	if m.nowForTests != nil {
		return m.nowForTests()
	}
	return time.Now()
}

func (m *mcpEventsManager) httpClient() *http.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.client
}

func (m *mcpEventsManager) staticHTTPClient() *http.Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.staticClient != nil {
		return m.staticClient
	}
	return m.client
}

func (m *mcpEventsManager) setHTTPClientForTests(c *http.Client) {
	m.mu.Lock()
	m.client = c
	m.staticClient = c
	m.mu.Unlock()
}

func (m *mcpEventsManager) hasOutboundTargets(ctx context.Context) bool {
	if m == nil {
		return false
	}
	if m.webhooks != nil && m.webhooks.EnabledCount() > 0 {
		return true
	}
	if m.store != nil {
		if subs, err := m.store.ListMCPEventSubscriptions(ctx, hostMessageEventName, true, m.now()); err == nil && len(subs) > 0 {
			return true
		}
	}
	return false
}

func (m *mcpEventsManager) waitSignal() <-chan struct{} {
	m.waitersMu.Lock()
	ch := m.waitCh
	m.waitersMu.Unlock()
	return ch
}

func (m *mcpEventsManager) wakeWaiters() {
	m.waitersMu.Lock()
	old := m.waitCh
	m.waitCh = make(chan struct{})
	m.waitersMu.Unlock()
	close(old)
}

func (m *mcpEventsManager) isCallbackVerified(key string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.verifiedCache[key]
	if !ok {
		return false
	}
	if !exp.After(now) {
		delete(m.verifiedCache, key)
		return false
	}
	return true
}

func (m *mcpEventsManager) markCallbackVerified(key string, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.verifiedCache) >= verifiedCallbackCacheCap {
		for k, exp := range m.verifiedCache {
			if !exp.After(now) {
				delete(m.verifiedCache, k)
			}
		}
		if len(m.verifiedCache) >= verifiedCallbackCacheCap {
			var oldestKey string
			var oldestTime time.Time
			for k, exp := range m.verifiedCache {
				if oldestKey == "" || exp.Before(oldestTime) {
					oldestKey = k
					oldestTime = exp
				}
			}
			if oldestKey != "" {
				delete(m.verifiedCache, oldestKey)
			}
		}
	}
	m.verifiedCache[key] = now.Add(verifiedCallbackCacheTTL)
}

func callbackVerificationCacheKey(principalID, callbackURL, secret string) string {
	secretHash := sha256.Sum256([]byte(secret))
	return principalID + "\x00" + callbackURL + "\x00" + hex.EncodeToString(secretHash[:])
}

type jsonRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCErrorObj struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type jsonRPCResponseEnvelope struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      json.RawMessage  `json:"id"`
	Result  any              `json:"result,omitempty"`
	Error   *jsonRPCErrorObj `json:"error,omitempty"`
}

type mcpEventDefinition struct {
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Delivery      []string       `json:"delivery"`
	InputSchema   map[string]any `json:"inputSchema"`
	PayloadSchema map[string]any `json:"payloadSchema"`
}

type mcpEventsListResult struct {
	Events []mcpEventDefinition `json:"events"`
}

type mcpEventDeliveryParam struct {
	Mode   string `json:"mode"`
	URL    string `json:"url"`
	Secret string `json:"secret,omitempty"`
}

type mcpEventSubscribeParams struct {
	Name      string                `json:"name"`
	Arguments json.RawMessage       `json:"arguments,omitempty"`
	Delivery  mcpEventDeliveryParam `json:"delivery"`
	Cursor    json.RawMessage       `json:"cursor,omitempty"`
	TTLMS     json.RawMessage       `json:"ttlMs,omitempty"`
}

type mcpEventSubscribeResult struct {
	ID            string  `json:"id"`
	RefreshBefore *string `json:"refreshBefore"`
	Cursor        *string `json:"cursor"`
	Truncated     bool    `json:"truncated"`
}

type mcpEventUnsubscribeParams struct {
	Name      string                `json:"name"`
	Arguments json.RawMessage       `json:"arguments,omitempty"`
	Delivery  mcpEventDeliveryParam `json:"delivery"`
}

type hostMessageFilter struct {
	Channel string `json:"channel,omitempty"`
	Target  string `json:"target,omitempty"`
}

func hostMessageEventDefinition() mcpEventDefinition {
	return mcpEventDefinition{
		Name:        hostMessageEventName,
		Description: "A new message or task payload dispatched from the connected macOS host (CodeBridge or a local agent) to ChatGPT, Dot, or a subagent.",
		Delivery:    []string{"webhook"},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"channel": map[string]any{
					"type":        "string",
					"description": "Optional logical channel filter (for example 'default', 'code', or a repository name). Omit to receive messages from all channels.",
				},
				"target": map[string]any{
					"type":        "string",
					"description": "Optional routing target label (for example a subagent name, workflow, or role). Omit to receive messages for any target.",
				},
			},
			"additionalProperties": false,
		},
		PayloadSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"message_id": map[string]any{"type": "string"},
				"channel":    map[string]any{"type": "string"},
				"task_id":    map[string]any{"type": "string"},
				"target":     map[string]any{"type": "string"},
				"sender":     map[string]any{"type": "string"},
				"text":       map[string]any{"type": "string"},
				"truncated":  map[string]any{"type": "boolean"},
				"metadata":   map[string]any{"type": "object"},
			},
			"required":             []string{"message_id", "channel", "task_id", "sender", "text", "truncated"},
			"additionalProperties": false,
		},
	}
}

func parseAndCanonicalizeMessageFilter(raw json.RawMessage) (hostMessageFilter, string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return hostMessageFilter{}, "{}", nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return hostMessageFilter{}, "", errors.New("arguments must be a JSON object")
	}
	var filter hostMessageFilter
	canonical := make(map[string]string, 2)
	for k, v := range obj {
		switch k {
		case "channel", "target":
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				return hostMessageFilter{}, "", fmt.Errorf("argument %q must be a string", k)
			}
			s = strings.TrimSpace(s)
			if len(s) > 128 || strings.ContainsAny(s, "\x00\r\n") {
				return hostMessageFilter{}, "", fmt.Errorf("argument %q contains invalid characters or exceeds length limit", k)
			}
			if s != "" {
				canonical[k] = s
				if k == "channel" {
					filter.Channel = s
				} else {
					filter.Target = s
				}
			}
		default:
			return hostMessageFilter{}, "", fmt.Errorf("unknown argument %q", k)
		}
	}
	// Go's encoding/json sorts map keys lexicographically, guaranteeing canonical JSON.
	canonBytes, err := json.Marshal(canonical)
	if err != nil {
		return hostMessageFilter{}, "", err
	}
	return filter, string(canonBytes), nil
}

func deterministicSubscriptionID(principalID, callbackURL, eventName, canonicalArgs string) string {
	sum := sha256.Sum256([]byte(principalID + "\x00" + callbackURL + "\x00" + eventName + "\x00" + canonicalArgs))
	return "sub_" + hex.EncodeToString(sum[:12])
}

func parseSubscribeTTL(raw json.RawMessage, now time.Time) (*int64, *string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		exp := now.Add(defaultMCPEventSubscriptionTTL).UTC()
		ms := exp.UnixMilli()
		iso := exp.Format(time.RFC3339)
		return &ms, &iso, nil
	}
	if bytes.Equal(trimmed, []byte("null")) {
		// Explicit ttlMs: null requests a non-expiring subscription.
		return nil, nil, nil
	}
	var ms int64
	if err := json.Unmarshal(trimmed, &ms); err != nil {
		return nil, nil, errors.New("ttlMs must be a positive integer or null")
	}
	if ms <= 0 {
		return nil, nil, errors.New("ttlMs must be positive when provided")
	}
	d := time.Duration(ms) * time.Millisecond
	if d < minMCPEventSubscriptionTTL {
		d = minMCPEventSubscriptionTTL
	}
	if d > maxMCPEventSubscriptionTTL {
		d = maxMCPEventSubscriptionTTL
	}
	exp := now.Add(d).UTC()
	expMS := exp.UnixMilli()
	iso := exp.Format(time.RFC3339)
	return &expMS, &iso, nil
}

func (m *mcpEventsManager) handleRPC(ctx context.Context, class CallerClass, req jsonRPCEnvelope) jsonRPCResponseEnvelope {
	resp := jsonRPCResponseEnvelope{
		JSONRPC: "2.0",
		ID:      req.ID,
	}
	if len(bytes.TrimSpace(resp.ID)) == 0 {
		resp.ID = json.RawMessage("null")
	}
	switch req.Method {
	case "events/list":
		res, rpcErr := m.handleEventsList(ctx, class, req.Params)
		resp.Result = res
		resp.Error = rpcErr
	case "events/subscribe":
		res, rpcErr := m.handleEventsSubscribe(ctx, class, req.Params)
		resp.Result = res
		resp.Error = rpcErr
	case "events/unsubscribe":
		res, rpcErr := m.handleEventsUnsubscribe(ctx, class, req.Params)
		resp.Result = res
		resp.Error = rpcErr
	default:
		resp.Error = &jsonRPCErrorObj{Code: jsonRPCMethodNotFound, Message: "method not found"}
	}
	return resp
}

func (m *mcpEventsManager) handleEventsList(ctx context.Context, class CallerClass, params json.RawMessage) (*mcpEventsListResult, *jsonRPCErrorObj) {
	if trimmed := bytes.TrimSpace(params); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		var p struct {
			Cursor *string `json:"cursor,omitempty"`
		}
		if err := json.Unmarshal(trimmed, &p); err != nil {
			return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "invalid events/list params"}
		}
	}
	if _, _, err := m.principal(ctx, class); err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "caller principal is not configured"}
	}
	return &mcpEventsListResult{
		Events: []mcpEventDefinition{hostMessageEventDefinition()},
	}, nil
}

func (m *mcpEventsManager) handleEventsSubscribe(ctx context.Context, class CallerClass, rawParams json.RawMessage) (*mcpEventSubscribeResult, *jsonRPCErrorObj) {
	principalID, _, err := m.principal(ctx, class)
	if err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "caller principal is not configured"}
	}
	var params mcpEventSubscribeParams
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "invalid events/subscribe params"}
	}
	if strings.TrimSpace(params.Name) != hostMessageEventName {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: fmt.Sprintf("unknown event %q", params.Name)}
	}
	_, canonicalArgs, err := parseAndCanonicalizeMessageFilter(params.Arguments)
	if err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: err.Error()}
	}
	if strings.TrimSpace(params.Delivery.Mode) != "webhook" {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "delivery.mode must be \"webhook\""}
	}
	if _, err := validateWebhookSecret(params.Delivery.Secret); err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: err.Error()}
	}
	parsedURL, err := validateWebhookURL(params.Delivery.URL, m.allowLoopbackForTests)
	if err != nil {
		return nil, &jsonRPCErrorObj{
			Code:    jsonRPCCallbackEndpointError,
			Message: err.Error(),
			Data:    map[string]any{"reason": "invalid_url"},
		}
	}
	now := m.now()
	expiresAtMS, refreshBefore, err := parseSubscribeTTL(params.TTLMS, now)
	if err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: err.Error()}
	}

	callbackURL := parsedURL.String()
	subID := deterministicSubscriptionID(principalID, callbackURL, hostMessageEventName, canonicalArgs)
	cacheKey := callbackVerificationCacheKey(principalID, callbackURL, params.Delivery.Secret)

	if !m.isCallbackVerified(cacheKey, now) {
		if err := verifyWebhookCallback(ctx, m.httpClient(), subID, callbackURL, params.Delivery.Secret, m.allowLoopbackForTests); err != nil {
			reason := "challenge_failed"
			var verr *callbackVerifyError
			if errors.As(err, &verr) && verr.Reason != "" {
				reason = verr.Reason
			}
			m.log.Warn("mcp events callback verification failed",
				"sub_id", subID, "caller_class", string(class), "reason", reason)
			return nil, &jsonRPCErrorObj{
				Code:    jsonRPCCallbackEndpointError,
				Message: err.Error(),
				Data:    map[string]any{"reason": reason},
			}
		}
		m.markCallbackVerified(cacheKey, now)
	}

	saved, err := m.store.UpsertMCPEventSubscription(ctx, runtime.MCPEventSubscription{
		ID:            subID,
		CallerClass:   string(class),
		PrincipalID:   principalID,
		EventName:     hostMessageEventName,
		ArgsJSON:      canonicalArgs,
		CallbackURL:   callbackURL,
		SigningSecret: params.Delivery.Secret,
		ExpiresAtMS:   expiresAtMS,
	}, secretRotationWindow)
	if err != nil {
		m.log.Error("mcp events upsert subscription failed", "sub_id", subID, "error", err.Error())
		return nil, &jsonRPCErrorObj{Code: jsonRPCInternalError, Message: "failed to store event subscription"}
	}

	m.log.Info("mcp events subscription active",
		"sub_id", saved.ID,
		"caller_class", string(class),
		"event", saved.EventName,
		"args", saved.ArgsJSON,
		"non_expiring", refreshBefore == nil)

	return &mcpEventSubscribeResult{
		ID:            saved.ID,
		RefreshBefore: refreshBefore,
		Cursor:        nil,
		Truncated:     false,
	}, nil
}

func (m *mcpEventsManager) handleEventsUnsubscribe(ctx context.Context, class CallerClass, rawParams json.RawMessage) (map[string]any, *jsonRPCErrorObj) {
	principalID, _, err := m.principal(ctx, class)
	if err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "caller principal is not configured"}
	}
	var params mcpEventUnsubscribeParams
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "invalid events/unsubscribe params"}
	}
	if strings.TrimSpace(params.Name) != hostMessageEventName {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: fmt.Sprintf("unknown event %q", params.Name)}
	}
	_, canonicalArgs, err := parseAndCanonicalizeMessageFilter(params.Arguments)
	if err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: err.Error()}
	}
	if strings.TrimSpace(params.Delivery.Mode) != "webhook" {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: "delivery.mode must be \"webhook\""}
	}
	parsedURL, err := validateWebhookURL(params.Delivery.URL, m.allowLoopbackForTests)
	if err != nil {
		return nil, &jsonRPCErrorObj{Code: jsonRPCInvalidParams, Message: err.Error()}
	}
	subID := deterministicSubscriptionID(principalID, parsedURL.String(), hostMessageEventName, canonicalArgs)
	deleted, err := m.store.DeleteMCPEventSubscription(ctx, principalID, subID)
	if err != nil {
		m.log.Error("mcp events unsubscribe failed", "sub_id", subID, "error", err.Error())
		return nil, &jsonRPCErrorObj{Code: jsonRPCInternalError, Message: "failed to remove event subscription"}
	}
	m.log.Info("mcp events unsubscribe processed", "sub_id", subID, "caller_class", string(class), "deleted", deleted)
	return map[string]any{}, nil
}

// --- Outbound / Inbound Host Messaging ---

type dotSendInput struct {
	Text           string         `json:"text"`
	Channel        string         `json:"channel,omitempty"`
	TaskID         string         `json:"task_id,omitempty"`
	Target         string         `json:"target,omitempty"`
	Sender         string         `json:"sender,omitempty"`
	Status         string         `json:"status,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	NotifyMac      bool           `json:"notify_mac,omitempty"`
}

type dotDeliveryOutcome struct {
	SubscriptionID string `json:"subscription_id"`
	Kind           string `json:"kind,omitempty"`
	Name           string `json:"name,omitempty"`
	Accepted       bool   `json:"accepted"`
	Status         int    `json:"status,omitempty"`
	Attempts       int    `json:"attempts,omitempty"`
	Gone           bool   `json:"gone,omitempty"`
	Error          string `json:"error,omitempty"`
}

type dotSendOutput struct {
	MessageID            string               `json:"message_id"`
	Seq                  int64                `json:"seq"`
	TaskID               string               `json:"task_id"`
	Channel              string               `json:"channel"`
	Target               string               `json:"target,omitempty"`
	EventID              string               `json:"event_id"`
	Duplicate            bool                 `json:"duplicate,omitempty"`
	MatchedSubscriptions int                  `json:"matched_subscriptions"`
	Delivered            int                  `json:"delivered"`
	Failed               int                  `json:"failed"`
	Deliveries           []dotDeliveryOutcome `json:"deliveries,omitempty"`
	Note                 string               `json:"note,omitempty"`
}

type dotReplyInput struct {
	TaskID         string         `json:"task_id,omitempty"`
	Channel        string         `json:"channel,omitempty"`
	Sender         string         `json:"sender,omitempty"`
	Status         string         `json:"status,omitempty"`
	Summary        string         `json:"summary"`
	Payload        map[string]any `json:"payload,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
}

type dotReplyOutput struct {
	MessageID  string `json:"message_id"`
	Seq        int64  `json:"seq"`
	TaskID     string `json:"task_id,omitempty"`
	Channel    string `json:"channel"`
	Status     string `json:"status"`
	Duplicate  bool   `json:"duplicate,omitempty"`
	ReceivedAt string `json:"received_at"`
}

type dotWaitInput struct {
	TaskID     string  `json:"task_id,omitempty"`
	Channel    string  `json:"channel,omitempty"`
	AfterSeq   int64   `json:"after_seq,omitempty"`
	TimeoutSec float64 `json:"timeout_sec,omitempty"`
}

type dotWaitOutput struct {
	Found     bool                 `json:"found"`
	TimedOut  bool                 `json:"timed_out,omitempty"`
	LatestSeq int64                `json:"latest_seq,omitempty"`
	Messages  []runtime.DotMessage `json:"messages"`
}

func redactAnyValue(v any, redact func(string) string) any {
	switch x := v.(type) {
	case string:
		return redact(x)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = redactAnyValue(val, redact)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = redactAnyValue(val, redact)
		}
		return out
	default:
		return v
	}
}

func redactMap(in map[string]any, redact func(string) string) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out, _ := redactAnyValue(in, redact).(map[string]any)
	return out
}

func subscriptionMatchesMessage(sub runtime.MCPEventSubscription, msg runtime.DotMessage) bool {
	if sub.EventName != hostMessageEventName {
		return false
	}
	filter, _, err := parseAndCanonicalizeMessageFilter(json.RawMessage(sub.ArgsJSON))
	if err != nil {
		return false
	}
	if filter.Channel != "" && filter.Channel != msg.Channel {
		return false
	}
	if filter.Target != "" && filter.Target != msg.TargetSubagent {
		return false
	}
	return true
}

func buildDotMessageEventBody(eventID string, now time.Time, msg runtime.DotMessage) ([]byte, error) {
	type eventData struct {
		MessageID string         `json:"message_id"`
		Channel   string         `json:"channel"`
		TaskID    string         `json:"task_id"`
		Target    string         `json:"target,omitempty"`
		Sender    string         `json:"sender"`
		Text      string         `json:"text"`
		Truncated bool           `json:"truncated"`
		Metadata  map[string]any `json:"metadata,omitempty"`
	}
	type eventEnvelope struct {
		EventID   string    `json:"eventId"`
		Name      string    `json:"name"`
		Timestamp string    `json:"timestamp"`
		Data      eventData `json:"data"`
		Cursor    *string   `json:"cursor"`
	}

	env := eventEnvelope{
		EventID:   eventID,
		Name:      hostMessageEventName,
		Timestamp: now.UTC().Format(time.RFC3339),
		Data: eventData{
			MessageID: msg.MessageID,
			Channel:   msg.Channel,
			TaskID:    msg.TaskID,
			Target:    msg.TargetSubagent,
			Sender:    msg.Sender,
			Text:      msg.Summary,
			Truncated: false,
			Metadata:  msg.Payload,
		},
		Cursor: nil,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	if len(raw) <= maxDotEventJSONTargetBytes {
		return raw, nil
	}

	// Keep well below 256 KiB by trimming text (and metadata if still huge).
	// ChatGPT can call message_get(message_id) to inspect the stored record.
	env.Data.Truncated = true
	excess := len(raw) - maxDotEventJSONTargetBytes + 1024
	if excess < len(env.Data.Text) {
		env.Data.Text = trimUTF8String(env.Data.Text, len(env.Data.Text)-excess)
	} else {
		env.Data.Text = trimUTF8String(env.Data.Text, 8192)
		env.Data.Metadata = nil
	}
	raw, err = json.Marshal(env)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxMCPEventPayloadBytes {
		env.Data.Text = trimUTF8String(env.Data.Text, 4096)
		env.Data.Metadata = nil
		raw, err = json.Marshal(env)
		if err != nil {
			return nil, err
		}
	}
	return raw, nil
}

func trimUTF8String(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func (m *mcpEventsManager) dispatchDotMessage(ctx context.Context, in dotSendInput, defaultSender string) (dotSendOutput, error) {
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return dotSendOutput{}, errors.New("text is required")
	}
	text = m.redact(text)
	channel := strings.TrimSpace(in.Channel)
	if channel == "" {
		channel = "default"
	}
	sender := strings.TrimSpace(in.Sender)
	if sender == "" {
		sender = defaultSender
	}
	if sender == "" {
		sender = "codebridge"
	}
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		tok, err := randomHexToken(8)
		if err != nil {
			return dotSendOutput{}, err
		}
		taskID = "task_" + tok
	}
	evtTok, err := randomHexToken(12)
	if err != nil {
		return dotSendOutput{}, err
	}
	eventID := "evt_" + evtTok
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "dispatched"
	}
	now := m.now()

	saved, duplicate, err := m.store.RecordDotMessage(ctx, runtime.DotMessage{
		Direction:      "outbound",
		Channel:        channel,
		TaskID:         taskID,
		TargetSubagent: strings.TrimSpace(in.Target),
		Sender:         m.redact(sender),
		Status:         status,
		Summary:        text,
		Payload:        redactMap(in.Metadata, m.redact),
		IdempotencyKey: strings.TrimSpace(in.IdempotencyKey),
		EventID:        eventID,
		CreatedMS:      now.UnixMilli(),
	})
	if err != nil {
		return dotSendOutput{}, err
	}
	if duplicate {
		return dotSendOutput{
			MessageID: saved.MessageID,
			Seq:       saved.Seq,
			TaskID:    saved.TaskID,
			Channel:   saved.Channel,
			Target:    saved.TargetSubagent,
			EventID:   saved.EventID,
			Duplicate: true,
			Delivered: saved.DeliveredCount,
			Failed:    saved.FailedCount,
			Note:      "idempotent duplicate; existing message returned without re-dispatching webhooks",
		}, nil
	}

	if in.NotifyMac && m.notify != nil {
		m.notify(saved)
	}

	subs, err := m.store.ListMCPEventSubscriptions(ctx, hostMessageEventName, true, now)
	if err != nil {
		return dotSendOutput{}, err
	}
	var matched []runtime.MCPEventSubscription
	for _, sub := range subs {
		if subscriptionMatchesMessage(sub, saved) {
			matched = append(matched, sub)
		}
	}
	var matchedWebhooks []MessageWebhook
	if m.webhooks != nil {
		if whs, werr := m.webhooks.MatchEnabled(saved); werr == nil {
			matchedWebhooks = whs
		} else {
			m.log.Warn("load static webhooks failed", "error", werr.Error())
		}
	}
	totalMatched := len(matched) + len(matchedWebhooks)
	out := dotSendOutput{
		MessageID:            saved.MessageID,
		Seq:                  saved.Seq,
		TaskID:               saved.TaskID,
		Channel:              saved.Channel,
		Target:               saved.TargetSubagent,
		EventID:              saved.EventID,
		MatchedSubscriptions: totalMatched,
	}
	if totalMatched == 0 {
		out.Note = "message recorded locally, but no active host.message subscriptions or static webhooks matched; configure a static webhook URL in CodeBridge Messages or ask ChatGPT/Dot to subscribe to host.message events"
		return out, nil
	}

	var eventBody []byte
	if len(matched) > 0 {
		eventBody, err = buildDotMessageEventBody(saved.EventID, now, saved)
		if err != nil {
			return dotSendOutput{}, err
		}
	}
	var staticBody []byte
	if len(matchedWebhooks) > 0 {
		staticBody, err = buildStaticWebhookBody(saved.EventID, now, saved)
		if err != nil {
			return dotSendOutput{}, err
		}
	}

	outcomes := make([]dotDeliveryOutcome, totalMatched)
	sem := make(chan struct{}, maxWebhookDispatchConcurrency)
	var wg sync.WaitGroup
	client := m.httpClient()
	staticClient := m.staticHTTPClient()

	for i, sub := range matched {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, target runtime.MCPEventSubscription) {
			defer wg.Done()
			defer func() { <-sem }()

			res, derr := deliverWebhookEvent(ctx, client, target, saved.EventID, eventBody, now, m.allowLoopbackForTests, m.retryBackoffForTests)
			errMsg := ""
			if derr != nil {
				errMsg = derr.Error()
			}
			outcomes[idx] = dotDeliveryOutcome{
				SubscriptionID: target.ID,
				Kind:           "mcp_event",
				Accepted:       res.Accepted,
				Status:         res.Status,
				Attempts:       res.Attempts,
				Gone:           res.Gone,
				Error:          errMsg,
			}
			persistCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if res.Gone {
				_, _ = m.store.DeleteMCPEventSubscription(persistCtx, "", target.ID)
				m.log.Info("mcp events removed gone subscription", "sub_id", target.ID, "status", res.Status)
			} else {
				_ = m.store.RecordMCPEventDelivery(persistCtx, target.ID, res.Status, errMsg, time.Now())
			}
		}(i, sub)
	}
	for j, wh := range matchedWebhooks {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, target MessageWebhook) {
			defer wg.Done()
			defer func() { <-sem }()

			res, derr := deliverStaticWebhook(ctx, staticClient, target, saved.EventID, staticBody, now, m.retryBackoffForTests)
			errMsg := ""
			if derr != nil {
				errMsg = derr.Error()
			}
			outcomes[idx] = dotDeliveryOutcome{
				SubscriptionID: target.ID,
				Kind:           "static_webhook",
				Name:           target.Name,
				Accepted:       res.Accepted,
				Status:         res.Status,
				Attempts:       res.Attempts,
				Error:          errMsg,
			}
			m.webhooks.RecordDelivery(target.ID, res.Status, errMsg, time.Now())
		}(len(matched)+j, wh)
	}
	wg.Wait()

	var delivered, failed int
	var firstErr string
	for _, oc := range outcomes {
		if oc.Accepted {
			delivered++
		} else {
			failed++
			if firstErr == "" {
				firstErr = oc.Error
			}
		}
	}
	out.Delivered = delivered
	out.Failed = failed
	out.Deliveries = outcomes

	persistCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = m.store.UpdateDotMessageDelivery(persistCtx, saved.MessageID, delivered, failed, firstErr)

	return out, nil
}

func (m *mcpEventsManager) receiveDotReply(ctx context.Context, in dotReplyInput) (dotReplyOutput, error) {
	return m.receiveDotReplyWithNotify(ctx, in, true)
}

func (m *mcpEventsManager) receiveDotReplyWithNotify(ctx context.Context, in dotReplyInput, notifyMac bool) (dotReplyOutput, error) {
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		return dotReplyOutput{}, errors.New("summary is required")
	}
	summary = m.redact(summary)
	channel := strings.TrimSpace(in.Channel)
	if channel == "" {
		channel = "default"
	}
	sender := strings.TrimSpace(in.Sender)
	if sender == "" {
		sender = "remote"
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "completed"
	}
	now := m.now()

	// Inbound messages NEVER trigger outbound host.message events (prevents feedback loops).
	saved, duplicate, err := m.store.RecordDotMessage(ctx, runtime.DotMessage{
		Direction:      "inbound",
		Channel:        channel,
		TaskID:         strings.TrimSpace(in.TaskID),
		Sender:         m.redact(sender),
		Status:         status,
		Summary:        summary,
		Payload:        redactMap(in.Payload, m.redact),
		IdempotencyKey: strings.TrimSpace(in.IdempotencyKey),
		CreatedMS:      now.UnixMilli(),
	})
	if err != nil {
		return dotReplyOutput{}, err
	}
	if !duplicate {
		m.wakeWaiters()
		if notifyMac && m.notify != nil {
			m.notify(saved)
		}
	}
	return dotReplyOutput{
		MessageID:  saved.MessageID,
		Seq:        saved.Seq,
		TaskID:     saved.TaskID,
		Channel:    saved.Channel,
		Status:     saved.Status,
		Duplicate:  duplicate,
		ReceivedAt: saved.CreatedAt,
	}, nil
}

func (m *mcpEventsManager) waitDotReply(ctx context.Context, in dotWaitInput) (dotWaitOutput, error) {
	timeoutSec := in.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 25
	}
	if timeoutSec < 0.1 {
		timeoutSec = 0.1
	}
	if timeoutSec > 60 {
		timeoutSec = 60
	}
	deadline := time.NewTimer(time.Duration(timeoutSec * float64(time.Second)))
	defer deadline.Stop()

	listArgs := runtime.DotMessageListArgs{
		Direction: "inbound",
		Channel:   strings.TrimSpace(in.Channel),
		TaskID:    strings.TrimSpace(in.TaskID),
		AfterSeq:  in.AfterSeq,
		Limit:     20,
	}
	for {
		// Subscribe to wakeups BEFORE reading the store so no reply can be missed.
		ch := m.waitSignal()
		msgs, err := m.store.ListDotMessages(ctx, listArgs)
		if err != nil {
			return dotWaitOutput{}, err
		}
		if len(msgs) > 0 {
			latest := msgs[0].Seq
			for _, msg := range msgs[1:] {
				if msg.Seq > latest {
					latest = msg.Seq
				}
			}
			return dotWaitOutput{
				Found:     true,
				LatestSeq: latest,
				Messages:  msgs,
			}, nil
		}
		select {
		case <-ch:
			continue
		case <-deadline.C:
			return dotWaitOutput{
				Found:    false,
				TimedOut: true,
				Messages: []runtime.DotMessage{},
			}, nil
		case <-ctx.Done():
			return dotWaitOutput{}, ctx.Err()
		}
	}
}

func (m *mcpEventsManager) listSubscriptions(ctx context.Context, includeExpired bool) ([]runtime.MCPEventSubscriptionView, error) {
	now := m.now()
	subs, err := m.store.ListMCPEventSubscriptions(ctx, "", !includeExpired, now)
	if err != nil {
		return nil, err
	}
	views := make([]runtime.MCPEventSubscriptionView, 0, len(subs))
	for _, sub := range subs {
		views = append(views, sub.View(now))
	}
	return views, nil
}

// --- HTTP /mcp Ingress Middleware for MCP Events ---

type bufferedResponseWriter struct {
	header http.Header
	buf    bytes.Buffer
	status int
}

func newBufferedResponseWriter() *bufferedResponseWriter {
	return &bufferedResponseWriter{
		header: make(http.Header),
		status: http.StatusOK,
	}
}

func (b *bufferedResponseWriter) Header() http.Header { return b.header }

func (b *bufferedResponseWriter) WriteHeader(code int) {
	b.status = code
}

func (b *bufferedResponseWriter) Write(p []byte) (int, error) {
	return b.buf.Write(p)
}

func injectEventsCapabilityJSON(raw []byte) ([]byte, bool) {
	var msg map[string]any
	if err := json.Unmarshal(raw, &msg); err != nil {
		return raw, false
	}
	if _, hasErr := msg["error"]; hasErr {
		return raw, false
	}
	res, ok := msg["result"].(map[string]any)
	if !ok {
		return raw, false
	}
	caps, ok := res["capabilities"].(map[string]any)
	if !ok || caps == nil {
		caps = map[string]any{}
		res["capabilities"] = caps
	}
	if _, exists := caps["events"]; !exists {
		caps["events"] = map[string]any{}
	}
	updated, err := json.Marshal(msg)
	if err != nil {
		return raw, false
	}
	return updated, true
}

func injectEventsCapabilityResponse(contentType string, body []byte) []byte {
	lowerCT := strings.ToLower(contentType)
	if strings.Contains(lowerCT, "text/event-stream") {
		lines := strings.Split(string(body), "\n")
		changed := false
		for i, line := range lines {
			trimmedRight := strings.TrimSuffix(line, "\r")
			if after, ok := strings.CutPrefix(trimmedRight, "data:"); ok {
				payload := strings.TrimSpace(after)
				if payload != "" && strings.HasPrefix(payload, "{") {
					if updated, ok := injectEventsCapabilityJSON([]byte(payload)); ok {
						suffix := ""
						if strings.HasSuffix(line, "\r") {
							suffix = "\r"
						}
						lines[i] = "data: " + string(updated) + suffix
						changed = true
					}
				}
			}
		}
		if !changed {
			return body
		}
		return []byte(strings.Join(lines, "\n"))
	}
	if updated, ok := injectEventsCapabilityJSON(body); ok {
		return updated
	}
	return body
}

func (d *Daemon) handleMCPEventsIngress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d.cfg.NativeFilesOnly || d.mcpEvents == nil || r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		const maxPeekBytes = (4 << 20) + 1
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxPeekBytes))
		if err != nil {
			http.Error(w, "failed to read request body", http.StatusBadRequest)
			return
		}
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(rawBody))
		if len(rawBody) > (4 << 20) {
			next.ServeHTTP(w, r)
			return
		}

		trimmed := bytes.TrimSpace(rawBody)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			next.ServeHTTP(w, r)
			return
		}
		var env jsonRPCEnvelope
		if err := json.Unmarshal(trimmed, &env); err != nil {
			next.ServeHTTP(w, r)
			return
		}

		switch env.Method {
		case "events/list", "events/subscribe", "events/unsubscribe":
			if len(bytes.TrimSpace(env.ID)) == 0 {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			rpcResp := d.mcpEvents.handleRPC(r.Context(), callerClassFrom(r), env)
			encoded, err := json.Marshal(rpcResp)
			if err != nil {
				http.Error(w, "failed to encode rpc response", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(len(encoded)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(encoded)
			return

		case "initialize", "server/discover":
			rec := newBufferedResponseWriter()
			next.ServeHTTP(rec, r)
			outBody := rec.buf.Bytes()
			if rec.status >= 200 && rec.status < 300 {
				outBody = injectEventsCapabilityResponse(rec.header.Get("Content-Type"), outBody)
			}
			for k, vals := range rec.header {
				if strings.EqualFold(k, "Content-Length") {
					continue
				}
				for _, v := range vals {
					w.Header().Add(k, v)
				}
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(outBody)))
			w.WriteHeader(rec.status)
			_, _ = w.Write(outBody)
			return

		default:
			next.ServeHTTP(w, r)
			return
		}
	})
}

type dotMessageNotifyParams struct {
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	MessageID string `json:"message_id"`
	Seq       int64  `json:"seq"`
	Channel   string `json:"channel"`
	TaskID    string `json:"task_id,omitempty"`
	Sender    string `json:"sender,omitempty"`
	Status    string `json:"status,omitempty"`
	At        string `json:"at"`
}

func (d *Daemon) broadcastDotMessageNotify(msg runtime.DotMessage) {
	if d.hostSrv == nil {
		return
	}
	title := "CodeBridge Message"
	if msg.Sender != "" && msg.Sender != "remote" {
		title = "Message (" + msg.Sender + ")"
	}
	if msg.Status != "" {
		title += " · " + msg.Status
	}
	body := compactOneLine(msg.Summary, 220)
	if err := d.hostSrv.Broadcast(hostipc.MethodNotifyPost, dotMessageNotifyParams{
		Kind:      "host.message.received",
		Title:     title,
		Body:      body,
		MessageID: msg.MessageID,
		Seq:       msg.Seq,
		Channel:   msg.Channel,
		TaskID:    msg.TaskID,
		Sender:    msg.Sender,
		Status:    msg.Status,
		At:        msg.CreatedAt,
	}); err != nil && d.log != nil {
		d.log.Warn("host message notification broadcast failed", "message_id", msg.MessageID, "error", err.Error())
	}
}

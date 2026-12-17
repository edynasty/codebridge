package daemon

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/edynasty/codebridge/internal/mcphub"
)

const maxHookBodyBytes = 512 * 1024

type hookMessageRequest struct {
	Text             string         `json:"text,omitempty"`
	Summary          string         `json:"summary,omitempty"`
	Channel          string         `json:"channel,omitempty"`
	TaskID           string         `json:"task_id,omitempty"`
	Target           string         `json:"target,omitempty"`
	Sender           string         `json:"sender,omitempty"`
	Status           string         `json:"status,omitempty"`
	Metadata         map[string]any `json:"metadata,omitempty"`
	Payload          map[string]any `json:"payload,omitempty"`
	IdempotencyKey   string         `json:"idempotency_key,omitempty"`
	NotifyMac        *bool          `json:"notify_mac,omitempty"`
	DispatchWebhooks *bool          `json:"dispatch_webhooks,omitempty"`
}

func (d *Daemon) embeddedHubEventsMiddleware(localHubID string) func(http.Handler) http.Handler {
	principal := CallerPrincipal{
		ID:        "hub:embedded:" + localHubID,
		Label:     fmt.Sprintf("Embedded Universal MCP Hub (%s)", localHubID),
		Universal: true,
	}
	return func(next http.Handler) http.Handler {
		eventsWrapped := d.handleMCPEventsIngress(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := withCallerClass(r.Context(), CallerRemoteAI)
			ctx = withCallerPrincipal(ctx, principal)
			eventsWrapped.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func (d *Daemon) registerEmbeddedHookRoutes(mux *http.ServeMux, auth *mcphub.Authenticator, guard func(http.Handler) http.Handler) {
	if mux == nil || auth == nil {
		return
	}
	wrap := func(resourcePath string, fn http.HandlerFunc) http.Handler {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := auth.AuthenticateRequest(w, r, resourcePath); !ok {
				return
			}
			fn(w, r)
		})
		if guard != nil {
			return guard(h)
		}
		return h
	}
	mux.Handle("/hooks/message", wrap("/hooks/message", func(w http.ResponseWriter, r *http.Request) {
		d.handleHookMessage(w, r, false)
	}))
	mux.Handle("/hooks/task-complete", wrap("/hooks/task-complete", func(w http.ResponseWriter, r *http.Request) {
		d.handleHookMessage(w, r, true)
	}))
	mux.Handle("/hooks/health", wrap("/hooks/health", d.handleHookHealth))
}

func (d *Daemon) handleHookHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	subsCount := 0
	webhooksCount := 0
	if d.mcpEvents != nil {
		if subs, err := d.mcpEvents.listSubscriptions(r.Context(), false); err == nil {
			subsCount = len(subs)
		}
		if d.mcpEvents.webhooks != nil {
			webhooksCount = d.mcpEvents.webhooks.EnabledCount()
		}
	}
	writeHookJSON(w, http.StatusOK, map[string]any{
		"status":               "ok",
		"messaging_ready":      d.mcpEvents != nil,
		"active_subscriptions": subsCount,
		"enabled_webhooks":     webhooksCount,
		"endpoints":            []string{"/hooks/message", "/hooks/task-complete"},
	})
}

func (d *Daemon) handleHookMessage(w http.ResponseWriter, r *http.Request, taskCompleteAlias bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if d.mcpEvents == nil {
		writeHookJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "host_messages_unwired",
		})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxHookBodyBytes+1))
	if err != nil {
		writeHookJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read request body"})
		return
	}
	if len(body) > maxHookBodyBytes {
		writeHookJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "request body too large"})
		return
	}
	var req hookMessageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeHookJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body: " + err.Error()})
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		text = strings.TrimSpace(req.Summary)
	}
	if text == "" {
		writeHookJSON(w, http.StatusBadRequest, map[string]any{"error": "text or summary is required"})
		return
	}

	channel := strings.TrimSpace(req.Channel)
	if channel == "" {
		if taskCompleteAlias {
			channel = "tasks"
		} else {
			channel = "default"
		}
	}
	status := strings.TrimSpace(req.Status)
	if status == "" {
		if taskCompleteAlias {
			status = "completed"
		} else {
			status = "dispatched"
		}
	}
	sender := strings.TrimSpace(req.Sender)
	if sender == "" {
		sender = "hook"
	}
	meta := req.Metadata
	if len(meta) == 0 && len(req.Payload) > 0 {
		meta = req.Payload
	} else if len(req.Payload) > 0 {
		merged := make(map[string]any, len(meta)+len(req.Payload))
		for k, v := range req.Payload {
			merged[k] = v
		}
		for k, v := range meta {
			merged[k] = v
		}
		meta = merged
	}

	notifyMac := true
	if req.NotifyMac != nil {
		notifyMac = *req.NotifyMac
	}
	dispatchWebhooks := true
	if req.DispatchWebhooks != nil {
		dispatchWebhooks = *req.DispatchWebhooks
	}

	if dispatchWebhooks {
		out, err := d.mcpEvents.dispatchDotMessage(r.Context(), dotSendInput{
			Text:           text,
			Channel:        channel,
			TaskID:         strings.TrimSpace(req.TaskID),
			Target:         strings.TrimSpace(req.Target),
			Sender:         sender,
			Status:         status,
			Metadata:       meta,
			IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
			NotifyMac:      notifyMac,
		}, sender)
		if err != nil {
			writeHookJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeHookJSON(w, http.StatusOK, out)
		return
	}

	// Inbound-only hook (persists inbound message, wakes local message_wait, optionally notifies Mac).
	saved, err := d.mcpEvents.receiveDotReplyWithNotify(r.Context(), dotReplyInput{
		TaskID:         strings.TrimSpace(req.TaskID),
		Channel:        channel,
		Sender:         sender,
		Status:         status,
		Summary:        text,
		Payload:        meta,
		IdempotencyKey: strings.TrimSpace(req.IdempotencyKey),
	}, notifyMac)
	if err != nil {
		writeHookJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeHookJSON(w, http.StatusOK, saved)
}

func writeHookJSON(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "json encode error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

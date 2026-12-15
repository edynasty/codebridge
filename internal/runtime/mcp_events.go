package runtime

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxRetainedDotMessages bounds the dot_messages ledger size.
	MaxRetainedDotMessages = 2000

	maxDotChannelBytes = 128
	maxDotIDBytes      = 128
	maxDotSummaryBytes = 65536
	maxDotPayloadBytes = 65536
	maxDotErrorBytes   = 1024
)

// MCPEventSubscription is one persisted MCP Events webhook subscription.
// SigningSecret and PrevSigningSecret must never be returned to callers or logs.
type MCPEventSubscription struct {
	ID                 string
	CallerClass        string
	PrincipalID        string
	EventName          string
	ArgsJSON           string
	CallbackURL        string
	SigningSecret      string
	PrevSigningSecret  string
	PrevSecretUntilMS  int64
	ExpiresAtMS        *int64
	CreatedMS          int64
	UpdatedMS          int64
	LastDeliveredMS    int64
	LastDeliveryStatus int
	LastDeliveryError  string
	DeliveryCount      int64
}

// MCPEventSubscriptionView is the redacted operator/tool view of a subscription.
type MCPEventSubscriptionView struct {
	ID                 string         `json:"id"`
	CallerClass        string         `json:"caller_class"`
	PrincipalID        string         `json:"principal_id"`
	EventName          string         `json:"event_name"`
	Arguments          map[string]any `json:"arguments"`
	CallbackURL        string         `json:"callback_url"`
	ExpiresAt          string         `json:"expires_at,omitempty"`
	Expired            bool           `json:"expired"`
	CreatedAt          string         `json:"created_at"`
	UpdatedAt          string         `json:"updated_at"`
	LastDeliveredAt    string         `json:"last_delivered_at,omitempty"`
	LastDeliveryStatus int            `json:"last_delivery_status,omitempty"`
	LastDeliveryError  string         `json:"last_delivery_error,omitempty"`
	DeliveryCount      int64          `json:"delivery_count"`
}

// View converts a stored subscription into a secret-free display struct.
func (s MCPEventSubscription) View(now time.Time) MCPEventSubscriptionView {
	args := map[string]any{}
	if strings.TrimSpace(s.ArgsJSON) != "" {
		_ = json.Unmarshal([]byte(s.ArgsJSON), &args)
	}
	v := MCPEventSubscriptionView{
		ID:                 s.ID,
		CallerClass:        s.CallerClass,
		PrincipalID:        s.PrincipalID,
		EventName:          s.EventName,
		Arguments:          args,
		CallbackURL:        s.CallbackURL,
		CreatedAt:          time.UnixMilli(s.CreatedMS).UTC().Format(time.RFC3339),
		UpdatedAt:          time.UnixMilli(s.UpdatedMS).UTC().Format(time.RFC3339),
		LastDeliveryStatus: s.LastDeliveryStatus,
		LastDeliveryError:  s.LastDeliveryError,
		DeliveryCount:      s.DeliveryCount,
	}
	if s.ExpiresAtMS != nil {
		v.ExpiresAt = time.UnixMilli(*s.ExpiresAtMS).UTC().Format(time.RFC3339)
		v.Expired = *s.ExpiresAtMS <= now.UnixMilli()
	}
	if s.LastDeliveredMS > 0 {
		v.LastDeliveredAt = time.UnixMilli(s.LastDeliveredMS).UTC().Format(time.RFC3339)
	}
	return v
}

// DotMessage is one persisted outbound dispatch or inbound Dot/subagent message.
type DotMessage struct {
	Seq            int64          `json:"seq"`
	MessageID      string         `json:"message_id"`
	Direction      string         `json:"direction"`
	Channel        string         `json:"channel"`
	TaskID         string         `json:"task_id,omitempty"`
	TargetSubagent string         `json:"target,omitempty"`
	Sender         string         `json:"sender,omitempty"`
	Status         string         `json:"status,omitempty"`
	Summary        string         `json:"summary"`
	PayloadJSON    string         `json:"-"`
	Payload        map[string]any `json:"payload,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	EventID        string         `json:"event_id,omitempty"`
	DeliveredCount int            `json:"delivered_count,omitempty"`
	FailedCount    int            `json:"failed_count,omitempty"`
	DeliveryError  string         `json:"delivery_error,omitempty"`
	CreatedMS      int64          `json:"created_ms"`
	CreatedAt      string         `json:"created_at"`
}

// DotMessageListArgs filters ListDotMessages queries.
type DotMessageListArgs struct {
	Direction string `json:"direction,omitempty"`
	Channel   string `json:"channel,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	AfterSeq  int64  `json:"after_seq,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	b := []byte(s[:maxBytes])
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

func newDotMessageID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "msg_" + hex.EncodeToString(buf[:]), nil
}

// UpsertMCPEventSubscription inserts or refreshes a subscription idempotently.
// When an existing subscription refreshes with a different signing secret, the
// previous secret is retained for secretRotationWindow so dual-signed requests
// bridge in-flight rotation smoothly.
func (s *Store) UpsertMCPEventSubscription(ctx context.Context, sub MCPEventSubscription, secretRotationWindow time.Duration) (MCPEventSubscription, error) {
	if s == nil {
		return MCPEventSubscription{}, errors.New("runtime: store is nil")
	}
	if !strings.HasPrefix(sub.ID, "sub_") {
		return MCPEventSubscription{}, errors.New("runtime: subscription id must start with sub_")
	}
	nowMS := time.Now().UnixMilli()
	if sub.ArgsJSON == "" {
		sub.ArgsJSON = "{}"
	}
	if secretRotationWindow <= 0 {
		secretRotationWindow = 10 * time.Minute
	}

	var saved MCPEventSubscription
	err := s.UpdateContext(ctx, func(t *Tx) error {
		tx := t.tx
		var existingSecret string
		var existingCreatedMS, existingLastDeliveredMS, existingDeliveryCount int64
		var existingLastStatus int
		var existingLastErr string
		err := tx.QueryRowContext(ctx, `
			SELECT signing_secret, created_ms, last_delivered_ms, last_delivery_status, last_delivery_error, delivery_count
			FROM mcp_event_subscriptions WHERE id = ?`, sub.ID).Scan(
			&existingSecret, &existingCreatedMS, &existingLastDeliveredMS, &existingLastStatus, &existingLastErr, &existingDeliveryCount,
		)
		var expiresArg any
		if sub.ExpiresAtMS != nil {
			expiresArg = *sub.ExpiresAtMS
		}
		if errors.Is(err, sql.ErrNoRows) {
			sub.CreatedMS = nowMS
			sub.UpdatedMS = nowMS
			sub.PrevSigningSecret = ""
			sub.PrevSecretUntilMS = 0
			_, err = tx.ExecContext(ctx, `
				INSERT INTO mcp_event_subscriptions (
					id, caller_class, principal_id, event_name, args_json, callback_url,
					signing_secret, prev_signing_secret, prev_secret_until_ms, expires_at_ms,
					created_ms, updated_ms
				) VALUES (?, ?, ?, ?, ?, ?, ?, '', 0, ?, ?, ?)`,
				sub.ID, sub.CallerClass, sub.PrincipalID, sub.EventName, sub.ArgsJSON, sub.CallbackURL,
				sub.SigningSecret, expiresArg, sub.CreatedMS, sub.UpdatedMS,
			)
			if err != nil {
				return fmt.Errorf("runtime: insert mcp_event_subscription: %w", err)
			}
			saved = sub
			return nil
		}
		if err != nil {
			return fmt.Errorf("runtime: lookup mcp_event_subscription: %w", err)
		}

		prevSecret := ""
		prevUntil := int64(0)
		if existingSecret != "" && existingSecret != sub.SigningSecret {
			prevSecret = existingSecret
			prevUntil = nowMS + secretRotationWindow.Milliseconds()
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE mcp_event_subscriptions
			SET caller_class = ?, principal_id = ?, event_name = ?, args_json = ?, callback_url = ?,
				signing_secret = ?, prev_signing_secret = ?, prev_secret_until_ms = ?, expires_at_ms = ?,
				updated_ms = ?
			WHERE id = ?`,
			sub.CallerClass, sub.PrincipalID, sub.EventName, sub.ArgsJSON, sub.CallbackURL,
			sub.SigningSecret, prevSecret, prevUntil, expiresArg, nowMS, sub.ID,
		)
		if err != nil {
			return fmt.Errorf("runtime: update mcp_event_subscription: %w", err)
		}
		saved = sub
		saved.PrevSigningSecret = prevSecret
		saved.PrevSecretUntilMS = prevUntil
		saved.CreatedMS = existingCreatedMS
		saved.UpdatedMS = nowMS
		saved.LastDeliveredMS = existingLastDeliveredMS
		saved.LastDeliveryStatus = existingLastStatus
		saved.LastDeliveryError = existingLastErr
		saved.DeliveryCount = existingDeliveryCount
		return nil
	})
	return saved, err
}

// DeleteMCPEventSubscription removes a subscription idempotently. When
// principalID is non-empty, deletion is authorized strictly against that owner.
func (s *Store) DeleteMCPEventSubscription(ctx context.Context, principalID, id string) (bool, error) {
	if s == nil {
		return false, errors.New("runtime: store is nil")
	}
	var deleted bool
	err := s.UpdateContext(ctx, func(t *Tx) error {
		tx := t.tx
		var res sql.Result
		var err error
		if strings.TrimSpace(principalID) != "" {
			res, err = tx.ExecContext(ctx, `DELETE FROM mcp_event_subscriptions WHERE id = ? AND principal_id = ?`, id, principalID)
		} else {
			res, err = tx.ExecContext(ctx, `DELETE FROM mcp_event_subscriptions WHERE id = ?`, id)
		}
		if err != nil {
			return fmt.Errorf("runtime: delete mcp_event_subscription: %w", err)
		}
		n, _ := res.RowsAffected()
		deleted = n > 0
		return nil
	})
	return deleted, err
}

// ListMCPEventSubscriptions returns persisted subscriptions, optionally filtered
// by eventName and active (non-expired) status.
func (s *Store) ListMCPEventSubscriptions(ctx context.Context, eventName string, activeOnly bool, now time.Time) ([]MCPEventSubscription, error) {
	if s == nil {
		return nil, errors.New("runtime: store is nil")
	}
	if now.IsZero() {
		now = time.Now()
	}
	nowMS := now.UnixMilli()

	var out []MCPEventSubscription
	var where []string
	var args []any
	if strings.TrimSpace(eventName) != "" {
		where = append(where, "event_name = ?")
		args = append(args, strings.TrimSpace(eventName))
	}
	if activeOnly {
		where = append(where, "(expires_at_ms IS NULL OR expires_at_ms > ?)")
		args = append(args, nowMS)
	}
	q := `SELECT id, caller_class, principal_id, event_name, args_json, callback_url,
		signing_secret, prev_signing_secret, prev_secret_until_ms, expires_at_ms,
		created_ms, updated_ms, last_delivered_ms, last_delivery_status, last_delivery_error, delivery_count
		FROM mcp_event_subscriptions`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY updated_ms DESC, id ASC"
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("runtime: list mcp_event_subscriptions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sub MCPEventSubscription
		var exp sql.NullInt64
		if err := rows.Scan(
			&sub.ID, &sub.CallerClass, &sub.PrincipalID, &sub.EventName, &sub.ArgsJSON, &sub.CallbackURL,
			&sub.SigningSecret, &sub.PrevSigningSecret, &sub.PrevSecretUntilMS, &exp,
			&sub.CreatedMS, &sub.UpdatedMS, &sub.LastDeliveredMS, &sub.LastDeliveryStatus, &sub.LastDeliveryError, &sub.DeliveryCount,
		); err != nil {
			return nil, fmt.Errorf("runtime: scan mcp_event_subscription: %w", err)
		}
		if exp.Valid {
			v := exp.Int64
			sub.ExpiresAtMS = &v
		}
		out = append(out, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// RecordMCPEventDelivery updates delivery telemetry on one subscription.
func (s *Store) RecordMCPEventDelivery(ctx context.Context, id string, status int, errMsg string, at time.Time) error {
	if s == nil {
		return errors.New("runtime: store is nil")
	}
	if at.IsZero() {
		at = time.Now()
	}
	errMsg = truncateUTF8Bytes(strings.TrimSpace(errMsg), maxDotErrorBytes)
	return s.UpdateContext(ctx, func(t *Tx) error {
		tx := t.tx
		inc := int64(0)
		if status >= 200 && status < 300 {
			inc = 1
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE mcp_event_subscriptions
			SET last_delivered_ms = ?, last_delivery_status = ?, last_delivery_error = ?,
				delivery_count = delivery_count + ?
			WHERE id = ?`,
			at.UnixMilli(), status, errMsg, inc, id,
		)
		return err
	})
}

func hydrateDotMessage(m *DotMessage) {
	m.CreatedAt = time.UnixMilli(m.CreatedMS).UTC().Format(time.RFC3339)
	if strings.TrimSpace(m.PayloadJSON) != "" && strings.TrimSpace(m.PayloadJSON) != "{}" {
		var p map[string]any
		if err := json.Unmarshal([]byte(m.PayloadJSON), &p); err == nil && len(p) > 0 {
			m.Payload = p
		}
	}
}

func scanDotMessage(scanner interface{ Scan(...any) error }) (DotMessage, error) {
	var m DotMessage
	err := scanner.Scan(
		&m.Seq, &m.MessageID, &m.Direction, &m.Channel, &m.TaskID, &m.TargetSubagent,
		&m.Sender, &m.Status, &m.Summary, &m.PayloadJSON, &m.IdempotencyKey, &m.EventID,
		&m.DeliveredCount, &m.FailedCount, &m.DeliveryError, &m.CreatedMS,
	)
	if err != nil {
		return DotMessage{}, err
	}
	hydrateDotMessage(&m)
	return m, nil
}

// RecordDotMessage persists an outbound or inbound Dot/subagent message.
// When IdempotencyKey is non-empty and already recorded for the same direction,
// the existing record is returned with duplicate=true.
func (s *Store) RecordDotMessage(ctx context.Context, msg DotMessage) (DotMessage, bool, error) {
	if s == nil {
		return DotMessage{}, false, errors.New("runtime: store is nil")
	}
	if msg.Direction != "outbound" && msg.Direction != "inbound" {
		return DotMessage{}, false, errors.New("runtime: invalid dot message direction")
	}
	msg.Channel = truncateUTF8Bytes(strings.TrimSpace(msg.Channel), maxDotChannelBytes)
	if msg.Channel == "" {
		msg.Channel = "default"
	}
	msg.TaskID = truncateUTF8Bytes(strings.TrimSpace(msg.TaskID), maxDotIDBytes)
	msg.TargetSubagent = truncateUTF8Bytes(strings.TrimSpace(msg.TargetSubagent), maxDotIDBytes)
	msg.Sender = truncateUTF8Bytes(strings.TrimSpace(msg.Sender), maxDotIDBytes)
	msg.Status = truncateUTF8Bytes(strings.TrimSpace(msg.Status), 64)
	msg.Summary = truncateUTF8Bytes(msg.Summary, maxDotSummaryBytes)
	msg.IdempotencyKey = truncateUTF8Bytes(strings.TrimSpace(msg.IdempotencyKey), 256)
	msg.EventID = truncateUTF8Bytes(strings.TrimSpace(msg.EventID), maxDotIDBytes)
	msg.DeliveryError = truncateUTF8Bytes(strings.TrimSpace(msg.DeliveryError), maxDotErrorBytes)
	if strings.TrimSpace(msg.PayloadJSON) == "" {
		if len(msg.Payload) > 0 {
			if raw, err := json.Marshal(msg.Payload); err == nil {
				msg.PayloadJSON = string(raw)
			}
		}
		if strings.TrimSpace(msg.PayloadJSON) == "" {
			msg.PayloadJSON = "{}"
		}
	}
	if len(msg.PayloadJSON) > maxDotPayloadBytes {
		msg.PayloadJSON = "{}"
	}
	if msg.MessageID == "" {
		id, err := newDotMessageID()
		if err != nil {
			return DotMessage{}, false, err
		}
		msg.MessageID = id
	}
	if msg.CreatedMS <= 0 {
		msg.CreatedMS = time.Now().UnixMilli()
	}

	var saved DotMessage
	var duplicate bool
	err := s.UpdateContext(ctx, func(t *Tx) error {
		tx := t.tx
		if msg.IdempotencyKey != "" {
			row := tx.QueryRowContext(ctx, `
				SELECT id, message_id, direction, channel, task_id, target_subagent,
					sender, status, summary, payload_json, idempotency_key, event_id,
					delivered_count, failed_count, delivery_error, created_ms
				FROM dot_messages
				WHERE direction = ? AND idempotency_key = ?`, msg.Direction, msg.IdempotencyKey)
			existing, err := scanDotMessage(row)
			if err == nil {
				saved = existing
				duplicate = true
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("runtime: check dot_message idempotency: %w", err)
			}
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO dot_messages (
				message_id, direction, channel, task_id, target_subagent,
				sender, status, summary, payload_json, idempotency_key, event_id,
				delivered_count, failed_count, delivery_error, created_ms
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			msg.MessageID, msg.Direction, msg.Channel, msg.TaskID, msg.TargetSubagent,
			msg.Sender, msg.Status, msg.Summary, msg.PayloadJSON, msg.IdempotencyKey, msg.EventID,
			msg.DeliveredCount, msg.FailedCount, msg.DeliveryError, msg.CreatedMS,
		)
		if err != nil {
			return fmt.Errorf("runtime: insert dot_message: %w", err)
		}
		seq, _ := res.LastInsertId()
		msg.Seq = seq
		hydrateDotMessage(&msg)
		saved = msg

		if _, err := tx.ExecContext(ctx, `
			DELETE FROM dot_messages
			WHERE id NOT IN (
				SELECT id FROM dot_messages ORDER BY id DESC LIMIT ?
			)`, MaxRetainedDotMessages); err != nil {
			return fmt.Errorf("runtime: prune dot_messages: %w", err)
		}
		return nil
	})
	return saved, duplicate, err
}

// UpdateDotMessageDelivery updates webhook delivery counts and last error for an outbound message.
func (s *Store) UpdateDotMessageDelivery(ctx context.Context, messageID string, delivered, failed int, errMsg string) error {
	if s == nil {
		return errors.New("runtime: store is nil")
	}
	errMsg = truncateUTF8Bytes(strings.TrimSpace(errMsg), maxDotErrorBytes)
	return s.UpdateContext(ctx, func(t *Tx) error {
		_, err := t.tx.ExecContext(ctx, `
			UPDATE dot_messages
			SET delivered_count = ?, failed_count = ?, delivery_error = ?
			WHERE message_id = ?`,
			delivered, failed, errMsg, messageID,
		)
		return err
	})
}

// GetDotMessage loads one persisted message by message_id.
func (s *Store) GetDotMessage(ctx context.Context, messageID string) (DotMessage, error) {
	if s == nil {
		return DotMessage{}, errors.New("runtime: store is nil")
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT id, message_id, direction, channel, task_id, target_subagent,
			sender, status, summary, payload_json, idempotency_key, event_id,
			delivered_count, failed_count, delivery_error, created_ms
		FROM dot_messages WHERE message_id = ?`, strings.TrimSpace(messageID))
	m, err := scanDotMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return DotMessage{}, ErrNotFound
	}
	if err != nil {
		return DotMessage{}, fmt.Errorf("runtime: get dot_message: %w", err)
	}
	return m, nil
}

// ListDotMessages returns messages ordered newest-first (or oldest-first when AfterSeq > 0).
func (s *Store) ListDotMessages(ctx context.Context, in DotMessageListArgs) ([]DotMessage, error) {
	if s == nil {
		return nil, errors.New("runtime: store is nil")
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	var out []DotMessage
	var where []string
	var args []any
	dir := strings.ToLower(strings.TrimSpace(in.Direction))
	if dir == "inbound" || dir == "outbound" {
		where = append(where, "direction = ?")
		args = append(args, dir)
	}
	if ch := strings.TrimSpace(in.Channel); ch != "" {
		where = append(where, "channel = ?")
		args = append(args, ch)
	}
	if tid := strings.TrimSpace(in.TaskID); tid != "" {
		where = append(where, "task_id = ?")
		args = append(args, tid)
	}
	order := "ORDER BY id DESC"
	if in.AfterSeq > 0 {
		where = append(where, "id > ?")
		args = append(args, in.AfterSeq)
		order = "ORDER BY id ASC"
	}
	q := `SELECT id, message_id, direction, channel, task_id, target_subagent,
		sender, status, summary, payload_json, idempotency_key, event_id,
		delivered_count, failed_count, delivery_error, created_ms
		FROM dot_messages`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " " + order + " LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("runtime: list dot_messages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanDotMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("runtime: scan dot_message: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ClearDotMessagesByChannel permanently deletes persisted dot_messages belonging
// to the given channel (matching empty channel rows when clearing "default").
func (s *Store) ClearDotMessagesByChannel(ctx context.Context, channel string) (int64, error) {
	if s == nil {
		return 0, errors.New("runtime: store is nil")
	}
	ch := strings.TrimSpace(channel)
	if ch == "" {
		return 0, errors.New("runtime: channel is required")
	}
	var deleted int64
	err := s.UpdateContext(ctx, func(t *Tx) error {
		tx := t.tx
		var res sql.Result
		var execErr error
		if ch == "default" {
			res, execErr = tx.ExecContext(ctx, `DELETE FROM dot_messages WHERE channel = ? OR channel = ''`, ch)
		} else {
			res, execErr = tx.ExecContext(ctx, `DELETE FROM dot_messages WHERE channel = ?`, ch)
		}
		if execErr != nil {
			return fmt.Errorf("runtime: clear dot_messages for channel %q: %w", ch, execErr)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("runtime: clear dot_messages rows affected: %w", err)
		}
		deleted = n
		return nil
	})
	return deleted, err
}

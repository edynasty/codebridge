package runtime

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Computer broker operations: the durable side of the Phase 1 LOCAL Computer
// engine. The daemon creates and mutates ComputerSession records here; the
// volatile arbiter lives in CodeBridge.app and reconciles through the
// acknowledged computer.state report path (ApplyComputerState).
//
// Division of labor (architecture §5.7, §11): these helpers own domain
// identity, grants, leases and journaling of broker-initiated transitions.
// They never fabricate arbiter authority: controller fields written here are
// only the conservative reset (controller none), and every volatile
// controller change arrives afterwards through a report, which the store
// validates and fences by epoch.

// ErrComputerSessionExists is returned when creating an id that already exists.
var ErrComputerSessionExists = errors.New("runtime: computer session already exists")

// ComputerSessionSpec is the broker's creation input.
type ComputerSessionSpec struct {
	ID           string
	SessionID    string
	RunID        string // optional
	Target       string
	CanObserve   bool
	CanInput     bool
	GrantedVerbs []Verb
	AppSelectors []string
	LeaseHolder  string
	LeaseExpires time.Time
}

// ResolveSession returns the Session with the given id, creating it as an
// open local_mcp session when it does not exist yet (the caller class owns
// the id namespace; a session id alone never authorizes anything).
func (s *Store) ResolveSession(id, callerClass string) (Session, error) {
	if err := checkID(id, idSession); err != nil {
		return Session{}, err
	}
	now := time.Now()
	var out Session
	err := s.Update(func(t *Tx) error {
		if existing, err := t.GetSession(id); err == nil && existing != nil {
			out = *existing
			return nil
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		created := Session{
			ID:          id,
			CallerClass: CallerClass(callerClass),
			Status:      SessionOpen,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if created.CallerClass == "" {
			created.CallerClass = CallerLocalMCP
		}
		if err := t.PutSession(created); err != nil {
			return err
		}
		out = created
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return out, nil
}

// CreateComputerSession creates the durable ComputerSession (state starting,
// controller none, human hold false) and journals computer.session.opened in
// one transaction. The id must be new; sessions are never resurrected.
func (s *Store) CreateComputerSession(spec ComputerSessionSpec) (ComputerSession, error) {
	if err := checkID(spec.ID, idComputerSession); err != nil {
		return ComputerSession{}, err
	}
	if err := checkID(spec.SessionID, idSession); err != nil {
		return ComputerSession{}, err
	}
	if spec.RunID != "" {
		if err := checkID(spec.RunID, idRun); err != nil {
			return ComputerSession{}, err
		}
	}
	if spec.Target == "" {
		return ComputerSession{}, errors.New("runtime: computer session requires a target")
	}
	now := time.Now()
	created := ComputerSession{
		ID:              spec.ID,
		SessionID:       spec.SessionID,
		RunID:           spec.RunID,
		Target:          spec.Target,
		State:           ComputerStarting,
		Controller:      Controller{Kind: ControllerNone},
		ControllerEpoch: 0,
		ArbiterInstance: "",
		LeaseHolder:     spec.LeaseHolder,
		LeaseExpiresAt:  spec.LeaseExpires,
		CanObserve:      spec.CanObserve,
		CanInput:        spec.CanInput,
		GrantedVerbs:    append([]Verb(nil), spec.GrantedVerbs...),
		AppSelectors:    append([]string(nil), spec.AppSelectors...),
		HumanHold:       false,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	err := s.Update(func(t *Tx) error {
		if existing, err := t.GetComputerSession(spec.ID); err == nil && existing != nil {
			return ErrComputerSessionExists
		} else if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := t.PutComputerSession(created); err != nil {
			return err
		}
		_, err := t.AppendEvent(Event{
			Stream:    StreamComputer(spec.ID),
			At:        now,
			SessionID: spec.SessionID,
			Source:    SourceComputer,
			Kind:      "computer.session.opened",
			Channel:   ExecutionInteractive,
			Payload:   computerBrokerPayload(created, "opened"),
		})
		return err
	})
	if err != nil {
		return ComputerSession{}, err
	}
	return created, nil
}

// ComputerSessionEventKind selects a broker transition for
// RecordComputerSessionEvent.
type ComputerSessionEventKind string

const (
	ComputerSessionActivated ComputerSessionEventKind = "computer.session.active"
	ComputerSessionActed     ComputerSessionEventKind = "computer.action"
	ComputerSessionObserved  ComputerSessionEventKind = "computer.observed"
	ComputerSessionFailed    ComputerSessionEventKind = "computer.session.failed"
	ComputerSessionClosedBy  ComputerSessionEventKind = "computer.session.closed"
)

// RecordComputerSessionEvent appends a broker lifecycle event on the
// session's stream inside one transaction. It mutates nothing; durable state
// changes come from the report path or from a close transition.
func (s *Store) RecordComputerSessionEvent(id string, kind ComputerSessionEventKind, payload string) error {
	if err := checkID(id, idComputerSession); err != nil {
		return err
	}
	if kind == "" {
		return errors.New("runtime: computer session event requires a kind")
	}
	return s.Update(func(t *Tx) error {
		session, err := t.GetComputerSession(id)
		if err != nil {
			return err
		}
		_, err = t.AppendEvent(Event{
			Stream:    StreamComputer(id),
			At:        time.Now(),
			SessionID: session.SessionID,
			Source:    SourceComputer,
			Kind:      string(kind),
			Channel:   ExecutionInteractive,
			Payload:   payload,
		})
		return err
	})
}

// CloseComputerSession marks the session terminal (state closed, controller
// none, epoch advanced, lease and frame cleared, human hold set so it can
// never resurrect) and journals computer.session.closed in one transaction.
func (s *Store) CloseComputerSession(id string) (ComputerSession, error) {
	if err := checkID(id, idComputerSession); err != nil {
		return ComputerSession{}, err
	}
	var out ComputerSession
	err := s.Update(func(t *Tx) error {
		session, err := t.GetComputerSession(id)
		if err != nil {
			return err
		}
		if session.State == ComputerClosed || session.State == ComputerFailed {
			out = *session
			return nil
		}
		now := time.Now()
		updated := *session
		updated.State = ComputerClosed
		updated.Controller = Controller{Kind: ControllerNone}
		updated.ControllerEpoch++
		updated.HumanHold = true
		updated.UpdatedAt = now
		clearComputerAuthority(&updated)
		if err := t.PutComputerSession(updated); err != nil {
			return err
		}
		if _, err := t.AppendEvent(Event{
			Stream:    StreamComputer(id),
			At:        now,
			SessionID: updated.SessionID,
			Source:    SourceComputer,
			Kind:      "computer.session.closed",
			Channel:   ExecutionInteractive,
			Payload:   computerBrokerPayload(updated, "closed"),
		}); err != nil {
			return err
		}
		out = updated
		return nil
	})
	if err != nil {
		return ComputerSession{}, err
	}
	return out, nil
}

// computerBrokerPayload renders a bounded metadata payload for broker
// lifecycle events. Frames never carry pixels; this stays metadata-only.
func computerBrokerPayload(c ComputerSession, action string) string {
	payload := fmt.Sprintf(
		`{"action":%q,"state":%q,"controller":%q,"controller_epoch":%d,"geometry_generation":%d,"human_hold":%t,"verbs":%d,"lease_holder":%q}`,
		action, c.State, c.Controller.Kind, c.ControllerEpoch, c.GeometryGeneration,
		c.HumanHold, len(c.GrantedVerbs), c.LeaseHolder,
	)
	const maxPayload = 512
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	return payload
}

func validateStandaloneSessionParams(class CallerClass, principalID, title string) (string, string, error) {
	switch class {
	case CallerLocalUI, CallerLocalMCP, CallerRemoteAI:
	default:
		return "", "", errors.New("runtime: invalid standalone session caller class")
	}
	principalID = strings.TrimSpace(principalID)
	if principalID == "" || len(principalID) > 512 {
		return "", "", errors.New("runtime: invalid standalone session principal")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Desktop Session"
	}
	if len(title) > 128 {
		return "", "", errors.New("runtime: standalone session title too long")
	}
	return principalID, title, nil
}

func newStandaloneSessionLocked(tx *Tx, class CallerClass, principalID, title string, now time.Time) (Session, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Session{}, fmt.Errorf("runtime: generate standalone session id: %w", err)
	}
	ses := Session{
		ID:          "ses_" + hex.EncodeToString(b[:]),
		ProjectID:   "",
		Title:       title,
		CallerClass: class,
		PrincipalID: principalID,
		Status:      SessionOpen,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := tx.PutSession(ses); err != nil {
		return Session{}, err
	}
	if _, err := tx.AppendEvent(Event{
		Stream:    StreamSession(ses.ID),
		SessionID: ses.ID,
		ProjectID: "",
		Source:    SourceRuntime,
		Kind:      "session.opened",
		At:        now,
		Payload:   `{"status":"open","standalone":true}`,
	}); err != nil {
		return Session{}, err
	}
	return ses, nil
}

// OpenStandaloneSession creates a new open principal-owned Session without a Project binding.
func (s *Store) OpenStandaloneSession(ctx context.Context, class CallerClass, principalID, title string) (Session, error) {
	principalID, title, err := validateStandaloneSessionParams(class, principalID, title)
	if err != nil {
		return Session{}, err
	}
	var out Session
	err = s.UpdateContext(ctx, func(tx *Tx) error {
		created, err := newStandaloneSessionLocked(tx, class, principalID, title, s.now().UTC())
		if err != nil {
			return err
		}
		out = created
		return nil
	})
	return out, err
}

// ResolvePrincipalDesktopSession reuses the most recently updated open standalone
// Session owned by (class, principalID), or creates one atomically if none exists.
func (s *Store) ResolvePrincipalDesktopSession(ctx context.Context, class CallerClass, principalID, title string) (Session, error) {
	principalID, title, err := validateStandaloneSessionParams(class, principalID, title)
	if err != nil {
		return Session{}, err
	}
	var out Session
	err = s.UpdateContext(ctx, func(tx *Tx) error {
		existing, err := scanSession(tx.tx.QueryRow(`SELECT id, project_id, title, caller_class, principal_id, external_conversation, status, created_at, updated_at
			FROM sessions
			WHERE caller_class = ? AND principal_id = ? AND status = 'open' AND (project_id IS NULL OR project_id = '')
			ORDER BY updated_at DESC, id DESC
			LIMIT 1`, string(class), principalID))
		if err == nil {
			out = *existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("runtime: resolve standalone desktop session: %w", err)
		}
		created, err := newStandaloneSessionLocked(tx, class, principalID, title, s.now().UTC())
		if err != nil {
			return err
		}
		out = created
		return nil
	})
	return out, err
}

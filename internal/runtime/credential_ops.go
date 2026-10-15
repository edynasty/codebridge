package runtime

// Phase 1.6 Slice 4 — website credential metadata (design §7, §11).
//
// Credentials are durable METADATA records of Keychain-backed website
// secrets: (sec_id, label, canonical exact HTTPS origin, keychain_ref,
// revision, lifecycle, timestamps). Secret material (username/password)
// NEVER lives in SQLite — the Keychain payload holds it under a
// daemon-scoped service name carrying the store install id. The id is
// authority-free: authorization lives in secret.read Policy grants whose
// selector names the credential id.
//
// SQLite and the Keychain are not transactional together, so every mutation
// is staged: the store row is committed FIRST (staged/updating/deleting),
// the Keychain effect follows the commit, and the row is finalized (ready /
// deleted) only after the Keychain operation succeeded. An interrupted
// stage is resolved by the daemon's restart recovery fail-closed:
//
//   - staged   -> the create never finished: the Keychain item (if any) is
//                 an orphan of an interrupted create and is purged; the row
//                 becomes unavailable (never ready, never adopted);
//   - updating -> the Keychain content is uncertain (old or new): the item
//                 is purged and the row becomes unavailable — an uncertain
//                 secret is never trusted;
//   - deleting -> the delete is retried (idempotent) and the row becomes
//                 deleted.
//
// A restore of an older backup orphans Keychain items created later; the
// recovery sweep enumerates the daemon-scoped namespace and deletes items
// with no store reference — unknown items are never adopted (design §11).

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CredentialLifecycle is the staged lifecycle of one credential record.
type CredentialLifecycle string

const (
	// CredentialStaged: the create row is committed; the Keychain write has
	// not completed. Never fillable.
	CredentialStaged CredentialLifecycle = "staged"
	// CredentialReady: metadata and Keychain item agree. The only fillable
	// state.
	CredentialReady CredentialLifecycle = "ready"
	// CredentialUpdating: an update bumped the revision and staged the new
	// Keychain content; the outcome is uncertain until finalized. Never
	// fillable.
	CredentialUpdating CredentialLifecycle = "updating"
	// CredentialDeleting: the tombstone is staged; the Keychain purge has
	// not completed. Never fillable.
	CredentialDeleting CredentialLifecycle = "deleting"
	// CredentialDeleted: terminal tombstone. The row is kept for audit; the
	// id is never reused.
	CredentialDeleted CredentialLifecycle = "deleted"
	// CredentialUnavailable: fail-closed terminal-for-use state after an
	// interrupted create/update (uncertain Keychain content). The item is
	// purged; a human must delete and re-enter.
	CredentialUnavailable CredentialLifecycle = "unavailable"
)

// Credential is one durable website-credential metadata record. It carries
// NO secret material, ever.
type Credential struct {
	ID          string
	Label       string
	Origin      string // canonical exact HTTPS origin: https://host:port
	KeychainRef string // account name in the daemon-scoped Keychain service
	Revision    int64
	Lifecycle   CredentialLifecycle
	Reason      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Credential journal kinds (stream system, source runtime). Payloads carry
// the credential id, lifecycle, revision and reason ONLY: labels and origins
// are local metadata, not event payloads, and secrets never enter the
// Journal (design §10).
const (
	SecretCreated     = "secret.created"
	SecretUpdated     = "secret.updated"
	SecretDeleted     = "secret.deleted"
	SecretUnavailable = "secret.unavailable"
)

// credentialColumns is the shared column list.
const credentialColumns = `id, label, origin, keychain_ref, revision, lifecycle, reason, created_ms, updated_ms`

// NewCredentialID mints a sec_ id with 128 random bits.
func NewCredentialID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("runtime: credential id: %w", err)
	}
	return idCredential + hex.EncodeToString(buf[:]), nil
}

// CredentialUsable reports whether the lifecycle may serve a secure fill.
func CredentialUsable(lifecycle CredentialLifecycle) bool {
	return lifecycle == CredentialReady
}

// ErrConflict reports an optimistic-concurrency refusal: the durable revision
// no longer matches the expected_revision the caller cited.
var ErrConflict = errors.New("runtime: credential revision conflict")

// scanCredential reads one row from the shared column list.
func scanCredential(row interface {
	Scan(dest ...any) error
}) (Credential, error) {
	var c Credential
	var lifecycle, reason string
	var createdMS, updatedMS int64
	err := row.Scan(&c.ID, &c.Label, &c.Origin, &c.KeychainRef, &c.Revision,
		&lifecycle, &reason, &createdMS, &updatedMS)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Credential{}, ErrNotFound
		}
		return Credential{}, fmt.Errorf("runtime: scan credential: %w", err)
	}
	c.Lifecycle = CredentialLifecycle(lifecycle)
	c.Reason = reason
	c.CreatedAt = timeFromMS(createdMS)
	c.UpdatedAt = timeFromMS(updatedMS)
	return c, nil
}

// credentialPayload renders the bounded journal payload: id, lifecycle,
// revision and reason only. Never a label, an origin, or secret material.
func credentialPayload(c Credential, note string) string {
	parts := []string{
		`"credential_id":` + quoteJSON(c.ID),
		`"lifecycle":` + quoteJSON(string(c.Lifecycle)),
		`"revision":` + fmt.Sprintf("%d", c.Revision),
	}
	if c.Reason != "" {
		parts = append(parts, `"reason":`+quoteJSON(boundCredentialText(c.Reason, 64)))
	}
	if note != "" {
		parts = append(parts, `"note":`+quoteJSON(boundCredentialText(note, 128)))
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// boundCredentialText truncates s to at most limit bytes without splitting a
// rune.
func boundCredentialText(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}

// credentialEvent appends one credential lifecycle event on the system
// stream.
func credentialEvent(t *Tx, kind string, c Credential, note string) error {
	_, err := t.AppendEvent(Event{
		Stream:  StreamSystem,
		At:      time.Now(),
		Source:  SourceRuntime,
		Kind:    kind,
		Channel: ExecutionBackground,
		Payload: credentialPayload(c, note),
	})
	return err
}

// putCredential writes one credential row.
func putCredential(q querier, c Credential) error {
	if err := checkID(c.ID, idCredential); err != nil {
		return err
	}
	if _, err := q.Exec(`INSERT INTO credentials
		(id, label, origin, keychain_ref, revision, lifecycle, reason, created_ms, updated_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		label = excluded.label,
		origin = excluded.origin,
		keychain_ref = excluded.keychain_ref,
		revision = excluded.revision,
		lifecycle = excluded.lifecycle,
		reason = excluded.reason,
		updated_ms = excluded.updated_ms`,
		c.ID, c.Label, c.Origin, c.KeychainRef, c.Revision, string(c.Lifecycle),
		c.Reason, ms(c.CreatedAt), ms(c.UpdatedAt)); err != nil {
		return fmt.Errorf("runtime: put credential: %w", err)
	}
	return nil
}

// getCredential reads one credential row.
func getCredential(q querier, id string) (Credential, error) {
	if err := checkID(id, idCredential); err != nil {
		return Credential{}, err
	}
	row := q.QueryRow(`SELECT `+credentialColumns+` FROM credentials WHERE id = ?`, id)
	c, err := scanCredential(row)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Credential{}, fmt.Errorf("runtime: credential %s: %w", id, ErrNotFound)
		}
		return Credential{}, err
	}
	return c, nil
}

// Tx.PutCredential writes one credential row inside a transaction.
func (t *Tx) PutCredential(c Credential) error { return putCredential(t.tx, c) }

// Tx.GetCredential reads one credential row inside a transaction.
func (t *Tx) GetCredential(id string) (Credential, error) { return getCredential(t.tx, id) }

// CreateCredential commits a NEW credential row in lifecycle staged and
// journals secret.created in one transaction. When grantProjectID is
// nonempty it also seeds a project-scoped secret.read grant (channel
// local_ui) naming the credential id in the SAME transaction — "granted at
// entry, with project scope" (P27). The Keychain write follows the commit
// (design §11: effects only after the store commit); the caller finalizes
// with FinalizeCredentialReady or abandons with FailCredentialStage.
func (s *Store) CreateCredential(c Credential, grantProjectID string) (Credential, error) {
	if err := checkID(c.ID, idCredential); err != nil {
		return Credential{}, err
	}
	if strings.TrimSpace(c.Origin) == "" {
		return Credential{}, fmt.Errorf("runtime: credential requires an origin")
	}
	now := s.now()
	c.Lifecycle = CredentialStaged
	c.Revision = 1
	c.Reason = ""
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	if c.KeychainRef == "" {
		c.KeychainRef = c.ID
	}
	var grantID string
	if grantProjectID != "" {
		id, err := newSecretGrantID()
		if err != nil {
			return Credential{}, err
		}
		grantID = id
	}
	err := s.Update(func(t *Tx) error {
		var exists int
		if err := t.tx.QueryRow(`SELECT COUNT(*) FROM credentials WHERE id = ?`, c.ID).Scan(&exists); err != nil {
			return fmt.Errorf("runtime: check credential exists: %w", err)
		}
		if exists > 0 {
			return fmt.Errorf("runtime: credential %s already exists", c.ID)
		}
		if err := putCredential(t.tx, c); err != nil {
			return err
		}
		if grantID != "" {
			g := Grant{
				ID: grantID, Verb: VerbSecretRead, Selector: c.ID,
				Scope: ScopeProject, ProjectID: grantProjectID,
				Channel: ApprovalLocalUI, CreatedAt: now,
			}
			if err := putGrant(t.tx, g); err != nil {
				return fmt.Errorf("runtime: seed secret.read grant: %w", err)
			}
		}
		return credentialEvent(t, SecretCreated, c, "staged")
	})
	if err != nil {
		return Credential{}, err
	}
	return c, nil
}

// newSecretGrantID mints a grt_ grant id (12 random hex bytes) for an
// entry-time secret.read grant.
func newSecretGrantID() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("runtime: secret grant id: %w", err)
	}
	return "grt_" + hex.EncodeToString(buf[:]), nil
}

// FinalizeCredentialReady moves a staged row to ready (the Keychain write
// succeeded) and journals the lifecycle in one transaction.
func (s *Store) FinalizeCredentialReady(id string) (Credential, error) {
	return s.transitionCredential(id, func(c Credential) (Credential, string, error) {
		if c.Lifecycle != CredentialStaged {
			return c, "", fmt.Errorf("runtime: credential %s is %s, want staged", id, c.Lifecycle)
		}
		c.Lifecycle = CredentialReady
		c.Reason = ""
		return c, SecretCreated, nil
	})
}

// StageCredentialUpdate bumps the revision and stages the update
// (lifecycle updating) with optimistic concurrency on expectedRevision. The
// Keychain write follows the commit; a revision bump invalidates every
// pending fill citing the old revision (design §11).
func (s *Store) StageCredentialUpdate(id string, expectedRevision int64, label, origin string) (Credential, error) {
	return s.transitionCredential(id, func(c Credential) (Credential, string, error) {
		if c.Lifecycle != CredentialReady {
			return c, "", fmt.Errorf("runtime: credential %s is %s, want ready", id, c.Lifecycle)
		}
		if c.Revision != expectedRevision {
			return c, "", fmt.Errorf("runtime: credential %s revision %d, expected %d: %w",
				id, c.Revision, expectedRevision, ErrConflict)
		}
		c.Label = label
		c.Origin = origin
		c.Revision++
		c.Lifecycle = CredentialUpdating
		c.Reason = ""
		return c, SecretUpdated, nil
	})
}

// FinalizeCredentialUpdate moves an updating row back to ready (the
// Keychain write succeeded).
func (s *Store) FinalizeCredentialUpdate(id string) (Credential, error) {
	return s.transitionCredential(id, func(c Credential) (Credential, string, error) {
		if c.Lifecycle != CredentialUpdating {
			return c, "", fmt.Errorf("runtime: credential %s is %s, want updating", id, c.Lifecycle)
		}
		c.Lifecycle = CredentialReady
		c.Reason = ""
		return c, SecretUpdated, nil
	})
}

// StageCredentialDelete stages the tombstone (lifecycle deleting) with
// optimistic concurrency, and REVOKES every live secret.read grant for the
// credential in the SAME transaction (design §11: deletion revokes secret
// grants). The Keychain purge follows the commit.
func (s *Store) StageCredentialDelete(id string, expectedRevision int64) (Credential, error) {
	var out Credential
	err := s.Update(func(t *Tx) error {
		c, err := getCredential(t.tx, id)
		if err != nil {
			return err
		}
		if c.Lifecycle == CredentialDeleted {
			out = c
			return nil
		}
		if c.Lifecycle != CredentialReady && c.Lifecycle != CredentialStaged &&
			c.Lifecycle != CredentialUpdating && c.Lifecycle != CredentialUnavailable {
			return fmt.Errorf("runtime: credential %s is %s, not deletable", id, c.Lifecycle)
		}
		if c.Lifecycle != CredentialStaged && c.Lifecycle != CredentialUnavailable &&
			c.Revision != expectedRevision {
			return fmt.Errorf("runtime: credential %s revision %d, expected %d: %w",
				id, c.Revision, expectedRevision, ErrConflict)
		}
		now := s.now()
		c.Lifecycle = CredentialDeleting
		c.Reason = ""
		c.UpdatedAt = now
		if err := putCredential(t.tx, c); err != nil {
			return err
		}
		// Deletion revokes secret grants atomically with the tombstone.
		rows, err := t.tx.Query(`SELECT id FROM grants
            WHERE revoked_at = 0 AND verb = ? AND selector = ?
              AND scope = 'once' AND approval_id IS NOT NULL AND approval_id <> '' ORDER BY id`,
			string(VerbSecretRead), id)
		if err != nil {
			return fmt.Errorf("runtime: select credential approval grants: %w", err)
		}
		var approvalGrantIDs []string
		for rows.Next() {
			var grantID string
			if err := rows.Scan(&grantID); err != nil {
				rows.Close()
				return err
			}
			approvalGrantIDs = append(approvalGrantIDs, grantID)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, grantID := range approvalGrantIDs {
			grant, err := t.GetGrant(grantID)
			if err != nil {
				return err
			}
			if err := t.endGrant(grant, "invalidated", "credential_deleted", now); err != nil {
				return err
			}
		}
		// Other secret grants retain their existing deletion semantics.
		if _, err := t.tx.Exec(`UPDATE grants SET revoked_at = ?
			WHERE revoked_at = 0 AND verb = ? AND selector = ?`,
			ms(now), string(VerbSecretRead), id); err != nil {
			return fmt.Errorf("runtime: revoke secret.read grants: %w", err)
		}
		if err := credentialEvent(t, SecretDeleted, c, "deleting"); err != nil {
			return err
		}
		out = c
		return nil
	})
	return out, err
}

// FinalizeCredentialDelete moves a deleting row to the deleted tombstone
// (the Keychain purge succeeded or the item was already absent).
func (s *Store) FinalizeCredentialDelete(id string) (Credential, error) {
	return s.transitionCredential(id, func(c Credential) (Credential, string, error) {
		if c.Lifecycle != CredentialDeleting {
			return c, "", fmt.Errorf("runtime: credential %s is %s, want deleting", id, c.Lifecycle)
		}
		c.Lifecycle = CredentialDeleted
		c.Reason = ""
		return c, SecretDeleted, nil
	})
}

// FailCredentialStage moves a staged or updating row to unavailable after an
// interrupted create/update: the Keychain content is uncertain, so the
// credential fails closed and a human must delete and re-enter it.
func (s *Store) FailCredentialStage(id, reason string) (Credential, error) {
	return s.transitionCredential(id, func(c Credential) (Credential, string, error) {
		if c.Lifecycle != CredentialStaged && c.Lifecycle != CredentialUpdating {
			return c, "", fmt.Errorf("runtime: credential %s is %s, not a live stage", id, c.Lifecycle)
		}
		c.Lifecycle = CredentialUnavailable
		c.Reason = reason
		return c, SecretUnavailable, nil
	})
}

// FailCredentialMissingSecret fails a credential closed whose Keychain item
// is provably GONE (ErrSecretNotFound) while its metadata still claims a
// live lifecycle: the secret can never be produced again, so the row becomes
// unavailable and a human must delete and re-enter it (design §11). This is
// distinct from a transient locked/denied backend, which routes
// keychain_locked and leaves the row untouched.
func (s *Store) FailCredentialMissingSecret(id, reason string) (Credential, error) {
	return s.transitionCredential(id, func(c Credential) (Credential, string, error) {
		if c.Lifecycle != CredentialReady && c.Lifecycle != CredentialStaged &&
			c.Lifecycle != CredentialUpdating {
			return c, "", fmt.Errorf("runtime: credential %s is %s, not fail-closable", id, c.Lifecycle)
		}
		c.Lifecycle = CredentialUnavailable
		c.Reason = reason
		return c, SecretUnavailable, nil
	})
}

// transitionCredential applies one staged lifecycle transition and journals
// it in one transaction.
func (s *Store) transitionCredential(id string, apply func(Credential) (Credential, string, error)) (Credential, error) {
	var out Credential
	err := s.Update(func(t *Tx) error {
		c, err := getCredential(t.tx, id)
		if err != nil {
			return err
		}
		updated, kind, err := apply(c)
		if err != nil {
			return err
		}
		updated.UpdatedAt = s.now()
		if err := putCredential(t.tx, updated); err != nil {
			return err
		}
		if kind == SecretUpdated && updated.Lifecycle == CredentialReady {
			// The staged row already journaled the update; the finalize
			// records the ready transition.
			kind = SecretUpdated
		}
		if err := credentialEvent(t, kind, updated, string(updated.Lifecycle)); err != nil {
			return err
		}
		out = updated
		return nil
	})
	if err != nil {
		return Credential{}, err
	}
	return out, nil
}

// GetCredential reads one credential record (metadata only).
func (s *Store) GetCredential(id string) (Credential, error) {
	return getCredential(s.db, id)
}

// ListCredentials lists credential metadata ordered by creation.
// usableOnly restricts to lifecycle ready.
func (s *Store) ListCredentials(usableOnly bool) ([]Credential, error) {
	query := `SELECT ` + credentialColumns + ` FROM credentials`
	if usableOnly {
		query += ` WHERE lifecycle = 'ready'`
	}
	query += ` ORDER BY created_ms, id`
	rows, err := s.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("runtime: list credentials: %w", err)
	}
	defer rows.Close()
	var out []Credential
	for rows.Next() {
		c, err := scanCredential(rows)
		if err != nil {
			return nil, fmt.Errorf("runtime: scan credential: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListUnfinishedCredentials returns the rows an interrupted mutation left
// behind (staged/updating/deleting) for the restart recovery sweep.
func (s *Store) ListUnfinishedCredentials() ([]Credential, error) {
	rows, err := s.db.Query(`SELECT ` + credentialColumns + ` FROM credentials
		WHERE lifecycle IN ('staged', 'updating', 'deleting') ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("runtime: list unfinished credentials: %w", err)
	}
	defer rows.Close()
	var out []Credential
	for rows.Next() {
		c, err := scanCredential(rows)
		if err != nil {
			return nil, fmt.Errorf("runtime: scan unfinished credential: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// StoreInstallID returns the store install identity generated by the v5
// migration. The daemon scopes its Keychain service namespace with it.
func (s *Store) StoreInstallID() (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM store_meta WHERE key = 'install_id'`).Scan(&value)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("runtime: store install id missing: %w", ErrNotFound)
		}
		return "", fmt.Errorf("runtime: read store install id: %w", err)
	}
	return value, nil
}

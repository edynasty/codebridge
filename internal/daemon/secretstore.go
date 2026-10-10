package daemon

// Phase 1.6 Slice 4 — SecretStore: the internal port over the platform
// secret backend (design §7).
//
// The daemon is the single secret authority: secret material (username /
// password) lives ONLY in the platform secret store (macOS: an item in the
// login file keychain whose ACL binds the production-signed daemon
// identity) and in short-lived daemon memory during one secure_fill. It
// never enters SQLite, the Journal, logs, errors, observations, MCP results
// or any model-visible surface.
//
// Backend guarantees required of every implementation:
//
//   - no background operation may ever raise an OS prompt: a locked,
//     denied or identity-mismatched backend answers ErrSecretUnavailable
//     (the Keychain implementation disables user interaction on every
//     query);
//   - reads are keyed by an opaque daemon-minted ref (the credential id);
//     the service namespace is daemon-scoped and carries the store install
//     id, so items of one store install are never read or adopted by
//     another;
//   - Write is create-or-replace (idempotent on the ref); Delete is
//     idempotent; List enumerates the daemon namespace for the orphan
//     sweep.

import (
	"errors"
	"sync"
)

// Secret backend sentinels. They never carry secret material and never
// surface backend-internal text to callers (OSStatus codes are fine: they
// are not page- or secret-derived).
var (
	// ErrSecretUnavailable: the backend cannot serve the request without
	// user interaction (locked keychain, ACL denial, mismatched/ad-hoc/
	// development signing identity, backend not supported on this
	// platform). Mapped to unavailable/keychain_unavailable; a fill routes
	// the session to auth_required (keychain_locked) for human action.
	ErrSecretUnavailable = errors.New("daemon: secret backend is unavailable without user interaction")
	// ErrSecretNotFound: no item exists for the ref.
	ErrSecretNotFound = errors.New("daemon: secret not found")
)

// SecretMaterial is one credential's secret payload in short-lived daemon
// memory. Callers MUST Clear() it as soon as the dispatch resolved (design
// §7: clear transient buffers as practical; Go copies cannot be promised
// secure erasure).
type SecretMaterial struct {
	Username []byte
	Password []byte
}

// Clear best-effort zeroizes the secret buffers.
func (m *SecretMaterial) Clear() {
	for i := range m.Username {
		m.Username[i] = 0
	}
	for i := range m.Password {
		m.Password[i] = 0
	}
	m.Username = nil
	m.Password = nil
}

// SecretStore is the platform secret backend port.
type SecretStore interface {
	// Write creates or replaces the item for ref. It must never prompt.
	Write(ref string, m SecretMaterial) error
	// Read returns the item for ref. A locked/denied backend answers
	// ErrSecretUnavailable; a missing item answers ErrSecretNotFound. It
	// must never prompt.
	Read(ref string) (SecretMaterial, error)
	// Delete removes the item for ref; a missing item is success
	// (idempotent). It must never prompt.
	Delete(ref string) error
	// List enumerates every ref in THIS store's daemon-scoped namespace (the
	// orphan sweep input: an item with no live store reference is deleted,
	// never adopted).
	List() ([]string, error)
	// PurgeForeignNamespaces deletes every item in a daemon credential
	// namespace other than this store's. It is an explicit restore
	// maintenance operation and must not run on normal startup: another
	// valid install's namespace is not an orphan. It never reads secret
	// bytes and never adopts those items.
	PurgeForeignNamespaces() error
}

// secretBackendName is the human-readable backend name for health output.
func secretBackendName(s SecretStore) string {
	switch s.(type) {
	case *keychainSecretStore:
		return "login_keychain"
	case *memorySecretStore:
		return "memory"
	case nil:
		return "none"
	default:
		return "unknown"
	}
}

// memorySecretStore is the deterministic in-memory SecretStore used by
// tests and by platforms without a supported backend. It is NEVER a
// production solution (design §7: no mock keychain in production): the
// production daemon wires keychainSecretStore, and a nil/in-memory backend
// in production configuration fails closed at use.
type memorySecretStore struct {
	mu    sync.Mutex
	items map[string]SecretMaterial
	// Injectable faults (tests):
	failWrite bool
	failRead  bool
	failList  bool
	readDelay func() // runs while unlocked (race fixtures)
	reads     int    // counts Read calls (authorization-order proofs)
	writes    int
	deletes   int
}

func newMemorySecretStore() *memorySecretStore {
	return &memorySecretStore{items: map[string]SecretMaterial{}}
}

func (m *memorySecretStore) Write(ref string, s SecretMaterial) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failWrite {
		return ErrSecretUnavailable
	}
	m.writes++
	cp := SecretMaterial{
		Username: append([]byte(nil), s.Username...),
		Password: append([]byte(nil), s.Password...),
	}
	m.items[ref] = cp
	return nil
}

func (m *memorySecretStore) Read(ref string) (SecretMaterial, error) {
	m.mu.Lock()
	if m.failRead {
		m.mu.Unlock()
		return SecretMaterial{}, ErrSecretUnavailable
	}
	m.reads++
	item, ok := m.items[ref]
	delay := m.readDelay
	m.mu.Unlock()
	if delay != nil {
		delay()
	}
	if !ok {
		return SecretMaterial{}, ErrSecretNotFound
	}
	return SecretMaterial{
		Username: append([]byte(nil), item.Username...),
		Password: append([]byte(nil), item.Password...),
	}, nil
}

func (m *memorySecretStore) Delete(ref string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deletes++
	delete(m.items, ref)
	return nil
}

func (m *memorySecretStore) List() ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failList {
		return nil, ErrSecretUnavailable
	}
	out := make([]string, 0, len(m.items))
	for ref := range m.items {
		out = append(out, ref)
	}
	return out, nil
}

func (m *memorySecretStore) PurgeForeignNamespaces() error { return nil }

// countReads reports how many Read calls happened (A13: no Keychain read
// before authorization).
func (m *memorySecretStore) countReads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads
}

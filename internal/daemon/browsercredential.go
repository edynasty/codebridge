package daemon

// Phase 1.6 Slice 4 — website credential vault broker (design §7, §11).
//
// This file owns the LOCAL credential lifecycle (create/update/delete/list),
// the canonical exact-HTTPS-origin binding, the lazy platform secret backend,
// the known-secret redactor, and the fail-closed restart recovery that
// reconciles SQLite↔Keychain non-transactionality.
//
// Confidentiality invariants enforced here:
//   - secret material (username/password) is NEVER written to SQLite, the
//     Journal, logs, errors or any caller-facing result: only the Keychain
//     backend holds it, and only metadata (id/label/origin/revision/
//     lifecycle) is returned or journaled;
//   - credentials bind a canonical EXACT HTTPS origin (scheme + full host +
//     effective port), never a BrowserSite/eTLD group;
//   - a locked/denied backend answers ErrSecretUnavailable WITHOUT raising an
//     OS prompt (the Keychain backend disables user interaction), routed to
//     keychain_unavailable / auth_required(keychain_locked);
//   - SQLite and the Keychain are not transactional together, so every
//     mutation is staged and an interrupted stage fails closed on recovery;
//     unknown Keychain items are purged, never adopted.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// errKeychainLocked is the daemon-internal sentinel that routes a secure_fill
// whose Keychain read was denied/locked (no OS prompt raised) to
// auth_required(keychain_locked) for local human action (design §7/§9, A14).
// It never carries backend text to a caller.
var errKeychainLocked = errors.New("daemon: keychain locked or denied")

// errSecretMissing is a ready credential whose Keychain item is provably
// gone. It is not a lock and must not route to auth_required(keychain_locked).
var errSecretMissing = errors.New("daemon: keychain item missing")

// credential ID shape: sec_ + 32 lowercase hex (128 random bits), matching the
// bpr_/bws_ opaque-id discipline (design §8).
var browserCredentialIDPattern = regexp.MustCompile(`^sec_[0-9a-f]{32}$`)

// browserCredentialIDShape reports whether id is a well-formed sec_ id.
func browserCredentialIDShape(id string) bool {
	return browserCredentialIDPattern.MatchString(id)
}

// Credential field limits (design §12 tunables; the IPC boundary enforces them
// before any Keychain write).
const (
	credentialLabelMaxBytes    = 128
	credentialUsernameMaxBytes = 512
	credentialPasswordMaxBytes = 2048
)

// canonicalCredentialOrigin returns the canonical EXACT HTTPS origin of raw
// (scheme + full host + effective port), or an error if raw is not an absolute
// https URL with a usable authority. Unlike canonicalBrowserSite it NEVER
// groups to eTLD+1: a credential binds the full host (design §7). Invalid
// ports, userinfo, non-HTTPS schemes and ambiguous numeric hosts are refused.
func canonicalCredentialOrigin(raw string) (string, error) {
	scheme, host, port, err := splitCanonicalOrigin(raw)
	if err != nil {
		return "", err
	}
	if scheme != "https" {
		return "", fmt.Errorf("credential origin: scheme %q is not https", scheme)
	}
	return serializeBrowserSite(scheme, host, port), nil
}

// canonicalExactOrigin returns the canonical EXACT origin (scheme + full host +
// effective port) of an http(s) URL, or an error. It is used to compare a
// page/frame committed URL against a credential origin — again with NO eTLD
// grouping, so a sibling host or a different port never matches.
func canonicalExactOrigin(raw string) (string, error) {
	scheme, host, port, err := splitCanonicalOrigin(raw)
	if err != nil {
		return "", err
	}
	return serializeBrowserSite(scheme, host, port), nil
}

// splitCanonicalOrigin parses an absolute http(s) URL into its canonical
// (scheme, exact host, effective port). It reuses the exact-host normalization
// (IDNA/IP-literal) shared with BrowserSite but stops BEFORE eTLD grouping.
func splitCanonicalOrigin(raw string) (scheme, host, port string, err error) {
	if strings.TrimSpace(raw) == "" {
		return "", "", "", fmt.Errorf("credential origin: empty url")
	}
	u, perr := url.Parse(raw)
	if perr != nil {
		return "", "", "", fmt.Errorf("credential origin: parse: %w", perr)
	}
	if !u.IsAbs() {
		return "", "", "", fmt.Errorf("credential origin: %q is not absolute", raw)
	}
	scheme = strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", "", "", fmt.Errorf("credential origin: scheme %q is not http/https", u.Scheme)
	}
	if u.User != nil {
		return "", "", "", fmt.Errorf("credential origin: userinfo is not permitted")
	}
	rawHost := u.Hostname()
	if rawHost == "" {
		return "", "", "", fmt.Errorf("credential origin: empty host")
	}
	host, err = canonicalExactHost(rawHost)
	if err != nil {
		return "", "", "", err
	}
	port, err = effectiveBrowserPort(scheme, u.Port())
	if err != nil {
		return "", "", "", err
	}
	return scheme, host, port, nil
}

// --- known-secret redactor (design §7 confidentiality boundary) ---

// secretRedactor holds the exact known-secret strings (usernames/passwords the
// daemon has legitimately read for a secure_fill) and filters them from every
// page-derived string before model egress. This is the design's "known-secret
// exact-string filtering": it cannot prove information-flow secrecy against a
// hostile authorized origin (which can transform the secret), but it prevents
// direct reflection of the exact value through title/text/name/excerpt.
//
// It is capped: an unbounded secret set would grow without limit. When full,
// the oldest entries are evicted (documented residual: a very old secret may
// stop being filtered; the authorized-origin confidentiality limit already
// bounds this).
type secretRedactor struct {
	mu       sync.Mutex
	secrets  []string
	order    map[string]int
	max      int
	replacer *strings.Replacer
}

const secretRedactorMax = 512

const redactedPlaceholder = "[redacted]"

func newSecretRedactor() *secretRedactor {
	return &secretRedactor{order: map[string]int{}, max: secretRedactorMax}
}

// register adds every nonempty known-secret exact string. Short credentials are
// accepted by the vault, so conservative over-redaction is safer than disclosure.
func (r *secretRedactor) register(secret string) {
	if secret == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.order[secret]; ok {
		return
	}
	if len(r.secrets) >= r.max {
		// Evict the oldest.
		oldest := r.secrets[0]
		r.secrets = r.secrets[1:]
		delete(r.order, oldest)
	}
	r.order[secret] = len(r.secrets)
	r.secrets = append(r.secrets, secret)
	// Longest first preserves overlapping exact values; a single pass never
	// scans an inserted placeholder as input to another short-secret rule.
	ordered := append([]string(nil), r.secrets...)
	sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	pairs := make([]string, 0, 2*len(ordered))
	for _, value := range ordered {
		pairs = append(pairs, value, redactedPlaceholder)
	}
	r.replacer = strings.NewReplacer(pairs...)
}

// registerBytes adds known-secret bytes.
func (r *secretRedactor) registerBytes(b []byte) {
	if len(b) == 0 {
		return
	}
	r.register(string(b))
}

// redact replaces every exact occurrence of a known secret in s with the
// redaction placeholder. It is applied to page-derived strings only.
func (r *secretRedactor) redact(s string) string {
	if s == "" {
		return s
	}
	r.mu.Lock()
	replacer := r.replacer
	r.mu.Unlock()
	if replacer == nil {
		return s
	}
	return replacer.Replace(s)
}

// --- lazy platform secret backend ---

// secretStore returns the platform secret backend. Production builds the macOS
// Keychain backend lazily from the store install id (design §7: the service
// namespace carries the install identity). cfg.Secrets overrides it for tests.
func (d *Daemon) secretStore() (SecretStore, error) {
	if d.cfg.Secrets != nil {
		return d.cfg.Secrets, nil
	}
	d.secretsMu.Lock()
	defer d.secretsMu.Unlock()
	if d.secrets != nil {
		return d.secrets, nil
	}
	if d.secretsErr != nil {
		return nil, d.secretsErr
	}
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		d.secretsErr = errors.New("daemon: credential store is not wired")
		return nil, d.secretsErr
	}
	installID, err := cs.StoreInstallID()
	if err != nil || installID == "" {
		d.secretsErr = fmt.Errorf("daemon: store install id unavailable: %w", err)
		return nil, d.secretsErr
	}
	d.secrets = newKeychainSecretStore(installID)
	return d.secrets, nil
}

// credentialMetadata is the caller-facing credential projection. It NEVER
// carries secret material (design §7: metadata operations never return
// secrets).
type credentialMetadata struct {
	ID          string `json:"credential_id"`
	Label       string `json:"label"`
	Origin      string `json:"origin"`
	Revision    int64  `json:"revision"`
	Lifecycle   string `json:"lifecycle"`
	CreatedAtMS int64  `json:"created_ms"`
	UpdatedAtMS int64  `json:"updated_ms"`
}

func credentialMetadataOf(r CredentialRecord) credentialMetadata {
	return credentialMetadata{
		ID: r.ID, Label: r.Label, Origin: r.Origin, Revision: r.Revision,
		Lifecycle: r.Lifecycle, CreatedAtMS: r.CreatedAtMS, UpdatedAtMS: r.UpdatedAtMS,
	}
}

// credentialCreate is the local-only credential.create path (design §7). The
// username/password arrive ONLY through the signature-verified local_ui IPC
// (never MCP, never a model input) and go straight to the secret backend; the
// durable store keeps metadata only. projectID, when nonempty, seeds an
// entry-time project-scoped secret.read grant (P27).
func (d *Daemon) credentialCreate(label, origin, username, password, projectID string) (credentialMetadata, *browserError) {
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return credentialMetadata{}, browserErr("unavailable", "credential_store_unwired", "the durable credential store is not wired")
	}
	secrets, serr := d.secretStore()
	if serr != nil {
		return credentialMetadata{}, browserErr("unavailable", "keychain_unavailable", "the secret backend is unavailable")
	}
	canonical, oerr := canonicalCredentialOrigin(origin)
	if oerr != nil {
		return credentialMetadata{}, browserErr("invalid_state", "invalid_params", "origin must be a canonical exact https origin")
	}
	if cerr := validateCredentialFields(label, username, password); cerr != nil {
		return credentialMetadata{}, cerr
	}
	id, ierr := newCredentialIDLocal()
	if ierr != nil {
		return credentialMetadata{}, browserErr("unavailable", "internal", "could not mint a credential id")
	}
	rec, cerr := cs.CreateCredential(CredentialSpec{
		ID: id, Label: label, Origin: canonical, KeychainRef: id, GrantProjectID: projectID,
	})
	if cerr != nil {
		return credentialMetadata{}, browserErr("invalid_state", "credential_exists", "the credential could not be staged")
	}
	// The Keychain write follows the store commit (design §11: effects only
	// after the commit). Secret material is short-lived: cleared right after.
	mat := SecretMaterial{Username: []byte(username), Password: []byte(password)}
	werr := secrets.Write(id, mat)
	mat.Clear()
	if werr != nil {
		// Fail closed: the staged row becomes unavailable; purge any partial
		// item so an uncertain secret is never trusted.
		_ = secrets.Delete(id)
		if _, ferr := cs.FailCredentialStage(id, "keychain_write_failed"); ferr != nil {
			d.log.Error("credential create could not fail the stage closed", "credential_id", id, "error", ferr.Error())
		}
		return credentialMetadata{}, browserErr("unavailable", "keychain_unavailable", "the secret could not be stored")
	}
	final, ferr := cs.FinalizeCredentialReady(id)
	if ferr != nil {
		// The secret is stored but the row could not finalize: fail closed.
		_ = secrets.Delete(id)
		return credentialMetadata{}, browserErr("unavailable", "internal", "the credential could not be finalized")
	}
	_ = rec
	return credentialMetadataOf(final), nil
}

// credentialUpdate is the local-only credential.update path with optimistic
// concurrency on expectedRevision. A revision bump invalidates every pending
// fill citing the old revision (design §11).
func (d *Daemon) credentialUpdate(id string, expectedRevision int64, label, origin, username, password string) (credentialMetadata, *browserError) {
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return credentialMetadata{}, browserErr("unavailable", "credential_store_unwired", "the durable credential store is not wired")
	}
	secrets, serr := d.secretStore()
	if serr != nil {
		return credentialMetadata{}, browserErr("unavailable", "keychain_unavailable", "the secret backend is unavailable")
	}
	if !browserCredentialIDShape(id) {
		return credentialMetadata{}, browserErr("invalid_state", "invalid_params", "credential_id must be a sec_ id")
	}
	canonical, oerr := canonicalCredentialOrigin(origin)
	if oerr != nil {
		return credentialMetadata{}, browserErr("invalid_state", "invalid_params", "origin must be a canonical exact https origin")
	}
	if cerr := validateCredentialFields(label, username, password); cerr != nil {
		return credentialMetadata{}, cerr
	}
	if _, cerr := cs.StageCredentialUpdate(id, expectedRevision, label, canonical); cerr != nil {
		return credentialMetadata{}, credentialStoreError(cerr)
	}
	mat := SecretMaterial{Username: []byte(username), Password: []byte(password)}
	werr := secrets.Write(id, mat)
	mat.Clear()
	if werr != nil {
		_ = secrets.Delete(id)
		if _, ferr := cs.FailCredentialStage(id, "keychain_write_failed"); ferr != nil {
			d.log.Error("credential update could not fail the stage closed", "credential_id", id, "error", ferr.Error())
		}
		return credentialMetadata{}, browserErr("unavailable", "keychain_unavailable", "the secret could not be stored")
	}
	final, ferr := cs.FinalizeCredentialUpdate(id)
	if ferr != nil {
		_ = secrets.Delete(id)
		return credentialMetadata{}, browserErr("unavailable", "internal", "the credential could not be finalized")
	}
	return credentialMetadataOf(final), nil
}

// credentialDelete is the local-only credential.delete path. Staging revokes
// every live secret.read grant in the same transaction (design §11: deletion
// revokes secret grants); the Keychain purge follows and is idempotent. A
// purge that cannot complete (locked backend) leaves the row deleting — the
// credential is already unusable and grant-revoked; recovery finishes it.
func (d *Daemon) credentialDelete(id string, expectedRevision int64) (credentialMetadata, *browserError) {
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return credentialMetadata{}, browserErr("unavailable", "credential_store_unwired", "the durable credential store is not wired")
	}
	if !browserCredentialIDShape(id) {
		return credentialMetadata{}, browserErr("invalid_state", "invalid_params", "credential_id must be a sec_ id")
	}
	staged, cerr := cs.StageCredentialDelete(id, expectedRevision)
	if cerr != nil {
		return credentialMetadata{}, credentialStoreError(cerr)
	}
	secrets, serr := d.secretStore()
	if serr != nil {
		// Grants are already revoked and the row is deleting (unusable); the
		// purge is deferred to recovery.
		return credentialMetadataOf(staged), nil
	}
	if derr := secrets.Delete(id); derr != nil {
		d.log.Warn("credential keychain purge deferred to recovery", "credential_id", id)
		return credentialMetadataOf(staged), nil
	}
	final, ferr := cs.FinalizeCredentialDelete(id)
	if ferr != nil {
		return credentialMetadataOf(staged), nil
	}
	return credentialMetadataOf(final), nil
}

// credentialList returns the metadata of every credential (id/label/origin/
// revision/lifecycle). It never returns secret material. usableOnly restricts
// to lifecycle ready.
func (d *Daemon) credentialList(usableOnly bool) ([]credentialMetadata, *browserError) {
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return nil, browserErr("unavailable", "credential_store_unwired", "the durable credential store is not wired")
	}
	recs, err := cs.ListCredentials(usableOnly)
	if err != nil {
		return nil, browserErr("unavailable", "internal", "the credential list could not be read")
	}
	out := make([]credentialMetadata, 0, len(recs))
	for _, r := range recs {
		out = append(out, credentialMetadataOf(r))
	}
	return out, nil
}

// validateCredentialFields enforces the entry limits before any Keychain write.
func validateCredentialFields(label, username, password string) *browserError {
	if len(label) > credentialLabelMaxBytes {
		return browserErr("invalid_state", "invalid_params", "label exceeds the 128-byte limit")
	}
	if strings.TrimSpace(username) == "" || len(username) > credentialUsernameMaxBytes {
		return browserErr("invalid_state", "invalid_params", "username is required and must not exceed 512 bytes")
	}
	if password == "" || len(password) > credentialPasswordMaxBytes {
		return browserErr("invalid_state", "invalid_params", "password is required and must not exceed 2048 bytes")
	}
	return nil
}

// credentialStoreError maps a durable-store credential refusal onto the stable
// browser error envelope.
func credentialStoreError(err error) *browserError {
	switch {
	case errors.Is(err, ErrCredentialConflict):
		return browserErr("invalid_state", "revision_conflict", "the credential revision changed; re-read and retry")
	case errors.Is(err, ErrCredentialNotFound):
		return browserErr("invalid_state", "unknown_credential", "no such credential")
	default:
		return browserErr("invalid_state", "credential_state", err.Error())
	}
}

// recoverCredentialsOnStartup resolves interrupted credential mutations and
// purges orphan Keychain items (design §7/§11). It is fail-closed and
// idempotent: an interrupted create/update fails the row to unavailable and
// purges its (uncertain) item; an interrupted delete retries the purge; an item
// with no live store reference is deleted, never adopted. A locked backend at
// startup is not fatal: staged rows are already unusable and the sweep retries
// on the next start.
func (d *Daemon) recoverCredentialsOnStartup() {
	cs := credentialStore(d.cfg.Store)
	if cs == nil {
		return
	}
	unfinished, err := cs.ListUnfinishedCredentials()
	if err != nil {
		d.log.Error("credential recovery could not list unfinished rows", "error", err.Error())
		return
	}
	secrets, serr := d.secretStore()
	if serr != nil {
		secrets = nil
	}
	for _, rec := range unfinished {
		switch rec.Lifecycle {
		case "staged", "updating":
			// Interrupted create/update: the Keychain content is absent or
			// uncertain. Purge it and fail the row closed (never trusted).
			if secrets != nil {
				_ = secrets.Delete(rec.KeychainRef)
			}
			reason := "interrupted_create"
			if rec.Lifecycle == "updating" {
				reason = "interrupted_update"
			}
			if _, ferr := cs.FailCredentialStage(rec.ID, reason); ferr != nil {
				d.log.Error("credential recovery could not fail a stage closed", "credential_id", rec.ID, "error", ferr.Error())
			}
		case "deleting":
			// Interrupted delete: retry the idempotent purge, then finalize.
			if secrets == nil {
				continue // backend locked; retry next start
			}
			if derr := secrets.Delete(rec.KeychainRef); derr != nil {
				d.log.Warn("credential recovery purge deferred", "credential_id", rec.ID)
				continue
			}
			if _, ferr := cs.FinalizeCredentialDelete(rec.ID); ferr != nil {
				d.log.Error("credential recovery could not finalize a delete", "credential_id", rec.ID, "error", ferr.Error())
			}
		}
	}
	// Foreign install namespaces are never deleted here. Another valid
	// store's credentials share the login keychain and must survive a
	// normal start. PurgeForeignNamespaces is an explicit restore
	// maintenance operation, not startup recovery. This install never
	// adopts those items: Read and List are scoped to its own service.
	d.sweepOrphanSecrets(cs, secrets)
}

// sweepOrphanSecrets deletes every Keychain item in the daemon namespace whose
// ref is not backed by a LIVE store row (ready/staged/updating/deleting). An
// item referenced only by a tombstone (deleted/unavailable) or by no row is an
// orphan (e.g. a restored backup) and is purged — never adopted (design §11).
func (d *Daemon) sweepOrphanSecrets(cs CredentialStore, secrets SecretStore) {
	if secrets == nil {
		return
	}
	refs, err := secrets.List()
	if err != nil {
		d.log.Warn("credential orphan sweep skipped (backend unavailable)")
		return
	}
	rows, err := cs.ListCredentials(false)
	if err != nil {
		d.log.Error("credential orphan sweep could not list rows", "error", err.Error())
		return
	}
	live := map[string]bool{}
	for _, r := range rows {
		switch r.Lifecycle {
		case "ready", "staged", "updating", "deleting":
			live[r.KeychainRef] = true
		}
	}
	for _, ref := range refs {
		if ref == "" || live[ref] {
			continue
		}
		if derr := secrets.Delete(ref); derr != nil {
			d.log.Warn("credential orphan purge failed", "error", derr.Error())
		}
	}
}

// newCredentialIDLocal mints a sec_ id with 128 random bits (design §8). The
// daemon mints it locally so the id shape never depends on the runtime import.
func newCredentialIDLocal() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return "sec_" + hex.EncodeToString(buf[:]), nil
}

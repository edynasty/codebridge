package daemon

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Phase 1.6 Slice 2 — BrowserProfile lifecycle (design §8, §9).
//
// A profile is a daemon-owned resource: files live under
// <data>/browser/profiles/<bpr_id> (0700) and the caller never supplies a
// path. Named profiles are durable user-level identities; ephemeral profiles
// are deleted on close/recovery through the same safe delete path. A named
// profile is NEVER deleted by session lifecycle. Deleting a profile removes
// only a daemon-owned, non-symlink directory addressed by a validated id;
// unknown paths are quarantined for local review, never recursively deleted.

// newBrowserProfileID mints a bpr_ id (random 128 bits, design §8).
func newBrowserProfileID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("daemon: browser profile id: %w", err)
	}
	return "bpr_" + hex.EncodeToString(buf), nil
}

// browserProfileDir returns the managed profile directory for a profile id.
// The id must be validated first (validBrowserProfileID or the legacy shape).
func browserProfileDir(dataDir, profileID string) string {
	return filepath.Join(dataDir, "browser", "profiles", profileID)
}

// managedBrowserProfileIDPattern is the set of directory names that may exist
// under the managed profiles root: v2 bpr_ ids (32 hex) and legacy Slice 1
// per-session bws_ dirs (24 hex) awaiting retirement.
var managedBrowserProfileIDPattern = regexp.MustCompile(`^(bpr_[0-9a-f]{32}|bws_[0-9a-f]{24})$`)

// probeChromiumProfileLock checks the Chromium singleton lock state of a
// profile directory BEFORE launch (design §8: probe the Chromium profile lock
// before every launch; a live holder makes the profile unavailable). It never
// deletes a lock blindly:
//
//   - no Singleton* files → the profile is free;
//   - a SingletonLock whose embedded pid is dead → the stale locks are
//     removed (verified dead, not blindly);
//   - a live holder or an unparseable lock → the profile is busy/unavailable.
func probeChromiumProfileLock(profileDir string) error {
	lockPath := filepath.Join(profileDir, "SingletonLock")
	info, err := os.Lstat(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("profile lock: stat: %w", err)
	}
	// Chromium's SingletonLock is a symlink named "<host>-<pid>" pointing at
	// the lock itself. A regular file is not a shape we can attribute safely.
	if info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("profile lock: unparseable SingletonLock (not a symlink); profile is unavailable pending local review")
	}
	target, err := os.Readlink(lockPath)
	if err != nil {
		return fmt.Errorf("profile lock: readlink: %w", err)
	}
	pid, ok := singletonLockPID(target)
	if !ok {
		return fmt.Errorf("profile lock: unparseable SingletonLock target %q; profile is unavailable pending local review", target)
	}
	if pid > 0 && processAlive(pid) {
		return fmt.Errorf("profile lock: held by live process %d", pid)
	}
	// Verified dead holder: remove the stale singleton entries so the launch
	// cannot be blocked by a crashed engine's leftovers.
	for _, name := range []string{"SingletonLock", "SingletonSocket", "SingletonCookie"} {
		if err := os.Remove(filepath.Join(profileDir, name)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("profile lock: remove stale %s: %w", name, err)
		}
	}
	return nil
}

// singletonLockPID extracts the trailing pid of Chromium's "<host>-<pid>"
// singleton lock target (or a bare pid).
func singletonLockPID(target string) (int, bool) {
	base := filepath.Base(strings.TrimSpace(target))
	if base == "" || base == "." || base == "/" {
		return 0, false
	}
	var pid int
	if _, err := fmt.Sscanf(base, "%d", &pid); err != nil {
		// "<host>-<pid>"
		if idx := strings.LastIndex(base, "-"); idx >= 0 && idx+1 < len(base) {
			if _, err := fmt.Sscanf(base[idx+1:], "%d", &pid); err != nil {
				return 0, false
			}
		} else {
			return 0, false
		}
	}
	if pid <= 0 {
		return 0, false
	}
	return pid, true
}

// processAlive reports whether pid is a live process. A signal-permission
// error still means the process exists (another user's or root's).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// safeRemoveBrowserProfile removes one managed profile directory by
// validated id (design §8/§11): the path must be exactly the managed root +
// id (no traversal), no path component may be a symlink, and the id must
// match the managed shapes. An unknown path is refused for local review,
// never recursively deleted. Removing a nonexistent directory succeeds
// idempotently.
func safeRemoveBrowserProfile(dataDir, profileID string) error {
	if !managedBrowserProfileIDPattern.MatchString(profileID) {
		return fmt.Errorf("profile delete: refusing unmanaged profile id %q", profileID)
	}
	dir := browserProfileDir(dataDir, profileID)
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("profile delete: stat %s: %w", dir, err)
	}
	// The root itself must be a real directory, never a symlink:
	// os.RemoveAll never follows symlinks below the root (it unlinks them),
	// so a symlinked root is the only path-traversal shape to refuse.
	// System-level prefix symlinks (macOS /var -> /private/var) are not the
	// directory's own mode and remain fine.
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("profile delete: %s is not a daemon-owned directory (mode %s); quarantined for local review", dir, info.Mode())
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("profile delete: remove %s: %w", dir, err)
	}
	return nil
}

// deleteBrowserProfile applies the profile delete sequence (design §8):
// mark lifecycle deleting (deny new reservations/revoke future use via the
// ready check) → remove the files by the safe path → mark deleted. A removal
// failure keeps the profile in deleting (restart-recoverable); an uncertain
// removal marks it unavailable and prevents reuse.
func (d *Daemon) deleteBrowserProfile(profileID, reason string) {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return
	}
	if _, err := store.TransitionBrowserProfile(profileID, "deleting", reason); err != nil {
		d.log.Error("browser profile deleting transition failed", "profile_id", profileID, "error", err.Error())
		return
	}
	if err := safeRemoveBrowserProfile(d.cfg.DataDir, profileID); err != nil {
		d.log.Error("browser profile file removal failed; profile stays unavailable until local repair", "profile_id", profileID, "error", err.Error())
		if _, terr := store.TransitionBrowserProfile(profileID, "unavailable", "removal_failed"); terr != nil {
			d.log.Error("browser profile unavailable transition failed", "profile_id", profileID, "error", terr.Error())
		}
		return
	}
	if _, err := store.TransitionBrowserProfile(profileID, "deleted", reason); err != nil {
		d.log.Error("browser profile deleted transition failed", "profile_id", profileID, "error", err.Error())
	}
}

// cleanupBrowserProfiles sweeps every profile recorded in lifecycle deleting
// (interrupted deletes, restart recovery, migrated legacy bws_ directories)
// and removes their directories through the safe path. It is idempotent and
// runs at daemon startup after session recovery: files are only touched
// after the store commit (design §11).
func (d *Daemon) cleanupBrowserProfiles() {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return
	}
	profiles, err := store.ListBrowserProfiles("deleting")
	if err != nil {
		d.log.Error("browser profile cleanup listing failed", "error", err.Error())
		return
	}
	for _, profile := range profiles {
		if err := safeRemoveBrowserProfile(d.cfg.DataDir, profile.ID); err != nil {
			d.log.Error("browser profile cleanup failed; retained for restart recovery", "profile_id", profile.ID, "error", err.Error())
			if _, terr := store.TransitionBrowserProfile(profile.ID, "unavailable", "cleanup_failed"); terr != nil {
				d.log.Error("browser profile unavailable transition failed", "profile_id", profile.ID, "error", terr.Error())
			}
			continue
		}
		if _, terr := store.TransitionBrowserProfile(profile.ID, "deleted", "cleanup"); terr != nil {
			d.log.Error("browser profile deleted transition failed", "profile_id", profile.ID, "error", terr.Error())
		}
	}
	// Retire orphaned staged ephemeral profiles (design §2: expiry or
	// cancellation deletes the staged metadata without launching Chrome): a
	// ready ephemeral profile referenced by no browser session, no live
	// grant and no pending approval is a staged id whose approval expired
	// or was denied. The sweep is idempotent and touches files only after
	// the store commit.
	ready, err := store.ListBrowserProfiles("")
	if err != nil {
		d.log.Error("browser staged profile listing failed", "error", err.Error())
		return
	}
	for _, profile := range ready {
		if profile.Kind != "ephemeral" || profile.Lifecycle != "ready" {
			continue
		}
		referenced, rerr := store.BrowserProfileReferenced(profile.ID)
		if rerr != nil {
			d.log.Error("browser staged profile reference check failed", "profile_id", profile.ID, "error", rerr.Error())
			continue
		}
		if referenced {
			continue
		}
		d.deleteBrowserProfile(profile.ID, "staged_expired")
	}
}

// stageEphemeralBrowserProfile mints a bpr_ id and durably stages its
// ephemeral profile row (lifecycle ready, recorded qualified browser
// identity and OSCrypt mode) BEFORE the approval request is rendered. The
// staged id is the stable resource an approval names and a retry reuses
// (design §2). Only the daemon mints: a caller-supplied nonexistent id is
// never accepted as a fresh profile, and the grant that authorizes the
// start is session-bound, so only the same principal/Session can spend it.
func (d *Daemon) stageEphemeralBrowserProfile() (string, *browserError) {
	store := browserBrokerStore(d.cfg.Store)
	if store == nil {
		return "", browserErr("unavailable", "browser_store_unwired", "the durable runtime store is not wired")
	}
	id, err := newBrowserProfileID()
	if err != nil {
		return "", browserErr("unavailable", "internal", err.Error())
	}
	identity, err := d.qualifiedBrowserIdentity().encode()
	if err != nil {
		return "", browserErr("unavailable", "internal", err.Error())
	}
	if _, cerr := store.CreateBrowserProfile(BrowserProfileSpec{
		ID:              id,
		Kind:            "ephemeral",
		BrowserIdentity: identity,
		OSCryptMode:     d.cfg.BrowserOSCryptMode,
	}); cerr != nil {
		return "", browserErr("unavailable", "internal", cerr.Error())
	}
	return id, nil
}

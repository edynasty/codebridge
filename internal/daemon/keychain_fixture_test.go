//go:build darwin && cgo

package daemon

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Phase 1.6 Slice 4 — backend fixtures supporting the production Keychain gate.
// These do not qualify an installed Developer ID daemon or LaunchAgent restart.
//
// Opt-in via CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1: these tests touch the REAL
// login keychain of the running user. Every namespace is a fresh random
// install id, so no production item is targeted. Cleanup is registered before
// writes and verified; failure is reported, not treated as guaranteed deletion.
//
// When explicitly executed, these fixtures exercise:
//   - same-identity silent roundtrip: write -> read -> list -> delete against
//     the real backend with user interaction disabled process-wide; success
//     means no prompt was possible and none was needed;
//   - namespace isolation: a second install id never sees another install's
//     item (read answers not-found, list excludes it) — items of one store
//     install are never read or adopted by another;
//   - orphan sweep: an item whose store row is gone is purged, never adopted;
//   - cross-identity refusal: a SECOND helper attempts to read the test item's
//     exact service/ref and must answer unavailable, while its own item works.
//     This helper is compiled ad-hoc; a different cdhash is not proof of a
//     different designated requirement. The release gate separately needs
//     verified identities, the installed external daemon and restart evidence.

const keychainFixtureSecretUser = "kc-fixture-user"
const keychainFixtureSecretPass = "kc-fixture-pass-9Qz!"

func keychainFixtureEnabled() bool {
	return os.Getenv("CODEBRIDGE_RUN_KEYCHAIN_FIXTURES") == "1"
}

func keychainFixtureInstallID(t *testing.T, tag string) string {
	t.Helper()
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		t.Fatal("install id generation failed")
	}
	return "fixture-" + tag + "-" + hex.EncodeToString(buf[:])
}

// keychainHelperSrc is a standalone program with minimal Security-framework
// access and its own process-wide interaction disable. It is compiled at test
// time, not a qualified Developer ID identity; see the gate limitation above.
// Exit codes: 0 success, 2 interaction-not-allowed/auth-failed, 3 item not found.
const keychainHelperSrc = `package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <CoreFoundation/CoreFoundation.h>
#include <string.h>
#include <stdlib.h>

static void disable_ui(void) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	SecKeychainSetUserInteractionAllowed(false);
#pragma clang diagnostic pop
}

static CFMutableDictionaryRef base(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 8,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef svc = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, svc);
	CFRelease(svc);
	CFDictionarySetValue(q, kSecAttrSynchronizable, kCFBooleanFalse);
	CFDictionarySetValue(q, kSecUseAuthenticationUI, kSecUseAuthenticationUISkip);
	CFStringRef acc = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	CFDictionarySetValue(q, kSecAttrAccount, acc);
	CFRelease(acc);
	return q;
}

static OSStatus set_item(const char *service, const char *account, const char *data) {
	CFMutableDictionaryRef q = base(service, account);
	CFDataRef blob = CFDataCreate(NULL, (const UInt8 *)data, (CFIndex)strlen(data));
	CFDictionarySetValue(q, kSecValueData, blob);
	OSStatus st = SecItemAdd(q, NULL);
	CFRelease(blob);
	CFRelease(q);
	return st;
}

static OSStatus get_item(const char *service, const char *account) {
	CFMutableDictionaryRef q = base(service, account);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef res = NULL;
	OSStatus st = SecItemCopyMatching(q, &res);
	if (res) CFRelease(res);
	CFRelease(q);
	return st;
}

static OSStatus del_item(const char *service, const char *account) {
	CFMutableDictionaryRef q = base(service, account);
	OSStatus st = SecItemDelete(q);
	CFRelease(q);
	return st;
}
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"
)

func main() {
	C.disable_ui()
	svc := C.CString(os.Args[1])
	acc := C.CString(os.Args[2])
	defer C.free(unsafe.Pointer(svc))
	defer C.free(unsafe.Pointer(acc))
	var st C.OSStatus
	switch os.Args[3] {
	case "write":
		data := C.CString("helper-item")
		defer C.free(unsafe.Pointer(data))
		st = C.set_item(svc, acc, data)
	case "read":
		st = C.get_item(svc, acc)
	case "delete":
		st = C.del_item(svc, acc)
	default:
		os.Exit(1)
	}
	switch st {
	case C.errSecSuccess:
		os.Exit(0)
	case C.errSecInteractionNotAllowed, C.errSecAuthFailed:
		os.Exit(2)
	case C.errSecItemNotFound:
		os.Exit(3)
	default:
		fmt.Fprintf(os.Stderr, "OSStatus %d\n", int(st))
		os.Exit(1)
	}
}
`

// buildKeychainHelper compiles the second-identity helper once per test.
func buildKeychainHelper(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gomod := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(gomod, []byte("module kchelper\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal("write go.mod failed")
	}
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(keychainHelperSrc), 0o600); err != nil {
		t.Fatal("write helper source failed")
	}
	bin := filepath.Join(dir, "kchelper")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	if err := cmd.Run(); err != nil {
		t.Fatal("build helper failed")
	}
	return bin
}

// Read even after a failed delete: absence and successful cleanup are separate
// requirements. Always clear any material returned by a surprising backend.
func keychainFixtureCleanup(store SecretStore, ref string) (deleted, absent bool) {
	deleted = store.Delete(ref) == nil
	absent = keychainFixtureAbsent(store, ref)
	return
}

func keychainFixtureAbsent(store SecretStore, ref string) bool {
	got, err := store.Read(ref)
	defer got.Clear()
	return errors.Is(err, ErrSecretNotFound)
}

func keychainFixtureOwn(t *testing.T, store SecretStore, namespace, ref string) {
	t.Helper()
	t.Cleanup(func() {
		deleted, absent := keychainFixtureCleanup(store, ref)
		if !deleted {
			t.Errorf("cleanup delete failed: namespace=%s ref=%s", namespace, ref)
		}
		if !absent {
			t.Errorf("cleanup absence not proven: namespace=%s ref=%s", namespace, ref)
		}
	})
}

func keychainFixtureWrite(store SecretStore, ref string, material SecretMaterial) error {
	defer material.Clear()
	return store.Write(ref, material)
}

// This stub exercises cleanup without calling any platform backend. Embedded
// unused methods deliberately have no implementation: cleanup only deletes/reads.
type keychainFixtureCleanupStub struct {
	SecretStore
	deleteErr error
	readErr   error
	material  SecretMaterial
	deleted   bool
	read      bool
}

func (s *keychainFixtureCleanupStub) Delete(string) error {
	s.deleted = true
	return s.deleteErr
}

func (s *keychainFixtureCleanupStub) Read(string) (SecretMaterial, error) {
	s.read = true
	return s.material, s.readErr
}

func TestKeychainFixtureCleanupContract(t *testing.T) {
	for _, tc := range []struct {
		name        string
		deleteErr   error
		readErr     error
		wantDeleted bool
		wantAbsent  bool
	}{
		{"absent", nil, ErrSecretNotFound, true, true},
		{"delete_failure_even_if_absent", ErrSecretUnavailable, ErrSecretNotFound, false, true},
		{"item_remains", nil, nil, true, false},
		{"read_unavailable", nil, ErrSecretUnavailable, true, false},
		{"both_unavailable", ErrSecretUnavailable, ErrSecretUnavailable, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			material := SecretMaterial{Username: []byte("synthetic-user"), Password: []byte("synthetic-pass")}
			defer material.Clear()
			store := &keychainFixtureCleanupStub{deleteErr: tc.deleteErr, readErr: tc.readErr, material: material}
			deleted, absent := keychainFixtureCleanup(store, "sec_fixture_cleanup")
			if deleted != tc.wantDeleted || absent != tc.wantAbsent {
				t.Fatal("cleanup classification mismatch")
			}
			if !store.deleted || !store.read {
				t.Fatal("cleanup must attempt deletion and verify absence even after failure")
			}
			for _, buf := range [][]byte{material.Username, material.Password} {
				for _, b := range buf {
					if b != 0 {
						t.Fatal("cleanup read material was not cleared")
					}
				}
			}
		})
	}
}

// TestFixtureKeychainSameIdentityAndNamespace proves the silent same-identity
// roundtrip and install-id namespace isolation against the real login
// keychain.
func TestFixtureKeychainSameIdentityAndNamespace(t *testing.T) {
	if !keychainFixtureEnabled() {
		t.Skip("real-keychain fixtures require CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1")
	}
	install := keychainFixtureInstallID(t, "a")
	store := newKeychainSecretStore(install)
	ref := "sec_fixture_roundtrip"
	keychainFixtureOwn(t, store, keychainServiceName(install), ref)
	if err := keychainFixtureWrite(store, ref, SecretMaterial{Username: []byte(keychainFixtureSecretUser), Password: []byte(keychainFixtureSecretPass)}); err != nil {
		t.Fatal("write failed")
	}
	// Same identity reads its own item back, silently (interaction is
	// disabled process-wide: a prompt would have surfaced as an error).
	got, err := store.Read(ref)
	defer got.Clear()
	if err != nil {
		t.Fatal("read own item failed")
	}
	if string(got.Username) != keychainFixtureSecretUser || string(got.Password) != keychainFixtureSecretPass {
		t.Fatal("roundtrip values did not match")
	}
	got.Clear()
	refs, err := store.List()
	if err != nil || len(refs) != 1 || refs[0] != ref {
		t.Fatal("list own namespace failed or did not contain exactly the owned ref")
	}
	// A different install id never sees the item.
	other := newKeychainSecretStore(keychainFixtureInstallID(t, "b"))
	if !keychainFixtureAbsent(other, ref) {
		t.Fatal("foreign install read did not answer not-found")
	}
	otherRefs, err := other.List()
	if err != nil || len(otherRefs) != 0 {
		t.Fatal("foreign install list failed or was not empty")
	}
	// Delete is idempotent and removes the item from the namespace.
	if err := store.Delete(ref); err != nil {
		t.Fatal("delete failed")
	}
	if err := store.Delete(ref); err != nil {
		t.Fatal("second delete failed")
	}
	if !keychainFixtureAbsent(store, ref) {
		t.Fatal("read after delete did not answer not-found")
	}
}

// TestFixtureKeychainOrphanSweep proves an item with no live store row is
// purged by the recovery sweep and never adopted.
func TestFixtureKeychainOrphanSweep(t *testing.T) {
	if !keychainFixtureEnabled() {
		t.Skip("real-keychain fixtures require CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1")
	}
	path := filepath.Join(t.TempDir(), "runtime.db")
	storeRT, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal("OpenRuntimeStore failed")
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = storeRT })
	install := keychainFixtureInstallID(t, "sweep")
	secrets := newKeychainSecretStore(install)
	orphan := "sec_fixture_orphan"
	keychainFixtureOwn(t, secrets, keychainServiceName(install), orphan)
	if err := keychainFixtureWrite(secrets, orphan, SecretMaterial{Username: []byte("orphan-user"), Password: []byte("orphan-pass")}); err != nil {
		t.Fatal("write orphan failed")
	}
	// An empty credential store means no row backs the ref: the sweep must
	// purge it.
	d.sweepOrphanSecrets(credentialStore(d.cfg.Store), secrets)
	if !keychainFixtureAbsent(secrets, orphan) {
		t.Fatal("orphan absence after sweep not proven")
	}
}

// TestFixtureKeychainCrossIdentityRefusal proves the ACL boundary: a second
// binary with a different code signature cannot read an item this identity
// created — unavailable, never a prompt — while that same binary reads an
// item it created itself silently.
func TestFixtureKeychainCrossIdentityRefusal(t *testing.T) {
	if !keychainFixtureEnabled() {
		t.Skip("real-keychain fixtures require CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1")
	}
	helper := buildKeychainHelper(t)
	install := keychainFixtureInstallID(t, "x")
	service := keychainServiceName(install)
	ref := "sec_fixture_acl"

	// The test identity creates the item in the real keychain.
	store := newKeychainSecretStore(install)
	keychainFixtureOwn(t, store, service, ref)
	if err := keychainFixtureWrite(store, ref, SecretMaterial{Username: []byte("acl-user"), Password: []byte("acl-pass")}); err != nil {
		t.Fatal("write failed")
	}

	// Second identity: reading the test identity's item must be refused
	// without a prompt (exit 2), never silently granted (exit 0).
	cmd := exec.Command(helper, service, ref, "read")
	err := cmd.Run()
	code := 1
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	} else {
		code = 0
	}
	if code == 0 {
		t.Fatal("a differently signed binary read the item silently")
	}
	if code != 2 {
		t.Fatal("cross-identity read did not answer unavailable without a prompt")
	}

	// Same identity (the helper's own namespace): write then read stays
	// silent, and the helper cleans up after itself.
	ownService := service + "-helper"
	t.Cleanup(func() {
		if err := exec.Command(helper, ownService, ref, "delete").Run(); err != nil {
			t.Errorf("helper cleanup delete failed: namespace=%s ref=%s", ownService, ref)
		}
		err := exec.Command(helper, ownService, ref, "read").Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 3 {
			t.Errorf("helper cleanup absence not proven: namespace=%s ref=%s", ownService, ref)
		}
	})
	if err := exec.Command(helper, ownService, ref, "write").Run(); err != nil {
		t.Fatal("helper write own item failed")
	}
	if err := exec.Command(helper, ownService, ref, "read").Run(); err != nil {
		t.Fatal("helper read own item failed")
	}
}

// TestFixtureKeychainInstallCoexistence proves startup recovery of one
// install does not delete or adopt another valid install's namespace.
func TestFixtureKeychainInstallCoexistence(t *testing.T) {
	if !keychainFixtureEnabled() {
		t.Skip("real-keychain fixtures require CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1")
	}
	path := filepath.Join(t.TempDir(), "runtime.db")
	storeRT, err := OpenRuntimeStore(path)
	if err != nil {
		t.Fatal("OpenRuntimeStore failed")
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = storeRT })
	own := newKeychainSecretStore(keychainFixtureInstallID(t, "own"))
	otherInstall := keychainFixtureInstallID(t, "other")
	other := newKeychainSecretStore(otherInstall)
	ref := "sec_fixture_coexist"
	keychainFixtureOwn(t, other, keychainServiceName(otherInstall), ref)
	if err := keychainFixtureWrite(other, ref, SecretMaterial{Username: []byte("other-user"), Password: []byte("other-pass")}); err != nil {
		t.Fatal("write other install failed")
	}
	d.cfg.Secrets = own
	d.recoverCredentialsOnStartup()
	got, rerr := other.Read(ref)
	defer got.Clear()
	if rerr != nil || string(got.Password) != "other-pass" {
		t.Fatal("other install did not survive startup recovery")
	}
	if !keychainFixtureAbsent(own, ref) {
		t.Fatal("startup namespace isolation not proven")
	}
}

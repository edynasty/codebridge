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

// Phase 1.6 Slice 4 — production Keychain proof (design §7; release gate:
// "secure fill passes A13–A14 and the production-signed Keychain proof").
//
// Opt-in via CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1: these tests touch the REAL
// login keychain of the running user. Every namespace is a fresh random
// install id, so no production item is ever read, written or deleted, and
// every item a test creates is deleted on the path that created it.
//
// Proven here:
//   - same-identity silent roundtrip: write -> read -> list -> delete against
//     the real backend with user interaction disabled process-wide; success
//     means no prompt was possible and none was needed;
//   - namespace isolation: a second install id never sees another install's
//     item (read answers not-found, list excludes it) — items of one store
//     install are never read or adopted by another;
//   - orphan sweep: an item whose store row is gone is purged, never adopted;
//   - cross-identity refusal: a SECOND binary with a different code signature
//     (compiled ad-hoc at test time, so its cdhash differs) cannot read an
//     item the test identity created — it answers unavailable WITHOUT a
//     prompt (its own process also disables keychain user interaction),
//     while that same binary reads an item it created itself silently.

const keychainFixtureSecretUser = "kc-fixture-user"
const keychainFixtureSecretPass = "kc-fixture-pass-9Qz!"

func keychainFixtureEnabled() bool {
	return os.Getenv("CODEBRIDGE_RUN_KEYCHAIN_FIXTURES") == "1"
}

func keychainFixtureInstallID(t *testing.T, tag string) string {
	t.Helper()
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		t.Fatalf("install id: %v", err)
	}
	return "fixture-" + tag + "-" + hex.EncodeToString(buf[:])
}

// keychainHelperSrc is a standalone program with its OWN minimal Security
// framework access and its own process-wide interaction disable. It is
// compiled at test time, so its code signature (cdhash) differs from the test
// binary's: exactly the "second identity" the ACL proof needs. Exit codes:
// 0 success, 2 interaction-not-allowed/auth-failed, 3 item not found.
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
		t.Fatalf("write go.mod: %v", err)
	}
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(keychainHelperSrc), 0o600); err != nil {
		t.Fatalf("write helper source: %v", err)
	}
	bin := filepath.Join(dir, "kchelper")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build helper: %v\n%s", err, out)
	}
	return bin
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
	m := SecretMaterial{Username: []byte(keychainFixtureSecretUser), Password: []byte(keychainFixtureSecretPass)}
	if err := store.Write(ref, m); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Cleanup(func() { _ = store.Delete(ref) })
	// Same identity reads its own item back, silently (interaction is
	// disabled process-wide: a prompt would have surfaced as an error).
	got, err := store.Read(ref)
	if err != nil {
		t.Fatalf("read own item: %v", err)
	}
	if string(got.Username) != keychainFixtureSecretUser || string(got.Password) != keychainFixtureSecretPass {
		t.Fatalf("roundtrip values: %+v", got)
	}
	got.Clear()
	refs, err := store.List()
	if err != nil || len(refs) != 1 || refs[0] != ref {
		t.Fatalf("list own namespace: %v %v", refs, err)
	}
	// A different install id never sees the item.
	other := newKeychainSecretStore(keychainFixtureInstallID(t, "b"))
	if _, rerr := other.Read(ref); !errors.Is(rerr, ErrSecretNotFound) {
		t.Fatalf("foreign install read: %v, want ErrSecretNotFound", rerr)
	}
	otherRefs, err := other.List()
	if err != nil || len(otherRefs) != 0 {
		t.Fatalf("foreign install list: %v %v", otherRefs, err)
	}
	// Delete is idempotent and removes the item from the namespace.
	if err := store.Delete(ref); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := store.Delete(ref); err != nil {
		t.Fatalf("second delete must be idempotent: %v", err)
	}
	if _, rerr := store.Read(ref); !errors.Is(rerr, ErrSecretNotFound) {
		t.Fatalf("read after delete: %v, want ErrSecretNotFound", rerr)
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
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = storeRT })
	install := keychainFixtureInstallID(t, "sweep")
	secrets := newKeychainSecretStore(install)
	orphan := "sec_fixture_orphan"
	if err := secrets.Write(orphan, SecretMaterial{Username: []byte("orphan-user"), Password: []byte("orphan-pass")}); err != nil {
		t.Fatalf("write orphan: %v", err)
	}
	t.Cleanup(func() { _ = secrets.Delete(orphan) })
	// An empty credential store means no row backs the ref: the sweep must
	// purge it.
	d.sweepOrphanSecrets(credentialStore(d.cfg.Store), secrets)
	if _, rerr := secrets.Read(orphan); !errors.Is(rerr, ErrSecretNotFound) {
		t.Fatalf("orphan survived the sweep: %v", rerr)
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
	if err := store.Write(ref, SecretMaterial{Username: []byte("acl-user"), Password: []byte("acl-pass")}); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Cleanup(func() { _ = store.Delete(ref) })

	// Second identity: reading the test identity's item must be refused
	// without a prompt (exit 2), never silently granted (exit 0).
	cmd := exec.Command(helper, service, ref, "read")
	out, err := cmd.CombinedOutput()
	code := 1
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	} else {
		code = 0
	}
	if code == 0 {
		t.Fatalf("a differently signed binary read the item silently: %s", out)
	}
	if code != 2 {
		t.Fatalf("cross-identity read exit = %d (%s), want 2 (unavailable, no prompt)", code, out)
	}

	// Same identity (the helper's own namespace): write then read stays
	// silent, and the helper cleans up after itself.
	ownService := service + "-helper"
	t.Cleanup(func() { _ = exec.Command(helper, ownService, ref, "delete").Run() })
	if out, err := exec.Command(helper, ownService, ref, "write").CombinedOutput(); err != nil {
		t.Fatalf("helper write own item: %v\n%s", err, out)
	}
	if out, err := exec.Command(helper, ownService, ref, "read").CombinedOutput(); err != nil {
		t.Fatalf("helper read own item: %v\n%s", err, out)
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
		t.Fatalf("OpenRuntimeStore: %v", err)
	}
	d := testDaemon(t, func(cfg *Config) { cfg.Store = storeRT })
	own := newKeychainSecretStore(keychainFixtureInstallID(t, "own"))
	other := newKeychainSecretStore(keychainFixtureInstallID(t, "other"))
	ref := "sec_fixture_coexist"
	if err := other.Write(ref, SecretMaterial{Username: []byte("other-user"), Password: []byte("other-pass")}); err != nil {
		t.Fatalf("write other install: %v", err)
	}
	t.Cleanup(func() { _ = other.Delete(ref) })
	d.cfg.Secrets = own
	d.recoverCredentialsOnStartup()
	got, rerr := other.Read(ref)
	if rerr != nil || string(got.Password) != "other-pass" {
		t.Fatalf("other install did not survive startup recovery: %+v, %v", got, rerr)
	}
	if _, rerr := own.Read(ref); !errors.Is(rerr, ErrSecretNotFound) {
		t.Fatalf("startup adopted the other install's item: %v", rerr)
	}
}

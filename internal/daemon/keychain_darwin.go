//go:build darwin && cgo

package daemon

// Phase 1.6 Slice 4 — macOS Keychain SecretStore (design §7).
//
// Item class: generic password in the LOGIN FILE keychain (the class the
// 2026-10-06 production spike chose and proved: docs/v2/evidence/browser-
// spike-20261006). A bare LaunchAgent executable carries no provisioning
// profile, so the data-protection keychain is not available; the file
// keychain item's ACL binds the creating code signature, and the daemon
// reads its own items prompt-free after restart and same-identity update
// (spike: 7.6 s silent post-restart run, zero securityd activity).
//
// Namespace: one service name per store install —
// "com.codebridge.codebridged.credentials.v1.<install_id>" — with the
// credential id as the account. Items of one store install are never read
// or adopted by another; the orphan sweep enumerates exactly this
// namespace.
//
// No-prompt rule: EVERY query carries kSecUseAuthenticationUI =
// kSecUseAuthenticationUISkip, and the process additionally disables
// keychain user interaction at init. A locked keychain, an ACL denial or a
// mismatched/ad-hoc/development signing identity therefore answers
// ErrSecretUnavailable (-> unavailable/keychain_unavailable, human action)
// instead of raising a background OS prompt.

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <CoreFoundation/CoreFoundation.h>
#include <string.h>
#include <stdlib.h>

// cb_kc_disable_ui turns off keychain user interaction for this process:
// background work can never raise a prompt even from a code path that
// forgot the per-query attribute.
static void cb_kc_disable_ui(void) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	// Process-wide backstop: even a code path that forgot the per-query
	// kSecUseAuthenticationUISkip can never raise a background prompt.
	SecKeychainSetUserInteractionAllowed(false);
#pragma clang diagnostic pop
}

static CFMutableDictionaryRef cb_kc_base(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 8,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	if (q == NULL) return NULL;
	CFStringRef svc = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	if (svc == NULL) { CFRelease(q); return NULL; }
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, svc);
	CFRelease(svc);
	// Never synchronize secret material off this device.
	CFDictionarySetValue(q, kSecAttrSynchronizable, kCFBooleanFalse);
	// No user interaction, ever: locked/denied answers an error instead of
	// prompting (design §7).
	CFDictionarySetValue(q, kSecUseAuthenticationUI, kSecUseAuthenticationUISkip);
	if (account != NULL) {
		CFStringRef acc = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
		if (acc == NULL) { CFRelease(q); return NULL; }
		CFDictionarySetValue(q, kSecAttrAccount, acc);
		CFRelease(acc);
	}
	return q;
}

// cb_kc_set creates or replaces the item's data (idempotent on the ref).
static OSStatus cb_kc_set(const char *service, const char *account,
                          const void *data, size_t len) {
	CFMutableDictionaryRef q = cb_kc_base(service, account);
	if (q == NULL) return errSecAllocate;
	CFDataRef blob = CFDataCreate(NULL, (const UInt8 *)data, (CFIndex)len);
	if (blob == NULL) { CFRelease(q); return errSecAllocate; }
	CFDictionarySetValue(q, kSecValueData, blob);

	OSStatus st = SecItemAdd(q, NULL);
	if (st == errSecDuplicateItem) {
		// Replace the existing item's data in place (same-identity update
		// keeps the ACL prompt-free per the spike).
		CFMutableDictionaryRef upd = CFDictionaryCreateMutable(NULL, 2,
			&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		if (upd == NULL) { CFRelease(blob); CFRelease(q); return errSecAllocate; }
		CFDictionarySetValue(upd, kSecValueData, blob);
		st = SecItemUpdate(q, upd);
		CFRelease(upd);
	}
	CFRelease(blob);
	CFRelease(q);
	return st;
}

// cb_kc_get copies the item data into out (capacity outlen); *outlen is set
// to the actual length. errSecItemNotFound when absent.
static OSStatus cb_kc_get(const char *service, const char *account,
                          void *out, size_t outlen, size_t *written) {
	*written = 0;
	CFMutableDictionaryRef q = cb_kc_base(service, account);
	if (q == NULL) return errSecAllocate;
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef res = NULL;
	OSStatus st = SecItemCopyMatching(q, &res);
	CFRelease(q);
	if (st != errSecSuccess) return st;
	if (res == NULL || CFGetTypeID(res) != CFDataGetTypeID()) {
		if (res) CFRelease(res);
		return errSecParam;
	}
	CFDataRef data = (CFDataRef)res;
	CFIndex n = CFDataGetLength(data);
	if (n < 0 || (size_t)n > outlen) { CFRelease(res); return errSecParam; }
	memcpy(out, CFDataGetBytePtr(data), (size_t)n);
	*written = (size_t)n;
	CFRelease(res);
	return errSecSuccess;
}

// cb_kc_delete removes the item; a missing item is success (idempotent).
static OSStatus cb_kc_delete(const char *service, const char *account) {
	CFMutableDictionaryRef q = cb_kc_base(service, account);
	if (q == NULL) return errSecAllocate;
	OSStatus st = SecItemDelete(q);
	CFRelease(q);
	if (st == errSecItemNotFound) return errSecSuccess;
	return st;
}

// cb_kc_list appends every account of the service to out, newline
// separated, bounded by outlen (truncation answers errSecParam so the
// caller fails closed instead of sweeping a partial namespace).
static OSStatus cb_kc_list(const char *service, char *out, size_t outlen, size_t *written) {
	*written = 0;
	if (outlen == 0) return errSecParam;
	out[0] = 0;
	CFMutableDictionaryRef q = cb_kc_base(service, NULL);
	if (q == NULL) return errSecAllocate;
	CFDictionarySetValue(q, kSecReturnAttributes, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitAll);
	CFTypeRef res = NULL;
	OSStatus st = SecItemCopyMatching(q, &res);
	CFRelease(q);
	if (st == errSecItemNotFound) return errSecSuccess; // empty namespace
	if (st != errSecSuccess) return st;
	if (res == NULL || CFGetTypeID(res) != CFArrayGetTypeID()) {
		if (res) CFRelease(res);
		return errSecParam;
	}
	CFArrayRef items = (CFArrayRef)res;
	CFIndex count = CFArrayGetCount(items);
	size_t used = 0;
	for (CFIndex i = 0; i < count; i++) {
		CFDictionaryRef attrs = (CFDictionaryRef)CFArrayGetValueAtIndex(items, i);
		if (attrs == NULL) continue;
		CFStringRef acc = (CFStringRef)CFDictionaryGetValue(attrs, kSecAttrAccount);
		if (acc == NULL || CFGetTypeID(acc) != CFStringGetTypeID()) continue;
		CFIndex need = CFStringGetMaximumSizeForEncoding(CFStringGetLength(acc), kCFStringEncodingUTF8) + 2;
		if (used + (size_t)need + 1 > outlen) { CFRelease(res); return errSecParam; }
		if (used > 0) { out[used++] = '\n'; }
		CFIndex got = 0;
		if (!CFStringGetCString(acc, out + used, (CFIndex)(outlen - used), kCFStringEncodingUTF8)) {
			CFRelease(res);
			return errSecParam;
		}
		got = (CFIndex)strlen(out + used);
		used += (size_t)got;
	}
	out[used] = 0;
	*written = used;
	CFRelease(res);
	return errSecSuccess;
}

// cb_kc_purge_foreign deletes every generic-password item whose service is a
// daemon credential namespace other than keep. Attributes only: secret bytes
// are never copied out. A missing match is success.
static OSStatus cb_kc_purge_foreign(const char *prefix, const char *keep) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 6,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	if (q == NULL) return errSecAllocate;
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrSynchronizable, kCFBooleanFalse);
	CFDictionarySetValue(q, kSecUseAuthenticationUI, kSecUseAuthenticationUISkip);
	CFDictionarySetValue(q, kSecReturnAttributes, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitAll);
	CFTypeRef res = NULL;
	OSStatus st = SecItemCopyMatching(q, &res);
	CFRelease(q);
	if (st == errSecItemNotFound) return errSecSuccess;
	if (st != errSecSuccess) return st;
	if (res == NULL || CFGetTypeID(res) != CFArrayGetTypeID()) {
		if (res) CFRelease(res);
		return errSecParam;
	}
	CFArrayRef items = (CFArrayRef)res;
	CFIndex count = CFArrayGetCount(items);
	CFStringRef prefixRef = CFStringCreateWithCString(NULL, prefix, kCFStringEncodingUTF8);
	CFStringRef keepRef = CFStringCreateWithCString(NULL, keep, kCFStringEncodingUTF8);
	if (prefixRef == NULL || keepRef == NULL) {
		if (prefixRef) CFRelease(prefixRef);
		if (keepRef) CFRelease(keepRef);
		CFRelease(res);
		return errSecAllocate;
	}
	OSStatus worst = errSecSuccess;
	for (CFIndex i = 0; i < count; i++) {
		CFDictionaryRef attrs = (CFDictionaryRef)CFArrayGetValueAtIndex(items, i);
		if (attrs == NULL) continue;
		CFStringRef svc = (CFStringRef)CFDictionaryGetValue(attrs, kSecAttrService);
		CFStringRef acc = (CFStringRef)CFDictionaryGetValue(attrs, kSecAttrAccount);
		if (svc == NULL || acc == NULL) continue;
		if (!CFStringHasPrefix(svc, prefixRef) || CFStringCompare(svc, keepRef, 0) == kCFCompareEqualTo) continue;
		char sbuf[512], abuf[256];
		if (!CFStringGetCString(svc, sbuf, sizeof sbuf, kCFStringEncodingUTF8)) continue;
		if (!CFStringGetCString(acc, abuf, sizeof abuf, kCFStringEncodingUTF8)) continue;
		OSStatus dst = cb_kc_delete(sbuf, abuf);
		if (dst != errSecSuccess && worst == errSecSuccess) worst = dst;
	}
	CFRelease(prefixRef);
	CFRelease(keepRef);
	CFRelease(res);
	return worst;
}
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

// keychainSecretStore is the production SecretStore: generic-password items
// in the login file keychain under the daemon-scoped service namespace.
type keychainSecretStore struct {
	service string
	once    sync.Once
}

// Bounds for one Keychain item payload (the JSON envelope of username +
// password); the IPC boundary enforces tighter per-field limits.
const (
	keychainMaxSecretBytes = 16 * 1024
	keychainListMaxBytes   = 64 * 1024
)

// keychainServiceName renders the daemon-scoped service namespace carrying
// the store install id (design §7).
func keychainServiceName(installID string) string {
	return "com.codebridge.codebridged.credentials.v1." + installID
}

// newKeychainSecretStore builds the production backend for one store
// install. User interaction is disabled process-wide exactly once: no
// background keychain operation can ever raise an OS prompt.
func newKeychainSecretStore(installID string) *keychainSecretStore {
	s := &keychainSecretStore{service: keychainServiceName(installID)}
	s.once.Do(func() { C.cb_kc_disable_ui() })
	return s
}

// kcError maps an OSStatus onto the port sentinels. Only the numeric code
// is retained: no backend text ever reaches callers or logs beyond it.
func kcError(op string, st C.OSStatus) error {
	code := int(st)
	switch st {
	case C.errSecItemNotFound:
		return ErrSecretNotFound
	case C.errSecInteractionNotAllowed, C.errSecAuthFailed, C.errSecNotAvailable, C.errSecDecode:
		return fmt.Errorf("%w: %s (OSStatus %d)", ErrSecretUnavailable, op, code)
	default:
		return fmt.Errorf("%w: %s failed (OSStatus %d)", ErrSecretUnavailable, op, code)
	}
}

// keychainPayload is the item envelope. It is marshaled to bytes for the
// Keychain and zeroized as practical after use.
type keychainPayload struct {
	U string `json:"u"`
	P string `json:"p"`
}

func (s *keychainSecretStore) Write(ref string, m SecretMaterial) error {
	if ref == "" {
		return fmt.Errorf("%w: empty ref", ErrSecretUnavailable)
	}
	payload, err := json.Marshal(keychainPayload{U: string(m.Username), P: string(m.Password)})
	if err != nil {
		return fmt.Errorf("%w: encode payload: %v", ErrSecretUnavailable, err)
	}
	defer func() {
		for i := range payload {
			payload[i] = 0
		}
	}()
	csvc := C.CString(s.service)
	cacc := C.CString(ref)
	defer C.free(unsafe.Pointer(csvc))
	defer C.free(unsafe.Pointer(cacc))
	var dataPtr unsafe.Pointer
	if len(payload) > 0 {
		dataPtr = unsafe.Pointer(&payload[0])
	}
	st := C.cb_kc_set(csvc, cacc, dataPtr, C.size_t(len(payload)))
	if st != C.errSecSuccess {
		return kcError("write", st)
	}
	return nil
}

func (s *keychainSecretStore) Read(ref string) (SecretMaterial, error) {
	if ref == "" {
		return SecretMaterial{}, fmt.Errorf("%w: empty ref", ErrSecretUnavailable)
	}
	buf := make([]byte, keychainMaxSecretBytes)
	csvc := C.CString(s.service)
	cacc := C.CString(ref)
	defer C.free(unsafe.Pointer(csvc))
	defer C.free(unsafe.Pointer(cacc))
	var written C.size_t
	st := C.cb_kc_get(csvc, cacc, unsafe.Pointer(&buf[0]), C.size_t(len(buf)), &written)
	if st != C.errSecSuccess {
		return SecretMaterial{}, kcError("read", st)
	}
	var payload keychainPayload
	if err := json.Unmarshal(buf[:int(written)], &payload); err != nil {
		// A malformed item is never trusted (never adopted): unavailable.
		for i := range buf {
			buf[i] = 0
		}
		return SecretMaterial{}, fmt.Errorf("%w: malformed item", ErrSecretUnavailable)
	}
	for i := range buf {
		buf[i] = 0
	}
	return SecretMaterial{Username: []byte(payload.U), Password: []byte(payload.P)}, nil
}

func (s *keychainSecretStore) Delete(ref string) error {
	if ref == "" {
		return fmt.Errorf("%w: empty ref", ErrSecretUnavailable)
	}
	csvc := C.CString(s.service)
	cacc := C.CString(ref)
	defer C.free(unsafe.Pointer(csvc))
	defer C.free(unsafe.Pointer(cacc))
	st := C.cb_kc_delete(csvc, cacc)
	if st != C.errSecSuccess {
		return kcError("delete", st)
	}
	return nil
}

func (s *keychainSecretStore) List() ([]string, error) {
	buf := make([]byte, keychainListMaxBytes)
	csvc := C.CString(s.service)
	defer C.free(unsafe.Pointer(csvc))
	var written C.size_t
	st := C.cb_kc_list(csvc, (*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf)), &written)
	if st != C.errSecSuccess {
		return nil, kcError("list", st)
	}
	raw := string(buf[:int(written)])
	if raw == "" {
		return nil, nil
	}
	return strings.Split(raw, "\n"), nil
}

// credentialServicePrefix is the daemon-scoped service prefix. Items under
// any other suffix belong to a different store install and are never adopted.
const credentialServicePrefix = "com.codebridge.codebridged.credentials.v1."

// PurgeForeignNamespaces deletes daemon credential items that are not in this
// store's namespace. Startup recovery does not call it: another valid
// install must keep its namespace. It never reads secret bytes.
func (s *keychainSecretStore) PurgeForeignNamespaces() error {
	prefix := C.CString(credentialServicePrefix)
	keep := C.CString(s.service)
	defer C.free(unsafe.Pointer(prefix))
	defer C.free(unsafe.Pointer(keep))
	st := C.cb_kc_purge_foreign(prefix, keep)
	if st != C.errSecSuccess {
		return kcError("purge-foreign", st)
	}
	return nil
}

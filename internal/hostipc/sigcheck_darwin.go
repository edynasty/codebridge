//go:build darwin && cgo

package hostipc

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <CoreFoundation/CoreFoundation.h>
#include <libproc.h>
#include <sys/proc_info.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

static int cb_process_start_time(int pid, uint64_t *sec, uint64_t *usec) {
	struct proc_bsdinfo info;
	int ret = proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, (int)sizeof(info));
	if (ret != (int)sizeof(info)) return -1;
	*sec = (uint64_t)info.pbi_start_tvsec;
	*usec = (uint64_t)info.pbi_start_tvusec;
	return 0;
}

static int cb_process_uid_and_start_time(int pid, uint32_t *uid, uint64_t *sec, uint64_t *usec) {
	struct proc_bsdinfo info;
	int ret = proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, (int)sizeof(info));
	if (ret != (int)sizeof(info)) return -1;
	*uid = (uint32_t)info.pbi_uid;
	*sec = (uint64_t)info.pbi_start_tvsec;
	*usec = (uint64_t)info.pbi_start_tvusec;
	return 0;
}

static int cb_process_path(int pid, char *out, size_t outlen) {
	if (outlen == 0) return -1;
	out[0] = 0;
	int ret = proc_pidpath(pid, out, (uint32_t)outlen);
	if (ret <= 0) return -1;
	return 0;
}

static int cb_read_bundle_unsigned_info(
	const char *appBundlePath,
	char *bundleIDOut, size_t bundleIDLen,
	char *buildKindOut, size_t buildKindLen,
	char *teamOut, size_t teamLen,
	int *unsignedFlagOut
) {
	if (bundleIDLen > 0) bundleIDOut[0] = 0;
	if (buildKindLen > 0) buildKindOut[0] = 0;
	if (teamLen > 0) teamOut[0] = 0;
	if (unsignedFlagOut != NULL) *unsignedFlagOut = 0;
	if (appBundlePath == NULL || appBundlePath[0] == 0) return -1;

	CFURLRef bundleURL = CFURLCreateFromFileSystemRepresentation(
		NULL, (const UInt8 *)appBundlePath, (CFIndex)strlen(appBundlePath), true);
	if (bundleURL == NULL) return -1;

	CFDictionaryRef info = CFBundleCopyInfoDictionaryForURL(bundleURL);
	CFRelease(bundleURL);
	if (info == NULL) return -1;

	CFTypeRef bid = CFDictionaryGetValue(info, CFSTR("CFBundleIdentifier"));
	if (bid != NULL && CFGetTypeID(bid) == CFStringGetTypeID() && bundleIDLen > 0) {
		CFStringGetCString((CFStringRef)bid, bundleIDOut, (CFIndex)bundleIDLen, kCFStringEncodingUTF8);
	}
	CFTypeRef kind = CFDictionaryGetValue(info, CFSTR("CodeBridgeBuildKind"));
	if (kind != NULL && CFGetTypeID(kind) == CFStringGetTypeID() && buildKindLen > 0) {
		CFStringGetCString((CFStringRef)kind, buildKindOut, (CFIndex)buildKindLen, kCFStringEncodingUTF8);
	}
	CFTypeRef team = CFDictionaryGetValue(info, CFSTR("CodeBridgeExpectedTeamIdentifier"));
	if (team != NULL && CFGetTypeID(team) == CFStringGetTypeID() && teamLen > 0) {
		CFStringGetCString((CFStringRef)team, teamOut, (CFIndex)teamLen, kCFStringEncodingUTF8);
	}
	CFTypeRef uflag = CFDictionaryGetValue(info, CFSTR("CodeBridgeUnsignedDevBuild"));
	if (uflag != NULL && CFGetTypeID(uflag) == CFBooleanGetTypeID() && unsignedFlagOut != NULL) {
		*unsignedFlagOut = CFBooleanGetValue((CFBooleanRef)uflag) ? 1 : 0;
	}
	CFRelease(info);
	return 0;
}

// cb_verify_pid validates the LIVE process identified by pid against a code
// requirement string using SecCodeCheckValidity. It never inspects a path.
static OSStatus cb_verify_pid(int pid, const char *requirement) {
	CFNumberRef pidnum = CFNumberCreate(NULL, kCFNumberIntType, &pid);
	if (pidnum == NULL) return errSecAllocate;
	const void *keys[1] = { kSecGuestAttributePid };
	const void *vals[1] = { pidnum };
	CFDictionaryRef attrs = CFDictionaryCreate(NULL, keys, vals, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFRelease(pidnum);
	if (attrs == NULL) return errSecAllocate;

	SecCodeRef guest = NULL;
	OSStatus st = SecCodeCopyGuestWithAttributes(NULL, attrs, kSecCSDefaultFlags, &guest);
	CFRelease(attrs);
	if (st != errSecSuccess || guest == NULL) return st;

	CFStringRef reqStr = CFStringCreateWithCString(NULL, requirement, kCFStringEncodingUTF8);
	if (reqStr == NULL) { CFRelease(guest); return errSecAllocate; }
	SecRequirementRef req = NULL;
	st = SecRequirementCreateWithString(reqStr, kSecCSDefaultFlags, &req);
	CFRelease(reqStr);
	if (st == errSecSuccess && req != NULL) {
		st = SecCodeCheckValidity(guest, kSecCSDefaultFlags, req);
		CFRelease(req);
	}
	CFRelease(guest);
	return st;
}

// cb_copy_identity writes "team=<OU>;identifier=<id>" for diagnostics.
static OSStatus cb_copy_identity(int pid, char *out, size_t outlen) {
	out[0] = 0;
	CFNumberRef pidnum = CFNumberCreate(NULL, kCFNumberIntType, &pid);
	if (pidnum == NULL) return errSecAllocate;
	const void *keys[1] = { kSecGuestAttributePid };
	const void *vals[1] = { pidnum };
	CFDictionaryRef attrs = CFDictionaryCreate(NULL, keys, vals, 1,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFRelease(pidnum);
	if (attrs == NULL) return errSecAllocate;

	SecCodeRef guest = NULL;
	OSStatus st = SecCodeCopyGuestWithAttributes(NULL, attrs, kSecCSDefaultFlags, &guest);
	CFRelease(attrs);
	if (st != errSecSuccess || guest == NULL) return st;

	CFDictionaryRef info = NULL;
	st = SecCodeCopySigningInformation(guest, kSecCSSigningInformation, &info);
	CFRelease(guest);
	if (st != errSecSuccess || info == NULL) return st;

	CFStringRef team = (CFStringRef)CFDictionaryGetValue(info, kSecCodeInfoTeamIdentifier);
	CFStringRef ident = (CFStringRef)CFDictionaryGetValue(info, kSecCodeInfoIdentifier);
	char teambuf[128] = {0};
	char idbuf[512] = {0};
	if (team != NULL) CFStringGetCString(team, teambuf, sizeof(teambuf), kCFStringEncodingUTF8);
	if (ident != NULL) CFStringGetCString(ident, idbuf, sizeof(idbuf), kCFStringEncodingUTF8);
	snprintf(out, outlen, "team=%s;identifier=%s", teambuf, idbuf);
	CFRelease(info);
	return errSecSuccess;
}
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	peerSigCacheTTL     = 15 * time.Second
	peerSigCacheMaxSize = 64
)

type peerSigCacheKey struct {
	pid         int
	startSec    uint64
	startUsec   uint64
	requirement string
}

var (
	peerSigCacheMu sync.Mutex
	peerSigCache   = make(map[peerSigCacheKey]time.Time)
)

func processStartTime(pid int) (sec, usec uint64, ok bool) {
	if pid <= 0 {
		return 0, 0, false
	}
	var csec, cusec C.uint64_t
	if C.cb_process_start_time(C.int(pid), &csec, &cusec) != 0 {
		return 0, 0, false
	}
	return uint64(csec), uint64(cusec), true
}

// SignatureError reports a failed live peer code-signature validation.
type SignatureError struct {
	PID    int
	Status int32
	Reason string
	Detail string
}

func (e *SignatureError) Error() string {
	return fmt.Sprintf("hostipc: %s (pid %d, OSStatus %d): %s", e.Reason, e.PID, e.Status, e.Detail)
}

// AppRequirement builds the code requirement that role "app" must satisfy:
// an Apple-anchored signature whose team identifier and bundle identifier match
// the configured CodeBridge.app identity.
func AppRequirement(teamID, bundleID string) string {
	return fmt.Sprintf("anchor apple generic and certificate leaf[subject.OU] = %q and identifier %q", teamID, bundleID)
}

// VerifyPeerCodeSignature validates the running process with the given pid
// against requirement. Authorization uses the live pid taken from
// LOCAL_PEERPID at accept time; no executable path is consulted.
func VerifyPeerCodeSignature(pid int, requirement string) error {
	if pid <= 0 {
		return &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: "no live peer pid"}
	}
	if requirement == "" {
		return &SignatureError{PID: pid, Reason: "signing_identity_not_configured", Detail: "empty code requirement"}
	}

	now := time.Now()
	startSec, startUsec, haveStartTime := processStartTime(pid)
	var key peerSigCacheKey
	if haveStartTime {
		key = peerSigCacheKey{
			pid:         pid,
			startSec:    startSec,
			startUsec:   startUsec,
			requirement: requirement,
		}
		peerSigCacheMu.Lock()
		exp, hit := peerSigCache[key]
		if hit && now.Before(exp) {
			peerSigCacheMu.Unlock()
			return nil
		}
		if hit {
			delete(peerSigCache, key)
		}
		peerSigCacheMu.Unlock()
	}

	creq := C.CString(requirement)
	defer C.free(unsafe.Pointer(creq))
	st := int32(C.cb_verify_pid(C.int(pid), creq))
	if st != 0 {
		return &SignatureError{
			PID:    pid,
			Status: st,
			Reason: "app_signature_invalid",
			Detail: fmt.Sprintf("SecCodeCheckValidity failed for requirement %q", requirement),
		}
	}

	if haveStartTime {
		expiresAt := time.Now().Add(peerSigCacheTTL)
		peerSigCacheMu.Lock()
		if len(peerSigCache) >= peerSigCacheMaxSize {
			checkNow := time.Now()
			for k, exp := range peerSigCache {
				if !checkNow.Before(exp) {
					delete(peerSigCache, k)
				}
			}
			if len(peerSigCache) >= peerSigCacheMaxSize {
				peerSigCache = make(map[peerSigCacheKey]time.Time)
			}
		}
		peerSigCache[key] = expiresAt
		peerSigCacheMu.Unlock()
	}
	return nil
}

// VerifyUnsignedAppPeer validates an explicitly opted-in unsigned-dev
// CodeBridge.app peer on macOS when no Apple Team ID is configured.
//
// It NEVER replaces VerifyPeerCodeSignature for signed deployments. Even in
// unsigned-dev mode it strictly requires:
//  1. the live process belongs to the same Unix UID as codebridged;
//  2. its live kernel executable path (proc_pidpath) resolves to
//     <dir>/<Name>.app/Contents/MacOS/CodeBridge; and
//  3. that bundle's Info.plist declares CFBundleIdentifier == expectedBundleID,
//     CodeBridgeBuildKind == "unsigned-dev", CodeBridgeUnsignedDevBuild == true,
//     and an empty CodeBridgeExpectedTeamIdentifier.
func VerifyUnsignedAppPeer(pid int, expectedBundleID string) error {
	expectedBundleID = strings.TrimSpace(expectedBundleID)
	if pid <= 0 {
		return &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: "no live peer pid"}
	}
	if expectedBundleID == "" {
		return &SignatureError{PID: pid, Reason: "signing_identity_not_configured", Detail: "empty app bundle identifier"}
	}

	var cuid C.uint32_t
	var csec, cusec C.uint64_t
	if C.cb_process_uid_and_start_time(C.int(pid), &cuid, &csec, &cusec) != 0 {
		return &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: "peer process info unavailable"}
	}
	if uint32(cuid) != uint32(os.Getuid()) {
		return &SignatureError{
			PID:    pid,
			Reason: "app_signature_invalid",
			Detail: fmt.Sprintf("peer uid %d does not match daemon uid %d", uint32(cuid), os.Getuid()),
		}
	}

	cacheReq := "unsigned-dev:" + expectedBundleID
	key := peerSigCacheKey{
		pid:         pid,
		startSec:    uint64(csec),
		startUsec:   uint64(cusec),
		requirement: cacheReq,
	}
	now := time.Now()
	peerSigCacheMu.Lock()
	if exp, hit := peerSigCache[key]; hit {
		if now.Before(exp) {
			peerSigCacheMu.Unlock()
			return nil
		}
		delete(peerSigCache, key)
	}
	peerSigCacheMu.Unlock()

	pathBuf := make([]byte, 4096)
	if C.cb_process_path(C.int(pid), (*C.char)(unsafe.Pointer(&pathBuf[0])), C.size_t(len(pathBuf))) != 0 {
		return &SignatureError{PID: pid, Reason: "app_signature_invalid", Detail: "peer executable path unavailable"}
	}
	rawExecPath := cString(pathBuf)
	resolvedExecPath := rawExecPath
	if real, err := filepath.EvalSymlinks(rawExecPath); err == nil {
		resolvedExecPath = real
	}
	appBundlePath, ok := unsignedDevAppBundleFromExecutable(resolvedExecPath)
	if !ok {
		return &SignatureError{
			PID:    pid,
			Reason: "app_signature_invalid",
			Detail: fmt.Sprintf("unsigned-dev peer executable %q is not a CodeBridge.app bundle binary", rawExecPath),
		}
	}

	bundleID, buildKind, teamID, unsignedFlag, ok := readUnsignedAppBundleInfo(appBundlePath)
	if !ok {
		return &SignatureError{
			PID:    pid,
			Reason: "app_signature_invalid",
			Detail: fmt.Sprintf("unable to read Info.plist for unsigned-dev bundle %q", appBundlePath),
		}
	}
	if bundleID != expectedBundleID {
		return &SignatureError{
			PID:    pid,
			Reason: "app_signature_invalid",
			Detail: fmt.Sprintf("unsigned-dev bundle identifier %q does not match %q", bundleID, expectedBundleID),
		}
	}
	if buildKind != "unsigned-dev" || !unsignedFlag || strings.TrimSpace(teamID) != "" {
		return &SignatureError{
			PID:    pid,
			Reason: "app_signature_invalid",
			Detail: fmt.Sprintf("bundle %q is not marked unsigned-dev (kind=%q unsigned=%v team=%q)", appBundlePath, buildKind, unsignedFlag, teamID),
		}
	}

	expiresAt := time.Now().Add(peerSigCacheTTL)
	peerSigCacheMu.Lock()
	if len(peerSigCache) >= peerSigCacheMaxSize {
		checkNow := time.Now()
		for k, exp := range peerSigCache {
			if !checkNow.Before(exp) {
				delete(peerSigCache, k)
			}
		}
		if len(peerSigCache) >= peerSigCacheMaxSize {
			peerSigCache = make(map[peerSigCacheKey]time.Time)
		}
	}
	peerSigCache[key] = expiresAt
	peerSigCacheMu.Unlock()
	return nil
}

func unsignedDevAppBundleFromExecutable(execPath string) (string, bool) {
	cleaned := filepath.Clean(strings.TrimSpace(execPath))
	if cleaned == "" || !filepath.IsAbs(cleaned) {
		return "", false
	}
	if filepath.Base(cleaned) != "CodeBridge" {
		return "", false
	}
	macOSDir := filepath.Dir(cleaned)
	if filepath.Base(macOSDir) != "MacOS" {
		return "", false
	}
	contentsDir := filepath.Dir(macOSDir)
	if filepath.Base(contentsDir) != "Contents" {
		return "", false
	}
	appBundle := filepath.Dir(contentsDir)
	if !strings.HasSuffix(appBundle, ".app") || filepath.Base(appBundle) == ".app" {
		return "", false
	}
	return appBundle, true
}

func readUnsignedAppBundleInfo(appBundlePath string) (bundleID, buildKind, teamID string, unsignedFlag bool, ok bool) {
	cpath := C.CString(appBundlePath)
	defer C.free(unsafe.Pointer(cpath))
	bidBuf := make([]byte, 256)
	kindBuf := make([]byte, 64)
	teamBuf := make([]byte, 64)
	var uflag C.int
	rc := C.cb_read_bundle_unsigned_info(
		cpath,
		(*C.char)(unsafe.Pointer(&bidBuf[0])), C.size_t(len(bidBuf)),
		(*C.char)(unsafe.Pointer(&kindBuf[0])), C.size_t(len(kindBuf)),
		(*C.char)(unsafe.Pointer(&teamBuf[0])), C.size_t(len(teamBuf)),
		&uflag,
	)
	if rc != 0 {
		return "", "", "", false, false
	}
	return cString(bidBuf), cString(kindBuf), cString(teamBuf), uflag != 0, true
}

// PeerSignatureInfo returns the live signer's team identifier and signing
// identifier for diagnostics and evidence. It never authorizes anything.
func PeerSignatureInfo(pid int) (string, error) {
	buf := make([]byte, 640)
	st := int32(C.cb_copy_identity(C.int(pid), (*C.char)(unsafe.Pointer(&buf[0])), C.size_t(len(buf))))
	if st != 0 {
		return "", &SignatureError{PID: pid, Status: st, Reason: "app_signature_indeterminate", Detail: "signing information unavailable"}
	}
	return cString(buf), nil
}

func cString(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

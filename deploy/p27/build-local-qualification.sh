#!/bin/bash
# Parent/operator entrypoint; this script is not invoked by normal builds.
# Compiles and signs NEW acceptance-only artifacts, never an existing candidate.
set -euo pipefail
umask 077
identity=''
team=''
while (($#)); do
  case "$1" in
    --sign-identity) [[ $# -ge 2 ]] || exit 64; identity="$2"; shift 2 ;;
    --team-id) [[ $# -ge 2 ]] || exit 64; team="$2"; shift 2 ;;
    *) printf '%s\n' 'p27-build: unknown or missing argument' >&2; exit 64 ;;
  esac
done
[[ -n "$identity" && "$identity" != '-' && "$team" =~ ^[A-Z0-9]{10}$ ]] || {
  printf '%s\n' 'p27-build: explicit approved signing identity and Team required' >&2
  exit 64
}
repo="$(cd -- "$(dirname -- "$0")/../.." && pwd -P)"
out="$(/usr/bin/mktemp -d /private/tmp/cbp27-build.XXXXXXXX)"
# /private/tmp is the canonical form, not the /tmp symlink. All descendants are
# freshly owned, private, and cannot alias a production installation/candidate.
[[ "$out" == /private/tmp/cbp27-build.* && -d "$out" && ! -L "$out" ]] || exit 1
/bin/chmod 700 "$out"
cd -- "$repo"
/usr/bin/xcrun swiftc -emit-library -static -emit-module -module-name CodeBridgeIPC \
  -emit-module-path "$out/CodeBridgeIPC.swiftmodule" \
  -o "$out/libCodeBridgeIPC.a" desktop/macos/Sources/CodeBridgeIPC/*.swift
/usr/bin/xcrun swiftc -parse-as-library -I "$out" -L "$out" -lCodeBridgeIPC \
  desktop/macos/Tests/SignedCredentialQualificationFixture.swift \
  -framework Foundation -framework Security -o "$out/p27-signed-credentials"
go test -c -o "$out/p27-daemon.test" ./internal/daemon
/usr/bin/codesign --force --options runtime --timestamp=none --sign "$identity" \
  --identifier com.codebridge.app "$out/p27-signed-credentials"
/usr/bin/codesign --force --options runtime --timestamp=none --sign "$identity" \
  --identifier com.codebridge.daemon "$out/p27-daemon.test"
/usr/bin/codesign --verify --strict "$out/p27-signed-credentials"
/usr/bin/codesign --verify --strict "$out/p27-daemon.test"
# Team is a requested expectation, not a fabricated observation of the signature.
# Runtime's real mutual peer checks enforce it. Parent records actual CDHash/DR.
printf 'p27-build: output=%s expected_team=%s tests_not_run=true keychain=false\n' "$out" "$team"
printf '%s\n' 'p27-build: run only the exact TestP27(LocalMemoryQualification|SignedCredentialQualification) selection documented in the P27 plan'

#!/bin/bash
# Build fresh, acceptance-only artifacts. Never signs/updates a product candidate.
set -euo pipefail
umask 077
identity=''; team=''; foreign_identity=''; foreign_team=''
while (($#)); do
  case "$1" in
    --sign-identity) [[ $# -ge 2 ]] || exit 64; identity="$2"; shift 2 ;;
    --team-id) [[ $# -ge 2 ]] || exit 64; team="$2"; shift 2 ;;
    --foreign-sign-identity) [[ $# -ge 2 ]] || exit 64; foreign_identity="$2"; shift 2 ;;
    --foreign-team-id) [[ $# -ge 2 ]] || exit 64; foreign_team="$2"; shift 2 ;;
    *) printf '%s\n' 'p27-system-build: unknown or missing argument' >&2; exit 64 ;;
  esac
done
[[ -n "$identity" && "$identity" != '-' && "$team" =~ ^[A-Z0-9]{10}$ ]] || exit 64
if [[ -n "$foreign_identity" || -n "$foreign_team" ]]; then
  [[ -n "$foreign_identity" && "$foreign_identity" != '-' && "$foreign_team" =~ ^[A-Z0-9]{10}$ && "$foreign_team" != "$team" ]] || exit 64
else
  foreign_identity="$identity"; foreign_team="$team"
fi
repo="$(cd -- "$(dirname -- "$0")/../.." && pwd -P)"
out="$(/usr/bin/mktemp -d /private/tmp/cbp27-system-build.XXXXXXXX)"
/bin/chmod 700 "$out"
app="$out/P27Qualification.app"
/bin/mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/DaemonPayload"
/usr/bin/plutil -create xml1 "$app/Contents/Info.plist"
/usr/bin/plutil -insert CFBundleIdentifier -string com.codebridge.app "$app/Contents/Info.plist"
/usr/bin/plutil -insert CFBundleExecutable -string P27Qualification "$app/Contents/Info.plist"
/usr/bin/plutil -insert CFBundlePackageType -string APPL "$app/Contents/Info.plist"
/usr/bin/plutil -insert CFBundleVersion -string 1 "$app/Contents/Info.plist"
/usr/bin/plutil -insert CodeBridgeExpectedTeamIdentifier -string "$team" "$app/Contents/Info.plist"
/usr/bin/plutil -insert CodeBridgeExpectedForeignTeamIdentifier -string "$foreign_team" "$app/Contents/Info.plist"
cd -- "$repo"
/usr/bin/xcrun swiftc -D P27_SYSTEM_QUALIFICATION -emit-library -static -emit-module -module-name CodeBridgeIPC \
  -emit-module-path "$out/CodeBridgeIPC.swiftmodule" -o "$out/libCodeBridgeIPC.a" \
  desktop/macos/Sources/CodeBridgeIPC/*.swift
/usr/bin/xcrun swiftc -D P27_SYSTEM_QUALIFICATION -parse-as-library -I "$out" -L "$out" -lCodeBridgeIPC \
  desktop/macos/Sources/CodeBridgeApp/DaemonInstaller.swift \
  desktop/macos/Tests/P27SystemQualificationDriver.swift \
  -framework Foundation -framework Security -o "$app/Contents/MacOS/P27Qualification"
go build -tags p27qualification -o "$app/Contents/Resources/DaemonPayload/codebridged" ./cmd/p27qualification
/usr/bin/codesign --force --options runtime --timestamp=none --sign "$identity" \
  --identifier com.codebridge.daemon "$app/Contents/Resources/DaemonPayload/codebridged"
/bin/cp "$app/Contents/Resources/DaemonPayload/codebridged" "$app/Contents/Resources/p27-identity-helper"
/usr/bin/codesign --force --options runtime --timestamp=none --sign "$foreign_identity" \
  --identifier com.codebridge.p27.identity-helper "$app/Contents/Resources/p27-identity-helper"
/usr/bin/codesign --force --options runtime --timestamp=none --sign "$identity" --identifier com.codebridge.app "$app"
/usr/bin/codesign --verify --strict "$app"
/usr/bin/codesign --verify --strict "$app/Contents/Resources/DaemonPayload/codebridged"
printf 'p27-system-build: app=%s expected_team=%s foreign_team=%s tests_not_run=true keychain=false\n' "$app" "$team" "$foreign_team"
printf '%s\n' 'p27-system-build: keychain requires Developer ID Application for owner and a distinct Developer ID foreign Team helper; Apple Development validates memory only'

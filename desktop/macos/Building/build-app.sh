#!/usr/bin/env bash
# Builds and assembles CodeBridge.app (Phase 0 host adapter).
#
# Signing policy: a genuine signing identity and Team ID are REQUIRED for any bundle that is used
# for TCC or LaunchAgent evidence. `--unsigned-dev` produces a bundle that is
# explicitly marked as not valid for that evidence; it never signs with an ad-hoc identity to
# pretend a TCC-valid artifact exists.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PACKAGE_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${PACKAGE_DIR}/../.." && pwd)"

BUNDLE_ID="com.codebridge.app"
VERSION="0.1.0"
BUILD_NUMBER="phase0"
CONFIGURATION="release"
SIGN_IDENTITY="${CODEBRIDGE_SIGNING_IDENTITY:-}"
TEAM_ID="${CODEBRIDGE_TEAM_ID:-}"
UNSIGNED_DEV=0
DAEMON_BINARY=""
EMBED_PHASE0_ENV=0
OUTPUT_DIR="${PACKAGE_DIR}/build"
APP_NAME="CodeBridge"
DISPLAY_NAME=""

usage() {
  cat <<'EOF'
usage: build-app.sh [options]

  --sign-identity <id>     Apple Development (preferred) or Developer ID Application identity
                           (or CODEBRIDGE_SIGNING_IDENTITY); defaults to an available identity
  --team-id <TEAMID>       optional expected Team ID; actual Team is read from a signed executable
                           (or CODEBRIDGE_TEAM_ID); a mismatch is refused before assembly
  --daemon <path>          codebridged install payload at Contents/Resources/DaemonPayload
  --embed-phase0-env       enable sealed acceptance-only metadata; DaemonInstaller passes debug
                           settings to the external LaunchAgent (never a bundled launch job)
  --display-name <name>    override App UI name only for signed --embed-phase0-env acceptance;
                           product default, bundle path, executable and identities stay unchanged
  --unsigned-dev           assemble without a signing identity; the bundle is marked and is NOT
                           valid for TCC / LaunchAgent evidence
  --bundle-id <id>         default com.codebridge.app
  --version <v>            default 0.1.0
  --build-number <n>       default phase0
  --configuration <c>      release (default) or debug
  --output-dir <dir>       default desktop/macos/build
  -h, --help               this text

Observed identities on this host: run Building/check-signing-identity.sh
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --sign-identity) SIGN_IDENTITY="${2:-}"; shift 2 ;;
    --team-id) TEAM_ID="${2:-}"; shift 2 ;;
    --daemon) DAEMON_BINARY="${2:-}"; shift 2 ;;
    --embed-phase0-env) EMBED_PHASE0_ENV=1; shift ;;
    --display-name) DISPLAY_NAME="${2:?--display-name requires a name}"; shift 2 ;;
    --unsigned-dev) UNSIGNED_DEV=1; shift ;;
    --bundle-id) BUNDLE_ID="${2:-}"; shift 2 ;;
    --version) VERSION="${2:-}"; shift 2 ;;
    --build-number) BUILD_NUMBER="${2:-}"; shift 2 ;;
    --configuration) CONFIGURATION="${2:-}"; shift 2 ;;
    --output-dir) OUTPUT_DIR="${2:-}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if [[ -n "${DISPLAY_NAME}" && ( "${EMBED_PHASE0_ENV}" -ne 1 || "${UNSIGNED_DEV}" -ne 0 ) ]]; then
  echo "error: --display-name requires a signed --embed-phase0-env acceptance build" >&2
  exit 2
fi

if [[ -n "${DAEMON_BINARY}" && ! -x "${DAEMON_BINARY}" ]]; then
  echo "error: --daemon ${DAEMON_BINARY} is not an executable" >&2
  exit 2
fi

IDENTITY_WORK=""
trap '[[ -z "${IDENTITY_WORK}" ]] || rm -rf "${IDENTITY_WORK}"' EXIT
echo "== observed code-signing identities =="
IDENTITIES="$(security find-identity -v -p codesigning 2>&1)" || {
  echo "${IDENTITIES}" >&2
  echo "SIGNED_TCC_BLOCKED_EXTERNAL: cannot enumerate signing identities" >&2
  exit 2
}
echo "${IDENTITIES}"
if [[ "${UNSIGNED_DEV}" -eq 0 ]]; then
  if [[ "${IDENTITIES}" == *"0 valid identities found"* ]]; then
    echo "SIGNED_TCC_BLOCKED_EXTERNAL: install an Apple Development or Developer ID Application certificate with its private key" >&2
    exit 2
  fi
  if [[ -z "${SIGN_IDENTITY}" ]]; then
    for kind in "Apple Development:" "Developer ID Application:"; do
      while IFS= read -r line; do
        if [[ "${line}" == *"${kind}"* && "${line}" =~ ([A-Fa-f0-9]{40}) ]]; then
          SIGN_IDENTITY="${BASH_REMATCH[1]}"
          break
        fi
      done <<< "${IDENTITIES}"
      [[ -z "${SIGN_IDENTITY}" ]] || break
    done
  fi
  if [[ -z "${SIGN_IDENTITY}" || "${SIGN_IDENTITY}" == "-" || "${BUNDLE_ID}" != "com.codebridge.app" ]]; then
    echo "error: genuine Apple identity and stable com.codebridge.app identifier required" >&2
    exit 2
  fi
  # Validate the selected private key, Apple trust and actual Team before touching build output.
  IDENTITY_WORK="$(mktemp -d "${TMPDIR:-/tmp}/codebridge-signing.XXXXXX")"
  cp /usr/bin/true "${IDENTITY_WORK}/identity-check"
  codesign --force --sign "${SIGN_IDENTITY}" --identifier com.codebridge.identity-check \
    "${IDENTITY_WORK}/identity-check"
  codesign --verify --strict --test-requirement '=anchor apple generic' "${IDENTITY_WORK}/identity-check"
  IDENTITY_METADATA="$(codesign -dv --verbose=4 "${IDENTITY_WORK}/identity-check" 2>&1)"
  if [[ "${IDENTITY_METADATA}" != *"Authority=Apple Development:"* && \
        "${IDENTITY_METADATA}" != *"Authority=Developer ID Application:"* ]]; then
    echo "error: only Apple Development or Developer ID Application identities are accepted" >&2
    exit 2
  fi
  ACTUAL_TEAM="$(printf '%s\n' "${IDENTITY_METADATA}" | sed -n 's/^TeamIdentifier=//p')"
  if [[ -z "${ACTUAL_TEAM}" || "${ACTUAL_TEAM}" == "not set" || \
        ( -n "${TEAM_ID}" && "${TEAM_ID}" != "${ACTUAL_TEAM}" ) ]]; then
    echo "error: missing actual Team ID or configured Team ID differs from signed metadata" >&2
    exit 2
  fi
  TEAM_ID="${ACTUAL_TEAM}"
else
  # A development assembly has no trusted Team, irrespective of environment configuration.
  TEAM_ID=""
fi
echo
rm -rf "${PACKAGE_DIR}/.build" && echo "== build =="
MACOS_SDK_VERSION="$(xcrun --show-sdk-version 2>/dev/null || true)"
if [[ -z "${MACOS_SDK_VERSION}" ]]; then
  echo "error: unable to resolve host macOS SDK version via xcrun --show-sdk-version" >&2
  exit 2
fi
PLATFORM_VERSION_FLAGS=(
  -Xlinker -platform_version
  -Xlinker macos
  -Xlinker 13.0
  -Xlinker "${MACOS_SDK_VERSION}"
)
swift build -c "${CONFIGURATION}" --package-path "${PACKAGE_DIR}" "${PLATFORM_VERSION_FLAGS[@]}"
BIN_DIR="$(swift build -c "${CONFIGURATION}" --package-path "${PACKAGE_DIR}" "${PLATFORM_VERSION_FLAGS[@]}" --show-bin-path)"

APP_BUNDLE="${OUTPUT_DIR}/${APP_NAME}.app"
rm -rf "${APP_BUNDLE}"
mkdir -p "${APP_BUNDLE}/Contents/MacOS"
mkdir -p "${APP_BUNDLE}/Contents/Resources"

cp "${BIN_DIR}/CodeBridge" "${APP_BUNDLE}/Contents/MacOS/CodeBridge"
cp "${BIN_DIR}/codebridge-probe" "${APP_BUNDLE}/Contents/MacOS/codebridge-probe"
chmod +x "${APP_BUNDLE}/Contents/MacOS/CodeBridge" "${APP_BUNDLE}/Contents/MacOS/codebridge-probe"
LINKED_SDK="$(otool -l "${APP_BUNDLE}/Contents/MacOS/${APP_NAME}" | awk '/LC_BUILD_VERSION/{f=1} f && $1=="sdk"{print $2; exit}')"
echo "linked macOS SDK: ${LINKED_SDK:-<unknown>} (host SDK: ${MACOS_SDK_VERSION})"
if [[ -z "${LINKED_SDK}" || ( "${LINKED_SDK}" == "13.0" && "${MACOS_SDK_VERSION}" != "13.0" ) ]]; then
  echo "error: ${APP_NAME} was linked with stale SDK ${LINKED_SDK:-<unknown>} instead of ${MACOS_SDK_VERSION}" >&2
  exit 2
fi

DAEMON_EMBEDDED="false"
if [[ -n "${DAEMON_BINARY}" ]]; then
  # Install source only: no daemon executable or launch job under Contents/MacOS/Library.
  mkdir -p "${APP_BUNDLE}/Contents/Resources/DaemonPayload"
  cp "${DAEMON_BINARY}" "${APP_BUNDLE}/Contents/Resources/DaemonPayload/codebridged"
  chmod +x "${APP_BUNDLE}/Contents/Resources/DaemonPayload/codebridged"
  DAEMON_EMBEDDED="true"
fi
RESOURCE_BUNDLE="${BIN_DIR}/CodeBridgeMac_CodeBridgeApp.bundle"
if [[ -d "${RESOURCE_BUNDLE}" ]]; then
  cp -R "${RESOURCE_BUNDLE}" "${APP_BUNDLE}/Contents/Resources/"
fi
for LOCALIZATION in en.lproj zh-Hans.lproj; do
  if [[ -d "${RESOURCE_BUNDLE}/Contents/Resources/${LOCALIZATION}" ]]; then
    LOCALIZATION_SOURCE="${RESOURCE_BUNDLE}/Contents/Resources/${LOCALIZATION}"
  elif [[ -d "${RESOURCE_BUNDLE}/${LOCALIZATION}" ]]; then
    LOCALIZATION_SOURCE="${RESOURCE_BUNDLE}/${LOCALIZATION}"
  else
    echo "error: missing packaged localization ${LOCALIZATION} under ${RESOURCE_BUNDLE}" >&2
    exit 2
  fi
  cp -R "${LOCALIZATION_SOURCE}" "${APP_BUNDLE}/Contents/Resources/"
done

UNSIGNED_MARKER="false"
if [[ "${UNSIGNED_DEV}" -eq 1 ]]; then
  UNSIGNED_MARKER="true"
  cat > "${APP_BUNDLE}/Contents/Resources/UNSIGNED-DEV-BUILD.txt" <<'EOF'
UNSIGNED DEV BUILD
This bundle was assembled without a Developer ID / Apple Development identity. No trusted Team ID
is configured. Binaries may carry the toolchain's automatic ad-hoc signature, which is NOT a
genuine identity and is NOT valid for:
  - LaunchAgent registration evidence
  - Screen Recording / Accessibility / Input Monitoring attribution evidence
  - Files and Folders (protected root) authorization evidence
Do not cite this build as TCC, LaunchAgent or attribution evidence.
EOF
fi
BUILD_KIND="signed"
[[ "${UNSIGNED_DEV}" -eq 0 ]] || BUILD_KIND="unsigned-dev"

sed \
  -e "s|__BUNDLE_ID__|${BUNDLE_ID}|g" \
  -e "s|__VERSION__|${VERSION}|g" \
  -e "s|__BUILD__|${BUILD_NUMBER}|g" \
  -e "s|__BUILD_KIND__|${BUILD_KIND}|g" \
  -e "s|__TEAM_ID__|${TEAM_ID}|g" \
  -e "s|__UNSIGNED_MARKER_VALUE__|${UNSIGNED_MARKER}|g" \
  "${SCRIPT_DIR}/Info.plist.in" > "${APP_BUNDLE}/Contents/Info.plist"

if [[ -n "${DISPLAY_NAME}" ]]; then
  plutil -replace CFBundleName -string "${DISPLAY_NAME}" "${APP_BUNDLE}/Contents/Info.plist"
  plutil -insert CFBundleDisplayName -string "${DISPLAY_NAME}" "${APP_BUNDLE}/Contents/Info.plist"
fi

plutil -insert CodeBridgePhase0Debug -bool "$([[ "${EMBED_PHASE0_ENV}" -eq 1 ]] && echo true || echo false)" \
  "${APP_BUNDLE}/Contents/Info.plist"

# Embed the operator-provided CodeBridge AppIcon in the signed macOS bundle.
if [[ -f "${SCRIPT_DIR}/AppIcon.icns" ]]; then
  cp "${SCRIPT_DIR}/AppIcon.icns" "${APP_BUNDLE}/Contents/Resources/AppIcon.icns"
  plutil -replace CFBundleIconFile -string "AppIcon" "${APP_BUNDLE}/Contents/Info.plist"
  plutil -replace CFBundleIconName -string "AppIcon" "${APP_BUNDLE}/Contents/Info.plist"
fi

plutil -lint "${APP_BUNDLE}/Contents/Info.plist"

SIGNING_MODE="unsigned-dev"
if [[ "${UNSIGNED_DEV}" -eq 0 ]]; then
  SIGNING_MODE="signed"
  echo
  echo "== sign (nested first) =="
  codesign --force --options runtime --timestamp --sign "${SIGN_IDENTITY}" \
    --identifier "com.codebridge.probe" "${APP_BUNDLE}/Contents/MacOS/codebridge-probe"
  if [[ "${DAEMON_EMBEDDED}" == "true" ]]; then
    codesign --force --options runtime --timestamp --sign "${SIGN_IDENTITY}" \
      --identifier "com.codebridge.daemon" "${APP_BUNDLE}/Contents/Resources/DaemonPayload/codebridged"
  fi
  codesign --force --options runtime --timestamp --sign "${SIGN_IDENTITY}" \
    --identifier "${BUNDLE_ID}" "${APP_BUNDLE}"
fi

echo
echo "== signing tree (observed) =="
for binary in "${APP_BUNDLE}/Contents/MacOS/codebridge-probe" \
              "${APP_BUNDLE}/Contents/Resources/DaemonPayload/codebridged" \
              "${APP_BUNDLE}"; do
  if [[ -e "${binary}" ]]; then
    echo "-- ${binary}"
    codesign -dv --verbose=4 "${binary}" 2>&1 || [[ "${UNSIGNED_DEV}" -eq 1 ]]
    codesign -d -r- "${binary}" 2>&1 || [[ "${UNSIGNED_DEV}" -eq 1 ]]
    if [[ "${UNSIGNED_DEV}" -eq 0 ]]; then
      case "${binary}" in
        */codebridge-probe) expected_id="com.codebridge.probe" ;;
        */codebridged) expected_id="com.codebridge.daemon" ;;
        *) expected_id="com.codebridge.app" ;;
      esac
      codesign --verify --deep --strict --verbose=4 --test-requirement \
        "=anchor apple generic and identifier \"${expected_id}\" and certificate leaf[subject.OU] = \"${TEAM_ID}\"" "${binary}"
    fi
    [[ -d "${binary}" ]] || shasum -a 256 "${binary}"
  fi
done

echo
echo "== result =="
echo "app bundle: ${APP_BUNDLE}"
echo "signing mode: ${SIGNING_MODE}"
echo "team id: ${TEAM_ID:-<none>}"
echo "daemon embedded: ${DAEMON_EMBEDDED}"
if [[ "${UNSIGNED_DEV}" -eq 1 ]]; then
  cat <<'EOF'

WARNING: unsigned development build.
  It is NOT valid for TCC or LaunchAgent evidence.
  Rebuild with --sign-identity "<genuine identity>" --team-id <TEAMID> for those spikes.
EOF
fi

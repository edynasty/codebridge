#!/usr/bin/env bash
# Idempotent, zero-residue local macOS build + atomic overwrite + verification
# pipeline for CodeBridge.app and its external LaunchAgent daemon.
#
# Invariants:
# - Never leaves duplicate CodeBridge.app bundles in desktop/macos/build/ or
#   /Applications/.CodeBridge.app.previous after a verified deploy.
# - Unregisters staging/build bundles from LaunchServices and registers only
#   /Applications/CodeBridge.app so Spotlight, LaunchServices and TCC stay clean.
# - Automatically rolls back both /Applications/CodeBridge.app and external
#   codebridged if signature verification, launchctl bootstrap, or health checks
#   fail.
# - Never touches user runtime data (runtime.db, private/, secrets/, tunnel.json,
#   embedded-hub.json, hub-link*.json, vendor/, browser/, data/, logs/).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PACKAGE_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${PACKAGE_DIR}/../.." && pwd)"
LSREGISTER="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

# Resolve the real macOS login user home even if invoked from a sandboxed shell
# whose $HOME points to an agent profile directory.
resolve_real_home() {
  local user_name dir
  user_name="$(id -un)"
  dir="$(dscl . -read "/Users/${user_name}" NFSHomeDirectory 2>/dev/null | awk '{print $2}' || true)"
  if [[ -n "${dir}" && -d "${dir}" ]]; then
    printf '%s\n' "${dir}"
  else
    printf '%s\n' "${HOME}"
  fi
}

USER_HOME="$(resolve_real_home)"
APP_VERSION="${CODEBRIDGE_APP_VERSION:-0.4.4}"
BUILD_REV=""
TEAM_ID="${CODEBRIDGE_TEAM_ID:-}"
SIGN_IDENTITY="${CODEBRIDGE_SIGNING_IDENTITY:-}"
PRUNE_HISTORY=0
PRUNE_ONLY=0
DRY_RUN=0
KEEP_DB_BACKUPS=2
SKIP_LAUNCH=0

usage() {
  cat <<'EOF'
usage: deploy-local.sh [options]

  --version <v>          CFBundleShortVersionString / daemon prefix (default 0.4.4)
  --build-number <n>     CFBundleVersion / daemon rev suffix (default git short HEAD)
  --team-id <TEAMID>     optional expected Apple Team ID
  --sign-identity <id>   optional Apple Development / Developer ID identity
  --user-home <dir>      override macOS user home directory
  --prune-history        also clean historical backup/recovery/build residues
  --prune-only           only inspect/clean historical residues without building
  --dry-run              with --prune-only, print what would be removed without deleting
  --keep-db-backups <n>  number of runtime.db.backup-v* snapshots to retain (default 2)
  --no-launch            do not relaunch /Applications/CodeBridge.app after install
  -h, --help             show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) APP_VERSION="${2:?--version requires a value}"; shift 2 ;;
    --build-number) BUILD_REV="${2:?--build-number requires a value}"; shift 2 ;;
    --team-id) TEAM_ID="${2:?--team-id requires a value}"; shift 2 ;;
    --sign-identity) SIGN_IDENTITY="${2:?--sign-identity requires a value}"; shift 2 ;;
    --user-home) USER_HOME="${2:?--user-home requires a value}"; shift 2 ;;
    --prune-history) PRUNE_HISTORY=1; shift ;;
    --prune-only) PRUNE_ONLY=1; PRUNE_HISTORY=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --keep-db-backups) KEEP_DB_BACKUPS="${2:?--keep-db-backups requires an integer}"; shift 2 ;;
    --no-launch) SKIP_LAUNCH=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

FORMAL_APP="/Applications/CodeBridge.app"
SUPPORT_DIR="${USER_HOME}/Library/Application Support/CodeBridge"
BIN_DIR="${SUPPORT_DIR}/bin"
DAEMON_DEST="${BIN_DIR}/codebridged"
LAUNCH_AGENTS_DIR="${USER_HOME}/Library/LaunchAgents"
DAEMON_LABEL="com.codebridge.daemon"
DAEMON_PLIST="${LAUNCH_AGENTS_DIR}/${DAEMON_LABEL}.plist"
UID_NUM="$(id -u)"

unregister_ls_bundle() {
  local bundle="$1"
  if [[ -x "${LSREGISTER}" && -e "${bundle}" ]]; then
    "${LSREGISTER}" -u "${bundle}" >/dev/null 2>&1 || true
  fi
}

register_formal_app() {
  if [[ -x "${LSREGISTER}" && -d "${FORMAL_APP}" ]]; then
    "${LSREGISTER}" -f "${FORMAL_APP}" >/dev/null 2>&1 || true
  fi
}

remove_path() {
  local target="$1"
  if [[ ! -e "${target}" && ! -L "${target}" ]]; then
    return 0
  fi
  if [[ "${DRY_RUN}" -eq 1 ]]; then
    printf '[dry-run] would remove: %s\n' "${target}"
    return 0
  fi
  if [[ "${target}" == *.app* && -d "${target}" ]]; then
    unregister_ls_bundle "${target}"
  fi
  rm -rf "${target}"
  printf 'removed: %s\n' "${target}"
}

prune_history() {
  echo "== prune historical residues (keep latest ${KEEP_DB_BACKUPS} DB backups) =="
  shopt -s nullglob dotglob

  # 1. Stale hidden CodeBridge app bundles in /Applications (never /Applications/CodeBridge.app).
  for item in /Applications/.CodeBridge*.app*; do
    [[ "${item}" != "${FORMAL_APP}" ]] || continue
    remove_path "${item}"
  done

  # 2. Stale rolled-away LaunchAgent plist.
  remove_path "${LAUNCH_AGENTS_DIR}/${DAEMON_LABEL}.plist.rolled-away"

  # 3. Stale binary leftovers in Application Support/CodeBridge/bin.
  remove_path "${BIN_DIR}/codebridged.previous"
  if [[ -f "${BIN_DIR}/codebridge-probe" ]]; then
    # Active probe runs from /Applications/CodeBridge.app/Contents/MacOS/codebridge-probe.
    if ! grep -Fq "${BIN_DIR}/codebridge-probe" "${DAEMON_PLIST}" 2>/dev/null; then
      remove_path "${BIN_DIR}/codebridge-probe"
    fi
  fi

  # 4. Ad-hoc historical backup / recovery / rollout folders.
  for dir in "${SUPPORT_DIR}"/backup-* "${SUPPORT_DIR}"/recovery-* "${SUPPORT_DIR}"/rollout-*; do
    remove_path "${dir}"
  done

  # 5. Stale runtime.db.backup-v* snapshots beyond KEEP_DB_BACKUPS (skip symlinks).
  if [[ -d "${SUPPORT_DIR}" ]]; then
    local stale_db_backups
    stale_db_backups="$(SUPPORT_DIR="${SUPPORT_DIR}" KEEP="${KEEP_DB_BACKUPS}" /usr/bin/python3 - <<'PY'
import os, re

support = os.environ["SUPPORT_DIR"]
keep = max(1, int(os.environ["KEEP"]))
prefix = "runtime.db.backup-v"
pat = re.compile(r"^runtime\.db\.backup-v(\d+)-(.+)$")
items = []
for name in os.listdir(support):
    if not name.startswith(prefix):
        continue
    full = os.path.join(support, name)
    if os.path.islink(full) or not os.path.isfile(full):
        continue
    m = pat.match(name)
    ver = int(m.group(1)) if m else 0
    ts = m.group(2) if m else ""
    st = os.stat(full)
    items.append((ts, ver, st.st_mtime, name, full))

items.sort(reverse=True)
for entry in items[keep:]:
    print(entry[4])
PY
)"
    while IFS= read -r stale; do
      [[ -n "${stale}" ]] || continue
      remove_path "${stale}"
    done <<< "${stale_db_backups}"
  fi

  # 6. Duplicate/stale build artifacts inside desktop/macos/build/.
  for artifact in \
    "${PACKAGE_DIR}/build/CodeBridge.app" \
    "${PACKAGE_DIR}/build/codebridged" \
    "${PACKAGE_DIR}/build/browser-spike" \
    "${PACKAGE_DIR}/build/smoke"; do
    remove_path "${artifact}"
  done

  shopt -u nullglob dotglob
  if [[ "${DRY_RUN}" -eq 0 ]]; then
    register_formal_app
  fi
}

if [[ "${PRUNE_ONLY}" -eq 1 ]]; then
  prune_history
  exit 0
fi

if [[ -z "${BUILD_REV}" ]]; then
  BUILD_REV="$(git -C "${REPO_ROOT}" rev-parse --short HEAD)"
fi
EXPECTED_VERSION="${APP_VERSION}-${BUILD_REV}"

TMP_STAGE="$(mktemp -d "${TMPDIR:-/tmp}/codebridge-deploy.XXXXXX")"
APP_STAGING="/Applications/.CodeBridge.app.staging.$$"
APP_ROLLBACK="/Applications/.CodeBridge.app.rollback.$$"
DAEMON_ROLLBACK="${TMP_STAGE}/codebridged.rollback"
APP_SWAPPED=0
DAEMON_SWAPPED=0
DEPLOY_COMMITTED=0

wait_for_bootout_teardown() {
  local old_pid="$1"
  local i present alive
  for i in $(seq 1 100); do
    present="$(launchctl list | awk -v l="${DAEMON_LABEL}" '$3 == l { print $3 }' || true)"
    alive=""
    if [[ -n "${old_pid}" ]] && kill -0 "${old_pid}" 2>/dev/null; then
      alive="yes"
    fi
    if [[ -z "${present}" && -z "${alive}" ]]; then
      return 0
    fi
    sleep 0.05
  done
  return 1
}

bootstrap_with_retry() {
  local target="gui/${UID_NUM}/${DAEMON_LABEL}"
  local delays=(0.15 0.25 0.4 0.5 0.5 0.5 0.5 0.5)
  local attempt=0
  local enabled_once=0
  local err_out rc
  while true; do
    set +e
    err_out="$(launchctl bootstrap "gui/${UID_NUM}" "${DAEMON_PLIST}" 2>&1)"
    rc=$?
    set -e
    if [[ ${rc} -eq 0 ]]; then
      return 0
    fi
    if [[ ( ${rc} -ne 5 && ${rc} -ne 37 ) || ${attempt} -ge ${#delays[@]} ]]; then
      echo "launchctl bootstrap failed (exit ${rc}): ${err_out}" >&2
      return ${rc}
    fi
    if [[ ${enabled_once} -eq 0 ]]; then
      enabled_once=1
      launchctl enable "${target}" >/dev/null 2>&1 || true
    fi
    if launchctl list | awk -v l="${DAEMON_LABEL}" '$3 == l { found=1 } END { exit(found ? 0 : 1) }'; then
      launchctl bootout "${target}" >/dev/null 2>&1 || true
    fi
    sleep "${delays[${attempt}]}"
    attempt=$((attempt + 1))
  done
}

cleanup_and_maybe_rollback() {
  local status=$?
  set +e
  if [[ ${DEPLOY_COMMITTED} -eq 0 && ${status} -ne 0 ]]; then
    echo "deploy failed (exit ${status}); rolling back..." >&2
    if [[ ${DAEMON_SWAPPED} -eq 1 && -f "${DAEMON_ROLLBACK}" ]]; then
      local cur_pid
      cur_pid="$(launchctl list | awk -v l="${DAEMON_LABEL}" '$3 == l && $1 != "-" { print $1 }' || true)"
      launchctl bootout "gui/${UID_NUM}/${DAEMON_LABEL}" >/dev/null 2>&1 || true
      wait_for_bootout_teardown "${cur_pid}" || true
      cp -p "${DAEMON_ROLLBACK}" "${DAEMON_DEST}.rb.$$" && mv -f "${DAEMON_DEST}.rb.$$" "${DAEMON_DEST}"
      if [[ -f "${DAEMON_PLIST}" ]]; then
        bootstrap_with_retry || true
        launchctl kickstart -k "gui/${UID_NUM}/${DAEMON_LABEL}" >/dev/null 2>&1 || true
      fi
    fi
    if [[ ${APP_SWAPPED} -eq 1 && -d "${APP_ROLLBACK}" ]]; then
      unregister_ls_bundle "${FORMAL_APP}"
      rm -rf "${FORMAL_APP}"
      mv "${APP_ROLLBACK}" "${FORMAL_APP}"
      register_formal_app
    fi
  fi
  unregister_ls_bundle "${APP_STAGING}"
  unregister_ls_bundle "${TMP_STAGE}/CodeBridge.app"
  rm -rf "${APP_STAGING}" "${APP_ROLLBACK}" "${TMP_STAGE}"
  exit "${status}"
}
trap cleanup_and_maybe_rollback EXIT

echo "== 1. build codebridged (${EXPECTED_VERSION}) =="
(
  cd "${REPO_ROOT}"
  CGO_ENABLED=1 go build -trimpath \
    -ldflags="-s -w -X main.version=${EXPECTED_VERSION}" \
    -o "${TMP_STAGE}/codebridged" ./cmd/codebridged
)
"${TMP_STAGE}/codebridged" version

echo
echo "== 2. build & sign CodeBridge.app into isolated staging dir =="
BUILD_ARGS=(
  --daemon "${TMP_STAGE}/codebridged"
  --version "${APP_VERSION}"
  --build-number "${BUILD_REV}"
  --output-dir "${TMP_STAGE}"
)
[[ -z "${TEAM_ID}" ]] || BUILD_ARGS+=(--team-id "${TEAM_ID}")
[[ -z "${SIGN_IDENTITY}" ]] || BUILD_ARGS+=(--sign-identity "${SIGN_IDENTITY}")

HOME="${USER_HOME}" bash "${SCRIPT_DIR}/build-app.sh" "${BUILD_ARGS[@]}"

codesign --verify --deep --strict "${TMP_STAGE}/CodeBridge.app"
codesign --verify --strict "${TMP_STAGE}/CodeBridge.app/Contents/Resources/DaemonPayload/codebridged"

echo
echo "== 3. quit running CodeBridge.app and atomically overwrite ${FORMAL_APP} =="
osascript -e 'tell application "CodeBridge" to quit' >/dev/null 2>&1 || true
for _ in $(seq 1 15); do
  pgrep -f "${FORMAL_APP}/Contents/MacOS/CodeBridge" >/dev/null 2>&1 || break
  sleep 0.25
done
if pgrep -f "${FORMAL_APP}/Contents/MacOS/CodeBridge" >/dev/null 2>&1; then
  pkill -TERM -f "${FORMAL_APP}/Contents/MacOS/CodeBridge" || true
  sleep 0.5
fi

ditto "${TMP_STAGE}/CodeBridge.app" "${APP_STAGING}"
codesign --verify --deep --strict "${APP_STAGING}"
if [[ -d "${FORMAL_APP}" ]]; then
  mv "${FORMAL_APP}" "${APP_ROLLBACK}"
fi
mv "${APP_STAGING}" "${FORMAL_APP}"
APP_SWAPPED=1

# Ensure only /Applications/CodeBridge.app is registered in LaunchServices.
unregister_ls_bundle "${TMP_STAGE}/CodeBridge.app"
unregister_ls_bundle "${PACKAGE_DIR}/build/CodeBridge.app"
rm -rf "${PACKAGE_DIR}/build/CodeBridge.app"
register_formal_app

echo
echo "== 4. upgrade external daemon (if installed) =="
if [[ -f "${DAEMON_PLIST}" || -x "${DAEMON_DEST}" ]]; then
  mkdir -p "${BIN_DIR}"
  if [[ -x "${DAEMON_DEST}" ]]; then
    cp -p "${DAEMON_DEST}" "${DAEMON_ROLLBACK}"
  fi
  OLD_PID="$(launchctl list | awk -v l="${DAEMON_LABEL}" '$3 == l && $1 != "-" { print $1 }' || true)"
  launchctl bootout "gui/${UID_NUM}/${DAEMON_LABEL}" >/dev/null 2>&1 || true
  wait_for_bootout_teardown "${OLD_PID}" || true

  DAEMON_STAGE="${BIN_DIR}/.codebridged.staging.$$"
  cp -p "${FORMAL_APP}/Contents/Resources/DaemonPayload/codebridged" "${DAEMON_STAGE}"
  chmod 755 "${DAEMON_STAGE}"
  codesign --verify --strict "${DAEMON_STAGE}"
  mv -f "${DAEMON_STAGE}" "${DAEMON_DEST}"
  DAEMON_SWAPPED=1

  if [[ -f "${DAEMON_PLIST}" ]]; then
    bootstrap_with_retry
    launchctl kickstart -k "gui/${UID_NUM}/${DAEMON_LABEL}"
  fi

  HEALTH_JSON=""
  for _ in $(seq 1 60); do
    if HEALTH_JSON="$(HOME="${USER_HOME}" "${DAEMON_DEST}" ctl health 2>/dev/null)"; then
      if HEALTH_JSON="${HEALTH_JSON}" EXPECTED_VERSION="${EXPECTED_VERSION}" /usr/bin/python3 - <<'PY' >/dev/null 2>&1
import json, os
doc = json.loads(os.environ["HEALTH_JSON"])
assert doc.get("status") == "ok"
assert doc.get("daemon_version") == os.environ["EXPECTED_VERSION"]
assert doc.get("computer_tcc", {}).get("safe") is True
PY
      then
        break
      fi
    fi
    sleep 0.25
  done

  HEALTH_JSON="${HEALTH_JSON}" EXPECTED_VERSION="${EXPECTED_VERSION}" /usr/bin/python3 - <<'PY'
import json, os
doc = json.loads(os.environ["HEALTH_JSON"])
assert doc.get("status") == "ok", doc
assert doc.get("daemon_version") == os.environ["EXPECTED_VERSION"], doc.get("daemon_version")
assert doc.get("computer_tcc", {}).get("safe") is True, doc.get("computer_tcc")
print(f"daemon healthy: version={doc['daemon_version']} pid={doc['pid']} schema={doc['store']['schema_version']} tunnel={doc['tunnel']['state']}")
PY

  # Sweep legacy ad-hoc rollback binary if present.
  rm -f "${BIN_DIR}/codebridged.previous"
else
  echo "external daemon not installed yet; open CodeBridge.app to install when ready"
fi

if [[ "${SKIP_LAUNCH}" -eq 0 ]]; then
  echo
  echo "== 5. relaunch ${FORMAL_APP} and verify Host IPC reporting =="
  HOME="${USER_HOME}" open -a "${FORMAL_APP}"
  if [[ -x "${DAEMON_DEST}" && -f "${DAEMON_PLIST}" ]]; then
    REPORTED=0
    for _ in $(seq 1 32); do
      HEALTH_JSON="$(HOME="${USER_HOME}" "${DAEMON_DEST}" ctl health 2>/dev/null || true)"
      if [[ -n "${HEALTH_JSON}" ]] && HEALTH_JSON="${HEALTH_JSON}" /usr/bin/python3 - <<'PY' >/dev/null 2>&1
import json, os
doc = json.loads(os.environ["HEALTH_JSON"])
assert doc.get("computer", {}).get("reporting") is True
PY
      then
        REPORTED=1
        break
      fi
      sleep 0.25
    done
    if [[ ${REPORTED} -ne 1 ]]; then
      echo "warning: CodeBridge.app launched, waiting for computer.reporting timed out" >&2
    else
      HEALTH_JSON="${HEALTH_JSON}" /usr/bin/python3 - <<'PY'
import json, os
doc = json.loads(os.environ["HEALTH_JSON"])
perms = doc.get("computer", {}).get("permissions", {})
print("app reporting: ok env=%s perms=%s" % (doc.get("computer", {}).get("environment"), perms))
PY
    fi
  fi
fi

# Transaction succeeded: commit and clean temporary rollback slots.
DEPLOY_COMMITTED=1
unregister_ls_bundle "${APP_ROLLBACK}"
rm -rf "${APP_ROLLBACK}"

if [[ "${PRUNE_HISTORY}" -eq 1 ]]; then
  echo
  prune_history
fi

echo
echo "== deploy complete (${EXPECTED_VERSION}, zero residue) =="

#!/usr/bin/env bash
# Inspect, quarantine and purge stale CodeBridge application bundles.
#
# The formal /Applications/CodeBridge.app is never a candidate. Only the
# explicit names below are considered. The default invocation is read-only;
# --apply performs the verified quarantine, post-check and purge sequence.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../../.." && pwd)"
ROOT="/Applications"
FORMAL_APP="${ROOT}/CodeBridge.app"
CODEBRIDGED="${CODEBRIDGED:-${HOME}/Library/Application Support/CodeBridge/bin/codebridged}"
[[ -x "${CODEBRIDGED}" ]] || CODEBRIDGED="${REPO_ROOT}/bin/codebridged"

# Explicit, reviewed candidates. Never add a wildcard or the formal app.
CANDIDATES=(
  ".CodeBridge-approvals-0689776.app"
  ".CodeBridge-review-44a4fd5.app"
  ".CodeBridge-pre-native-pi-80f01e8.app"
  ".CodeBridge-pre-ux-e4e1026.app"
)

MODE="inspect"
BATCH=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --apply) MODE="apply"; shift ;;
    --restore) MODE="restore"; BATCH="${2:?--restore requires a batch path}"; shift 2 ;;
    -h|--help)
      cat <<'EOF'
usage: cleanup-stale-apps.sh [--apply | --restore <batch>]

  (default)          inspect candidates without moving anything
  --apply            verify, quarantine, verify again, then purge
  --restore <batch>  restore a quarantined batch after a failed check
EOF
      exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

run_appcleanup() {
  ( cd "${REPO_ROOT}" && go run ./tools/appcleanup "$@" )
}

verify_formal_app() {
  [[ -d "${FORMAL_APP}" ]] || { echo "formal app missing: ${FORMAL_APP}" >&2; return 1; }
  /usr/bin/codesign --verify --deep --strict "${FORMAL_APP}" >/dev/null 2>&1 || {
    echo "formal app signature verification failed" >&2
    return 1
  }
  [[ -x "${CODEBRIDGED}" ]] || { echo "codebridged not found: ${CODEBRIDGED}" >&2; return 1; }
  /usr/bin/pgrep -f "${FORMAL_APP}/Contents/MacOS/CodeBridge" >/dev/null || {
    echo "formal app process is not running: ${FORMAL_APP}" >&2
    return 1
  }
  local health
  health="$("${CODEBRIDGED}" ctl health 2>/dev/null)" || { echo "daemon health command failed" >&2; return 1; }
  HEALTH_JSON="${health}" /usr/bin/python3 - <<'PY' || return 1
import json, os
doc = json.loads(os.environ["HEALTH_JSON"])
assert doc["status"] == "ok", doc["status"]
assert doc["tunnel"]["state"] == "running", doc["tunnel"]["state"]
print("health ok daemon=%s tunnel_pid=%s schema=%s" % (
    doc.get("daemon_version"), doc["tunnel"].get("pid"), doc["store"].get("schema_version")))
PY
}

CANDIDATE_FLAGS=()
for name in "${CANDIDATES[@]}"; do
  CANDIDATE_FLAGS+=(--candidate "${name}")
done

if [[ "${MODE}" == "restore" ]]; then
  run_appcleanup restore --batch "${BATCH}"
  verify_formal_app
  exit 0
fi

echo "== inspect =="
run_appcleanup inspect --root "${ROOT}" "${CANDIDATE_FLAGS[@]}" \
  --reference-root "${HOME}/Library/LaunchAgents" \
  --reference-root "${SCRIPT_DIR}" \
  --reference-root "${REPO_ROOT}/.github" \
  --ignore-reference "${SCRIPT_DIR}/cleanup-stale-apps.sh"

if [[ "${MODE}" != "apply" ]]; then
  echo
  echo "read-only inspection complete; re-run with --apply to quarantine and purge"
  exit 0
fi

echo
echo "== preflight =="
verify_formal_app

echo
echo "== quarantine =="
RESULT="$(run_appcleanup quarantine --root "${ROOT}" "${CANDIDATE_FLAGS[@]}" \
  --reference-root "${HOME}/Library/LaunchAgents" \
  --reference-root "${SCRIPT_DIR}" \
  --reference-root "${REPO_ROOT}/.github" \
  --ignore-reference "${SCRIPT_DIR}/cleanup-stale-apps.sh" --json)"
BATCH="$(RESULT_JSON="${RESULT}" /usr/bin/python3 -c 'import json,os; print(json.loads(os.environ["RESULT_JSON"]).get("batch",""))')"
MOVED="$(RESULT_JSON="${RESULT}" /usr/bin/python3 -c 'import json,os; print(len(json.loads(os.environ["RESULT_JSON"]).get("moved") or []))')"
if [[ -z "${BATCH}" ]]; then
  echo "nothing to quarantine"
  exit 0
fi
echo "batch=${BATCH} moved=${MOVED}"

echo
echo "== post-quarantine verification =="
if ! verify_formal_app; then
  echo "verification failed; restoring ${BATCH}" >&2
  run_appcleanup restore --batch "${BATCH}"
  exit 1
fi

echo
echo "== purge =="
run_appcleanup purge --batch "${BATCH}"

echo
echo "== final verification =="
verify_formal_app
echo "cleanup complete"

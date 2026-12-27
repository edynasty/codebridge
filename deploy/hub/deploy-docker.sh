#!/usr/bin/env bash
# CodeBridge Hub — One-Click Docker Deploy / Overwrite Upgrade + Cloudflare Tunnel
#
# Idempotent: preserves the durable hub_data volume (tokens, enrolled hosts, hub-id),
# rebuilds/replaces containers cleanly, prunes dangling images, verifies doctor=ok,
# and automatically mints an initial remote_ai Bearer token + PC enrollment code on first run.
#
# Examples:
#   # 1. Zero-account Cloudflare Quick Tunnel (instant https://<random>.trycloudflare.com)
#   ./deploy/hub/deploy-docker.sh --cf-quick
#
#   # 2. Permanent Named Cloudflare Tunnel (custom domain, no public IP needed)
#   ./deploy/hub/deploy-docker.sh --cf-token "eyJh..." --public-url "https://mcp.example.com"
#
#   # 3. Direct VPS with public IP + automatic Caddy Let's Encrypt HTTPS
#   ./deploy/hub/deploy-docker.sh --domain "mcp.example.com"
#
#   # 4. Local loopback only (127.0.0.1:8090)
#   ./deploy/hub/deploy-docker.sh --local

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
COMPOSE_FILE="${SCRIPT_DIR}/docker-compose.hub.yml"
ENV_FILE="${SCRIPT_DIR}/.env"

MODE=""
CF_TOKEN=""
PUBLIC_URL=""
DOMAIN=""
HUB_NAME="CodeBridge Hub"
AUTH_MODE="bearer"
AS_ADMIN_PASSWORD=""
HUB_PORT="8090"
ALLOW_COMPUTER="false"
NO_BUILD="false"
UNINSTALL="false"
PURGE_DATA="false"

usage() {
  cat <<'EOF'
Usage: deploy-docker.sh [mode] [options]

Modes (pick one; defaults to existing .env mode on upgrade, or --cf-quick on first run):
  --cf-quick                       Expose via Cloudflare Quick Tunnel (no CF account needed)
  --cf-token <TOKEN>               Expose via permanent Named Cloudflare Tunnel (needs --public-url)
  --domain <HOST>                  Expose via Caddy automatic HTTPS (VPS with public IP)
  --local                          Localhost loopback only (127.0.0.1:<port>)
  --uninstall                      Stop and remove Hub containers (keeps hub_data volume)

Options:
  --public-url <https://...>       Canonical public HTTPS URL (required for --cf-token)
  --hub-name <NAME>                Display name for this Hub (default: "CodeBridge Hub")
  --auth-mode <bearer|oauth|both>  Auth mode (default: bearer)
  --as-admin-password <PASSWORD>   Embedded OAuth 2.1 admin password (required for oauth|both unless external OAuth is set)
  --port <PORT>                    Host loopback port for hub (default: 8090)
  --allow-computer                 Allow computer_* tools when authorized
  --no-build                       Skip docker image build (use existing/CODEBRIDGE_HUB_IMAGE)
  --purge-data                     With --uninstall, also delete persistent hub_data volume
  -h, --help                       Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --cf-quick) MODE="cf-quick"; shift ;;
    --cf-token) MODE="cf-named"; CF_TOKEN="${2:-}"; shift 2 ;;
    --domain) MODE="caddy"; DOMAIN="${2:-}"; shift 2 ;;
    --local) MODE="local"; shift ;;
    --public-url) PUBLIC_URL="${2:-}"; shift 2 ;;
    --hub-name) HUB_NAME="${2:-}"; shift 2 ;;
    --auth-mode) AUTH_MODE="${2:-}"; shift 2 ;;
    --as-admin-password) AS_ADMIN_PASSWORD="${2:-}"; shift 2 ;;
    --port) HUB_PORT="${2:-}"; shift 2 ;;
    --allow-computer) ALLOW_COMPUTER="true"; shift ;;
    --no-build) NO_BUILD="true"; shift ;;
    --uninstall) UNINSTALL="true"; shift ;;
    --purge-data) PURGE_DATA="true"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if ! command -v docker >/dev/null 2>&1; then
  echo "ERROR: docker is not installed or not in PATH." >&2
  exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
  echo "ERROR: Docker Compose v2 ('docker compose') is required." >&2
  exit 1
fi

compose() {
  docker compose -f "${COMPOSE_FILE}" --env-file "${ENV_FILE}" "$@"
}

if [[ "${UNINSTALL}" == "true" ]]; then
  echo "==> Stopping and removing CodeBridge Hub containers..."
  if [[ -f "${ENV_FILE}" ]]; then
    if [[ "${PURGE_DATA}" == "true" ]]; then
      compose --profile cloudflare --profile cloudflare-quick --profile caddy down --remove-orphans -v
    else
      compose --profile cloudflare --profile cloudflare-quick --profile caddy down --remove-orphans
    fi
  else
    if [[ "${PURGE_DATA}" == "true" ]]; then
      docker compose -f "${COMPOSE_FILE}" --profile cloudflare --profile cloudflare-quick --profile caddy down --remove-orphans -v
    else
      docker compose -f "${COMPOSE_FILE}" --profile cloudflare --profile cloudflare-quick --profile caddy down --remove-orphans
    fi
  fi
  echo "Done. Persistent volume hub_data was $( [[ "${PURGE_DATA}" == "true" ]] && echo "DELETED" || echo "preserved" )."
  exit 0
fi

# On upgrade with no mode flags, preserve existing .env if present.
if [[ -z "${MODE}" ]]; then
  if [[ -f "${ENV_FILE}" ]]; then
    echo "==> No mode specified; reusing existing ${ENV_FILE} for overwrite upgrade."
    # shellcheck disable=SC1090
    source "${ENV_FILE}"
    MODE="${CODEBRIDGE_DEPLOY_MODE:-local}"
    CF_TOKEN="${CF_TOKEN:-${CF_TUNNEL_TOKEN:-}}"
    PUBLIC_URL="${PUBLIC_URL:-${CODEBRIDGE_HUB_PUBLIC_URL:-}}"
    DOMAIN="${DOMAIN:-${CODEBRIDGE_HUB_DOMAIN:-}}"
    HUB_NAME="${CODEBRIDGE_HUB_NAME:-${HUB_NAME}}"
    AUTH_MODE="${CODEBRIDGE_HUB_AUTH_MODE:-${AUTH_MODE}}"
    AS_ADMIN_PASSWORD="${AS_ADMIN_PASSWORD:-${CODEBRIDGE_AS_ADMIN_PASSWORD:-}}"
    HUB_PORT="${CODEBRIDGE_HUB_PORT:-${HUB_PORT}}"
    ALLOW_COMPUTER="${CODEBRIDGE_HUB_ALLOW_COMPUTER:-${ALLOW_COMPUTER}}"
  else
    MODE="cf-quick"
  fi
fi

if [[ "${AUTH_MODE}" == "oauth" || "${AUTH_MODE}" == "both" ]]; then
  if [[ -z "${AS_ADMIN_PASSWORD}" && -z "${CODEBRIDGE_OAUTH_ISSUER:-}" ]]; then
    echo "ERROR: --auth-mode ${AUTH_MODE} requires --as-admin-password <PASSWORD> (at least 4 chars) for the built-in OAuth 2.1 login page." >&2
    exit 2
  fi
  if [[ -n "${AS_ADMIN_PASSWORD}" && ${#AS_ADMIN_PASSWORD} -lt 4 ]]; then
    echo "ERROR: --as-admin-password must be at least 4 characters." >&2
    exit 2
  fi
fi

VERSION="dev"
if command -v git >/dev/null 2>&1 && git -C "${REPO_ROOT}" rev-parse --short HEAD >/dev/null 2>&1; then
  VERSION="0.2.0-$(git -C "${REPO_ROOT}" rev-parse --short HEAD)"
fi

LISTEN_ADDR="0.0.0.0:8090"
BEHIND_PROXY="true"
INSECURE_LAN="false"
PROFILE_ARGS=()

case "${MODE}" in
  cf-named)
    if [[ -z "${CF_TOKEN}" ]]; then
      echo "ERROR: --cf-token <TOKEN> is required." >&2
      exit 2
    fi
    if [[ -z "${PUBLIC_URL}" || "${PUBLIC_URL}" != https://* ]]; then
      echo "ERROR: --public-url https://... is required for Named Cloudflare Tunnel." >&2
      exit 2
    fi
    PUBLIC_URL="${PUBLIC_URL%/}"
    LISTEN_ADDR="0.0.0.0:8090"
    BEHIND_PROXY="true"
    INSECURE_LAN="false"
    PROFILE_ARGS=(--profile cloudflare)
    ;;
  cf-quick)
    # Hub binds strictly to container loopback 127.0.0.1:8090; cloudflared-quick
    # joins hub's network namespace and tunnels http://127.0.0.1:8090 with
    # --http-host-header localhost. Zero insecure_lan, zero public ports.
    LISTEN_ADDR="127.0.0.1:8090"
    BEHIND_PROXY="false"
    INSECURE_LAN="false"
    PUBLIC_URL=""
    PROFILE_ARGS=(--profile cloudflare-quick)
    ;;
  caddy)
    if [[ -z "${DOMAIN}" ]]; then
      echo "ERROR: --domain <mcp.example.com> is required for Caddy mode." >&2
      exit 2
    fi
    DOMAIN="${DOMAIN#https://}"
    DOMAIN="${DOMAIN#http://}"
    DOMAIN="${DOMAIN%%/*}"
    PUBLIC_URL="https://${DOMAIN}"
    LISTEN_ADDR="0.0.0.0:8090"
    BEHIND_PROXY="true"
    INSECURE_LAN="false"
    PROFILE_ARGS=(--profile caddy)
    ;;
  local)
    LISTEN_ADDR="0.0.0.0:8090"
    BEHIND_PROXY="false"
    INSECURE_LAN="true"
    PUBLIC_URL=""
    PROFILE_ARGS=()
    ;;
  *)
    echo "ERROR: unsupported mode ${MODE}" >&2
    exit 2
    ;;
esac

# Write 0600 .env atomically (single-quoted so spaces/$ stay safe in both bash `source` and docker compose).
env_quote() {
  local v="${1//\'/\'\\\'\'}"
  printf "'%s'" "${v}"
}
TMP_ENV="$(mktemp "${SCRIPT_DIR}/.env.tmp.XXXXXX")"
chmod 600 "${TMP_ENV}"
{
  printf 'CODEBRIDGE_DEPLOY_MODE=%s\n' "$(env_quote "${MODE}")"
  printf 'CODEBRIDGE_HUB_VERSION=%s\n' "$(env_quote "${VERSION}")"
  printf 'CODEBRIDGE_HUB_NAME=%s\n' "$(env_quote "${HUB_NAME}")"
  printf 'CODEBRIDGE_HUB_LISTEN=%s\n' "$(env_quote "${LISTEN_ADDR}")"
  printf 'CODEBRIDGE_HUB_PUBLIC_URL=%s\n' "$(env_quote "${PUBLIC_URL}")"
  printf 'CODEBRIDGE_HUB_AUTH_MODE=%s\n' "$(env_quote "${AUTH_MODE}")"
  printf 'CODEBRIDGE_AS_ADMIN_PASSWORD=%s\n' "$(env_quote "${AS_ADMIN_PASSWORD}")"
  printf 'CODEBRIDGE_HUB_BEHIND_REVERSE_PROXY=%s\n' "$(env_quote "${BEHIND_PROXY}")"
  printf 'CODEBRIDGE_HUB_INSECURE_LAN=%s\n' "$(env_quote "${INSECURE_LAN}")"
  printf 'CODEBRIDGE_HUB_ALLOW_COMPUTER=%s\n' "$(env_quote "${ALLOW_COMPUTER}")"
  printf 'CODEBRIDGE_HUB_PORT=%s\n' "$(env_quote "${HUB_PORT}")"
  printf 'CODEBRIDGE_HUB_DOMAIN=%s\n' "$(env_quote "${DOMAIN}")"
  printf 'CF_TUNNEL_TOKEN=%s\n' "$(env_quote "${CF_TOKEN}")"
} > "${TMP_ENV}"
mv -f "${TMP_ENV}" "${ENV_FILE}"

echo "==> Deploying CodeBridge Hub (mode=${MODE}, version=${VERSION})..."
UP_ARGS=(up -d --remove-orphans)
if [[ "${NO_BUILD}" != "true" ]]; then
  UP_ARGS+=(--build)
fi
compose "${PROFILE_ARGS[@]}" "${UP_ARGS[@]}"

# Clean dangling intermediate images left by rebuilds so disk stays clean.
docker image prune -f >/dev/null 2>&1 || true

echo "==> Waiting for CodeBridge Hub health check..."
DOCTOR_JSON=""
for _ in $(seq 1 30); do
  if DOCTOR_JSON="$(compose exec -T hub /codebridge-hub doctor 2>/dev/null)" && [[ "${DOCTOR_JSON}" == *'"status": "ok"'* ]]; then
    break
  fi
  sleep 1
done

if [[ "${DOCTOR_JSON}" != *'"status": "ok"'* ]]; then
  echo "ERROR: Hub did not become healthy in time. Recent logs:" >&2
  compose logs --tail=40 hub >&2
  exit 1
fi

EFFECTIVE_URL="${PUBLIC_URL}"
if [[ "${MODE}" == "cf-quick" ]]; then
  echo "==> Waiting for Cloudflare Quick Tunnel URL..."
  for _ in $(seq 1 25); do
    EFFECTIVE_URL="$(compose logs --no-color cloudflared-quick 2>&1 | grep -Eo 'https://[a-z0-9-]+\.trycloudflare\.com' | tail -n 1 || true)"
    if [[ -n "${EFFECTIVE_URL}" ]]; then
      break
    fi
    sleep 1
  done
  if [[ -z "${EFFECTIVE_URL}" ]]; then
    echo "WARN: Could not detect trycloudflare.com URL yet. Check: docker compose -f ${COMPOSE_FILE} logs -f cloudflared-quick" >&2
  fi
elif [[ "${MODE}" == "local" ]]; then
  EFFECTIVE_URL="http://127.0.0.1:${HUB_PORT}"
fi

# On first install (active_tokens == 0), mint an initial remote_ai Bearer token & enrollment code.
TOKEN_PLAIN=""
ENROLL_CODE=""
if [[ "${DOCTOR_JSON}" == *'"active_tokens": 0'* ]]; then
  echo "==> First-time setup detected: minting initial AI Bearer token and PC enrollment code..."
  TOK_OUT="$(compose exec -T hub /codebridge-hub tokens create -label initial-ai -scope remote_ai)"
  TOKEN_PLAIN="$(printf '%s\n' "${TOK_OUT}" | sed -n 's/.*"token":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  ENR_OUT="$(compose exec -T hub /codebridge-hub enroll create -ttl 30m)"
  ENROLL_CODE="$(printf '%s\n' "${ENR_OUT}" | sed -n 's/.*"enrollment_code":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
fi

echo ""
echo "================================================================="
echo " CodeBridge Hub is RUNNING (Docker, mode=${MODE})"
echo "================================================================="
echo " Base URL    : ${EFFECTIVE_URL:-<pending>}"
echo " MCP URL     : ${EFFECTIVE_URL:+${EFFECTIVE_URL}/mcp}"
echo " Legacy SSE  : ${EFFECTIVE_URL:+${EFFECTIVE_URL}/sse}"
if [[ "${MODE}" == "cf-named" ]]; then
  echo " CF Service  : Point your Cloudflare Tunnel Public Hostname to http://hub:8090"
fi
if [[ -n "${TOKEN_PLAIN}" ]]; then
  echo ""
  echo " [SHOWN ONCE] Initial AI Bearer Token (remote_ai):"
  echo "   ${TOKEN_PLAIN}"
  echo ""
  echo " [VALID 30m] Initial PC Enrollment Code (for CodeBridge.app / Windows / Linux):"
  echo "   ${ENROLL_CODE}"
  echo ""
  echo " Ready-to-paste Muse / Gemini / Cursor / Claude HTTP MCP JSON:"
  cat <<JSON
{
  "mcpServers": {
    "codebridge": {
      "url": "${EFFECTIVE_URL:-https://YOUR-HUB-DOMAIN}/mcp",
      "headers": {
        "Authorization": "Bearer ${TOKEN_PLAIN}"
      }
    }
  }
}
JSON
else
  echo ""
  echo " Existing Hub state preserved (tokens & paired PCs intact)."
  echo " Mint another AI token  : docker compose -f ${COMPOSE_FILE} exec hub /codebridge-hub tokens create -label muse -scope remote_ai"
  echo " Pair another PC        : docker compose -f ${COMPOSE_FILE} exec hub /codebridge-hub enroll create"
  echo " Inspect connected apps : docker compose -f ${COMPOSE_FILE} exec hub /codebridge-hub doctor"
fi
echo "================================================================="

#!/usr/bin/env bash
# CodeBridge Hub — One-Click Linux (systemd) Installer / Overwrite Updater + Cloudflare Tunnel
#
# Supports:
#   - Building directly from a cloned repo (requires Go >= 1.26.9) OR installing a prebuilt binary (--binary)
#   - Idempotent atomic binary replacement without wiping /var/lib/codebridge-hub
#   - Hardened systemd unit (codebridge-hub.service) running as dedicated unprivileged user
#   - Optional Cloudflare Tunnel companion service (codebridge-hub-cf.service):
#       --cf-token <TOKEN> --public-url https://mcp.example.com   (permanent Named Tunnel)
#       --cf-quick                                                (zero-account Quick Tunnel)
#
# Examples:
#   sudo ./deploy/hub/install-linux.sh --cf-quick
#   sudo ./deploy/hub/install-linux.sh --cf-token "eyJh..." --public-url "https://mcp.example.com"
#   sudo ./deploy/hub/install-linux.sh --binary ./dist/hub/codebridge-hub-linux-amd64 --cf-quick

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

BIN_PATH="/usr/local/bin/codebridge-hub"
CF_BIN_PATH="/usr/local/bin/cloudflared"
STATE_DIR="/var/lib/codebridge-hub"
CONF_DIR="/etc/codebridge-hub"
ENV_FILE="${CONF_DIR}/hub.env"
CF_ENV_FILE="${CONF_DIR}/cf.env"
SERVICE_USER="codebridge-hub"
HUB_UNIT="/etc/systemd/system/codebridge-hub.service"
CF_UNIT="/etc/systemd/system/codebridge-hub-cf.service"

BINARY_SRC=""
LISTEN_ADDR="127.0.0.1:8090"
ADMIN_LISTEN="127.0.0.1:8091"
HUB_NAME="CodeBridge Hub"
PUBLIC_URL=""
AUTH_MODE="bearer"
AS_ADMIN_PASSWORD=""
ALLOW_COMPUTER="false"
BEHIND_PROXY="false"
INSECURE_LAN="false"
CF_MODE="" # "", "named", "quick", "disable"
CF_TOKEN=""
UPGRADE_ONLY="false"
UNINSTALL="false"
PURGE_DATA="false"

usage() {
  cat <<'EOF'
Usage: sudo install-linux.sh [options]

Options:
  --binary <PATH>                  Install prebuilt codebridge-hub binary (default: build from repo)
  --listen <ADDR>                  Hub listen address (default: 127.0.0.1:8090)
  --public-url <https://...>       Canonical public HTTPS URL (required for --cf-token or reverse proxy)
  --hub-name <NAME>                Display name (default: "CodeBridge Hub")
  --auth-mode <bearer|oauth|both>  Auth mode (default: bearer)
  --as-admin-password <PASSWORD>   Embedded OAuth 2.1 admin password (required for oauth|both)
  --allow-computer                 Allow computer_* tools when authorized
  --behind-reverse-proxy           Confirm TLS reverse proxy (Nginx/Caddy) in front of non-loopback listen
  --cf-token <TOKEN>               Install & start Named Cloudflare Tunnel (codebridge-hub-cf.service)
  --cf-quick                       Install & start Cloudflare Quick Tunnel (instant trycloudflare.com URL)
  --disable-cf                     Stop & disable Cloudflare Tunnel companion service
  --upgrade-only                   Replace binary and restart without touching existing /etc/codebridge-hub/hub.env
  --uninstall                      Stop & remove systemd services and binary (keeps /var/lib/codebridge-hub)
  --purge-data                     With --uninstall, also delete /var/lib/codebridge-hub and /etc/codebridge-hub
  -h, --help                       Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --binary) BINARY_SRC="${2:-}"; shift 2 ;;
    --listen) LISTEN_ADDR="${2:-}"; shift 2 ;;
    --public-url) PUBLIC_URL="${2:-}"; shift 2 ;;
    --hub-name) HUB_NAME="${2:-}"; shift 2 ;;
    --auth-mode) AUTH_MODE="${2:-}"; shift 2 ;;
    --as-admin-password) AS_ADMIN_PASSWORD="${2:-}"; shift 2 ;;
    --allow-computer) ALLOW_COMPUTER="true"; shift ;;
    --behind-reverse-proxy) BEHIND_PROXY="true"; shift ;;
    --cf-token) CF_MODE="named"; CF_TOKEN="${2:-}"; shift 2 ;;
    --cf-quick) CF_MODE="quick"; shift ;;
    --disable-cf) CF_MODE="disable"; shift ;;
    --upgrade-only) UPGRADE_ONLY="true"; shift ;;
    --uninstall) UNINSTALL="true"; shift ;;
    --purge-data) PURGE_DATA="true"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if [[ "$(uname -s)" != "Linux" ]]; then
  echo "ERROR: install-linux.sh is for Linux hosts with systemd." >&2
  exit 1
fi
if [[ "${EUID}" -ne 0 ]]; then
  echo "ERROR: please run with sudo (root privileges required for /usr/local/bin and systemd)." >&2
  exit 1
fi
if ! command -v systemctl >/dev/null 2>&1; then
  echo "ERROR: systemd (systemctl) is required. Use deploy-docker.sh on non-systemd Linux." >&2
  exit 1
fi

if [[ "${UNINSTALL}" == "true" ]]; then
  echo "==> Stopping and removing CodeBridge Hub services..."
  systemctl disable --now codebridge-hub-cf.service >/dev/null 2>&1 || true
  systemctl disable --now codebridge-hub.service >/dev/null 2>&1 || true
  rm -f "${CF_UNIT}" "${HUB_UNIT}" "${BIN_PATH}"
  systemctl daemon-reload
  if [[ "${PURGE_DATA}" == "true" ]]; then
    rm -rf "${STATE_DIR}" "${CONF_DIR}"
    echo "Removed services, binary, config, and ${STATE_DIR}."
  else
    echo "Removed services and binary. Preserved ${STATE_DIR} and ${CONF_DIR}."
  fi
  exit 0
fi

if [[ "${CF_MODE}" == "named" ]]; then
  if [[ -z "${CF_TOKEN}" ]]; then
    echo "ERROR: --cf-token <TOKEN> is required." >&2
    exit 2
  fi
  if [[ -z "${PUBLIC_URL}" || "${PUBLIC_URL}" != https://* ]]; then
    echo "ERROR: --public-url https://... is required with --cf-token so HostAndOriginGuard allows your domain." >&2
    exit 2
  fi
  PUBLIC_URL="${PUBLIC_URL%/}"
fi

if [[ "${UPGRADE_ONLY}" != "true" && ( "${AUTH_MODE}" == "oauth" || "${AUTH_MODE}" == "both" ) ]]; then
  if [[ -z "${AS_ADMIN_PASSWORD}" ]]; then
    echo "ERROR: --auth-mode ${AUTH_MODE} requires --as-admin-password <PASSWORD> (at least 4 chars) for the built-in OAuth 2.1 login page." >&2
    exit 2
  fi
  if [[ ${#AS_ADMIN_PASSWORD} -lt 4 ]]; then
    echo "ERROR: --as-admin-password must be at least 4 characters." >&2
    exit 2
  fi
fi

# 1. Build or validate binary into a temp file for atomic install.
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT
STAGED_BIN="${TMP_DIR}/codebridge-hub"

if [[ -n "${BINARY_SRC}" ]]; then
  if [[ ! -f "${BINARY_SRC}" ]]; then
    echo "ERROR: binary not found: ${BINARY_SRC}" >&2
    exit 1
  fi
  cp "${BINARY_SRC}" "${STAGED_BIN}"
else
  if ! command -v go >/dev/null 2>&1; then
    echo "ERROR: Go is not installed. Either install Go or pass --binary /path/to/codebridge-hub." >&2
    exit 1
  fi
  VERSION="dev"
  if command -v git >/dev/null 2>&1 && git -C "${REPO_ROOT}" rev-parse --short HEAD >/dev/null 2>&1; then
    VERSION="0.2.0-$(git -C "${REPO_ROOT}" rev-parse --short HEAD)"
  fi
  echo "==> Building static codebridge-hub (${VERSION})..."
  (
    cd "${REPO_ROOT}"
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o "${STAGED_BIN}" ./cmd/hub
  )
fi
chmod 0755 "${STAGED_BIN}"

# 2. Ensure dedicated service user and directories exist.
if ! id -u "${SERVICE_USER}" >/dev/null 2>&1; then
  useradd --system --home-dir "${STATE_DIR}" --shell /usr/sbin/nologin --no-create-home "${SERVICE_USER}"
fi
install -d -m 0700 -o "${SERVICE_USER}" -g "${SERVICE_USER}" "${STATE_DIR}"
install -d -m 0750 -o root -g "${SERVICE_USER}" "${CONF_DIR}"

# 3. Atomic binary replacement (zero-downtime file swap before service restart).
install -m 0755 "${STAGED_BIN}" "${BIN_PATH}.new"
mv -f "${BIN_PATH}.new" "${BIN_PATH}"

# 4. Write /etc/codebridge-hub/hub.env (unless --upgrade-only with existing env).
if [[ "${UPGRADE_ONLY}" != "true" || ! -f "${ENV_FILE}" ]]; then
  env_quote() {
    local v="${1//\'/\'\\\'\'}"
    printf "'%s'" "${v}"
  }
  TMP_ENV="${TMP_DIR}/hub.env"
  {
    printf 'CODEBRIDGE_HUB_STATE_DIR=%s\n' "$(env_quote "${STATE_DIR}")"
    printf 'CODEBRIDGE_HUB_LISTEN=%s\n' "$(env_quote "${LISTEN_ADDR}")"
    printf 'CODEBRIDGE_HUB_ADMIN_LISTEN=%s\n' "$(env_quote "${ADMIN_LISTEN}")"
    printf 'CODEBRIDGE_HUB_NAME=%s\n' "$(env_quote "${HUB_NAME}")"
    printf 'CODEBRIDGE_HUB_PUBLIC_URL=%s\n' "$(env_quote "${PUBLIC_URL}")"
    printf 'CODEBRIDGE_HUB_AUTH_MODE=%s\n' "$(env_quote "${AUTH_MODE}")"
    if [[ -n "${AS_ADMIN_PASSWORD}" ]]; then
      printf 'CODEBRIDGE_AS_ADMIN_PASSWORD=%s\n' "$(env_quote "${AS_ADMIN_PASSWORD}")"
    fi
    printf 'CODEBRIDGE_HUB_BEHIND_REVERSE_PROXY=%s\n' "$(env_quote "${BEHIND_PROXY}")"
    printf 'CODEBRIDGE_HUB_INSECURE_LAN=%s\n' "$(env_quote "${INSECURE_LAN}")"
    printf 'CODEBRIDGE_HUB_SCHEMA_PROFILE=%s\n' "$(env_quote "universal")"
    printf 'CODEBRIDGE_HUB_ALLOW_COMPUTER=%s\n' "$(env_quote "${ALLOW_COMPUTER}")"
  } > "${TMP_ENV}"
  install -m 0640 -o root -g "${SERVICE_USER}" "${TMP_ENV}" "${ENV_FILE}"
fi

# 5. Install hardened systemd unit for codebridge-hub.
cat > "${HUB_UNIT}" <<EOF
[Unit]
Description=CodeBridge Universal Multi-PC MCP Hub
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} serve
Restart=always
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=${STATE_DIR}
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable codebridge-hub.service >/dev/null
systemctl restart codebridge-hub.service

# 6. Optional Cloudflare Tunnel companion service.
ensure_cloudflared() {
  if command -v cloudflared >/dev/null 2>&1; then
    CF_BIN_PATH="$(command -v cloudflared)"
    return 0
  fi
  local arch cf_arch url
  arch="$(uname -m)"
  case "${arch}" in
    x86_64|amd64) cf_arch="amd64" ;;
    aarch64|arm64) cf_arch="arm64" ;;
    armv7l|armhf) cf_arch="arm" ;;
    *) echo "ERROR: unsupported Linux architecture for auto cloudflared install: ${arch}" >&2; exit 1 ;;
  esac
  url="https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${cf_arch}"
  echo "==> Downloading official cloudflared (${cf_arch})..."
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "${url}" -o "${TMP_DIR}/cloudflared"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "${TMP_DIR}/cloudflared" "${url}"
  else
    echo "ERROR: curl or wget is required to download cloudflared." >&2
    exit 1
  fi
  install -m 0755 "${TMP_DIR}/cloudflared" "${CF_BIN_PATH}.new"
  mv -f "${CF_BIN_PATH}.new" "${CF_BIN_PATH}"
}

if [[ "${CF_MODE}" == "disable" ]]; then
  systemctl disable --now codebridge-hub-cf.service >/dev/null 2>&1 || true
  rm -f "${CF_UNIT}" "${CF_ENV_FILE}"
  systemctl daemon-reload
elif [[ "${CF_MODE}" == "named" ]]; then
  ensure_cloudflared
  TMP_CF_ENV="${TMP_DIR}/cf.env"
  printf 'TUNNEL_TOKEN=%s\n' "${CF_TOKEN}" > "${TMP_CF_ENV}"
  install -m 0600 -o "${SERVICE_USER}" -g "${SERVICE_USER}" "${TMP_CF_ENV}" "${CF_ENV_FILE}"
  cat > "${CF_UNIT}" <<EOF
[Unit]
Description=CodeBridge Hub Cloudflare Named Tunnel
After=network-online.target codebridge-hub.service
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
EnvironmentFile=${CF_ENV_FILE}
ExecStart=${CF_BIN_PATH} tunnel --no-autoupdate run
Restart=always
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable codebridge-hub-cf.service >/dev/null
  systemctl restart codebridge-hub-cf.service
elif [[ "${CF_MODE}" == "quick" ]]; then
  ensure_cloudflared
  rm -f "${CF_ENV_FILE}"
  TARGET_URL="http://${LISTEN_ADDR}"
  cat > "${CF_UNIT}" <<EOF
[Unit]
Description=CodeBridge Hub Cloudflare Quick Tunnel
After=network-online.target codebridge-hub.service
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
ExecStart=${CF_BIN_PATH} tunnel --no-autoupdate --url ${TARGET_URL} --http-host-header localhost
Restart=always
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable codebridge-hub-cf.service >/dev/null
  systemctl restart codebridge-hub-cf.service
fi

run_hub_cli() {
  if command -v sudo >/dev/null 2>&1; then
    sudo -u "${SERVICE_USER}" "${BIN_PATH}" "$@" -state-dir "${STATE_DIR}"
  else
    su -s /bin/sh "${SERVICE_USER}" -c "$(printf '%q ' "${BIN_PATH}" "$@" -state-dir "${STATE_DIR}")"
  fi
}

echo "==> Waiting for CodeBridge Hub health check..."
DOCTOR_JSON=""
for _ in $(seq 1 25); do
  if DOCTOR_JSON="$(run_hub_cli doctor 2>/dev/null)" && [[ "${DOCTOR_JSON}" == *'"status": "ok"'* ]]; then
    break
  fi
  sleep 1
done

if [[ "${DOCTOR_JSON}" != *'"status": "ok"'* ]]; then
  echo "ERROR: codebridge-hub.service failed health check. Recent journal:" >&2
  journalctl -u codebridge-hub.service -n 40 --no-pager >&2 || true
  exit 1
fi

EFFECTIVE_URL="${PUBLIC_URL:-http://${LISTEN_ADDR}}"
if [[ "${CF_MODE}" == "quick" ]]; then
  echo "==> Waiting for Cloudflare Quick Tunnel URL..."
  for _ in $(seq 1 25); do
    QUICK_URL="$(journalctl -u codebridge-hub-cf.service -n 80 --no-pager 2>/dev/null | grep -Eo 'https://[a-z0-9-]+\.trycloudflare\.com' | tail -n 1 || true)"
    if [[ -n "${QUICK_URL}" ]]; then
      EFFECTIVE_URL="${QUICK_URL}"
      break
    fi
    sleep 1
  done
fi

TOKEN_PLAIN=""
ENROLL_CODE=""
if [[ "${DOCTOR_JSON}" == *'"active_tokens": 0'* ]]; then
  echo "==> First-time setup detected: minting initial AI Bearer token and PC enrollment code..."
  TOK_OUT="$(run_hub_cli tokens create -label initial-ai -scope remote_ai)"
  TOKEN_PLAIN="$(printf '%s\n' "${TOK_OUT}" | sed -n 's/.*"token":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  ENR_OUT="$(run_hub_cli enroll create -ttl 30m)"
  ENROLL_CODE="$(printf '%s\n' "${ENR_OUT}" | sed -n 's/.*"enrollment_code":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
fi

echo ""
echo "================================================================="
echo " CodeBridge Hub is RUNNING (Linux systemd)"
echo "================================================================="
echo " Service     : systemctl status codebridge-hub.service"
echo " Base URL    : ${EFFECTIVE_URL}"
echo " MCP URL     : ${EFFECTIVE_URL}/mcp"
echo " Legacy SSE  : ${EFFECTIVE_URL}/sse"
if [[ "${CF_MODE}" == "named" ]]; then
  echo " CF Tunnel   : systemctl status codebridge-hub-cf.service"
  echo " CF Service  : Point your Cloudflare Tunnel Public Hostname to http://${LISTEN_ADDR}"
elif [[ "${CF_MODE}" == "quick" ]]; then
  echo " CF Tunnel   : systemctl status codebridge-hub-cf.service (Quick Tunnel)"
fi
if [[ -n "${TOKEN_PLAIN}" ]]; then
  echo ""
  echo " [SHOWN ONCE] Initial AI Bearer Token (remote_ai):"
  echo "   ${TOKEN_PLAIN}"
  echo ""
  echo " [VALID 30m] Initial PC Enrollment Code:"
  echo "   ${ENROLL_CODE}"
  echo ""
  echo " Ready-to-paste Muse / Gemini / Cursor / Claude HTTP MCP JSON:"
  cat <<JSON
{
  "mcpServers": {
    "codebridge": {
      "url": "${EFFECTIVE_URL}/mcp",
      "headers": {
        "Authorization": "Bearer ${TOKEN_PLAIN}"
      }
    }
  }
}
JSON
else
  echo ""
  echo " Existing Hub state preserved (${STATE_DIR})."
  echo " Check connected apps : sudo -u ${SERVICE_USER} ${BIN_PATH} doctor -state-dir ${STATE_DIR}"
  echo " Mint new AI token    : sudo -u ${SERVICE_USER} ${BIN_PATH} tokens create -state-dir ${STATE_DIR} -label muse -scope remote_ai"
  echo " Pair another PC      : sudo -u ${SERVICE_USER} ${BIN_PATH} enroll create -state-dir ${STATE_DIR}"
fi
echo "================================================================="

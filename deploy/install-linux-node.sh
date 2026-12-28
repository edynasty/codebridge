#!/usr/bin/env bash
# CodeBridge V2 — One-Click Headless Linux Node Installer (codebridged + Web Console)
#
# Designed for bare Linux servers, cloud VMs, and ARM boards (x86_64 / arm64):
#   - Zero extra runtime dependencies required (no Go, Docker, Tailscale, or cloudflared needed)
#   - Installs /usr/local/bin/codebridged and a systemd service running as a non-root user
#   - Enables the password-protected Web Management Console on 127.0.0.1:8091 by default
#
# Examples:
#   # 1. Bare Linux server with prebuilt binary (default: 127.0.0.1:8091 via SSH port-forward)
#   sudo ./install-linux-node.sh --binary ./codebridged
#
#   # 2. Home / office LAN direct access (no SSH tunnel, no Tailscale needed)
#   sudo ./install-linux-node.sh --binary ./codebridged --web-addr 0.0.0.0:8091 --web-allow-remote
#
#   # 3. Also install official cloudflared (for Cloudflare Quick / Named Tunnel in Web Console)
#   sudo ./install-linux-node.sh --binary ./codebridged --install-cloudflared
#
#   # 4. Optional: bind Web Console to Tailscale IP (only if Tailscale is already installed)
#   sudo ./install-linux-node.sh --binary ./codebridged --web-addr tailscale:8091
#
#   # 5. Build from cloned repo (requires Go >= 1.26.9)
#   sudo ./deploy/install-linux-node.sh
#
#   # 6. Atomic binary upgrade (preserves existing systemd unit, grants, tokens & data)
#   sudo ./install-linux-node.sh --binary ./codebridged --upgrade-only

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

BIN_PATH="/usr/local/bin/codebridged"
CF_BIN_PATH="/usr/local/bin/cloudflared"
UNIT_PATH="/etc/systemd/system/codebridged.service"

TARGET_USER="${SUDO_USER:-}"
BINARY_SRC=""
WEB_ADDR="127.0.0.1:8091"
WEB_ALLOW_REMOTE="false"
INSTALL_CLOUDFLARED="false"
DATA_DIR=""
UPGRADE_ONLY="false"
UNINSTALL="false"

usage() {
  cat <<'EOF'
Usage: sudo install-linux-node.sh [options]

Options:
  --user <LINUX_USER>      Non-root user to run codebridged (default: $SUDO_USER, or auto-created 'codebridge' on root-only VPS)
  --binary <PATH>          Install prebuilt codebridged binary (default: build from repo with Go >= 1.26.9)
  --data-dir <PATH>        Override CODEBRIDGE_DATA_DIR (default: <home>/.config/CodeBridge)
  --web-addr <ADDR|none>   Web Console bind address (default: 127.0.0.1:8091; LAN: 0.0.0.0:8091 with --web-allow-remote; optional: tailscale:8091; disable: none)
  --web-allow-remote       Allow non-loopback Web Console bind (sets CODEBRIDGE_WEB_ALLOW_REMOTE=1; use on trusted LAN only)
  --install-cloudflared    Also download official cloudflared to /usr/local/bin/cloudflared (optional, for Cloudflare Tunnel)
  --upgrade-only           Atomically replace binary and restart without modifying systemd unit
  --uninstall              Stop and remove codebridged.service and binary (preserves data directory)
  -h, --help               Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --user) TARGET_USER="${2:-}"; shift 2 ;;
    --binary) BINARY_SRC="${2:-}"; shift 2 ;;
    --data-dir) DATA_DIR="${2:-}"; shift 2 ;;
    --web-addr) WEB_ADDR="${2:-}"; shift 2 ;;
    --web-allow-remote) WEB_ALLOW_REMOTE="true"; shift ;;
    --install-cloudflared) INSTALL_CLOUDFLARED="true"; shift ;;
    --upgrade-only) UPGRADE_ONLY="true"; shift ;;
    --uninstall) UNINSTALL="true"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if [[ "$(uname -s)" != "Linux" ]]; then
  echo "ERROR: install-linux-node.sh is for Linux hosts." >&2
  exit 1
fi
if [[ "${EUID}" -ne 0 ]]; then
  echo "ERROR: please run with sudo (or as root)." >&2
  exit 1
fi
if ! command -v systemctl >/dev/null 2>&1 || [[ ! -d /run/systemd/system ]]; then
  echo "ERROR: systemd is not active on this host (e.g. minimal container or WSL without systemd)." >&2
  echo "You can run codebridged directly without systemd:" >&2
  echo "  CODEBRIDGE_DISABLE_TUNNEL=1 CODEBRIDGE_WEB_ADDR=127.0.0.1:8091 ./codebridged run" >&2
  exit 1
fi

if [[ "${UNINSTALL}" == "true" ]]; then
  echo "==> Stopping and removing codebridged.service..."
  systemctl disable --now codebridged.service >/dev/null 2>&1 || true
  rm -f "${UNIT_PATH}" "${BIN_PATH}"
  systemctl daemon-reload
  echo "Done. User data directory was preserved."
  exit 0
fi

# On a bare root-only VPS (no SUDO_USER and no --user passed), auto-create a
# dedicated non-root 'codebridge' user so first-time setup works in one command.
CREATED_SERVICE_USER="false"
if [[ -z "${TARGET_USER}" || "${TARGET_USER}" == "root" ]]; then
  TARGET_USER="codebridge"
  if ! id -u "${TARGET_USER}" >/dev/null 2>&1; then
    echo "==> No non-root user specified; creating dedicated user '${TARGET_USER}' (home: /var/lib/codebridge)..."
    if command -v useradd >/dev/null 2>&1; then
      useradd --create-home --home-dir /var/lib/codebridge --shell /bin/bash "${TARGET_USER}"
    elif command -v adduser >/dev/null 2>&1; then
      adduser --disabled-password --gecos "CodeBridge" --home /var/lib/codebridge "${TARGET_USER}"
    else
      echo "ERROR: could not create user '${TARGET_USER}'; create a non-root user and pass --user <username>." >&2
      exit 1
    fi
    CREATED_SERVICE_USER="true"
  fi
fi

if ! id -u "${TARGET_USER}" >/dev/null 2>&1; then
  echo "ERROR: user '${TARGET_USER}' does not exist." >&2
  exit 2
fi

TARGET_GROUP="$(id -gn "${TARGET_USER}")"
TARGET_HOME="$(getent passwd "${TARGET_USER}" | cut -d: -f6 || true)"
if [[ -z "${TARGET_HOME}" ]]; then
  TARGET_HOME="$(eval echo "~${TARGET_USER}")"
fi
if [[ -z "${TARGET_HOME}" || ! -d "${TARGET_HOME}" ]]; then
  echo "ERROR: could not resolve home directory for user '${TARGET_USER}'." >&2
  exit 2
fi
if [[ -z "${DATA_DIR}" ]]; then
  DATA_DIR="${TARGET_HOME}/.config/CodeBridge"
fi

# Preflight check when user explicitly asks for tailscale: bind without Tailscale installed.
if [[ "${UPGRADE_ONLY}" != "true" && "${WEB_ADDR}" == tailscale:* ]]; then
  if command -v ip >/dev/null 2>&1; then
    if ! ip -4 addr show 2>/dev/null | grep -Eq 'inet 100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.'; then
      echo "ERROR: --web-addr ${WEB_ADDR} was requested, but no Tailscale IPv4 (100.64.0.0/10) was found on this host." >&2
      echo "Tailscale is optional. Re-run without Tailscale using either:" >&2
      echo "  - Default SSH port-forward : --web-addr 127.0.0.1:8091" >&2
      echo "  - Direct LAN access        : --web-addr 0.0.0.0:8091 --web-allow-remote" >&2
      exit 2
    fi
  fi
fi

# Preflight check for non-loopback bind without --web-allow-remote.
if [[ "${UPGRADE_ONLY}" != "true" && "${WEB_ADDR}" != "none" && -n "${WEB_ADDR}" && "${WEB_ALLOW_REMOTE}" != "true" ]]; then
  WEB_HOST="${WEB_ADDR%:*}"
  WEB_HOST="${WEB_HOST#[}"
  WEB_HOST="${WEB_HOST%]}"
  case "${WEB_HOST}" in
    127.0.0.1|localhost|::1|tailscale) ;;
    *)
      echo "ERROR: --web-addr ${WEB_ADDR} binds to a non-loopback address; add --web-allow-remote to confirm (use on a trusted LAN/firewall only)." >&2
      exit 2
      ;;
  esac
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT
STAGED_BIN="${TMP_DIR}/codebridged"

if [[ -n "${BINARY_SRC}" ]]; then
  if [[ ! -f "${BINARY_SRC}" ]]; then
    echo "ERROR: binary not found: ${BINARY_SRC}" >&2
    exit 1
  fi
  cp "${BINARY_SRC}" "${STAGED_BIN}"
elif [[ -f "${SCRIPT_DIR}/codebridged" ]]; then
  # Convenience: release tarballs bundle install-linux-node.sh next to ./codebridged
  cp "${SCRIPT_DIR}/codebridged" "${STAGED_BIN}"
else
  if ! command -v go >/dev/null 2>&1; then
    echo "ERROR: Go is not installed and no prebuilt ./codebridged binary was found." >&2
    echo "Download codebridged_<version>_linux_<amd64|arm64>.tar.gz from GitHub Releases and pass --binary ./codebridged." >&2
    exit 1
  fi
  VERSION="dev"
  if command -v git >/dev/null 2>&1 && git -C "${REPO_ROOT}" rev-parse --short HEAD >/dev/null 2>&1; then
    VERSION="0.5.3-$(git -C "${REPO_ROOT}" rev-parse --short HEAD)"
  fi
  echo "==> Building static Linux codebridged (${VERSION})..."
  (
    cd "${REPO_ROOT}"
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o "${STAGED_BIN}" ./cmd/codebridged
  )
fi
chmod 0755 "${STAGED_BIN}"

install_cloudflared_if_requested() {
  if [[ "${INSTALL_CLOUDFLARED}" != "true" ]]; then
    return 0
  fi
  if command -v cloudflared >/dev/null 2>&1; then
    echo "==> cloudflared already installed: $(command -v cloudflared)"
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
  echo "==> Installed cloudflared to ${CF_BIN_PATH}"
}

install_cloudflared_if_requested

install -d -m 0700 -o "${TARGET_USER}" -g "${TARGET_GROUP}" "${DATA_DIR}"
install -m 0755 "${STAGED_BIN}" "${BIN_PATH}.new"
mv -f "${BIN_PATH}.new" "${BIN_PATH}"

if [[ "${UPGRADE_ONLY}" != "true" || ! -f "${UNIT_PATH}" ]]; then
  WEB_ENV_LINES=""
  if [[ "${WEB_ADDR}" != "none" && -n "${WEB_ADDR}" ]]; then
    WEB_ENV_LINES="Environment=\"CODEBRIDGE_WEB_ADDR=${WEB_ADDR}\""
    if [[ "${WEB_ALLOW_REMOTE}" == "true" ]]; then
      WEB_ENV_LINES="${WEB_ENV_LINES}
Environment=\"CODEBRIDGE_WEB_ALLOW_REMOTE=1\""
    fi
  fi

  cat > "${UNIT_PATH}" <<EOF
[Unit]
Description=CodeBridge V2 Headless Node Daemon (Linux)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${TARGET_USER}
Group=${TARGET_GROUP}
Environment="HOME=${TARGET_HOME}"
Environment="CODEBRIDGE_DISABLE_TUNNEL=1"
Environment="CODEBRIDGE_DATA_DIR=${DATA_DIR}"
${WEB_ENV_LINES}
ExecStart=${BIN_PATH} run
Restart=always
RestartSec=3
NoNewPrivileges=true
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
fi

systemctl daemon-reload
systemctl enable codebridged.service >/dev/null
systemctl restart codebridged.service

sleep 1
if ! systemctl is-active --quiet codebridged.service; then
  echo "ERROR: codebridged.service failed to start. Recent logs:" >&2
  journalctl -u codebridged.service -n 40 --no-pager >&2 || true
  exit 1
fi

run_as_hint() {
  if command -v sudo >/dev/null 2>&1; then
    printf 'sudo -u %s' "${TARGET_USER}"
  else
    printf 'su -s /bin/sh %s -c' "${TARGET_USER}"
  fi
}
AS_USER="$(run_as_hint)"
WEB_PORT="${WEB_ADDR##*:}"

echo ""
echo "================================================================="
echo " CodeBridge Headless Node is RUNNING (Linux systemd)"
echo "================================================================="
echo " User        : ${TARGET_USER}$( [[ "${CREATED_SERVICE_USER}" == "true" ]] && echo " (auto-created)" || true )"
echo " Data Dir    : ${DATA_DIR}"
echo " Service     : systemctl status codebridged.service"
if [[ "${WEB_ADDR}" != "none" && -n "${WEB_ADDR}" ]]; then
  echo " Web Bind    : ${WEB_ADDR}"
  if [[ "${WEB_ADDR}" == 127.0.0.1:* || "${WEB_ADDR}" == localhost:* ]]; then
    echo " Open via SSH: ssh -L ${WEB_PORT}:127.0.0.1:${WEB_PORT} <ssh-user>@<this-server>"
    echo "               then visit http://127.0.0.1:${WEB_PORT} in your browser"
  elif [[ "${WEB_ADDR}" == 0.0.0.0:* ]]; then
    echo " Open on LAN : http://<this-server-lan-ip>:${WEB_PORT}  (protect port ${WEB_PORT} with your LAN firewall)"
  elif [[ "${WEB_ADDR}" == tailscale:* ]]; then
    echo " Open on TS  : http://<tailscale-ip-or-magicdns>:${WEB_PORT}"
  else
    echo " Open URL    : http://${WEB_ADDR}"
  fi
  if [[ -f "${DATA_DIR}/web-admin-initial.txt" ]]; then
    echo " Initial PW  : ${DATA_DIR}/web-admin-initial.txt (mode 0600)"
    echo " Read once   : ${AS_USER} cat '${DATA_DIR}/web-admin-initial.txt'"
  fi
  echo " Change PW   : ${AS_USER} ${BIN_PATH} web set-password -data-dir '${DATA_DIR}'"
fi
echo ""
echo " Next steps:"
echo "   1) Grant file/shell scopes via Web Console -> Permissions, OR via CLI:"
echo "      ${AS_USER} ${BIN_PATH} trust grant-files -roots /path/to/projects"
echo "      ${AS_USER} ${BIN_PATH} trust grant-shell -confirm-full-user-shell"
echo "   2) Remote AI access (optional):"
echo "      - Web Console -> Connections & Tunnel -> Embedded HTTP MCP + Cloudflare Quick/Named Tunnel"
echo "        (if cloudflared is not installed yet, re-run with --install-cloudflared)"
echo "      - Or pair this node into another Hub:"
echo "        ${AS_USER} ${BIN_PATH} hub-link enroll -hub-url https://<hub> -code enr_..."
echo "        sudo systemctl restart codebridged.service"
echo "================================================================="

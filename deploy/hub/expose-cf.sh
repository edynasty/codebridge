#!/usr/bin/env bash
# CodeBridge Embedded HTTP MCP — One-Click Cloudflare Tunnel Reflector (macOS / Linux)
#
# Exposes your local Embedded HTTP MCP (default http://127.0.0.1:8090) over HTTPS
# via Cloudflare Tunnel with ZERO public IP and ZERO router port-forwarding.
#
# Modes:
#   ./deploy/hub/expose-cf.sh                       # Quick Tunnel (no CF account needed, instant trycloudflare.com URL)
#   ./deploy/hub/expose-cf.sh --token <CF_TOKEN>    # Permanent Named Cloudflare Tunnel (your own custom domain)
#
# IMPORTANT:
#   In CodeBridge.app -> 连接与隧道 -> 内置 HTTP MCP 服务:
#   Switch 令牌作用域 (Token Scope) to "远程 / 多机 (remote_ai)" and rotate a Bearer token!
#   ("local_mcp" tokens intentionally block proxied/Cloudflare traffic for local-only safety.)

set -euo pipefail

LOCAL_URL="http://127.0.0.1:8090"
CF_TOKEN="${CF_TUNNEL_TOKEN:-}"
SKIP_CHECK="false"

usage() {
  cat <<'EOF'
Usage: expose-cf.sh [options]

Options:
  --url <http://127.0.0.1:8090>   Local Embedded HTTP MCP address (default: http://127.0.0.1:8090)
  --token <CF_TUNNEL_TOKEN>       Use permanent Named Cloudflare Tunnel instead of Quick Tunnel
  --skip-check                    Skip local /healthz preflight check
  -h, --help                      Show this help
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --url) LOCAL_URL="${2:-}"; shift 2 ;;
    --token) CF_TOKEN="${2:-}"; shift 2 ;;
    --skip-check) SKIP_CHECK="true"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done

LOCAL_URL="${LOCAL_URL%/}"

if ! command -v cloudflared >/dev/null 2>&1; then
  echo "ERROR: cloudflared is not installed." >&2
  if [[ "$(uname -s)" == "Darwin" ]]; then
    echo "Install on macOS: brew install cloudflared" >&2
  else
    echo "Install on Linux: https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/" >&2
  fi
  exit 1
fi

if [[ "${SKIP_CHECK}" != "true" ]] && command -v curl >/dev/null 2>&1; then
  if ! curl -fsS --max-time 3 "${LOCAL_URL}/healthz" >/dev/null 2>&1; then
    echo "ERROR: Local CodeBridge HTTP MCP is not responding at ${LOCAL_URL}/healthz" >&2
    echo "Enable 'Embedded HTTP MCP Server' in CodeBridge.app -> Connections & Tunnel first." >&2
    exit 1
  fi
fi

echo "================================================================="
echo " CodeBridge Cloudflare Tunnel Reflector"
echo "================================================================="
echo " Local target : ${LOCAL_URL}"
if [[ -n "${CF_TOKEN}" ]]; then
  echo " Mode         : Permanent Named Tunnel"
  echo " Reminder     : 1) Set Public URL in CodeBridge.app to https://<your-domain>"
  echo "                2) Use a 'remote_ai' Bearer token (NOT local_mcp)"
  echo "                3) Point CF Public Hostname service to ${LOCAL_URL}"
  echo "================================================================="
  TUNNEL_TOKEN="${CF_TOKEN}" exec cloudflared tunnel --no-autoupdate run
else
  echo " Mode         : Cloudflare Quick Tunnel (zero account, temporary HTTPS URL)"
  echo " Host header  : localhost (auto-passes HostAndOriginGuard)"
  echo " Reminder     : Use a 'remote_ai' Bearer token (NOT local_mcp) in Muse/Gemini"
  echo "                MCP endpoint will be: https://<printed-subdomain>.trycloudflare.com/mcp"
  echo "                Legacy SSE endpoint : https://<printed-subdomain>.trycloudflare.com/sse"
  echo "================================================================="
  exec cloudflared tunnel --no-autoupdate --url "${LOCAL_URL}" --http-host-header localhost
fi

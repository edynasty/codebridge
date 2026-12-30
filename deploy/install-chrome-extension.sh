#!/usr/bin/env bash
# CodeBridge Gemini Guardian — One-click Chrome Extension installer / updater / packager
#
# Works both inside a cloned CodeBridge repo and standalone via:
#   curl -fsSL https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.sh | bash
#
# Usage:
#   bash deploy/install-chrome-extension.sh [options]
#
# Options:
#   --dir <path>       Custom install directory (default: macOS ~/Library/Application Support/CodeBridge/extensions/gemini-auto-allow,
#                      Linux ~/.local/share/codebridge/extensions/gemini-auto-allow)
#   --version <tag>    Fetch a specific GitHub release tag (e.g. v0.5.3) or "latest" instead of local source
#   --from-github      Force downloading from GitHub even when inside a local repo
#   --pack [out.zip]   Build a clean distributable .zip archive (default: dist/codebridge-gemini-guardian.zip) without installing
#   --skip-tests       Skip running local node unit tests before installing
#   --no-open          Do not open Finder / file manager after installing
#   --uninstall        Remove the installed extension directory
#   -h, --help         Show this help message

set -euo pipefail

REPO="${CODEBRIDGE_GITHUB_REPO:-edynasty/codebridge}"
EXT_REL_DIR="extensions/gemini-auto-allow"
EXT_NAME="gemini-auto-allow"

OS_NAME="$(uname -s)"
if [[ "${OS_NAME}" == "Darwin" ]]; then
  DEFAULT_INSTALL_DIR="${HOME}/Library/Application Support/CodeBridge/extensions/${EXT_NAME}"
else
  DEFAULT_INSTALL_DIR="${XDG_DATA_HOME:-${HOME}/.local/share}/codebridge/extensions/${EXT_NAME}"
fi

INSTALL_DIR="${CODEBRIDGE_CHROME_EXT_DIR:-${DEFAULT_INSTALL_DIR}}"
REQUESTED_VERSION=""
FORCE_GITHUB=0
PACK_MODE=0
PACK_OUT=""
SKIP_TESTS=0
NO_OPEN=0
UNINSTALL=0

usage() {
  sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//'
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dir)
      [[ $# -ge 2 ]] || { echo "Error: --dir requires a path" >&2; exit 2; }
      INSTALL_DIR="$2"
      shift 2
      ;;
    --version)
      [[ $# -ge 2 ]] || { echo "Error: --version requires a tag (e.g. v0.5.3 or latest)" >&2; exit 2; }
      REQUESTED_VERSION="$2"
      FORCE_GITHUB=1
      shift 2
      ;;
    --from-github)
      FORCE_GITHUB=1
      shift
      ;;
    --pack)
      PACK_MODE=1
      if [[ $# -ge 2 && "$2" != --* ]]; then
        PACK_OUT="$2"
        shift 2
      else
        shift
      fi
      ;;
    --skip-tests)
      SKIP_TESTS=1
      shift
      ;;
    --no-open)
      NO_OPEN=1
      shift
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

log() {
  printf '[codebridge-chrome-ext] %s\n' "$*"
}

die() {
  printf '[codebridge-chrome-ext] ERROR: %s\n' "$*" >&2
  exit 1
}

if [[ "${UNINSTALL}" -eq 1 ]]; then
  if [[ -d "${INSTALL_DIR}" ]]; then
    rm -rf "${INSTALL_DIR}"
    log "已移除扩展目录: ${INSTALL_DIR}"
    log "请同步在 Chrome 的 chrome://extensions/ 中点击该扩展的「移除」按钮。"
  else
    log "目录不存在，无需卸载: ${INSTALL_DIR}"
  fi
  exit 0
fi

# Resolve local repo source if available
LOCAL_SRC=""
if [[ "${FORCE_GITHUB}" -eq 0 ]]; then
  SCRIPT_DIR=""
  if [[ -n "${BASH_SOURCE[0]:-}" && -f "${BASH_SOURCE[0]}" ]]; then
    SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    CANDIDATE_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
    if [[ -f "${CANDIDATE_ROOT}/${EXT_REL_DIR}/manifest.json" ]]; then
      LOCAL_SRC="${CANDIDATE_ROOT}/${EXT_REL_DIR}"
    fi
  fi
  if [[ -z "${LOCAL_SRC}" && -f "${PWD}/${EXT_REL_DIR}/manifest.json" ]]; then
    LOCAL_SRC="${PWD}/${EXT_REL_DIR}"
  fi
fi

WORK_TMP="$(mktemp -d "${TMPDIR:-/tmp}/codebridge-chrome-ext.XXXXXX")"
trap 'rm -rf "${WORK_TMP}"' EXIT

SRC_DIR=""
SRC_LABEL=""

download_from_github() {
  command -v curl >/dev/null 2>&1 || die "缺少 curl，无法从 GitHub 下载扩展"
  local tag="${REQUESTED_VERSION}"
  if [[ -z "${tag}" || "${tag}" == "latest" ]]; then
    local latest_loc
    latest_loc="$(curl -fsSI "https://github.com/${REPO}/releases/latest" 2>/dev/null \
      | awk 'tolower($1)=="location:"{print $2}' | tr -d '\r\n' | head -n 1 || true)"
    if [[ "${latest_loc}" == *"/releases/tag/"* ]]; then
      tag="${latest_loc##*/releases/tag/}"
      tag="${tag%%[?#]*}"
    fi
  fi

  # 1) Try pre-packaged release zip first
  if [[ -n "${tag}" ]]; then
    local zip_url="https://github.com/${REPO}/releases/download/${tag}/codebridge-gemini-guardian_${tag}.zip"
    if curl -fsSL "${zip_url}" -o "${WORK_TMP}/ext.zip" 2>/dev/null; then
      command -v unzip >/dev/null 2>&1 || die "缺少 unzip，请先安装 unzip"
      mkdir -p "${WORK_TMP}/extracted"
      unzip -q "${WORK_TMP}/ext.zip" -d "${WORK_TMP}/extracted"
      if [[ -f "${WORK_TMP}/extracted/manifest.json" ]]; then
        SRC_DIR="${WORK_TMP}/extracted"
      elif [[ -f "${WORK_TMP}/extracted/${EXT_NAME}/manifest.json" ]]; then
        SRC_DIR="${WORK_TMP}/extracted/${EXT_NAME}"
      fi
      if [[ -n "${SRC_DIR}" ]]; then
        SRC_LABEL="GitHub Release ${tag}"
        return 0
      fi
    fi
  fi

  # 2) Fallback: fetch repo archive from main (or requested ref) and extract extensions/gemini-auto-allow
  local ref="main"
  if [[ -n "${REQUESTED_VERSION}" && "${REQUESTED_VERSION}" != "latest" ]]; then
    ref="${REQUESTED_VERSION}"
  fi
  local tar_url="https://codeload.github.com/${REPO}/tar.gz/${ref}"
  log "从 GitHub (${ref}) 拉取扩展源码..."
  curl -fsSL "${tar_url}" -o "${WORK_TMP}/repo.tar.gz" || die "下载失败: ${tar_url}"
  mkdir -p "${WORK_TMP}/repo"
  tar -xzf "${WORK_TMP}/repo.tar.gz" -C "${WORK_TMP}/repo" --strip-components=1
  [[ -f "${WORK_TMP}/repo/${EXT_REL_DIR}/manifest.json" ]] || die "下载的仓库中未找到 ${EXT_REL_DIR}/manifest.json"
  SRC_DIR="${WORK_TMP}/repo/${EXT_REL_DIR}"
  SRC_LABEL="GitHub (${ref})"
}

if [[ -n "${LOCAL_SRC}" ]]; then
  SRC_DIR="${LOCAL_SRC}"
  SRC_LABEL="本地仓库 (${LOCAL_SRC})"
else
  download_from_github
fi

# Validate manifest & required files
[[ -f "${SRC_DIR}/manifest.json" ]] || die "缺少 manifest.json: ${SRC_DIR}"
for required in \
  "background/service-worker.js" \
  "content/guardian.js" \
  "popup/popup.html" \
  "popup/popup.css" \
  "popup/popup.js" \
  "shared/config.js" \
  "shared/matcher.js" \
  "icons/icon-16.png" \
  "icons/icon-48.png" \
  "icons/icon-128.png"; do
  [[ -f "${SRC_DIR}/${required}" ]] || die "扩展缺少必要文件: ${required}"
done

# Run unit tests when available locally
if [[ "${SKIP_TESTS}" -eq 0 && -f "${SRC_DIR}/tests/matcher.test.mjs" ]] && command -v node >/dev/null 2>&1; then
  log "运行扩展自动化校验 (node --test)..."
  node --test "${SRC_DIR}/tests/matcher.test.mjs"
fi

# Stage a clean runtime-only copy (exclude tests/ and macOS metadata)
STAGE_DIR="${WORK_TMP}/stage/${EXT_NAME}"
mkdir -p "${STAGE_DIR}"
(
  cd "${SRC_DIR}"
  tar -cf - \
    --exclude='tests' \
    --exclude='*.go' \
    --exclude='.DS_Store' \
    --exclude='._*' \
    . | tar -xf - -C "${STAGE_DIR}"
)

EXT_VERSION="$(sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "${STAGE_DIR}/manifest.json" | head -n 1)"
EXT_VERSION="${EXT_VERSION:-0.1.0}"

# Pack-only mode
if [[ "${PACK_MODE}" -eq 1 ]]; then
  command -v zip >/dev/null 2>&1 || die "打包需要 zip 命令"
  if [[ -z "${PACK_OUT}" ]]; then
    PACK_OUT="${PWD}/dist/codebridge-gemini-guardian_${EXT_VERSION}.zip"
  fi
  mkdir -p "$(dirname "${PACK_OUT}")"
  PACK_OUT="$(cd "$(dirname "${PACK_OUT}")" && pwd)/$(basename "${PACK_OUT}")"
  rm -f "${PACK_OUT}"
  (
    cd "${WORK_TMP}/stage"
    zip -q -r "${PACK_OUT}" "${EXT_NAME}"
  )
  log "已打包扩展归档: ${PACK_OUT}"
  ls -lh "${PACK_OUT}"
  exit 0
fi

# Atomic install / upgrade into permanent directory (preserves Chrome extension ID on reload)
mkdir -p "$(dirname "${INSTALL_DIR}")"
TMP_TARGET="${INSTALL_DIR}.tmp.$$"
rm -rf "${TMP_TARGET}"
cp -R "${STAGE_DIR}" "${TMP_TARGET}"
if [[ -d "${INSTALL_DIR}" ]]; then
  BACKUP_TARGET="${INSTALL_DIR}.bak.$$"
  rm -rf "${BACKUP_TARGET}"
  mv "${INSTALL_DIR}" "${BACKUP_TARGET}"
  mv "${TMP_TARGET}" "${INSTALL_DIR}"
  rm -rf "${BACKUP_TARGET}"
else
  mv "${TMP_TARGET}" "${INSTALL_DIR}"
fi

# Copy path to clipboard (best-effort)
COPIED=0
if command -v pbcopy >/dev/null 2>&1; then
  printf '%s' "${INSTALL_DIR}" | pbcopy && COPIED=1 || true
elif command -v wl-copy >/dev/null 2>&1; then
  printf '%s' "${INSTALL_DIR}" | wl-copy && COPIED=1 || true
elif command -v xclip >/dev/null 2>&1; then
  printf '%s' "${INSTALL_DIR}" | xclip -selection clipboard && COPIED=1 || true
elif command -v xsel >/dev/null 2>&1; then
  printf '%s' "${INSTALL_DIR}" | xsel --clipboard --input && COPIED=1 || true
fi

# Detect whether Chrome already has this unpacked path registered (read-only check)
ALREADY_LOADED=0
if [[ "${OS_NAME}" == "Darwin" ]]; then
  CHROME_BASE="${HOME}/Library/Application Support/Google/Chrome"
else
  CHROME_BASE="${HOME}/.config/google-chrome"
fi
if [[ -d "${CHROME_BASE}" ]] && grep -qsF "${INSTALL_DIR}" "${CHROME_BASE}"/*/Preferences 2>/dev/null; then
  ALREADY_LOADED=1
fi

log "部署成功! 版本: v${EXT_VERSION} | 来源: ${SRC_LABEL}"
log "固定安装目录: ${INSTALL_DIR}"
if [[ "${COPIED}" -eq 1 ]]; then
  log "已将安装目录路径复制到剪贴板。"
fi

echo ""
if [[ "${ALREADY_LOADED}" -eq 1 ]]; then
  echo "检测到 Chrome 已加载过该目录（热更新模式）："
  echo "  1. 打开 chrome://extensions/"
  echo "  2. 点击「CodeBridge Gemini Guardian」卡片上的刷新图标即可生效（原有设置和记录全部保留）。"
else
  echo "首次加载到 Chrome（只需 2 步，后续升级直接重跑本脚本即可）："
  echo "  1. 在 Chrome 地址栏打开: chrome://extensions/ 并开启右上角「开发者模式」"
  echo "  2. 点击左上角「加载已解压的扩展程序」，按 Cmd+Shift+G（或直接粘贴路径）选择："
  echo "     ${INSTALL_DIR}"
fi
echo ""

if [[ "${NO_OPEN}" -eq 0 ]]; then
  if [[ "${OS_NAME}" == "Darwin" ]]; then
    open "${INSTALL_DIR}" >/dev/null 2>&1 || true
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "${INSTALL_DIR}" >/dev/null 2>&1 || true
  fi
fi

#!/usr/bin/env bash
# Validate the checked-in V2 source package or an actual built ZIP. Static
# checks cover manifests, identity, Skills and client policy; live OAuth and
# tools/list checks run only when an administrator password is supplied.
#
# Usage: bash scripts/verify-plugin.sh [PLUGIN_ZIP] [MCP_BASE_URL] [ADMIN_PASSWORD]
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PACKAGE_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
TMP_DIR=""
if [[ "${1:-}" == *.zip ]]; then
  ZIP_PATH="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT
  /usr/bin/unzip -q "$ZIP_PATH" -d "$TMP_DIR"
  PACKAGE_DIR="$TMP_DIR"
  shift
fi
cd "$PACKAGE_DIR"

MCP_BASE="${1:-https://cb.edynasty.asia}"
PW="${2:-${CODEBRIDGE_AS_ADMIN_PASSWORD:-}}"
PASS=0; FAIL=0
ok()   { PASS=$((PASS+1)); echo "PASS: $1"; }
bad()  { FAIL=$((FAIL+1)); echo "FAIL: $1"; }

# ── Plugin manifests ───────────────────────────────────────────────────────
for f in plugin.json mcp.json .mcp.json .app.json .codex-plugin/plugin.json; do
  [ -f "$f" ] && python3 -c "import json; json.load(open('$f'))" 2>/dev/null && ok "$f valid JSON" || bad "$f missing or invalid"
done

# Portable: streamable-http. Codex: http.
python3 -c "
import json
t = json.load(open('mcp.json'))['mcpServers']['codebridge']['type']
assert t == 'streamable-http', t" && ok "mcp.json transport = streamable-http (Agent Plugins spec)" || bad "mcp.json wrong transport"
python3 -c "
import json
t = json.load(open('.mcp.json'))['mcpServers']['codebridge']['type']
assert t == 'http', t" && ok ".mcp.json transport = http (Codex spec)" || bad ".mcp.json wrong transport"

# App binding must reference a real connector id (no placeholder).
python3 -c "
import json
name = json.load(open('plugin.json'))['name']
d = json.load(open('.app.json'))['apps'][name]
assert d['id'].startswith('connector_') or d['id'].startswith('asdk_app_'), 'placeholder id: ' + d['id']" \
  && ok ".app.json real connector id" || bad ".app.json id is a placeholder (register the connector in ChatGPT first)"

# Optional app binding allows the bundled Skills to remain useful without a live connector; MCP actions still require it.
python3 -c "
import json
d=json.load(open('.app.json'))['apps'][json.load(open('plugin.json'))['name']]
assert d.get('required') is False, d" && ok ".app.json app binding is optional" || bad ".app.json must preserve required=false"

# Setup is discoverable, and this remote-MCP plugin must not be marked desktop-only.
python3 -c "
import json, os
for f in ('plugin.json','.codex-plugin/plugin.json'):
 d=json.load(open(f)); ext=d.get('extensions',{}).get('com.openai',{})
 assert ext.get('onboardingSkill') == './skills/codebridge-setup/SKILL.md', (f,ext)
 assert ext.get('requires_local_executor', d.get('requires_local_executor')) is not True, f
assert os.path.isfile('skills/codebridge-setup/SKILL.md')" && ok "onboarding Skill wired; no desktop-only executor flag" || bad "onboarding or cross-surface metadata invalid"

# Plugin identity must match the existing app-backed plugin.
python3 -c "
import json
expected='dev-6acecc3b5d488191912cbdf8414eacf2'
assert json.load(open('plugin.json'))['name'] == expected
assert json.load(open('.codex-plugin/plugin.json'))['name'] == expected
assert expected in json.load(open('.app.json'))['apps']" \
  && ok "existing plugin identity = dev-6acecc3b5d488191912cbdf8414eacf2" || bad "plugin identity mismatch"

# Codex overlay must bind apps + skills + mcpServers.
python3 -c "
import json
d = json.load(open('.codex-plugin/plugin.json'))
assert d['apps'] == './.app.json'
assert d['skills'] == './skills/'
assert d['mcpServers'] == './.mcp.json'" && ok ".codex-plugin bindings (apps/skills/mcpServers)" || bad ".codex-plugin bindings incomplete"

# Exactly the seven V2 Skills must exist and carry matching interface metadata.
EXPECTED_SKILLS="codebridge-agent codebridge-browser codebridge-code codebridge-desktop codebridge-messaging codebridge-projects codebridge-setup"
ACTUAL_SKILLS="$(find skills -mindepth 1 -maxdepth 1 -type d -exec basename {} \; | sort | tr '\n' ' ' | sed 's/ $//')"
[ "$ACTUAL_SKILLS" = "$EXPECTED_SKILLS" ] && ok "exact V2 Skill set" || bad "V2 Skill set mismatch: $ACTUAL_SKILLS"
for required in $EXPECTED_SKILLS; do
  s="skills/$required/SKILL.md"
  meta="skills/$required/agents/openai.yaml"
  [ -f "$s" ] && head -1 "$s" | grep -q '^---$' && grep -q "^name: $required$" "$s" \
    && [ -f "$meta" ] && grep -q '^interface:' "$meta" && grep -q '^  display_name:' "$meta" && grep -q '^  short_description:' "$meta" \
    && ok "required Skill + interface metadata: $required" || bad "required Skill/metadata missing or invalid: $required"
done

# The two manifests must agree on the version (no hardcoded expectation, so a
# release bump cannot leave the verifier behind).
PLUGIN_VERSION="$(python3 -c "
import json
v = {f: json.load(open(f))['version'] for f in ('plugin.json', '.codex-plugin/plugin.json')}
assert v['plugin.json'] == v['.codex-plugin/plugin.json'], v
print(v['plugin.json'])" 2>/dev/null || true)"
[ -n "$PLUGIN_VERSION" ] && ok "plugin version consistent ($PLUGIN_VERSION)" || bad "plugin.json/.codex-plugin version mismatch"

# ── Live MCP verification ──────────────────────────────────────────────────
if [ -z "$PW" ]; then
  echo "SKIP: live MCP verification (set ADMIN_PASSWORD or CODEBRIDGE_AS_ADMIN_PASSWORD)"
else
  V=$(python3 -c "import secrets; print(secrets.token_urlsafe(48))")
  C=$(python3 -c "import hashlib,base64; v='$V'.encode(); print(base64.urlsafe_b64encode(hashlib.sha256(v).digest()).rstrip(b'=').decode())")
  CID=$(curl -sf --max-time 20 -X POST "$MCP_BASE/register" -H 'Content-Type: application/json' \
    -d '{"redirect_uris":["http://127.0.0.1:57917/callback"]}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["client_id"])') \
    && ok "DCR registration" || bad "DCR registration"
  R=$(curl -s -o /dev/null -w '%{redirect_url}' --max-time 40 -X POST "$MCP_BASE/authorize" \
    --data-urlencode "client_id=$CID" --data-urlencode "redirect_uri=http://127.0.0.1:57917/callback" \
    --data-urlencode "code_challenge=$C" --data-urlencode "code_challenge_method=S256" \
    --data-urlencode "resource=$MCP_BASE" --data-urlencode "scope=codebridge.read" \
    --data-urlencode "username=admin" --data-urlencode "password=$PW")
  CODE=$(python3 -c "from urllib.parse import urlparse,parse_qs; print(parse_qs(urlparse('$R').query).get('code',[''])[0])")
  [ -n "$CODE" ] && ok "authorization code issued" || bad "authorization code"
  AT=$(curl -sf --max-time 30 -X POST "$MCP_BASE/token" --data-urlencode "grant_type=authorization_code" \
    --data-urlencode "code=$CODE" --data-urlencode "client_id=$CID" \
    --data-urlencode "redirect_uri=http://127.0.0.1:57917/callback" \
    --data-urlencode "code_verifier=$V" | python3 -c 'import json,sys; print(json.load(sys.stdin)["access_token"])') \
    && ok "PKCE token exchange" || bad "PKCE token exchange"

  INIT=$(curl -sf --max-time 30 -X POST "$MCP_BASE/mcp" -H "Authorization: Bearer $AT" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"verify-plugin\",\"version\":\"$PLUGIN_VERSION\"}}}")
  echo "$INIT" | grep -q serverInfo && ok "MCP initialize" || bad "MCP initialize"

  TOOLS=$(curl -sf --max-time 30 -X POST "$MCP_BASE/mcp" -H "Authorization: Bearer $AT" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}')
  TOOLS_JSON="$TOOLS" python3 - <<'PY' && ok "V2 tool names, required inputs, and callback visibility" || bad "V2 tools/list contract mismatch"
import json, os
raw = os.environ["TOOLS_JSON"]
payload = json.loads(raw.split("data:", 1)[-1].strip()) if "data:" in raw else json.loads(raw)
tools = {tool["name"]: tool for tool in payload["result"]["tools"]}
required = {
    "health": [], "ping": [], "project_list": [],
    "project_get": ["project_id"], "project_add": ["root"],
    "project_rename": ["project_id"], "project_remove": ["project_id"],
    "session_open": ["project_id"], "session_list": [], "session_archive": ["session_id"],
    "browser_start": ["session_id"],
    "browser_navigate": ["browser_session_id", "session_id", "url"],
    "browser_observe": ["browser_session_id", "session_id", "page_id"],
    "browser_act": ["browser_session_id", "session_id", "page_id", "observation_id", "actions"],
    "browser_status": ["browser_session_id", "session_id"],
    "browser_stop": ["browser_session_id", "session_id"],
    "computer_displays": [],
    "computer_start": ["session_id", "target_display_id", "input", "idempotency_key"],
    "computer_observe": ["computer_session_id"],
    "computer_action": ["computer_session_id", "frame_id", "actions"],
    "computer_status": ["computer_session_id"],
    "computer_stop": ["computer_session_id", "idempotency_key"],
    "preview_view": ["computer_session_id"],
    "ls": ["path"], "find": ["pattern", "path"], "grep": ["pattern", "path"],
    "read": ["path"], "write": ["path", "content"], "edit": ["path", "edits"],
    "bash": ["command", "cwd"],
    "read_batch": ["items"], "quick_outline": ["paths"], "batch_search": ["queries"],
    "apply_edits": ["edits"], "run_checks": ["commands"],
    "message_post": ["summary"], "message_get": [],
}
for name, want in required.items():
    assert name in tools, f"missing tool {name}"
    got = tools[name].get("inputSchema", {}).get("required", [])
    assert got == want, f"{name} required={got}, want {want}"
for disabled in ("agent_start", "agent_status", "agent_result", "agent_cancel", "runs_list", "events_wait"):
    assert disabled not in tools, f"local agent tool {disabled} should be disabled by default"
for local_only in ("message_dispatch", "message_list", "message_wait", "message_subscriptions"):
    assert local_only not in tools, f"local-only messaging tool {local_only} must not be exposed remotely"
for name in ("approval_decide", "approvals_pending", "preview_handoff", "preview_signal", "preview_status", "preview_stop"):
    assert tools[name].get("_meta", {}).get("ui", {}).get("visibility") == ["app"], f"{name} must remain app-only"
assert tools["preview_view"].get("_meta", {}).get("ui", {}).get("visibility") == ["model", "app"]
PY
fi

echo
echo "== $PASS passed, $FAIL failed =="
[ "$FAIL" -eq 0 ]

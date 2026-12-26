(() => {
  const token = document.querySelector('meta[name="codebridge-token"]')?.content || "";
  const appVersion = document.querySelector('meta[name="codebridge-version"]')?.content || "";

  const I18N = {
    zh: {
      "nav.workspace": "工作区",
      "nav.overview": "总览",
      "nav.activity": "会话日志",
      "nav.messages": "消息通道",
      "nav.projects": "项目",
      "nav.system": "系统",
      "nav.permissions": "权限与安全",
      "nav.connections": "连接与隧道",
      "common.refresh": "刷新",
      "common.all": "全部",
      "common.copy": "复制",
      "common.copied": "已复制",
      "daemon.start": "启动服务",
      "daemon.stop": "停止服务",
      "daemon.restart": "重启服务",
      "daemon.running": "后台服务运行中",
      "daemon.stopped": "后台服务未连接",
      "overview.title": "总览",
      "overview.subtitle": "Windows 本机宿主服务、隧道连接与实时 MCP 调用概览。",
      "overview.host_status": "本机运行状态",
      "overview.quick_actions": "快捷入口",
      "overview.qa_messages": "收发并管理 ChatGPT / Dot 双向频道消息",
      "overview.qa_permissions": "管理本机文件与 Shell 执行授权",
      "overview.qa_projects": "注册并管理本机 Windows 工作目录",
      "overview.qa_connections": "配置远程隧道并复制 mcp-stdio 配置",
      "overview.recent_calls": "最近 MCP 调用",
      "overview.view_all": "查看全部 →",
      "activity.title": "会话日志",
      "activity.live": "实时刷新",
      "activity.all_principals": "全部端点",
      "messages.channels": "消息频道",
      "messages.sent": "已发送",
      "messages.received": "已收到",
      "messages.clear": "清空频道",
      "messages.send": "发送",
      "messages.empty": "当前频道暂无消息",
      "projects.title": "项目",
      "projects.subtitle": "已注册的本地项目目录，可用于项目级文件与操作隔离。",
      "projects.add_title": "注册本地目录",
      "projects.writable": "允许写入",
      "projects.add": "注册项目",
      "projects.empty": "尚未注册项目，可在上方输入目录路径添加。",
      "permissions.title": "权限与安全",
      "permissions.subtitle": "显式授权的本机文件与 Shell 执行边界，随时可一键撤销。",
      "permissions.files_title": "本机文件访问 (Native Files)",
      "permissions.roots_label": "授权目录路径（每行一个绝对路径，或填写 / 授权全主机）",
      "permissions.roots_required": "请至少填写一个目录路径（例如 C:\\Users\\you\\Projects 或 /）。",
      "permissions.grant_files": "授予文件访问",
      "permissions.shell_title": "本机 Shell 执行 (bash / run_checks)",
      "permissions.shell_desc": "通过 Git Bash 或 PowerShell 在 Windows Job Object 隔离中执行非交互命令，超时或取消自动回收整个子进程树。",
      "permissions.platform_note_title": "Windows 平台能力范围",
      "permissions.platform_note": "本机文件读写与批量搜索、Shell 执行、隧道守护及双向 Host Messages 在 Windows 上完整原生运行。依赖 macOS TCC 与钥匙串的桌面视觉控制及专用浏览器委托保持仅 macOS 可用（在 Windows 上默认 fail-closed）。",
      "connections.title": "连接与隧道",
      "connections.subtitle": "管理本地 codebridged.exe 守护进程、内置 HTTP MCP、通用多机 Hub、OpenAI 隧道及本地 stdio 接入。",
      "connections.tab.http": "内置 HTTP MCP",
      "connections.tab.hub": "多机 Hub",
      "connections.tab.tunnel": "OpenAI 隧道",
      "connections.tab.local": "本地配置与日志",
      "connections.embedded_title": "内置 HTTP MCP 服务",
      "connections.embedded_desc": "提供带鉴权的 Streamable HTTP (/mcp) 与 Legacy SSE (/sse) 通用协议入口，支持 Muse、Gemini、Claude、Cursor 与 Antigravity。默认关闭。",
      "connections.embedded_enable": "启用内置 HTTP MCP 服务",
      "connections.embedded_peers": "允许其他 PC 通过 /hub/v1/connect 接入（自带 Hub 模式）",
      "connections.scope_local": "仅本机 (local_mcp)",
      "connections.scope_remote": "远程 / 多机 (remote_ai)",
      "connections.rotate_token": "生成 / 轮换令牌",
      "connections.save_embedded": "应用内置 HTTP 配置",
      "connections.one_time_token": "Bearer 令牌（仅显示一次，请立即复制）",
      "connections.http_json": "HTTP MCP 客户端配置",
      "connections.hub_title": "通用远程 MCP Hub（多机管理）",
      "connections.hub_desc": "通过出站 WebSocket 将本机接入独立部署的 codebridge-hub 或其他电脑的内置 Hub。",
      "connections.hub_pair": "配对并连接",
      "connections.hub_disconnect": "断开连接",
      "connections.tunnel_title": "OpenAI 远端隧道",
      "connections.save_tunnel": "保存并切换隧道",
      "connections.local_mcp": "本地 MCP 客户端配置",
      "connections.local_mcp_desc": "在 Windows 的 Muse、Gemini、Claude Desktop、Cursor、Codex 或 Antigravity 中使用以下 stdio 配置：",
      "connections.logs_title": "守护进程日志",
      "settings.title": "设置",
      "settings.language": "界面语言",
      "settings.language_desc": "立即切换中文或英文界面。",
      "settings.theme": "外观主题",
      "settings.theme_desc": "跟随系统、深色或浅色桌面主题。",
      "settings.system": "跟随系统",
      "settings.dark": "深色",
      "settings.light": "浅色",
      "settings.autostart": "开机自动启动",
      "settings.autostart_desc": "写入当前用户的 Windows 启动项 (HKCU\\...\\Run)。",
      "settings.open_data": "打开数据目录",
      "settings.open_logs": "打开日志目录",
      "sidebar.toggle": "切换侧边栏",
      "palette.trigger": "快速跳转…",
      "palette.title": "快速跳转与命令",
      "palette.placeholder": "搜索页面、通道、项目或操作…",
      "palette.empty": "没有匹配的命令",
      "palette.cat.nav": "导航",
      "palette.cat.channels": "连接通道",
      "palette.cat.projects": "项目",
      "palette.cat.actions": "操作",
      "palette.action.refresh": "刷新当前视图",
      "palette.action.settings": "打开设置",
      "palette.action.sidebar": "折叠或展开侧边栏",
      "palette.action.theme": "切换深浅外观",
      "palette.action.restart": "重启后台服务",
      "channel.running": "运行中",
      "channel.connected": "已连接",
      "channel.stopped": "未启用",
      "channel.not_configured": "未配置",
      "channel.error": "异常",
      "channel.click_configure": "点击配置",
    },
    en: {
      "nav.workspace": "Workspace",
      "nav.overview": "Overview",
      "nav.activity": "Activity",
      "nav.messages": "Messages",
      "nav.projects": "Projects",
      "nav.system": "System",
      "nav.permissions": "Permissions",
      "nav.connections": "Connections & Tunnel",
      "common.refresh": "Refresh",
      "common.all": "All",
      "common.copy": "Copy",
      "common.copied": "Copied",
      "daemon.start": "Start",
      "daemon.stop": "Stop",
      "daemon.restart": "Restart Daemon",
      "daemon.running": "Daemon Running",
      "daemon.stopped": "Daemon Offline",
      "overview.title": "Overview",
      "overview.subtitle": "Local Windows host authority, tunnel link, and real-time MCP activity.",
      "overview.host_status": "Host Status",
      "overview.quick_actions": "Quick Actions",
      "overview.qa_messages": "Send & inspect bidirectional host channel messages",
      "overview.qa_permissions": "Manage Native Files & Shell grants",
      "overview.qa_projects": "Register local Windows folders",
      "overview.qa_connections": "Configure tunnel & copy mcp-stdio config",
      "overview.recent_calls": "Recent MCP Tool Calls",
      "overview.view_all": "View all →",
      "activity.title": "Activity",
      "activity.live": "Live",
      "activity.all_principals": "All Endpoints",
      "messages.channels": "Channels",
      "messages.sent": "Sent",
      "messages.received": "Received",
      "messages.clear": "Clear",
      "messages.send": "Send",
      "messages.empty": "No messages in this channel yet.",
      "projects.title": "Projects",
      "projects.subtitle": "Registered local folders authorized for project-scoped operations.",
      "projects.add_title": "Register Project Folder",
      "projects.writable": "Writable",
      "projects.add": "Register",
      "projects.empty": "No projects registered yet. Enter a folder path above to add one.",
      "permissions.title": "Permissions & Security",
      "permissions.subtitle": "Explicit owner-approved Native Files and Shell Execution grants.",
      "permissions.files_title": "Native Files Access",
      "permissions.roots_label": "Authorized Folder Paths (one per line, or / for full host)",
      "permissions.roots_required": "Enter at least one folder path (e.g. C:\\Users\\you\\Projects or /).",
      "permissions.grant_files": "Grant Native Files",
      "permissions.shell_title": "Shell Execution (bash / run_checks)",
      "permissions.shell_desc": "Executes non-interactive commands via Git Bash or PowerShell inside a Windows Job Object with automatic process-tree cleanup.",
      "permissions.platform_note_title": "Windows Capability Scope",
      "permissions.platform_note": "Native Files, fast batch tools, Shell Execution, Tunnel supervision, and bidirectional Host Messages run natively on Windows. macOS TCC Computer Control and Keychain Browser Delegation remain macOS-only and fail closed on Windows.",
      "connections.title": "Connections & Tunnel",
      "connections.subtitle": "Manage codebridged.exe, Embedded HTTP MCP, Universal Multi-PC Hub, OpenAI Tunnel, and local stdio clients.",
      "connections.tab.http": "Embedded HTTP",
      "connections.tab.hub": "Multi-PC Hub",
      "connections.tab.tunnel": "OpenAI Tunnel",
      "connections.tab.local": "Local & Logs",
      "connections.embedded_title": "Embedded HTTP MCP Server",
      "connections.embedded_desc": "Authenticated Streamable HTTP (/mcp) & Legacy SSE (/sse) for Muse, Gemini, Claude, Cursor, and Antigravity. Disabled by default.",
      "connections.embedded_enable": "Enable Embedded HTTP MCP Server",
      "connections.embedded_peers": "Accept Peer PCs over /hub/v1/connect (Embedded Hub)",
      "connections.scope_local": "Local Machine (local_mcp)",
      "connections.scope_remote": "Remote / Multi-PC (remote_ai)",
      "connections.rotate_token": "Rotate Bearer Token",
      "connections.save_embedded": "Apply Embedded Hub",
      "connections.one_time_token": "Bearer Token (shown once — copy now)",
      "connections.http_json": "HTTP MCP Client Config",
      "connections.hub_title": "Universal Remote MCP Hub (Multi-PC)",
      "connections.hub_desc": "Pair this PC via outbound WebSocket to a Split codebridge-hub or another PC's Embedded Hub.",
      "connections.hub_pair": "Pair & Connect",
      "connections.hub_disconnect": "Disconnect",
      "connections.tunnel_title": "OpenAI Remote Tunnel",
      "connections.save_tunnel": "Save & Apply Tunnel",
      "connections.local_mcp": "Local MCP Client Config",
      "connections.local_mcp_desc": "Use this stdio entry in Muse, Gemini, Claude Desktop, Cursor, Codex, or Antigravity on Windows:",
      "connections.logs_title": "Daemon Logs",
      "settings.title": "Settings",
      "settings.language": "Language",
      "settings.language_desc": "Switch interface language immediately.",
      "settings.theme": "Appearance",
      "settings.theme_desc": "Follow system, Dark, or Light desktop theme.",
      "settings.system": "System",
      "settings.dark": "Dark",
      "settings.light": "Light",
      "settings.autostart": "Launch at Windows Sign-in",
      "settings.autostart_desc": "Registers CodeBridge under HKCU\\...\\Run.",
      "settings.open_data": "Open Data Folder",
      "settings.open_logs": "Open Logs Folder",
      "sidebar.toggle": "Toggle Sidebar",
      "palette.trigger": "Quick Jump…",
      "palette.title": "Quick Jump & Commands",
      "palette.placeholder": "Jump to section, channel, project, or action…",
      "palette.empty": "No matching commands",
      "palette.cat.nav": "Navigate",
      "palette.cat.channels": "Channels",
      "palette.cat.projects": "Projects",
      "palette.cat.actions": "Actions",
      "palette.action.refresh": "Refresh current view",
      "palette.action.settings": "Open Settings",
      "palette.action.sidebar": "Toggle sidebar",
      "palette.action.theme": "Cycle theme appearance",
      "palette.action.restart": "Restart daemon",
      "channel.running": "Running",
      "channel.connected": "Connected",
      "channel.stopped": "Stopped",
      "channel.not_configured": "Not configured",
      "channel.error": "Error",
      "channel.click_configure": "Click to configure",
    },
  };

  let savedSidebarCollapsed = false;
  try { savedSidebarCollapsed = localStorage.getItem("cb_sidebar_collapsed") === "1"; } catch {}

  let state = {
    lang: localStorage.getItem("cb_lang") || ((navigator.language || "").startsWith("zh") ? "zh" : "en"),
    theme: localStorage.getItem("cb_theme") || "system",
    tab: "overview",
    connTab: "http",
    sidebarCollapsed: savedSidebarCollapsed,
    overview: null,
    projects: [],
    selectedChannel: "",
    customChannels: JSON.parse(localStorage.getItem("cb_channels") || '["default","core","cognitive"]'),
    msgDir: "",
    expandedMessages: new Set(),
    selectedCallID: "",
    isComposing: false,
    lastMsgSignature: "",
    lastActivitySignature: "",
    latestEmbeddedToken: "",
    embeddedStatus: null,
    principals: [],
    selectedPrincipalKey: "remote_ai|",
    paletteItems: [],
    paletteIndex: 0,
  };

  const t = (k) => (I18N[state.lang] && I18N[state.lang][k]) || I18N.en[k] || k;
  const $ = (id) => document.getElementById(id);
  const colorSchemeMQ = window.matchMedia ? window.matchMedia("(prefers-color-scheme: light)") : null;

  function esc(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }

  function fmtTok(n) {
    n = Number(n || 0);
    if (n >= 1e6) return `~${(n / 1e6).toFixed(2)}M tok`;
    if (n >= 1e3) return `~${(n / 1e3).toFixed(1)}K tok`;
    return `~${n} tok`;
  }

  function fmtTime(iso) {
    if (!iso) return "";
    const d = new Date(iso);
    if (isNaN(d.getTime())) return iso;
    return d.toLocaleTimeString([], { hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }

  function showToast(msg) {
    const el = $("toast");
    el.textContent = msg;
    el.classList.remove("hidden");
    clearTimeout(showToast._t);
    showToast._t = setTimeout(() => el.classList.add("hidden"), 2800);
  }

  function confirmCopyInPlace(btn, label) {
    if (!btn) return;
    if (!btn.dataset.origLabel) btn.dataset.origLabel = btn.textContent;
    btn.textContent = `${label || t("common.copied")} ✓`;
    clearTimeout(btn._copyTimer);
    btn._copyTimer = setTimeout(() => {
      btn.textContent = btn.dataset.origLabel || t("common.copy");
    }, 1600);
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ "X-CodeBridge-Token": token }, opts.headers || {});
    if (opts.body && typeof opts.body !== "string") {
      headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(opts.body);
    }
    const res = await fetch(path, { ...opts, headers });
    const text = await res.text();
    let data = {};
    try { data = text ? JSON.parse(text) : {}; } catch { data = { raw: text }; }
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  function resolveEffectiveTheme(mode) {
    if (mode === "light" || mode === "dark") return mode;
    return colorSchemeMQ && colorSchemeMQ.matches ? "light" : "dark";
  }

  function applyTheme(mode, suppressTransitions = false) {
    const root = document.documentElement;
    if (suppressTransitions) {
      root.setAttribute("data-theme-switching", "");
      void root.offsetHeight;
    }
    const meta = document.querySelector('meta[name="color-scheme"]');
    if (meta) {
      meta.setAttribute("content", mode === "system" ? "light dark" : mode);
    }
    root.dataset.theme = resolveEffectiveTheme(mode);
    if (suppressTransitions) {
      requestAnimationFrame(() => root.removeAttribute("data-theme-switching"));
    }
  }

  function setSidebarCollapsed(collapsed) {
    state.sidebarCollapsed = Boolean(collapsed);
    $("sidebar").classList.toggle("collapsed", state.sidebarCollapsed);
    $("btn-toggle-sidebar").setAttribute("aria-expanded", String(!state.sidebarCollapsed));
    try { localStorage.setItem("cb_sidebar_collapsed", state.sidebarCollapsed ? "1" : "0"); } catch {}
  }

  function applyI18nAndTheme(suppressTransitions = false) {
    applyTheme(state.theme, suppressTransitions);
    document.documentElement.lang = state.lang === "zh" ? "zh-CN" : "en";
    document.querySelectorAll("[data-i18n]").forEach((el) => {
      el.textContent = t(el.dataset.i18n);
    });
    $("set-lang").value = state.lang;
    $("set-theme").value = state.theme;
    $("btn-toggle-sidebar").title = t("sidebar.toggle");
    $("btn-toggle-sidebar").setAttribute("aria-label", t("sidebar.toggle"));
    $("cmd-palette-input").placeholder = t("palette.placeholder");
    if (appVersion) $("brand-version").textContent = appVersion;
    setSidebarCollapsed(state.sidebarCollapsed);
  }

  function switchTab(tab) {
    state.tab = tab;
    document.querySelectorAll(".nav-item").forEach((b) => b.classList.toggle("active", b.dataset.tab === tab));
    document.querySelectorAll(".view").forEach((v) => v.classList.toggle("active", v.id === `view-${tab}`));
    refreshCurrentTab(true);
  }

  function switchConnectionsTab(tab) {
    state.connTab = tab;
    document.querySelectorAll("#conn-tabs .seg-tab").forEach((btn) => {
      const active = btn.dataset.connTab === tab;
      btn.classList.toggle("active", active);
      btn.setAttribute("aria-selected", String(active));
      btn.setAttribute("tabindex", active ? "0" : "-1");
    });
    document.querySelectorAll(".conn-panel").forEach((panel) => {
      const active = panel.dataset.connPanel === tab;
      panel.classList.toggle("active", active);
      panel.hidden = !active;
    });
  }

  function setDotClass(id, cls) {
    const el = $(id);
    if (el) el.className = "tab-dot" + (cls ? ` ${cls}` : "");
  }

  function formatChannelState(raw) {
    if (raw === "running") return t("channel.running");
    if (raw === "connected") return t("channel.connected");
    if (raw === "not_configured" || !raw) return t("channel.not_configured");
    if (raw === "stopped") return t("channel.stopped");
    if (raw === "error" || raw === "failed") return t("channel.error");
    return raw;
  }

  function renderOverviewChannels(ov) {
    const embRunning = Boolean(ov?.embedded_hub?.running);
    const hubConnected = Boolean(ov?.hub_link?.connected);
    const hubState = ov?.hub_link?.state || "not_configured";
    const tunState = ov?.tunnel?.state || (ov?.tunnel?.configured ? "stopped" : "not_configured");
    const tunRunning = tunState === "running";

    setDotClass("conn-dot-http", embRunning ? "ok" : "warn");
    setDotClass("conn-dot-hub", hubConnected ? "ok" : hubState === "error" ? "err" : "warn");
    setDotClass("conn-dot-tunnel", tunRunning ? "ok" : tunState === "failed" ? "err" : "warn");

    const cards = [
      {
        tab: "http",
        title: t("connections.tab.http"),
        dot: embRunning ? "ok" : "",
        active: embRunning,
        meta: embRunning
          ? `${t("channel.running")} · ${ov.embedded_hub?.effective_addr || ov.embedded_hub?.listen_addr || ""}`
          : `${t("channel.stopped")} · ${t("channel.click_configure")}`,
      },
      {
        tab: "hub",
        title: t("connections.tab.hub"),
        dot: hubConnected ? "ok" : (hubState === "error" ? "err" : ""),
        active: hubConnected,
        meta: hubConnected
          ? `${t("channel.connected")} · ${ov.hub_link?.hub_id || ov.hub_link?.host_id || "Hub"}`
          : `${formatChannelState(hubState)} · ${t("channel.click_configure")}`,
      },
      {
        tab: "tunnel",
        title: t("connections.tab.tunnel"),
        dot: tunRunning ? "ok" : (tunState === "failed" ? "err" : ""),
        active: tunRunning,
        meta: tunRunning
          ? `${t("channel.running")} · ${ov.tunnel?.tunnel_id || ""}`
          : `${formatChannelState(tunState)} · ${t("channel.click_configure")}`,
      },
    ];

    const strip = $("ov-channels-strip");
    strip.innerHTML = cards.map((c) => `
      <button type="button" class="channel-card${c.active ? "" : " inactive"}" data-open-conn="${esc(c.tab)}">
        <div class="channel-card-head">
          <span class="status-dot ${esc(c.dot)}" aria-hidden="true"></span>
          <span class="channel-card-title">${esc(c.title)}</span>
        </div>
        <div class="channel-card-meta">${esc(c.meta)}</div>
      </button>
    `).join("");

    strip.querySelectorAll("[data-open-conn]").forEach((btn) => {
      btn.addEventListener("click", () => {
        switchConnectionsTab(btn.dataset.openConn);
        switchTab("connections");
      });
    });
  }

  async function refreshOverview() {
    try {
      const ov = await api("/api/overview");
      state.overview = ov;
      const connected = Boolean(ov.connected);
      const tunnelState = ov.tunnel?.state || (ov.tunnel?.configured ? "stopped" : "not_configured");
      const hubState = ov.hub_link?.state || "not_configured";
      const embRunning = Boolean(ov.embedded_hub?.running);
      $("sidebar-dot").className = "status-dot " + (connected ? "ok" : "err");
      $("sidebar-daemon-title").textContent = connected ? t("daemon.running") : t("daemon.stopped");
      $("sidebar-tunnel-sub").textContent = ov.hub_link?.connected
        ? "Hub: connected"
        : (embRunning ? "HTTP MCP: running" : `Tunnel: ${tunnelState}`);
      $("set-autostart").checked = Boolean(ov.autostart);

      const isLiveGrant = (g) => !g.revoked_at || g.revoked_at === "0001-01-01T00:00:00Z";
      const projects = Array.isArray(ov.projects) ? ov.projects : (ov.projects?.projects || []);
      state.projects = projects;
      const filesGrants = (ov.files_trust?.grants || []).filter(isLiveGrant);
      const shellGrants = (ov.shell_trust?.grants || []).filter(isLiveGrant);
      const stats = ov.activity_summary?.stats || {};
      const subs = (ov.subscriptions?.subscriptions || []).filter((s) => !s.expired);

      $("ov-status-pill").textContent = connected ? (ov.health?.status || "ok") : "offline";
      $("ov-status-pill").className = "pill " + (connected ? "ok" : "err");

      $("overview-kpis").innerHTML = [
        { label: state.lang === "zh" ? "MCP 总调用" : "Total Calls", val: stats.total_count || 0, sub: fmtTok(stats.total_tokens || 0) },
        { label: state.lang === "zh" ? "已注册项目" : "Projects", val: projects.length, sub: state.lang === "zh" ? "已授权根目录" : "Registered roots" },
        { label: state.lang === "zh" ? "活跃授权" : "Active Grants", val: filesGrants.length + shellGrants.length, sub: `Files ${filesGrants.length} · Shell ${shellGrants.length}` },
        { label: state.lang === "zh" ? "通用 Hub / 隧道" : "Hub / Tunnel", val: ov.hub_link?.connected ? "Hub" : (embRunning ? "HTTP" : tunnelState), sub: `Subs ${subs.length} · Hub ${hubState}` },
      ].map((k) => `<div class="kpi-card"><div class="kpi-label">${esc(k.label)}</div><div class="kpi-val">${esc(k.val)}</div><div class="kpi-sub">${esc(k.sub)}</div></div>`).join("");

      renderOverviewChannels(ov);

      $("ov-host-kv").innerHTML = [
        ["Daemon PID", ov.health?.pid || ov.daemon?.pid || "—"],
        ["Version", ov.health?.daemon_version || ov.version || "—"],
        ["Embedded HTTP MCP", embRunning ? (ov.embedded_hub?.effective_addr || ov.embedded_hub?.listen_addr || "running") : "stopped"],
        ["Universal MCP Hub", ov.hub_link?.connected ? `${ov.hub_link.hub_id || "connected"} (${ov.hub_link.host_id || ""})` : hubState],
        ["Host IPC", ov.host_socket || "—"],
        ["MCP Socket", ov.mcp_socket || "—"],
        ["Data Dir", ov.data_dir || "—"],
        ["Error", ov.ipc_error || "—"],
      ].filter((r) => r[0] !== "Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");

      const recent = (ov.activity_summary?.items || []).slice(0, 8);
      $("ov-recent-list").innerHTML = recent.length
        ? recent.map((c) => renderCallRowHTML(c, false)).join("")
        : `<div class="empty-state">${state.lang === "zh" ? "暂无 MCP 工具调用记录" : "No MCP tool calls recorded yet."}</div>`;

      updateMCPSnippet(ov);
    } catch (e) {
      $("sidebar-dot").className = "status-dot err";
      $("sidebar-daemon-title").textContent = t("daemon.stopped");
      $("sidebar-tunnel-sub").textContent = e.message;
    }
  }

  function formatPrincipalLabel(pid) {
    if (!pid) return "";
    if (pid.startsWith("hub:embedded:")) return `Embedded (${pid.slice(13)})`;
    if (pid.startsWith("hub:")) return `Hub (${pid.slice(4)})`;
    if (pid.startsWith("tunnel:")) return `Tunnel (${pid.slice(7)})`;
    if (pid.endsWith(":local_mcp")) return "Local MCP";
    return pid;
  }

  function renderCallRowHTML(c, selectable = true) {
    const ok = c.status === "ok";
    const tok = Number(c.est_args_tokens || 0) + Number(c.est_result_tokens || 0);
    const dot = ok ? '<span class="status-dot ok" aria-hidden="true"></span>' : '<span class="status-dot err" aria-hidden="true"></span>';
    const sel = selectable && state.selectedCallID === c.call_id ? " selected" : "";
    const pBadge = c.principal_id ? `<span class="pill call-principal">${esc(formatPrincipalLabel(c.principal_id))}</span>` : "";
    const interactive = selectable ? ' tabindex="0" role="button"' : "";
    return `<div class="call-row${sel}" data-call-id="${esc(c.call_id)}"${interactive}>
      ${dot}
      <span class="call-tool">${esc(c.tool_name)}</span>
      ${pBadge}
      <span class="call-target">${esc(c.target_summary || c.args_preview || "")}</span>
      <span class="call-tok">${esc(fmtTok(tok))}</span>
      <span class="call-dur">${esc(c.duration_ms || 0)} ms</span>
      <span class="call-time">${esc(fmtTime(c.at))}</span>
    </div>`;
  }

  async function refreshActivity(force = false) {
    if (!force && !$("activity-live").checked) return;
    try {
      const q = new URLSearchParams({ limit: "100" });
      const search = $("activity-search").value.trim();
      const st = $("activity-status-filter").value;
      const principalFilter = $("activity-principal-filter").value;
      if (search) q.set("query", search);
      if (st) q.set("status", st);
      if (principalFilter) q.set("principal_id", principalFilter);
      const data = await api(`/api/activity?${q.toString()}`);
      const items = (data.items || []).slice().reverse();
      const s = data.stats || {};
      const distinctPrincipals = Array.isArray(s.distinct_principals) ? s.distinct_principals : [];
      const pSel = $("activity-principal-filter");
      const prevVal = pSel.value;
      const opts = [`<option value="">${esc(t("activity.all_principals"))}</option>`]
        .concat(distinctPrincipals.map((pid) => `<option value="${esc(pid)}">${esc(formatPrincipalLabel(pid))}</option>`));
      if (prevVal && !distinctPrincipals.includes(prevVal)) {
        opts.push(`<option value="${esc(prevVal)}">${esc(formatPrincipalLabel(prevVal))}</option>`);
      }
      pSel.innerHTML = opts.join("");
      pSel.value = prevVal;
      $("activity-stats-bar").textContent = `${s.total_count || items.length} calls · ${s.ok_count || 0} OK · ${s.error_count || 0} err · avg ${s.avg_duration_ms || 0} ms · ${fmtTok(s.total_tokens || 0)}`;
      const sig = JSON.stringify([principalFilter, items.map((x) => [x.id, x.call_id, x.status, x.duration_ms])]);
      if (sig === state.lastActivitySignature && !force) return;
      state.lastActivitySignature = sig;
      const list = $("activity-list");
      const nearBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 90;
      list.innerHTML = items.length
        ? items.map((c) => renderCallRowHTML(c, true)).join("")
        : `<div class="empty-state">${state.lang === "zh" ? "暂无匹配的工具调用记录" : "No matching tool calls."}</div>`;
      list.querySelectorAll(".call-row").forEach((row) => {
        row.addEventListener("click", () => openActivityDetail(row.dataset.callId));
        row.addEventListener("keydown", (e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            openActivityDetail(row.dataset.callId);
          }
        });
      });
      if (force || nearBottom) list.scrollTop = list.scrollHeight;
    } catch (e) {
      $("activity-stats-bar").textContent = e.message;
    }
  }

  async function openActivityDetail(callID) {
    state.selectedCallID = callID;
    document.querySelectorAll(".call-row").forEach((r) => r.classList.toggle("selected", r.dataset.callId === callID));
    const drawer = $("activity-drawer");
    drawer.classList.remove("hidden");
    $("drawer-title").textContent = callID;
    $("drawer-body").innerHTML = `<div class="muted">Loading…</div>`;
    try {
      const d = await api(`/api/activity/detail?id=${encodeURIComponent(callID)}`);
      $("drawer-title").textContent = `${d.tool_name} (${d.status})`;
      $("drawer-body").innerHTML = `
        <div class="kv-list">
          <div class="kv-row"><span class="kv-k">Call ID</span><span class="kv-v">${esc(d.call_id)}</span></div>
          <div class="kv-row"><span class="kv-k">Caller</span><span class="kv-v">${esc(d.caller_class)} ${esc(d.client_name || "")}</span></div>
          ${d.principal_id ? `<div class="kv-row"><span class="kv-k">Endpoint</span><span class="kv-v">${esc(d.principal_id)}</span></div>` : ""}
          <div class="kv-row"><span class="kv-k">Duration</span><span class="kv-v">${esc(d.duration_ms)} ms</span></div>
          <div class="kv-row"><span class="kv-k">Tokens</span><span class="kv-v">in ${esc(d.est_args_tokens || 0)} · out ${esc(d.est_result_tokens || 0)}</span></div>
        </div>
        ${d.error_message ? `<div class="pill err">${esc(d.error_message)}</div>` : ""}
        <div class="field-label">Arguments</div>
        <pre class="code-box">${esc(d.args_json || "{}")}</pre>
        <div class="field-label">Result</div>
        <pre class="code-box">${esc(d.result_summary || "")}</pre>
      `;
    } catch (e) {
      $("drawer-body").innerHTML = `<div class="pill err">${esc(e.message)}</div>`;
    }
  }

  function renderMessageBubble(m) {
    const dir = m.direction === "outbound" ? "outbound" : "inbound";
    const fullText = String(m.summary || "");
    const lines = fullText.split("\n");
    const isLong = fullText.length > 1200 || lines.length > 20;
    const expanded = state.expandedMessages.has(m.message_id);
    let body = fullText;
    if (isLong && !expanded) {
      body = lines.slice(0, 16).join("\n").slice(0, 1000) + "\n…";
    }
    const metaBits = [
      `#${m.channel || "default"}`,
      m.sender || (dir === "outbound" ? "Host" : "Remote"),
      m.target ? `→ ${m.target}` : "",
      m.task_id ? `task:${m.task_id}` : "",
      fmtTime(m.created_at),
    ].filter(Boolean);
    return `<div class="msg-bubble ${dir}">
      <div class="msg-meta">${metaBits.map((b) => `<span>${esc(b)}</span>`).join("<span>·</span>")}</div>
      <pre class="msg-text">${esc(body)}</pre>
      ${isLong ? `<button type="button" class="link-btn msg-toggle" data-mid="${esc(m.message_id)}">${expanded ? (state.lang === "zh" ? "收起" : "Collapse") : (state.lang === "zh" ? `展开全部 (${fullText.length} 字符)` : `Show full (${fullText.length} chars)`)}</button>` : ""}
    </div>`;
  }

  async function refreshMessages(force = false) {
    if (state.isComposing && !force) return;
    try {
      const q = new URLSearchParams();
      if (state.selectedChannel) q.set("channel", state.selectedChannel);
      if (state.msgDir) q.set("direction", state.msgDir);
      const data = await api(`/api/messages?${q.toString()}`);
      const msgs = (data.inbox?.messages || []).slice().reverse();
      const subs = (data.subscriptions?.subscriptions || []).filter((s) => !s.expired);

      const counts = {};
      for (const ch of state.customChannels) counts[ch] = 0;
      for (const m of msgs) {
        const ch = m.channel || "default";
        counts[ch] = (counts[ch] || 0) + 1;
      }
      const chNames = Array.from(new Set([...state.customChannels, ...Object.keys(counts)]));
      $("channel-list").innerHTML =
        `<button type="button" class="channel-btn${state.selectedChannel === "" ? " active" : ""}" data-ch=""><span>★ ${esc(t("common.all"))}</span><span>${msgs.length}</span></button>` +
        chNames.map((ch) => `<button type="button" class="channel-btn${state.selectedChannel === ch ? " active" : ""}" data-ch="${esc(ch)}"><span># ${esc(ch)}</span><span>${counts[ch] || ""}</span></button>`).join("");
      $("channel-list").querySelectorAll(".channel-btn").forEach((b) => {
        b.addEventListener("click", () => {
          state.selectedChannel = b.dataset.ch;
          if (state.selectedChannel) $("msg-send-channel").value = state.selectedChannel;
          state.lastMsgSignature = "";
          refreshMessages(true);
        });
      });

      $("msg-channel-heading").textContent = state.selectedChannel ? `# ${state.selectedChannel}` : `# ${t("common.all")}`;
      $("btn-subs-popover").textContent = `${subs.length} ${state.lang === "zh" ? "个活跃订阅" : "active sub(s)"}`;
      $("btn-subs-popover").className = "pill clickable " + (subs.length > 0 ? "ok" : "warn");

      $("subs-panel").innerHTML = subs.length
        ? subs.map((s) => `<div class="sub-item">
            <div><strong>${esc(s.event_name)}</strong> · ${esc(JSON.stringify(s.arguments || {}))} · <span class="muted">${esc(s.id)}</span></div>
            <button type="button" class="btn danger sm sub-del" data-sub-id="${esc(s.id)}" aria-label="Remove subscription">✕</button>
          </div>`).join("")
        : `<div class="muted">${state.lang === "zh" ? "暂无活跃 MCP Events 订阅" : "No active MCP Events subscriptions."}</div>`;
      $("subs-panel").querySelectorAll(".sub-del").forEach((b) => {
        b.addEventListener("click", async () => {
          await api("/api/messages/subscription/delete", { method: "POST", body: { subscription_id: b.dataset.subId } });
          showToast("Subscription removed");
          refreshMessages(true);
        });
      });

      const sig = JSON.stringify([state.selectedChannel, state.msgDir, msgs.map((m) => m.message_id), Array.from(state.expandedMessages)]);
      if (sig === state.lastMsgSignature && !force) return;
      state.lastMsgSignature = sig;
      const stream = $("msg-stream");
      const nearBottom = stream.scrollHeight - stream.scrollTop - stream.clientHeight < 90;
      stream.innerHTML = msgs.length ? msgs.map(renderMessageBubble).join("") : `<div class="empty-state">${esc(t("messages.empty"))}</div>`;
      stream.querySelectorAll(".msg-toggle").forEach((b) => {
        b.addEventListener("click", () => {
          const mid = b.dataset.mid;
          if (state.expandedMessages.has(mid)) state.expandedMessages.delete(mid);
          else state.expandedMessages.add(mid);
          refreshMessages(true);
        });
      });
      if (force || nearBottom) stream.scrollTop = stream.scrollHeight;
    } catch (e) {
      $("msg-stream").innerHTML = `<div class="empty-state">${esc(e.message)}</div>`;
    }
  }

  async function refreshProjects() {
    try {
      const data = await api("/api/projects");
      const list = Array.isArray(data) ? data : (data.projects || []);
      state.projects = list;
      $("projects-list").innerHTML = list.length
        ? list.map((p) => `<div class="card">
            <div class="card-head">
              <div><strong>${esc(p.name)}</strong> <span class="muted">${esc(p.project_id)}</span></div>
              <div class="header-actions">
                <button type="button" class="btn secondary sm proj-rename" data-pid="${esc(p.project_id)}" data-name="${esc(p.name)}">${state.lang === "zh" ? "重命名" : "Rename"}</button>
                <button type="button" class="btn danger sm proj-arch" data-pid="${esc(p.project_id)}">${state.lang === "zh" ? "移除" : "Remove"}</button>
              </div>
            </div>
            <div class="kv-list">
              ${(p.roots || []).map((r) => `<div class="kv-row"><span class="kv-k">${r.writable ? "RW" : "RO"}</span><span class="kv-v">${esc(r.path)}</span></div>`).join("")}
            </div>
          </div>`).join("")
        : `<div class="empty-state">${esc(t("projects.empty"))}</div>`;

      $("projects-list").querySelectorAll(".proj-rename").forEach((b) => {
        b.addEventListener("click", async () => {
          const next = prompt(state.lang === "zh" ? "输入新项目名称：" : "New project name:", b.dataset.name);
          if (!next || !next.trim()) return;
          try {
            await api("/api/projects/rename", { method: "POST", body: { project_id: b.dataset.pid, name: next.trim() } });
            showToast("Updated");
            refreshProjects();
          } catch (e) { showToast(e.message); }
        });
      });
      $("projects-list").querySelectorAll(".proj-arch").forEach((b) => {
        b.addEventListener("click", async () => {
          if (!confirm(state.lang === "zh" ? "确认从 CodeBridge 移除此项目登记？（不会删除磁盘文件）" : "Remove this project registration? (Files on disk will NOT be deleted)")) return;
          try {
            await api("/api/projects/archive", { method: "POST", body: { project_id: b.dataset.pid } });
            showToast("Removed");
            refreshProjects();
          } catch (e) { showToast(e.message); }
        });
      });
    } catch (e) {
      $("projects-list").innerHTML = `<div class="empty-state">${esc(e.message)}</div>`;
    }
  }

  function selectedPrincipalParts() {
    const raw = $("perm-principal").value || state.selectedPrincipalKey || "remote_ai|";
    const idx = raw.indexOf("|");
    if (idx < 0) return { caller_class: raw || "remote_ai", principal_id: "" };
    return { caller_class: raw.slice(0, idx) || "remote_ai", principal_id: raw.slice(idx + 1) };
  }

  function setPermFeedback(msg) {
    const el = $("perm-feedback");
    const roots = $("perm-files-roots");
    if (!msg) {
      el.textContent = "";
      el.classList.add("hidden");
      roots.removeAttribute("aria-invalid");
      return;
    }
    el.textContent = msg;
    el.classList.remove("hidden");
    roots.setAttribute("aria-invalid", "true");
  }

  async function refreshPermissions() {
    const sel = selectedPrincipalParts();
    const q = new URLSearchParams({ caller_class: sel.caller_class });
    if (sel.principal_id) q.set("principal_id", sel.principal_id);
    try {
      const data = await api(`/api/permissions?${q.toString()}`);
      const principals = data.principals?.principals || [];
      if (principals.length) {
        state.principals = principals;
        const selEl = $("perm-principal");
        const currentKey = selEl.value;
        selEl.innerHTML = principals.map((p) => {
          const val = `${p.caller_class}|${p.principal_id}`;
          const activeNote = p.active ? "" : (state.lang === "zh" ? " (未激活)" : " (inactive)");
          return `<option value="${esc(val)}">${esc(p.label)} · ${esc(p.kind)}${activeNote}</option>`;
        }).join("");
        const validKeys = principals.map((p) => `${p.caller_class}|${p.principal_id}`);
        if (validKeys.includes(currentKey)) {
          selEl.value = currentKey;
        } else {
          const preferred = principals.find((p) => p.caller_class === "remote_ai" && p.active) || principals[0];
          const nextKey = `${preferred.caller_class}|${preferred.principal_id}`;
          selEl.value = nextKey;
          state.selectedPrincipalKey = nextKey;
          if (sel.principal_id !== preferred.principal_id || sel.caller_class !== preferred.caller_class) {
            return refreshPermissions();
          }
        }
        state.selectedPrincipalKey = selEl.value;
      }

      const isLiveGrant = (g) => !g.revoked_at || g.revoked_at === "0001-01-01T00:00:00Z";
      const activeSel = selectedPrincipalParts();
      const liveFiles = (data.files?.grants || []).filter(isLiveGrant);
      $("perm-files-pill").textContent = liveFiles.length ? (state.lang === "zh" ? "已授权" : "Active") : (state.lang === "zh" ? "未授权" : "Not Granted");
      $("perm-files-pill").className = "pill " + (liveFiles.length ? "ok" : "warn");
      $("perm-files-body").innerHTML = liveFiles.length
        ? liveFiles.map((g) => `<div class="sub-item">
            <div><strong>${esc((g.roots || []).join(", "))}</strong> · ${esc((g.actions || []).join(", "))} <span class="muted">${esc(g.principal_id || "")}</span></div>
            <button type="button" class="btn danger sm rev-file" data-gid="${esc(g.grant_id)}">${state.lang === "zh" ? "撤销" : "Revoke"}</button>
          </div>`).join("")
        : `<div class="muted">${esc(data.files_error || (state.lang === "zh" ? "当前端点无有效文件授权" : "No active Native Files grant for this endpoint."))}</div>`;
      $("perm-files-body").querySelectorAll(".rev-file").forEach((b) => {
        b.addEventListener("click", async () => {
          try {
            await api("/api/permissions/files/revoke", { method: "POST", body: { grant_id: b.dataset.gid } });
            showToast("Revoked");
            refreshPermissions();
          } catch (e) { showToast(e.message); }
        });
      });

      const liveShell = (data.shell?.grants || []).filter(isLiveGrant);
      $("perm-shell-pill").textContent = liveShell.length ? (state.lang === "zh" ? "已授权" : "Active") : (state.lang === "zh" ? "未授权" : "Not Granted");
      $("perm-shell-pill").className = "pill " + (liveShell.length ? "ok" : "warn");
      $("perm-shell-body").innerHTML = liveShell.length
        ? liveShell.map((g) => `<div class="sub-item">
            <div><strong>Shell Access</strong> · scope: ${esc(g.scope || "full")} · ${esc(g.grant_id)}</div>
            <button type="button" class="btn danger sm rev-shell" data-gid="${esc(g.grant_id)}">${state.lang === "zh" ? "撤销" : "Revoke"}</button>
          </div>`).join("")
        : `<button type="button" class="btn primary" id="btn-grant-shell">${state.lang === "zh" ? "授予 Shell 执行权限" : "Grant Shell Access"}</button>`;
      $("perm-shell-body").querySelectorAll(".rev-shell").forEach((b) => {
        b.addEventListener("click", async () => {
          try {
            await api("/api/permissions/shell/revoke", { method: "POST", body: { grant_id: b.dataset.gid } });
            showToast("Revoked");
            refreshPermissions();
          } catch (e) { showToast(e.message); }
        });
      });
      const grantShellBtn = $("btn-grant-shell");
      if (grantShellBtn) {
        grantShellBtn.addEventListener("click", async () => {
          try {
            const payload = { caller_class: activeSel.caller_class, confirm_full_user_shell: true };
            if (activeSel.principal_id) payload.principal_id = activeSel.principal_id;
            await api("/api/permissions/shell/grant", { method: "POST", body: payload });
            showToast("Shell Access granted");
            refreshPermissions();
          } catch (e) { showToast(e.message); }
        });
      }
    } catch (e) {
      showToast(e.message);
    }
  }

  function buildEmbeddedMCPURL(emb) {
    const pub = (emb?.public_url || "").trim();
    if (pub) return pub.endsWith("/") ? `${pub}mcp` : `${pub}/mcp`;
    const addr = (emb?.effective_addr || emb?.listen_addr || $("emb-listen").value || "127.0.0.1:8090").trim();
    if (addr.startsWith("http://") || addr.startsWith("https://")) {
      return addr.endsWith("/") ? `${addr}mcp` : `${addr}/mcp`;
    }
    return `http://${addr}/mcp`;
  }

  function updateEmbeddedHTTPSnippet(emb) {
    const url = buildEmbeddedMCPURL(emb);
    const tok = state.latestEmbeddedToken || "<PASTE_BEARER_TOKEN>";
    const snippet = JSON.stringify({
      mcpServers: {
        "codebridge-http": {
          url,
          headers: {
            Authorization: `Bearer ${tok}`,
          },
        },
      },
    }, null, 2);
    $("emb-http-snippet").textContent = snippet;
  }

  function updateMCPSnippet(ov) {
    const bin = ov?.daemon?.binary_path || "C:\\Program Files\\CodeBridge\\codebridged.exe";
    const snippet = JSON.stringify({
      mcpServers: {
        codebridge: {
          command: bin,
          args: ["mcp-stdio"],
        },
      },
    }, null, 2);
    $("mcp-snippet").textContent = snippet;
  }

  async function refreshConnections() {
    try {
      const [hubData, tun, logs] = await Promise.all([
        api("/api/hub").catch((e) => ({ link_error: e.message, embedded_error: e.message })),
        api("/api/tunnel").catch((e) => ({ state: "offline", last_error: e.message })),
        api("/api/logs").catch(() => ({ text: "" })),
      ]);

      const emb = hubData.embedded || {};
      state.embeddedStatus = emb;
      const embRunning = Boolean(emb.running);
      setDotClass("conn-dot-http", embRunning ? "ok" : "warn");
      $("conn-embedded-pill").textContent = embRunning ? (state.lang === "zh" ? "运行中" : "Running") : (state.lang === "zh" ? "已停止" : "Stopped");
      $("conn-embedded-pill").className = "pill " + (embRunning ? "ok" : "warn");
      const mcpURL = buildEmbeddedMCPURL(emb);
      const sseURL = mcpURL.endsWith("/mcp") ? mcpURL.slice(0, -4) + "/sse" : mcpURL;
      $("conn-embedded-kv").innerHTML = [
        ["MCP Endpoint", embRunning ? mcpURL : "—"],
        ["Legacy SSE", embRunning ? sseURL : "—"],
        ["Principal ID", emb.principal_id || "—"],
        ["Active Tokens", String(emb.active_token_count ?? 0)],
        ["Error", hubData.embedded_error || emb.last_error || "—"],
      ].filter((r) => r[0] !== "Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");
      $("emb-enabled").checked = Boolean(emb.enabled);
      if (emb.listen_addr) $("emb-listen").value = emb.listen_addr;
      if (emb.public_url !== undefined) $("emb-public-url").value = emb.public_url || "";
      $("emb-accept-peers").checked = Boolean(emb.accept_peers);
      updateEmbeddedHTTPSnippet(emb);

      const link = hubData.link || {};
      const linkState = link.state || "not_configured";
      setDotClass("conn-dot-hub", link.connected ? "ok" : linkState === "error" ? "err" : "warn");
      $("conn-hub-pill").textContent = linkState;
      $("conn-hub-pill").className = "pill " + (link.connected ? "ok" : linkState === "error" ? "err" : "warn");
      $("conn-hub-kv").innerHTML = [
        ["Hub ID", link.hub_id || "—"],
        ["Host ID", link.host_id || "—"],
        ["Principal ID", link.principal_id || "—"],
        ["State", linkState],
        ["Last Error", hubData.link_error || link.last_error || "—"],
      ].filter((r) => r[0] !== "Last Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");
      if (link.hub_url && !$("hub-url").value) $("hub-url").value = link.hub_url;
      if (link.host_name && !$("hub-host-name").value) $("hub-host-name").value = link.host_name;

      setDotClass("conn-dot-tunnel", tun.state === "running" ? "ok" : tun.state === "failed" ? "err" : "warn");
      $("conn-tunnel-pill").textContent = tun.state || "—";
      $("conn-tunnel-pill").className = "pill " + (tun.state === "running" ? "ok" : tun.state === "failed" ? "err" : "warn");
      $("conn-tunnel-kv").innerHTML = [
        ["Tunnel ID", tun.tunnel_id || "—"],
        ["State", tun.state || "—"],
        ["PID", tun.pid || "—"],
        ["API Key File", tun.api_key_file || "—"],
        ["Last Error", tun.last_error || "—"],
      ].filter((r) => r[0] !== "Last Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");
      if (tun.tunnel_id && !$("tun-id").value) $("tun-id").value = tun.tunnel_id;
      if (tun.api_key_file && !$("tun-keyfile").value) $("tun-keyfile").value = tun.api_key_file;
      $("daemon-logs").textContent = logs.text || (state.lang === "zh" ? "(暂无日志内容)" : "(No logs yet)");
      $("daemon-logs").scrollTop = $("daemon-logs").scrollHeight;
      if (state.overview) updateMCPSnippet(state.overview);
    } catch (e) {
      showToast(e.message);
    }
  }

  function refreshCurrentTab(force = false) {
    refreshOverview();
    if (state.tab === "activity") refreshActivity(force);
    else if (state.tab === "messages") refreshMessages(force);
    else if (state.tab === "projects") refreshProjects();
    else if (state.tab === "permissions") refreshPermissions();
    else if (state.tab === "connections") refreshConnections();
  }

  // Dialog light-dismiss fallback when closedby="any" is unavailable
  function attachDialogFallback(dialog) {
    if (!dialog || "closedBy" in HTMLDialogElement.prototype) return;
    let startedOutside = false;
    const isOutside = (e) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    dialog.addEventListener("pointerdown", (e) => { startedOutside = isOutside(e); });
    dialog.addEventListener("pointerup", (e) => {
      if (startedOutside && isOutside(e) && dialog.open) dialog.close();
      startedOutside = false;
    });
  }

  // Command Palette
  function buildPaletteCatalog() {
    const items = [
      { cat: t("palette.cat.nav"), title: t("nav.overview"), sub: "Ctrl+1", run: () => switchTab("overview") },
      { cat: t("palette.cat.nav"), title: t("nav.activity"), sub: "Ctrl+2", run: () => switchTab("activity") },
      { cat: t("palette.cat.nav"), title: t("nav.messages"), sub: "Ctrl+3", run: () => switchTab("messages") },
      { cat: t("palette.cat.nav"), title: t("nav.projects"), sub: "Ctrl+4", run: () => switchTab("projects") },
      { cat: t("palette.cat.nav"), title: t("nav.permissions"), sub: "Ctrl+5", run: () => switchTab("permissions") },
      { cat: t("palette.cat.nav"), title: t("nav.connections"), sub: "Ctrl+6", run: () => switchTab("connections") },
      { cat: t("palette.cat.channels"), title: t("connections.tab.http"), sub: t("nav.connections"), run: () => { switchConnectionsTab("http"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.hub"), sub: t("nav.connections"), run: () => { switchConnectionsTab("hub"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.tunnel"), sub: t("nav.connections"), run: () => { switchConnectionsTab("tunnel"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.local"), sub: t("nav.connections"), run: () => { switchConnectionsTab("local"); switchTab("connections"); } },
    ];
    for (const p of state.projects || []) {
      items.push({
        cat: t("palette.cat.projects"),
        title: p.name || p.project_id,
        sub: p.project_id || "",
        run: () => switchTab("projects"),
      });
    }
    items.push(
      { cat: t("palette.cat.actions"), title: t("palette.action.refresh"), sub: "Ctrl+R", run: () => refreshCurrentTab(true) },
      { cat: t("palette.cat.actions"), title: t("palette.action.settings"), sub: "Ctrl+,", run: () => openSettingsDialog() },
      { cat: t("palette.cat.actions"), title: t("palette.action.sidebar"), sub: "", run: () => setSidebarCollapsed(!state.sidebarCollapsed) },
      {
        cat: t("palette.cat.actions"),
        title: t("palette.action.theme"),
        sub: t(`settings.${state.theme}`),
        run: () => {
          const order = ["system", "dark", "light"];
          state.theme = order[(order.indexOf(state.theme) + 1) % order.length];
          localStorage.setItem("cb_theme", state.theme);
          applyI18nAndTheme(true);
        },
      },
      {
        cat: t("palette.cat.actions"),
        title: t("palette.action.restart"),
        sub: "codebridged",
        run: async () => {
          try { await api("/api/daemon/restart", { method: "POST" }); showToast("Daemon restarted"); setTimeout(refreshOverview, 900); }
          catch (e) { showToast(e.message); }
        },
      }
    );
    return items;
  }

  function renderPaletteList() {
    const query = $("cmd-palette-input").value.trim().toLowerCase();
    const all = buildPaletteCatalog();
    const filtered = query
      ? all.filter((it) => it.title.toLowerCase().includes(query) || it.sub.toLowerCase().includes(query) || it.cat.toLowerCase().includes(query))
      : all;
    state.paletteItems = filtered;
    if (state.paletteIndex >= filtered.length) state.paletteIndex = 0;
    if (state.paletteIndex < 0) state.paletteIndex = Math.max(0, filtered.length - 1);

    const listEl = $("cmd-palette-list");
    if (!filtered.length) {
      listEl.innerHTML = `<div class="palette-empty">${esc(t("palette.empty"))}</div>`;
      return;
    }
    let lastCat = "";
    listEl.innerHTML = filtered.map((it, idx) => {
      const header = it.cat !== lastCat ? `<div class="palette-group-label">${esc(it.cat)}</div>` : "";
      lastCat = it.cat;
      const active = idx === state.paletteIndex;
      return `${header}<button type="button" role="option" aria-selected="${active}" class="palette-item${active ? " active" : ""}" data-pidx="${idx}">
        <span class="palette-item-title">${esc(it.title)}</span>
        <span class="palette-item-sub">${esc(it.sub)}</span>
      </button>`;
    }).join("");

    listEl.querySelectorAll(".palette-item").forEach((btn) => {
      btn.addEventListener("click", () => {
        const idx = Number(btn.dataset.pidx);
        const item = state.paletteItems[idx];
        $("cmd-palette").close();
        if (item) item.run();
      });
    });
    const activeEl = listEl.querySelector(".palette-item.active");
    if (activeEl) activeEl.scrollIntoView({ block: "nearest" });
  }

  function openPaletteDialog() {
    const dlg = $("cmd-palette");
    if (dlg.open) {
      dlg.close();
      return;
    }
    $("cmd-palette-input").value = "";
    state.paletteIndex = 0;
    renderPaletteList();
    dlg.showModal();
    $("cmd-palette-input").focus();
  }

  function openSettingsDialog() {
    const dlg = $("settings-modal");
    if (!dlg.open) dlg.showModal();
  }

  // Event wiring
  document.querySelectorAll(".nav-item").forEach((b) => b.addEventListener("click", () => switchTab(b.dataset.tab)));
  document.querySelectorAll("[data-jump]").forEach((b) => b.addEventListener("click", () => switchTab(b.dataset.jump)));
  document.querySelectorAll("#conn-tabs .seg-tab").forEach((b) => {
    b.addEventListener("click", () => switchConnectionsTab(b.dataset.connTab));
  });
  $("btn-toggle-sidebar").addEventListener("click", () => setSidebarCollapsed(!state.sidebarCollapsed));
  $("btn-open-palette").addEventListener("click", openPaletteDialog);

  $("btn-ov-refresh").addEventListener("click", () => refreshOverview());
  $("btn-ov-restart").addEventListener("click", async () => {
    try { await api("/api/daemon/restart", { method: "POST" }); showToast("Daemon restarted"); setTimeout(refreshOverview, 900); }
    catch (e) { showToast(e.message); }
  });
  $("btn-daemon-start").addEventListener("click", async () => {
    try { await api("/api/daemon/start", { method: "POST" }); showToast("Daemon started"); setTimeout(() => refreshCurrentTab(true), 800); }
    catch (e) { showToast(e.message); }
  });
  $("btn-daemon-stop").addEventListener("click", async () => {
    try { await api("/api/daemon/stop", { method: "POST" }); showToast("Daemon stopped"); setTimeout(() => refreshCurrentTab(true), 500); }
    catch (e) { showToast(e.message); }
  });
  $("btn-daemon-restart").addEventListener("click", async () => {
    try { await api("/api/daemon/restart", { method: "POST" }); showToast("Daemon restarted"); setTimeout(() => refreshCurrentTab(true), 900); }
    catch (e) { showToast(e.message); }
  });

  $("btn-activity-refresh").addEventListener("click", () => refreshActivity(true));
  $("activity-search").addEventListener("input", () => refreshActivity(true));
  $("activity-principal-filter").addEventListener("change", () => refreshActivity(true));
  $("activity-status-filter").addEventListener("change", () => refreshActivity(true));
  $("btn-close-drawer").addEventListener("click", () => $("activity-drawer").classList.add("hidden"));

  $("btn-subs-popover").addEventListener("click", () => $("subs-panel").classList.toggle("hidden"));
  $("btn-msg-refresh").addEventListener("click", () => refreshMessages(true));
  $("msg-dir-filter").querySelectorAll(".seg").forEach((b) => {
    b.addEventListener("click", () => {
      state.msgDir = b.dataset.dir;
      $("msg-dir-filter").querySelectorAll(".seg").forEach((x) => x.classList.toggle("active", x === b));
      refreshMessages(true);
    });
  });
  $("btn-new-channel").addEventListener("click", () => {
    const ch = prompt(state.lang === "zh" ? "输入新频道名称（如 core、review）：" : "New channel name:");
    if (!ch || !ch.trim()) return;
    const clean = ch.trim().toLowerCase().replace(/^#/, "");
    if (!state.customChannels.includes(clean)) {
      state.customChannels.push(clean);
      localStorage.setItem("cb_channels", JSON.stringify(state.customChannels));
    }
    state.selectedChannel = clean;
    $("msg-send-channel").value = clean;
    refreshMessages(true);
  });
  $("btn-clear-channel").addEventListener("click", async () => {
    const ch = state.selectedChannel || $("msg-send-channel").value.trim() || "default";
    if (!confirm(state.lang === "zh" ? `确认清空 #${ch} 的全部消息？` : `Clear all messages in #${ch}?`)) return;
    try {
      await api("/api/messages/clear", { method: "POST", body: { channel: ch } });
      showToast(`Cleared #${ch}`);
      refreshMessages(true);
    } catch (e) { showToast(e.message); }
  });

  async function sendMessage() {
    const text = $("msg-input").value.trim();
    if (!text) return;
    const channel = $("msg-send-channel").value.trim() || "default";
    const target = $("msg-send-target").value.trim();
    const task_id = $("msg-send-task").value.trim();
    $("btn-msg-send").disabled = true;
    try {
      await api("/api/messages/send", { method: "POST", body: { text, channel, target, task_id } });
      $("msg-input").value = "";
      showToast(`Sent to #${channel}`);
      refreshMessages(true);
    } catch (e) {
      showToast(e.message);
    } finally {
      $("btn-msg-send").disabled = false;
    }
  }
  $("btn-msg-send").addEventListener("click", sendMessage);
  $("msg-input").addEventListener("compositionstart", () => { state.isComposing = true; });
  $("msg-input").addEventListener("compositionend", () => { state.isComposing = false; });
  $("msg-input").addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter" && !state.isComposing) {
      e.preventDefault();
      sendMessage();
    }
  });

  $("btn-proj-refresh").addEventListener("click", refreshProjects);
  $("btn-proj-add").addEventListener("click", async () => {
    try {
      await api("/api/projects/register", {
        method: "POST",
        body: {
          name: $("proj-name").value.trim(),
          path: $("proj-path").value.trim(),
          writable: $("proj-writable").checked,
        },
      });
      $("proj-name").value = "";
      $("proj-path").value = "";
      showToast("Project registered");
      refreshProjects();
    } catch (e) { showToast(e.message); }
  });

  $("perm-principal").addEventListener("change", () => {
    state.selectedPrincipalKey = $("perm-principal").value;
    refreshPermissions();
  });
  $("btn-perm-refresh").addEventListener("click", refreshPermissions);
  $("perm-files-roots").addEventListener("input", () => setPermFeedback(""));
  $("btn-perm-files-grant").addEventListener("click", async () => {
    const roots = $("perm-files-roots").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
    const actions = Array.from(document.querySelectorAll(".perm-act:checked")).map((c) => c.value);
    if (!roots.length) {
      setPermFeedback(t("permissions.roots_required"));
      $("perm-files-roots").focus();
      return;
    }
    setPermFeedback("");
    const activeSel = selectedPrincipalParts();
    const payload = {
      caller_class: activeSel.caller_class,
      roots,
      actions,
      confirm_broad: roots.includes("/") || roots.some((r) => /^[a-zA-Z]:\\?$/.test(r)),
    };
    if (activeSel.principal_id) payload.principal_id = activeSel.principal_id;
    try {
      await api("/api/permissions/files/grant", {
        method: "POST",
        body: payload,
      });
      showToast("Native Files grant activated");
      refreshPermissions();
    } catch (e) {
      setPermFeedback(e.message);
      showToast(e.message);
    }
  });

  $("btn-emb-save").addEventListener("click", async () => {
    try {
      await api("/api/hub/embedded/configure", {
        method: "POST",
        body: {
          enabled: $("emb-enabled").checked,
          listen_addr: $("emb-listen").value.trim() || "127.0.0.1:8090",
          public_url: $("emb-public-url").value.trim(),
          auth_mode: "bearer",
          accept_peers: $("emb-accept-peers").checked,
          schema_profile: "universal",
        },
      });
      showToast(state.lang === "zh" ? "内置 HTTP MCP 配置已生效" : "Embedded HTTP MCP updated");
      refreshConnections();
      refreshOverview();
    } catch (e) { showToast(e.message); }
  });

  $("btn-emb-rotate").addEventListener("click", async () => {
    try {
      const scope = $("emb-token-scope").value || "local_mcp";
      const res = await api("/api/hub/token/rotate", {
        method: "POST",
        body: {
          scope_channel: scope,
          label: scope === "remote_ai" ? "Windows Desktop (Remote AI)" : "Windows Desktop (Local)",
        },
      });
      if (res.token) {
        state.latestEmbeddedToken = res.token;
        $("emb-token-value").value = res.token;
        $("emb-token-wrap").classList.remove("hidden");
        updateEmbeddedHTTPSnippet(res.embedded_status || state.embeddedStatus);
      }
      showToast(state.lang === "zh" ? "已生成新 Bearer 令牌" : "Bearer token rotated");
      refreshConnections();
    } catch (e) { showToast(e.message); }
  });

  $("btn-copy-emb-token").addEventListener("click", async (e) => {
    try {
      await navigator.clipboard.writeText($("emb-token-value").value);
      confirmCopyInPlace(e.currentTarget, t("common.copied"));
      showToast(t("common.copied"));
    } catch { showToast("Copy failed"); }
  });

  $("btn-copy-emb-json").addEventListener("click", async (e) => {
    try {
      await navigator.clipboard.writeText($("emb-http-snippet").textContent);
      confirmCopyInPlace(e.currentTarget, t("common.copied"));
      showToast(t("common.copied"));
    } catch { showToast("Copy failed"); }
  });

  $("btn-hub-pair").addEventListener("click", async () => {
    const hubURL = $("hub-url").value.trim();
    if (!hubURL) return showToast(state.lang === "zh" ? "请填写 Hub 地址" : "Hub URL is required");
    try {
      await api("/api/hub/configure", {
        method: "POST",
        body: {
          hub_url: hubURL,
          enrollment_code: $("hub-enroll-code").value.trim(),
          host_name: $("hub-host-name").value.trim(),
        },
      });
      $("hub-enroll-code").value = "";
      showToast(state.lang === "zh" ? "已配对通用远程 MCP Hub" : "Paired with Universal MCP Hub");
      refreshConnections();
      refreshOverview();
    } catch (e) { showToast(e.message); }
  });

  $("btn-hub-disconnect").addEventListener("click", async () => {
    if (!confirm(state.lang === "zh" ? "确认断开当前通用远程 MCP Hub 连接？" : "Disconnect from Universal MCP Hub?")) return;
    try {
      await api("/api/hub/disconnect", { method: "POST", body: {} });
      $("hub-enroll-code").value = "";
      showToast(state.lang === "zh" ? "已断开通用远程 MCP Hub" : "Disconnected from Universal MCP Hub");
      refreshConnections();
      refreshOverview();
    } catch (e) { showToast(e.message); }
  });

  $("btn-tun-save").addEventListener("click", async () => {
    try {
      await api("/api/tunnel/configure", {
        method: "POST",
        body: {
          tunnel_id: $("tun-id").value.trim(),
          api_key_file: $("tun-keyfile").value.trim(),
          api_key_text: $("tun-keytext").value.trim(),
        },
      });
      $("tun-keytext").value = "";
      showToast("Tunnel updated");
      refreshConnections();
    } catch (e) { showToast(e.message); }
  });

  $("btn-copy-mcp").addEventListener("click", async (e) => {
    try {
      await navigator.clipboard.writeText($("mcp-snippet").textContent);
      confirmCopyInPlace(e.currentTarget, t("common.copied"));
      showToast(t("common.copied"));
    } catch { showToast("Copy failed"); }
  });
  $("btn-open-data").addEventListener("click", () => api("/api/settings/open-folder", { method: "POST", body: { target: "data" } }).catch((e) => showToast(e.message)));
  $("btn-open-logs").addEventListener("click", () => api("/api/settings/open-folder", { method: "POST", body: { target: "logs" } }).catch((e) => showToast(e.message)));
  $("btn-logs-refresh").addEventListener("click", refreshConnections);

  // Settings & Command Palette native dialogs
  const settingsDialog = $("settings-modal");
  const paletteDialog = $("cmd-palette");
  attachDialogFallback(settingsDialog);
  attachDialogFallback(paletteDialog);

  $("btn-open-settings").addEventListener("click", openSettingsDialog);
  $("btn-close-settings").addEventListener("click", () => settingsDialog.close());

  $("cmd-palette-input").addEventListener("input", () => {
    state.paletteIndex = 0;
    renderPaletteList();
  });
  $("cmd-palette-input").addEventListener("keydown", (e) => {
    if (e.isComposing) return;
    if (e.key === "ArrowDown") {
      e.preventDefault();
      if (state.paletteItems.length) {
        state.paletteIndex = (state.paletteIndex + 1) % state.paletteItems.length;
        renderPaletteList();
      }
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      if (state.paletteItems.length) {
        state.paletteIndex = (state.paletteIndex - 1 + state.paletteItems.length) % state.paletteItems.length;
        renderPaletteList();
      }
    } else if (e.key === "Enter") {
      e.preventDefault();
      const item = state.paletteItems[state.paletteIndex];
      if (item) {
        paletteDialog.close();
        item.run();
      }
    }
  });

  $("set-lang").addEventListener("change", (e) => {
    state.lang = e.target.value;
    localStorage.setItem("cb_lang", state.lang);
    applyI18nAndTheme(false);
    refreshCurrentTab(true);
  });
  $("set-theme").addEventListener("change", (e) => {
    state.theme = e.target.value;
    localStorage.setItem("cb_theme", state.theme);
    applyI18nAndTheme(true);
  });
  $("set-autostart").addEventListener("change", async (e) => {
    try {
      await api("/api/settings/autostart", { method: "POST", body: { enabled: e.target.checked } });
      showToast(e.target.checked ? "Autostart enabled" : "Autostart disabled");
    } catch (err) {
      e.target.checked = !e.target.checked;
      showToast(err.message);
    }
  });

  if (colorSchemeMQ) {
    colorSchemeMQ.addEventListener("change", () => {
      if (state.theme === "system") applyTheme("system", true);
    });
  }

  // Global desktop keyboard shortcuts
  const TAB_ORDER = ["overview", "activity", "messages", "projects", "permissions", "connections"];
  document.addEventListener("keydown", (e) => {
    if (e.isComposing || state.isComposing) return;
    const mod = e.ctrlKey || e.metaKey;
    if (mod && e.key.toLowerCase() === "k") {
      e.preventDefault();
      openPaletteDialog();
      return;
    }
    if (mod && e.key === ",") {
      e.preventDefault();
      openSettingsDialog();
      return;
    }
    if (mod && e.key >= "1" && e.key <= "6") {
      e.preventDefault();
      if (paletteDialog.open) paletteDialog.close();
      switchTab(TAB_ORDER[Number(e.key) - 1]);
      return;
    }
    if (mod && e.key.toLowerCase() === "f") {
      e.preventDefault();
      if (state.tab !== "activity") switchTab("activity");
      setTimeout(() => $("activity-search").focus(), 0);
      return;
    }
    if (mod && e.key.toLowerCase() === "r") {
      e.preventDefault();
      refreshCurrentTab(true);
      return;
    }
    if (e.key === "Escape" && !settingsDialog.open && !paletteDialog.open) {
      const drawer = $("activity-drawer");
      if (drawer && !drawer.classList.contains("hidden")) {
        drawer.classList.add("hidden");
      }
    }
  });

  applyI18nAndTheme(false);
  switchConnectionsTab(state.connTab);
  refreshCurrentTab(true);
  setInterval(() => {
    if (state.tab === "overview") refreshOverview();
    else if (state.tab === "activity") refreshActivity(false);
    else if (state.tab === "messages") refreshMessages(false);
  }, 3000);
})();

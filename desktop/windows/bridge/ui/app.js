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
      "permissions.grant_files": "授予文件访问",
      "permissions.shell_title": "本机 Shell 执行 (bash / run_checks)",
      "permissions.shell_desc": "通过 Git Bash 或 PowerShell 在 Windows Job Object 隔离中执行非交互命令，超时或取消自动回收整个子进程树。",
      "permissions.platform_note_title": "Windows 平台能力范围",
      "permissions.platform_note": "本机文件读写与批量搜索、Shell 执行、隧道守护及双向 Host Messages 在 Windows 上完整原生运行。依赖 macOS TCC 与钥匙串的桌面视觉控制及专用浏览器委托保持仅 macOS 可用（在 Windows 上默认 fail-closed）。",
      "connections.title": "连接与隧道",
      "connections.subtitle": "管理本地 codebridged.exe 守护进程、远端隧道及本地 MCP stdio 接入。",
      "connections.tunnel_title": "远端隧道",
      "connections.save_tunnel": "保存并切换隧道",
      "connections.local_mcp": "本地 MCP 客户端配置",
      "connections.local_mcp_desc": "在 Windows 的 Claude Desktop、Cursor 或 Windsurf 中使用以下 stdio 配置：",
      "connections.logs_title": "守护进程日志",
      "settings.title": "设置",
      "settings.language": "界面语言",
      "settings.language_desc": "立即切换中文或英文界面。",
      "settings.theme": "外观主题",
      "settings.theme_desc": "深色或浅色桌面主题。",
      "settings.dark": "深色",
      "settings.light": "浅色",
      "settings.autostart": "开机自动启动",
      "settings.autostart_desc": "写入当前用户的 Windows 启动项 (HKCU\\...\\Run)。",
      "settings.open_data": "打开数据目录",
      "settings.open_logs": "打开日志目录",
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
      "permissions.grant_files": "Grant Native Files",
      "permissions.shell_title": "Shell Execution (bash / run_checks)",
      "permissions.shell_desc": "Executes non-interactive commands via Git Bash or PowerShell inside a Windows Job Object with automatic process-tree cleanup.",
      "permissions.platform_note_title": "Windows Capability Scope",
      "permissions.platform_note": "Native Files, fast batch tools, Shell Execution, Tunnel supervision, and bidirectional Host Messages run natively on Windows. macOS TCC Computer Control and Keychain Browser Delegation remain macOS-only and fail closed on Windows.",
      "connections.title": "Connections & Tunnel",
      "connections.subtitle": "Manage the local codebridged.exe daemon, remote tunnel, and local MCP stdio clients.",
      "connections.tunnel_title": "Remote Tunnel",
      "connections.save_tunnel": "Save & Apply Tunnel",
      "connections.local_mcp": "Local MCP Client Config",
      "connections.local_mcp_desc": "Use this stdio entry in Claude Desktop, Cursor, or Windsurf on Windows:",
      "connections.logs_title": "Daemon Logs",
      "settings.title": "Settings",
      "settings.language": "Language",
      "settings.language_desc": "Switch interface language immediately.",
      "settings.theme": "Appearance",
      "settings.theme_desc": "Dark or Light desktop workspace theme.",
      "settings.dark": "Dark",
      "settings.light": "Light",
      "settings.autostart": "Launch at Windows Sign-in",
      "settings.autostart_desc": "Registers CodeBridge under HKCU\\...\\Run.",
      "settings.open_data": "Open Data Folder",
      "settings.open_logs": "Open Logs Folder",
    },
  };

  let state = {
    lang: localStorage.getItem("cb_lang") || ((navigator.language || "").startsWith("zh") ? "zh" : "en"),
    theme: localStorage.getItem("cb_theme") || "dark",
    tab: "overview",
    overview: null,
    selectedChannel: "",
    customChannels: JSON.parse(localStorage.getItem("cb_channels") || '["default","core","cognitive"]'),
    msgDir: "",
    expandedMessages: new Set(),
    selectedCallID: "",
    isComposing: false,
    lastMsgSignature: "",
    lastActivitySignature: "",
  };

  const t = (k) => (I18N[state.lang] && I18N[state.lang][k]) || I18N.en[k] || k;
  const $ = (id) => document.getElementById(id);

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

  function applyI18nAndTheme() {
    document.documentElement.dataset.theme = state.theme;
    document.documentElement.lang = state.lang === "zh" ? "zh-CN" : "en";
    document.querySelectorAll("[data-i18n]").forEach((el) => {
      el.textContent = t(el.dataset.i18n);
    });
    $("set-lang").value = state.lang;
    $("set-theme").value = state.theme;
    if (appVersion) $("brand-version").textContent = appVersion;
  }

  function switchTab(tab) {
    state.tab = tab;
    document.querySelectorAll(".nav-item").forEach((b) => b.classList.toggle("active", b.dataset.tab === tab));
    document.querySelectorAll(".view").forEach((v) => v.classList.toggle("active", v.id === `view-${tab}`));
    refreshCurrentTab(true);
  }

  async function refreshOverview() {
    try {
      const ov = await api("/api/overview");
      state.overview = ov;
      const connected = Boolean(ov.connected);
      const tunnelState = ov.tunnel?.state || (ov.tunnel?.configured ? "stopped" : "not_configured");
      $("sidebar-dot").className = "status-dot " + (connected ? "ok" : "err");
      $("sidebar-daemon-title").textContent = connected ? t("daemon.running") : t("daemon.stopped");
      $("sidebar-tunnel-sub").textContent = `Tunnel: ${tunnelState}`;
      $("set-autostart").checked = Boolean(ov.autostart);

      const projects = Array.isArray(ov.projects) ? ov.projects : (ov.projects?.projects || []);
      const filesGrants = (ov.files_trust?.grants || []).filter((g) => !g.revoked_at);
      const shellGrants = (ov.shell_trust?.grants || []).filter((g) => !g.revoked_at);
      const stats = ov.activity_summary?.stats || {};
      const subs = (ov.subscriptions?.subscriptions || []).filter((s) => !s.expired);

      $("ov-status-pill").textContent = connected ? (ov.health?.status || "ok") : "offline";
      $("ov-status-pill").className = "pill " + (connected ? "ok" : "err");

      $("overview-kpis").innerHTML = [
        { label: state.lang === "zh" ? "MCP 总调用" : "Total Calls", val: stats.total_count || 0, sub: fmtTok(stats.total_tokens || 0) },
        { label: state.lang === "zh" ? "已注册项目" : "Projects", val: projects.length, sub: state.lang === "zh" ? "已授权根目录" : "Registered roots" },
        { label: state.lang === "zh" ? "活跃授权" : "Active Grants", val: filesGrants.length + shellGrants.length, sub: `Files ${filesGrants.length} · Shell ${shellGrants.length}` },
        { label: state.lang === "zh" ? "消息订阅" : "Subscriptions", val: subs.length, sub: `Tunnel ${tunnelState}` },
      ].map((k) => `<div class="kpi-card"><div class="kpi-label">${esc(k.label)}</div><div class="kpi-val">${esc(k.val)}</div><div class="kpi-sub">${esc(k.sub)}</div></div>`).join("");

      $("ov-host-kv").innerHTML = [
        ["Daemon PID", ov.health?.pid || ov.daemon?.pid || "—"],
        ["Version", ov.health?.daemon_version || ov.version || "—"],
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

  function renderCallRowHTML(c, selectable = true) {
    const ok = c.status === "ok";
    const tok = Number(c.est_args_tokens || 0) + Number(c.est_result_tokens || 0);
    const dot = ok ? '<span class="status-dot ok"></span>' : '<span class="status-dot err"></span>';
    const sel = selectable && state.selectedCallID === c.call_id ? " selected" : "";
    return `<div class="call-row${sel}" data-call-id="${esc(c.call_id)}">
      ${dot}
      <span class="call-tool">${esc(c.tool_name)}</span>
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
      if (search) q.set("query", search);
      if (st) q.set("status", st);
      const data = await api(`/api/activity?${q.toString()}`);
      const items = (data.items || []).slice().reverse(); // chronological: newest at bottom
      const s = data.stats || {};
      $("activity-stats-bar").textContent = `${s.total_count || items.length} calls · ${s.ok_count || 0} OK · ${s.error_count || 0} err · avg ${s.avg_duration_ms || 0} ms · ${fmtTok(s.total_tokens || 0)}`;
      const sig = JSON.stringify(items.map((x) => [x.id, x.status, x.duration_ms]));
      if (sig === state.lastActivitySignature && !force) return;
      state.lastActivitySignature = sig;
      const list = $("activity-list");
      const nearBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 90;
      list.innerHTML = items.length
        ? items.map((c) => renderCallRowHTML(c, true)).join("")
        : `<div class="empty-state">${state.lang === "zh" ? "暂无匹配的工具调用记录" : "No matching tool calls."}</div>`;
      list.querySelectorAll(".call-row").forEach((row) => {
        row.addEventListener("click", () => openActivityDetail(row.dataset.callId));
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
      ${isLong ? `<button class="link-btn msg-toggle" data-mid="${esc(m.message_id)}">${expanded ? (state.lang === "zh" ? "收起" : "Collapse") : (state.lang === "zh" ? `展开全部 (${fullText.length} 字符)` : `Show full (${fullText.length} chars)`)}</button>` : ""}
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

      // Update channel list cleanly
      const counts = {};
      for (const ch of state.customChannels) counts[ch] = 0;
      for (const m of msgs) {
        const ch = m.channel || "default";
        counts[ch] = (counts[ch] || 0) + 1;
      }
      const chNames = Array.from(new Set([...state.customChannels, ...Object.keys(counts)]));
      $("channel-list").innerHTML =
        `<button class="channel-btn${state.selectedChannel === "" ? " active" : ""}" data-ch=""><span>★ ${esc(t("common.all"))}</span><span>${msgs.length}</span></button>` +
        chNames.map((ch) => `<button class="channel-btn${state.selectedChannel === ch ? " active" : ""}" data-ch="${esc(ch)}"><span># ${esc(ch)}</span><span>${counts[ch] || ""}</span></button>`).join("");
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
            <button class="btn danger sm sub-del" data-sub-id="${esc(s.id)}">✕</button>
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
      $("projects-list").innerHTML = list.length
        ? list.map((p) => `<div class="card">
            <div class="card-head">
              <div><strong>${esc(p.name)}</strong> <span class="muted">${esc(p.project_id)}</span></div>
              <div class="header-actions">
                <button class="btn secondary sm proj-rename" data-pid="${esc(p.project_id)}" data-name="${esc(p.name)}">${state.lang === "zh" ? "重命名" : "Rename"}</button>
                <button class="btn danger sm proj-arch" data-pid="${esc(p.project_id)}">${state.lang === "zh" ? "移除" : "Remove"}</button>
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

  async function refreshPermissions() {
    const caller = $("perm-caller").value;
    try {
      const data = await api(`/api/permissions?caller_class=${encodeURIComponent(caller)}`);
      const liveFiles = (data.files?.grants || []).filter((g) => !g.revoked_at);
      $("perm-files-pill").textContent = liveFiles.length ? (state.lang === "zh" ? "已授权" : "Active") : (state.lang === "zh" ? "未授权" : "Not Granted");
      $("perm-files-pill").className = "pill " + (liveFiles.length ? "ok" : "warn");
      $("perm-files-body").innerHTML = liveFiles.length
        ? liveFiles.map((g) => `<div class="sub-item">
            <div><strong>${esc((g.roots || []).join(", "))}</strong> · ${esc((g.actions || []).join(", "))}</div>
            <button class="btn danger sm rev-file" data-gid="${esc(g.grant_id)}">${state.lang === "zh" ? "撤销" : "Revoke"}</button>
          </div>`).join("")
        : `<div class="muted">${esc(data.files_error || (state.lang === "zh" ? "当前无有效文件授权" : "No active Native Files grant."))}</div>`;
      $("perm-files-body").querySelectorAll(".rev-file").forEach((b) => {
        b.addEventListener("click", async () => {
          try {
            await api("/api/permissions/files/revoke", { method: "POST", body: { grant_id: b.dataset.gid } });
            showToast("Revoked");
            refreshPermissions();
          } catch (e) { showToast(e.message); }
        });
      });

      const liveShell = (data.shell?.grants || []).filter((g) => !g.revoked_at);
      $("perm-shell-pill").textContent = liveShell.length ? (state.lang === "zh" ? "已授权" : "Active") : (state.lang === "zh" ? "未授权" : "Not Granted");
      $("perm-shell-pill").className = "pill " + (liveShell.length ? "ok" : "warn");
      $("perm-shell-body").innerHTML = liveShell.length
        ? liveShell.map((g) => `<div class="sub-item">
            <div><strong>Shell Access</strong> · scope: ${esc(g.scope || "full")} · ${esc(g.grant_id)}</div>
            <button class="btn danger sm rev-shell" data-gid="${esc(g.grant_id)}">${state.lang === "zh" ? "撤销" : "Revoke"}</button>
          </div>`).join("")
        : `<button class="btn primary" id="btn-grant-shell">${state.lang === "zh" ? "授予 Shell 执行权限" : "Grant Shell Access"}</button>`;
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
            await api("/api/permissions/shell/grant", { method: "POST", body: { caller_class: caller, confirm_full_user_shell: true } });
            showToast("Shell Access granted");
            refreshPermissions();
          } catch (e) { showToast(e.message); }
        });
      }
    } catch (e) {
      showToast(e.message);
    }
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
      const [tun, logs] = await Promise.all([
        api("/api/tunnel").catch((e) => ({ state: "offline", last_error: e.message })),
        api("/api/logs").catch(() => ({ text: "" })),
      ]);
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

  // Event wiring
  document.querySelectorAll(".nav-item").forEach((b) => b.addEventListener("click", () => switchTab(b.dataset.tab)));
  document.querySelectorAll("[data-jump]").forEach((b) => b.addEventListener("click", () => switchTab(b.dataset.jump)));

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

  $("perm-caller").addEventListener("change", refreshPermissions);
  $("btn-perm-refresh").addEventListener("click", refreshPermissions);
  $("btn-perm-files-grant").addEventListener("click", async () => {
    const roots = $("perm-files-roots").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
    const actions = Array.from(document.querySelectorAll(".perm-act:checked")).map((c) => c.value);
    if (!roots.length) return showToast("Enter at least one folder path");
    try {
      await api("/api/permissions/files/grant", {
        method: "POST",
        body: {
          caller_class: $("perm-caller").value,
          roots,
          actions,
          confirm_broad: roots.includes("/") || roots.some((r) => /^[a-zA-Z]:\\?$/.test(r)),
        },
      });
      showToast("Native Files grant activated");
      refreshPermissions();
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

  $("btn-copy-mcp").addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText($("mcp-snippet").textContent);
      showToast(t("common.copied"));
    } catch { showToast("Copy failed"); }
  });
  $("btn-open-data").addEventListener("click", () => api("/api/settings/open-folder", { method: "POST", body: { target: "data" } }).catch((e) => showToast(e.message)));
  $("btn-open-logs").addEventListener("click", () => api("/api/settings/open-folder", { method: "POST", body: { target: "logs" } }).catch((e) => showToast(e.message)));
  $("btn-logs-refresh").addEventListener("click", refreshConnections);

  // Settings modal
  $("btn-open-settings").addEventListener("click", () => $("settings-modal").classList.remove("hidden"));
  $("btn-close-settings").addEventListener("click", () => $("settings-modal").classList.add("hidden"));
  $("settings-modal").addEventListener("click", (e) => { if (e.target === $("settings-modal")) $("settings-modal").classList.add("hidden"); });
  $("set-lang").addEventListener("change", (e) => {
    state.lang = e.target.value;
    localStorage.setItem("cb_lang", state.lang);
    applyI18nAndTheme();
    refreshCurrentTab(true);
  });
  $("set-theme").addEventListener("change", (e) => {
    state.theme = e.target.value;
    localStorage.setItem("cb_theme", state.theme);
    applyI18nAndTheme();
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

  applyI18nAndTheme();
  refreshCurrentTab(true);
  setInterval(() => {
    if (state.tab === "overview") refreshOverview();
    else if (state.tab === "activity") refreshActivity(false);
    else if (state.tab === "messages") refreshMessages(false);
  }, 3000);
})();

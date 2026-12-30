(() => {
  const token = document.querySelector('meta[name="codebridge-token"]')?.content || "";
  const appVersion = document.querySelector('meta[name="codebridge-version"]')?.content || "";
  const platformName = document.querySelector('meta[name="codebridge-platform"]')?.content || "windows";
  const authMode = document.querySelector('meta[name="codebridge-auth-mode"]')?.content || "desktop_token";
  const isLinux = platformName === "linux";
  const isMac = platformName === "darwin";
  const isSessionAuth = authMode === "session";

  const initialPasswordPath = isLinux
    ? "~/.config/CodeBridge/web-admin-initial.txt"
    : (isMac ? "~/Library/Application Support/CodeBridge/web-admin-initial.txt" : "%APPDATA%\\CodeBridge\\web-admin-initial.txt");

  const I18N = {
    zh: {
      "nav.workspace": "工作区",
      "nav.overview": "总览",
      "nav.activity": "会话日志",
      "nav.messages": "消息通道",
      "nav.projects": "项目",
      "nav.system": "系统",
      "nav.hub": "Hub 管理",
      "nav.permissions": "权限与安全",
      "nav.connections": "连接与隧道",
      "common.refresh": "刷新",
      "common.all": "全部",
      "common.copy": "复制",
      "common.copied": "已复制",
      "common.save": "保存",
      "common.cancel": "取消",
      "common.confirm": "确认",
      "common.edit": "编辑",
      "common.delete": "删除",
      "common.close": "关闭",
      "common.revoke": "撤销配对",
      "common.logs": "查看日志",
      "common.reconnect": "重连",
      "common.configure": "去配置",
      "auth.subtitle": "输入管理密码以访问此节点控制台。",
      "auth.password_label": "管理密码",
      "auth.show_pw": "显示",
      "auth.hide_pw": "隐藏",
      "auth.sign_in": "登录",
      "auth.help": `首次启动会生成随机密码并写入 ${initialPasswordPath}（0600 权限）。可通过 codebridged web set-password 或设置修改。`,
      "daemon.start": "启动服务",
      "daemon.stop": "停止服务",
      "daemon.restart": "重启服务",
      "daemon.running": "后台服务运行中",
      "daemon.stopped": "后台服务未连接",
      "overview.title": "总览",
      "overview.subtitle": isLinux ? "Linux 无头节点状态、Hub 连接与实时 MCP 调用概览。" : (isMac ? "macOS 本机节点状态、Hub 连接与实时 MCP 调用概览。" : "Windows 本机宿主服务、隧道连接与实时 MCP 调用概览。"),
      "overview.host_status": "本机运行状态",
      "overview.host_status_sub": "运行身份、版本与套接字绑定",
      "overview.quick_actions": "快捷入口",
      "overview.quick_actions_sub": "直达常用管理面板",
      "overview.qa_hub": "管理受管主机、名称、备注与配对码",
      "overview.qa_permissions": "管理本机文件与 Shell 执行授权",
      "overview.qa_projects": "注册本机与受管主机目录并管理会话",
      "overview.qa_connections": "HTTP MCP、Cloudflare、已连接应用与导出",
      "overview.recent_calls": "最近 MCP 调用",
      "overview.recent_calls_sub": "本节点审计账本中的最新工具调用记录",
      "overview.view_all": "查看全部 →",
      "activity.title": "会话日志",
      "activity.stream_all": "全部会话流",
      "activity.live": "实时刷新",
      "activity.clear_all": "清空日志",
      "activity.all_hosts": "全部主机",
      "activity.all_principals": "全部端点",
      "activity.all_clients": "全部应用",
      "activity.all_status": "全部状态",
      "activity.hosts_sec": "主机",
      "activity.connected_apps": "已连接应用",
      "activity.other_sources": "其他调用来源",
      "activity.sessions_by_time": "按时间会话",
      "activity.token_stats": "Token 统计",
      "activity.telemetry_title": "MCP 负载 Token 统计",
      "activity.telemetry_disclaimer": "按原始未截断 MCP 载荷估算，非云端账单",
      "activity.telemetry_total": "累计 Token (估)",
      "activity.telemetry_avg_peak": "单次均值 / 峰值",
      "activity.telemetry_payload": "原始载荷流量",
      "activity.telemetry_health": "均耗 / 成功率",
      "activity.telemetry_trend": "近期负载趋势",
      "activity.telemetry_breakdown": "工具 Token 分布 (点击筛选)",
      "activity.telemetry_table": "查看原始数据表",
      "activity.host_filter_prefix": "主机",
      "activity.client_filter_prefix": "应用",
      "activity.tool_filter_prefix": "工具",
      "activity.session_filter_prefix": "会话",
      "activity.reset_filters": "重置筛选",
      "activity.clear_confirm_title": "清空会话日志",
      "activity.clear_confirm_body": "确认永久删除全部匹配的 MCP 工具调用记录？",
      "activity.delete_one_title": "删除日志记录",
      "activity.delete_one_body": "确认删除这条工具调用审计记录？",
      "activity.load_more": "加载更早日志",
      "activity.order_asc": "按时间正序（最新在底，与 macOS 一致）",
      "activity.order_desc": "按时间倒序（最新在顶）",
      "activity.show_full": "显示完整内容",
      "messages.channels": "消息频道",
      "messages.sent": "已发送",
      "messages.received": "已收到",
      "messages.clear": "清空频道",
      "messages.send": "发送",
      "messages.empty": "当前频道暂无消息",
      "projects.title": "项目",
      "projects.subtitle": "已登记在本机与配对 Hub 主机上的项目目录与会话。",
      "projects.add_title": "注册项目目录",
      "projects.add_hint": "可点击浏览选择已授权文件夹，或直接输入绝对路径。",
      "projects.browse": "浏览目录…",
      "projects.writable": "允许写入",
      "projects.add": "注册项目",
      "projects.all_hosts": "全部主机",
      "projects.sessions": "会话",
      "projects.new_session": "新建会话",
      "projects.no_sessions": "暂无活跃会话",
      "projects.remove_confirm_title": "移除项目登记",
      "projects.remove_confirm_body": "确认从 CodeBridge 移除此项目登记？（不会删除磁盘文件）",
      "projects.empty": "尚未注册项目，可点击「浏览目录…」或输入路径添加。",
      "projects.path_required": "请先选择或输入目录绝对路径。",
      "dir.title": "选择目录",
      "dir.show_hidden": "显示隐藏目录",
      "dir.selected": "已选目录",
      "dir.select_btn": "选择此目录",
      "dir.empty": "当前目录下没有子文件夹（可直接点击「选择此目录」使用当前目录）。",
      "dir.no_match": "没有匹配筛选条件的文件夹。",
      "dir.loading": "正在加载目录…",
      "dir.truncated": "已显示前 300 个文件夹，可使用筛选快速定位。",
      "hub.title": "Hub 管理",
      "hub.subtitle": "管理本机与已配对主机，支持修改自定义主机名、备注、生成配对码及按主机查看日志。",
      "hub.generate_code": "生成配对码",
      "hub.enroll_banner_title": "一次性配对码（仅显示一次）",
      "hub.enroll_code_label": "配对码",
      "hub.enroll_cmd_label": "Linux 接入命令",
      "hub.setup_notice_title": "自带 Hub 当前未接受远程主机接入",
      "hub.setup_notice_body": "请前往「连接与隧道 → 内置 HTTP MCP」启用服务并打开「允许其他主机接入」。",
      "hub.configure_embedded": "配置内置 HTTP MCP",
      "hub.managed_hosts": "受管主机",
      "hub.managed_hosts_sub": "重命名主机、添加备注、查看能力或撤销远程配对",
      "hub.outbound_title": "出站远程 Hub 连接",
      "hub.outbound_sub": "当本节点作为下级主机连接到其他 Hub 时的状态",
      "hub.edit_host_title": "编辑主机名与备注",
      "hub.reported_name": "上报主机名",
      "hub.custom_name_label": "自定义主机名",
      "hub.note_label": "备注",
      "hub.local_badge": "本机",
      "hub.allow_computer_desc": "配对时向远程 Hub 广告桌面控制能力",
      "hub.empty_hosts": "暂未发现受管主机。",
      "hub.revoke_confirm_title": "撤销主机配对",
      "hub.revoke_confirm_body": "确认撤销该远程主机的配对凭据？对方需要重新使用配对码接入。",
      "permissions.title": "权限与安全",
      "permissions.subtitle": "显式授权的本机文件与 Shell 执行边界，随时可一键撤销。",
      "permissions.files_title": "本机文件访问 (Native Files)",
      "permissions.files_sub": "允许访问的绝对目录与读写操作集合",
      "permissions.roots_label": "授权目录路径（每行一个绝对路径，或填写 / 授权全主机）",
      "permissions.roots_required": (isLinux || isMac) ? "请至少填写一个目录路径（例如 /data/projects 或 /）。" : "请至少填写一个目录路径（例如 C:\\Users\\you\\Projects 或 /）。",
      "permissions.grant_files": "授予文件访问",
      "permissions.shell_title": "本机 Shell 执行 (bash / run_checks)",
      "permissions.shell_desc": isLinux ? "在 Linux 进程组隔离中执行非交互 bash/sh 命令，超时或取消自动回收子进程树。" : (isMac ? "在 macOS 进程组隔离中执行非交互 zsh/bash 命令，超时或取消自动回收子进程树。" : "在 Windows Job Object 隔离中执行非交互命令，超时或取消自动回收子进程树。"),
      "permissions.platform_note_title": isLinux ? "Linux 平台能力范围" : (isMac ? "macOS 平台能力范围" : "Windows 平台能力范围"),
      "permissions.platform_note": isLinux ? "本机文件读写、批量搜索、Shell 执行、多机 Hub 接入/托管及双向 Host Messages 在 Linux 上原生运行。macOS TCC 桌面控制与钥匙串浏览器委托保持仅 macOS 可用（fail-closed）。" : (isMac ? "本机文件、Shell、多机 Hub、Cloudflare 隧道及桌面控制均在 macOS 原生运行。TCC 桌面与浏览器授权请在原生 CodeBridge.app 内完成。" : "本机文件读写、批量搜索、Shell 执行、隧道守护及双向 Host Messages 在 Windows 上原生运行。macOS TCC 桌面控制与钥匙串浏览器委托保持仅 macOS 可用。"),
      "connections.title": "连接与隧道",
      "connections.subtitle": "按需配置 Muse、Gemini、ChatGPT、Claude、Cursor、Cloudflare 隧道或多台设备接入。",
      "connections.tab.http": "内置 HTTP MCP",
      "connections.tab.apps": "已连接应用",
      "connections.tab.cloudflare": "Cloudflare 隧道",
      "connections.tab.hub": "Hub / 隧道",
      "connections.tab.export": "插件与导出",
      "connections.embedded_title": "内置 HTTP MCP 服务",
      "connections.embedded_desc": "在 codebridged 内直接提供带鉴权的 Streamable HTTP (/mcp) 与 Legacy SSE (/sse) 通用 MCP 入口，支持 Muse、Gemini、Claude、Cursor 与 Antigravity。默认关闭，绝不暴露无鉴权端口。",
      "connections.open_page": "打开页面",
      "connections.view_connected_apps": "查看已连接应用 →",
      "connections.params_title": "服务参数配置",
      "connections.params_sub": "监听地址、鉴权模式、多机 Hub 接入与工具 Schema 配置",
      "connections.embedded_enable": "启用内置 HTTP MCP 服务",
      "connections.embedded_enable_desc": "开启本地 /mcp 与 /sse 协议服务",
      "connections.listen_label": "监听地址",
      "connections.listen_desc": "经 Cloudflare 或反向代理暴露时推荐监听回环地址",
      "connections.public_url_label": "公网 HTTPS 地址（可选）",
      "connections.public_url_desc": "用于生成 OAuth Issuer 与客户端接入地址",
      "connections.auth_mode_label": "鉴权模式",
      "connections.auth_mode_desc": "Bearer 令牌、OAuth 2.1 或双模式兼容",
      "connections.embedded_peers": "允许其他主机接入（自带 Hub 模式）",
      "connections.embedded_peers_desc": "开启 /hub/v1/connect 接受其他节点的反向配对连接",
      "connections.stateless_label": "无状态 HTTP 模式",
      "connections.stateless_desc": "允许客户端重连后无需粘性会话继续调用 MCP",
      "connections.allow_computer_label": "允许桌面控制工具",
      "connections.allow_computer_desc": "向远程 AI 暴露来自 macOS 节点的 computer_* 工具",
      "connections.schema_profile_label": "工具 Schema 配置",
      "connections.schema_profile_desc": "控制面向不同 AI 客户端的 JSON Schema 兼容格式",
      "connections.save_embedded": "应用配置",
      "connections.oauth_title": "OAuth 2.1 授权配置",
      "connections.oauth_sub": "授权同意页账号密码，以及用于 Gemini / ChatGPT 的静态 OAuth 客户端",
      "connections.oauth_user_label": "OAuth 管理用户名",
      "connections.oauth_user_desc": "在浏览器 OAuth 同意页面登录使用的用户名",
      "connections.oauth_pass_label": "新 OAuth 密码",
      "connections.oauth_pass_desc": "留空则保留现有密码",
      "connections.oauth_save_creds": "保存 OAuth 凭据",
      "connections.oauth_create_title": "创建静态 OAuth 客户端",
      "connections.oauth_create_btn": "创建 OAuth 客户端",
      "connections.oauth_secret_once": "OAuth 客户端凭据（仅显示一次，请立即复制）",
      "connections.bearer_title": "Bearer 令牌与客户端配置",
      "connections.bearer_sub": "生成或轮换令牌并复制 HTTP MCP JSON 配置",
      "connections.scope_local": "仅本机 (local_mcp)",
      "connections.scope_remote": "远程 / 多机 (remote_ai)",
      "connections.rotate_token": "生成 / 轮换令牌",
      "connections.one_time_token": "Bearer 令牌（仅显示一次，请立即复制）",
      "connections.http_json": "HTTP MCP 客户端配置",
      "connections.cf_title": "Cloudflare 隧道",
      "connections.cf_desc": "通过 cloudflared 将内置 HTTP MCP 与 /hub/v1/connect 暴露到固定 HTTPS 域名。",
      "connections.cf_enable": "启用 Cloudflare 隧道",
      "connections.cf_save": "应用 Cloudflare 配置",
      "connections.hub_title": "通用远程 MCP Hub（出站连接）",
      "connections.hub_desc": "通过出站 WebSocket 将本机接入其他部署的 Hub 节点。",
      "connections.hub_pair": "配对并连接",
      "connections.hub_disconnect": "断开连接",
      "connections.tunnel_title": "OpenAI 远端隧道",
      "connections.tunnel_sub": "传统 OpenAI Secure MCP Tunnel 配置",
      "connections.save_tunnel": "保存并切换隧道",
      "connections.local_mcp": "本地 MCP 客户端配置",
      "connections.local_mcp_desc": "在本机的 Claude、Cursor、Codex 或其他 MCP 客户端中使用以下 stdio 配置：",
      "connections.logs_title": "服务日志",
      "apps.title": "已连接应用与 OAuth 客户端",
      "apps.subtitle": "合并展示当前在线的 MCP/SSE 会话与已配对 OAuth 应用，支持备注、查日志与撤销。",
      "apps.empty": "暂未发现已连接应用或 OAuth 客户端。",
      "apps.online": "在线",
      "apps.authorized": "已授权",
      "apps.pending": "待授权",
      "apps.edit_note": "编辑备注",
      "apps.edit_title": "编辑应用名称与备注",
      "apps.name_label": "显示名称",
      "apps.note_label": "账号 / 备注",
      "apps.revoke": "撤销授权",
      "apps.revoke_confirm_title": "撤销应用授权",
      "apps.revoke_confirm_body": "确认删除并撤销该 OAuth 客户端的授权与活跃会话？",
      "cf.probe": "延迟测速",
      "cf.probing": "测速中…",
      "cf.config_title": "隧道参数配置",
      "cf.config_sub": "Token 以 0600 权限原子保存至本地私钥目录，不会在页面回显。",
      "cf.enable_desc": "与内置 HTTP MCP 协同托管 cloudflared 进程",
      "cf.mode_label": "隧道模式",
      "cf.mode_desc": "固定域名 Named Tunnel 或临时 trycloudflare.com",
      "cf.url_label": "公网 HTTPS 域名",
      "cf.url_desc": "在 Cloudflare Zero Trust 绑定的永久域名",
      "cf.token_label": "Tunnel Token",
      "cf.token_desc": "可直接粘贴 Token 或完整 cloudflared 安装命令；留空保持不变",
      "cf.has_token": "已配置 Token",
      "cf.protocol_label": "传输协议",
      "cf.protocol_desc": "UDP 受限网络可强制使用 HTTP/2",
      "cf.edge_ip_label": "边缘 IP 版本",
      "cf.edge_ip_desc": "固定连接 Cloudflare 边缘节点使用的 IP 协议栈",
      "cf.proxy_label": "上游代理 URL（可选）",
      "cf.proxy_desc": "例如 http://127.0.0.1:8080",
      "cf.binary_label": "cloudflared 路径（可选）",
      "cf.binary_desc": "留空则自动从 PATH 查找",
      "export.title": "客户端导出包",
      "export.subtitle": "直接从本 Hub 生成并下载 Gemini Skills ZIP 与 ChatGPT 插件归档。",
      "export.gemini_desc": "独立 SKILL.md + references/*.md 压缩包，适用于 Gemini Web 与 Muse 技能上传。",
      "export.unified_desc": "统一应用绑定包（不含硬编码 mcp.json）。",
      "export.plugin_desc": "完整 V2 插件包（包含绑定公网 /mcp 地址的 mcp.json 与 .mcp.json）。",
      "export.download": "生成并下载",
      "export.chrome_ext.title": "Gemini 网页版自动允许 Chrome 扩展",
      "export.chrome_ext.subtitle": "自动点击 Gemini 网页版中 CodeBridge MCP 的确认弹窗（优先「始终允许」，智能降级「允许一次」），支持黑名单、暂停与浮层提示。",
      "export.chrome_ext.download_zip": "下载扩展 ZIP",
      "export.chrome_ext.copy_chrome_url": "复制 chrome://extensions/",
      "export.chrome_ext.cli_label": "终端一键部署（自动安装到固定目录，升级免换扩展 ID）",
      "export.chrome_ext.copy_cmd": "复制命令",
      "export.chrome_ext.steps": "步骤：1. 点击上方「下载扩展 ZIP」解压到固定目录，或复制终端命令一键安装；2. 在 Chrome 打开 chrome://extensions/ → 开启右上角「开发者模式」→ 点「加载已解压的扩展程序」（后续升级只需重跑并在扩展页点刷新图标）。",
      "settings.title": "设置",
      "settings.language": "界面语言",
      "settings.language_desc": "立即切换中文或英文界面。",
      "settings.theme": "外观主题",
      "settings.theme_desc": "跟随系统、深色或浅色主题。",
      "settings.system": "跟随系统",
      "settings.dark": "深色",
      "settings.light": "浅色",
      "settings.autostart": "开机自动启动",
      "settings.autostart_desc": "写入当前用户启动项。",
      "settings.password_title": "管理密码",
      "settings.password_desc": "修改 Web 控制台登录密码，其他已登录会话将立即失效。",
      "settings.pw_current": "当前密码",
      "settings.pw_new": "新密码（至少 8 位）",
      "settings.pw_update": "更新密码",
      "settings.sign_out": "退出登录",
      "settings.open_data": "打开数据目录",
      "settings.open_logs": "打开日志目录",
      "sidebar.toggle": "切换侧边栏",
      "palette.trigger": "快速跳转",
      "palette.title": "快速跳转与命令",
      "palette.placeholder": "搜索页面、主机、通道、项目或操作…",
      "palette.empty": "没有匹配的命令",
      "palette.cat.nav": "导航",
      "palette.cat.hosts": "主机",
      "palette.cat.channels": "连接通道",
      "palette.cat.projects": "项目",
      "palette.cat.actions": "操作",
      "palette.action.refresh": "刷新当前视图",
      "palette.action.settings": "打开设置",
      "palette.action.sidebar": "折叠或展开侧边栏",
      "palette.action.theme": "切换深浅外观",
      "palette.action.restart": "重启后台服务",
      "palette.action.check_update": "检查版本更新",
      "update.section_title": "软件更新",
      "update.section_desc": "直接从 GitHub Releases 检查并验证 SHA-256 更新，不消耗 GitHub API 限额。",
      "update.check_btn": "检查更新",
      "update.checking_btn": "检查中…",
      "update.apply_btn": "立即更新",
      "update.updating_btn": "更新中…",
      "update.release_notes": "发布说明 ↗",
      "update.status_idle": "点击「检查更新」直接查询 GitHub Release 最新版本。",
      "update.status_checking": "正在直连 GitHub Release 检查最新版本…",
      "update.status_up_to_date": "当前已是最新版本",
      "update.status_ahead": "当前版本领先于最新 Release",
      "update.status_available": "发现新版本",
      "update.status_downloading": "正在从 GitHub Release 下载",
      "update.status_verifying": "正在校验 SHA-256 完整性…",
      "update.status_installing": "正在安装新版本…",
      "update.status_restarting": "更新完成，正在重启服务并重新连接…",
      "update.status_manual": "已下载并校验 SHA-256，当前二进制目录需要 root 权限，请执行下方命令完成升级。",
      "update.no_asset": "该 Release 暂未包含当前系统架构的安装包。",
      "channel.running": "运行中",
      "channel.connected": "已连接",
      "channel.stopped": "已停止",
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
      "nav.hub": "Hub Management",
      "nav.permissions": "Permissions",
      "nav.connections": "Connections & Tunnel",
      "common.refresh": "Refresh",
      "common.all": "All",
      "common.copy": "Copy",
      "common.copied": "Copied",
      "common.save": "Save",
      "common.cancel": "Cancel",
      "common.confirm": "Confirm",
      "common.edit": "Edit",
      "common.delete": "Delete",
      "common.close": "Close",
      "common.revoke": "Revoke",
      "common.logs": "Logs",
      "common.reconnect": "Reconnect",
      "common.configure": "Configure",
      "auth.subtitle": "Enter the admin password to manage this node.",
      "auth.password_label": "Admin Password",
      "auth.show_pw": "Show",
      "auth.hide_pw": "Hide",
      "auth.sign_in": "Sign In",
      "auth.help": `First startup writes a random password to ${initialPasswordPath} (mode 0600). Change it via codebridged web set-password or Settings.`,
      "daemon.start": "Start",
      "daemon.stop": "Stop",
      "daemon.restart": "Restart",
      "daemon.running": "Daemon Running",
      "daemon.stopped": "Daemon Offline",
      "overview.title": "Overview",
      "overview.subtitle": isLinux ? "Headless Linux node status, Hub link, and real-time MCP activity." : (isMac ? "macOS node status, Hub link, and real-time MCP activity." : "Windows host authority, tunnel link, and real-time MCP activity."),
      "overview.host_status": "Host Status",
      "overview.host_status_sub": "Runtime identity, version, and socket bindings",
      "overview.quick_actions": "Quick Actions",
      "overview.quick_actions_sub": "Jump straight to common workflows",
      "overview.qa_hub": "Manage hosts, nicknames, notes & pairing",
      "overview.qa_permissions": "Manage Native Files & Shell grants",
      "overview.qa_projects": "Register folders & manage sessions",
      "overview.qa_connections": "HTTP MCP, Cloudflare, Connected Apps & exports",
      "overview.recent_calls": "Recent MCP Tool Calls",
      "overview.recent_calls_sub": "Latest invocations recorded in this node ledger",
      "overview.view_all": "View all →",
      "activity.title": "Activity",
      "activity.stream_all": "All Session Stream",
      "activity.live": "Live",
      "activity.clear_all": "Clear Logs",
      "activity.all_hosts": "All Hosts",
      "activity.all_principals": "All Endpoints",
      "activity.all_clients": "All Apps",
      "activity.all_status": "All Status",
      "activity.hosts_sec": "Hosts",
      "activity.connected_apps": "Connected Apps",
      "activity.other_sources": "Other Sources",
      "activity.sessions_by_time": "Sessions by Time",
      "activity.token_stats": "Token Stats",
      "activity.telemetry_title": "MCP Payload Token Telemetry",
      "activity.telemetry_disclaimer": "Estimated from untruncated MCP payloads (not cloud billing)",
      "activity.telemetry_total": "Cumulative Token (Est.)",
      "activity.telemetry_avg_peak": "Avg / Peak",
      "activity.telemetry_payload": "Payload Volume",
      "activity.telemetry_health": "Latency / OK",
      "activity.telemetry_trend": "Recent Load Trend",
      "activity.telemetry_breakdown": "Top Tools by Tokens (Click to Filter)",
      "activity.telemetry_table": "View accessible data table",
      "activity.host_filter_prefix": "Host",
      "activity.client_filter_prefix": "App",
      "activity.tool_filter_prefix": "Tool",
      "activity.session_filter_prefix": "Session",
      "activity.reset_filters": "Reset",
      "activity.clear_confirm_title": "Clear Session Logs",
      "activity.clear_confirm_body": "Permanently delete all matching MCP tool call records?",
      "activity.delete_one_title": "Delete Log Entry",
      "activity.delete_one_body": "Delete this tool call audit record?",
      "activity.load_more": "Load Earlier Activity",
      "activity.order_asc": "Chronological (newest at bottom)",
      "activity.order_desc": "Newest first (top)",
      "activity.show_full": "Show full",
      "messages.channels": "Channels",
      "messages.sent": "Sent",
      "messages.received": "Received",
      "messages.clear": "Clear",
      "messages.send": "Send",
      "messages.empty": "No messages in this channel yet.",
      "projects.title": "Projects",
      "projects.subtitle": "Registered project folders and owned sessions across local and paired Hub hosts.",
      "projects.add_title": "Register Project Folder",
      "projects.add_hint": "Browse authorized folders or enter an absolute path directly.",
      "projects.browse": "Browse…",
      "projects.writable": "Writable",
      "projects.add": "Register",
      "projects.all_hosts": "All Hosts",
      "projects.sessions": "Sessions",
      "projects.new_session": "New Session",
      "projects.no_sessions": "No open sessions",
      "projects.remove_confirm_title": "Remove Project Registration",
      "projects.remove_confirm_body": "Remove this project registration from CodeBridge? Files on disk are NOT deleted.",
      "projects.empty": "No projects registered yet. Click Browse… or enter a path above.",
      "projects.path_required": "Choose or enter an absolute directory path first.",
      "dir.title": "Choose Folder",
      "dir.show_hidden": "Show hidden",
      "dir.selected": "Selected",
      "dir.select_btn": "Use This Folder",
      "dir.empty": "No subfolders here. Click Use This Folder to choose the current directory.",
      "dir.no_match": "No folders match your filter.",
      "dir.loading": "Loading folders…",
      "dir.truncated": "Showing first 300 folders. Use filter to narrow down.",
      "hub.title": "Hub Management",
      "hub.subtitle": "Manage local and paired hosts, custom host names, remarks, pairing codes, and logs.",
      "hub.generate_code": "Generate Pairing Code",
      "hub.enroll_banner_title": "One-Time Pairing Code (shown once)",
      "hub.enroll_code_label": "Enrollment Code",
      "hub.enroll_cmd_label": "Linux Pair Command",
      "hub.setup_notice_title": "Embedded Hub Not Accepting Peers",
      "hub.setup_notice_body": "Enable the Embedded HTTP MCP Server and turn on Accept Peer PCs in Connections to pair additional nodes.",
      "hub.configure_embedded": "Configure Embedded HTTP",
      "hub.managed_hosts": "Managed Hosts",
      "hub.managed_hosts_sub": "Rename hosts, add notes, inspect capabilities, or revoke peer pairing",
      "hub.outbound_title": "Outbound Hub Link",
      "hub.outbound_sub": "Status when this node links outward to another Hub",
      "hub.edit_host_title": "Edit Host Name & Note",
      "hub.reported_name": "Reported Name",
      "hub.custom_name_label": "Display Host Name",
      "hub.note_label": "Remark / Note",
      "hub.local_badge": "Local",
      "hub.allow_computer_desc": "Advertise desktop control capabilities when pairing",
      "hub.empty_hosts": "No managed hosts found.",
      "hub.revoke_confirm_title": "Revoke Paired Host",
      "hub.revoke_confirm_body": "Revoke credentials for this peer host? It will need a new pairing code to reconnect.",
      "permissions.title": "Permissions & Security",
      "permissions.subtitle": "Explicit owner-approved Native Files and Shell Execution grants.",
      "permissions.files_title": "Native Files Access",
      "permissions.files_sub": "Allowed directories and read/write actions",
      "permissions.roots_label": "Authorized Folder Paths (one per line, or / for full host)",
      "permissions.roots_required": (isLinux || isMac) ? "Enter at least one folder path (e.g. /data/projects or /)." : "Enter at least one folder path (e.g. C:\\Users\\you\\Projects or /).",
      "permissions.grant_files": "Grant Native Files",
      "permissions.shell_title": "Shell Execution (bash / run_checks)",
      "permissions.shell_desc": isLinux ? "Executes non-interactive bash/sh commands inside isolated Linux process groups with automatic cleanup." : (isMac ? "Executes non-interactive zsh/bash commands inside isolated macOS process groups with automatic cleanup." : "Executes non-interactive commands inside a Windows Job Object with automatic cleanup."),
      "permissions.platform_note_title": isLinux ? "Linux Capability Scope" : (isMac ? "macOS Capability Scope" : "Windows Capability Scope"),
      "permissions.platform_note": isLinux ? "Native Files, fast batch tools, Shell Execution, Hub Link/Hosting, and bidirectional Host Messages run natively on Linux. macOS TCC Computer Control and Keychain Browser Delegation remain macOS-only." : (isMac ? "Native Files, Shell, Hub Link/Hosting, Cloudflare Tunnel, and Desktop Control run natively on macOS." : "Native Files, fast batch tools, Shell Execution, Tunnel supervision, and bidirectional Host Messages run natively on Windows."),
      "connections.title": "Connections & Tunnel",
      "connections.subtitle": "Configure Muse, Gemini, ChatGPT, Claude, Cursor, Cloudflare Tunnel, or paired devices.",
      "connections.tab.http": "Embedded HTTP",
      "connections.tab.apps": "Connected Apps",
      "connections.tab.cloudflare": "Cloudflare",
      "connections.tab.hub": "Hub / Tunnel",
      "connections.tab.export": "Plugins & Export",
      "connections.embedded_title": "Embedded HTTP MCP Server",
      "connections.embedded_desc": "Authenticated Streamable HTTP (/mcp) & Legacy SSE (/sse) for Muse, Gemini, Claude, Cursor, and Antigravity. Disabled by default; never unauthenticated.",
      "connections.open_page": "Open Page",
      "connections.view_connected_apps": "View Connected Apps →",
      "connections.params_title": "Service Parameters",
      "connections.params_sub": "Listener, auth mode, peer hub hosting, and tool schema profile",
      "connections.embedded_enable": "Enable Embedded HTTP MCP Server",
      "connections.embedded_enable_desc": "Starts local HTTP /mcp & /sse endpoints",
      "connections.listen_label": "Listen Address",
      "connections.listen_desc": "Loopback recommended when behind Cloudflare or nginx",
      "connections.public_url_label": "Public HTTPS URL (Optional)",
      "connections.public_url_desc": "Overrides OAuth issuer & client endpoint snippets",
      "connections.auth_mode_label": "Authentication Mode",
      "connections.auth_mode_desc": "Bearer token, OAuth 2.1, or dual mode",
      "connections.embedded_peers": "Accept Peer PCs (Embedded Hub)",
      "connections.embedded_peers_desc": "Expose /hub/v1/connect so other hosts can pair into this node",
      "connections.stateless_label": "Stateless HTTP Mode",
      "connections.stateless_desc": "Allows reconnect-friendly MCP calls without sticky sessions",
      "connections.allow_computer_label": "Allow Computer Control Tools",
      "connections.allow_computer_desc": "Exposes macOS computer_* tools from paired Mac peers",
      "connections.schema_profile_label": "Tool Schema Profile",
      "connections.schema_profile_desc": "Controls JSON schema compatibility across AI clients",
      "connections.save_embedded": "Apply Config",
      "connections.oauth_title": "OAuth 2.1 Configuration",
      "connections.oauth_sub": "Admin sign-in credentials and static OAuth client registration for Gemini / ChatGPT",
      "connections.oauth_user_label": "OAuth Admin Username",
      "connections.oauth_user_desc": "Account entered on the OAuth consent page",
      "connections.oauth_pass_label": "New OAuth Password",
      "connections.oauth_pass_desc": "Leave blank to keep existing password",
      "connections.oauth_save_creds": "Save OAuth Credentials",
      "connections.oauth_create_title": "Create Static OAuth Client",
      "connections.oauth_create_btn": "Create OAuth Client",
      "connections.oauth_secret_once": "OAuth Client Credentials (shown once — copy now)",
      "connections.bearer_title": "Bearer Tokens & Client Config",
      "connections.bearer_sub": "Generate scoped Bearer tokens and copy ready-to-use JSON",
      "connections.scope_local": "Local Machine (local_mcp)",
      "connections.scope_remote": "Remote / Multi-PC (remote_ai)",
      "connections.rotate_token": "Rotate Token",
      "connections.one_time_token": "Bearer Token (shown once — copy now)",
      "connections.http_json": "HTTP MCP Client Config",
      "connections.cf_title": "Cloudflare Tunnel",
      "connections.cf_desc": "Exposes Embedded HTTP MCP & /hub/v1/connect over a permanent HTTPS domain via cloudflared.",
      "connections.cf_enable": "Enable Cloudflare Tunnel",
      "connections.cf_save": "Apply Cloudflare Config",
      "connections.hub_title": "Universal Remote MCP Hub (Outbound Link)",
      "connections.hub_desc": "Pair this host via outbound WebSocket to another CodeBridge Hub.",
      "connections.hub_pair": "Pair & Connect",
      "connections.hub_disconnect": "Disconnect",
      "connections.tunnel_title": "OpenAI Remote Tunnel",
      "connections.tunnel_sub": "Legacy OpenAI Secure MCP Tunnel configuration",
      "connections.save_tunnel": "Save & Apply Tunnel",
      "connections.local_mcp": "Local MCP Client Config",
      "connections.local_mcp_desc": "Use this stdio entry in Claude, Cursor, Codex, or another MCP client:",
      "connections.logs_title": "Service Logs",
      "apps.title": "Connected Apps & OAuth Clients",
      "apps.subtitle": "Unified view of live MCP/SSE sessions and paired OAuth apps with notes, log jumps, and revoke.",
      "apps.empty": "No connected apps or OAuth clients yet.",
      "apps.online": "Online",
      "apps.authorized": "Authorized",
      "apps.pending": "Pending",
      "apps.edit_note": "Edit Note",
      "apps.edit_title": "Edit App Name & Note",
      "apps.name_label": "Display Name",
      "apps.note_label": "Account / Note",
      "apps.revoke": "Revoke",
      "apps.revoke_confirm_title": "Revoke App Authorization",
      "apps.revoke_confirm_body": "Delete this OAuth client and revoke its active sessions?",
      "cf.probe": "Latency Probe",
      "cf.probing": "Probing…",
      "cf.config_title": "Tunnel Parameters",
      "cf.config_sub": "Named tunnel token is saved atomically at mode 0600 and never echoed back.",
      "cf.enable_desc": "Supervises cloudflared alongside Embedded HTTP MCP",
      "cf.mode_label": "Tunnel Mode",
      "cf.mode_desc": "Named permanent domain or temporary trycloudflare.com",
      "cf.url_label": "Public HTTPS Domain",
      "cf.url_desc": "Permanent URL bound in Cloudflare Zero Trust",
      "cf.token_label": "Tunnel Token",
      "cf.token_desc": "Paste token or full cloudflared install command; blank keeps existing",
      "cf.has_token": "Configured",
      "cf.protocol_label": "Transport Protocol",
      "cf.protocol_desc": "Force HTTP/2 if QUIC UDP is throttled",
      "cf.edge_ip_label": "Edge IP Version",
      "cf.edge_ip_desc": "Pin IPv4/IPv6 when connecting to Cloudflare edge",
      "cf.proxy_label": "Upstream Proxy URL (Optional)",
      "cf.proxy_desc": "e.g. http://127.0.0.1:8080",
      "cf.binary_label": "cloudflared Path (Optional)",
      "cf.binary_desc": "Leave blank for automatic PATH lookup",
      "export.title": "Client Package Export",
      "export.subtitle": "Generate and download Gemini Skills ZIPs and ChatGPT plugin bundles directly from this Hub.",
      "export.gemini_desc": "Standalone SKILL.md + references/*.md package for Gemini Web & Muse skills.",
      "export.unified_desc": "App-binding unified bundle without hardcoded mcp.json.",
      "export.plugin_desc": "Full V2 plugin archive with mcp.json & .mcp.json bound to your HTTPS /mcp endpoint.",
      "export.download": "Download Package",
      "export.chrome_ext.title": "Gemini Web Auto-Allow Chrome Extension",
      "export.chrome_ext.subtitle": "Automatically clicks CodeBridge MCP approval prompts on gemini.google.com (\"Always allow\" first, smart fallback to \"Allow once\") with tool blacklist, pause, and live toast.",
      "export.chrome_ext.download_zip": "Download Extension ZIP",
      "export.chrome_ext.copy_chrome_url": "Copy chrome://extensions/",
      "export.chrome_ext.cli_label": "One-Click CLI Deploy (installs to a fixed folder, keeps Extension ID across upgrades)",
      "export.chrome_ext.copy_cmd": "Copy Command",
      "export.chrome_ext.steps": "Steps: 1. Download the ZIP above and unzip to a fixed folder, or run the one-click CLI command; 2. Open chrome://extensions/ in Chrome → enable Developer mode → Load unpacked (for future upgrades, re-run and click Reload).",
      "settings.title": "Settings",
      "settings.language": "Language",
      "settings.language_desc": "Switch interface language immediately.",
      "settings.theme": "Appearance",
      "settings.theme_desc": "Follow system, Dark, or Light theme.",
      "settings.system": "System",
      "settings.dark": "Dark",
      "settings.light": "Light",
      "settings.autostart": "Launch at Sign-in",
      "settings.autostart_desc": "Registers CodeBridge at login.",
      "settings.password_title": "Admin Password",
      "settings.password_desc": "Change the Web Console password. Other signed-in sessions will be revoked.",
      "settings.pw_current": "Current Password",
      "settings.pw_new": "New Password (min 8 chars)",
      "settings.pw_update": "Update Password",
      "settings.sign_out": "Sign Out",
      "settings.open_data": "Open Data Folder",
      "settings.open_logs": "Open Logs Folder",
      "sidebar.toggle": "Toggle Sidebar",
      "palette.trigger": "Quick Jump",
      "palette.title": "Quick Jump & Commands",
      "palette.placeholder": "Jump to section, host, project, or action…",
      "palette.empty": "No matching commands",
      "palette.cat.nav": "Navigate",
      "palette.cat.hosts": "Hosts",
      "palette.cat.channels": "Channels",
      "palette.cat.projects": "Projects",
      "palette.cat.actions": "Actions",
      "palette.action.refresh": "Refresh current view",
      "palette.action.settings": "Open Settings",
      "palette.action.sidebar": "Toggle sidebar",
      "palette.action.theme": "Cycle theme appearance",
      "palette.action.restart": "Restart daemon",
      "palette.action.check_update": "Check for Updates",
      "update.section_title": "Software Update",
      "update.section_desc": "Checks and updates directly from GitHub Releases with SHA-256 verification (no GitHub API).",
      "update.check_btn": "Check Updates",
      "update.checking_btn": "Checking…",
      "update.apply_btn": "Update Now",
      "update.updating_btn": "Updating…",
      "update.release_notes": "Release Notes ↗",
      "update.status_idle": "Click Check Updates to query the latest GitHub Release directly.",
      "update.status_checking": "Checking latest GitHub Release directly…",
      "update.status_up_to_date": "Already up to date",
      "update.status_ahead": "Current build is ahead of latest release",
      "update.status_available": "New version available",
      "update.status_downloading": "Downloading directly from GitHub Release",
      "update.status_verifying": "Verifying SHA-256 checksum…",
      "update.status_installing": "Installing update…",
      "update.status_restarting": "Update installed. Restarting and reconnecting…",
      "update.status_manual": "Verified binary staged. Replacing the installed binary requires root — run the command below.",
      "update.no_asset": "This release has no matching asset for this platform/architecture.",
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
    logSource: "daemon",
    sidebarCollapsed: savedSidebarCollapsed,
    authenticated: !isSessionAuth,
    csrfToken: "",
    capabilities: {
      daemon_control: !isSessionAuth,
      autostart: !isSessionAuth && !isLinux,
      open_folder: !isSessionAuth && !isLinux,
      session_auth: isSessionAuth,
    },
    pollTimer: null,
    pollTick: 0,
    updateStatus: null,
    updatePollTimer: null,
    updateReconnectTimer: null,
    updateBannerDismissedTag: "",
    inFlight: {},
    etags: {},
    overview: null,
    projects: [],
    expandedSessions: new Map(), // project_id -> { open, loading, items, error }
    selectedProjectHost: "*",
    dirBrowser: {
      mode: "projects", // "projects" | "permissions"
      hostID: "",
      path: "",
      parent: "",
      roots: [],
      entries: [],
      truncated: false,
      selectedPath: "",
      filter: "",
      showHidden: false,
    },
    selectedChannel: "",
    customChannels: JSON.parse(localStorage.getItem("cb_channels") || '["default","core","cognitive"]'),
    msgDir: "",
    expandedMessages: new Set(),
    expandedCallIDs: new Set(),
    callDetails: new Map(),
    detailAborts: new Map(),
    pendingScrollCallID: "",
    selectedHostFilter: "",
    selectedClientFilter: "",
    selectedAppFilterKey: "",
    selectedToolFilter: "",
    selectedSessionID: "",
    appFilterBackedByClient: "",
    chronologicalOrder: true,
    showTelemetryPanel: false,
    sessionsDetailsOpen: false,
    hostSeeds: new Map(),
    distinctClients: [],
    activityStats: null,
    activitySessions: [],
    activityAppOptions: [],
    isComposing: false,
    lastMsgSignature: "",
    lastActivitySignature: "",
    lastActivityMetaSig: "",
    lastSidebarSig: "",
    lastTelemetrySig: "",
    lastPrincipalSig: "",
    activityLatestID: 0,
    activityCalls: [],
    activityHasMore: false,
    activityNextCursor: 0,
    activityAbort: null,
    activitySearchTimer: null,
    latestEmbeddedToken: "",
    tokenScopeTouched: false,
    embeddedStatus: null,
    cloudflareStatus: null,
    hubLink: null,
    editingHost: null,
    editingOAuthClient: null,
    principals: [],
    selectedPrincipalKey: "remote_ai|remote:all",
    paletteItems: [],
    paletteIndex: 0,
  };

  const t = (k) => (I18N[state.lang] && I18N[state.lang][k]) || I18N.en[k] || k;
  const $ = (id) => document.getElementById(id);
  const colorSchemeMQ = window.matchMedia ? window.matchMedia("(prefers-color-scheme: light)") : null;
  const isAppleOS = /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent || "");

  const COPY_SVG = `<svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><rect x="5" y="5" width="8.2" height="8.2" rx="1.6"/><path d="M11 5V3.6A1.6 1.6 0 0 0 9.4 2H3.6A1.6 1.6 0 0 0 2 3.6v5.8A1.6 1.6 0 0 0 3.6 11H5"/></svg>`;

  function esc(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }

  function fmtTokPlain(n) {
    n = Math.max(0, Number(n || 0));
    if (n >= 1e6) return `${(n / 1e6).toFixed(2)}M`;
    if (n >= 1e4) return `${(n / 1e3).toFixed(1)}K`;
    if (n >= 1e3) return `${(n / 1e3).toFixed(2)}K`;
    return String(Math.round(n));
  }

  function fmtTok(n) {
    return `~${fmtTokPlain(n)} tok`;
  }

  function fmtBytes(n) {
    n = Math.max(0, Number(n || 0));
    if (n >= 1048576) return `${(n / 1048576).toFixed(2)} MB`;
    if (n >= 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${Math.round(n)} B`;
  }

  function fmtDur(ms) {
    ms = Math.max(0, Number(ms || 0));
    if (ms < 1000) return `${Math.round(ms)} ms`;
    return `${(ms / 1000).toFixed(2)} s`;
  }

  function fmtHM(iso) {
    if (!iso) return "";
    const d = new Date(iso);
    if (isNaN(d.getTime())) return "";
    return d.toLocaleTimeString([], { hour12: false, hour: "2-digit", minute: "2-digit" });
  }

  function isInternalClientName(raw) {
    const lower = String(raw || "").trim().toLowerCase();
    if (!lower) return false;
    return lower.startsWith("codebridged-hub-link")
      || lower.startsWith("codebridge-embedded-hub")
      || lower.startsWith("codebridged-probe")
      || lower.startsWith("codebridge-probe");
  }

  function shortClientBadgeName(raw) {
    const trimmed = String(raw || "").trim();
    if (!trimmed) return "";
    const parts = trimmed.split(/\s+/);
    if (parts.length >= 2 && /^[0-9]/.test(parts[parts.length - 1])) {
      return parts.slice(0, -1).join(" ");
    }
    return trimmed;
  }

  function extractClientAccountNote(raw) {
    const trimmed = String(raw || "").trim();
    const idx = trimmed.indexOf(" · ");
    if (idx < 0) return "";
    return shortClientBadgeName(trimmed.slice(idx + 3)).trim();
  }

  function hasWordToken(lower, tok) {
    return lower.split(/[^a-z0-9]+/).includes(tok);
  }

  function resolveCallerDisplay(callerClass, clientName, principalID) {
    const raw = String(clientName || "").trim();
    const lower = raw.toLowerCase();
    const pid = String(principalID || "").trim();

    if (lower.includes("muse") || lower.includes("meta-ai") || lower.includes("meta ai") || lower.includes("meta.ai") || hasWordToken(lower, "hatch")) {
      return { key: "muse", label: "Muse", tint: "purple" };
    }
    if (lower.includes("gemini")) {
      if (hasWordToken(lower, "web") || lower.includes("geminiweb")) return { key: "gemini_web", label: "Gemini Web", tint: "blue" };
      if (hasWordToken(lower, "cli") || lower.includes("geminicli")) return { key: "gemini_cli", label: "Gemini CLI", tint: "blue" };
      return { key: "gemini", label: "Gemini", tint: "blue" };
    }
    if (lower.includes("codex")) return { key: "codex", label: "Codex", tint: "teal" };
    if (lower.includes("openai-mcp") || lower.includes("chatgpt")) return { key: "chatgpt", label: "ChatGPT", tint: "green" };
    if (lower.includes("claude")) return { key: "claude", label: "Claude", tint: "amber" };
    if (lower.includes("cursor")) return { key: "cursor", label: "Cursor", tint: "blue" };
    if (lower.includes("antigravity")) return { key: "antigravity", label: "Antigravity", tint: "purple" };

    const isLegacy = !raw || isInternalClientName(raw) || lower === "mcp client";
    if (isLegacy) {
      if (pid.startsWith("tunnel:")) return { key: "chatgpt", label: "ChatGPT", tint: "green" };
      if (pid.startsWith("hub:embedded:")) return { key: "http_mcp", label: "HTTP MCP", tint: "blue" };
      if (pid.startsWith("hub:")) return { key: "remote_hub", label: state.lang === "zh" ? "远程 Hub" : "Remote Hub", tint: "purple" };
      if (callerClass === "local_mcp") return { key: "local_mcp", label: "Local MCP", tint: "teal" };
      return { key: "remote_ai", label: state.lang === "zh" ? "远程 MCP" : "Remote MCP", tint: "blue" };
    }
    const clean = shortClientBadgeName(raw);
    return { key: `client:${clean.toLowerCase()}`, label: clean, tint: callerClass === "local_mcp" ? "teal" : "blue" };
  }

  function formatNormalizedClientBadge(c) {
    const raw = String(c.client_name || "").trim();
    if (!raw || isInternalClientName(raw)) {
      const info = resolveCallerDisplay(c.caller_class, raw, c.principal_id);
      return info.label;
    }
    return shortClientBadgeName(raw);
  }

  function inferWorkspaceName(c) {
    const text = String(c.args_preview || c.target_summary || "");
    const m = text.match(/\/(?:Users|Volumes|workspace|data|home)\/[^"'\s,\}\]]+/);
    if (!m) return "";
    const comps = m[0].split("/").filter(Boolean);
    if (comps.length < 3) return "";
    const containers = new Set(["IdeaProjects", "Projects", "projects", "repos", "Repositories", "Developer", "workspace", "code", "Code", "work", "src"]);
    const skipSubs = new Set(["cmd", "internal", "pkg", "src", "app", "lib", "test", "tests", "docs", "desktop", "deploy", "schema", "tools", "runtime"]);
    for (let i = 0; i < comps.length - 1; i++) {
      if (containers.has(comps[i])) {
        let idx = i + 1;
        if (idx + 1 < comps.length && ["me", "work", "personal", "org", "github"].includes(comps[idx].toLowerCase())) idx++;
        if (idx + 1 < comps.length && !comps[idx + 1].includes(".") && !skipSubs.has(comps[idx + 1].toLowerCase())) return comps[idx + 1];
        if (!comps[idx].includes(".")) return comps[idx];
      }
    }
    const last = comps[comps.length - 1];
    return last.includes(".") && comps.length >= 2 ? comps[comps.length - 2] : last;
  }

  function buildActivityAppOptions(calls, stats) {
    const emb = state.embeddedStatus || {};
    const seeds = [];
    const seenSeedKey = new Set();

    const addSeed = ({ id, rawName, note, isLive, isStandby }) => {
      const displayBase = shortClientBadgeName(rawName);
      if (!displayBase || isInternalClientName(displayBase)) return;
      const cleanNote = shortClientBadgeName(note || extractClientAccountNote(rawName)).trim();
      const info = resolveCallerDisplay("remote_ai", displayBase, "");
      const dedupeKey = `${info.key}|${cleanNote.toLowerCase()}`;
      if (seenSeedKey.has(dedupeKey)) {
        const existing = seeds.find((s) => `${s.info.key}|${(s.accountNote || "").toLowerCase()}` === dedupeKey);
        if (existing) {
          existing.isLive = existing.isLive || isLive;
          existing.isStandby = existing.isStandby || isStandby;
        }
        return;
      }
      seenSeedKey.add(dedupeKey);
      seeds.push({
        id: id || dedupeKey,
        info,
        displayName: info.label,
        accountNote: cleanNote,
        isLive: Boolean(isLive),
        isStandby: Boolean(isStandby),
      });
    };

    for (const oc of emb.oauth_clients || []) {
      const name = oc.client_name || oc.name || "";
      if (!name) continue;
      addSeed({
        id: `oauth:${oc.client_id || name}`,
        rawName: name,
        note: oc.note || oc.account_note || extractClientAccountNote(name),
        isLive: Boolean(oc.online || oc.active_sessions > 0),
        isStandby: Boolean(oc.authorized || oc.token_count > 0),
      });
    }
    for (const cc of emb.connected_clients || []) {
      const name = cc.client_name || cc.name || "";
      if (!name || isInternalClientName(name)) continue;
      addSeed({
        id: `live:${cc.oauth_client_id || name}`,
        rawName: name,
        note: extractClientAccountNote(name),
        isLive: true,
        isStandby: false,
      });
    }

    const familyCounts = new Map();
    const siblingNotes = new Map();
    const connectedFamilyKeys = new Set();
    for (const s of seeds) {
      familyCounts.set(s.info.key, (familyCounts.get(s.info.key) || 0) + 1);
      connectedFamilyKeys.add(s.info.key);
      if (s.accountNote) {
        if (!siblingNotes.has(s.info.key)) siblingNotes.set(s.info.key, new Set());
        siblingNotes.get(s.info.key).add(s.accountNote.toLowerCase());
      }
    }

    const matchesOpt = (callLike, opt) => {
      const info = resolveCallerDisplay(callLike.caller_class || "remote_ai", callLike.client_name, callLike.principal_id);
      if (info.key !== opt.info.key) return false;
      if (!opt.isMultiAccountFamily) return true;
      const raw = String(callLike.client_name || "").trim();
      const rawLower = raw.toLowerCase();
      const extracted = extractClientAccountNote(raw).toLowerCase();
      if (opt.accountNote) {
        const target = opt.accountNote.toLowerCase();
        return extracted === target || rawLower.includes(`· ${target}`) || rawLower.includes(`(${target})`);
      }
      const sibs = siblingNotes.get(opt.info.key) || new Set();
      if (extracted && sibs.has(extracted)) return false;
      for (const sib of sibs) {
        if (rawLower.includes(`· ${sib}`) || rawLower.includes(`(${sib})`)) return false;
      }
      return true;
    };

    const connected = [];
    for (const s of seeds) {
      const isMulti = (familyCounts.get(s.info.key) || 0) > 1;
      const opt = {
        id: isMulti ? `${s.info.key}::${(s.accountNote || "").toLowerCase()}` : s.info.key,
        info: s.info,
        displayName: s.displayName,
        accountNote: s.accountNote,
        isConnected: true,
        isLive: s.isLive,
        isStandby: s.isStandby,
        isMultiAccountFamily: isMulti,
        count: 0,
        rawClients: new Set(),
      };
      for (const c of calls) {
        if (c.client_name && isInternalClientName(c.client_name)) continue;
        if (matchesOpt(c, opt)) {
          opt.count++;
          if (c.client_name) opt.rawClients.add(c.client_name);
        }
      }
      for (const raw of stats?.distinct_clients || []) {
        if (!raw || isInternalClientName(raw)) continue;
        if (matchesOpt({ caller_class: "remote_ai", client_name: raw }, opt)) {
          opt.rawClients.add(raw);
        }
      }
      opt.matchingRawClients = Array.from(opt.rawClients).sort();
      connected.push(opt);
    }

    const otherMap = new Map();
    const addOther = (callerClass, clientName, principalID, bumpCount) => {
      if (clientName && isInternalClientName(clientName)) return;
      const info = resolveCallerDisplay(callerClass, clientName, principalID);
      if (connectedFamilyKeys.has(info.key)) return;
      if (!otherMap.has(info.key)) {
        otherMap.set(info.key, {
          id: info.key,
          info,
          displayName: info.label,
          accountNote: "",
          isConnected: false,
          isLive: false,
          isStandby: false,
          isMultiAccountFamily: false,
          count: 0,
          rawClients: new Set(),
        });
      }
      const entry = otherMap.get(info.key);
      if (bumpCount) entry.count++;
      if (clientName) entry.rawClients.add(clientName);
    };

    for (const c of calls) addOther(c.caller_class, c.client_name, c.principal_id, true);
    for (const raw of stats?.distinct_clients || []) {
      if (raw && !isInternalClientName(raw)) addOther("remote_ai", raw, "", false);
    }

    const other = Array.from(otherMap.values()).map((o) => ({
      ...o,
      matchingRawClients: Array.from(o.rawClients).sort(),
    }));

    const sortOpts = (a, b) => {
      if (b.count !== a.count) return b.count - a.count;
      if (a.isLive !== b.isLive) return a.isLive ? -1 : 1;
      return `${a.displayName} ${a.accountNote}`.localeCompare(`${b.displayName} ${b.accountNote}`);
    };
    connected.sort(sortOpts);
    other.sort(sortOpts);
    return { connected, other, all: connected.concat(other), matchesOpt };
  }

  function groupCallsIntoSessions(calls, gapSec = 600) {
    if (!calls.length) return [];
    const asc = calls.slice().sort((a, b) => (a.id !== b.id ? a.id - b.id : String(a.at).localeCompare(String(b.at))));
    const buckets = [];
    let cur = [];
    let lastTs = 0;
    let curWS = "";
    for (const c of asc) {
      const ts = Date.parse(c.at || "") || 0;
      const ws = inferWorkspaceName(c);
      let startNew = false;
      if (cur.length) {
        const prev = cur[cur.length - 1];
        const prevKey = resolveCallerDisplay(prev.caller_class, prev.client_name, prev.principal_id).key;
        const nextKey = resolveCallerDisplay(c.caller_class, c.client_name, c.principal_id).key;
        const prevNote = extractClientAccountNote(prev.client_name).toLowerCase();
        const nextNote = extractClientAccountNote(c.client_name).toLowerCase();
        const prevHost = String(prev.host_id || "").toLowerCase();
        const nextHost = String(c.host_id || "").toLowerCase();
        if (prev.caller_class !== c.caller_class || prevKey !== nextKey || prevNote !== nextNote || prevHost !== nextHost) {
          startNew = true;
        } else if (lastTs && ts) {
          const gap = (ts - lastTs) / 1000;
          if (gap > gapSec || (gap > 120 && curWS && ws && curWS !== ws)) startNew = true;
        }
      }
      if (startNew && cur.length) {
        buckets.push(cur);
        cur = [];
        curWS = "";
      }
      cur.push(c);
      if (ts) lastTs = ts;
      if (ws) curWS = ws;
    }
    if (cur.length) buckets.push(cur);

    return buckets.reverse().map((grp) => {
      const first = grp[0];
      const last = grp[grp.length - 1];
      const wsCounts = new Map();
      for (const c of grp) {
        const w = inferWorkspaceName(c);
        if (w) wsCounts.set(w, (wsCounts.get(w) || 0) + 1);
      }
      let topWS = "";
      let topN = 0;
      for (const [w, n] of wsCounts) if (n > topN) { topWS = w; topN = n; }
      const client = grp.find((c) => c.client_name)?.client_name || "";
      const principal = grp.find((c) => c.principal_id)?.principal_id || "";
      const hostID = grp.find((c) => c.host_id)?.host_id || "";
      const info = resolveCallerDisplay(first.caller_class, client, principal);
      const t1 = fmtHM(first.at);
      const t2 = fmtHM(last.at);
      return {
        id: `sess-${first.id}-${first.call_id}`,
        title: topWS || info.label,
        timeRange: t1 && t2 && t1 !== t2 ? `${t1} – ${t2}` : (t1 || fmtTime(first.at)),
        callerInfo: info,
        hostID,
        clientName: client,
        calls: grp.slice(),
        errorCount: grp.filter((c) => c.status !== "ok").length,
      };
    });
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

  function legacyCopy(text) {
    const previousFocus = document.activeElement;
    const field = Object.assign(document.createElement("textarea"), { value: text });
    field.setAttribute("readonly", "");
    field.style.cssText = "position:fixed;inset-block-start:0;opacity:0;pointer-events:none;";
    document.body.append(field);
    field.select();
    field.setSelectionRange(0, text.length);
    try {
      return document.execCommand("copy");
    } catch {
      return false;
    } finally {
      field.remove();
      if (previousFocus && typeof previousFocus.focus === "function") {
        previousFocus.focus({ preventScroll: true });
      }
    }
  }

  async function copyText(text, btn) {
    if (!text) return;
    let ok = false;
    // On non-HTTPS LAN/Tailscale URLs, navigator.clipboard is unavailable;
    // run legacyCopy synchronously inside the user gesture to preserve activation.
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function" && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        ok = true;
      } catch {
        ok = legacyCopy(text);
      }
    } else {
      ok = legacyCopy(text);
    }
    if (ok) {
      if (btn) {
        if (!btn.dataset.origHtml) btn.dataset.origHtml = btn.innerHTML;
        if (btn.classList.contains("cb-endpoint-copy")) {
          btn.textContent = "✓";
          clearTimeout(btn._copyTimer);
          btn._copyTimer = setTimeout(() => { btn.innerHTML = btn.dataset.origHtml; }, 1400);
        } else {
          btn.textContent = `${t("common.copied")} ✓`;
          clearTimeout(btn._copyTimer);
          btn._copyTimer = setTimeout(() => { btn.innerHTML = btn.dataset.origHtml; }, 1500);
        }
      }
      showToast(t("common.copied"));
    } else {
      showToast(state.lang === "zh" ? "复制失败，请手动选中复制" : "Copy failed");
    }
  }

  function renderEndpointChips(container, items) {
    if (!container) return;
    const live = items.filter((it) => it && it.value);
    container.innerHTML = live.map((it, idx) => `
      <div class="cb-endpoint-chip">
        <span class="cb-endpoint-label">${esc(it.label)}</span>
        <span class="cb-endpoint-val" title="${esc(it.value)}">${esc(it.value)}</span>
        <button type="button" class="cb-endpoint-copy" data-chip-idx="${idx}" aria-label="${esc(t("common.copy"))} ${esc(it.label)}" title="${esc(t("common.copy"))}">${COPY_SVG}</button>
      </div>
    `).join("");
    container.querySelectorAll(".cb-endpoint-copy").forEach((btn) => {
      const it = live[Number(btn.dataset.chipIdx)];
      btn.addEventListener("click", () => copyText(it.value, btn));
    });
  }

  async function api(path, opts = {}) {
    const method = String(opts.method || "GET").toUpperCase();
    const headers = Object.assign({}, opts.headers || {});
    if (isSessionAuth) {
      if (method !== "GET" && method !== "HEAD" && state.csrfToken) {
        headers["X-CodeBridge-CSRF"] = state.csrfToken;
      }
    } else if (token) {
      headers["X-CodeBridge-Token"] = token;
    }
    const fetchOpts = { ...opts, headers };
    if (opts.signal) fetchOpts.signal = opts.signal;
    if (opts.etagKey && state.etags[opts.etagKey]) {
      headers["If-None-Match"] = state.etags[opts.etagKey];
    }
    if (isSessionAuth) fetchOpts.credentials = "same-origin";
    if (opts.body && typeof opts.body !== "string") {
      headers["Content-Type"] = "application/json";
      fetchOpts.body = JSON.stringify(opts.body);
    }
    const res = await fetch(path, fetchOpts);
    if (res.status === 304 && opts.etagKey) {
      return { _notModified: true };
    }
    const etag = res.headers.get("ETag");
    if (opts.etagKey && etag) {
      state.etags[opts.etagKey] = etag;
    }
    const text = await res.text();
    let data = {};
    try { data = text ? JSON.parse(text) : {}; } catch { data = { raw: text }; }
    if (res.status === 401 && isSessionAuth && path !== "/api/auth/login" && path !== "/api/auth/me") {
      showAuthScreen();
    }
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  function closeMobileNav() {
    $("sidebar")?.classList.remove("mobile-open");
    $("sidebar-backdrop")?.classList.add("hidden");
  }

  function openMobileNav() {
    $("sidebar")?.classList.add("mobile-open");
    $("sidebar-backdrop")?.classList.remove("hidden");
  }

  function showAuthScreen(message = "") {
    state.authenticated = false;
    state.csrfToken = "";
    stopPolling();
    closeMobileNav();
    ["settings-modal", "cmd-palette", "host-meta-dialog", "oauth-client-dialog", "dir-browser-dialog", "confirm-dialog"].forEach((id) => {
      const d = $(id);
      if (d && d.open) d.close();
    });
    $("app-shell").classList.add("hidden");
    $("auth-screen").classList.remove("hidden");
    const errEl = $("login-error");
    if (message) {
      errEl.textContent = message;
      errEl.classList.remove("hidden");
    } else {
      errEl.textContent = "";
      errEl.classList.add("hidden");
    }
    setTimeout(() => { $("login-password")?.focus(); }, 0);
  }

  function showAppShell() {
    state.authenticated = true;
    $("auth-screen").classList.add("hidden");
    $("app-shell").classList.remove("hidden");
    applyPlatformCapabilities();
    refreshCurrentTab(true);
    refreshUpdateStatus();
    startPolling();
  }

  function stopPolling() {
    if (state.pollTimer) {
      clearInterval(state.pollTimer);
      state.pollTimer = null;
    }
    if (state.updatePollTimer) {
      clearInterval(state.updatePollTimer);
      state.updatePollTimer = null;
    }
    if (state.updateReconnectTimer) {
      clearInterval(state.updateReconnectTimer);
      state.updateReconnectTimer = null;
    }
  }

  function startPolling() {
    if (state.pollTimer) return;
    state.pollTick = 0;
    state.pollTimer = setInterval(() => {
      if (!state.authenticated || document.hidden) return;
      state.pollTick += 1;
      if (state.tab === "activity") {
        refreshActivity(false);
      } else if (state.tab === "messages") {
        refreshMessages(false);
      } else if (state.pollTick % 2 === 0) {
        if (state.tab === "overview") refreshOverview(false);
        else if (state.tab === "hub") refreshHubManagement(false);
        else if (state.tab === "connections" && state.connTab === "apps") refreshConnections();
      }
    }, 5000);
  }

  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && state.authenticated) {
      refreshCurrentTab(false);
    }
  });

  function applyPlatformCapabilities(caps) {
    if (caps) state.capabilities = Object.assign({}, state.capabilities, caps);
    const c = state.capabilities;
    ["btn-ov-restart", "btn-daemon-start", "btn-daemon-stop", "btn-daemon-restart"].forEach((id) => {
      $(id)?.classList.toggle("hidden", !c.daemon_control);
    });
    $("setting-autostart-row")?.classList.toggle("hidden", !c.autostart);
    $("local-folder-actions")?.classList.toggle("hidden", !c.open_folder);
    $("btn-sign-out")?.classList.toggle("hidden", !c.session_auth);
    $("setting-password-section")?.classList.toggle("hidden", !c.session_auth);
    if (isLinux) {
      $("proj-path").placeholder = state.lang === "zh" ? "绝对路径（例如 /data/projects/my-app）" : "Absolute path (e.g. /data/projects/my-app)";
      $("perm-files-roots").placeholder = "/data/projects\n/";
    } else if (isMac) {
      $("proj-path").placeholder = state.lang === "zh" ? "绝对路径（例如 /Users/you/Projects/my-app）" : "Absolute path (e.g. /Users/you/Projects/my-app)";
      $("perm-files-roots").placeholder = "/Users/you/Projects\n/";
    } else {
      $("proj-path").placeholder = state.lang === "zh" ? "Windows 绝对路径（例如 C:\\Users\\you\\code\\my-app）" : "Absolute Windows path (e.g. C:\\Users\\you\\code\\my-app)";
      $("perm-files-roots").placeholder = "C:\\Users\\you\\Projects\n/";
    }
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
    if (meta) meta.setAttribute("content", mode === "system" ? "light dark" : mode);
    root.dataset.theme = resolveEffectiveTheme(mode);
    if (suppressTransitions) requestAnimationFrame(() => root.removeAttribute("data-theme-switching"));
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
    $("palette-kbd").textContent = isAppleOS ? "⌘K" : "Ctrl+K";
    $("btn-toggle-sidebar").title = t("sidebar.toggle");
    $("btn-toggle-sidebar").setAttribute("aria-label", t("sidebar.toggle"));
    $("cmd-palette-input").placeholder = t("palette.placeholder");
    if ($("login-password")) $("login-password").placeholder = state.lang === "zh" ? "输入管理密码" : "Enter admin password";
    if ($("proj-name")) $("proj-name").placeholder = state.lang === "zh" ? "项目名称（默认使用文件夹名）" : "Project name (defaults to folder name)";
    if ($("dir-filter")) $("dir-filter").placeholder = state.lang === "zh" ? "筛选目录…" : "Filter folders…";
    if ($("activity-search")) $("activity-search").placeholder = state.lang === "zh" ? "搜索工具、路径或应用…" : "Filter tool, path, client…";
    if ($("oauth-new-name")) $("oauth-new-name").placeholder = state.lang === "zh" ? "客户端名称（如 Gemini Web）" : "Client name (e.g. Gemini Web)";
    if ($("oauth-new-note")) $("oauth-new-note").placeholder = state.lang === "zh" ? "账号备注（可选）" : "Account note (optional)";
    if ($("oauth-new-redirects")) $("oauth-new-redirects").placeholder = state.lang === "zh" ? "回调地址 Redirect URIs（每行一个）" : "Redirect URIs (one per line)";
    applyPlatformCapabilities(state.capabilities);
    if (appVersion) $("brand-version").textContent = appVersion;
    setSidebarCollapsed(state.sidebarCollapsed);
    renderUpdateUI();
  }

  function switchTab(tab) {
    closeMobileNav();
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

  function countOnlineChannels(emb, cf, hubLink, tunnel) {
    let n = 0;
    if (emb?.running) n++;
    if (cf?.state === "running") n++;
    if (hubLink?.connected) n++;
    if (tunnel?.state === "running") n++;
    return n;
  }

  function countConnectedApps(emb) {
    const live = Array.isArray(emb?.connected_clients) ? emb.connected_clients : [];
    const oauth = Array.isArray(emb?.oauth_clients) ? emb.oauth_clients : [];
    const liveOnline = live.filter((c) => c.online !== false && Number(c.active_sessions ?? 1) > 0).length;
    const total = Math.max(live.length, oauth.length, live.length + oauth.filter((o) => !live.some((l) => l.client_id && l.client_id === o.client_id)).length);
    return { liveOnline: liveOnline || live.length, total };
  }

  function updateOnlineChannelPills(emb, cf, hubLink, tunnel) {
    const online = countOnlineChannels(emb, cf, hubLink, tunnel);
    const label = state.lang === "zh" ? `${online} 条通道在线` : `${online} channel${online === 1 ? "" : "s"} online`;
    ["ov-channels-pill", "conn-online-pill"].forEach((id) => {
      const el = $(id);
      if (!el) return;
      el.classList.toggle("idle", online === 0);
      const dot = el.querySelector(".status-dot");
      if (dot) dot.className = "status-dot " + (online > 0 ? "ok" : "");
      const span = el.querySelector("span:last-child");
      if (span) span.textContent = label;
    });
    const apps = countConnectedApps(emb);
    const navConn = $("nav-conn-badge");
    if (navConn) {
      const showCount = apps.liveOnline > 0 ? apps.liveOnline : online;
      navConn.textContent = String(showCount);
      navConn.classList.toggle("hidden", showCount === 0);
    }
    const appsCountEl = $("conn-count-apps");
    if (appsCountEl) {
      appsCountEl.textContent = String(apps.total);
      appsCountEl.classList.toggle("hidden", apps.total === 0);
    }
    setDotClass("conn-dot-apps", apps.liveOnline > 0 ? "ok" : "");
    setDotClass("conn-dot-http", emb?.running ? "ok" : "warn");
    setDotClass("conn-dot-cf", cf?.state === "running" ? "ok" : (cf?.state === "failed" || cf?.state === "error" ? "err" : (cf?.enabled ? "warn" : "")));
    setDotClass("conn-dot-hub", hubLink?.connected ? "ok" : (hubLink?.state === "error" ? "err" : (tunnel?.state === "running" ? "ok" : "")));
  }

  function renderOverviewChannels(ov) {
    const embRunning = Boolean(ov?.embedded_hub?.running);
    const cfState = ov?.cloudflare?.state || (ov?.cloudflare?.enabled ? "stopped" : "not_configured");
    const cfRunning = cfState === "running";
    const hubConnected = Boolean(ov?.hub_link?.connected);
    const hubState = ov?.hub_link?.state || "not_configured";
    const tunState = ov?.tunnel?.state || (ov?.tunnel?.configured ? "stopped" : "not_configured");
    const tunRunning = tunState === "running";

    updateOnlineChannelPills(ov?.embedded_hub, ov?.cloudflare, ov?.hub_link, ov?.tunnel);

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
        tab: "cloudflare",
        title: t("connections.cf_title"),
        dot: cfRunning ? "ok" : (cfState === "error" || cfState === "failed" ? "err" : ""),
        active: cfRunning,
        meta: cfRunning
          ? `${t("channel.running")} · ${ov.cloudflare?.effective_url || ov.cloudflare?.public_url || ""}`
          : `${formatChannelState(cfState)} · ${t("channel.click_configure")}`,
      },
      {
        tab: "apps",
        title: t("connections.tab.apps"),
        dot: countConnectedApps(ov?.embedded_hub).liveOnline > 0 ? "ok" : "",
        active: countConnectedApps(ov?.embedded_hub).total > 0,
        meta: `${countConnectedApps(ov?.embedded_hub).liveOnline} ${state.lang === "zh" ? "在线" : "online"} · ${countConnectedApps(ov?.embedded_hub).total} ${state.lang === "zh" ? "总应用" : "total"}`,
      },
      {
        tab: "hub",
        title: hubConnected ? t("connections.hub_title").split("（")[0] : t("connections.tunnel_title"),
        dot: (hubConnected || tunRunning) ? "ok" : ((hubState === "error" || tunState === "failed") ? "err" : ""),
        active: hubConnected || tunRunning,
        meta: hubConnected
          ? `${t("channel.connected")} · ${ov.hub_link?.hub_id || ov.hub_link?.host_id || "Hub"}`
          : (tunRunning ? `${t("channel.running")} · ${ov.tunnel?.tunnel_id || ""}` : `${formatChannelState(hubState)} · ${t("channel.click_configure")}`),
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

  async function refreshOverview(force = false) {
    if (!force && state.inFlight.overview) return;
    state.inFlight.overview = true;
    try {
      const ov = await api("/api/overview", force ? {} : { etagKey: "overview" });
      if (ov._notModified) return;
      state.overview = ov;
      if (ov.capabilities) applyPlatformCapabilities(ov.capabilities);
      if (ov.embedded_hub) {
        state.embeddedStatus = ov.embedded_hub;
        syncHostSeeds(ov.embedded_hub, ov.activity_summary?.stats);
        updateHubNavBadge(ov.embedded_hub);
      }
      if (ov.cloudflare) state.cloudflareStatus = ov.cloudflare;
      if (ov.hub_link) state.hubLink = ov.hub_link;
      const connected = Boolean(ov.connected);
      const embRunning = Boolean(ov.embedded_hub?.running);
      const apps = countConnectedApps(ov.embedded_hub);
      $("sidebar-dot").className = "status-dot " + (connected ? "ok" : "err");
      $("sidebar-daemon-title").textContent = connected ? t("daemon.running") : t("daemon.stopped");
      $("sidebar-tunnel-sub").textContent = apps.total > 0
        ? (state.lang === "zh" ? `${apps.total} 个应用 · ${apps.liveOnline} 在线` : `${apps.total} apps · ${apps.liveOnline} online`)
        : (ov.hub_link?.connected ? "Hub: connected" : (embRunning ? "HTTP MCP: running" : `Tunnel: ${ov.tunnel?.state || "idle"}`));
      $("set-autostart").checked = Boolean(ov.autostart);

      const isLiveGrant = (g) => !g.revoked_at || g.revoked_at === "0001-01-01T00:00:00Z";
      const projects = Array.isArray(ov.projects) ? ov.projects : (ov.projects?.projects || []);
      state.projects = projects;
      const filesGrants = (ov.files_trust?.grants || []).filter(isLiveGrant);
      const shellGrants = (ov.shell_trust?.grants || []).filter(isLiveGrant);
      const stats = ov.activity_summary?.stats || {};
      if (Array.isArray(stats.distinct_clients)) state.distinctClients = stats.distinct_clients;
      const subs = (ov.subscriptions?.subscriptions || []).filter((s) => !s.expired);

      const healthStatus = connected ? (ov.health?.status || "ok") : "offline";
      $("ov-status-pill").textContent = healthStatus;
      $("ov-status-pill").className = "pill " + (!connected ? "err" : (healthStatus === "ok" || healthStatus === "healthy" ? "ok" : "warn"));

      $("overview-kpis").innerHTML = [
        { label: state.lang === "zh" ? "MCP 总调用" : "Total Calls", val: stats.total_count || 0, sub: fmtTok(stats.total_tokens || 0) },
        { label: state.lang === "zh" ? "已注册项目" : "Projects", val: projects.length, sub: state.lang === "zh" ? "受管目录" : "Registered roots" },
        { label: state.lang === "zh" ? "活跃授权" : "Active Grants", val: filesGrants.length + shellGrants.length, sub: `Files ${filesGrants.length} · Shell ${shellGrants.length}` },
        { label: state.lang === "zh" ? "已连接应用" : "Connected Apps", val: apps.total, sub: `${apps.liveOnline} online · Subs ${subs.length}` },
      ].map((k) => `<div class="metric-cell"><div class="metric-label">${esc(k.label)}</div><div class="metric-val">${esc(k.val)}</div><div class="metric-sub">${esc(k.sub)}</div></div>`).join("");

      renderOverviewChannels(ov);

      $("ov-host-kv").innerHTML = [
        ["Daemon PID", ov.health?.pid || ov.daemon?.pid || "—"],
        ["Version", ov.health?.daemon_version || ov.version || "—"],
        ["Embedded HTTP MCP", embRunning ? (ov.embedded_hub?.effective_addr || ov.embedded_hub?.listen_addr || "running") : "stopped"],
        ["Cloudflare", ov.cloudflare?.state === "running" ? (ov.cloudflare?.effective_url || ov.cloudflare?.public_url || "running") : (ov.cloudflare?.state || "stopped")],
        ["Universal MCP Hub", ov.hub_link?.connected ? `${ov.hub_link.hub_id || "connected"} (${ov.hub_link.host_id || ""})` : (ov.hub_link?.state || "not_configured")],
        ["Host IPC", ov.host_socket || "—"],
        ["MCP Socket", ov.mcp_socket || "—"],
        ["Data Dir", ov.data_dir || "—"],
        ["Error", ov.ipc_error || "—"],
      ].filter((r) => r[0] !== "Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");

      // CRITICAL FIX: tool_calls_list returns `calls` (not `items`).
      const recent = (ov.activity_summary?.calls || ov.activity_summary?.items || []).slice(0, 8);
      const recentEl = $("ov-recent-list");
      recentEl.innerHTML = recent.length
        ? recent.map((c) => renderCallRowHTML(c, { inline: false })).join("")
        : `<div class="empty-state">${state.lang === "zh" ? "暂无 MCP 工具调用记录" : "No MCP tool calls recorded yet."}</div>`;
      recentEl.querySelectorAll(".call-row").forEach((row) => {
        row.addEventListener("click", () => {
          const cid = row.dataset.callId;
          if (!cid) return;
          state.pendingScrollCallID = cid;
          switchTab("activity");
          toggleActivityDetail(cid, { forceOpen: true, scrollIntoView: true });
        });
      });

      updateMCPSnippet(ov);
    } catch (e) {
      $("sidebar-dot").className = "status-dot err";
      $("sidebar-daemon-title").textContent = t("daemon.stopped");
      $("sidebar-tunnel-sub").textContent = e.message;
    } finally {
      state.inFlight.overview = false;
    }
  }

  function syncHostSeeds(embedded, stats) {
    if (embedded?.local_host?.host_id) {
      const lh = embedded.local_host;
      state.hostSeeds.set(lh.host_id, {
        host_id: lh.host_id,
        name: lh.name || lh.reported_name || lh.host_id,
        reported_name: lh.reported_name || "",
        note: lh.note || "",
        os: lh.os || "",
        is_local: true,
        connected: lh.online ?? (lh.connected !== false),
      });
    }
    for (const p of embedded?.peers || []) {
      if (!p?.host_id) continue;
      state.hostSeeds.set(p.host_id, {
        host_id: p.host_id,
        name: p.name || p.reported_name || p.host_id,
        reported_name: p.reported_name || "",
        note: p.note || "",
        os: p.os || "",
        is_local: Boolean(p.is_local),
        connected: Boolean(p.online ?? p.connected),
      });
    }
    for (const hid of stats?.distinct_hosts || []) {
      if (!hid || state.hostSeeds.has(hid)) continue;
      state.hostSeeds.set(hid, {
        host_id: hid,
        name: hid,
        reported_name: "",
        note: "",
        os: "",
        is_local: false,
        connected: false,
      });
    }
    syncProjectHostSelectors();
  }

  function managedProjectHosts() {
    const out = [];
    const seen = new Set();
    const emb = state.embeddedStatus;
    if (emb?.local_host?.host_id) {
      const lh = emb.local_host;
      seen.add(lh.host_id);
      out.push({
        host_id: lh.host_id,
        name: lh.name || lh.reported_name || lh.host_id,
        os: lh.os || "",
        is_local: true,
        online: lh.online ?? (lh.connected !== false),
      });
    }
    for (const p of emb?.peers || []) {
      if (!p?.host_id || seen.has(p.host_id)) continue;
      seen.add(p.host_id);
      out.push({
        host_id: p.host_id,
        name: p.name || p.reported_name || p.host_id,
        os: p.os || "",
        is_local: Boolean(p.is_local),
        online: Boolean(p.online ?? p.connected),
      });
    }
    return out;
  }

  function updateProjectPathPlaceholder() {
    const targetSel = $("proj-target-host");
    const pathEl = $("proj-path");
    if (!pathEl) return;
    const hosts = managedProjectHosts();
    const target = hosts.find((h) => h.host_id === (targetSel?.value || ""));
    const osName = (target?.os || state.overview?.platform || "").toLowerCase();
    if (osName.includes("windows") || osName === "win32") {
      pathEl.placeholder = state.lang === "zh" ? "绝对路径（例如 C:\\Users\\you\\Projects\\my-app）" : "Absolute path (e.g. C:\\Users\\you\\Projects\\my-app)";
    } else if (osName.includes("darwin") || osName.includes("mac")) {
      pathEl.placeholder = state.lang === "zh" ? "绝对路径（例如 /Users/you/Projects/my-app）" : "Absolute path (e.g. /Users/you/Projects/my-app)";
    } else {
      pathEl.placeholder = state.lang === "zh" ? "绝对路径（例如 /data/projects/my-app）" : "Absolute path (e.g. /data/projects/my-app)";
    }
  }

  function syncProjectHostSelectors() {
    const filterSel = $("proj-host-filter");
    const targetSel = $("proj-target-host");
    if (!filterSel || !targetSel) return;
    const hosts = managedProjectHosts();
    const multi = hosts.length > 1;
    filterSel.classList.toggle("hidden", !multi);
    targetSel.classList.toggle("hidden", !multi);
    if (!multi) {
      updateProjectPathPlaceholder();
      return;
    }
    const prevFilter = state.selectedProjectHost || "*";
    const localHost = hosts.find((h) => h.is_local) || hosts[0];
    filterSel.innerHTML = `<option value="*">${esc(t("projects.all_hosts"))}</option>` + hosts.map((h) => {
      const suffix = h.is_local ? ` (${t("hub.local_badge")})` : (h.online ? "" : " (offline)");
      return `<option value="${esc(h.host_id)}">${esc(h.name + suffix)}</option>`;
    }).join("");
    filterSel.value = hosts.some((h) => h.host_id === prevFilter) ? prevFilter : "*";
    state.selectedProjectHost = filterSel.value;

    const prevTarget = targetSel.value;
    targetSel.innerHTML = hosts.map((h) => {
      const suffix = h.is_local ? ` (${t("hub.local_badge")})` : (h.online ? "" : " (offline)");
      return `<option value="${esc(h.host_id)}"${!h.is_local && !h.online ? " disabled" : ""}>${esc(h.name + suffix)}</option>`;
    }).join("");
    const preferredTarget = (state.selectedProjectHost !== "*" && hosts.some((h) => h.host_id === state.selectedProjectHost && (h.is_local || h.online)))
      ? state.selectedProjectHost
      : (hosts.some((h) => h.host_id === prevTarget && (h.is_local || h.online)) ? prevTarget : localHost.host_id);
    targetSel.value = preferredTarget;
    updateProjectPathPlaceholder();
  }

  async function ensureHubStatusLoaded() {
    if (state.embeddedStatus) return;
    try {
      const hubData = await api("/api/hub");
      state.embeddedStatus = hubData.embedded || {};
      state.cloudflareStatus = hubData.cloudflare || {};
      state.hubLink = hubData.link || {};
      syncHostSeeds(state.embeddedStatus, state.overview?.activity_summary?.stats);
      updateHubNavBadge(state.embeddedStatus);
    } catch {}
  }

  function hostDisplayLabel(hid) {
    if (!hid) return "";
    const seed = state.hostSeeds.get(hid);
    return seed?.name || hid;
  }

  function updateHubNavBadge(emb) {
    const badge = $("nav-hub-badge");
    if (!badge) return;
    let online = 0;
    if (emb?.running) {
      if (emb.local_host) online += 1;
      for (const p of emb.peers || []) {
        if (p?.online ?? p?.connected) online += 1;
      }
    }
    badge.textContent = String(online);
    badge.classList.toggle("hidden", online === 0);
  }

  function formatPrincipalLabel(pid) {
    if (!pid) return "";
    if (pid === "remote:all") return state.lang === "zh" ? "全部远程通道共享 (remote:all)" : "All Remote Channels (remote:all)";
    if (pid.startsWith("hub:embedded:")) return `Embedded (${pid.slice(13)})`;
    if (pid.startsWith("hub:")) return `Hub (${pid.slice(4)})`;
    if (pid.startsWith("tunnel:")) return `Tunnel (${pid.slice(7)})`;
    if (pid.endsWith(":local_mcp")) return "Local MCP";
    return pid;
  }

  const TRASH_SVG = `<svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><path d="M3 4.2h10M6.2 4.2V2.8a.8.8 0 0 1 .8-.8h2a.8.8 0 0 1 .8.8v1.4M4.3 4.2l.6 8.9a1 1 0 0 0 1 .9h4.2a1 1 0 0 0 1-.9l.6-8.9"/><line x1="6.7" y1="6.8" x2="6.9" y2="11.4"/><line x1="9.3" y1="6.8" x2="9.1" y2="11.4"/></svg>`;
  const CHEVRON_SVG = `<svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><polyline points="6,3.8 10.5,8 6,12.2"/></svg>`;

  function renderCallRowHTML(c, opts = {}) {
    const inline = Boolean(opts === true || opts.inline);
    const ok = c.status === "ok";
    const tok = Number(c.est_args_tokens || 0) + Number(c.est_result_tokens || 0);
    const dot = ok ? '<span class="status-dot ok" aria-hidden="true"></span>' : '<span class="status-dot err" aria-hidden="true"></span>';
    const isExpanded = inline && state.expandedCallIDs.has(c.call_id);
    const sel = isExpanded ? " selected" : "";
    const hostBadge = c.host_id ? `<span class="pill call-host" title="${esc(c.host_id)}">${esc(hostDisplayLabel(c.host_id))}</span>` : "";
    const normClient = formatNormalizedClientBadge(c);
    const clientBadge = normClient ? `<span class="pill call-client" title="${esc(c.client_name || normClient)}">${esc(normClient)}</span>` : "";
    const delLabel = state.lang === "zh" ? "删除此条日志" : "Delete log entry";

    const rowInner = `
      ${dot}
      <span class="call-tool">${esc(c.tool_name)}</span>
      ${hostBadge}
      ${clientBadge}
      <span class="call-target">${esc(c.target_summary || c.args_preview || "")}</span>
      <span class="call-tok">${esc(fmtTok(tok))}</span>
      <span class="call-dur">${esc(fmtDur(c.duration_ms || 0))}</span>
      <span class="call-time">${esc(fmtTime(c.at))}</span>
      ${inline ? `<button type="button" class="call-del-btn" data-del-call-id="${esc(c.call_id)}" title="${esc(delLabel)}" aria-label="${esc(delLabel)}">${TRASH_SVG}</button><span class="call-chevron" aria-hidden="true">${CHEVRON_SVG}</span>` : ""}
    `;

    if (!inline) {
      return `<div class="call-row" data-call-id="${esc(c.call_id)}" tabindex="0" role="button">${rowInner}</div>`;
    }

    return `<div class="call-item${isExpanded ? " expanded" : ""}" data-call-id="${esc(c.call_id)}">
      <div class="call-row${sel}" data-call-id="${esc(c.call_id)}" tabindex="0" role="button" aria-expanded="${isExpanded ? "true" : "false"}">${rowInner}</div>
      ${isExpanded ? `<div class="call-detail-panel" data-detail-for="${esc(c.call_id)}">${renderCallDetailInnerHTML(c.call_id)}</div>` : ""}
    </div>`;
  }

  function activeAppOption() {
    if (!state.selectedAppFilterKey) return null;
    return state.activityAppOptions.find((o) => o.id === state.selectedAppFilterKey || o.info.key === state.selectedAppFilterKey) || null;
  }

  function visibleActivityCalls() {
    let base;
    if (state.selectedSessionID) {
      const sess = state.activitySessions.find((s) => s.id === state.selectedSessionID);
      base = sess ? sess.calls.slice() : [];
    } else {
      let list = state.activityCalls || [];
      const opt = activeAppOption();
      if (opt && !state.appFilterBackedByClient) {
        const built = buildActivityAppOptions(state.activityCalls, state.activityStats || {});
        list = list.filter((c) => built.matchesOpt(c, opt));
      }
      base = list.slice().sort((a, b) => (a.id !== b.id ? a.id - b.id : String(a.at).localeCompare(String(b.at))));
    }
    return state.chronologicalOrder ? base : base.reverse();
  }

  function updateActivityOrderButton() {
    const btn = $("btn-activity-order");
    const icon = $("activity-order-icon");
    if (!btn) return;
    const asc = Boolean(state.chronologicalOrder);
    const label = asc ? t("activity.order_asc") : t("activity.order_desc");
    btn.title = label;
    btn.setAttribute("aria-label", label);
    btn.setAttribute("aria-pressed", asc ? "true" : "false");
    if (icon) {
      icon.innerHTML = asc
        ? `<line x1="8" y1="2.5" x2="8" y2="11"/><polyline points="4.8,8.2 8,11.4 11.2,8.2"/><line x1="3.5" y1="13.5" x2="12.5" y2="13.5"/>`
        : `<line x1="8" y1="13.5" x2="8" y2="5"/><polyline points="4.8,7.8 8,4.6 11.2,7.8"/><line x1="3.5" y1="2.5" x2="12.5" y2="2.5"/>`;
    }
  }

  function scrollActivityToLatest() {
    const scroller = $("activity-stream-scroll");
    if (!scroller) return;
    if (state.chronologicalOrder) {
      scroller.scrollTop = scroller.scrollHeight;
    } else {
      scroller.scrollTop = 0;
    }
  }

  function renderActivitySidebar(stats) {
    const body = $("activity-sidebar-body");
    if (!body) return;
    syncHostSeeds(state.embeddedStatus, stats);

    const calls = state.activityCalls || [];
    const built = buildActivityAppOptions(calls, stats || {});
    state.activityAppOptions = built.all;

    // Host counts in currently loaded calls
    const hostCounts = new Map();
    for (const c of calls) {
      const hid = String(c.host_id || "").trim();
      if (hid) hostCounts.set(hid, (hostCounts.get(hid) || 0) + 1);
    }
    const hosts = Array.from(state.hostSeeds.values()).sort((a, b) => {
      if (a.is_local !== b.is_local) return a.is_local ? -1 : 1;
      const ca = hostCounts.get(a.host_id) || 0;
      const cb = hostCounts.get(b.host_id) || 0;
      if (cb !== ca) return cb - ca;
      return String(a.name).localeCompare(String(b.name));
    });

    // Sessions filtered by active app (if any)
    let sessionBase = calls;
    const actOpt = activeAppOption();
    if (actOpt && !state.appFilterBackedByClient) {
      sessionBase = calls.filter((c) => built.matchesOpt(c, actOpt));
    }
    state.activitySessions = groupCallsIntoSessions(sessionBase);

    const latestAt = calls[0]?.at ? fmtTime(calls[0].at) : "";
    const errTotal = calls.filter((c) => c.status !== "ok").length;

    const sig = JSON.stringify([
      state.lang,
      state.selectedHostFilter,
      state.selectedAppFilterKey,
      state.selectedSessionID,
      state.sessionsDetailsOpen,
      stats?.total_count || 0,
      calls.length,
      errTotal,
      latestAt,
      hosts.map((h) => [h.host_id, h.name, h.note, hostCounts.get(h.host_id) || 0]),
      built.all.map((o) => [o.id, o.displayName, o.accountNote, o.count, o.isLive, o.isConnected]),
      state.activitySessions.map((s) => [s.id, s.title, s.calls.length, s.errorCount]),
    ]);
    if (sig === state.lastSidebarSig) return;
    state.lastSidebarSig = sig;

    const hostIcon = `<svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><rect x="2.2" y="2.6" width="11.6" height="4.2" rx="1"/><rect x="2.2" y="9.2" width="11.6" height="4.2" rx="1"/></svg>`;
    const appIcon = `<svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><polyline points="1.8,8.5 4.4,8.5 6.4,3.8 9.4,12.2 11.4,8.5 14.2,8.5"/></svg>`;
    const sparkIcon = `<svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><path d="M8 2l1.4 4.1L13.5 7.5 9.4 8.9 8 13l-1.4-4.1L2.5 7.5l4.1-1.4z"/></svg>`;

    const hostRows = [
      `<button type="button" class="act-side-item${!state.selectedHostFilter ? " active" : ""}" data-act-host="">
        <span class="act-side-icon" data-tint="blue">${hostIcon}</span>
        <span class="act-side-text"><span class="act-side-label">${esc(t("activity.all_hosts"))}</span></span>
        <span class="act-side-meta">${esc(calls.length)}</span>
      </button>`,
      ...hosts.map((h) => {
        const active = state.selectedHostFilter === h.host_id;
        const sub = h.note || h.host_id;
        const cnt = hostCounts.get(h.host_id) || 0;
        return `<button type="button" class="act-side-item${active ? " active" : ""}" data-act-host="${esc(h.host_id)}">
          <span class="act-side-icon" data-tint="${h.is_local ? "teal" : "purple"}">${hostIcon}</span>
          <span class="act-side-text">
            <span class="act-side-label">${esc(h.name)}</span>
            ${sub && sub !== h.name ? `<span class="act-side-sub">${esc(sub)}</span>` : ""}
          </span>
          <span class="act-side-meta">${cnt > 0 ? esc(cnt) : ""}</span>
        </button>`;
      }),
    ].join("");

    const allAppActive = !state.selectedAppFilterKey && !state.selectedSessionID;
    const connectedRows = [
      `<button type="button" class="act-side-item${allAppActive ? " active" : ""}" data-act-app="">
        <span class="act-side-icon" data-tint="blue">${appIcon}</span>
        <span class="act-side-text">
          <span class="act-side-label">${esc(t("activity.all_clients"))}</span>
          ${latestAt ? `<span class="act-side-sub">${esc(latestAt)}</span>` : ""}
        </span>
        <span class="act-side-meta">${errTotal > 0 ? `<span class="act-err-dot" title="${errTotal} error(s)"></span>` : ""}${esc(calls.length)}</span>
      </button>`,
      ...built.connected.map((o) => {
        const active = state.selectedAppFilterKey === o.id && !state.selectedSessionID;
        const statusText = o.isLive ? t("apps.online") : (o.isStandby ? t("apps.authorized") : "");
        const sub = [o.accountNote, statusText].filter(Boolean).join(" · ");
        return `<button type="button" class="act-side-item${active ? " active" : ""}" data-act-app="${esc(o.id)}">
          <span class="act-side-icon" data-tint="${esc(o.info.tint)}">${sparkIcon}</span>
          <span class="act-side-text">
            <span class="act-side-label">${esc(o.displayName)}</span>
            ${sub ? `<span class="act-side-sub${o.isLive ? " live" : ""}">${esc(sub)}</span>` : ""}
          </span>
          <span class="act-side-meta">${o.count > 0 ? esc(o.count) : ""}</span>
        </button>`;
      }),
    ].join("");

    const otherSec = built.other.length ? `
      <div class="act-sec">
        <div class="act-sec-head"><span>${esc(t("activity.other_sources"))}</span></div>
        ${built.other.map((o) => {
          const active = state.selectedAppFilterKey === o.id && !state.selectedSessionID;
          return `<button type="button" class="act-side-item${active ? " active" : ""}" data-act-app="${esc(o.id)}">
            <span class="act-side-icon" data-tint="${esc(o.info.tint)}">${sparkIcon}</span>
            <span class="act-side-text"><span class="act-side-label">${esc(o.displayName)}</span></span>
            <span class="act-side-meta">${o.count > 0 ? esc(o.count) : ""}</span>
          </button>`;
        }).join("")}
      </div>` : "";

    const sessSec = `
      <details class="act-session-details" id="activity-sessions-details"${state.sessionsDetailsOpen ? " open" : ""}>
        <summary class="act-session-summary">
          <span class="act-session-summary-left"><span class="act-chev" aria-hidden="true">▸</span><span>${esc(t("activity.sessions_by_time"))}</span></span>
          <span class="act-sec-count">${esc(state.activitySessions.length)}</span>
        </summary>
        <div class="act-session-list">
          ${state.activitySessions.length ? state.activitySessions.map((s) => {
            const active = state.selectedSessionID === s.id;
            return `<button type="button" class="act-side-item${active ? " active" : ""}" data-act-session="${esc(s.id)}">
              <span class="act-side-text">
                <span class="act-side-label">${esc(s.title)}</span>
                <span class="act-side-sub">${esc(s.timeRange)}</span>
              </span>
              <span class="act-side-meta">${s.errorCount > 0 ? `<span class="act-err-dot"></span>` : ""}${esc(s.calls.length)}</span>
            </button>`;
          }).join("") : `<div class="muted" style="font-size:11.5px;padding:6px 8px;">${state.lang === "zh" ? "暂无会话" : "No sessions"}</div>`}
        </div>
      </details>`;

    body.innerHTML = `
      <div class="act-sec">
        <div class="act-sec-head"><span>${esc(t("activity.hosts_sec"))}</span><span class="act-sec-count">${esc(hosts.length)}</span></div>
        ${hostRows}
      </div>
      <div class="act-sec">
        <div class="act-sec-head"><span>${esc(t("activity.connected_apps"))}</span><span class="act-sec-count">${esc((stats?.total_count || calls.length).toLocaleString())}</span></div>
        ${connectedRows}
      </div>
      ${otherSec}
      ${sessSec}
    `;
  }

  function smoothSVGPath(pts, minY, maxY) {
    if (!pts.length) return "";
    if (pts.length === 1) return `M ${pts[0][0].toFixed(1)} ${pts[0][1].toFixed(1)}`;
    let d = `M ${pts[0][0].toFixed(1)} ${pts[0][1].toFixed(1)}`;
    if (pts.length === 2) return `${d} L ${pts[1][0].toFixed(1)} ${pts[1][1].toFixed(1)}`;
    const clamp = (v) => Math.max(minY, Math.min(maxY, v));
    for (let i = 0; i < pts.length - 1; i++) {
      const p0 = pts[Math.max(0, i - 1)];
      const p1 = pts[i];
      const p2 = pts[i + 1];
      const p3 = pts[Math.min(pts.length - 1, i + 2)];
      const cp1x = p1[0] + (p2[0] - p0[0]) / 6;
      const cp1y = clamp(p1[1] + (p2[1] - p0[1]) / 6);
      const cp2x = p2[0] - (p3[0] - p1[0]) / 6;
      const cp2y = clamp(p2[1] - (p3[1] - p1[1]) / 6);
      d += ` C ${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2[0].toFixed(1)} ${p2[1].toFixed(1)}`;
    }
    return d;
  }

  function renderTelemetryPanel(stats) {
    const panel = $("activity-telemetry-panel");
    const toggleBtn = $("btn-activity-telemetry");
    if (!panel) return;
    if (toggleBtn) {
      toggleBtn.classList.toggle("active", state.showTelemetryPanel);
      toggleBtn.setAttribute("aria-expanded", state.showTelemetryPanel ? "true" : "false");
    }
    panel.classList.toggle("hidden", !state.showTelemetryPanel);
    if (!state.showTelemetryPanel) return;

    const s = stats || {};
    const series = Array.isArray(s.recent_series) ? s.recent_series : [];
    const breakdown = Array.isArray(s.tool_breakdown) ? s.tool_breakdown.slice(0, 6) : [];
    const sig = JSON.stringify([state.lang, state.selectedToolFilter, s.total_count, s.total_tokens, s.avg_duration_ms, s.truncated_result_count, series.length, series[series.length - 1]?.call_id, breakdown.map((b) => [b.tool_name, b.total_tokens])]);
    if (sig === state.lastTelemetrySig) return;
    state.lastTelemetrySig = sig;

    const totalTok = Number(s.total_tokens || 0);
    const argsTok = Number(s.total_args_tokens || 0);
    const resTok = Number(s.total_result_tokens || 0);
    const avgTok = Number(s.avg_tokens_per_call || 0);
    const peakTok = Number(s.peak_call_tokens || 0);
    const totalBytes = Number(s.total_args_bytes || 0) + Number(s.total_result_bytes || 0);
    const resShare = totalBytes > 0 ? Math.round((Number(s.total_result_bytes || 0) * 100) / totalBytes) : 0;
    const okPct = Number(s.total_count || 0) > 0 ? `${((Number(s.ok_count || 0) * 100) / Number(s.total_count)).toFixed(1)}%` : "—";
    const truncNote = Number(s.truncated_result_count || 0) > 0
      ? `<span class="telemetry-note-badge">${state.lang === "zh" ? `${Number(s.truncated_result_count).toLocaleString()} 次大输出已在审计截断前计入` : `${Number(s.truncated_result_count).toLocaleString()} large outputs measured before truncation`}</span>`
      : "";

    // Build dual-curve SVG chart (viewBox 420 x 92)
    const W = 420, H = 92, padX = 8, topP = 8, botP = 8;
    const plotW = W - padX * 2, plotH = H - topP - botP;
    const maxTok = Math.max(1, ...series.map((p) => Number(p.total_tokens || 0)));
    const maxDur = Math.max(1, ...series.map((p) => Number(p.duration_ms || 0)));
    const maxLogDur = Math.max(1, ...series.map((p) => Math.log1p(Math.max(0, Number(p.duration_ms || 0)))));
    const avgRecentTok = series.length ? Math.round(series.reduce((a, p) => a + Number(p.total_tokens || 0), 0) / series.length) : 0;
    const xAt = (i) => series.length <= 1 ? padX + plotW : padX + (plotW * i) / (series.length - 1);
    const yNorm = (n) => topP + plotH * (1 - Math.max(0, Math.min(1, n)));

    const tokPts = series.length === 1
      ? [[padX, yNorm(series[0].total_tokens / maxTok)], [padX + plotW, yNorm(series[0].total_tokens / maxTok)]]
      : series.map((p, i) => [xAt(i), yNorm(Number(p.total_tokens || 0) / maxTok)]);
    const durPts = series.length === 1
      ? [[padX, yNorm(0.15 + 0.8 * (Math.log1p(series[0].duration_ms || 0) / maxLogDur))], [padX + plotW, yNorm(0.15 + 0.8 * (Math.log1p(series[0].duration_ms || 0) / maxLogDur))]]
      : series.map((p, i) => [xAt(i), yNorm(0.12 + 0.84 * (Math.log1p(Math.max(0, Number(p.duration_ms || 0))) / maxLogDur))]);

    const tokPath = smoothSVGPath(tokPts, topP, topP + plotH);
    const durPath = smoothSVGPath(durPts, topP, topP + plotH);
    const fillPath = tokPts.length ? `${tokPath} L ${tokPts[tokPts.length - 1][0].toFixed(1)} ${(topP + plotH).toFixed(1)} L ${tokPts[0][0].toFixed(1)} ${(topP + plotH).toFixed(1)} Z` : "";
    const avgY = yNorm(avgRecentTok / maxTok);
    const lastPt = series[series.length - 1] || null;
    const lastTokXY = tokPts[tokPts.length - 1];
    const lastDurXY = durPts[durPts.length - 1];

    const chartAria = series.length
      ? `${t("activity.telemetry_trend")}: ${series.length} calls, avg ${fmtTokPlain(avgRecentTok)} tokens, max ${fmtTokPlain(maxTok)} tokens, max latency ${fmtDur(maxDur)}.`
      : (state.lang === "zh" ? "暂无近期 MCP 调用趋势数据" : "No recent MCP calls");

    const svgHTML = series.length ? `
      <svg class="telemetry-svg" id="telemetry-trend-svg" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img" aria-label="${esc(chartAria)}">
        <defs>
          <linearGradient id="cbTokGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#0a84ff" stop-opacity="0.32"/>
            <stop offset="100%" stop-color="#0a84ff" stop-opacity="0.02"/>
          </linearGradient>
        </defs>
        <line x1="${padX}" y1="${avgY.toFixed(1)}" x2="${W - padX}" y2="${avgY.toFixed(1)}" stroke="currentColor" stroke-opacity="0.22" stroke-dasharray="3.5 3.5" stroke-width="1"/>
        <path d="${fillPath}" fill="url(#cbTokGrad)"/>
        <path d="${tokPath}" fill="none" stroke="#0a84ff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
        <path d="${durPath}" fill="none" stroke="#30d158" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
        <line id="telemetry-guide" x1="-10" y1="${topP}" x2="-10" y2="${topP + plotH}" stroke="currentColor" stroke-opacity="0.28" stroke-width="1" visibility="hidden"/>
        <circle id="telemetry-dot-tok" cx="${lastTokXY[0].toFixed(1)}" cy="${lastTokXY[1].toFixed(1)}" r="3.2" fill="#0a84ff"/>
        <circle id="telemetry-dot-dur" cx="${lastDurXY[0].toFixed(1)}" cy="${lastDurXY[1].toFixed(1)}" r="3.2" fill="#30d158"/>
      </svg>` : `<div class="muted" style="text-align:center;padding:30px 0;font-size:12px;">${state.lang === "zh" ? "暂无近期调用数据" : "No recent calls"}</div>`;

    const maxToolTok = Math.max(1, ...breakdown.map((b) => Number(b.total_tokens || 0)));
    const breakdownHTML = breakdown.length ? breakdown.map((b) => {
      const active = state.selectedToolFilter === b.tool_name;
      const tot = Number(b.total_tokens || 0);
      const argsW = Math.max(0, (Number(b.args_tokens || 0) / maxToolTok) * 100);
      const resW = Math.max(0, (Number(b.result_tokens || 0) / maxToolTok) * 100);
      const share = totalTok > 0 ? ((tot * 100) / totalTok) : 0;
      const shareStr = share >= 10 ? `${Math.round(share)}%` : `${share.toFixed(1)}%`;
      return `<button type="button" class="breakdown-row${active ? " active" : ""}" data-telemetry-tool="${esc(b.tool_name)}" aria-pressed="${active ? "true" : "false"}">
        <div class="breakdown-row-top">
          <span class="breakdown-tool-name">${esc(b.tool_name)}<span class="breakdown-calls">${Number(b.call_count || 0).toLocaleString()}×</span></span>
          <span class="breakdown-nums"><strong>${esc(fmtTokPlain(tot))}</strong><span>${esc(shareStr)}</span></span>
        </div>
        <div class="breakdown-track" aria-hidden="true">
          <span class="breakdown-seg-args" style="width:${argsW.toFixed(1)}%"></span>
          <span class="breakdown-seg-res" style="width:${resW.toFixed(1)}%"></span>
        </div>
      </button>`;
    }).join("") : `<div class="muted" style="font-size:12px;padding:12px 0;">${state.lang === "zh" ? "暂无工具数据" : "No tool data yet"}</div>`;

    const a11yRows = series.slice(-10).reverse().map((p) =>
      `<tr><td>${esc(p.tool_name)}</td><td>${esc(fmtTokPlain(p.total_tokens))}</td><td>${esc(fmtDur(p.duration_ms))}</td><td>${esc(p.status)}</td></tr>`
    ).join("");

    panel.innerHTML = `
      <div class="telemetry-head">
        <div class="telemetry-head-meta">
          <span class="telemetry-title">
            <svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><polyline points="2,12 5.5,7.2 8.8,9.8 14,3.8"/><line x1="2" y1="13.5" x2="14" y2="13.5"/></svg>
            ${esc(t("activity.telemetry_title"))}
          </span>
          <span class="telemetry-disclaimer">${esc(t("activity.telemetry_disclaimer"))}</span>
          ${truncNote}
        </div>
        <button type="button" class="icon-btn" id="btn-close-telemetry" aria-label="${esc(t("common.close"))}" title="${esc(t("common.close"))}">✕</button>
      </div>
      <div class="telemetry-kpis">
        <div class="telemetry-kpi">
          <span class="telemetry-kpi-label">${esc(t("activity.telemetry_total"))}</span>
          <strong class="telemetry-kpi-val">${esc(fmtTokPlain(totalTok))}</strong>
          <span class="telemetry-kpi-sub">${state.lang === "zh" ? `参数 ${fmtTokPlain(argsTok)} · 返回 ${fmtTokPlain(resTok)}` : `In ${fmtTokPlain(argsTok)} · Out ${fmtTokPlain(resTok)}`}</span>
        </div>
        <div class="telemetry-kpi">
          <span class="telemetry-kpi-label">${esc(t("activity.telemetry_avg_peak"))}</span>
          <strong class="telemetry-kpi-val">${esc(fmtTokPlain(avgTok))}</strong>
          <span class="telemetry-kpi-sub">${state.lang === "zh" ? `峰值 ${fmtTokPlain(peakTok)}` : `Peak ${fmtTokPlain(peakTok)}`}</span>
        </div>
        <div class="telemetry-kpi">
          <span class="telemetry-kpi-label">${esc(t("activity.telemetry_payload"))}</span>
          <strong class="telemetry-kpi-val">${esc(fmtBytes(totalBytes))}</strong>
          <span class="telemetry-kpi-sub">${state.lang === "zh" ? `返回占比 ${resShare}%` : `Out ${resShare}%`}</span>
        </div>
        <div class="telemetry-kpi">
          <span class="telemetry-kpi-label">${esc(t("activity.telemetry_health"))}</span>
          <strong class="telemetry-kpi-val">${esc(fmtDur(s.avg_duration_ms || 0))}</strong>
          <span class="telemetry-kpi-sub">${esc(okPct)}</span>
        </div>
      </div>
      <div class="telemetry-charts">
        <div class="telemetry-chart-card">
          <div class="telemetry-card-head">
            <strong>${esc(t("activity.telemetry_trend"))}</strong>
            <span>${series.length ? (state.lang === "zh" ? `近 ${series.length} 次均值 ${fmtTokPlain(avgRecentTok)} tok` : `Last ${series.length} avg ${fmtTokPlain(avgRecentTok)} tok`) : ""}</span>
          </div>
          <div class="telemetry-svg-wrap">${svgHTML}</div>
          <div class="telemetry-legend">
            <span class="telemetry-legend-item"><span class="telemetry-swatch tok"></span>${state.lang === "zh" ? "Token (估)" : "Tokens (est.)"}${series.length ? ` · max ${esc(fmtTokPlain(maxTok))}` : ""}</span>
            <span class="telemetry-legend-item"><span class="telemetry-swatch lat"></span>${state.lang === "zh" ? "耗时 (ms)" : "Latency"}${series.length ? ` · max ${esc(fmtDur(maxDur))}` : ""}</span>
          </div>
          ${lastPt ? `<div class="telemetry-hover-bar" id="telemetry-hover-bar">
            <span id="telemetry-hover-metrics">${state.lang === "zh" ? `返回 ${fmtTokPlain(lastPt.result_tokens)}` : `Out ${fmtTokPlain(lastPt.result_tokens)}`} · ${esc(fmtDur(lastPt.duration_ms))}</span>
            <span style="display:inline-flex;align-items:center;gap:6px;">
              <span class="telemetry-tool-pill" id="telemetry-hover-tool">${esc(lastPt.tool_name)}</span>
              <span class="telemetry-status-pill${lastPt.status !== "ok" ? " err" : ""}" id="telemetry-hover-status">${esc(lastPt.status === "ok" ? (state.lang === "zh" ? "成功" : "OK") : lastPt.status)}</span>
            </span>
          </div>` : ""}
          ${series.length ? `<details class="telemetry-a11y-details">
            <summary>${esc(t("activity.telemetry_table"))}</summary>
            <table class="telemetry-a11y-table">
              <thead><tr><th>Tool</th><th>Tokens</th><th>Latency</th><th>Status</th></tr></thead>
              <tbody>${a11yRows}</tbody>
            </table>
          </details>` : ""}
        </div>
        <div class="telemetry-breakdown-card">
          <div class="telemetry-card-head">
            <strong>${esc(t("activity.telemetry_breakdown"))}</strong>
            <span style="display:inline-flex;align-items:center;gap:8px;font-size:10.5px;">
              <span class="telemetry-legend-item"><span class="telemetry-dot args"></span>${state.lang === "zh" ? "参数" : "Args"}</span>
              <span class="telemetry-legend-item"><span class="telemetry-dot res"></span>${state.lang === "zh" ? "返回" : "Result"}</span>
            </span>
          </div>
          <div class="breakdown-list">${breakdownHTML}</div>
        </div>
      </div>
    `;

    // Interactive hover crosshair on trend chart
    const svgEl = $("telemetry-trend-svg");
    if (svgEl && series.length > 1) {
      const updateHover = (idx) => {
        const pt = series[idx] || lastPt;
        const guide = $("telemetry-guide");
        const dt = $("telemetry-dot-tok");
        const dd = $("telemetry-dot-dur");
        if (guide && tokPts[idx]) {
          guide.setAttribute("x1", tokPts[idx][0].toFixed(1));
          guide.setAttribute("x2", tokPts[idx][0].toFixed(1));
          guide.setAttribute("visibility", idx >= 0 ? "visible" : "hidden");
        }
        if (dt && tokPts[idx]) { dt.setAttribute("cx", tokPts[idx][0].toFixed(1)); dt.setAttribute("cy", tokPts[idx][1].toFixed(1)); }
        if (dd && durPts[idx]) { dd.setAttribute("cx", durPts[idx][0].toFixed(1)); dd.setAttribute("cy", durPts[idx][1].toFixed(1)); }
        if ($("telemetry-hover-metrics") && pt) $("telemetry-hover-metrics").textContent = `${state.lang === "zh" ? "返回" : "Out"} ${fmtTokPlain(pt.result_tokens)} · ${fmtDur(pt.duration_ms)}`;
        if ($("telemetry-hover-tool") && pt) $("telemetry-hover-tool").textContent = pt.tool_name;
        if ($("telemetry-hover-status") && pt) {
          $("telemetry-hover-status").textContent = pt.status === "ok" ? (state.lang === "zh" ? "成功" : "OK") : pt.status;
          $("telemetry-hover-status").classList.toggle("err", pt.status !== "ok");
        }
      };
      svgEl.addEventListener("pointermove", (e) => {
        const rect = svgEl.getBoundingClientRect();
        if (rect.width <= 0) return;
        const frac = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
        updateHover(Math.round(frac * (series.length - 1)));
      });
      svgEl.addEventListener("pointerleave", () => {
        const guide = $("telemetry-guide");
        if (guide) guide.setAttribute("visibility", "hidden");
        updateHover(series.length - 1);
      });
    }
  }

  function renderActivityActiveFiltersAndHeader(visibleItems) {
    const titleEl = $("activity-stream-title");
    const summaryEl = $("activity-stats-bar");
    const chipBar = $("activity-active-filters");

    if (titleEl) {
      if (state.selectedSessionID) {
        const sess = state.activitySessions.find((s) => s.id === state.selectedSessionID);
        titleEl.textContent = sess ? `${sess.title} · ${sess.timeRange}` : t("activity.stream_all");
      } else {
        const opt = activeAppOption();
        if (opt) {
          titleEl.textContent = opt.accountNote ? `${opt.displayName} · ${opt.accountNote}` : opt.displayName;
        } else if (state.selectedHostFilter) {
          titleEl.textContent = hostDisplayLabel(state.selectedHostFilter);
        } else {
          titleEl.textContent = t("activity.stream_all");
        }
      }
    }

    const total = visibleItems.length;
    const okCount = visibleItems.filter((c) => c.status === "ok").length;
    const errCount = total - okCount;
    const avgDur = total > 0 ? Math.round(visibleItems.reduce((a, c) => a + Number(c.duration_ms || 0), 0) / total) : 0;
    const tokSum = visibleItems.reduce((a, c) => a + Number(c.est_args_tokens || 0) + Number(c.est_result_tokens || 0), 0);

    if (summaryEl) {
      summaryEl.innerHTML = state.lang === "zh"
        ? `${total} 步 · <span class="act-sum-ok">${okCount} 成功</span>${errCount > 0 ? ` · <span class="act-sum-err">${errCount} 异常</span>` : ""} · 均耗 ${esc(fmtDur(avgDur))} · <span class="act-sum-tok">${esc(fmtTok(tokSum))}</span>`
        : `${total} steps · <span class="act-sum-ok">${okCount} OK</span>${errCount > 0 ? ` · <span class="act-sum-err">${errCount} issues</span>` : ""} · avg ${esc(fmtDur(avgDur))} · <span class="act-sum-tok">${esc(fmtTok(tokSum))}</span>`;
    }

    if (chipBar) {
      const chips = [];
      if (state.selectedHostFilter) {
        chips.push(`<span class="filter-chip active">${esc(t("activity.host_filter_prefix"))}: ${esc(hostDisplayLabel(state.selectedHostFilter))} <button type="button" data-clear-filter="host" aria-label="Clear host filter">✕</button></span>`);
      }
      const opt = activeAppOption();
      if (opt) {
        const lbl = opt.accountNote ? `${opt.displayName} · ${opt.accountNote}` : opt.displayName;
        chips.push(`<span class="filter-chip active">${esc(t("activity.client_filter_prefix"))}: ${esc(lbl)} <button type="button" data-clear-filter="app" aria-label="Clear app filter">✕</button></span>`);
      } else if (state.selectedClientFilter) {
        chips.push(`<span class="filter-chip active">${esc(t("activity.client_filter_prefix"))}: ${esc(shortClientBadgeName(state.selectedClientFilter))} <button type="button" data-clear-filter="app" aria-label="Clear app filter">✕</button></span>`);
      }
      if (state.selectedToolFilter) {
        chips.push(`<span class="filter-chip active">${esc(t("activity.tool_filter_prefix"))}: ${esc(state.selectedToolFilter)} <button type="button" data-clear-filter="tool" aria-label="Clear tool filter">✕</button></span>`);
      }
      if (state.selectedSessionID) {
        const sess = state.activitySessions.find((s) => s.id === state.selectedSessionID);
        if (sess) chips.push(`<span class="filter-chip active">${esc(t("activity.session_filter_prefix"))}: ${esc(sess.title)} <button type="button" data-clear-filter="session" aria-label="Clear session filter">✕</button></span>`);
      }
      if (chips.length) {
        chips.push(`<button type="button" class="link-btn" data-clear-filter="all" style="font-size:11.5px;margin-left:4px;">${esc(t("activity.reset_filters"))}</button>`);
        chipBar.innerHTML = chips.join("");
        chipBar.classList.remove("hidden");
      } else {
        chipBar.innerHTML = "";
        chipBar.classList.add("hidden");
      }
    }
  }

  function renderActivityVisibleList(force = false, opts = {}) {
    const visible = visibleActivityCalls();
    renderActivityActiveFiltersAndHeader(visible);
    updateActivityOrderButton();
    const sig = JSON.stringify([
      state.chronologicalOrder,
      state.selectedHostFilter,
      state.selectedAppFilterKey,
      state.selectedToolFilter,
      state.selectedSessionID,
      Array.from(state.expandedCallIDs),
      visible.map((x) => [x.id, x.call_id, x.status, x.duration_ms]),
    ]);
    if (sig === state.lastActivitySignature && !force) return;
    state.lastActivitySignature = sig;
    const list = $("activity-list");
    const scroller = $("activity-stream-scroll");
    if (!list) return;
    const wasNearLatest = scroller
      ? (state.chronologicalOrder
          ? (scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 96)
          : (scroller.scrollTop < 64))
      : true;
    const prevScrollHeight = scroller ? scroller.scrollHeight : 0;
    const prevScrollTop = scroller ? scroller.scrollTop : 0;

    list.innerHTML = visible.length
      ? visible.map((c) => renderCallRowHTML(c, { inline: true })).join("")
      : `<div class="empty-state">${state.lang === "zh" ? "暂无匹配的工具调用记录" : "No matching tool calls."}</div>`;

    if (state.pendingScrollCallID) {
      const targetItem = findCallItemEl(state.pendingScrollCallID);
      if (targetItem) {
        state.pendingScrollCallID = "";
        requestAnimationFrame(() => targetItem.scrollIntoView({ block: "center", behavior: "smooth" }));
        return;
      }
    }

    if (scroller) {
      if (opts.preservePrepend && state.chronologicalOrder) {
        const delta = scroller.scrollHeight - prevScrollHeight;
        scroller.scrollTop = Math.max(0, prevScrollTop + delta);
      } else if (!opts.preserveScroll && (opts.scrollToLatest || wasNearLatest)) {
        scrollActivityToLatest();
      }
    }
  }

  function selectActivityApp(appKey) {
    const next = (appKey && appKey === state.selectedAppFilterKey) ? "" : (appKey || "");
    state.selectedAppFilterKey = next;
    state.selectedSessionID = "";
    state.lastSidebarSig = "";
    state.lastActivitySignature = "";

    if (next) {
      const opt = activeAppOption();
      if (opt && opt.count === 0 && opt.matchingRawClients.length === 1) {
        state.selectedClientFilter = opt.matchingRawClients[0];
        state.appFilterBackedByClient = opt.matchingRawClients[0];
        state.activityLatestID = 0;
        refreshActivity(true);
        return;
      }
    }
    if (state.appFilterBackedByClient) {
      if (state.selectedClientFilter === state.appFilterBackedByClient) state.selectedClientFilter = "";
      state.appFilterBackedByClient = "";
      state.activityLatestID = 0;
      refreshActivity(true);
      return;
    }
    state.selectedClientFilter = "";
    renderActivitySidebar(state.activityStats || {});
    renderActivityVisibleList(true, { scrollToLatest: true });
  }

  function updateActivityMoreBar() {
    const bar = $("activity-more-bar");
    const btn = $("btn-activity-more");
    const scroller = $("activity-stream-scroll");
    const list = $("activity-list");
    if (!bar || !btn) return;
    if (scroller && list) {
      if (state.chronologicalOrder) {
        if (bar.nextElementSibling !== list) scroller.insertBefore(bar, list);
      } else {
        if (list.nextElementSibling !== bar) scroller.appendChild(bar);
      }
    }
    const show = Boolean(state.activityHasMore && state.activityNextCursor > 0 && !state.selectedSessionID);
    bar.classList.toggle("hidden", !show);
    btn.disabled = Boolean(state.inFlight.activityMore);
  }

  async function refreshActivity(force = false, opts = {}) {
    const append = Boolean(opts.append);
    if (!force && !append && !$("activity-live").checked) return;
    if (!force && !append && state.inFlight.activity) return;
    if (append && (!state.activityHasMore || !state.activityNextCursor || state.inFlight.activityMore)) return;

    if (force && !append && state.activityAbort) {
      state.activityAbort.abort();
      state.activityAbort = null;
    }
    if (!append && !state.embeddedStatus) {
      ensureHubStatusLoaded().then(() => {
        if (state.tab === "activity") {
          state.lastSidebarSig = "";
          renderActivitySidebar(state.activityStats || {});
          renderActivityVisibleList(true);
        }
      });
    }
    const ctrl = new AbortController();
    if (!append) {
      state.activityAbort = ctrl;
      state.inFlight.activity = true;
    } else {
      state.inFlight.activityMore = true;
      updateActivityMoreBar();
    }

    try {
      const q = new URLSearchParams({ limit: "60" });
      const search = $("activity-search").value.trim();
      const st = $("activity-status-filter").value;
      const principalFilter = $("activity-principal-filter").value;
      const hostFilter = state.selectedHostFilter || "";
      if (search) q.set("query", search);
      if (st) q.set("status", st);
      if (principalFilter) q.set("principal_id", principalFilter);
      if (hostFilter) q.set("host_id", hostFilter);
      if (state.selectedToolFilter) q.set("tool", state.selectedToolFilter);
      if (state.selectedClientFilter) q.set("client_name", state.selectedClientFilter);

      if (append) {
        q.set("before_id", String(state.activityNextCursor));
        q.set("skip_stats", "1");
      } else if (!force && state.activityLatestID > 0 && !search) {
        q.set("if_changed_after_id", String(state.activityLatestID));
      }

      const data = await api(`/api/activity?${q.toString()}`, { signal: ctrl.signal });
      if (data.unchanged === true && !append && !force) return;

      const items = (data.calls || data.items || []).slice();
      if (!append && typeof data.latest_id === "number") {
        state.activityLatestID = data.latest_id;
      } else if (!append && items.length > 0 && typeof items[0].id === "number") {
        state.activityLatestID = items[0].id;
      }
      state.activityHasMore = Boolean(data.has_more);
      state.activityNextCursor = Number(data.next_cursor || 0);

      if (append) {
        if (items.length) {
          state.activityCalls = state.activityCalls.concat(items);
          state.lastSidebarSig = "";
          renderActivitySidebar(state.activityStats || {});
          renderActivityVisibleList(true, { preservePrepend: true });
        }
        updateActivityMoreBar();
        return;
      }

      const s = data.stats || {};
      const wasEmpty = state.activityCalls.length === 0;
      state.activityStats = s;
      state.activityCalls = items;

      const distinctPrincipals = Array.isArray(s.distinct_principals) ? s.distinct_principals : [];
      const pSel = $("activity-principal-filter");
      const prevVal = pSel.value;
      const pSig = JSON.stringify([state.lang, prevVal, distinctPrincipals]);
      if (pSig !== state.lastPrincipalSig && document.activeElement !== pSel) {
        state.lastPrincipalSig = pSig;
        const optsHTML = [`<option value="">${esc(t("activity.all_principals"))}</option>`]
          .concat(distinctPrincipals.map((pid) => `<option value="${esc(pid)}">${esc(formatPrincipalLabel(pid))}</option>`));
        if (prevVal && !distinctPrincipals.includes(prevVal)) optsHTML.push(`<option value="${esc(prevVal)}">${esc(formatPrincipalLabel(prevVal))}</option>`);
        pSel.innerHTML = optsHTML.join("");
        pSel.value = prevVal;
      }

      renderActivitySidebar(s);
      renderTelemetryPanel(s);
      updateActivityMoreBar();
      renderActivityVisibleList(force, { scrollToLatest: force || wasEmpty });
    } catch (e) {
      if (e && e.name === "AbortError") return;
      if ($("activity-stats-bar")) $("activity-stats-bar").textContent = e.message;
    } finally {
      if (!append) {
        if (state.activityAbort === ctrl) state.activityAbort = null;
        state.inFlight.activity = false;
      } else {
        state.inFlight.activityMore = false;
        updateActivityMoreBar();
      }
    }
  }

  function prettyJSON(raw) {
    if (!raw) return "{}";
    try { return JSON.stringify(JSON.parse(raw), null, 2); } catch { return String(raw); }
  }

  const DETAIL_PREVIEW_CHARS = 12000;

  function findCallItemEl(callID) {
    const list = $("activity-list");
    if (!list || !callID) return null;
    for (const el of list.children) {
      if (el.dataset && el.dataset.callId === callID) return el;
    }
    return null;
  }

  function renderCallDetailInnerHTML(callID) {
    const entry = state.callDetails.get(callID);
    if (!entry || (entry.loading && !entry.data)) {
      return `<div class="call-detail-loading">${state.lang === "zh" ? "正在加载调用详情…" : "Loading call details…"}</div>`;
    }
    if (entry.error && !entry.data) {
      return `<div class="inline-feedback call-detail-err" role="alert">
        <span>${esc(entry.error)}</span>
        <button type="button" class="btn secondary sm" data-retry-call-id="${esc(callID)}">${esc(t("common.refresh"))}</button>
      </div>`;
    }
    const c = entry.data;
    const prettyArgs = entry.prettyArgs ?? prettyJSON(c.args_json || "{}");
    const resultText = entry.resultText ?? (c.result_summary || "");
    const argsTrunc = !entry.showFullArgs && prettyArgs.length > DETAIL_PREVIEW_CHARS;
    const resTrunc = !entry.showFullResult && resultText.length > DETAIL_PREVIEW_CHARS;
    const argsDisplay = argsTrunc ? prettyArgs.slice(0, DETAIL_PREVIEW_CHARS) + "\n…" : prettyArgs;
    const resDisplay = resTrunc ? resultText.slice(0, DETAIL_PREVIEW_CHARS) + "\n…" : (resultText || "(empty)");

    const metaItems = [
      ["Call ID", c.call_id || callID],
      c.host_id ? [state.lang === "zh" ? "主机" : "Host", `${hostDisplayLabel(c.host_id)} (${c.host_id})`] : null,
      [state.lang === "zh" ? "来源" : "Caller", `${c.caller_class || "—"}${c.client_name ? ` · ${c.client_name}` : ""}`],
      c.principal_id ? [state.lang === "zh" ? "端点" : "Endpoint", c.principal_id] : null,
      [state.lang === "zh" ? "时间" : "Time", fmtTime(c.at)],
      [state.lang === "zh" ? "耗时" : "Duration", `${c.duration_ms ?? 0} ms`],
      ["Tokens", `in ${c.est_args_tokens || 0} · out ${c.est_result_tokens || 0}`],
    ].filter(Boolean);

    return `
      <div class="call-detail-meta">
        ${metaItems.map(([k, v]) => `<span class="call-detail-meta-item"><span class="call-detail-meta-k">${esc(k)}</span><span class="call-detail-meta-v">${esc(v)}</span></span>`).join("")}
      </div>
      ${c.error_message ? `<div class="inline-feedback" role="alert">${esc(c.error_message)}</div>` : ""}
      <div class="call-detail-section">
        <div class="card-head compact-head">
          <span class="field-label">${state.lang === "zh" ? "请求参数 (Arguments)" : "Arguments"}</span>
          <div class="header-actions">
            ${argsTrunc ? `<button type="button" class="link-btn" data-expand-field="args" data-detail-call-id="${esc(callID)}">${esc(t("activity.show_full"))} (${prettyArgs.length})</button>` : ""}
            <button type="button" class="btn secondary sm" data-copy-field="args" data-detail-call-id="${esc(callID)}">${esc(t("common.copy"))}</button>
          </div>
        </div>
        <pre class="code-box">${esc(argsDisplay)}</pre>
      </div>
      <div class="call-detail-section">
        <div class="card-head compact-head">
          <span class="field-label">${state.lang === "zh" ? "返回结果 (Result)" : "Result"}</span>
          <div class="header-actions">
            ${resTrunc ? `<button type="button" class="link-btn" data-expand-field="result" data-detail-call-id="${esc(callID)}">${esc(t("activity.show_full"))} (${resultText.length})</button>` : ""}
            <button type="button" class="btn secondary sm" data-copy-field="result" data-detail-call-id="${esc(callID)}">${esc(t("common.copy"))}</button>
          </div>
        </div>
        <pre class="code-box call-detail-result-box">${esc(resDisplay)}</pre>
      </div>
    `;
  }

  function updateCallItemDOM(callID) {
    const itemEl = findCallItemEl(callID);
    if (!itemEl) return;
    const expanded = state.expandedCallIDs.has(callID);
    itemEl.classList.toggle("expanded", expanded);
    const rowEl = itemEl.querySelector(":scope > .call-row");
    if (rowEl) {
      rowEl.classList.toggle("selected", expanded);
      rowEl.setAttribute("aria-expanded", expanded ? "true" : "false");
    }
    let panel = itemEl.querySelector(":scope > .call-detail-panel");
    if (expanded) {
      if (!panel) {
        panel = document.createElement("div");
        panel.className = "call-detail-panel";
        panel.dataset.detailFor = callID;
        itemEl.appendChild(panel);
      }
      panel.innerHTML = renderCallDetailInnerHTML(callID);
    } else if (panel) {
      panel.remove();
    }
  }

  async function loadCallDetail(callID, force = false) {
    if (!callID) return;
    const prev = state.callDetails.get(callID);
    if (!force && prev && (prev.data || prev.loading)) {
      updateCallItemDOM(callID);
      return;
    }
    if (state.detailAborts.has(callID)) {
      state.detailAborts.get(callID).abort();
      state.detailAborts.delete(callID);
    }
    const ctrl = new AbortController();
    state.detailAborts.set(callID, ctrl);
    state.callDetails.set(callID, { loading: true, data: prev?.data || null, error: "" });
    updateCallItemDOM(callID);

    try {
      const d = await api(`/api/activity/detail?id=${encodeURIComponent(callID)}`, { signal: ctrl.signal });
      // CRITICAL FIX: tool_call_detail wraps record under `call`.
      const c = d.call || d;
      state.callDetails.set(callID, {
        loading: false,
        data: c,
        error: "",
        prettyArgs: prettyJSON(c.args_json || "{}"),
        resultText: c.result_summary || "",
        showFullArgs: false,
        showFullResult: false,
      });
      if (state.expandedCallIDs.has(callID)) {
        updateCallItemDOM(callID);
      }
    } catch (e) {
      if (e && e.name === "AbortError") return;
      state.callDetails.set(callID, { loading: false, data: null, error: e.message || "Failed to load detail" });
      if (state.expandedCallIDs.has(callID)) {
        updateCallItemDOM(callID);
      }
    } finally {
      if (state.detailAborts.get(callID) === ctrl) {
        state.detailAborts.delete(callID);
      }
    }
  }

  function toggleActivityDetail(callID, opts = {}) {
    if (!callID) return;
    const wasOpen = state.expandedCallIDs.has(callID);
    if (wasOpen && !opts.forceOpen) {
      state.expandedCallIDs.delete(callID);
      if (state.detailAborts.has(callID)) {
        state.detailAborts.get(callID).abort();
        state.detailAborts.delete(callID);
      }
      updateCallItemDOM(callID);
      return;
    }
    state.expandedCallIDs.add(callID);
    updateCallItemDOM(callID);
    loadCallDetail(callID, Boolean(opts.forceReload));
    const itemEl = findCallItemEl(callID);
    if (itemEl) {
      requestAnimationFrame(() => {
        itemEl.scrollIntoView({ block: opts.scrollIntoView ? "center" : "nearest" });
      });
    }
  }

  async function deleteSingleActivityCall(callID) {
    if (!callID) return;
    const ok = await confirmAction(t("activity.delete_one_title"), `${t("activity.delete_one_body")} (${callID})`, t("common.delete"));
    if (!ok) return;
    try {
      await api("/api/activity/delete", { method: "POST", body: { call_ids: [callID] } });
      if (state.detailAborts.has(callID)) {
        state.detailAborts.get(callID).abort();
        state.detailAborts.delete(callID);
      }
      state.expandedCallIDs.delete(callID);
      state.callDetails.delete(callID);
      state.activityCalls = state.activityCalls.filter((c) => c.call_id !== callID);
      state.lastSidebarSig = "";
      state.lastActivitySignature = "";
      state.activityLatestID = 0;
      renderActivityVisibleList(true, { preserveScroll: true });
      showToast(state.lang === "zh" ? "已删除记录" : "Deleted");
      refreshActivity(true);
    } catch (err) {
      showToast(err.message);
    }
  }

  function renderMessageBubble(m) {
    const dir = m.direction === "outbound" ? "outbound" : "inbound";
    const fullText = String(m.summary || "");
    const lines = fullText.split("\n");
    const isLong = fullText.length > 1200 || lines.length > 20;
    const expanded = state.expandedMessages.has(m.message_id);
    let body = fullText;
    if (isLong && !expanded) body = lines.slice(0, 16).join("\n").slice(0, 1000) + "\n…";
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

  async function loadProjectSessions(projectID, hostID) {
    const key = `${hostID || ""}|${projectID}`;
    const entry = state.expandedSessions.get(key) || { open: true, items: [], loading: true, error: "" };
    entry.open = true;
    entry.loading = true;
    entry.error = "";
    state.expandedSessions.set(key, entry);
    renderProjectsList();
    try {
      const q = new URLSearchParams({ project_id: projectID });
      if (hostID) q.set("host_id", hostID);
      const res = await api(`/api/projects/sessions?${q.toString()}`);
      const items = Array.isArray(res) ? res : (res.sessions || []);
      entry.items = items;
      entry.loading = false;
    } catch (e) {
      entry.loading = false;
      entry.error = e.message;
    }
    renderProjectsList();
  }

  function renderProjectsList() {
    const list = state.projects || [];
    const hosts = managedProjectHosts();
    const showHostPill = hosts.length > 1 || list.some((p) => p.host_id && state.embeddedStatus?.local_host?.host_id && p.host_id !== state.embeddedStatus.local_host.host_id);
    const el = $("projects-list");
    if (!el) return;
    if (!list.length) {
      el.innerHTML = `<div class="empty-state glass-surface" style="border-radius:16px;">${esc(t("projects.empty"))}</div>`;
      return;
    }
    el.innerHTML = list.map((p) => {
      const hLabel = p.host_id ? hostDisplayLabel(p.host_id) : "";
      const isLocal = !p.host_id || (state.embeddedStatus?.local_host?.host_id && p.host_id === state.embeddedStatus.local_host.host_id);
      const sKey = `${p.host_id || ""}|${p.project_id}`;
      const sesState = state.expandedSessions.get(sKey);
      const sesOpen = Boolean(sesState?.open);
      const unavailable = p.available === false || p.status === "unavailable";
      return `<div class="card glass-surface">
        <div class="card-head">
          <div class="project-card-head">
            <span class="card-icon-badge" data-tint="${unavailable ? "amber" : "indigo"}" aria-hidden="true">
              <svg class="ui-icon" viewBox="0 0 16 16"><path d="M1.75 4.5a1 1 0 0 1 1-1h3.2l1.4 1.6h5.9a1 1 0 0 1 1 1v5.9a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1z"/></svg>
            </span>
            <div style="min-width:0;">
              <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
                <strong>${esc(p.name)}</strong>
                ${showHostPill && hLabel ? `<span class="pill ${isLocal ? "ok" : ""}">${esc(hLabel)}${isLocal ? ` · ${esc(t("hub.local_badge"))}` : ""}</span>` : ""}
                ${unavailable ? `<span class="pill warn">${state.lang === "zh" ? "不可用" : "Unavailable"}</span>` : ""}
              </div>
              <div class="muted mono-text" style="margin-top:2px;">${esc(p.project_id)}</div>
            </div>
          </div>
          <div class="header-actions wrap">
            <button type="button" class="btn secondary sm proj-sessions-btn" data-pid="${esc(p.project_id)}" data-hid="${esc(p.host_id || "")}">${esc(t("projects.sessions"))}${sesOpen ? " ▾" : " ▸"}</button>
            <button type="button" class="btn secondary sm proj-rename" data-pid="${esc(p.project_id)}" data-hid="${esc(p.host_id || "")}" data-name="${esc(p.name)}">${state.lang === "zh" ? "重命名" : "Rename"}</button>
            <button type="button" class="btn danger sm proj-arch" data-pid="${esc(p.project_id)}" data-hid="${esc(p.host_id || "")}">${state.lang === "zh" ? "移除" : "Remove"}</button>
          </div>
        </div>
        <div class="stack" style="gap:8px;">
          ${(p.roots || []).map((r) => `<div class="project-root-row">
            <span class="pill ${r.writable ? "ok" : ""}">${r.writable ? "RW" : "RO"}</span>
            <span class="project-root-path" title="${esc(r.path)}">${esc(r.path)}</span>
            <button type="button" class="btn secondary sm proj-copy-path" data-path="${esc(r.path)}">${esc(t("common.copy"))}</button>
          </div>`).join("")}
        </div>
        ${sesOpen ? `<div class="project-sessions-panel">
          <div class="form-row wrap">
            <strong class="field-label">${esc(t("projects.sessions"))}</strong>
            <span class="spacer"></span>
            <input class="input sm" data-new-ses-title="${esc(sKey)}" placeholder="${state.lang === "zh" ? "会话标题（可选）" : "Session title (optional)"}" />
            <button type="button" class="btn primary sm proj-ses-open" data-pid="${esc(p.project_id)}" data-hid="${esc(p.host_id || "")}" data-skey="${esc(sKey)}">${esc(t("projects.new_session"))}</button>
          </div>
          ${sesState.loading ? `<div class="muted">Loading…</div>` : (sesState.error ? `<div class="inline-feedback">${esc(sesState.error)}</div>` : (sesState.items?.length ? sesState.items.map((s) => `
            <div class="sub-item">
              <div style="min-width:0;flex:1;">
                <strong>${esc(s.title || s.session_id)}</strong>
                <span class="muted mono-text" style="margin-left:8px;">${esc(s.session_id)} · ${esc(s.caller_class || "")}</span>
              </div>
              <button type="button" class="btn danger sm proj-ses-arch" data-sid="${esc(s.session_id)}" data-pid="${esc(p.project_id)}" data-hid="${esc(p.host_id || "")}">${state.lang === "zh" ? "归档" : "Archive"}</button>
            </div>
          `).join("") : `<div class="muted">${esc(t("projects.no_sessions"))}</div>`))}
        </div>` : ""}
      </div>`;
    }).join("");

    el.querySelectorAll(".proj-copy-path").forEach((b) => {
      b.addEventListener("click", () => copyText(b.dataset.path, b));
    });
    el.querySelectorAll(".proj-sessions-btn").forEach((b) => {
      b.addEventListener("click", () => {
        const key = `${b.dataset.hid}|${b.dataset.pid}`;
        const cur = state.expandedSessions.get(key);
        if (cur?.open) {
          cur.open = false;
          renderProjectsList();
        } else {
          loadProjectSessions(b.dataset.pid, b.dataset.hid);
        }
      });
    });
    el.querySelectorAll(".proj-ses-open").forEach((b) => {
      b.addEventListener("click", async () => {
        const titleInput = el.querySelector(`[data-new-ses-title="${CSS.escape(b.dataset.skey)}"]`);
        const body = { project_id: b.dataset.pid, title: titleInput?.value.trim() || "Web Console Session", caller_class: "remote_ai" };
        if (b.dataset.hid) body.host_id = b.dataset.hid;
        try {
          await api("/api/projects/sessions/open", { method: "POST", body });
          showToast(state.lang === "zh" ? "会话已创建" : "Session created");
          loadProjectSessions(b.dataset.pid, b.dataset.hid);
        } catch (e) { showToast(e.message); }
      });
    });
    el.querySelectorAll(".proj-ses-arch").forEach((b) => {
      b.addEventListener("click", async () => {
        const body = { session_id: b.dataset.sid };
        if (b.dataset.hid) body.host_id = b.dataset.hid;
        try {
          await api("/api/projects/sessions/archive", { method: "POST", body });
          showToast(state.lang === "zh" ? "会话已归档" : "Session archived");
          loadProjectSessions(b.dataset.pid, b.dataset.hid);
        } catch (e) { showToast(e.message); }
      });
    });
    el.querySelectorAll(".proj-rename").forEach((b) => {
      b.addEventListener("click", async () => {
        const next = prompt(state.lang === "zh" ? "输入新项目名称：" : "New project name:", b.dataset.name);
        if (!next || !next.trim()) return;
        try {
          const body = { project_id: b.dataset.pid, name: next.trim() };
          if (b.dataset.hid) body.host_id = b.dataset.hid;
          await api("/api/projects/rename", { method: "POST", body });
          showToast("Updated");
          refreshProjects();
        } catch (e) { showToast(e.message); }
      });
    });
    el.querySelectorAll(".proj-arch").forEach((b) => {
      b.addEventListener("click", async () => {
        const ok = await confirmAction(t("projects.remove_confirm_title"), t("projects.remove_confirm_body"), state.lang === "zh" ? "移除" : "Remove");
        if (!ok) return;
        try {
          const body = { project_id: b.dataset.pid };
          if (b.dataset.hid) body.host_id = b.dataset.hid;
          await api("/api/projects/archive", { method: "POST", body });
          showToast("Removed");
          refreshProjects();
        } catch (e) { showToast(e.message); }
      });
    });
  }

  async function refreshProjects() {
    try {
      await ensureHubStatusLoaded();
      syncProjectHostSelectors();
      const hostFilter = state.selectedProjectHost || "*";
      const data = await api(`/api/projects?host_id=${encodeURIComponent(hostFilter)}`);
      state.projects = Array.isArray(data) ? data : (data.projects || []);
      renderProjectsList();
    } catch (e) {
      $("projects-list").innerHTML = `<div class="empty-state">${esc(e.message)}</div>`;
    }
  }

  function selectedPrincipalParts() {
    const raw = $("perm-principal").value || state.selectedPrincipalKey || "remote_ai|remote:all";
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
      const selEl = $("perm-principal");
      const currentKey = selEl.value;
      const optionRows = [];
      const hasRemoteAll = principals.some((p) => p.caller_class === "remote_ai" && p.principal_id === "remote:all");
      if (!hasRemoteAll) {
        optionRows.push(`<option value="remote_ai|remote:all">${esc(state.lang === "zh" ? "全部远程通道共享 · remote:all" : "All Remote Channels · remote:all")}</option>`);
      }
      for (const p of principals) {
        const val = `${p.caller_class}|${p.principal_id}`;
        const label = p.principal_id === "remote:all"
          ? (state.lang === "zh" ? "全部远程通道共享 · remote:all" : "All Remote Channels · remote:all")
          : `${p.label} · ${p.kind}${p.active ? "" : (state.lang === "zh" ? " (未激活)" : " (inactive)")}`;
        optionRows.push(`<option value="${esc(val)}">${esc(label)}</option>`);
      }
      if (optionRows.length) {
        selEl.innerHTML = optionRows.join("");
        const validValues = Array.from(selEl.options).map((o) => o.value);
        selEl.value = validValues.includes(currentKey) ? currentKey : validValues[0];
        state.selectedPrincipalKey = selEl.value;
      }

      const isLiveGrant = (g) => !g.revoked_at || g.revoked_at === "0001-01-01T00:00:00Z";
      const activeSel = selectedPrincipalParts();
      const liveFiles = (data.files?.grants || []).filter(isLiveGrant);
      const liveShell = (data.shell?.grants || []).filter(isLiveGrant);
      const coveredByAll = activeSel.caller_class === "remote_ai" && activeSel.principal_id !== "remote:all" &&
        (liveFiles.some((g) => g.principal_id === "remote:all") || liveShell.some((g) => g.principal_id === "remote:all"));
      const banner = $("perm-covered-banner");
      if (coveredByAll) {
        $("perm-covered-text").textContent = state.lang === "zh"
          ? "当前端点已由共享授权 remote:all 覆盖，无需逐个端点重复授予权限。"
          : "This endpoint is already covered by the shared remote:all grant.";
        banner.classList.remove("hidden");
      } else {
        banner.classList.add("hidden");
      }

      $("perm-files-pill").textContent = liveFiles.length ? (state.lang === "zh" ? "已授权" : "Active") : (state.lang === "zh" ? "未授权" : "Not Granted");
      $("perm-files-pill").className = "pill " + (liveFiles.length ? "ok" : "warn");
      $("perm-files-body").innerHTML = liveFiles.length
        ? liveFiles.map((g) => `<div class="sub-item">
            <div style="min-width:0;flex:1;"><strong>${esc((g.roots || []).join(", "))}</strong> · <span class="mono-text">${esc((g.actions || []).join(", "))}</span> <span class="muted">${esc(g.principal_id || "")}</span></div>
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

      $("perm-shell-pill").textContent = liveShell.length ? (state.lang === "zh" ? "已授权" : "Active") : (state.lang === "zh" ? "未授权" : "Not Granted");
      $("perm-shell-pill").className = "pill " + (liveShell.length ? "ok" : "warn");
      $("perm-shell-body").innerHTML = liveShell.length
        ? liveShell.map((g) => `<div class="sub-item">
            <div style="min-width:0;flex:1;"><strong>Shell Access</strong> · scope: ${esc(g.scope || "full")} · <span class="muted mono-text">${esc(g.principal_id || g.grant_id)}</span></div>
            <button type="button" class="btn danger sm rev-shell" data-gid="${esc(g.grant_id)}">${state.lang === "zh" ? "撤销" : "Revoke"}</button>
          </div>`).join("")
        : `<div><button type="button" class="btn primary" id="btn-grant-shell">${state.lang === "zh" ? "授予 Shell 执行权限" : "Grant Shell Access"}</button></div>`;
      $("perm-shell-body").querySelectorAll(".rev-shell").forEach((b) => {
        b.addEventListener("click", async () => {
          try {
            await api("/api/permissions/shell/revoke", { method: "POST", body: { grant_id: b.dataset.gid } });
            showToast("Revoked");
            refreshPermissions();
          } catch (e) { showToast(e.message); }
        });
      });
      $("btn-grant-shell")?.addEventListener("click", async () => {
        try {
          const payload = { caller_class: activeSel.caller_class, confirm_full_user_shell: true };
          if (activeSel.principal_id) payload.principal_id = activeSel.principal_id;
          await api("/api/permissions/shell/grant", { method: "POST", body: payload });
          showToast("Shell Access granted");
          refreshPermissions();
        } catch (e) { showToast(e.message); }
      });
    } catch (e) {
      showToast(e.message);
    }
  }

  function buildEmbeddedMCPURL(emb) {
    const cfURL = (state.cloudflareStatus?.effective_url || state.cloudflareStatus?.public_url || "").trim();
    const pub = (emb?.public_url || cfURL || "").trim();
    if (pub) return pub.endsWith("/") ? `${pub}mcp` : `${pub}/mcp`;
    const addr = (emb?.effective_addr || emb?.listen_addr || $("emb-listen").value || "127.0.0.1:8090").trim();
    if (addr.startsWith("http://") || addr.startsWith("https://")) return addr.endsWith("/") ? `${addr}mcp` : `${addr}/mcp`;
    return `http://${addr}/mcp`;
  }

  function isLoopbackURL(raw) {
    try {
      const h = new URL(raw).hostname.toLowerCase().replace(/^\[|\]$/g, "");
      return h === "127.0.0.1" || h === "localhost" || h === "::1" || h === "0.0.0.0";
    } catch {
      return false;
    }
  }

  function hasRemoteEmbeddedURL(emb, cf) {
    const pub = (emb?.public_url || cf?.effective_url || cf?.public_url || "").trim();
    if (pub && !isLoopbackURL(pub)) return true;
    return false;
  }

  function updateTokenScopeWarning(emb = state.embeddedStatus, cf = state.cloudflareStatus) {
    const warnEl = $("emb-scope-warn");
    if (!warnEl) return;
    const scope = $("emb-token-scope")?.value || "local_mcp";
    const remoteActive = hasRemoteEmbeddedURL(emb, cf) || Boolean(emb?.accept_peers);
    if (scope === "local_mcp" && remoteActive) {
      warnEl.textContent = state.lang === "zh"
        ? "提示：当前启用了公网/Cloudflare 或多机 Hub，local_mcp 令牌仅允许本机直连（经由 Cloudflare/远程访问会返回 401）。远程客户端请选择 remote_ai。"
        : "Note: Public URL / Cloudflare or multi-host Hub is active. local_mcp tokens reject proxied/remote requests (401) — switch to remote_ai for remote clients.";
      warnEl.classList.remove("hidden");
    } else {
      warnEl.textContent = "";
      warnEl.classList.add("hidden");
    }
  }

  function updateEmbeddedHTTPSnippet(emb) {
    const url = buildEmbeddedMCPURL(emb);
    const tok = state.latestEmbeddedToken || "<PASTE_BEARER_TOKEN>";
    $("emb-http-snippet").textContent = JSON.stringify({
      mcpServers: {
        "codebridge-http": {
          url,
          headers: { Authorization: `Bearer ${tok}` },
        },
      },
    }, null, 2);
  }

  function updateMCPSnippet(ov) {
    const defaultBin = isLinux ? "/usr/local/bin/codebridged" : (isMac ? "/usr/local/bin/codebridged" : "C:\\Program Files\\CodeBridge\\codebridged.exe");
    const bin = ov?.daemon?.binary_path || defaultBin;
    $("mcp-snippet").textContent = JSON.stringify({
      mcpServers: { codebridge: { command: bin, args: ["mcp-stdio"] } },
    }, null, 2);
  }

  function formatCapPills(caps) {
    if (!caps || typeof caps !== "object" || Array.isArray(caps)) {
      return (Array.isArray(caps) ? caps : []).map((c) => `<span class="cap-pill on">${esc(c)}</span>`).join("");
    }
    const keys = ["files", "shell", "browser", "computer"];
    return keys.filter((k) => k in caps).map((k) => `<span class="cap-pill${caps[k] ? " on" : ""}">${esc(k)}: ${caps[k] ? "on" : "off"}</span>`).join("");
  }

  function openActivityFiltered({ hostID = "", clientName = "" }) {
    state.selectedHostFilter = hostID || "";
    state.selectedSessionID = "";
    state.selectedToolFilter = "";
    state.appFilterBackedByClient = "";
    if (clientName) {
      const info = resolveCallerDisplay("remote_ai", clientName, "");
      const note = extractClientAccountNote(clientName).toLowerCase();
      const match = state.activityAppOptions.find((o) => o.info.key === info.key && (!note || (o.accountNote || "").toLowerCase() === note));
      state.selectedAppFilterKey = match ? match.id : info.key;
      state.selectedClientFilter = "";
    } else {
      state.selectedAppFilterKey = "";
      state.selectedClientFilter = "";
    }
    state.lastActivitySignature = "";
    state.lastSidebarSig = "";
    state.activityLatestID = 0;
    switchTab("activity");
  }

  function openHostMetaModal(host) {
    state.editingHost = host;
    $("host-meta-id").textContent = host.host_id || "—";
    $("host-meta-reported").textContent = host.reported_name || host.name || host.host_id || "—";
    $("host-meta-name").value = (host.reported_name && host.name === host.reported_name) ? "" : (host.name || "");
    $("host-meta-note").value = host.note || "";
    $("host-meta-error").classList.add("hidden");
    const dlg = $("host-meta-dialog");
    if (!dlg.open) dlg.showModal();
    $("host-meta-name").focus();
  }

  function openOAuthClientModal(client) {
    state.editingOAuthClient = client;
    $("oauth-edit-id").textContent = client.client_id || "—";
    $("oauth-edit-name").value = client.name || "";
    $("oauth-edit-note").value = client.note || "";
    $("oauth-edit-error").classList.add("hidden");
    const dlg = $("oauth-client-dialog");
    if (!dlg.open) dlg.showModal();
    $("oauth-edit-name").focus();
  }

  function confirmAction(title, message, confirmLabel) {
    const dlg = $("confirm-dialog");
    $("confirm-title").textContent = title;
    $("confirm-message").textContent = message;
    $("btn-confirm-ok").textContent = confirmLabel || t("common.confirm");
    return new Promise((resolve) => {
      dlg.addEventListener("close", () => {
        const val = dlg.returnValue;
        dlg.returnValue = "";
        resolve(val === "confirm");
      }, { once: true });
      dlg.showModal();
    });
  }

  function renderManagedHosts(emb) {
    const listEl = $("hub-hosts-list");
    if (!listEl) return;
    const hosts = [];
    if (emb?.local_host?.host_id) hosts.push(Object.assign({}, emb.local_host, { is_local: true, connected: emb.local_host.online ?? (emb.local_host.connected !== false) }));
    for (const p of emb?.peers || []) hosts.push(Object.assign({}, p, { is_local: Boolean(p.is_local), connected: Boolean(p.online ?? p.connected) }));
    if (!hosts.length) {
      listEl.innerHTML = `<div class="empty-state">${esc(t("hub.empty_hosts"))}</div>`;
      return;
    }
    listEl.innerHTML = hosts.map((h) => {
      const online = Boolean(h.connected);
      const displayName = h.name || h.reported_name || h.host_id;
      const showReportedDiff = h.reported_name && h.reported_name !== displayName;
      const metaParts = [h.host_id, [h.os, h.arch].filter(Boolean).join("/"), h.version ? `v${h.version}` : "", typeof h.tool_count === "number" ? `${h.tool_count} tools` : ""].filter(Boolean);
      return `<div class="host-card" data-host-id="${esc(h.host_id)}">
        <div class="host-row-head">
          <div class="host-title-block">
            <div class="host-title-line">
              <span class="status-dot ${online ? "ok" : "warn"}" aria-hidden="true"></span>
              <span class="host-title">${esc(displayName)}</span>
              ${h.is_local ? `<span class="pill ok">${esc(t("hub.local_badge"))}</span>` : ""}
              ${!online ? `<span class="pill warn">offline</span>` : ""}
            </div>
            <div class="host-sub">${esc(metaParts.join(" · "))}${showReportedDiff ? ` · ${esc(t("hub.reported_name"))}: ${esc(h.reported_name)}` : ""}</div>
            ${h.note ? `<div class="host-note">${esc(h.note)}</div>` : ""}
          </div>
          <div class="header-actions wrap">
            <button type="button" class="btn secondary sm host-edit" data-hid="${esc(h.host_id)}">${esc(t("common.edit"))}</button>
            <button type="button" class="btn secondary sm host-logs" data-hid="${esc(h.host_id)}">${esc(t("common.logs"))}</button>
            ${!h.is_local ? `<button type="button" class="btn danger sm host-revoke" data-hid="${esc(h.host_id)}">${esc(t("common.revoke"))}</button>` : ""}
          </div>
        </div>
        <div class="host-badges">${formatCapPills(h.capabilities)}</div>
      </div>`;
    }).join("");

    const byID = new Map(hosts.map((h) => [h.host_id, h]));
    listEl.querySelectorAll(".host-edit").forEach((btn) => btn.addEventListener("click", () => {
      const h = byID.get(btn.dataset.hid);
      if (h) openHostMetaModal(h);
    }));
    listEl.querySelectorAll(".host-logs").forEach((btn) => btn.addEventListener("click", () => openActivityFiltered({ hostID: btn.dataset.hid })));
    listEl.querySelectorAll(".host-revoke").forEach((btn) => btn.addEventListener("click", async () => {
      const hid = btn.dataset.hid;
      const ok = await confirmAction(t("hub.revoke_confirm_title"), `${t("hub.revoke_confirm_body")} (${hid})`, t("common.revoke"));
      if (!ok) return;
      try {
        await api("/api/hub/embedded/peer/revoke", { method: "POST", body: { host_id: hid } });
        showToast("Revoked");
        refreshHubManagement();
      } catch (e) { showToast(e.message); }
    }));
  }

  function renderConnectedApps(emb) {
    const listEl = $("connected-apps-list");
    if (!listEl) return;
    const live = Array.isArray(emb?.connected_clients) ? emb.connected_clients : [];
    const oauth = Array.isArray(emb?.oauth_clients) ? emb.oauth_clients : [];
    const merged = [];
    const byKey = new Map();

    for (const c of oauth) {
      const item = {
        client_id: c.client_id || "",
        name: c.name || c.client_id || "OAuth App",
        note: c.note || "",
        authorized: Boolean(c.authorized),
        online: false,
        transport: "OAuth 2.1",
        sessions: 0,
        last_seen: c.last_authorized_at || c.created_at || "",
        is_oauth: true,
        raw: c,
      };
      byKey.set(c.client_id || item.name, item);
      merged.push(item);
    }
    for (const l of live) {
      const key = l.client_id || l.client_name || l.name;
      const match = (l.client_id && byKey.get(l.client_id)) || merged.find((m) => m.name && l.client_name && m.name.toLowerCase() === l.client_name.toLowerCase());
      if (match) {
        match.online = true;
        match.transport = l.transport || match.transport;
        match.sessions = Number(l.active_sessions || 1);
        match.last_seen = l.last_seen_at || match.last_seen;
        if (!match.name && l.client_name) match.name = l.client_name;
      } else {
        merged.push({
          client_id: l.client_id || "",
          name: l.client_name || l.name || "Connected Client",
          note: "",
          authorized: true,
          online: true,
          transport: l.transport || "MCP HTTP",
          sessions: Number(l.active_sessions || 1),
          last_seen: l.last_seen_at || "",
          is_oauth: false,
          raw: l,
        });
      }
    }
    merged.sort((a, b) => Number(b.online) - Number(a.online));
    const onlineCount = merged.filter((m) => m.online).length;
    $("apps-summary-pill").textContent = state.lang === "zh" ? `${onlineCount} 在线 / ${merged.length} 个` : `${onlineCount} online / ${merged.length}`;
    $("apps-summary-pill").className = "pill " + (onlineCount > 0 ? "ok" : "");
    $("emb-apps-online-pill").textContent = state.lang === "zh" ? `${onlineCount} 个在线` : `${onlineCount} online`;
    $("emb-apps-online-pill").className = "pill " + (onlineCount > 0 ? "ok" : "");

    if (!merged.length) {
      listEl.innerHTML = `<div class="empty-state">${esc(t("apps.empty"))}</div>`;
      return;
    }

    listEl.innerHTML = merged.map((app, idx) => `
      <div class="app-card">
        <div class="host-row-head">
          <div class="host-title-block">
            <div class="host-title-line">
              <span class="status-dot ${app.online ? "ok" : (app.authorized ? "warn" : "")}" aria-hidden="true"></span>
              <span class="host-title">${esc(app.name)}</span>
              <span class="pill ${app.online ? "ok" : (app.authorized ? "" : "warn")}">${esc(app.online ? t("apps.online") : (app.authorized ? t("apps.authorized") : t("apps.pending")))}</span>
              <span class="cap-pill">${esc(app.transport)}</span>
              ${app.sessions > 0 ? `<span class="cap-pill on">${esc(app.sessions)} sess</span>` : ""}
            </div>
            <div class="host-sub">${esc(app.client_id || "—")}${app.last_seen ? ` · ${esc(fmtTime(app.last_seen))}` : ""}</div>
            ${app.note ? `<div class="host-note">${esc(app.note)}</div>` : ""}
          </div>
          <div class="header-actions wrap">
            ${app.is_oauth ? `<button type="button" class="btn secondary sm app-edit" data-idx="${idx}">${esc(t("apps.edit_note"))}</button>` : ""}
            <button type="button" class="btn secondary sm app-logs" data-idx="${idx}">${esc(t("common.logs"))}</button>
            ${app.is_oauth ? `<button type="button" class="btn danger sm app-revoke" data-idx="${idx}">${esc(t("apps.revoke"))}</button>` : ""}
          </div>
        </div>
      </div>
    `).join("");

    listEl.querySelectorAll(".app-edit").forEach((b) => b.addEventListener("click", () => openOAuthClientModal(merged[Number(b.dataset.idx)].raw)));
    listEl.querySelectorAll(".app-logs").forEach((b) => b.addEventListener("click", () => {
      const app = merged[Number(b.dataset.idx)];
      openActivityFiltered({ clientName: app.raw?.client_name || app.name || "" });
    }));
    listEl.querySelectorAll(".app-revoke").forEach((b) => b.addEventListener("click", async () => {
      const app = merged[Number(b.dataset.idx)];
      const ok = await confirmAction(t("apps.revoke_confirm_title"), `${t("apps.revoke_confirm_body")} (${app.name})`, t("apps.revoke"));
      if (!ok) return;
      try {
        await api("/api/hub/oauth/clients/delete", { method: "POST", body: { client_id: app.client_id } });
        showToast(state.lang === "zh" ? "已撤销应用授权" : "App authorization revoked");
        refreshConnections();
      } catch (e) { showToast(e.message); }
    }));
  }

  async function refreshLogsOnly() {
    try {
      const res = await api(`/api/logs?source=${encodeURIComponent(state.logSource)}`);
      $("log-file-path").textContent = res.path || "—";
      $("daemon-logs").textContent = res.text || res.error || (state.lang === "zh" ? "(暂无日志内容)" : "(No logs yet)");
      $("daemon-logs").scrollTop = $("daemon-logs").scrollHeight;
    } catch (e) {
      $("daemon-logs").textContent = e.message;
    }
  }

  async function refreshHubManagement(force = false) {
    if (!force && state.inFlight.hub) return;
    state.inFlight.hub = true;
    try {
      const hubData = await api("/api/hub", force ? {} : { etagKey: "hub" });
      if (hubData._notModified) return;
      const emb = hubData.embedded || {};
      const link = hubData.link || {};
      state.embeddedStatus = emb;
      state.cloudflareStatus = hubData.cloudflare || {};
      state.hubLink = link;
      syncHostSeeds(emb, state.overview?.activity_summary?.stats);
      updateHubNavBadge(emb);
      updateOnlineChannelPills(emb, state.cloudflareStatus, link, state.overview?.tunnel);

      const accepting = Boolean(emb.running && emb.accept_peers);
      const pill = $("hub-mgmt-pill");
      pill.textContent = accepting ? t("channel.running") : (emb.running ? "MCP only" : t("channel.stopped"));
      pill.className = "pill " + (accepting ? "ok" : "warn");
      $("btn-hub-enroll").disabled = !accepting;
      $("hub-setup-notice").classList.toggle("hidden", accepting);

      const chip = $("hub-id-chip");
      if (emb.local_hub_id) {
        chip.textContent = `Hub: ${emb.local_hub_id}`;
        chip.hidden = false;
      } else {
        chip.hidden = true;
      }

      renderManagedHosts(emb);

      const linkState = link.state || "not_configured";
      $("hub-outbound-pill").textContent = formatChannelState(linkState);
      $("hub-outbound-pill").className = "pill " + (link.connected ? "ok" : linkState === "error" ? "err" : "warn");
      $("hub-outbound-kv").innerHTML = [
        ["Hub URL", link.hub_url || "—"],
        ["Hub ID", link.hub_id || "—"],
        ["Host ID", link.host_id || "—"],
        ["State", linkState],
        ["Last Error", hubData.link_error || link.last_error || "—"],
      ].filter((r) => r[0] !== "Last Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");
    } catch (e) {
      showToast(e.message);
    } finally {
      state.inFlight.hub = false;
    }
  }

  async function refreshConnections() {
    try {
      const [hubData, tun] = await Promise.all([
        api("/api/hub").catch((e) => ({ link_error: e.message, embedded_error: e.message })),
        api("/api/tunnel").catch((e) => ({ state: "offline", last_error: e.message })),
      ]);

      const emb = hubData.embedded || {};
      const cf = hubData.cloudflare || {};
      const link = hubData.link || {};
      state.embeddedStatus = emb;
      state.cloudflareStatus = cf;
      state.hubLink = link;
      syncHostSeeds(emb, state.overview?.activity_summary?.stats);
      updateOnlineChannelPills(emb, cf, link, tun);

      const embRunning = Boolean(emb.running);
      $("conn-embedded-pill").textContent = embRunning ? t("channel.running") : t("channel.stopped");
      $("conn-embedded-pill").className = "pill " + (embRunning ? "ok" : "warn");

      const mcpURL = buildEmbeddedMCPURL(emb);
      const sseURL = mcpURL.endsWith("/mcp") ? mcpURL.slice(0, -4) + "/sse" : mcpURL;
      const openURL = mcpURL.endsWith("/mcp") ? mcpURL.slice(0, -4) : mcpURL;
      renderEndpointChips($("emb-endpoint-chips"), [
        { label: state.lang === "zh" ? "MCP 入口" : "MCP", value: embRunning ? mcpURL : "" },
        { label: "Legacy SSE", value: embRunning ? sseURL : "" },
        { label: state.lang === "zh" ? "端点标识 (Principal ID)" : "Principal ID", value: emb.principal_id || "" },
      ]);
      const openBtn = $("btn-emb-open-page");
      if (embRunning && /^https?:\/\//.test(openURL)) {
        openBtn.href = openURL;
        openBtn.classList.remove("hidden");
      } else {
        openBtn.classList.add("hidden");
      }
      const errBanner = $("emb-hero-error");
      const embErr = hubData.embedded_error || emb.last_error || "";
      if (embErr) {
        errBanner.textContent = embErr;
        errBanner.classList.remove("hidden");
      } else {
        errBanner.classList.add("hidden");
      }

      $("emb-enabled").checked = Boolean(emb.enabled);
      if (emb.listen_addr) $("emb-listen").value = emb.listen_addr;
      if (emb.public_url !== undefined) $("emb-public-url").value = emb.public_url || "";
      if (emb.auth_mode) $("emb-auth-mode").value = emb.auth_mode;
      if (emb.schema_profile) $("emb-schema-profile").value = emb.schema_profile;
      $("emb-accept-peers").checked = Boolean(emb.accept_peers);
      $("emb-stateless").checked = Boolean(emb.stateless);
      $("emb-allow-computer").checked = Boolean(emb.allow_computer);
      if (!state.tokenScopeTouched && $("emb-token-scope")) {
        $("emb-token-scope").value = (hasRemoteEmbeddedURL(emb, cf) || emb.accept_peers) ? "remote_ai" : "local_mcp";
      }
      updateTokenScopeWarning(emb, cf);
      $("emb-token-count-sub").textContent = state.lang === "zh"
        ? `当前活跃 Bearer 令牌：${emb.active_token_count ?? 0}`
        : `Active Bearer tokens: ${emb.active_token_count ?? 0}`;
      updateEmbeddedHTTPSnippet(emb);

      // OAuth 2.1 section
      const oauthOn = Boolean(emb.oauth_enabled);
      $("conn-oauth-pill").textContent = oauthOn ? (state.lang === "zh" ? "已启用" : "Enabled") : (state.lang === "zh" ? "未启用" : "Disabled");
      $("conn-oauth-pill").className = "pill " + (oauthOn ? "ok" : "warn");
      renderEndpointChips($("oauth-issuer-chips"), [
        { label: "OAuth Issuer", value: emb.oauth_issuer || "" },
        { label: "Admin", value: emb.oauth_username || "" },
      ]);
      if (emb.oauth_username && !$("emb-oauth-user").value) $("emb-oauth-user").value = emb.oauth_username;
      $("emb-oauth-pass-hint").textContent = emb.oauth_has_password
        ? (state.lang === "zh" ? "已设置密码；留空保留原密码" : "Password is set; leave blank to keep")
        : (state.lang === "zh" ? "尚未设置 OAuth 密码（至少 4 位）" : "No password set yet (min 4 chars)");

      renderConnectedApps(emb);

      // Cloudflare Tunnel tab
      const cfState = cf.state || (cf.enabled ? "stopped" : "not_configured");
      const cfRunning = cfState === "running";
      $("conn-cf-pill").textContent = formatChannelState(cfState);
      $("conn-cf-pill").className = "pill " + (cfRunning ? "ok" : cfState === "error" || cfState === "failed" ? "err" : "warn");
      const cfURL = cf.effective_url || cf.public_url || cf.detected_url || "";
      renderEndpointChips($("cf-endpoint-chips"), [
        { label: "Public HTTPS", value: cfURL },
        { label: "Origin", value: cf.target_url || "" },
      ]);
      $("conn-cf-kv").innerHTML = [
        ["Mode", cf.mode || "named"],
        ["Protocol", cf.protocol || cf.configured_protocol || "auto"],
        ["Edge IP", cf.edge_ip_version || "auto"],
        ["Ready Connections", cfRunning ? String(cf.ready_connections ?? 0) : "0"],
        ["Edge POPs", Array.isArray(cf.edge_locations) && cf.edge_locations.length ? cf.edge_locations.join(", ") : "—"],
        ["Binary", cf.binary || (cf.binary_found ? "found" : "not installed")],
        ["Last Error", hubData.cloudflare_error || cf.last_error || "—"],
      ].filter((r) => r[0] !== "Last Error" || r[1] !== "—")
       .map(([k, v]) => `<div class="kv-row"><span class="kv-k">${esc(k)}</span><span class="kv-v">${esc(v)}</span></div>`).join("");
      $("cf-enabled").checked = Boolean(cf.enabled);
      if (cf.mode) $("cf-mode").value = cf.mode;
      if (cf.configured_protocol) $("cf-protocol").value = cf.configured_protocol;
      if (cf.edge_ip_version) $("cf-edge-ip").value = cf.edge_ip_version;
      if (cf.public_url !== undefined) $("cf-public-url").value = cf.public_url || "";
      if (cf.proxy_url !== undefined) $("cf-proxy-url").value = cf.proxy_url || "";
      $("cf-has-token-pill").classList.toggle("hidden", !cf.has_token);
      if (cf.binary) $("cf-binary-detected").textContent = `${state.lang === "zh" ? "当前检测：" : "Detected: "}${cf.binary}`;

      // Pre-fill plugin export URL with live HTTPS /mcp URL
      if (!$("export-plugin-url").value && /^https:\/\//.test(mcpURL)) {
        $("export-plugin-url").value = mcpURL;
      }

      // Outbound Hub Link + OpenAI Tunnel
      const linkState = link.state || "not_configured";
      $("conn-hub-pill").textContent = formatChannelState(linkState);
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

      await refreshLogsOnly();
      if (state.overview) updateMCPSnippet(state.overview);
    } catch (e) {
      showToast(e.message);
    }
  }

  function refreshCurrentTab(force = false) {
    refreshOverview(force);
    if (state.tab === "activity") refreshActivity(force);
    else if (state.tab === "messages") refreshMessages(force);
    else if (state.tab === "projects") refreshProjects();
    else if (state.tab === "hub") refreshHubManagement(force);
    else if (state.tab === "permissions") refreshPermissions();
    else if (state.tab === "connections") refreshConnections();
  }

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

  // Interactive Directory Browser (supports Projects & Permissions root picker)
  const dirDialog = $("dir-browser-dialog");
  attachDialogFallback(dirDialog);

  function renderDirBreadcrumbs(fullPath) {
    const nav = $("dir-breadcrumbs");
    if (!fullPath) { nav.innerHTML = `<span class="dir-crumb current">—</span>`; return; }
    const isWin = /^[A-Za-z]:[\\/]/.test(fullPath) || fullPath.startsWith("\\\\");
    const sep = isWin ? "\\" : "/";
    const crumbs = [];
    if (isWin && /^[A-Za-z]:[\\/]/.test(fullPath)) {
      const drive = fullPath.slice(0, 2) + "\\";
      crumbs.push({ label: drive, path: drive });
      let acc = drive;
      for (const part of fullPath.slice(3).split(/[\\/]+/).filter(Boolean)) {
        acc = acc.endsWith("\\") ? acc + part : acc + "\\" + part;
        crumbs.push({ label: part, path: acc });
      }
    } else {
      crumbs.push({ label: "/", path: "/" });
      let acc = "";
      for (const part of fullPath.split("/").filter(Boolean)) {
        acc += "/" + part;
        crumbs.push({ label: part, path: acc });
      }
    }
    nav.innerHTML = crumbs.map((c, idx) => {
      const isLast = idx === crumbs.length - 1;
      const needSep = idx > 0 && !crumbs[idx - 1].label.endsWith("/") && !crumbs[idx - 1].label.endsWith("\\");
      return `${needSep ? `<span class="dir-crumb-sep" aria-hidden="true">${esc(sep)}</span>` : ""}<button type="button" class="dir-crumb${isLast ? " current" : ""}" data-path="${esc(c.path)}">${esc(c.label)}</button>`;
    }).join("");
    nav.querySelectorAll(".dir-crumb").forEach((btn) => btn.addEventListener("click", () => loadDirBrowser(btn.dataset.path)));
    nav.scrollLeft = nav.scrollWidth;
  }

  function renderDirBrowser() {
    const db = state.dirBrowser;
    const rootsBar = $("dir-roots-bar");
    rootsBar.innerHTML = (db.roots || []).map((r) => `<button type="button" class="dir-root-chip${db.path === r.path ? " active" : ""}" data-path="${esc(r.path)}">${esc(r.label)}</button>`).join("");
    rootsBar.querySelectorAll(".dir-root-chip").forEach((btn) => btn.addEventListener("click", () => loadDirBrowser(btn.dataset.path)));

    $("btn-dir-up").disabled = !db.parent;
    renderDirBreadcrumbs(db.path);
    $("dir-selected-path").textContent = db.selectedPath || db.path || "—";
    $("btn-dir-select").disabled = !(db.selectedPath || db.path);

    const listEl = $("dir-list");
    const q = (db.filter || "").trim().toLowerCase();
    const filtered = (db.entries || []).filter((e) => !q || e.name.toLowerCase().includes(q));
    if (!filtered.length) {
      listEl.innerHTML = `<div class="empty-state">${esc((db.entries || []).length ? t("dir.no_match") : t("dir.empty"))}</div>`;
      return;
    }
    listEl.innerHTML = filtered.map((e) => `<button type="button" role="option" aria-selected="${db.selectedPath === e.path}" class="dir-row${db.selectedPath === e.path ? " selected" : ""}" data-path="${esc(e.path)}">
      <svg class="ui-icon" viewBox="0 0 16 16" aria-hidden="true"><path d="M1.75 4.5a1 1 0 0 1 1-1h3.2l1.4 1.6h5.9a1 1 0 0 1 1 1v5.9a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1z"/></svg>
      <span class="dir-row-name">${esc(e.name)}</span>
      <span class="dir-row-hint">${state.lang === "zh" ? "双击打开" : "Open"}</span>
    </button>`).join("") + (db.truncated ? `<div class="muted" style="text-align:center;margin:8px 0 2px;">${esc(t("dir.truncated"))}</div>` : "");
    listEl.querySelectorAll(".dir-row").forEach((row) => {
      row.addEventListener("click", () => { db.selectedPath = row.dataset.path; renderDirBrowser(); });
      row.addEventListener("dblclick", () => loadDirBrowser(row.dataset.path));
    });
  }

  async function loadDirBrowser(targetPath) {
    const db = state.dirBrowser;
    $("dir-error").classList.add("hidden");
    $("dir-list").innerHTML = `<div class="empty-state">${esc(t("dir.loading"))}</div>`;
    try {
      const q = new URLSearchParams();
      if (db.hostID) q.set("host_id", db.hostID);
      if (targetPath) q.set("path", targetPath);
      if (db.showHidden) q.set("show_hidden", "1");
      const res = await api(`/api/fs/browse?${q.toString()}`);
      db.path = res.path || "";
      db.parent = res.parent || "";
      db.roots = Array.isArray(res.roots) ? res.roots : [];
      db.entries = Array.isArray(res.entries) ? res.entries : [];
      db.truncated = Boolean(res.truncated);
      db.selectedPath = db.path;
      renderDirBrowser();
    } catch (e) {
      $("dir-error").textContent = e.message;
      $("dir-error").classList.remove("hidden");
      $("dir-list").innerHTML = `<div class="empty-state">${esc(e.message)}</div>`;
    }
  }

  function openDirBrowser(mode = "projects") {
    const localHID = state.embeddedStatus?.local_host?.host_id || "";
    const targetSel = $("proj-target-host");
    const hostID = mode === "permissions"
      ? localHID
      : ((targetSel && !targetSel.classList.contains("hidden") && targetSel.value) ? targetSel.value : localHID);
    const match = managedProjectHosts().find((h) => h.host_id === hostID);
    state.dirBrowser = {
      mode,
      hostID,
      path: "",
      parent: "",
      roots: [],
      entries: [],
      truncated: false,
      selectedPath: "",
      filter: "",
      showHidden: false,
    };
    $("dir-host-pill").textContent = match ? `${match.name}${match.is_local ? ` · ${t("hub.local_badge")}` : ""}` : (hostID || t("hub.local_badge"));
    $("dir-filter").value = "";
    $("dir-show-hidden").checked = false;
    if (!dirDialog.open) dirDialog.showModal();
    loadDirBrowser(mode === "projects" ? $("proj-path").value.trim() : "");
  }

  function confirmDirBrowserSelection() {
    const chosen = state.dirBrowser.selectedPath || state.dirBrowser.path;
    if (!chosen) return;
    if (state.dirBrowser.mode === "permissions") {
      const area = $("perm-files-roots");
      const lines = area.value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
      if (!lines.includes(chosen)) lines.push(chosen);
      area.value = lines.join("\n");
      setPermFeedback("");
      dirDialog.close();
      return;
    }
    $("proj-path").value = chosen;
    const nameEl = $("proj-name");
    if (!nameEl.value.trim()) {
      const base = chosen.replace(/\\/g, "/").replace(/\/+$/, "").split("/").pop() || "";
      if (base) nameEl.value = base;
    }
    $("proj-form-feedback").classList.add("hidden");
    dirDialog.close();
    nameEl.focus();
  }

  // Export package download helper
  async function downloadExport(kind, extra = {}, btn, feedbackEl = null) {
    const fb = feedbackEl || $("export-feedback");
    if (fb) fb.className = "inline-feedback hidden";
    if (btn) btn.disabled = true;
    try {
      const headers = { "Content-Type": "application/json" };
      if (isSessionAuth && state.csrfToken) headers["X-CodeBridge-CSRF"] = state.csrfToken;
      else if (token) headers["X-CodeBridge-Token"] = token;
      const res = await fetch("/api/hub/export", {
        method: "POST",
        credentials: isSessionAuth ? "same-origin" : "omit",
        headers,
        body: JSON.stringify(Object.assign({ kind }, extra)),
      });
      if (!res.ok) {
        const errText = await res.text();
        let msg = `HTTP ${res.status}`;
        try { msg = JSON.parse(errText).error || msg; } catch {}
        throw new Error(msg);
      }
      const blob = await res.blob();
      const defaultName = kind === "chatgpt_unified"
        ? "codebridge-chatgpt-unified.tar.gz"
        : (kind === "gemini_chrome_ext" ? "codebridge-gemini-guardian.zip" : `codebridge-${kind}.zip`);
      const filename = res.headers.get("X-CodeBridge-Export-Filename") || defaultName;
      const sha = res.headers.get("X-CodeBridge-Export-SHA256") || "";
      const fcount = res.headers.get("X-CodeBridge-Export-FileCount") || "";
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      if (fb) {
        fb.textContent = `${state.lang === "zh" ? "已生成并下载" : "Downloaded"}: ${filename}${fcount ? ` · ${fcount} files` : ""}${sha ? ` · SHA256 ${sha.slice(0, 12)}…` : ""}`;
        fb.className = "inline-feedback ok";
      }
      showToast(`${state.lang === "zh" ? "已下载" : "Downloaded"} ${filename}`);
    } catch (e) {
      if (fb) {
        fb.textContent = e.message;
        fb.className = "inline-feedback";
      }
      showToast(e.message);
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  // Command Palette
  function buildPaletteCatalog() {
    const modLabel = isAppleOS ? "⌘" : "Ctrl+";
    const items = [
      { cat: t("palette.cat.nav"), title: t("nav.overview"), sub: `${modLabel}1`, run: () => switchTab("overview") },
      { cat: t("palette.cat.nav"), title: t("nav.activity"), sub: `${modLabel}2`, run: () => switchTab("activity") },
      { cat: t("palette.cat.nav"), title: t("nav.messages"), sub: `${modLabel}3`, run: () => switchTab("messages") },
      { cat: t("palette.cat.nav"), title: t("nav.projects"), sub: `${modLabel}4`, run: () => switchTab("projects") },
      { cat: t("palette.cat.nav"), title: t("nav.hub"), sub: `${modLabel}5`, run: () => switchTab("hub") },
      { cat: t("palette.cat.nav"), title: t("nav.permissions"), sub: `${modLabel}6`, run: () => switchTab("permissions") },
      { cat: t("palette.cat.nav"), title: t("nav.connections"), sub: `${modLabel}7`, run: () => switchTab("connections") },
      { cat: t("palette.cat.channels"), title: t("connections.tab.http"), sub: t("nav.connections"), run: () => { switchConnectionsTab("http"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.apps"), sub: t("nav.connections"), run: () => { switchConnectionsTab("apps"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.cloudflare"), sub: t("nav.connections"), run: () => { switchConnectionsTab("cloudflare"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.hub"), sub: t("nav.connections"), run: () => { switchConnectionsTab("hub"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("connections.tab.export"), sub: t("nav.connections"), run: () => { switchConnectionsTab("export"); switchTab("connections"); } },
      { cat: t("palette.cat.channels"), title: t("export.chrome_ext.title"), sub: t("connections.tab.export"), run: () => { switchConnectionsTab("export"); switchTab("connections"); } },
    ];
    for (const h of state.hostSeeds.values()) {
      items.push({ cat: t("palette.cat.hosts"), title: h.name || h.host_id, sub: h.note || h.host_id, run: () => openActivityFiltered({ hostID: h.host_id }) });
    }
    for (const p of state.projects || []) {
      items.push({ cat: t("palette.cat.projects"), title: p.name || p.project_id, sub: p.project_id || "", run: () => switchTab("projects") });
    }
    items.push(
      { cat: t("palette.cat.actions"), title: t("palette.action.refresh"), sub: `${modLabel}R`, run: () => refreshCurrentTab(true) },
      { cat: t("palette.cat.actions"), title: t("palette.action.check_update"), sub: "GitHub Release", run: () => { if (!$("settings-modal").open) $("settings-modal").showModal(); checkForUpdates(true); } },
      { cat: t("palette.cat.actions"), title: t("palette.action.settings"), sub: `${modLabel},`, run: () => { if (!$("settings-modal").open) $("settings-modal").showModal(); } },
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
      }
    );
    return items;
  }

  function renderPaletteList() {
    const query = $("cmd-palette-input").value.trim().toLowerCase();
    const all = buildPaletteCatalog();
    const filtered = query ? all.filter((it) => it.title.toLowerCase().includes(query) || it.sub.toLowerCase().includes(query) || it.cat.toLowerCase().includes(query)) : all;
    state.paletteItems = filtered;
    if (state.paletteIndex >= filtered.length) state.paletteIndex = 0;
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
        <span>${esc(it.title)}</span>
        <span class="palette-item-sub">${esc(it.sub)}</span>
      </button>`;
    }).join("");
    listEl.querySelectorAll(".palette-item").forEach((btn) => btn.addEventListener("click", () => {
      const item = state.paletteItems[Number(btn.dataset.pidx)];
      $("cmd-palette").close();
      if (item) item.run();
    }));
    listEl.querySelector(".palette-item.active")?.scrollIntoView({ block: "nearest" });
  }

  function openPaletteDialog() {
    const dlg = $("cmd-palette");
    if (dlg.open) { dlg.close(); return; }
    $("cmd-palette-input").value = "";
    state.paletteIndex = 0;
    renderPaletteList();
    dlg.showModal();
    $("cmd-palette-input").focus();
  }

  // Event wiring
  document.querySelectorAll("[data-open-mobile-nav]").forEach((b) => b.addEventListener("click", openMobileNav));
  $("sidebar-backdrop").addEventListener("click", closeMobileNav);
  document.querySelectorAll(".nav-item").forEach((b) => b.addEventListener("click", () => switchTab(b.dataset.tab)));
  document.querySelectorAll("[data-jump]").forEach((b) => b.addEventListener("click", () => switchTab(b.dataset.jump)));
  document.querySelectorAll("#conn-tabs .seg-tab").forEach((b) => b.addEventListener("click", () => switchConnectionsTab(b.dataset.connTab)));
  $("btn-toggle-sidebar").addEventListener("click", () => setSidebarCollapsed(!state.sidebarCollapsed));
  $("btn-open-palette").addEventListener("click", openPaletteDialog);
  $("btn-jump-connected-apps").addEventListener("click", () => switchConnectionsTab("apps"));
  $("btn-conn-refresh-top").addEventListener("click", refreshConnections);
  $("btn-apps-refresh").addEventListener("click", refreshConnections);

  $("btn-ov-refresh").addEventListener("click", refreshOverview);
  $("btn-ov-check-update").addEventListener("click", () => {
    const snap = state.updateStatus;
    if (snap?.result?.update_available && snap?.result?.asset?.download_url && !isUpdateBusyState(snap.state)) {
      applyAvailableUpdate();
      return;
    }
    checkForUpdates(true);
  });
  $("brand-version").addEventListener("click", () => {
    if (!settingsDialog.open) settingsDialog.showModal();
    checkForUpdates(true);
  });
  $("btn-set-check-update").addEventListener("click", () => checkForUpdates(true));
  $("btn-set-apply-update").addEventListener("click", applyAvailableUpdate);
  $("btn-ov-apply-update").addEventListener("click", applyAvailableUpdate);
  $("btn-ov-dismiss-update").addEventListener("click", () => {
    const tag = state.updateStatus?.result?.latest_tag || "_";
    state.updateBannerDismissedTag = tag;
    renderUpdateUI();
  });
  $("btn-ov-copy-manual").addEventListener("click", (e) => {
    const cmd = state.updateStatus?.manual_command || "";
    if (cmd) copyText(cmd, e.currentTarget);
  });
  $("btn-set-copy-manual").addEventListener("click", (e) => {
    const cmd = state.updateStatus?.manual_command || "";
    if (cmd) copyText(cmd, e.currentTarget);
  });

  function formatBytesShort(n) {
    if (!Number.isFinite(n) || n <= 0) return "0 B";
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  }

  function isUpdateBusyState(st) {
    return st === "checking" || st === "downloading" || st === "verifying" || st === "installing";
  }

  function setProgressState(el, show, determinate, pct) {
    if (!el) return;
    el.classList.toggle("hidden", !show);
    if (!show) return;
    if (determinate) {
      el.max = 100;
      el.value = Math.max(0, Math.min(100, Number(pct) || 0));
    } else {
      el.removeAttribute("value");
    }
  }

  function renderUpdateUI() {
    const snap = state.updateStatus;
    const st = snap?.state || "idle";
    const res = snap?.result || null;
    const currentVer = snap?.current_version || appVersion || "dev";
    const latestTag = res?.latest_tag || "";
    const hasUpdate = Boolean(res?.update_available) && (st === "available" || isUpdateBusyState(st) || st === "manual_required" || st === "restarting");
    const busy = isUpdateBusyState(st);
    const canApply = Boolean(res?.update_available && res?.asset?.download_url) && !busy && st !== "restarting";

    const versionBtn = $("brand-version");
    if (versionBtn) {
      versionBtn.classList.toggle("has-update", Boolean(res?.update_available));
      versionBtn.title = res?.update_available
        ? `${t("update.status_available")}: ${latestTag}`
        : t("update.check_btn");
    }

    const setPill = $("set-update-pill");
    const setText = $("set-update-status-text");
    const setNotes = $("set-update-notes");
    const setLink = $("set-update-release-link");
    const setProg = $("set-update-progress");
    const setManual = $("set-update-manual");
    const setManualCmd = $("set-update-manual-cmd");
    const btnSetCheck = $("btn-set-check-update");
    const btnSetApply = $("btn-set-apply-update");
    const btnOvCheck = $("btn-ov-check-update");

    let pillText = currentVer;
    let pillCls = "pill";
    let statusText = t("update.status_idle");
    let statusCls = "cb-update-status muted";
    let showProgress = false;
    let determinate = false;
    let pct = Number(snap?.percent || 0);

    switch (st) {
      case "checking":
        pillText = t("update.checking_btn");
        statusText = t("update.status_checking");
        showProgress = true;
        break;
      case "available":
        pillText = `${currentVer} → ${latestTag}`;
        pillCls = "pill ok";
        statusText = res?.asset
          ? `${t("update.status_available")}: ${latestTag} (${res.asset.name})`
          : `${t("update.status_available")}: ${latestTag} — ${t("update.no_asset")}`;
        statusCls = "cb-update-status ok";
        break;
      case "up_to_date":
        pillText = latestTag || currentVer;
        pillCls = "pill ok";
        statusText = res?.ahead_of_latest
          ? `${t("update.status_ahead")} (${currentVer} > ${latestTag})`
          : `${t("update.status_up_to_date")} (${latestTag || currentVer})`;
        statusCls = "cb-update-status ok";
        break;
      case "downloading":
        pillText = `${pct}%`;
        pillCls = "pill warn";
        statusText = snap.bytes_total > 0
          ? `${t("update.status_downloading")} ${res?.asset?.name || latestTag} (${formatBytesShort(snap.bytes_downloaded)} / ${formatBytesShort(snap.bytes_total)}, ${pct}%)`
          : `${t("update.status_downloading")} ${res?.asset?.name || latestTag} (${formatBytesShort(snap.bytes_downloaded)})`;
        showProgress = true;
        determinate = snap.bytes_total > 0;
        break;
      case "verifying":
        pillText = "SHA-256";
        pillCls = "pill warn";
        statusText = t("update.status_verifying");
        showProgress = true;
        determinate = true;
        pct = 100;
        break;
      case "installing":
        pillText = t("update.updating_btn");
        pillCls = "pill warn";
        statusText = t("update.status_installing");
        showProgress = true;
        break;
      case "restarting":
        pillText = latestTag || t("update.updating_btn");
        pillCls = "pill ok";
        statusText = t("update.status_restarting");
        statusCls = "cb-update-status ok";
        showProgress = true;
        break;
      case "manual_required":
        pillText = latestTag || "sudo";
        pillCls = "pill warn";
        statusText = t("update.status_manual");
        break;
      case "error":
        pillText = t("channel.error");
        pillCls = "pill err";
        statusText = snap?.error || (state.lang === "zh" ? "检查更新失败" : "Update failed");
        statusCls = "cb-update-status err";
        break;
      default:
        break;
    }

    if (setPill) { setPill.textContent = pillText; setPill.className = pillCls; }
    if (setText) { setText.textContent = statusText; setText.className = statusCls; }
    if (setNotes) {
      const notes = (res?.release_notes || "").trim();
      setNotes.textContent = notes;
      setNotes.classList.toggle("hidden", !notes);
    }
    if (setLink) {
      if (res?.release_url) {
        setLink.href = res.release_url;
        setLink.classList.remove("hidden");
      } else {
        setLink.classList.add("hidden");
      }
    }
    setProgressState(setProg, showProgress, determinate, pct);
    if (setManual && setManualCmd) {
      const cmd = snap?.manual_command || "";
      setManualCmd.textContent = cmd;
      setManual.classList.toggle("hidden", !cmd);
    }
    if (btnSetCheck) {
      btnSetCheck.disabled = busy || st === "restarting";
      btnSetCheck.textContent = st === "checking" ? t("update.checking_btn") : t("update.check_btn");
    }
    if (btnOvCheck) {
      btnOvCheck.disabled = busy || st === "restarting";
      btnOvCheck.textContent = st === "checking"
        ? t("update.checking_btn")
        : (res?.update_available ? `${t("update.apply_btn")} (${latestTag})` : t("update.check_btn"));
      btnOvCheck.classList.toggle("primary", Boolean(res?.update_available && !busy));
      btnOvCheck.classList.toggle("secondary", !res?.update_available || busy);
    }
    if (btnSetApply) {
      btnSetApply.classList.toggle("hidden", !res?.update_available && st !== "downloading" && st !== "verifying" && st !== "installing");
      btnSetApply.disabled = !canApply;
      btnSetApply.textContent = (st === "downloading" || st === "verifying" || st === "installing")
        ? t("update.updating_btn")
        : (latestTag ? `${t("update.apply_btn")} (${latestTag})` : t("update.apply_btn"));
    }

    // Overview update banner
    const banner = $("ov-update-banner");
    const showBanner = Boolean(
      snap && (hasUpdate || st === "downloading" || st === "verifying" || st === "installing" || st === "restarting" || st === "manual_required")
      && (busy || st === "restarting" || st === "manual_required" || state.updateBannerDismissedTag !== latestTag)
    );
    if (banner) {
      banner.classList.toggle("hidden", !showBanner);
      if (showBanner) {
        $("ov-update-pill").textContent = pillText;
        $("ov-update-pill").className = pillCls;
        $("ov-update-title").textContent = latestTag
          ? `${t("update.status_available")}: ${latestTag}`
          : t("update.section_title");
        $("ov-update-desc").textContent = statusText;
        const ovLink = $("ov-update-release-link");
        if (res?.release_url) {
          ovLink.href = res.release_url;
          ovLink.classList.remove("hidden");
        } else {
          ovLink.classList.add("hidden");
        }
        const ovApply = $("btn-ov-apply-update");
        ovApply.classList.toggle("hidden", !canApply);
        ovApply.disabled = !canApply;
        ovApply.textContent = latestTag ? `${t("update.apply_btn")} (${latestTag})` : t("update.apply_btn");
        $("btn-ov-dismiss-update").classList.toggle("hidden", busy || st === "restarting");
        setProgressState($("ov-update-progress"), showProgress, determinate, pct);
        const ovManual = $("ov-update-manual");
        const cmd = snap?.manual_command || "";
        $("ov-update-manual-cmd").textContent = cmd;
        ovManual.classList.toggle("hidden", !cmd);
      }
    }
  }

  function startUpdateProgressPolling() {
    if (state.updatePollTimer) return;
    state.updatePollTimer = setInterval(async () => {
      if (!state.authenticated) return;
      try {
        const snap = await api("/api/update/status");
        state.updateStatus = snap;
        renderUpdateUI();
        if (snap.state === "restarting") {
          clearInterval(state.updatePollTimer);
          state.updatePollTimer = null;
          startReconnectAfterUpdate();
        } else if (!isUpdateBusyState(snap.state)) {
          clearInterval(state.updatePollTimer);
          state.updatePollTimer = null;
          if (snap.state === "error") showToast(snap.error || "Update failed");
          else if (snap.state === "manual_required") showToast(t("update.status_manual"));
        }
      } catch {
        // Server may already be restarting cleanly.
        if (state.updateStatus && (state.updateStatus.state === "installing" || state.updateStatus.state === "restarting")) {
          clearInterval(state.updatePollTimer);
          state.updatePollTimer = null;
          state.updateStatus = Object.assign({}, state.updateStatus, { state: "restarting" });
          renderUpdateUI();
          startReconnectAfterUpdate();
        }
      }
    }, 500);
  }

  function startReconnectAfterUpdate() {
    if (state.updateReconnectTimer) return;
    let attempts = 0;
    state.updateReconnectTimer = setInterval(async () => {
      attempts += 1;
      if (attempts > 60) {
        clearInterval(state.updateReconnectTimer);
        state.updateReconnectTimer = null;
        return;
      }
      try {
        const probe = await fetch(isSessionAuth ? "/api/auth/me" : "/api/update/status", {
          headers: (!isSessionAuth && token) ? { "X-CodeBridge-Token": token } : {},
          credentials: isSessionAuth ? "same-origin" : "omit",
          cache: "no-store",
        });
        if (probe.ok) {
          clearInterval(state.updateReconnectTimer);
          state.updateReconnectTimer = null;
          window.location.reload();
        }
      } catch {}
    }, 1500);
  }

  async function refreshUpdateStatus() {
    try {
      const snap = await api("/api/update/status");
      state.updateStatus = snap;
      renderUpdateUI();
      if (isUpdateBusyState(snap.state)) startUpdateProgressPolling();
    } catch {}
  }

  async function checkForUpdates(notify = false) {
    if (state.updateStatus?.result?.update_available && !settingsDialog.open && !isUpdateBusyState(state.updateStatus.state)) {
      // If Overview button already shows "Update Now (vX.Y.Z)", open settings or confirm update
    }
    state.updateStatus = Object.assign({}, state.updateStatus || {}, { state: "checking", error: "" });
    state.updateBannerDismissedTag = "";
    renderUpdateUI();
    try {
      const snap = await api("/api/update/check", { method: "POST", body: {} });
      state.updateStatus = snap;
      renderUpdateUI();
      if (notify) {
        if (snap.state === "available" && snap.result?.latest_tag) {
          showToast(`${t("update.status_available")}: ${snap.result.latest_tag}`);
        } else if (snap.state === "up_to_date") {
          showToast(`${t("update.status_up_to_date")} (${snap.result?.latest_tag || snap.current_version})`);
        }
      }
    } catch (err) {
      state.updateStatus = Object.assign({}, state.updateStatus || {}, { state: "error", error: err.message });
      renderUpdateUI();
      if (notify) showToast(err.message);
    }
  }

  async function applyAvailableUpdate() {
    const tag = state.updateStatus?.result?.latest_tag || "";
    const assetName = state.updateStatus?.result?.asset?.name || "";
    const ok = await confirmAction(
      state.lang === "zh" ? `更新至 ${tag || "最新版本"}` : `Update to ${tag || "latest version"}`,
      state.lang === "zh"
        ? `将直接从 GitHub Release 下载 ${assetName || tag} 并校验 SHA-256，安装完成后自动重启服务。确认继续？`
        : `Download ${assetName || tag} directly from GitHub Releases, verify SHA-256, and restart CodeBridge. Continue?`
    );
    if (!ok) return;
    try {
      const snap = await api("/api/update/apply", { method: "POST", body: {} });
      state.updateStatus = snap;
      state.updateBannerDismissedTag = "";
      renderUpdateUI();
      startUpdateProgressPolling();
    } catch (err) {
      state.updateStatus = Object.assign({}, state.updateStatus || {}, { state: "error", error: err.message });
      renderUpdateUI();
      showToast(err.message);
    }
  }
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

  // Activity events (delegated listeners registered once)
  $("activity-list").addEventListener("click", (e) => {
    const delBtn = e.target.closest("[data-del-call-id]");
    if (delBtn) {
      e.stopPropagation();
      deleteSingleActivityCall(delBtn.dataset.delCallId);
      return;
    }
    const retryBtn = e.target.closest("[data-retry-call-id]");
    if (retryBtn) {
      e.stopPropagation();
      loadCallDetail(retryBtn.dataset.retryCallId, true);
      return;
    }
    const expandFieldBtn = e.target.closest("[data-expand-field]");
    if (expandFieldBtn) {
      e.stopPropagation();
      const cid = expandFieldBtn.dataset.detailCallId;
      const entry = state.callDetails.get(cid);
      if (entry) {
        if (expandFieldBtn.dataset.expandField === "args") entry.showFullArgs = true;
        else entry.showFullResult = true;
        updateCallItemDOM(cid);
      }
      return;
    }
    const copyFieldBtn = e.target.closest("[data-copy-field]");
    if (copyFieldBtn) {
      e.stopPropagation();
      const cid = copyFieldBtn.dataset.detailCallId;
      const entry = state.callDetails.get(cid);
      if (entry) {
        const text = copyFieldBtn.dataset.copyField === "args" ? (entry.prettyArgs || "") : (entry.resultText || "");
        copyText(text, copyFieldBtn);
      }
      return;
    }
    if (e.target.closest(".call-detail-panel")) return;
    const row = e.target.closest(".call-row");
    if (row?.dataset.callId) toggleActivityDetail(row.dataset.callId);
  });
  $("activity-list").addEventListener("keydown", (e) => {
    if (e.key !== "Enter" && e.key !== " ") return;
    if (e.target.closest("button, a, input, select, textarea, .call-detail-panel")) return;
    const row = e.target.closest(".call-row");
    if (!row?.dataset.callId) return;
    e.preventDefault();
    toggleActivityDetail(row.dataset.callId);
  });
  $("activity-sidebar-body")?.addEventListener("click", (e) => {
    const hostBtn = e.target.closest("[data-act-host]");
    if (hostBtn) {
      state.selectedHostFilter = hostBtn.dataset.actHost || "";
      state.selectedSessionID = "";
      state.lastSidebarSig = "";
      state.lastActivitySignature = "";
      state.activityLatestID = 0;
      $("activity-sidebar")?.classList.remove("open");
      refreshActivity(true);
      return;
    }
    const appBtn = e.target.closest("[data-act-app]");
    if (appBtn) {
      $("activity-sidebar")?.classList.remove("open");
      selectActivityApp(appBtn.dataset.actApp || "");
      return;
    }
    const sessBtn = e.target.closest("[data-act-session]");
    if (sessBtn) {
      const sid = sessBtn.dataset.actSession || "";
      state.selectedSessionID = state.selectedSessionID === sid ? "" : sid;
      state.lastSidebarSig = "";
      $("activity-sidebar")?.classList.remove("open");
      renderActivitySidebar(state.activityStats || {});
      updateActivityMoreBar();
      renderActivityVisibleList(true, { scrollToLatest: true });
      return;
    }
  });
  $("activity-sidebar-body")?.addEventListener("toggle", (e) => {
    if (e.target && e.target.id === "activity-sessions-details") {
      state.sessionsDetailsOpen = Boolean(e.target.open);
    }
  }, true);
  $("activity-active-filters")?.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-clear-filter]");
    if (!btn) return;
    const which = btn.dataset.clearFilter;
    if (which === "host" || which === "all") state.selectedHostFilter = "";
    if (which === "app" || which === "all") {
      state.selectedAppFilterKey = "";
      state.selectedClientFilter = "";
      state.appFilterBackedByClient = "";
    }
    if (which === "tool" || which === "all") state.selectedToolFilter = "";
    if (which === "session" || which === "all") state.selectedSessionID = "";
    if (which === "all") {
      if ($("activity-search")) $("activity-search").value = "";
      if ($("activity-status-filter")) $("activity-status-filter").value = "";
      if ($("activity-principal-filter")) $("activity-principal-filter").value = "";
    }
    state.lastSidebarSig = "";
    state.lastTelemetrySig = "";
    state.lastActivitySignature = "";
    state.activityLatestID = 0;
    refreshActivity(true);
  });
  $("btn-activity-telemetry")?.addEventListener("click", () => {
    state.showTelemetryPanel = !state.showTelemetryPanel;
    state.lastTelemetrySig = "";
    renderTelemetryPanel(state.activityStats || {});
    if (state.showTelemetryPanel && $("activity-stream-scroll")) {
      $("activity-stream-scroll").scrollTo({ top: 0, behavior: "smooth" });
    }
  });
  $("btn-activity-order")?.addEventListener("click", () => {
    state.chronologicalOrder = !state.chronologicalOrder;
    state.lastActivitySignature = "";
    updateActivityMoreBar();
    renderActivityVisibleList(true, { scrollToLatest: true });
  });
  $("activity-telemetry-panel")?.addEventListener("click", (e) => {
    if (e.target.closest("#btn-close-telemetry")) {
      state.showTelemetryPanel = false;
      renderTelemetryPanel(state.activityStats || {});
      return;
    }
    const toolBtn = e.target.closest("[data-telemetry-tool]");
    if (toolBtn) {
      const tool = toolBtn.dataset.telemetryTool || "";
      state.selectedToolFilter = state.selectedToolFilter === tool ? "" : tool;
      state.selectedSessionID = "";
      state.lastTelemetrySig = "";
      state.lastActivitySignature = "";
      state.activityLatestID = 0;
      refreshActivity(true);
    }
  });
  $("btn-toggle-activity-sidebar")?.addEventListener("click", () => {
    const sb = $("activity-sidebar");
    if (!sb) return;
    const open = sb.classList.toggle("open");
    $("btn-toggle-activity-sidebar")?.setAttribute("aria-expanded", open ? "true" : "false");
  });
  $("btn-activity-side-refresh")?.addEventListener("click", () => {
    state.activityLatestID = 0;
    state.lastSidebarSig = "";
    state.lastTelemetrySig = "";
    refreshActivity(true);
  });
  $("btn-activity-more")?.addEventListener("click", () => refreshActivity(false, { append: true }));
  $("btn-activity-refresh").addEventListener("click", () => {
    state.activityLatestID = 0;
    state.lastSidebarSig = "";
    state.lastTelemetrySig = "";
    refreshActivity(true);
  });
  $("activity-search").addEventListener("input", () => {
    clearTimeout(state.activitySearchTimer);
    state.activityLatestID = 0;
    state.activitySearchTimer = setTimeout(() => {
      state.lastActivitySignature = "";
      refreshActivity(true);
    }, 280);
  });
  $("activity-principal-filter").addEventListener("change", () => {
    state.lastActivitySignature = "";
    state.activityLatestID = 0;
    refreshActivity(true);
  });
  $("activity-status-filter").addEventListener("change", () => {
    state.lastActivitySignature = "";
    state.activityLatestID = 0;
    refreshActivity(true);
  });
  $("btn-activity-clear").addEventListener("click", async () => {
    const body = {};
    if (state.selectedHostFilter) body.host_id = state.selectedHostFilter;
    if (state.selectedClientFilter) body.client_name = state.selectedClientFilter;
    if (!body.host_id && !body.client_name) body.delete_all = true;
    const ok = await confirmAction(t("activity.clear_confirm_title"), t("activity.clear_confirm_body"), t("activity.clear_all"));
    if (!ok) return;
    try {
      await api("/api/activity/delete", { method: "POST", body });
      for (const ctrl of state.detailAborts.values()) ctrl.abort();
      state.detailAborts.clear();
      state.expandedCallIDs.clear();
      state.callDetails.clear();
      state.lastActivitySignature = "";
      state.activityLatestID = 0;
      showToast(state.lang === "zh" ? "日志已清空" : "Logs cleared");
      refreshActivity(true);
    } catch (err) { showToast(err.message); }
  });

  // Hub management events
  $("btn-hub-refresh").addEventListener("click", refreshHubManagement);
  $("btn-hub-open-embedded").addEventListener("click", () => { switchConnectionsTab("http"); switchTab("connections"); });
  $("btn-hub-open-link").addEventListener("click", () => { switchConnectionsTab("hub"); switchTab("connections"); });
  $("btn-hub-reconnect").addEventListener("click", async () => {
    try { await api("/api/hub/reconnect", { method: "POST", body: {} }); showToast(state.lang === "zh" ? "已触发重连" : "Reconnect triggered"); refreshHubManagement(); }
    catch (e) { showToast(e.message); }
  });
  $("btn-hub-enroll").addEventListener("click", async () => {
    try {
      const res = await api("/api/hub/embedded/peer/enroll", { method: "POST", body: { ttl_seconds: 600 } });
      $("hub-enroll-code-out").value = res.enrollment_code || "";
      const hubURL = res.hub_url || buildEmbeddedMCPURL(state.embeddedStatus).replace(/\/mcp$/, "");
      $("hub-enroll-cmd-out").value = `codebridged hub-link enroll -hub-url ${hubURL} -code ${res.enrollment_code || ""}`;
      $("hub-enroll-expiry").textContent = res.expires_at ? `Expires: ${res.expires_at}` : "";
      const warnEl = $("hub-enroll-warn");
      if (warnEl) {
        if (isLoopbackURL(hubURL)) {
          warnEl.textContent = state.lang === "zh"
            ? "注意：当前 Hub 地址是本机回环地址（127.0.0.1），其他电脑无法直连。请先在「连接与隧道」配置 Cloudflare 隧道、Public HTTPS URL，或将地址替换为局域网 / Tailscale 可达 IP。"
            : "Warning: Hub URL is loopback (127.0.0.1), which other machines cannot reach. Configure Cloudflare Tunnel / Public HTTPS URL in Connections, or replace -hub-url with a reachable LAN/Tailscale address.";
          warnEl.classList.remove("hidden");
        } else {
          warnEl.textContent = "";
          warnEl.classList.add("hidden");
        }
      }
      $("hub-enroll-banner").classList.remove("hidden");
    } catch (e) { showToast(e.message); }
  });
  $("btn-close-enroll-banner").addEventListener("click", () => {
    $("hub-enroll-banner").classList.add("hidden");
    $("hub-enroll-code-out").value = "";
    $("hub-enroll-cmd-out").value = "";
    $("hub-enroll-warn")?.classList.add("hidden");
  });
  $("btn-copy-enroll-code").addEventListener("click", (e) => copyText($("hub-enroll-code-out").value, e.currentTarget));
  $("btn-copy-enroll-cmd").addEventListener("click", (e) => copyText($("hub-enroll-cmd-out").value, e.currentTarget));

  // Messages events
  $("btn-subs-popover").addEventListener("click", () => $("subs-panel").classList.toggle("hidden"));
  $("btn-msg-refresh").addEventListener("click", () => refreshMessages(true));
  $("msg-dir-filter").querySelectorAll(".seg").forEach((b) => b.addEventListener("click", () => {
    state.msgDir = b.dataset.dir;
    $("msg-dir-filter").querySelectorAll(".seg").forEach((x) => x.classList.toggle("active", x === b));
    refreshMessages(true);
  }));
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
    const ok = await confirmAction(t("messages.clear"), state.lang === "zh" ? `确认清空 #${ch} 的全部消息？` : `Clear all messages in #${ch}?`, t("messages.clear"));
    if (!ok) return;
    try { await api("/api/messages/clear", { method: "POST", body: { channel: ch } }); showToast(`Cleared #${ch}`); refreshMessages(true); }
    catch (e) { showToast(e.message); }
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
    } catch (e) { showToast(e.message); }
    finally { $("btn-msg-send").disabled = false; }
  }
  $("btn-msg-send").addEventListener("click", sendMessage);
  $("msg-input").addEventListener("compositionstart", () => { state.isComposing = true; });
  $("msg-input").addEventListener("compositionend", () => { state.isComposing = false; });
  $("msg-input").addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter" && !state.isComposing) { e.preventDefault(); sendMessage(); }
  });

  // Projects & Dir Browser events
  $("btn-proj-browse").addEventListener("click", () => openDirBrowser("projects"));
  $("btn-perm-browse-root").addEventListener("click", () => openDirBrowser("permissions"));
  $("btn-close-dir-browser").addEventListener("click", () => dirDialog.close());
  $("btn-dir-cancel").addEventListener("click", () => dirDialog.close());
  $("btn-dir-select").addEventListener("click", confirmDirBrowserSelection);
  $("btn-dir-up").addEventListener("click", () => { if (state.dirBrowser.parent) loadDirBrowser(state.dirBrowser.parent); });
  $("dir-filter").addEventListener("input", () => { state.dirBrowser.filter = $("dir-filter").value; renderDirBrowser(); });
  $("dir-show-hidden").addEventListener("change", () => { state.dirBrowser.showHidden = $("dir-show-hidden").checked; loadDirBrowser(state.dirBrowser.path); });
  $("btn-proj-refresh").addEventListener("click", refreshProjects);
  $("proj-host-filter").addEventListener("change", () => {
    state.selectedProjectHost = $("proj-host-filter").value || "*";
    const targetSel = $("proj-target-host");
    if (state.selectedProjectHost !== "*" && targetSel && !targetSel.classList.contains("hidden")) {
      const opt = Array.from(targetSel.options).find((o) => o.value === state.selectedProjectHost && !o.disabled);
      if (opt) targetSel.value = opt.value;
      updateProjectPathPlaceholder();
    }
    refreshProjects();
  });
  $("proj-target-host").addEventListener("change", updateProjectPathPlaceholder);
  $("btn-proj-add").addEventListener("click", async () => {
    const fb = $("proj-form-feedback");
    const pathVal = $("proj-path").value.trim();
    const nameInput = $("proj-name").value.trim();
    fb.classList.add("hidden");
    if (!pathVal) {
      fb.textContent = t("projects.path_required");
      fb.classList.remove("hidden");
      $("proj-path").focus();
      return;
    }
    const effectiveName = nameInput || pathVal.replace(/\\/g, "/").replace(/\/+$/, "").split("/").pop() || "Project";
    $("btn-proj-add").disabled = true;
    try {
      const body = { name: effectiveName, path: pathVal, writable: $("proj-writable").checked };
      const targetSel = $("proj-target-host");
      if (targetSel && !targetSel.classList.contains("hidden") && targetSel.value) body.host_id = targetSel.value;
      await api("/api/projects/register", { method: "POST", body });
      $("proj-name").value = "";
      $("proj-path").value = "";
      showToast(state.lang === "zh" ? "项目已注册" : "Project registered");
      refreshProjects();
    } catch (e) { fb.textContent = e.message; fb.classList.remove("hidden"); }
    finally { $("btn-proj-add").disabled = false; }
  });

  // Permissions events
  $("perm-principal").addEventListener("change", () => { state.selectedPrincipalKey = $("perm-principal").value; refreshPermissions(); });
  $("btn-perm-refresh").addEventListener("click", refreshPermissions);
  $("perm-files-roots").addEventListener("input", () => setPermFeedback(""));
  $("btn-perm-files-grant").addEventListener("click", async () => {
    const roots = $("perm-files-roots").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
    const actions = Array.from(document.querySelectorAll(".perm-act:checked")).map((c) => c.value);
    if (!roots.length) { setPermFeedback(t("permissions.roots_required")); $("perm-files-roots").focus(); return; }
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
      await api("/api/permissions/files/grant", { method: "POST", body: payload });
      showToast("Native Files grant activated");
      refreshPermissions();
    } catch (e) { setPermFeedback(e.message); showToast(e.message); }
  });

  // Embedded HTTP MCP & OAuth events
  function embeddedPayload(extra = {}) {
    const authMode = $("emb-auth-mode").value || "bearer";
    const base = {
      enabled: $("emb-enabled").checked,
      listen_addr: $("emb-listen").value.trim() || "127.0.0.1:8090",
      public_url: $("emb-public-url").value.trim(),
      auth_mode: authMode,
      accept_peers: $("emb-accept-peers").checked,
      stateless: $("emb-stateless").checked,
      behind_reverse_proxy: Boolean(state.embeddedStatus?.behind_reverse_proxy),
      insecure_lan: Boolean(state.embeddedStatus?.insecure_lan),
      allow_computer: $("emb-allow-computer").checked,
      schema_profile: $("emb-schema-profile").value || "universal",
    };
    if ((authMode === "oauth" || authMode === "both") && !extra.oauth_password) {
      const typedPw = $("emb-oauth-pass")?.value || "";
      if (typedPw) {
        base.oauth_username = $("emb-oauth-user")?.value.trim() || "admin";
        base.oauth_password = typedPw;
      }
    }
    return Object.assign(base, extra);
  }
  $("btn-emb-save").addEventListener("click", async () => {
    const payload = embeddedPayload();
    if (payload.enabled && (payload.auth_mode === "oauth" || payload.auth_mode === "both") && !state.embeddedStatus?.oauth_has_password && !payload.oauth_password) {
      showToast(state.lang === "zh" ? "启用 OAuth 2.1 前请先在下方设置 OAuth 密码（至少 4 位）" : "Set an OAuth password (min 4 chars) below before enabling OAuth 2.1");
      $("emb-oauth-pass")?.focus();
      return;
    }
    try {
      await api("/api/hub/embedded/configure", { method: "POST", body: payload });
      if (payload.oauth_password) $("emb-oauth-pass").value = "";
      showToast(state.lang === "zh" ? "内置 HTTP MCP 配置已生效" : "Embedded HTTP MCP updated");
      refreshConnections();
      refreshOverview();
    } catch (e) { showToast(e.message); }
  });
  $("emb-token-scope")?.addEventListener("change", () => {
    state.tokenScopeTouched = true;
    updateTokenScopeWarning();
  });
  $("oauth-creds-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const extra = { oauth_username: $("emb-oauth-user").value.trim() || "admin" };
    const pw = $("emb-oauth-pass").value;
    if (pw) extra.oauth_password = pw;
    try {
      await api("/api/hub/embedded/configure", { method: "POST", body: embeddedPayload(extra) });
      $("emb-oauth-pass").value = "";
      showToast(state.lang === "zh" ? "OAuth 凭据已更新" : "OAuth credentials updated");
      refreshConnections();
    } catch (err) { showToast(err.message); }
  });
  $("oauth-create-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const redirectURIs = $("oauth-new-redirects").value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
    if (!redirectURIs.length) return showToast("Redirect URI required");
    $("btn-oauth-create").disabled = true;
    try {
      const res = await api("/api/hub/oauth/clients/create", {
        method: "POST",
        body: {
          name: $("oauth-new-name").value.trim(),
          note: $("oauth-new-note").value.trim(),
          redirect_uris: redirectURIs,
        },
      });
      $("oauth-new-name").value = "";
      $("oauth-new-note").value = "";
      $("oauth-new-redirects").value = "";
      $("oauth-created-id").value = res.client?.client_id || "";
      $("oauth-created-secret").value = res.client_secret || "";
      $("oauth-secret-banner").classList.remove("hidden");
      showToast(state.lang === "zh" ? "已创建静态 OAuth 客户端" : "OAuth client created");
      refreshConnections();
    } catch (err) { showToast(err.message); }
    finally { $("btn-oauth-create").disabled = false; }
  });
  $("btn-close-oauth-secret").addEventListener("click", () => {
    $("oauth-secret-banner").classList.add("hidden");
    $("oauth-created-id").value = "";
    $("oauth-created-secret").value = "";
  });
  $("btn-copy-oauth-id").addEventListener("click", (e) => copyText($("oauth-created-id").value, e.currentTarget));
  $("btn-copy-oauth-secret").addEventListener("click", (e) => copyText($("oauth-created-secret").value, e.currentTarget));

  $("btn-emb-rotate").addEventListener("click", async () => {
    try {
      const scope = $("emb-token-scope").value || "local_mcp";
      const res = await api("/api/hub/token/rotate", {
        method: "POST",
        body: { scope_channel: scope, label: `${isLinux ? "Linux Node" : (isMac ? "macOS Node" : "Windows Desktop")} (${scope === "remote_ai" ? "Remote AI" : "Local"})` },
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
  $("btn-copy-emb-token").addEventListener("click", (e) => copyText($("emb-token-value").value, e.currentTarget));
  $("btn-copy-emb-json").addEventListener("click", (e) => copyText($("emb-http-snippet").textContent, e.currentTarget));

  // Cloudflare Tunnel & Latency Probe events
  $("cf-config-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("btn-cf-save").disabled = true;
    try {
      const body = {
        enabled: $("cf-enabled").checked,
        mode: $("cf-mode").value,
        protocol: $("cf-protocol").value,
        edge_ip_version: $("cf-edge-ip").value,
        public_url: $("cf-public-url").value.trim(),
        proxy_url: $("cf-proxy-url").value.trim(),
        binary_path: $("cf-binary-path").value.trim(),
      };
      const tokVal = $("cf-token").value.trim();
      if (tokVal) body.token = tokVal;
      await api("/api/hub/cloudflare/configure", { method: "POST", body });
      $("cf-token").value = "";
      showToast(state.lang === "zh" ? "Cloudflare 配置已应用" : "Cloudflare config applied");
      refreshConnections();
      refreshOverview();
    } catch (err) { showToast(err.message); }
    finally { $("btn-cf-save").disabled = false; }
  });
  $("btn-cf-reconnect").addEventListener("click", async () => {
    try {
      await api("/api/hub/reconnect", { method: "POST", body: { targets: ["cloudflare"], reason: "web_console" } });
      showToast(state.lang === "zh" ? "正在重连 Cloudflare 隧道…" : "Reconnecting Cloudflare Tunnel…");
      setTimeout(refreshConnections, 1200);
    } catch (err) { showToast(err.message); }
  });
  $("btn-cf-probe").addEventListener("click", async () => {
    const btn = $("btn-cf-probe");
    const box = $("cf-probe-result");
    btn.disabled = true;
    btn.textContent = t("cf.probing");
    box.classList.remove("hidden");
    box.innerHTML = `<div class="muted">${esc(t("cf.probing"))}</div>`;
    try {
      const res = await api("/api/hub/cloudflare/probe", {
        method: "POST",
        body: {
          public_url: $("cf-public-url").value.trim(),
          proxy_url: $("cf-proxy-url").value.trim(),
          samples: 3,
        },
      });
      box.innerHTML = [
        { k: "Local Origin", v: res.local_ok ? `${res.local_ms ?? 0} ms` : (res.local_error || "ERR") },
        { k: "Public Cold", v: res.public_ok ? `${res.public_cold_ms ?? 0} ms` : (res.public_error || "ERR") },
        { k: "Public Warm", v: res.public_ok ? `${res.public_warm_ms ?? 0} ms` : "—" },
        { k: "Min / Max", v: res.public_ok ? `${res.public_min_ms ?? 0} / ${res.public_max_ms ?? 0} ms` : "—" },
        { k: "CF POP", v: res.cf_pop || "—" },
        { k: "Protocol", v: res.tunnel_protocol || "—" },
      ].map((it) => `<div class="probe-stat"><span>${esc(it.k)}</span><strong>${esc(it.v)}</strong></div>`).join("");
    } catch (e) {
      box.innerHTML = `<div class="inline-feedback">${esc(e.message)}</div>`;
    } finally {
      btn.disabled = false;
      btn.textContent = t("cf.probe");
    }
  });

  // Hub Link & OpenAI Tunnel events
  $("hub-pair-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const hubURL = $("hub-url").value.trim();
    if (!hubURL) return showToast(state.lang === "zh" ? "请填写 Hub 地址" : "Hub URL is required");
    try {
      await api("/api/hub/configure", {
        method: "POST",
        body: {
          hub_url: hubURL,
          enrollment_code: $("hub-enroll-code").value.trim(),
          host_name: $("hub-host-name").value.trim(),
          allow_computer: $("hub-allow-computer").checked,
        },
      });
      $("hub-enroll-code").value = "";
      showToast(state.lang === "zh" ? "已配对通用远程 MCP Hub" : "Paired with Universal MCP Hub");
      refreshConnections();
      refreshOverview();
    } catch (err) { showToast(err.message); }
  });
  $("btn-hub-disconnect").addEventListener("click", async () => {
    const ok = await confirmAction(state.lang === "zh" ? "断开远程 Hub" : "Disconnect Hub", state.lang === "zh" ? "确认断开当前通用远程 MCP Hub 连接？" : "Disconnect from Universal MCP Hub?", t("connections.hub_disconnect"));
    if (!ok) return;
    try {
      await api("/api/hub/disconnect", { method: "POST", body: {} });
      $("hub-enroll-code").value = "";
      showToast(state.lang === "zh" ? "已断开通用远程 MCP Hub" : "Disconnected");
      refreshConnections();
      refreshOverview();
    } catch (e) { showToast(e.message); }
  });
  $("tunnel-config-form").addEventListener("submit", async (e) => {
    e.preventDefault();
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
    } catch (err) { showToast(err.message); }
  });

  // Export, Chrome Extension & Local Logs events
  const CHROME_EXT_DEPLOY_CMDS = {
    unix: "curl -fsSL https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.sh | bash",
    windows: "irm https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.ps1 | iex",
  };
  let chromeExtOS = /Windows/i.test(navigator.userAgent || "") ? "windows" : "unix";
  function renderChromeExtDeployCmd() {
    const pre = $("chrome-ext-cmd");
    if (pre) pre.textContent = CHROME_EXT_DEPLOY_CMDS[chromeExtOS] || CHROME_EXT_DEPLOY_CMDS.unix;
    const toggle = $("chrome-ext-os-toggle");
    if (toggle) {
      toggle.querySelectorAll(".seg").forEach((b) => {
        const active = b.dataset.extOs === chromeExtOS;
        b.classList.toggle("active", active);
        b.setAttribute("aria-pressed", active ? "true" : "false");
      });
    }
  }
  renderChromeExtDeployCmd();
  if ($("chrome-ext-os-toggle")) {
    $("chrome-ext-os-toggle").querySelectorAll(".seg").forEach((b) => b.addEventListener("click", () => {
      chromeExtOS = b.dataset.extOs === "windows" ? "windows" : "unix";
      renderChromeExtDeployCmd();
    }));
  }
  if ($("btn-export-chrome-ext")) {
    $("btn-export-chrome-ext").addEventListener("click", (e) => downloadExport("gemini_chrome_ext", {}, e.currentTarget, $("chrome-ext-feedback")));
  }
  if ($("btn-copy-chrome-ext-url")) {
    $("btn-copy-chrome-ext-url").addEventListener("click", (e) => copyText("chrome://extensions/", e.currentTarget));
  }
  if ($("btn-copy-chrome-ext-cmd")) {
    $("btn-copy-chrome-ext-cmd").addEventListener("click", (e) => copyText(CHROME_EXT_DEPLOY_CMDS[chromeExtOS], e.currentTarget));
  }
  $("btn-export-gemini").addEventListener("click", (e) => downloadExport("gemini_skills", {}, e.currentTarget));
  $("btn-export-unified").addEventListener("click", (e) => downloadExport("chatgpt_unified", {
    format: $("export-unified-fmt").value,
    app_id: $("export-unified-appid").value.trim(),
  }, e.currentTarget));
  $("btn-export-plugin").addEventListener("click", (e) => downloadExport("chatgpt_plugin", {
    mcp_url: $("export-plugin-url").value.trim(),
  }, e.currentTarget));
  $("btn-copy-mcp").addEventListener("click", (e) => copyText($("mcp-snippet").textContent, e.currentTarget));
  $("btn-open-data").addEventListener("click", () => api("/api/settings/open-folder", { method: "POST", body: { target: "data" } }).catch((e) => showToast(e.message)));
  $("btn-open-logs").addEventListener("click", () => api("/api/settings/open-folder", { method: "POST", body: { target: "logs" } }).catch((e) => showToast(e.message)));
  $("log-source-toggle").querySelectorAll(".seg").forEach((b) => b.addEventListener("click", () => {
    state.logSource = b.dataset.logSrc;
    $("log-source-toggle").querySelectorAll(".seg").forEach((x) => x.classList.toggle("active", x === b));
    refreshLogsOnly();
  }));
  $("btn-logs-refresh").addEventListener("click", refreshLogsOnly);

  // Dialogs
  const settingsDialog = $("settings-modal");
  const paletteDialog = $("cmd-palette");
  const hostMetaDialog = $("host-meta-dialog");
  const oauthDialog = $("oauth-client-dialog");
  const confirmDialog = $("confirm-dialog");
  [settingsDialog, paletteDialog, hostMetaDialog, oauthDialog, confirmDialog].forEach(attachDialogFallback);

  $("btn-close-host-meta").addEventListener("click", () => hostMetaDialog.close());
  $("btn-cancel-host-meta").addEventListener("click", () => hostMetaDialog.close());
  $("host-meta-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const host = state.editingHost;
    if (!host?.host_id) return;
    $("host-meta-error").classList.add("hidden");
    $("btn-save-host-meta").disabled = true;
    try {
      await api("/api/hub/embedded/host/update", {
        method: "POST",
        body: { host_id: host.host_id, name: $("host-meta-name").value.trim(), note: $("host-meta-note").value.trim() },
      });
      hostMetaDialog.close();
      showToast(state.lang === "zh" ? "主机信息已更新" : "Host updated");
      refreshHubManagement();
      refreshOverview();
    } catch (err) {
      $("host-meta-error").textContent = err.message;
      $("host-meta-error").classList.remove("hidden");
    } finally { $("btn-save-host-meta").disabled = false; }
  });

  $("btn-close-oauth-dialog").addEventListener("click", () => oauthDialog.close());
  $("btn-cancel-oauth-dialog").addEventListener("click", () => oauthDialog.close());
  $("oauth-client-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const c = state.editingOAuthClient;
    if (!c?.client_id) return;
    $("oauth-edit-error").classList.add("hidden");
    $("btn-save-oauth-dialog").disabled = true;
    try {
      await api("/api/hub/oauth/clients/update", {
        method: "POST",
        body: { client_id: c.client_id, name: $("oauth-edit-name").value.trim(), note: $("oauth-edit-note").value.trim() },
      });
      oauthDialog.close();
      showToast(state.lang === "zh" ? "应用备注已更新" : "App note updated");
      refreshConnections();
    } catch (err) {
      $("oauth-edit-error").textContent = err.message;
      $("oauth-edit-error").classList.remove("hidden");
    } finally { $("btn-save-oauth-dialog").disabled = false; }
  });

  // Auth events
  $("btn-toggle-login-pw").addEventListener("click", (e) => {
    const inp = $("login-password");
    const show = inp.type === "password";
    inp.type = show ? "text" : "password";
    e.currentTarget.setAttribute("aria-pressed", String(show));
    e.currentTarget.textContent = show ? t("auth.hide_pw") : t("auth.show_pw");
  });
  $("login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    $("login-error").classList.add("hidden");
    $("btn-login-submit").disabled = true;
    try {
      const res = await api("/api/auth/login", { method: "POST", body: { password: $("login-password").value } });
      state.csrfToken = res.csrf_token || "";
      if (res.capabilities) state.capabilities = res.capabilities;
      $("login-password").value = "";
      showAppShell();
    } catch (err) {
      $("login-error").textContent = err.message;
      $("login-error").classList.remove("hidden");
    } finally { $("btn-login-submit").disabled = false; }
  });

  async function doSignOut() {
    try { await api("/api/auth/logout", { method: "POST", body: {} }); } catch {}
    showAuthScreen();
  }
  $("btn-sign-out").addEventListener("click", doSignOut);
  $("btn-settings-sign-out").addEventListener("click", doSignOut);

  $("change-pw-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const fb = $("pw-feedback");
    fb.className = "inline-feedback hidden";
    $("btn-pw-update").disabled = true;
    try {
      await api("/api/auth/password", { method: "POST", body: { current_password: $("pw-current").value, new_password: $("pw-new").value } });
      $("pw-current").value = "";
      $("pw-new").value = "";
      fb.textContent = state.lang === "zh" ? "密码已更新" : "Password updated";
      fb.className = "inline-feedback ok";
    } catch (err) {
      fb.textContent = err.message;
      fb.className = "inline-feedback";
    } finally { $("btn-pw-update").disabled = false; }
  });

  $("btn-open-settings").addEventListener("click", () => { if (!settingsDialog.open) settingsDialog.showModal(); });
  $("btn-close-settings").addEventListener("click", () => settingsDialog.close());

  $("cmd-palette-input").addEventListener("input", () => { state.paletteIndex = 0; renderPaletteList(); });
  $("cmd-palette-input").addEventListener("keydown", (e) => {
    if (e.isComposing) return;
    if (e.key === "ArrowDown" && state.paletteItems.length) { e.preventDefault(); state.paletteIndex = (state.paletteIndex + 1) % state.paletteItems.length; renderPaletteList(); }
    else if (e.key === "ArrowUp" && state.paletteItems.length) { e.preventDefault(); state.paletteIndex = (state.paletteIndex - 1 + state.paletteItems.length) % state.paletteItems.length; renderPaletteList(); }
    else if (e.key === "Enter") { e.preventDefault(); const item = state.paletteItems[state.paletteIndex]; if (item) { paletteDialog.close(); item.run(); } }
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
    } catch (err) { e.target.checked = !e.target.checked; showToast(err.message); }
  });

  if (colorSchemeMQ) {
    colorSchemeMQ.addEventListener("change", () => { if (state.theme === "system") applyTheme("system", true); });
  }

  const TAB_ORDER = ["overview", "activity", "messages", "projects", "hub", "permissions", "connections"];
  document.addEventListener("keydown", (e) => {
    if (!state.authenticated || e.isComposing || state.isComposing) return;
    const mod = e.ctrlKey || e.metaKey;
    if (mod && e.key.toLowerCase() === "k") { e.preventDefault(); openPaletteDialog(); return; }
    if (mod && e.key === ",") { e.preventDefault(); if (!settingsDialog.open) settingsDialog.showModal(); return; }
    if (mod && e.key >= "1" && e.key <= "7") { e.preventDefault(); if (paletteDialog.open) paletteDialog.close(); switchTab(TAB_ORDER[Number(e.key) - 1]); return; }
    if (mod && e.key.toLowerCase() === "f") { e.preventDefault(); if (state.tab !== "activity") switchTab("activity"); setTimeout(() => $("activity-search").focus(), 0); return; }
    if (mod && e.key.toLowerCase() === "r") { e.preventDefault(); refreshCurrentTab(true); return; }
    if (e.key === "Escape" && !settingsDialog.open && !paletteDialog.open && !hostMetaDialog.open && !oauthDialog.open && !dirDialog.open && !confirmDialog.open) {
      if (state.tab === "activity" && state.expandedCallIDs.size > 0) {
        const openIDs = Array.from(state.expandedCallIDs);
        state.expandedCallIDs.clear();
        for (const cid of openIDs) updateCallItemDOM(cid);
      }
      closeMobileNav();
    }
  });

  async function bootstrapAuth() {
    applyI18nAndTheme(false);
    applyPlatformCapabilities();
    switchConnectionsTab(state.connTab);
    if (!isSessionAuth) { showAppShell(); return; }
    try {
      const me = await api("/api/auth/me");
      if (me.capabilities) state.capabilities = me.capabilities;
      if (me.authenticated) { state.csrfToken = me.csrf_token || ""; showAppShell(); }
      else showAuthScreen();
    } catch { showAuthScreen(); }
  }

  bootstrapAuth();
})();

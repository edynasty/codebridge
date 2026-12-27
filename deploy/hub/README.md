# CodeBridge Universal MCP Hub — 一键部署指南（Docker / Linux / Windows + Cloudflare Tunnel）

`codebridge-hub` 是 CodeBridge 的通用多机 MCP 中继服务（支持 **Streamable HTTP `/mcp`**、**Legacy SSE `/sse`**、多台 Mac/Windows/Linux PC 反向接入 `/hub/v1/connect`），适配 **Muse、Gemini、Claude、Cursor、Antigravity** 等全部通用 MCP 客户端。

无需公网 IP、无需路由器端口映射：所有方案均原生支持 **Cloudflare Tunnel（CF 反射）**：
- **Quick Tunnel (`--cf-quick`)**：免 Cloudflare 账号、免域名，一条命令立即拿到 `https://<随机>.trycloudflare.com/mcp`（适合快速体验/临时外网联调；重启会换域名）。
- **Named Tunnel (`--cf-token` + `--public-url`)**：绑定你自己的永久域名 `https://mcp.yourdomain.com/mcp`，支持 Bearer Token 与 OAuth 2.1，重启不换域名，适合长期使用。

---

## 方式 A：Docker 一键部署（推荐，全平台通用）

> 幂等可重复运行：再次执行会自动构建覆盖镜像、清理悬空旧镜像，并保留持久化卷 `hub_data`（已有 Token 和已配对 PC 不会丢失）。

```bash
# 1. 免账号 CF Quick Tunnel（立即可用）
./deploy/hub/deploy-docker.sh --cf-quick

# 2. 永久域名 CF Named Tunnel（在 Cloudflare Zero Trust 后台将域名指向 http://hub:8090）
./deploy/hub/deploy-docker.sh \
  --cf-token "eyJh..." \
  --public-url "https://mcp.yourdomain.com"

# 3. 自有公网 IP VPS + Caddy 自动 HTTPS 证书
./deploy/hub/deploy-docker.sh --domain "mcp.yourdomain.com"

# 4. 仅本机回环（127.0.0.1:8090）
./deploy/hub/deploy-docker.sh --local
```

首次部署会自动输出：
1. 一次性展示的 `remote_ai` Bearer Token（`cbk_...`）
2. 30 分钟有效的 PC 一次性配对码（`enr_...`）
3. 可直接粘贴进 Muse / Gemini 的 MCP JSON 配置。

日常运维命令：
```bash
# 查看在线 PC 与当前已连接的应用（Muse/Gemini 等）
docker compose -f deploy/hub/docker-compose.hub.yml exec hub /codebridge-hub doctor

# 给新 AI 客户端签发独立 Token
docker compose -f deploy/hub/docker-compose.hub.yml exec hub /codebridge-hub tokens create -label muse -scope remote_ai

# 给新电脑生成一次性配对码
docker compose -f deploy/hub/docker-compose.hub.yml exec hub /codebridge-hub enroll create

# 覆盖升级（自动复用上次模式）
./deploy/hub/deploy-docker.sh
```

---

## 方式 B：Linux 一键部署（systemd 服务 + CF 伴生服务）

> 自动创建独立低权限用户 `codebridge-hub`、原子覆盖 `/usr/local/bin/codebridge-hub`、配置 hardened `systemd` 服务，数据持久化在 `/var/lib/codebridge-hub`。如果服务器没装 Go，先在开发机执行 `make build-hub-all`，再传 `--binary dist/hub/codebridge-hub-linux-amd64`。

```bash
# 1. 免账号 CF Quick Tunnel
sudo ./deploy/hub/install-linux.sh --cf-quick

# 2. 永久域名 CF Named Tunnel（CF 后台将域名指向 http://127.0.0.1:8090）
sudo ./deploy/hub/install-linux.sh \
  --cf-token "eyJh..." \
  --public-url "https://mcp.yourdomain.com"

# 3. 无 Go 环境：直接安装预编译静态二进制
sudo ./deploy/hub/install-linux.sh \
  --binary ./dist/hub/codebridge-hub-linux-amd64 \
  --cf-quick

# 4. 仅升级二进制，保留现有配置与数据
sudo ./deploy/hub/install-linux.sh --upgrade-only
```

日常运维命令：
```bash
sudo systemctl status codebridge-hub codebridge-hub-cf
sudo -u codebridge-hub /usr/local/bin/codebridge-hub doctor -state-dir /var/lib/codebridge-hub
sudo -u codebridge-hub /usr/local/bin/codebridge-hub enroll create -state-dir /var/lib/codebridge-hub
sudo -u codebridge-hub /usr/local/bin/codebridge-hub tokens create -state-dir /var/lib/codebridge-hub -label gemini -scope remote_ai
```

---

## 方式 C：Windows 一键部署（计划任务开机自启 + CF 反射）

> 支持管理员（安装至 `%ProgramData%\CodeBridgeHub`，开机自启）与普通用户（安装至 `%LOCALAPPDATA%\CodeBridgeHub`，登录自启）。无 Go 环境可先执行 `make build-hub-all` 并传入 `-BinaryPath`。

```powershell
# 1. 免账号 CF Quick Tunnel
powershell -ExecutionPolicy Bypass -File .\deploy\hub\install-windows.ps1 -CfQuick

# 2. 永久域名 CF Named Tunnel（CF 后台将域名指向 http://127.0.0.1:8090）
powershell -ExecutionPolicy Bypass -File .\deploy\hub\install-windows.ps1 `
  -CfToken "eyJh..." `
  -PublicUrl "https://mcp.yourdomain.com"

# 3. 使用预编译二进制（目标 Windows 无需 Go 环境）
powershell -ExecutionPolicy Bypass -File .\deploy\hub\install-windows.ps1 `
  -BinaryPath .\dist\hub\codebridge-hub-windows-amd64.exe `
  -CfQuick
```

---

## 方式 D：零部署！直接把本机「内置 HTTP MCP」用 CF 反射出去

如果你不想额外跑独立 Hub，只想把 Mac/Windows/Linux 本机自带的 **内置 HTTP MCP (`http://127.0.0.1:8090`)** 临时或永久暴露给云端 Muse / Gemini：

1. 在 `CodeBridge.app` → **连接与隧道** → **内置 HTTP MCP 服务**：
   - 打开 **启用内置 HTTP MCP 服务**
   - 将 **令牌作用域** 切换为 **`远程 / 多机 (remote_ai)`**（注意：`local_mcp` 令牌为安全起见会拒绝经由代理/Cloudflare 的请求）
   - 若使用永久域名，填写 **对外访问 URL**（如 `https://mcp.yourdomain.com`）并点击 **应用**
   - 点击 **生成 / 轮换 Bearer 令牌** 并复制。
2. 运行一行 CF 反射命令：

```bash
# macOS / Linux（需先 brew install cloudflared）
./deploy/hub/expose-cf.sh                       # Quick Tunnel（免账号）
./deploy/hub/expose-cf.sh --token "eyJh..."     # 永久 Named Tunnel
```

```powershell
# Windows（需先 winget install Cloudflare.cloudflared）
.\deploy\hub\expose-cf.ps1                      # Quick Tunnel（免账号）
.\deploy\hub\expose-cf.ps1 -Token "eyJh..."     # 永久 Named Tunnel
```

---

## 预编译全平台 Hub 二进制

在任意装有 Go 的机器上执行：

```bash
make build-hub-all
```

产物位于 `dist/hub/`：
- `codebridge-hub-linux-amd64` / `codebridge-hub-linux-arm64`
- `codebridge-hub-windows-amd64.exe`
- `codebridge-hub-darwin-arm64` / `codebridge-hub-darwin-amd64`
- `SHA256SUMS.txt`

---

## 如何把多台 PC 接入 Hub

1. 在 Hub 上生成一次性配对码（`enroll create`）。
2. 在每台 Mac/Windows 的 `CodeBridge` → **连接与隧道** → **通用远程 MCP Hub（多机管理）** 填入 Hub URL（例如 `https://mcp.yourdomain.com`）与配对码 `enr_...`，点击 **配对并连接**（Linux 无头节点执行 `codebridged hub-link enroll -hub-url https://mcp.yourdomain.com -code enr_...` 后重启服务）。
3. 在 Muse / Gemini 中连接 `https://mcp.yourdomain.com/mcp` 后，AI 即可通过 `host_list` 列出全部在线 PC，并在所有工具中指定 `host` 跨机器操作。

# CodeBridge Gemini Guardian（Chrome 扩展）

专门守护 `gemini.google.com` 网页版中的 **CodeBridge MCP 工具授权确认弹窗**（同时兼容三按钮 `不允许 / 允许一次 / 始终允许` 与双按钮 `拒绝 / 允许` / `Deny / Allow` 确认卡），自动点击允许，绕过 Gemini 网页版「始终允许」偶发失效或反复弹窗的问题。

## 核心能力

- **精准应用隔离（防误点）**：默认仅匹配卡片内同时包含目标应用名（默认 `CodeBridge`）、权限提示文案与「不允许 / 拒绝」按钮的真实确认弹窗；不会误点用户聊天内容（哪怕消息里写了「始终允许」），也不会误点 Google Drive / Gmail 等其他应用的授权弹窗。
- **双形态弹窗与长载荷兼容**：
  - 同时支持三按钮（`不允许 / 允许一次 / 始终允许`）和双按钮（`拒绝 / 允许`、`Deny / Allow`）确认卡，兼容数 KB 的长参数载荷；
  - 准确提取无引号多词工具名（如 `Batch search`、`run checks`）、中文 `执行` / `工具：` 文案，以及带 `<mat-icon>` 图标的 Material 按钮。
- **智能回退策略（默认推荐）**：首次优先点击 **「始终允许」**；如果弹窗因 Gemini 前端状态 Bug 在 1.2 秒后未消失（或仅提供「允许 / 允许一次」），自动回退点击 **「允许一次 / 允许」**（也可在弹窗中切换为仅点「允许一次」或仅点「始终允许」）。
- **后台标签页持续守护**：
  - 前台与 Shadow DOM 使用 `MutationObserver`（监听 `childList`、`characterData`、`style` 及禁用/显隐属性）毫秒级响应；
  - 配合 MV3 Service Worker 无节流复检调度（`GUARDIAN_SCHEDULE_VERIFY`，绕开后台标签页 60 秒定时器限流）、Web Lock 防冻结、`autoDiscardable: false` 防休眠回收、窗口焦点触发及 `chrome.alarms` 后台定时唤醒（每 30 秒），后台标签页也能稳定守护。
- **可选黑名单与审计记录**：支持填写不自动放行的工具名（留空则全部放行，自动归一化空格与下划线），并在弹窗内查看最近 30 条自动放行记录与今日/累计统计。
- **最小权限、零外联**：仅申请 `storage`、`alarms`、`tabs`、`scripting` 与 `https://gemini.google.com/*` 主机权限（`scripting` 仅用于在安装或热更新后自动注入已打开的 Gemini 标签页），不发起任何外部网络请求。

## 一键部署与更新（推荐）

除脚本外，也可以直接在 macOS `CodeBridge.app` 或 Hub Web 控制台内一键部署 / 下载 ZIP，或从 [GitHub Releases](https://github.com/edynasty/codebridge/releases) 下载 `codebridge-gemini-guardian_vX.Y.Z.zip`。

脚本会自动跑单测校验、将纯净运行文件原子部署到**固定系统目录**（避免移动或清理代码仓库导致 Chrome 扩展丢失，重跑即可热更新并保留扩展 ID 与设置），同时自动复制安装路径到剪贴板并打开对应目录：

- **在本地仓库内一键部署（macOS / Linux）**：
  ```bash
  make deploy-chrome-ext
  # 或直接运行：
  bash deploy/install-chrome-extension.sh
  ```
- **无需克隆仓库，远程一键拉取部署（macOS / Linux）**：
  ```bash
  curl -fsSL https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.sh | bash
  ```
- **Windows PowerShell 一键部署**：
  ```powershell
  # 本地仓库内：
  powershell -ExecutionPolicy Bypass -File deploy\install-chrome-extension.ps1
  # 或远程一键部署：
  irm https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.ps1 | iex
  ```
- **常用参数**：
  - `--pack [out.zip]`：仅打包干净的分发 zip（自动剔除 `tests/`）
  - `--dir <自定义目录>`：指定安装目录
  - `--uninstall`：移除已部署的扩展目录

### 加载到 Chrome（仅首次需选目录，后续更新直接重跑脚本后在扩展页点刷新即可）

1. 在 Chrome 地址栏打开 `chrome://extensions/`，开启右上角 **开发者模式（Developer mode）**。
2. 点击左上角 **加载已解压的扩展程序（Load unpacked）**。
3. 直接粘贴脚本已复制好的固定目录路径（macOS 默认 `~/Library/Application Support/CodeBridge/extensions/gemini-auto-allow`，Linux 默认 `~/.local/share/codebridge/extensions/gemini-auto-allow`，Windows 默认 `%LOCALAPPDATA%\CodeBridge\extensions\gemini-auto-allow`）。
4. 建议固定 **CodeBridge Gemini Guardian** 工具栏图标，刷新 `https://gemini.google.com/` 即可生效（徽章显示 `ON` 或今日自动放行次数）。

## 本地自动化测试

```bash
node --test extensions/gemini-auto-allow/tests/matcher.test.mjs
```

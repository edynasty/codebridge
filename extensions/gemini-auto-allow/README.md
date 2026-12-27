# CodeBridge Gemini Guardian（Chrome 扩展）

专门守护 `gemini.google.com` 网页版中的 **CodeBridge MCP 工具授权确认弹窗**（如 `要允许 Gemini 使用 "bash" 吗？`），自动点击「始终允许 / 允许一次」，绕过 Gemini 网页版「始终允许」偶发失效或反复弹窗的问题。

## 核心能力

- **精准应用隔离（防误点）**：默认仅匹配卡片内同时包含目标应用名（默认 `CodeBridge`）、权限提示文案与「不允许」按钮的真实确认弹窗；不会误点用户聊天内容（哪怕消息里写了「始终允许」），也不会误点 Google Drive / Gmail 等其他应用的授权弹窗。
- **智能回退策略（默认推荐）**：首次优先点击 **「始终允许」**；如果弹窗因 Gemini 前端状态 Bug 在 1.2 秒后未消失，自动回退点击 **「允许一次」**（也可在弹窗中切换为仅点「允许一次」或仅点「始终允许」）。
- **后台标签页持续守护**：
  - 前台使用 `MutationObserver`（支持穿透 Shadow DOM / CDK Overlay）毫秒级响应；
  - 配合周期巡检 + 窗口焦点触发 + MV3 Service Worker `chrome.alarms` 后台定时唤醒（每 30 秒），后台标签页休眠后也能继续守护。
- **可选黑名单与审计记录**：支持填写不自动放行的工具名（留空则全部放行），并在弹窗内查看最近 30 条自动放行记录与今日/累计统计。
- **最小权限、零外联**：仅申请 `storage`、`alarms`、`tabs` 与 `https://gemini.google.com/*` 主机权限，不发起任何外部网络请求。

## 安装步骤（30 秒加载）

1. 在 Chrome 地址栏打开 `chrome://extensions/`。
2. 打开右上角 **开发者模式（Developer mode）**。
3. 点击左上角 **加载已解压的扩展程序（Load unpacked）**。
4. 选择本仓库目录：
   ```text
   extensions/gemini-auto-allow
   ```
5. 建议在工具栏固定 **CodeBridge Gemini Guardian** 图标，打开或刷新 `https://gemini.google.com/` 即可生效（图标徽章显示 `ON` 或今日自动放行次数）。

## 本地自动化测试

```bash
node --test extensions/gemini-auto-allow/tests/matcher.test.mjs
```

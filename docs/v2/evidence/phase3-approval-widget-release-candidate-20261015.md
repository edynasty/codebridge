# CodeBridge V2 审批 Widget：正式候选与生产更新手册（2026-10-15）

## 结论与边界

**正式签名候选 PASS；未部署。真实 ChatGPT Widget/C 验收尚未完成。**

- 修复源码提交：`13fda230b1e818c25d350ba542995dca8aad3725`，父提交 `2637a73f37ce69ce8304fff7acadef372007d1cc`。
- App 版本 `0.1.0`，CFBundleVersion 与 Daemon version 均为完整源码 SHA。Probe 通过所属 bundle build、可执行件 SHA/CDHash 标识，不宣称存在未观察的独立版本号。
- 候选目录：`desktop/macos/build/production-release-widget-13fda23-20261015/`；该目录的 `manifest.json` 为字节与签名真相源。
- 受限证据：`~/Library/Application Support/CodeBridgeReleaseSnapshots/widget-release-preparation-20261015T135745/`，目录 0700、证据文件 0600。
- 本轮仅修改源码、测试、文档，提交并构建隔离候选。没有替换生产 App/Daemon/Probe，没有重启生产 Daemon/Tunnel、刷新应用、自动授予生产文件权限、执行 D 或 push。

## 补丁审核、规范与取舍

仅八个既有文件发生源码/文档修改：审批注册及输出、四类业务工具描述符、既有 HTML、审批测试、architecture.md。没有改变审批服务的 token 消费、scope、授权算法或数据库 schema；没有修改 builder、Runtime、Computer 引擎、Installer 或 provider。

`approval_decide`、`approvals_pending` 保持 `ui.visibility=["app"]` 和 Widget 回调能力，移除 renderer links。九个可能产生审批请求的 remote_ai 业务工具在描述符关联 `ui://codebridge/approval-v2.html`，保留 OpenAI 模板别名。没有新增工具或向模型开放审批决策。local_mcp 不关联此 resource。

官方当前合同：

- [Reference](https://developers.openai.com/plugins/reference.md)：描述符 resourceUri、visibility；结果 `_meta` 仅给组件；既有 window.openai 兼容桥接、requestClose。
- [UI 指南](https://developers.openai.com/plugins/build/chatgpt-ui.md)：URI 是模板缓存键，HTML/JS/CSS 不兼容变更需要新 URI；不应假设每次业务调用仅在审批时渲染。
- [MCP server 指南](https://developers.openai.com/plugins/build/mcp-server.md)。
- [MCP Apps stable spec](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx)：描述符发现、resources/read 与标准 CallToolResult。通用规范允许 app-only resource links，ChatGPT 报告的私有工具渲染限制不泛化为全体 MCP 宿主禁令。

**普通结果方案：**保留九个入口，区分预加载/未返回结果与已经完成的普通结果。普通成功显示“无需审批，请查看对话结果”，隐藏审批控件并清除旧审批上下文；支持时请求 requestClose。缺失、抛异常、拒绝或忽略关闭请求时保留明确的状态，不显示永久等待或空白面板。非审批错误显示拒绝提示，不自动关闭。不反射原始业务输出。不使用没有官方合同保证的 result-level null/template override 或零高度技巧，也不为此另建 render/token API。

**限制：**requestClose 只请求关闭，不能保证 ChatGPT 不创建/保留外层卡片或完全消除闪现。实际宿主 chrome/关闭行为列入 C 验收，不能把本机 fixture 结果当成保证。

**缓存：**统一常量改为 `ui://codebridge/approval-v2.html`，描述符的标准字段、OpenAI 别名、注册 URI 与 readback URI 一致；旧 `approval.html` 不再提供。未来发布改变 HTML/JS/CSS 合同时必须递增版本。只读刷新现有应用后确认实际新 URI，不依赖“沿用相同 URI 但清缓存”。

**错误语义：**审批请求仍是成功 JSON-RPC response 内的 `CallToolResult.IsError=true`，表示请求能力尚未执行；不为了渲染而清除错误标记。token 仅在 `codebridge/approval` 结果 `_meta`，不进入模型 content/structuredContent、日志、URI、持久 widgetState 或可见 DOM。既有 HTML 只通过 textContent 显示存储的 verb、selector、Session、summary、expiry，按钮才调用私有审批工具。

## 候选身份

签名为 **Apple Development 本机候选**，Team `HXAV5ALQQG`、hardened runtime；不是 Developer ID/notarized 公共发行物。既有 builder SHA256 `d4708061b4f7fb2d9a41b302b64595411fbce6b8d246b2ccc7e349ecaecaf898` 不变，保留 `--timestamp`，没有 fallback。

| 组件 | 可执行件 SHA-256 | CDHash | secure timestamp（本机时间） |
|---|---|---|---|
| App | `64e7e8415223e3e78bea4b37b2bf87166ef437f6d46af7ecc0a0fc0412a776ab` | `90452fce6d9f3665f0a411b0e36c045f8b7f6822` | Oct 15 2026 14:02:59 |
| Probe | `13a01b0502a0afc2683556ebe181a422179d027f8f12e2ea64af5393dd9875b3` | `2c4044f2472f8ab951e819fb4fbcb837522bfb50` | Oct 15 2026 14:02:58 |
| DaemonPayload / external Daemon | `b996a84f67af6537c7915c7c4eb3ad107b3c24875f4eae198b323389a66ac844` | `5deaaa4ca51f0b7198c234bb9a3aac4072f56d62` | Oct 15 2026 14:02:59 |

四件均以 exact Identifier + Apple anchor + Team requirement 做 strict/deep 验证，exit 0。外置 Daemon 与 App 内 payload 字节一致；App bundle 五个文件均记录摘要。源码构建前 worktree clean，构建命令 `-X main.version=<完整SHA>`、App CFBundleVersion、实际 Daemon version 与提交一致。`go version -m` 没有可选 vcs.revision/vcs.modified 字段；最初过严的该字段断言失败如实保存在 provenance-check-note.json，未捏造字段或因此重签。溯源以 clean commit 记录、精确构建命令、嵌入版本及 manifest 共同建立。

## 已执行验收

1. `go test ./... -count=1`：全套 PASS，非缓存；审批 token/meta、scope、一次性、重放、过期、跨 Session、journal 不泄露等回归通过。
2. 新真实浏览器 smoke：实际嵌入 HTML + 临时 loopback 适配器 + 隔离 Daemon MCP/SQLite。真人宿主由浏览器自动化代替，不是 ChatGPT。
   - null-output/loading 不自动关闭；两种完整结果 envelope、toolOutput-only 均覆盖。
   - 九个普通输出 **UI fixtures** 走正确非审批状态；不冒称执行了九个真实业务操作。
   - missing/throwing/rejected/ignored requestClose 的状态回退通过。
   - `IsError=true` 的审批 payload 能显示与点击；allow 创建 grant、deny 不创建 grant，两者重放均拒绝。
   - 用 fake browser engine 产生的真实 MCP success 验证从旧审批界面切换后不残留上下文、控件隐藏、关闭仅请求一次。没有启动真实 Browser/Computer/provider。
   - token 不在模型输出/DOM；临时适配器已删除，浏览器已关闭。
3. 新签名外置 Daemon，经唯一临时 launchd job：`go run ./cmd/unified-smoke -daemon-binary <candidate>/codebridged -launchd -timeout-seconds 120`，19 项 PASS，私有资源清理完成。
   - remote_ai 32、local_mcp 29、files-only 5。
   - 两类默认 Files 拒绝；只在 disposable 实例内授权后执行 read/write/edit/list、冲突及 revoke；local_mcp 不继承 remote_ai。
   - Computer fail-closed/ownership、Host IPC diagnostics 角色拒绝、旧 bearer 拒绝等通过，无实际输入/采集。
4. 新签名 App 与另一隔离签名 Daemon（PPID1）真实握手：runtime-health、ping、project_register、session_open exit 0；诊断进程 runtime.health 被 role_forbidden 拒绝。
   - SQLite schema6、integrity=ok、FK=0；Daemon TCC Screen/AX/Listen 全 false、safe=true；Tunnel 显式 disabled。
   - 完整 remote/local 工具定义另经 initialize/tools/list 实测留存，与 unified-smoke 的每个 canonical SHA 一致。
   - 新资源 readback URI/MIME/HTML 摘要正确。
5. 对旧正式候选完整定义比较：仅 remote_ai 的九个入口和两个私有审批工具（共11个）变化；local 29 和 files-only 5 的完整定义全部不变。旧 A/B/发行证据保持历史事实，不覆盖成新 PASS。
6. 使用新 binary、现有 B 参数和引用执行 `tunnel doctor -exec=false`：vendor/key-file 存在、mode0600、原 ID、主 MCP upstream 与代理参数正确；不打开 store、不启动 Tunnel，不冒称新候选控制面/远程 ready 已实测。
7. 原签名 App/Daemon/Probe 回滚件仍存在，strict 签名通过、摘要与当前安装件一致。此为恢复材料验证，不冒称本轮做过生产回滚演练。

原 unified-smoke 报告内 signed-App positive、qualified Browser、ChatGPT live 等未覆盖门保留原 BLOCKED；其中 Runtime health 正向由独立 signed-app-smoke.json 补证。没有借此声称 Computer/Browser 正向或真实 ChatGPT 通过。

## 生产保持与当前授权事实

前后主 PID4104、Tunnel PID4316，restarts=0；schema6。生产 App/Probe/Daemon 和 installed B plist 摘要不变，七个容器 ID 保持运行；sub2api /health、agy-proxy /v1 均 HTTP200。隔离 job 已卸载、隔离 PID 退出、临时 DB/socket/bearer 已清理。

**当前 remote_ai=true、local_mcp=false、grant_generation=1，本轮前后完全相同。** 不沿用旧报告的 remote_ai=false。下一轮主 Daemon 重启必然清除当前 Files 内存授权；失败恢复旧二进制后同样不会自动恢复。审批 token/pending 也会因重启失效。不得复制 grant、bearer 或 key，不得自动补授。

## 下一轮最小生产更新（需明确批准，以下未执行）

复用已有受控安装/同卷 staging 方案，不再做 A 初始化或 B 重新交接：

1. 以独立 Mac 本机执行通道预检和记录：当前 PID/PPID/启动时间、唯一原 Tunnel 客户端、signed artifacts、无活跃 Run/Browser/Computer/输入或 provider 后台操作。`sessions_open` 不直接视为活跃 Run。冻结安装器、并发 start 和新请求；未知/活跃状态即 STOP。
2. 比较实际 B 配置与审核件，固定 SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`。保留其稳定 data/run/Host IPC、原 ID `tunnel_6ace4001a774819190343c58e84f70c0`、vendor binary、NF credentials/api-key 和 tunnel-client.yaml 引用、7897 控制面代理。不改 Keychain/TCC/全局代理。NF 旧服务及其 autoload 隔离保持，不删除其仍在使用的凭证/YAML。
3. 在受限窗口目录保存原签名 App/Daemon/外置 Probe、原 B plist/config、loaded/override 原态及摘要；先把新件同卷 staging 并完成严格签名/manifest 比对，不能触发 Installer.install()。
4. 仅 bootout `gui/$UID/com.codebridge.daemon`，确认记录的主 Daemon、Tunnel child/相关 writer 已退出，且无同 ID 客户端或自动复活。其余服务/Docker/NF 不停止。保留主 schema6 数据，不重建或迁移；如需恢复一致性保护，停旧 writer 后仅对主 runtime.db/WAL/SHM 做受限一致恢复副本并 integrity/FK 验证，不复制仍在写入的 SQLite 主文件。已识别的 Docker VM 只读 FD 不等同 writer，仍须排除未知 writer 和文件操作竞态。不得 checkpoint、删除 WAL/SHM 或改共享配置。
5. 用既有 staging/原子替换方式更新 `/Applications/CodeBridge.app`、`$ROOT/bin/codebridged` 和 `$ROOT/bin/codebridge-probe`，部署前后逐一核对候选 manifest；保持原审核 B.plist，在第一次 bootstrap 前就就位。不要先启动默认配置再修 plist。
6. bootstrap 原主 job。验证新 PID/签名/实际 version/schema6/integrity/FK、Host IPC/签名 App Runtime、TCC false/false/false、安全拒绝、完整 MCP32/29、v2 resource、默认 Files 未授权。确认仅一 child 用原 ID；实测控制面、discovery/catalog、startup probe 与原上游。same-child 元数据不支持继续如实标记，不冒称目录 PASS。未通过关键门则先恢复，不盲目反复重启。
7. 本机门通过后才进入已批准的 C 页面/真实调用；本次候选准备不触发刷新。重新记录七容器、AI health、旧 NF 仍停用与恢复材料保持。

### 失败恢复

- 先 bootout 候选主并确认其 Tunnel 完全退出、无自动复活/同 ID 客户端；保存受限脱敏错误证据。
- 从已核验旧正式目录 `desktop/macos/build/production-release-290d595-20261014/` 或窗口原态副本恢复 App/Daemon/Probe，以及完全相同的 B 配置/启动状态；仍由统一主接管原 ID，**不重启旧 NF 服务，不回滚 A**。
- 本次两版 schema 均为6；常规二进制恢复保留当前 v6 DB，不换回 v3、不恢复 A 的旧库。若确有 DB 损坏/不兼容证据，先隔离候选数据；只有窗口一致恢复副本且无后续写入时，才按额外明确覆盖的恢复范围恢复，不擅自丢弃新数据。用户文件 read/edit 的补偿不是 DB 回滚，必须单独授权。
- 启动旧主后验证旧 SHA/version、schema6/integrity/FK、Runtime/TCC/MCP/原 Tunnel readiness、Docker/AI。恢复的是原 B 服务基线，原 Widget 缺陷不因此变为已修复。
- 若平台已经刷新为 v2，旧 binary 不提供 v2 resource；先恢复服务，按平台支持流程将**同一个**应用元数据重扫为旧目录并如实记录原私有 Widget 错误。不要新建 app/Tunnel。单纯平台渲染缺口先分类处理，不当作必须回滚数据库的理由。
- remote_ai 内存授权已丢失即报告；只能由用户本机重新授予。

## C 阶段真实 ChatGPT 验收计划

目标仍是现有 **CodeBridge Native Files**，App ID `asdk_app_6acecc3b5d488191912cbdf8414eacf2`，原 Tunnel ID 如上。上述 App ID/DEVELOPMENT 来自用户确认基线；本轮未访问已登录平台，不伪称新取证。不要操作旧 CodeBridge V2 的错误连接。

1. 在实际页面只读确认 App ID、连接类型、Tunnel 绑定、授权模式及 metadata 状态；按真实类型执行一次受支持的 Refresh/Rescan/Scan Tools。若 Held/限流/Schema 错误，记录并定位，不盲重试。
2. 核对平台发现目录与新候选完整定义，包含32个 remote descriptors；三个 app-only 工具不应进入模型可用列表。确认九个入口和 readback 为 v2，旧缓存私有 Widget 报错不再出现。32个原始目录项不意味着模型可调用三个私有工具。
3. 真实 ChatGPT health 必须返回新主 PID、完整13fda23源码版本、schema6、remote_ai 和主 socket；不能拿本机 tools/list 或 control-plane ready 代替该链路。
4. 审批 UI 用两个全新专用 Session 分别执行 **一次仅产生审批请求的 browser_start**，不提供 profile_id，让服务端 mint 空白 ephemeral profile。代码先返回 approval_required，实际 engine 在批准后的重试路径才启动。页面先核对 verb/resource/Session/expiry，由用户分别点击 Deny、Allow（once）。**均禁止重试 browser_start，禁止启动实际 Browser、采集或输入。** Allow 会产生绑定专用 Session/profile 的 once grant，但不代表已经执行 Browser，也不替代 Files 授权。该“仅触发请求、不执行能力”的范围须包含在下一轮明确授权中。
5. 从本机独立只读核对两个审批记录的 denied/approved、scope、Session、selector，以及没有实际 BrowserSession/engine/provider Run；不收集/打印 token。真实一次性消费/重放/过期/跨 Session 安全由现有隔离回归提供证据，若要额外进行真实能力执行需另行授权，不能以 UI 验收名义自动重试。
6. 普通成功/非审批拒绝应显示有意义状态、没有审批控件；观察真实宿主是否响应 requestClose、是否保留卡片。若宿主忽略关闭但仍显示明确状态，不冒称“完全没有卡片”；若 IsError 宿主根本不挂载审批 UI，C 保持未通过，记录证据并先做最小平台兼容性分析，不私自清除 IsError 或开放私有工具。
7. 完成下述用户本机 Files 重新授权后，用专用非敏感临时文件做真实 ChatGPT read→edit→read，并由 Mac 本机独立读取做 oracle。local_mcp 保持未授权；Files grant 不授予 Agent/Project/Computer/Browser 权限。保留 Runtime/ownership 的拒绝证据。不删除真实项目文件，不执行敏感 Computer/Browser 操作。

### 用户本机重新授权（不得自动执行）

先确认新的正确主 Daemon PID及 control socket，再由用户在可信 Mac 终端亲自执行：

```sh
ROOT="$HOME/Library/Application Support/CodeBridge"
"$ROOT/bin/codebridged" files grant \
  -control-socket "$ROOT/run/files-control.sock" \
  -caller remote_ai -confirm-full-access
"$ROOT/bin/codebridged" files status \
  -control-socket "$ROOT/run/files-control.sock"
```

这是对当前 OS 用户可读文本的较广泛授权，可能包括敏感文件；不是仅测试目录 scope，也不等于 macOS Full Disk Access。只授 remote_ai；不运行 local_mcp grant。只需返回 PID/generation/grants 布尔值，不返回凭证、token 或文件敏感内容。

## 下一轮所需明确授权

可采用：

> 批准部署审批 Widget 候选 13fda230b1e818c25d350ba542995dca8aad3725，允许按本手册仅更新主 App/Probe/Daemon并重启其现有 Tunnel，保留 B 配置、schema6、原 Tunnel ID；包含失败时恢复原签名发行物和 B 服务基线。批准刷新现有 CodeBridge Native Files 应用并完成 C 验收，包含两次只生成审批请求、不重试执行能力的 Widget allow/deny 测试。文件授权由我在可信 Mac 本机另行执行。不执行 D，不 push。

本轮停在候选准备完成状态，未安排任何后台生产发布动作。

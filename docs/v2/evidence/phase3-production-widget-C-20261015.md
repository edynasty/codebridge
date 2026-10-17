# Widget 生产更新与 C 阶段待真人验收（2026-10-15）

## 结果

**生产更新 PASS；C BLOCKED，等待现有 ChatGPT 应用页面操作、真人审批和用户本机 Files 授权。**

用户明确批准部署 `13fda230b1e818c25d350ba542995dca8aad3725`。本轮没有修改源码、重新构建或重签名；使用已审核候选 `desktop/macos/build/production-release-widget-13fda23-20261015/manifest.json`。未执行 D、push、Docker 停机或旧 Native Files 启动。

受限证据目录：`~/Library/Application Support/CodeBridgeReleaseSnapshots/production-widget-C-20261015T144253/`（目录0700、JSON/JSONL0600）。主要文件为 `execution.jsonl`、`production-acceptance.json`、`final-local-health.json`、`installed-remote-tools.json`、`installed-local-tools.json`、`installed-widget-resource.json`、`C-human-handoff.json`。

## 实际执行

1. 重新核验主服务空闲、唯一原 Tunnel 客户端、独立 macOS 控制通道、B 字节及候选完整签名。业务 Run、ProviderSession、BrowserSession、ComputerSession、Session、Approval、Grant 表计数均为0；Tunnel dispatcher active=0、queue depth=0。
2. 保存原签名 App、外置 Probe/Daemon 和原 B 配置，验证原件摘要及严格签名；候选先在同卷 staging 核验。Darwin `renameatx_np(RENAME_SWAP)` 在隔离目录实测后用于原子交换 App，外置二进制用同卷 replace。未使用 Installer。
3. 仅 bootout `gui/501/com.codebridge.daemon`；旧主4104、旧 child4316 均完全退出，原 Tunnel ID 无其他客户端。剩余数据库访问字段均为只读；未把 Docker VM 的只读 FD 误判为 writer。未 checkpoint 或删除 WAL/SHM。
4. 停 writer 后复制当时实际存在的主 schema6 DB/WAL/SHM，逐项核验源 inode/size/mtime/hash 在复制前后稳定，并在受限副本验证 integrity/FK/schema。未重新初始化、迁移或替换生产数据库。
5. 安装签名候选并重新严格验签，使用完全不变的审核 B.plist bootstrap。新主 PID53704、PPID1、启动时间2026-10-15 14:55:57；Tunnel PID53714、PPID53704、启动时间14:55:58。此次 PID 变化来自本轮受控更新，不是异常自动重启。
6. 完成真实本机 MCP、签名 App Runtime 和权限边界 smoke；最终观测 Tunnel restarts=0。没有发生失败恢复。

## 新旧身份

旧 Daemon 版本 `290d5954b9e6666b06dea518cbaa7db1cb87c86b`；新版本完整 `13fda230b1e818c25d350ba542995dca8aad3725`。App版本0.1.0、build为完整新源码SHA。Probe以所属bundle版本、摘要和签名标识，不虚构独立版本号。

| 组件 | 实际安装 SHA-256 | CDHash |
|---|---|---|
| App | `64e7e8415223e3e78bea4b37b2bf87166ef437f6d46af7ecc0a0fc0412a776ab` | `90452fce6d9f3665f0a411b0e36c045f8b7f6822` |
| Probe | `13a01b0502a0afc2683556ebe181a422179d027f8f12e2ea64af5393dd9875b3` | `2c4044f2472f8ab951e819fb4fbcb837522bfb50` |
| Daemon及App内payload | `b996a84f67af6537c7915c7c4eb3ad107b3c24875f4eae198b323389a66ac844` | `5deaaa4ca51f0b7198c234bb9a3aac4072f56d62` |

Team `HXAV5ALQQG`，Apple Development本机签名、hardened runtime；不是Developer ID/notarized。四个manifest entry均通过exact Identifier、Apple anchor、Team requirement的strict/deep验证，secure timestamp与manifest精确相同（Probe14:02:58，其余14:02:59）。App bundle全部记录文件摘要匹配。

## 生产实测

- schema6、integrity=ok、FK=0；主DB inode未变。保留原数据目录和Host IPC。
- 审核 B.plist SHA256 `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068` 未变。原凭证文件引用、代理、vendor和NF YAML引用均保留；没有复制grant、bearer或密钥。
- 真实签名安装App执行 `--runtime-health`、`--runtime-command ping` 成功；diagnostics调用runtime.health/runtime.command得到role_forbidden；非App可执行件冒充app身份被拒绝。
- TCC guard safe=true，Screen/AX/Listen三个实际preflight布尔值均false；没有执行鼠标、键盘、屏幕或Browser操作。
- remote_ai完整32、local_mcp完整29定义均经initialize/tools/list，与候选逐工具canonical SHA完全一致。三项 `approval_decide`、`approvals_pending`、`events_wait` 为app-only且没有renderer links。不能把32个原始描述符理解为模型可调用三个私有工具。
- 九个业务入口关联 `ui://codebridge/approval-v2.html`：agent_cancel、agent_start、apply_patch、browser_start、computer_start、project_checkpoint、project_read、project_write、rollback_patch。资源URI、HTML MIME和HTML SHA `f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81` 匹配；local_mcp读此资源被拒绝。
- 重启后remote_ai=false、local_mcp=false、generation=0；两类调用read/list/write/edit均被native_files_grant_required拒绝，目标文件未创建。computer_status外来Session被session_not_owned拒绝。
- 原Tunnel ID `tunnel_6ace4001a774819190343c58e84f70c0` 仅一个本机客户端，child属于新主，上游为主mcp.sock。`GET /health?details=true` 证明live/ready、control-plane polling且连续失败0、catalog settled、discovery_complete、startup_probe succeeded。
- same-child MCP metadata仍如实为unknown/not_observed、same_child_evidence_unavailable、unsupported_transport；没有冒称其完整工具目录PASS。
- 七个原容器完整ID、镜像、restart policy、PID、StartedAt、Running及健康状态与基线相同。sub2api :8080/health、agy-proxy :8787/v1均HTTP200。
- 旧NF label未加载、用户autoload入口仍不存在、无旧NF进程，原恢复材料保留；未触碰其服务或授权。

## 恢复材料及限制

受限目录 `rollback/` 保存原App/Probe/Daemon、B配置与停writer后的schema6一致恢复副本；`rollback/atomically-replaced-CodeBridge.app` 额外保留实际被交换出的原App。原件摘要与旧正式发行物一致、签名通过。候选staging已移除。

如需恢复，先停止当前统一主及其Tunnel，确认完全退出和同ID无客户端，再恢复原签名App/Probe/Daemon，用同一B启动；常规二进制恢复保留当前schema6数据库，不降级到v3，不启动旧NF。数据库副本仅为恢复材料，不授权丢弃后续新写入。Files内存授权不能随二进制恢复，必须由用户重新授予。

本轮实际部署没有失败，因此这是**恢复材料与恢复路径核验**，不是声称已经进行了一次生产回滚演练。

## C：未完成的真实平台证据

目标仍为用户确认的现有应用 **CodeBridge Native Files**，App ID `asdk_app_6acecc3b5d488191912cbdf8414eacf2`；不操作旧CodeBridge V2错误连接。本机没有挂载OpenAI平台管理工具。一次浏览器relay检查明确返回extension never connected。没有安装扩展、导入cookies或另建应用以绕过该限制。

因此本轮没有执行平台metadata刷新；没有观察ChatGPT真实新版本health、32项平台发现、私有工具警告消失、Widget普通成功/拒绝/approval_required渲染或真人allow/deny。不得用本机MCP及Tunnel ready替代这些事实。已有隔离安全测试仍属于候选证据，不冒充真人验证。

### 最少用户动作

1. 在现有应用工具管理页核对App ID及原Tunnel，执行页面实际提供的Refresh/Rescan/Scan Tools一次；如无此操作或出现Held/Schema问题，返回该页面截图，不重建或反复刷新。返回刷新结果、工具数量/模板状态；若可见，保留32项descriptor Schema导出。
2. 在启用该现有应用的ChatGPT会话先调用health，返回新版本/PID/schema/caller。用 `project_read` 的缺失Session/Project参数可测试普通拒绝状态，但不得尝试猜测有效项目来读取数据。
3. 两次独立、仅生成审批请求的browser_start：session_id分别 `ses_widget_C_deny_20261015`、`ses_widget_C_allow_20261015`，均省略profile_id。Session在真实远程首次调用时由ResolveSession创建；本机尚未代调这两个请求。分别点击真人Deny、Allow once；每次点击后**不重试browser_start、不启动Browser**。仅返回审批ID、Session、可见上下文与界面状态，不返回token/_meta原文。待取得证据后，由本机只读核对记录、once范围和无实际BrowserSession/Run，确认没有跨Session复用授权。
4. 在可信Mac终端亲自执行手册中的remote_ai files grant和files status；该授权范围是当前OS用户可读文本，可能包含敏感文件，并非仅测试目录，也不是macOS Full Disk Access。只返回PID/generation/grants，不自动授local_mcp。
5. 已准备独立非敏感文件 `/private/tmp/codebridge-widget-C-20261015.txt`（0600），初始内容两行：`CodeBridge Widget C isolated file check`、`state=before`。授权后通过真实ChatGPT read→edit（state=before改为state=after，使用本次read返回的digest）→read，并返回结果；再由本机独立读取核对。Files工具不绑定审批Widget，因此该成功路径不能替代九个业务入口的普通成功渲染验收；此项仍待独立安全场景验证，不能通过批准后重试Browser来补证。不能承诺宿主不保留外层卡片。

C目前为BLOCKED（等待真人和平台操作），不是生产更新失败。D准入尚未满足；不安排任何后台刷新、重启或自动授权任务。

## C 收尾续验：文件 Oracle 与有效 Session 已完成，真人审批仍待验证

本节为后续当前状态，前文记录保留为部署窗口的历史事实。用户确认真实 ChatGPT 新版本health、remote_ai重新授权及read→edit→read已实际通过；本轮不重做构建、部署、刷新或A/B调查。

- Mac本机独立读取 `/private/tmp/codebridge-widget-C-20261015.txt`：两行内容为 `CodeBridge Widget C isolated file check`、`state=after`，SHA256精确为 `7b193306748eae3f2df71bacc0cde921523765668553f19b9b267cf90bd83b46`。
- 当前主PID53704、完整版本13fda230b1e818c25d350ba542995dca8aad3725；Files generation=1，remote_ai=true、local_mcp=false。local_mcp实际读取测试文件被拒绝；本机diagnostics的Runtime请求、local_mcp对remote_ai Session的Browser status、remote_ai对不存在ComputerSession的status均被拒绝。没有为这些拒绝测试调用start、输入或采集。
- 服务端完整32/29描述符逐项摘要仍与签名manifest一致，Widget v2资源摘要匹配；三个私有工具仍只有app visibility且无renderer links。实际ChatGPT缓存Schema仍没有直接取证通道，不能把这些本地结果冒充平台目录。浏览器relay本轮一次检查仍为extension never connected；没有再次刷新。
- 通过**安装的真实签名App runtime.command** 注册一个专用read-only空根Project `prj_d488d65b8cb9ed6b66443983b6b15a17`，再由服务端生成两个Session，不直接写生产SQL。Oracle确认均为remote_ai、open且属于该Project：Deny=`ses_032d06db9a2048274c6ed354c3be884d`；Allow once=`ses_96215c2ce5b4c829fff5ae969a2be06b`。这仅建立工作上下文，没有授权Browser/Project/Agent能力。
- 当前真实进程配置BrowserPolicy=ask、TCC safe=true；Approval和Grant均0，BrowserSession、ComputerSession、Agent Run均0。源码确认Browser start在owned Session及Policy gate后、返回approval_required前不会启动engine；真实空Session调用返回invalid_params，且未创建审批或执行Browser。
- 下一步必须在现有ChatGPT应用分别以这两个**已存在**Session调用一次browser_start，省略profile_id；每次请求后结束模型操作，由用户分别点击Deny和Scope=Once的Approve。token有效期10分钟。两个结果均禁止重试browser_start。不要使用前文旧的计划Session ID，不打印token或原始_meta。
- 收到真人结果后再独立查询审批状态、remote_human channel、原verb/selector、once scope、专用Session绑定及无BrowserSession/Run。当前尚未生成这两次真实平台审批，不提前声称Oracle或清理PASS。

**临时Allow once授权的清理限制：**当前正式源码的once grant不设置墙钟expiry，仅在真实能力dispatch时消费；session scope的一小时TTL不适用于once。窄范围检查没有找到对外的grant-revoke/session-close命令。staged profile的正常清扫会跳过有live grant的profile。因此不能声称点击后会自动过期/清除，不能为消费grant而启动Browser，也不能擅自直接更新生产SQL或重启服务。真人Allow后必须如实列出可能保留的精确Session/profile once grant，核实不能跨Session复用；若要求显式撤销而没有安全受支持入口，保留BLOCKED并另行提出最小处理方案。

**普通结果限制：**Files成功不绑定审批Widget；九个业务入口的成功路径不能凭空用本地HTML fixture或Files成功代替。当前无Agent Run，Project工具要求owned Run再走Policy；不为制作成功卡片而启动Agent或扩大授权。非审批拒绝可用browser_start空session_id的invalid_params路径在真实ChatGPT观察，无Browser副作用；真实宿主卡片/关闭行为仍须截图或人工观察，不能承诺无空卡片。

当前C结论仍为 **BLOCKED（真人Widget、平台目录及普通结果实际显示证据未齐）**。新增受限证据在原目录 `C-finalization/`，包括file-oracle、current-files-health、live-tools-resource、valid-sessions、authorization-isolation、request-only-preconditions及before-human-oracle。没有生产部署、服务重启、授权扩大、D或push。

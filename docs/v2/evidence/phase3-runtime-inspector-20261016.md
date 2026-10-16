# Phase 3 — Runtime 只读检查器与本机工程门槛（2026-10-16）

## 裁决与范围

**源码实现、隔离签名 Host IPC/原生 AppKit、非缓存 Go/Swift 及全量 Go race：PASS。未部署生产。**

本轮依据现有 [Roadmap](../roadmap.zh-CN.md#phase-3--v2-上的-runtime-与-agent) 推进缺失的原生 Runtime 观察入口，随后完成 CI-003 和 CI-001 的本机实现。未重跑生产 C-core、D-R 或真实 ChatGPT Widget 实验。

生产版本仍以已有 `44a4fd568cd0ef524fee467b64d22794cae0b4b6` 发布记录为基线；本轮没有重新发布、重启生产服务或声明新的生产健康验收。生产 App/Daemon/Probe、LaunchAgent 和保留的 `8ea14cf` 候选 manifest 五个文件 SHA 前后完全一致。

C-widget 保持 **BLOCKED / 真实宿主测试冻结**；未建立 HTTPS、修改连接、创建审批或恢复 Files 广泛授权。

## 产品行为与合同

正常 CodeBridge.app 菜单新增 **Runtime Inspector**；`--approvals-only` 不提供该入口，也不因此创建 ComputerEngine、输入监听、Reporter 或 Installer。

复用现有 signed-app-only `runtime.command`，新增两个只读 command，不新增 MCP 工具、数据库 schema、后台服务或授权通路：

- `runs_list`：精确可选 Session 筛选，按 created_at DESC、ID DESC 的 keyset 分页；错误 Session/cursor 拒绝。
- `run_inspect`：Run-scoped 请求/最终结果、Journal、Artifact 元数据、ComputerSession 元数据、保留的 Raw 元数据；事件序号分页。
- App role、runtime capability 和实时签名再验证保持强制执行；diagnostics/harness、缺 capability、签名变化均拒绝。
- Go/Swift DTO 和 `schema/hostipc/v1/runtime.json` 同步，版本字段 `runtime_view_version=1`。

五个原生页签：

| 页签 | 实际内容 / 限制 |
| --- | --- |
| Conversation | 持久化请求与最终结果；不是完整原生中间对话 |
| Activity | Run Journal 的脱敏标量元数据、序号、时间、channel |
| Artifacts | 严格归属此 Run 的 ID/kind/size/digest；不打开文件、不返回路径或内容；MIME 未记录明确显示未知 |
| Computer | 此 Run 的 ComputerSession 状态元数据；不读取屏幕、不执行输入 |
| Raw | 保留的脱敏标量元数据；不是原生 transcript，不含隐藏推理；保留过期/缺失明确显示不可用 |

UI 手动刷新/加载，无轮询、审批、执行、链接或富文本。控件转义控制字符和格式字符。错误与成功空列表区分；失败刷新保留显式 stale 状态，不能通过加载旧页伪装成已刷新。异步请求带 generation，旧 Session/旧选择响应不能覆盖当前选择。

服务端每页默认 50、最大 100；Run detail 序列化上限 480 KiB，为 IPC 512 KiB envelope 留余量。任务/最终结果及单条展示文本有 8 KiB 边界；敏感文本先完整脱敏再截断。关联元数据各最多 32 条并披露截断。客户端各集合最多 500 行、保留文本最多 2 MiB；超限整页拒绝，不推进未保留内容的 cursor。

## 审查发现及处理

独立后端安全审查发现一个 P1：原始 JSON 转义会绕过对已知 secret 的原文匹配，例如 `<` 被编码为 `\u003c`。已改为解码标量值后脱敏，仅当内容改变时重序列化，最后执行显示截断；真实 Store 回归覆盖 Unicode、引号和反斜杠。

独立 UI 审查发现三个 P2，均已修复并补充行为回归：

1. 多页累积没有总上限：增加上述行数/文本预算，不丢弃旧页或跳过 cursor。
2. 替换刷新失败可被 append 成功掩盖：替换成功前禁止 append；普通 append 失败仍可安全重试。
3. 未发生的生命周期时间显示 Go zero time：显示 Not recorded，而不是公元 1 年。

另外修正空 frame 的 NSTabView 初始化，在 Auto Layout 完成前先提供有效内容尺寸；最终测试不再出现本次新增的负宽度告警。与此变更无关的已有编译告警未扩大修复范围。

首次 Go 回归中两个夹具遗漏合法 `ControllerNone`，触发既有 CHECK；补齐合法夹具后通过，未放宽生产约束。首次临时 Swift driver 编译使用错误的 SwiftPM 输出路径，改为实际 `.build/out/Products/Debug` 后完成。失败日志保留，不将其改写成初次即 PASS。

## 实际验证

受限证据目录（0700，文件限制当前用户访问）：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/runtime-inspector-20261016T124439/`

| 检查 | 实测结果 |
| --- | --- |
| `make ci` | PASS：fmt、`go test ./... -count=1`（22 个有测试包）、vet、全包 build、CGO=0 Manager/Client/Doctor package、临时 plugin ZIP smoke |
| `make test-race` | Darwin arm64 全包非缓存 PASS，无包排除；162.57 秒 |
| inspector 定向 race | runtime/daemon PASS |
| `swift test --package-path desktop/macos` | 152 tests / 0 failures（IPC 75、Computer 66、App 11） |
| JSON Schema | Draft 2020-12 合法；真实签名 IPC 捕获的两种 detail DTO 均通过格式/日期校验 |
| 原生签名 UI | 实际 AppKit 控件、五页签、列表与事件分页、精确 Session 筛选、断连错误 PASS |
| 独立 DB Oracle | schema 6、integrity ok、FK 无异常；UI 读取前后 Journal 29→29 |
| 零能力副作用 | synthetic completed Runs 4；仅一条预置 closed ComputerSession；approvals/grants/browser_sessions/browser_profiles/provider_sessions/credentials 全为 0 |
| 清理 | 隔离 launchd job 卸载、PID 65014 退出、临时工作目录及源码夹具移除 |

CI 安全反证：父进程故意继承五个真实 fixture opt-in 环境变量，`make ci`/`make test-race` 在运行测试前显式 unset：real Browser、A20 bridge、Keychain、native OMP、real Codex home。全套测试仍通过；不因操作者环境误执行 opt-in 能力验收。

签名 smoke 使用 Apple Development、Team `HXAV5ALQQG`、secure timestamp；daemon ID `com.codebridge.daemon`，临时 App driver ID `com.codebridge.app`，均通过严格签名/Team requirement 验证。Driver 编译实际产品 `RuntimeInspectorController.swift`，连接独立 launchd daemon 的独立 socket/数据库。它不是生产 App 启动，也不是正式发行候选；未构造产品主入口、ComputerEngine 或 Reporter。

UI 证据来自自身 NSView bitmap，不是屏幕采集，无 TCC 操作。原始透明 bitmap 与仅为可读性增加底色的 composited PNG 同时保留。签名、原生 UI、Schema、Oracle、失败和最终日志及清理结果均在上述目录。

主要证据：`result.json`、`signed-ui-smoke.json`、`actual-runs-list.json`、`actual-run-inspect.json`、`isolated-oracle.json`、`isolated-artifacts.json`、`make-ci-final.log`、`make-test-race-final.log`、`swift-test-final.log`、`inspector-race-final.log`、`cleanup.json`、五文件 SHA baseline/after。完整证据文件索引见 `evidence-sha256.json`。

## 工程状态及下一优先级

- Runtime 只读观察入口工程项关闭；生产发布未申请、未执行。
- CI-003 关闭；CI-001 源码及本机 race 实现关闭，但 **Linux GitHub CI 实际 green / required-check enforcement 仍 OPEN**：未 push、未修改远程保护设置，不能把 macOS 本机 PASS 当作 Linux 运行记录。
- 完整原生中间对话历史仍 OPEN：现有 ingestion 只保留脱敏标量元数据，不能以本检查器或 Raw 页签冒充实现。
- 完成通知仍 OPEN：后端 Journal/replay 与 `events_wait` 已存在，本机通知/客户端 follow-up 并未因观察器完成而交付。
- 后续独立工程优先级：完成通知的客户端实现、原生可见对话历史的数据合同、CI-002 静态/依赖安全门槛；这些不因 C-widget 阻塞而停止，也不授权扩大到新编排架构。
- P20/Keychain、Phase 2 media、FUS 及真人授权保留既有环境/人工门槛；本轮未重跑。

没有新的必需用户操作。后续生产更新、真实人类授权和真实 ChatGPT 宿主测试仍需各自原有批准；不执行 D 扩大清理或 push。

# Phase 3 — 本机完成通知、客户端 Follow-up 与原生中间对话合同（2026-10-16）

## 裁决

**三项源码工程工作及可自主执行的隔离验收 PASS；未部署生产。**

依据已批准 Roadmap 顺序完成本机完成通知、客户端 Follow-up、原生中间对话数据合同。没有重复生产 C-core/D-R 或真实 ChatGPT Widget 实验。C-widget 保持 **BLOCKED / 真实宿主测试冻结**，本记录不能关闭它。

生产 App、Daemon、Probe、LaunchAgent 四文件 SHA 前后相同；保留的 `8ea14cf` 正式签名候选 manifest 与既有证据 SHA 一致。未更改生产数据、Tunnel、Docker、Files 授权或应用连接，未执行真实 Provider/Agent/Browser/Computer、生产审批、权限请求、屏幕采集或 push。本轮不声称重新验收了生产健康。

## 1. 本机完成通知

复用现有 Core Journal、Store install identity 和签名 App Host IPC，新增只读 `runtime.command completion_events`，**没有新增 MCP 工具、数据库 schema、独立服务或 grant**。

- 首次连接从当前 head 建立基线，不产生历史通知风暴；重连以 Store ID + global pos 重放。错误 store/cursor、参数、读取失败均明确拒绝，不当作成功空列表。
- 每次 coherent read-only snapshot 返回至多 200 完成事件、检查至多 1000 global Journal 行，空过滤页仍推进游标。为选择唯一 canonical terminal，已有 stream/seq 索引上的选定 Run 流查找可能扫描更早记录；它不承诺总 SQL 行访问也小于 1000，遵守 context cancellation。
- 完成事件必须匹配持久 Run、Session、Project、runtime source、终态和完成时间；选择首条精确生命周期终态，不能因后续 `artifact.created` 更新 `last_seq` 而丢失，也不能被重复终态替代。
- `notify.post(kind=run)` 只是 generic metadata wake hint；App 仍向只读 replay 取得权威数据。Tail 在接受连接前建立基线，shutdown 在 Store.Close 前取消并 join。
- 正常 App 增加 Completion inbox，展示 Run、完整 Session、Project、状态及时间；至多保留 100 条。Store/socket identity、严格 DTO、世代 fencing、断连/stale/失败状态和写入失败均有边界。
- cursor 与 inbox 原子保存后才尝试 OS 提交；失败不前进 cursor。OS presenter 仅使用 already-authorized/provisional 状态，**不会在启动时请求权限**。没有通知权限仍可使用本机收件箱。
- 这是 retained inbox replay，不是 exactly-once OS banner 保证：持久化后、提交前崩溃可能漏 banner；OS 决定实际展示。本次未请求权限、未提交真实 OS 通知，不把注入的 presenter 当作 banner PASS。
- `--approvals-only` 不启动完成 monitor、不增加完成菜单，Computer/Reporter/Installer 行为不因完成通知改变。

## 2. 客户端 Follow-up

在现有 approval resource 上复用宿主桥接，而不是新增 Manager push、公开服务或模型轮询。HTML 改变后源码 URI 升为 `ui://codebridge/approval-v4.html`；生产 v2 和已保留签名 v3 候选均未改变。

- 成功 `agent_start` 的隐藏 `_meta.codebridge/runtime_watch` 增加精确 Run/Session/Project。游标从此 Run 首条事件之前开始，避免快速结束或后续 Artifact 使 terminal 处于新 head 之后而丢失。
- Watch token 仍为 Session-scoped 短期 UI capability，只在隐藏元数据/iframe 内存及 `events_wait` 参数传递，不进入 DOM、model result、日志、widgetState 或 Follow-up。
- 可见 iframe 单个 in-flight、每次至多 25 秒的 app-only `events_wait`；精确过滤目标 Run，拒绝不单调 cursor/异常结果。Session 实际关闭后，服务端连正在进行的 wait 也拒绝；全页 unrelated replay 不可无限推迟 timeout/cancellation。
- 隐藏/pagehide 暂停；terminal 在隐藏期间到达只保留 metadata，恢复可见再提交。pageshow 恢复仍有效的监听。签名 App 可供明确状态检查，不以无限重试掩盖失败。
- 每个 Run 每个 widget lifecycle/保留的公开 attempt state 最多一次 `sendFollowUpMessage` 尝试。先保存不含 token 的公开 Run/status，再提交；宿主丢回复不自动重发。跨设备、宿主未保留 state 或新 iframe 没有 state 的全局 exactly-once 不是保证。
- Follow-up 只有固定受控文本和 Run ID/terminal status；不自动读结果、重启工作、重试受保护操作、审批或执行能力。app-only 审批与 `events_wait` 仍不向模型开放，IsError 决策语义未更改。
- 官方可选扩展依据：[OpenAI Plugins reference](https://developers.openai.com/plugins/reference) 的 `window.openai.callTool`、`sendFollowUpMessage`、`setWidgetState` 与 toolResponseMetadata envelope；feature detection 失败时显示真实限制。本机 Chromium 注入桥接证明客户端行为，**不是原生 ChatGPT discovery、iframe 或消息投递证据**。

## 3. 原生中间对话数据合同

最小实现修复 `agentprovider` 投影丢失 adapter 已有 role、timestamp、tool status/correlation 的问题。合同见 [Provider contracts §5](../provider-contracts.md#native-intermediate-conversation-presentation)。

OMP JSONL、Codex rollout、OpenCode SQLite 原生 store 仍为 conversation authority；Runtime/Journal 仍只保存现有生命周期与脱敏 metadata。页面带 provider/native Session，展示项具有原生 record sequence + record 内 index，缺失字段保持缺失。cursor 计数原生 consumed records，不计数过滤后的条数；隐藏/未知记录可以产生空但前进的页。全 provider Session 可跨 continuation Runs，不能冒充单 Run transcript。重写/重排原生 store 会使 cursor 失效，不宣称 snapshot 语义。

隐藏推理、Raw、工具 arguments、local locator 不进入投影 JSON；普通 message/tool output 仍可能含敏感内容，这不是新远程读权限或全文脱敏器。没有增加历史 IPC/MCP endpoint 或完整中间对话 UI；**完整原生历史 UI 继续 OPEN**。未来 reader 应由服务端从 owned Run 的持久 ProviderSession 绑定解析 locator，而非接受任意客户端路径。

## 4. 独立复审与已修正缺陷

三条独立 review slice：完成通知信任/生命周期；Follow-up 隐私/页面生命周期；原生历史合同/分页。

发现并完成反证回归：

1. P2：终态之后合法 Project Artifact 会推进 Run.last_seq，原过滤遗漏完成事件。改为 canonical terminal；真实 `projectops.ApplyPatch` + 重复终态测试验证原 ID/pos 与空 advancing tail。
2. P2：in-flight terminal 或 globals 在隐藏时到达仍发送 Follow-up。增加决定前与异步 state retention 后的 visibility/suspension 检查，延迟到可见。
3. P2：persisted pagehide 永久停止 watch。改为可恢复 suspension，pageshow 继续。重复 Globals/旧异步回包不能重复决定或 Follow-up。

复审确认上述 finding 均已关闭；三个 review slice 无剩余 actionable finding。Read-only review 不冒充 reviewer 独立执行了测试。

## 5. 实际验证

受限证据目录：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/runtime-delivery-20261016T150541/`

| 检查 | 实测结果 |
| --- | --- |
| `make ci` | PASS：fmt、全包非缓存 Go、vet、build、CGO=0 三程序及临时 plugin package |
| `make test-race` | 全包非缓存 Darwin arm64 PASS，无包排除，无真实 capability fixture opt-in |
| `swift test --package-path desktop/macos` | 160 tests / 0 failures；新增 8 条完成通知状态/持久化/AppKit 回归 |
| `node --test internal/daemon/*.test.cjs` | 18 tests / 0 failures；审批原有决策回归 + Follow-up、隐藏/恢复/不确定结果回归 |
| Provider fixtures | 三种真实 adapter 的 role/time/tool status、同 record 多项、hidden/unknown 分页、同时间排序、页大小不改变 identity、EOF/JSON privacy PASS |
| JSON Schema | runtime/notify Draft2020-12 合法；实际签名 IPC baseline/replay detail 通过 schema/format 校验 |
| 实际签名 IPC/AppKit | 独立 launchd daemon + 真实 CompletionMonitor/InboxController；bootstrap、两条终态、后续 artifact、断连重放、Refresh、全 ID 选择、offline/error 界面 PASS |
| 独立 SQLite Oracle | integrity=ok、FK 无异常；2 synthetic completed Runs、9 Journal；approvals/grants/browser_sessions/browser_profiles/computer_sessions/provider_sessions/credentials 均 0 |
| 本地 Chromium | 实际 HTML/DOM + 注入宿主桥接；仅一次 events_wait 和一次受控 Follow-up；token 不在 DOM/state/message；视觉证据保留 |
| 隔离清理 | launchd bootout、PID 94704 已退出、临时源码/数据/二进制目录删除、浏览器测试 tab 关闭 |
| 生产/候选保护 | 四生产文件 SHA 前后相同；8ea14cf candidate manifest 匹配历史 SHA；无生产部署或新候选替换 |

签名 smoke 使用 Apple Development、secure timestamp、Team `HXAV5ALQQG`；daemon ID `com.codebridge.daemon`、隔离 App driver ID `com.codebridge.app` 均 strict requirement PASS。它编译实际 CompletionMonitor/InboxController 源码并连接独立 socket，不是生产 App，也不是正式发行候选。Presenter 为明确的记录夹具，没有真实 OS 通知提交。图像仅从自身 NSView bitmap 生成，不是屏幕采集；原始透明与仅加底色的可读 PNG 一并保留。

Oracle 的 `PRAGMA user_version=0` 不是 Runtime schema ledger；本轮 smoke 没有单独归档 `schema_version` ledger，不能将此字段误标为 schema 0 或额外生产 schema 验收。Runtime 初始化/迁移合同由已有与本轮非缓存 Store 测试覆盖。

首次 Node 测试出现一个跨 VM Promise settlement 的夹具等待失败；改为等待真实 event-loop settlement 后通过。初版原生 completion/Follow-up 缺陷及复审修复保留准确记录，不声称初次即全通过。未重复已通过的生产验收。

主要文件：`signed-ui-smoke.json`、`actual-completion-{baseline,replay}.json`、`isolated-oracle.json`、`completion-*-composited.png`、`followup-browser-final.{json,png}`、`independent-review.md`、`make-ci.log`、`make-test-race.log`、`swift-test.log`、`widget-tests-final.log`、签名日志、`protected-{baseline,after}.json`、`cleanup.json`、`evidence-sha256.json`。

## 6. 状态与后续

- 本机完成通知和客户端 Follow-up **源码/自主隔离工程项关闭**；没有因此宣称生产、实际 OS banner 或真实 ChatGPT Follow-up 已验收。
- 原生中间对话 **数据合同/adapter 投影关闭**；完整 native-history trusted reader/展示仍为真实下一工程项，不将现有 final-output 检查器冒充全文历史。
- C-widget **BLOCKED**，不新开临时 HTTPS、不要求当前用户进入浏览器；8ea14cf 签名候选原样保留。后续生产合并发布应基于明确的新候选/授权，不能拿此次源码替换既有已签名目录。
- 既有 CI Linux 实际 green/required-check enforcement、Darwin ACL staticcheck API 迁移及 P20/media/Keychain 等门槛仍以各自证据为准，本轮没有伪造关闭。
- 没有本轮必须用户参与的新操作。生产部署、通知权限/真实 banner、真实 ChatGPT 宿主及真正人类授权仍各自遵守原授权边界；不 push，不扩大 D。

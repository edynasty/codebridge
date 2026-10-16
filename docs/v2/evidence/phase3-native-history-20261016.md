# Phase 3 — 可信原生历史读取与 Runtime Inspector（2026-10-16）

## 裁决

**源码、Go/Swift 回归、独立安全/界面复审、隔离真实签名 Host IPC 与实际 AppKit：PASS。未部署生产。**

基线 `eb251dce58ad7d2da17698f7d3ca6b017d4857e7` 的原生历史 presentation 合同已经完成，本轮只接入可信只读查询与现有 Inspector。没有另建聊天、任务、历史数据库或服务；没有新增 MCP 工具。生产版本及 C-core/D-R 状态保持原样，C-widget 继续 **BLOCKED / 真实宿主冻结**。

## 可信读取合同

新命令是现有 signed-App-only `runtime.command` 的 `run_history`；仍强制 App role、runtime capability、签名握手和每次实时 peer 签名再验证。diagnostics/harness、不具备 runtime capability、签名变化均拒绝。

客户端只可提交：

```json
{"run_id":"run_…","cursor":"可选 opaque cursor","limit":20}
```

`limit` 最大 50，计数 consumed native records，不是返回展示项。未知字段、重复键、null、任意 locator/native ID/provider 参数、非整数及越界均拒绝。无 Provider `Start`、`Health`、工具重放、Session discovery 或替代路径 fallback。

服务端从一份只读 Store snapshot 解析：

`Run → ProviderSession → native identity/locator`，并检查对应 Session/Project 以及所有共享该 ProviderSession 的 Runs，必须在 provider/Session/Project 上一致。读取后再次核对完整绑定。archived Session 和终态 Run 仍可只读检查；它们不会因此拥有执行能力。缺失或损坏绑定 fail closed，不通过任意路径补齐内容。

游标由每个 Daemon 随机密钥 HMAC 保护，绑定 Store install identity、Run、完整持久绑定摘要、原生 revision 和 source position；不含原生 ID 或 locator 正文。跨 Run/store/binding/Daemon 重启、篡改及 source 变化均拒绝，并要求 replacement refresh。游标不是 grant。

## 原生 source 与只读边界

复用三种 Provider 的现有 parser/projection，不把 transcript 保存到 Runtime 或 Journal。

| Provider | 实际读取与身份检查 | 分页/变化处理 |
| --- | --- | --- |
| OMP | configured sessions root 下 `os.Root` descriptor；JSONL header ID 必须匹配可信 native ID | record sequence/index；有界扫描，无旧索引；revision 变化拒绝 |
| Codex | 仅 configured active/archive roots；rollout session_meta identity 精确匹配 | 同上；analysis/未知非展示 channel 排除，legacy/final/commentary 保留 |
| OpenCode | 精确 configured DB；`mode=ro`、`query_only`、SQL native Session 条件；不接受 DB locator 替换 | time/id 原生顺序；DB/WAL/journal revision before/after fencing |

- 文件必须 regular，根内读取；source identity/size/mtime/ctime 被校验。单 source/sidecar 最大 64 MiB，最多 100000 source records；JSONL 单 record 使用既有 parser byte cap，单页最多 50 source records。
- OpenCode DB/WAL/journal 变化会要求刷新；SHM 只作安全检查，不被当作内容 revision。SQLite 可能执行必要的只读协调，本实现不运行 checkpoint、不迁移、不创建或写入内容。
- SQLite 在库内仍重新按 pathname 打开。前后 root/identity/sidecar guard 检测普通路径漂移，但不宣称隔离恶意同 UID 文件系统 ABA；JSONL 实际读取由 rooted descriptor 约束。没有引入自制 SQLite VFS 或新信任服务。
- optional SnapshotHistory 在 Darwin/Linux 实现；其他平台 fail closed unavailable，不改变旧 History port。Windows 全仓既有 Unix 专用源码问题另行记录，不在本轮重构。

## 返回数据与真实覆盖范围

返回固定 `runtime_view_version=1`、Run/Session/Project/ProviderSession ID、Provider、server_time、状态、reason、scope、coverage、source_eof、next_cursor、entries 和 truncated。不返回 native ID、locator、Raw、工具 arguments、隐藏推理或任意原始错误。

可用内容始终明确标为 **partial provider_session projection**：

- 保留 adapter 实际提供的 role、时间、tool name/call correlation/status 和原生 sequence/index；缺失字段保持缺失，不使用伪造时间/推断内容。
- 可包含 continuation 共用会话历史，不冒充单 Run transcript。
- source EOF 只是该 revision 的 source 记录已读尽，不保证来源尚未被清理、不保证所有格式均支持，也不是“完整对话 PASS”。未知/隐藏记录被过滤，截断明确披露。
- 无来源、无绑定、unsupported、unsafe 或解析失败均显式 unavailable，不使用 Journal 或持久化最终输出伪装原生中间历史。游标/绑定/source changed 是明确错误而非成功空页。
- 服务端所有展示字段先完整执行已知 secret/native source 标识脱敏，再执行每字段 8 KiB、每页 200 rows / 480 KiB 限制；条目/字节被省略时披露 truncated。
- 普通 provider message/tool output 可能包含未知敏感内容：已知字符串脱敏不是完整 DLP，不授权远程读取，不应自动放入模型上下文。本入口只供已验证签名本机 App 查看。

## Runtime Inspector

现有五页签保留，Conversation 清楚分开：

1. 持久化 Run 请求与最终结果；
2. ProviderSession 原生中间历史投影。

新增 **Refresh Native History / Load More Native History**，仅手动读取；选择 Run 不自动扫描原生历史。显示完整绑定标识、source sequence/index、role、时间、工具关联及状态；纯文本、控制/格式字符转义，无链接/富文本/文件打开/执行。错误、未加载、partial、截断、source EOF 与 unavailable 分开呈现。

客户端严格字段/版本/身份/顺序/游标检查，保留上限 500 rows / 2 MiB。整页保留或拒绝，不确认丢弃页面的 cursor；失败刷新保留显式 stale，并阻止 append，要求 replacement refresh。generation 防止旧选择/旧绑定/旧请求覆盖当前页。隔离注入 fetchRuns/fetchInspect 而未注入 history reader 时明确不可用，不会偷连生产 socket。

## 独立复审及修复

- **P2 隐藏推理泄漏**：原 Codex message normalizer 丢掉 `channel`，analysis 的 output_text 可被当作普通 assistant 消息。保留 channel，仅允许 legacy absent、final、commentary。真实 snapshot-path fixture 验证 analysis/unknown 文本不在 JSON 中，正常消息和 source positions 保留。
- **P2 过期 UI 回包清除新绑定**：controller 在 generation 拒绝前按旧 ticket 执行 binding reset。先校验 `isCurrent(ticket)`；实际 AppKit 测试延后旧响应至同 Run 新绑定页面保留后，确认旧回包无效。
- **P2 byte-cap 编码差异**：Swift 默认把 `/` 转义，错误拒绝 Go 限制内页面。使用 `.withoutEscapingSlashes` 一致测量 page/retention，覆盖 50×8000 slash 页面和整页拒绝/不确认 cursor 的边界。

两份独立复审 follow-up 均确认 finding 已解决，无剩余 actionable finding。review 为只读，不把 reviewer 未执行的测试记成独立 smoke。

## 实测证据

受限目录：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/native-history-20261016T154625/`

| 验证 | 结果 |
| --- | --- |
| `make ci` | 全包非缓存 Go、fmt、vet、build、CGO=0 package、临时 plugin smoke PASS |
| `make test-race` | 全包非缓存 Darwin arm64 PASS，无包排除 |
| Swift | IPC 81 + Computer 66 + App 23 = **170 tests / 0 failures** |
| 定向 Go | agentops/agentprovider/runtime/daemon 非缓存 PASS |
| Linux cross-build | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` PASS |
| Windows source slice | agentops/agentport CGO=0 build PASS；全仓 build 因既有 projectops/runengine/agentprovider Unix API 限制 FAIL，未宣称跨平台 V2 PASS |
| Schema | Draft2020-12 合法；三种 Provider 的真实签名 first-page DTO 通过 runHistoryDetail 与 date-time 校验 |
| 独立签名 IPC/AppKit | 实际 cmd/codebridged + 实际 RuntimeInspectorController/RuntimeReadClient；OMP 3页5行、Codex 3页4行、OpenCode 2页4行；roles/tool results/time/source metadata PASS |
| binding/cursor | archived parent 可读、continuation 正确共用 psn、cross-Run cursor 与 tamper 拒绝 |
| UI | 手动读取、分区、分页、EOF/partial、断连 stale+append禁用、真实自身 bitmap 视觉证据 PASS |
| Store Oracle | schema ledger=6，integrity=ok、FK 无异常；读取前后 Journal **16→16**，所有绑定/计数逐项不变 |
| 零能力副作用 | 仅预置 4 completed Runs、3 ProviderSessions；approvals/grants/browser_sessions/browser_profiles/computer_sessions/credentials 均 0；没有 Provider/model/工具执行 |
| 原生来源 Oracle | 原有 JSONL/SQLite 文件 SHA 全部不变，没有新增 source 文件 |
| 清理 | 隔离 launchd bootout、PID 24044 退出；临时源码、二进制、数据库/socket 目录已移除 |
| 生产保护 | App/Daemon/Probe/LaunchAgent SHA 与本轮 baseline 相同；保留 8ea14cf candidate 的已记录文件匹配原 manifest |

签名 driver 编译实际产品 controller/IPC，Apple Development + secure timestamp、精确 App/Daemon identifiers、Team `HXAV5ALQQG` strict requirement 通过。daemon 由独立 launchd job 启动，HOME 与三种 native source roots 均隔离，Tunnel 显式 false；不是生产 App 启动或发行候选。图片仅自身 NSView bitmap，不是屏幕采集，不需要 TCC。

失败/修正记录保留：首次 Go 新测试把 typed nil `*hostipc.Error` 装进 error interface 导致 `<nil>` 被判非空，修正测试闭包返回类型；首次 continuation 夹具未设 CanResume，补齐真实绑定能力后重播夹具成功，未放宽生产约束。首次 Oracle 错将 startup 前15条 Journal 与读取后16条比较；新增唯一事件已核对为既有 startup `computer.state.recovered`，改在启动后建立读取基线，真实读窗口 **16→16**。不把这些失败隐藏为初次即 PASS。

主要证据：`signed-ui-smoke.json`、`actual-history-*-first.json`/`*-assembled.json`、`native-history-*-rows-composited.png`、`readonly-oracle.json`、`native-content-check.json`、`schema-validation.json`、`independent-review.md`、完整回归/签名日志、`cleanup.json`、生产/candidate保护摘要、`evidence-sha256.json`。

## Roadmap 与下一项裁决

本轮关闭可信原生历史 **source + isolated engineering** 项，不将部分投影改称无损完整历史、不宣称生产已安装。现有历史数据合同不被第二套 transcript/聊天模型替代。

复核下一项后，没有选择将 DRAFT 或外部门槛当作既定实现批准：

- P20/browser_executor 仍是 Roadmap DRAFT；[原提案](../reviews/2026-10-05-fast-execution-architecture.md) 顶部明确 architecture-only/no implementation，且真实资格验收涉及 Browser/provider/model，不在本轮安全只读范围。
- Phase 2 仍受真实宿主/media gate 约束；C-widget 不解冻、不重复实验。
- Linux required-check enforcement 需要 push/远程设置；Darwin ACL API 替换仍须保留既有无 cgo/ACL fail-closed 合同，不以 suppress 或宽松替代绕过门槛。
- Phase 4/5 的 Run tree/编排/云端接力尚无本轮已审核详细合同，不借自主执行扩大范围。

因此结束本项工程交付，不制造生产审批或真人测试等待点。下一次受控生产候选/部署、真实 ChatGPT 与真实人类授权仍遵守原批准边界。本轮不 push，不执行 D 扩大清理。

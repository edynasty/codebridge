# P20 无凭证 operator activation：下一次精确资格合同（2026-10-17）

## 1. 裁决与授权边界

**文档状态：独立架构/安全复审无阻断发现，READY作为未来精确批准合同；不是READY_TO_ENABLE。生产角色启用BLOCKED（尚无该操作的明确授权，且逐authority退休门必须先闭合）。** 本文以源码/既有证据形成，不执行build/test/Browser/Provider、不读取秘密或操作权限；实际disabled代码发布另由生产证据记录。

最新精确代码更新已经另获批准并完成：`09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`，manifest SHA-256 `e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9`；[生产执行与Oracle](evidence/phase3-p20-production-integration-20261017.md)记录原B不变且role仍disabled。该发布授权不扩展为enablement授权。旧文档中的“部署未授权”保留为当时事实。

代码更新继续遵守[最终发布卡](evidence/phase3-p20-production-release-gate-20261017.md)：原 B 不变、role disabled，原 B SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`。本文件不修改该卡或候选，不把之后的本地源码/资格 harness 放入已签名候选。

唯一拟议的下一操作是：**先完成零推理隔离的配置/权限退休合同审查；随后只有另行精确批准才能在生产做一次无凭证、单任务、受控站点 activation。** 两个步骤不合并执行。本轮不提出追加模型额度、Phase C 重跑、D-b 比较、价格/admin 查询或新通用撤销器。

## 2. 实际绑定清单（不是待执行命令）

| 项 | 代码事实与下一操作约束 |
|---|---|
| enabled 开关 | `internal/daemon/config.go:264–280`：**提供 `-agent-browser-shim` 就设置 Enabled=true**；不是只登记路径，没有单独的 `-agent-browser-enabled` flag。保持 off 必须不加入此参数。读取状态不执行 Provider。 |
| shim | 未来仅采用已校验签名、物理外部 Daemon 的绝对路径 `~/Library/Application Support/CodeBridge/bin/codebridged`（执行时展开为绝对路径）；flags 检查 absolute/regular/executable，不能把该检查误称签名验证。另以 release manifest/签名证明物理件与 payload 相同。 |
| binding | 明确 `-agent-browser-provider omp -agent-browser-model local/deepseek-v4.1-flash -agent-browser-thinking medium`。不换 OpenCode、不以源码默认值选生产模型；请求中的 provider/model/thinking/autonomy 必须为空或精确相等，autonomy 为 `browser-only`。 |
| limits | 明确 `-agent-browser-max-task-bytes 4096 -agent-browser-max-wall-seconds 120`；任务非空、请求 timeout 1..120，可缩短不可加长。Go 内部零值经 effective() 归一为 4096/120，**0 不是禁用或无限**。准入 deadline 含排队，并取 pinned grant expiry 的更早值；cleanup 可超过 deadline。没有 token/cost/tree-budget 硬上限。 |
| OMP/native | `internal/agentprovider/omp_browser.go:44–89`：`@oh-my-pi/pi-coding-agent` **18.10.0**；检查 sdk/model-registry/mcp-client/rpc-mode 文件存在；对 sdk、tools/index、session-tools、pi-agent-core agent-loop 做源码 SHA pins。Bun 必须可用；不能仅凭 CLI version 通过。 |
| 四个安全源码 pins | `src/sdk.ts=3f3a0575b0aa0e12d83fa0b6d0fe831ff919c6b3a0739ca80b10a273074d569d`；`src/tools/index.ts=e780d857623ac151af25794a468def855d15479cae9886e4610bc1a15cf85ddd`；`src/session/session-tools.ts=f4e7696489cb7993c611d693719ca419c7287a997063fcb9f62b74eb95ba9db2`；`../pi-agent-core/src/agent-loop.ts=d915b5de80fe4e2f0e025142b9b236be2d4f10ad9089d85dd470c97ee776d5ef`。漂移 STOP，不现场升级或改 pins。 |
| native 配置/transport | `omp_browser.go:155–176`：未指定 StateDir 时选操作员 `~/.omp/agent`，空 HOME 不会收回这项显式读取。既有批准 catalog selector 的 transport 为 `http://localhost:8080/v1` / `openai-completions`；`local/` 不保证本地推理，物理上游 UNKNOWN。未来授权须明确是否允许此既有绑定和页面数据离机；本轮不读 catalog/credential 正文、不探活、不复制凭证。 |
| thinking / fallback | OMP 支持 off/minimal/low/medium/high/xhigh/max，目标固定 medium；既有资格使用显式 thinking ladder/default medium，不能借 SDK medium→low 归一化接受漂移。没有自动 provider/model fallback；缺失/身份不符/pins 漂移 fail closed。mock_keychain 也不是生产解锁 fallback。 |
| Browser flags | `-browser-binary`、`-browser-team-id`、`-browser-identifier`、`-browser-product`、`-browser-min-build`、`-browser-max-build`、`-browser-protocol`、`-browser-oscrypt-mode` 是现有配置面。默认 Team `HXAV5ALQQG`、Identifier `com.codebridge.chromium`、Chrome **154.0.8037.92**（min=max）、CDP **1.3**、`login_keychain`；不是日常 Chrome。执行件/hash/CDHash/Renderer 身份须与既有资格制品匹配，不能仅凭版本字符串认领。 |
| 无凭证含义 | 新 ephemeral、未登录、无历史 cookies/storage、`credential_ids=[]`；不使用已有 named profile、不 Open Login、不 vault/secure_fill。`credential_ids=[]` 本身不能证明未登录。默认 login_keychain 仍可能涉及浏览器 OSCrypt；不承诺零 Keychain API，更不承诺可绕过 P26 prompt 门。 |

源码基础：`browserdelegate.go:27–64,88–162`、`config.go:214–229,264–288`；历史模型/浏览器实证：[DeepSeek 资格](evidence/phase3-p20-deepseek-native-20261017.md)。当前累计 **30/30** 已用满；所有已通过运行只复用，不进行一次“免费探测”式推理。

## 3. 合法权限和效果门

1. 使用现有 caller-owned open Session / Project / BrowserSession，单一新 ephemeral profile、单 canonical BrowserSite。BrowserSite 是 scheme + pinned PSL host group + effective port，**不是单 hostname 的 exact HTTPS origin，也不是网络 sandbox**。明确记录实际 selector 广度和 fixture 的非敏感数据。
2. operator binding 只选执行合同，不授予权限。`agent_start` 仍需 role-aware **v2 `agent.start`** 授权；旧 role-less v1/wildcard allow 不能授权该角色，旧/global deny 仍优先。最窄选择是这一个请求的 approval-bound **Once agent.start**；拒绝自动重试，真人决定后由原调用者明确重提，原幂等键不得改变任务/绑定/期限。
3. 另需 exact `(profile, BrowserSite)` 的 **非 Once、非 Run-bound `browser.browse` Grant**。最小合法选择是现有审批服务产生的 session grant；`approvalservice.go:389–393` 对 session 给一小时 expiry。`browserdelegate.go:137–160` 明确拒绝 Once/wildcard/无关 Run grant 继承。普通 browser_start 的 Once 成功不等于可委派。不能用测试 PutGrant/SQL/PolicyAllow 在生产补权限。
4. `local_ui` 必须经 live signed App 合法管理/真人动作；remote_human 只可 once/session，且永不可 secret.read/cloud.upload。后端合法 scope 不保证当前 UI 提供 session 按钮：若实际已支持的真人操作面只能 Once，**STOP，不能伪装真人决定或临时扩 UI**。本合同不要求为资格建立 project/always grant 或 Policy rule。
5. pin 后的 GrantID/scope/expiry、Session-open、Project/profile/BrowserSession/site、Run running、deadline、cancel 和 Policy deny 在启动/导航/callback/最终效果边界持续复核；同 selector regrant 不复活旧 Run。六工具仅 `browser_observe/act/navigate/status/stop/auth_required`，没有 browser_start、shell、Files、Computer 或 child agent_start；新鲜 native ProviderSession，不 resume。
6. observe/ref/文档代际/role/name/可见可用/精确目标及 origin 仍逐 action 复核，首个 mismatch/导航/dialog/popup/origin 变化停止后缀。禁止以批量“已接收”推断所有动作成功，禁止重放不确定 submit。授权站点仍可能诱导错误意图；同 UID Provider 不是 OS sandbox。

## 4. 单次 operation / STOP / recovery 矩阵

以下顺序是完整事务边界；生产列全部为**未来批准后**，本轮不执行。任何阶段 authority 不可归属或恢复路径未知都不得跳步。

| 阶段/一次操作 | 必备证据和 STOP | 原有合法停止/恢复路径 |
|---|---|---|
| Q0 零推理合同冻结 | 复用 A+B、C、D-a、精确 release/签名证据；确认 artifact 与 source 边界。缺 manifest/绑定/Browser 身份、把 metadata 当 runtime-qualified、需要新模型请求则 STOP。 | 不改 B、不启动生产；`model_policy_status` 的 qualification 固定 unknown 不是失败探测，也不是准入许可。 |
| Q1 隔离零推理 readiness | 若后续由主代理安排，只用单独私有 store/data/IPC、无 Tunnel/共享 data/named profile/真实 SecretStore；受控 Provider，不接真实 endpoint；合成 authority 明标非真人。复用既有签名 IPC 拒绝/取消/撤销证据，不重复整套 Phase C/D-b。新进程使用 allowlisted `env -i`，只输出 metadata，绝不 raw launchctl/env。 | 原归属生命周期 cleanup；保留隔离 receipt。任何测试 seam 或新二进制另立本地资格制品，不替换09c39ea，也不声称其结果已在09c39ea实跑。 |
| P0 未来生产 admission 冻结/配置前检查 | 先由所有者记录已部署精确版本、即时无 active work/未知 writer、配置/签名、独立宿主通道。列出全部相关 Grant/Policy/Pending，逐项映射下表退休通路。无法冻结入口、存在未知/不退休 authority、P26 所需 build/prompt 资格无适用证据则 STOP。 | 保持 off，无新审批。不能借现有 disabled 发布授权改 B 或重启以 enable。 |
| P1 未来一次配置 activation | 另批精确 B diff/hash、上述 shim/provider/model/thinking/limits/Browser pins 和短时 App/Daemon/Tunnel维护影响。先形成一致恢复材料，按最终发布卡做排他切换；该卡的“B不变”不覆盖新配置批准。 | 配置启用异常且尚无 authority：恢复本次批准前的 off B，遵守三态/单主/数据合同。startup pending/approval-bound Once及内存token失效须明确接受，Files不恢复。 |
| P2 未来一组最窄真人 authority | 一次 session browse + 一次 role v2 agent.start Once；记录 GrantID/ApprovalID/scope/expiry/selector/渠道/Journal。**browse授予到 durable pin 之前存在未pin窗口**；启动失败或取消审批不可假称其已被 revoke。 | 未pin browse 无本API立即撤销路径；只有在事先明确批准有限 expiry、冻结一切再准入并等待 expiry 的方案时才可继续恢复。若要求立即 durable revoke，则本阶段 BLOCKED，须先另评审 exact management 最小补丁，不启动探针 Run 来“取得pin”。 |
| P3 未来至多一个有界 Run | 新 idempotency key；单任务、受控未登录站点、无业务外部效果。记录 descriptor pin/期限及 Inspector、terminal/cleanup 字段；任务/数据/transport/额度必须在未来批准内明确。现30/30不允许现在执行。 | 真人签名 `run_cancel {run_id}`，不是 OS signal；停止新 dispatch、drain Provider/callback/root。cleanup unknown 时保持关闭、保留证据，不换旧二进制。 |
| P4 正常/失败精确退休 | 先查看 `run_inspect.delegated_authority` 与完整影响集合，truncated/stale/unknown 则 STOP。Run已 terminal 仍不等于 grant 已终止。 | 对已pin browse 使用签名 `browser_delegate_revoke {run_id,grant_id}`；事务 revoke+Journal+全部受影响 nonterminal Run cancel（含queued），随后 drain。核对 revoked/affected IDs/cleanup_complete，不扩大撤销范围。终态 Run 的 descriptor仍可用于核验pin，非仅活跃lease。 |
| P5 收尾/必要回退 | 无 active Run/lease/callback/owned Provider，authority 已durable终止或预批 bounded expiry 已证实到期；通过原 Browser owner路径 stop，确认 ephemeral 清理。Browser不因Run完成自动销毁。 | 先恢复 role off 配置并确认，再考虑最终发布卡的4f0a6c6二进制回退；新旧均off、当前schema6/Journal不回卷。不能恢复旧DB、SQL墓碑、重启旧Native Files、杀无关进程/改Docker/共享凭证。外部页面效果不可由回退补偿。 |

### Authority 类型的退休精度（不能泛称“都有 revoke”）

| authority | 当前可用终止 | 不支持/停止条件 |
|---|---|---|
| role v2 agent.start approval-bound Once | 原 `approval_revoke` 精确 ApprovalID/GrantID，或既有合法准入原子consume；查看 durable audit。 | cancel不终止未使用grant；不实际执行来凑consume。没有approval绑定的Once不冒用此API。 |
| 已pin非Once browser.browse | `browser_delegate_revoke`，服务端对 descriptor/GrantID/verb/selector/scope/Session/Project复核；签名同用户 unified daemon operator。 | 无 pin、不匹配、不知道影响集合则拒绝；不能凭已知GrantID任意撤销。 |
| **未pin非Once browse**（包括授予后首Run失败） | 没有已定义通用立即撤销API。现有审批session grant有有限expiry，可作为**事先批准**的冻结准入+等待到期方案。 | expiry不是写入revoked_at/人工撤销；不得伪造durable revoke。无到期/project/always且无合法管理面时恢复门BLOCKED，保持off，不切旧。 |
| secret.read，含被pin非Once | 本无凭证范围禁止创建/采用。approval-bound Once只按其原窄API；credential delete不是通用grant revoke。 | delegate revoke刻意拒绝secret.read；不靠删vault/修改revision代替退休authority，更不触真实Keychain。 |
| Policy rule / 非Once agent.start / 其他未pinGrant | 本操作不创建或采用；存在时逐条确认其已有获授权管理面或有限expiry。 | 没有证据支持通用Policy rule或任意grant revoker；不能按SQL/测试Store API修改。未定义退休通路即BLOCKED。 |

签名控制依据：`runtimecommand.go:67–92`、`runtimedelegation.go:15–55,58–83,111–183`；服务端 store 精确限制见 `internal/runtime/delegation.go:477–547`。App模式隐藏按钮不是服务端隔离：Runtime Only仍需live signed peer/RoleApp/CapRuntime/同UID/正确daemon-store；RoleHarness、bearer或任意caller_class不可替代。

## 5. P26/P27 和证据复用边界

[P20批准架构](reviews/2026-10-16-p20-architecture-decision.md)保留单角色、有限期限、pin且不复活、签名取消/撤销。C三个真实DeepSeek→Chromium→POST/DOM Run及A+B签名操作面已有证据；本合同不重做模型/Renderer/SIGKILL/D-a，不把 cold/warm 描述性测量说成 D-b WITH/WITHOUT 或性能承诺。

P26 TCC/Local Network/prompt classification仍独立 OPEN；实际是否覆盖拟采用的无登录build/进程身份必须在 activation 前据证据判断，不能因为无vault而自动PASS。遇系统prompt拒绝继续，不点击授权、不切mock、不改ACL/TCC。不要把其OPEN自动升级成默认disabled代码部署的阻断。

[P27发布裁决](p27-release-readiness-20261017.md)与[Q0–Q7计划](p27-keychain-qualification-plan-20261017.md)要求Developer ID、实际外部Daemon/LaunchAgent、隔离item及restart证明。Apple Development候选、memorySecretStore/D-a、空credential IDs或新本地harness都不关闭该门；本合同完全排除named/login/secure_fill。P27 harness由其他工作所有者维护，本文件不改其源码。

C-widget、真人观察、OS Banner、远程CI、D-b、账户事件分别保留现有状态；无凭据activation不冒称它们解决，也不无因要求重做。凭证事件的既有使用批准不代表已轮换；本轮不再次读取/探活/输出或自动处置共享服务账户。

## 6. 审查通过条件与未来最窄批准

READY_FOR_REVIEW指本文已给出实际 flags/pins/效果门与含未pin失败窗口的退出矩阵；**不是READY_TO_ENABLE**。未来一次生产批准必须精确包含：已部署09c39ea与manifest、唯一配置diff及Browser制品身份、单一Session/Project/新ephemeral/site、scope及真人操作面、未pin失败窗口的有限expiry/冻结方案或已有合法立即退休面、单任务/墙钟及独立模型请求上限、所采用transport及非敏感数据离机、维护中断/startup失效影响、独立恢复通道，以及仅本次authority的退休和off配置恢复。未覆盖任一项则保持BLOCKED，不发额外执行请求补证。

源码审查**未确认直接activation产品bug**。已确认的风险是现有管理API的刻意边界：授予非Once browse但未形成durable pin时，delegate revoke不可用；这是必须在方案中处理的恢复缺口，不能写成现成通用能力。若所有者要求任何失败点都立即人工durable revoke，针对性最小后续提案仅应评审“签名同用户、exact browser.browse GrantID、原Session/Project/selector/scope复核、原Store/Journal事务和admission序列化”的受限未pin撤销路径及调用面；不放开secret.read/Policy rules、不改approval_revoke语义。**本轮不实施该产品变更，不更换已授权候选。**

本文未执行任何验证或生产观测；主代理如安排后续检查，仅检查新增文档链接/事实一致性及最终本地变更整合，不因本合同重放已有资格运行。

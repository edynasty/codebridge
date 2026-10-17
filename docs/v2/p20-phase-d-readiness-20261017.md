# P20-R Phase D：实施就绪评估与授权分轨（2026-10-17）

状态：**C+D隔离本地工程已授权；C PARTIAL，指定DeepSeek资格因受影响凭证不能复用而BLOCKED；D-a synthetic-memory PASS；D-b真实样本0；D-c生产未授权。** 固定 `omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions / medium`，fallback disabled。最新用户纠偏保留最多30次串行请求，上游、单价、倍率只作参考UNKNOWN，不再要求admin/DB或美元费用硬门。当前local key绑定已有暴露、未轮换/完整隔离，按同一指令安全条款停止复用；未做新的凭证探活/推理。最新事实见 [执行纠偏证据](evidence/phase3-p20-execution-correction-20261017.md)；旧价格门证据保留历史。真实Keychain/账号与生产启用仍未授权，ModelPolicy默认disabled，生产不变。

## 1. 裁决

D 不是一个必须整体开发的新子系统，而是三个分别授权的交付轨：凭证/登录资格、匹配性能比较、生产 enable。最小产品价值是先完成无凭证的真实原生 Provider→既有 RunManager→六工具 callback→真实 Chromium→独立 DOM/POST Oracle；不能用 mock Provider 或当前既有 C-core 验收替代。

继续复用单一 operator-owned ModelPolicy、Provider port、RunManager、Browser broker、Policy/Grant/Approval/Journal 和签名 Runtime Only。没有第二 executor、角色表、自动模型路由、TaskGraph 或预算继承的需求证据。

C-widget 是独立宿主问题，不是通过扩大 app-only 可见性或启用 Browser 凭证来解决，也不作为 D 安全门的替代项。

## 2. 已有合同与最小增量

| 领域 | 已有能力 | D 的范围/停止条件 |
|---|---|---|
| ModelPolicy | 精确 provider/model/thinking，operator ownership，默认 disabled，binding revision | 只使用明确批准的配置；`qualification=unknown` 不冒充真实资格记录，不自动探测或路由 |
| 授权 | admission pin 原 GrantID/scope/expiry、Session-open、live effect check、revoke→regrant 不可复活 | 凭证仍逐 ID/origin/revision 绑定，不能从 browse、Files 或 remote_human 推导 secret.read |
| 执行与控制 | 既有 RunManager、队列期限、Cancel/exact-grant Revoke、签名 App IPC | 不另建执行循环；受保护 callback、取消与 revoke 并发仍按现有事务/operation lane 线性化 |
| 浏览器 | 专用 build、fresh ephemeral、OSCrypt/profile identity、Broker/CDP、六工具 | 不使用日常浏览器/用户 profile；凭证轨另建获准 profile identity，不原地切换加密模式 |
| 可观察性 | Run/Journal/Inspector/完成通知/原生历史 | 配置、受控 Provider、真实 SDK、真实模型、真实 Chromium、签名客户端、生产分别落证；未知字段保持 unknown/null |
| 清理与恢复 | Provider PID/start/group disposal、Run interrupted、不重放效果、Browser/profile recovery | callback 的归属与自动 crash cleanup 需产品级物理中断证据；fixture RemoveAll 不合格 |

`Run.Root` 对 browser-only 必须为空，不能存 callback 路径；`artifacts` 的既有 enum 不能伪装为 callback 记录。callback 私有文件系统 namespace/manifest 是可行的既有持久化面，不要求 schema7。不得把“一定需要新表”当成架构前提。

## 3. C→D 门禁

以下门禁按真实 completion 证据更新，不由 Todo 数量推导：

1. 精确DeepSeek/medium/fallback-disabled与合成内容必须绑定。模型发现采用标准 `/v1/models`；请求和响应身份必须可验证。物理上游/价格/倍率缺失记UNKNOWN，不能阻塞核心资格或转为admin/DB调查。真实资格当前0次是独立的credential安全停止：local绑定出现在工具记录且无轮换证据，不得复用。已有模拟HTTP/固定原生SDK回归仅为基础设施合同；历史StepFun不作替代PASS。
2. callback 自动异常恢复已在独立真实 Daemon/SIGKILL 下验证；活跃资源不被删除，未知/替换资源不被采纳；不遗留测试 live Grant、active Run 或可调用 callback。可归属的崩溃 workspace 应自动清理；无法归属的文件证据必须保留并明确报告，不能冒充活跃服务或“已清零”。
3. 专用 Chromium 两种 Renderer 路径实际执行被观察；静态签名仅证明静态身份，不替代运行证据。
4. 复用 A+B/C 已通过的真实 native SDK pins、模型/工具/reasoning/usage wire guards、authority_descriptor 512-byte stored / 4096-byte logical 边界、事务/并发和普通 Agent 回归；只对实际变更重跑相关及最终集成 gate，不制造新 D 工作项。
5. 网络与 Keychain 的证据边界明确。显式 mock-keychain 参数不是零 API 调用 trace；deny-only proxy/resolver 不是 OS-wide 零出站证明。不将缺少 trace 虚构为违反权限，也不将它标记为已验证保证。
6. 无凭证 qualification 不要求实际凭证读取，但也不能豁免未来凭证轨的真实系统权限和安全签名门。

最多30次真实推理限制继续有效；按每个串行sample最多5次实际fetch的保守预约，最多6次sample启动，包括失败样本，不回收不确定请求。fetch边界拒绝第6次并拒绝redirect；503/网络失败中止owned signal，阻止固定SDK内部重试。输出1…2048 tokens，medium wire漂移直接拒绝。无跨进程美元引擎、无精确费用前置门；当前累计真实请求仍0。恢复真实资格唯一前置是干净的已授权测试凭证，不是追加额度或上游价格导出。

## 4. D-a：可选凭证与登录资格

### 最小范围

本轮已获准并完成 synthetic-memory identity/credential、controlled Provider 与真实签名 Chromium 的隔离资格验收，结果 PASS；现有产品合同足够，无需另建子系统。该结果不是 `login_keychain`、真实 Keychain、真实账号登录或 P27 release 资格。真实系统凭证范围仍须独立授权：全新 ephemeral、`login_keychain` profile identity，精确 origin、至多四个 credential IDs、Session/Project 和操作范围；期限约束属于 Grant/authority/Run deadline，不新增 profile 到期功能。不从旧生产会话、日常 Chrome 或旧 Files grant 推导权限；named identity/既有 cookies/vault 不默认授权。

- 保持 `secret.read` 只能走原 local_ui Gate；remote_human 不能批准 secret.read，模型不获得凭证正文。
- secure_fill 仍在最终效果边界复核 pinned grant、revision/origin、Policy 和 Session；撤销后旧 Run 不可用等价新 grant 复活。
- mock_keychain→login_keychain 是 profile identity 变化，需要新的 profile 与资格，不能在现有 profile 原地切旗标。
- credential ingress 仍限真实签名本机 IPC，不能加 MCP/model secret 创建路径。
- 不在模型等待真人期间后台循环推理；auth_required 是有界结果与明确状态，不承诺自动重放先前动作。

### 证据要求

独立 controlled-site Oracle 只记录 fixture credential 是否提交/校验成功，不持久化正文；同时验证 wrong origin、wrong revision、跨 Session、revoke→regrant、callback/撤销并发、实际取消/期限、profile/子进程清理。任何未知权限状态 fail closed，不能为“消耗授权”执行无关真实能力。

签名合同必须按门禁具体分轨：

- 当前正式本机生产升级合同接受 **Apple Development / Team HXAV5ALQQG / Hardened Runtime / secure timestamp / Apple anchor+Identifier**；不能无依据新增 notarization 前提。
- [Roadmap](roadmap.md) 的 P27 **Keychain release gate**另明确要求 Developer ID Application 构建并安装当前 Slice4 Daemon；Apple Development 不构成该项证明。
- 两者不是同一门。若 D-a 要关闭 P27 gate，需要该精确身份与系统实测的单独授权；不能借本机通用签名 PASS 代替。

本轮实际运行的只是上述 synthetic-memory 隔离轨；未读取真实 Keychain、未登录真实账号，未关闭 P27 Keychain release gate。无需再次申请已获准的本地 D 工程授权。

## 5. D-b：性能资格，不先做性能重构

只有真实无凭证闭环通过后才安排 matched benchmark。固定相同 task/site/data/model/thinking、签名 Browser build、网络条件、超时/预算和完成 Oracle；WITH/WITHOUT 的差异只允许是 delegation 调用路径。

记录总时长、Provider首/末事件、callbacks、失败、排队与真人等待；字段不可观测则 null。至少区分启动、模型推理、Browser动作和清理。历史 115/46 调用数以及受控 fixture 运行秒数不是速度提升证明。失败样本保留，不通过重试筛选好结果。

D-b **BLOCKED / 0 genuine samples**，独立阻塞为同一测试凭证安全状态，非价格UNKNOWN。既有 `benchmarkDirect` 是scripted caller、`model_invoked=false`，不能当同模型WITHOUT臂；也不能用host-full Agent扩大工具面。最小可行测量先是同一真实native链的冷/暖条件配对，不是委派vs无委派加速证明。现有native fixture仍为单次cold，尚无warm样本或比较数据；不添加第二executor或性能框架。

下一次协议：同一合成single-POST任务、精确DeepSeek/medium、相同Browser build/profile/network与授权；原生模型决定全部Browser动作。冷样本包括新Daemon/Provider/Browser启动，暖样本只能声明实际复用的Daemon/Browser缓存，不得resume browser-only ProviderSession；模型服务器缓存unknown。保存全部成功/失败，采集独立final DOM、单次POST、Run/Session/Journal/Inspector，及Provider decision/callback时长、启动/清理、可得usage。Provider间隔含准备/认证/排队/流，不称纯GPU时间；缺usage保留null，流式累计快照不重复相加，费用unknown也可完成资格。原始样本尚不存在，少量样本只作描述，不宣称加速/显著性。若后续真正比较WITH/WITHOUT，两臂都必须原生且权限等价，MCP-front-door与in-process只测入口开销。

## 6. D-c：生产 enable 与恢复

精确源码 commit→签名 manifest→App/Probe/Daemon hashes/CDHash/Team/timestamp→隔离证据齐备后，另行批准维护窗口。保留原 B.plist/schema6/Tunnel/共享身份、Runtime Only Computer 隔离、D-R 与 Files 未授权状态；不使用 Installer，不自动恢复内存 grants。

ModelPolicy 默认 disabled 直到 operator 精确绑定，不能由请求传入 model/thinking 或自动路由代替。

回滚前：禁止新 role admission；取消并 drain 所有 role Run、callback、Provider/Browser-owned processes，确认 pinned authority 不再可用；隔离证据后才切回旧二进制。若 process identity、grant 或 callback 退出不能确认，停止降级并 fail closed，不删数据制造“空闲”。旧二进制不得自动重放新 role 的 authority 或把未知 envelope 当作执行许可。

## 7. 独立复审与收口

只读独立审查确认应保持现有抽象与信任边界，并纠正了两项过度推断：callback 持久化不必要求 schema7；通用本机签名不必要求 Developer ID/notarization。Developer ID 要求仅保留在原 P27 Keychain release gate 的真实范围内。

callback 的未知/部分 metadata、锁冲突、路径替换和审计失败必须分别记录。保留资源不等于恢复权限；严格停止启动与保留但 degraded 的可用性选择应依据产品恢复实现及安全审查决定，不能为浅层 health PASS 吞掉错误。

本地C+D工程授权有效，价格门已由最新纠偏明确取消。D-a合成/真实Chromium PASS不扩大为Keychain/账号资格；C整体PARTIAL、指定DeepSeek与D-b因受影响local凭证而BLOCKED，真实推理/性能样本0。已实现并隔离验证计数、重试/redirect与medium/输出围栏、无内容计时和usage未知处理；不冒充真实端到端。D-c另批、C-widget独立BLOCKED；生产不变。当前安全停止和执行证据见 [执行纠偏](evidence/phase3-p20-execution-correction-20261017.md)，旧证据按历史保留。

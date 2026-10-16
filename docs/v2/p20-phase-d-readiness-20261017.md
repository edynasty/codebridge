# P20-R Phase D：实施就绪评估与授权分轨（2026-10-17）

状态：**C+D 隔离本地工程已授权；C PARTIAL，指定 DeepSeek 原生资格 BLOCKED；D-a synthetic-memory 资格 PASS；D-b BLOCKED；D-c 生产未授权。** 最新授权要求仅用 `omp / local/deepseek-v4.1-flash / http://localhost:8080/v1 / openai-completions`，thinking 显式 `medium`；30次/USD3已条件授权，物理路由与适用channel基础单价仍未核验，资格调用0次。以 [精确路由与安全事件证据](evidence/phase3-p20-deepseek-qualification-20261017.md)为当前状态；[较早C+D证据](evidence/phase3-p20-cd-autonomous-20261017.md)保留历史，不将StepFun当指定模型资格。真实Keychain/账号和生产启用仍未授权；不新增产品子系统，ModelPolicy默认disabled，生产不变。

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

1. 当前必须精确绑定 DeepSeek route、显式 medium 和合成内容。原生 SDK 解析和本地模拟HTTP reasoning-history合同已验证；key级alias/倍率1不能证明物理上游、模型映射或channel基础单价。admin只读接口401、无匹配DBX连接；因此真实资格0次，DOM/POST当前无样本。旧StepFun Run及独立DOM未观测的历史FAIL不追认，也不作为替代模型PASS。
2. callback 自动异常恢复已在独立真实 Daemon/SIGKILL 下验证；活跃资源不被删除，未知/替换资源不被采纳；不遗留测试 live Grant、active Run 或可调用 callback。可归属的崩溃 workspace 应自动清理；无法归属的文件证据必须保留并明确报告，不能冒充活跃服务或“已清零”。
3. 专用 Chromium 两种 Renderer 路径实际执行被观察；静态签名仅证明静态身份，不替代运行证据。
4. 复用 A+B/C 已通过的真实 native SDK pins、模型/工具/reasoning/usage wire guards、authority_descriptor 512-byte stored / 4096-byte logical 边界、事务/并发和普通 Agent 回归；只对实际变更重跑相关及最终集成 gate，不制造新 D 工作项。
5. 网络与 Keychain 的证据边界明确。显式 mock-keychain 参数不是零 API 调用 trace；deny-only proxy/resolver 不是 OS-wide 零出站证明。不将缺少 trace 虚构为违反权限，也不将它标记为已验证保证。
6. 无凭证 qualification 不要求实际凭证读取，但也不能豁免未来凭证轨的真实系统权限和安全签名门。

本轮最多30次/USD3的条件授权已经落实；不再要求用户重新选择模型或批准普通本地阶段。缺的是指定路由的可核验上游/模型映射/适用单价，不是扩大额度。持久ledger保持未armed/0次dispatch，不声称已建立在线跨进程费用硬限额。取得非秘密admin导出或受限只读入口后，先完成保守费用核验及累计dispatch约束，再运行原生final DOM/POST门。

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

D-b matched benchmark **BLOCKED / 0 samples**。30次/USD3已条件授权，但与C共用的物理路由/计费门未过，不能推理或报告加速。既有 `benchmarkDirect` 明确为 scripted caller、`model_invoked=false`，不能作为同模型WITHOUT臂；也不能改用危险的普通host-full Agent来凑基线。不添加第二executor或新的性能框架。

下一次可执行协议：固定相同合成single-POST任务、site/data、精确DeepSeek/medium、Browser build/profile/network/授权和Oracle；两臂都必须使用真实原生模型，仅委派路径不同。冷样本标记新Daemon/Provider/Browser启动；暖样本仅指已声明复用的Daemon/Browser缓存，不默认复用ProviderSession（browser-only禁止native resume），无法控制的模型服务器缓存状态记unknown。交替臂顺序并保存全部成功/失败样本，独立验证DOM及单次POST；记录总时长、可观测Provider首末事件、callback起止、启动/清理、tokens及按适用单价计算费用。字段未采集则null，少量样本只报告描述性波动，不制造显著性/生产SLA。

## 6. D-c：生产 enable 与恢复

精确源码 commit→签名 manifest→App/Probe/Daemon hashes/CDHash/Team/timestamp→隔离证据齐备后，另行批准维护窗口。保留原 B.plist/schema6/Tunnel/共享身份、Runtime Only Computer 隔离、D-R 与 Files 未授权状态；不使用 Installer，不自动恢复内存 grants。

ModelPolicy 默认 disabled 直到 operator 精确绑定，不能由请求传入 model/thinking 或自动路由代替。

回滚前：禁止新 role admission；取消并 drain 所有 role Run、callback、Provider/Browser-owned processes，确认 pinned authority 不再可用；隔离证据后才切回旧二进制。若 process identity、grant 或 callback 退出不能确认，停止降级并 fail closed，不删数据制造“空闲”。旧二进制不得自动重放新 role 的 authority 或把未知 envelope 当作执行许可。

## 7. 独立复审与收口

只读独立审查确认应保持现有抽象与信任边界，并纠正了两项过度推断：callback 持久化不必要求 schema7；通用本机签名不必要求 Developer ID/notarization。Developer ID 要求仅保留在原 P27 Keychain release gate 的真实范围内。

callback 的未知/部分 metadata、锁冲突、路径替换和审计失败必须分别记录。保留资源不等于恢复权限；严格停止启动与保留但 degraded 的可用性选择应依据产品恢复实现及安全审查决定，不能为浅层 health PASS 吞掉错误。

最新 C+D 本地授权已取代本文件先前的“D 仅设计、未授权”结论。D-a synthetic-memory/controlled Provider + 真实签名 Chromium PASS 不扩大为真实 Keychain/账号资格；C 整体仍 PARTIAL，最新强制模型 DeepSeek 资格为 BLOCKED / 0 次推理，不能用历史 StepFun 结果替代。D-b BLOCKED / 0 个匹配样本；30次/USD3条件额度不解决物理上游和适用单价未知。D-c 生产仍单独授权，C-widget 保持 BLOCKED。复用已完成的验收，不为已通过项制造重复任务；默认 operator ModelPolicy disabled，不改变生产。最新分层结果和未完成凭证处置见 [指定 DeepSeek 资格证据](evidence/phase3-p20-deepseek-qualification-20261017.md)，历史结果保留在 [C+D 自主证据](evidence/phase3-p20-cd-autonomous-20261017.md)。

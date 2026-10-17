# P27 身份与凭证：发布就绪裁决（2026-10-17）

## 1. 范围与结论

P27不是缺少一套vault或login executor：现有SecretStore、签名credential IPC、metadata lifecycle、Policy/Grant、secure_fill、Journal、namespace recovery均已实现。继续复用，不新增服务、MCP凭证写入入口、自动批准或Runtime Only凭证UI。

本轮独立复审找到一个可安全自主修复的实际工程缺口：已接受的1–3字节用户名/密码未进入known-secret exact-string过滤器。合成secure_fill真实Core/broker路径已复现5/5失败；最小修复登记所有非空值，并使用缓存、最长优先、单次匹配的strings.Replacer避免短值重复处理`[redacted]`导致膨胀或破坏。凭证字段准入规则未加人为最小长度，授权/Scope/SecretStore/Schema未变。

**该修复不关闭真实Keychain系统发布门。** 当前主机只观察到一个Apple Development代码签名身份，未发现Developer ID Application。现有Apple Development签名足以满足此前获准的单机本地App/Daemon更新合同，但不满足原P27明确的Developer ID/外部Daemon/LaunchAgent重启证明。不得擅自放宽，也不无依据新增所有本机发布都要notarization的条件。

## 2. 工程与系统资格矩阵

| 项目 | 已有实现/证据 | 本轮处理或剩余门 |
|---|---|---|
| 持久化 | schema5/6只存credential metadata，secret在既有平台backend/短期内存 | 不新增数据库；不读取真实secret |
| 凭证管理 | credential.create/update/delete/list，签名App live peer、同用户与credentials capability Gate | 实现存在；本轮不操作真实账户/Keychain |
| 精确授权 | exact HTTPS origin、credential revision、local_ui secret.read、admission与最终效果复核 | 既有负例/合成D-a证据复用，不从browse/Files推导secret.read |
| 反射过滤 | 输入值排除和已读known-secret过滤；授权origin能变换/泄露数据的限制已明确 | 短值漏登记已证实并修复；增加ASCII/UTF8、placeholder、重叠和缓存eviction回归 |
| 崩溃/安装隔离 | staged mutation fail closed、own namespace orphan清理、未知条目不adopt、正常启动不purge其他install | 复用现有；startup可能enumerate本install metadata，不宣称零Keychain API |
| macOS backend | UI-skip与process-wide no-user-interaction、install-id service namespace | 源码存在不等于真实ACL/no-prompt系统证明 |
| 实际Keychain发布门 | 原Roadmap要求Developer ID构建/安装当前外部Daemon，经LaunchAgent restart无prompt读/更新/删除隔离item | **OPEN：所需身份及单独实际Keychain/安装/重启授权缺失** |
| named profile/登录连续性 | P23/P24已有profile identity、OSCrypt与人工login手递 | P26 TCC/Local Network/prompt分类与实际release身份资格独立OPEN；不使用日常profile |
| D-a合成身份 | memorySecretStore、controlled Provider、真实Chromium既有PASS | 不是native真实账户/Keychain/P27资格；不重复 |

## 3. local_ui、remote_human与App模式

`local_ui`是经live peer校验的本机管理/真人决定渠道，不等同于某个App启动参数。`remote_human`仅允许once/session，不能授予secret.read；模型只能引用已授权credential ID/refs，不能创建secret、取得正文或自我授权。

正常App有Credentials Add/Delete菜单，Daemon也支持带revision的update；当前菜单没有完整update editor不是已证实的新release缺陷，不为此扩大本轮UI需求。

Runtime Only保留Approvals/Inspector/收件箱，刻意在Credentials/Computer菜单前分流。审批通过`host/runtime`客户端，vault通过单独`local_ui/credentials`客户端。**Runtime Only不是新的OS签名身份或服务端startup-mode沙箱**：服务端仍以live签名/role/capability/Policy判断，不能把UI隐藏当作独立安全边界。没有证据支持增加另一信任层或让模型取得app-only能力。

## 4. 最小系统资格计划（本轮不执行）

1. 所有者提供符合既有门的Developer ID Application证书和私钥，并另行批准该精确构建/安装、隔离Keychain item操作、外部Daemon/LaunchAgent restart；不得自动创建身份或读取已有secret。
2. 通过已有`build-app.sh`和经审核安装路径构建/安装当前Daemon，确认实际运行PID/external path/Team/Identifier/CDHash与manifest。历史Installer可能改写B/Tunnel，因此生产使用前必须单独审核该门与当前无Installer合同的精确实现，不为通过测试直接点击Install。
3. 只在新随机install namespace使用合成item，实际无prompt create/read/update/delete并跨LaunchAgent restart验证；同时保留wrong identity/namespace/refusal和cleanup证据。不能用ad-hoc helper、自编模拟ACL或Apple Development替代明确身份条件。
4. 项目没有新schema/Provider/executor需求；P26 browser identity/OSCrypt、真实账户、真实secret与产品部署分别落证，不用本轮候选PASS兜底。

具体Q0–Q7与独立系统缺口见[资格实施计划](p27-keychain-qualification-plan-20261017.md)。§10本地子集已完成memory race、真实双向signed credentials IPC、Daemon实例/DB reopen、orphan/isolation/cleanup、错误签名身份和路径负例；新测试所在整个daemon包非缓存race PASS。详见[本地实测](evidence/phase3-p27-local-harness-20261017.md)。没有产品secret-read API；真实Developer ID/installed externalDaemon/Installer/process-restart链仍OPEN。新资格制品单独绑定source摘要/签名，绝不替换已批准09c39ea。

这些是外部身份/授权与真实系统证明，不是需要继续编写重复vault的工程任务。对无凭证ephemeral P20候选采用独立分轨；不因P27未通过就阻塞disabled代码更新准备，也不把候选默认disabled安装当作已启用带凭证Browser。

## 5. 独立风险

历史凭证事件继续potential compromise/OPEN，已有隔离模型绑定使用批准不证明轮换或外部接收已排除。另本轮`launchctl print`自己隔离job时，默认输出意外包含宿主继承的`MCP_JENKINS_API_TOKEN`字段值：未主动查询该值、未再次输出/哈希/探活/使用；原工具响应是否越过外部模型边界未捕获，不能宣称安全。后续所有隔离job通过`env -i`限制子进程环境，不再输出完整launchd状态。生产共享服务未改，所有者若确认有效应通过可信账户流程处置；本轮不能自动轮换造成共享服务中断。

该事件与代码中的known-secret exact reflection是不同问题，不能用修复redactor或秘密扫描未命中来关闭账户风险。

后续诊断已采用[metadata-only工具与白名单输出合同](safe-diagnostics.md)，[事件整改证据](evidence/phase3-jenkins-diagnostic-containment-20261017.md)区分已实施复发防护与仍OPEN的账户处置。未重新读取值、验证有效性或Jenkins探活；原共享服务保持。

## 6. 当前可交付边界

精确09c39ea已获单独批准并完成[默认disabled生产代码更新](evidence/phase3-p20-production-integration-20261017.md)，schema6、原B/Tunnel/共享配置/Docker保持，Files两类false。后续P27本地memory/signed IPC工程不改此生产制品，不执行真实Keychain、角色启用或push。C-widget独立BLOCKED，D-b优化PARTIAL不构成此次代码发布依赖。

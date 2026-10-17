# P20 集成发布准备与 P27 缺口验收（2026-10-17）

## 1. 最终裁决

**本地集成候选 PASS，可提交默认 disabled 的受控代码更新评审；未部署、未启用生产 browser_executor。** 本轮发现并修复一个真实 P27 安全缺口，不重复已通过的真实 DeepSeek、Chromium、SIGKILL 或 Widget/basic-host 资格。无新增模型请求；既有30/30上限保持。

产品成熟度按范围区分：

| 范围 | 状态 | 证据与限制 |
|---|---|---|
| 当前 C-core / Runtime Only / Inspector / 原生历史 / 完成通知 | 已有工程及生产 PASS | 生产仍精确4f0a6c6，本轮未部署 |
| P20 A+B 与指定 DeepSeek 无凭证 C | 已有隔离工程 PASS | 复用[真实指定模型证据](phase3-p20-deepseek-native-20261017.md)，不重复推理 |
| P20 集成签名候选 | 本轮 PASS | exact09c39ea，默认disabled，同DB旧→新→旧与真实签名 IPC |
| D-a synthetic-memory credentials | 已有 PASS | 不能替代真实Keychain/账号/生产资格 |
| D-b | PARTIAL、独立优化 | 已有cold/warm/warm，非严格WITH/WITHOUT；没有强制发布依赖，不追加额度 |
| D-c | 未授权/未执行 | 默认disabled代码更新与实际role enable分别批准 |
| P27真实Keychain、P26系统门 | OPEN | 身份/系统证明缺失，非再造vault的理由 |
| C-widget | BLOCKED | 不冒充真实ChatGPT渲染通过；无新探针、连接或审批 |

## 2. 精确候选与构建

- 源码提交：`09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`。
- 目录：`desktop/macos/build/production-release-p20-09c39ea-20261017/`。
- `manifest.json` SHA-256：`e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9`。
- 精确 `git archive` 构建，不含五份无关工作树文档；后续文档提交不是产品源码身份。
- 既有 `build-app.sh`，Apple Development / Team `HXAV5ALQQG` / Hardened Runtime / secure timestamp。不是Developer ID或notarized分发资格。
- 实际嵌入Go版本 `go1.26.9`、`CGO_ENABLED=1`；App build-number和运行Daemon version均为完整源码SHA。不能用工作树外 ambient Go版本代替实际build-info。
- 严格 Apple anchor + exact Identifier + Team requirement 和 strict/deep 验证均通过，外部Daemon与bundle payload逐字节相同。

| 发行物 | SHA-256 | CDHash | secure timestamp（本机显示） |
|---|---|---|---|
| App executable | `bbfe123ac7a5283e3982331300c4a96bb35925fbc3482585d0b84c88b9fee76a` | `7aae9326fb15ef869fa0ba59821ae290872fe82f` | Oct17 11:09:02 |
| Probe | `1849ed07ccbb5c10afa8984a1e27674776f7d07bbb6e3956e629a54ee9be1f75` | `8357ec8b14e8d3895e5d1f97a26ada8dc2557f59` | Oct17 11:09:01 |
| 外部Daemon / payload | `3b905cb92e9bfa3550b532ebee3fd715ec89b33e05603a85e652d7a7a3b89499` | `a6cd6afad3177dd4e2dbef1aed6fb0e6fda440e2` | Oct17 11:09:01 |

App摘要指Mach-O executable；完整bundle逐文件摘要、Info.plist及CodeResources在manifest中。原 `1d693e5` 初始候选未部署，因真实产品redactor修复被本候选取代；旧manifest保持不可变，不将其测试摘要当新产品版本。

## 3. 本轮最小修复

### P27-F1：已接受短凭证反射未过滤

独立安全复审确认 `secretRedactor.register` 忽略长度小于4，而现有credential API接受任意非空值。合法secure_fill之后，页面原样反射1–3字节用户名/密码可能进入后续Browser observation。不是授权origin不能编码泄漏的泛化保证，而是现有known-secret exact-match合同的具体缺口。

- 先在真实Core/broker、memory SecretStore、合法credential update、原有local_ui授权路径复现：ASCII1/2/3、UTF8两/三字节共5/5失败。
- 修复登记所有非空已接受值，不强加新的密码长度要求。
- 缓存immutable、最长优先、单次匹配 `strings.Replacer`，仅登记/淘汰时重建；reader在原mutex下取得快照。
- 不连续ReplaceAll重新处理插入的 `[redacted]`，避免短字符导致placeholder损坏/扩张；重复值不淘汰，既有有界cache策略不变。
- 立即和后续observation准确为预期redacted表示，独立断言真实填写值与唯一Journal阶段；没有真实secret/账号/Keychain item操作。
- 不改Schema、SecretStore、origin/revision Gate、remote_human、local_ui、ModelPolicy或授权范围。

独立安全复审最终 **findings=[]**：发布/读取同步、最长优先、单pass、重复/淘汰均正确；该结论是源码复审，测试由主执行者实际运行。

### 签名及物理crash fixture 隔离

`mock_keychain`只约束Chromium，不自动替代Daemon SecretStore。相关signed/crash helper现明确注入memory backend，避免隔离测试启动时枚举操作者真实Keychain namespace。正常产品startup可能枚举自身namespace metadata；不得宣称零Keychain API或真实ACL资格。

签名AppKit fixture新增固定、不含内容的生命周期标记与新鲜控制回执核验。必须匹配Run、socket、action、exact GrantID及ack，exit0不再冒充真实控制完成。没有增加生产自动批准、等待时间兜底或绕过Core检查。

## 4. 实际验证与失败保留

| 验证 | 实际结果 | 边界 |
|---|---|---|
| 短凭证反射 failing-before | 5/5 FAIL | 合法合成credential update/secure_fill路径，不触及生产 |
| SecureFill / KnownSecret / PhaseDSynthetic / Credential focused | PASS，5.070s | 新反射、single-pass、overlap、empty、duplicate、eviction和既有权限回归 |
| 相关 race | PASS，49.412s | 本轮相关实现，无真实推理 |
| `make ci && make test-race` | PASS，240.23s | 最终源码，非缓存；fmt、全量Go tests、vet/build/plugin、全量race；daemon race186.340s |
| Swift package | 194 XCTest PASS | 初始精确archive实际执行；最终commit product Sources与Package.swift零差异，fixture单独签名重验；不是最后build重新执行194次 |
| 最终签名构建 | PASS，44.91s | secure timestamp，strict/deep，精确完整SHA；未重新签生产 |
| 实际签名AppKit controls + live Host IPC | PASS，1.77s | 临时持久化schema6 SQLite DB + memory SecretStore，受控Browser/Provider，NSButton Cancel/Revoke、wrong peer/diagnostics拒绝、独立Run/Grant/Journal/callback清理 |
| 实际旧→最终候选→旧、同schema6DB | PASS | 真实签名外部Daemon和App CLI，未restore DB，空authority/default-disabled范围 |
| MCP完整定义 | Remote32 / Local29 PASS | 最终候选与4f0a6c6完整definition相等，不是计数替代 |
| Widget v2/v3/v4 resource | PASS | URI原样、`text/html;profile=mcp-app`、HTML同SHA；不是ChatGPT宿主PASS |
| operator exact binding metadata | PASS（初始候选） | exact omp/DeepSeek/medium、物理shim、qualification unknown；相关配置代码与最终产品相同；未调用Provider |
| Runtime Only实例互斥 | 实际exit2拒绝重复实例 | 初始候选实际App，最终product Swift源码等价；未抢占生产App |

保留失败，不追认：

1. 最早用bundle内payload路径模拟外部安装时，签名App正确拒绝不满足物理外部Daemon合同；改用真实外部发行物路径，未修改产品验证。
2. 复用旧signed driver首次Cancel通过、Revoke child exit0但无fresh JSON receipt；父级保持FAIL。**具体早退原因UNKNOWN**，不将AppKit/async猜测定性为根因，不证明Core持久化缺陷。加入固定诊断和严格回执、fresh源码编译driver后，实际控制及独立Oracle通过；没有父级sleep/放宽断言。
3. 初次编译driver沿用传统Swift module目录失败；定位本机Xcode实际`.build/out/Products/Release`后修正构建参数。不是产品IPC协议问题。
4. 本地signature-parser初次将`CodeDirectory v=... flags=runtime`误当独立CodeDirectory键而断言失败，改正元数据解析后实际严格签名通过。没有更改签名安全门。
5. 受限证据secret-scan初次exit1，六处均为同一静态 `browser_auth_required` 工具description文本误报，逐行确认并以line hash记录；其余scan exit0。既有 `make secrets` 全237个提交扫描PASS（10.75MB）。不得用此扫描排除工具记录中的独立凭证事件。

## 5. 数据兼容、UI与安全范围

最终真实隔离链：外部旧Daemon PID17939 → 最终候选PID17952 → 旧Daemon恢复。每次只有一个自身job，前一个bootout并确认PID退出后才启动下一个；均 `tunnel=false`，Provider executable固定`/usr/bin/false`，不联系生产Tunnel或模型。

- 旧版写入Project/Session；前一候选和最终候选经真实签名runtime.command分别增加Session。最终旧版重新打开同一个DB后3条Session与Project保留，Journal12条，未换库/恢复snapshot。
- schema6、integrity=ok、FK0、Runs0、Grants0、Pending0。
- 新App真实live签名IPC health、model_policy_status成功；默认enabled=false，无额外权限。
- 回滚范围仅空authority/default-disabled。**不是活跃P20 authority恢复或撤销资格**。旧4f0a6c6的v1 selector/wildcard不能依赖新v2 deny；实际enable后降级须候选侧冻结、取消/drain、精确authority终止，Cancel != Revoke，新旧两边role都off。状态不明则fail closed，禁止切旧二进制或SQL墓碑。
- UI仍为既有Runtime Only，审批/Inspector/收件箱与delegated control复用；新产品Swift入口未改，不引入ComputerEngine、tap、Reporter、Installer。Runtime Only不是服务端模式沙箱或新签名身份；能力仍由live peer/role/capability/Policy判断。
- 本轮signed fixture证明的是隔离真实控件/IPC，不是生产真人授权或真实Browser/Provider，也不消耗真实授权。

## 6. P27系统缺口与独立风险

[P27裁决](../p27-release-readiness-20261017.md)证明已有vault、revision/origin Gate、secure_fill、Journal和签名credential通道，不需要再造凭证子系统。真实Keychain发布门仍要求Developer ID Application、精确外部Daemon/LaunchAgent restart和合成item真实静默读/改/删。当前只观察到Apple Development身份，且没有本轮实际Keychain item授权。因此该门 **OPEN**，不阻塞默认disabled无凭证候选准备，不授权named/login_keychain/真实账号上线。P26系统prompt/TCC/Local Network等外部门独立。

**本轮新增安全事件必须保留OPEN：**排查自身隔离launchd job时，一次完整`launchctl print`默认输出包含继承的`MCP_JENKINS_API_TOKEN`值。值已意外进入工具响应；未再次读取/输出/哈希/探活/使用。是否越过外部模型边界未捕获，不能宣称未泄露。相关job停止，后续全部子进程使用`env -i`，不再打印完整launchd环境。生产共享服务未修改，未自动轮换。若该凭证仍有效，需要所有者在可信账户流程中审查/轮换并评估共享服务引用；不是要求再做工程测试。

历史OMP凭证事件与该事件分开；使用models.yml的已有批准不证明历史风险已排除。redactor修复与secret-scan结果均不能关闭账户风险。

## 7. 生产只读状态与清理

最后只读health：Daemon `10019`，Tunnel `10022`，version `4f0a6c658b6e89520e0338026ec3acc9e3a413c0`，health=ok、schema6、activeRuns0、Pending0、Tunnel running/restarts0、安全TCC。原Daemon SHA-256 `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c`；B SHA-256 `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068` 与初始基线完全相同。原App实例10185未被替换或抢占。

只在本机受限目录保留脱敏记录、manifest、原始受控fixture日志与一致隔离DB backup；root0700。自身launchd jobs均bootout，process检查无候选/fixture残留，隔离DB lsof无持有者后删除自己创建的disposable root。没有公网入口，没有生产模型/审批/Browser/Computer/Agent执行，没有真实secret item操作、Docker变更、D-R操作、Files授权恢复或push。产品启动自身namespace metadata枚举的限制见上文，不以“未读取secret值”冒充零Keychain API trace。

## 8. 证据索引、独立复审与下一步

受限本地目录：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-release-readiness-20261017T105141/`

主要文件：`final-source.json`、`final-candidate-receipt.json`、`final-signed-artifact-identities.json`、`final-{old,new,rollback}-*.json`、`final-resources.json`、`final-isolated-upgrade-rollback.db`、`signed-controls-final-summary.json`、`signed-controls-diagnostic/`、`signed-controls-attempt1-failure.json`、`confidentiality-failing-before.json`、`evidence-secret-scan-disposition.json`、`unexpected-inherited-environment-incident.json`、`final-production-readonly.json`、`final-cleanup.json`。完整构建输出保存在工具artifact；摘要不冒充未保存的全量stdout。

独立兼容/回滚复审与独立P27安全复审均为源码只读；实际测试由主执行者运行。修复了短值过滤、fixture Keychain隔离、fresh receipt边界，并接受旧v1回滚guard；无剩余已确认产品代码阻断项。未获实测的系统身份/宿主/真人/远程CI/OS Banner保持OPEN。

[精确生产更新/恢复计划](../p20-integrated-release-plan-20261017.md)已准备。最小下一步是所有者审核并单独批准该manifest的默认disabled代码更新；role enable另行批准并保留用户真实Grant。需要真实Keychain时才处理Developer ID及隔离系统操作授权。无需先补D-b严格性能比较或再做C-widget探针。本轮无进一步可安全自主关闭的已批准工程缺口，不为凑测试扩大需求。

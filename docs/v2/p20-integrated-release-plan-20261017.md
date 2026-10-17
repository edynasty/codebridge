# P20 integrated candidate：受控发布与恢复合同（2026-10-17）

状态：**精确09c39ea生产代码更新已获独立批准并实测PASS；原B不变，browser_executor/operator继续disabled。** [实际生产执行与Oracle](evidence/phase3-p20-production-integration-20261017.md)记录30914/30930/31260、schema6与Journal保留。以下计划继承签名、互斥、Files、B/Tunnel及数据保护约束；旧`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`仅作为本次精确签名恢复基线。候选manifest不修改，后续本地harness不部署。

## 1. 唯一候选身份

- 源码：`09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`。
- 目录：`desktop/macos/build/production-release-p20-09c39ea-20261017/`。
- Manifest SHA-256：`e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9`。
- 精确签名 App、Probe、外部Daemon与bundle内payload；外部Daemon必须与payload完全相同。Apple Development、Team `HXAV5ALQQG`、Hardened Runtime、secure timestamp、Apple anchor+exact Identifier strict/deep。这不是Developer ID/notarized发行，也不关闭P27门。
- 构建来自 `git archive` 的精确提交，不含五份无关工作树文档。初始 `1d693e5` 候选已被本候选取代，原manifest保留不可变；P27短值反射过滤是实际产品修复，因此重新构建/签名，并重新完成实际二进制同DB升级/回滚。fixture隔离和签名控制回执同步收紧。
- P20 A+B和真实指定DeepSeek C已通过；D-b独立优化PARTIAL，不是本次默认disabled安装的安全发布依赖。C-widget仍BLOCKED；Widget v4及v2/v3只读兼容字节与当前生产一致。

## 2. 产品发布与能力启用分离

候选可以准备一次**保持原B配置、role disabled**的代码更新；这不会自动使生产browser_executor可执行。实际启用需要另一个明确operator配置批准，不把候选通过或ModelPolicy资格状态`unknown`当作执行授权。

原B SHA-256必须保持：`f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`。原Tunnel ID、共享凭证/YAML引用、代理、数据目录、Host IPC、launchd label/override三态和D-R归档不变。禁止Installer、数据库初始化、生产模型调用、Files授权恢复或ChatGPT刷新。

将来启用的最小operator合同为：已校验的**物理外部**signed Daemon作为绝对shim；`-agent-browser-provider omp -agent-browser-model local/deepseek-v4.1-flash -agent-browser-thinking medium`；精确受控SDK/Provider配置、符合P26资格的专用Browser build、明确limits与用户Grant。shim存在不等于能力授权；Run仍须既有Policy/Grant/Session和每次效果复核。现有测试模型30/30额度已用满，不授权任何额外推理或生产测试。

无凭证ephemeral执行与named/login_keychain/secure_fill是不同发布范围。P27真实Keychain gate OPEN不得通过合成凭证、mock_keychain或Apple Development冒充关闭；本候选不建议同时启用真实身份凭证能力。

## 3. 维护前置与停止条件（本次已执行，未来维护仍须重检）

由所有者另行批准精确manifest、App退出/Runtime Only启动、Daemon/Tunnel短时中断及本节恢复范围。影响不止Files：startup事务使全部pending到期并使所有尚未终止的approval-bound Once失效（包括历史无期限Once）；Files两类内存grant、approval token及runtime-watch token不跨重启保存。记录精确受影响清单与审计预期，不复制或恢复这些临时权限。独立Mac控制通道必须可用。

只读刷新实际PID/签名/启动时间、唯一Tunnel、schema6/integrity/FK、active Run/Provider/Browser/Computer、pending/Once/其他相关liveGrant及callback进程归属。Session open不等于业务执行。存在活跃任务、未知writer/authority/进程、配置漂移、签名或manifest不符时STOP，不制造空闲。

冻结Install/Repair/updater和新入口；记录原App模式与launchd loaded/running/disabled absent/false/true。按原合同保留0700恢复材料和一致SQLite backup以及必要关联文件；不复制密钥、bearer或临时socket。Docker只读FD不是writer证明；不能因此停Docker或替换仍被未知写入者使用的DB。

## 4. 生产操作顺序（本次实测记录另见生产证据）

1. 优雅退出已有Runtime Only App并证明退出；只停止原统一Daemon及其Tunnel，确认排他退出，无旧Native Files复活。
2. 验证恢复材料、候选签名和同卷stage后，只替换App/Probe/外部Daemon；DB/配置/B原字节不变，不调用Installer。
3. 使用原B启动新主，版本必须为完整 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`。验证schema6/integrity/FK、startup recovery与授权终态、Tunnel唯一及readiness/discovery/catalog/probe。ModelPolicy必须仍disabled。
4. 全量MCP definitions Remote32/Local29与基线一致；三个app-only不扩张，Widget v2/v3/v4读取兼容，Host IPC/live signed Runtime、safeTCC、host reporting=false。
5. 明确启动同一个签名App的 `--runtime-only`，检查Inspector/Delegated Authority/审批/完成收件箱可达，禁止ComputerEngine/tap/Reporter/Installer。只读状态不等于Provider执行或授权。
6. Files两类内存grant随重启丢失，不复制/自动恢复；如用户需要，另行可信本机grant。原共享配置/D-R/Docker与其他业务服务保持。
7. 新构建部署通过不意味着C-widget/真人授权/OS Banner/远程CI或P27通过；不创建生产审批或执行Browser以补数字。

## 5. 严格回滚合同

本轮真实执行的资格是**空authority、默认disabled的旧→新→旧**：使用同一个隔离schema6DB，保留旧写Project/Session和新写Session/Journal；未restore snapshot，integrity/FK正常，Runs/Grants/Pending为0。这不是活跃P20权限回滚证明。

### 安全降级门

- 在候选仍可管理时冻结admission/审批；取消并drain所有候选P20 queued/running Run，确认Provider、callback、workspace及Browser-owned进程实际退出。`cancel`不等于`revoke`。
- 经已有合法管理通路精确终止本次enablement新增/采用的authority，保留durable revoke/consume与audit；不 indiscriminately 撤销无关共享Grant，不删历史记录。approval-bound Once按既有可回滚终态合同处理。
- 若状态/管理通路/归属/审计未知，fail closed，**不得切旧二进制**。禁止SQL墓碑、强行消耗或恢复旧DB抹去候选Journal。
- 旧4f0a6c6的agent selector为v1，旧wildcard allow不能依赖新v2 deny来防护；**新旧两边必须保持browser_executor disabled**。不将旧版本重新enable与候选authority混用。
- 在排他退出后恢复精确4f0a6c6签名App/Probe/Daemon与原B，继续使用当前schema6DB/Journal；不回滚A、恢复v3、恢复旧Native Files或改D-R。4f0a6c6支持Runtime Only，不使用更早版本的mode假设。
- 恢复原launchd三态与原Runtime Only，验证签名/version/health/schema/terminal authority/唯一Tunnel/TCC/MCP。Files仍false；Browser/外部副作用和OS通知不能由binary rollback补偿。

`browser_delegate_revoke`只支持Run已pin的非Once `browser.browse`；`approval_revoke`只支持approval-bound Once。两者不是任意 `secret.read`、未pin Grant或Policy rule的通用撤销器。未来role enablement前必须逐authority类映射到已有且获授权的终止操作；没有该通路则保持off并STOP，不能据本候选的空authority证据宣称通用enabled恢复资格。

## 6. 独立门与最小下一步

默认disabled候选的本地签名、MCP/IPC、schema6和empty-authority升级/回滚资格已完成，详见[验收证据](evidence/phase3-p20-release-readiness-20261017.md)。无需重复真实DeepSeek、SIGKILL或Widget探针。

精确代码部署已获独立批准并完成；实际role enablement仍需要明确批准，不能继承本次默认disabled更新授权。真实Keychain资格需符合原门的Developer ID身份及外部Daemon/LaunchAgent系统实测，并明确允许隔离Keychain item操作；Apple Development不擅自替换该门。历史凭证事件独立OPEN，不自动轮换共享账户。D-b若没有明确优化目标无需追加额度，不阻塞本次disabled代码发布。

## 7. 本机精确执行卡与最终门禁

本次受控窗口遵循[最终发布门禁与本机操作卡](evidence/phase3-p20-production-release-gate-20261017.md)，实际结果见[生产集成证据](evidence/phase3-p20-production-integration-20261017.md)。该卡中未来式/旧PID是发布前历史快照；启动失效、排他切换、override与当前DB恢复合同继续有效，不能视作下次维护免检票。


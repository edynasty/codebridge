# 生产D最终退役准备与技术裁决（2026-10-16）

## 1. 裁决与授权状态

**只读预检、私有副本dry-run和独立安全复审PASS；实际D尚未执行。** 推荐唯一方案为 **D-R：五个旧专有启动文件的可逆隔离归档**，不是永久删除、平台身份退役或服务切换。预期无计划停机，但不保证外部服务永不故障。

旧Native Files的自动入口已在B阶段移出autoload，当前job和进程均不存在；就“统一主Daemon是唯一正式运行服务”而言，B已经完成服务层隔离。没有必须删除文件才能解决的生产问题。D-R仅减少旧目录仍保留可直接手工启动材料所带来的误操作风险，不声称能阻止同UID操作员有意重装。若不批准D-R，继续保持当前隔离状态也不会要求恢复旧服务或重开C-core工程项。

用户本轮授权仅含只读预检、dry-run、文档与证据；没有生产文件移动、删除、launchd变更、服务重启或平台变更。执行前仍须一次明确批准本文的精确范围及第6节的最小验收口径调整。

基线与参考：

- [A全新v6发布](phase3-production-A-fresh-db-20261015.md)：用户接受丢弃旧主运行历史，非v3历史迁移；D不重启或回滚A。
- [B排他交接](phase3-production-B-20261015.md)：持久隔离旧autoload、override三态与恢复合同。
- [当前44a4fd5生产更新](phase3-approval-review-production-20261015.md)。
- [C-core工程收口](phase3-C-core-engineering-closeout-20261015.md)：真人与C-widget独立OPEN。
- [原发布/恢复手册](phase3-unified-daemon.md)，§5 B6/B9、窗口停止条件及§6；历史严格门不自动视为已通过。

受限原始证据：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/D-retirement-preflight-20261016T091327/`

父目录0700，JSON/报告0600；私有演练样本内部原mode保留，由0700父目录限制访问。不记录凭证、bearer、审批token正文或其摘要。以下结论限于2026-10-16 09:13–09:23 +08:00及后续归档时的实际观察。

## 2. 当前服务、依赖与可见范围

| 对象 | 新鲜实测与裁决 |
|---|---|
| 统一主Daemon | PID52761，版本`44a4fd568cd0ef524fee467b64d22794cae0b4b6`，health=ok；自昨晚批准更新后同一PID |
| Tunnel | PID52794、PPID52761，仅一个本地vendor client，原ID`tunnel_6ace4001a774819190343c58e84f70c0`；上游为主MCP socket，bearer仍通过环境引用 |
| Approvals Only App | PID53860，当前签名App保留；非旧Native Files进程 |
| 数据与安全 | schema6，integrity=ok、FK0；5条历史审批均expired、Grant0；Run/ProviderSession/BrowserSession/ComputerSession/Host instance/Artifact均0；6条open Session不等于执行 |
| Runtime / TCC | 真实签名App runtime-health成功；safe=true，Screen/AX/Input三项false；没有审批决定或Computer副作用测试 |
| MCP | 实际initialize与tools/list，remote_ai32、local_mcp29；完整描述符与C-core收口逐项一致 |
| Files | remote_ai=false、local_mcp=false；未自动授权，D-R不得改变这一状态 |
| Tunnel详细状态 | `/health?details=true` HTTP200，live/ready；control-plane ok/polling、当前连续失败0；catalog settled、discovery complete、startup probe succeeded |
| 元数据限制 | same-child MCP仍unknown/not_observed、unsupported_transport；不能标为PASS或当作ChatGPT Widget证据 |
| 旧Native Files | GUI及system同名job不存在、进程不存在；原GUI override **absent**，不是true；autoload没有旧入口 |
| 旧文件句柄 | lsof旧root未观察到持有者；无旧SQLite writer的证据。D-R不接触任何数据库，不以此请求Docker停机 |
| Docker / AI | 七容器完整ID、镜像、StartedAt、Config/HostConfig、mounts保持；sub2api8080/health与agy-proxy8787/v1实际HTTP200 |
| 签名 | 当前App/Probe/Daemon与正式manifest SHA相同，旧NF binary与B恢复件相同；全部strict/deep、精确Identifier/Team Apple anchor核验通过 |

原B.plist字节不变，SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`。控制面历史last_error存在，但当前最近poll成功且连续失败0；不由当前健康倒推整个夜间绝无瞬时错误。

### 2.1 陈旧Socket的明确处置

`CodeBridgeNativeFiles/run/tunnel-health.sock`仍存在，inode **384074045**。目录读取工具漏列Unix socket，初次“目录为空”判断已纠正并报告工具问题。直接connect探测errno61 **ECONNREFUSED**，未发送应用层请求，lsof没有持有者，job/进程不存在；本次观察支持陈旧socket，不证明永久不会有listener。

**不删除socket，不变更run目录。** 执行门调整为：端点不存在，或逐项实证为已记录的陈旧socket且身份未变；出现未知文件、可连接端点、进程或无法解释的持有者即STOP。不能删除它来制造空目录门通过。

### 2.2 外部引用审计及其限度

已检查当前用户LaunchAgents、可读`/Library/LaunchAgents`及`/Library/LaunchDaemons`、Apple系统launch目录精确旧标识引用、当前loaded labels及GUI/system目标、BackgroundTaskManagement、用户crontab、已发现shell启动与SSH配置、Codex配置、VSCode设置、CodeBridge客户端配置的旧服务引用，以及七个运行容器的command/environment引用和mounts。

已确认的有效引用是主B的共享key/YAML。`codebridge-local-client`仍有用户主目录到`/host`的RW bind：这使旧路径可见，不证明它依赖旧NF binary/IPC；容器command/environment未观察到直接旧服务引用，不为此停止容器或修改挂载。

唯一已知不可读系统项为`/Library/LaunchDaemons/com.sangfor.eaio.service.plist`；沿用用户此前sudo只读确认的不同Label，不冒称本轮读过其正文，也不据此排除全部间接引用。没有root cron、其他用户任意脚本、off-host消费者及未来手工操作的全局可见性。**未发现额外活动旧服务消费者，不等于证明宇宙范围内绝无未知依赖。** 执行时任何新增可达引用或状态漂移均先停止解释，不扩大权限调查或默认放行。

当前ChatGPT应用`asdk_app_6acecc3b5d488191912cbdf8414eacf2`（CodeBridge Native Files）是统一主服务现有连接，名称不是旧本地Daemon身份。禁止删除、重建、断开它或原Tunnel。D-R不要求进入平台页面或刷新元数据。

### 2.3 仓库启动与恢复路径

仓库独立引用审计在Makefile、CI、build-app和App启动路径中未发现自动调用旧NF lifecycle的流程。`deploy/native-files/lifecycle.py:93-104,217-245`仍保留需显式`--authorize-production`的prepare/install/start/foreground；install会重建用户autoload入口，start可直接bootstrap prepared plist。该flag是操作确认而非对抗同UID的安全边界。B手册的入口恢复命令和归档binary也是刻意恢复路径，必须保留但不能在主Tunnel运行时调用；隔离handoff/unified-smoke使用临时root/唯一label，不是生产自动复活。

`DaemonInstaller.writeLaunchAgentPlist()`（`desktop/macos/Sources/CodeBridgeApp/DaemonInstaller.swift:270-304`）会重写主plist，生成值不含当前B的共享key/YAML引用。它不是旧NF自动复活路径，但直接使用会破坏本次应保留的发布配置。当前Approvals Only菜单在安装项之前返回（`MenuBarController.swift:111-115`），普通App启动的controller.install只是菜单安装，并非DaemonInstaller。D-R及恢复一律不调用Installer；这项既有约束不扩展为本轮源码整改。

仓库files-only模式、生命周期工具、测试和插件清单均保留，不做源码删除、重建或重新签名。旧仓库app manifest及endpoint不能替代当前账户实际App ID/Tunnel绑定；本轮不据其内容更改平台连接。Scout的“run为空”推断不采纳，以本轮直接socket探测为准。

## 3. 精确资源分类

以下相对路径均相对于`~/Library/Application Support/CodeBridgeNativeFiles/`，除明确写出主CodeBridge路径者。

| 类别 | 资源 | 最终处置 |
|---|---|---|
| 旧服务专有、离线启动材料 | `bin/codebridged-native-files`及下表四份prepared plist | 仅在单独批准D-R后同卷移入受限quarantine；不unlink、不重签、不过期清理 |
| 当前共享身份与配置 | `credentials/api-key`、`tunnel-client.yaml` | 原路径、权限、身份保持；不搬迁、不撤销、不hash正文 |
| 当前主服务组件 | `CodeBridge/vendor/tunnel-client/tunnel-client`、主App/Probe/Daemon/B、主DB及run/Host/MCP sockets | 原样保留，绝不纳入退役 |
| 旧惰性数据 | 旧runtime.db/WAL/SHM、logs、service.lock、run及陈旧socket | 原样保留；不checkpoint、不删WAL/SHM，不清理日志或锁文件 |
| B恢复材料 | B受限quarantine原installed plist、rollback旧binary、cold-Native-Files三件套及原配置副本 | 原样保留；不能把归档旧入口重新放回autoload |
| 当前发行恢复材料 | 44a4fd5更新的原068签名件、原B、一致schema6副本、原App交换位置等 | 原样保留；不覆盖后续生产数据/审计 |
| 历史A/v3材料与仓库工具 | 旧主v3恢复件、历史配置、deploy/native-files/lifecycle.py、templates、测试及文档 | 不属于本轮清理；保留但不得用旧启动工具激活同ID服务 |
| 平台资源 | 现有ChatGPT应用、原Tunnel、共享控制面身份 | 活跃资源，完全排除 |

### D-R唯一移动白名单

| 相对源路径 | SHA-256 | 原mode |
|---|---|---|
| `bin/codebridged-native-files` | `75a144b1d812ad300b8b794436f8579db61967440fb1548ae6f1d85f66be43cc` | 0755 |
| `launchd.plist` | `d721a6bc036d065ea65f4fca0dd534002ddb0789ba171302a3e30a18d1c7bc94` | 0600 |
| `launchd.plist.before-proxy` | `cea8de3f8d5efdb34b53a39617fd50ea3a05e96dd6d8581a3bfa81ac4062cba6` | 0644 |
| `launchd.plist.before-tunnel` | `7266c4d7b42d0d50728912482787cf0685893acabf1f28012d74af886cf94851` | 0644 |
| `launchd.plist.new-tunnel-candidate` | `cea8de3f8d5efdb34b53a39617fd50ea3a05e96dd6d8581a3bfa81ac4062cba6` | 0644 |

五个对象均regular、非symlink、单hardlink、当前用户所有，与证据归档同文件系统；精确inode/device/size/mtime/owner见`proposed-execution-plan.json`。禁止glob/prefix递归搬移。归档目的地为未来执行轮次新建的：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/D-retirement-execution-<timestamp>/quarantine/`

内部保留以上相对路径、原mode/owner/inode/扩展属性；父目录0700，日志0600。**无限期保留，无自动purge；永久删除须另行授权。** 原旧autoload plist已在B的quarantine中，不是这次五个源对象之一，不移动它。

## 4. 私有dry-run与恢复证明

只使用受限证据目录内的五个副本及合成冲突文件；没有移动生产对象，没有执行旧binary、load旧job、登录/重启或生产回滚。

实测通过：

1. Darwin `renamex_np(RENAME_EXCL | RENAME_NOFOLLOW_ANY)`同卷五文件移入及逆序恢复；SHA、inode、mode、UID/GID、mtime和xattrs保持；旧签名binary副本strict/deep仍通过。
2. 前两步完成后模拟停止，逆序恢复全部已移动副本。
3. 目标已存在时errno17/EEXIST，不覆盖源/目标；符号链接父目录拒绝。
4. 模拟rename已成功但completion未记录：从五组source/archive的真实身份识别已移动对象，恢复全部。
5. source/archive同时存在的冲突分支返回STOP，保持两对象不动。
6. 所有生产五文件hash/inode/mtime/mode、整个旧root观察到的元数据、共享引用metadata和原B前后相同；七容器配置和启动时间不变。

这不是五文件事务，也不是实际进程崩溃、断电恢复或对抗同UID攻击的测试。`RENAME_EXCL`防覆盖、`RENAME_NOFOLLOW_ANY`防链接遍历，但不能把早前hash检查原子绑定到稍后rename；须有合作操作员独占窗口、逐文件前后核对，检测漂移即停。

另外重新核验B归档binary与当前旧binary摘要一致、原installed plist与prepared主plist字节一致；B cold DB以immutable只读方式打开，WAL为0，schema6、integrity=ok、FK0。没有把旧NF或旧v3服务启动来“证明回滚”。现有B实测恢复证据保留，D-R不会销毁其先决材料。

## 5. 获批后的精确执行与恢复

### 执行顺序

1. **刷新门槛。** 独立Mac控制通道有效；精确版本/签名、schema6、32/29完整定义、主健康与唯一原Tunnel本地客户端正常；旧GUI/system job及进程不存在、旧autoload无入口、override仍absent；已记录socket仍陈旧且身份未变，无未知使用者。主服务非空闲/状态不明、新旧引用漂移、工具或权限边界异常即停止。
2. **冻结本轮旧工具的人工使用。** 不运行旧prepare/install/start/foreground；不改权限、不增加长期守护程序。源五件须与本清单hash及元数据相同，regular/非symlink/单hardlink；所有父路径可信，同卷目标新建且不存在。不满足便不移动。
3. **建立受限执行目录与原态清单。** 包含五个对象身份、active keep-list、B/服务/Docker基线、GUI override三态和每步intent/completion；不复制共享secret正文或旧bearer。归档不是新自动启动入口。
4. **逐文件可逆移动。** 每步先持久记录intent并fsync，再使用上述no-clobber/no-follow原生rename；核验归档hash/inode/权限/owner及原路径不存在，同步两父目录后持久记录completion。不使用Installer、launchctl enable/disable/bootout/bootstrap、rm、数据库操作或平台API。
5. **后置烟测。** 五源不存在、五归档身份正确；旧job仍不存在、override仍absent；所有keep-list路径/共享metadata及B不变；主/Tunnel/App PID不变；真实MCP32/29完整定义、signed Runtime/TCC、Tunnel详细readiness和Files授权原态正确；Docker七容器配置/启动时间和AI health不变。无新审批、无Browser/Computer/Agent执行。
6. **归档并停止。** 记录D-R结果与仍OPEN的Widget/真人观察；不purge、不切换身份、不自动推进其他部署。

### 任一步失败或中断

- 立即停止推进；按**全部五组**原路径/归档路径复核，不仅依赖completion记录。
- 原路径身份完全匹配且归档不存在：未移动。原路径不存在且归档完整身份匹配：已移动，即使completion缺失也纳入恢复。两边都存在、都不存在、metadata/hash/inode改变或链接出现：不确定，STOP且不覆盖任何对象，保留证据。
- 对身份确定的已移动对象按逆序、同一no-clobber/no-follow与身份前后校验恢复原路径及元数据。遇到原路径冲突不得覆盖/删除。回退后重新核对原B/共享资源及主服务；失败则报告精确位置与剩余归档，不以停止主服务处理。
- **不恢复autoload入口、不改变absent、不bootstrap旧NF、不恢复任何旧数据库到主路径，不授予Files，不回滚schema或A。** 文件归位与启动旧服务是不同操作。
- 如将来真需要旧服务接管，只能另走已批准的B排他回退：先停现主Tunnel并确认退出，再恢复A-exit和旧入口原三态，之后才可启动旧NF；其内存Files授权可能丢失，不能自动补授。该服务切换不在D-R范围。

正常D-R不停止任何进程，故可无计划停机完成；多文件操作非整体原子，未知外部消费者和外部网络故障仍有边界风险，不承诺绝对零故障。

## 6. 最小验收口径变更（待同一次执行批准）

原手册§5 B9要求真实Schema/调用/签名App全通过再批准D；后续C又明确拆出Widget与真人授权。不能宣称原总体C已全部PASS，也不因保留OPEN而自动关闭D。

范围也需在同次批准中明确：原`phase3-release-rehearsal.md:207-208`的D写作“退役旧主Tunnel”，不等同于本文旧Native Files五文件归档。本文D-R不包含旧主`tunnel_6ac25525…`的平台记录/密钥退役，也不包含`CodeBridge/secrets/tunnel-control-plane-api-key`、`CodeBridge/rollout-20261004/`等旧主恢复材料；这些继续保留、平台状态本轮未验证，不宣称原广义D已经完成。当前仍使用的`tunnel_6ace4001…`更不得退役。

建议用户只批准如下有限替代：

> **仅对五文件D-R可逆隔离，以C-core工程及生产PASS，加当前唯一Tunnel、共享依赖完整、零测试Grant/执行、有效恢复材料及前后烟测，作为技术准入。C-widget与真人授权观察保持独立OPEN，不要求新增审批实验；不据此削弱Policy、扩大权限、标记远程UI通过或批准永久删除。**

风险依据：D-R只改变不在运行、无已观察活跃消费者的旧启动材料路径，不改变任何审批、Widget、MCP、Files或平台路由。Widget宿主OPEN意味着远程卡片能力仍不承诺；真人OPEN意味着未声称实际授予权限。二者不因保留/搬移旧独立Files Only binary而解决，也不由D-R扩大风险。主签名审批入口与授权边界已有独立工程证据。

此外明确接受“旧socket不存在或实证陈旧”的门，替代过严且不符合实际的空run目录要求；保留socket、不增加删除范围。共享身份和原App绝不是退役对象。

## 7. 独立安全复审与发现处置

独立security-reviewer已审查实际计划、依赖/launchd/container/恢复清单及原B/lifecycle代码，发现两项执行合同必改：陈旧socket与空目录门不一致；rename到日志落盘之间的恢复缺口。均已按§2.1/§5修正，并用私有副本补齐“无completion记录”识别和冲突STOP验证。

最初详细health查询参数错误返回400；改用文档支持的`details=true`后HTTP200，属于观测程序错误，不是生产Tunnel故障。签名requirement参数调用和演练运行环境缺少os.listxattr均只在观察/副本工具层修正，没有修改产品或权限。

针对复审已读取修订证据并确认：两项合同问题及详细Tunnel证据缺口均已解决，**无剩余执行合同must-fix**。仍必须在执行时重跑新鲜门槛并取得明确五文件范围/验收替代批准；复审PASS是准备放行，不是生产操作授权。保留不可读Sangfor/任意消费者、同UID并发、非整体原子及未实际断电测试的限制。

## 8. 当前停止点

预检、依赖分类、私有dry-run、恢复校验、风险与独立复审、执行方案及归档均完成。只申请一次以下授权：

**“批准按2026-10-16 D-R方案，将清单中的五个旧Native Files专有启动文件同卷移入受限归档，保留全部共享资源和恢复材料；接受文中C-core分轨及陈旧socket门的有限准入调整；包含失败时文件级恢复，不删除文件、不重启服务、不恢复旧服务、不push。”**

未收到该范围批准前，不执行实际退役移动。不会为等待点新增人工审批测试或重复平台实验。

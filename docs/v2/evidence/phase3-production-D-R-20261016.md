# 生产D-R五文件可逆退役执行验收（2026-10-16）

## 1. 最终结论

**D-R PASS，五文件已实际受限归档，生产烟测与独立核验通过，未回滚。** 这是已批准的旧Native Files专有启动材料可逆隔离，不是永久删除、平台身份退役或服务切换。没有停止/重启生产服务、恢复旧Daemon、扩大清理或push。

用户在[已审核D-R方案](phase3-production-D-preflight-20261016.md)完成后明确批准按其精确白名单、前置门与恢复合同执行。因此本轮执行覆盖该方案的C-core分轨及陈旧socket门有限调整；不是因工程PASS而自行豁免旧门。C-core工程/生产PASS保持；真人授权观察与C-widget独立OPEN，不做新审批实验。

受限执行证据与真实归档：

`~/Library/Application Support/CodeBridgeReleaseSnapshots/D-retirement-execution-20261016T101745/`

归档在其`quarantine/`子目录；父目录及归档目录0700，结构化证据和日志0600。归档文件保留原mode，由0700祖先目录限制访问。无限期保留，不自动purge；永久删除或旧服务接管须另行授权。

## 2. 实际执行记录

- 开始刷新前置检查：2026-10-16 **10:17:45 +08:00**。
- 五文件移动：**10:20:38.177176 → 10:20:38.422525 +08:00**，耗时 **0.245349秒**。这是文件操作时间，不是服务停机时间。
- 生产后置烟测完成记录：**10:21:43.573813 +08:00**。
- 方法：Darwin `renamex_np(RENAME_EXCL | RENAME_NOFOLLOW_ANY)`，同卷逐文件移动；每步持久intent → rename → 核验 → 源/目标父目录fsync → 持久completion。
- 日志共13个事件：begin、五组唯一intent/completion、all-five-archived、post-smoke-pass；没有rollback事件或额外move。
- 本轮没有触发回滚。实际生产归档的恢复未再次通过移动来测试；复用此前私有副本的完整/部分失败/缺completion/冲突恢复证据，保留实际归档原inode及全部恢复材料。

五个原路径相对于`~/Library/Application Support/CodeBridgeNativeFiles/`；归档路径相对于本轮`quarantine/`，相对路径不变：

| 文件 | 保持的inode | 原mode | SHA-256 | 实际核验 |
|---|---:|---|---|---|
| `bin/codebridged-native-files` | 381214817 | 0755 | `75a144b1d812ad300b8b794436f8579db61967440fb1548ae6f1d85f66be43cc` | 原路径不存在，归档匹配 |
| `launchd.plist` | 381214863 | 0600 | `d721a6bc036d065ea65f4fca0dd534002ddb0789ba171302a3e30a18d1c7bc94` | 同上 |
| `launchd.plist.before-proxy` | 381238887 | 0644 | `cea8de3f8d5efdb34b53a39617fd50ea3a05e96dd6d8581a3bfa81ac4062cba6` | 同上 |
| `launchd.plist.before-tunnel` | 381235819 | 0644 | `7266c4d7b42d0d50728912482787cf0685893acabf1f28012d74af886cf94851` | 同上 |
| `launchd.plist.new-tunnel-candidate` | 381235820 | 0644 | `cea8de3f8d5efdb34b53a39617fd50ea3a05e96dd6d8581a3bfa81ac4062cba6` | 同上 |

五件均仍为regular、单hardlink、UID501/GID20；SHA、device、inode、size、mode、mtime纳秒和扩展属性对照保持。归档旧binary严格签名验证有效，没有执行它或重签名。原root/bin目录保留；只改变获批的五个文件位置，不做目录级删除。

证据：`execution-manifest-before.json`、`execution.jsonl`、`archive-manifest.json`、`journal-oracle.json`。`metadata-serialization.json`明确xattr摘要为`xattr -px`输出文本含空白/换行的UTF-8 SHA，不是raw属性字节SHA；独立核验使用等价编码匹配，未替换原基线。

## 3. 前后生产烟测

| 对象 | 实测结果 |
|---|---|
| 统一主源码/签名 | 仍`44a4fd568cd0ef524fee467b64d22794cae0b4b6`；App/Probe/Daemon原摘要及Apple anchor精确Identifier/Team strict/deep通过 |
| Daemon/Tunnel/App | 前后PID **52761 / 52794 / 53860**、启动时间不变；没有服务控制操作 |
| 数据库 | schema6、integrity=ok、FK0；Approval/Grant/Session业务行前后完全相同 |
| MCP | 实际initialize、tools/list远程32/本地29，前后完整定义相同，且与已审核基线一致 |
| Runtime/TCC | 实装签名App runtime-health通过；safe=true；Screen/AX/Input三项false；Host reporting=false |
| Tunnel | 原ID`tunnel_6ace4001a774819190343c58e84f70c0`，同一主child及runtime instance，restarts=0；live/ready、control-plane ok/polling连续失败0、catalog settled、discovery complete、startup probe succeeded |
| Files | grant generation0不变；remote_ai=false、local_mcp=false；无复制/恢复/授予 |
| 历史审批及执行 | 5条expired、Grant0；Run/ProviderSession/BrowserSession/ComputerSession/Host instance/Artifact均0；6条open Session保留，不等同执行 |
| 旧服务 | GUI/system旧job不存在、旧autoload无入口、override保持**absent**；没有恢复旧服务或形成双客户端 |
| Docker | 原七容器完整ID、image ID、StartedAt、Running、health status、restart policy和mounts前后相同；不保存秘密环境正文，不以所存字段冒充完整配置文件 |
| AI服务 | sub2api `:8080/health`和agy-proxy `:8787/v1`前后HTTP200；未生成AI业务请求做无关测试 |

same-child MCP元数据仍`unknown/not_observed`、`unsupported_transport`；本机MCP与Tunnel状态不冒充新的真实ChatGPT端到端或Widget验收。本轮没有读取平台账户来重验App绑定，当前ChatGPT连接及原Tunnel完全不在操作范围。

证据：`health-before/after.json`、`MCP-before/after.json`、`Runtime-before/after.json`、`Tunnel-before/after.json`、`Files-before/after.json`、`database-before/after.json`、`Docker-before/after.json`、`AI-before/after.json`、`post-smoke.json`。

## 4. 保留资源与恢复能力

当前主B.plist摘要仍为：

`f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`

以下原路径/记录保持：

- 主B引用的`CodeBridgeNativeFiles/credentials/api-key`、`CodeBridgeNativeFiles/tunnel-client.yaml`及`CodeBridge/vendor/tunnel-client/tunnel-client`，没有搬迁、撤销或记录秘密正文/摘要。
- 主App/Probe/Daemon/B、主数据库和Host/MCP/Tunnel sockets。没有初始化、checkpoint、删除WAL/SHM或替换数据库。
- 旧NF数据库/WAL/SHM、logs、service.lock、run及陈旧`tunnel-health.sock`；socket inode384074045保持。前置探测errno61/ECONNREFUSED，无旧root文件持有者；没有为制造空目录而删除socket。
- B的原installed plist quarantine、rollback旧binary、cold-Native-Files三件套，以及原068签名件、原B、一致schema6恢复副本、旧主v3/rollout/secrets材料；已记录恢复元数据530项前后匹配。归档报告的metadata不是新复制的凭证正文。
- 现有ChatGPT CodeBridge Native Files应用`asdk_app_6acecc3b5d488191912cbdf8414eacf2`、原Tunnel身份、共享代理路径；没有删除连接、新建身份或刷新Widget。

文件级恢复入口：依据本轮archive-manifest和intent/completion，先核对全部五组source/archive；原路径为空且归档身份完全匹配才可逆序、同一no-clobber/no-follow恢复原位置。source/archive同时存在、都不存在或身份变化立即STOP，不覆盖文件。不重新放回autoload、不改变absent、不bootstrap旧NF、不恢复旧数据库、不授予Files。

完整B旧服务接管仍须另行排他维护授权，先确保主Tunnel退出再按原手册恢复；不属于本轮文件归位。本轮D-R没有销毁B/A或当前发行恢复材料，也没有执行生产恢复演练。归档不是多文件整体事务，不提供断电或对抗同UID并发保证。

## 5. 独立核验与发现处置

分两条独立只读核验：

1. **归档完整性核验**：独立检查真实原/归档路径、五件实际hash/stat纳秒mtime/device/inode/mode、严格签名、精确白名单与intent/completion；核对xattr名称及等价序列化。不同raw字节/CLI文本编码起初产生不同SHA，已通过`xattr -px … | shasum -a256`独立匹配原记录，确认不是属性漂移；没有替换基线或修改xattr。
2. **生产安全核验**：只读审查前后证据、当前磁盘B及autoload目录。结论PASS，无新增活动旧依赖或生产停止条件，不需要生产修复/回滚。要求将Docker“完整Config/HostConfig”措辞收窄到持久保存的字段；已改为上述七类字段，未额外读取秘密或重测服务。

核验者的新鲜文件/配置观察与执行者实际烟测分别记录，不把reviewer不能访问的live process/launchctl设备说成独立重跑。唯一不可读Sangfor系统plist及任意其他用户/root cron/off-host消费者的可见范围限制继续保留；不声称全球不存在未知依赖或能禁止有意重装。

证据包括独立核验记录、`security-reporting-disposition.json`、`metadata-serialization.json`。执行前一次Python解析错误发生在任何statement/rename前；修正后实际移动仅一轮五件，日志无重复操作。该观察工具错误与属性编码解释均不是生产故障。

## 6. 最终状态与停止边界

- **D-R PASS：** 已批准的旧Native Files五文件可逆退役实际完成，原路径移除、受限归档完整、生产未重启且烟测正常、恢复材料保留。
- **C-core工程/生产PASS不变。** 没有创建、批准或消耗生产测试权限；没有Browser/Computer/Agent执行。
- **C-widget与真实人类授权观察仍独立OPEN。** 不由本机文件归档关闭，不新增人工测试或等待。
- **原广义D的平台身份永久退役未执行。** 旧主`tunnel_6ac25525…`等平台记录/密钥不在本次授权内，当前在用`tunnel_6ace4001…`更不得退役；没有宣称所有历史清理完成。
- 无限期保留本轮归档，不自动清理，不恢复旧服务，不推进新部署，不push。当前没有需要用户追加操作才能完成的D-R工程事项。

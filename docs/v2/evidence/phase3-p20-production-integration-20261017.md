# P20 生产代码集成实测（2026-10-17）

## 1. 结论与身份

**生产代码更新 PASS；browser_executor / operator 继续 disabled；未触发恢复。** 本记录是所有者另行明确批准后的实际执行记录，覆盖此前[最终门禁](phase3-p20-production-release-gate-20261017.md)的“尚未部署”时间点；不将代码发布扩展成角色启用、真实 Keychain 或 ChatGPT Widget 授权。

- 原生产：`4f0a6c658b6e89520e0338026ec3acc9e3a413c0`。
- 实际安装源码/版本：`09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`。
- 批准的不可变目录：`desktop/macos/build/production-release-p20-09c39ea-20261017/`。
- Manifest SHA-256：`e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9`。原 manifest 中 NOT_DEPLOYED 是构建时状态；**没有修改 manifest、重建或重签**，本记录单独记录部署事实。
- Team `HXAV5ALQQG`；Apple Development、secure timestamp、Hardened Runtime、strict/deep + Apple anchor/exact Identifier。不是 Developer ID/notarized 资格。

| 实际安装件 | SHA-256 | CDHash |
|---|---|---|
| App executable | `bbfe123ac7a5283e3982331300c4a96bb35925fbc3482585d0b84c88b9fee76a` | `7aae9326fb15ef869fa0ba59821ae290872fe82f` |
| bundled + external Probe | `1849ed07ccbb5c10afa8984a1e27674776f7d07bbb6e3956e629a54ee9be1f75` | `8357ec8b14e8d3895e5d1f97a26ada8dc2557f59` |
| external Daemon + bundled payload | `3b905cb92e9bfa3550b532ebee3fd715ec89b33e05603a85e652d7a7a3b89499` | `a6cd6afad3177dd4e2dbef1aed6fb0e6fda440e2` |

App secure timestamp Oct17 11:09:02，Probe/Daemon 11:09:01（本机签名显示时间）；Go1.26.9/CGO1 复用原构建证明。安装后逐 bundle 文件尺寸/摘要、五处物理签名件与 approved manifest 全部相等。外部 Probe 原本存在，因此随 bundled Probe 一并更新，没有遗留旧 Probe。

## 2. 执行与一致恢复材料

受限现场：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-production-20261017T114740/`（根0700，SQLite backup/JSON等0600）。主控制通道为独立 macOS 宿主机，不依赖将切换的 CodeBridge Tunnel。

1. 即时预检：旧主10019 / Tunnel10022 / Runtime Only10185；无活跃 Run/Provider/Browser/Computer；Grant/Policy rule/credential均0，5条审批均expired；6个open Session不视为执行。完整签名、B、override、空间/同卷、受控恢复范围通过。
2. 在同卷 stage 完整签名 App、外部 Daemon及Probe并校验。私有 scratch 验证 `renamex_np(RENAME_SWAP)` 往返；没有用 Installer。
3. 正常退出旧 App；只 bootout 原 `gui/501/com.codebridge.daemon`，确认旧主/Tunnel退出。冷检查仍有 Docker VM4805 对主DB的一个只读 FD；没有剩余实际 writer。**没有声称零持有者，也没有停止 Docker。**
4. writer退出后使用 SQLite read-only/query-only连接的 backup API建立一致 `runtime-consistent.db`，不是复制仍在写入的主文件。备份重开确认schema6/integrity/FK和Journal270；317个关联Browser文件（51,524,220 bytes）逐文件inventory相等，另保留completion状态、旧完整App/外部Daemon/Probe/B及launchd元数据。排除secrets、bearer、临时socket和共享凭证正文。WAL当时0字节，SHM32768，仅记录状态，没有删除/checkpoint。
5. 恢复材料验证完成后原子swap App并同卷replace外部Daemon/Probe；保留 displaced old App。原B字节不改，用原B bootstrap。DB路径/inode不变，不初始化、不迁移、不覆盖DB。
6. 单次受控重启成功。停主时间 `2026-10-17T03:51:25.112309Z`；stop→首个新主running观测 **3.307秒**，不是用户端精确网络中断时长。Tunnel startup probe 于03:51:28.343419Z成功。之后启动新App `--runtime-only`，没有模式竞争。

## 3. 实际生产烟测

| 门 | 实测结果 |
|---|---|
| 主Daemon/Tunnel/App | **30914 / 30930 / 31260**；Tunnel是主Daemon唯一child；旧三个PID退出；App精确`/Applications/CodeBridge.app/Contents/MacOS/CodeBridge --runtime-only` |
| launchd/B | 原loaded/running，override显式enabled（disabled=false）不变；B SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068` 不变 |
| Host IPC / Runtime | 实际安装签名App完成健康与`model_policy_status`，live peer正常；enabled=false，provider/model/thinking空，qualification=unknown不是执行授权 |
| TCC / Computer | safe=true；Screen/AX/Input preflight全部false；host reporting=false，host_instances0；没有Computer操作或权限请求 |
| MCP | 真实initialize、tools/list、health；Remote32/Local29完整definitions与旧版及精确候选相等；caller_class各自正确；三个私有工具仍app-only |
| Widget | v2/v3/v4资源均可读、MIME合同与内容摘要相等；local角色resource读取被拒；不等于真实ChatGPT iframe已验证 |
| Tunnel | ready/live；control-plane polling成功、consecutive_failures0；discovery_complete、catalog settled、startup_probe succeeded；supervisor restarts0 |
| Files | 新主generation0，remote_ai=false、local_mcp=false；未复制/恢复grant、token或bearer |
| Runtime Only UI | 以已有AX权限只操作自己的App：实际打开Inspector、Refresh Runs成功并显示0 Runs；原生历史控件和Delegated Authority tab/Cancel/Revoke/ModelPolicy控件可达；实际打开完成收件箱成功，0 retained；审批菜单显示0pending；没有点击Cancel/Revoke或创建审批 |
| 原共享配置/D-R | 共享key/YAML只比较stat metadata且精确不变，未读正文；D-R五文件逐项mode/mtime/SHA不变，旧服务未复活 |
| Docker/AI | 原7容器完整ID、image、mounts、restart policy、StartedAt、health均精确不变；sub2api8080/health、agy8787/v1只读HTTP均200；无推理调用 |

Tunnel的same-child MCP metadata仍是 `same_child_evidence_unavailable / unsupported_transport`；response-delivery未观察到真实远程调用。这里没有把它们伪报PASS，也未因已知不支持而扩大停止条件。没有刷新ChatGPT或创建新Tunnel。

UI观察是实际安装App的AX树和原生控件动作，不是单元测试替代。初次观察脚本仍匹配旧Inspector标题，按实际新标题修正了临时helper，之后成功；这不是产品修复或重构。没有请求新TCC授权、截图、鼠标/键盘注入或启动生产审批测试。

## 4. 独立数据库与授权Oracle

安装后的live DB以read-only/query-only复查，并与冷备份实际行逐一比较，不以进程exit code代替数据验证：

- schema6、integrity=ok、FK0，原DB inode保留。
- Projects2、Project roots2、sensitive paths0、Sessions6、Approvals5：所有实际行与冷备份完全相同。
- 原Journal270条全字段前缀完全保留。只追加pos271 `computer.state.recovered`；没有恢复旧快照抹去历史。
- Run、ProviderSession、BrowserSession、ComputerSession、Grant、Policy rule、credential、host_instances均0。
- 5条approval均expired，各自已有且仅有一条expiry事件；重启没有复活授权或追加重复expiry。没有本次pending/Once需恢复。

## 5. 恢复合同与独立复审

未触发恢复。已验证旧4f0a6c6签名完整App/外部Daemon/Probe、B及一致备份，**不将恢复材料存在冒充生产回滚实测PASS**。后续如需binary rollback：即时再核对authority，正常退出候选App、停止主和Tunnel并确认排他退出，只恢复精确旧签名二进制/原B/原launchd三态；继续使用当前live schema6DB和Journal，禁止恢复旧snapshot/WAL/SHM。任何新增authority未知、无法安全终止或配置漂移均STOP，不SQL墓碑、不复活旧Native Files。旧新两边role保持off。

发布后独立兼容与安全复审分别覆盖identity/MCP/UI/config，以及authority/history/snapshot/recovery，**两项均无阻断发现**；复审报告与最终收据保存在现场。兼容review独立比较保存的完整MCP JSON定义一致，UI覆盖空态/刷新，不冒充选中Run历史/Cancel/Revoke生产执行；Computer非创建结论来自启动分流源码与实际reporting/TCC/host_instances交叉证据，不是新进程instrumentation。复审结论不替代父执行者实际Oracle，也不扩展成活跃delegation降级资格。

## 6. 保留的独立门与后续

- C-core生产/工程PASS；P20代码已部署，不代表ModelPolicy/operator/browser_executor已启用。下一次精确启用另依[activation资格合同](../p20-role-activation-qualification-20261017.md)批准，尤其未pin的非Once browse授权失败窗口不可假称已有通用revoke。
- P20真实指定DeepSeek C沿用已有PASS，模型累计30/30，不追加推理；D-b匹配优化仍PARTIAL，不阻塞本次disabled发布。
- P27真实Developer ID / installed externalDaemon / Keychain / restart资格OPEN。后续本地memory/signed IPC harness与生产精确制品分开，不冒充系统资格。
- C-widget真实ChatGPT宿主BLOCKED；真人授权观察、真实OS通知Banner、远程Linux CI、P26独立系统门按原状态保留。
- Jenkins环境凭证输出事件仍独立OPEN；本次不重读/探活/复述token，不自动轮换共享服务。
- 没有生产Browser/Computer/Agent动作、模型调用、Keychain item测试、Docker变更、Files授权恢复、D-R删除或push。

主要现场收据：`metadata/{installed-identities,final-processes,final-runtime-health,final-model-policy,final-launchd,mcp-comparison,Widget-resources,tunnel-readiness,ui-observation,final-database-preservation,recovery-final-verification,shared-and-retired-after,docker-preservation}.json`；原生UI文本另存同目录。不可变manifest仍保留构建时间状态，生产执行状态独立记录在`transaction.json`与本文。

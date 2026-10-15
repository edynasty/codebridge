# 审批 UI 修复生产更新验收（2026-10-15）

## 结论

**生产更新 PASS，未回滚。C-core 生产工程门 PASS；真实人工授权仍 OPEN；C-widget OPEN；不执行 D，不 push。**

精确发行源码：`44a4fd568cd0ef524fee467b64d22794cae0b4b6`。使用既有已验收候选 `desktop/macos/build/production-release-approval-review-44a4fd5-20261015/`，没有重建/重签名。manifest SHA `43ba07ced21fc28dbbaae17018366481707faac0709b0eda4ad0406503e2c594`。

本轮受限证据：`~/Library/Application Support/CodeBridgeReleaseSnapshots/production-approval-review-20261015T224254/`。父目录0700，结构化执行日志、Oracle、配置和DB副本0600；签名App备份内部原有模式保留，由受限父目录控制访问。没有记录凭证/bearer/token正文。

## 实际切换与精确身份

| 项目 | 更新前 | 更新后 |
|---|---|---|
| Daemon版本 | 06897768110dfaa151d9eb087f70550409e5ab29 | 44a4fd568cd0ef524fee467b64d22794cae0b4b6 |
| 主PID | 72381 | 52761 |
| Tunnel PID | 72410 | 52794 |
| Approvals Only App PID | 73841 | 53860 |
| schema | 6 | 6 |
| pending | 1（历史请求已过期、未清扫） | 0 |
| 持久Grant | 0 | 0 |
| Files remote_ai/local_mcp | true/false | false/false |

App以SIGTERM正常停止，未使用强制终止；统一主由原launchd标签bootout，确认主及旧Tunnel完全退出、同ID客户端为零。停writer后数据库仅余Docker VM只读WAL/SHM句柄；没有停止Docker、checkpoint、删除WAL/SHM或将只读FD误判为writer。

旧App/Probe/Daemon、B、override三态已保存；冷DB三件套及Browser关联目录在writer退出后保存，前后metadata/hash稳定、恢复副本schema6/integrity=ok/FK=0，Artifact表0。验证完成后才使用Darwin RENAME_SWAP同卷原子交换App、原子rename外置Daemon/Probe。

原B.plist字节不变，SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`；首次及后续bootstrap均用原B，未使用Installer。主/Tunnel从bootout开始至新控制面ready观测耗时32.87秒；这是CodeBridge窗口，不是Docker或AI服务停机。

| 实装组件 | SHA-256 | CDHash | secure timestamp（本机UTC+8） |
|---|---|---|---|
| App executable | `82183d394903a1eeefe44b57b6f297158f25473817dd54ca6dc9a1c9b4525b93` | `dec9c1db8449836a54807b6085ddb40396259091` | 22:27:48 |
| Probe | `e534d26469554b4dd3e96e0c2e17984a8581b318b5ed7196686a48c96ed56b3a` | `9d75d0ea350f83532821f35fc5a3d76e58a801df` | 22:27:46 |
| 外置Daemon及payload | `69378591d1ca8a26bf9b6ef9fcc71784cdf42a670468c5eedf892b1e35e9e59b` | `ff0b0eec449071714340a2f9ae26cff7ed938c8a` | 22:27:47 |

全部实装SHA/CDHash/Team/Timestamp与manifest相同，Apple anchor+精确Identifier/Team strict/deep验签通过；Team HXAV5ALQQG、hardened runtime、Apple Development secure timestamp，不是Developer ID/notarized公共发行。

## 生产实测

- 原runtime.db inode保持，schema6，SQLite integrity=ok、FK=0，无数据库重新初始化或迁移。原数据/配置保留。
- 真实MCP initialize/serverInfo返回完整44a4fd5源码SHA；tools/list remote_ai32、local_mcp29，所有完整描述符与候选逐项一致。
- approval_decide、approvals_pending、events_wait仍app-only，不在local_mcp列表。未通过模型调用审批决定。
- 实际resources/read返回 `ui://codebridge/approval-v2.html`，HTML SHA `f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81`，Widget实现及平台连接未变。
- 真实签名App runtime-health与approval_status成功；diagnostics调用approval_status被role_forbidden拒绝。
- TCC guard safe=true，Screen/AX/Input三项false；Host reporting=false，host_instances=0。
- 恢复更新前原有Approvals Only运行模式，真实安装App PID53860，argv --approvals-only，App event tap=0；没有启动普通Computer模式、Installer、输入监测或Host上报。本轮不自动点击生产UI、不新建生产审批。可见性与人类决定不从进程信息推断。
- 原Tunnel ID `tunnel_6ace4001a774819190343c58e84f70c0`，仅一个本地客户端，PPID52761，上游仍是主MCP socket；restarts=0，控制面ok、catalog settled、discovery_complete、startup probe succeeded。
- 当前Tunnel的same-child MCP元数据仍为unsupported_transport，不虚构该字段PASS；本地真实MCP证据与控制面证据分别记录，不等同ChatGPT Widget渲染。

## 审批生命周期、权限与审计

升级前唯一pending `apr_408ef6ee58f9` 已超过时间，但仍是懒过期前的pending投影；Grant=0。候选ready前按既有安全生命周期使其expired，Journal恰一条policy.approval.expired，note=daemon_restart，无policy.approval.decided。其他历史审批保持expired；没有新建请求或决定。

最终独立DB和signed-app状态一致：pending=0、Grant总数=0，BrowserSession/ComputerSession/Run/ProviderSession/Host instance均0。没有未用Once、跨Session授权或实际能力执行；不通过执行能力消费来“清理”授权。

Files因主重启失效：remote_ai=false、local_mcp=false，两个类别read均被native_files_grant_required拒绝。未复制、恢复或自动授予旧内存grant/bearer。

## 外部服务保持

原七容器完整ID、镜像、启动时间、运行/健康状态、Config/HostConfig、持久挂载、restart policy一致，没有停止或重启Docker/容器。sub2api 127.0.0.1:8080/health、agy-proxy 127.0.0.1:8787/v1更新前后均HTTP200。

旧Native Files launchd标签仍未加载；主与旧NF override absent/false/true原态不变，控制面凭证引用、YAML和vendor binary摘要不变。没有恢复旧NF、变更授权或清理恢复材料。

## 自动化证据复用与人工边界

复用[修复候选验收](phase3-approval-review-fix-20261015.md)：旧UI真实31.08秒误拒绝复现；修复UI实际30/60/90秒及610.03秒真正过期，Deny/Allow/Revoke、状态变化/失联/重复点击；Swift140项、Go22包非缓存通过/14无测试、审批race两包及独立安全审查。本轮不重复构建或隔离测试，生产只执行上述必要烟测。

| 维度 | 当前状态 |
|---|---|
| C-core工程自动化 | PASS，既有隔离签名/UI/事务回归证据复用 |
| C-core生产工程门 | PASS，精确候选已部署，真实服务/签名/安全检查通过 |
| 生产真人授权 | OPEN，尚未完成有效请求上的Deny、Allow Once→Revoke；本轮未以自动化替代真人 |
| C-widget | OPEN，原生宿主渲染、app-only回调及真人远程审批等不因本机发布关闭 |
| D | 尚不准入，未执行；还需真人闭环、接受分轨边界、旧依赖核对及单独授权 |

真正需要用户参与只有真实生产人类决定及Files本机授权；后续按用户准备情况顺序生成新的合法request-only请求，Deny核实后才生成Allow Once→Revoke，均不重试browser_start，不启动实际能力。常规长时停留、并发、异常、TTL和审计由工程自动化覆盖，不再交给用户反复操作。

Files恢复命令（仅用户在可信Mac终端执行，覆盖当前OS用户范围的广泛文件访问，包括敏感文本）：

```bash
ROOT="$HOME/Library/Application Support/CodeBridge"
"$ROOT/bin/codebridged" files grant \
  -control-socket "$ROOT/run/files-control.sock" \
  -caller remote_ai -confirm-full-access
```

local_mcp保持未授权。

## 故障恢复准备

`rollback/`包含原0689776签名App、Probe、Daemon、原B和已验证一致schema6恢复副本；同卷原App交换位置 `/Applications/.CodeBridge-review-44a4fd5.app` 仍保留。备份严格验签、原App模式/文件权限和B相同，冷副本一致性已实测。**本轮没有故障回滚，不把准备完备声称成新回滚演练。**

若后续授权恢复：先停止候选主/Tunnel及App，确认客户端退出；候选产生的未消费approval-bound Once必须通过管理通路安全终止并独立核验，否则fail closed。恢复原068三件套及原B，保留同一schema6和后续审计，不复活grant/token、不覆盖后续业务DB，不启动旧NF/v3。068支持approvals-only，可按明确恢复范围恢复该模式；不能照搬更旧不支持该参数的发行物。

最终稳定性观测：2026-10-15 22:46:23 +08:00，主/Tunnel PID不变、restarts=0、ready、零pending/Grant/能力执行。部署完成后停止推进，等待真正人类授权；不执行D、不push。

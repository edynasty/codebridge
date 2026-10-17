# 本机审批正式候选生产更新 / C-core 真人验收（2026-10-15）

状态：生产更新 PASS；C-core OPEN（等待真人 Deny、Allow Once、Revoke 和之后的独立 Oracle）；C-widget OPEN，不变。本轮不执行 D、不 push。

## 实际更新

- 源码版本：`06897768110dfaa151d9eb087f70550409e5ab29`；原版本 `13fda230b1e818c25d350ba542995dca8aad3725`。
- 原主/Tunnel PID 53704/53714 已退出；新主/Tunnel PID 72381/72410。
- 使用原 B.plist，SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`，未使用 Installer。原 Tunnel ID 不变，本地仅一个客户端；旧 Native Files 仍 unloaded，控制面凭证/YAML/vendor 摘要未变。
- 原数据库 inode 保留，schema 6，integrity=ok，FK 0；不重新初始化。历史 pending `apr_55cd5f4f7719` 在新主 ready 前到期终止；升级前 Once=0。
- 原 App/Probe/Daemon、B、停 writer 后的 DB 三件套及 Browser 关联目录在受限 rollback 目录中保存并验签/核对一致性。候选恢复须先终止并确认不存在可用 Once，不覆盖后续业务数据，不使用旧 App 的 approvals-only 参数。

| 发行物 | 实装 SHA-256 | CDHash |
|---|---|---|
| CodeBridge.app | `3d4cafa649327631c83406b6244f76c76984a5022f39e508b61a21c3f1ef2e5f` | `66a35e5c2ebb3ae2f181061720a62e6372155071` |
| codebridge-probe | `59494ec76652cf29290d7de067a9a5289c6df94b56bcc2b77e13861afa8448cb` | `9d75d0ea350f83532821f35fc5a3d76e58a801df` |
| codebridged | `b8aae62d98137c208356401f04c1ea2876394d3588da837a46eee45e8542fb83` | `a8819fbc4fc4fa3a0dfed65c3d8daf1ffbb5d170` |

Team HXAV5ALQQG；Apple Development、hardened runtime、secure timestamp、Apple anchor + 精确 Identifier/Team strict/deep 均通过。

## 生产实测

- Runtime health 与 signed-app approval_status 实际成功；diagnostics 调用 approval_status 被 role_forbidden 拒绝。
- MCP initialize、tools/list：remote_ai 32 / local_mcp 29，完整定义与上一正式发行物一致；Widget v2 HTML SHA `f5a4368d149b4a65215910502bf9b584982fe4c938851d3ab29e27ac9b804c81`。
- TCC guard safe=true，Screen/AX/Input 三项 false；Host reporting=false。
- Tunnel 控制面 ok，catalog settled、discovery_complete、startup probe succeeded。same-child MCP 元数据为 unsupported_transport，未标成 PASS；没有把本机检查冒充远程 ChatGPT 渲染。
- Docker 原七容器完整 ID、启动时间、状态/健康、镜像、Config/HostConfig、挂载和 restart policy 一致；sub2api /health、agy-proxy /v1 更新前 HTTP 200，更新后容器健康与配置一致。
- Files 重启后 remote_ai=false、local_mcp=false；两角色 read 均 native_files_grant_required。未自动授予。
- Approvals Only App PID 73841，由 LaunchServices 启动，argv --approvals-only；App event tap 0、Host instance 0、Reporter false。未进行屏幕采集或辅助功能 UI 读取；真实可见模式及无 TCC 提示等待用户确认。

## 真人验收待办

| 操作 | Session | Approval |
|---|---|---|
| DENY | `ses_1e3e410726433d14c3b751a7359175d5` | `apr_1c2aa1ca99bc` |
| ALLOW-ONCE-THEN-REVOKE | `ses_97a35979f76b2906fe3d74ae2413653a` | `apr_73457354d731` |

两独立 Session 属于新建非敏感、只读空根项目；各仅一次 browser_start 请求，均 approval_required / remote_human，未执行能力。隐藏 _meta 不保存到报告或请求证据。截止 20:23:52 +08:00；过期不能批准，不自动新建替代请求。

用户在 CB Approvals Only → Approvals → Refresh 核对完整 Session、来源 remote_ai、渠道 remote_human、操作 browser.browse、profile 资源、截止时间及 Once=300 秒；第一条 Deny，第二条 Allow Once，然后 Refresh → 对应 Once Grant → Revoke unused Once。不要重试 browser_start。用户完成后以 DB/Journal 和 signed-app status 核对拒绝无 Grant、Once 精确范围与 300 秒、唯一撤销/审计、零 live 测试权限及零实际 Browser/Computer/Agent/Provider 执行。

## 已处理的观察器问题

只读预检曾使用错误列名/环境键/health 字段，依据实际 schema/plist/返回合同修正；没有因此修改生产配置。停主后发现本机 Python 只读 SQLite 观察连接未真正关闭，其 WAL/SHM FD 显示 u；关闭观察器连接后仅 Docker VM 的 WAL/SHM 只读 FD，才验证一致副本并安装。没有删除 WAL/SHM、checkpoint 或停止 Docker。

## Files 与阶段边界

Files 必须用户在可信 Mac 本机另行授权；local_mcp 保持 false。C-core 尚不能 PASS；C-widget 保持 OPEN，本机审批不替代远程 Widget 验收。D 需真人闭环、零残留、稳定性与分轨口径接受及独立授权，本轮不进入。

完整受限证据：`/Users/tangxingpeng/Library/Application Support/CodeBridgeReleaseSnapshots/production-approvals-C-core-20261015T200230`。恢复材料保留；真人操作尚未完成，不把初始零 Grant 当最终零残留。

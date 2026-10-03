# Phase 0 最终收尾 — 2026-10-04 / Final Closeout

**本文档是 Phase 0 当前状态的唯一入口。** 历史收尾（[2026-10-02](phase0-closeout.zh-CN.md)、[Phase 0B](phase0b-closeout.zh-CN.md)）为保留的 HISTORICAL 证据，各自带 SUPERSEDED 标注。[English](phase0-final-closeout.md)。

```text
Architecture:               INDEPENDENT_DAEMON_PRODUCTION
Code Signing:                PASS（Apple Development，Team HXAV5ALQQG，strict/deep）
Installer:                   PASS（SecStaticCode 校验 payload，staging 原子安装，
                              每次安装重建 0700 staging，失败回滚）
LaunchAgent Lifecycle:       PASS（launchd 持有，PPID 1，KeepAlive 重启，原子更新）
Host IPC:                    PASS
Peer Authentication:         PASS（Apple-anchored identifier+Team requirement；
                              bundled-daemon 位置策略；绝不基于 path/PID 信任）
DAEMON_COMPUTER_TCC_MUST_BE_NONE: PASS（passive guard 覆盖启动 + 每个执行边界；
                              fail-closed，不只是 health 显示）

APP Screen:                  PASS（真实 SCK 截图 1800×1169）
APP Accessibility:           PASS（TEST_GATE_REFINEMENT：NSWorkspace frontmost → app-scoped AX）
APP Input Monitoring:        PASS（listen-only tap，真实硬件投递）
APP_TCC_BASELINE:            PASS

F2:                          CLOSED（A 三项 ALLOW；C 外部 daemon 三项 DENY 自身路径 subject；
                              D harness 三项 DENY）
F2 persistence:              PASS（App 重启/SIGKILL 重启/同身份更新）
Protected Roots:             SUPPORTED（Documents/Desktop/Downloads，daemon 归属授权，
                              跨重启+更新保持；host_permission_required 指引）

LOCK_UNLOCK:                 PASS
SCREEN_SAVER:                PASS_AS_LOCK_COUPLED
DISPLAY_OFF_AWAKE:           PASS（独立状态；Run/daemon 不中断；经 lock fail-closed）
SYSTEM_SLEEP:                PASS（willSleep/didWake + pmset 交叉证据）
FAST_USER_SWITCH live:       BLOCKED_NO_SECOND_USER
FUS fail-closed model path:  PASS（单元证明：console 变更 → suspend/discard/不自动恢复）

Input Preemption:            PASS
Input Trust Model:           TWO_CLASS_INPUT_TRUST_MODEL
  selfSynthetic  = 自身 PID + 每 session kCGEventSourceUserData marker → 信任
  nonSelfInput   = 其余一切（硬件/第三方/剥离 marker/未知）→ 抢占，fail closed
Secure Input:                 POLICY_GATE PASS + PUBLIC_DETECTION_PATH PASS；
                              LIVE_ENABLE_SECURE_EVENT_INPUT: NOT_RUN_BY_DESIGN
                              （系统级副作用；会降级用户会话）
Production computer.input:    UNAVAILABLE_IN_PHASE_0

Widget Media:                 DEFERRED_TO_PHASE_2_GATE
```

## 门槛分类

- **LOCAL_EXECUTABLE_GATES: PASS** —— 签名、installer、生命周期、peer auth、guard、APP TCC 基线、F2 + 持久性、受保护目录、lock/saver/display-off/sleep、输入抢占安全。
- **ENVIRONMENT_BLOCKED_GATES: FAST_USER_SWITCH（BLOCKED_NO_SECOND_USER）** —— 单用户主机；未创建测试用户、未自行 waiver；fail-closed 模型路径已单元证明。
- **EXTERNAL_HUMAN/CREDENTIAL_GATES: BLOCKED** —— Secure MCP Tunnel（tunnel-client 二进制缺失；daemon `not_configured`；token 文件存在但无已认证 ChatGPT developer-mode surface）与 Real Approval Widget（需人工 UI 操作）。

## Phase 1 就绪

```text
Phase 0 local engineering:     PASS
Phase 0 environment:           PASS_WITH_ENVIRONMENT_BLOCKER（FAST_USER_SWITCH）
Phase 0 external integration:  BLOCKED（tunnel/ChatGPT 凭证 + 人工 UI）
Phase 0 overall:               BLOCKED
Phase 1:                       NOT READY
```

按冻结 roadmap，真实 ChatGPT ingress 与真实 approval widget 是 Phase 0 出口门槛；本地完成不放宽它们。

## 最终生产状态

- 生产 daemon：launchd 持有，PID 75517（PPID 1），`~/Library/Application Support/CodeBridge/bin/codebridged`（外部 realpath），`com.codebridge.daemon` / HXAV5ALQQG，health `ok`，store wired，guard `safe=true`（三项全 false）。
- 最终签名 App：CDHash `f37819b905a664cfe97fdfb81ecbc127c36d59c1`；payload daemon CDHash `785070f68dd0417184cacefbc1244fad9f723779`。
- 无 Phase0C 残留（job/PID/目录已清理）；无 staging 残留；仅保留预期的 `com.codebridge.daemon.plist` LaunchAgent。指向已删除旧路径的过期 TCC 条目可能残留；无害，用户可自行移除。

## 自主收尾审计（2026-10-04）

- **Guard 加固（修复）：** health 改为每次全新 passive 边界检查（原为缓存）；`RunPhase0Probe` 在 daemon 持有任何 Computer 权限时 fail-closed（`host_permission_conflict`），而非仅显示降级 health。测试专用旁路字段已注释；生产绝不设置。
- **Installer 加固（修复）：** 每次安装重建 0700 staging 目录（销毁预置 symlink）；staged 副本签名校验（关闭 payload→目标 TOCTOU）；plist 写入与 bootstrap 失败时回滚到先前二进制。
- **新增 peer auth 测试：** `DaemonLocationPolicyTests` 固化 bundled-daemon 拒绝谓词与 identifier+Team-anchored requirement 形态（绝不基于路径）。
- **新增 FUS 模型测试：** `FastUserSwitchFailClosedTests` —— console 用户变更 → suspend、discard、不自动恢复、fresh-observation 重新获取；session-resign 映射固化。
- **文档：** 历史收尾标注 SUPERSEDED；Secure Input 措辞拆分为 POLICY_GATE/PUBLIC_DETECTION/LIVE_ENABLE_NOT_RUN_BY_DESIGN；fixture 级条目标注（STATE-FIXTURE vs LIVE_API）。
- **Secrets/隐私：** evidence 无凭证模式；产品文档无用户绝对路径；raw evidence 保留观察到的真实路径。
- **Debug surface：** `host.phase0_probe` 仅限 Host-IPC + 环境变量门控（无门控返回 −32601，测试固化）+ guard fail-closed；MCP（remote_ai/local）仅暴露 ping/health（+可选 widget spike）；App acceptance probes 需本地 LaunchServices 标志。

## 验证

`make fmt-check` · `go test ./...`（17 包 ok）· `go vet ./...` · `go build ./...` · `make build-daemon` · `swift build -c release`（0 errors）· `swift test`（24+24，0 失败）· `bash -n` 构建脚本 · `plutil -lint` LaunchAgent · 最终签名重建 + strict/deep 校验 · `git diff --check` clean。

## 提交链

```text
8bcc5ba  Define CodeBridge V2 architecture and migration plan
8d1fcdf  Freeze CodeBridge V2 architecture
702bca2  Build Phase 0 native bridge baseline and blocker evidence
83d2419  Phase 0C: verify external-daemon TCC isolation and amend F2 architecture
630adf6  Implement independent daemon lifecycle for F2 isolation
9a16fca  Close protected-roots gate: SUPPORTED via external daemon Files & Folders grants
c5ded03  Phase 0: validate lock, sleep and user-session fail-closed behavior
18c531c  Phase 0: validate physical preemption and input fail-closed safety
+ 本轮: Finalize Phase 0 local safety and runtime hardening
+ 本轮: Finalize Phase 0 evidence and readiness closeout
```

## 当前剩余阻塞

1. **FAST_USER_SWITCH live 测试** —— 本机无第二真实用户（环境）。
2. **真实 Secure MCP Tunnel E2E** —— tunnel-client 二进制缺失 + 无已认证 ChatGPT developer-mode surface（外部凭证/UI）。
3. **真实 approval widget E2E** —— 需在真实 ChatGPT surface 中人工 UI 操作（外部 + 人工）。

无其他未解决阻塞。所有历史 PHASE_0_BLOCKED / F2 NOT CLOSED / APP_TCC_BASELINE FAIL 发现在 Phase 0C 内解决，并作为 superseded 证据保留。

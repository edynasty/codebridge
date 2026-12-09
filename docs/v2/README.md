# CodeBridge V2 Design

Status (2026-10-18): **architecture frozen; unified production A/B and C-core engineering/production PASS; D-R reversible retirement PASS. Native Pi `read/write/edit/bash/grep/find/ls`, schema 8, and the unified bilingual Full Development Access UX are deployed at exact `f5a618c`; signed isolated grant/restart/revoke, automatic `zh-Hans-CN` localization, settled progress state, and production health PASS. Production has a matching Files+Shell grant pair; final ChatGPT-origin acceptance requires connector refresh into a session with the production MCP mounted. C-widget real-host acceptance remains independently BLOCKED.** Earlier Phase 0/1 documents retain their dated evidence and independent gates.

CodeBridge V2 connects AI clients to the user's real development environment through three first-class domains:

1. **Bridge** — ingress, caller identity, capabilities, project authorization, policy/approval and secrets.
2. **Runtime** — durable sessions, runs, provider sessions, event journal, artifacts and recovery.
3. **Computer** — observation and control of the real desktop with exclusive control and human takeover.

> **Bridge-first architecture, Background-by-default execution, Desktop-on-demand.**

Computer Use is the highest interactive feature priority, and it ships through the same Bridge, Policy and Journal used by files, shell, the background browser and agents. Execution channels and their rules: [Architecture](architecture.md) §5.8; decision rationale: [execution model review](reviews/2026-10-04-execution-model-review.md).

## Documents

Current state:

- [ChatGPT vision screenshot repair — 2026-10-25](evidence/chatgpt-vision-repair-20261025.md) — fixes the MCP adapter dropping model-visible pixels when structured output and `ImageContent` coexisted, and makes observation wait for acknowledged `active` state. Go/Swift/race/unified-smoke verification PASS; not deployed. Real ChatGPT two-frame recognition remains pending a separately approved temporary candidate route.
- [M2 Computer Use candidate — 2026-10-18](evidence/computer-use-m2-20261018.md) — durable principal-bound desktop grants (schema v10) gate every computer verb fail-closed, bilingual Desktop Access window, and the live-run-found preemption-tap fix (dedicated run-loop thread). Real-Mac trust-gated Observe→Action→Observe with physical-takeover preemption and grant-revocation fail-closed PASS at `ca5e1a7`. Not deployed; production remains `f5a618c`/schema 8, and ChatGPT-origin acceptance requires a connector-mounted session.
- [M3 Live Desktop candidate — 2026-10-18](evidence/live-desktop-m3-20261018.md) — Phase 2 live preview: daemon-owned WebRTC transport (pion) with App-owned ScreenCaptureKit+VideoToolbox H.264 and arbiter, UI-only MCP signaling with capability in `_meta`, bilingual live-desktop widget. Real-Mac isolated acceptance: 2.4 MB H.264 / 2132 RTP samples to a separate peer and full Pause/Takeover(controller=human remote)/Resume/Stop arbitration PASS. Not deployed; production remains `f5a618c`/schema 8; real ChatGPT widget host, browser decode, STUN/TURN and Desktop/Mobile remain external gates.
- [Integrated Release candidate — 2026-10-18](evidence/integrated-release-rc-20261018.md) — full Go/Swift/race/vet/build verification, 37-tool MCP discovery with the Pi seven unchanged, and the v8→v10 migration + restore rollback rehearsal all PASS at `2f01c0a`. Strict signed candidate built (Team `HXAV5ALQQG`, strict/deep verified). **Deployed 2026-10-19 with operator approval**: schema 8→10 migration with verified backups, tunnel running, guard safe, Pi seven 7/7 and all 40 tools live, end-to-end MCP health/ping/project_list PASS. Real ChatGPT connector refresh into a new session remains the final external gate.
- [M1 Project Management candidate — 2026-10-18](evidence/project-management-m1-20261018.md) — authenticated Project discovery/registration and caller-owned Session management, schema v9 lifecycle, compact MCP catalog, bilingual native AppKit management, signed real-Mac IPC and restore rollback PASS at `53c4e89`. Not deployed; production remains `f5a618c`/schema 8, and ChatGPT-origin acceptance requires a connector-mounted session.
- [Native Pi seven-tool production release and unified authorization UX — 2026-10-18](evidence/phase3-native-pi-tools-20261018.md) — exact `read/write/edit/bash/grep/find/ls`, schema v8, durable identity-bound Files/Shell trust, atomic Full Development Access grant/revoke, compact bilingual App UX, signed Darwin MCP and restart/revoke PASS. Exact deployed source `f5a618c`; production healthy, automatic `zh-Hans-CN` selection and settled progress UI verified, with one matching Files+Shell grant pair. Final ChatGPT-origin acceptance requires connector refresh into a session with the production MCP mounted.
- [Native Files durable trust delegation candidate — 2026-10-18](evidence/phase3-native-files-trust-delegation-20261018.md) — schema v7 durable principal/path/action grants, signed same-user App ceremony, audit/revocation/restart and restore-based rollback contract. Source candidate only: no deployment, production permission change, real signed-App acceptance or ChatGPT activation claimed.
- [P20 production integration and activation gate — 2026-10-17](evidence/phase3-p20-activation-production-20261017.md) — exact signed `b6a78d5`, manifest `6add45a…`, deployed PASS with original B/Tunnel/schema6 and role disabled; actual Runtime Only/MCP32/29/Journal/TCC acceptance PASS. Zero-inference retained OMP 18.10.0 + current operator model contract and signed isolated role-on projection PASS; restricted activation still needs separate approval. P27 external memory/restart harness PASS; real Developer ID/Keychain remains externally blocked.
- [C-widget formal app disposition and OpenAI support ticket — 2026-10-16](evidence/phase3-C-widget-formal-app-20261016.md) — existing Native Files health works; UI-host delivery for approval results remains unverified. New local diagnostics confirm exact 4f0a6c6/schema6 and safe, idle service; Files both false. No new probe, production request, protocol change or candidate. The ready formal-app support ticket and conditional single human-Deny contract replace the temporary-Probe plan. [Historical entry findings](evidence/phase3-C-widget-tool-entry-verdict-20261016.md) remain evidence, not a new test authorization.
- [Integrated production upgrade — 2026-10-16](evidence/phase3-integrated-production-20261016.md) — exact signed `4f0a6c6` deployed PASS; actual Runtime Only Inspector/inbox, schema6, MCP32/29, v2/v3/v4 and exclusive original Tunnel verified. Files false, Docker/D-R preserved, no rollback. Preparation entries below describe historical runs, not current deployment state; independent external gates remain.
- [Final release gate — 2026-10-16](evidence/phase3-final-release-gate-20261016.md) — new signed `4f0a6c6` GO for a separately approved local maintenance window; fixes proven cached-v2 resource failure via exact backward reads. `2a6de82` is no longer the rollout target. No deployment; C-widget remains BLOCKED.
- [Integrated signed release candidate — 2026-10-16](evidence/phase3-integrated-release-20261016.md) — exact `2a6de82`, safe `--runtime-only` entry, Inspector/history/completion/Follow-up and security patches together; isolated signed PASS, not deployed. [Upgrade and guarded rollback contract](integrated-release-plan-20261016.md). C-widget stays BLOCKED; native ACL analysis and remote CI gates remain OPEN.
- [Read-only native Runtime inspector and local CI gates — 2026-10-16](evidence/phase3-runtime-inspector-20261016.md) — source and isolated signed IPC/AppKit PASS, not deployed; persisted request/final result and sanitized metadata, not full native conversation history.
- [Pinned security gates and source patch baseline — 2026-10-16](evidence/phase3-security-gates-20261016.md) — Go 1.26.9 / x/net 0.60.0, reachable advisories 19→0, exact reviewed secret exceptions and full-race PASS; native Darwin ACL API migration remains OPEN. Production binaries unchanged.
- [Native completion delivery, client Follow-up and intermediate-history contract — 2026-10-16](evidence/phase3-runtime-delivery-20261016.md) — source/isolated signed IPC/AppKit and local browser PASS, not deployed; no new MCP tools, host validation still BLOCKED. Its original reader/UI OPEN status is superseded by the trusted-history evidence below; full native coverage is not guaranteed.
- [Trusted native-history reader and Runtime Inspector — 2026-10-16](evidence/phase3-native-history-20261016.md) — Run-bound signed IPC, source-revision cursors, native roles/tool correlation and explicit partial/unavailable states; three real adapters + isolated signed AppKit PASS, no provider execution or production deployment.
- [C-core engineering closeout](evidence/phase3-C-core-engineering-closeout-20261015.md) — approvals-only, lifecycle, audit and separate genuine human authorization observations.
- [D-R reversible retirement](evidence/phase3-production-D-R-20261016.md) — five-file archive, shared credentials/YAML and production identity retained.
- [C-widget trial disposition](evidence/phase3-C-widget-ChatGPT-trial-20261016.md) — real ChatGPT host BLOCKED; retained candidate `8ea14cf`, no repeated temporary ingress until user readiness.
- [Run Core acceptance](evidence/phase3-run-core-result.md) — durable provider/session/journal implementation and existing acceptance.
- [Single-machine unified Daemon convergence](evidence/phase3-unified-daemon.md) — engineering history; later production A/B/C-core and D-R dispositions above supersede its staged-release status.
- [Phase 3 native file MCP](evidence/phase3-native-files.md) — original independent-service engineering history, not the current production topology.
- [Phase 0 final closeout](evidence/phase0-final-closeout.md) — dated baseline and remaining independent external/environment gates.
- [2026-10-04 execution model review](reviews/2026-10-04-execution-model-review.md) — background/interactive execution boundaries.
- [Architecture closure local smoke — 2026-10-04](evidence/architecture-closure-local-20261004.json) — historical executed verification with explicit limits.
- [2026-10-04 architectural closure review](reviews/2026-10-04-architecture-closure-review.md) — adversarial rationale (authority/crash/replay/IPC install/remote), accepted/rejected/revised/new findings, residual-risk register, verification record.

Design:

- [Architecture](architecture.md) — boundaries, process topology, domain model, Computer safety model, security, decision register.
- [Shell Access and capability authorization](trusted-execution.md) — principal-bound Shell grant, independent Files/Desktop surfaces, Agent/Browser approvals, schema-11 compatibility and rollback. **Backend deployed as `unattended-20261025-632435e` (schema 11); the App no longer has a Trusted Execution configuration window.**
- [Unattended remote desktop](unattended-remote-desktop.md) — display-off capture health, lock-screen security boundary, Apple-authenticated remote graphical sessions, bounded power assertions, diagnostics, rollback, and blocked real-device gates. **Implementation candidate; not deployed.**
- [Provider Contracts](provider-contracts.md) — frozen, internal and deferred contracts; Host IPC.
- [Roadmap](roadmap.md) — Phase 0 spikes, Phase 1 local/remote gates, Computer-first phases.
- [Migration](migration.md) — V1 code disposition, CodexBridge reuse procedure, data migration.

Reviews (historical, superseded by the 2026-10-04 review where they conflict):

- [Kimi K3 Architecture Audit — 2026-10-02](reviews/2026-10-02-kimi-k3-architecture-audit.md) — independent P0/P1 challenge and remediation record.
- [GLM 5.3 Final Freeze Gate — 2026-10-02](reviews/2026-10-02-glm-5.3-freeze-gate.md) — final gate: `READY_TO_FREEZE`, P0=0, P1=0.

Historical evidence (preserved unrewritten; `PHASE_0_BLOCKED` / `F2 NOT CLOSED` statements describe their own runs):

- [Phase 0 implementation closeout](evidence/phase0-closeout.md) — actual checks, per-task results, prerequisites and complete file manifest.
- [Phase 0B blocker closure / signed native acceptance](evidence/phase0b-closeout.md) — genuine signing repaired and signed SMAppService lifecycle passed on 2026-10-03; superseded by the external-daemon topology.

Chinese versions:

- [总体架构](architecture.zh-CN.md)
- [Provider 接口](provider-contracts.zh-CN.md)
- [开发路线](roadmap.zh-CN.md)
- [迁移方案](migration.zh-CN.md)

## Key decisions

- **`codebridged` (Go, per-user LaunchAgent) is the single authority**: MCP ingress, Bridge kernel, Policy, Runtime and the durable store. It is installed **outside** the app bundle from a signed `Contents/Resources/DaemonPayload/` payload and owned by launchd; the daemon MUST hold no Computer TCC grant (`DAEMON_COMPUTER_TCC_MUST_BE_NONE`).
- **CodeBridge.app (Swift) is the native host adapter**: computer engine and InputArbiter, approval UI, notifications, preview media, updater. Only this app holds Computer-related macOS TCC grants; the external-daemon topology and the passive daemon guard enforce that daemon/harness processes are not attributed them.
- **`computer.state` is a narrow acknowledged App→daemon report**: observed host/session state only, capability-negotiated, ordered per `arbiter_instance`, single reporting connection, suspend-on-loss. It never commands input and never authorizes.
- **`TWO_CLASS_INPUT_TRUST_MODEL`**: only selfSynthetic (engine PID + per-session marker) is trusted; all other input preempts and fails closed. The marker is anti-confusion, not cryptographic protection against same-user impersonation.
- **`DISPLAY_OFF_AWAKE` is distinct from system sleep**: runs and the daemon continue; old frames/control fail closed, while observation may recover only from a fresh status-validated non-blank ScreenCaptureKit frame. Input remains disabled until the environment is `available`.
- **Secure MCP Tunnel is [OI]'s `tunnel-client`**, supervised by the daemon; no Manager, no public MCP ingress.
- **Domain model**: Project, Session, Run, ProviderSession, ComputerSession, Event, Artifact. Turn is a correlation field, not an entity.
- **Computer input safety**: every action cites the frame it was planned from; the arbiter validates and injects in one process; physical user input preempts the agent; only a human can resume the agent.
- **Desktop Access is one persistent owner decision, not a per-operation approval**: it is bound to the authenticated endpoint, reused across ComputerSessions until revoked, and independently constrained by macOS TCC, display/app scope, fresh frames, host state, human takeover and emergency stop.
- **No model-visible path can grant permissions.**
- **Phase 1 has two gates**: `PHASE_1_LOCAL_E2E` (local MCP/UI, same Computer safety semantics) and the mandatory final `PHASE_1_REMOTE_E2E` (real ChatGPT → Tunnel → daemon → App → operation under persistent Desktop Access). Neither is claimed by this checkpoint.
- **CodexBridge is an implementation source behind adapters**; audited at `win` / `v1.3.4`, commit `7844bb608a9a4e96ed09c084589b7825db77aa3e` ([upstream evidence](evidence/phase0-upstream.md)). No upstream types or source were imported into CodeBridge's domain, Host IPC or store.

## Architectural rule

Boundaries in the decision register ([Architecture](architecture.md) §19) stay stable while implementations evolve. A new capability is normally a provider implementation or a new tool, not a change to the Bridge kernel or domain model.

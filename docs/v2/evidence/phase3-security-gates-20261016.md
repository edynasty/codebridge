# Phase 3 — 固定版本安全门槛与源码构建基线（2026-10-16）

## 结论

继 [Runtime 检查器与 CI-001/003](phase3-runtime-inspector-20261016.md) 后继续执行已有 CI-002，未把 C-widget 外部阻塞视为项目级停止。

**已完成：**固定版本 `vulncheck` / `staticcheck` / `secrets` Make 入口、Linux analysis/secrets CI jobs、源码 Go 安全补丁及 x/net 更新、49 条本机分析诊断修复和一条仅在 Linux 构建中显现的冗余 helper 修复；全量非缓存测试、全量 race、真实 loopback JWKS/JWT smoke、Darwin no-cgo build、全历史 Secret scan 与反证均 PASS。

**CI-002 尚未整体 PASS：**Darwin ACL 检查的过时 syscall API 告警仍 OPEN；远程 GitHub 作业未运行，required-check enforcement 未修改。Secret scan 已经独立分类、历史原文核验和反证测试关闭；没有忽略全部历史、关闭规则或伪造绿色结果。

**生产未变更。**没有更新已安装 App/Probe/Daemon、重启 Tunnel/Docker、创建生产审批、授予 Files、修改 C-widget、重建保留的 `8ea14cf` 候选或 push。生产五个受保护文件 SHA 与前一证据 baseline 一致；本轮源码检查不是新的生产运行验收。

## 安全补丁依据

初始环境：go.mod `go 1.26.0`，实际执行工具链 `go1.26.5`，`golang.org/x/net v0.58.0`。`govulncheck v1.9.0` 实际报告 19 个可达 advisory，包括 Go 标准库和 x/net HTTP/2 相关问题。这是静态符号可达证据，不等于已证明生产入口可被利用。

最小更新：

- go.mod 最低 Go 版本提高到 **1.26.9**，由原有 auto toolchain 机制选择；没有修改全局 Go 配置。
- x/net 更新到 **v0.60.0**，其他产品架构/权限不变。
- Go checksum 由正常模块工具更新；没有绕过 SUMDB 或使用未验证镜像。

最终 `make vulncheck`：**0 个可达漏洞、0 个已导入包漏洞**。仍有模块级 `GO-2026-5932`：x/crypto/openpgp 不受维护且无修复版本，但本项目没有导入/调用该包；明确保留记录，不宣传“所有依赖完全无 advisory”。

官方依据：

- [GO-2026-6617](https://vuln.go.dev/ID/GO-2026-6617.json)：HTTP/2 HPACK 并发问题；Go 1.26.9 修复。
- [GO-2026-5932](https://vuln.go.dev/ID/GO-2026-5932.json)：不应使用的 OpenPGP 包；当前未导入。

源码更新不会修补已安装的旧二进制。下一次正式签名候选应采用新的构建安全基线并重新履行发行验收；不建议盲目将保留的旧候选直接视为最新安全发布物。

## 分析诊断的最小修复

固定 `staticcheck v0.8.2` 初次本机检查共 50 条：未使用私有声明、无用赋值、等价风格表达式、错误文本大小写/标点及过时 API。

- 删除经可达性分析确认的私有死代码和直接无用 imports；没有删除权限路径、公开 API 或有副作用初始化。
- 删除从未被使用的 Browser pause 常量及说明中的错误保证，未增加或改变 Browser 执行。
- 将 Darwin-only JSON 解析调用直接改为 `json.Unmarshal`，删除不提供严格校验的同名 wrapper；TCC 被动检查和失败行为不变。
- Doctor health 步骤不再保留随后立即覆盖的 headers 赋值。
- ECDSA JWK 导入改用 `ecdsa.ParseUncompressedPublicKey`，保持原有整数坐标/前导零处理；拒绝越界、离曲线和无穷远点，避免手工构造已弃用的 X/Y 公钥字段。
- 其余为等价表达式及内部错误文本修正；没有为通过分析而禁用检查。

新 ECDSA 回归覆盖 P-256/P-384/P-521、填充/去除前导零、真实签名验证、畸形/越界坐标。额外 throwaway 可执行程序经真实 HTTP loopback JWKS → 产品 Verifier → 签名 JWT：3 条合法密钥接受、3 条畸形密钥拒绝；临时 server、密钥与源码夹具退出后移除，不持久化 Token。

## Darwin ACL 告警：精确保留 OPEN

`internal/projectops/native_metadata_darwin.go:25` 使用 `unix.SYS_FGETATTRLIST` 查询文件的扩展安全元数据，防止原子替换静默丢失 ACL；遇到 ACL/异常即 fail closed。`x/sys v0.48.0` 没有暴露等价 libSystem wrapper。

直接替换成 xattr 查询不等价，会损坏现有安全合同；引入 cgo 会改变当前 Darwin `CGO_ENABLED=0` 的完整构建合同。此次不为消除一个告警而改变 ACL 判断、引入动态调用库或加 lint suppression。

结果：

- Darwin native `make staticcheck`：仍准确失败于这一条 SA1019。
- macOS 上以已构建的 native analyzer 分析 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`：**PASS**，没有排除规则或 package。
- 这只证明 Linux 目标源分析，不冒充 Linux 上实际执行 CI。
- `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./...`：**PASS**，原构建合同保留。

后续最小方案是等待/采用受支持的等价 wrapper，或先明确产品 no-cgo 支持合同再迁移；目前无必要触碰生产权限或询问用户执行维护。

## Secret scan 现有事实

Gitleaks 固定版本 **8.30.1**。源码安装依赖下载两次超时后，改用官方 release 二进制，校验官方 GitHub asset SHA-256 后运行；没有使用未校验可执行物。

- 官方 [release](https://github.com/gitleaks/gitleaks/releases/tag/v8.30.1)。
- Darwin arm64 archive SHA-256：`b40ab0ae55c505963e365f271a8d3846efbc170aa17f2607f13df610a9aeb6a5`。
- 初始 `git --all` 扫描 210 commits / 约 9.70 MB，报告 **446** 个匹配（generic-api-key 442、curl-auth-header 4）。
- 报告从生成开始启用 100% redaction；不把匹配数当作真实泄密数，也不在报告中输出疑似凭证正文。
- 两位独立只读安全审查分别覆盖 TCC（406）与其他类（40）；没有发现有证据支持的真实凭证暴露。审查没有 shell，不能独立确认历史字节；父执行者随后对 20 个确切 Git 历史对象只读核验，446 个 match 均存在且值完全落入审查确认的精确非秘密集合，没有把当前源码冒充历史原文。

`.gitleaks.toml` 继承全部默认规则。例外只在指定 rule、精确路径与精确 match/secret 条件 **AND** 成立时生效：数字 TCC msgID、两个已公开 MCP 定义摘要、指定镜像版本/源码 commit、固定授权生命周期说明和 README 明示占位符。不使用全文件/全 commit/通用 SHA 例外。JSON 长日志只匹配单个 match，不按整行豁免。

`make secrets` 固定要求官方 Gitleaks 8.30.1，始终 100% redact、显式 config、忽略内联 allow 注释并扫描全部本地 Git refs。CI 使用完整 checkout 历史、官方 Linux x64 archive 与固定 SHA-256 `551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb`。配置后的初始全历史扫描为 0 finding。

独立临时目录反证 PASS：未列入例外的 TCC 样式仍被发现；普通配置以及两个已允许证据 JSON 的**同一行其他 key** 中，合成高熵 credential-shaped 值仍被检测；准确 README 占位符不报。首次十六进制 digest 形状 canary 被上游默认 hash 过滤排除，修正夹具为 base64 高熵形状后验证；没有放宽配置。所有 canary 无真实身份、无网络、无 Token 授权，目录已移除。

## 验证与受限证据

`~/Library/Application Support/CodeBridgeReleaseSnapshots/security-gates-20261016/`

| 检查 | 真实结果 |
| --- | --- |
| `make ci`（Go 1.26.9 / x/net 0.60.0） | PASS：非缓存全包、fmt、vet、build/package、临时插件 smoke |
| `make test-race` | 全包非缓存 PASS，181.78 秒，无 package 排除 |
| `make vulncheck` | PASS，可达 19→0；未导入 OpenPGP 模块 advisory 单列 |
| native staticcheck | OPEN：仅 Darwin ACL syscall SA1019 |
| Linux-target staticcheck | PASS；不是 Linux CI 实际执行记录 |
| ECDSA HTTP/JWKS executable smoke | PASS：合法 3 / 拒绝 3；无生产连接 |
| Darwin no-cgo 全包 build | PASS |
| `make secrets` / 历史核验 / canary | PASS：已审查精确例外后无 finding；未豁免同路径/同一 JSON 行的其他 credential-shaped 值 |
| 受保护生产/旧候选五文件 | SHA 未变 |

失败证据一并保存：首次 native 50 条诊断、scanner 源码安装超时、直接用 cross-GOOS `go run` analyzer 导致 exec-format error、随后发现并修复 Linux-only 冗余 helper；没有将未执行的后续步骤写成 PASS。

主要文件：`dependency-decision.json`、`govulncheck.log`、`make-vulncheck-final.log`、`staticcheck.log`、`staticcheck-native-final.log`、`staticcheck-linux-target-final.log`、`make-ci-final.log`、`make-test-race-final.log`、`darwin-no-cgo-build.log`、`ecdsa-http-jwks-smoke.log`、`gitleaks-history-redacted.json`。

补充证据：`historical-secret-triage.json`、两位独立审查原文、`gitleaks-reviewed-history-redacted.json`、`make-secrets-final.log`、`secret-canary-result.json`、`secret-canary-redacted.json`；明文疑似凭证和完整历史源文件未写入证据目录。

本轮不存在新的生产部署授权；C-core/D-R 原 PASS 不重开，C-widget 宿主测试保持 BLOCKED/冻结。完整原生中间对话和客户端完成通知仍是独立工程项，不以本次安全工作冒充完成。

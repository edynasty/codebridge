# P27：隔离 Developer ID / Keychain 系统资格计划（2026-10-17）

## 1. 裁决与边界

**状态：本地synthetic memory + 真实双向签名IPC子集已构建、执行并PASS，独立代码安全/生命周期复审无阻断发现；真实系统资格NOT RUN / OPEN。** 详见[本次实测](evidence/phase3-p27-local-harness-20261017.md)。新增入口只在Darwin `_test.go`、独立Swift fixture与`deploy/p27`，不改产品/IPC，不将memory或临时test-job冒充Developer ID/installed externalDaemon/Keychain资格。

关联：[发布就绪裁决](p27-release-readiness-20261017.md)、[Roadmap P27](roadmap.md)、[既有 A01–A20 矩阵](reviews/2026-10-06-browser-contract-detailed-design.md#12-acceptance-matrix-and-gates)。P20 精确候选 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`、manifest `e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9` 不包含本次新增 harness；生产状态以主执行者的生产发布证据为准，本地 harness 不改生产、原 B/Tunnel/Files/Docker。新 acceptance 制品必须另记 source/build/manifest/CDHash；不能把其证据倒填为上述精确候选的实测。

Roadmap 的原文门要求 **Developer ID Application** 经 `build-app.sh` / `DaemonInstaller` 构建和安装**当前 external codebridged**，由该进程跨 LaunchAgent restart 静默读取、更新和删除隔离 item。Apple Development 满足既有单机更新合同，并不满足这个更窄的 P27 身份条件。无需新增 vault、服务、schema、Provider 或 login executor；也不从这个门推导所有本机发布都必须 notarize。

## 2. 源码证明到哪里，缺口在哪里

| 现有组件 / 源码位置 | 实际覆盖 | 不能推断的证据 |
|---|---|---|
| `internal/daemon/keychain_fixture_test.go:183–228`，`TestFixtureKeychainSameIdentityAndNamespace` | opt-in 后由 Go test 进程使用真实 backend；随机 install ID；write/read/list/delete、其他 namespace not-found | 没有 Developer ID 身份校验、安装、外部 daemon、进程重启或 update |
| 同文件 `:230–255` / `:308–336`，OrphanSweep / InstallCoexistence | 直接调用 recovery，own orphan purge、foreign namespace 不 adopt/删除 | 不是已安装 daemon 的实际 startup/restart；testDaemon + 人工注入 store，不证明真实安装 DB 的 install ID |
| 同文件 `:261–306`，CrossIdentityRefusal；helper `:58–177` | 第二个临时编译 helper 读 owner item 必须 exit 2；helper 自建 item 的读成功是正对照 | helper 无显式身份签名/DR 验证；不同 cdhash 的注释不是测得的 ACL 身份差异；owner 是 test binary，不是目标 Developer ID daemon；无 restart/update |
| `internal/daemon/keychain_darwin.go:47–128,253–276` | service 为 `com.codebridge.codebridged.credentials.v1.<install_id>`；所有查询 UI-skip，进程禁止交互；duplicate Write 用 SecItemUpdate；错误仅保留数字码 | 源码机制不是实际 OS ACL/no-prompt 结果；相同 Team 的不同 CDHash 未必代表不同授权身份，应按实测 DR 判断 |
| `internal/daemon/credentialipc.go:69–82,110–173` | app role + hello 签名 + credentials capability + live peer 复验；create/update/delete/list 只返回 metadata | 没有 credential.read IPC；list/revision 成功不证明 Keychain secret 可读或更新后的正文正确 |
| `credentialipc_test.go:17–27` 及 RoundTrip/RoleForbidden/CapabilityMissing/LivePeerUnauthorized | memorySecretStore + 注入 verifier 的 API 合同、revision 与角色负例 | 不是真实签名、ACL、login Keychain 或 no-prompt 测量 |
| `browsercredential.go:214–237,445–527` | backend 用真实 DB StoreInstallID；启动处理 unfinished rows，枚举 own namespace；foreign purge 不在正常启动运行 | 不能把 startup 说成零 Keychain API；恢复失败可留下 cleanup debt，不能仅凭 daemon healthy 判断清理成功 |
| `desktop/macos/Sources/CodeBridgeApp/DaemonClient.swift:158–184` / `CodeBridgeIPC/HostIPCClient.swift` | App 已有 credentials-capability client 与 typed API；菜单 Add/Delete | 没有现成完整自动 qualification CLI；DaemonClient 没有 update wrapper 不等于 daemon 缺 update |
| `cmd/codebridged/main.go:315–403` | `ctl health` / 通用 `ctl call` 存在 | ctl hello 只协商 host/native_host_smoke；`-role app` 不补 credentials capability，也不制造 App 签名；不得用 `-params` 放 username/password |

**已完成的 test-only 安全适配：** 原SecretMaterial/通用错误/helper stdout/stderr失败输出改为固定类别；write/read及negative-read意外成功均Clear；写前登记owned-ref cleanup。cleanup独立记录Delete失败及read-not-found未证实，helper要求read exit3，不吞错误。新增纯内存`TestKeychainFixtureCleanupContract`，覆盖Delete失败仍验证absence、item残留、backend unavailable及返回material Clear；实际race运行5个子例PASS，四个真实Keychain fixtures全部SKIP（未开启opt-in）。此结果不改vault语义/产品字节；表中行号是适配前快照，当前以函数名定位。最终namespace-empty与跨崩溃账本仍属于未来harness，不由进程内cleanup冒充。Clear只是best effort，不宣称Go临时string或C/CF内存已安全擦除。

## 3. 安装冲突的解决合同（不是生产 Installer）

`DaemonInstaller` 已有 `init(supportDirectory:launchAgentsDirectory:label:)`（`:63–76`）可注入隔离路径；但菜单使用 `.shared` 生产默认值。其 plist（`:270–297`）没有 `-tunnel=false`，也没有 `env -i` 包装；子进程可能继承宿主 launchd 环境。当前 B 的“不调用生产 Installer”合同不能被测试规避。

采用 **acceptance-only 隔离安装入口，复用同一个 DaemonInstaller 事务**，而不是点击生产 Install，也不是创建第二套服务：

- 在 signed App 内新增一个受明确 opt-in 和参数白名单限制的资格入口；固定使用随机 run ID 的私有根目录，例如 `~/Library/Application Support/CodeBridge-P27-Qualification/<run-id>`，独立 bin/data/run/logs/staging、独立 LaunchAgents 目录与 label `com.codebridge.qualification.p27.<run-id>`。所有路径 canonicalize，拒绝 symlink/越界和默认生产根/label；外部 executable realpath 不在 `.app` 内。
- 该入口实例化非 shared Installer，复用 payload/staged/installed 的签名校验、同文件系统 atomic swap、rollback、Host IPC health/readiness；不得改变 `.shared` 的行为或默认路径。
- 最小 acceptance 配置需支持私有 LaunchAgent 的固定 `ProgramArguments`：`/usr/bin/env -i HOME <owner-home> USER <owner-user> PATH /usr/bin:/bin:/usr/sbin:/sbin <external-daemon> run -data-dir <private-data> -run-dir <private-run> -log <private-log> -tunnel=false -app-team-id <approved-team> -app-bundle-id com.codebridge.app`。这是 plist argv 序列，不是 shell command。只传列出的非敏感值；无 Provider 配置、无生产 DB/secret/profile 引用。若现有 Installer layout 把 supportDirectory 同时用作 data root，则 private-data 就取该私有 supportDirectory，不引入无必要目录重构。
- 新 App 驱动使用 `CODEBRIDGE_HOSTIPC_SOCKET=<private-run>/hostipc.sock` 指向隔离 socket；`HostIPCPaths.swift` 明确该 override 只选择连接位置，不放松签名。保留真实双向 peer 验证、credentials capability，不使用 allow-unverified、test verifier 或 mock SecretStore。
- Installer 当前 `DaemonLaunchctl.inspect` 在内部执行 `launchctl print` 并解析整段输出（`:362–395`）。资格路径需改为不读 raw launchd 状态的 PID/进程路径证明（已验证 Host IPC health PID + `ps -p <pid> -o pid=,ppid=,comm=` + 代码签名/运行路径校验），并通过目标 job 命令退出状态判断生命周期；不读取或打印 raw `launchctl print`。不能只把原输出隐藏在 artifact 中。此项同样仅设计，交集源码修改由集成者先审定。

**现状缺口：上述 acceptance 入口、隔离 plist 配置和安全 inspector 尚不存在，没有可执行的 `--p27-*` 开关。** 先完成这段小型 harness 接线，再申请执行。若只手工复制 signed daemon + 自写 plist，能作为 backend 辅助证据，但未满足 Roadmap 的 Installer 路径，不能关闭原门。无需修改门文本来绕过 Installer。

## 4. 最小读值 Oracle：必须在目标 daemon 内，不扩大产品 API

现有 App typed `credential.create/update/delete/list` 可复用；缺的是“该已安装 daemon 读到了预期字节”的观测点。metadata list 或 helper 能读不能替代。

建议未来 acceptance-only 的窄 seam 复用 `secretStore()`、`SecretStore.Read/Write/Delete/List`、credential lifecycle 和签名 App IPC，而不发布通用 credential.read：

1. 资格驱动在内存生成 run-scoped 合成 username/password 的 v1/v2；不得放 shell argv、environment、terminal、Journal、报告、错误文本或截图。通过真实 signed App credentials IPC 创建、更新；入口不得接受任意真实 credential ID、namespace 或生产 DB。
2. daemon 内 acceptance 验证只允许该 run 白名单中、由该隔离 DB 创建的 credential ID，调用既有 `Read`，在本进程比较预期值并 Clear；对外只返回 matched 布尔、revision、结果分类、run ID。不得返回值或稳定 secret hash。期望值走受签名校验的私有输入，不落日志；跨 restart 后由仍持有内存值的驱动重新提交，驱动死亡就 fail/inconclusive，不假装重建了预期值。
3. seam 必须编译/打包为明确的 acceptance 制品，默认关闭且不能启用在生产安装；沿用真实 peer/capability Gate。只靠任意可设置的环境开关不能构成生产数据保护边界。未来具体 build-tag/入口/API 名称需在实现时确定，本文件不伪造现成开关。
4. 若要求完全不改变被测 daemon 字节，则当前实现不能提供这个 Oracle；在尚无已授权真实受控 HTTPS secure_fill 接收端的条件下，必须保持该子门 OPEN。不得借助模拟 TLS、memory store 或外部 helper 宣称目标 daemon 已实读。不要为这一步重跑 Chromium/A20；若选择真实 secure_fill 作 Oracle，则需另定已受控 TLS/站点授权且会扩大本次执行合同，不能默认添加。

namespace、orphan、ACL 子用例在同一个 acceptance seam 中复用现有 fixture 的操作顺序：own/foreign service 必须严格来自该 run 的两个新 DB install ID；可在 owner daemon 中为 own orphan ref 写合成 item，再跨重启观察既有 sweep。不是新增 vault 或向模型开放能力。

## 5. 一次性所有者合并授权（全部具备后才开始）

一个明确批准必须同时绑定：

- 新精确 source/build/manifest；Developer ID Application 的预期 Team/Identifier/DR；所有者通过可信本机流程提供所需证书/私钥可用性。不自动创建、导入、导出身份，不读取私钥正文；如果签名所需解锁/确认未在批准中包含则停在构建前。
- 私有根目录、两个 fresh DB/install namespace、唯一 job label、App/external daemon/helper 路径及 SHA/CDHash；仅允许 run-owned 合成 item 的 add/read/update/delete/list；承认 namespace 操作触及真实 login Keychain，但禁止读取已有 secret、全局枚举/foreign purge、改变或锁定用户 login Keychain。
- 隔离安装/bootstrapping、明确一次强制 restart（或同 label kickstart）及后续 cleanup；不包含生产 Installer、生产 job/DB、B/Tunnel/Files、Docker、真实账号或浏览器 daily profile、模型调用、push。
- 第二个已审核的不同代码身份 helper 的构建/签名/执行：明确不同 DR，而非仅不同 CDHash；允许 helper 对 owner item 的**精确 ref**进行拒绝测试，以及对自身隔离 item 的正对照/清理。该 helper 仅复用原 fixture 的 Security 调用，不取得 owner credential 输出。没有获准的有效不同身份时记录 BLOCKED，不能把 not-found 或坏 helper 当 ACL PASS。
- cleanup 负责人、发生 crash/ACL deny/timeout 后保留的路径/非敏感 item 账本和可信本机手动恢复责任；预期 no prompt，出现任何 Keychain prompt 不点击 Allow/Always Allow，立即停止并记 FAIL。
- 证据只含白名单字段（下节）；不得采集原始环境、launchctl print、事件原 tool transcript、secret 正文或原始密码输入。无此合并批准，保持 NOT RUN，不拆成隐含授权。

## 6. 执行顺序与 pass/fail Oracle（未来授权后）

仅执行下面尚缺的系统增量；复用既有测试矩阵，不重跑已有 API/Swift/signed controls/Chromium/A13/A14/P20 D-a/A20 作为新增系统证据。

| 顺序 | 动作 | 必须观测的 PASS 条件 / 否则 |
|---|---|---|
| Q0 前置 | 核对批准、精确 artifacts、有效 Developer ID/Team/DR、私有目录/label、安全 harness 已实现 | 全部匹配；缺身份/授权/harness 为 BLOCKED，绝不开始真实操作 |
| Q1 安装 | signed App 通过隔离 Installer 安装外部副本；启动 job；连接 private IPC | payload/staged/installed SHA 与签名一致；health PID=实际 executable PID、PPID=1、realpath external；只连接隔离 socket，无生产 job 变更；超时/identity mismatch FAIL |
| Q2 restart 前 | create v1；由目标 daemon Read 比较；list metadata；update v2 并再 Read | ready、revision 正确递增，读值 v1/v2 精确 matched；无值输出、无 prompt；metadata 成功但实读失败为 FAIL |
| Q3 restart | 记录 PID1；只重启 own label，等待 bounded health readiness；重新验证签名/路径、相同 DB/install ID；Read v2，update v3，再 Read | PID2 ≠ PID1、PPID=1、同批准签名/路径/namespace；v2/v3 matched，未重新 create/恢复 item 来掩盖丢失；零 prompt。restart 后只读 metadata 不算通过 |
| Q4 namespace | 第二个 fresh DB/namespace B 中读相同 ref、list；在 B 预置自己的 live item；重启 A | B 读 A ref 为 ErrSecretNotFound，B list 不含它；A 不 adopt B；A startup 后 B 自己 Read 仍 matched。仅 metadata 空列表不够；A/B 清理各自拥有 |
| Q5 identity | 对 A 的精确存在 ref，已验证不同 DR helper 尝试 read；helper 自身 item 写/读正对照；A 再 Read 自己 item | foreign read 只接受原 helper exit 2（interaction-not-allowed/auth-failed），exit 0 FAIL、exit 3 not-found/其他错误 INCONCLUSIVE；helper self-read 成功、A 仍成功，零 prompt。不同 namespace not-found 不可代替 ACL refusal |
| Q6 orphan/recovery | 仅 own run namespace 添加无 metadata 的 orphan；重启 A；保留正常 ready item 与 B live item | orphan Read not-found、没有被 adopt；A ready item/B item 仍可读。原测试只直接调用 sweep，本项要求真实 startup；恢复清理错误不是 PASS |
| Q7 delete/收尾 | 当前 revision delete v3；daemon Read not-found；再次 delete 使用 backend 幂等检查（不要求产品删除已删除 row 必须成功）；删除 B/helper 自身 item；最终各 owned namespace List | 全部 refs absent/namespace empty；错误必须保留；metadata lifecycle deleted 单独不足。最后 bootout own job、移除私有 plist/binaries/DB/logs；清理账本 CLOSED |

无 need-to-test 不得锁定 login Keychain。A14 锁定错误分类已有合同覆盖；如所有者另外需要真实 locked-Keychain 行为，应另定不影响日常 login 的隔离 Keychain 合同，不擅自切换 backend 或扩大本次批准。

## 7. 现有命令与缺失命令的精确区分

以下是**未来在批准后**可用的已有 CLI 形态，变量必须来自批准的白名单，不执行 `env`/`printenv`/launchctl 状态导出。此处不是本轮运行记录：

```sh
# 构建输入已有且经批准后：真实脚本现有参数，不使用 unsigned-dev。
desktop/macos/Building/build-app.sh \
  --sign-identity "$APPROVED_DEVELOPER_ID" --team-id "$APPROVED_TEAM" \
  --daemon "$APPROVED_DAEMON_INPUT" --output-dir "$OWN_BUILD_DIR"

codesign --verify --deep --strict "$OWN_APP"
codesign -d -r- "$OWN_INSTALLED_DAEMON"
codesign -dv --verbose=4 "$OWN_INSTALLED_DAEMON"
shasum -a 256 "$OWN_INSTALLED_DAEMON"

# 已有 health CLI：只检查获准的 private socket；不借此写 credential。
/usr/bin/env -i HOME="$HOME" PATH=/usr/bin:/bin:/usr/sbin:/sbin \
  "$OWN_INSTALLED_DAEMON" ctl health -host-socket "$OWN_RUN/hostipc.sock"

# Installer 事务负责 bootstrap；仅需定向 restart/最终卸载时使用 own label。
/usr/bin/env -i PATH=/usr/bin:/bin /bin/launchctl kickstart -k "gui/$OWNER_UID/$OWN_LABEL"
/usr/bin/env -i PATH=/usr/bin:/bin /bin/launchctl bootout "gui/$OWNER_UID/$OWN_LABEL"
```

签名步骤可能联网 timestamp，须包含在未来批准范围；本轮未运行。`OWNER_UID`/HOME/OWN_* 是非敏感已审核参数，不从 raw environment dump 导出。health 输出只保留 PID/status 等批准字段，非整段未知诊断结果。

**目前仍没有命令直接完成系统 Q1 隔离 Installer 配置或 Q2–Q7 externalDaemon 联合驱动。** §10 新增的是 memory backend + 真实签名 IPC + 目标 Daemon 实例内 equality + 同进程 stop/reopen/restart 子集，不是系统 Q3 process restart。原真实 fixture 的 opt-in 仍只有 `CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1`；即使未来运行 `go test ./internal/daemon -run '^TestFixtureKeychain' -count=1` 并设置该 opt-in，owner 仍是 test binary，不能关闭 Developer ID externalDaemon restart 门。不要发明 `--keychain-fixture`、`--p27-qualification` 或用 `ctl call -role app` 充当现成驱动。

## 8. 证据、失败与清理所有权

合并报告逐项记录：run ID、授权引用、source/build/manifest；OS/架构；App/daemon/helper 的路径、SHA、Team/Identifier/DR/CDHash；私有 install ID 与 ref（仅 metadata）、PID1/PID2/PPID、结果分类、耗时/超时、布尔 matched、revision、prompt 观察、cleanup 账本。只有白名单结构化输出进入聊天/文档。值不落盘，不输出 material、稳定密码 hash、完整错误/环境/launchd dump；日志扫描只报固定类别/数量，不打印匹配内容。源码 no-interaction 机制 + 实际成功/拒绝返回 + 人工现场无 prompt 观察共同构成限于本次操作的证据，不推导所有 OS/浏览器模式永久无 prompt。

先在私有 `0700` 根创建无 secret 的账本，登记 namespace/ref/创建者签名/删除负责人；在每次创建**之前**登记可能产生的 ref，使 crash 后仍能找回所有权。A item 由 A identity 清，B 由 B，helper 自身 item 由 helper；不允许 helper 删除 owner item来绕过 ACL。不调用 `PurgeForeignNamespaces`（它会触及其他真实安装）。

- 成功：删除每个 owned item 并读回 not-found、各 namespace 空；停止 own job 后，删除 owned 文件。先 Keychain 清理、后销毁能清理它的 binary/DB/账本。
- 中断/timeout：停止后续操作；保存不含值的账本、所需签名二进制/DB，在批准的隔离范围内重启原身份完成定向清理；不得无限重试或转向生产路径。
- backend locked/ACL deny 导致 cleanup 失败：标为 **CLEANUP_PENDING / FAIL（不能发布）**，列出仅 owned namespace/ref 和负责身份；保留必要工具供所有者可信本机处理。不得将丢弃 Delete 错误、daemon health 或测试进程退出当清理完成。
- secret 意外输出或 prompt：立即 FAIL，停止传播原输出，不复制到报告；不通过重跑洗掉失败记录。

**总门 PASS = Q0–Q7 全部有真实证据 + cleanup CLOSED + 身份/制品完全绑定；任何 SKIP、mock、未安装 test binary、未验证 helper identity、metadata-only read、未完成 cleanup 都不得给 unqualified PASS。** 本计划不会关闭独立 P26 TCC/Local Network/OSCrypt 或凭证事件风险。

## 9. 真正剩余的本地工程

1. **已完成并验证：** 原四个真实fixtures的安全失败输出、material Clear、写前cleanup、Delete/helper错误传播、owned-ref absence Oracle与纯内存回归；独立源码安全复审无阻断发现。跨崩溃持久账本与所有owned namespace最终empty仍需未来资格harness，不由此测试替代。
2. signed App acceptance-only 隔离 Installer 入口及最小配置注入（private paths/label、env -i、tunnel=false、安全进程 inspection），复用现有安装事务，生产 shared 路径不变。
3. §10 test-only typed credentials驱动、目标Daemon实例内布尔Read Oracle、DB reopen、memory namespace/orphan/cleanup子集已验证。真正externalDaemon的编译隔离Oracle、跨进程restart、真实namespace/不同DR helper与crash账本仍缺；不能用保活memory backend冒充进程持久化。
4. Developer ID、真实Keychain及真实产品安装/服务重启仍须一次合并授权。本轮仅在已有本地工程授权内构建、运行并移除独立随机label的临时memory测试job；这不授权生产Installer/LaunchAgent、真实Keychain或产品制品替换。

本轮test-only适配已由主执行者运行`go test -race ./internal/daemon -run '^(TestKeychainFixtureCleanupContract|TestFixtureKeychain.*)$' -count=1 -v`，显式清除真实Keychain/Browser/Provider opt-in：纯内存5子例PASS，真实fixtures4个SKIP，package1.769s。独立review只读，无系统资格执行。产品构建不编译`_test.go`，因此原09c39ea候选身份不变；没有新产品构建或真实Keychain证据。此计划已满足当前P20发布准备所需的资格范围裁决，不为关闭独立系统门而向当前产品增加读secret API。

## 10. 新增本地安全子集：接口、命令与准确剩余门

新增文件（由主执行者完成本地构建、memory race、signed IPC及负例；原始失败保留，不等于真实系统门）：

- `internal/daemon/p27_local_qualification_test.go`：Darwin `_test.go`，正常 `go build ./cmd/codebridged` 不编译。`TestP27LocalMemoryQualification` 直接复用 vault lifecycle；`TestP27SignedCredentialQualification` 仅在显式 `CODEBRIDGE_P27_SIGNED_DRIVER` / `CODEBRIDGE_P27_SIGNED_TEAM` 后，通过真实双向签名 peer 与既有 create/update/delete/list IPC 驱动同一个子集。没有新增 IPC 方法、服务、schema、Provider、executor 或产品 flag。
- `desktop/macos/Tests/SignedCredentialQualificationFixture.swift`：不加入 Package target、不与产品 main 链接的 standalone signed executable。只接受 `--owned-root <fresh canonical cbp27-root>`；没有 socket/id/secret 任意参数入口。通过 root 内 `owner.json` 的 schema/run/nonce/backend/PID/DB install ID/owned credential revision/phase 白名单，以及 private run socket、同 UID、0700/0600、ancestor 非 symlink 检查，限制到本轮 root。signed client 显式 `allowUnverifiedPeer=false`，仅请求 local_ui/credentials，没有 Computer host、AppKit 或自动审批。它是符合 App signing identifier 的 fixture，不冒充完整产品 App bundle。
- `deploy/p27/build-local-qualification.sh`：只在新 `/private/tmp/cbp27-build.*` 中编译独立静态 IPC library、Swift fixture 与 Go test executable，并以显式身份签为 `com.codebridge.app` / `com.codebridge.daemon`；`--timestamp=none` 不请求 timestamp。不调用产品 build-app/Installer，也不触碰已有候选。输出目录由脚本打印；Team 参数只是期望值，实际由 peer 检查及主执行者签名核对证明。不会枚举身份或生成/导入身份。

本地实际动作的完整合同：新私有 root、新 A/B SQLite install ID、A/B 独立 memory backend；create v1 → 目标 `d.secretStore().Read` 比较 v1 → update v2/revision2 → 比较 v2 → stop Daemon / SQLite reopen / 新 Daemon instance startup → 同 install ID 下比较 v2 → update v3/revision3 → 比较 v3 → delete → backend not-found / 幂等 Delete / owned namespace empty。restart 前加入 own memory orphan，startup 后要求 not-found，B 的自有 material 仍 matched；跨 namespace read 必须 not-found。新增 wrong install ID / wrong ref 不触及 backend、wrong expected material 不 matched 的负对照。signed fixture 每次 mutation 还核对前后 metadata list，主测试要求新 nonce 匹配的 bounded receipt，不能以 exit0 代替回执。

Oracle `p27Matched` 只存在于 `_test.go`，不是 IPC/HTTP 入口：要求明确 `*memorySecretStore`、本次 marker、当前 DB install ID、ready row/ref/label/revision 与 private socket/PID 匹配后才 Read，返回单 bool 并 Clear。它不接受任意 namespace；输出不含值或 hash。期望材料由 Go test 的 cryptographic random 生成，v1/v2/v3 仅保留内存，向签名 fixture 的输入走私有 stdin pipe（不走 argv/env/file），fixture stdout 只有固定 metadata receipt，stderr 固定 refusal，父测试丢弃 stderr 且 bounded 捕获 stdout，从不在失败时回显内容。String/编码临时副本不能保证安全擦除，不作虚假承诺。

这里的 memory backend 故意由同一 test process 保持存活，以测试现有 DB/startup 恢复而不碰系统 item；**PID 没变，不是外部进程/LaunchAgent restart，更不是 OS ACL 或持久化证明**。cleanup 在首次写之前登记整个 fresh owned memory namespace；即使 create 的随机 ref 尚未知，失败时也仅枚举/删除该 memory 实例并验证 absence/empty，不触及真实 backend。memory process 死亡后不存在持久系统 item，因此这不是可推广到 Keychain 的 crash 账本方案。

主执行者可运行的精确命令（不是本 agent 的运行记录）：

```sh
# Repo root；只跑本轮 local memory test，不开启任何真实 fixture opt-in。
/usr/bin/env -i HOME="$HOME" TMPDIR=/private/tmp \
  PATH="$APPROVED_BUILD_PATH" \
  go test -race ./internal/daemon -run '^TestP27LocalMemoryQualification$' -count=1 -v

# APPPROVED_BUILD_PATH 是显式审核过、含 go/xcrun 工具的 PATH，不是原环境 dump。
# 仅新 acceptance 制品；身份可为本地已授权 Apple Development，不能关闭 Developer ID 门。
/usr/bin/env -i HOME="$HOME" TMPDIR=/private/tmp \
  PATH="$APPROVED_BUILD_PATH" \
  /bin/bash deploy/p27/build-local-qualification.sh \
  --sign-identity "$APPROVED_LOCAL_IDENTITY" --team-id "$APPROVED_TEAM"

# OWN_BUILD 取上述脚本刚输出的 canonical 新目录；不指向产品候选。
# 先记录实际签名身份/DR/CDHash，再在干净的macOS进程身份/TCC上下文执行。
# env -i仅清理环境，不隔离responsible-process/TCC归属；健康不为ok则STOP。
# 本轮实测使用独立临时launchd test-job；下方是其env-i argv，不保证从Agent父进程直接执行会通过。
/usr/bin/env -i HOME="$HOME" TMPDIR=/private/tmp \
  PATH=/usr/bin:/bin:/usr/sbin:/sbin \
  CODEBRIDGE_P27_SIGNED_DRIVER="$OWN_BUILD/p27-signed-credentials" \
  CODEBRIDGE_P27_SIGNED_TEAM="$APPROVED_TEAM" \
  "$OWN_BUILD/p27-daemon.test" \
  -test.run '^TestP27SignedCredentialQualification$' -test.count=1 -test.v
```

`APPROVED_BUILD_PATH`/identity/Team 都是非敏感已审核输入；不得运行 `env`/`printenv`/raw launchctl print。signed child 的 `cmd.Env` 只有固定 PATH、fresh private HOME/TMPDIR，等价 `env -i`；tunnel=false 固定注入，未启动 Computer、Browser 或模型。测试二进制只选精确 P27 test；不运行整包 signed binary，以免触发其他已有 opt-in。没有真实 Keychain 开关或 backend 切换入口。

**实际临时test-job重现合同：** 在新0700证据目录创建0600 plist，随机label仅`com.codebridge.qualification.p27local.<unique>`，`RunAtLoad=true`、无KeepAlive，ProgramArguments为`/usr/bin/env`, `-i`, 明确的`HOME=...`, `TMPDIR=/private/tmp`, `PATH=/usr/bin:/bin:/usr/sbin:/sbin`, 上述两项`CODEBRIDGE_P27_SIGNED_*`以及刚校验的`OWN_BUILD/p27-daemon.test -test.run ^TestP27SignedCredentialQualification$ -test.count=1 -test.v`。stdout/stderr只到该私有目录。bootstrap仅这个plist到当前gui/UID，限时等待固定PASS/FAIL与exit状态，使用`deploy/launchd/status.py <own-label>`取metadata，最后无论成功失败均bootout这个精确label并核实移除。不读raw launchctl print、不操作production label、不修改TCC、没有服务重启循环。实际环境中直接Agent父进程运行被phase53拒绝；经临时launchd上下文同一健康Gate通过。该证据只确认本次上下文差异，不把所有非ok归因为TCC，也不以env-i宣称TCC隔离。严格保留拒绝，不关闭guard。

Swift物理路径检查采用`Darwin.realpath`，不是会把`/private/tmp`改写为`/tmp`的Foundation convenience API；仍逐ancestor lstat拒绝symlink。失败只返回固定phase数字，父进程不回显子进程数据。该修复是测试夹具兼容性问题，不更改生产路径/授权合同。

独立安全复审需回答：

1. `_test.go` / standalone fixture 是否确实与正常产品构建隔离，没有 secret-read API/环境开关泄入产品？
2. 是否所有运行路径只来自新 root，DB/socket/marker/二进制无 symlink/生产引用；marker 是 ownership guard 而非对恶意 same-UID 进程的沙箱，是否证据如实限缩？
3. 真实 mutual peer 与 live re-verification / credentials gate 是否没有替换成 mock verifier；签名身份/DR 是否是刚构建制品而非生产候选？
4. pipe/transport/error/receipt/cleanup 路径是否可能回显 secret 或稳定 hash；不匹配/错 ref/错 install ID 是否 fail closed 且 Clear？
5. 是否准确区分 memory namespace 与真实 Keychain ACL、Daemon instance restart 与 OS process restart，cleanup 是否在失败后仍记录并验证 owned refs absence/empty？

**准确剩余 prerequisite / OPEN：** 本地memory/真实signed IPC子集已通过；系统链仍缺§3的acceptance-only Installer plist/env-i/tunnel=false与安全inspector注入，以及§4真正外部daemon制品内的编译隔离、own-DB/marker保护的布尔Oracle/私有signed input接线。这些不是现成环境参数，不得执行生产Installer来“试”。memory backend不能跨真实进程restart，必须在获准Developer ID和run-owned Keychain合同后才取得真实持久化/no-prompt/不同DR/cleanup证据；不新增文件落secret的假持久化backend。新增本地资格制品与生产09c39ea严格分开。

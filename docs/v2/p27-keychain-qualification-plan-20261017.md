# P27：隔离 Developer ID / Keychain 系统资格计划（2026-10-17）

## 1. 裁决与边界

**状态：PLAN READY；fixture本地安全适配与纯内存race回归PASS；真实系统资格NOT RUN / OPEN，不是PASS。** 本轮修改test-only fixture与文档，不改产品/IPC；只运行纯内存cleanup回归，四个真实fixtures均确认SKIP。未构建新资格制品、未安装、未操作真实Keychain、未获取签名身份、未重启服务、未执行模型或push。

关联：[发布就绪裁决](p27-release-readiness-20261017.md)、[Roadmap P27](roadmap.md)、[既有 A01–A20 矩阵](reviews/2026-10-06-browser-contract-detailed-design.md#12-acceptance-matrix-and-gates)。P20 精确候选 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`、manifest `e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9` 的无凭证/default-disabled 资格不变；生产 `4f0a6c6`、原 B/Tunnel/Files/Docker 均不动。未来新增 acceptance harness 会形成新的制品，必须另记 source/build/manifest/CDHash；不能把新制品的证据倒填为上述精确候选的实测。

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

**目前没有命令可直接完成 Q1 隔离 Installer 配置、Q2/Q3 daemon 内 read equality、Q4–Q7 联合驱动。** 原真实 fixture 的唯一 opt-in 是 `CODEBRIDGE_RUN_KEYCHAIN_FIXTURES=1`；即使未来运行 `go test ./internal/daemon -run '^TestFixtureKeychain' -count=1` 并设置该 opt-in，owner 仍是 test binary，不能关闭 Developer ID externalDaemon restart 门。不要发明 `--keychain-fixture`、`--p27-qualification` 或用 `ctl call -role app` 充当现成驱动。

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
3. 同一 qualification 驱动接线现有 typed credentials API 与目标 daemon 内受限布尔 Read Oracle、跨 restart 状态及 namespace/orphan/已验证不同 DR helper 负例。最终 harness 变更需独立审查并形成新精确 artifact。
4. 之后才是外部前置：所有者提供 Developer ID 可用性与一次合并执行授权，再跑这份系统增量。上述大型 acceptance seam 需另行审查及绑定精确未来 Developer ID 制品，不为通过本次候选而实现；现有计划不是执行授权。

本轮test-only适配已由主执行者运行`go test -race ./internal/daemon -run '^(TestKeychainFixtureCleanupContract|TestFixtureKeychain.*)$' -count=1 -v`，显式清除真实Keychain/Browser/Provider opt-in：纯内存5子例PASS，真实fixtures4个SKIP，package1.769s。独立review只读，无系统资格执行。产品构建不编译`_test.go`，因此原09c39ea候选身份不变；没有新产品构建或真实Keychain证据。此计划已满足当前P20发布准备所需的资格范围裁决，不为关闭独立系统门而向当前产品增加读secret API。

# P20 生产代码更新最终门禁与本机操作卡（2026-10-17）

后续实际执行：所有者已另行批准本卡精确候选；[生产集成实测](phase3-p20-production-integration-20261017.md)已PASS，原B不变、role继续disabled。本卡以下保留发布前READY/旧PID快照与恢复约束，不再作为当前生产版本状态。

## 1. 裁决

**READY：仅精确候选、原B不变、browser_executor默认disabled的代码更新。** 独立review为READY（受限准备范围）：维护授权、即时预检、恢复路径/身份/空间等前提必须在停主之前落实；停writer后才制作一致冷恢复材料，并在替换发行物之前验证完成。不是生产部署、角色启用或真实凭证资格PASS。本轮没有执行切换。

- 源码 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`。
- `desktop/macos/build/production-release-p20-09c39ea-20261017/manifest.json`。
- Manifest SHA-256 `e16d3f8ff1bc010c34d40ede7f0e19aa723f099c6ab1d76540b4a723eb31d6d9`。
- 逐件SHA/CDHash/Team/Identifier/secure timestamp/Hardened Runtime、strict/deep及bundle逐文件摘要重新核对通过；未重建、未重签。
- 后续改动仅诊断工具、文档、Keychain资格测试夹具，不替换该产品源码/制品。候选仍包含上一轮已修复P27短凭证过滤，不将新test源码冒充已签入制品。
- 复用[集成候选证据](phase3-p20-release-readiness-20261017.md)与[指定DeepSeek证据](phase3-p20-deepseek-native-20261017.md)，没有重复Browser、模型、SIGKILL或basic-host测试。

## 2. 本轮只读生产事实

| 对象 | 实测 |
|---|---|
| 主Daemon / Tunnel | 10019 / 10022；Tunnel唯一、PPID=10019，running、restarts0 |
| App | 10185，精确`/Applications/CodeBridge.app/Contents/MacOS/CodeBridge --runtime-only` |
| 生产版本 | `4f0a6c658b6e89520e0338026ec3acc9e3a413c0` |
| 主库 | schema6、integrity=ok、FK0，inode未变 |
| 执行与权限 | Run/ProviderSession/BrowserSession/ComputerSession/Grant/Policy rule均0；5条approval全expired；6个open Session不是active Run |
| Browser profiles | 5条既有记录，仅统计，不改动 |
| B | SHA `f7bcd9056cf94ecac9e5968b31722d05f81a62dbb717c3cd76115ec1e73d4068`；无agent-browser启用参数 |
| launchd | 当前bootstrap loaded/running，override=enabled（显式false），独立记录不把absent当false |
| TCC | safe=true；Screen/AX/Input均false |
| 共享key/YAML | 仅stat元数据，不读取正文、不计算秘密摘要 |
| 恢复空间 | 同卷检查通过；观测free约142.5GiB，维护前再核对 |

当前签名恢复基线（维护时从实际安装件制作恢复副本，不用旧发布目录代替安装事实）：

| 对象 | 实际路径 | SHA-256 |
|---|---|---|
| App executable | `/Applications/CodeBridge.app/Contents/MacOS/CodeBridge` | `78d8b4e94ff446c8a5fc3339d5bbd7c20e8a9e60713358b93bba5780ee34e23d` |
| Probe | `/Applications/CodeBridge.app/Contents/MacOS/codebridge-probe` | `896a8991884ddc3ade66c70e36b1280b73f6626b4d248a9ec625b03681a23914` |
| 外部Daemon | `~/Library/Application Support/CodeBridge/bin/codebridged` | `72c2c42899f7f8b05937c2d1a8f97a88e75052a9e1b59c51c29e38a55b275a4c` |

以上PID/空闲/权限/空间是观测，不是未来维护窗口免检票。未知writer、活动任务、漂移、签名或授权状态不明均STOP。


本轮额外只读核对5条expired记录各恰好绑定1条`policy.approval.expired`事件；Grant0，不输出Journal payload。完整候选bundle seal也单独执行strict/deep+exact Apple/Identifier/Team requirement通过。当前权限为空不省略将来窗口即时重检。
## 3. 权限与兼容裁决

源码独立核查：普通Agent空role仍走原v1 selector/普通路由；browser-only preparation不改变普通role。legacy/global deny仍适用，新v2 role不能由旧wildcard allow授权；新角色default off。MCP32/29及v2/v3/v4读取完整合同已由实际签名候选验证，不因本轮review重放模型。

Runtime Only保留审批、Inspector、完成收件箱；不创建ComputerEngine/tap/HostStateReporter/Installer。它不是新的OS身份或服务端模式沙箱。原Files、local_ui/remote_human、secure-fill exact-origin/revision与secret.read gate均不放宽。Widget兼容读取不保证旧iframe淘汰或真实ChatGPT渲染；C-widget保持BLOCKED。

**获批窗口的影响必须完整说明：**App退出/重启；Daemon/Tunnel短时中断；startup事务终止所有pending和未终止approval-bound Once（含历史无期限Once）；两类Files内存grant、approval token和runtime-watch token失效。新主不可自动恢复这些权限。当前5 expired/Grant0，但维护时重新枚举。

## 4. 精确本机执行卡（未来批准后，不是本轮执行记录）

### 4.1 固定参数与恢复材料

在独立Mac宿主通道操作；不依赖将重启的Tunnel。执行者填入唯一维护时间生成`RELEASE_ID`，创建同卷0700恢复根，不复用旧事务目录。以下是固定路径，不输出环境：

```sh
REPO=/Users/tangxingpeng/IdeaProjects/me/codebridge-phase-3
ROOT="$HOME/Library/Application Support/CodeBridge"
B="$HOME/Library/LaunchAgents/com.codebridge.daemon.plist"
APP=/Applications/CodeBridge.app
NEW="$REPO/desktop/macos/build/production-release-p20-09c39ea-20261017"
DOMAIN="gui/$(id -u)"
LABEL=com.codebridge.daemon
# RELEASE_ID由本轮维护时间决定；REC仅在获批后创建，umask077。
REC="$HOME/Library/Application Support/CodeBridgeReleaseSnapshots/$RELEASE_ID"
```

不执行`set -x`/env dump。`python3 -B "$REPO/deploy/launchd/status.py" "$LABEL"`只返回白名单状态；不粘贴launchctl print/list<label>或完整参数/配置。当前已知loaded/running+enabled：本次更新和恢复都不调用enable/disable、不引入override entry；再次查询确认三态不变。若未来状态不同，不自动bootstrap一个原来停止/禁用的服务，STOP并据记录修订执行卡。

停主前：冻结Install/Repair/updater、自动App启动和所有数据写入口，确认业务空闲、精确资源归属；若不能建立冻结窗口则STOP。确认三件候选/manifest、实际原安装件、B、shared引用stat、D-R inventory、空间/权限/同卷、签名和独立恢复通道。

### 4.2 停止与一致恢复材料

1. 对已核实的唯一App发正常Quit（可用`osascript -e 'tell application id "com.codebridge.app" to quit'`）；若系统要求额外Automation授权则不代替批准、不强杀，STOP。确认原App PID退出，不能只看到窗口消失。
2. `launchctl bootout "$DOMAIN/$LABEL"`；使用metadata helper确认原job不再loaded，并对记录的Daemon/Tunnel及归属子进程逐一`kill -0`确认退出。PID复用/归属不明则STOP。不停Docker，不bootstrap旧Native Files。
3. 仅在writer-free窗口制作`REC`恢复材料：原App完整签名bundle（含Probe/payload）、原外部Daemon、B原字节、loaded/running/override与文件owner/mode、必要非敏感operator配置及关联profiles/artifacts/客户端state。共享key/YAML只保留原路径与stat，不复制/哈希内容；不备份bearer、token或socket。恢复件SHA/严格签名、关联清单必须逐项成功。
4. SQLite使用`mode=ro`+query_only连接，通过backup API写入`REC/runtime-consistent.db`；对副本检查schema6/integrity/FK和完整授权/Journal。记录原WAL/SHM存在/元数据，不checkpoint、不删sidecar、不复制正在写入的main DB代替一致backup。DB保留原位置；Docker被证实只读FD不单独阻断，未知writer/访问模式则STOP。
5. 原DB与profiles/artifacts不是跨文件事务；关联文件仍可能变更时STOP。冷恢复材料核验完成前不得替换发行物。该backup是事故证据，不是binary rollback默认恢复来源。

### 4.3 同卷受控替换、启动与验收

采用既有生产发布原语，不调用Installer：

- App候选用`ditto`复制到`/Applications/.CodeBridge-$RELEASE_ID.stage.app`；外部Daemon复制到`$ROOT/bin/.codebridged-$RELEASE_ID.stage`。仅在明确同卷、stage不存在且无symlink、候选及恢复材料全部验签后进行。
- App使用既有 `renamex_np(stage, APP, RENAME_SWAP=2)` 原子交换，返回非0立即停止；交换出的旧App随即移入`REC/old/CodeBridge.app`，不在`/Applications`留下另一个可启动旧实例。原Probe随完整bundle交换，不单独混装。
- 外部Daemon使用同卷 `os.replace(stage, "$ROOT/bin/codebridged")`。原Daemon已在`REC/old/codebridged`验签留存；保持外部物理路径及owner/mode。若App成功而Daemon交换失败，按逆序恢复，不启动混合版。
- 每个原语前后记录有限状态`PREPARED / APP_SWAPPED / DAEMON_REPLACED / STARTED / VERIFIED`到0600事务receipt；进程中断后先查已记录状态及实际文件SHA，不盲目重复swap。
- B不改写、override不变；执行`launchctl bootstrap "$DOMAIN" "$B"`。RunAtLoad启动原job；不要再kickstart制造第二次重启。
- 白名单health须为完整09c39ea、PID/PPID/物理执行件一致；schema6、integrity/FK、startup授权终态审计、普通Runtime IPC、TCC与host reporting、32/29完整definition、三个app-only及Widget兼容读取全部符合；ModelPolicy必须disabled。
- 核验原Tunnel唯一、upstream主socket、原ID、control-plane、discovery/catalog/startup probe。same-child元数据若二进制不支持，如实记录，不伪造通过，也不自创停止条件。
- 确认无旧App后：`open -a /Applications/CodeBridge.app --args --runtime-only`。只读实际Inspector/审批/收件箱可达、无Computer/tap/Reporter/Installer/权限prompt。错误/断连不能显示空成功。
- 核验B/共享引用/D-R/原有服务保持，Files两类false；不为验收恢复广泛授权、不创建生产审批、不执行模型/Browser。真实健康恢复不能仅凭launchctl PID宣告。

原子原语来自[既有生产实测](phase3-integrated-production-20261016.md)，本轮未重复交换测试或创建生产stage。本卡不是可不经检查整段粘贴的部署脚本，执行者逐检查点有失败即恢复；不新增发布框架。

### 4.4 精确失败恢复

任何签名/version/config/MCP/TCC/readiness/数据异常，冻结入口，保留受限候选事故证据，停止推进。候选尚可管理时先查所有Run/审批/authority：

- 本次严格disabled且没有新执行/Grant的预期：Runs/Grants0、所有pending已durable expired，旧5条expired与各自Journal绑定保留。若出现未知新权限/执行即超出预期，不能靠删除DB恢复空状态。
- 若存在approval-bound Once，使用已有获授权的signed `approval_revoke`精确终止并核对durable终态/Journal；不得自动批准、实际执行来消耗或SQL墓碑。
- 若出现P20 Run，先Cancel/drain及其Provider/callback/Browser-owned进程，再通过支持且获批的exact management通路终止authority；取消不等于撤销。`browser_delegate_revoke`不是通用撤销API；未pin grant/secret.read/Policy rule没有已定义终止通路时STOP并fail closed。新旧role均off。

安全Oracle完成后：正常Quit候选App、bootout原label，证明候选/Tunnel/子进程退出；不恢复旧Native Files。不修改schema6 DB/WAL/SHM，不恢复pre-release backup来抹掉候选Journal。

从`REC/old/CodeBridge.app`复制到新的同卷rollback stage并验签，以同样RENAME_SWAP换回，保留交换出的候选于`REC/incident/`；从`REC/old/codebridged`复制到同卷stage再`os.replace`恢复。实际旧版必须为完整4f0a6c6及本卡§2摘要；Probe随旧bundle，B仍原字节。若B意外不同，不默认覆盖共享配置，先报告漂移并按明确恢复批准核对`REC`原字节；unknown则STOP。

对本次已记录loaded/running+enabled恢复`bootstrap "$DOMAIN" "$B"`，不调用enable/disable，因此override仍显式false而不是伪造absent。确认旧PID签名/health/schema6、原唯一Tunnel、授权终态及审计、TCC、MCP合同，之后启动旧4f0a6c6的`--runtime-only`。它支持此模式；不得套用历史44a4fd5的approvals-only恢复或v3恢复方案。Files/token不恢复。已执行外部效果不由binary rollback补偿。

## 5. 独立审查及非阻断OPEN项

ExactP20Gate源码/文档/receipt独立review：无确认产品阻断缺陷，ordinary Agent兼容、签名/数据/Runtime/MCP/Widget合同有证据；要求完整列出startup权限失效、即时预检和本机恢复步骤，均已纳入本卡。reviewer未执行测试或生产观察，不能冒充独立实跑。

P27/P26、C-widget、D-b严格比较、远程Linux CI/既有Darwin SA1019、真实Banner/真人观察独立OPEN；不自动升级为本次默认disabled代码更新的硬门，也不被其PASS豁免。Jenkins事件处置见[safe diagnostics](../safe-diagnostics.md)：账户所有者处置，非自动共享服务改动。

## 6. 本轮证据与授权点

受限目录 `~/Library/Application Support/CodeBridgeReleaseSnapshots/p20-production-gate-20261017T113009/`：`candidate-identity.json`、`production-baseline.json`、`production-exclusivity.json`、`recovery-inputs-readonly.json`、`launchd-status.json`、`app-mode.json`及后续review/test汇总。仅stat共享秘密引用；没有读取秘密或原事件tool transcript。

本轮只读预检不是维护窗口重检，也不是备份已制作。**对P20生产代码更新，唯一剩余执行授权是：批准该精确09c39ea+manifest、原B不变且role保持disabled的受控App/Daemon/Tunnel切换，接受§3权限失效并包含§4失败恢复。** 不同时要求开启P27/ModelPolicy、恢复Files或测试Widget。Jenkins账户处置与将来真实Keychain资格分别保留，不将共享凭证轮换暗含进部署批准。

## 7. 本轮针对性验证与收口

- Python metadata诊断5项回归PASS；最终严格override grammar额外拒绝不相关行格式未知，实际主label只读烟测仍返回10019/loaded/enabled，未请求job环境。
- Keychain fixture纯内存cleanup合同5子例在race下PASS，package1.769s；四个真实Keychain fixture明确SKIP。只修测试输出/清理，不关闭P27系统门。
- ExactP20Gate独立最终review READY（限定准备范围，confidence0.94）；DiagnosticContainmentReview对诊断、fixture及最终严格parser均findings=[]，不将源码review冒充实跑。
- 原候选全部文件摘要/manifest不变；新修改只属于诊断工具、test-only安全适配和文档。本轮不新增产品候选、模型/Browser调用、生产审批或临时服务；五份无关工作树文档保留。
- 脱敏事件处置、测试summary、独立review结论已与gate受限metadata证据归档；仅待所有者独立部署授权，非等待普通工程检查。


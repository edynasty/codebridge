# P27 本地 memory / 真实签名 IPC 资格子集（2026-10-17）

## 裁决

**本地工程子集 PASS；真实 Developer ID / Keychain / installed externalDaemon / Installer / 跨进程 restart 仍 OPEN。** 本轮没有新 vault、schema、IPC方法、生产CLI、Provider或权限系统。生产保持已批准的 `09c39ea2bc963f88950c5bf1ec4560b4ec8e080e`，本地资格代码不在其不可变manifest中，不替换签名发行物。

设计与命令见[资格计划§10](../p27-keychain-qualification-plan-20261017.md#10-新增本地安全子集接口命令与准确剩余门)。现场：`~/Library/Application Support/CodeBridgeReleaseSnapshots/p27-local-harness-20261017T121847/`，根0700，日志与回执0600。

## 最小实现

- `internal/daemon/p27_local_qualification_test.go`：Darwin `_test.go`，仅测试构建；复用既有Daemon、vault lifecycle、SQLite、真实signed peer与credentials IPC。明确注入独立memory SecretStore，不可能切到真实Keychain backend；没有产品secret-read接口。
- `desktop/macos/Tests/SignedCredentialQualificationFixture.swift`：独立编译的签名客户端，非Package target、非产品App main。仅接受新owned-root，不接受任意socket/credential/正文参数；校验物理路径、非symlink ancestors、同UID、私有权限、marker、签名/PID/版本/健康状态，再用既有typed API。
- `deploy/p27/build-local-qualification.sh`：只在新私有`/private/tmp/cbp27-build.*`构建静态IPC库、fixture和测试二进制；显式既有Apple Development身份，Team由实际签名要求/双向peer验证，不从命令参数伪造。
- target-Daemon布尔Oracle仅在`_test.go`，要求memory backend、DB install ID、owned row/ref/label/revision、socket/PID一致后才Read；输出bool而非正文或稳定hash。材料为运行时随机合成值，通过私有stdin管道传递，不在argv/env/磁盘或报告中。
- 子进程环境白名单；输出上限4096字节、fresh nonce回执、拒绝未知/尾随数据；错误只返回固定phase数字，不回显raw Error/stdout/stderr。String临时副本不宣称安全擦除。

## 实际验证

1. `go test -race ./internal/daemon -run '^TestP27LocalMemoryQualification$' -count=1 -v`：PASS，package2.809秒，测试1.05秒。
2. 新Apple Development签名`com.codebridge.daemon`测试二进制及`com.codebridge.app`客户端，实际Apple anchor/exact Identifier/Team strict校验与真实相互peer验证；**没有mock verifier或unverified bypass**。
3. 仅本轮随机label临时launchd test-job，`env -i`且无KeepAlive：`TestP27SignedCredentialQualification` **PASS，0.31秒**。结束后bootout该精确label；没有重启生产job。客户端执行create→update→delete/list；Daemon本进程独立Read匹配v1/v2/v3，revision1→2→3。
4. stop旧Daemon实例、关闭并重开同一隔离SQLite、新Daemon实例启动后，原install ID/v2匹配；own orphan被现有startup清除，第二DB/backend的foreign material未改变；delete后not-found、幂等backendDelete、owned namespace最终empty。
5. wrong install ID/wrong ref在接触backend前拒绝，wrong expected material不matched；真正fixture额外四个path/marker负例通过（physical root通过第一关后缺marker拒绝、symlink root拒绝、非0700 root拒绝、malformed marker拒绝），无stdout回执。
6. 同Team但错误签名Identifier `com.codebridge.p27.rejected`的客户端，真实IPC在phase40握手拒绝，未到credential mutation。这个负例的Go test预期FAIL记录保留，分类为成功的身份拒绝，不伪装正例PASS。
7. 干净临时launchd上下文、明确umask022、无真实fixture opt-in的`go test -race ./internal/daemon -count=1` **PASS，181.433秒**；前次umask077失败保留。shell syntax / Go format检查PASS。最终通过的是新测试所在整个daemon包的非缓存race回归，不冒充本轮重跑全仓CI、远程Linux或全量Swift测试。

这里的实例restart **PID不变，memory对象由同一测试进程保活**；不是进程持久化/LaunchAgent服务restart，更不是OS Keychain ACL。临时launchd启动只是本轮干净执行上下文，不是Roadmap要求的Installer安装路径。

## 发现、反证与修正

- 初始真实signed测试被path guard拒绝。独立Swift小脚本实证Foundation `resolvingSymlinksInPath()`将物理`/private/tmp/...`写成`/tmp/...`，与Go物理路径合同不一致。最小修复改为POSIX `Darwin.realpath`精确比较，保留所有ancestor `lstat`、owner/mode、socket/root合同；真实signed IPC随后通过。仅资格fixture改变，非生产修复。
- 加入固定数字失败阶段，不打印含输入的异常。直接从Agent父上下文启动的signed测试在phase53健康状态被拒；没有关闭健康/TCC gate。同一测试在独立临时launchd上下文通过。`env -i`只清理环境，不保证macOS responsible-process/TCC独立；不把任意degraded都推断为同一原因。
- 初次包级race在宿主`umask077`下，原有`TestControlPlaneKeyFileValidation`准备的0644文件实际变0600，故该测试FAIL（仅此一条测试失败，未见race报告）。保留原失败与完整日志；不改产品权限检查或重写该测试，采用独立临时test-job、明确`umask022`的标准单元测试上下文完成后续验证。私有证据目录仍0700，不改变宿主或生产umask/TCC。
- 两个独立reviewer分别审查compile隔离、material/ownership/签名、生命周期/DB/IPC与修复delta，均无代码阻断发现。review不运行测试，不把父执行者回执冒充第二次实跑。文档按review建议写明临时job拓扑和独立系统门。

## 制品、清理和剩余门

本轮制品是**acceptance-only**、`--timestamp=none`，不是新正式App/Probe/Daemon候选，不冒充secure timestamp发行或Developer ID。新制品SHA/CDHash/DR、源码文件摘要与构建/失败/成功记录留在现场；原生产manifest完全不改。

本地可关闭：typed credentials签名链、同实例memory vault读值Oracle、DB reopen/startup恢复、owned-memory orphan/namespace/cleanup、固定失败输出及物理path兼容。

仍需真实系统增量：acceptance-only Installer安全配置/inspection、真正外部Daemon内的编译隔离Oracle/私有signed输入、跨OS进程restart及持久ownership账本；然后才是所有者提供Developer ID可用性和单独批准run-owned Keychain item操作、不同DR辅助身份与定向清理。不能通过文件保存secret模拟持久化，也不以本轮子集证明real-account/no-prompt资格。

本轮没有真实凭证/Keychain item操作、模型请求、Browser/Computer/Agent效果、生产授权改变、Docker变更或push。C-widget保持BLOCKED，Jenkins账户事件保持独立OPEN。

## 最终归档与清理

- 三个仅本轮临时label（signed正例、wrong-Identifier负例、包级race）均通过metadata-only状态核实并bootout，当前未加载。retained stdout明确记录包级race PASS；执行内核中断后未重新跑测试，依据已有输出收集结果并补齐job清理记录。
- 三个新临时build目录全部移入本现场`artifacts/{final,superseded-1,superseded-2}`保存可追溯失败/最终制品；`/private/tmp`无残留cbp27 runtime root。未删除未知归属目录或真实Keychain item。
- `final-acceptance-manifest.json`绑定三份源码摘要及最终制品SHA/CDHash/DR，`job-cleanup.json`、`cleanup-final.json`和`daemon-regression-clean.json`记录结果；所有内容为白名单metadata，不含凭证正文。
- 最终测试二进制SHA：`fde306e1bcf0ecfff901726764065ad7e5d94578d2d301d4af555178d31d525d`；签名客户端SHA：`71e301970ca7ccc680b600e841e07a8d1388c60cb404a4d356bfb49017b3c42d`。它们是单独的acceptance制品，不是09c39ea正式Daemon/App，不以相同Identifier伪装产品构建。


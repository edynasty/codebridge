# Jenkins诊断输出事件与安全诊断整改（2026-10-17）

## 事实与边界

本报告只使用既有脱敏receipt，不重新读取原始工具记录、环境、凭证值或其hash，不调用Jenkins/API探活。

- 已证实：2026-10-17T02:53:57Z前后，直接执行并输出自身隔离job的`launchctl print`时，继承字段`MCP_JENKINS_API_TOKEN`的值进入工具响应。
- 既有受限元数据：`CodeBridgeReleaseSnapshots/p20-release-readiness-20261017T105141/unexpected-inherited-environment-incident.json`。
- 只证实这一字段，不推断其他凭证被输出，也不以没有继续采集为由断言只有一个字段可能受影响。
- 未证实：该值当前有效性、Jenkins账号/权限范围、实际工具记录访问者/保留期限、后续模型payload与外部接收、是否被使用。没有凭证使用或Jenkins操作的新证据；不能声称已排除。
- 来源是操作员诊断通道，不是已确认CodeBridge产品输出漏洞。现有Swift `DaemonLaunchctl.inspect`内部捕获完整job输出，但对UI只返回PID/state/program，失败为固定job-not-found；本轮未找到向UI/工具输出整个environment的产品通路。内部捕获仍是更宽的数据处理面，不借此宣称产品全量日志审计通过。

状态：**潜在凭证泄露OPEN；诊断复发防护已实施，账户处置未完成。** 本轮无Jenkins请求、秘密探活、轮换、配置或共享服务变更。

## 最小整改

1. 新增`deploy/launchd/status.py`：精确label、当前bootstrap无参数`launchctl list`表、GUI域`print-disabled`三态，只返回白名单PID/status/override。完全不请求`print <job/domain>`或`list <label>`，子进程仅最小非秘密环境。
2. 错误、超时与spawn失败只返回固定分类；不转发stdout/stderr、subprocess异常或命令repr。格式未知/target歧义不伪装成功。它是目标格式解析器，不宣称完整验证所有可能的launchctl语法变化；current-context absence不等于全域不存在。
3. 新增5项Python回归，覆盖running/stopped/absent、override准确匹配与三态、unknown/duplicate、合成失败输出及TimeoutExpired不泄露、非法label。实际全部PASS，并实际只读调用当前主label，返回PID10019/loaded/override enabled；没有服务控制。
4. `docs/client.md`及LaunchAgent示例替换原始status dump建议；[safe-diagnostics](../safe-diagnostics.md)固定命令习惯：不输出环境/完整argv/异常内容，不用关键词过滤替代字段白名单，不以把敏感原文藏到artifact代替不采集。
5. 后续隔离job最终exec边界保持`env -i`，不能误认为launchd EnvironmentVariables会清除domain继承变量。无需因此重构生产Provider环境或修改全局launchd。

DiagnosticContainmentReview独立源码复审 findings=[]；只检查指定文件与脱敏receipt，不执行测试、不读取事件值。确认无服务mutation和未证明产品泄露；边界与未知项如上。

## P27测试夹具联动整改

审查未来真实资格准备时，发现原`keychain_fixture_test.go`在失败分支格式化SecretMaterial、忽略Delete/helper cleanup失败。本轮仅修改测试：固定错误类别、不输出material/backend/helper内容，所有已读/已写material Clear，写前登记cleanup，删除失败也验证owned ref absence，并对cleanup不完整判失败。

新增纯内存cleanup合同回归；四个真实Keychain fixtures仍全部在原opt-in之后，未开启真实backend。它不提供Developer ID/installed externalDaemon/restart/ACL的实际系统证明。完整准备合同见[P27资格计划](../p27-keychain-qualification-plan-20261017.md)。所有制品仍以原09c39ea精确候选为准，test-only整改不在其产品字节中制造变更。

## 最小账户所有者操作

通过可信Jenkins/既有凭证管理入口按用途定位受影响绑定（不要把旧值粘回会话），检查权限及近期使用/诊断记录访问；若仍有效，按正常共享服务维护流程更新消费者的安全引用，再撤销旧token。若已失效，记录平台侧失效事实。只需返回“已撤销/已更新依赖/仍待处理”，不提交新旧值、hash或截图中的秘密。

凭证有效性未独立确认，不能替所有者选择立即撤销共享token，也不能自动改运行服务。账户处置不是普通代码更新自动授权的一部分；本事件继续独立OPEN，不要求重跑P20或暂停不相关修复。历史OMP事件单独记录，本轮整改不能关闭它。

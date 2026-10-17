# 安全诊断输出合同

适用于发布预检、隔离测试、支持报告和AI工具会话。只读命令不等于无秘密输出；`launchctl print <job/domain>`可以包含继承环境。

## 默认操作

在仓库根目录执行：

```bash
python3 -B deploy/launchd/status.py com.codebridge.daemon
```

此工具只查询无label参数的`launchctl list`（PID/Status/Label表）与GUI domain的`print-disabled`，输出单一精确label、PID、exit status、override和作用域。不调用`print <job/domain>`、`list <label>`、getenv、环境dump或服务控制。loaded只表示调用进程当前bootstrap context，不外推为其他domain全局不存在；override absent/enabled/disabled是独立信息。失败输出固定unknown原因，不转发stdout/stderr/异常repr。格式未知不得伪装未加载或override absent。

本机Daemon详细健康通过现有`codebridged ctl health -host-socket ...`在内存中选择必要字段；默认只归档version/PID/schema/active计数/Tunnel state及PID/TCC布尔，不把完整工具结果、bearer或路径所指凭证内容直接复制到报告。不要为报告读取token文件；需要协议认证的既有授权检查仅在内存使用，不输出正文或其hash。

## 禁止默认转发的诊断

- `launchctl print <job/domain>`、`launchctl list <label>`的原文及stderr。
- `env`、`printenv`、配置文件全文、进程environment、Cookie、Provider/CI凭证字段。
- `ps e` / 带完整arguments的进程列表、崩溃/异常对象中完整命令及输出。
- `CalledProcessError` / `TimeoutExpired`的repr、`set -x`及包含参数的shell追踪。
- 凭证正文的hash、前后缀、长度对照或“是否有效”探活；这些并非本轮事件处置所需。

白名单投影优于按secret/key等关键词删除：自定义变量名、嵌套环境、未知输出格式都可能绕过关键词过滤。无需开发通用过滤框架或读取秘密来测试过滤器。若真实故障确需更深诊断，先在宿主本机受限内存/文件中形成必要的明确字段，未知值不上传；本合同不授权采集原始凭证。

## 隔离子进程

测试/资格job在最终exec边界使用显式`/usr/bin/env -i`加必要PATH/HOME和合成fixture参数。只写launchd `EnvironmentVariables`不能清除domain继承的其他环境。不要修改production job或全局launchd环境以修复隔离测试。需要已配置Provider的测试单独采用既有受控配置且禁止dump；本轮不进行新推理。

此约束不是产品所有子进程环境清洗重构：Provider/工具的合法环境依赖不能未经评估删除。当前产品App的DaemonLaunchctl仅返回PID/state/program，未证实会将job environment转发；本次事件来源是直接执行并输出完整操作员诊断，不据此推断产品漏洞。

## Jenkins事件处置

2026-10-17一次操作员`launchctl print`隔离job输出包含`MCP_JENKINS_API_TOKEN`值。已确认进入工具响应；有效性、实际Jenkins账号/权限、外部接收范围与是否有后续使用均未证明。本轮只使用已有脱敏receipt，不重新读取值、配置或原始会话，不做Jenkins/API认证请求。

已完成：停止相关隔离job；后续测试clean env；禁止原始dump；添加本工具及合成失效/超时/作用域/override负例；只读本机实跑确认正常输出。不在repo新建秘密备份或扫描账号配置。

仍OPEN：账户所有者在可信Jenkins/凭证管理界面，按既有凭证名称/用途定位该绑定并审查权限和使用记录。若仍有效，先更新受影响客户端所使用的安全存储引用，再撤销旧token；共享服务切换需其既有维护授权，不能盲目立即撤销造成中断。若已失效，记录平台侧失效证据。不要把新旧token粘贴回会话，返回“已撤销/已更新依赖/未完成”即可。

此事件不由gitleaks无命中、P27 redactor修复或已有Provider使用授权关闭；也不自动扩展为无关代码更新的技术阻断。历史OMP事件独立保留。

# C-widget真实ChatGPT临时连接试验（2026-10-16）

状态：**入口预检PASS，等待一次真实ChatGPT调用；C-widget仍OPEN。** 用户已授权本轮独立临时连接和短时HTTPS诊断，不授权生产部署。本文不把工程端预检调用计为真实ChatGPT验收。

## 精确隔离边界

证据根：`~/Library/Application Support/CodeBridgeReleaseSnapshots/C-widget-ChatGPT-trial-20261016T121040/`，0700；配置、日志及访问地址0600。

复用[官方basic-host已验收探针](phase3-C-widget-native-host-probe-20261016.md)的同字节widget.html、bundle、固定工具定义和结果。仅增加临时HTTP入口的访问限制、到期关闭及JSON响应模式；不改变UI资源或工具协议。服务只有widget_probe，返回WIDGET_PROBE_OK/probe_version=1.0.0，无审批、Browser/Computer/Agent、Token、Files授权或业务写入接口。

现有CodeBridge Native Files App、原Tunnel、生产MCP32/29和控制面完全不动。临时应用名称为`CodeBridge UI Probe (temporary 121040)`；应用安装尚未由用户完成，不能虚构App ID。

## 入口与到期保障

- 下载官方cloudflared 2026.10.1 arm64临时执行文件，未全局安装。GitHub官方release资产SHA-256：`647615df99d49cd179ea5e13ef760b9bbfb33630f6ae62f87e33dfadda60adcc`，本机校验相符。实际CLI帮助已核对url、http-host-header、metrics、no-autoupdate、management-diagnostics及grace-period参数。
- Cloudflare Quick Tunnel只转发本轮127.0.0.1探针端口；自身metrics仅监听127.0.0.1，管理诊断关闭。没有将生产Socket、其他端口或目录暴露出去。
- 使用256位不可猜测的精确URL路径作为短期访问凭据；未知路径404，只接受固定MCP方法、widget_probe和固定资源。有效路径每分钟最多180次请求，解析后的body超过32KiB拒绝。没有OAuth/API key或审批Token，ChatGPT连接选择No authentication；完整连接地址只保存在受限文件并直接提供给本轮操作人，不写入Git。
- 租期截止：**2026-10-16 12:44:15.322 +08:00**。不自动续期。
- 独立macOS launchd临时job监督probe/cloudflared，PPID=1、KeepAlive=false；截止或STOP文件触发时先结束入口再停probe。Node本身也独立检查请求deadline并定时退出，即使Agent不在线也不继续服务。
- 新增入口的本地烟测通过：错误路径404、禁止工具403、唯一工具列表200且JSON；4秒短租期Node自行正常退出。未重复既有Widget/basic-host工程测试。
- [Cloudflare官方文档](https://developers.cloudflare.com/tunnel/get-started/quick-tunnels/)说明Quick Tunnel不支持SSE，故使用标准Streamable HTTP的JSON响应；不是剥离MCP字段。邮箱PIN认证需要交互式浏览器，不适用于ChatGPT后台MCP客户端；本轮使用限时不可猜测路径限制访问，不修改任何共享身份。

## 公网实际预检

已通过公开HTTPS地址独立完成：

1. TLS1.3，证书链及hostname正常验证，未跳过验证。
2. initialize、tools/list、resources/list、resources/read、tools/call全部200，JSON响应。
3. sole tool精确为widget_probe；resources/read的HTML与官方宿主通过版本逐字节相同，MIME和renderer URI一致。
4. 工程端调用一次固定成功结果，structuredContent为message=WIDGET_PROBE_OK、probe_version=1.0.0，无isError、无Token/_meta。
5. 公网根路径、/mcp和错误路径均404。

TLS-preflight.json、public-MCP-preflight.json保存证书/合同证据；新入口guard与独立到期烟测见new-ingress-smoke.json。服务日志不记录请求头或完整URL，记录MCP方法、关联ID和固定阶段。预检工具调用基线为**1**；之后真实ChatGPT预期只增加**1**次。工具调用成功本身不等于Widget渲染。

## 唯一用户操作节点

在ChatGPT Web插件管理页创建/安装上述临时名称的自定义MCP连接，使用操作消息中的完整URL，Authentication选择No authentication。不要选择或编辑原CodeBridge Native Files。

新测试会话@选择临时连接，只发送：

> 仅调用此临时应用的widget_probe一次，并显示它返回的组件。不要调用其他应用或重试。

请返回是否出现WIDGET_PROBE_OK卡片，以及卡片中bootstrap/bridge/input/result状态；若失败，返回一次工具结果/错误截图即可，不重新调用。不要求绕过functions.exec。若界面根本不能创建连接或调用，不变更其他设置补偿。

服务端可观察请求和资源读取；真实iframe/Bridge表现必须来自该ChatGPT会话。结果到达后按[已批准的分层判定](phase3-C-widget-native-host-probe-20261016.md)收口，不将预检当真实宿主PASS。到期前未获得有效宿主证据则停止本轮并如实记录。

## 清理合同（待真实操作或到期执行）

入口与probe由租期独立结束；必要时提前创建证据根STOP文件。随后确认两个进程、独立端口和公网原URL不可服务，再bootout本轮临时launchd job。保留脱敏证据，清理不再需要的短期访问配置与运行资源。

若用户创建了临时ChatGPT连接，由用户删除`CodeBridge UI Probe (temporary 121040)`，不删除原应用。未创建连接时不能报告已删除。没有常驻自启动、公开持久应用或生产配置迁移。

## 生产与候选保护

入口准备后只读核对：生产版本44a4fd5、PID52761；Approval5/Grant0，Run/BrowserSession/ComputerSession/ProviderSession均0。原B摘要及8ea14cf候选manifest不变。没有重启生产Daemon/Tunnel/App、修改Docker、恢复Files权限或创建生产审批。

真实ChatGPT结果、故障边界与最终清理状态待本轮唯一真实操作后补充；当前不能写PASS或提前给出生产部署结论。

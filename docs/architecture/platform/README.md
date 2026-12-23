# 入口、配置和外部服务

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 区分进程启动时的选择、服务运行中的状态和适配器可以执行的操作。

先用[入口对照表](entrypoints-and-transports.md)判断这条命令会不会启动查询。`doctor` 可以检查配置，独立 [MCP 服务](../capabilities/mcp.md)可以运行工具，二者都不需要向模型提问。

| 你在查什么 | 从哪里开始 |
|---|---|
| 明明有配置，首次启动仍提示设置 | [首次运行检测](configuration.md#首次启动)与[配置优先级](configuration.md#配置优先级) |
| 模型别名、账号、凭据或回退路线 | [模型与路由](model-providers.md)。提交后切换模型另查[恢复](../runtime/recovery.md) |
| 图片被拒绝、响应截断或用量缺失 | [输入转换与提供方适配器](model-adapters.md) |
| ACP 客户端看到的更新与回放不一致 | [会话、消息与工具事件](acp-adapter.md) |
| 命令退出后还有进程，或 Bash 被隔离策略拒绝 | [服务生命周期与执行策略](runtime-services.md) |
| 引擎已发送通知但界面没有显示 | [通知投递](notifications.md)与[终端显示时限](../tui/README.md#通知生命周期) |

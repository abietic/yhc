# 命令、工具与扩展

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 从发现、可见性和授权分别排查一项能力。

例如，模型没有调用 Bash。先检查[内置工具组](tool-registry.md#内置工具组)，再看这一轮模型收到的工具清单。前两步都通过，才有必要追到[执行路径](../runtime/model-and-tool-execution.md)。

| 现象 | 应核对的事实 |
|---|---|
| `/help` 里没有命令 | [命令注册和入口过滤](commands.md)，以及[插件](plugins.md)是否成功加载 |
| 文件存在，Skill 没有被选用 | [发现、隔离和调用](skills.md)。自动预取另看[预取策略](../runtime/prefetch.md) |
| 工具已注册却没有发给模型 | [可见工具池](tool-registry.md)，包括分组、隐藏规则和当次策略 |
| 请求参数变了，或工具没有执行 | [Hook](hooks.md) 能阻断或重写。核对[权限判断](permissions.md)实际收到的最终动作 |
| 工具来自 MCP | 区分[会话作为客户端和独立服务](mcp.md)，分别检查连接、工具代次和授权 |

新增能力时，先保留一条失败用例。例如只隐藏工具时仍要验证显式构造的调用会进入执行权限检查。

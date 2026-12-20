# Capabilities Architecture

**Status:** current
**Last verified:** 2026-08-07

> **Ownership:** change-oriented index for tools, permissions, hooks, commands, skills, plugins, and MCP

这一组文档说明模型和用户能调用什么，以及调用为什么可能在不同入口表现不同。能力发现、模型可见投影、dispatch 与策略执行是四个阶段。某个类型被注册，不代表每个入口都能调用它。

```mermaid
flowchart TD
    accTitle: 能力从声明到执行的边界
    accDescr: 注册表提供完整执行清单，模型只看到过滤后的投影，调用仍经策略和执行者校验。
    D["声明或配置"] --> R["tools.Registry"]
    R --> P["模型可见 Tool Pool"]
    P --> C["模型工具调用"]
    C --> G["参数、Hook 与权限闸"]
    G --> X["执行者与结果"]
```

## Change routes

| Change | Start here | Required cross-check |
|---|---|---|
| Built-in tool set, precedence, model-visible filtering | [tool registry](tool-registry.md) | [model and tool execution](../runtime/model-and-tool-execution.md) |
| Allow/deny/ask behavior or approval lifetime | [permissions](permissions.md) | [tool registry](tool-registry.md), [TUI README](../tui/README.md) |
| Pre/post tool hooks or async hooks | [hooks](hooks.md) | [query engine](../runtime/query-engine.md), [runtime services](../platform/runtime-services.md) |
| Slash commands and command lifecycle | [commands](commands.md) | [query engine](../runtime/query-engine.md) |
| Skill discovery, loading, activation | [skills](skills.md) | [context assembly](../runtime/context-assembly.md), [prefetch](../runtime/prefetch.md) |
| Plugin roots and contributed features | [plugins](plugins.md) | the owning capability doc for each contribution |
| Agent-side MCP or standalone MCP server | [MCP](mcp.md) | [entrypoints and transports](../platform/entrypoints-and-transports.md) |

## 改动时先沿着四个边界检查

For every capability change, identify all four boundaries: declaration, resolution, model-visible projection, and execution. If one is missing, label the feature partially wired instead of inferring behavior from package reachability.

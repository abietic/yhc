# 能力 · 从声明到执行

**Status:** current
**Last verified:** 2026-08-07

> **Ownership:** 按工具、命令、权限、Hook、Skill、插件和 MCP 定位行为。

同一工具为什么在某个入口可用，换一个入口却找不到？按顺序检查是否发现声明、能否解析、是否对模型可见，以及调用时策略是否允许执行。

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

## 按改动查入口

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

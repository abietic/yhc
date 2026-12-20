# Platform Architecture

**Status:** current
**Last verified:** 2026-08-07

> **Ownership:** change-oriented index for composition roots, configuration, providers, onboarding, notifications, and services

先按入口检查实际创建的对象。比如 `doctor` 可以解析配置，`serve mcp` 可以调度一组工具，两者都无需执行模型请求。

```mermaid
flowchart LR
    accTitle: 各类入口启动哪些服务
    accDescr: 会话入口连接模型运行时和引擎。检查命令读取本地配置。独立 MCP 入口直接提供工具。
    E["入口"] -->|"对话"| R["模型路由"]
    R --> Q["QueryEngine"]
    E -->|"配置检查"| D["本地诊断"]
    E -->|"独立 MCP"| T["工具服务"]
```

## 按入口追踪依赖

| Change | Start here | Required cross-check |
|---|---|---|
| Settings precedence or filesystem locations | [configuration](configuration.md) | affected runtime/capability owner |
| Model aliases, credentials, routing, fallback | [model providers](model-providers.md) | [model and tool execution](../runtime/model-and-tool-execution.md), [budgets and limits](../runtime/budgets-and-limits.md) |
| TUI/plain/headless/ACP/MCP process composition | [entrypoints and transports](entrypoints-and-transports.md) | [runtime services](runtime-services.md), [query engine](../runtime/query-engine.md) |
| Goal exposure in TUI, Plain, dedicated headless, or ACP | [entrypoints and transports](entrypoints-and-transports.md) | [query engine](../runtime/query-engine.md), [ACP adapter](acp-adapter.md) |
| ACP negotiation, projection, replay, or client behavior | [ACP adapter](acp-adapter.md) | [entrypoints and transports](entrypoints-and-transports.md), [sessions](../state/sessions.md), [commands](../capabilities/commands.md) |
| First-run behavior | [onboarding](onboarding.md) | [configuration](configuration.md) |
| Desktop/terminal notifications | [notifications](notifications.md) | [TUI architecture](../tui/README.md), owning entrypoint |
| Background memory, shutdown, resume rebinding | [runtime services](runtime-services.md) | [sessions](../state/sessions.md), [memory directory](../state/memory-directory.md) |

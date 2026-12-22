# 运行时 · 跟踪一次输入

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 从会话提交找到模型调用、工具执行、排队、恢复和结束条件。

追踪一条输入，先看[查询入口](query-engine.md)何时接收它。`QueryEngine` 负责会话，ProjectGraph 决定这一轮经过哪些步骤。工具执行后可能再次调用模型，取消或发生不可恢复的错误时则结束本轮。

```mermaid
flowchart TD
    accTitle: 工具结果何时进入下一轮请求
    accDescr: 收到输入后准备上下文并调用模型。有完整工具调用时进入执行和结果处理，再判断是否继续。回答或终止条件会结束本轮。
    A["提交输入"] --> B["准备上下文并核对额度"]
    B --> C["模型请求"]
    C --> D{"下一步"}
    D -->|"完整工具调用"| E["检查授权并收集结果"]
    E -->|"继续"| B
    E -->|"达到停止条件"| F["结束本轮"]
    D -->|"回答或终止"| F
```

例如，用户取消后仍能看到先前的输出，先核对[工具轮](model-and-tool-execution.md)是否已提交结果，再看[事件归并](../tui/contracts/runtime-events.md)和[持久记录](../state/transcripts.md)。屏幕保留旧输出不能证明工具再次执行。

## 按改动选择入口

| Change | Start here | Check next |
|---|---|---|
| Select a traversal, model-visible tool policy, permission policy or transcript recorder | [Core module composition · 配置示例与时序图](core-module-composition.md) · [Cordis 进度](cordis-progress.md) | [compiled plugins](../capabilities/plugins.md) |
| Turn ordering, events, terminal reasons | [query engine](query-engine.md) | [typed errors](typed-errors.md), [input queue](input-queue.md) |
| Provider call options, streaming, tool dispatch | [model and tool execution](model-and-tool-execution.md) | [tool registry](../capabilities/tool-registry.md), [model providers](../platform/model-providers.md) |
| System/user context or attachments | [context assembly](context-assembly.md) | [prefetch](prefetch.md), [memory directory](../state/memory-directory.md) |
| Context pressure or summary boundaries | [compaction](compaction.md) | [budgets and limits](budgets-and-limits.md), [recovery](recovery.md) |
| Retry, failover, malformed streams | [recovery](recovery.md) | [model providers](../platform/model-providers.md), [typed errors](typed-errors.md) |
| Queued input or interrupt semantics | [input queue](input-queue.md) | [query engine](query-engine.md), [composer contract](../tui/contracts/composer.md) |
| Goal state, continuation, budgets, or Graph tools | [query engine](query-engine.md) | [input queue](input-queue.md), [entrypoints and transports](../platform/entrypoints-and-transports.md) |
| Prefetched memory or skills | [prefetch](prefetch.md) | [context assembly](context-assembly.md) |
| Task/sub-agent execution | [tasks and agents](tasks-and-agents.md) | [model and tool execution](model-and-tool-execution.md) |
| Max turns, token/task/USD/context limits | [budgets and limits](budgets-and-limits.md) | [compaction](compaction.md), [model providers](../platform/model-providers.md) |
| 内置工具的启用与顺序 | [工具分组](tool-groups.md) | [调度策略](scheduling-policies.md) |
| 更换记录后端 | [SQLite 配置与验证](installed-session-storage.md) | [会话存储](../state/README.md) |

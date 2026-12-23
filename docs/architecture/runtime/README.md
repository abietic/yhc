# 一次请求由谁推进

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 按输入、模型、工具和结束条件定位运行时的分工。

[`QueryEngine`](query-engine.md) 管理会话和提交。支持的查询入口共用 ProjectGraph 遍历。排查时先确定最后一次成功提交发生在哪里。

| 最后看到什么 | 下一步查什么 |
|---|---|
| 刚刚输入一条消息 | [输入排队、领取与交付](input-queue.md) · [调度和并发名额](scheduling-policies.md) |
| 请求还没发出 | [上下文顺序](context-assembly.md) · [异步预取](prefetch.md) · [压缩与摘要](compaction.md) |
| 模型已返回工具调用 | [从流式响应到调度](model-and-tool-execution.md) · [工具注册与授权](../capabilities/README.md) |
| 刚启动了子任务 | [任务、执行实例和取消](tasks-and-agents.md) |
| 一轮被中断或要换模型 | [错误分类](errors.md) · [恢复、提交与重试](recovery.md) |
| 任务没有继续 | [调用上限、用量与费用](budgets-and-limits.md) · [Goal 与续跑](goals.md) · [单次查询终态](query-engine.md#完成条件与评测范围) |

要替换策略，先确定[哪些能力能换](modules.md)，再看[配置与 Go 模块装配](composition.md)。更换记录后端见 [SQLite 与恢复验证](../state/sqlite.md)。

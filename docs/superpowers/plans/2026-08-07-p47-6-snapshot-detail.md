# P47.6 从已有快照查看概览和动态

**Status:** historical
**Created:** 2026-08-07
**Completed:** 2026-08-07

> **Ownership:** 保留 P47.6 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P47.6`](../../migration/plans/p47-task-explorer-remediation.md#p476-snapshot-detail-structure) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

概览与活动页签只读取已有快照，并限制展示范围。查看任务状态时无需读入对话、输出文件或调用关系。

## 如何复核

切换概览和动态时检查读取次数。缓存缺项应如实显示，读取完整执行详情由下一步处理。

可对照的回归测试包括 [`TestTUIWorkflowPTY`](../../../internal/tui/pty_workflow_unix_test.go)。

[交付档案](../../migration/history/tui/p47-6-snapshot-detail.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-6-snapshot-detail.md)

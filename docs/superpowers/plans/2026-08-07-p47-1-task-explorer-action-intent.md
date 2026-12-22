# P47.1 确认操作时锁定原执行目标

**Status:** historical
**Created:** 2026-08-07

> **Ownership:** 保留 P47.1 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P47.1`](../../migration/plans/p47-task-explorer-remediation.md#p471-exact-pending-action-intent) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

在 `Ctrl+T` 中发起发送、继续或取消时，记住当时的执行实例与快照。等待用户确认期间，列表刷新可能已经换了顺序。

## 如何复核

打开确认框后刷新列表，让选中行移动。提交仍须指向最初看到的实例，目标失效时不能把操作转给新行。

可对照的回归测试包括 [`TestP471PendingActionIntentCannotRetargetAcrossRefresh`](../../../internal/tui/task_explorer_panel_test.go)。

[交付档案](../../migration/history/tui/p47-1-task-explorer-action-intent.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-1-task-explorer-action-intent.md)

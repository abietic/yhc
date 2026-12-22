# P47.3 切换到正确的子线程

**Status:** historical
**Created:** 2026-08-07
**Completed:** 2026-08-07

> **Ownership:** 保留 P47.3 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P47.3`](../../migration/plans/p47-task-explorer-remediation.md#p473-exact-thread-navigation-target) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

同一 `ThreadID` 可能先后对应不同代的子 Agent。切换入口、引擎校验与界面激活必须认准同一代实例。

## 如何复核

在打开列表和确认切换之间重建子 Agent。旧行失效后应拒绝切换，不能按线程名寻找替代实例。

可对照的回归测试包括 [`TestP314ExplorerActionsConfirmPayloadAndResultIdentity`](../../../internal/tui/task_explorer_panel_test.go)、[`TestCompactModeKeepsPanelCommandsReachable`](../../../internal/tui/responsive_layout_test.go)。

[交付档案](../../migration/history/tui/p47-3-exact-thread-navigation.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-3-exact-thread-navigation.md)

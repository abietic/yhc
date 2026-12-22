# P47.5 筛选任务与切换焦点

**Status:** historical
**Created:** 2026-08-07
**Completed:** 2026-08-07

> **Ownership:** 保留 P47.5 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P47.5`](../../migration/plans/p47-task-explorer-remediation.md#p475-filter-and-focus-navigation) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

把筛选限制在本地列表。明确区分输入框和列表焦点，让键盘操作、鼠标点击与屏幕提示对应同一行为。

## 如何复核

筛选掉当前行后再清空筛选。核对选择和可用操作，不能因为位置相同就把旧操作交给另一项。

可对照的回归测试包括 [`TestTUIWorkflowPTY`](../../../internal/tui/pty_workflow_unix_test.go)。

[交付档案](../../migration/history/tui/p47-5-filter-focus.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-5-filter-focus.md)

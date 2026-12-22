# P47.7 按需加载执行详情

**Status:** historical
**Created:** 2026-08-07
**Completed:** 2026-08-07

> **Ownership:** 保留 P47.7 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P47.7`](../../migration/plans/p47-task-explorer-remediation.md#p477-lazy-execution-detail) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

用户打开对话、输出或调用关系页签时，才为选中的执行实例发起有限读取。概览和动态继续使用已有快照。

## 如何复核

在读取期间切换到另一代执行。晚到的详情不能覆盖新选择，也不能按相同线程名改查另一代实例。

可对照的回归测试包括 [`TestTUIWorkflowPTY`](../../../internal/tui/pty_workflow_unix_test.go)。

[交付档案](../../migration/history/tui/p47-7-lazy-execution-detail.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-7-lazy-execution-detail.md)

# P47.2 按工作项判断能否结束

**Status:** historical
**Created:** 2026-08-07
**Completed:** 2026-08-07

> **Ownership:** 保留 P47.2 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P47.2`](../../migration/plans/p47-task-explorer-remediation.md#p472-workitem-scoped-settlement) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

同一工作板上可以有多个独立的 `WorkItem`。决定某一项能否进入终态时，只核对与它关联的执行实例。

## 如何复核

让另一项保持运行或缺少执行记录，目标项仍应能独立结束。反过来，本项还有未结束的执行时必须阻止结算。

可对照的回归测试包括 [`TestP472TerminalSettlementUsesExactWorkItemLinks`](../../../engine/internal/workboard/execution_links_test.go)。

[交付档案](../../migration/history/tui/p47-2-workitem-scoped-settlement.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-2-workitem-scoped-settlement.md)

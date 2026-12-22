# P49 默认开启 Goal，允许省略预算

**Status:** historical
**Created:** 2026-08-07
**Completed:** 2026-08-07

> **Ownership:** 保留 P49 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P49`](../../migration/plans/p49-goal-default-unbudgeted.md#atomic-implementation-boundary) · [当前文档 · 查询引擎](../../architecture/runtime/query-engine.md)

在受支持的 TUI 和 Plain 入口中，已保存的根会话在未指定开关时默认启用 Goal。创建目标可以省略 token 预算，恢复后仍保留这一选择。显式预算必须为正数。

## 如何复核

无头 Goal 仍须设置正数的进程续跑上限。ACP 仍需协商能力并显式请求继续。

分别恢复省略预算和指定正预算的目标。不能把前者解释成预算耗尽，也不能在继续时丢掉后者的上限。

可对照的回归测试包括 [`TestP294GoalUsageKeepsExactAttemptAttribution`](../../../engine/goal_usage_test.go)、[`TestP49LegacyPendingGoalUsageAdmissionRemainsUnavailable`](../../../engine/goal_persistence_test.go)。

[交付档案](../../migration/history/runtime/p49-goal-default-unbudgeted.md) · [验证记录](../../migration/verification/p49-goal-default-unbudgeted.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p49-goal-default-unbudgeted.md)

# S4 约束模块依赖与缺陷排查

**Status:** historical
**Created:** 2026-08-08
**Completed:** 2026-08-09

> **Ownership:** 保留 S4 当时的实现取舍与复核方法。

[实施记录](README.md) · [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md)

把存量依赖和新增越界分开检查。缺陷排查先固定可复现的失败，再决定回归测试应落在哪个模块。

当时完成的是新增依赖检查和缺陷排查。产品模块的验收仍需获准的实际改动来证明行为保持不变。

## 如何复核

比较基线与新增依赖，确保既有债务不会掩盖新问题。长时间探测需要明确停止条件，并保留可复查的最小复现。

可对照的回归测试包括 [`TestScenarioInterruptionDuringToolExecutionPropagatesCancellation`](../../../engine/query_scenario_test.go)、[`TestP234aRestoreStagingCommitAbortRace`](../../../engine/restore_staging_test.go)。

[测试策略](../../contributing/testing-strategy.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s4-defect-boundaries.md)

# P50.1 重建动作后复核权限版本

**Status:** historical
**Completed:** 2026-08-07
**Created:** 2026-08-07
**Source snapshot:** `origin/master` at
`de74294b29f40d19bfd0e37f09889bd6f8037d90`

> **Ownership:** 保留 P50.1 当时的实现取舍与复核方法。

[实施记录](README.md) · [权限结算、耗时统计与审计写入](../specs/2026-08-07-permission-remediation-design.md#修复一-重建动作后复核权限版本) · [当前文档 · 授权策略](../../architecture/capabilities/permissions.md)

批量结算时，首次检查与动作重建之间仍可能发生外部策略修改。重建后的动作必须再次与预期版本核对。

## 如何复核

在两个步骤之间主动改变权限策略，确认引擎不会把这次外部写入视为同一批次的正常更新。

可对照的回归测试包括 [`TestP501ProjectGraphRejectsPolicyMutationBetweenCheckAndRebuild`](../../../engine/graph_hitl_test.go)、[`TestACP_ProjectGraphSerializesDistinctExactAllowAlwaysDecisions`](../../../server/acp/agent_test.go)。

[交付档案](../../migration/history/runtime/p50-1-project-graph-revision-fence.md) · [验证记录](../../migration/verification/p50-1-project-graph-revision-fence.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p50-1-project-graph-revision-fence.md)

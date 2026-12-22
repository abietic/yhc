# P50.2 只统计真正发生的评审耗时

**Status:** historical
**Completed:** 2026-08-08
**Created:** 2026-08-07
**Source snapshot:** `origin/master` at
`de74294b29f40d19bfd0e37f09889bd6f8037d90`

> **Ownership:** 保留 P50.2 当时的实现取舍与复核方法。

[实施记录](README.md) · [权限结算、耗时统计与审计写入](../specs/2026-08-07-permission-remediation-design.md#修复二-只统计实际发生的评审耗时) · [当前文档 · 授权策略](../../architecture/capabilities/permissions.md)

延迟样本只计入实际尝试评审并留下终态结果的事件。跳过评审的请求会稀释延迟分布。

## 如何复核

混入未尝试和缺少终态的事件，重新计算样本数、p50 与 p95。三个结果必须使用同一组样本。

可对照的回归测试包括 [`TestBuildReviewAuditReportDecisionMetrics`](../../../engine/permission/review_audit_report_test.go)。

[交付档案](../../migration/history/runtime/p50-2-reviewer-latency-denominator.md) · [验证记录](../../migration/verification/p50-2-reviewer-latency-denominator.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p50-2-reviewer-latency-denominator.md)

# P46.2 切换模型时如何收尾与提示

**Status:** historical
**Created:** 2026-08-06

> **Ownership:** 保留 P46.2 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P46.2`](../../migration/plans/p46-model-failover-repair.md#p462-observable-attempt-discard-and-switch) · [当前文档 · 模型路由](../../architecture/platform/model-providers.md)

过载重试可能已经产生流式事件。引擎先处理失败尝试，再只发一次安全的切换提示，最终回答仍由成功的尝试决定。

## 如何复核

检查丢弃事件和切换提示的先后顺序。提示可以出现在界面，不能混入可重放的助手正文。

可对照的回归测试包括 [`TestP294OverloadRetriesThenSwitchesThroughOneCoordinator`](../../../engine/query_fallback_test.go)、[`TestP462PlainFallbackNoticePTY`](../../../cmd/yhc/cmd/p46_2_failover_notice_pty_unix_test.go)。

[交付档案](../../migration/history/runtime/p46-2-observable-failover.md) · [验证记录](../../migration/verification/p46-2-observable-failover.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-06-p46-2-observable-failover.md)

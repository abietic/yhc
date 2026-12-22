# P46.1 备用模型能否装下完整请求

**Status:** historical
**Created:** 2026-08-06
**Completed:** 2026-08-06

> **Ownership:** 备用模型的上下文容量判断与回归场景。

[实施记录](README.md) · [`P46.1`](../../migration/plans/p46-model-failover-repair.md#p461-complete-prompt-footprint-admission) · [当前文档 · 模型路由](../../architecture/platform/model-providers.md)

只计算对话消息会漏掉系统提示和工具定义。备用路由还没构建时，先用同一份不可变请求估算总占用，再与候选模型声明的上下文窗口比较。

## 如何复核

让消息单独能放下，加上工具定义后超限。该候选应被跳过，不能为了重试而截短用户输入。

可对照的回归测试包括 [`TestP461CompletePromptFootprintSkipsSmallerContextCandidates`](../../../engine/query_fallback_test.go)、[`TestResolveFailoverChainIsDetachedOrderedAndAdmissionAware`](../../../engine/provider/role_resolver_test.go)。

[交付档案](../../migration/history/runtime/p46-1-complete-prompt-footprint.md) · [验证记录](../../migration/verification/p46-1-complete-prompt-footprint.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-06-p46-1-complete-prompt-footprint.md)

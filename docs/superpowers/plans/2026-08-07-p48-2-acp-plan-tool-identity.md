# P48.2 贯通计划工具与权限请求的标识

**Status:** historical

> **Ownership:** 保留 P48.2 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P48.2`](../../migration/plans/p48-acp-boundary-remediation.md#p482-plan-tool-call-identity) · [当前文档 · ACP](../../architecture/platform/acp-adapter.md)

把引擎签发的工具调用标识贯穿 ACP 的 Plan 开始事件、每一次权限请求和唯一的终态更新。

## 如何复核

让一次调用触发多轮权限确认。客户端应能将它们归到同一次调用，且最终只收到一次结束事件。

可对照的回归测试包括 [`TestACPProjectGraphPlanDecisionUsesProductionResolver`](../../../server/acp/agent_protocol_test.go)。

[交付档案](../../migration/history/runtime/p48-2-acp-plan-tool-identity.md) · [验证记录](../../migration/verification/p48-2-acp-plan-tool-identity.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-2-acp-plan-tool-identity.md)

# P48.5 移除私有 ACP 会话迁移接口

**Status:** historical
**Completed:** 2026-08-07

> **Ownership:** 保留 P48.5 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P48.5`](../../migration/plans/p48-acp-boundary-remediation.md#p485-remove-private-session-migration) · [当前文档 · ACP](../../architecture/platform/acp-adapter.md)

撤下 `_session/export` 和 `_session/import`。这两条私有扩展绕开了受支持的会话处理边界。

## 如何复核

两种调用都应按未知扩展返回，且没有导入、导出等副作用。常规会话操作需要单独回归。

可对照的回归测试包括 [`TestExtensionHandlerRemovedSessionMigrationMethodsReturnMethodNotFound`](../../../server/acp/agent_protocol_test.go)、[`TestACP_DeleteSession`](../../../server/acp/agent_session_test.go)。

[交付档案](../../migration/history/runtime/p48-5-remove-private-session-migration.md) · [验证记录](../../migration/verification/p48-5-remove-private-session-migration.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-5-remove-private-session-migration.md)

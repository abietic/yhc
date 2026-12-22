# P48.1 从正确的项目根目录删除 ACP 会话

**Status:** historical
**Completed:** 2026-08-07

> **Ownership:** 保留 P48.1 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P48.1`](../../migration/plans/p48-acp-boundary-remediation.md#p481-observed-session-root-delete) · [当前文档 · ACP](../../architecture/platform/acp-adapter.md)

连接可能先后访问多个项目。删除非活动会话时，优先使用进程已确认的会话与规范项目根目录的对应关系。

## 如何复核

相同会话标识对应多个根目录时停止删除。完全未知的标识仍须满足默认根目录下重复删除的约定。

可对照的回归测试包括 [`TestACPDeleteSessionUsesObservedCrossCWDSessionRoot`](../../../server/acp/agent_session_test.go)。

[交付档案](../../migration/history/runtime/p48-1-acp-session-root-delete.md) · [验证记录](../../migration/verification/p48-1-acp-session-root-delete.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-1-acp-session-root-delete.md)

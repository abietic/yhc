# P48.3 让 ACP 回放保留字符串类型

**Status:** historical
**Completed:** 2026-08-07

> **Ownership:** 保留 P48.3 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P48.3`](../../migration/plans/p48-acp-boundary-remediation.md#p483-string-tool-raw-output) · [当前文档 · ACP](../../architecture/platform/acp-adapter.md)

工具输出即使看起来像 JSON，也应把脱敏后的原文作为字符串交给 `rawOutput`。取消回放路径单独猜测类型的处理。

## 如何复核

分别比较实时事件与恢复后的事件。对象、数组和数字外形的文本都应保留字符串类型及相同内容。

可对照的回归测试包括 [`TestP234bACPReplayProjectionPreservesOrderBytesAndToolFacts`](../../../server/acp/replay_test.go)。

[交付档案](../../migration/history/runtime/p48-3-acp-string-raw-output.md) · [验证记录](../../migration/verification/p48-3-acp-string-raw-output.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-3-acp-string-raw-output.md)

# P48.4 统一 MCP 环境变量名的比较规则

**Status:** historical
**Completed:** 2026-08-07

> **Ownership:** 保留 P48.4 当时的实现取舍与复核方法。

[实施记录](README.md) · [`P48.4`](../../migration/plans/p48-acp-boundary-remediation.md#p484-os-aware-mcp-environment-identity) · [当前文档 · ACP](../../architecture/platform/acp-adapter.md)

ACP 校验、配置指纹和 stdio 子进程环境合并共用一套按操作系统区分的键名规则。

## 如何复核

对只差大小写的两个键，分别检查重复键判断、指纹与最终环境。Windows 与区分大小写的平台应各自保持一致。

可对照的回归测试包括 [`TestCanonicalEnvironmentKeyForOS`](../../../engine/mcp/environment_test.go)、[`TestInheritedEnvironmentWithOverlay`](../../../engine/mcp/stdio_transport_unix_test.go)。

[交付档案](../../migration/history/runtime/p48-4-mcp-environment-identity.md) · [验证记录](../../migration/verification/p48-4-mcp-environment-identity.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-4-mcp-environment-identity.md)

# 协商 ACP 与 MCP 的兼容名称

**Status:** historical
**Created:** 2026-08-09
**Completed:** 2026-08-11

> **Ownership:** 协议名称的切换与旧客户端兼容测试。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#acp-selects-one-goal-namespace-per-connection) · [当前文档 · 运行入口](../../architecture/platform/entrypoints-and-transports.md)

ACP 与 MCP 对外使用 YHC 身份。每条 ACP 连接只协商一种 Goal 命名空间，由同一套运行时处理新旧名称。

## 如何复核

分别连接新旧客户端，确认一次调用只产生一份结果。名称兼容不能改变 Goal 或 MCP 的执行语义。

可对照的回归测试包括 [`TestYHCACPGoalNamespaceNegotiationMatrix`](../../../server/acp/goal_extension_test.go)、[`TestMCPServerInitializeDeclaresYHC`](../../../server/mcp/server_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-protocol-compatibility.md)

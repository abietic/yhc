# 让根目录指令跟上查询实现

**Status:** historical
**Created:** 2026-08-07

> **Ownership:** 根目录 Agent 指令的更新与职责检查。

[实施记录](README.md) · [让 Agent 指令与生产查询路径一致](../specs/2026-08-07-agent-runtime-instruction-freshness-design.md) · [当前文档 · 架构索引](../../architecture/README.md)

根目录的 Agent 指令会影响后续改动落在哪一层。保留 `QueryEngine` 的会话职责，同时写清生产遍历由 `projectGraphQueryKernel` 统一执行。

原仓库 PR #309 以 `46860bbe` 合并。根目录指令、检查器与生产查询职责测试一起交付，原计划中的中间提交已合并为一项变更。

## 如何复核

改错一处职责描述就应触发 `docs-check`。日常文案调整不应要求重写整份指令的快照。

可对照的回归测试包括 [`TestCheckRepositoryAcceptsCurrentAgentRuntimeOwnership`](../../../scripts/docs_check/main_test.go)、[`TestP1310ProductionProjectGraphMatchesCompiledGraphFixtures`](../../../engine/canonical_trace_fixture_test.go)。

[验证流程](../../contributing/verification.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-agent-runtime-instruction-freshness.md)

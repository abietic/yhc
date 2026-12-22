# 从已关闭的缺口找到唯一交付记录

**Status:** historical
**Created:** 2026-08-07

> **Ownership:** 缺口编号的历史归属、解析规则与冲突检查。

[实施记录](README.md) · [让已关闭的缺口可追溯](../specs/2026-08-07-closed-gap-traceability-design.md) · [当前文档 · 架构索引](../../architecture/README.md)

历史文件用 `Closed gaps` 标识已关闭的根缺口，未关闭的问题留在缺口台账。检索一个编号即可从台账追到当时的结论。

原仓库 PR #312 以 `fc768b1a` 合并。最初的 G1 至 G37 清单在合并前补入 PR #311 关闭的 G38。解析器还要跳过围栏代码块里的示例，并能比较超出整数范围的编号。

## 如何复核

同一编号被两个交付记录认领、同时出现在未解决表中或缺少归属时，文档检查应指出冲突。子项不能代替根编号。

可对照的回归测试包括 [`TestCheckRepositoryAcceptsCanonicalClosedGapMetadata`](../../../scripts/docs_check/main_test.go)。

[文档维护规则](../../contributing/documentation-policy.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-closed-gap-traceability.md)

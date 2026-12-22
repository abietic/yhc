# S2 区分开发验证与合并验证

**Status:** historical
**Created:** 2026-08-08
**Completed:** 2026-08-09

> **Ownership:** 保留 S2 当时的实现取舍与复核方法。

[实施记录](README.md) · [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md)

开发期间按风险选择小范围检查，提交后再对干净的提交树运行合并检查。隔离环境中的真实二进制用例补足只测函数调用的盲区。

## 如何复核

修改提交或差异后重新检查证据。曾经通过的一组测试不能替另一份提交放行，离线用例也不能证明真实服务可用。

可对照的回归测试包括 [`TestReadEditTest`](../../../scripts/e2e/harness_test.go)、[`TestGoldenEventOrdering`](../../../engine/golden_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s2-verification-e2e.md)

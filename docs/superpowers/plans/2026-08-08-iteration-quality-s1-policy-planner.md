# S1 从 Git 差异确定检查范围

**Status:** historical
**Created:** 2026-08-08
**Completed:** 2026-08-09

> **Ownership:** 保留 S1 当时的实现取舍与复核方法。

[实施记录](README.md) · [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md)

将模块、风险、负责说明的文档和检查要求写进带版本的策略。只读规划器读取实际 Git 差异，让同一份差异得到一致的检查清单。

## 如何复核

新路径、重命名及无法归类的改动不能悄悄跳过。检查 `make change-plan` 的输出能否说明每项检查的来源。

可对照的回归测试包括 [`TestMatchPathPattern`](../../../scripts/iteration/matcher_test.go)、[`TestLoadPolicy`](../../../scripts/iteration/policy_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s1-policy-planner.md)

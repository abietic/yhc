# S3 缩短常驻指令，集中迭代流程

**Status:** historical
**Created:** 2026-08-08
**Completed:** 2026-08-09

> **Ownership:** 保留 S3 当时的实现取舍与复核方法。

[实施记录](README.md) · [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md)

将重复的阶段要求收进 `iteration-workflow`。只有在信任条件满足时，钩子才补充少量动态上下文。

## 如何复核

在不受信任的目录和非交互入口分别检查注入行为。上下文提示不能代替提交后验证，钩子出错也不应改变任务授权。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s3-context-workflow.md)

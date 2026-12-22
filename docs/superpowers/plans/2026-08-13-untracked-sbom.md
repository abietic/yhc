# 按需生成 SBOM

**Status:** historical
**Completed:** 2026-08-13

> **Ownership:** 依赖清单从跟踪文件改为本地生成后的检查方式。

[实施记录](README.md) · [依赖检查按需生成 SBOM](../specs/2026-08-13-untracked-sbom-design.md) · [当前文档 · 发布审查](../../publication/README.md)

从版本控制中移出 `sbom.cdx.json`，在依赖许可证检查需要时生成一份忽略跟踪的本地产物。开源许可证和依赖审核要求继续保留。

当时仅完成本地验证，远端集成由后续 PR 确认。

## 如何复核

从不含 SBOM 的干净目录开始，确认检查能够生成输入。生成失败或无法解析时不能把依赖视为已审。

可对照的回归测试包括 [`TestMakefileWiresPublicationSecurityTools`](../../../scripts/publication/workflow_test.go)、[`TestPublicationCommandsRejectMissingFlagsAndPositionalArguments`](../../../scripts/publication/main_test.go)。

[发布审查](../../publication/README.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-13-untracked-sbom.md)

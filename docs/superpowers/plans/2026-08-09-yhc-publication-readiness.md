# 核对公开内容和依赖许可

**Status:** historical
**Created:** 2026-08-09

> **Ownership:** 候选目录的筛选、内容审查和依赖核对。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#可公开的内容) · [当前文档 · 发布审查](../../publication/README.md)

发布前先逐项清点候选路径，再从允许公开的内容生成待审目录。许可证、依赖漏洞、安全说明和治理文件分别验证。

## 如何复核

加入未归类的路径或未评审的扫描命中，发布检查应停止。SBOM 的存放方式随后另有调整。

可对照的回归测试包括 [`TestPublicationConfigRejectsUnknownFieldsAndDuplicateRuleIDs`](../../../scripts/publication/config_test.go)、[`TestInventoryRequiresExactlyOneDecisionPerTrackedPath`](../../../scripts/publication/inventory_test.go)。

[按需生成 SBOM](2026-08-13-untracked-sbom.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-publication-readiness.md)

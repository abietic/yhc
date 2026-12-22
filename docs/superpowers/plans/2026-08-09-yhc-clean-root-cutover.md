# 切换到独立的公开仓库

**Status:** historical
**Created:** 2026-08-09
**Completed:** 2026-08-11

> **Ownership:** 公开根提交的创建与远端核验顺序。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#仓库布局与切换) · [当前文档 · 发布审查](../../publication/README.md)

从审核过的内容生成无父提交的签名根。先核对私有归档与候选仓库，再分开确认仓库设置、可见性和公开读回结果。

## 如何复核

检查公开根与私有历史没有可达交集。准备内容、向远端写入和更改可见性是独立操作，各自需要授权。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-clean-root-cutover.md)

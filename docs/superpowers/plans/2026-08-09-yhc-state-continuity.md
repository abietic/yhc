# 延续已有会话和后台状态

**Status:** historical
**Created:** 2026-08-09
**Completed:** 2026-08-11

> **Ownership:** 切换状态目录时对旧会话与后台任务的保护。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#state-owners-migrate-their-own-artifacts) · [当前文档 · 架构索引](../../architecture/README.md)

保留旧会话、对话记录、工作板、调度器与受管工作树的恢复途径。新数据默认写入 YHC 目录，迁移过程保留旧来源。

## 如何复核

在导入中途失败后重试，检查恢复后的关联关系、写入位置和旧文件。能列出历史会话不代表可以继续运行。

可对照的回归测试包括 [`TestNewSessionsWriteOnlyYHCTranscriptAndCatalogRoots`](../../../engine/session_service_test.go)、[`TestLegacyCatalogRowsAreDiscoverableReadOnly`](../../../engine/session/query_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-state-continuity.md)

# 确定状态目录与迁移单位

**Status:** historical
**Created:** 2026-08-09
**Completed:** 2026-08-11

> **Ownership:** 新目录的选择与逐文件导入的限制。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#state-owners-migrate-their-own-artifacts) · [当前文档 · 运行入口](../../architecture/platform/entrypoints-and-transports.md)

项目默认写入 `.yhc`，用户级状态默认写入 `~/.yhc`。导入前固定源目录和目标目录，按已校验的单个文件迁移。

## 如何复核

检查显式路径覆盖、目标冲突和未通过校验的输入。配置、按键等非密钥内容的兼容处理不授予复制凭据的权限。

可对照的回归测试包括 [`TestProjectAndUserRootsUseYHCAndPreserveLegacy`](../../../internal/statepath/paths_test.go)、[`TestMigrateStateRequiresOneKnownOwnerForApply`](../../../cmd/yhc/cmd/migrate_state_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-state-foundation.md)

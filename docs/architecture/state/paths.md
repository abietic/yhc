# 状态目录与旧数据导入

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 定位 YHC 的名称、路径选择、旧数据检查和单项导入规则。

[产品标识](../../../internal/identity/identity.go)分别定义命令 `yhc`、模块路径和项目目录名。用户根和项目根各有自己的 `.yhc` 与兼容目录 `.eino-agent`。根目录的选择、某类数据能否导入、某个会话能否继续，是三个独立判断。

## 路径如何选择

[`ProjectRoots` 和 `UserRoots`](../../../internal/statepath/paths.go)解析已有父目录的真实位置，随后拼回尚不存在的路径。调用方若支持路径覆盖，先由 [`LookupEnv`](../../../internal/identity/env.go) 选择变量，再由 `ResolveOverride` 校验所选值。

| 条件 | 结果 |
|---|---|
| 新变量存在，值为空 | 使用默认目录，保留来源。旧变量即使有值也不参与 |
| 新变量缺失，旧变量存在 | 使用兼容变量，仍须通过同样的路径校验 |
| 所选值是有效的非空绝对路径 | 原样采用，`Migratable=false`，不自动从旧根迁入 |
| 所选值无效 | 报错。不会继续尝试另一个变量 |
| 两者均缺失 | 采用规范默认根。是否导入由数据所有者决定 |

以上规则用于调用了这套解析器的路径，如[记忆目录](../../../engine/memdir/paths.go)和[权限评审审计](../../../engine/permission/review_audit_migration.go)。[模型设置文件](../platform/configuration.md)有自己的查找顺序。

## 检查与写入

[`migrate-state` 的命令分发](../../../cmd/yhc/cmd/migrate_state.go)先检查数据种类与范围。通用[导入器](../../../internal/statemigration/importer.go)按 `ArtifactSpec` 限定确切的文件或子树、数量、大小和格式校验。它不会递归搬走整个旧根。

- `Inspect` 检查一项数据，不创建目标目录、锁或暂存文件。`ready` 说明该次检查符合条件。
- `Import` 重新核验源和目标。需要源租约时，在持有租约期间重新取样、暂存并提交。目标已存在时禁止覆盖或合并，源数据保持原样。遇到 `legacy_busy` 或 `unsafe` 先查占用和路径条件。
- 旧会话另有[会话导入流程](sessions.md)。`apply --owner session` 需要会话标识和停止旧写入方的确认。只想找回对话时，从[用户操作](../../guides/sessions.md#旧版会话提示需要导入)开始。

## 验证两个容易忽略的分支

```sh
scripts/go-cache go test ./internal/statepath ./internal/statemigration -count=1 -v \
  -run '^(TestEmptyCanonicalOverrideBlocksLegacyAndUsesDefault|TestImporterPromotionNeverOverwritesRacingDestination)$'
```

应看到两项 `PASS`。[路径测试](../../../internal/statepath/paths_test.go)验证空值能挡住旧设置，[并发写入测试](../../../internal/statemigration/importer_test.go)验证检查后出现的目标仍受保护。两者只操作测试环境。

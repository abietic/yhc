# 归档前怎样证明工作区可恢复

**Status:** active-plan
**Created:** 2026-08-16
**评审时状态**　Active · 当时已有分支提交，未确认现场切换。

> **Ownership:** 工作区恢复清单的实现边界与现场核验条件。

[实施记录](README.md) · [公开工作区切换与私有归档](../specs/2026-08-15-public-canonical-cutover-design.md#恢复清单与归档条件) · [当前文档 · 发布审查](../../publication/README.md) · [当前执行队列](../../migration/PLAN.md)

[PR #16](https://github.com/abietic/yhc/pull/16) 交付了采集和核验工具。[PR #20](https://github.com/abietic/yhc/pull/20) 修正了一个实测反例。Git 已把某棵工作树标为 `prunable`，磁盘上却还留着目录。仅凭目录存在就尝试读取工作树，会导致采集失败。

## 评审时的验收条件

工具只读取 Git 和现场状态。采集会在仓库和移动路径之外写入私有清单，核验不会移动目录、修复登记或清理文件。工具合入不能证明[现场切换](2026-08-16-public-canonical-cutover-operations.md)已经完成。

| 需要核对什么 | 证据与停止条件 |
|---|---|
| 工作树该不该移动 | [`parseWorktrees` 和 `collectMappings`](../../../scripts/cutover_recovery/git.go) 区分在用的工作树和只剩登记的条目。`prunable` 条目保留登记和分类，不分配移动路径，也不执行 `prune` |
| 哪些改动必须找得回 | 私有仓库的引用、工作树、未提交路径和 stash 各有唯一标识与分类。缺失、重复或仍待判断时停止。公开仓库单独核对身份 |
| 清单能存什么 | [清单规则](../../contributing/public-canonical-cutover.md#2-准备私有清单的输入)限定为元数据和明确允许的普通文件摘要。不得收录文件正文、凭据、进程命令行或环境变量 |
| 什么时候不能移动 | [`verifyLiveState`](../../../scripts/cutover_recovery/verify.go) 重新读取映射与仓库状态。路径冲突、状态漂移、进程占用或无法确认占用时都要停止 |

## 在临时仓库复核

用 Go 和 Git 在仓库根目录运行。第一项模拟目录残留，第二项在临时仓库内移动并修复工作树，再移回原处。

```sh
scripts/go-cache go test ./scripts/cutover_recovery -run '^(TestCollectPrunableDirectoryShellIsAbsent|TestIntegrationMoveRepairRollback)$' -count=1 -v
```

确认两项都显示 `PASS`。[集成测试](../../../scripts/cutover_recovery/integration_test.go)在 macOS 上用模拟进程状态检查占用和冲突，不能证明实际目录当前无人使用。现场核验的前提见[切换与回退](../../contributing/public-canonical-cutover.md)。

[原始任务清单](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/plans/2026-08-16-public-canonical-cutover-recovery.md)

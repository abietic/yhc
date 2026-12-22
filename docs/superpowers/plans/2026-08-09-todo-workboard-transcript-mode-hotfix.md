# 修复 Todo 和工作板首次写入失败

**Status:** historical
**Last verified:** 2026-08-09
**Completed:** 2026-08-09

> **Ownership:** 旧版记录目录的兼容修复与状态保护。

[实施记录](README.md) · [Todo 与工作板的目录权限](../specs/2026-08-08-todo-workboard-transcript-mode-hotfix-design.md) · [当前文档 · 任务与执行](../../architecture/runtime/tasks-and-agents.md)

旧版记录目录可能保留 `0755` 权限，导致 Todo 或任务首次落盘失败。修复私有目录的兼容处理，并准确描述 `TodoWrite` 对受信运行时状态的写入。

## 如何复核

用旧目录复现首次保存，再检查 Darwin Guest Bash 不能借兼容路径改写 `.eino-agent`。用户工作区文件和私有状态要分别验证。

可对照的回归测试包括 [`TestLogicalWorkAdapterRepairsBareLegacyDirectoryBeforeMutation`](../../../engine/internal/workboard/adapter_test.go)、[`TestP311bQueryEngineRepairsLegacyTranscriptDirectory`](../../../engine/p31_1b_workboard_authority_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-todo-workboard-transcript-mode-hotfix.md)

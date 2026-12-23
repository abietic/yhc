# 什么时候可以清理 Agent 的工作树

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 说明 P18 的目录隔离、来源变更、持久归属和重启后的清理条件。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/tasks-and-agents.md)

原有工具共享进程级状态并调用 `os.Chdir`，一个调用就能改掉其他工作的目录。P18.H0 先限制这条路径。后续把 Git 操作、调用方上下文和生命周期分开保存。

```mermaid
stateDiagram-v2
    accTitle: 工作树生命周期
    accDescr: 创建经过校验后才进入可用状态。失败和后续清理是独立状态。
    [*] --> Creating
    Creating --> Ready: create and validate
    Creating --> Failed: create/cancel/error
    Ready --> Retained: dirty/new commits/unknown cleanup state
    Ready --> Removing: verified clean cleanup
    Removing --> Removed: worktree and branch removed
    Removing --> CleanupFailed: partial or failed cleanup
    CleanupFailed --> Removing: explicit retry
    Retained --> Removing: later explicit clean cleanup
```

## 从创建到移交

1. **P18.0**　引擎按项目建立工作树服务，使用不透明 ID 和版本化持久记录。创建后先核对仓库、路径和分支才进入 Ready。不能由显示名推导所有权或直接复用同名目录。
2. **P18.1**　AgentRunner 绑定父引擎服务和有效工作目录。先预留并发名额，执行 Git 时不长期持有调度锁。冲突的隔离方式、显式工作目录与工作树同时指定等情况，在产生副作用前拒绝。
3. **P18.2**　重启后按有限范围读取持久元数据。损坏、未知版本、符号链接、无效 ID 和文件名与记录不符只产生诊断，无法授予清理权限。发现记录本身不会执行清理。

## 目录里有修改时怎么办

来源有未提交改动时默认拒绝。显式 `ignore_dirty` 只基于已经提交的 HEAD，记录忽略了哪些变更，不复制未提交内容。结束时再检查工作树。存在改动、新提交或无法确认状态时保留并移交。只有明确确认干净后才移除工作树和分支。部分失败记为 CleanupFailed，显式重试仍要重新验证。

当时的真实 Git 场景和恢复检查见 [P18.1 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p181-agent-binding-and-explicit-handoff)、[P18.2 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p182-restart-recovery-and-cleanup-ownership)。人工处理并行工作区另见[开发工作树恢复](../project/worktree-recovery.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P18 | 2026-07-23 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p18-worktree-lifecycle.md) |

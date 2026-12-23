# 文件检查点为什么不能代替工作区恢复

**Status:** historical
**Closed gaps:** G1
**Last verified:** 2026-12-23

> **Ownership:** 区分 P34 已交付的持久化修复、P39 的验收契约和仍开放的 G2。

[设计与交付](../README.md) · [当前实现](../../architecture/state/sessions.md#工作区文件恢复)

要找回已捕获的文件，先看[`/changes` 的适用条件](../../guides/files.md#预览并恢复文件)。以下记录解决的是两个不同的问题。一个是如何证明引擎记住了本轮状态，另一个是如何判断磁盘还能否安全回到旧内容。

## P34.1 增量快照写失败以后

当 `FileStateCache` 改变，记录器写入累计的 `file-history-snapshot`。原来错误被忽略。修复后，本轮收到一个持续有效的修复标记。普通消息追加、`Flush` 或后来一次增量成功都不能抹掉第一次失败。

下一安全检查点写完整的 `state-checkpoint`，包含消息、替换、文件状态和累计用量。整批工具调用先结算，再按模型顺序判断结果检查点。完整修复成功才能清掉标记。写入失败或持久性不确定时，返回终态持久化错误，保留引擎级修复要求。Read、Edit、Write 的工具副作用、权限和 Hook 没有因此改变。

## P39.0 恢复前需要哪些证据

此阶段只冻结验收条件并用测试刻画边界，没有交付通用的 `/rewind`。缓存里的布尔值、进程内跟踪器、对话回放、事后 diff 和 Git HEAD 都无法还原用户在本轮前未提交的全部内容。

恢复方案要求会话、轮次、规范根与持久根身份相符，具有完整的变更来源、修改前状态和结算后状态。如果 Bash、Hook、MCP、编辑器或子进程可能做过无法观测的写入，就要判为捕获不完整。即使用户确认也不能应用这份快照。

预览只读。应用时须确认同一份快照的同一代预览，再独立取得权限并复核根路径。确认和授权不能互相替代。先记录待处理项，再逐项比较磁盘。仍是结算后状态才恢复，已是修改前状态则跳过，遇到其他内容就报告冲突并保留现状。

```mermaid
sequenceDiagram
    accTitle: 工作区恢复方案的确认与逐项记录
    accDescr: 确认指定预览后重新检查授权和根目录。逐文件核对现状并持久化每个结果。
    participant User as "User or protocol confirmation"
    participant Service as "Workspace recovery service"
    participant Journal as "Durable operation journal"
    participant Root as "Root-anchored filesystem"

    User->>Service: Confirm exact preview generation
    Service->>Service: Recheck permission and root identity
    Service->>Journal: Persist Applying and pending set
    loop "Each deterministic path"
        Service->>Root: Revalidate current against settled-after/before
        Service->>Root: Restore and verify, or report conflict
        Service->>Journal: Persist completed item before next path
    end
    Service->>Journal: Persist terminal complete/partial/canceled state
```

```sh
go test ./engine/recovery -run '^TestP390WorkspaceRecoveryPromotionMatrix$' -count=1
```

即使矩阵通过，也要分别证明实际入口、捕获范围、部分完成和中断恢复。[G2](../../migration/REMAINING.md#verified-current-implementation-gaps) 保留的是通用工作区回滚缺口。恢复对话不会自动改写工作区。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P34 | 2026-07-31 · preserve | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p34-file-state-checkpoint-repair.md) |
| P34.1 · G1 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p34-1-file-state-checkpoint-repair.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p34-1-file-state-checkpoint-repair.md) |
| P39 | 2026-08-02 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p39-workspace-recovery-contract.md) |
| P39.0 | 2026-08-02 · project-native | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p39-0-workspace-recovery-contract.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p39-0-workspace-recovery-promotion.md) |

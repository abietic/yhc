# 工作板怎样接管任务和 Todo

**Status:** historical
**Closed gaps:** G33
**Last verified:** 2026-12-23

> **Ownership:** 解释 P31 的数据切换、执行身份与旧目录首次写入失败的修复。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/tasks-and-agents.md)

同一项工作可以执行多次。逻辑工作要能随根会话恢复，运行实例却可能已经结束。P31 把两种身份分开，再在只读快照中关联。

## 旧数据在哪一步停止生效

P31.1a 默认关闭 `WorkBoardShadow`。试写只用于对照，TaskManager 和受信任的会话、Agent 组合仍持有原记录。P31.1b 为同一持久根会话及其派生会话建立一个 `LogicalWorkAdapter` 和串行写入口。

先同步旧数据备份，再准备 WorkBoard v2，最后同步 v1 标记。写标记前失败仍用旧数据，标记生效后只由工作板提交新修订。不能靠去掉标记回到已经过时的副本。

```mermaid
stateDiagram-v2
    accTitle: 旧任务数据切换到 WorkBoard
    accDescr: 先备份和准备新数据，再以持久标记作为生效点。此前失败仍使用旧数据。
    [*] --> Legacy: "no marker"
    Legacy --> Backup: "sync exact legacy snapshot"
    Backup --> Prepared: "sync WorkBoard v2 seed"
    Prepared --> Authoritative: "sync marker v1 (commit point)"
    Authoritative --> Mutated: "commit requested WorkBoard revision"
    Mutated --> Authoritative
    Backup --> Legacy: "failure before marker"
    Prepared --> Legacy: "failure before marker"
```

## 谁能改动运行中的任务

| 阶段 | 对用户可观察的变化 |
|---|---|
| P31.2 | `TaskExplorerSnapshot` 合并工作板与进程内运行状态。读取者拿到副本，不引入新的写来源 |
| P31.3 | `Ctrl+T` 打开只读浏览器，`Ctrl+B` 和 `/team` 复用同一组有序执行信息 |
| P31.4 | 一次执行可带 `WorkItem` 引用。控制时检查工作项、执行和当前代次，不能用旧选择停止新执行 |
| P31.5 | 各入口收敛到根工作板，旧记录不再争夺写入权，关闭 G33 |

后续 [P47](../tui/task-explorer.md) 处理筛选、展开和焦点。看到列表更新仍要检查相应执行是否真正启动、取消或结算。

## 首次 TodoWrite 为何仍会失败

2026-08-09 的修复针对旧记录目录为 `0755` 而存储要求 `0700` 的情况。Default 和 Auto 下都能复现，宿主和 Darwin Guest 一样会遇到。`TodoWrite` 已通过普通授权，失败发生在第一次持久写入。

修复在可变更的适配器边界处理可安全修复的旧目录，同时修正能力描述，限制 Guest Bash 写入旧的 `.eino-agent` 控制目录。核对 `TestLogicalWorkAdapterRepairsBareLegacyDirectoryBeforeMutation` 和 `TestP311bQueryEngineRepairsLegacyTranscriptDirectory`，再单测工作区可写、私有状态不可写。仅改提示或统一放宽目录权限都不满足要求。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 修复 Todo 和工作板首次写入失败 | 2026-08-09 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-todo-workboard-transcript-mode-hotfix.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-todo-workboard-transcript-mode-hotfix.md) |
| 设计 | 2026-08-09 · project-native | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-08-todo-workboard-transcript-mode-hotfix-design.md) |
| P31 | 2026-08-01 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p31-task-todo-explorer.md) |
| P31.1a | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p31-1a-reversible-workboard-shadow.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p31-1a-reversible-workboard-shadow.md) |
| P31.1b | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p31-1b-authoritative-workboard.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p31-1b-authoritative-workboard.md) |
| P31.2 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p31-2-canonical-explorer-snapshot.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p31-2-canonical-explorer-snapshot.md) |
| P31.3 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p31-3-read-only-task-explorer.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p31-3-read-only-task-explorer.md) |
| P31.4 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p31-4-fenced-execution-relations.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p31-4-fenced-execution-relations.md) |
| P31.5 · G33 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p31-5-old-owner-closeout.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p31-5-old-owner-closeout.md) |

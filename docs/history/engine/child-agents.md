# 离开前台、执行完成与用户读到结果

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 解释 P14 怎样区分三种事件，防止重启后重复投递或错读其他代次。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/tasks-and-agents.md)

离开前台只改变等待方式。子执行可以继续运行，之后还要把终态交给正确的父会话。要判断结果是否已到达，检查投递回执，不能只看子任务的完成标志。

| 阶段 | 需要核对的身份和结果 |
|---|---|
| P14.0 | `DetachAgent` 核对 Agent ID、执行代次与父会话，释放本次前台等待，保留同一次执行上下文和图调用 |
| P14.1 | 发布前持久化确定的 `CompletionID`、代次、终态与序号、父级关系、通知载荷和时间。重启后按回执去重 |
| P14.2a | 给追加记录保存版本化物理身份，避免用展示内容推断是否同一条消息 |
| P14.2b | 用受限分页和游标读取持久记录。让缺失、不可读和已淘汰状态可区分 |
| P14.2c | 原有三个 TUI 详情入口改用有界读取，不再为打开首屏急切加载完整记录 |
| P14.3 | `/team` 在紧凑视图展示前后台、等待和终态，快速查看不改变执行控制权 |

这项交付需要先有[同一查询内核](project-graph.md)，监视器还依赖[慢终端验证](../tui/output.md)。原图中的绿色条件表示依赖选择。P15.0 实际复现了阻塞，因而走过 P15.1 的修复路径。

```mermaid
flowchart TD
    accTitle: 后台子任务和交互的实现顺序
    accDescr: 从单一运行内核出发，先定义脱离前台的动作，再处理持久状态和交互。
    K["P13.10 one kernel owner"] --> D["P14.0 explicit detach"]
    D --> C["P14.1 durable completion delivery"]
    C --> E["P14.2a durable entry identity"]
    E --> R["P14.2b durable transcript selector"]
    R --> V["P14.2c current detail projection"]
    V --> M["P14.3 monitor and peek"]
    T["P15.0 terminal measurement"] --> G{"P15.0 green?"}
    G -- "yes" --> M
    G -- "no" --> W["P15.1 terminal repair"] --> M
```

重放时先比对父会话和代次，再核对完成序号与领取回执。缺任一项都不能把旧执行的消息交给新执行。细节见 [P14.0 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p140-explicit-foreground-detach) 和 [P14.1 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p141-durable-idempotent-completion-delivery)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P14 | 2026-07-23 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p14-async-child-interaction.md) |

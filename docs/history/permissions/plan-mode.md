# Plan 模式何时真正退出

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 解释 P17 的会话状态、审批与重启语义，以及计划文件的授权边界。

[设计与交付](../README.md) · [当前实现](../../architecture/capabilities/permissions.md)

进入计划模式时，引擎记住先前模式，限制工具和文件操作。用户在界面上批准退出，还要等退出工具成功提交，新的执行模式才生效。

```mermaid
stateDiagram-v2
    accTitle: Plan 运行时状态转换
    accDescr: 处于计划模式时可以请求退出。等待审批和执行已批准的退出操作分属两个阶段。
    [*] --> Inactive
    Inactive --> Active: enter at a safe turn boundary
    Active --> AwaitingApproval: validated Exit request
    AwaitingApproval --> Active: any terminal approval decision
    Active --> Inactive: approved Exit Tool result commits target mode
    AwaitingApproval --> Active: cold resume normalization
```

| 阶段 | 当时解决的问题 | 复核边界 |
|---|---|---|
| P17.H0 | 在不具备计划授权时提前拒绝 | 不能让缺失权限处理器等同于已批准 |
| P17.0 | 让不同内核路径都使用引擎拥有的状态 | 在轮次安全点进入，保留会话与先前模式。同名工作树不拥有独立决定权 |
| P17.1 | 把退出请求与结构化审批绑定 | 审批的终态回到 Active，只有获准的退出工具提交才切换模式。反馈和拒绝都不能触发退出 |
| P17.2 | 跨入口保存和恢复 | 冷恢复时 Active 保持原状，AwaitingApproval 归一到 Active。不能复活旧回调，也不能凭旧审批自动提交 |

当时组合了会话级模式、显式状态机、受约束的计划文件例外和退出审批。`QueryEngine` 与权限协调器继续持有决定权。工作树生命周期单列在[工作树记录](../sessions/worktrees.md)。

后来发现审批后的文件可能已被改写，绕过确认还曾经只在状态里存在。[P20 和 G24](plan-review.md)保留了复现与修正。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P17 | 2026-07-18 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p17-plan-mode-runtime.md) |

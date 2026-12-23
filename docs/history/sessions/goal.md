# 目标续跑如何从显式开启变成默认可用

**Status:** historical
**Closed gaps:** G21, G47
**Last verified:** 2026-12-23

> **Ownership:** 按 P24、P49 的交付时间解释根会话、预算、续跑和协议协商的差异。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/goals.md)

早期证据写着默认关闭，后来的终端却能直接创建目标。两者对应不同阶段。P24 先解决跨轮身份和持久化，[P24.6](../../migration/verification/p24-6-default-promotion-readiness.md) 当时暂缓启用。P49 才改变支持入口的默认值。

## P24 从本轮结算到下一轮领取

P24.1 为已保存的根会话建立带版本的目标状态。P24.2a 保持 ProjectGraph 权限中断前后的目标和轮次身份。P24.2b 将正常调用、重试、备用路由、压缩和辅助调用纳入同一目标的核算。

P24.3 要求先核对目标状态、额度、阻塞与游标，持久化消息及修订成功后才写入续跑项。唤醒只提示有工作。空闲入口领取后仍要重新判定，持久化引导消息和回执才能结算。这防止进程重启后凭一次唤醒再发一轮请求。

```mermaid
sequenceDiagram
    accTitle: 目标续跑的持久化顺序
    accDescr: 本轮结束后先核对目标并持久化。续跑输入写入队列后，由空闲入口领取。
    participant Turn as ProjectGraph
    participant Goal as 引擎目标管理
    participant Transcript as 会话检查点
    participant Queue as 输入队列
    participant Transport as 续跑入口
    Turn->>Goal: 本轮结果和用量
    Goal->>Goal: 核对状态、预算<br/>阻塞项和游标
    Goal->>Transcript: 保存消息和目标版本
    Transcript-->>Goal: 落盘成功
    Goal->>Queue: 不可变的续跑输入
    Queue->>Queue: 保存队列项、<br/>版本和顺序
    Queue-->>Transport: 合并唤醒信号
    Transport->>Queue: 空闲时领取
    Queue-->>Goal: 申请续跑
    Goal->>Goal: 串行确认接收<br/>或永久拒绝
    Goal->>Transcript: 保存带归属的输入和收据
    Transcript->>Queue: 结算已接收项
    Goal->>Turn: 提交可见的系统续跑输入
```

| 当时的入口 | 允许的操作与限制 |
|---|---|
| P24.4 TUI、P24.5a Plain | 在保存的根会话中创建、查看、调整和暂停目标。显示与输入交给入口，状态和专用续跑路径由引擎管理 |
| P24.5b 无头执行 | 只续跑已有目标，必须设置正的进程续跑次数上限，不从提示参数或标准输入创建目标 |
| P24.5c ACP | 初始化协商私有协议版本后才可使用可选操作，继续执行需要显式请求 |

## P49 省略预算和写零有什么不同

| 创建或恢复时的输入 | 当时的结果 |
|---|---|
| 受支持的已保存根会话未配置开关 | TUI、Plain 默认启用。ACP 仍需协商和显式继续 |
| 显式创建，省略 token 额度且没有配置默认额度 | 持久化 v4 活动状态并立即启动初始轮次。只关闭目标级 token 上限，继续累计实际用量 |
| 后加正额度 | 已提交用量一起计入 |
| 显式写零 | 输入无效 |
| 旧版活动状态缺预算，或有旧的未决调用 | 不能把它当成新版主动省略。保留未决记录，未结算前拒绝新调用 |

续跑状态与协调载荷 v2 将预算是否存在纳入身份。提供方准入 v2 持久化逻辑请求、模型尝试 ID 与序号、配置和重试序号。结算逐项比较，不能用零或最大值代替缺省。

恢复验证要同时查看目标记录、下一次实际请求和费用。降级前用支持 P49 的版本暂停或结算活动工作，拒绝未处理续跑，写入静止检查点，再持久化 `goal.enabled: false`。单独回退二进制没有完成这些步骤。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P24 | 2026-07-26 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p24-durable-goal-lifecycle.md) |
| P24.1 | 2026-07-28 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-1-durable-goal-state.md) |
| P24.2a | 2026-07-29 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-2a-goal-lifecycle-projection.md) |
| P24.2b | 2026-07-29 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-2b-goal-provider-accounting.md) |
| P24.3 | 2026-07-29 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-3-durable-goal-continuation.md) |
| P24.4 | 2026-07-29 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-4-tui-goal-workflow.md) |
| P24.5a | 2026-07-29 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-5a-plain-goal-consumer.md) |
| P24.5b | 2026-07-29 · entrypoint-local | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-5b-bounded-headless-goal.md) |
| P24.5c | 2026-07-29 · combine | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p24-5c-negotiated-acp-goal.md) |
| P49 · G21, G47 | 2026-08-07 · adapt | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p49-goal-default-unbudgeted.md) · [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p49-goal-default-unbudgeted.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p49-goal-default-unbudgeted.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p49-goal-default-unbudgeted.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p49-goal-default-unbudgeted.md) |

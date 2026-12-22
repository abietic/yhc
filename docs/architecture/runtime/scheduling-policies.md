# 输入队列与 Agent 并发调度

**Status:** current
**Last verified:** 2026-12-02

> **Ownership:** `core.scheduling` 决定同优先级输入的次序与子代理准入。队列持有交付记录，AgentRunner 持有执行与取消。

如果用户输入总是排在后台通知之后，先查队列如何排序。要判断一次输入是否已经送达，查[输入协调器](input-queue.md)的记录。排序策略本身没有提交消息的权限。

从仓库根目录安装[示例包](../../../examples/plugins/interactive-scheduling/plugin.json)，为新会话选择策略。

```sh
yhc plugins install ./examples/plugins/interactive-scheduling
yhc plugins select scheduling package.interactive-scheduling.scheduling
yhc plugins validate --output-format json
# 恢复默认策略
yhc plugins select scheduling yhc.scheduling
```

| 情形 | 默认策略 | 示例策略 |
|---|---|---|
| 一条通知先到，同优先级用户输入后到 | 按持久化序号先通知、后输入 | 先输入、后通知，两条都保留 |
| 高优先级通知与低优先级输入同时等待 | 高优先级先执行 | 高优先级先执行 |
| 已占用 3 个名额，上限 4 | 新 Agent 或续跑可以使用最后 1 个名额 | 新启动收到容量错误，已停止或已从内存移出的 Agent 可以续跑 |
| 两条同类同优先级输入，进程重启 | 按原有序号排列 | 按原有序号排列 |

```mermaid
flowchart LR
  accTitle: 队列与 Agent 各自的调度边界
  accDescr: 会话先筛选可领取输入，调度策略只调整同一个优先级内的次序。新启动和续跑共享同一受锁保护的并发计数。
  I[可领取的输入] --> P[宿主优先级]
  P --> O[策略偏好]
  O --> S[持久化序号]
  N[新 Agent] --> A[总名额减去预留]
  R[续跑 Agent] --> M[总名额]
  A --> C[检查活动与已预订名额]
  M --> C
```

`queueOrder` 支持 `fifo` 和 `user-first`。默认 `reserveResumeSlots` 为 0，最大值为有效并发上限减一。配置随新宿主生效，子代理共享根会话的执行器。停止请求、Goal 的专用领取路径、取消和交付确认继续由宿主处理。

[策略定义](../../../engine/scheduling/policy.go) · [输入协调器](../../../engine/input_coordinator.go) · [Agent 执行器](../../../tools/agent_runner.go)

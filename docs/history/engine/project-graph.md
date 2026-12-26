# 查询内核为何收敛到一条图遍历

**Status:** historical
**Last verified:** 2026-12-26

> **Ownership:** 解释 P13 从流式工具提交到持久中断、子执行和默认切换的过程。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/query-engine.md)

最先暴露的是工具调用已能解析，模型流却还没结束。若此时启动工具，后到的截断信号无法撤回文件写入。P13.H0 先要求完整流确认，P13.0 把行为固定成可复查的兼容场景。

## 从试验到生产

| 阶段 | 决策与验证对象 |
|---|---|
| P13.1–P13.2 | 固定 Eino v0.9.12 基线，用 ADK 兼容层试验边界。会话、授权与产品策略留在项目内 |
| P13.3–P13.5a | 调度快照只知道哪些工具已完成，缺少结果正文。版本化结果补充轮次、顺序、调用 ID、工具名和精确字符串。测试桥接重建已执行结果，避免重跑副作用 |
| P13.5c0–P13.5c3 | 依次引入 Compose 图骨架、模型轮、工具轮和完整内核。提交的工具调用通过图状态传递，执行由工具轮持有 |
| P13.6a–P13.6b | 先在合格新会话验证单次选择，再移除只用于试验的 ADK 构造路径。早期选择开关当时仍有作用 |

图中一次模型调用可以直接结束，也可提交工具。工具轮之后可以继续、返回或中断。中断结束本次遍历，不表示整项工作已经完成。

```mermaid
flowchart TD
    accTitle: 一次查询如何在图中继续或结束
    accDescr: 准备一轮输入后调用模型。有工具时执行后再决定继续、返回或中断。
    S["START"] --> P["prepare round"]
    P --> M["model round"]
    M --> MB{"model decision"}
    MB -->|terminal| E["END"]
    MB -->|tool calls| T["tool round"]
    T --> D{"after-tool decision"}
    D -->|continue| P
    D -->|return| E
    D -->|interrupt| E
```

## 恢复与切换

P13.7 把用户输入、引导、子消息、终态通知、异步唤醒和停止控制交给同一输入协调器。P13.8 用公开的检查点接口与 `compose.StatefulInterrupt` 表达待决交互。私有图状态和精确参数写入原子替换的 `0600` 附属文件，会话元数据只含安全的稳定身份。恢复必须重新核对意图，不能重放已产生副作用的调用。

P13.9a–d 分别覆盖前台和后台子执行、持久终态回放与 TUI。P13.10a 才移除旧循环，让直接查询和新根会话共用图内核，保留受支持的旧阶段绑定。P13.10b 退掉灰度适配和内部覆盖开关，新建与 `/new` 选择 `project_graph/v1/full`。早期的选择开关不再是回退操作。

后续 [P26](model-round.md) 进一步去掉不可到达的即时执行分支。按时间复核可从 [P13.H0 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p13h0-fail-closed-streamed-tool-commit) 和 [P13.10a 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p1310a-projectgraph-default-cutover-and-legacy-owner-deletion) 查看修复前提、测试与遗留条件。

## 崩溃后为什么不能重新领取所有决定

在工具写入后、下一次模型请求收到结果时分别中断进程，重启空闲 TUI 都曾让同一次写入发生两遍。旧账本把未结算的权限决定当作普通输入重新排队，图检查点又保留着原中断。即使工具结果已写进对话，这两条记录也能让工具再次执行。

[跨进程回归](../../../internal/tui/graph_crash_recovery_test.go)以独立文件的实际写入次数为准。修复后，已领取但尚未启动的批次仍能继续。只完成第一项的批次保持原样，核对后可从分叉会话继续。这个取舍会让部分实际尚未写入的请求也需要人工核对，边界见[权限决定的恢复规则](../../architecture/runtime/input-queue.md#权限决定在崩溃后能否继续)。

首次修复只在打开会话时检查账本。另一个进程若已读到旧授权，仍能在写入进程崩溃后覆盖账本并再写一次。为此，所有账本写入都要在替换前核对版本。[真实 CLI 回归](../../../scripts/e2e/graph_decision_crash_test.go)还会在 `Write` 返回后终止进程，再通过命令行、ACP 和 AppServer 尝试恢复，核对工具效果、会话文件和模型请求次数。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P13 | 2026-07-23 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p13-project-graph-kernel.md) |

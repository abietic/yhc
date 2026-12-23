# 模型过载时，哪个备用路由能接手

**Status:** historical
**Closed gaps:** G36, G37
**Last verified:** 2026-12-23

> **Ownership:** 解释 P46 如何在切换前判断请求放得下，以及各入口如何收回旧输出。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/model-providers.md)

一次过载要过两道检查。先按 [P29 的路由约束](routing.md)找到允许尝试的候选，再确认候选能容纳实际输入。只有备用路由可构建时，才向调用方宣布切换。

## P46.1 估算完整输入

原先只算消息。用户输入很短时，系统提示或工具定义也可能单独耗尽备用窗口。修复把合并用户上下文后的消息、克隆的系统提示和整套工具定义交给同一估算器。工具 JSON 包含可序列化的 `ToolInfo.Extra`，加法溢出时饱和。解析器只收到总数。该估算用于判断输入能否放下，不能据此结算费用，也没有为输出预留 token。

`TestP461CompletePromptFootprintSkipsSmallerContextCandidates` 用两类请求复查边界。消息单独小于 64 token，加入系统提示或工具后超限。第一候选应在构建前产生 `candidate_skipped/context_window`，不增加调用、用量准入、等待、尝试或切换次数。4096 token 的下一候选仍可作为第一次切换完成。

## P46.2 丢弃失败尝试

```mermaid
sequenceDiagram
    accTitle: 备用路由开始前，旧输出怎样撤回
    accDescr: 协调器确认过载和备用路由后先丢弃旧尝试。只有已展示可撤回内容时才发送对应的撤回标记。新尝试开始后再请求模型。
    participant C as 尝试协调器
    participant U as 事件消费者
    participant M as 备用模型
    C->>U: discarded
    opt 已向终端提供可撤回的输出
        C->>U: 只撤回原尝试的内容
    end
    C->>U: started 和切换信息
    C->>M: 发送请求
```

旧尝试只发 `discarded`，不再补发 `failed`。输出处置区分 `never_started` 与 `discarded`。只有已提供可撤回输出时才发送精确撤回标记。`TestP462DiscardedAttemptPrecedesTombstoneAndFallbackDispatch` 比较的是调用顺序。

| 入口 | 一次切换的可观察结果 |
|---|---|
| TUI | 只移除该尝试的回答、思考、工具索引、活动工具与进度，显示一次提示 |
| Plain 与 Headless | 安全的配置标识和切换次数只写入 stderr，保留结果流。Unix PTY 记录只覆盖 80 列的 Plain 子进程 |
| ACP | 一条 `_session/status` 中的 `model_fallback`，不伪造助手文本 |
| 库调用 | 提供类型化事件，调用方选择如何展示 |

两次修复均保留候选顺序、重试、切换和期限预算。回退估算器会恢复低估，回退事件顺序会让消费者难以区分哪次尝试产生了可见内容。旧请求的敏感字段不应进入提示。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P46 | 2026-08-06 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p46-model-failover-repair.md) |
| P46.1 · G36 | 2026-08-06 · preserve | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-06-p46-1-complete-prompt-footprint.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-06-p46-1-complete-prompt-footprint.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p46-1-complete-prompt-footprint.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p46-1-complete-prompt-footprint.md) |
| P46.2 · G37 | 2026-08-06 · preserve | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-06-p46-2-observable-failover.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-06-p46-2-observable-failover.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p46-2-observable-failover.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p46-2-observable-failover.md) |

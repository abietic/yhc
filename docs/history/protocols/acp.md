# ACP 怎样从实时事件走到可恢复会话

**Status:** historical
**Closed gaps:** G15, G16, G17, G18, G19
**Last verified:** 2026-12-23

> **Ownership:** 说明 P23 为何暂时撤下会话加载、满足哪些条件后再开放，以及工具如何接入。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/acp-adapter.md)

ACP v1 与当时固定的 `coder/acp-go-sdk v0.13.5` 负责线上的表示。引擎发送实时事件，会话服务提供历史快照，命令表提供可用命令。三者的身份和顺序必须兼容。

```mermaid
flowchart TD
    accTitle: ACP 客户端与引擎之间的消息
    accDescr: 运行事件与历史回放分别投影给客户端。新请求、取消与授权回答传回引擎。
    Provider["Provider stream"] --> Engine["QueryEngine"]
    Engine --> RuntimeEvents["Canonical runtime events"]
    RuntimeEvents --> Live["ACP live projector"]
    SessionStore["Engine transcript/session service"] --> Replay["ACP replay projector"]
    Commands["engine/commands Registry generation"] --> CommandProjection["ACP command snapshot"]
    Live --> Client["ACP client"]
    Replay --> Client
    CommandProjection --> Client
    Client --> Prompt["Prompt/cancel/permission inputs"]
    Prompt --> Engine
```

## 先收紧声明和删除路径

P23.H0 把删除交回 `engine/session.DeleteSession`，保留单个不透明文件名的会话 ID，拒绝不安全路径和活动会话。非活动会话后来还需要解决根目录归属，见 [P48.1](acp-corrections.md#p481-删除已关闭会话)。

P23.H1 在持久回放尚不可用时撤下 `loadSession` 声明。P23.1 先用 SDK 消息固定旧边界，随后才逐项接入工具、助手标识和回放。

## 从开始事件到唯一终态

| P23.2 引擎事实 | 客户端可以据此确认什么 |
|---|---|
| `tool_start` | 已提交调用，先于重复工具判定和普通权限交互 |
| `tool_input` | 经过规范化及策略结算，即将交给执行器的输入 |
| `tool_progress` | 当前工具的完整进展快照，应替换旧值 |
| `tool_terminal` | 规范化后的结算结果，还须区分成功、失败与取消 |

P23.3 在每个流式请求的第一条助手事件上分配 UUID，工具穿插的增量复用它。只有最终文本时发送一次，已有相同内容时不重复。历史关联使用逻辑 ID，发给模型前去掉内部元数据。

## P23.4a 建立完整回放快照

按普通恢复选择最终活动上下文。快照保留物理条目身份、已有的逻辑 ID、消息副本和经校验的工具结果。匿名旧记录仅在唯一待配对调用可确定时补齐关联。取消、损坏、重复身份、孤立结果、未知结局、未结算或歧义都拒绝整个快照。

## P23.4b 恢复加载声明

在生命周期锁内拒绝活动目标，预建全部更新，准备尚未注册且不触发 Hook 的引擎。顺序为回放、配置、模式、命令、提交暂存状态、注册、启动 Hook、返回响应。前四步任一发送失败都应撤销暂存，不重写记录和检查点，不留下活动会话或 Hook。

旧消息缺少稳定 ID 时，在校验修订后按会话、记录序号和消息序号构造，避免用内容或路径推导身份。列表合并活动快照与持久候选，去重并限制页和扫描范围。游标绑定查询与两组候选的代次，跨查询、过期或损坏都拒绝。P48.3 后又[修正了回放输出类型](acp-corrections.md#p483-看似-json-的输出仍是字符串)。

## P23.5 会话何时能看到 MCP 工具

启动前整组校验 stdio 描述，限制服务器数量、参数、环境、总字节和传输类型。错误只保留输入名、原因和序号。项目与客户端共用会话级管理器，有界并发连接，全部发现并检查冲突后才发布一次。加载失败还要回收准备中的进程。

恢复活动会话时，空输入保留现有安装，相同指纹复用或重连缺失项，指纹不同则拒绝。[后续 MCP 修复](mcp.md)继续约束重连时旧授权可以指向哪个调用目标。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P23 | 2026-07-28 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p23-acp-adapter-hardening.md) |
| P23.1 | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-1-acp-sdk-envelope.md) |
| P23.2 · G18 | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-2-acp-tool-lifecycle.md) |
| P23.3 · G19 | 2026-07-28 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-3-acp-assistant-commands.md) |
| P23.4a | 2026-07-28 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-4a-replay-restore-staging.md) |
| P23.4b · G16 | 2026-07-28 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-4b-acp-replay-bounded-listing.md) |
| P23.5 · G17 | 2026-07-28 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-5-transactional-stdio-mcp.md) |
| P23.H0 · G15 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-h0-session-deletion-containment.md) |
| P23.H1 | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p23-h1-acp-capability-truth.md) |

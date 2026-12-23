# 计划审批怎样绑定到用户读过的文件

**Status:** historical
**Closed gaps:** G10, G24
**Last verified:** 2026-12-23

> **Ownership:** 记录 P20 的文件核对、审批交互、G10 重开和 G24 输入隔离。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/activity-and-permissions.md)

复查时先问两件事。提交的内容还是用户读过的那份吗？界面里可见的选择就是这次按键实际触发的动作吗？前者由[引擎](plan-mode.md)结算，后者要看入口呈现和输入路由。

## 怎样阻止旧批准落到新内容上

P20.H0 只为当前会话或 Agent 确切拥有的活动方案文件签发窄范围能力。要求注册表中的规范 Write 或 Edit、干净的绝对路径与链接检查，其他路径仍按原规则判断。

P20.0 从 Active 进入审批时取得 `InitialPlanDigest`。各入口读取同一文件并返回 `ReviewedPlanDigest`。结算时再次读取和核对，不能把修改前的决定用于修改后的字节。

## 审阅、操作和反馈如何切换

P20.1 把正文滚动范围和固定操作分开，审阅、操作、反馈各自独占焦点。P20.2 复用输入框的有界编辑和最多 100 步撤销，独立存放反馈草稿。P20.3 用 `Ctrl+G` 打开引擎持有的文件，返回原审批时恢复选择、草稿、光标、撤销与视口，并重新核对文件。

```mermaid
stateDiagram-v2
    accTitle: 计划审批界面的焦点
    accDescr: 在审阅、动作和反馈之间切换。外部编辑器返回时恢复先前焦点和草稿。
    [*] --> Review
    Actions --> Review: Tab
    Review --> Actions: Tab
    Actions --> Feedback: choose Continue planning
    Feedback --> Actions: Esc / preserve draft
    Actions --> BypassConfirmation: choose bypass
    BypassConfirmation --> Actions: cancel
    Actions --> ExternalEditor: Ctrl+G
    Review --> ExternalEditor: Ctrl+G
    Feedback --> ExternalEditor: Ctrl+G / stash draft
    ExternalEditor --> Actions: restore previous focus
    ExternalEditor --> Review: restore previous focus
    ExternalEditor --> Feedback: restore previous focus and draft
```

## G10 为什么重新打开

P20.4 已核对 TUI、Plain 和 ACP 的审批与同轮恢复。后来复查仍发现下列缺陷，不能用该次通过覆盖后续结果。

| 修复 | 应怎样复现和验收 |
|---|---|
| P20.R1 | 查授权来源和明确的终态意图。入口返回用户选择，不能自行签发权限。无头入口与独立 MCP 不提供人工审批界面 |
| P20.R2 | 反馈框分别在空行、行首、行中和行末取得焦点，核对一个可见的插入点并保持文本位置 |
| P20.R3 | 原先已有二次确认状态和按键分支，画面仍显示普通操作列表。修复后单独显示警告，默认选择返回。只有第二次明确选择 Yes 才发出 `Confirmed=true` |

`TestP20R3BypassConfirmationIsVisibleAndRequiresDistinctChoice` 同时核对呈现和意图。仅检查已经进入 `BypassConfirmation` 会漏掉原缺陷。若必须回退呈现层，先移除绕过权限的选项。恢复不可见确认或单次操作即可批准的流程，都应重新打开 G10。

## G24 防止输入穿过确认框

确认框优先处理 PageUp、PageDown 和鼠标。旧帧按钮的坐标不能继续使用。复查时先滚动正文，进入确认，分别翻页、改尺寸、点击原位置，再检查下层阅读位置、操作和反馈光标。确认以外的变化都要追查。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| G24 · G24 | 2026-07-28 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/g24-plan-confirmation-input-isolation.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g24-plan-confirmation-input-isolation.md) |
| P20 | 2026-07-24 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p20-plan-mode-interaction.md) |
| P20.0 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-0-reviewed-plan-approval.md) |
| P20.1 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-1-plan-review-state.md) |
| P20.2 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-2-plan-feedback-editor.md) |
| P20.3 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-3-plan-editor-terminal-round-trip.md) |
| P20.4 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-4-plan-entrypoint-closeout.md) |
| P20.H0 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-h0-plan-capability-precedence.md) |
| P20.R1 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-r1-plan-authorization.md) |
| P20.R2 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-r2-plan-feedback-cursor.md) |
| P20.R3 · G10 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p20-r3-plan-interaction-closeout.md) |

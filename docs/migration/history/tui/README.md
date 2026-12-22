# 终端交付档案

**Status:** historical

**Last verified:** 2026-12-22

> **Ownership:** 按主题定位交付时的结果、日期、根问题与复现方法。

这里按主题查找已完成的终端改动。排查当前界面先看[终端架构](../../../architecture/tui/README.md)。其他交付记录见[上一级索引](../README.md)。

[交互、验收与改进记录](#交互验收与改进记录) · [帧、选择与布局](#帧选择与布局) · [主题与视觉反馈](#主题与视觉反馈) · [任务浏览与切换](#任务浏览与切换)

## 交互、验收与改进记录

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [2026-07-25 找回工作区中的未提交改动](2026-07-25-dirty-worktree-recovery.md) | 2026-07-25 | [验证方法](2026-07-25-dirty-worktree-recovery.md#验证方法) |
| [G24 隔离方案确认框的输入](g24-plan-confirmation-input-isolation.md) · G24 | 2026-07-28 | [验证方法](g24-plan-confirmation-input-isolation.md#验证方法) |
| [G27 按执行结果记录最近命令](g27-result-bound-command-recency.md) · G27 | 2026-07-28 | [验证方法](g27-result-bound-command-recency.md#验证方法) |
| [终端实现对照 01 · 布局](implementation-maps/01-layout.md) | 2026-07-11 | [原始依据](implementation-maps/01-layout.md#证据要求) |
| [终端实现对照 02 · 消息](implementation-maps/02-messages.md) | 2026-07-11 | [原始依据](implementation-maps/02-messages.md#证据要求) |
| [终端实现对照 03 · 工具](implementation-maps/03-tools.md) | 2026-07-11 | [原始依据](implementation-maps/03-tools.md#证据要求) |
| [终端实现对照 04 · 输入与命令](implementation-maps/04-input.md) | 2026-07-11 | [验证方法](implementation-maps/04-input.md#verification-evidence) |
| [终端实现对照 05 · 权限](implementation-maps/05-permissions.md) | 2026-07-14 | [原始依据](implementation-maps/05-permissions.md#证据要求) |
| [终端实现对照 06 · 加载与进度](implementation-maps/06-spinner.md) | 2026-07-11 | [原始依据](implementation-maps/06-spinner.md#证据要求) |
| [终端实现对照 07 · 状态栏](implementation-maps/07-status.md) | 2026-07-11 | [原始依据](implementation-maps/07-status.md#证据要求) |
| [终端实现对照 08 · 会话与任务](implementation-maps/08-sessions.md) | 2026-07-11 | [原始依据](implementation-maps/08-sessions.md#证据要求) |
| [终端实现对照 09 · 样式与主题](implementation-maps/09-styling.md) | 2026-07-11 | [原始依据](implementation-maps/09-styling.md#证据要求) |
| [M0–M7 终端界面改造结果](m0-m7-completion-report.md) | 2026-07-11 | [验证方法](m0-m7-completion-report.md#verification-evidence) |
| [M0–M7 终端改造实施顺序](m0-m7-refinement-plan.md) | 2026-07-10 | 随文记录 |
| [P30.4 终端图文输入](p30-4-tui-media-projection.md) | 2026-07-30 | [验证方法](p30-4-tui-media-projection.md#验证方法) |
| [终端结构与交互改造的历史分工](workstreams.md) | 2026-07-11 | 随文记录 |

## 帧、选择与布局

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [G9.C 按 Markdown 语义识别表格](g9-c-goldmark-semantic-tables.md) | 2026-07-25 | [验证方法](g9-c-goldmark-semantic-tables.md#验证方法) |
| [G9.D 统一流式表格的渲染时机](g9-d-streaming-table-convergence.md) | 2026-07-25 | [验证方法](g9-d-streaming-table-convergence.md#验证方法) |
| [G9.E 移除表格渲染后的修补逻辑](g9-e-table-repair-deletion.md) · G9 | 2026-07-25 | [验证方法](g9-e-table-repair-deletion.md#验证方法) |
| [G11.B 滚动跟随与跳转提示](g11-b-scroll-follow-pill.md) | 2026-07-26 | [验证方法](g11-b-scroll-follow-pill.md#验证方法) |
| [G11.C 统一字符显示宽度的计算](g11-c-display-cell-profile-kernel.md) | 2026-07-26 | [验证方法](g11-c-display-cell-profile-kernel.md#验证方法) |
| [G11.D1 固定 Markdown 渲染环境](g11-d1-markdown-profile-projection.md) | 2026-07-26 | [验证方法](g11-d1-markdown-profile-projection.md#验证方法) |
| [G11.D2 用相同规则计算最终画面](g11-d2-final-frame-geometry.md) | 2026-07-26 | [验证方法](g11-d2-final-frame-geometry.md#验证方法) |
| [G11.D3 让跳转提示与点击区域对齐](g11-d3-shared-pill-geometry.md) | 2026-07-26 | [验证方法](g11-d3-shared-pill-geometry.md#验证方法) |
| [G11.E1 统一弹窗的尺寸计算](g11-e1-modal-geometry.md) | 2026-07-26 | [验证方法](g11-e1-modal-geometry.md#验证方法) |
| [G11.E2 Agent 与任务面板布局](g11-e2-agent-task-geometry.md) | 2026-07-26 | [验证方法](g11-e2-agent-task-geometry.md#验证方法) |
| [G11.E3 内容的水平布局](g11-e3-content-projection-geometry.md) | 2026-07-26 | [验证方法](g11-e3-content-projection-geometry.md#验证方法) |
| [G11.E4 选择器的布局与点击区域](g11-e4-picker-interaction-geometry.md) | 2026-07-26 | [验证方法](g11-e4-picker-interaction-geometry.md#验证方法) |
| [G11.F1 移除过渡期的布局逻辑](g11-f1-geometry-owner-deletion.md) | 2026-07-26 | [验证方法](g11-f1-geometry-owner-deletion.md#验证方法) |
| [G11.F2 终端布局验收](g11-f2-terminal-program-closeout.md) · G11 | 2026-07-26 | [复现步骤](../../verification/g11-f2-terminal-program-closeout.md) |
| [P27 选区与剪贴板](p27-selection-viewport-geometry.md) · G30 | 2026-07-28 | [原始依据](p27-selection-viewport-geometry.md#核验依据) |
| [P41.1 固定尺寸控件的显示宽度](p41-1-fixed-size-geometry-owner.md) · G25 | 2026-08-02 | [复现步骤](../../verification/p41-1-fixed-size-geometry-promotion.md) |
| [P41.2 限制 Markdown 渲染器池的容量](p41-2-bounded-markdown-renderer-pool.md) · G26 | 2026-08-02 | [复现步骤](../../verification/p41-2-renderer-pool-promotion.md) |

## 主题与视觉反馈

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P19.2.0 Revontuli 身份标记](p19-2-0-glyph-swap.md) | 2026-07-24 | [原始依据](p19-2-0-glyph-swap.md#核验依据) |
| [P19.2.1 加载时的呼吸星标](p19-2-1-spinner-pulse.md) | 2026-07-25 | [原始依据](p19-2-1-spinner-pulse.md#核验依据) |
| [P19.2.2 加载提示的颜色变化](p19-2-2-aurora-shimmer.md) | 2026-07-25 | [原始依据](p19-2-2-aurora-shimmer.md#核验依据) |
| [P19.3.0 Markdown 配色](p19-3-0-markdown-palette.md) | 2026-07-25 | [原始依据](p19-3-0-markdown-palette.md#核验依据) |
| [P19.3.1 按工具类别显示徽章](p19-3-1-tool-badges.md) | 2026-07-25 | [原始依据](p19-3-1-tool-badges.md#核验依据) |
| [P19.3.2 集中管理主题色值](p19-3-2-semantic-colors.md) | 2026-07-25 | [原始依据](p19-3-2-semantic-colors.md#核验依据) |
| [P19.3.3 让输入框边框反映模式](p19-3-3-composer-border.md) | 2026-07-25 | [原始依据](p19-3-3-composer-border.md#核验依据) |
| [P19.3.4 用户消息面板](p19-3-4-user-message-panel.md) | 2026-07-25 | [原始依据](p19-3-4-user-message-panel.md#核验依据) |
| [P19.3.5 欢迎页字标与主题验收](p19-3-5-welcome-wordmark.md) · G6, G7 | 2026-07-25 | [原始依据](p19-3-5-welcome-wordmark.md#核验依据) |
| [P35.1 终端通知的生命周期](p35-1-tui-notification-lifecycle.md) · G8 | 2026-07-31 | [复现步骤](../../verification/p35-1-tui-notification-lifecycle.md) |
| [P40.1 保留启动时选择的明暗主题](p40-1-startup-theme-polarity.md) · G12 | 2026-08-01 | [原文结论](p40-1-startup-theme-polarity.md#交付结果) |

## 任务浏览与切换

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P31.3 只读任务浏览器](p31-3-read-only-task-explorer.md) | 2026-07-31 | [复现步骤](../../verification/p31-3-read-only-task-explorer.md) |
| [P47.1 确认操作时锁定原执行目标](p47-1-task-explorer-action-intent.md) · G38 | 2026-08-07 | [原文结论](p47-1-task-explorer-action-intent.md#交付结果) |
| [P47.2 按工作项判断能否结束](p47-2-workitem-scoped-settlement.md) · G39 | 2026-08-07 | [原文结论](p47-2-workitem-scoped-settlement.md#交付结果) |
| [P47.3 切换到正确的子线程](p47-3-exact-thread-navigation.md) · G40 | 2026-08-07 | [原文结论](p47-3-exact-thread-navigation.md#交付结果) |
| [P47.4 在同一列表区分工作项与执行实例](p47-4-mixed-rows.md) | 2026-08-07 | [原文结论](p47-4-mixed-rows.md#交付结果) |
| [P47.5 筛选任务与切换焦点](p47-5-filter-focus.md) | 2026-08-07 | [原文结论](p47-5-filter-focus.md#交付结果) |
| [P47.6 从已有快照查看概览和动态](p47-6-snapshot-detail.md) | 2026-08-07 | [原文结论](p47-6-snapshot-detail.md#交付结果) |
| [P47.7 按需加载执行详情](p47-7-lazy-execution-detail.md) · G41 | 2026-08-07 | [原文结论](p47-7-lazy-execution-detail.md#交付结果) |

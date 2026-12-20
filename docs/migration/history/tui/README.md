# 终端交付档案

**Status:** historical

**Last verified:** 2026-12-20

> **Ownership:** 按主题定位交付时的结果、日期、根问题与复现方法。

这里按主题查找已完成的终端改动。排查当前界面先看[终端架构](../../../architecture/tui/README.md)。其他交付记录见[上一级索引](../README.md)。

[交互、验收与改进记录](#交互验收与改进记录) · [帧、选择与布局](#帧选择与布局) · [主题与视觉反馈](#主题与视觉反馈) · [任务浏览与切换](#任务浏览与切换)

## 交互、验收与改进记录

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [2026-07-25 Dirty-Worktree Recovery](2026-07-25-dirty-worktree-recovery.md) | 2026-07-25 | 见交付记录 |
| [G24 Plan Confirmation Input Isolation](g24-plan-confirmation-input-isolation.md) · G24 | 2026-07-28 | 见交付记录 |
| [G27 Result-Bound Command Recency](g27-result-bound-command-recency.md) · G27 | 2026-07-28 | 见交付记录 |
| [TUI Implementation Map 01: Layout and Visual Structure](implementation-maps/01-layout.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 02: Message Rendering and Conversation Display](implementation-maps/02-messages.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 03: Tool Calls and Results](implementation-maps/03-tools.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 04: Input and Commands](implementation-maps/04-input.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 05: Permission UX](implementation-maps/05-permissions.md) | 2026-07-14 | 见交付记录 |
| [TUI Implementation Map 06: Spinner, Loading, and Progress](implementation-maps/06-spinner.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 07: Status Bar and Footer](implementation-maps/07-status.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 08: Sessions, Tasks, and Agents](implementation-maps/08-sessions.md) | 2026-07-11 | 见交付记录 |
| [TUI Implementation Map 09: Styling and Theming](implementation-maps/09-styling.md) | 2026-07-11 | 见交付记录 |
| [Modern TUI M0-M7 Completion Report](m0-m7-completion-report.md) | 2026-07-11 | 见交付记录 |
| [Eino-Agent Modern TUI Execution Plan](m0-m7-refinement-plan.md) | 2026-07-10 | 见交付记录 |
| [P30.4 TUI Media Projection](p30-4-tui-media-projection.md) | 2026-07-30 | 见交付记录 |
| [TUI Workstream History](workstreams.md) | 2026-07-11 | 见交付记录 |

## 帧、选择与布局

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [G9.C Goldmark Semantic Tables](g9-c-goldmark-semantic-tables.md) | 2026-07-25 | 见交付记录 |
| [G9.D Streaming Table Convergence](g9-d-streaming-table-convergence.md) | 2026-07-25 | 见交付记录 |
| [G9.E Table Repair Deletion](g9-e-table-repair-deletion.md) · G9 | 2026-07-25 | 见交付记录 |
| [G11.B Scroll Follow And Jump Pill](g11-b-scroll-follow-pill.md) | 2026-07-26 | 见交付记录 |
| [G11.C Display-Cell Profile Kernel](g11-c-display-cell-profile-kernel.md) | 2026-07-26 | 见交付记录 |
| [G11.D1 Markdown Profile Projection](g11-d1-markdown-profile-projection.md) | 2026-07-26 | 见交付记录 |
| [G11.D2 Final-Frame Geometry](g11-d2-final-frame-geometry.md) | 2026-07-26 | 见交付记录 |
| [G11.D3 Shared Pill Geometry](g11-d3-shared-pill-geometry.md) | 2026-07-26 | 见交付记录 |
| [G11.E1 Modal Geometry](g11-e1-modal-geometry.md) | 2026-07-26 | 见交付记录 |
| [G11.E2 Agent And Task Geometry](g11-e2-agent-task-geometry.md) | 2026-07-26 | 见交付记录 |
| [G11.E3 Content Projection Geometry](g11-e3-content-projection-geometry.md) | 2026-07-26 | 见交付记录 |
| [G11.E4 Picker And Interaction Geometry](g11-e4-picker-interaction-geometry.md) | 2026-07-26 | 见交付记录 |
| [G11.F1 Geometry Owner Deletion](g11-f1-geometry-owner-deletion.md) | 2026-07-26 | 见交付记录 |
| [G11.F2 Terminal Program Closeout](g11-f2-terminal-program-closeout.md) · G11 | 2026-07-26 | [复现步骤](../../verification/g11-f2-terminal-program-closeout.md) |
| [P27 Selection Viewport Geometry And Clipboard Closeout](p27-selection-viewport-geometry.md) · G30 | 2026-07-28 | 见交付记录 |
| [P41.1 Fixed-Size Geometry Owner](p41-1-fixed-size-geometry-owner.md) · G25 | 2026-08-02 | [复现步骤](../../verification/p41-1-fixed-size-geometry-promotion.md) |
| [P41.2 Bounded Markdown Renderer Pool](p41-2-bounded-markdown-renderer-pool.md) · G26 | 2026-08-02 | [复现步骤](../../verification/p41-2-renderer-pool-promotion.md) |

## 主题与视觉反馈

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P19.2.0 Revontuli Glyph Swap](p19-2-0-glyph-swap.md) | 2026-07-24 | 见交付记录 |
| [P19.2.1 Revontuli Spinner Breathing Pulse](p19-2-1-spinner-pulse.md) | 2026-07-25 | 见交付记录 |
| [P19.2.2 Aurora Spinner Shimmer](p19-2-2-aurora-shimmer.md) | 2026-07-25 | 见交付记录 |
| [P19.3.0 Revontuli Markdown Palette](p19-3-0-markdown-palette.md) | 2026-07-25 | 见交付记录 |
| [P19.3.1 Revontuli Tool Category Badges](p19-3-1-tool-badges.md) | 2026-07-25 | 见交付记录 |
| [P19.3.2 Revontuli Semantic Colors](p19-3-2-semantic-colors.md) | 2026-07-25 | 见交付记录 |
| [P19.3.3 Revontuli Composer Border](p19-3-3-composer-border.md) | 2026-07-25 | 见交付记录 |
| [P19.3.4 Revontuli User-Message Panel](p19-3-4-user-message-panel.md) | 2026-07-25 | 见交付记录 |
| [P19.3.5 Revontuli Welcome Wordmark And P19 Closeout](p19-3-5-welcome-wordmark.md) · G6, G7 | 2026-07-25 | 见交付记录 |
| [P35.1 TUI Notification Lifecycle](p35-1-tui-notification-lifecycle.md) · G8 | 2026-07-31 | [复现步骤](../../verification/p35-1-tui-notification-lifecycle.md) |
| [P40.1 Startup Theme Polarity](p40-1-startup-theme-polarity.md) · G12 | 2026-08-01 | 见交付记录 |

## 任务浏览与切换

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P31.3 Read-only Task Explorer](p31-3-read-only-task-explorer.md) | 2026-07-31 | [复现步骤](../../verification/p31-3-read-only-task-explorer.md) |
| [P47.1 Task Explorer Exact Pending Action Intent](p47-1-task-explorer-action-intent.md) · G38 | 2026-08-07 | 见交付记录 |
| [P47.2 WorkItem-Scoped Settlement](p47-2-workitem-scoped-settlement.md) · G39 | 2026-08-07 | 见交付记录 |
| [P47.3 Exact Thread Navigation](p47-3-exact-thread-navigation.md) · G40 | 2026-08-07 | 见交付记录 |
| [P47.4 Mixed Rows and Stable Selection](p47-4-mixed-rows.md) | 2026-08-07 | 见交付记录 |
| [P47.5 Filter and Focus Navigation](p47-5-filter-focus.md) | 2026-08-07 | 见交付记录 |
| [P47.6 Snapshot Detail Structure](p47-6-snapshot-detail.md) | 2026-08-07 | 见交付记录 |
| [P47.7 Lazy Execution Detail](p47-7-lazy-execution-detail.md) · G41 | 2026-08-07 | 见交付记录 |

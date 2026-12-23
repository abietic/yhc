# 无色、低动效与可读性

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 终端能力和配置决定可用模式，`internal/tui.App` 负责交互与最终画面，渲染组件保留文字语义和显示宽度。

把同一条待批准请求分别放在彩色终端与 `NO_COLOR=1` 环境中。两种画面都应能从文字辨认请求、等待状态和可选动作。再单独改变宽度或动效设置，避免把截断问题误判为配色问题。

## 无色模式

`NO_COLOR` 或 `TERM=dumb` 让终端使用 `ColorNone`。[`finalizeView`](../../../internal/tui/app.go) 清理整帧的样式控制序列，链接保留可见文字。原始历史本身也必须没有控制序列。

特别检查 Plan 反馈输入框。它在临时副本中预留一格，绘制文字光标 `▏`，让无色终端仍能辨认当前位置和当前字符。正文、光标索引、撤销、焦点与视口不变。试空行、行首、行中和行末，尤其注意最后一个单元格。

## 低动效模式

[`runTUI`](../../../cmd/yhc/cmd/root.go) 会读取生效的设置、`YHC_REDUCED_MOTION` 与 `YHC_ACCESSIBILITY`。低动效会停用装饰动画和不必要的光标闪烁。Plan 反馈光标保持可见，输入和提交照常工作。

验收时还要看状态能否更新。进展、Agent、待处理请求、权限截止时间和后台轮询仍需推进，经过的时间和用量仍可能变化。计时策略见[加载动画](visual-design.md#加载动画)。

## 用文字区分状态

状态栏、任务、工具、Agent、侧栏、等待提示与历史模式都要有文字。例如[工具记录](../../../internal/tui/tool_history_renderer.go)显示等待、执行中、完成或失败。去掉颜色后，仍应能看出请求是什么、需要用户做什么。

## 原始历史记录

对话展开视图默认显示格式化内容，按 `r` 切换为[原始文字](../../../internal/tui/chat.go)。可以搜索和复制，切换不会改写记录。恢复选择器中的对话预览是另一份只读投影，不提供这个切换动作。

## Unicode 与显示宽度

用同一段含中文、组合字符、emoji、制表符和链接的消息对照窄屏与宽屏。换行不能拆坏 UTF-8，侧栏和整帧不得越界。调整大小或主题后，要看选区、跳转按钮和审批按钮是否仍与画面一致。表格渲染、字符宽度、缓存和点击位置的判定集中在[表格与显示宽度](visual-design.md#表格与显示宽度)和[最终画面与选区](visual-design.md#最终画面与选区)。

## 适用范围

| 检查方式 | 可以证明什么 | 仍需另外检查什么 |
|---|---|---|
| 渲染器和归并器测试 | 文字、逻辑列宽、光标与交互状态 | 真实终端如何处理字节 |
| PTY | 发出的字节、改尺寸、重绘、点击路由与模式恢复 | 字形像素与字体回退 |
| 实机光标位置诊断 | 有明确终端名称、版本、字体与回退配置的那一种组合 | 其他终端、字体以及读屏协议 |

`/terminal` 对实机匹配显示 `Terminal/font: not inferred`。[`TestG11F2PhysicalGridDiagnostic`](../../../internal/tui/g11f2_terminal_closeout_unix_test.go) 需显式启用并直接使用控制终端。这些检查也不表示已支持读屏协议或在终端中绘制图片。

## 核验依据

- [无色、文字、低动效和原始历史](../../../internal/tui/accessibility_test.go) · [配置合并](../../../engine/config/accessibility_test.go)
- [Plan 光标与编辑状态](../../../internal/tui/plan_feedback_editor_test.go) · [实际 PTY 字节](../../../internal/tui/plan_feedback_cursor_pty_unix_test.go)
- [单元格策略](../../../internal/tui/display_cell_test.go) · [边界和布局](../../../internal/tui/layout_regions_test.go) · [整帧宽度](../../../internal/tui/display_cell_g11d2_test.go)
- [语义表格与控制字符](../../../internal/tui/table_semantic_test.go) · [流式与完成态比较](../../../internal/tui/g9d_streaming_table_test.go)

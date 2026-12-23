# 终端主题切换和启动配色

**Status:** historical
**Closed gaps:** G6, G7, G12
**Last verified:** 2026-12-23

> **Ownership:** 解释 P19 的视觉决定与 P40 的启动修复，区分样稿、真实终端和验收范围。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/visual-design.md)

[Revontuli 样稿](revontuli/README.md)保留替换前的设计取舍。当时主要问题是借用了其他产品的标识，以及换主题后新旧组件颜色不一致。验收必须同时查看当前窗口、未激活线程、以后创建的视图、弹窗和已经缓存的消息。

## P19 哪些变化一起交付

| 分期 | 处理方式 | 需要保持的行为 |
|---|---|---|
| P19.0–1 | App 持有统一样式来源，渲染缓存区分主题代次。依据终端背景限制修正浅色色板和角色留白 | 显式 `/theme` 优先于本进程的启动选择，无效输入不改变活动主题 |
| P19.2.0–2 | 统一聊天、系统、助手和模型字形，以星标脉动和动词渐变表示等待 | 沿用原有计时，减少动态效果时仍可识别状态 |
| P19.3.0–2 | 统一完整、流式和方案中的 Markdown 配色，工具徽章按语义区分，集中声明颜色 | 组件按用途选色，避免局部覆盖漏掉主题切换 |
| P19.3.3–5 | 输入框边框区分模式，用户消息逐行绘制，欢迎页改用项目字标 | 紧凑、简化角色、完整边框和宽屏仍保留尺寸、行数、编辑区与状态栏位置 |

P19.3.5 才合并验收 G6、G7。原记录中 `BenchmarkAppViewExplicitLayout` 每次 402 次分配，直接渲染静态字标 94 次，两者测量对象不同。30 FPS 的流式批处理约束保留。通知何时消失另由 [P35](notifications.md) 处理。

## P40.1 明确指定浅色却以深色启动

原启动逻辑会把已知的浅色请求落到默认深色。修复把 `light-daltonized` 映射到 Daybreak，`dark-daltonized` 映射到 Polar Night，只保持明暗方向，没有复刻参考色板或证明其无障碍效果。

这两个名字只供启动解析。当时按环境变量、配置、终端能力的顺序选择。无效值记录来源与有界问题后继续下一层，不能按任意 `light-` 前缀猜测。运行时 `/theme` 独立校验，仍拒绝这两个启动专用名。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P19 | 2026-07-25 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p19-tui-revontuli-identity.md) |
| P19.2.0 | 2026-07-24 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-2-0-glyph-swap.md) |
| P19.2.1 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-2-1-spinner-pulse.md) |
| P19.2.2 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-2-2-aurora-shimmer.md) |
| P19.3.0 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-3-0-markdown-palette.md) |
| P19.3.1 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-3-1-tool-badges.md) |
| P19.3.2 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-3-2-semantic-colors.md) |
| P19.3.3 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-3-3-composer-border.md) |
| P19.3.4 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-3-4-user-message-panel.md) |
| P19.3.5 · G6, G7 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p19-3-5-welcome-wordmark.md) |
| P40.1 · G12 | 2026-08-01 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p40-1-startup-theme-polarity.md) |

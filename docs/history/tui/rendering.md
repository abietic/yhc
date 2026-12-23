# 固定尺寸布局和渲染器缓存

**Status:** historical
**Closed gaps:** G25, G26
**Last verified:** 2026-12-23

> **Ownership:** 记录 P41 如何让显示与命中共用尺寸，以及如何限制长期渲染的内存增长。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/visual-design.md)

[G11](frame.md) 统一了显示宽度。P41 又解决了两处后续差异。固定尺寸的组件还可能自行计算边框，长期切换环境则会不断积累渲染器。

## P41.1 同一次计算产出文字与位置

`DisplayCellProfile` 的一次投影给出渲染文本、行数和交互区域。传入的正文宽度含水平内边距，不含启用的两侧边框。只指定宽度时取自然高度，固定高度指完整渲染高度。

复查窄窗口中的宽字符，按最后呈现的行列检查点击区域。类型感知的源码检查也不再允许旧的 Lip Gloss 固定 Width、Height 旁路，避免同一内容被另一套宽度重新排版。

## P41.2 哪些渲染器可以复用

两个全局无界映射被环境内的私有池取代。App 跨主题与几何代次保留同一个池。零值 `StreamingMarkdown` 兼容调用者自有池。每池索引容量 32。

键包括宽度、语义主题、颜色配置、显示单元配置、主题与几何代次、选择模式。命中时更新访问顺序。未命中先构建，成功后才在满时淘汰最近最少使用项。构建失败返回安全的字面输出，不缓存失败结果。

验收要经过 32 项以上的不同键，再回访旧键，并发比较不同环境的内容和配色。32 限制的是索引中的条目，不能据此推定进程内存或并行调用总量。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P41.1 · G25 | 2026-08-02 · project-native | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p41-1-fixed-size-geometry-owner.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p41-1-fixed-size-geometry-owner.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p41-1-fixed-size-geometry-promotion.md) |
| P41.2 · G26 | 2026-08-02 · project-native | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p41-2-bounded-markdown-renderer-pool.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p41-2-renderer-pool-promotion.md) |

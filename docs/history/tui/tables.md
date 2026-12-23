# 从竖线拆分到语义表格

**Status:** historical
**Closed gaps:** G9
**Last verified:** 2026-12-23

> **Ownership:** 记录 G9 如何修正 Markdown 表格解析、显示列宽和流式收尾。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/visual-design.md)

在表格里加入行内代码、转义竖线、汉字和组合字符。如果先按字符 `|` 拆分，再用字节或 rune 数量补齐，单元格边界和终端宽度都可能算错。

```mermaid
flowchart TD
    accTitle: Markdown 表格中的显示单元
    accDescr: 从原始 Markdown 解析表格，再按显示单元计算列宽，保持文本和终端几何一致。
    Source["canonical Markdown source"] --> AST["Goldmark AST"]
    AST --> Table["semantic table nodes"]
    Table --> Runs["styled logical runs"]
    Runs --> Clusters["WidthProfile clusters"]
    Clusters --> Layout["size, wrap, pad, borders"]
    Layout --> Encode["ANSI and OSC encoding"]
    Encode --> Frame["final display-cell composition"]
```

| 阶段 | 修复与复核方式 |
|---|---|
| G9.A | 用独立失败样例记录列错位，避免把渲染器自己的测量结果当成预期 |
| G9.B | 几何计算共用不可变 `WidthProfile`，按终端显示单元计算 |
| G9.C | 用 Goldmark GFM 语法树识别完整顶层表格，保留单元格的语义行内片段 |
| G9.D | `StreamingMarkdown` 区分正在增长的片段与稳定内容。对比嵌套、稳定和最终渲染，缓存也要区分环境 |
| G9.E | 把完整表格的尺寸计算归到渲染路径，删去事后再次修补的启发式逻辑 |

单元格对齐之后，正文裁剪、状态栏和点击区域仍可能按另一种宽度计算。[G11](frame.md) 继续追踪同一帧的测量与命中。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| G9 | 2026-07-25 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/g9-markdown-display-cell-geometry.md) |
| G9.C | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g9-c-goldmark-semantic-tables.md) |
| G9.D | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g9-d-streaming-table-convergence.md) |
| G9.E · G9 | 2026-07-25 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g9-e-table-repair-deletion.md) |

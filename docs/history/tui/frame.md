# 一帧里的文字、边框和点击位置怎样对齐

**Status:** historical
**Closed gaps:** G11
**Last verified:** 2026-12-23

> **Ownership:** 归并 G11 从滚动跟随与列宽差异到真实 PTY 验收的证据。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/layout.md)

向上翻阅历史时，即使没有新消息，也可能需要返回底部。绘制的返回提示和可点区域也必须相符。两条改动在 G11.D3 汇合。

```mermaid
flowchart TD
    accTitle: 终端帧完整性工作的先后关系
    accDescr: 状态跟随与显示宽度两条路径在提示区域汇合，之后核对交互控件并完成终端验收。
    A["G11.A: independent evidence"] --> B["G11.B: follow and pill state"]
    A --> C["G11.C: profile kernel"]
    C --> D1["G11.D1: Markdown profile propagation"]
    D1 --> D2["G11.D2: frame, sidebar, and status"]
    B --> D3["G11.D3: pill geometry"]
    D2 --> D3["G11.D3: pill geometry"]
    D2 --> E1["G11.E1-E4: bounded interactive surfaces"]
    D3 --> E1
    E1 --> F1["G11.F1: legacy-owner deletion"]
    F1 --> F2["G11.F2: PTY and closeout"]
```

| 分期 | 问题与判断依据 |
|---|---|
| G11.A–B | 先保留独立失败证据，再把跟随状态和离底后的新增数分开。新消息到达时不能夺走历史阅读位置 |
| G11.C | 从[表格修复](tables.md)扩展到 `DisplayCellProfile`，统一字符宽度约定 |
| G11.D1–D3 | App 把主题和列宽传给 Markdown、最终帧、侧栏和状态。提示的绘制与命中消费同一配置 |
| G11.E1–E4 | 依次覆盖弹窗、Agent 与任务面板、裁剪与补齐、选择器和交互层。按实际显示位置计算控件 |
| G11.F1 | 删除临时重复测量路径。后续[固定尺寸与缓存](rendering.md)继续处理剩余边界 |
| G11.F2 | 只补测试和文档，未改生产行为 |

## 哪些终端场景真的跑过

语义表格 PTY 覆盖 32、48、72 列。另一个实际 Bubble Tea 备用屏幕程序从 40 列起，同一会话依次调整到 48、72、80、120、150、180 列。正常布局检查表格、固定历史、跳转提示及命中区、状态和一次 SGR 主键点击。宽布局还检查活动 Agent 行。

流式输出跨越调整尺寸，后续帧另查主题切换和无颜色显示。捕获要能核对备用屏和鼠标跟踪的进入退出、最后一次调整后的重绘、光标恢复、模式退出与父进程标记的顺序。测试不覆盖任意终端字体或物理显示器。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| G11 分期 | 2026-07-26 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/g11-tui-frame-integrity/README.md) |
| 列宽契约 | 2026-07-26 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/g11-tui-frame-integrity/display-cell-geometry.md) |
| 跟随与提示 | 2026-07-26 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/g11-tui-frame-integrity/scroll-follow-pill.md) |
| G11.A | 2026-07-26 | [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/g11-a-frame-integrity-characterization.md) |
| G11.B | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-b-scroll-follow-pill.md) |
| G11.C | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-c-display-cell-profile-kernel.md) |
| G11.D1 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-d1-markdown-profile-projection.md) |
| G11.D2 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-d2-final-frame-geometry.md) |
| G11.D3 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-d3-shared-pill-geometry.md) |
| G11.E1 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-e1-modal-geometry.md) |
| G11.E2 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-e2-agent-task-geometry.md) |
| G11.E3 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-e3-content-projection-geometry.md) |
| G11.E4 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-e4-picker-interaction-geometry.md) |
| G11.F1 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-f1-geometry-owner-deletion.md) |
| G11.F2 · G11 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g11-f2-terminal-program-closeout.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/g11-f2-terminal-program-closeout.md) |

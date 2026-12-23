# 从单个聊天窗口到多线程终端

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 保留 M0 至 M7 的原始问题、实现顺序和当时的验收口径。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/README.md)

早期终端能显示聊天和 Agent 面板，但等待授权的线程、可恢复记录与主界面各自维护状态。改造先确定运行时事实，再让终端投影和切换。

| 阶段 | 交付焦点 | 复查时观察什么 |
|---|---|---|
| M0 | 调研与交互契约 | 用同一用户行为对照不同入口，见[九项界面对照](interface-map.md) |
| M1 | 运行状态和进展 | 会话、线程、轮次、Agent、序号和因果身份能否随事件重放 |
| M2 | Agent 详情、来源与控制 | 切换详情或执行控制时能否辨认同一实例 |
| M3 | 线程切换和提醒 | 权限和提问是否回到目标线程 |
| M4 | 历史、工具与流式输出 | 持续更新时能否稳定显示并保留进展 |
| M5 | 结构化输入 | 能否区分直接发送、排队与引导 |
| M6 | 会话检查和恢复 | 已保存、不可读、已淘汰与可恢复如何区分 |
| M7 | 布局、无障碍与清理 | 对照终端尺寸、键盘路径、还原与性能证据 |

2026-07-11 的结项记录为 3,515 项测试、四个平台构建通过。30 FPS 批处理、p95、预期画面和 PTY 工作流分别验证。构建数量不能说明四个平台都在真实终端上看过画面。

后续问题分别查[输出阻塞](output.md)、[整帧宽度](frame.md)和[选择复制](selection.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 最初分工 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/workstreams.md) |
| M0–M7 实施顺序 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/m0-m7-refinement-plan.md) |
| M0–M7 结项 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/m0-m7-completion-report.md) |

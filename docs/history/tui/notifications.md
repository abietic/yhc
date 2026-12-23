# 终端空闲时通知为什么不会消失

**Status:** historical
**Closed gaps:** G8
**Last verified:** 2026-12-23

> **Ownership:** 说明 P35.1 如何安排通知送达、计时和退出，避免渲染读操作兼任清理。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/notifications.md)

过去通知可能要等下一次输入触发重绘才消失。修复后，通知送达和过期都进入 Bubble Tea 的更新循环。状态栏仍保留最新三条、`(+N)` 后缀以及信息、成功、警告、错误四类样式。

1. 在 `tea.NewProgram` 之后、`Program.Run` 之前接入适配器。引擎只复制消息和级别到有界邮箱。唯一投递循环在锁外发送，启动或重绘受阻时不反压引擎。
2. `App.Update` 接受消息时才开始计算 5 秒可见期。读取和渲染不改动通知栈。只调度最早截止时间，按代次丢弃旧计时，触发时清理所有到期项。
3. 停止程序后先关闭适配器，拒绝后续消息，清掉待处理值并等待投递循环退出，再关闭终端输出。

复查时送达通知后停止输入，确认仍会按时消失。替换通知后让旧计时到达，确认不会清掉新消息。焦点只限制外部通知，减少动态效果也不能阻止进程内送达和过期。Plain、无头、ACP、独立 MCP、日志、BEL 和桌面通知另有处理路径。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P35 | 2026-07-31 · combine | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p35-tui-notification-lifecycle.md) |
| P35.1 · G8 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p35-1-tui-notification-lifecycle.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p35-1-tui-notification-lifecycle.md) |

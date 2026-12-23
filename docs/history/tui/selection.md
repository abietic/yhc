# 复制出来的文字为什么可能和选区不一致

**Status:** historical
**Closed gaps:** G30
**Last verified:** 2026-12-23

> **Ownership:** 说明 P27 如何绑定同一帧的选择和提取，以及怎样区分剪贴板请求与成功。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/layout.md)

先定位选择时屏幕上是哪一帧，再查提取的文本，最后检查传输结果。只对比截图无法定位哪一层出了错。

```mermaid
flowchart TD
    accTitle: 从屏幕坐标到选择与复制
    accDescr: 鼠标行号经过聊天区和视口映射，命中目标决定动作或文本提取范围。
    Screen["screen mouse row"] --> AppRect["App chat rectangle"]
    AppRect --> Projection["ChatView final-frame projection"]
    Render["ChatView.Render"] --> Projection
    Projection --> Hit["transcript item, line, cell"]
    Projection --> Highlight["visible highlight rows"]
    Projection --> Edge["drag content bounds"]
    Projection --> Action["pill and Agent trace targets"]
    Hit --> Selection["Selection plus content identity"]
    Selection --> Extract["exact extraction"]
    Extract --> Clipboard["typed clipboard command result"]
```

## P27.1 到 P27.2 从屏幕坐标得到文本

每帧合成后区分空白、固定区、填充、记录、条目间隔和跳转提示。只有记录行能作为端点。命中、高亮、拖动范围、提示和 Agent 跟踪使用同一份不可变投影。内容身份变化时先清除旧选择。

软换行不加入字节，语义换行和跨条目边界各保留一个换行。保留有意义的空白，排除纯展示或控制字节，端点覆盖完整字素。双击、三击、正反向拖动、键盘扩展和按代次核对的 50 ms 边缘滚动共用这组语义行。

## P27.3 复制到了哪里

每次只等待一个请求 ID 和调用方。空文本、无效 UTF-8 或超过 262,144 个源字节，在传输前失败。

| 传输结果 | 能给用户的反馈 |
|---|---|
| 原生辅助程序用固定参数和 stdin 发送，2 秒期限内退出码为零 | 可以确认复制成功 |
| 直接、tmux 或 screen 的 OSC 52 通过与渲染相同的 `TerminalOutput` 写出 | 已请求终端复制，未收到剪贴板确认 |
| 忙碌、不可用、超时、取消、输出部分写入或已关闭 | 不能宣称成功 |

输出失败会取消已接纳的辅助程序，最终反馈以类型化结果为准。命令是否写入最近使用另见 [G27](../engine/commands.md#g27-最近使用什么时候改变)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P27 · G30 | 2026-07-26 至 07-28 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p27-tui-selection-viewport-geometry.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p27-selection-viewport-geometry.md) |

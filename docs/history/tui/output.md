# 终端阻塞后，写入和退出谁先结束

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 分开记录 P15 的底层故障、项目修复与终端还原证据。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/terminal-lifecycle.md)

Bubble Tea v1.3.10 的直接探针在底层写入受阻时卡在退出流程，写入错误也可能被忽略。P15.0 保留了这个失败。P15.1 修复的是产品使用的输出路径，直接使用未包装的 `io.Writer` 仍有原风险。

## 只允许一包输出在途

`TerminalOutput` 是传给 Bubble Tea 的唯一写入者。请求通道无缓冲，写入方同步取得结果。最多复制并持有一个在途包，首次底层错误只报告一次。写入预算 750 ms，排空 1 秒，平台中断 250 ms。先停止写入者，再兜底还原终端，此后不能有迟到的字节。

| 当时的观察 | 解释范围 |
|---|---|
| 可控的写入阻塞、立即失败和延迟解除 | 证明适配器可按顺序停止，无法预测每台终端填满缓冲区所需的字节数 |
| Unix PTY 暂停读取并持续接收进展 | 还原序列完整且先于父 shell 标记。覆盖原始模式、备用屏幕、鼠标、焦点和括号粘贴 |
| 跳过一帧展示 | 引擎快照仍保留未结交互与终态，不能靠丢运行事件减压 |
| 每包约 0.75 微秒，442 B，6 次分配 | 单次环境观测，不能当成跨平台性能预算 |
| Windows 构建 | 只核对句柄和线程 API 编译，未在当时环境实测阻塞句柄上的 `CancelSynchronousIo` |

当前复核从[终端测试要求](../../contributing/testing-strategy.md#哪些结论需要真实终端)开始。历史脚本使用当时的程序路径。重新引入直接写入会绕过中断和错误报告。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P15.0–P15.1 | 2026-07-17 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p15-terminal-output-resilience.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/terminal-output-resilience.md) |

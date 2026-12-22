# S5B 用独立结果检验运行时顺序

**Status:** active-plan
**Created:** 2026-08-09
**评审时状态**　Ready · F0 后从 B1 开始。

> **Ownership:** 保留 S5B 评审时的前提、验证顺序与尚未确认的结果。

[实施记录](README.md) · [迭代质量 S5 的收尾条件](../specs/2026-08-09-iteration-quality-s5-completion-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md) · [当前执行队列](../../migration/PLAN.md)

要判断顺序有没有错，先选一个实现之外能观察到的结果。比如，队列在内存里变空，可能是请求已执行，也可能是请求丢了。B1 同时查看落盘消息和下一轮模型输入，才能区分两种情况。

## 评审时的验收条件

原方案以 F0 为前提，按 B1 到 B4 分别验收。下表链接当前仓库的测试。新增用例在原实现上通过，说明补上了测试覆盖，不能据此声称修复过缺陷。

| 场景 | 改变一个条件 | 从哪里判断 |
|---|---|---|
| [B1 追加入队](../../../engine/queued_followup_ordering_test.go) | 第一轮还没结束就追加一条请求 | 先落盘上一轮的最终回答，再记录一次追加请求。下一轮输入只含一份该请求 |
| [B2 压缩后重启](../../../engine/query_autocompact_recovery_test.go) | 关闭原引擎，用新引擎恢复同一会话 | 送给模型的内容保留摘要和最近消息，已替换的旧原文没有重新出现 |
| [B3 子任务完成](../../../scripts/e2e/harness_test.go) | 用真实二进制和本地模拟服务连续恢复两次 | 子任务只派发一次。父会话只落一份结果和一份回执。每次恢复还能读到同一份历史结果 |
| [B4 终端退出](../../../cmd/yhc/cmd/terminal_shutdown_shell_tree_pty_unix_test.go) | 在伪终端里启动带子进程的命令，再退出 YHC | 子进程从存活变为退出，终端模式恢复到启动前的值 |

## 如何复核

在仓库根目录运行，需安装 Go 和 Git。B3 和 B4 使用本机回环网络，B4 还需要 Unix 伪终端。所有用例都无需模型密钥。

```sh
scripts/go-cache go test ./engine -run '^(TestQueuedFollowUpStartsAfterPriorTerminalAndPersistsOnce|TestAutoCompactRestartUsesDurableBoundaryNotOriginalHistory)$' -count=1 -v
scripts/go-cache go test ./scripts/e2e -run '^TestAgentCompletionRealBinaryDeliversOnceAcrossRestart$' -count=1 -v
scripts/go-cache go test ./cmd/yhc/cmd -run '^TestTUITerminalShutdownRestoresTermiosAndKillsOwnedShellTreePTY$' -count=1 -v
```

逐项查找同名用例的 `PASS`。跳过或没有匹配到测试时，这一项仍未验证。遇到失败，保留第一次输出，按[缺陷复现步骤](../../contributing/testing-strategy.md#把缺陷变成回归测试)定位。

B1 的迟到事件和 B2 的压缩失败回退需要各自的断言。正常恢复成功无法覆盖这些异常。伪终端的结果也不能替代[真实终端验收](../../contributing/testing-strategy.md#哪些结论需要真实终端)。

[原始任务清单](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/plans/2026-08-09-iteration-quality-s5b-regression-oracles.md)

# 模型轮为什么不直接执行工具

**Status:** historical
**Closed gaps:** G23
**Last verified:** 2026-12-23

> **Ownership:** 记录 P26.1 移除不可到达的即时执行分支后，工具调用在哪一步才生效。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/model-and-tool-execution.md)

在生产路径中，模型流解析出一条看似完整的调用后，仍要等流结束并完成分类。若中途截断，不能留下已经发生的工具副作用。[P13](project-graph.md) 先解决了可达路径，P26.1 再清理剩余的不可达实现。

| 边界 | 清理后保留的责任 |
|---|---|
| `runCanonicalModelRound` | 用延后收集器消费完整流并分类，不能分发工具 |
| ProjectGraph | 在图状态副本中传递已提交的调用 |
| `runCanonicalToolRound` | 决定稳定调度、重复调用准入、授权、Hook、进展、中断、取消、执行与结果结算 |

移除切换即时执行的输入字段与关联分支，使执行顺序由结构保证。复核时同时关注截断前的有效参数是否仍未执行、正常调用是否只执行一次、结算顺序以及取消后的收尾。恢复旧分支会重新引入第二处执行责任，不能用来处理某个入口的展示差异。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P26 · G23 | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p26-canonical-model-round-owner-cleanup.md) |

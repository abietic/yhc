# P38 至 P45 当时如何取舍

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 逐项记录一次缺口评估中的采纳、暂缓和随后变化。

[设计与交付](../README.md) · [当前队列](../../migration/PLAN.md)

九个已复现缺口分别映射到八个阶段。P41 同时处理两个问题。接受某项调查或契约，不会自动采纳后续实现。

| 阶段 | 当时的问题和取舍 | 结果与后续 |
|---|---|---|
| P38 | G34 推理记录来源，`adapt` | P38.0 绑定[提供方与来源](../models/message-origin.md)，关闭 G34 |
| P39 | G2 工作区回滚，`project-native` | [刻画恢复契约](../sessions/files.md)，当时没有接受通用写回服务，G2 保留 |
| P40 | G12 主题明暗，`adapt` | [启动映射](../tui/theme.md)保留已知主题的明暗，关闭 G12 |
| P41 | G25 尺寸、G26 缓存，`project-native` | [几何投影和有界池](../tui/rendering.md)分两次交付 |
| P42 | G28 执行隔离，`project-native` | [P42.0](../permissions/guest-isolation.md)先固定策略，P51 后仍有未覆盖的进程和资源 |
| P43 | G29 仓库评测，`combine` | 在一次性仓库验证后交付[可重复基线](evaluation.md)，关闭 G29 |
| P44 | G14 审核器强制介入，`defer` | 缺代表性样本和延迟证据，需先满足[启用条件](../../migration/verification/p22-enforcement-promotion-readiness.md) |
| P45 | G21 目标默认启用，`defer` | 当时暂缓，之后按 [P49](../sessions/goal.md) 的独立证据改变默认值 |

当时的评审先看风险，编号不决定执行顺序。证据不足不能当成风险为零。今天待解决的问题见[现行清单](../../migration/REMAINING.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P38–P45 | 2026-08-01 · mixed | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p38-p45-next-product-intake.md) |

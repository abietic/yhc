# 按评审时的条件复核计划

**Status:** active-plan
**Last verified:** 2026-12-23

> **Ownership:** 保留尚需结合现场、环境或实际改动判断的实施计划，链接相应决策。

先看[执行队列](../PLAN.md)。这里的状态只描述评审时的计划。要判断是否已经实现，按各页的复核步骤查对应提交和实测。已定案的主题见[设计与交付](../../history/README.md)。

## 文档与迭代验证

F0 先区分证据查询和推送判定，A、B、C 分别处理工作树、回归测试和计时。S4 产品模块验收仍需获准的真实改动。

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [S5A 校准计划状态与工作树清单](s5a-worktrees.md) | [迭代质量 S5 的收尾条件](../../history/project/verification.md) | Active · F0 已执行，原定按 A1 至 A3 验收 |
| [S5B 用独立结果检验运行时顺序](s5b-runtime-tests.md) | [迭代质量 S5 的收尾条件](../../history/project/verification.md) | Ready · F0 后按 B1 至 B4 分项验收 |
| [S5C 测量验证与钩子耗时](s5c-timing.md) | [迭代质量 S5 的收尾条件](../../history/project/verification.md) | Ready · F0 后先统计，再比较启动耗时 |

## 桌面工作台

[PR #14](https://github.com/abietic/yhc/pull/14) 已合并。新会话慢加载时的选择顺序仍须区分自动化与实机证据。

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [将 Desktop 工作台移植到公开代码树](desktop-port.md) | [Desktop 工作台的移植边界](../../history/desktop/workbench.md) | Active · 实现完成，提交与实机另验 |
| [创建会话后立即切换到新会话](desktop-activation.md) | [新建会话的激活顺序](../../history/desktop/workbench.md#新建会话何时切换) | Active · 定向检查完成，实机另验 |

## 公开发布与工作区切换

[PR #16](https://github.com/abietic/yhc/pull/16) 和 [PR #20](https://github.com/abietic/yhc/pull/20) 提供工具与修正。确认具体工作区已完成切换，需要相应现场记录。

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [归档前怎样证明工作区可恢复](workspace-backup.md) | [公开工作区切换与私有归档](../../history/project/workspace.md#恢复清单与归档条件) | Active · 当时已有分支提交，未确认现场切换 |
| [切换工作目录前后如何核对](workspace-cutover.md) | [公开工作区切换与私有归档](../../history/project/workspace.md) | Ready · 迁移前需复核现场 |

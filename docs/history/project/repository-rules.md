# 仓库指令与缺口编号怎样保持一致

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 解释指令归属和已关闭缺口的唯一性检查，区分示例、历史编号与当前清单。

[设计与交付](../README.md) · [当前实现](../../contributing/documentation-policy.md)

## 查询由谁执行

旧指令把管理会话与实际遍历混写。对照 [`QueryEngine`](../../architecture/runtime/query-engine.md) 和生产接入后，说明分别落在会话装配和共享图内核。审查时应比较 [AGENTS.md](../../../AGENTS.md)、源码地图、入口调用和回归测试。仅从计划或历史注释无法确认一条路径仍在运行。

## 一个缺口只登记一次

过去同一编号可能出现在契约、实施、交付和验证页，全文搜索难以区分哪一条承担关闭责任。改为在历史页头集中登记，上方索引按主题定位。正文和代码示例可以讨论其他编号，但不会因此关闭它们。

| 问题 | 复查依据 |
|---|---|
| 一个编号归谁 | 查看交付页头的 `Closed gaps`，回到对应阶段的证据 |
| 新增了第二份归属，或同一编号仍在未解决清单 | 检查应失败，先查实际交付，不能随意删除问题记录 |
| 历史方案里的未解决集合为何和今天不同 | 原方案当时仍列 G21，随后 [P49](../sessions/goal.md) 才改变默认行为。现状以[问题清单](../../migration/REMAINING.md)为准 |

当前格式、状态和声明位置由[文档规则](../../contributing/documentation-policy.md)与[检查器](../../../scripts/docs_check/main.go)共同约束。若回退检查器，要保留编号归属和冲突用例，避免把未核实的结论移出清单。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 仓库指令 | 2026-08-07 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-07-agent-runtime-instruction-freshness-design.md) · [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-agent-runtime-instruction-freshness.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-agent-runtime-instruction-freshness.md) |
| 编号追溯 | 2026-08-07 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-07-closed-gap-traceability-design.md) · [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-closed-gap-traceability.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-closed-gap-traceability.md) |

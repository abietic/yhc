# 任务列表刷新后，操作该落在哪次执行上

**Status:** historical
**Closed gaps:** G38, G39, G40, G41
**Last verified:** 2026-12-23

> **Ownership:** 按 Ctrl+T 的操作顺序追溯 P47 如何防止目标错位和过期详情覆盖。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/activity-and-permissions.md)

先选中一次执行，让后台更新列表顺序或启动同一 Agent 的新一代，再确认原操作。检查最终接收操作的实例，以及另一个实例是否保持不变。只比较选中行号容易漏掉错投。

## P47.1 确认时不重新猜目标

发送、继续或取消先冻结请求 ID、工作板与修订、Agent 与执行代次、排队消息 ID、动作和目标文字。运行时修订只作关联。可编辑文本在提交时复制。刷新后的同一行号没有授权意义。

## P47.2 只有相关执行能阻止结项

在工作板锁内，按变更前后的状态找出此次将进入终态的工作项，分别检查它们关联的执行。无关工作的活动实例不能阻止结项。持久变更仍由 `LogicalWorkAdapter` 处理，执行结算仍由 AgentRunner 处理。

## P47.3 同一线程也要区分代次

引擎按唯一当前执行解析 `SessionID`、`ThreadID`、`AgentID`、`Generation` 和模式。界面必须激活相同目标。线程 ID 被复用时不能自动转到新代次。

## P47.4 混合列表怎样保留选择

先列引擎排好的工作项，再列有明确代次的执行。每行以 `WorkItem` 或 `Execution` 开头，窄屏或无颜色时仍可区分。工作项用工作板与项 ID，执行用完整实例身份。不能虚构跨类型的排序或归属。

## P47.5 本地筛选只影响展示

`all`、`active`、`attention`、`terminal` 与搜索条件取交集。控件、列表、详情分别拥有焦点。隐藏计数或整个快照的提醒不能升格为某一行的事实。按键、点击和提示要对应同一可见动作。

## P47.6 先看缓存里的概览

`overview` 与 `activity` 使用防御性复制的快照，含嵌套列表和隐藏计数。渲染、调整窗口、滚动或切换焦点不能读取会话、输出文件或调用关系。底层改变须经刷新才反映到可见快照。

## P47.7 打开详情时才读数据

| 对象或页签 | 读取规则 |
|---|---|
| 工作项 | 只保留概览和活动 |
| 执行记录 `transcript` | `AgentTranscriptPage` 按代次和不透明游标有界读取 |
| 执行输出 `output` | 只读已结束的当前代次，读取前后复核身份，拒绝代次替换后复用的旧文件 |
| 调用关系 `lineage` | 只读已捕获的运行时元数据 |

发起读取、显式刷新或翻到更早页时，结果需匹配行、会话、线程、代次、页签和游标。换行、换筛选、换页签、关闭面板或较新请求均可使旧结果失效。保留的历史详情不可读时明确表示不可用。复查覆盖了 40、80、120、180 列的无颜色画面。此项才完成 G41，前面的列表调整不能单独代表详情可用。

逻辑任务与执行实例的来源见[工作板](../sessions/workboard.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P47 | 2026-08-07 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p47-task-explorer-remediation.md) |
| P47.1 · G38 | 2026-08-07 · combine | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-1-task-explorer-action-intent.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-1-task-explorer-action-intent.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-1-task-explorer-action-intent.md) |
| P47.2 · G39 | 2026-08-07 · combine | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-2-workitem-scoped-settlement.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-2-workitem-scoped-settlement.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-2-workitem-scoped-settlement.md) |
| P47.3 · G40 | 2026-08-07 · combine | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-3-exact-thread-navigation.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-3-exact-thread-navigation.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-3-exact-thread-navigation.md) |
| P47.4 | 2026-08-07 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-4-mixed-rows.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-4-mixed-rows.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-4-mixed-rows.md) |
| P47.5 | 2026-08-07 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-5-filter-focus.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-5-filter-focus.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-5-filter-focus.md) |
| P47.6 | 2026-08-07 · combine | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-6-snapshot-detail.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-6-snapshot-detail.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-6-snapshot-detail.md) |
| P47.7 · G41 | 2026-08-07 · combine | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p47-7-lazy-execution-detail.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p47-7-lazy-execution-detail.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p47-7-lazy-execution-detail.md) |

# 并发审批中的策略版本与审核记录

**Status:** historical
**Closed gaps:** G35, G48, G49, G50
**Last verified:** 2026-12-23

> **Ownership:** 说明 P37、P50 如何防止旧授权生效，以及审核延迟和丢失记录的解释范围。

[设计与交付](../README.md) · [当前实现](../../architecture/capabilities/permissions.md)

一次审批批次会产生多项决定，写入一条精确授权就可能改变策略版本。后续决定只能承接同批成功结算的那次变更。另一个配置写入者不能借此让旧决定继续有效。

## P37.1 批内变更怎样传递

ProjectGraph 从同一次中断恢复多项权限决定时，按批串行结算。先核对预期版本，成功并确认本次动作拥有变更后才推进版本。计划审批仍绑定原修订。精确规则编码、设置与已有检查点保持兼容。用 ACP 的 `TestACP_ProjectGraphSerializesDistinctExactAllowAlwaysDecisions` 对照两条不同的持久授权。

## P50.1 重建动作后再核对一次

P37 的批内互斥没有覆盖外部设置、ACP 和配置写入。最容易漏掉的时机在首次检查之后、重建动作之前。

```mermaid
flowchart TD
    accTitle: 权限决定在动作重建时如何过期
    accDescr: 先核对策略版本，重建动作后再与批次期望值比较。外部变化导致旧意图失效。仅由同批成功结算拥有的更新才能推进版本。
    A[首次核对通过] --> B[按当前策略重建动作]
    B --> C{版本仍匹配}
    C -->|否| D[拒绝旧决定]
    C -->|是| E[执行结算]
    E --> F{成功且拥有这次更新}
    F -->|是| G[推进批次版本]
    F -->|否| H[不推进]
```

`TestP501ProjectGraphRejectsPolicyMutationBetweenCheckAndRebuild` 在两步之间插入外部写入。修复前这项变化会被吸收，修复后应返回 `project graph permission intent expired`。同批并发决定仍共用一条版本链。持久化失败不能推进，取消后不能分发。回退二次核对会重新打开这个窗口。

## P50.2 哪些事件进入延迟分布

同一保留事件组里同时有 `reviewer_attempt` 和 `terminal` 才计一个样本。超时、不可用和无效结果只要确实尝试过也要计入。只有资格、仅开始或启动失败只留终态的组都不计时。资格、尝试、终态、比较和语料数分别统计。

`TestBuildReviewAuditReportLatencyRequiresAttemptTerminalPair` 覆盖无配对时省略 JSON 分位数字段。以乱序 `90, 10, 40, 20` 为例，按最近秩取 p50 为 20、p95 为 90。原检查记录 7,239 项测试，另有 3 个显式选择运行的场景跳过。

## P50.3 存储慢时能否继续审批

每个配置审核存储的引擎有一个容量 128 的队列和一个写入者。生产者只尝试非阻塞入队。队满、关闭后提交、写入失败和清空超时用独立的内存计数记录，计数饱和时不回绕。写入者隔离单次错误和 panic，存储可用时合并提交未报告的诊断增量。缺记录的报告必须保留不完整标记。

关闭先停生产者，再关闭入口，最多等 250 ms。忽略取消的外部存储仍可能卡住唯一的写入 goroutine。已入队也可能因退出而丢失。`TestReviewAuditDispatcher` 系列分别检查慢写、异常、并发关闭、重试和取消。原记录 7,257 项测试，另有 3 个跳过。

审核写入晚于权限决定是这里接受的代价。以上结果没有改变分类、提示、授权和执行的决定权。[审核器能否参与放行](../../migration/verification/p22-enforcement-promotion-readiness.md)仍需独立证据。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 设计 | 2026-08-07 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-07-permission-remediation-design.md) |
| P37 | 2026-08-01 · preserve | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p37-concurrent-exact-permission-settlement.md) |
| P37.1 · G35 | 2026-08-01 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p37-1-project-graph-permission-settlement-chain.md) |
| P50 | 2026-08-08 · project-native | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p50-permission-runtime-remediation.md) |
| P50.1 · G48 | 2026-08-07 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p50-1-project-graph-revision-fence.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p50-1-project-graph-revision-fence.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p50-1-project-graph-revision-fence.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p50-1-project-graph-revision-fence.md) |
| P50.2 · G49 | 2026-08-08 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p50-2-reviewer-latency-denominator.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p50-2-reviewer-latency-denominator.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p50-2-reviewer-latency-denominator.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p50-2-reviewer-latency-denominator.md) |
| P50.3 · G50 | 2026-08-08 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p50-3-review-audit-dispatcher.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p50-3-review-audit-dispatcher.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p50-3-review-audit-dispatcher.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p50-3-review-audit-dispatcher.md) |

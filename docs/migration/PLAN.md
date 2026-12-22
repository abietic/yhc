# 执行队列与启动条件

**Status:** active-plan

**Last verified:** 2026-12-20

> **Ownership:** 说明哪些工作已获采纳，怎样从排队进入执行，以及什么情况要停下来。

当前队列没有可开工的条目。[实施记录](../superpowers/plans/README.md)里的 `Active` 和 `Ready` 只反映当时的评审状态。P44 暂缓，重新考虑 G14 前，需补齐[独立审核器的实测证据](verification/p22-enforcement-promotion-readiness.md)。[问题清单](REMAINING.md)里仍有待解决的场景。[已交付事项](history/README.md)按主题归档。

## Execution Topology

先看硬依赖决定能否执行，再看验证条件是否满足。多个条目都符合时才比较风险优先级。下方内容由 [`queue.yaml`](queue.yaml) 生成，日期对应队列本身的最后更新。

<!-- migration-queue:begin -->
> Generated from [`queue.yaml`](queue.yaml). Run `go run ./scripts/migration_queue render` after changing queue data; `make docs-check` rejects drift.

**Snapshot:** 2026-08-26; 0 `Ready`, 0 `Queued`, 0 `Blocked`, 1 deferred decisions.

```mermaid
flowchart LR
    accTitle: Active evolution promotion topology
    accDescr: Each active slice follows its promotion gate. Solid gate edges are satisfied; dotted gate edges are pending. Future hard slice dependencies are rendered as solid slice-to-slice edges.
    no_active["No accepted active slices"]
```

There is no accepted incomplete slice. Open gaps remain in `REMAINING.md` until intake accepts a successor; they do not become queue rows automatically.

### Deferred decisions

Deferred entries are reproduced gaps without an executable queue row.

| Decision | Gap | Re-entry gate | Reason |
|---|---|---|---|
| P44 | [G14](REMAINING.md#verified-current-implementation-gaps) | [evidence gate](verification/p22-enforcement-promotion-readiness.md) | Reviewer enforcement has no representative non-zero promotion evidence. |
<!-- migration-queue:end -->


## 如何更新队列

| 状态 | 进入条件 | 下一步 |
|---|---|---|
| `Ready` | 依赖和验证要求全部满足 | 按[详细契约](plans/README.md)执行，最多同时有一项 |
| `Queued` | 已采纳，尚缺证据或入口选择 | 补齐约定证据，再参与排序 |
| `Blocked` | 有明确的外部阻塞 | 记录阻塞条件，解除后重新检查 |
| `defer` | 有问题，已决定暂缓 | 写清重启条件，保留在活动队列以外 |

新问题先在 [REMAINING](REMAINING.md) 复现，采纳后才写入队列。变更时运行以下命令，确认没有依赖环、重复 ID、缺失契约或与优先级冲突的依赖。

```sh
go run ./scripts/migration_queue render
make docs-check
```

## 选择与交付

1. 已经有 `Ready` 项时，先让这项工作得出可记录的结果。独立候选依次考虑安全与隐私、恢复与持久性、用户价值、回归范围、回滚代价。
2. 说明用户可观察的结果、入口、失败与取消顺序、兼容性和回退方式。引用外部做法时，按[项目方向](../../PROJECT_DIRECTION.md)记录一个明确的决定。引入 Eino 或 ADK 组件须能消除重复职责或解决已复现问题，并保留必要的权限、生命周期和入口语义。
3. 一份 PR 处理一个可独立验证和回退的行为。权限、进程与恢复顺序无法安全分拆时一并交付。持久格式变更须验证版本、重启、写入失败和回退或向前恢复。
4. 按[测试策略](../contributing/testing-strategy.md)覆盖正常、拒绝与兼容场景。代码、测试、队列和受影响文档一起提交。只有其他使用方需要先依赖约定时，才先单独提交决定。
5. 验收失败就保留缺口和原因。通过后移除该行，补一份交付记录，再决定下一项或留空。

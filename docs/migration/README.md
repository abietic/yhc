# 核实缺口与下一步

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 按当前证据区分现有行为、未解决的问题、已采纳任务和暂缓决定。

只想知道功能怎么用，先看[使用指南](../guides/README.md)。要判断一个问题是否已修复、能否继续做，从下表找证据。

| 问题 | 依据 | 怎样使用 |
|---|---|---|
| 现在有哪些能力 | [实现快照](STATUS.md) · [生产调用](../architecture/code-map.md) | 核对入口与核验日期 |
| 哪些情况仍然失败 | [已复现缺口](REMAINING.md) | 看影响、复查方法和采纳状态 |
| 哪一项能开始 | [执行队列](PLAN.md) · [队列数据](queue.yaml) | 只从当前 `Ready` 项选取。空队列也有效 |
| 是否具备交付条件 | [验收规则](GUIDELINE.md) · [实施计划](plans/README.md) · [专项验证](verification/README.md) | 对照约定检查，区分当时的评审与本次实测 |
| 为什么这样取舍 | [项目方向](../../PROJECT_DIRECTION.md) · [对照研究](reference/README.md) · [设计与交付](../history/README.md) | 比较同一问题，核对当时版本与后续结果 |

## 用一个例子读懂记录

用 [`/changes`](../guides/files.md#预览并恢复文件) 能找回部分修改前的文件。[P39 的交付范围](../history/sessions/files.md)解释了为什么仍要保留 [G2](REMAINING.md#verified-current-implementation-gaps)。回滚整个工作区是另一个需求，登记了缺口也要等任务被采纳。

## 添加或更新记录

按[文档维护规则](../contributing/documentation-policy.md#演进记录随什么变化)选择记录位置。修改队列后[重新生成执行计划](PLAN.md#如何更新队列)。

Claude 参考树增删或重命名文件后，先同步[文件清单](manifest.yaml)，检查差异，再核对本地参考树。同步保留既有审核字段。新行从 `pending_review` 和 `not_started` 开始，需逐条审核。

```sh
go run ./scripts/migration_manifest.go sync
git diff -- docs/migration/manifest.yaml
go run ./scripts/migration_manifest.go check
```

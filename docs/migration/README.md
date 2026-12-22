# 如何查证一项能力

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 区分当前实现、已复现的问题、可执行计划和交付时的证据。

判断一条命令能不能用，先找[操作指南](../guides/README.md)和[生产调用](../architecture/code-map.md)。追溯旧决定时，先查[当时的契约](plans/README.md)，再核对[交付结果](history/README.md)。目录沿用 `migration` 这个名字，产品取舍以[项目方向](../../PROJECT_DIRECTION.md)为准。

## 用一个例子读懂记录

想找回一次修改前的文件，先看 [`/changes` 的适用条件](../guides/terminal-context.md#预览并恢复文件)。如果问题变成“能否回滚整个工作区”，查 [G2](REMAINING.md#verified-current-implementation-gaps)。[P39 的约定](plans/p39-workspace-recovery-contract.md)列出了验收条件，[当时的验证](history/runtime/p39-0-workspace-recovery-contract.md)界定了交付范围。仅凭那份设计不能判定 `/rewind` 已可用。

## 选择证据

| 要回答的问题 | 先看 | 需要进一步确认时 |
|---|---|---|
| 当前能做到哪一步 | [实现与计数快照](STATUS.md) | [架构与入口](../architecture/README.md) |
| 哪种情况仍有问题 | [缺口与复现依据](REMAINING.md) | [验证方法](verification/README.md) |
| 哪项工作已获采纳 | [执行顺序](PLAN.md) | [队列数据](queue.yaml) · [详细契约](plans/README.md) |
| 为什么这样设计 | [对照研究](reference/README.md) | [交付记录](history/README.md) · [设计与实施档案](../superpowers/README.md) |
| 如何判断完成 | [范围与验收规则](GUIDELINE.md) | [参考文件映射](manifest.yaml) |

## 添加或更新记录

先写出可复现的用户问题、受影响的入口和失败结果。已确认采纳后再更新队列与契约。交付时更新受影响的架构页、缺口和队列，完整结果放在一份交付记录里。

- 修改 `queue.yaml` 后运行 `go run ./scripts/migration_queue render`，再运行 `make docs-check`。检查会发现依赖环和生成内容漂移。
- 本地参考树增删文件后，用 `go run ./scripts/migration_manifest.go sync` 同步清单，检查差异，再运行 `go run ./scripts/migration_manifest.go check`。新增行默认是 `pending_review` / `not_started`，需要单独审核。
- 改名、拆页和跨目录移动时，按[文档维护规则](../contributing/documentation-policy.md)同步站内链接与代码引用。

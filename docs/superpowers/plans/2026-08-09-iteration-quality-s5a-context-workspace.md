# S5A 校准计划状态与工作树清单

**Status:** active-plan
**Created:** 2026-08-09
**评审时状态**　Active · F0 已执行，后续按 A1–A3 核对。

> **Ownership:** 保留 S5A 评审时的前提、验证顺序与尚未确认的结果。

[实施记录](README.md) · [迭代质量 S5 的收尾条件](../specs/2026-08-09-iteration-quality-s5-completion-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md) · [当前执行队列](../../migration/PLAN.md)

F0 已执行。它把“查看检查结果”和“确认提交可推送”分开。A1 至 A3 原定依次修订计划、检查声明、盘点工作树。原表的勾选状态不能说明今天还缺哪些文件。

## 评审时的验收条件

| 阶段 | 如何复核 | 应当拦住什么 |
|---|---|---|
| F0 提交证据 | 对照 [Makefile](../../../Makefile) 和[验证流程](../../contributing/verification.md#3-验证已提交的内容) | `make change-evidence` 能显示未完成的检查。当前提交证据不齐时，`make change-evidence-ready` 必须失败 |
| A1 历史状态 | 从[实施记录索引](README.md#文档与迭代验证)对照 S1 到 S4 的页头 | 治理工作已交付，不能把 S4 产品模块验收一并算作通过 |
| A2 计划与技能 | [检查器](../../../scripts/docs_check/main.go)核对索引、`Status` 和首个顶层引用块 | 同一计划重复登记、状态冲突、必需技能名不存在都应报错。具体格式见[实施计划的额外约束](../../contributing/documentation-policy.md#实施计划的额外约束) |
| A3 工作树 | [`buildReport`](../../../scripts/worktree_audit/main.go) 读取 Git 登记和每棵工作树的状态 | 上游读取失败时保留不可读状态。没有脏文件也无法证明工作树无人使用 |

## 怎样验证拒绝路径

在仓库根目录运行以下命令。检查器在测试数据中制造冲突，工作树测试模拟 Git 读取失败，不需要修改本机分支。

```sh
scripts/go-cache go test ./scripts/docs_check -run '^TestCheckRepositoryRejects(PlanIndexLifecycleMismatch|UnknownRequiredProjectSkill)$' -count=1 -v
scripts/go-cache go test ./scripts/worktree_audit -run '^TestUpstreamFailureIsUnreadable$' -count=1 -v
```

三项应分别通过。工作树清单只供人工核对，不能据此修复、清理或删除工作树。

[原始任务清单](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/plans/2026-08-09-iteration-quality-s5a-context-workspace.md)

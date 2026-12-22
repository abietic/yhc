# S5C 测量验证与钩子耗时

**Status:** active-plan
**Created:** 2026-08-09
**评审时状态**　Ready · F0 后从 C1 开始。

> **Ownership:** 保留 S5C 评审时的前提、验证顺序与尚未确认的结果。

[实施记录](README.md) · [迭代质量 S5 的收尾条件](../specs/2026-08-09-iteration-quality-s5-completion-design.md) · [当前文档 · 贡献与验证](../../contributing/verification.md) · [当前执行队列](../../migration/PLAN.md)

“哪项验证耗时长”和“换掉钩子里的 `go run` 能快多少”要用不同的数据回答。F0 之后，C1 统计已有验证，C2 才在临时仓库里比较两种启动方式。计划没有记录一项可直接采用的提速结论。

## 评审时的验收条件

| 核对项 | [C1 验证耗时](../../../scripts/iteration/metrics.go) | [C2 钩子启动](../../../scripts/iteration/hook_benchmark.go) |
|---|---|---|
| 样本来源 | 最多读取最近 256 份本地验证记录，按验证阶段和目标分组 | 从干净的已提交版本创建临时仓库，每种方式运行 5 到 100 次 |
| 可比较条件 | 只计有正耗时的通过与失败项。受阻或不适用的结果单独计数 | 两边都执行相同的 shell 和 `git rev-parse`，仅最后一步分别用 `go run` 和预先构建的二进制 |
| 结果 | 每组至少 5 个有效样本才给出 p50、p95，单位为毫秒 | 分别报告样本数、p50 和 p95，构建一次的耗时不计入每次启动 |
| 何时不能下结论 | 样本不够时不填 0。记录与计划不符时停止统计 | 包装脚本的其他步骤不同，或只测了二进制自身，无法解释整条路径的开销 |

例如，某一组有 4 条有效耗时和 1 条 `blocked`，仍然只有 4 个样本。即使另一组已能报告 p95，也不能把两组合并凑数。

## 如何复核

在仓库根目录用下列测试检查样本门槛、异常数据、比较方法和清理行为。它们使用测试数据，不会测出本机钩子的真实耗时。

```sh
scripts/go-cache go test ./scripts/iteration -run '^Test(Metrics|HookBenchmark)' -count=1 -v
```

实测入口见 [Makefile](../../../Makefile) 中的 `iteration-metrics` 和 `iteration-hook-benchmark`。两者仅供主动排查，不写回提交验证状态。报告只保留汇总结果。是否改用缓存，还要评估切换版本后的失效处理、各平台安装、启动失败回退和关闭钩子的情况。

[原始任务清单](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/plans/2026-08-09-iteration-quality-s5c-measurement-readiness.md)

# 设计与实施

**Status:** current
**Last verified:** 2026-12-22

> **Ownership:** 从一个行为问题追溯方案、实施和验收，区分历史决定与当前支持范围。

想知道**为什么这样设计**，先查[设计说明](specs/README.md)。想核实**当时改了什么**，按主题查[实施记录](plans/README.md)。今天能用哪些功能，查[使用指南](../guides/README.md)。下一步安排了哪些任务，查[执行队列](../migration/PLAN.md)。

```mermaid
flowchart LR
    accTitle: 从问题选择设计、交付或当前实现
    accDescr: 查历史时沿设计、实施和验收阅读，查当前行为时核对使用指南和源码，安排工作时另看执行队列。
    Q["你想核实什么？"] -->|当时的决定| S["设计依据"]
    S --> P["实施记录"]
    P --> E["交付与验证"]
    Q -->|今天的行为| A["使用指南与源码"]
    Q -->|下一步任务| B["执行队列"]
```

## 沿一个问题查到底

例如，搜到“新建会话已修复”，要判断慢加载时切到别的会话是否做过实机测试。先看[如何让旧请求最后返回](plans/2026-08-13-desktop-session-creation-activation.md#评审时的验收条件)，再核对[受测的包和实际操作](../migration/history/2026-08-13-desktop-workbench-forward-port.md#哪些结果有记录)。只记录了普通切换时，这个场景仍待核实。

| 问题 | 设计依据 | 实施记录 | 接着查 |
|---|---|---|---|
| 新建会话后，窗口应该何时切换？ | [新建会话的激活顺序](specs/2026-08-13-desktop-session-creation-activation-design.md) | [创建会话后立即切换到新会话](plans/2026-08-13-desktop-session-creation-activation.md) | [新建后还在加载](../guides/desktop-workbench.md#新建后还在加载) |
| 终端退出后怎样确认子进程已结束？ | [S5 的依赖顺序](specs/2026-08-09-iteration-quality-s5-completion-design.md#各阶段的依赖关系) | [B4 的伪终端测试](plans/2026-08-09-iteration-quality-s5b-regression-oracles.md#如何复核) | [仍需真实终端检查的范围](../contributing/testing-strategy.md#哪些结论需要真实终端) |
| 权限策略在结算前被修改怎么办？ | [权限结算、耗时统计与审计写入](specs/2026-08-07-permission-remediation-design.md) | [P50.1 重建动作后复核权限版本](plans/2026-08-07-p50-1-project-graph-revision-fence.md) | [当时的回归验证](../migration/verification/p50-1-project-graph-revision-fence.md) |
| 为什么回放的 JSON 外观文本仍是字符串？ | [ACP v1 的五处边界修复](specs/2026-08-07-acp-boundary-remediation-design.md) | [P48.3 让 ACP 回放保留字符串类型](plans/2026-08-07-p48-3-acp-string-raw-output.md) | [当时的交付结果](../migration/history/runtime/p48-3-acp-string-raw-output.md) |
| 准备移动旧工作树时该先保留什么？ | [公开工作区切换与私有归档](specs/2026-08-15-public-canonical-cutover-design.md) | [归档前怎样证明工作区可恢复](plans/2026-08-16-public-canonical-cutover-recovery.md) | [现场检查与回退](../contributing/public-canonical-cutover.md) |

## 怎样读历史记录

实施记录保留当时的限制和复核方法。需要查看原始任务清单时，使用各页指向固定版本的链接。原清单中的分支、路径和发布命令仅用于追溯。涉及写入、删除或切换工作区时，重新核对目标、权限和回退条件。

有些工作沿用[迁移契约](../migration/plans/README.md)，没有单独的设计页。按阶段编号可以交叉查找[交付档案](../migration/history/README.md)和[验证记录](../migration/verification/README.md)。

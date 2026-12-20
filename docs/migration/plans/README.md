# 按问题查找设计契约

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 保存已接受的目标、排除项、兼容性与回滚约定，区分当时计划和今天的实现。

先查[执行队列](../PLAN.md)，再打开对应设计。这里保留原约定与当时的判断。表中 `historical` 表示该版本已经归档，`active-plan` 也需要队列确认才能安排工作。

从 [P39 工作区恢复契约](p39-workspace-recovery-contract.md)可以查到当时要求证明的冲突处理。要操作当前终端，改看[文件恢复](../../guides/terminal-context.md#guarded-file-restore)。

[终端交互与渲染](#终端交互与渲染) · [查询内核与综合研究](#查询内核与综合研究) · [会话、任务与恢复](#会话任务与恢复) · [命令、工具与扩展](#命令工具与扩展) · [授权与执行环境](#授权与执行环境) · [服务与协议](#服务与协议) · [模型与上下文](#模型与上下文) · [构建、评测与发布](#构建评测与发布)

## 终端交互与渲染

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [G9 Markdown Display-Cell Geometry](g9-markdown-display-cell-geometry.md) | historical | 2026-07-25 |
| [G11 TUI Frame Integrity](g11-tui-frame-integrity/README.md) | historical | 2026-07-26 |
| [G24 Plan Confirmation Input Isolation](g24-plan-confirmation-input-isolation.md) | historical | 2026-07-28 |
| [Revontuli — eino-agent TUI visual redesign](p19-tui-revontuli-design/README.md) | reference-snapshot | 2026-07-24 |
| [P19 Revontuli TUI Identity](p19-tui-revontuli-identity.md) | historical | 2026-07-23 |
| [P27 TUI Selection Viewport Geometry](p27-tui-selection-viewport-geometry.md) | historical | 2026-07-26 |
| [P35 TUI Notification Lifecycle](p35-tui-notification-lifecycle.md) | historical | 2026-07-31 |
| [P41.1 Fixed-Size Geometry Owner](p41-1-fixed-size-geometry-owner.md) | historical | [复现步骤](../verification/p41-1-fixed-size-geometry-promotion.md) |

## 查询内核与综合研究

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P13 Project Graph Kernel Plan](p13-project-graph-kernel.md) | historical | 2026-07-21 |

## 会话、任务与恢复

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P14 Async Child Interaction Plan](p14-async-child-interaction.md) | historical | 2026-07-22 |
| [P18 Worktree Isolation Lifecycle](p18-worktree-lifecycle.md) | historical | 2026-07-20 |
| [P24 Durable Goal Lifecycle](p24-durable-goal-lifecycle.md) | historical | 2026-07-26 |
| [P31 Task and Todo Explorer](p31-task-todo-explorer.md) | historical | 2026-08-01 |
| [P34 File-State Checkpoint Repair](p34-file-state-checkpoint-repair.md) | historical | 2026-07-31 |
| [P39.0 Workspace Recovery Contract](p39-workspace-recovery-contract.md) | historical | 2026-08-02 |
| [P49 Default-On Budget-Optional Goal](p49-goal-default-unbudgeted.md) | historical | [复现步骤](../verification/p49-goal-default-unbudgeted.md) |

## 命令、工具与扩展

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P16 Command Surface Productization Plan](p16-command-surface.md) | historical | 2026-07-22 |
| [P32 Plugin File Authority](p32-plugin-file-authority.md) | historical | 2026-07-31 |
| [P52.1 Versioned Headless JSONL Lifecycle](p52-1-headless-jsonl-lifecycle.md) | historical | [复现步骤](../verification/p52-1-headless-jsonl-lifecycle.md) |

## 授权与执行环境

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P20 Plan Mode Interaction And Permission Coherence](p20-plan-mode-interaction.md) | historical | 2026-07-24 |
| [P22 Auto Permission Review](p22-auto-permission-review.md) | historical | 2026-07-26 |
| [P37 ProjectGraph Exact Permission Settlement Chain](p37-concurrent-exact-permission-settlement.md) | historical | 2026-08-01 |
| [P42 Host Execution Containment](p42-host-execution-containment.md) | historical | 2026-08-08 |
| [P50 Permission Runtime Remediation](p50-permission-runtime-remediation.md) | historical | 2026-08-08 |
| [P51.2 Proof-Bound Auto Bash Core](p51-2-auto-containment-admission.md) | historical | [复现步骤](../verification/p51-2-auto-containment-admission.md) |

## 服务与协议

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P23 ACP Adapter Hardening](p23-acp-adapter-hardening.md) | historical | 2026-07-26 |
| [P33 MCP Live Tool Generation](p33-mcp-live-tool-generation.md) | historical | 2026-07-31 |
| [P36 ACP Provider-Rich Assistant Replay](p36-acp-assistant-replay.md) | historical | 2026-08-01 |
| [P48 ACP v1 Cross-Boundary Remediation](p48-acp-boundary-remediation.md) | historical | 2026-08-07 |

## 模型与上下文

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P29 Model Portfolio, Role Routing, And Failover](p29-model-portfolio-routing.md) | historical | 2026-07-27 |
| [P30 Cross-Entrypoint Multimodal Input](p30-cross-entrypoint-multimodal-input.md) | historical | 2026-07-27 |
| [P38-P45 Next Product Intake](p38-p45-next-product-intake.md) | active-plan | 2026-08-01 |
| [P38 Provider Reasoning Origin](p38-provider-reasoning-origin.md) | historical | 2026-08-02 |
| [P46 Model Failover Contract Repair](p46-model-failover-repair.md) | historical | 2026-08-05 |
| [P47 Task Explorer Correctness and Depth Remediation](p47-task-explorer-remediation.md) | historical | 2026-08-07 |

## 构建、评测与发布

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P43.0 Real-Repository Evaluation Baseline](p43-real-repository-evaluation.md) | historical | 2026-08-02 |

## Authoring Rule

Create or retain a detailed plan only when one page cannot safely hold the
observable contract, entrypoints, ordering, persistence/recovery semantics,
promotion evidence, and rollback boundary. A detailed plan must:

1. identify the user problem and adoption decision;
2. separate current evidence from target behavior;
3. name non-goals and supported entrypoints;
4. define deterministic promotion and regression evidence;
5. state durable migration and rollback behavior when applicable; and
6. link one queue row without duplicating its mutable state.

After completion, add one history record and remove the executable row from
`queue.yaml`. Retain the contract only when it remains useful compatibility or
recovery evidence; otherwise Git history is the archive.

# 按问题查找设计契约

**Status:** current

**Last verified:** 2026-12-22

> **Ownership:** 保存已接受的目标、排除项、兼容性与回滚约定，区分当时计划和今天的实现。

先查[执行队列](../PLAN.md)，再打开对应设计。这里保留原约定与当时的判断。表中 `historical` 表示该版本已经归档，`active-plan` 也需要队列确认才能安排工作。

从 [P39 工作区恢复契约](p39-workspace-recovery-contract.md)可以查到当时要求证明的冲突处理。要操作当前终端，改看[文件恢复](../../guides/terminal-context.md#预览并恢复文件)。

[终端交互与渲染](#终端交互与渲染) · [查询内核与综合研究](#查询内核与综合研究) · [会话、任务与恢复](#会话任务与恢复) · [命令、工具与扩展](#命令工具与扩展) · [授权与执行环境](#授权与执行环境) · [服务与协议](#服务与协议) · [模型与上下文](#模型与上下文) · [构建、评测与发布](#构建评测与发布)

## 终端交互与渲染

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [G9 Markdown 表格的字符宽度](g9-markdown-display-cell-geometry.md) | historical | 2026-07-25 |
| [G11 终端整帧的布局约定](g11-tui-frame-integrity/README.md) | historical | 2026-07-26 |
| [G24 隔离方案确认时的输入](g24-plan-confirmation-input-isolation.md) | historical | 2026-07-28 |
| [P19 Revontuli 终端视觉样稿](p19-tui-revontuli-design/README.md) | reference-snapshot | 2026-07-24 |
| [P19 Revontuli 主题与视觉规则](p19-tui-revontuli-identity.md) | historical | 2026-07-23 |
| [P27 终端选区与视口](p27-tui-selection-viewport-geometry.md) | historical | 2026-07-26 |
| [P35 终端通知的生命周期](p35-tui-notification-lifecycle.md) | historical | 2026-07-31 |
| [P41.1 固定尺寸控件的布局规则](p41-1-fixed-size-geometry-owner.md) | historical | [复现步骤](../verification/p41-1-fixed-size-geometry-promotion.md) |

## 查询内核与综合研究

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P13 ProjectGraph 查询内核](p13-project-graph-kernel.md) | historical | 2026-07-21 |

## 会话、任务与恢复

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P14 异步子 Agent 交互](p14-async-child-interaction.md) | historical | 2026-07-22 |
| [P18 隔离工作树的生命周期](p18-worktree-lifecycle.md) | historical | 2026-07-20 |
| [P24 持久目标的生命周期](p24-durable-goal-lifecycle.md) | historical | 2026-07-26 |
| [P31 任务与待办浏览器](p31-task-todo-explorer.md) | historical | 2026-08-01 |
| [P34 修复文件状态检查点](p34-file-state-checkpoint-repair.md) | historical | 2026-07-31 |
| [P39.0 工作区恢复的行为约定](p39-workspace-recovery-contract.md) | historical | 2026-08-02 |
| [P49 默认启用 Goal，允许省略预算](p49-goal-default-unbudgeted.md) | historical | [复现步骤](../verification/p49-goal-default-unbudgeted.md) |

## 命令、工具与扩展

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P16 命令入口与可用性](p16-command-surface.md) | historical | 2026-07-22 |
| [P32 插件文件访问范围](p32-plugin-file-authority.md) | historical | 2026-07-31 |
| [P52.1 无头执行的 JSONL 事件协议](p52-1-headless-jsonl-lifecycle.md) | historical | [复现步骤](../verification/p52-1-headless-jsonl-lifecycle.md) |

## 授权与执行环境

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P20 Plan 模式的审批与权限](p20-plan-mode-interaction.md) | historical | 2026-07-24 |
| [P22 自动权限评审](p22-auto-permission-review.md) | historical | 2026-07-26 |
| [P37 同批权限请求的结算顺序](p37-concurrent-exact-permission-settlement.md) | historical | 2026-08-01 |
| [P42 在宿主机上隔离执行](p42-host-execution-containment.md) | historical | 2026-08-08 |
| [P50 权限运行时的三项修复](p50-permission-runtime-remediation.md) | historical | 2026-08-08 |
| [P51.2 以隔离证据约束 Auto 放行](p51-2-auto-containment-admission.md) | historical | [复现步骤](../verification/p51-2-auto-containment-admission.md) |

## 服务与协议

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P23 ACP 适配器的会话状态](p23-acp-adapter-hardening.md) | historical | 2026-07-26 |
| [P33 MCP 断线重连后的工具身份](p33-mcp-live-tool-generation.md) | historical | 2026-07-31 |
| [P36 在 ACP 中回放富媒体助手消息](p36-acp-assistant-replay.md) | historical | 2026-08-01 |
| [P48 ACP v1 的五项修复](p48-acp-boundary-remediation.md) | historical | 2026-08-07 |

## 模型与上下文

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P29 模型配置、角色路由与切换](p29-model-portfolio-routing.md) | historical | 2026-07-27 |
| [P30 跨入口传递图文消息](p30-cross-entrypoint-multimodal-input.md) | historical | 2026-07-27 |
| [P38–P45 后续任务的取舍](p38-p45-next-product-intake.md) | active-plan | 2026-08-01 |
| [P38 私有推理的来源与续接](p38-provider-reasoning-origin.md) | historical | 2026-08-02 |
| [P46 修正模型切换时的容量与提示](p46-model-failover-repair.md) | historical | 2026-08-05 |
| [P47 修复任务浏览器中的目标与详情](p47-task-explorer-remediation.md) | historical | 2026-08-07 |

## 构建、评测与发布

| 原契约 | 文档状态 | 验证或记录日期 |
|---|---|---|
| [P43.0 真实仓库评测的起点](p43-real-repository-evaluation.md) | historical | 2026-08-02 |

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

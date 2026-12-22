# 按验证目标查找复现方法

**Status:** verification

**Last verified:** 2026-12-22

> **Ownership:** 定位当时使用的命令、测试数据、平台前提和结论范围。

先选对应的场景，再核对记录里的环境、输入和成功条件。历史命令可能依赖当时的代码。当前分支要跑哪些检查，使用[验证流程](../../contributing/verification.md)判断。

| 需要区分的结果 | 查看哪些记录 |
|---|---|
| PTY 协议与实际屏幕 | [终端对照](tui-parity-harness.md) · [终端布局验收](g11-f2-terminal-program-closeout.md) |
| 故障切换与请求内容 | [完整请求准入](p46-1-complete-prompt-footprint.md) · [丢弃与切换](p46-2-observable-failover.md) |
| shell 允许与宿主隔离 | [自动准入](p51-2-auto-containment-admission.md) · [Darwin](p51-1-darwin-guest-seatbelt.md) · [Linux](p51-3-linux-guest-bubblewrap.md) |

[终端交互与渲染](#终端交互与渲染) · [授权与执行环境](#授权与执行环境) · [会话、任务与恢复](#会话任务与恢复) · [模型与上下文](#模型与上下文) · [命令、工具与扩展](#命令工具与扩展) · [服务与协议](#服务与协议) · [构建、评测与发布](#构建评测与发布)

## 终端交互与渲染

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [G11.A 固定整帧布局的基线](g11-a-frame-integrity-characterization.md) | 2026-07-26 | [复现条件](g11-a-frame-integrity-characterization.md#复现步骤) |
| [G11.F2 终端整帧验收](g11-f2-terminal-program-closeout.md) | 2026-07-26 | [交付结果](../history/tui/g11-f2-terminal-program-closeout.md) |
| [P19 工作区恢复核查](p19-dirty-worktree-recovery.md) | 2026-07-25 | [验证方法](p19-dirty-worktree-recovery.md#验证方法) |
| [P35.1 通知投递与过期](p35-1-tui-notification-lifecycle.md) | 2026-07-31 | [交付结果](../history/tui/p35-1-tui-notification-lifecycle.md) |
| [P41.1 固定尺寸控件的布局偏差](p41-1-fixed-size-geometry-promotion.md) | 2026-08-02 | [交付结果](../history/tui/p41-1-fixed-size-geometry-owner.md) |
| [P41.2 渲染器池的容量](p41-2-renderer-pool-promotion.md) | 2026-08-02 | [交付结果](../history/tui/p41-2-bounded-markdown-renderer-pool.md) |
| [P15 终端输出阻塞与关闭](terminal-output-resilience.md) | 2026-07-17 | [复现条件](terminal-output-resilience.md#复现步骤) |
| [四个终端客户端的交互对照](tui-parity-harness.md) | 2026-07-16 | [复现条件](tui-parity-harness.md#执行命令) |
| [终端交互的性能基线](tui-performance-baseline.md) | 2026-07-26 | [复现条件](tui-performance-baseline.md#复现步骤) |

## 授权与执行环境

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [P22 能否启用强制评审](p22-enforcement-promotion-readiness.md) | 2026-08-01 | [复现条件](p22-enforcement-promotion-readiness.md#复现步骤) |
| [P50.1 重建权限动作后的版本检查](p50-1-project-graph-revision-fence.md) | 2026-08-07 | [交付结果](../history/runtime/p50-1-project-graph-revision-fence.md) |
| [P50.2 评审耗时的样本范围](p50-2-reviewer-latency-denominator.md) | 2026-08-08 | [交付结果](../history/runtime/p50-2-reviewer-latency-denominator.md) |
| [P50.3 审计写入与权限处理](p50-3-review-audit-dispatcher.md) | 2026-08-08 | [交付结果](../history/runtime/p50-3-review-audit-dispatcher.md) |
| [P51.1 Darwin Seatbelt 隔离](p51-1-darwin-guest-seatbelt.md) | 2026-08-09 | [交付结果](../history/runtime/p51-1-darwin-guest-seatbelt.md) |
| [P51.2 Auto 放行的证据条件](p51-2-auto-containment-admission.md) | 2026-08-19 | [交付结果](../history/runtime/p51-2-auto-containment-admission.md) |
| [P51.3 Linux Bubblewrap 隔离](p51-3-linux-guest-bubblewrap.md) | 2026-08-26 | [交付结果](../history/runtime/p51-3-linux-guest-bubblewrap.md) |

## 会话、任务与恢复

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [P24.6 能否默认开启 Goal](p24-6-default-promotion-readiness.md) | 2026-08-01 | [复现条件](p24-6-default-promotion-readiness.md#复现步骤) |
| [P31.1a 工作板并行试写](p31-1a-reversible-workboard-shadow.md) | 2026-07-30 | [交付结果](../history/runtime/p31-1a-reversible-workboard-shadow.md) |
| [P31.1b 切换到 WorkBoard v2](p31-1b-authoritative-workboard.md) | 2026-07-31 | [交付结果](../history/runtime/p31-1b-authoritative-workboard.md) |
| [P31.2 任务快照](p31-2-canonical-explorer-snapshot.md) | 2026-07-31 | [交付结果](../history/runtime/p31-2-canonical-explorer-snapshot.md) |
| [P31.3 只读任务浏览器](p31-3-read-only-task-explorer.md) | 2026-07-31 | [交付结果](../history/tui/p31-3-read-only-task-explorer.md) |
| [P31.4 工作项与执行的关联](p31-4-fenced-execution-relations.md) | 2026-07-31 | [交付结果](../history/runtime/p31-4-fenced-execution-relations.md) |
| [P31.5 旧任务存储的退出条件](p31-5-old-owner-closeout.md) | 2026-07-31 | [交付结果](../history/runtime/p31-5-old-owner-closeout.md) |
| [P34.1 文件状态检查点修复](p34-1-file-state-checkpoint-repair.md) | 2026-07-31 | [交付结果](../history/runtime/p34-1-file-state-checkpoint-repair.md) |
| [P39.0 恢复前的文件状态](p39-0-workspace-recovery-promotion.md) | 2026-08-02 | [交付结果](../history/runtime/p39-0-workspace-recovery-contract.md) |
| [P49 默认启用与可选预算](p49-goal-default-unbudgeted.md) | 2026-08-07 | [交付结果](../history/runtime/p49-goal-default-unbudgeted.md) |

## 模型与上下文

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [P29.0 路由隔离的行为基线](p29-0-route-characterization.md) | 2026-07-30 | [交付结果](../history/runtime/p29-0-route-characterization.md) |
| [P29.1 按来源编译模型配置](p29-1-trusted-portfolio-compiler.md) | 2026-07-30 | [交付结果](../history/runtime/p29-1-trusted-portfolio-compiler.md) |
| [P29.2 模型清单与会话绑定](p29-2-shared-inventory-model-binding.md) | 2026-07-30 | [交付结果](../history/runtime/p29-2-shared-inventory-model-binding.md) |
| [P29.3 角色路由的准入条件](p29-3-capability-admitted-role-routing.md) | 2026-07-30 | [交付结果](../history/runtime/p29-3-capability-admitted-role-routing.md) |
| [P29.4 过载切换的上限](p29-4-bounded-overload-failover.md) | 2026-08-02 | [交付结果](../history/runtime/p29-4-bounded-overload-failover.md) |
| [P29.5 能否度量路由表现](p29-5-observation-readiness.md) | 2026-08-01 | [复现条件](p29-5-observation-readiness.md#复现步骤) |
| [P30.0 图文输入的基线差异](p30-0-multimodal-characterization.md) | 2026-07-30 | [交付结果](../history/runtime/p30-0-multimodal-characterization.md) |
| [P46.1 完整请求的上下文占用](p46-1-complete-prompt-footprint.md) | 2026-08-06 | [交付结果](../history/runtime/p46-1-complete-prompt-footprint.md) |
| [P46.2 切换模型时的事件顺序](p46-2-observable-failover.md) | 2026-08-06 | [交付结果](../history/runtime/p46-2-observable-failover.md) |

## 命令、工具与扩展

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [P32.1 插件根目录与文件权限](p32-1-plugin-file-authority.md) | 2026-07-31 | [交付结果](../history/runtime/p32-1-plugin-file-authority.md) |
| [P52.1 无头 JSONL 事件流](p52-1-headless-jsonl-lifecycle.md) | 2026-08-27 | [交付结果](../history/runtime/p52-1-headless-jsonl-lifecycle.md) |

## 服务与协议

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [P33.1 MCP 重连与工具代次](p33-1-mcp-live-tool-generation.md) | 2026-07-31 | [交付结果](../history/runtime/p33-1-mcp-live-tool-generation.md) |
| [P48.1 跨项目删除 ACP 会话](p48-1-acp-session-root-delete.md) | 2026-08-07 | [交付结果](../history/runtime/p48-1-acp-session-root-delete.md) |
| [P48.2 Plan 工具调用标识](p48-2-acp-plan-tool-identity.md) | 2026-08-07 | [交付结果](../history/runtime/p48-2-acp-plan-tool-identity.md) |
| [P48.3 回放的字符串类型](p48-3-acp-string-raw-output.md) | 2026-08-07 | [交付结果](../history/runtime/p48-3-acp-string-raw-output.md) |
| [P48.4 MCP 环境变量名的比较](p48-4-mcp-environment-identity.md) | 2026-08-07 | [交付结果](../history/runtime/p48-4-mcp-environment-identity.md) |
| [P48.5 私有迁移接口的移除](p48-5-remove-private-session-migration.md) | 2026-08-07 | [交付结果](../history/runtime/p48-5-remove-private-session-migration.md) |

## 构建、评测与发布

| 原始验证记录 | 记录日期 | 交付结果或原文 |
|---|---|---|
| [P43.0 真实仓库评测原型](p43-0-real-repository-evaluation-promotion.md) | 2026-08-02 | [交付结果](../history/runtime/p43-0-real-repository-evaluation.md) |

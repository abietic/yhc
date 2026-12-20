# 按验证目标查找复现方法

**Status:** verification

**Last verified:** 2026-12-20

> **Ownership:** 定位当时使用的命令、测试数据、平台前提和结论范围。

先选对应的场景，再核对记录里的环境、输入和成功条件。历史命令可能依赖当时的代码。当前分支要跑哪些检查，使用[验证流程](../../contributing/verification.md)判断。

| 需要区分的结果 | 查看哪些记录 |
|---|---|
| PTY 协议与实际屏幕 | [终端对照](tui-parity-harness.md) · [终端布局验收](g11-f2-terminal-program-closeout.md) |
| 故障切换与请求内容 | [完整请求准入](p46-1-complete-prompt-footprint.md) · [丢弃与切换](p46-2-observable-failover.md) |
| shell 允许与宿主隔离 | [自动准入](p51-2-auto-containment-admission.md) · [Darwin](p51-1-darwin-guest-seatbelt.md) · [Linux](p51-3-linux-guest-bubblewrap.md) |

[终端交互与渲染](#终端交互与渲染) · [授权与执行环境](#授权与执行环境) · [会话、任务与恢复](#会话任务与恢复) · [模型与上下文](#模型与上下文) · [命令、工具与扩展](#命令工具与扩展) · [服务与协议](#服务与协议) · [构建、评测与发布](#构建评测与发布)

## 终端交互与渲染

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [G11.A Frame-Integrity Characterization](g11-a-frame-integrity-characterization.md) | 2026-07-26 | 见验证记录 |
| [G11.F2 Terminal Program Closeout Verification](g11-f2-terminal-program-closeout.md) | 2026-07-26 | [交付结果](../history/tui/g11-f2-terminal-program-closeout.md) |
| [P19 Dirty-Worktree Recovery Audit](p19-dirty-worktree-recovery.md) | 2026-07-25 | 见验证记录 |
| [P35.1 TUI Notification Lifecycle Verification](p35-1-tui-notification-lifecycle.md) | 2026-07-31 | [交付结果](../history/tui/p35-1-tui-notification-lifecycle.md) |
| [P41.1 Fixed-Size Geometry Promotion Evidence](p41-1-fixed-size-geometry-promotion.md) | 2026-08-02 | [交付结果](../history/tui/p41-1-fixed-size-geometry-owner.md) |
| [P41.2 Renderer Pool Promotion Evidence](p41-2-renderer-pool-promotion.md) | 2026-08-02 | [交付结果](../history/tui/p41-2-bounded-markdown-renderer-pool.md) |
| [Terminal Output Resilience Verification](terminal-output-resilience.md) | 2026-07-17 | 见验证记录 |
| [Four-Project TUI Parity Harness](tui-parity-harness.md) | 2026-07-16 | 见验证记录 |
| [TUI Performance Baseline](tui-performance-baseline.md) | 2026-07-26 | 见验证记录 |

## 授权与执行环境

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [P22 Enforcement And Promotion Readiness](p22-enforcement-promotion-readiness.md) | 2026-08-01 | 见验证记录 |
| [P50.1 ProjectGraph Rebuilt-Revision Fence Verification](p50-1-project-graph-revision-fence.md) | 2026-08-07 | [交付结果](../history/runtime/p50-1-project-graph-revision-fence.md) |
| [P50.2 Reviewer Attempt-Latency Denominator Verification](p50-2-reviewer-latency-denominator.md) | 2026-08-08 | [交付结果](../history/runtime/p50-2-reviewer-latency-denominator.md) |
| [P50.3 Non-Blocking Reviewer-Audit Dispatcher Verification](p50-3-review-audit-dispatcher.md) | 2026-08-08 | [交付结果](../history/runtime/p50-3-review-audit-dispatcher.md) |
| [P51.1 Darwin Guest Seatbelt Verification](p51-1-darwin-guest-seatbelt.md) | 2026-08-09 | [交付结果](../history/runtime/p51-1-darwin-guest-seatbelt.md) |
| [P51.2 Proof-Bound Auto Bash Core Verification](p51-2-auto-containment-admission.md) | 2026-08-19 | [交付结果](../history/runtime/p51-2-auto-containment-admission.md) |
| [P51.3 Linux Guest Bubblewrap Verification](p51-3-linux-guest-bubblewrap.md) | 2026-08-26 | [交付结果](../history/runtime/p51-3-linux-guest-bubblewrap.md) |

## 会话、任务与恢复

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [P24.6 Default-Promotion Readiness](p24-6-default-promotion-readiness.md) | 2026-08-01 | 见验证记录 |
| [P31.1a Reversible WorkBoard Shadow Verification](p31-1a-reversible-workboard-shadow.md) | 2026-07-30 | [交付结果](../history/runtime/p31-1a-reversible-workboard-shadow.md) |
| [P31.1b Authoritative WorkBoard Verification](p31-1b-authoritative-workboard.md) | 2026-07-31 | [交付结果](../history/runtime/p31-1b-authoritative-workboard.md) |
| [P31.2 Canonical Explorer Snapshot Verification](p31-2-canonical-explorer-snapshot.md) | 2026-07-31 | [交付结果](../history/runtime/p31-2-canonical-explorer-snapshot.md) |
| [P31.3 Read-only Task Explorer Verification](p31-3-read-only-task-explorer.md) | 2026-07-31 | [交付结果](../history/tui/p31-3-read-only-task-explorer.md) |
| [P31.4 Fenced Execution Relations Verification](p31-4-fenced-execution-relations.md) | 2026-07-31 | [交付结果](../history/runtime/p31-4-fenced-execution-relations.md) |
| [P31.5 Old-Owner Closeout Verification](p31-5-old-owner-closeout.md) | 2026-07-31 | [交付结果](../history/runtime/p31-5-old-owner-closeout.md) |
| [P34.1 File-State Checkpoint Repair Verification](p34-1-file-state-checkpoint-repair.md) | 2026-07-31 | [交付结果](../history/runtime/p34-1-file-state-checkpoint-repair.md) |
| [P39.0 Workspace Recovery Promotion](p39-0-workspace-recovery-promotion.md) | 2026-08-02 | [交付结果](../history/runtime/p39-0-workspace-recovery-contract.md) |
| [P49 Default-Enabled Budget-Optional Goal Verification](p49-goal-default-unbudgeted.md) | 2026-08-07 | [交付结果](../history/runtime/p49-goal-default-unbudgeted.md) |

## 模型与上下文

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [P29.0 Route-Isolation Characterization](p29-0-route-characterization.md) | 2026-07-30 | [交付结果](../history/runtime/p29-0-route-characterization.md) |
| [P29.1 Trusted Portfolio Compiler And Route Identity](p29-1-trusted-portfolio-compiler.md) | 2026-07-30 | [交付结果](../history/runtime/p29-1-trusted-portfolio-compiler.md) |
| [P29.2 Shared Inventory, Manual Switching, And Durable Binding](p29-2-shared-inventory-model-binding.md) | 2026-07-30 | [交付结果](../history/runtime/p29-2-shared-inventory-model-binding.md) |
| [P29.3 Capability-Admitted Agent-Role Routing](p29-3-capability-admitted-role-routing.md) | 2026-07-30 | [交付结果](../history/runtime/p29-3-capability-admitted-role-routing.md) |
| [P29.4 Bounded Overload Failover](p29-4-bounded-overload-failover.md) | 2026-08-02 | [交付结果](../history/runtime/p29-4-bounded-overload-failover.md) |
| [P29.5 Observation Readiness](p29-5-observation-readiness.md) | 2026-08-01 | 见验证记录 |
| [P30.0 Multimodal Characterization And Owner Inventory](p30-0-multimodal-characterization.md) | 2026-07-30 | [交付结果](../history/runtime/p30-0-multimodal-characterization.md) |
| [P46.1 Complete Prompt Footprint Verification](p46-1-complete-prompt-footprint.md) | 2026-08-06 | [交付结果](../history/runtime/p46-1-complete-prompt-footprint.md) |
| [P46.2 Observable Model Failover Verification](p46-2-observable-failover.md) | 2026-08-06 | [交付结果](../history/runtime/p46-2-observable-failover.md) |

## 命令、工具与扩展

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [P32.1 Plugin File Authority Verification](p32-1-plugin-file-authority.md) | 2026-07-31 | [交付结果](../history/runtime/p32-1-plugin-file-authority.md) |
| [P52.1 Headless JSONL Lifecycle Verification](p52-1-headless-jsonl-lifecycle.md) | 2026-08-27 | [交付结果](../history/runtime/p52-1-headless-jsonl-lifecycle.md) |

## 服务与协议

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [P33.1 MCP Live Tool Generation Verification](p33-1-mcp-live-tool-generation.md) | 2026-07-31 | [交付结果](../history/runtime/p33-1-mcp-live-tool-generation.md) |
| [P48.1 ACP Observed Session-Root Delete Verification](p48-1-acp-session-root-delete.md) | 2026-08-07 | [交付结果](../history/runtime/p48-1-acp-session-root-delete.md) |
| [P48.2 ACP Plan Tool-Call Identity Verification](p48-2-acp-plan-tool-identity.md) | 2026-08-07 | [交付结果](../history/runtime/p48-2-acp-plan-tool-identity.md) |
| [P48.3 ACP String Raw Output Verification](p48-3-acp-string-raw-output.md) | 2026-08-07 | [交付结果](../history/runtime/p48-3-acp-string-raw-output.md) |
| [P48.4 MCP Environment Identity Verification](p48-4-mcp-environment-identity.md) | 2026-08-07 | [交付结果](../history/runtime/p48-4-mcp-environment-identity.md) |
| [P48.5 Remove Private Session Migration Verification](p48-5-remove-private-session-migration.md) | 2026-08-07 | [交付结果](../history/runtime/p48-5-remove-private-session-migration.md) |

## 构建、评测与发布

| 原始验证记录 | 记录日期 | 同一交付项 |
|---|---|---|
| [P43.0 Real-Repository Evaluation Promotion Evidence](p43-0-real-repository-evaluation-promotion.md) | 2026-08-02 | [交付结果](../history/runtime/p43-0-real-repository-evaluation.md) |

# 交付档案

**Status:** historical

**Last verified:** 2026-12-20

> **Ownership:** 按主题定位交付时的结果、日期、根问题与复现方法。

按主题查找已交付的改动。日期取自原记录的完成或核验字段。编号后的 G 标记指向当时关闭的根问题。终端相关的视觉、布局与交互记录单列在 [TUI 档案](tui/README.md)。

例如，想知道 Linux Guest 的验证覆盖到哪里，可以从 [P51.3 交付记录](runtime/p51-3-linux-guest-bubblewrap.md)进入[复现步骤](../verification/p51-3-linux-guest-bubblewrap.md)，再对照[仍未解决的边界](../REMAINING.md)。不要把单个平台、单个时间点的结论扩大到所有入口。

[桌面与浏览器](#桌面与浏览器) · [查询内核与综合研究](#查询内核与综合研究) · [终端交互与渲染](#终端交互与渲染) · [授权与执行环境](#授权与执行环境) · [命令、工具与扩展](#命令工具与扩展) · [服务与协议](#服务与协议) · [会话、任务与恢复](#会话任务与恢复) · [模型与上下文](#模型与上下文) · [构建、评测与发布](#构建评测与发布)

## 桌面与浏览器

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [Desktop Workbench Forward-Port](2026-08-13-desktop-workbench-forward-port.md) | 2026-08-13 | 见交付记录 |
| [Desktop Runtime Queue](2026-08-30-desktop-runtime-queue.md) | 2026-08-30 | 见交付记录 |

## 查询内核与综合研究

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [2026-07-23 Runtime Hardening Closeout](runtime/2026-07-23-runtime-hardening.md) | 2026-07-23 | 见交付记录 |
| [P1-P8 Migration History](runtime/p1-p8.md) | 2026-07-12 | 见交付记录 |
| [Post-Parity Iteration History](runtime/post-parity.md) | 2026-07-22 | 见交付记录 |

## 终端交互与渲染

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P15 Terminal Output Resilience Plan](runtime/p15-terminal-output-resilience.md) | 2026-07-17 | 见交付记录 |
| [P24.4 TUI Goal Workflow](runtime/p24-4-tui-goal-workflow.md) | 2026-07-29 | 见交付记录 |

## 授权与执行环境

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P17 Plan Mode Runtime Contract](runtime/p17-plan-mode-runtime.md) | 2026-07-18 | 见交付记录 |
| [P20.0 Typed Reviewed-Plan Approval](runtime/p20-0-reviewed-plan-approval.md) | 2026-07-25 | 见交付记录 |
| [P20.1 Explicit Plan Review, Action, And Viewport State](runtime/p20-1-plan-review-state.md) | 2026-07-25 | 见交付记录 |
| [P20.2 Shared Plan Feedback Editor](runtime/p20-2-plan-feedback-editor.md) | 2026-07-25 | 见交付记录 |
| [P20.3 Plan Editor Terminal Round Trip](runtime/p20-3-plan-editor-terminal-round-trip.md) | 2026-07-25 | 见交付记录 |
| [P20.4 Plan Entrypoint And Recovery Closeout](runtime/p20-4-plan-entrypoint-closeout.md) | 2026-07-25 | 见交付记录 |
| [P20.H0 Exact Plan Capability Precedence](runtime/p20-h0-plan-capability-precedence.md) | 2026-07-25 | 见交付记录 |
| [P20.R1 Plan Authorization Repair](runtime/p20-r1-plan-authorization.md) | 2026-07-26 | 见交付记录 |
| [P20.R2 Plan Feedback Cursor](runtime/p20-r2-plan-feedback-cursor.md) | 2026-07-26 | 见交付记录 |
| [P20.R3 Plan Interaction Closeout](runtime/p20-r3-plan-interaction-closeout.md) · G10 | 2026-07-26 | 见交付记录 |
| [P22.1a Permission Decision And Policy Snapshot](runtime/p22-1a-permission-decision-snapshot.md) | 2026-07-27 | 见交付记录 |
| [P22.1b Canonical Action Policy](runtime/p22-1b-canonical-action-policy.md) | 2026-07-27 | 见交付记录 |
| [P22.2a Permission Review Shadow](runtime/p22-2a-permission-review-shadow.md) | 2026-07-27 | 见交付记录 |
| [P22.2b Permission Review Audit](runtime/p22-2b-permission-review-audit.md) | 2026-07-27 | 见交付记录 |
| [P22.H0 Bash Permission Containment](runtime/p22-h0-bash-containment.md) · G13 | 2026-07-26 | 见交付记录 |
| [P37.1 ProjectGraph Permission Settlement Chain](runtime/p37-1-project-graph-permission-settlement-chain.md) · G35 | 2026-08-01 | 见交付记录 |
| [P42.0 Execution Policy Snapshot](runtime/p42-0-execution-policy-snapshot.md) | 2026-08-02 | 见交付记录 |
| [P50.1 ProjectGraph Rebuilt-Revision Fence](runtime/p50-1-project-graph-revision-fence.md) · G48 | 2026-08-07 | [复现步骤](../verification/p50-1-project-graph-revision-fence.md) |
| [P50.2 Reviewer Attempt-Latency Denominator](runtime/p50-2-reviewer-latency-denominator.md) · G49 | 2026-08-08 | [复现步骤](../verification/p50-2-reviewer-latency-denominator.md) |
| [P50.3 Non-Blocking Reviewer-Audit Dispatcher](runtime/p50-3-review-audit-dispatcher.md) · G50 | 2026-08-08 | [复现步骤](../verification/p50-3-review-audit-dispatcher.md) |
| [P51.1 Darwin Guest Seatbelt](runtime/p51-1-darwin-guest-seatbelt.md) | 2026-08-08 | [复现步骤](../verification/p51-1-darwin-guest-seatbelt.md) |
| [P51.2 Proof-Bound Auto Bash Core](runtime/p51-2-auto-containment-admission.md) | 2026-08-19 | [复现步骤](../verification/p51-2-auto-containment-admission.md) |
| [P51.3 Linux Guest Bubblewrap](runtime/p51-3-linux-guest-bubblewrap.md) | 2026-08-26 | [复现步骤](../verification/p51-3-linux-guest-bubblewrap.md) |

## 命令、工具与扩展

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P21 Command Surface Simplification Delivery Record](runtime/p21-command-surface-simplification.md) | 2026-07-26 | 见交付记录 |
| [P32.1 Plugin File Authority](runtime/p32-1-plugin-file-authority.md) · G4 | 2026-07-31 | [复现步骤](../verification/p32-1-plugin-file-authority.md) |
| [P52.1 Versioned Headless JSONL Lifecycle](runtime/p52-1-headless-jsonl-lifecycle.md) | 2026-08-24 | [复现步骤](../verification/p52-1-headless-jsonl-lifecycle.md) |

## 服务与协议

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P23.1 ACP SDK Characterization And Lifecycle Envelope](runtime/p23-1-acp-sdk-envelope.md) | 2026-07-27 | 见交付记录 |
| [P23.2 ACP Tool Lifecycle Projection](runtime/p23-2-acp-tool-lifecycle.md) · G18 | 2026-07-27 | 见交付记录 |
| [P23.3 ACP Assistant Identity and Command Snapshots](runtime/p23-3-acp-assistant-commands.md) · G19 | 2026-07-28 | 见交付记录 |
| [P23.4a Replay Snapshot and Restore Staging](runtime/p23-4a-replay-restore-staging.md) | 2026-07-28 | 见交付记录 |
| [P23.4b ACP Replay and Bounded Listing](runtime/p23-4b-acp-replay-bounded-listing.md) · G16 | 2026-07-28 | 见交付记录 |
| [P23.5 Transactional Stdio MCP](runtime/p23-5-transactional-stdio-mcp.md) · G17 | 2026-07-28 | 见交付记录 |
| [P23.H0 Session Deletion Containment](runtime/p23-h0-session-deletion-containment.md) · G15 | 2026-07-26 | 见交付记录 |
| [P23.H1 ACP Capability Truth](runtime/p23-h1-acp-capability-truth.md) | 2026-07-27 | 见交付记录 |
| [P24.5c Negotiated ACP Goal](runtime/p24-5c-negotiated-acp-goal.md) | 2026-07-29 | 见交付记录 |
| [P28.H0 Standalone MCP Permission Policy](runtime/p28-h0-standalone-mcp-permission-policy.md) · G3 | 2026-07-26 | 见交付记录 |
| [P30.5a ACP Rich Ingress](runtime/p30-5a-acp-rich-ingress.md) | 2026-07-30 | 见交付记录 |
| [P30.5b ACP Rich Load Replay](runtime/p30-5b-acp-rich-load-replay.md) | 2026-07-30 | 见交付记录 |
| [P33.1 MCP Live Tool Generation](runtime/p33-1-mcp-live-tool-generation.md) · G5 | 2026-07-31 | [复现步骤](../verification/p33-1-mcp-live-tool-generation.md) |
| [P36.1 ACP Provider-Rich Assistant Replay](runtime/p36-1-acp-rich-assistant-replay.md) · G20 | 2026-08-01 | 见交付记录 |
| [P48.1 ACP Observed Session-Root Delete](runtime/p48-1-acp-session-root-delete.md) · G42 | 2026-08-07 | [复现步骤](../verification/p48-1-acp-session-root-delete.md) |
| [P48.2 ACP Plan Tool-Call Identity](runtime/p48-2-acp-plan-tool-identity.md) · G43 | 2026-08-07 | [复现步骤](../verification/p48-2-acp-plan-tool-identity.md) |
| [P48.3 ACP String Raw Output](runtime/p48-3-acp-string-raw-output.md) · G44 | 2026-08-07 | [复现步骤](../verification/p48-3-acp-string-raw-output.md) |
| [P48.4 MCP Environment Identity](runtime/p48-4-mcp-environment-identity.md) · G45 | 2026-08-07 | [复现步骤](../verification/p48-4-mcp-environment-identity.md) |
| [P48.5 Remove Private Session Migration](runtime/p48-5-remove-private-session-migration.md) · G46 | 2026-08-07 | [复现步骤](../verification/p48-5-remove-private-session-migration.md) |

## 会话、任务与恢复

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P24.1 Durable Goal State](runtime/p24-1-durable-goal-state.md) | 2026-07-28 | 见交付记录 |
| [P24.2a Goal Lifecycle Projection](runtime/p24-2a-goal-lifecycle-projection.md) | 2026-07-29 | 见交付记录 |
| [P24.3 Durable Goal Continuation](runtime/p24-3-durable-goal-continuation.md) | 2026-07-29 | 见交付记录 |
| [P24.5a Plain Goal Consumer](runtime/p24-5a-plain-goal-consumer.md) | 2026-07-29 | 见交付记录 |
| [P24.5b Bounded Headless Goal](runtime/p24-5b-bounded-headless-goal.md) | 2026-07-29 | 见交付记录 |
| [P31.1a Reversible WorkBoard Shadow](runtime/p31-1a-reversible-workboard-shadow.md) | 2026-07-30 | [复现步骤](../verification/p31-1a-reversible-workboard-shadow.md) |
| [P31.1b Authoritative WorkBoard](runtime/p31-1b-authoritative-workboard.md) | 2026-07-31 | [复现步骤](../verification/p31-1b-authoritative-workboard.md) |
| [P31.2 Canonical Explorer Snapshot](runtime/p31-2-canonical-explorer-snapshot.md) | 2026-07-31 | [复现步骤](../verification/p31-2-canonical-explorer-snapshot.md) |
| [P31.4 Fenced Execution Relations and Controls](runtime/p31-4-fenced-execution-relations.md) | 2026-07-31 | [复现步骤](../verification/p31-4-fenced-execution-relations.md) |
| [P31.5 Old-Owner Deletion and Cross-Entrypoint Closeout](runtime/p31-5-old-owner-closeout.md) · G33 | 2026-07-31 | [复现步骤](../verification/p31-5-old-owner-closeout.md) |
| [P34.1 File-State Checkpoint Repair](runtime/p34-1-file-state-checkpoint-repair.md) · G1 | 2026-07-31 | [复现步骤](../verification/p34-1-file-state-checkpoint-repair.md) |
| [P39.0 Workspace Recovery Contract](runtime/p39-0-workspace-recovery-contract.md) | 2026-08-02 | [复现步骤](../verification/p39-0-workspace-recovery-promotion.md) |
| [P49 Default-Enabled Budget-Optional Goal](runtime/p49-goal-default-unbudgeted.md) · G21, G47 | 2026-08-07 | [复现步骤](../verification/p49-goal-default-unbudgeted.md) |

## 模型与上下文

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P24.2b Goal Provider Accounting](runtime/p24-2b-goal-provider-accounting.md) | 2026-07-29 | 见交付记录 |
| [P25 Agentic Provider Input Fidelity](runtime/p25-agentic-provider-input-fidelity.md) · G22 | 2026-07-26 | 见交付记录 |
| [P26 Canonical Model-Round Owner Cleanup](runtime/p26-canonical-model-round-owner-cleanup.md) · G23 | 2026-07-27 | 见交付记录 |
| [P29.0 Route-Isolation Characterization](runtime/p29-0-route-characterization.md) | 2026-07-30 | [复现步骤](../verification/p29-0-route-characterization.md) |
| [P29.1 Trusted Portfolio Compiler And Route Identity](runtime/p29-1-trusted-portfolio-compiler.md) | 2026-07-30 | [复现步骤](../verification/p29-1-trusted-portfolio-compiler.md) |
| [P29.2 Shared Inventory, Manual Switching, And Durable Binding](runtime/p29-2-shared-inventory-model-binding.md) | 2026-07-30 | [复现步骤](../verification/p29-2-shared-inventory-model-binding.md) |
| [P29.3 Capability-Admitted Agent-Role Routing](runtime/p29-3-capability-admitted-role-routing.md) | 2026-07-30 | [复现步骤](../verification/p29-3-capability-admitted-role-routing.md) |
| [P29.4 Bounded Overload Failover](runtime/p29-4-bounded-overload-failover.md) · G31 | 2026-07-30 | [复现步骤](../verification/p29-4-bounded-overload-failover.md) |
| [P30.0 Multimodal Characterization And Owner Seam](runtime/p30-0-multimodal-characterization.md) | 2026-07-29 | [复现步骤](../verification/p30-0-multimodal-characterization.md) |
| [P30.1a Terminal Media-Size Safety](runtime/p30-1a-terminal-media-safety.md) | 2026-07-29 | 见交付记录 |
| [P30.1b Strict Legacy Image Admission](runtime/p30-1b-strict-image-admission.md) | 2026-07-29 | 见交付记录 |
| [P30.1c Ordered Prompt And Selected-Route Admission](runtime/p30-1c-ordered-prompt-admission.md) | 2026-07-29 | 见交付记录 |
| [P30.2a Durable Media Store And Ref-Backed Transcript](runtime/p30-2a-durable-media-store.md) | 2026-07-29 | 见交付记录 |
| [P30.2b Runtime Media Refs](runtime/p30-2b-runtime-media-refs.md) | 2026-07-29 | 见交付记录 |
| [P30.2c Session Media Lifecycle](runtime/p30-2c-session-media-lifecycle.md) | 2026-07-30 | 见交付记录 |
| [P30.3 Media-Size Recovery](runtime/p30-3-media-size-recovery.md) | 2026-07-30 | 见交付记录 |
| [P30.6 Multimodal Program Closeout](runtime/p30-6-multimodal-program-closeout.md) · G32 | 2026-07-30 | 见交付记录 |
| [P38.0 Provider Reasoning Origin](runtime/p38-0-provider-reasoning-origin.md) · G34 | 2026-08-02 | 见交付记录 |
| [P46.1 Complete Prompt Footprint Admission](runtime/p46-1-complete-prompt-footprint.md) · G36 | 2026-08-06 | [复现步骤](../verification/p46-1-complete-prompt-footprint.md) |
| [P46.2 Observable Attempt Discard And Switch](runtime/p46-2-observable-failover.md) · G37 | 2026-08-06 | [复现步骤](../verification/p46-2-observable-failover.md) |

## 构建、评测与发布

| 交付记录 | 记录日期 | 验证 |
|---|---|---|
| [P43.0 Real-Repository Evaluation Baseline](runtime/p43-0-real-repository-evaluation.md) · G29 | 2026-08-02 | [复现步骤](../verification/p43-0-real-repository-evaluation-promotion.md) |

## Closed Root-Gap Metadata

When a closeout resolves a root Gap, declare its canonical identity within the
first 30 lines, for example `**Closed gaps:** G22`. Multiple identities use
`**Closed gaps:** G6, G7`; they are numerically ordered and unique across this
history tree. Closeouts that resolve no root Gap omit the field. Sub-program
identities such as `G11.F2` remain narrative text.

## Reference evidence

Detailed source-backed comparison for closed slices is in
[`../reference/`](../reference/):

- P7: [`migration/reference/parity/permission-filesystem.md`](../reference/parity/permission-filesystem.md) and [`migration/reference/parity/permission-classifier.md`](../reference/parity/permission-classifier.md)
- P8: [`migration/reference/parity/team-private-memory.md`](../reference/parity/team-private-memory.md), [`migration/reference/parity/agent-memory-snapshot.md`](../reference/parity/agent-memory-snapshot.md), and [`migration/reference/parity/pdf-read.md`](../reference/parity/pdf-read.md)
- P9.2: [`migration/reference/parity/permission-coalescing.md`](../reference/parity/permission-coalescing.md)
- P10: [`migration/reference/runtime/trace-session-workflow-convergence-audit.md`](../reference/runtime/trace-session-workflow-convergence-audit.md)
- P11/P12: [`migration/reference/runtime/module-criticality-and-slimming.md`](../reference/runtime/module-criticality-and-slimming.md)

## Current replacements

Historical numbers are closeout snapshots only. Current architecture and
contracts are in:

- [`architecture/README.md`](../../architecture/README.md)
- [`architecture/runtime/query-engine.md`](../../architecture/runtime/query-engine.md)
- [`architecture/runtime/tasks-and-agents.md`](../../architecture/runtime/tasks-and-agents.md)
- [`architecture/tui/README.md`](../../architecture/tui/README.md)

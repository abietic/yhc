# 交付档案

**Status:** historical

**Last verified:** 2026-12-22

> **Ownership:** 按主题定位交付时的结果、日期、根问题与复现方法。

按主题查找已交付的改动。要追溯实施顺序和原设计，可从[设计与实施](../../superpowers/README.md)按问题进入。日期取自原记录的完成或核验字段。编号后的 G 标记指向当时关闭的根问题。终端相关的视觉、布局与交互记录单列在 [TUI 档案](tui/README.md)。

例如，想知道 Linux Guest 的验证覆盖到哪里，可以从 [P51.3 交付记录](runtime/p51-3-linux-guest-bubblewrap.md)进入[复现步骤](../verification/p51-3-linux-guest-bubblewrap.md)，再对照[仍未解决的边界](../REMAINING.md)。不要把单个平台、单个时间点的结论扩大到所有入口。

[桌面与浏览器](#桌面与浏览器) · [查询内核与综合研究](#查询内核与综合研究) · [终端交互与渲染](#终端交互与渲染) · [授权与执行环境](#授权与执行环境) · [命令、工具与扩展](#命令工具与扩展) · [服务与协议](#服务与协议) · [会话、任务与恢复](#会话任务与恢复) · [模型与上下文](#模型与上下文) · [构建、评测与发布](#构建评测与发布)

## 桌面与浏览器

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [移植 Desktop 工作台](2026-08-13-desktop-workbench-forward-port.md) | 2026-08-13 | [原文结论](2026-08-13-desktop-workbench-forward-port.md#交付结果) |
| [Desktop 忙碌时的消息队列](2026-08-30-desktop-runtime-queue.md) | 2026-08-30 | [原文结论](2026-08-30-desktop-runtime-queue.md#交付结果) |

## 查询内核与综合研究

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [2026-07-23 运行时加固](runtime/2026-07-23-runtime-hardening.md) | 2026-07-23 | [原始依据](runtime/2026-07-23-runtime-hardening.md#核验依据) |
| [P1–P8 早期迁移记录](runtime/p1-p8.md) | 2026-07-12 | 随文记录 |
| [对齐后的迭代记录](runtime/post-parity.md) | 2026-07-22 | 随文记录 |

## 终端交互与渲染

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P15 慢终端上的输出控制](runtime/p15-terminal-output-resilience.md) | 2026-07-17 | [原文结论](runtime/p15-terminal-output-resilience.md#当时的决定) |
| [P24.4 在 TUI 中管理目标](runtime/p24-4-tui-goal-workflow.md) | 2026-07-29 | [原始依据](runtime/p24-4-tui-goal-workflow.md#核验依据) |

## 授权与执行环境

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P17 Plan 模式的生命周期](runtime/p17-plan-mode-runtime.md) | 2026-07-18 | [验证方法](runtime/p17-plan-mode-runtime.md#验证方法) |
| [P20.0 让审批绑定到已审阅的内容](runtime/p20-0-reviewed-plan-approval.md) | 2026-07-25 | [验证方法](runtime/p20-0-reviewed-plan-approval.md#验证方法) |
| [P20.1 审阅方案时保留视口状态](runtime/p20-1-plan-review-state.md) | 2026-07-25 | [验证方法](runtime/p20-1-plan-review-state.md#验证方法) |
| [P20.2 在审批时编辑多行反馈](runtime/p20-2-plan-feedback-editor.md) | 2026-07-25 | [验证方法](runtime/p20-2-plan-feedback-editor.md#验证方法) |
| [P20.3 在外部编辑器中修改方案](runtime/p20-3-plan-editor-terminal-round-trip.md) | 2026-07-25 | [验证方法](runtime/p20-3-plan-editor-terminal-round-trip.md#验证方法) |
| [P20.4 各入口的方案审批与恢复](runtime/p20-4-plan-entrypoint-closeout.md) | 2026-07-25 | [验证方法](runtime/p20-4-plan-entrypoint-closeout.md#验证方法) |
| [P20.H0 当前方案文件的写入权限](runtime/p20-h0-plan-capability-precedence.md) | 2026-07-25 | [验证方法](runtime/p20-h0-plan-capability-precedence.md#验证方法) |
| [P20.R1 修正方案授权](runtime/p20-r1-plan-authorization.md) | 2026-07-26 | [验证方法](runtime/p20-r1-plan-authorization.md#验证方法) |
| [P20.R2 修复反馈框的光标显示](runtime/p20-r2-plan-feedback-cursor.md) | 2026-07-26 | [原始依据](runtime/p20-r2-plan-feedback-cursor.md#验收依据) |
| [P20.R3 复核方案交互并关闭 G10](runtime/p20-r3-plan-interaction-closeout.md) · G10 | 2026-07-26 | [原文结论](runtime/p20-r3-plan-interaction-closeout.md#交付结果) |
| [P22.1a 权限决定与策略快照](runtime/p22-1a-permission-decision-snapshot.md) | 2026-07-27 | [原始依据](runtime/p22-1a-permission-decision-snapshot.md#核验依据) |
| [P22.1b 授权与最终执行的动作](runtime/p22-1b-canonical-action-policy.md) | 2026-07-27 | [验证方法](runtime/p22-1b-canonical-action-policy.md#验证方法) |
| [P22.2a 旁路评审权限请求](runtime/p22-2a-permission-review-shadow.md) | 2026-07-27 | [验证方法](runtime/p22-2a-permission-review-shadow.md#验证方法) |
| [P22.2b 权限评审的本地审计](runtime/p22-2b-permission-review-audit.md) | 2026-07-27 | [验证方法](runtime/p22-2b-permission-review-audit.md#验证方法) |
| [P22.H0 移除 Bash 首词放行规则](runtime/p22-h0-bash-containment.md) · G13 | 2026-07-26 | [原始依据](runtime/p22-h0-bash-containment.md#核验依据) |
| [P37.1 同批权限决定的结算顺序](runtime/p37-1-project-graph-permission-settlement-chain.md) · G35 | 2026-08-01 | [原文结论](runtime/p37-1-project-graph-permission-settlement-chain.md#交付结果) |
| [P42.0 启动进程前固定执行策略](runtime/p42-0-execution-policy-snapshot.md) | 2026-08-02 | [原文结论](runtime/p42-0-execution-policy-snapshot.md#交付结果) |
| [P50.1 重建动作后复核权限版本](runtime/p50-1-project-graph-revision-fence.md) · G48 | 2026-08-07 | [复现步骤](../verification/p50-1-project-graph-revision-fence.md) |
| [P50.2 只统计真正发生的评审耗时](runtime/p50-2-reviewer-latency-denominator.md) · G49 | 2026-08-08 | [复现步骤](../verification/p50-2-reviewer-latency-denominator.md) |
| [P50.3 将审计写入移出权限决策路径](runtime/p50-3-review-audit-dispatcher.md) · G50 | 2026-08-08 | [复现步骤](../verification/p50-3-review-audit-dispatcher.md) |
| [P51.1 在 macOS 上隔离模型发起的 Bash](runtime/p51-1-darwin-guest-seatbelt.md) | 2026-08-08 | [复现步骤](../verification/p51-1-darwin-guest-seatbelt.md) |
| [P51.2 依据隔离证据决定 Auto 能否放行](runtime/p51-2-auto-containment-admission.md) | 2026-08-19 | [复现步骤](../verification/p51-2-auto-containment-admission.md) |
| [P51.3 Linux Guest 的 Bubblewrap 隔离](runtime/p51-3-linux-guest-bubblewrap.md) | 2026-08-26 | [复现步骤](../verification/p51-3-linux-guest-bubblewrap.md) |

## 命令、工具与扩展

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P21 精简命令列表](runtime/p21-command-surface-simplification.md) | 2026-07-26 | [验证方法](runtime/p21-command-surface-simplification.md#验证方法) |
| [P32.1 限制插件的文件访问范围](runtime/p32-1-plugin-file-authority.md) · G4 | 2026-07-31 | [复现步骤](../verification/p32-1-plugin-file-authority.md) |
| [P52.1 无头执行的 JSONL 事件流](runtime/p52-1-headless-jsonl-lifecycle.md) | 2026-08-24 | [复现步骤](../verification/p52-1-headless-jsonl-lifecycle.md) |

## 服务与协议

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P23.1 ACP SDK 与生命周期事件](runtime/p23-1-acp-sdk-envelope.md) | 2026-07-27 | [原始依据](runtime/p23-1-acp-sdk-envelope.md#核验依据) |
| [P23.2 向 ACP 转发工具事件](runtime/p23-2-acp-tool-lifecycle.md) · G18 | 2026-07-27 | [原始依据](runtime/p23-2-acp-tool-lifecycle.md#核验依据) |
| [P23.3 ACP 助手消息标识与命令快照](runtime/p23-3-acp-assistant-commands.md) · G19 | 2026-07-28 | [原始依据](runtime/p23-3-acp-assistant-commands.md#核验依据) |
| [P23.4a 回放快照与恢复准备](runtime/p23-4a-replay-restore-staging.md) | 2026-07-28 | [原始依据](runtime/p23-4a-replay-restore-staging.md#核验依据) |
| [P23.4b ACP 会话回放与分页列表](runtime/p23-4b-acp-replay-bounded-listing.md) · G16 | 2026-07-28 | [原始依据](runtime/p23-4b-acp-replay-bounded-listing.md#核验依据) |
| [P23.5 按会话接入 stdio MCP](runtime/p23-5-transactional-stdio-mcp.md) · G17 | 2026-07-28 | [原始依据](runtime/p23-5-transactional-stdio-mcp.md#核验依据) |
| [P23.H0 统一会话删除路径](runtime/p23-h0-session-deletion-containment.md) · G15 | 2026-07-26 | [原始依据](runtime/p23-h0-session-deletion-containment.md#核验依据) |
| [P23.H1 让 ACP 声明与实际能力一致](runtime/p23-h1-acp-capability-truth.md) | 2026-07-27 | [原始依据](runtime/p23-h1-acp-capability-truth.md#核验依据) |
| [P24.5c 协商 ACP 的 Goal 扩展](runtime/p24-5c-negotiated-acp-goal.md) | 2026-07-29 | [原始依据](runtime/p24-5c-negotiated-acp-goal.md#核验依据) |
| [P28.H0 独立 MCP 服务的权限策略](runtime/p28-h0-standalone-mcp-permission-policy.md) · G3 | 2026-07-26 | [原始依据](runtime/p28-h0-standalone-mcp-permission-policy.md#核验依据) |
| [P30.5a 从 ACP 接收图文输入](runtime/p30-5a-acp-rich-ingress.md) | 2026-07-30 | [验证方法](runtime/p30-5a-acp-rich-ingress.md#验证方法) |
| [P30.5b 在 ACP 中回放图文消息](runtime/p30-5b-acp-rich-load-replay.md) | 2026-07-30 | [验证方法](runtime/p30-5b-acp-rich-load-replay.md#验证方法) |
| [P33.1 区分 MCP 重连前后的工具](runtime/p33-1-mcp-live-tool-generation.md) · G5 | 2026-07-31 | [复现步骤](../verification/p33-1-mcp-live-tool-generation.md) |
| [P36.1 在 ACP 中回放助手的富媒体输出](runtime/p36-1-acp-rich-assistant-replay.md) · G20 | 2026-08-01 | [验证方法](runtime/p36-1-acp-rich-assistant-replay.md#verification-evidence) |
| [P48.1 从正确的项目根目录删除 ACP 会话](runtime/p48-1-acp-session-root-delete.md) · G42 | 2026-08-07 | [复现步骤](../verification/p48-1-acp-session-root-delete.md) |
| [P48.2 贯通计划工具与权限请求的标识](runtime/p48-2-acp-plan-tool-identity.md) · G43 | 2026-08-07 | [复现步骤](../verification/p48-2-acp-plan-tool-identity.md) |
| [P48.3 让 ACP 回放保留字符串类型](runtime/p48-3-acp-string-raw-output.md) · G44 | 2026-08-07 | [复现步骤](../verification/p48-3-acp-string-raw-output.md) |
| [P48.4 统一 MCP 环境变量名的比较规则](runtime/p48-4-mcp-environment-identity.md) · G45 | 2026-08-07 | [复现步骤](../verification/p48-4-mcp-environment-identity.md) |
| [P48.5 移除私有 ACP 会话迁移接口](runtime/p48-5-remove-private-session-migration.md) · G46 | 2026-08-07 | [复现步骤](../verification/p48-5-remove-private-session-migration.md) |

## 会话、任务与恢复

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P24.1 保存 Goal 状态](runtime/p24-1-durable-goal-state.md) | 2026-07-28 | [原始依据](runtime/p24-1-durable-goal-state.md#核验依据) |
| [P24.2a 跟踪同一目标的生命周期](runtime/p24-2a-goal-lifecycle-projection.md) | 2026-07-29 | [原始依据](runtime/p24-2a-goal-lifecycle-projection.md#核验依据) |
| [P24.3 持久化 Goal 续跑交接](runtime/p24-3-durable-goal-continuation.md) | 2026-07-29 | [原始依据](runtime/p24-3-durable-goal-continuation.md#核验依据) |
| [P24.5a 在 Plain 模式中管理目标](runtime/p24-5a-plain-goal-consumer.md) | 2026-07-29 | [原始依据](runtime/p24-5a-plain-goal-consumer.md#核验依据) |
| [P24.5b 从无头进程继续已有目标](runtime/p24-5b-bounded-headless-goal.md) | 2026-07-29 | [原文结论](runtime/p24-5b-bounded-headless-goal.md#交付结果) |
| [P31.1a 并行试写工作板](runtime/p31-1a-reversible-workboard-shadow.md) | 2026-07-30 | [复现步骤](../verification/p31-1a-reversible-workboard-shadow.md) |
| [P31.1b 切换到 WorkBoard v2](runtime/p31-1b-authoritative-workboard.md) | 2026-07-31 | [复现步骤](../verification/p31-1b-authoritative-workboard.md) |
| [P31.2 从引擎取得任务列表快照](runtime/p31-2-canonical-explorer-snapshot.md) | 2026-07-31 | [复现步骤](../verification/p31-2-canonical-explorer-snapshot.md) |
| [P31.4 将执行绑定到工作项](runtime/p31-4-fenced-execution-relations.md) | 2026-07-31 | [复现步骤](../verification/p31-4-fenced-execution-relations.md) |
| [P31.5 统一各入口的工作板](runtime/p31-5-old-owner-closeout.md) · G33 | 2026-07-31 | [复现步骤](../verification/p31-5-old-owner-closeout.md) |
| [P34.1 修复文件状态检查点](runtime/p34-1-file-state-checkpoint-repair.md) · G1 | 2026-07-31 | [复现步骤](../verification/p34-1-file-state-checkpoint-repair.md) |
| [P39.0 工作区恢复的行为基线](runtime/p39-0-workspace-recovery-contract.md) | 2026-08-02 | [复现步骤](../verification/p39-0-workspace-recovery-promotion.md) |
| [P49 默认开启 Goal，允许省略预算](runtime/p49-goal-default-unbudgeted.md) · G21, G47 | 2026-08-07 | [复现步骤](../verification/p49-goal-default-unbudgeted.md) |

## 模型与上下文

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P24.2b 统计 Goal 的模型用量](runtime/p24-2b-goal-provider-accounting.md) | 2026-07-29 | [原始依据](runtime/p24-2b-goal-provider-accounting.md#核验依据) |
| [P25 保留 Agentic 提供方收到的用户输入](runtime/p25-agentic-provider-input-fidelity.md) · G22 | 2026-07-26 | [原始依据](runtime/p25-agentic-provider-input-fidelity.md#核验依据) |
| [P26 统一模型回合的执行路径](runtime/p26-canonical-model-round-owner-cleanup.md) · G23 | 2026-07-27 | [原始依据](runtime/p26-canonical-model-round-owner-cleanup.md#核验依据) |
| [P29.0 路由隔离的基线测试](runtime/p29-0-route-characterization.md) | 2026-07-30 | [复现步骤](../verification/p29-0-route-characterization.md) |
| [P29.1 按配置来源确定模型路由](runtime/p29-1-trusted-portfolio-compiler.md) | 2026-07-30 | [复现步骤](../verification/p29-1-trusted-portfolio-compiler.md) |
| [P29.2 保存并恢复模型选择](runtime/p29-2-shared-inventory-model-binding.md) | 2026-07-30 | [复现步骤](../verification/p29-2-shared-inventory-model-binding.md) |
| [P29.3 按角色和能力选择模型](runtime/p29-3-capability-admitted-role-routing.md) | 2026-07-30 | [复现步骤](../verification/p29-3-capability-admitted-role-routing.md) |
| [P29.4 过载时有限次切换模型](runtime/p29-4-bounded-overload-failover.md) · G31 | 2026-07-30 | [复现步骤](../verification/p29-4-bounded-overload-failover.md) |
| [P30.0 固定多模态行为基线](runtime/p30-0-multimodal-characterization.md) | 2026-07-29 | [复现步骤](../verification/p30-0-multimodal-characterization.md) |
| [P30.1a 识别媒体过大导致的失败](runtime/p30-1a-terminal-media-safety.md) | 2026-07-29 | [验证方法](runtime/p30-1a-terminal-media-safety.md#验证方法) |
| [P30.1b 统一旧图像入口的校验](runtime/p30-1b-strict-image-admission.md) | 2026-07-29 | [验证方法](runtime/p30-1b-strict-image-admission.md#验证方法) |
| [P30.1c 保留图文顺序并校验所选路由](runtime/p30-1c-ordered-prompt-admission.md) | 2026-07-29 | [验证方法](runtime/p30-1c-ordered-prompt-admission.md#验证方法) |
| [P30.2a 分开保存媒体与对话引用](runtime/p30-2a-durable-media-store.md) | 2026-07-29 | [验证方法](runtime/p30-2a-durable-media-store.md#验证方法) |
| [P30.2b 保存排队中的图文消息](runtime/p30-2b-runtime-media-refs.md) | 2026-07-29 | [验证方法](runtime/p30-2b-runtime-media-refs.md#验证方法) |
| [P30.2c 管理会话媒体的生命周期](runtime/p30-2c-session-media-lifecycle.md) | 2026-07-30 | [验证方法](runtime/p30-2c-session-media-lifecycle.md#验证方法) |
| [P30.3 媒体超限后的恢复](runtime/p30-3-media-size-recovery.md) | 2026-07-30 | [验证方法](runtime/p30-3-media-size-recovery.md#验证方法) |
| [P30.6 多模态读写与隐私验收](runtime/p30-6-multimodal-program-closeout.md) · G32 | 2026-07-30 | [验证方法](runtime/p30-6-multimodal-program-closeout.md#验证方法) |
| [P38.0 绑定提供方的推理来源](runtime/p38-0-provider-reasoning-origin.md) · G34 | 2026-08-02 | [原文结论](runtime/p38-0-provider-reasoning-origin.md#交付结果) |
| [P46.1 备用模型能否装下完整请求](runtime/p46-1-complete-prompt-footprint.md) · G36 | 2026-08-06 | [复现步骤](../verification/p46-1-complete-prompt-footprint.md) |
| [P46.2 切换模型时如何收尾与提示](runtime/p46-2-observable-failover.md) · G37 | 2026-08-06 | [复现步骤](../verification/p46-2-observable-failover.md) |

## 构建、评测与发布

| 交付记录 | 记录日期 | 验证或原文 |
|---|---|---|
| [P43.0 真实仓库评测基线](runtime/p43-0-real-repository-evaluation.md) · G29 | 2026-08-02 | [复现步骤](../verification/p43-0-real-repository-evaluation-promotion.md) |

## Closed Root-Gap Metadata

When a closeout resolves a root Gap, declare its canonical identity within the
first 30 lines, for example `**Closed gaps:** G22`. Multiple identities use
`**Closed gaps:** G6, G7`; they are numerically ordered and unique across this
history tree. Closeouts that resolve no root Gap omit the field. Sub-program
identities such as `G11.F2` remain narrative text.

## 对照依据

Detailed source-backed comparison for closed slices is in
[`../reference/`](../reference/):

- P7: [`migration/reference/parity/permission-filesystem.md`](../reference/parity/permission-filesystem.md) and [`migration/reference/parity/permission-classifier.md`](../reference/parity/permission-classifier.md)
- P8: [`migration/reference/parity/team-private-memory.md`](../reference/parity/team-private-memory.md), [`migration/reference/parity/agent-memory-snapshot.md`](../reference/parity/agent-memory-snapshot.md), and [`migration/reference/parity/pdf-read.md`](../reference/parity/pdf-read.md)
- P9.2: [`migration/reference/parity/permission-coalescing.md`](../reference/parity/permission-coalescing.md)
- P10: [`migration/reference/runtime/trace-session-workflow-convergence-audit.md`](../reference/runtime/trace-session-workflow-convergence-audit.md)
- P11/P12: [`migration/reference/runtime/module-criticality-and-slimming.md`](../reference/runtime/module-criticality-and-slimming.md)

## 当时采用的替代方案

Historical numbers are closeout snapshots only. Current architecture and
contracts are in:

- [`architecture/README.md`](../../architecture/README.md)
- [`architecture/runtime/query-engine.md`](../../architecture/runtime/query-engine.md)
- [`architecture/runtime/tasks-and-agents.md`](../../architecture/runtime/tasks-and-agents.md)
- [`architecture/tui/README.md`](../../architecture/tui/README.md)

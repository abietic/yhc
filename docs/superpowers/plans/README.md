# 按主题查实施记录

**Status:** active-plan
**Last verified:** 2026-12-22

> **Ownership:** 把每份实施记录连到原设计或冻结契约，保留评审时的进度。

[设计与实施](../README.md) · [按设计查找](../specs/README.md) · [当前执行队列](../../migration/PLAN.md)

第二列直接指向方案依据。`Executed` 和 `Historical` 表示已执行或归档。`Active` 和 `Ready` 只描述评审时的进度。要判断今天是否还缺实现，先查对应页的复核方法和后续交付记录。今天的检查范围按[验证流程](../../contributing/verification.md)重新确定。

[会话、模型与任务](#会话模型与任务) · [ACP 与工具协议](#acp-与工具协议) · [权限与进程隔离](#权限与进程隔离) · [文档与迭代验证](#文档与迭代验证) · [桌面工作台](#桌面工作台) · [公开发布与工作区切换](#公开发布与工作区切换)

## 会话、模型与任务

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [P46.1 备用模型能否装下完整请求](2026-08-06-p46-1-complete-prompt-footprint.md) | [`P46.1`](../../migration/plans/p46-model-failover-repair.md#p461-complete-prompt-footprint-admission) | Executed |
| [P46.2 切换模型时如何收尾与提示](2026-08-06-p46-2-observable-failover.md) | [`P46.2`](../../migration/plans/p46-model-failover-repair.md#p462-observable-attempt-discard-and-switch) | Executed |
| [P49 默认开启 Goal，允许省略预算](2026-08-07-p49-goal-default-unbudgeted.md) | [`P49`](../../migration/plans/p49-goal-default-unbudgeted.md#atomic-implementation-boundary) | Executed |
| [修复 Todo 和工作板首次写入失败](2026-08-09-todo-workboard-transcript-mode-hotfix.md) | [Todo 与工作板的目录权限](../specs/2026-08-08-todo-workboard-transcript-mode-hotfix-design.md) | Executed |
| [P47.1 确认操作时锁定原执行目标](2026-08-07-p47-1-task-explorer-action-intent.md) | [`P47.1`](../../migration/plans/p47-task-explorer-remediation.md#p471-exact-pending-action-intent) | Executed |
| [P47.2 按工作项判断能否结束](2026-08-07-p47-2-workitem-scoped-settlement.md) | [`P47.2`](../../migration/plans/p47-task-explorer-remediation.md#p472-workitem-scoped-settlement) | Executed |
| [P47.3 切换到正确的子线程](2026-08-07-p47-3-exact-thread-navigation.md) | [`P47.3`](../../migration/plans/p47-task-explorer-remediation.md#p473-exact-thread-navigation-target) | Executed |
| [P47.4 在同一列表区分工作项与执行实例](2026-08-07-p47-4-mixed-rows.md) | [`P47.4`](../../migration/plans/p47-task-explorer-remediation.md#p474-mixed-rows-and-stable-selection) | Executed |
| [P47.5 筛选任务与切换焦点](2026-08-07-p47-5-filter-focus.md) | [`P47.5`](../../migration/plans/p47-task-explorer-remediation.md#p475-filter-and-focus-navigation) | Executed |
| [P47.6 从已有快照查看概览和动态](2026-08-07-p47-6-snapshot-detail.md) | [`P47.6`](../../migration/plans/p47-task-explorer-remediation.md#p476-snapshot-detail-structure) | Executed |
| [P47.7 按需加载执行详情](2026-08-07-p47-7-lazy-execution-detail.md) | [`P47.7`](../../migration/plans/p47-task-explorer-remediation.md#p477-lazy-execution-detail) | Executed |

## ACP 与工具协议

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [P48.1 从正确的项目根目录删除 ACP 会话](2026-08-07-p48-1-acp-session-root-delete.md) | [`P48.1`](../../migration/plans/p48-acp-boundary-remediation.md#p481-observed-session-root-delete) | Executed |
| [P48.2 贯通计划工具与权限请求的标识](2026-08-07-p48-2-acp-plan-tool-identity.md) | [`P48.2`](../../migration/plans/p48-acp-boundary-remediation.md#p482-plan-tool-call-identity) | Executed |
| [P48.3 让 ACP 回放保留字符串类型](2026-08-07-p48-3-acp-string-raw-output.md) | [`P48.3`](../../migration/plans/p48-acp-boundary-remediation.md#p483-string-tool-raw-output) | Executed |
| [P48.4 统一 MCP 环境变量名的比较规则](2026-08-07-p48-4-mcp-environment-identity.md) | [`P48.4`](../../migration/plans/p48-acp-boundary-remediation.md#p484-os-aware-mcp-environment-identity) | Executed |
| [P48.5 移除私有 ACP 会话迁移接口](2026-08-07-p48-5-remove-private-session-migration.md) | [`P48.5`](../../migration/plans/p48-acp-boundary-remediation.md#p485-remove-private-session-migration) | Executed |

## 权限与进程隔离

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [P50.1 重建动作后复核权限版本](2026-08-07-p50-1-project-graph-revision-fence.md) | [权限结算、耗时统计与审计写入](../specs/2026-08-07-permission-remediation-design.md#修复一-重建动作后复核权限版本) | Executed |
| [P50.2 只统计真正发生的评审耗时](2026-08-07-p50-2-reviewer-latency-denominator.md) | [权限结算、耗时统计与审计写入](../specs/2026-08-07-permission-remediation-design.md#修复二-只统计实际发生的评审耗时) | Executed |
| [P50.3 将审计写入移出权限决策路径](2026-08-07-p50-3-review-audit-dispatcher.md) | [权限结算、耗时统计与审计写入](../specs/2026-08-07-permission-remediation-design.md#修复三-异步写入评审审计) | Historical |
| [P51.1 在 macOS 上隔离模型发起的 Bash](2026-08-07-p51-1-darwin-guest-seatbelt.md) | [Darwin 进程隔离与 Auto 权限](../specs/2026-08-07-darwin-sandbox-auto-permission-design.md#交付顺序) | Executed |
| [P51.2 依据隔离证据决定 Auto 能否放行](2026-08-07-p51-2-auto-containment-admission.md) | [Darwin 进程隔离与 Auto 权限](../specs/2026-08-07-darwin-sandbox-auto-permission-design.md#auto-模式的放行条件) | Historical · Core 完成，Desktop 展示延期 |

## 文档与迭代验证

S4 的模块边界检查和缺陷排查已经交付。产品模块验收仍需一个获准的 `Ready` 任务，在真实改动中证明重构保留原行为。清理工具或缩短文件不能满足该条件，也不会让 P44 自动进入队列。

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [让根目录指令跟上查询实现](2026-08-07-agent-runtime-instruction-freshness.md) | [让 Agent 指令与生产查询路径一致](../specs/2026-08-07-agent-runtime-instruction-freshness-design.md) | Executed |
| [从已关闭的缺口找到唯一交付记录](2026-08-07-closed-gap-traceability.md) | [让已关闭的缺口可追溯](../specs/2026-08-07-closed-gap-traceability-design.md) | Executed |
| [S1 从 Git 差异确定检查范围](2026-08-08-iteration-quality-s1-policy-planner.md) | [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) | Executed |
| [S2 区分开发验证与合并验证](2026-08-08-iteration-quality-s2-verification-e2e.md) | [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) | Executed |
| [S3 缩短常驻指令，集中迭代流程](2026-08-08-iteration-quality-s3-context-workflow.md) | [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) | Executed |
| [S4 约束模块依赖与缺陷排查](2026-08-08-iteration-quality-s4-defect-boundaries.md) | [从 Git 差异选择本地验证](../specs/2026-08-08-iteration-quality-kernel-design.md) | Executed · 治理已交付，产品模块另验 |
| [S5A 校准计划状态与工作树清单](2026-08-09-iteration-quality-s5a-context-workspace.md) | [迭代质量 S5 的收尾条件](../specs/2026-08-09-iteration-quality-s5-completion-design.md) | Active · F0 已执行，原定按 A1 至 A3 验收 |
| [S5B 用独立结果检验运行时顺序](2026-08-09-iteration-quality-s5b-regression-oracles.md) | [迭代质量 S5 的收尾条件](../specs/2026-08-09-iteration-quality-s5-completion-design.md) | Ready · F0 后按 B1 至 B4 分项验收 |
| [S5C 测量验证与钩子耗时](2026-08-09-iteration-quality-s5c-measurement-readiness.md) | [迭代质量 S5 的收尾条件](../specs/2026-08-09-iteration-quality-s5-completion-design.md) | Ready · F0 后先统计，再比较启动耗时 |

## 桌面工作台

两项改动后来随 [PR #14](https://github.com/abietic/yhc/pull/14) 合入。下表保留评审时的进度。查询实机验收请对照[当时的包和场景](../../migration/history/2026-08-13-desktop-workbench-forward-port.md#哪些结果有记录)。

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [将 Desktop 工作台移植到公开代码树](2026-08-13-yhc-desktop-workbench-forward-port.md) | [Desktop 工作台的移植边界](../specs/2026-08-13-yhc-desktop-workbench-forward-port-design.md) | Active · 实现完成，提交与实机另验 |
| [创建会话后立即切换到新会话](2026-08-13-desktop-session-creation-activation.md) | [新建会话的激活顺序](../specs/2026-08-13-desktop-session-creation-activation-design.md) | Active · 定向检查完成，实机另验 |

## 公开发布与工作区切换

复查工作区时先读[切换与回退条件](../../contributing/public-canonical-cutover.md)。旧清单里的命令可能影响目录和发布状态。

| 实施记录 | 所属设计或契约 | 评审时状态 |
|---|---|---|
| [从私有历史发布 YHC](2026-08-09-yhc-public-release-program.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md) | Historical |
| [核对公开内容和依赖许可](2026-08-09-yhc-publication-readiness.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#可公开的内容) | Executed |
| [统一产品、命令和模块名称](2026-08-09-yhc-core-identity.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#产品身份约定) | Historical |
| [确定状态目录与迁移单位](2026-08-09-yhc-state-foundation.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#state-owners-migrate-their-own-artifacts) | Historical |
| [延续已有会话和后台状态](2026-08-09-yhc-state-continuity.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#state-owners-migrate-their-own-artifacts) | Historical |
| [协商 ACP 与 MCP 的兼容名称](2026-08-09-yhc-protocol-compatibility.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#acp-selects-one-goal-namespace-per-connection) | Historical |
| [切换到独立的公开仓库](2026-08-09-yhc-clean-root-cutover.md) | [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#仓库布局与切换) | Historical |
| [按需生成 SBOM](2026-08-13-untracked-sbom.md) | [依赖检查按需生成 SBOM](../specs/2026-08-13-untracked-sbom-design.md) | Historical |
| [归档前怎样证明工作区可恢复](2026-08-16-public-canonical-cutover-recovery.md) | [公开工作区切换与私有归档](../specs/2026-08-15-public-canonical-cutover-design.md#恢复清单与归档条件) | Active · 当时已有分支提交，未确认现场切换 |
| [切换工作目录前后如何核对](2026-08-16-public-canonical-cutover-operations.md) | [公开工作区切换与私有归档](../specs/2026-08-15-public-canonical-cutover-design.md) | Ready · 迁移前需复核现场 |

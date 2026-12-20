# Design Specification Index

**Status:** active-plan
**Last verified:** 2026-08-15

> **Ownership:** discoverability and lifecycle routing for approved design
> specifications written before implementation planning

这里保留设计获批时的范围、排除项和当时状态。查找具体回归用例时，进入对应的[实施步骤](../plans/README.md)。判断今天能否启动工作，请查[执行队列](../../migration/PLAN.md)。

| 主题 | 现行依据 |
|---|---|
| 会话、权限和协议 | [会话](../../architecture/state/sessions.md) · [授权](../../architecture/capabilities/permissions.md) · [ACP](../../architecture/platform/acp-adapter.md) |
| 桌面交互与后端 | [工作台架构](../../architecture/desktop-workbench.md) · [操作指南](../../guides/desktop-workbench.md) |
| 测试、发布与工作区切换 | [验证流程](../../contributing/verification.md) · [公开源码](../../publication/README.md) · [恢复档案](../../contributing/public-canonical-cutover.md) |

## 按设计查原始范围

| 设计文档 | 评审范围 | 记录时的状态 |
|---|---|---|
| [Public YHC Canonical Cutover Design](2026-08-15-public-canonical-cutover-design.md) | Public YHC development-home cutover, task continuity, private recovery inventory, archive preconditions, and Desktop deferral | Approved 2026-08-16; implementation planning active |
| [YHC Desktop Workbench Forward-Port Design](2026-08-13-yhc-desktop-workbench-forward-port-design.md) | Public-history-safe Desktop forward-port, YHC identity and state adaptation, app-server authority, Node dependency clearance, and promotion gates | Approved; implementation planning active |
| [Untracked SBOM Design](2026-08-13-untracked-sbom-design.md) | Remove the committed SBOM while retaining open-source licensing and fail-closed dependency-license checks | Historical; implemented 2026-08-13 |
| [YHC Public Release And Identity Migration Design](2026-08-09-yhc-public-release-design.md) | Clean public repository, private archive, identity compatibility, source-mapping retention, and publication gates | Historical; implemented 2026-08-11 |
| [Iteration Quality S5 Completion Design](2026-08-09-iteration-quality-s5-completion-design.md) | Residual plan/worktree hygiene, independent regression oracles, and local performance measurement after S1-S4 | Approved; F0 executed and S5A-S5C implementation is active |
| [Todo And WorkBoard Transcript Mode Hotfix Design](2026-08-08-todo-workboard-transcript-mode-hotfix-design.md) | Legacy transcript-directory repair, truthful Todo runtime-state permission metadata, and Guest protection of `.eino-agent` writes | Implemented; retained as design and verification evidence |
| [Iteration Quality Kernel Design](2026-08-08-iteration-quality-kernel-design.md) | Local-first change planning, risk-selected verification, context and skill consolidation, defect discovery, and incremental module boundaries | S1-S4 governance executed; product-module deepening remains intake-gated |
| [Permission Runtime Remediation Design](2026-08-07-permission-remediation-design.md) | Three independent permission-runtime repairs for revision fencing and truthful non-blocking reviewer audit | Approved; implementation plans pending |
| [Darwin Sandbox And Auto Permission Design](2026-08-07-darwin-sandbox-auto-permission-design.md) | Darwin Seatbelt Guest containment and later verified Auto Permission admission | Historical; P51.1 and P51.2 Core complete, Desktop projection deferred |
| [Agent Runtime Instruction Freshness Design](2026-08-07-agent-runtime-instruction-freshness-design.md) | Root Agent instruction alignment with the production ProjectGraph owner | Approved; implementation plan pending |
| [Closed Gap Traceability Design](2026-08-07-closed-gap-traceability-design.md) | Durable closed-gap-to-history mapping and validation | Approved; implementation plan pending |
| [ACP v1 Cross-Boundary Remediation Design](2026-08-07-acp-boundary-remediation-design.md) | Five independent ACP v1 boundary repairs and their rollback boundaries | Approved; P48 contract and implementation plans ready |
| [Desktop Session Creation Activation Design](2026-08-13-desktop-session-creation-activation-design.md) | Immediate new-session selection, non-focus-stealing background hydration, and explicit single-flight UI admission | Approved; implementation planning pending |

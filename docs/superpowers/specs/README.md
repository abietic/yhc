# 按问题查设计依据

**Status:** active-plan
**Last verified:** 2026-12-22

> **Ownership:** 解释方案选择、适用范围和原定验收条件，关联实施时留下的记录。

[设计与实施](../README.md) · [全部实施记录](../plans/README.md) · [当前执行队列](../../migration/PLAN.md)

先找你要核实的决策，再沿着设计页中的链接查实施和验收。表中进度以当时的交付记录为准。判断当前支持范围，请查[使用指南](../../guides/README.md)和[源码地图](../../architecture/code-map.md)。

## 会话、工具与隔离

| 设计 | 要解决的问题 | 交付与限制 |
|---|---|---|
| [ACP v1 的五处边界修复](2026-08-07-acp-boundary-remediation-design.md) | 如何让会话删除、Plan 权限请求、工具结果回放和 MCP 环境变量保持一致，并撤下私有会话迁移接口？ | P48.1 至 P48.5 分别交付。范围止于 ACP v1。 |
| [Todo 与工作板的目录权限](2026-08-08-todo-workboard-transcript-mode-hotfix-design.md) | 旧版记录目录为什么会让首次写入失败？修复后，模型发起的 Bash 还能改动哪些路径？ | 兼容旧目录、修正权限描述与保护旧状态目录三项一并交付。 |
| [权限结算、耗时统计与审计写入](2026-08-07-permission-remediation-design.md) | 如何避免策略在检查后发生变化，准确统计评审耗时，并防止审计存储拖慢权限决定？ | P50.1 至 P50.3 已分别交付。Auto 隔离准入另见 Darwin 设计。 |
| [Darwin 进程隔离与 Auto 权限](2026-08-07-darwin-sandbox-auto-permission-design.md) | 模型发起的 Bash 能写入哪里？引擎需要哪些隔离证据，才能免去一次常规确认？ | P51.1 和 P51.2 Core 已完成。Desktop 展示在该次交付时延期。 |

## Desktop 工作台

| 设计 | 要解决的问题 | 交付与限制 |
|---|---|---|
| [Desktop 工作台的移植边界](2026-08-13-yhc-desktop-workbench-forward-port-design.md) | 如何在公开仓库里复用既有会话与权限路径，并让 Electron、Web UI 和本机服务分工明确？ | 已随 PR #14 合入。[交付档案](../../migration/history/2026-08-13-desktop-workbench-forward-port.md#哪些结果有记录)分别列出测试、本地包与 PR 记录。 |
| [新建会话的激活顺序](2026-08-13-desktop-session-creation-activation-design.md) | 服务器已返回会话标识，为什么窗口仍停留在旧对话？怎样防止较慢的请求抢回焦点？ | 修复已合入，定向测试通过。慢加载时改选会话仍缺单独的实机记录。 |

## 维护与验证

| 设计 | 要解决的问题 | 交付与限制 |
|---|---|---|
| [让 Agent 指令与生产查询路径一致](2026-08-07-agent-runtime-instruction-freshness-design.md) | 根目录指令如何区分会话管理与实际执行查询的职责？ | 原仓库 PR #309 已交付指令和检查器，运行时行为不变。 |
| [让已关闭的缺口可追溯](2026-08-07-closed-gap-traceability-design.md) | 如何从一个缺口编号找到唯一的历史交付记录，同时发现重复归属和未关闭项冲突？ | 原仓库 PR #312 已交付。设计以 G1 至 G37 为起点，合并时补入 G38。 |
| [从 Git 差异选择本地验证](2026-08-08-iteration-quality-kernel-design.md) | 怎样从改动路径推导验证范围，并确认检查结果属于正在提交的版本？ | S1 至 S4 的治理工作已交付。产品模块仍需独立验收。 |
| [迭代质量 S5 的收尾条件](2026-08-09-iteration-quality-s5-completion-design.md) | 怎样核对技能与工作树、独立验证运行时顺序，并测量检查与钩子的开销？ | F0 已执行。A 组检查计划和工作树，B 组验证运行时，C 组测量耗时。 |

## 公开发布与工作区

| 设计 | 要解决的问题 | 交付与限制 |
|---|---|---|
| [YHC 公开发布与身份迁移](2026-08-09-yhc-public-release-design.md) | 如何发布一棵独立的代码树，同时保留旧状态的恢复路径与协议兼容性？ | 公开发布于 2026-08-11 完成。仓库设置与扫描结果保留当时的快照。 |
| [依赖检查按需生成 SBOM](2026-08-13-untracked-sbom-design.md) | 如何让依赖清单随当前代码生成，同时保留许可证检查和生成失败时的阻断条件？ | 2026-08-13 已实施并在本地验证。 |
| [公开工作区切换与私有归档](2026-08-15-public-canonical-cutover-design.md) | 在变更项目指向或移动原工作区之前，怎样证明未提交的改动、引用和工作树都可以找回？ | PR #16 交付核验工具，#20 修复目录残留时的判断。实际移动需另查现场记录。 |

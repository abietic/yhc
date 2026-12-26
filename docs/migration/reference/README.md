# 对照研究与采纳依据

**Status:** reference-snapshot

**Last verified:** 2026-12-26

> **Ownership:** 按问题查找研究时使用的源码版本、观察结果和适用范围。

下表按问题查找研究。日期取自正文，带“起”的记录还列有其他日期。具体提交、补充核对和适用范围看研究原文。文中提到的“当前”“已支持”和“下一步”都以记录时为准。要判断今天的行为，先从各页的现行说明进入源码。要选下一项工作，查[执行队列](../PLAN.md)。

下文统一用 YHC 和公开路径标注本项目。四位数是[早期开发序号](../../history/project/early-development.md#查一次改动)。有摘录的序号链接到对应的 Go 差异，标注“no excerpt”的序号只保留研究结论。外部项目仍按当时的版本号或提交标识查找。

例如，研究[当时怎样规划持久目标](engine/durable-goal-lifecycle.md)，再对照[交付记录](../../history/sessions/goal.md)和[现在可以继续的入口](../../architecture/runtime/goals.md#哪些入口能继续)。这三份材料分别说明比较结果、采用经过和实际条件。

[运行时](#运行时与服务) · [模型与评测](#模型上下文与评测) · [客户端与协议](#客户端协议与扩展) · [早期对照](#早期行为对照) · [终端](#终端交互)

## 运行时与服务

| 当时要回答的问题 | 研究记录 | 记录日期 |
|---|---|---|
| 这次更新了哪些非 Claude 参考仓库？比较结论对应哪些版本？ | [2026-08-24 参考仓库同步记录](engine/reference-sync-2026-08-24.md) | 2026-08-24 |
| 哪些行为需要兼容，哪些实现细节适合用 Go 和 Eino 的现有能力重建？ | [编程 Agent 的运行时架构](engine/agent-runtime-comparison.md) | 2026-07-14 |
| 不同项目说的自动授权分别由规则、模型还是隔离环境决定？ | [自动权限评审的不同做法](engine/auto-permission-review.md) | 2026-07-26 |
| 目标在多轮之间怎样交接，重启后又依据什么决定是否继续？ | [持久化 Goal](engine/durable-goal-lifecycle.md) | 2026-07-29 |
| G1 最初假设的失败路径在源码里是否可达？实际需要保护哪一次写入？ | [文件状态检查点恢复](engine/file-state-checkpoint-recovery.md) | 2026-07-31 |
| 各平台怎样限制已获准命令的读写、网络和子进程，隔离不可用时会怎样？ | [P42 宿主执行隔离](engine/host-execution-containment.md) | 2026-08-02 起 |
| 哪些模块适合先做小范围精简？实验用什么结果决定保留或回退？ | [P11–P12 模块关键度与精简实验](engine/module-criticality-and-slimming.md) | 2026-07-14 |
| 哪些生产路径已经使用 Eino，哪些能力仍由项目代码承担？ | [P12–P21 Eino 采纳情况](engine/p12-p21-eino-adoption-review.md) | 2026-07-26 |
| 替换查询循环的某一步之前，必须证明哪些可观察行为保持一致？ | [P12–P21 Eino 替换条件](engine/p12-p21-eino-lossless-replacement-design.md) | 2026-07-26 |
| 查询循环中的哪些步骤可以交给 Eino，哪些状态必须留在会话引擎里？ | [P13 QueryEngine 与 Eino](engine/query-engine-eino-convergence.md) | 2026-07-17 |
| 首轮迁移后，生产查询实际经过了哪些 Eino 组件？ | [Eino 迁移后的查询循环](engine/query-loop-eino-implementation-review.md) | 2026-07-26 |
| 对照源码后，哪些交付说明需要收窄，哪些问题仍值得跟进？ | [核对既有交付与 Agent 基础能力](engine/recent-delivery-remediation.md) | 2026-07-26 |
| 主对话持续进行时，怎样找到需要用户处理的子任务和完成结果？ | [P10 并发会话与任务跟踪](engine/trace-session-workflow-convergence.md) | 2026-07-14 |
| 如何判断工作树属于哪个会话，取消后怎样处理未提交改动和重启恢复？ | [隔离工作树的生命周期](engine/worktree-lifecycle.md) | 2026-07-18 |

## 模型、上下文与评测

| 当时要回答的问题 | 研究记录 | 记录日期 |
|---|---|---|
| 比较成绩时，模型、运行框架和任务环境有哪些必须对齐的差异？ | [Flash、DSH 与 WAL 的评测条件](models/dsh-flash-terminal-bench.md) | 2026-10-20 |
| 命令行安装、桌面启动和会话运行分别由哪些进程负责？ | [DSH 的终端与桌面入口](models/dsh-presentation-profiles.md) | 2026-12-01 |
| 如何区分 Agent 内核、扩展接口与平台服务各自负责的能力？ | [DeepSeek Harness、Pi 与平台架构](models/deepseek-harness-pi-platform.md) | 2026-08-24 |
| 接入 Responses 接口时，哪些请求和流式事件可以复用，哪些需要转换？ | [DeepSeek Responses 与 Eino](models/deepseek-responses-adapter.md) | 2026-08-25 |
| 已有 GLM 适配器能否保留 Agentic 路径需要的内容和事件？ | [GLM Agentic 与 Eino](models/glm-agentic-adapter.md) | 2026-08-30 |
| 多账号配置、角色选择、模型能力和故障切换之间有哪些依赖？ | [G31 模型路由与切换](models/model-portfolio-routing.md) | 2026-07-27 |
| 只传图片路径会在哪些入口丢失内容、顺序或访问权限？ | [G32 多模态输入](models/multimodal-input-contract.md) | 2026-07-27 起 |
| 从历史消息恢复提供方的推理数据时，怎样避免跨账号或跨路由复用？ | [P38 私有推理的来源](models/provider-reasoning-origin.md) | 2026-08-02 |

## 客户端、协议与扩展

| 当时要回答的问题 | 研究记录 | 记录日期 |
|---|---|---|
| 浏览器和桌面驱动分别能观察什么？怎样从真实画面确认操作结果？ | [YHC 如何用真实界面验收代码改动](clients/computer-use.md) | 2026-11-30 |
| 加载历史时，怎样显示助手的公开内容，同时避免泄露私有推理？ | [G20 ACP 富媒体回放](clients/acp-assistant-replay.md) | 2026-08-01 |
| 怎样把引擎已有的文本流、工具事件与命令列表映射到 ACP，同时保留会话身份？ | [ACP 适配器](clients/acp-adapter-conformance.md) | 2026-07-26 |
| 哪些命令需要直接展示，哪些能力放在已有流程里更容易发现？ | [命令与交互入口](clients/command-surface.md) | 2026-07-18 |
| 命令已经能正确执行后，注册表中还有哪些重复入口和过时名称？ | [P16 之后的命令精简](clients/command-surface-simplification.md) | 2026-07-25 |
| 继续已保存的目标需要哪些独立的停止条件，普通单次请求应保留哪些行为？ | [从无头进程继续目标](clients/headless-goal-execution.md) | 2026-07-29 |
| 断线、重连或刷新工具列表后，旧请求还能安全地交给同名工具吗？ | [MCP 工具与连接代次](clients/mcp-live-tool-generation.md) | 2026-07-31 |
| 模型可见工具、实际执行限制和用户审批怎样随阶段变化？ | [Plan 模式生命周期](clients/plan-mode-lifecycle.md) | 2026-07-18 |
| 切换到 Plan 模式后，怎样只允许写入当前方案，并保留用户原有的权限选择？ | [Plan 模式交互与授权](clients/plan-mode-interaction-permission.md) | 2026-07-24 |
| 先检查路径再读取和通过 `os.Root` 访问文件，对目录变化的处理有何区别？ | [插件文件访问](clients/plugin-file-authority.md) | 2026-07-31 |

## 早期行为对照

| 当时要回答的问题 | 研究记录 | 记录日期 |
|---|---|---|
| 复制项目记忆时只成功了一部分，还能写入同步完成标记吗？ | [P8 同步 Agent 记忆快照](parity/agent-memory-snapshot.md) | 2026-07-12 |
| 怎样限制要读取的页码和资源消耗，并让调用方分清文件损坏与读取能力缺失？ | [P8 读取 PDF](parity/pdf-read.md) | 2026-07-12 |
| 一次持久授权可以覆盖哪些待处理请求，哪些仍须单独确认？ | [P9.2 合并权限请求](parity/permission-coalescing.md) | 2026-07-14 |
| 参考实现如何分类工具请求？哪些结论只能由当时的验收快照支持？ | [权限分类器](parity/permission-classifier.md) | 2026-07-12 |
| 路径规则怎样处理别名、符号链接与已经缓存的授权决定？ | [文件系统权限](parity/permission-filesystem.md) | 2026-07-12 |
| 没有托管后台时，项目共享记忆和个人私有记忆应怎样分开保存？ | [P8 团队与私有记忆](parity/team-private-memory.md) | 2026-07-12 |

## 终端交互

| 当时要回答的问题 | 研究记录 | 记录日期 |
|---|---|---|
| React 组件和终端渲染层怎样组织对话、输入与状态提示？ | [Claude Code Ripe 的终端界面](tui/claude-code-ripe.md) | 2026-07-10 |
| 怎样划分消息历史、输入区和交互层的职责？ | [Codex 的终端界面](tui/codex.md) | 2026-07-10 |
| Bubble Tea 客户端如何在对话、弹窗和输入状态之间切换？ | [Crush 的终端交互](tui/crush.md) | 2026-07-10 |
| 以工作区为中心的布局怎样安排主对话、导航与辅助信息？ | [OpenCode 的终端界面](tui/opencode.md) | 2026-07-11 起 |
| 精简的命令式内核如何把每轮事件交给界面，并安排工具执行？ | [Pi 的 Agent 内核与终端](tui/pi.md) | 2026-07-16 起 |
| 多个会话和异步子 Agent 如何向终端交付状态与结果？ | [Grok Build 的 Agent 内核与终端](tui/grok-build.md) | 2026-07-16 起 |
| 这次对照开始时，YHC 已经支持哪些界面行为？ | [2026-07-10 终端实现基线](tui/baseline-2026-07-10.md) | 2026-07-10 |
| 在相同的输入、浏览和状态提示任务下，各客户端做出了哪些不同选择？ | [编程 Agent 的终端交互对照](tui/modern-coding-agent-synthesis.md) | 2026-07-10 起 |
| 不同实现怎样测量组合字符和表格列宽，如何避免渲染后边框错位？ | [Markdown 表格的布局](tui/markdown-table-display-cell.md) | 2026-07-24 起 |
| 一条通知从引擎送到屏幕后，谁负责触发重绘、计时和清理？ | [G8 终端通知](tui/notification-lifecycle.md) | 2026-07-31 |
| 为什么内容测量、最终画面和滚动位置需要使用一致的宽度规则？ | [G11 字符宽度与滚动跟随](tui/global-display-cell-follow-geometry.md) | 2026-07-26 |
| 滚动历史后复制错行，问题发生在屏幕坐标、视口偏移还是文本提取？ | [G30 终端选区与视口](tui/selection-viewport-geometry.md) | 2026-07-26 |
| 如何把计划里的逻辑工作项与实际执行实例放在同一视图中？ | [G33 任务与待办浏览器](tui/task-todo-explorer.md) | 2026-07-27 起 |
| 不同运行时如何处理子任务的启动、完成通知和主会话恢复？ | [终端中的子 Agent](tui/subagent-runtime.md) | 2026-07-10 起 |
| 同样用 Go 构建终端界面时，布局和渲染可以在哪些位置分开？ | [Crush 的终端渲染架构](tui/crush-rendering.md) | 2026-07-10 起 |

## Plan 和工作树研究使用的版本

2026-07-18 的 [Plan 模式](clients/plan-mode-lifecycle.md)和[工作树](engine/worktree-lifecycle.md)对照使用同一批本地源码。以下提交只标识这两项研究的取样范围。

| 仓库 | 当时的提交 |
|---|---|
| YHC | [`0624`](https://github.com/abietic/yhc/commit/e66553dd29098d5df0af3ef7a3d1ed40c5527389) |
| Claude Code Ripe | `4b9d30f79532` |
| Codex | `800715d20165` |
| Crush | `3446255daa02` |
| Grok Build | `b189869b7755` |
| OpenCode | `4a760b574349` |
| Pi | `c6d8371521fc` |

## 原索引与正文不一致时

[原索引](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/reference/README.md)在持久化目标、宿主隔离和 DeepSeek Responses 三处列出的版本或日期与正文不一致。对应页保留了差异。复现时先确认原文列出的源码和适配器版本，无法确认时标明缺口。

维护已有材料时保留原始结论和观察条件，在补充记录里写清重测了哪些项目和版本。新增对照先核对[参考仓库](../../contributing/reference-sync.md)，再按[项目方向](../../../PROJECT_DIRECTION.md)记录采纳建议。

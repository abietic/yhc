# 对照研究与采纳依据

**Status:** reference-snapshot

**Last verified:** 2026-12-22

> **Ownership:** 按问题查找研究时使用的源码版本、观察结果和适用范围。

对照研究记录的是当时特定版本的表现。先读问题和版本，再读结论与限制。采用哪些行为由[项目方向](../../../PROJECT_DIRECTION.md)约束，当前行为从[架构与源码](../../architecture/README.md)核对。

- 想了解同一轮请求为什么这样组织，先看[运行时对照](runtime/agent-runtime-comparison.md)与[查询内核评估](runtime/query-engine-eino-convergence-audit.md)。
- 要处理文件权限争议，看[路径与缓存](parity/permission-filesystem.md)和[授权合并](parity/permission-coalescing.md)。
- 查终端交互取舍，从[多客户端交互比较](tui/modern-coding-agent-synthesis.md)开始。更新本地材料见[参考仓库同步](../../guides/reference-sync.md)。

[运行时与服务](#运行时与服务) · [早期行为对照](#早期行为对照) · [终端交互](#终端交互) · [如何理解分类](#如何理解分类)

## 运行时与服务

| 对照材料 | 研究时的版本与范围 | 要核实的问题 |
|---|---|---|
| [YHC 如何用真实界面验收代码改动](runtime/computer-use-audit.md) | 2026-11-30, YHC `68702077d63b`, Playwright MCP `v0.0.86` | 浏览器和桌面驱动分别能观察什么？怎样从真实画面确认操作结果？ |
| [Flash、DSH 与 WAL 的评测条件](runtime/dsh-flash-terminal-bench-audit.md) | 2026-10-20; YHC `661650b41d19`, DSH `687f282e8625` / `0.2.1-rc.2`, and official Flash model cards | 比较成绩时，模型、运行框架和任务环境有哪些必须对齐的差异？ |
| [DSH 的终端与桌面入口](runtime/dsh-presentation-profiles.md) | 2026-12-01, DeepSeek Harness `841f76d3c519` | 命令行安装、桌面启动和会话运行分别由哪些进程负责？ |
| [DeepSeek Harness、Pi 与平台架构](runtime/deepseek-harness-pi-platform-audit.md) | 2026-08-24; DeepSeek Harness `b150a551b8d4`, Pi `a69bef789bc9`, Codex `2161ec272a7d`, and YHC `41c4b5ad2a32` | 如何区分 Agent 内核、扩展接口与平台服务各自负责的能力？ |
| [2026-08-24 参考仓库同步记录](runtime/reference-sync-2026-08-24.md) | Non-Claude fast-forward ranges through 2026-08-23 plus DeepSeek Harness `dsh-v0.1.1-rc.2` | 这次更新了哪些非 Claude 参考仓库？比较结论对应哪些版本？ |
| [G20 ACP 富媒体回放](runtime/acp-assistant-replay-audit.md) | 2026-08-01; Eino-Agent `2ce4edf08b6d`, Codex `66bd101fff6f`, OpenCode `411eff73f026`, Claude Code Ripe `4b9d30f79532`, Crush `2af939d8e900`, and pinned ACP v1 SDKs | 加载历史时，怎样显示助手的公开内容，同时避免泄露私有推理？ |
| [ACP 适配器](runtime/acp-adapter-conformance-audit.md) | 2026-07-26; Eino-Agent `303a757fb186`, ACP v1 Latest/v2 Draft, official Codex and Claude adapters, Gemini CLI, OpenCode, Zed, older Rust Codex ACP, and Goose | 怎样把引擎已有的文本流、工具事件与命令列表映射到 ACP，同时保留会话身份？ |
| [编程 Agent 的运行时架构](runtime/agent-runtime-comparison.md) | 2026-07-14; Claude Code Ripe, Codex, Crush, OpenCode, Pi, Eino-Agent | 哪些行为需要兼容，哪些实现细节适合用 Go 和 Eino 的现有能力重建？ |
| [自动权限评审的不同做法](runtime/auto-permission-review-audit.md) | 2026-07-26 audit plus 2026-07-27 P22.1a recheck; Eino-Agent `46547f139b58`/`ddaf0e4d6460`, Claude Code Ripe `4b9d30f79532`, Codex `66bd101fff6f`, OpenCode `411eff73f`, and 2026-07-26 official product documentation | 不同项目说的自动授权分别由规则、模型还是隔离环境决定？ |
| [命令与交互入口](runtime/command-surface-audit.md) | 2026-07-18; pre-P16 Eino-Agent plus Claude Code Ripe, Codex, Crush, OpenCode, Pi, and Grok Build | 哪些命令需要直接展示，哪些能力放在已有流程里更容易发现？ |
| [P16 之后的命令精简](runtime/command-surface-simplification-audit.md) | 2026-07-25; Eino-Agent `47d07aaf0111` plus six refreshed local reference snapshots | 命令已经能正确执行后，注册表中还有哪些重复入口和过时名称？ |
| [持久化 Goal](runtime/durable-goal-lifecycle-audit.md) | 2026-07-29; Eino-Agent `d35e3f367d17`, Codex `66bd101fff6f`, Claude Code Ripe `4b9d30f79532`, OpenCode `411eff73f026`, Grok Build `a5727c596045`, and current official Codex documentation | 目标在多轮之间怎样交接，重启后又依据什么决定是否继续？ |
| [DeepSeek Responses 与 Eino](runtime/deepseek-responses-adapter-audit.md) | 2026-08-24; YHC `2d721fe`, eino-ext Agentic DeepSeek v0.1.0, and current official DeepSeek Responses/vision documentation | 接入 Responses 接口时，哪些请求和流式事件可以复用，哪些需要转换？ |
| [GLM Agentic 与 Eino](runtime/glm-agentic-adapter-audit.md) | 2026-08-30; Eino Ext `16ddf563ec68`, current official GLM-5.3-Flash/OpenAPI/Files documentation, and YHC provider boundaries | 已有 GLM 适配器能否保留 Agentic 路径需要的内容和事件？ |
| [文件状态检查点恢复](runtime/file-state-checkpoint-recovery-audit.md) | 2026-07-31; Eino-Agent `902cbd444e5a`, Claude Code Ripe `4b9d30f79532`, and Codex `66bd101fff6f` | G1 最初假设的失败路径在源码里是否可达？实际需要保护哪一次写入？ |
| [从无头进程继续目标](runtime/headless-goal-execution-audit.md) | 2026-07-29; Eino-Agent `ee49540ff719`, Codex `66bd101fff6f`, Claude Code Ripe `4b9d30f79532`, OpenCode `411eff73f026`, and Crush `2af939d8e900` | 继续已保存的目标需要哪些独立的停止条件，普通单次请求应保留哪些行为？ |
| [P42 宿主执行隔离](runtime/host-execution-containment-audit.md) | 2026-08-02 baseline plus 2026-08-26 Linux refresh; Eino-Agent `82c325951c6c`, current Codex bubblewrap source, Linux Landlock documentation, and bubblewrap | 各平台怎样限制已获准命令的读写、网络和子进程，隔离不可用时会怎样？ |
| [G31 模型路由与切换](runtime/model-portfolio-routing-audit.md) | 2026-07-27 baseline plus P29.3/P29.4 addenda through Eino-Agent `acb3cc99e5ec`; Claude Code Ripe `4b9d30f79532`, Codex `66bd101fff6f`, Crush `2af939d8e900`, OpenCode `411eff73f026`, and Eino v0.9.12 | 多账号配置、角色选择、模型能力和故障切换之间有哪些依赖？ |
| [G32 多模态输入](runtime/multimodal-input-contract-audit.md) | 2026-07-27 snapshot at Eino-Agent `cfe2bc1a04a9`; P30.0 promotion refresh on 2026-07-29 at `4afa0f17507a` with OpenCode `411eff73f026`, Claude Code Ripe `4b9d30f79532`, Crush `2af939d8e900`, and Codex `66bd101fff6f` | 只传图片路径会在哪些入口丢失内容、顺序或访问权限？ |
| [MCP 工具与连接代次](runtime/mcp-live-tool-generation-audit.md) | 2026-07-31; Eino-Agent `636dde0a5ef5`, Claude Code Ripe `4b9d30f79532`, OpenCode `411eff73f026`, and Crush `2af939d8e900` | 断线、重连或刷新工具列表后，旧请求还能安全地交给同名工具吗？ |
| [P11–P12 模块关键度与精简实验](runtime/module-criticality-and-slimming.md) | 2026-07-14; P11 audit and P12 disconnected TUI removal | 哪些模块适合先做小范围精简？实验用什么结果决定保留或回退？ |
| [P12–P21 Eino 采纳情况](runtime/p12-p21-eino-adoption-review.md) | 2026-07-26; Eino-Agent master `1dbfc13c2e39`, Eino v0.9.12 and stable v0.9.13 | 哪些生产路径已经使用 Eino，哪些能力仍由项目代码承担？ |
| [P12–P21 Eino 替换条件](runtime/p12-p21-eino-lossless-replacement-design.md) | 2026-07-26; Eino-Agent master `1dbfc13c2e39`, Eino v0.9.12/stable v0.9.13, Eino-ext `c9a5dc923462` | 替换查询循环的某一步之前，必须证明哪些可观察行为保持一致？ |
| [P13 QueryEngine 与 Eino](runtime/query-engine-eino-convergence-audit.md) | 2026-07-17; Eino v0.9.12 and main `a737972f2048` | 查询循环中的哪些步骤可以交给 Eino，哪些状态必须留在会话引擎里？ |
| [Eino 迁移后的查询循环](runtime/query-loop-eino-implementation-review.md) | 2026-07-26; Eino-Agent `1dbfc13c2e39`, Eino v0.9.12 and stable v0.9.13 | 首轮迁移后，生产查询实际经过了哪些 Eino 组件？ |
| [核对既有交付与 Agent 基础能力](runtime/recent-delivery-remediation-audit.md) | 2026-07-26; Eino-Agent `303a757fb186`, Codex `66bd101fff6f`, Claude Code Ripe `4b9d30f79532`, OpenCode `411eff73f026` | 对照源码后，哪些交付说明需要收窄，哪些问题仍值得跟进？ |
| [P10 并发会话与任务跟踪](runtime/trace-session-workflow-convergence-audit.md) | 2026-07-14; P10 implemented | 主对话持续进行时，怎样找到需要用户处理的子任务和完成结果？ |
| [Plan 模式生命周期](runtime/plan-mode-lifecycle-audit.md) | 2026-07-18; Eino-Agent plus six local reference snapshots | 模型可见工具、实际执行限制和用户审批怎样随阶段变化？ |
| [Plan 模式交互与授权](runtime/plan-mode-interaction-permission-audit.md) | 2026-07-24 audit; P20.H0 current-source revalidation on 2026-07-25 | 切换到 Plan 模式后，怎样只允许写入当前方案，并保留用户原有的权限选择？ |
| [插件文件访问](runtime/plugin-file-authority-audit.md) | 2026-07-31; Eino-Agent `e334f06b995b`, Claude Code Ripe `4b9d30f79532`, Codex `66bd101fff6f`, and Crush `2af939d8e900` | 先检查路径再读取和通过 `os.Root` 访问文件，对目录变化的处理有何区别？ |
| [P38 私有推理的来源](runtime/provider-reasoning-origin-audit.md) | 2026-08-02; Eino-Agent `4bd4b692d3a1`, Eino `v0.9.12`, Eino-ext Agentic OpenAI `v0.2.0-beta.1`, Codex `66bd101fff6f`, Claude Code Ripe `4b9d30f79532`, and OpenCode `411eff73f026` | 从历史消息恢复提供方的推理数据时，怎样避免跨账号或跨路由复用？ |
| [隔离工作树的生命周期](runtime/worktree-lifecycle-audit.md) | 2026-07-18; Eino-Agent plus six local reference snapshots | 如何判断工作树属于哪个会话，取消后怎样处理未提交改动和重启恢复？ |

## 早期行为对照

| 对照材料 | 研究时的版本与范围 | 要核实的问题 |
|---|---|---|
| [P8 同步 Agent 记忆快照](parity/agent-memory-snapshot.md) | 2026-07-12; P8 complete | 复制项目记忆时只成功了一部分，还能写入同步完成标记吗？ |
| [P8 读取 PDF](parity/pdf-read.md) | 2026-07-12; P8 complete | 怎样限制要读取的页码和资源消耗，并让调用方分清文件损坏与读取能力缺失？ |
| [P9.2 合并权限请求](parity/permission-coalescing.md) | 2026-07-14; P9.2A-P9.2B complete | 一次持久授权可以覆盖哪些待处理请求，哪些仍须单独确认？ |
| [权限分类器](parity/permission-classifier.md) | 2026-07-12; P7 complete | 参考实现如何分类工具请求？哪些结论只能由当时的验收快照支持？ |
| [文件系统权限](parity/permission-filesystem.md) | 2026-07-12; P7 complete | 路径规则怎样处理别名、符号链接与已经缓存的授权决定？ |
| [P8 团队与私有记忆](parity/team-private-memory.md) | 2026-07-12; P8 closeout evidence | 没有托管后台时，项目共享记忆和个人私有记忆应怎样分开保存？ |

## 终端交互

| 对照材料 | 研究时的版本与范围 | 要核实的问题 |
|---|---|---|
| [Claude Code Ripe 的终端界面](tui/claude-code-ripe.md) | 2026-07-10; `.reference/claude-code-ripe` at `4b9d30f79532` | React 组件和终端渲染层怎样组织对话、输入与状态提示？ |
| [Codex 的终端界面](tui/codex.md) | 2026-07-10; `.reference/codex` at `64bdeed9f7ad` | 怎样划分消息历史、输入区和交互层的职责？ |
| [Crush 的终端交互](tui/crush.md) | 2026-07-10; `.reference/crush` at `d20e29ae7500` | Bubble Tea 客户端如何在对话、弹窗和输入状态之间切换？ |
| [OpenCode 的终端界面](tui/opencode.md) | 2026-07-11; `.reference/opencode` at `9976269ab`; corrected 2026-07-12 | 以工作区为中心的布局怎样安排主对话、导航与辅助信息？ |
| [Pi 的 Agent 内核与终端](tui/pi.md) | 2026-07-16; `.reference/pi` at `c6d8371521fc` | 精简的命令式内核如何把每轮事件交给界面，并安排工具执行？ |
| [Grok Build 的 Agent 内核与终端](tui/grok-build.md) | 2026-07-16; `.reference/grok-build` at `b189869b7755` | 多个会话和异步子 Agent 如何向终端交付状态与结果？ |
| [2026-07-10 终端实现基线](tui/eino-agent-2026-07-10.md) | 2026-07-10; repository snapshot `630750541ea1` | 这次对照开始时，eino-agent 已经支持哪些界面行为？ |
| [编程 Agent 的终端交互对照](tui/modern-coding-agent-synthesis.md) | Research 2026-07-10; decision sync 2026-07-14; direction note 2026-07-16 | 在相同的输入、浏览和状态提示任务下，各客户端做出了哪些不同选择？ |
| [Markdown 表格的布局](tui/markdown-table-display-cell-audit.md) | 2026-07-24 audit; current-source anchors revalidated 2026-07-25 | 不同实现怎样测量组合字符和表格列宽，如何避免渲染后边框错位？ |
| [G8 终端通知](tui/notification-lifecycle-audit.md) | 2026-07-31; Eino-Agent `4506fdbc54e8`, Claude Code Ripe `4b9d30f79532`, OpenCode `411eff73f026`, Codex `66bd101fff6f`, Crush `2af939d8e900`, and Bubble Tea v2.0.8 | 一条通知从引擎送到屏幕后，谁负责触发重绘、计时和清理？ |
| [G11 字符宽度与滚动跟随](tui/global-display-cell-follow-geometry-audit.md) | 2026-07-26; Eino-Agent production source `022ef9b3fb60`, Claude Code Ripe `4b9d30f79532`, Codex `66bd101fff6f`, Crush `2af939d8e900` | 为什么内容测量、最终画面和滚动位置需要使用一致的宽度规则？ |
| [G30 终端选区与视口](tui/selection-viewport-geometry-audit.md) | 2026-07-26; Eino-Agent `2fbbd05251ef`, Claude Code Ripe `4b9d30f79532`, Crush `2af939d8e900`, Codex `66bd101fff6f`, OpenCode `411eff73f026`, Pi `c55ae2faa5d8`, Grok Build `a5727c596045` | 滚动历史后复制错行，问题发生在屏幕坐标、视口偏移还是文本提取？ |
| [G33 任务与待办浏览器](tui/task-todo-explorer-audit.md) | 2026-07-27; Eino-Agent `b4b5cfb21132`, Claude Code Ripe `4b9d30f79532`, Codex `66bd101fff6f`, OpenCode `411eff73f026`, Crush `2af939d8e900`, Grok Build `a5727c596045`, and Pi `c55ae2faa5d8` | 如何把计划里的逻辑工作项与实际执行实例放在同一视图中？ |
| [终端中的子 Agent](tui/subagent-runtime.md) | 2026-07-10; corrected 2026-07-12 | 不同运行时如何处理子任务的启动、完成通知和主会话恢复？ |
| [Crush 的终端渲染架构](tui/crush-rendering.md) | Research 2026-07-10; direction note 2026-07-16 | 同样用 Go 构建终端界面时，布局和渲染可以在哪些位置分开？ |

## 如何理解分类

- Runtime reports compare architecture, capability, and convergence evidence.
- Parity reports compare a specific compatibility behavior; they do not make
  parity the project objective.
- TUI reports are research snapshots; current TUI architecture and contracts live
  in [`../../architecture/tui/`](../../architecture/tui/).
- New comparative reports should end with an explicit `preserve`, `adapt`,
  `combine`, `project-native`, `reject`, or `defer` recommendation.

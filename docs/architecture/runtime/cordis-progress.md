# Cordis 运行时重构进度

**Status:** current
**Last verified:** 2026-12-12

> **Ownership:** 本页说明哪些能力可按配置替换、哪些由会话统一管理、哪些仍由宿主直接编排。配置角色、资源所有者或恢复入口变化时更新。

要判断一个模块能否替换，先看宿主是否按名称选择实现，再查实例由谁创建和释放。例如，替换存储角色时，创建会话、关闭记录器和跨进程恢复需要一起验证。实际配置见[核心模块装配](core-module-composition.md)。

## 整个项目拆到了哪一层？

YHC 有 **12 个可按名称选择的核心角色**。会话内核负责给模块绑定身份、按依赖启动、在失败或关闭时释放资源。两种能力可以落在同一条链路上。例如 `persistence` 选择 JSONL 或 SQLite，会话负责取得和释放记录器，内核决定何时提交恢复。大工具结果与记忆文件各有自己的存储。[角色与默认值](../../../engine/plugins/core_modules.go) · [会话作用域](../../../engine/session_scope.go) · [SQLite 跨入口验收](installed-session-storage.md#哪些入口已经用真实后端验证)

| 能力状态 | 当前范围 | 用户或宿主能做什么 |
|---|---|---|
| 可按配置替换实现或策略 | 查询、上下文准备（含新工具结果的预览顺序、记忆与技能的自动预取）、压缩、工具可见性、权限策略、模型恢复、调度、会话持久化、提示建议、后台活动、TUI、Desktop 渲染 | 运行配置选择角色。存储协议 v1 支持独立安装后端，默认 JSONL。Shell 管理器与子代理执行器等工厂也可随已链接 Go 模块装配。新增 Go 实现需要重新构建宿主。[配置与默认值](#各模块的可配置范围与默认行为) |
| 可装配内容或参数 | 内置工具组、MCP 服务器、命令、Hooks、Skills、工作流、工作台面板、发现目录、记忆保留量 | 包可贡献外部工具或面板。切换 Desktop 渲染器选择随宿主发布的页面，包提供的面板按宿主支持的字段展示。[安装方式](#改一项能力需要重编译吗) |
| 已统一会话生命周期 | Shell 管理器、子代理执行器、AgentRunner、WorkBoard、设置监听、项目 Hooks、Skills、提示命令、MCP 连接、Agent 定义、输入队列、文件读取状态、大工具结果文件 | 根会话创建或借用服务，子代理按契约共享或复制。插件可读取当前会话的 Agent 定义快照。工厂或内容是否可换见上两行。[会话装配](../../../engine/session_scope.go) |
| 已统一会话生命周期 | 记录器、工具结果预览历史、项目审批记录、图检查点句柄 | 会话恢复时切换记录器并重建目标视图。记录器使用配置的后端，审批继承和检查点身份遵循宿主规则。[四种资源的恢复示例](recovery.md#一次恢复怎样处理四种会话资源) |
| 已统一会话生命周期（#362） | Git worktree、长会话记忆存储、普通与暂存恢复的项目资源发布 | fork 保留源 Agent 的 worktree。暂存提交遇到插件启动失败，重试复用已发布的目标记忆句柄和已写的 Goal 检查点。[跨项目时序](recovery.md#从项目-a-切到-b子代理和记忆何时使用-b) · [提交重试回归](../../../engine/session_rebind_test.go) |
| 已统一会话生命周期 | 用量视图、状态机、活动跟踪器、权限拒绝记录 | 冷启动与恢复从同一份用量摘要取值。每个引擎有独立的运行状态和拒绝计数。放弃暂存或关闭子代理只释放其所属资源。[用量视图](../../../engine/context_usage.go) · [运行状态绑定](../../../engine/session_run_state.go) |
| 内核直接编排，应保留 | 最终授权、图身份与中断协议、任务与输入交接、预算结算、恢复提交顺序、界面宿主 | 更换策略后，拒绝的工具仍不能执行，重试仍须识别已提交的步骤。[内核契约](#哪些规则应该保留在内核) |

## 插件怎样管理自己的资源？

| 交付项 | 已验证的行为 |
|---|---|
| P1 · 项目依赖 | 监听器切到 B 失败，依赖方等待，独立插件继续启动。重试后下游取得 B 的快照，已就绪的资源只创建一次。[示例和依赖图](core-module-composition.md#上游项目资源失败时谁需要重试) |
| P2 · 原生 Hook | 20 类原生回调可独立订阅与撤销。一次分发使用有序快照，撤销从后续分发生效。[插件示例与时序图](../capabilities/hooks.md#怎样撤销一个原生-hook) |
| P3 · 命令、工具与监听 | 已链接插件可以按配置启用。会话启动失败或关闭时逆序撤销命令及别名、工具批次和监听。子代理只借用父工具，独立释放自己的命令和监听。[配置、代码和架构图](core-module-composition.md#怎样让命令工具和监听随插件一起释放) |

## 插件回合、子代理继承与项目恢复

| 边界 | 当前能力与验收 |
|---|---|
| 回合 Hook 订阅 | Go 插件随项目取得开始或结束订阅。撤销一个模块后，其余模块继续接收真实提交的回合。普通恢复会切换订阅，暂存放弃不会登记目标监听。[插件示例与时序图](../capabilities/hooks.md#插件怎样只撤销自己的回合监听) |
| 子代理依赖继承 | 根会话绑定执行器，每次子代理启动时取得生效的项目视图。审批、Runner 和任务服务按归属借用，文件读取状态独立复制。子代理关闭后父会话仍可创建任务。[依赖归属与时序](tasks-and-agents.md#子代理怎样继承会话依赖) |
| 恢复时的项目视图 | 普通恢复和暂存恢复共用目标 Agent 定义与命令候选的准备流程。技能在身份绑定后于锁外加载。活动 A 与暂存 B 可以同时读取各自的视图，放弃或提交重试保持各自归属。[A → B 恢复示例](recovery.md#agent命令和-skills-的目标项目视图) |

## 项目绑定、自动预取和权限记录交付到哪一层？

| 交付项 | 能力边界 | 可观察的例子 |
|---|---|---|
| **P1 · 插件项目绑定** | 已链接模块可用 `OnSessionProject` 登记取得与释放函数。目标身份和项目资源由内核发布。[插件示例与架构图](core-module-composition.md#插件怎样跟随会话切换项目) | A → B 先释放 A，再取得 B。暂存放弃不绑定 B。再次提交时补齐失败的绑定及等待的下游。[跨项目回归](../../../engine/session_project_plugin_test.go) |
| **P2 · 可配置的自动预取** | `context` 可独立控制记忆和技能预取。默认两者均启用。[可安装的配置示例](prefetch.md#只关闭自动技能预取) | 只禁用自动技能预取时，工具回合后的模型请求仍有记忆，显式 `Skill` 仍能读取技能。媒体恢复与图中断恢复遵循同一项选择。[运行时回归](../../../engine/prefetch_policy_test.go) |
| **P3 · 内部会话拒绝记录** | `sessionDenials` 集中管理本轮拒绝明细与跨轮累计计数，沿用宿主原有授权与退回人工询问的规则。[计数示例](../capabilities/permissions.md#权限拒绝记录属于哪个会话) | 活动 A 的累计值在暂存 B 后放弃或重试时保留，已提交的 B 从零开始。关闭子引擎后父引擎保留自己的计数。[绑定回归](../../../engine/session_denials_test.go) |

## 工具预览、用量和运行状态如何切换？

| 交付项 | 例子 | 可观察的结果 |
|---|---|---|
| **P1 · 可选预览策略** | 同组新工具结果超限时，默认先缩短最大的结果。选择 `yhc.preview-oldest-first` 后先缩短靠前的结果。 | 恢复 B 时，已保存的预览逐字进入模型请求。旧记录没有预览历史时，新策略可以参与选择。[配置与 Go 接口示例](compaction.md#怎样选择新工具结果的预览顺序) · [模型输入与存储回归](../../../engine/session_preview_policy_test.go) |
| **P2 · 用量视图绑定** | 活动会话 A 的输入用量为 2。暂存宿主回放 B，B 的供应商报告输入用量为 0。 | A 仍显示 2。暂存宿主可以显示 B 的已知零值，提交后继续使用同一份摘要。缺少用量记录的会话显示未知。[跨项目与暂存回归](../../../engine/session_views_binding_test.go) |
| **P3 · 运行状态绑定** | 在 A 执行 `/resume B`，或关闭活动子代理。 | 命令在 A 开始，就在 A 的状态机上收尾。B 从空闲态开始。关闭子代理或放弃暂存会释放其跟踪器和计时器，父会话仍可保持活动。[回合绑定](../../../engine/session_run_state.go) · [关闭回归](../../../engine/session/activity_test.go) |

```mermaid
flowchart LR
    accTitle: 恢复 B 时的会话状态归属
    accDescr: B 的记录提供保存的预览和用量。普通恢复在身份切换处绑定，暂存宿主先展示私有视图，提交沿用，放弃则释放自己的活动跟踪器。各引擎单独拥有状态机和计时器。
    B["B 的会话记录"] --> P["已保存预览 → 模型请求"]
    B --> U["B 的用量摘要"]
    U --> O["普通恢复：随 B 身份绑定"]
    U --> S["暂存宿主：可读 B 的用量"]
    S -->|提交| C["沿用 B 的视图与运行状态"]
    S -->|放弃| D["释放暂存宿主的跟踪器"]
    A["A 的进行中回合"] --> F["在 A 的状态机上收尾"]
```

## P1 到 P4 已经交付了什么？

| 会话边界 | 可复现的例子 | 代码与回归 |
|---|---|---|
| **P1 · 记录器** | 从 A 恢复 B，B 的读取报错。释放新取得的 B 一次，A 仍可续写。在活动 A 上改名只刷新借用的记录器。 | [会话记录器](../../../engine/session_recorder.go) · [取得、借用和暂存测试](../../../engine/session_recorder_binding_test.go) · [查看、回放与 fork 回滚](../../../engine/session/storage_test.go) |
| **P2 · 工具结果预览** | A、B 各有调用 `target-tool`。恢复 B 后取 B 已保存的预览；旧记录没有预览时沿用当前预算策略。只有重置边界写成功才清空预览历史。 | [预览绑定](../../../engine/session_preview_history.go) · [恢复与清空测试](../../../engine/command_executor_test.go) |
| **P3 · 项目审批记录** | A 和子代理共享会话级授权。暂存恢复到 B 时仍保留 A 的授权；提交后加载 B 的项目持久授权，调用方注入的对象继续可用。 | [审批绑定](../../../engine/session_approval_binding.go) · [跨项目测试](../../../engine/session_approval_binding_test.go) |
| **P4 · 图检查点句柄** | 引擎从所选记录器定位检查点，直接查询缺少句柄时使用内存。同一会话身份产生相同的检查点 ID，恢复仍须通过图身份校验。 | [句柄选择](../../../engine/graph_hitl.go) · [中断恢复与只执行一次测试](../../../engine/graph_hitl_test.go) |

## 哪些规则应该保留在内核？

| 内核契约 | 插件可参与的部分 | 宿主必须保证的结果 |
|---|---|---|
| 模块依赖与资源释放 | 声明依赖，通过会话服务取得对象，在作用域登记清理动作 | 启动前校验依赖，启动失败时撤销已取得的资源。正常关闭时先停产生活动的服务，再写最终检查点，最后释放剩余资源。[模块作用域](../../../engine/plugins/scope.go) · [关闭顺序](../../../engine/session_scope.go) |
| 图执行与工具授权 | 选择遍历、缩小模型工具清单、增加权限否决 | 所有入口遵守原生校验、审批与执行顺序，已拒绝的操作不会因更换模块获准。[查询内核](query-engine.md) |
| 会话身份、检查点与恢复提交 | 选择会话存储后端，准备目标资源 | 核对会话、线程、Agent 与图阶段。普通执行会话先复核 WorkBoard 并提交输入恢复，再发布新身份。暂存持久提交开始后，只能重试或关闭。[恢复顺序](recovery.md#从项目-a-恢复到-b哪些资源会切换) |
| 执行控制、预算与终态 | 配置重试候选、队列优先级、并发和预留名额 | 领取、去重、取消、Goal 用量结算和终态由宿主执行。[调度边界](scheduling-policies.md) · [执行契约](query-engine.md) |
| 事件与界面宿主 | 选择终端驱动、Desktop 已打包页面和只读面板 | TUI 负责恢复终端，Electron 持有窗口、IPC 和后端进程。ACP 与配对 Web 沿用宿主的事件和连接协议。独立 `serve mcp` 直接导出工具，不创建会话引擎。[入口与传输](../platform/entrypoints-and-transports.md) |

## 各模块的可配置范围与默认行为

| 配置角色 | 能换什么 | 默认行为 |
|---|---|---|
| `query` | 替换调用宿主图编译器的遍历实现 | `yhc.project-graph` |
| `context`、`compaction` | 模型可见历史的准备、可选预取，以及自动、手动和溢出时的压缩策略 | `yhc.context`、`yhc.compaction` |
| `toolVisibility`、`permission` | 分别收窄工具清单、在原生裁决前否决调用 | `yhc.tool-visibility`、`yhc.permission` |
| `modelRecovery`、`scheduling` | 筛选同路重试与换路候选，调整可选后台活动、同优先级输入顺序和子代理准入 | 原有恢复候选；同优先级 FIFO，4 个 Agent 名额、预留 0 |
| `persistence` | 后端统一承接写入、查看、导出、回放、恢复、fork；可安装 SQLite | `yhc.jsonl` |
| `promptSuggestions`、`background` | 选择已链接的建议与后台服务工厂，每个会话独立创建 | `yhc.model-suggestions`、`yhc.session-memory` |
| `tui`、`desktopRenderer` | 选择 Bubble Tea 或 plain、完整工作台或会话页；已链接模块可包装 Bubble Tea 模型 | `yhc.bubble-tea`、`yhc.workbench` |

核心角色以外，宿主还允许以下几种配置。

| 能力 | 可配置的部分 | 宿主保留的部分 |
|---|---|---|
| Shell 管理器、子代理执行器 | 已链接 Go 模块提供新实例的构造工厂 | 为实例绑定执行身份、权限、任务服务，按所有权释放。[构造示例](core-module-composition.md) |
| 工具、MCP、命令、Hooks、Skills 与工作流 | 11 组内置工具按组开关；包可贡献命令、Hooks、技能或 MCP 工具。可信 Go 模块可配置工具、命令、Hooks、Skills 和模型运行时工厂 | 工具所有者与同名冲突规则，模型可见清单，MCP 连接的借用与释放。[工具分组](tool-groups.md) · [宿主工厂](../../../engine/plugins/runtime_profile.go) |
| 项目提示命令、Agent 定义、记忆 | 已链接模块选择发现目录或记忆条数，默认共享 500 条、每会话 100 条 | 原生 Agent 解析及覆盖顺序、记忆文件格式与淘汰顺序。[项目定义](tasks-and-agents.md#项目切换后-reviewer-使用哪份定义) · [记忆策略](core-module-composition.md#配置会话记忆的保留量) |
| Desktop / 配对 Web 检查器 | 排序或隐藏内置标签，包可追加只读面板 | 宿主提供可展示的数据和渲染，默认展示 Activity、Tasks、Changes。[面板示例](core-module-composition.md#给工作台增加会话面板) |

## 哪些会话资源已经拆开？

| 会话资源 | 已统一的生命周期 | 对外可用范围 |
|---|---|---|
| AgentRunner、WorkBoard | 根会话管理 runner 和任务权威，子代理借用；恢复时重检目标任务绑定。共享 runner 按所属根绑定执行器及删除准入 | 嵌入方可注入 runner，任务交接与结算由宿主负责。[绑定示例](core-module-composition.md#两个会话能共用一个-agentrunner-吗) |
| 设置监听、项目 Shell Hooks、Skills、提示命令 | 切换项目时更新监听与项目资源。Hooks 冻结目标配置，暂存提交后安装；Skills 在暂存回放前绑定目标视图 | 工厂、加载内容或目录可选，各自的切换时机由会话管理。[Hooks 时序](../capabilities/hooks.md#which-project-supplies-shell-hooks-after-restore) · [Skills 示例](../capabilities/skills.md#跨项目恢复时技能属于谁) |
| MCP 连接、Agent 定义查询 | 根会话管理连接，子代理按归属借用。已链接插件通过 `engine.agent-definitions` 查询当前会话，取得独立只读快照 | MCP 服务可配置；Agent 查询接口提供当前视图，修改和生效由宿主管理。[连接归属](../capabilities/mcp.md#恢复会话时谁持有连接) · [只读查询](tasks-and-agents.md#会话插件怎样读取-agent-目录) |
| 输入队列、文件读取状态、大工具结果文件 | 从目标记录器绑定队列、投递凭据和媒体目录；文件读取历史从快照重建，子代理复制当前缓存；大结果按会话延迟落盘 | 调度策略可选，队列账本、读取缓存和本地 `tool_results` 使用内置实现。[输入与文件恢复](recovery.md#从项目-a-恢复到-b哪些资源会切换) · [结果文件](../state/large-tool-results.md#会话绑定与恢复) |
| 恢复时发布资源 | `preparedSessionRebind` 持有输入、记忆发布动作、目标 Hooks 和 MCP 状态，普通与暂存恢复共用项目资源发布入口。WorkBoard 复核、Goal 检查点和提交顺序由内核控制 | 当前用于宿主内部。插件作用域另有依赖启动、失败回滚与释放契约。[资源发布](../../../engine/session_rebind.go) · [暂存提交](../../../engine/restore_staging.go) · [作用域](../../../engine/plugins/scope.go) |

## 改一项能力，需要重编译吗？

| 我想做什么 | 交付方式 | 何时生效 |
|---|---|---|
| 调整重试、压缩、工具可见性或 Agent 并发 | 选择内置模块，或用 `plugin.json` 组合宿主支持的策略。[配置示例](core-module-composition.md) | 新宿主读取配置 |
| 提供自己的存储代码，或接入外部工具 | 安装实现存储协议 v1 的 Python 包，或声明一个 MCP 工具服务。[SQLite 示例](installed-session-storage.md) · [MCP 示例](../../guides/extensions-mcp-skills-plugins.md#install-a-package-that-contributes-an-mcp-tool) | 新宿主使用所选存储或连接所配置的工具服务 |
| 改终端界面、桌面页面或面板 | 包可选择已有终端驱动和随宿主发布的桌面页面，也可声明只读面板。[界面示例](core-module-composition.md#切换终端和桌面界面) | 驱动和页面在启动时选择，面板布局支持运行中刷新 |
| 编写新的 Go 策略或包装 Bubble Tea 模型 | 实现 `RuntimeModule` 并链接进宿主，再按名称选择。[模块契约](../../../engine/plugins/core_modules.go) | 构建包含该模块的宿主后可选 |

例如，让新会话在模型首次失败后停止可选重试，可以选 `yhc.fail-fast`。要让记录写入 SQLite，安装包提供的是实际执行事务的程序。两者都通过配置选择，代码的发布方式不同。[策略清单解析](../../../engine/plugins/package_core.go) · [存储进程](../../../engine/plugins/storage_process.go)

```mermaid
flowchart TD
    accTitle: 配置、模块与引擎分别做什么
    accDescr: 宿主根据配置、内置模块和安装包装配运行配置。引擎消费选定的实现，按依赖启动会话模块，负责审批、恢复和持久提交顺序。
    C["配置、内置模块与安装包"] --> P["RuntimeProfile"]
    P --> F["选定角色与工厂"]
    F --> E["QueryEngine"]
    E --> L["会话内核服务图"]
    L --> S["扩展作用域：按依赖启动和释放"]
    P -->|"SessionModules"| S
    E --> K["审批、身份核对和持久提交顺序"]
```

## 可见性示例

```sh
yhc plugins select toolVisibility yhc.no-mcp-tools
yhc plugins validate --output-format json
```

此配置会从模型 schema 和会话内 `ToolSearch` 的结果中移除 `mcp__` 工具。工具仍在运行时注册表中，已有执行许可、恢复和独立 MCP 服务契约保持自己的行为。

包可以声明精确的工具名。

```json
{
  "name": "review",
  "coreProviders": {
    "hideTools": ["Bash", "mcp__browser__navigate"]
  }
}
```

## 工具装配已完成

工具的执行器有两种来源。链接进二进制的 Go 模块在 `RuntimeModule.Tools`
返回 `ToolImpl`，模块名就是该批工具的稳定所有者。普通 `plugin.json` 不承载
Go 函数，使用 `mcpServers` 连接外部工具服务器。`RuntimeProfile.NewToolRegistry`
统一安装内置工具，再原子发布已启用 Go 模块的贡献。每个新宿主获得一份独立 registry。

```mermaid
sequenceDiagram
    accTitle: 统一工具贡献的装配与释放
    accDescr: 内置工具先安装。Go 模块和 MCP 连接分别按所有者批量发布，子代理借用同一份会话 registry。
    participant P as RuntimeProfile
    participant R as Tool registry
    participant G as Go module
    participant M as Package MCP server
    participant E as QueryEngine
    participant C as Child Agent
    P->>R: install built-in baseline
    P->>G: selected module Tools()
    G->>R: publish owner batch
    P->>M: connect enabled mcpServers
    M->>R: publish connection generation
    R->>E: one dispatch inventory
    E->>C: share registry and MCP manager
    M-->>R: disconnect removes only its generation
```

| 场景 | 结果 |
|---|---|
| 两个 Go 模块都声明别名 `Lookup` | 整批装配失败，原注册表保持原状。链接模块声明效果，宿主写入来源与所有者。 |
| 包服务 `ref` 提供 `lookup` | 宿主生成限定名，MCP 连接持有本代工具。刷新冲突或断开只撤销该连接的工具。 |
| 子代理运行中 MCP 工具变化 | 下一轮按启动时的角色、调用方范围及现行权限重新投影。子代理退出时保留父连接。 |
| CLI 卸载包 | 后续宿主不再连接。已启动会话的连接随自身生命周期释放。独立 MCP 服务仍按固定允许列表导出。 |

[生成示例包](../../../examples/plugins/catalog/prepare.mjs)后，`catalog-ref` 连接发布的工具名是 `mcp__catalog-ref__lookup`。[安装与调用示例](../../guides/extensions-mcp-skills-plugins.md#install-a-package-that-contributes-an-mcp-tool)

## 模型恢复与后台调度示例

| 已交付 | 配置示例 | 可观察结果 |
|---|---|---|
| 模型恢复 | `package.lean-session.modelRecovery` | 首次过载即结束。换回默认后，原有同路重试及合格备用路由可以继续。 |
| 后台调度 | `package.lean-session.scheduling` | 最多一个 Agent 运行，禁用后台记忆整理及新唤醒。其他选中的后台作业仍受会话关闭与原有阈值约束。 |

选择与还原命令见[核心角色与示例](core-module-composition.md)。[跨进程回归](../../../scripts/e2e/core_modules_test.go)通过模拟上游核对实际调用次数和工具结果。

## 终端与 Desktop 界面选择

| 状态 | 用户可以做什么 | 生效边界 |
|---|---|---|
| 已交付 | 安装一个包，让 `yhc` 和 `yhc resume` 使用 plain，让 Desktop 浏览保存的会话 | 新终端进程、下次启动的 Desktop。显式 `--plain`、headless 和浏览器工作台保留各自入口。 |
| 已交付 | 链接 Go 模块，为标准 Bubble Tea 会话提供自定义模型 | CLI 持有引擎、通知、输出与退出流程。Desktop 只装载宿主随包发布的页面。 |

[安装、还原与装配图](core-module-composition.md#切换终端和桌面界面) · [DSH 参考快照](../../migration/reference/runtime/dsh-presentation-profiles.md)

## 工作台面板与热更新

| 状态 | 范围 | 当前行为 |
|---|---|---|
| 已交付 | Desktop 完整工作台、配对后的 Web 工作台 | 安装示例后，检查器出现 Session facts。切换会话即更新字段，禁用或卸载后，已打开的工作台移除该包的贡献。 |
| 宿主持有 | 执行权限、会话恢复、内置任务和变更视图 | 插件声明面板名称与展示字段，宿主提供数据、键盘导航和渲染。 |
| 已交付 | 面板配置热更新 | 配置或清单损坏时保留最近一次有效结果，修复后继续刷新。 |
| 已交付 | 内置标签选择与顺序 | 一次读取内置标签和插件面板。隐藏选中的标签时，焦点可以移至首个可见标签，编辑区的草稿和正在执行的回合继续保留。 |

```json
{"plugin_profile":{"version":1,"nativePanels":["changes","activity"]}}
```

`nativePanels` 的可选值是 `activity`、`tasks`、`changes`；省略时为默认三项，`[]` 可隐藏全部。插件标签总在可见原生标签之后，隐藏任务标签不会参与任务刷新或键盘导航。[完整示例与图](core-module-composition.md)

[安装示例与生命周期图](core-module-composition.md#给工作台增加会话面板)

## 内置工具分组

`yhc plugins disable yhc.tools.web` 会让新会话的工具目录和 ToolSearch 同时移除 WebFetch、WebSearch。重新启用该组后恢复。各组工具及注册、展示、执行之间的关系见[工具分组图与示例](tool-groups.md)。

## 输入调度与 Agent 准入

同优先级的输入可以选择用户优先，根会话可以为子代理续跑预留并发名额。[可安装的策略示例、顺序图与默认值](scheduling-policies.md)

## 本阶段验收到哪里？

| 已完成 | 验收场景 |
|---|---|
| Shell 绑定与释放 | 根与真实子代理分别创建管理器，借用优先，目标构造被拒时保留源身份，修复后可重试。[生命周期测试](../../../engine/session_shell_module_test.go) |
| MCP 会话连接 | 同名工具切换所有者；并发准备只连接一次；提交失败后重试复用准备代际；子代理退出时父工具可用。[真实进程测试](../../../engine/mcp_image_result_test.go) |
| Skills 跨项目恢复 | A 与 B 有不同的技能。验证暂存回放、普通恢复、空目录和禁用 workspace 工具组。[会话测试](../../../engine/skill_wiring_test.go) |
| 提示建议与后台服务 | 独立实例、失败回滚、暂存恢复和关闭检查点。[活动测试](../../../engine/session_activity_providers_test.go) |
| 子代理执行器创建与继承 | 两个根会话各自启动真实子代理；子代理退出后父任务仍可写，工厂失败时共享资源保持未绑定。[工厂测试](../../../engine/session_subagent_factory_test.go) |
| 大工具结果落盘 | 启动和恢复统一按记录目录与会话 ID 创建句柄，每回合取得自己的实例。真实子代理的大结果写入子目录，暂存放弃保持目录未创建。[路径示例与架构图](../state/large-tool-results.md#会话绑定与恢复) |
| WorkBoard 启动与恢复绑定 | 暂存后标记损坏，首次提交失败；修复后插件拒绝一次，再重试，根与子代理继续使用同一任务权威。普通恢复续写只进入目标会话。[恢复测试](../../../engine/session_workboard_binding_test.go) |

存储协议 v1 的后端实现可单独运行[作者自测](installed-session-storage.md#作者怎样检查自己的后端)和[历史读取基准](installed-session-storage.md#大历史的追加列表与分页成本)。

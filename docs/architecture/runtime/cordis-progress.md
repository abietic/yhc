# Cordis 运行时重构进度

**Status:** current
**Last verified:** 2026-12-04

> **Ownership:** 读者据此判断一项能力能否由配置选择实现。源码的 `RuntimeProfile`、`RuntimeFactories`、`QueryEngine` 或会话作用域的职责变化时更新本页。

Cordis 的采用方式是让宿主声明依赖、按配置选择受信实现，并让会话在单一生命周期内取得服务。YHC 保留 Go/Eino 的执行内核。插件包可声明策略配方，也可为会话存储提供独立运行的 Python 后端。原生 Go 模块在构建宿主时链接。

## 整个项目拆到了哪一层？

| 层次 | 已经拆开 | 仍由谁负责 |
|---|---|---|
| 配置与工厂 | `RuntimeProfile` 按名称选择 12 个核心角色；宿主通过 `RuntimeFactories` 创建工具、命令、Hooks、Skills 和模型等依赖。 | 配置项的语义和允许的接口由宿主定义。[角色选择](../../../engine/plugins/core_modules.go) · [工厂与模块](../../../engine/plugins/runtime_profile.go) |
| 会话生命周期 | 模块声明依赖，作用域检查依赖并排序启动。启动失败会回滚，已注册的资源随作用域释放。 | `startSessionRuntime` 仍逐项声明内核服务及其顺序。正常退出时，引擎先停止产生新事件的服务，再做最后一次检查点。[会话装配](../../../engine/session_scope.go) · [生命周期测试](../../../engine/session_scope_test.go) |
| 功能实现 | 工具可由模块贡献；存储可独立安装。同一个会话能从 CLI 写入、从工作台恢复、再由配对的 Web 客户端续写。[跨入口验收](installed-session-storage.md#哪些入口已经用真实后端验证) | 提示建议和后台工作器按会话创建并由作用域释放。引擎提供准入与恢复身份，子代理构造工厂按宿主配置启用，WorkBoard 绑定模块向子代理提供当前任务服务，恢复入口使用同一个模块。[活动模块](../../../engine/plugins/session_activities.go) · [装配入口](../../../engine/session_scope.go) |
| 固定内核 | 策略可调整工具可见性、否决某次调用、限制恢复或调度。 | 宿主负责审批与执行顺序、会话身份和检查点、取消及终态。这些约束对所有模块生效。[执行契约](query-engine.md) |

因此，12 个可选角色可以衡量配置覆盖；判断某个功能是否解耦，还要看谁创建它、谁持有它，以及关闭或恢复会话时谁释放它。

## 哪些会话资源已经拆开？

| 拆分项 | 当前行为 | 验证场景 |
|---|---|---|
| 已完成 · Shell 管理器 | 根会话和子代理按同一配置分别创建实例。普通恢复与暂存恢复通过同一绑定模块准备、发布与回收。 | 检查子代理退出后父 Shell 仍可用，以及注入的管理器由调用方关闭。[示例与时序图](core-module-composition.md#谁拥有会话的-shell) |
| 已完成 · 项目提示命令 | 默认随目标目录切换，已链接模块可替换自动发现目录。显式目录和内置工作流设置传给子代理。 | 普通恢复、暂存回放、目标包损坏后的重载均已覆盖。[示例与时序图](../capabilities/plugins.md#which-project-supplies-prompt-commands-after-restore) |
| 已完成 · AgentRunner | 会话统一创建或借用 runner。共享 runner 绑定记录器与执行器准入，每个根持有各自的任务删除门。 | 不同后端拒绝借用。验证删除一个根后另一根的任务写入、Agent 启动与续跑，以及无模型根不会占用执行器。[示例与装配图](core-module-composition.md#两个会话能共用一个-agentrunner-吗) |
| 已完成 · 项目设置监听 | 会话绑定观察当前权限目录。恢复先发布目标绑定、排空旧回调，再应用目标规则；关闭后拒绝重新订阅。 | 默认每五秒轮询。暂存恢复仅在提交后订阅。[场景与时序图](core-module-composition.md#谁观察项目权限设置) |
| 已完成 · 记忆保留策略 | 已链接模块可以分别选择共享记忆和每会话记忆的条数。原生存储负责现有目录、文件锁和淘汰顺序。 | 验证默认 500／100 条、配置切换、普通与暂存恢复、显式嵌入参数和子代理。[示例与装配图](core-module-composition.md#配置会话记忆的保留量) |
| 已完成 · 项目 Agent 定义 | 启动、跨项目恢复和手动刷新共用会话目录；执行器、模型工具说明和编辑器取用同一版定义。 | A、B 项目同名角色、共享工具表、迟到的重载与已准入的执行均有回归。[示例与图](tasks-and-agents.md#项目切换后-reviewer-使用哪份定义) |
| 已完成 · 项目 Shell Hooks | 根与子代理用同一加载规则，各持自己的执行器。恢复先读取目标配置，提交时整体替换。 | 目标为空会清除旧项目 Hooks；损坏目标或放弃暂存会保留旧配置。[示例与时序图](../capabilities/hooks.md#which-project-supplies-shell-hooks-after-restore) |
| 已完成 · 会话输入 | 根与子会话用同一入口，从目标记录器绑定队列、投递凭据和媒体目录。 | 跨项目后图片及队列落在目标记录旁；暂存放弃保留原始队列。[示例与图](recovery.md#从项目-a-恢复到-b哪些资源会切换) |
| 已完成 · 文件读取状态 | 启动时合并注入缓存和历史快照。恢复从目标快照重建，执行器为每个子代理复制当前缓存。 | A、B 的同名文件互不串用；成功执行 `/clear` 后，新子代理只继承清空后的状态。[实现与子代理测试](../../../engine/session_file_state_test.go) |
| 已完成 · 恢复发布 | 输入队列和项目 Hooks 共用内部发布约定。宿主控制持久写入、会话身份发布和 Hooks 生效的顺序。 | 目标 Hooks 损坏会保留当前会话和目标队列；暂存提交中途失败后只允许重试或关闭。[示例与图](recovery.md#从项目-a-恢复到-b哪些资源会切换) |

项目 Agent 定义已接入会话作用域。可配置的发现目录、编译进宿主的工厂、独立安装的后端分别列在下表。图执行、审批顺序、取消和恢复提交时机继续由宿主负责。

输入、文件状态和恢复发布属于宿主内部的会话绑定。当前仍有 12 个可按配置选择的核心角色。WorkBoard 的任务权威交接、MCP 的连接转移和 Goal 检查点各有独立的提交条件，恢复入口继续显式编排它们。[恢复提交入口](../../../engine/restore_staging.go)

## 改一项能力，需要重编译吗？

| 我想做什么 | 交付方式 | 何时生效 |
|---|---|---|
| 调整重试、压缩、工具可见性或 Agent 并发 | 选择内置模块，或用 `plugin.json` 组合宿主支持的策略。[配置示例](core-module-composition.md) | 新宿主读取配置 |
| 提供自己的存储代码，或接入外部工具 | 安装实现存储协议 v1 的 Python 包，或声明一个 MCP 工具服务。[SQLite 示例](installed-session-storage.md) · [MCP 示例](../../guides/extensions-mcp-skills-plugins.md#install-a-package-that-contributes-an-mcp-tool) | 新宿主使用所选存储或连接所配置的工具服务 |
| 改终端界面、桌面页面或面板 | 包可选择已有终端驱动和随宿主发布的桌面页面，也可声明只读面板。[界面示例](core-module-composition.md#切换终端和桌面界面) | 驱动和页面在启动时选择，面板布局支持运行中刷新 |
| 编写新的 Go 策略或包装 Bubble Tea 模型 | 实现 `RuntimeModule` 并链接进宿主，再按名称选择。[模块契约](../../../engine/plugins/core_modules.go) | 构建包含该模块的宿主后可选 |

例如，让新会话在模型首次失败后停止可选重试，可以选 `yhc.fail-fast`。要让记录写入 SQLite，安装包提供的是实际执行事务的程序。两者都通过配置选择，代码的发布方式不同。[策略清单解析](../../../engine/plugins/package_core.go) · [存储进程](../../../engine/plugins/storage_process.go)

## 各模块的可配置范围与默认行为

| 状态 | 模块 | 当前装配方式 | 默认行为 |
|---|---|---|---|
| 可替换 | `query` | `core.query` 选择 traversal provider | `yhc.project-graph` |
| 可替换 | `toolVisibility` | `core.toolVisibility` 只缩小模型 schema | `yhc.tool-visibility` |
| 可替换 | `permission` | `core.permission` 在原有裁决之前增加可信 veto | `yhc.permission` |
| 可安装替换 | `persistence` | 同一宿主可选择已安装的 SQLite 进程插件，写入、查看、导出、回放、恢复和 fork 共用后端。[安装示例与架构图](installed-session-storage.md) | `yhc.jsonl`，原有会话目录 |
| 可替换 | `context`、`compaction` | `core.context`、`core.compaction` 选择准备与摘要策略 | `yhc.context`、`yhc.compaction` |
| 会话级绑定 | Skills | 配置所选加载器按目标目录绑定命令、模型工具和子代理。暂存恢复在回放前绑定，工作树子代理保有自己的视图。[场景与图](../capabilities/skills.md#跨项目恢复时技能属于谁) | 默认项目技能目录、优先级和命令 |
| 可配置内容 | 命令、Hooks | 命令发现目录可由已链接模块选择。安装包提供命令与 hook，宿主工厂创建注册表与执行器 | 默认命令、项目技能与原有 hook 时序 |
| 可按组启停 | 内置工具 | `yhc.tools.<group>` 控制 11 组工具在新宿主中的注册。主会话和子代理使用同一目录，独立 MCP 服务继续筛选其允许导出的工具。 | 全部组开启 |
| 可装配内容，会话持有连接 | 工具注册、MCP | 内置工具、Go 工具与包的 `mcpServers` 汇入一个 registry。恢复准入、暂存准备、子代理借用和关闭统一处理连接归属。[示例与时序](../capabilities/mcp.md#恢复会话时谁持有连接) | 内置工具和项目 MCP；调用方注入的连接默认由调用方关闭 |
| 可替换 | 模型重试、回退与恢复 | `core.modelRecovery` 筛选同路重试、换路、输入或输出恢复。模型及备用路由来自 portfolio | `yhc.model-recovery` 允许已有候选，引擎负责预算、取消与提交 |
| 可启停 | 工作流 | 按配置启停工作流贡献 | 保留原有开关 |
| 可替换 | 提示建议、后台会话服务 | `core.promptSuggestions`、`core.background` 选择已链接 Go 工厂；原有模块开关决定是否启用。每个会话拥有独立实例。[示例与生命周期图](core-module-composition.md#替换一个会话活动) | `yhc.model-suggestions`、`yhc.session-memory` |
| 可配置策略 | 记忆保留条数 | 按配置启用已链接的 Go 模块，分别设置共享和每会话上限。[示例](core-module-composition.md#配置会话记忆的保留量) | 共享 500 条，每会话 100 条，沿用原有目录和文件格式 |
| 可替换 | 后台调度与子代理并发 | `core.scheduling` 可以收紧根会话的 Agent 并发上限，分别筛选记忆更新、提取、整理、cron 创建和唤醒计时器 | `yhc.scheduling` 保留四个 Agent 名额、原有后台触发和合并规则 |
| 会话只读服务 | 插件查询 Agent 定义 | 已链接模块声明 `engine.agent-definitions` 依赖，每次读取获得当前会话的独立快照。[插件示例与图](tasks-and-agents.md#会话插件怎样读取-agent-目录) | 普通恢复后可沿用读取函数，暂存提交时启动插件，子代理按自己的工作目录查询 |
| 可配置发现目录 | 项目 Agent 定义 | 已链接 Go 模块通过 `modules` 选择项目 Markdown 目录，宿主保留解析、覆盖顺序和权限执行。[装配与刷新](tasks-and-agents.md#项目切换后-reviewer-使用哪份定义) | 内置 → 用户 → 项目，离工作目录最近的同名定义优先 |
| 可替换构造工厂 | 子代理执行器 | 编译进宿主的 Go 模块可经 `modules` 启用；宿主为每个实例绑定所属会话的工具、审批、任务和执行限制。[Go 示例与图](core-module-composition.md#给子代理装配会话级构造工厂) | 每个具备模型和工具的引擎获得原生 `SubAgentExecutor` |
| 可替换构造工厂 | Shell 管理器 | 已链接的 Go 模块可按配置提供空闲实例。宿主绑定执行身份，调用方可显式借用管理器。[装配示例](core-module-composition.md#谁拥有会话的-shell) | 每个根和子会话分别持有原生管理器，首次执行时启动进程 |
| 内置绑定模块 | 项目权限设置监听 | 会话管理订阅、切换和释放；宿主解析规则并执行裁决。 | 五秒轮询，管理和暂存入口按需订阅 |
| 固定内核 | 图节点、工具执行、审批 | 遍历模块取得宿主编译器；原生工具校验、审批与执行顺序仍由引擎负责 | ProjectGraph 和原有权限规则 |
| 固定内核 | 会话恢复、检查点 | 存储可替换；引擎核对会话身份、图版本和历史阶段，提交恢复 | 原有重放与失败语义 |
| 可配置策略 | 输入队列、Agent 准入 | 同优先级输入可按用户优先排列，可以为 Agent 续跑预留并发名额 | 同优先级 FIFO，预留 0 |
| 内置绑定模块 | WorkBoard 启动、继承与恢复 | 根会话绑定任务权威，子会话借用它。普通恢复和暂存提交共用准备、重检与发布逻辑。[示例与时序图](core-module-composition.md#恢复时任务属于哪个会话) | 原有 Task/Todo、WorkBoard 格式、删除准入和结算约束 |
| 内置绑定模块 | AgentRunner 创建、借用与释放 | 首次绑定存储，Agent 的启动、控制和续跑使用所属根的执行器与删除准入。嵌入宿主可显式注入 runner。[示例](core-module-composition.md#两个会话能共用一个-agentrunner-吗) | 独立根按已有调度配置创建，子会话借用父 runner |
| 宿主持有 | 队列持久化、执行取消与 Goal | 引擎保存领取与交付记录，执行器管理取消、预算、恢复及终态 | 原有恢复、排队和任务状态模型 |
| 可替换 | 终端应用、桌面渲染器 | `core.tui` 和 `core.desktopRenderer` 在各自宿主启动时独立装配 | 终端使用 Bubble Tea，桌面打开完整工作台 |
| 可装配 | 工作台检查器面板 | `plugin_profile.nativePanels` 排列或隐藏宿主 Activity、Tasks、Changes；受信 Go 模块和显式安装包追加只读面板 | 省略字段保留三项；`[]` 隐藏全部宿主标签，插件标签仍可出现 |
| 固定协议 | 事件、回放、ACP 与界面宿主生命周期 | 引擎发布事件，终端宿主恢复终端模式，Electron 管理窗口、IPC 和后端进程 | 原有事件与回放协议、窗口与进程退出流程 |

装配入口见[核心角色](../../../engine/plugins/core_modules.go)、[宿主工厂](../../../engine/plugins/runtime_profile.go)、[插件包贡献](../../../engine/plugins/loader.go)和[会话活动](../../../engine/plugins/session_activities.go)。跨入口的职责见[运行架构总图](../README.md)。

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

## P2 与 P3 交付

| 已交付 | 配置示例 | 可观察结果 |
|---|---|---|
| P2 模型恢复 | `package.lean-session.modelRecovery` | 首次过载即结束。换回默认后，原有同路重试及合格备用路由可以继续。 |
| P3 后台调度 | `package.lean-session.scheduling` | 最多一个 Agent 运行，禁用后台记忆整理及新唤醒。其他选中的后台作业仍受会话关闭与原有阈值约束。 |

选择与还原命令见[核心角色与示例](core-module-composition.md)。[跨进程回归](../../../scripts/e2e/core_modules_test.go)通过模拟上游核对实际调用次数和工具结果。

## P4 界面装配

| 状态 | 用户可以做什么 | 生效边界 |
|---|---|---|
| 已交付 | 安装一个包，让 `yhc` 和 `yhc resume` 使用 plain，让 Desktop 浏览保存的会话 | 新终端进程、下次启动的 Desktop。显式 `--plain`、headless 和浏览器工作台保留各自入口。 |
| 已交付 | 链接 Go 模块，为标准 Bubble Tea 会话提供自定义模型 | CLI 持有引擎、通知、输出与退出流程。Desktop 只装载宿主随包发布的页面。 |

[安装、还原与装配图](core-module-composition.md#切换终端和桌面界面) · [DSH 参考快照](../../migration/reference/runtime/dsh-presentation-profiles.md)

## P5–P7 工作台面板

| 状态 | 范围 | 当前行为 |
|---|---|---|
| 已交付 | Desktop 完整工作台、配对后的 Web 工作台 | 安装示例后，检查器出现 Session facts。切换会话即更新字段，禁用或卸载后，已打开的工作台移除该包的贡献。 |
| 宿主持有 | 执行权限、会话恢复、内置任务和变更视图 | 插件声明面板名称与展示字段，宿主提供数据、键盘导航和渲染。 |
| 已交付（P6） | 面板配置热更新 | 配置或清单损坏时保留最近一次有效结果，修复后继续刷新。 |
| 已交付（P7） | 内置标签选择与顺序 | 一次读取内置标签和插件面板。隐藏选中的标签时，焦点可以移至首个可见标签，编辑区的草稿和正在执行的回合继续保留。 |

```json
{"plugin_profile":{"version":1,"nativePanels":["changes","activity"]}}
```

`nativePanels` 的可选值是 `activity`、`tasks`、`changes`；省略时为默认三项，`[]` 可隐藏全部。插件标签总在可见原生标签之后，隐藏任务标签不会参与任务刷新或键盘导航。[完整示例与图](core-module-composition.md)

[安装示例与生命周期图](core-module-composition.md#给工作台增加会话面板)

## P8 内置工具分组

`yhc plugins disable yhc.tools.web` 会让新会话的工具目录和 ToolSearch 同时移除 WebFetch、WebSearch。重新启用该组后恢复。各组工具及注册、展示、执行之间的关系见[工具分组图与示例](tool-groups.md)。

## P9 输入调度与 Agent 准入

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

固定内核仍负责图执行、权限裁决顺序、AgentRunner 准入与取消、Goal 预算以及恢复提交时机。建议优先按实际出现的第二种实现或跨入口重复绑定选择下一处拆分。存储协议 v1 已提供[作者自测](installed-session-storage.md#作者怎样检查自己的后端)和[100 与 10000 条消息的基准](installed-session-storage.md#大历史的追加列表与分页成本)。后续性能工作可先量出启动进程与同步投影分别耗时多少。[存储协议](installed-session-storage.md#插件作者实现什么) · [演进计划](../../migration/PLAN.md)

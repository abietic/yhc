# Cordis 运行时重构进度

**Status:** current
**Last verified:** 2026-12-02

> **Ownership:** 读者据此判断一项能力能否由配置选择实现。源码的 `RuntimeProfile`、`RuntimeFactories`、`QueryEngine` 或会话作用域的职责变化时更新本页。

Cordis 的采用方式是让宿主声明依赖、按配置选择受信实现，并让会话在单一生命周期内取得服务。YHC 保留 Go/Eino 的执行内核。插件包可声明策略配方，也可为会话存储提供独立运行的 Python 后端。原生 Go 模块在构建宿主时链接。

## 已完成的装配面

| 状态 | 模块 | 当前装配方式 | 默认行为 |
|---|---|---|---|
| 可替换 | `query` | `core.query` 选择 traversal provider | `yhc.project-graph` |
| 可替换 | `toolVisibility` | `core.toolVisibility` 只缩小模型 schema | `yhc.tool-visibility` |
| 可替换 | `permission` | `core.permission` 在原有裁决之前增加可信 veto | `yhc.permission` |
| 可安装替换 | `persistence` | 同一宿主可选择已安装的 SQLite 进程插件，写入、查看、导出、回放、恢复和 fork 共用后端。[安装示例与架构图](installed-session-storage.md) | `yhc.jsonl`，原有会话目录 |
| 可替换 | `context`、`compaction` | `core.context`、`core.compaction` 选择准备与摘要策略 | `yhc.context`、`yhc.compaction` |
| 可配置内容 | 命令、Skills、Hooks | 安装包可增加命令、技能与 hook。宿主工厂创建注册表与执行器 | 默认命令、项目技能与原有 hook 时序 |
| 可按组启停 | 内置工具 | `yhc.tools.<group>` 控制 11 组工具在新宿主中的注册。主会话和子代理使用同一目录，独立 MCP 服务继续筛选其允许导出的工具。 | 全部组开启 |
| 可装配内容 | 工具注册、MCP | 内置工具、链接进宿主的 Go 模块工具与已安装包的 `mcpServers` 汇入一个 registry | 内置工具表和已有 MCP 连接流程 |
| 可替换 | 模型重试、回退与恢复 | `core.modelRecovery` 筛选同路重试、换路、输入或输出恢复。模型及备用路由来自 portfolio | `yhc.model-recovery` 允许已有候选，引擎负责预算、取消与提交 |
| 可启停 | 工作流、后台服务、提示建议 | 配置决定服务是否启动，会话作用域负责回滚与释放 | 保留各入口原有开关 |
| 可替换 | 后台调度与子代理并发 | `core.scheduling` 可以收紧根会话的 Agent 并发上限，分别筛选记忆更新、提取、整理、cron 创建和唤醒计时器 | `yhc.scheduling` 保留四个 Agent 名额、原有后台触发和合并规则 |
| 固定内核 | 图节点、工具执行、审批 | 遍历模块取得宿主编译器；原生工具校验、审批与执行顺序仍由引擎负责 | ProjectGraph 和原有权限规则 |
| 固定内核 | 会话恢复、检查点 | 存储可替换；引擎核对会话身份、图版本和历史阶段，提交恢复 | 原有重放与失败语义 |
| 可配置策略 | 输入队列、Agent 准入 | 同优先级输入可按用户优先排列，可以为 Agent 续跑预留并发名额 | 同优先级 FIFO，预留 0 |
| 宿主持有 | 队列持久化、AgentRunner、Goal、WorkBoard | 引擎保存领取与交付记录，执行器管理取消、预算、恢复及终态 | 原有恢复、排队和任务状态模型 |
| 可替换 | 终端应用、桌面渲染器 | `core.tui` 和 `core.desktopRenderer` 在各自宿主启动时独立装配 | 终端使用 Bubble Tea，桌面打开完整工作台 |
| 可装配 | 工作台检查器面板 | `plugin_profile.nativePanels` 排列或隐藏宿主 Activity、Tasks、Changes；受信 Go 模块和显式安装包追加只读面板 | 省略字段保留三项；`[]` 隐藏全部宿主标签，插件标签仍可出现 |
| 固定协议 | 事件、回放、ACP 与界面宿主生命周期 | 引擎发布事件，终端宿主恢复终端模式，Electron 管理窗口、IPC 和后端进程 | 原有事件与回放协议、窗口与进程退出流程 |

装配入口见[核心角色](../../../engine/plugins/core_modules.go)、[宿主工厂](../../../engine/plugins/runtime_profile.go)、[插件包贡献](../../../engine/plugins/loader.go)和[会话活动](../../../engine/plugins/session_services.go)。跨入口的职责见[运行架构总图](../README.md)。

```mermaid
flowchart TD
    accTitle: 配置选择与引擎固定边界
    accDescr: 配置只能选定受信模块。模型可见性在模型调用前缩小 schema，权限和执行仍由引擎拥有。
    C["plugin profile"] --> P["RuntimeProfile"]
    P --> R["按角色选中的 core provider"]
    P --> F["Go modules / installed packages"]
    R --> Q["QueryEngine"]
    F --> Q
    F --> T["one owned tool registry"]
    T --> Q
    Q --> V["model-visible schema"]
    V --> M["model call"]
    M --> A["固定审批与 dispatch"]
    A --> S["固定 checkpoint / event state"]
    X["独立 MCP 服务"] --> D["独立 registry dispatch"]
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

# 会话运行时的核心模块装配

**Status:** current
**Last verified:** 2026-12-12

> **Ownership:** 宿主可选择的核心角色、配置示例和每项策略生效的运行时边界。

先从[配置示例](#配置示例)找到要替换的角色，再按[工具调用时序](#一次带有工具调用的查询)检查实际调用点。如果角色持有后台资源，还要核对会话切换时谁负责关闭旧实例。

DeepSeek Harness 的 Cordis 让服务声明依赖、由宿主提供实现。YHC 把这条规则放进 Go 的宿主配置。下面以一次只读审查会话为例。

[配置示例](#配置示例) · [工具调用](#一次带有工具调用的查询) · [会话后端](#一段历史如何经过同一个后端) · [团队策略](#安装团队的审查策略包) · [子代理构造](#给子代理装配会话级构造工厂) · [插件释放](#怎样让命令工具和监听随插件一起释放)

## 从配置到一次会话

```mermaid
flowchart LR
    accTitle: 宿主装配核心角色
    accDescr: 用户配置从内置或第三方 Go 模块中为各角色选择一个实现，父子会话继承相同配置。
    F["~/.claude/plugin-profile.json"] --> R["RuntimeProfile<br/>校验角色、可用性和依赖"]
    B["内置模块 / 已安装包声明的策略"] --> R
    G["宿主链接的第三方 Go 模块"] --> R
    R --> Q["query<br/>创建遍历驱动"]
    R --> P["permission<br/>裁决工具操作"]
    R --> V["toolVisibility<br/>缩小模型工具池"]
    R --> S["persistence<br/>绑定会话存储"]
    R --> H["context · 准备模型输入"]
    R --> K["compaction · 选择压缩方式"]
    R --> A["modelRecovery · 筛选恢复动作"]
    A --> E
    R --> J["scheduling · 后台活动与并发上限"]
    J --> E
    R --> L["promptSuggestions · background"]
    L --> O["每个会话独立创建和释放实例"]
    O --> E
    H --> E
    K --> E
    Q --> E["QueryEngine"]
    V --> E
    P --> E
    S --> E
    P --> M["独立 MCP 工具服务"]
    E --> C["子会话继承同一份配置"]
```

每个角色选择一个模块。省略 `core` 时，已有配置继续使用下表中的默认实现。

| 配置键 | 默认模块 | 可选模块与效果 |
|---|---|---|
| `query` | `yhc.project-graph` · 原有 Eino ProjectGraph | `yhc.bounded-graph` · 每次图执行最多 256 个遍历步。一个模型回合可能经过多个节点。 |
| `toolVisibility` | `yhc.tool-visibility` · 原有模型工具池 | `yhc.no-mcp-tools` · 不向模型展示名称以 `mcp__` 开头的工具。它不改变注册表、MCP 服务或工具执行权限。 |
| `permission` | `yhc.permission` · 原有规则、模式和审批 | `yhc.read-only` · 拒绝没有可信只读声明的工具调用，通过后继续原有权限检查。 |
| `persistence` | `yhc.jsonl` · 原有 JSONL 提交与同步时机 | `yhc.jsonl-sync` · 每次追加记录后同步文件，首次需要时同步父目录，增加写入延迟。 |
| `context` | `yhc.context` · 工具输出预算、snip、微压缩、折叠 | `yhc.budget-only` · 应用同样的输出预算，保留其后的历史交给压缩策略处理。 |
| `compaction` | `yhc.compaction` · 原有自动、手动和溢出处理 | `yhc.partial-compact` · 自动摘要时优先尝试只总结较旧的前缀，保留近期消息。 |
| `modelRecovery` | `yhc.model-recovery` · 原有重试、回退和恢复顺序 | `yhc.fail-fast` · 首次失败就停止可选重试、回退或恢复。 |
| `scheduling` | `yhc.scheduling` · 原有活动和 Agent 并发上限 4 | `yhc.serial-agents` · 一个根会话及其子代理共享一个 Agent 名额。 |
| `promptSuggestions` | `yhc.model-suggestions` · 下一条输入建议 | 受信 Go 模块为每个合格会话提供同步建议服务。 |
| `background` | `yhc.session-memory` · 后台记忆、提取与整理 | 受信 Go 模块接收工具完成和回合结束通知，关闭时取消并等待自己的作业。 |
| `tui` | `yhc.bubble-tea` · 全屏交互 | `yhc.plain` · 行式交互，也适用于 `yhc resume`。 |
| `desktopRenderer` | `yhc.workbench` · 完整工作台 | `yhc.sessions` · 只读浏览已保存的会话。 |

### 替换一个会话活动

例如，测试宿主可以给工作台提供确定性的下一条输入建议。把实现链接进宿主一次，随后同一个二进制可在它和默认模型建议之间切换。[可运行的双入口示例](../../../engine/session_activity_providers_test.go)

```go
type reviewDraft struct{}

func (reviewDraft) IsEnabled() bool { return true }
func (reviewDraft) GenerateSuggestionResult(context.Context, []string, int) (services.PromptSuggestionResult, error) {
    return services.PromptSuggestionResult{Status: services.PromptSuggestionAvailable, Suggestion: "查看改动"}, nil
}

func reviewModule() plugins.RuntimeModule {
    return plugins.NewPromptSuggestionsModule("review.draft", func(services.PromptSuggestionModelFn) plugins.PromptSuggestions {
        return reviewDraft{}
    })
}
```

在宿主的模块列表加入 `reviewModule()` 后，可以按配置使用它。保留现有开关的配置也能继续使用。

```json
{"plugin_profile":{"version":1,"core":{"promptSuggestions":"review.draft","background":"yhc.session-memory"}}}
```

```sh
yhc plugins select promptSuggestions yhc.model-suggestions
yhc plugins disable yhc.background
yhc plugins enable yhc.background
```

后台模块通过 `NewBackgroundModule` 注册工厂。工厂收到恢复后的会话目录、记忆存储、调度策略和经宿主裁决的模型调用函数。`Start` 可返回错误；`Stop` 须取消并等待已启动的作业，包括部分启动失败的情况。普通恢复先停止旧实例，再绑定新身份。启动错误会使新建会话失败，普通恢复中后台启动错误会进入恢复警告，已经提交的会话仍可使用。[活动契约](../../../engine/plugins/session_activities.go) · [恢复入口](../../../engine/restore_staging.go)

```mermaid
sequenceDiagram
    accTitle: 恢复和关闭会话时谁拥有后台作业
    accDescr: 暂存恢复先提交持久状态和验证模块。成功后才为目标身份创建活动。关闭时作用域等待后台作业退出，引擎随后落盘。
    participant E as 引擎
    participant S as 会话作用域
    participant B as 选中的后台实现
    E->>E: 准备恢复目标，提交持久状态
    E->>S: 按依赖装配已启用的模块
    S->>B: 按恢复后的身份创建实例并启动
    E->>B: 分发工具完成和回合结束通知
    E->>S: 关闭会话或回滚启动
    S->>B: Stop，等待作业退出
    B-->>S: 已释放
    opt 正常关闭
        S-->>E: 可以写最后一次检查点
    end
```

### 切换终端和桌面界面

从仓库根目录安装[示例包](../../../examples/plugins/session-browser/plugin.json)。两个角色可以分别选择。

```sh
yhc plugins install ./examples/plugins/session-browser
yhc plugins select tui package.session-browser.tui
yhc plugins select desktopRenderer package.session-browser.desktopRenderer
yhc plugins validate --output-format json
yhc
```

终端显示 `Type a prompt or /exit`。重新启动 Desktop 后，窗口显示已保存的会话。只读目录按页读取持久化历史；主进程只向该页面开放历史查询。浏览器 Web 入口继续打开完整工作台。

```mermaid
flowchart TD
    accTitle: 同一配置如何改变两个客户端
    accDescr: 终端宿主根据角色装配应用。桌面后端返回渲染器标识，Electron 用它选择随包页面。窗口和后端进程始终由宿主管理。
    P["用户 plugin profile"] --> T["tui"]
    T --> CLI["yhc / yhc resume"]
    CLI --> B["Bubble Tea 模型"]
    CLI --> L["plain REPL"]
    P --> D["desktopRenderer"]
    D --> S["serve app · 启动握手"]
    S --> H["Electron · 校验标识"]
    H --> W["工作台"]
    H --> R["只读会话目录"]
```

安装包在 manifest 里选择终端驱动和桌面页面。宿主链接的 Go 模块还可通过 `NewTUIModule` 的 `WrapModel` 包装 Bubble Tea 模型。包装器转发原模型的 `Init`、`Update` 与命令即可保留输入、审批和退出。可运行的[原生模型 PTY 示例](../../../cmd/yhc/cmd/presentation_profile_pty_unix_test.go)验证 Ctrl+D 后恢复终端并打印恢复会话的命令。

恢复默认配置后即可卸载示例。已经启动的客户端在退出前继续使用启动时的选择。

```sh
yhc plugins select tui yhc.bubble-tea
yhc plugins select desktopRenderer yhc.workbench
yhc plugins uninstall session-browser
```

### 给工作台增加会话面板

完整工作台默认显示 Activity、Tasks 和 Changes。保持 Desktop 或配对后的 Web 工作台打开，在同一用户配置下从仓库根目录运行以下命令。

```sh
yhc plugins install ./examples/plugins/session-facts
yhc plugins list --output-format json
```

打开检查器里的 **Session facts**，切换会话即可查看工作区、会话 ID、状态和模型。`result.workbench_panels` 给出所有者 `package.session-facts` 和本地 ID `overview`。两个包可以各自提供 `overview`。同一包内每个面板的 ID 必须唯一。[示例清单](../../../examples/plugins/session-facts/plugin.json)

```mermaid
sequenceDiagram
    accTitle: 工作台如何更新已打开的面板
    accDescr: 可见窗口请求面板目录。后端检查配置和清单，返回新目录或上一份有效目录。会话继续使用现有引擎。
    participant U as CLI 或清单编辑器
    participant F as 插件配置与清单
    participant A as 已认证的面板接口
    participant W as Desktop 或 Web
    U->>F: 启停插件或修改面板
    W->>A: 请求面板目录
    A->>F: 读取选择和已启用包的声明
    alt 目录有效
        A-->>W: 完整目录
        W->>W: 按所有者和 ID 更新标签
    else 读取或校验失败
        A-->>W: 上次有效目录，stale=true
    end
```

| 继续操作 | 在当前窗口观察 |
|---|---|
| `yhc plugins disable session-facts` | 该包的标签消失。原先选中它时回到 Activity，正在编辑的草稿保留。 |
| `yhc plugins enable session-facts` | 标签重新出现。修改示例清单中的 `title` 或调整 `fields` 的顺序，当前标签随之更新。 |
| 暂时写入非法清单，再修复 | 保留上次有效目录，修复后自动采用新声明。可运行 `yhc plugins validate --output-format json` 查看诊断。 |
| `yhc plugins uninstall session-facts` | 移除该包的标签。已打开的会话继续工作。 |

可见窗口在一次请求结束约五秒后发起下次检查，隐藏期间暂停，回到窗口时再次检查。后端在一秒内复用读取结果。单个清单热读上限为 8 MiB，超限时保留上次有效目录。热更新限于已配置的面板声明。Go 模块通过 `RuntimeModule.WorkbenchPanels` 声明面板，新 Go 代码仍须编译进宿主。工具、权限、模型和 MCP 连接保留各自的生命周期。

### 排列或隐藏宿主标签 / Arrange or hide native tabs

`plugin_profile.nativePanels` 控制宿主持有的标签；它不是插件渲染器。
省略字段保留 `activity → tasks → changes`，显式 `[]` 隐藏全部宿主标签。
Only `activity`, `tasks`, and `changes` are accepted; duplicates, `null`, and
unknown values are rejected.

```json
{
  "plugin_profile": {
    "version": 1,
    "nativePanels": ["changes", "activity"]
  }
}
```

```mermaid
flowchart LR
    accTitle: 原生与插件面板的同一快照
    accDescr: 配置决定原生标签顺序，插件面板总在其后；一次读取同时发布两者。
    C["nativePanels config"] --> S["atomic panel catalog"]
    P["enabled package panels"] --> S
    S --> N["native tabs in configured order"]
    S --> X["plugin tabs after native tabs"]
    E["invalid hot update"] -. "retain last catalog" .-> S
```

若当前选中的标签被移除，工作台选中第一个仍可见标签；没有标签时会话、草稿和检查器关闭按钮仍可用。隐藏 `tasks` 时不刷新任务视图，也不会参与方向键导航。接口 `GET /v1/workbench/panels` 同时返回 `native_panels` 与 `panels`；旧客户端忽略新字段即可维持默认标签。

### 模型返回过载时

```sh
yhc plugins install ./examples/plugins/lean-session
yhc plugins select modelRecovery package.lean-session.modelRecovery
# 恢复原来的处理顺序
yhc plugins select modelRecovery yhc.model-recovery
```

示例包的 `skipRecovery` 声明 `retry_same_route` 和 `switch_route`。同一请求收到 529 时直接结束，其他恢复动作仍可运行。可单独筛选的动作还有 `recover_prompt`（过长输入）、`recover_media`（媒体过大）和 `recover_output`（输出到达上限）。媒体恢复若需换路，须同时允许媒体恢复和换路。引擎负责上限、取消、请求快照、已输出内容与会话的模型绑定。[恢复流程](recovery.md)

### 限制后台工作

```sh
# 使用上一步已安装的示例包
yhc plugins select scheduling package.lean-session.scheduling
yhc plugins validate --output-format json
# 后续宿主恢复默认调度
yhc plugins select scheduling yhc.scheduling
```

| 配方字段 | 示例值 | 实际生效的位置 |
|---|---|---|
| `scheduling.maxConcurrentAgents` | `1` | 创建根 AgentRunner 时固定容量；并发名额满时拒绝新的启动，释放后可再次申请。支持 1–4。SDK 显式提供的 runner 使用调用方指定的容量。 |
| `scheduling.skipActivities` | `["dream","wakeup"]` | 跳过自动记忆整理并拒绝新唤醒计时器。其他可选值为 `memory_update`、`extraction` 和 `cron`。跳过 cron 创建时，仍可列出和删除已有登记。 |

```mermaid
flowchart LR
    accTitle: 调度策略的准入与释放
    accDescr: 根引擎创建有界的代理执行器和计时器作用域。子代理借用两者，后台记忆 worker 随自己的服务关闭。
    P["选中的 scheduling"] --> A["根 AgentRunner · 并发准入"]
    P --> T["根计时器作用域 · 唤醒准入"]
    P --> W["记忆服务 · 阈值和合并"]
    C["子代理"] --> A
    C --> T
    Q["根会话关闭"] --> X["取消并等待本作用域计时器"]
    T --> X
    W --> Y["取消并等待该服务的 worker"]
```

原有 `ScheduleCron` 工具登记进程内共享元数据，`ScheduleWakeup` 维护计时器。此处的配置控制新工作的准入。计时器不投递新的模型回合，cron 登记也不会启动命令。任务状态、权限、恢复和持久化由原执行路径维护。[调度工具](../../../tools/schedule.go) · [可安装示例](../../../examples/plugins/lean-session/plugin.json)

## 配置示例

在同一个用户配置文件中切换四个角色。已有的 `modules` 和 `packages` 字段可一起保留。

```json
{
  "plugin_profile": {
    "version": 1,
    "core": {
      "query": "yhc.bounded-graph",
      "toolVisibility": "yhc.no-mcp-tools",
      "permission": "yhc.read-only",
      "persistence": "yhc.jsonl-sync"
    }
  }
}
```

也可以逐项切换，下一次启动读入选择。查看 `result.core` 可核对实际生效的模块名。

```sh
yhc plugins select query yhc.bounded-graph
yhc plugins select toolVisibility yhc.no-mcp-tools
yhc plugins select permission yhc.read-only
yhc plugins select persistence yhc.jsonl-sync
yhc plugins list --output-format json
```

| 操作 | 可观察结果 |
|---|---|
| `yhc plugins select permission yhc.jsonl` | 角色不匹配，命令报错，保留上一次配置。 |
| `yhc plugins disable yhc.read-only`，且它是当前权限模块 | 拒绝禁用。先执行 `yhc plugins select permission yhc.permission` 即可切回。 |
| 直接编辑文件，为 `query` 指定未编入宿主的模块 | 下一次装配报告缺少模块。修正名称后可重新启动。 |

## 一次带有工具调用的查询

```mermaid
sequenceDiagram
    accTitle: 会话遍历、权限和记录器的调用顺序
    accDescr: 查询通过所选遍历进入权限判断，只有裁决允许才执行工具，最终由会话记录器保存结果。
    participant E as QueryEngine
    participant G as 所选遍历
    participant V as 工具可见性
    participant P as 工具权限
    participant T as 工具
    participant R as 所选记录器
    E->>R: 为本次会话创建记录器
    E->>E: 校验持久化的图版本与阶段
    E->>V: 从原生过滤后的工具池删除不可见项
    V-->>E: 本回合的模型 schema
    E->>G: 传入本次运行的状态及恢复选项
    G->>P: 提交经选择、绑定和 hook 处理的调用
    alt 模块拒绝或原有策略拒绝
        P-->>G: 拒绝原因
    else 所有检查通过
        P-->>G: 允许
        G->>T: 执行
        T-->>G: 工具结果
    end
    G->>R: 按原有边界记录会话
```

根会话和子代理分别应用各自的 Plan、Goal、工具选择和拒绝规则，再按所选策略缩小工具清单。选择替代策略时，内置 `ToolSearch` 只能搜索当前回合已公布的工具。回合间刷新会重新计算清单。默认模块沿用原有模型工具池和注册表搜索范围。直接调用 `engine.Query` 时，策略过滤调用方提供的清单及其刷新结果。[工具注册表](../capabilities/tool-registry.md) · [系统进度](cordis-progress.md)

两个内置遍历实现使用同一套 ProjectGraph 节点，恢复时继续校验历史会话的版本与阶段。两种记录器共享 JSONL 格式和会话路径。[跨进程用例](../../../scripts/e2e/core_modules_test.go)先用第三方策略拒绝写入，再以默认配置恢复同一会话，检查模型收到原来的拒绝结果。

## 一段历史如何经过同一个后端

```mermaid
flowchart LR
    accTitle: 一个宿主选定一个会话后端
    accDescr: 同一份配置把六个入口绑定到一个后端。fork 的源与目标共用它，JSONL 和逐条同步可以互相读取。
    A["写入"] --> J["当前会话 Journal"]
    J --> S["core.persistence 选定的 Storage"]
    B["查看 · 最近消息 / 全文 / 分页"] --> S
    C["导出 · 引用投影"] --> S
    D["回放 · 有版本的快照"] --> S
    E["恢复 · 准入及活动上下文"] --> S
    F["fork · 父、子与失败清理"] --> S
    S --> L["默认 JSONL"]
    S --> G["同宿主注册的 Go 后端"]
```

需要独立发布存储实现的团队可以[安装 SQLite 会话后端](installed-session-storage.md)，无需重新编译宿主。

例如团队选择 `yhc.jsonl-sync` 后创建会话，另一进程选回 `yhc.jsonl` 仍能恢复它。两个模块共享记录格式。新 Go 后端通过 `NewSessionStorageModule` 注册，在 `OpenRecorder` 中可以用 `transcript.NewRecorderWithJournal` 绑定自己的读写实现。页游标要绑定同一快照，fork 要核对父会话、子会话和操作标识。WorkBoard、私有媒体和租约各有自己的本地所有者。[存储接口](../../../engine/session/storage.go) · [六入口测试](../../../engine/session_storage_profile_test.go)

## 只改变上下文准备或摘要方式

```sh
yhc plugins select context yhc.budget-only
yhc plugins select compaction yhc.partial-compact
# 随时恢复原来的准备和摘要方式
yhc plugins select context yhc.context
yhc plugins select compaction yhc.compaction
```

```mermaid
flowchart TD
    accTitle: 每轮准备和压缩的选择顺序
    accDescr: 先在最近的生命周期边界取历史，按预算处理并解析路由，选择性裁剪，再经 hook、自动压缩和容量检查进入模型。
    H["当前活动历史"] --> B["context · 工具输出预算"]
    B --> R["宿主 · 确认模型与上下文窗口"]
    R --> P["context · 默认 snip → 微压缩 → 折叠"]
    P --> G["宿主 · 路由守卫与 PreCompact hook"]
    G --> A["compaction · 自动摘要"]
    A --> X["宿主 · 发布边界或检查硬上限"]
    X --> M["模型调用"]
    M -->|实际返回 413| O["compaction · 先尝试折叠，再尝试反应式压缩"]
    U["用户执行 /compact"] --> C["compaction · 手动摘要"]
    C --> T["宿主 · 成功写入边界后替换活动历史"]
```

例如一段较长的历史中有一次工具调用。`yhc.budget-only` 会保留该工具的调用和结果，单条过长输出仍受预算约束。`yhc.partial-compact` 在达到自动摘要阈值、已有摘要模型且能找到分割点时先总结前半段；原有完整摘要与确定性后备路径仍可用。[模型实际输入测试](../../../engine/query_history_pressure_test.go) · [策略接口](../../../engine/compact/policy.go)

## 配置会话记忆的保留量

保留策略只决定现有 `memory.json` 中保留多少条记录。首次构造沿用 `EnableLongSessionServices` 决定共享目录，包括嵌入宿主显式传入子身份或未传模型的情况。恢复只在开关开启、存在模型且为根会话时使用共享目录。真实子代理入口没有开启该标志，使用每会话目录且不启动后台活动。[存储选择与绑定](../../../engine/session_memory.go) · [后台活动如何取得存储](../../../engine/session_activities.go)

```go
module := engine.NewMemoryRetentionModule("team.short-memory", 80, 20)
modules := append(plugins.BuiltinRuntimeModules(), module)
profile, err := plugins.ComposeConfiguredRuntimeProfile(selection, modules...)
// 检查 err 后，将 profile 传入 QueryEngineConfig.RuntimeProfile。
```

```json
{"plugin_profile":{"version":1,"modules":{"team.short-memory":true}}}
```

未启用模块时，共享长会话保留 500 条，普通会话保留 100 条。两个上限都必须为正数。策略不会改变文件格式、文件锁或恢复顺序。

```mermaid
flowchart TD
    accTitle: 会话记忆保留量的装配
    accDescr: 初始构造按原有开关决定共享目录。恢复额外要求根身份和模型。已链接策略只提供条目上限。
    P["按配置选择保留策略"] --> E["QueryEngine"]
    E --> C{"首次构造？"}
    C -->|"是，开启长会话服务"| S["共享长会话目录"]
    C -->|"是，未开启"| I["每会话目录"]
    C -->|"否"| R{"开关开启、根身份且有模型？"}
    R -->|"是"| S
    R -->|"否"| I
    S --> M["现有 MemoryStore 与文件锁"]
    I --> M
```

| 会话 | 目录选择 | 未配置时的条数 |
|---|---|---|
| 初始构造且显式启用长会话服务 | `TranscriptDir/memory` | 500 |
| 初始构造且未启用 | `TranscriptDir/SessionID` | 100 |
| 恢复，开关开启、有模型且为根会话 | 选定目录下的 `memory` | 500 |
| 恢复的其余情况与真实子代理 | `TranscriptDir/SessionID` | 100 |

## 安装团队的审查策略包

一个团队可以在本地目录中发布如下 `plugin.json`。安装后，`result.core_options` 会列出包提供的角色。只有选中的实现参与下一次会话。

```json
{
  "name": "review",
  "coreProviders": {
    "maxGraphSteps": 64,
    "hideTools": ["mcp__browser__navigate"],
    "denyTools": ["Bash", "Write", "Edit"],
    "transcript": "sync",
    "context": "budget-only",
    "compaction": "partial"
  }
}
```

```sh
yhc plugins install ./review
yhc plugins select query package.review.query
yhc plugins select toolVisibility package.review.toolVisibility
yhc plugins select permission package.review.permission
yhc plugins select persistence package.review.persistence
yhc plugins select context package.review.context
yhc plugins select compaction package.review.compaction
yhc plugins validate --output-format json
```

`hideTools` 和 `denyTools` 都按规范名匹配，忽略大小写。前者从模型清单和内置搜索结果中移除工具，后者在执行前拒绝调用。需要全局只读时选择 `yhc.read-only`。卸载前把使用该包的角色切回其他模块。

## 编写宿主可链接的 Go 策略

需要自定义裁决逻辑时，可以将 Go 实现随宿主二进制一起发布。恢复待审批的调用时会重新裁决，策略应允许重复调用。

```go
audit := plugins.NewPermissionModule("team.audit",
    func(_ context.Context, action plugins.PermissionAction) error {
        if action.Tool == "Bash" {
            return errors.New("team.audit disallows Bash")
        }
        return nil // 交给原有权限规则与审批继续判断
    })
profile, err := plugins.NewRuntimeProfile(audit)
if err != nil {
    return err
}
return cmd.ExecuteWithProfile(ctx, profile)
```

```sh
yhc plugins select permission team.audit
yhc plugins validate --output-format json
```

| 扩展点 | 实现时要保留的契约 |
|---|---|
| `NewTraversalModule` | 包装图执行时传递上下文、运行标识和全部 Eino 选项，让取消、检查点和恢复继续生效。 |
| `NewToolVisibilityModule` | 提供可并发调用的纯函数 `func(name string) bool`。返回 `true` 保留该工具；宿主负责排序、schema 和执行权限。 |
| `NewSessionStorageModule` | 提供读写、准入、分页及 fork 操作。返回的记录器必须属于请求的会话和目录。 |
| `NewContextModule` / `NewCompactionModule` | 可嵌入 `compact.StandardContext` 或 `compact.StandardCompaction`，仅覆盖需要改变的阶段。 |
| `NewPersistenceModule` | 按传入的会话 ID 和目录创建独立记录器。需要外部确认时，可用 `NewRecorderWithOptions` 提供幂等的 `AfterSync`。确认失败后数据可能已经落盘，同一 fork 重试会再次确认。 |

接口和可运行示例见[模块契约](../../../engine/plugins/core_modules.go)、[装配测试](../../../engine/plugins/core_modules_test.go)和[持久化测试](../../../engine/persistence_provider_test.go)。

## 两个会话能共用一个 AgentRunner 吗？

可以。嵌入宿主创建一个 runner，两次打开根会话时传入同一个存储配置。两个根各自管理自己的任务，runner 的记录器则一直使用首次绑定的后端。两个独立配置选用同一种内置 JSONL 时也兼容。自定义后端可以复用同一个 profile，或从同一份已绑定的模块构造两个 profile，仅模块名相同不足以确认是同一个后端。独立 runner 可预先设置记录器和准入回调，宿主绑定后这两个 setter 保留已选归属。

```go
runner := tools.NewAgentRunner(2)
defer func() { _ = runner.Shutdown(ctx) }()
firstConfig.AgentRunner, secondConfig.AgentRunner = runner, runner
firstConfig.RuntimeProfile, secondConfig.RuntimeProfile = profile, profile
first, err := engine.OpenQueryEngine(firstConfig)
if err != nil {
    return err
}
defer first.Close()
second, err := engine.OpenQueryEngine(secondConfig)
if err != nil {
    return err
}
defer second.Close()
// 函数返回时，先关闭两个会话，再关闭共享 runner。
```

```mermaid
flowchart LR
    accTitle: 共享 runner 的记录、执行与删除归属
    accDescr: 两个根分别持有任务和删除门。共享 runner 统一管理容量和记录器。会话内的 Agent 按根选择执行器和删除门，后续控制按 Agent 身份回到所属根。
    A["根 A"] --> WA["A 的 WorkBoard 与删除门"]
    B["根 B"] --> WB["B 的 WorkBoard 与删除门"]
    A --> R["共享 AgentRunner"]
    B --> R
    R --> S["首次绑定的会话存储"]
    R -->|A 的 Agent ID| WA
    R -->|B 的 Agent ID| WB
    WA --> XA["A 的执行器"]
    WB --> XB["B 的执行器"]
```

| 操作 | 可观察结果 |
|---|---|
| 无模型的 A 先打开，有模型和工具的 B 后打开 | A 可绑定记录器。B 准备好执行器后，runner 使用 B 的执行器和删除准入。 |
| B 尝试为同一个 runner 切换存储 | B 的创建返回错误，A 的记录继续使用原来的后端。 |
| 删除一个根会话，或关闭某个借用者 | 另一个根仍可写自己的任务、启动和续跑自己的 Agent。共享并发名额继续由 runner 计算。 |
| 调用方已有执行器 | 借用者保留已有执行器。宿主自行创建的 runner 随所属会话关闭。 |

直接调用裸 runner 且未提供会话上下文时，使用选出的默认执行器。通过会话工具启动的 Agent 在首轮记录所属根；按 ID 或名称续写、控制和从淘汰缓存恢复时使用该根的执行器及删除准入。关闭某个借用者会释放它的执行器引用，外部提供的 runner 仍由调用方关闭。

[会话绑定](../../../engine/session_agent_runner.go) · [按 Agent 选择作用域](../../../tools/agent_runner_scope.go) · [真实双根回归](../../../engine/session_agent_runner_routing_test.go)

## 给子代理装配会话级构造工厂

例如，嵌入 YHC 的 Go 宿主要统计执行器创建次数，可以链接一个模块。计数覆盖有模型和工具注册表的根引擎、子引擎，以及恢复目标时的新构造。暂存恢复到提交时才调用工厂。

```go
var builds atomic.Uint64
module := engine.NewSubAgentExecutorModule("team.count-agent-builds",
    func(m model.BaseChatModel, r *tools.Registry, cwd string) (*engine.SubAgentExecutor, error) {
        child := engine.NewSubAgentExecutor(m, r, cwd)
        builds.Add(1)
        return child, nil
    })
selection, err := plugins.ReadSelection(settingsPath)
if err != nil { return err }
modules := append(plugins.BuiltinRuntimeModules(), module)
profile, err := plugins.ComposeConfiguredRuntimeProfile(selection, modules...)
// 检查 err 后，把 profile 传给 engine.QueryEngineConfig.RuntimeProfile。
```

在已链接该模块的宿主中，下面的配置选择这份工厂。将值改为 `false`，下次创建宿主时即使用默认构造器。启用两个构造工厂会使配置编译失败。工厂只分配新的空闲执行器；返回错误、空值或之前会话用过的实例，都会终止本次会话装配。文件、连接和协程的启停仍应交给对应的作用域所有者。[构造与继承](../../../engine/session_subagents.go)

```json
{"plugin_profile":{"version":1,"modules":{"team.count-agent-builds":true}}}
```

```mermaid
flowchart LR
    accTitle: 子代理执行器的创建、依赖继承与调度
    accDescr: 配置选择工厂创建独立实例，父会话绑定自己的权限、工具和任务资源。子代理调用经原有 AgentRunner 进入子会话。
    F["启用的 Go 工厂或默认构造器"] --> X["本次会话的新执行器"]
    P["父会话的审批、工具、MCP 和任务绑定"] --> X
    R["AgentRunner 准入与调度"] -->|"调用"| X
    X --> C["子会话和独立消息历史"]
    C -->|"按同一 profile 创建"| F
```

子会话退出后，父会话可以继续调用同一套工具、MCP 和任务服务。普通恢复先用目标目录调用选中的 Go 工厂；工厂拒绝时继续使用原会话。暂存恢复会在提交时构造目标实例，等 WorkBoard 和插件都就绪后再安装到 runner。默认执行器在普通恢复时沿用原实例，并更新项目、审批模式和任务身份。每次实际调用仍走现有的工具权限、模型路由与取消流程。[子引擎入口](../../../engine/subagent.go)

## 谁拥有会话的 Shell？

一个嵌入式 Go 宿主要统计每个项目创建了多少个 Shell 管理器，可以链接下面的模块。工厂只分配空闲实例，宿主随后绑定该会话的 Guest 执行身份。Shell 进程仍在首次使用时启动。[绑定模块](../../../engine/session_shell.go) · [原生管理器](../../../tools/bash_shell.go)

```go
module := engine.NewSessionShellModule("team.shell-metrics",
    func(cwd string) (*tools.ShellManager, error) {
        slog.Debug("creating session shell manager", "cwd", cwd)
        return tools.NewShellManager(), nil
    })
modules := append(plugins.BuiltinRuntimeModules(), module)
profile, err := plugins.ComposeConfiguredRuntimeProfile(selection, modules...)
// 检查 err 后，将 profile 传入 QueryEngineConfig.RuntimeProfile。
```

```json
{"plugin_profile":{"version":1,"modules":{"team.shell-metrics":true}}}
```

将该项设为 `false`，新宿主使用默认构造器。启用两个 Shell 构造模块会在编译运行配置时报告冲突。调用方显式传入 `QueryEngineConfig.ShellManager` 时优先借用该实例，由调用方负责关闭。

```mermaid
flowchart TD
    accTitle: 会话 Shell 的创建与归属
    accDescr: 根与子会话使用同一配置并分别绑定自己的执行身份。恢复先准备目标，失败时保留源会话，成功时回收自己拥有的旧进程。
    R["根会话"] --> M["按配置选择工厂"]
    C["子代理 · 派生 Guest 身份"] --> M
    M --> B["每次分配独立管理器并绑定身份"]
    I["调用方注入"] --> L["借用 · 调用方关闭"]
    T["恢复到新身份"] --> P["准备目标管理器"]
    P -->|"目标被拒"| A["保留源会话及其进程"]
    P -->|"恢复通过"| S["停止自有旧进程并发布目标"]
```

| 场景 | 生命周期 |
|---|---|
| 父 Shell 正在运行，子代理完成 | 子代理继承同一运行配置，使用派生的 Guest 身份。子会话关闭自己的管理器，父 Shell 可继续使用。 |
| 普通恢复成功，Guest 绑定摘要相同 | 复用管理器，清理上一会话的自有进程。显式借用的管理器由调用方继续持有。 |
| 暂存恢复或跨项目恢复 | 暂存宿主先持有默认空闲实例，读取实际目标才调用所选工厂。借用的管理器若需换绑，恢复直接返回错误。 |
| 模块返回空值、已用实例或错误 | 新会话装配或目标准备失败。已有管理器及其进程继续由原所有者持有。 |

[根会话与子代理测试](../../../engine/session_shell_module_test.go) · [恢复及隔离证明测试](../../../engine/restore_staging_test.go)

## 谁观察项目权限设置？

会话持有一个设置观察绑定。它以当前项目目录和代际创建原生轮询器，默认仍每五秒检查一次。规则解析与裁决仍由引擎完成，观察器只报告发生变化的设置。

```mermaid
sequenceDiagram
    accTitle: 设置观察器在恢复时切换项目
    accDescr: 恢复先发布目标项目的观察绑定，再停止并等待源项目的在途回调。迟到的源项目结果因代际不匹配而被丢弃。
    participant A as "项目 A 观察器"
    participant E as "会话设置绑定"
    participant B as "项目 B 观察器"
    A->>E: "读取 A 设置"
    E->>B: "发布 B 目录与新代际"
    E->>A: "停止并等待回调"
    A-->>E: "旧规则"
    E-->>A: "代际过期，丢弃"
    B->>E: "读取 B 设置"
    E->>E: "发布 B 权限规则"
```

| 场景 | 结果 |
|---|---|
| 新建普通会话 | 会话绑定开始观察 `PermissionProjectRoot`。 |
| 从 A 恢复 B | 先发布 B 的绑定，再排空 A 的轮询与回调。A 的迟到结果无法覆盖 B。 |
| 暂存恢复 | 构造、回放和 Abort 都不启动观察器。Commit 后才绑定目标项目。 |
| 关闭会话 | 观察器停止并等待已开始的回调结束，之后不再发布规则。 |

[绑定所有者](../../../engine/session_settings.go) · [回归测试](../../../engine/session_settings_binding_test.go) · [轮询器测试](../../../engine/config/settings_watcher_test.go)

## 恢复时任务属于哪个会话？

例如，A 和 B 都有编号为 1 的任务。宿主从 A 恢复 B 后，父工具与子代理通过同一份 `TaskManager` 读到 B 的任务 1。此时新建任务写入 B，A 的记录保持原样。绑定模块内置于会话作用域，独立根会话各自持有权威。已有存储后端与 WorkBoard 格式继续适用。[绑定所有者](../../../engine/session_workboard.go) · [跨会话续写测试](../../../engine/session_workboard_binding_test.go)

```mermaid
sequenceDiagram
    accTitle: 从准备 WorkBoard 到发布任务绑定
    accDescr: 两种恢复入口都先准备目标再重检。普通恢复在切换身份后放行任务，暂存恢复在提交之后才发布绑定。后续插件拒绝时保留已发布的绑定以供重试。
    participant E as 恢复入口
    participant B as 会话任务绑定
    participant W as WorkBoard
    E->>B: 准备目标会话
    B->>W: 读取目标记录与标记
    alt 普通恢复
        E->>B: 激活目标
        B->>W: 重检并锁住活动任务适配器
        E->>E: 切换身份及子代理继承
        E->>B: 释放任务操作
    else 暂存恢复
        E->>B: CommitRestoreStaging
        B->>W: 重检并发布任务权威
        E->>E: 启动插件
        opt 插件拒绝后重试
            E->>E: 复用已发布的权威，再次启动插件
        end
    end
```

| 发生什么 | 调用方看到什么 |
|---|---|
| 暂存完成，尚未提交 | 新宿主可以检查会话，任务权威尚未发布。 |
| 准备后、首次提交前，目标的持久标记被破坏 | 提交返回错误，父工具和子代理都没有获得失效的目标绑定。修复标记后可重试。 |
| 绑定成功，后续插件首次启动失败 | 提交返回插件错误；重试只继续尚未完成的工作，任务权威和子代理引用保持一致。 |

[首次绑定和重检](../../../engine/internal/workboard/adapter.go) · [暂存提交顺序](../../../engine/restore_staging.go)

## 插件怎样跟随会话切换项目？

已链接的 Go 模块在 `Session` 中登记项目资源。这个例子用调用方提供的 `watch` 打开目录监听器，返回停止监听的函数。每个根会话和子代理各自持有一份绑定。

```go
func watchModule(watch func(string) (func(), error)) plugins.RuntimeModule {
    return plugins.RuntimeModule{
        Name: "example.project-watch",
        SessionRequires: []string{"engine.session"},
        Session: func(s *plugins.ModuleScope) error {
            return plugins.OnSessionProject(s, func(id plugins.SessionIdentity) (func(), error) {
                return watch(id.CWD)
            })
        },
    }
}
```

```mermaid
sequenceDiagram
    accTitle: 跨项目恢复时监听器的所有权
    accDescr: 普通恢复发布目标项目后，插件释放旧监听并取得新监听。暂存宿主在成功提交时首次取得监听，关闭时释放当前监听。
    participant E as 会话内核
    participant S as 插件作用域
    participant W as 目录监听器
    E->>S: 冷启动 A
    S->>W: 监听 A
    E->>S: 已发布 B 的身份与项目资源
    S->>W: 停止 A，再监听 B
    E->>S: 关闭
    S->>W: 停止 B
```

回调同步执行，限于本插件的资源操作。普通恢复准入失败会保留 A。暂存宿主等到成功启动扩展并发布项目资源才触发绑定。旧资源按注册逆序释放，新资源按依赖顺序取得。

冷启动取得资源失败会撤销本次启动。普通恢复发布后取得失败会留下警告，目标身份继续生效。暂存提交在同一位置失败则返回错误。再次提交沿用已发布的 WorkBoard、检查点和项目服务。回调若返回部分资源的释放函数及错误，宿主立即调用释放函数。插件仅需读取当前身份时，可直接使用 `SessionIdentityService`。[作用域实现](../../../engine/plugins/session_project.go) · [跨项目和暂存回归](../../../engine/session_project_plugin_test.go)

### 上游项目资源失败时谁需要重试？

下面的索引插件依赖上面的目录监听器。宿主调用 `build` 时，监听器已经绑定到同一个项目。

```go
func indexModule(build func(string) (func(), error)) plugins.RuntimeModule {
    return plugins.RuntimeModule{
        Name: "example.index",
        SessionRequires: []string{"engine.session", "example.project-watch"},
        Session: func(s *plugins.ModuleScope) error {
            return plugins.OnSessionProject(s, func(id plugins.SessionIdentity) (func(), error) {
                return build(id.CWD)
            })
        },
    }
}
```

```mermaid
flowchart LR
    accTitle: 切换项目时逐条检查依赖
    accDescr: B 的监听器首次失败时，索引和依赖索引的搜索等待。独立插件照常绑定。重试成功后，索引和搜索才各取得一次资源。
    B["发布 B"] --> W["监听器失败"]
    B --> U["独立插件已就绪"]
    W --> R["重试 B，监听器就绪"]
    R --> I["建立 B 的索引"] --> S["启用搜索"]
```

同一模块的多次登记可以独立成功。任何一次取得失败都会暂缓直接和间接依赖者，即使中间模块没有项目回调。再次发布同一身份只补齐失败与等待中的资源。[多资源与传递依赖回归](../../../engine/plugins/session_project_test.go)

## 怎样让命令、工具和监听随插件一起释放？

把 [示例模块](../../../examples/plugins/scoped-contributions/module.go) 链接到 Go 宿主，调用 `scopedcontributions.Profile(selection, report)`。示例将插件追加到 `plugins.BuiltinRuntimeModules()`，保留宿主的工具和命令工厂。宿主用 `profile.NewToolRegistry()` 创建工具表，连同 profile 一起传入 `engine.OpenQueryEngine`。把 `true` 改为 `false` 后，新会话不再登记这些资源。

```json
{
  "plugin_profile": {
    "version": 1,
    "modules": { "example.catalog-status": true }
  }
}
```

```mermaid
flowchart TD
    accTitle: 示例插件的注册和清理
    accDescr: 根会话先注册命令和监听，再发布工具。子代理只借用过滤后的工具。关闭或启动失败时各自按相反顺序清理。
    R["根会话"] --> C["/catalog-status 和别名"]
    C --> L["注册与移除监听"] --> T["CatalogStatus 工具"]
    S["子代理"] --> SC["子命令与子监听"]
    S -. "按原规则过滤后借用" .-> T
    T --> D["撤工具 → 退订 → 撤命令"]
    SC --> SD["只撤子监听和子命令"]
```

| 在 `Session` 中调用 | 归属和可观察结果 |
|---|---|
| `s.RegisterCommand(cmd)` | 直接依赖 `engine.commands`。主名和别名一起取得、一起移除。与现有或退役命令冲突就返回错误。重新登记同名命令会换操作令牌。 |
| `s.OnToolRegistered(fn)`、`s.OnToolUnregistered(fn)` | 直接依赖 `engine.tools`。示例先监听再登记工具，因而能收到 `added` 和关闭时的 `removed`。已取出的通知快照照常分发。 |
| `s.RegisterTools(a, b)` | 直接依赖 `engine.tools`。一批中有一个名称冲突，整批都不发布。保持内置名、MCP 命名空间、模型可见性和权限限制。 |
| `s.OnDispose(events.Listen(fn))` | 宿主提供 `HookEventBroadcaster` 时，用返回的释放函数只撤本次登记。`SessionHookRegistry.Subscribe` 同样按登记实例撤销。 |

启动失败和关闭都按登记逆序释放。暂存恢复在提交时才启动插件。会话命令与监听在普通恢复时延续，需要跟随目录变化的资源用上面的 `OnSessionProject`。旧的 `Register`、`OnRegister`、`OnUnregister` 和静态 `RuntimeModule.Tools` 保留原生命周期。

[会话接口](../../../engine/plugins/session_contributions.go) · [启动失败、父子会话与暂存重试](../../../engine/session_contributions_test.go) · [批次冲突和监听回归](../../../tools/registry_listeners_test.go)

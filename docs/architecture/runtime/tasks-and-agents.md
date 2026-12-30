# 工作项、子 Agent 与执行实例

**Status:** current
**Last verified:** 2026-12-30

> **Ownership:** 区分持久化的工作项、子 Agent 的执行代次、可见输出与结算结果。

同一个工作项可能经历多次执行。如果新任务显示了旧结果，先核对工作板和工作项的标识，再比对 Agent 与执行代次。旧输出可以查看，不能据此结算另一代工作。

| 想核对什么 | 从哪里开始 |
|---|---|
| Todo 已全部完成，为什么记录还在 | [任务归属](#任务与执行状态由谁维护)与[工作项结算](#何时能结束工作项) |
| 从前台转到后台是否会启动第二个子任务 | [执行与取消](#从子任务启动到父会话收到结果) |
| 能看到子任务，但切换或发送失败 | [查看与控制](#任务面板为什么会禁用操作) |
| 子 Agent 报告执行成功，是否可以交付 | [验证与终态结果](#验证与终态结果) |
| 工作目录能否清理 | [工作树的创建与回收](#工作树的创建与回收) |
| 切换项目后使用了哪个角色 | [子会话依赖](#子代理怎样继承会话依赖)与[会话插件读取的目录](#会话插件怎样读取-agent-目录) |

## 任务与执行状态由谁维护

```mermaid
flowchart TD
    accTitle: 逻辑任务与执行如何关联
    accDescr: Task 和 Todo 输入汇合到 WorkBoard。AgentRunner 保留执行代次，执行器把这一代与工作项关联，子会话独立运行。
    Start["启动或恢复会话"] --> TM["tools.TaskManager"]
    Task["Task 系列工具"] --> TM
    Todo["TodoWrite"] --> Adapter["LogicalWorkAdapter"]
    TM --> Adapter
    Agent["Agent 工具"] --> AR["tools.AgentRunner"]
    AR -->|"保留执行代次"| Exec["SubAgentExecutor"]
    Exec -->|"关联工作项"| Adapter
    Exec --> Child["子 QueryEngine"]
    Adapter --> Board["会话 WorkBoard"]
```

| 要核实的事实 | 维护者 | 读取时的限制 |
|---|---|---|
| 持久工作项和关联 | [`LogicalWorkAdapter`](../../../engine/internal/workboard/adapter.go) 与 [`Store`](../../../engine/internal/workboard/store.go) | 同一根会话及其子引擎共用一份工作板。不同根引擎各自持有管理器、适配器和 Runner |
| 模型看到的 Task 和 Todo | [`TaskManager`](../../../tools/task_store.go) 和 [Todo 写入](../../../tools/todo_write.go) | 两种接口对应同一份逻辑数据。Task 追加输出并去重依赖。Todo 按会话与 Agent 分区，全部完成只清空旧式活动视图，保留持久记录 |
| 哪一代执行仍在运行 | [`AgentRunner`](../../../tools/agent_runner.go) | 子引擎共享根级运行器。`engine/tasks` 中的[同名管理器](../../../engine/tasks/tasks.go)不维护生产 Agent |
| 用户看到的状态 | [`RuntimeStateStore`](../../../engine/runtime_state.go) 与[任务视图](../../../engine/task_explorer.go) | 消费生命周期变更的引擎只处理一次，根界面直接读共享视图。只读展示不能反向授权操作 |
| 独立 MCP 工具状态 | [独立服务](../../../server/mcp/server.go) | 每次 `Serve` 创建临时状态。不能操作引擎里的工作板、Agent 或目标 |

创建子引擎时不会从包级变量导入任务或待办。只有真正写入带版本的 Todo 才会产生子分区。嵌入调用方应显式绑定所需服务。

### 从旧式记录切到工作板

先调用 `Store.Inspect` 只读核对会话文件。它不创建目录、不修改权限。确认是旧格式后，允许写入的适配器才能私有地创建记录目录，或核对已有真实目录的身份后收紧到 `0700`。第一次切换和后续访问仍复核目录身份，拒绝同路径替换。损坏或准备不完整时不能按新目录初始化。

第一次获准修改前，从旧记录生成工作板、不可变备份，最后提交标记。此后读取至少要求 `workboard/v2`。第一次明确关联执行后，记录和标记的最低读取版本提升到 `workboard/v3`。可选的旧版对照文件从不用于恢复。各文件作用见[会话存储](../state/sessions.md#存储分工)。

### 何时能结束工作项

启动请求可以不带工作项引用。若显式关联，Runner 先预留确切代次，引擎再在工作板锁内写入不可变的 `WorkExecutionLink`。成功后才能继续记录启动信息、准入子会话、安装运行器条目和派发。

关联包含 BoardID、工作项 ID 和版本、Agent ID 和代次、准入者、父级关系、工具来源与 UTC 时间。续跑会追加下一代，旧代保持不变。关联缺失或过期时保留这个事实，不能根据标题、时间、父线程或记录内容猜配。

| 动作 | 需要核对的执行 |
|---|---|
| 结束一项工作 | 在工作板锁内选择当前 BoardID 和目标工作项的全部关联代次。仍在运行、取消中或状态无法确认时阻止结算。其他工作项与未关联执行不阻塞这一项 |
| 批量替换 Todo | 检查此次所有即将结束的目标所关联的代次并集。运行器只回答执行状态，不回调工作板。已接收取消请求不等于已结算 |
| 删除活动会话 | 先停止接收新工作，再锁定生命周期，检查关联执行及该父会话运行器的结算。拒绝删除后重新开放，成功后保持关闭 |
| 分叉或从备份恢复 | [分叉](../state/sessions.md#新建改名导出与分叉)清除执行关联、Agent ID 与工作树信息。带关联的 v3 工作板拒绝破坏性备份恢复 |

## 从子任务启动到父会话收到结果

例如，把下列参数传给 [`Agent`](../../../tools/agent.go)，父任务会先拿到后台执行的标识。要判断工作是否完成，还要查对应代次的终态。

```json
{
  "description": "检查恢复会话的流程",
  "prompt": "追踪只读打开旧会话到首次提交新请求的调用顺序，列出源码位置。",
  "run_in_background": true
}
```

```mermaid
flowchart TD
    accTitle: 执行方式、工作树和完成回执
    accDescr: 父引擎可按身份与代次将执行转入后台。运行结束后，完成标识通过输入协调器进入父会话记录。
    Parent["父 QueryEngine"] -->|"DetachAgent 绑定 ID 和代次"| Runner["AgentRunner"]
    Parent --> Worktree["worktree.Service"]
    Runner --> Worktree
    Worktree --> Record["项目内的版本化记录"]
    Runner --> Foreground["RunAgent · foreground_child"]
    Runner --> Background["RunAgentBackground · background_child"]
    Foreground --> Execute["SubAgentExecutor"]
    Background --> Execute
    Foreground -->|"转入后台后结束等待"| Parent
    Runner --> Done["终态快照和 CompletionID"]
    Done --> Pending["RuntimeInputCoordinator"]
    Pending --> Receipt["父会话 transcript 回执"]
```

### 进入模型前

[`SubAgentExecutor`](../../../engine/subagent.go) 使用运行时分配的身份。新子会话固定 `project_graph/v1` 和 `foreground_child` 或 `background_child` 阶段。进程根入口不能选这两个阶段。原本的前台执行后来在后台续跑也保留原阶段。旧版、无内核版本和只有消息的记录不能直接恢复执行。

初始子记录以禁止覆盖的方式写入内核、完整父级和工具来源、工作目录、消息与 `session-start`。已有 `ResumeMessages` 和待处理任务一起持久化，实际模型先恢复先前消息，再提交本次任务一次。历史中相同的文字不会被删除。若此后发生崩溃且 Runner 尚未提交元数据，孤立记录只能诊断，不能直接取得续跑权限。

子任务权限仍由协调器同步处理。TUI 和 ACP 回应的是项目级待处理交互，不会因此拥有可单独恢复的子引擎权限检查点。

### 取消、转后台和关闭

| 操作 | 哪次执行受到影响 |
|---|---|
| 父回合取消 | 前台等待关系仍有效时传给对应子执行。后台启动的子任务没有这层等待关系 |
| [`DetachAgent`](../../../engine/agent_control.go) | 校验父会话、Agent ID 和代次后解除前台等待。`backgrounded` 沿用原回合和事件序列，只改变进程内展示。不会重新创建子任务，也不改权限、工作树或记录 |
| 定向中止 | 只针对指定代次。完成、转后台、中止和关闭要串行处理，过期、已转后台、原本就在后台或没有归属的转后台请求均被拒绝 |
| 取消等待 `TaskOutput` | 只结束取结果，任务可以继续。后续仍能读取。`TaskStop` 和 `TaskOutput` 先查当前任务，再按需查 Agent |
| 关闭引擎 | 只取消并限时等待自己创建的运行器，关闭自己持有的 Shell 管理器。借用的服务由原拥有者关闭。等待超时不会伪造子任务终态 |

### 终态怎样送回父会话

子引擎返回后，另一进程可能已经接手任务。[运行器](../../../tools/agent_runner.go)写入输出文件、消息检查点和任务状态前，先取得[会话写锁](input-queue.md#同一会话有多个写入方时)，核对持久记录中的父子身份、执行代次、工作目录和准入时的 Goal 绑定。对不上时拒绝写入，也不发布这一代的完成通知。

消息和终态通知先保留在发送端。只有[运行输入协调器](../../../engine/input_coordinator.go)持久接收整批内容后才确认读取。消息使用稳定的命令 UUID。终态先在子记录保存带版本的快照，完成标识绑定 Agent、执行代次和终态序号。

传输允许重复交付。父会话按精确的会话、线程和 Agent 范围查找完成记录，把回执与模型能看到的消息一起写入对话记录，再结算输入账本。重启时从追加式审计记录查已处理的标识，避免压缩或有限的显示窗口导致重复投递。未知回执版本只抑制它对应的标识，子终态仍可诊断。交付使用已有安全时机，不自动唤醒空闲模型回合。

## 任务面板为什么会禁用操作

```mermaid
flowchart TD
    accTitle: 任务概览和子会话记录的读取路径
    accDescr: 任务、Agent 和工作树事件更新运行时快照。任务浏览器还读取 WorkBoard，子会话详情按选择读取记录。
    Tasks["任务事件"] --> Store["RuntimeStateStore"]
    Agents["Agent 进度和生命周期"] --> Store
    Roots["工作树事件"] --> Store
    Board["WorkBoard 进程内视图"] --> Overview["TaskExplorerSnapshot"]
    Store --> Overview
    Overview --> TUI["Ctrl+T、Ctrl+B、/team 和侧栏"]
    Overview --> Command["/tasks 文本"]
    Store --> Detail["AgentTranscriptPage"]
    Log["子会话 JSONL"] --> Detail
```

**Ctrl+T** 先按原顺序列工作项，再列执行代次。**Ctrl+B** 和 `/team` 以执行为主，后者展示所有子 Agent，因为没有独立的 TeamID 关系。`/tasks` 只读同一份有界快照，`/agents` 单独检查角色。主列表最多保留 128 个执行代次，先淘汰已结束项。显示上限不限制第 129 个执行启动。

- 选择恢复只接受完整的工作项或执行组合标识。筛选、搜索和刷新后不按标题、负责人、线程号或行号重新指向其他对象。发送、继续、取消操作绑定提交时的目标，切换还要有唯一匹配的当前目录项。
- [任务面板](../../../internal/tui/task_explorer_panel.go)只从缓存渲染概览和活动。滚动、缩放和绘制不触发读取。按需打开记录、输出或父子关系时，请求绑定会话、线程、代次、标签、游标和选择。迟到、乱序、重复或关闭面板后的结果都不能覆盖新内容。
- [`AgentTranscriptPage`](../../../engine/agent_transcript.go) 的进程内游标绑定记录来源、文件身份和前缀。只按确切的持久条目标识合并分页。[`AgentExecutionDetail`](../../../engine/agent_detail.go) 只读取终态输出，读取后复核身份和路径。查询父子关系不读取输出文件。
- 重启时先核对持久 Agent 元数据。只有仍持有回调的 Runner 能按同一会话、线程、来源、工作树、目录、记录和代次接回运行中执行。其他可恢复记录仅用于 `replay_only` 展示。历史行不能通过看起来相似的当前行重新获得操作权限。

设计经过见[任务面板与子会话详情](../../history/tui/task-explorer.md)。


## 子代理怎样继承会话依赖？

| 依赖 | 传递方式 | 子会话中的结果 |
|---|---|---|
| 工具注册表、审批、AgentRunner、TaskManager、MCP | 借用根会话的受控服务 | 根与子代理继续使用同一授权、任务和连接归属 |
| Skills、文件读取状态、项目根目录 | 在启动子会话前取一次项目快照 | 子会话读取当时的项目视图，文件状态使用独立副本 |
| 会话、线程、Agent、CWD、模型绑定 | 按一次 Agent 执行构造新的配置 | 前台和后台子会话各自拥有身份、拒绝记录和关闭生命周期 |

```mermaid
sequenceDiagram
    accTitle: 子代理如何取得会话依赖
    accDescr: 父会话先向执行器绑定服务，随后每个子代理取得借用的服务、自己的文件状态副本及执行身份。
    participant P as "父 QueryEngine"
    participant E as "SubAgentExecutor"
    participant C as "子 QueryEngine"
    P->>E: "绑定借用服务与项目快照"
    E->>E: "按 Agent 执行冻结身份、CWD 和工具范围"
    E->>C: "构造独立子会话配置"
    C-->>E: "关闭时释放子会话状态"
    E-->>P: "根会话继续持有 Runner 与任务权威"
```

`bindSessionSubagentDependencies` 与 `applyInheritedDependencies` 分别负责父会话到执行器的绑定，以及执行器到子会话配置的投影。普通恢复发布新项目后更新后续 Agent 的快照。运行中的子会话保留启动时取得的副本。[实现](../../../engine/subagent_inheritance.go) · [生产执行回归](../../../engine/session_subagent_factory_test.go)

[`DeriveChildExecutionBindings`](../../../engine/execution_policy.go) 在启动 Hook 或 Bash 前派生父级 Shell Hook 和 stdio MCP 绑定。Guest 按适配器取得独立身份，受限模式需对新根重新验证，权限不得扩大。沿用宿主权限的适配器不能证明隔离。参见[子目录与越界测试](../../../engine/execution_policy_test.go)。

## 验证与终态结果

内置 `verification` 角色只接收 `Agent.prompt` 明确提供的任务，不继承父会话全文。应提供原请求、后续限制、改动文件和实现方法，要求按独立的预期行为逐项核对，必要时检查未改动的代码。缺少任务上下文或必要验证时给出 PARTIAL，实际不符时给出 FAIL。优化目标不能抵消硬约束。

[角色定义](../../../engine/subagent.go)开放 Read、Glob、Grep、Bash、WebFetch 和 WebSearch，调用者还可缩小范围。禁止 Edit、Write、NotebookEdit、递归 Agent 和 ExitPlanMode。Bash 仍受继承的权限和执行环境约束。允许生成构建产物与临时脚本、不得改源码或配置和执行 Git 写入等要求来自工作提示，不能当作操作系统只读隔离。

只有 `TerminalCompleted` 表示子查询成功结束。达到最大回合数、缺少终态或模型与运行错误都返回失败，取消保留中止状态。已有发现随错误一起返回。运行器先保存可用输出和历史，再写终态记录，前台报错和后台通知都可携带部分发现。成功结束本身不能证明检查结论为 PASS。

## 工作树的创建与回收

[项目工作树服务](../../../engine/worktree/service.go)负责生产 Agent 的 Git 操作和持久记录。[旧版辅助实现](../../../tools/worktree_manager.go)不负责这条路径。启动时固定父引擎的有效工作目录和服务，Runner 只在预留身份与并发名额时持有注册锁。

| 阶段 | 动作和失败处理 |
|---|---|
| 创建 | `isolation="worktree"` 不能同时指定 `cwd`。默认要求来源干净。显式 `worktree_source="ignore_dirty"` 只采用已提交的 HEAD，持久记录排除的变更路径 |
| 准备 | 由内部标识派生目录和分支，校验 Git 公共目录、路径和引用未占用、基线、分支及目标 HEAD。`Ready` 记录在模型调用前绑定到子会话 |
| 执行 | Git 命令显式指定目录、支持取消和超时。文件工具和 Bash 使用引擎上下文里的 CWD，进程工作目录不改变。清理前先关闭子引擎拥有的 Shell |
| 结束 | 只在重新确认归属和干净状态后做非强制移除。忽略文件也会阻止直接清理。存在改动、额外提交、取消、状态不明或清理失败时保留记录及交接信息。若移除时发生提交竞争，恢复受管分支和路径 |
| 重启 | 只读项目根下的版本化常规记录。`Creating`、`Removing` 等待恢复。`Ready`、`Retained`、`CleanupFailed` 可供展示。读取本身不触发 Git 或合成事件 |
| 继续或清理 | 只使用持久记录与 Agent 元数据，不接受调用者自报的归属。继续执行要复核直属父会话、记录 ID、仓库、路径、分支与 HEAD。缺少工作树时不能续跑 |

`Ready` 的工作树可能仍在使用。[AgentRunner](../../../tools/agent_runner.go) 在启动和续跑前核对记录版本，持有该记录的[跨进程文件锁](../../../engine/worktree/lease.go)直到执行结束并完成清理或保留。并发操作等到锁释放后重新读取记录。等待超时或取消不会改判原操作的状态。进程退出会释放锁，磁盘上保留的空锁文件可以复用。

移除中断后按记录 ID 显式重试。已打开的引擎先用锁内读到的记录更新快照，不补发其他进程的事件。确认仓库和路径归属后，如果工作树和分支都已删除，只补记 `Removed`。如果仅工作树已删除，只有分支仍直接指向原基线、且未在别处检出时才允许删除它。分支已前移或无法确认归属时保留现场并报告失败。

[生命周期处理](../../../engine/worktree_lifecycle.go)先提交记录版本再发送结构化事件。界面、通知和 `TaskOutput` 的摘要不能授权清理。没有按年龄自动删除遗留工作树的规则。历史依据见[子任务交付](../../history/engine/child-agents.md)。


## 项目切换后 reviewer 使用哪份定义？

A、B 两个仓库都可以有 `.claude/agents/reviewer.md`。从 A 恢复到 B 后，`/agents reviewer` 和模型看到 B 的 `description`，下一次启动的子代理使用 B 的正文和工具约束。默认先加载内置、再加载用户目录 `~/.claude/agents`，最后按从外到内的顺序加载项目目录。

```mermaid
flowchart TD
    accTitle: 项目 Agent 定义的装配和使用
    accDescr: 宿主或已链接模块选择目录。会话发布验证后的角色定义，供命令、编辑器、模型和执行器读取。每次执行在准入时固定自己的定义。
    Source["当前项目目录或模块指定目录"] --> Catalog["当前会话的 Agent 定义"]
    Catalog --> View["/agents 与 TUI 编辑器"]
    Catalog --> Schema["模型可见的 Agent 工具说明"]
    Catalog --> Role["准入时固定角色"]
    Role --> Run["子代理提示词、工具范围、权限模式和回合上限"]
```

| 操作 | 可观察结果 |
|---|---|
| 修改项目文件后执行 `/reload-plugins agents` | 新定义同时用于展示和后续启动。文件解析失败会报告路径，并保留此前生效的整份目录。直接编辑后可以先用 `/agents reviewer` 查看当前生效版本。 |
| TUI 创建或编辑 Agent | 向导回显当前生效定义，仍写入用户目录，保存成功后刷新。项目中的同名定义仍优先。 |
| 切到含损坏定义的项目 | 采用目标项目可解析的定义，`/agents` 列出诊断。旧项目的角色随切换退出。 |
| 暂存恢复 | 加载目标时即可查看目标定义；执行器和记忆快照初始化等到提交。 |
| 在已准入的子代理执行时重载 | 该次执行继续使用准入时的角色。后续启动从新目录选择。 |

例如，嵌入宿主可以把项目定义放在 `team/agents`，继续使用现有 Markdown 格式。

```go
module := engine.NewAgentDefinitionDirsModule("team.agents", func(cwd string) []string {
    return []string{filepath.Join(cwd, "team", "agents")}
})
modules := append(plugins.BuiltinRuntimeModules(), module)
profile, err := plugins.ComposeConfiguredRuntimeProfile(selection, modules...)
// 检查 err 后，把 profile 传给 QueryEngineConfig.RuntimeProfile。
```

```json
{"plugin_profile":{"version":1,"modules":{"team.agents":true}}}
```

该配置选择宿主已经链接的目录选择器。角色 Markdown 可以独立更新。两个会话即使共用同一工具注册表，也各自生成模型请求里的角色说明。嵌入调用方可通过 `QueryEngine.AgentDefinition` 或 `RuntimeInspectionSnapshot` 查询指定会话；裸工具注册表只保留最近一次根会话写入的兼容说明。[目录与重载](../../../engine/session_agent_definitions.go) · [跨项目、配置和准入回归](../../../engine/session_agent_definitions_test.go) · [向导回归](../../../internal/tui/agent_wizard_catalog_test.go)

## 会话插件怎样读取 Agent 目录

链接模块在启动时声明 `engine.agent-definitions`，获得一个实时读取函数。每次调用返回新的 map 和切片，模块对返回值的修改不会影响命令、模型说明或子代理。恢复和重载完成后，同一个读取函数自动指向新一代目录，不会重新扫描项目。

```go
module := plugins.RuntimeModule{
	Name: "team.agent-view",
	SessionRequires: []string{"engine.agent-definitions"},
	Session: func(scope *plugins.ModuleScope) error {
		current, err := plugins.SessionAgentDefinitionsService.Get(scope)
		if err != nil {
			return err
		}
		view := current()
		if reviewer, found := view.Definitions["reviewer"]; found {
			slog.Info("reviewer available", "purpose", reviewer.WhenToUse, "tools", reviewer.Tools)
		}
		return nil
	},
}
```

```mermaid
flowchart LR
    accTitle: 插件读取会话 Agent 定义
    accDescr: 引擎在启动时发布只读实时访问器。项目恢复、重载和子代理各自绑定自己的目录。
    Project[项目 Agent 目录] --> Catalog[会话 catalog]
    Catalog --> Accessor[engine.agent-definitions 服务]
    Accessor --> Plugin[链接模块的只读快照]
    Catalog --> Model[模型 Agent 说明]
    Catalog --> Child[子代理准入]
```

| 场景 | 返回内容 |
|---|---|
| 根会话从 A 恢复 B | 插件已取得的函数读到 B；先前保存的快照仍是 A。 |
| 两个根会话共用工具注册表 | 两个读取函数各自返回所属项目的角色定义。 |
| `/reload-plugins agents` 成功 | 下一次读取返回新定义。 |
| 重载失败 | 下一次读取仍返回最近一次验证通过的定义。 |
| 暂存恢复 | 提交后为目标项目发布模块作用域。中止恢复不会发布目标作用域。 |
| 子代理 | 子代理创建自己的读取函数，按子代理 CWD 读取。 |

每条记录包含名称、用途、允许和禁用的工具、轮数上限、只读标记和来源路径。启动回调可以立即读取项目目录。已链接子代理构造器对角色的增删，在引擎发布执行器后对后续读取可见。[作用域装配](../../../engine/session_scope.go) · [隔离与恢复回归](../../../engine/session_agent_definitions_test.go)
